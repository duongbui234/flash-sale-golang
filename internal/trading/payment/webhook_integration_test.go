package payment

// Webhook trên Postgres THẬT; skip khi -short. Chữ ký dựng bằng bí mật thử.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const (
	bmVNPay  = "bi-mat-thu-vnpay-4b3"
	bmMoMo   = "bi-mat-thu-momo-4b3"
	khoaMoMo = "khoa-truy-cap-thu"
	bmMock   = "bi-mat-thu-mock-4b3"
)

var (
	logRong = slog.New(slog.NewTextHandler(io.Discard, nil))
	baCong  = []string{"VNPAY", "MOMO", "MOCK"}
)

func con[T any](v T) *T { return &v }

func hmacThu(cong, s string) string {
	var h = hmac.New(sha512.New, []byte(bmVNPay))
	switch cong {
	case "MOMO":
		h = hmac.New(sha256.New, []byte(bmMoMo))
	case "MOCK":
		h = hmac.New(sha256.New, []byte(bmMock))
	}
	h.Write([]byte(s))
	return hex.EncodeToString(h.Sum(nil))
}

// ipn dựng thân IPN đã ký của cong: tien là số tiền đồng.
func ipn(t testing.TB, cong string, pay uuid.UUID, tien, maGD string, thanhCong bool) jsbody.Value {
	t.Helper()
	m, khoaKy := map[string]string{}, ""
	switch cong {
	case "VNPAY":
		m, khoaKy = map[string]string{"vnp_TxnRef": pay.String(), "vnp_TransactionNo": maGD, "vnp_Amount": tien + "00",
			"vnp_ResponseCode": "24", "vnp_TransactionStatus": "02", "vnp_OrderInfo": "Thanh toan don"}, "vnp_SecureHash"
		if thanhCong {
			m["vnp_ResponseCode"], m["vnp_TransactionStatus"] = "00", "00"
		}
	case "MOCK":
		m, khoaKy = map[string]string{"mock_TxnRef": pay.String(), "mock_TransactionNo": maGD, "mock_Amount": tien,
			"mock_ResponseCode": "24", "mock_TransactionStatus": "02"}, "mock_SecureHash"
		if thanhCong {
			m["mock_ResponseCode"], m["mock_TransactionStatus"] = "00", "00"
		}
	case "MOMO":
		m, khoaKy = map[string]string{"orderId": pay.String(), "transId": maGD, "amount": tien, "resultCode": "1006", "message": "x"}, "signature"
		if thanhCong {
			m["resultCode"] = "0"
		}
	}
	var s string
	if cong == "MOMO" {
		s = "accessKey=" + khoaMoMo
		for _, k := range []string{"amount", "extraData", "message", "orderId", "orderInfo", "orderType", "partnerCode", "payType", "requestId", "responseTime", "resultCode", "transId"} {
			s += "&" + k + "=" + m[k]
		}
	} else {
		var ps []string
		for k, v := range m {
			ps = append(ps, k+"="+jsquery.MaHoaURIComponent(v))
		}
		slices.Sort(ps)
		s = strings.Join(ps, "&")
	}
	m[khoaKy] = hmacThu(cong, s)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsbody.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (k *kho) webhook(reg prometheus.Registerer) *webhook {
	return &webhook{pool: k.pool, q: k.s.q, now: dongHoThu, log: logRong, han: pg.HanTx{Cho: 10 * time.Second, Tong: 10 * time.Second},
		chuyen: order.NewChuyen(order.ChuyenDeps{Now: dongHoThu, Logger: logRong}), muon: metricMuon(reg),
		cong: map[string]provider.Cong{"VNPAY": provider.VNPay{BiMat: bmVNPay}, "MOCK": provider.Mock{BiMat: bmMock},
			"MOMO": provider.MoMo{KhoaTruyCap: con(khoaMoMo), BiMat: con(bmMoMo)}}}
}

// nhom tạo một nhóm đơn (mỗi trạng thái một đơn, mỗi đơn một shop) và một
// payment 250000 của nhóm.
func (k *kho) nhom(cong, payStatus, metadata string, don ...string) (pay uuid.UUID, dons []uuid.UUID) {
	k.t.Helper()
	nhom, mua := uuid.New(), k.nguoi()
	for _, st := range don {
		chu, shop, id := k.nguoi(), uuid.New(), uuid.New()
		k.chay(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'S', now())`, shop, chu)
		k.chay(`INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'S', 1, 1, '{}', $6::text::trading."OrderStatus", now())`, id, "ORD-"+id.String(), nhom, mua, shop, st)
		dons = append(dons, id)
	}
	pay = uuid.New()
	k.chay(`INSERT INTO trading.payments (id, group_id, user_id, amount, provider, status, expired_at, metadata, updated_at)
		VALUES ($1, $2, $3, 250000, $4::text::trading."PaymentProvider", $5::text::trading."PaymentStatus", now(), $6::text::jsonb, '2026-01-01')`,
		pay, nhom, mua, cong, payStatus, metadata)
	return pay, dons
}

type dongPay struct {
	st, maGD, maLoi, meta string
	ver                   int
	tra, hong             *time.Time
}

func (k *kho) docPay(id uuid.UUID) (d dongPay) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), `SELECT status::text, coalesce(provider_txn_id, '-'), coalesce(failure_code, '-'),
		coalesce(metadata::text, '-'), version, paid_at, failed_at FROM trading.payments WHERE id = $1`, id).
		Scan(&d.st, &d.maGD, &d.maLoi, &d.meta, &d.ver, &d.tra, &d.hong); err != nil {
		k.t.Fatal(err)
	}
	return d
}

func (k *kho) dem(sql string, args ...any) (n int) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// choKhoa chờ tới khi có ít nhất n phiên bị chặn bởi khoá.
func (k *kho) choKhoa(n int) {
	k.t.Helper()
	for han := time.Now().Add(10 * time.Second); k.dem(`SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`) < n; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(han) {
			k.t.Fatalf("không đủ %d phiên chờ khoá", n)
		}
	}
}

func (k *kho) trangThaiDon(ids []uuid.UUID) string {
	k.t.Helper()
	var ra []string
	for _, id := range ids {
		var s string
		if err := k.pool.QueryRow(context.Background(), `SELECT status::text FROM trading.orders WHERE id = $1`, id).Scan(&s); err != nil {
			k.t.Fatal(err)
		}
		ra = append(ra, s)
	}
	return strings.Join(ra, ",")
}

func xuLy(t *testing.T, w *webhook, cong string, than jsbody.Value, muon TraLoi) {
	t.Helper()
	if co, err := w.XuLy(context.Background(), cong, than); err != nil || co != muon {
		t.Fatalf("%s: = %+v, %v; muốn %+v", cong, co, err, muon)
	}
}

func TestWebhook_ThanhCong(t *testing.T) {
	k := moKho(t)
	w := k.webhook(nil)
	for i, cong := range baCong {
		pay, dons := k.nhom(cong, "PENDING", `{"returnUrl":"u"}`, "PENDING", "PENDING")
		maGD := fmt.Sprintf("GD-%d", i)
		xuLy(t, w, cong, ipn(t, cong, pay, "250000", maGD, true), traXong)
		d := k.docPay(pay)
		if d.st != "COMPLETED" || d.maGD != maGD || d.maLoi != "-" || d.meta != `{"returnUrl": "u"}` || d.ver != 1 ||
			d.tra == nil || !d.tra.Equal(dongHoThu()) || d.hong != nil {
			t.Errorf("%s: payment %+v", cong, d)
		}
		if st := k.trangThaiDon(dons); st != "PAID,PAID" {
			t.Errorf("%s: đơn %s", cong, st)
		}
		if n := k.dem(`SELECT count(*) FROM trading.payment_transactions WHERE payment_id = $1 AND type = 'WEBHOOK' AND status = 'SUCCESS'
			AND amount = 250000 AND provider_ref = $2 AND raw_request IS NOT NULL AND raw_response->>'processedAt' = '2026-11-14T03:04:05.678Z'`, pay, maGD); n != 1 {
			t.Errorf("%s: %d dòng WEBHOOK", cong, n)
		}
		if n := k.dem(`SELECT count(*) FROM trading.order_status_histories WHERE order_id = ANY($1) AND changed_by = 'PAYMENT_WEBHOOK'
			AND reason = $2 AND metadata = jsonb_build_object('paymentId', $3::text, 'providerName', $4::text, 'providerTxnId', $5::text, 'responseCode', metadata->>'responseCode')`,
			dons, "Payment confirmed via "+cong+" webhook", pay.String(), cong, maGD); n != 2 {
			t.Errorf("%s: %d dòng lịch sử đúng, muốn 2", cong, n)
		}
	}
}

func TestWebhook_ThatBai(t *testing.T) {
	k := moKho(t)
	w := k.webhook(nil)
	for _, cong := range baCong {
		pay, dons := k.nhom(cong, "PENDING", `null`, "PENDING", "CANCELLED", "PENDING")
		ma := map[string]string{"VNPAY": "24", "MOMO": "1006", "MOCK": "24"}[cong]
		xuLy(t, w, cong, ipn(t, cong, pay, "250000", "F-"+cong, false), traXong)
		d := k.docPay(pay)
		if d.st != "FAILED" || d.maLoi != ma || d.ver != 1 || d.tra != nil || d.hong == nil || !d.hong.Equal(dongHoThu()) || strings.Contains(d.meta, "needsRefund") {
			t.Errorf("%s: payment %+v", cong, d)
		}
		if st := k.trangThaiDon(dons); st != "CANCELLED,CANCELLED,CANCELLED" {
			t.Errorf("%s: đơn %s", cong, st)
		}
		if n := k.dem(`SELECT count(*) FROM trading.order_status_histories WHERE order_id = ANY($1) AND reason = $2`, dons, "Payment failed: code="+ma); n != 2 {
			t.Errorf("%s: %d dòng lịch sử, muốn 2 (đơn đã huỷ không đụng)", cong, n)
		}
	}
}

func TestWebhook_TuChoi(t *testing.T) {
	k := moKho(t)
	w := k.webhook(nil)
	for _, cong := range baCong {
		pay, dons := k.nhom(cong, "PENDING", `null`, "PENDING")
		xuLy(t, w, cong, ipn(t, cong, pay, "249999", "x", true), TraLoi{"04", "Amount mismatch"})
		xuLy(t, w, cong, ipn(t, cong, uuid.New(), "250000", "x", true), TraLoi{"01", "Payment not found"})
		if d := k.docPay(pay); d.st != "PENDING" || d.ver != 0 || k.trangThaiDon(dons) != "PENDING" {
			t.Errorf("%s: từ chối mà vẫn ghi: %+v", cong, d)
		}
		for _, st := range []string{"COMPLETED", "REFUNDED"} {
			daXong, _ := k.nhom(cong, st, `null`, "PAID")
			xuLy(t, w, cong, ipn(t, cong, daXong, "250000", "x", true), traDaXuLy)
		}
		dong, _ := k.nhom(cong, "EXPIRED", `null`, "CANCELLED")
		xuLy(t, w, cong, ipn(t, cong, dong, "250000", "x", false), traDaXuLy) // thất bại muộn: không có tiền để hoàn
		if d := k.docPay(dong); d.ver != 0 {
			t.Errorf("%s: IPN thất bại đụng payment đã đóng: %+v", cong, d)
		}
	}
	if n := k.dem(`SELECT count(*) FROM trading.payment_transactions`); n != 0 {
		t.Errorf("%d dòng giao dịch, muốn 0", n)
	}
}

func TestWebhook_NhomRong(t *testing.T) {
	k := moKho(t)
	pay, _ := k.nhom("VNPAY", "PENDING", `null`)
	xuLy(t, k.webhook(nil), "VNPAY", ipn(t, "VNPAY", pay, "250000", "x", true), traLoiTrong)
	if d := k.docPay(pay); d.st != "FAILED" || d.maLoi != "NO_ORDERS_FOUND" || d.ver != 0 || d.hong == nil {
		t.Errorf("payment %+v", d)
	}
}

// Postgres nhận uuid có ngoặc, hoa hay không gạch, nhưng không nhận "urn:uuid:".
func TestPaymentCuaIPN(t *testing.T) {
	const id = "01900000-0000-7000-8000-000000d01001"
	for s, nhan := range map[string]bool{id: true, strings.ToUpper(id): true, strings.ReplaceAll(id, "-", ""): true, "{" + id + "}": true,
		"urn:uuid:" + id: false, " " + id: false, "": false} {
		co, err := paymentCuaIPN(jsbody.Chuoi(s))
		if (err == nil) != nhan || nhan && co.String() != id {
			t.Errorf("%q: = %v, %v; muốn nhận %v", s, co, err, nhan)
		}
	}
	if _, err := paymentCuaIPN(jsbody.So(5)); err == nil {
		t.Error("số: muốn lỗi")
	}
}

// Sai chữ ký: trả lời ngay, không chạm DB (pool đã đóng).
func TestWebhook_SaiChuKy_KhongDocDB(t *testing.T) {
	k := moKho(t)
	w := k.webhook(nil)
	k.pool.Close()
	for _, cong := range baCong {
		than := ipn(t, cong, uuid.New(), "250000", "x", true)
		hong, err := jsbody.Parse(bytes.Replace(than.JSON(), []byte("250000"), []byte("250001"), 1))
		if err != nil {
			t.Fatal(err)
		}
		xuLy(t, w, cong, hong, TraLoi{"97", "Invalid signature"})
	}
}

func TestWebhook_Trung(t *testing.T) {
	k := moKho(t)
	w := k.webhook(nil)
	pay, dons := k.nhom("VNPAY", "PENDING", `null`, "PENDING", "PENDING")
	than := ipn(t, "VNPAY", pay, "250000", "GD", true)
	tra := make([]TraLoi, 20)
	// Giữ dòng payment tới khi các lượt đã đọc PENDING và cùng chờ ghi. Ghi
	// giao dịch trước payment như Nest thì chúng deadlock ở đây: khoá ngoại giữ
	// KEY SHARE, rồi UPDATE provider_txn_id (cột unique) đòi khoá độc quyền.
	giu, err := k.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := giu.Exec(context.Background(), `SELECT 1 FROM trading.payments WHERE id = $1 FOR UPDATE`, pay); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range tra {
		wg.Go(func() {
			var err error
			if tra[i], err = w.XuLy(context.Background(), "VNPAY", than); err != nil {
				t.Errorf("lượt %d: %v", i, err)
			}
		})
	}
	k.choKhoa(4)
	if err := giu.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	xong := 0
	for _, r := range tra {
		switch r {
		case traXong:
			xong++
		case traDaXuLy, traHetHan:
		default:
			t.Errorf("trả lời lạ %+v", r)
		}
	}
	if xong != 1 {
		t.Errorf("%d lượt báo Success, muốn 1", xong)
	}
	xuLy(t, w, "VNPAY", than, traDaXuLy)
	if n := k.dem(`SELECT count(*) FROM trading.payment_transactions`); n != 1 {
		t.Errorf("%d dòng WEBHOOK, muốn 1", n)
	}
	if n := k.dem(`SELECT count(*) FROM trading.order_status_histories WHERE order_id = ANY($1)`, dons); n != 2 {
		t.Errorf("%d dòng lịch sử, muốn 2", n)
	}
}

func demMuon(t *testing.T, reg *prometheus.Registry, cong, lyDo string) float64 {
	t.Helper()
	ds, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.GetName() != "payment_late_success_total" {
			continue
		}
		for _, m := range d.GetMetric() {
			nhan := map[string]string{}
			for _, l := range m.GetLabel() {
				nhan[l.GetName()] = l.GetValue()
			}
			if nhan["provider"] == cong && nhan["reason"] == lyDo {
				return m.GetCounter().GetValue()
			}
		}
	}
	return 0
}

// Tiền đã thu mà đơn hay payment đã đóng: luôn còn dấu để hoàn (spec §5.2).
func TestWebhook_ThanhCongMuon(t *testing.T) {
	k, reg := moKho(t), prometheus.NewRegistry()
	w := k.webhook(reg)
	for i, c := range []struct{ st, meta, muonMeta, lyDo string }{
		{"EXPIRED", `{"returnUrl":"u","needsRefund":false}`, `{"returnUrl": "u", "needsRefund": true}`, "payment_expired"},
		{"FAILED", `null`, `{"needsRefund": true}`, "payment_failed"},
		{"FAILED", `[1]`, `{"needsRefund": true}`, "payment_failed"},
	} {
		pay, dons := k.nhom("MOMO", c.st, c.meta, "CANCELLED")
		maGD := fmt.Sprintf("M-%d", i)
		// Số tiền cổng báo khác payment vẫn ghi nguyên số cổng báo.
		xuLy(t, w, "MOMO", ipn(t, "MOMO", pay, "123", maGD, true), traDaXuLy)
		if d := k.docPay(pay); d.st != c.st || d.meta != c.muonMeta || d.ver != 1 || d.maGD != "-" {
			t.Errorf("%s: payment %+v, muốn metadata %s", c.st, d, c.muonMeta)
		}
		if n := k.dem(`SELECT count(*) FROM trading.payment_transactions WHERE payment_id = $1 AND status = 'SUCCESS' AND amount = 123 AND provider_ref = $2`, pay, maGD); n != 1 {
			t.Errorf("%s: %d dòng WEBHOOK", c.st, n)
		}
		if st := k.trangThaiDon(dons); st != "CANCELLED" {
			t.Errorf("đơn %s", st)
		}
	}
	if a, b := demMuon(t, reg, "MOMO", "payment_expired"), demMuon(t, reg, "MOMO", "payment_failed"); a != 1 || b != 2 {
		t.Errorf("metric: expired %v, failed %v", a, b)
	}

	// Payment còn PENDING mà một đơn đã bị huỷ: thu đủ, đơn còn lại PAID, gắn cờ.
	pay, dons := k.nhom("VNPAY", "PENDING", `{"a":1.0}`, "CANCELLED", "PENDING")
	xuLy(t, w, "VNPAY", ipn(t, "VNPAY", pay, "250000", "V", true), traXong)
	if d := k.docPay(pay); d.st != "COMPLETED" || d.meta != `{"a": 1, "needsRefund": true}` {
		t.Errorf("payment %+v", d)
	}
	if st := k.trangThaiDon(dons); st != "CANCELLED,PAID" {
		t.Errorf("đơn %s", st)
	}
	if v := demMuon(t, reg, "VNPAY", "order_not_pending"); v != 1 {
		t.Errorf("metric order_not_pending = %v", v)
	}
}

// Cron đóng payment đúng lúc webhook đang xử lý (spec §5.10 (a)).
func TestWebhook_DuaVoiHetHan(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	w := k.webhook(nil)
	for _, c := range []struct {
		thanhCong bool
		muon      TraLoi
		ver, gd   int
	}{{true, traDaXuLy, 2, 1}, {false, traHetHan, 1, 0}} {
		pay, _ := k.nhom("VNPAY", "PENDING", `null`, "PENDING")
		tx, err := k.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE trading.payments SET status = 'EXPIRED', version = version + 1 WHERE id = $1`, pay); err != nil {
			t.Fatal(err)
		}
		type kq struct {
			r   TraLoi
			err error
		}
		xong := make(chan kq, 1)
		go func() {
			r, err := w.XuLy(ctx, "VNPAY", ipn(t, "VNPAY", pay, "250000", "D-"+pay.String(), c.thanhCong))
			xong <- kq{r, err}
		}()
		k.choKhoa(1)
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if r := <-xong; r.err != nil || r.r != c.muon {
			t.Errorf("thành công %v: = %+v, %v; muốn %+v", c.thanhCong, r.r, r.err, c.muon)
		}
		d := k.docPay(pay)
		if d.st != "EXPIRED" || d.ver != c.ver || strings.Contains(d.meta, `"needsRefund": true`) != c.thanhCong {
			t.Errorf("thành công %v: payment %+v", c.thanhCong, d)
		}
		if n := k.dem(`SELECT count(*) FROM trading.payment_transactions WHERE payment_id = $1`, pay); n != c.gd {
			t.Errorf("thành công %v: %d dòng giao dịch, muốn %d", c.thanhCong, n, c.gd)
		}
	}
}

// ── HTTP ────────────────────────────────────────────────────────────────────

func (k *kho) mayChu(env string) http.Handler {
	k.t.Helper()
	rdb := testredis.DB15(k.t)
	m := &Module{h: &handler{wh: k.webhook(nil), log: logRong}, env: env,
		guards: guard.Set{Limiter: ratelimit.New(rdb, 1000, time.Minute, logRong, dongHoThu)}}
	r := chi.NewRouter()
	r.Use(jsbody.Middleware(logRong))
	r.Route("/api/v1", m.mountWebhook)
	return r
}

func TestWebhook_HTTP(t *testing.T) {
	k := moKho(t)
	h := k.mayChu("development")
	goi := func(ctx context.Context, method, path, than string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/webhooks/"+path, strings.NewReader(than))
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	muon := func(ten string, rec *httptest.ResponseRecorder, st int, than string) {
		t.Helper()
		if rec.Code != st || rec.Body.String() != than {
			t.Errorf("%s: %d %q, muốn %d %q", ten, rec.Code, rec.Body, st, than)
		}
	}
	ctx := context.Background()
	muon("vnpay không tham số", goi(ctx, "GET", "vnpay/ipn", ""), 200, `{"RspCode":"97","Message":"Invalid signature"}`)
	muon("vnpay tiền hỏng", goi(ctx, "GET", "vnpay/ipn?vnp_Amount=abc", ""), 200, `{"RspCode":"99","Message":"Internal error"}`)
	muon("mock thân rỗng", goi(ctx, "POST", "mock/ipn", `{}`), 200, `{"RspCode":"97","Message":"Invalid signature"}`)
	muon("momo sai chữ ký", goi(ctx, "POST", "momo/ipn", `{}`), 204, ``)
	if rec := goi(ctx, "POST", "momo/ipn", `{"amount":null}`); rec.Code != 500 { // Decimal('') ném
		t.Errorf("momo tiền null: %d", rec.Code)
	}

	// Cổng ngắt kết nối giữa chừng: vẫn ghi trọn.
	pay, dons := k.nhom("MOMO", "PENDING", `null`, "PENDING")
	huy, cancel := context.WithCancel(ctx)
	cancel()
	muon("momo client ngắt", goi(huy, "POST", "momo/ipn", string(ipn(t, "MOMO", pay, "250000", "N", true).JSON())), 204, ``)
	if d := k.docPay(pay); d.st != "COMPLETED" || k.trangThaiDon(dons) != "PAID" {
		t.Errorf("client ngắt: payment %+v", d)
	}
}

func TestMock_Production_404(t *testing.T) {
	k := moKho(t)
	h := k.mayChu("production")
	for path, muon := range map[string]int{"mock/ipn": 404, "momo/ipn": 204} {
		req := httptest.NewRequest("POST", "/api/v1/webhooks/"+path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != muon {
			t.Errorf("%s ở production: %d, muốn %d", path, rec.Code, muon)
		}
	}
}
