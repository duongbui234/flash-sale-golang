package refund

// Vòng đời yêu cầu hoàn trên Postgres THẬT; skip khi -short. Phần hoàn tiền là bản giả;
// chạy cả payment.HoanTien thật ở cmd/api/hoan_xuyen_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

var logRong = slog.New(slog.DiscardHandler)

type hoanGia struct {
	mu     sync.Mutex
	loi    error
	daHoan bool
	lenh   []payment.LenhHoan
	donID  string
}

func (h *hoanGia) Hoan(_ context.Context, l payment.LenhHoan) (*payment.KetQuaHoan, error) {
	h.lenh = append(h.lenh, l)
	ma := "HOAN-1"
	return &payment.KetQuaHoan{Success: true, RefundTransactionID: uuid.New(), ProviderRefundID: &ma, Amount: "70000.5"}, h.loi
}

func (h *hoanGia) DonDaHoan(_ context.Context, _ uuid.UUID, donID string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.donID = donID
	return h.daHoan, nil
}

type khoGhi struct {
	*kho
	g          *ghi
	hoan       *hoanGia
	mua, admin uuid.UUID
}

func moKhoGhi(t *testing.T) *khoGhi {
	k := &khoGhi{kho: moKho(t), hoan: &hoanGia{}}
	k.mua, k.admin = k.nguoi(), k.nguoi()
	k.g = &ghi{pool: k.pool, q: tradingdb.New(k.pool), hoan: k.hoan, au: audit.New(k.pool, dongHoThu, logRong), han: pg.HanTxTheoEnv("test"), now: dongHoThu, log: logRong}
	return k
}

// donTuy là đơn DELIVERED giao đúng 7 ngày trước (còn hạn), thuộc một nhóm có payment
// COMPLETED của người mua, trừ khi sua đổi.
type donTuy struct {
	st       string
	giao     *time.Time
	khongNh  bool
	pay      string // "" ⇒ không có payment
	payNguoi uuid.UUID
}

func (k *khoGhi) don(sua func(*donTuy)) (don, pay uuid.UUID) {
	k.t.Helper()
	giao := dongHoThu().Add(-7 * 24 * time.Hour)
	o := donTuy{st: "DELIVERED", giao: &giao, pay: "COMPLETED", payNguoi: k.mua}
	if sua != nil {
		sua(&o)
	}
	don, pay = uuid.New(), uuid.New()
	nhom := uuid.New()
	var n *uuid.UUID
	if !o.khongNh {
		n = &nhom
	}
	k.chay(`INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, delivered_at, created_at, updated_at)
		VALUES ($1, $1::uuid::text, $2, $3, $4, 'S', 1, 70000.5, '{}', $5::text::trading."OrderStatus", $6, now(), now())`, don, n, k.mua, k.shop, o.st, o.giao)
	if o.pay != "" {
		k.chay(`INSERT INTO trading.payments (id, group_id, user_id, amount, provider, provider_txn_id, status, expired_at, updated_at)
			VALUES ($1, $2, $3, 70000.5, 'MOCK', $1::uuid::text, $4::text::trading."PaymentStatus", now(), now())`, pay, nhom, o.payNguoi, o.pay)
	}
	return don, pay
}

func (k *khoGhi) ycCua(don uuid.UUID, pay *uuid.UUID, st string) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, status, payment_id) VALUES ($1, $2, $3, 'OTHER', 'Áo rách', $4::text::trading."RefundRequestStatus", $5)`,
		id, don, k.mua, st, pay)
	return id
}

func (k *khoGhi) chuoi(sql string, args ...any) (s string) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func (k *khoGhi) audit() string {
	k.t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	if err := k.g.au.Cho(ctx); err != nil {
		k.t.Fatal(err)
	}
	return k.chuoi(`SELECT coalesce(string_agg(concat_ws(' ', action, entity_type, entity_id, user_id, coalesce(old_value::text, '-'), new_value, nullif(ip_address, '')), '|' ORDER BY created_at, id), '') FROM platform.audit_logs`)
}

var yeuCauThu = yeuCauMoi{ReasonCode: "DAMAGED", ReasonText: "Áo rách vai", EvidenceURLs: []string{"https://a.vn/1.png"}}

func (k *khoGhi) tao(uid uuid.UUID, don string) (*YeuCau, error) {
	return k.g.Tao(context.Background(), uid, don, yeuCauThu, audit.Nguon{IP: "1.1.1.1"})
}

func TestTaoYeuCau_ThuTuLoi(t *testing.T) {
	k := moKhoGhi(t)
	muon := func(ten string, err error, st int, msg string) { t.Helper(); muonLoi(t, ten, err, st, msg) }
	_, err := k.tao(k.mua, uuid.NewString())
	muon("đơn lạ", err, 404, "Order not found")
	xau, _ := k.don(func(d *donTuy) { d.st, d.pay = "SHIPPED", "" })
	_, err = k.tao(k.admin, xau.String())
	muon("đơn người khác", err, 403, "Not your order")
	k.chay(`UPDATE trading.orders SET user_id = NULL WHERE id = $1`, xau)
	_, err = k.tao(k.mua, xau.String())
	muon("đơn không người mua", err, 403, "Not your order")

	quaHan := dongHoThu().Add(-7*24*time.Hour - time.Millisecond)
	for _, c := range []struct {
		ten string
		sua func(*donTuy)
		msg string
	}{
		{"chưa giao", func(d *donTuy) { d.st, d.giao, d.pay = "SHIPPED", nil, "" }, "Order chưa giao hoặc không đủ điều kiện hoàn tiền"},
		{"đã huỷ", func(d *donTuy) { d.st = "CANCELLED" }, "Order chưa giao hoặc không đủ điều kiện hoàn tiền"},
		{"thiếu ngày giao", func(d *donTuy) { d.giao, d.pay = nil, "" }, "Order thiếu thông tin deliveredAt"},
		{"quá 7 ngày 1 ms", func(d *donTuy) { d.giao, d.pay = &quaHan, "" }, "Quá 7 ngày kể từ khi nhận hàng, không thể hoàn tiền"},
		{"không nhóm", func(d *donTuy) { d.khongNh = true }, "Đơn hàng chưa thanh toán hoặc không tìm thấy payment"},
		{"payment của người khác", func(d *donTuy) { d.payNguoi = k.admin }, "Đơn hàng chưa thanh toán hoặc không tìm thấy payment"},
		{"payment đã hoàn", func(d *donTuy) { d.pay = "REFUNDED" }, "Payment chưa hoàn tất"},
	} {
		don, _ := k.don(c.sua)
		_, err := k.tao(k.mua, don.String())
		muon(c.ten, err, 409, c.msg)
	}
	don, pay := k.don(nil)
	k.ycCua(don, &pay, "REJECTED")
	k.hoan.daHoan = true
	_, err = k.tao(k.mua, don.String())
	muon("đơn đã hoàn", err, 409, "Payment group đã được hoàn tiền")
	k.hoan.daHoan = false
	for _, st := range []string{"PENDING", "APPROVED", "REJECTED"} {
		don, pay := k.don(nil)
		k.ycCua(don, &pay, st)
		_, err = k.tao(k.mua, don.String())
		muon("đã có yêu cầu "+st, err, 409, "Đơn này đã có yêu cầu hoàn tiền hoặc đã xử lý hoàn tiền")
	}
	if a := k.audit(); a != "" {
		t.Errorf("audit của các lượt lỗi: %s", a)
	}
}

func TestTaoYeuCau_Xong(t *testing.T) {
	k := moKhoGhi(t)
	don, pay := k.don(func(d *donTuy) { d.st = "COMPLETED" })
	k.ycCua(don, &pay, "CANCELLED") // đã rút trước đó: tạo lại được
	hoa := strings.ToUpper(don.String())
	y, err := k.tao(k.mua, hoa)
	if err != nil {
		t.Fatal(err)
	}
	if y.OrderID != don || y.UserID != k.mua || y.Status != "PENDING" || *y.PaymentID != pay || y.ReasonCode != "DAMAGED" || y.ReasonText != "Áo rách vai" ||
		len(y.EvidenceURLs) != 1 || y.RefundedAmount != nil || y.ProcessedAt != nil || !y.CreatedAt.Time().Equal(dongHoThu()) {
		t.Errorf("%+v", y)
	}
	if k.hoan.donID != hoa {
		t.Errorf("DonDaHoan nhận %q, muốn đúng chữ khách gửi", k.hoan.donID)
	}
	if a, muon := k.audit(), fmt.Sprintf(`refund.requested RefundRequest %s %s - {"orderId": "%s", "reasonCode": "DAMAGED"} 1.1.1.1`, y.ID, k.mua, hoa); a != muon {
		t.Errorf("audit\n co   %s\n muốn %s", a, muon)
	}
}

// Bấm hai lần: đúng một yêu cầu; người thua 409, hay 500 khi đua tới tận index.
func TestTaoYeuCau_HaiLanCungLuc(t *testing.T) {
	k := moKhoGhi(t)
	for vong := range 20 {
		don, _ := k.don(nil)
		loi := make([]error, 2)
		var wg sync.WaitGroup
		for i := range loi {
			wg.Go(func() { _, loi[i] = k.tao(k.mua, don.String()) })
		}
		wg.Wait()
		if (loi[0] == nil) == (loi[1] == nil) {
			t.Fatalf("vòng %d: %v", vong, loi)
		}
		if n := k.chuoi(`SELECT count(*)::text FROM trading.refund_requests WHERE order_id = $1`, don); n != "1" {
			t.Fatalf("vòng %d: %s yêu cầu", vong, n)
		}
	}
}

func TestHuyYeuCau(t *testing.T) {
	k, ctx := moKhoGhi(t), context.Background()
	huy := func(uid uuid.UUID, id string) (*YeuCau, error) { return k.g.Huy(ctx, uid, id, audit.Nguon{}) }
	const daXuLy = "Yêu cầu không tồn tại hoặc đã được xử lý"

	daHuy, pay := k.don(func(d *donTuy) { d.st = "CANCELLED" })
	khoa := k.ycCua(daHuy, &pay, "PENDING")
	_, err := huy(k.mua, khoa.String())
	muonLoi(t, "đơn đã huỷ", err, 409, "Yêu cầu hoàn của đơn đã huỷ đang chờ admin xử lý, không thể huỷ")
	if ma := httpx.ThanLoiTu(err).Code; ma != "REFUND_REQUEST_LOCKED" {
		t.Errorf("code %q", ma)
	}
	_, err = huy(k.admin, khoa.String())
	muonLoi(t, "của người khác", err, 409, daXuLy) // không lộ rằng yêu cầu có thật
	_, err = huy(k.mua, uuid.NewString())
	muonLoi(t, "không có", err, 409, daXuLy)

	don, pay := k.don(nil)
	yc := k.ycCua(don, &pay, "PENDING")
	hoa := strings.ToUpper(yc.String())
	y, err := huy(k.mua, hoa)
	if err != nil || y.ID != yc || y.Status != "CANCELLED" || !y.ProcessedAt.Time().Equal(dongHoThu()) {
		t.Fatalf("%+v, %v", y, err)
	}
	if a, muon := k.audit(), fmt.Sprintf(`refund.cancelled RefundRequest %s %s {"status": "PENDING"} {"status": "CANCELLED"}`, hoa, k.mua); a != muon {
		t.Errorf("audit\n co   %s\n muốn %s", a, muon)
	}
	_, err = huy(k.mua, hoa)
	muonLoi(t, "huỷ lần hai", err, 409, daXuLy)

	// Tạo lại rồi huỷ lần nữa: unique (order_id, status) chỉ cho một dòng CANCELLED mỗi
	// đơn, nên 500 và yêu cầu kẹt PENDING (NB-154).
	lai, err := k.tao(k.mua, don.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = huy(k.mua, lai.ID.String()); httpx.ThanLoiTu(err).Status != 500 {
		t.Errorf("huỷ yêu cầu thứ hai của cùng đơn: %v, muốn 500", err)
	}
	if st := k.chuoi(`SELECT status::text FROM trading.refund_requests WHERE id = $1`, lai.ID); st != "PENDING" {
		t.Errorf("yêu cầu thứ hai: %s", st)
	}
}

func (k *khoGhi) duyet(yc string, ghiChu *string) (*YeuCau, error) {
	return k.g.Duyet(context.Background(), k.admin, yc, ghiChu, "9.9.9.9", audit.Nguon{IP: "1.1.1.1"})
}

func TestDuyet_ThuTuLoi(t *testing.T) {
	k := moKhoGhi(t)
	_, err := k.duyet(uuid.NewString(), nil)
	muonLoi(t, "không có", err, 409, "Yêu cầu không tồn tại hoặc đã được xử lý")
	quaHan, laKhac := dongHoThu().Add(-8*24*time.Hour), uuid.New()
	for _, c := range []struct {
		ten string
		sua func(*donTuy)
		st  string
		pay *uuid.UUID // nil ⇒ payment của nhóm
		msg string
	}{
		{"đã xử lý", func(d *donTuy) { d.st = "PAID" }, "REJECTED", nil, "Yêu cầu không tồn tại hoặc đã được xử lý"},
		{"quá hạn", func(d *donTuy) { d.giao, d.pay = &quaHan, "" }, "PENDING", nil, "Quá 7 ngày kể từ khi nhận hàng, không thể hoàn tiền"},
		{"không payment", func(d *donTuy) { d.pay = "" }, "PENDING", nil, "Payment không còn hợp lệ để hoàn tiền"},
		{"payment khác", func(d *donTuy) { d.pay = "REFUNDED" }, "PENDING", &laKhac, "Payment không còn hợp lệ để hoàn tiền"},
		{"đã hoàn hết", func(d *donTuy) { d.st, d.pay = "CANCELLED", "REFUNDED" }, "PENDING", nil, "Payment group đã được hoàn tiền"},
		{"đơn huỷ, payment hết hạn", func(d *donTuy) { d.st, d.pay = "CANCELLED", "EXPIRED" }, "PENDING", nil, "Payment chưa hoàn tất"},
	} {
		don, pay := k.don(c.sua)
		p := &pay
		if c.pay != nil {
			p = c.pay
		}
		_, err := k.duyet(k.ycCua(don, p, c.st).String(), nil)
		muonLoi(t, c.ten, err, 409, c.msg)
	}
	if len(k.hoan.lenh) != 0 {
		t.Errorf("đã gọi hoàn tiền: %+v", k.hoan.lenh)
	}
}

func TestDuyet_Xong(t *testing.T) {
	k := moKhoGhi(t)
	quaHan := dongHoThu().Add(-90 * 24 * time.Hour)
	for i, c := range []struct {
		st     string
		giao   *time.Time
		ghiChu *string
	}{{"DELIVERED", nil, nil}, {"CANCELLED", &quaHan, new(string)}} { // đơn huỷ: không hạn 7 ngày
		don, pay := k.don(func(d *donTuy) {
			d.st = c.st
			if c.giao != nil {
				d.giao = c.giao
			}
		})
		yc := k.ycCua(don, &pay, "PENDING")
		hoa := strings.ToUpper(yc.String())
		y, err := k.duyet(hoa, c.ghiChu)
		if err != nil {
			t.Fatalf("%s: %v", c.st, err)
		}
		if y.Status != "APPROVED" || *y.RefundedAmount != "70000.5" || *y.ProviderRefundID != "HOAN-1" || (y.AdminNote == nil) != (c.ghiChu == nil) || !y.ProcessedAt.Time().Equal(dongHoThu()) {
			t.Errorf("%s: %+v", c.st, y)
		}
		l := k.hoan.lenh[i]
		if l.PaymentID != pay.String() || *l.DonDich != don || l.YeuCauID != hoa || l.IP != "9.9.9.9" || l.NguoiGoi != k.admin.String() || l.LyDo.ChuoiUTF8() != "Refund request approved ("+hoa+"): Áo rách" {
			t.Errorf("%s: lệnh hoàn %+v", c.st, l)
		}
		if co, muon := k.chuoi(`SELECT concat_ws(' ', aggregate_type, payload) FROM platform.outbox_events WHERE event_type = 'refund.approved' AND aggregate_id = $1`, hoa),
			fmt.Sprintf(`RefundRequest {"amount": "70000.5", "buyerId": "%s", "orderId": "%s", "paymentId": "%s", "refundRequestId": "%s"}`, k.mua, don, pay, hoa); co != muon {
			t.Errorf("%s: outbox\n co   %s\n muốn %s", c.st, co, muon)
		}
		if a, muon := k.audit(), fmt.Sprintf(`refund.approved RefundRequest %s %s {"status": "PENDING"} {"amount": "70000.5", "status": "APPROVED"} 1.1.1.1`, hoa, k.admin); !strings.HasSuffix(a, muon) {
			t.Errorf("%s: audit\n co   %s\n muốn %s", c.st, a, muon)
		}
	}
}

// Cổng từ chối hay không rõ kết quả: yêu cầu còn PENDING để duyệt lại, không sự kiện,
// không audit.
func TestDuyet_CongLoi_GiuPending(t *testing.T) {
	k := moKhoGhi(t)
	don, pay := k.don(nil)
	yc := k.ycCua(don, &pay, "PENDING")
	k.hoan.loi = errors.New("cổng lỗi")
	if _, err := k.duyet(yc.String(), nil); !errors.Is(err, k.hoan.loi) {
		t.Errorf("lỗi %v", err)
	}
	if co := k.chuoi(`SELECT concat_ws(' ', status, (SELECT count(*) FROM platform.outbox_events)) FROM trading.refund_requests WHERE id = $1`, yc); co != "PENDING 0" || k.audit() != "" {
		t.Errorf("sau khi cổng lỗi: %s", co)
	}
}

// Tiền đã hoàn mà không ghi được APPROVED (ở đây: đơn đã có một yêu cầu APPROVED, unique
// (order_id, status)): 500, yêu cầu còn PENDING, và phải có dấu trong log (NB-157).
func TestDuyet_GhiHong_CoLog(t *testing.T) {
	k := moKhoGhi(t)
	var log bytes.Buffer
	k.g.log = slog.New(slog.NewTextHandler(&log, nil))
	don, pay := k.don(nil)
	k.ycCua(don, &pay, "APPROVED")
	yc := k.ycCua(don, &pay, "PENDING")
	if _, err := k.duyet(yc.String(), nil); httpx.ThanLoiTu(err).Status != 500 || len(k.hoan.lenh) != 1 {
		t.Errorf("%v, hoàn tiền bị gọi %d lần", err, len(k.hoan.lenh))
	}
	if st := k.chuoi(`SELECT status::text FROM trading.refund_requests WHERE id = $1`, yc); st != "PENDING" || k.audit() != "" {
		t.Errorf("yêu cầu %s", st)
	}
	if s := log.String(); !strings.Contains(s, "Refund paid but request not marked APPROVED") || !strings.Contains(s, yc.String()) {
		t.Errorf("log: %s", s)
	}
}

func TestTuChoi(t *testing.T) {
	k, ctx := moKhoGhi(t), context.Background()
	don, pay := k.don(nil)
	yc := strings.ToUpper(k.ycCua(don, &pay, "PENDING").String())
	tuChoi := func() (*YeuCau, error) {
		return k.g.TuChoi(ctx, k.admin, yc, jsbody.Chuoi("Không đủ bằng chứng"), audit.Nguon{})
	}
	y, err := tuChoi()
	if err != nil || y.Status != "REJECTED" || *y.AdminNote != "Không đủ bằng chứng" || y.RefundedAmount != nil || !y.ProcessedAt.Time().Equal(dongHoThu()) {
		t.Fatalf("%+v, %v", y, err)
	}
	_, err = tuChoi()
	muonLoi(t, "từ chối lần hai", err, 409, "Yêu cầu không tồn tại hoặc đã được xử lý")
	if co, muon := k.chuoi(`SELECT string_agg(concat_ws(' ', aggregate_type, aggregate_id, event_type, payload), '|') FROM platform.outbox_events`),
		fmt.Sprintf(`RefundRequest %s refund.rejected {"reason": "Không đủ bằng chứng", "buyerId": "%s", "orderId": "%s", "refundRequestId": "%s"}`, yc, k.mua, don, yc); co != muon {
		t.Errorf("outbox\n co   %s\n muốn %s", co, muon)
	}
	if a, muon := k.audit(), fmt.Sprintf(`refund.rejected RefundRequest %s %s {"status": "PENDING"} {"status": "REJECTED"}`, yc, k.admin); a != muon {
		t.Errorf("audit\n co   %s\n muốn %s", a, muon)
	}
}

// ── HTTP ────────────────────────────────────────────────────────────────────

func TestYeuCau_HTTP(t *testing.T) {
	k, ctx := moKhoGhi(t), context.Background()
	rdb, quyen := testredis.DB15(t), &quyenGhi{}
	phien := func(uid uuid.UUID, sid string, tuoi time.Duration) string {
		if err := testauth.SeedSession(ctx, rdb, sid, uid.String(), "USER", dongHoThu().Add(-tuoi), time.Minute); err != nil {
			t.Fatal(err)
		}
		tok, err := testauth.MintAccess(secretThu, uid.String(), "USER", sid, dongHoThu(), 5*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	mua, admin, cu := phien(k.mua, "s-mua", 0), phien(k.admin, "s-admin", 0), phien(k.admin, "s-cu", 16*time.Minute)
	g := guard.Set{Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretThu}, rdb, dongHoThu), Limiter: ratelimit.New(rdb, 1000, time.Minute, logRong, dongHoThu), Quyen: quyen}
	idem := idempotency.New(idempotency.Deps{Pool: k.pool, Han: pg.HanTxTheoEnv("test"), Logger: logRong, Now: dongHoThu})
	m := New(Deps{DB: k.pool, Guards: g, Env: "test", Idem: idem, Audit: k.g.au, Now: dongHoThu, Logger: logRong})
	m.h.ghi.(*ghi).hoan = k.hoan
	r := chi.NewRouter()
	r.Use(jsbody.Middleware(logRong))
	r.Route("/api/v1", m.Mount)
	goi := func(ctx context.Context, tok, method, path, than, khoa string) (ma string, body []byte) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, strings.NewReader(than))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Cookie", "XSRF-TOKEN=abc")
		req.Header.Set("X-XSRF-TOKEN", "abc")
		if khoa != "" {
			req.Header.Set("Idempotency-Key", khoa)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		body, _ = io.ReadAll(rec.Body)
		var tv struct{ Code string }
		_ = json.Unmarshal(body, &tv)
		return strings.TrimSpace(fmt.Sprintf("%d %s", rec.Code, tv.Code)), body
	}

	// Mỗi route: quyền trước phiên cũ, thân sai trước id rác.
	don, _ := k.don(nil)
	for _, c := range []struct {
		method, path, than string
		quyen              authz.Permission
	}{
		{"POST", "/orders/%s/refund-request", `{"reasonCode":"OTHER","reasonText":"lý do đủ dài"}`, authz.OrderUpdate},
		{"PATCH", "/refund-requests/%s/cancel", ``, authz.OrderUpdate},
		{"PATCH", "/admin/refund-requests/%s/approve", `{}`, authz.RefundManage},
		{"PATCH", "/admin/refund-requests/%s/reject", `{"adminNote":"ghi chú đủ dài"}`, authz.RefundManage},
	} {
		quyen.hoi = nil
		if co, _ := goi(ctx, cu, c.method, fmt.Sprintf(c.path, "rac"), `{"la":1}`, "k"); co != "401 UNAUTHORIZED" || len(quyen.hoi) != 1 || quyen.hoi[0] != c.quyen {
			t.Errorf("%s %s phiên cũ: %s, quyền %v", c.method, c.path, co, quyen.hoi)
		}
		if co, _ := goi(ctx, admin, c.method, fmt.Sprintf(c.path, "rac"), c.than, uuid.NewString()); co != "400 BAD_REQUEST" {
			t.Errorf("%s %s id rác: %s", c.method, c.path, co)
		}
		if c.than != "" {
			if co, _ := goi(ctx, admin, c.method, fmt.Sprintf(c.path, "rac"), `{"la":1}`, uuid.NewString()); co != "400 VALIDATION_FAILED" {
				t.Errorf("%s %s thân sai và id rác: %s", c.method, c.path, co)
			}
		}
	}

	// Client ngắt giữa chừng: tạo và duyệt vẫn chạy trọn.
	ngat, cancel := context.WithCancel(ctx)
	cancel()
	co, body := goi(ngat, mua, "POST", "/orders/"+don.String()+"/refund-request", `{"reasonCode":"OTHER","reasonText":"lý do đủ dài"}`, "")
	var tv struct{ Data YeuCau }
	if err := json.Unmarshal(body, &tv); co != "201" || err != nil {
		t.Fatalf("tạo: %s %s", co, body)
	}
	duyet := "/admin/refund-requests/" + tv.Data.ID.String() + "/approve"
	if co, _ := goi(ctx, admin, "PATCH", duyet, `{}`, ""); co != "400 IDEMPOTENCY_KEY_MISSING" {
		t.Errorf("duyệt thiếu khoá: %s", co)
	}
	co, dau := goi(ngat, admin, "PATCH", duyet, `{"adminNote":"ok"}`, "khoa-duyet")
	if co != "200" || !strings.Contains(string(dau), `"providerRefundId":"HOAN-1"`) {
		t.Fatalf("duyệt: %s %s", co, dau)
	}
	if co, lai := goi(ctx, admin, "PATCH", duyet, `{"adminNote":"ok"}`, "khoa-duyet"); co != "200" || !cungJSON(t, dau, lai) {
		t.Errorf("gửi lại cùng khoá: %s\n%s\n%s", co, lai, dau)
	}
	if n := k.chuoi(`SELECT count(*)::text FROM platform.idempotency_keys WHERE endpoint = 'PATCH /api/v1/admin/refund-requests/:id/approve' AND status = 'COMPLETED'`); n != "1" || len(k.hoan.lenh) != 1 {
		t.Errorf("%s khoá COMPLETED, hoàn tiền bị gọi %d lần", n, len(k.hoan.lenh))
	}
	for i := range 4 { // hai lượt có khoá và một lượt thiếu khoá đã tính vào ngưỡng 5
		muon := "409 CONFLICT"
		if i >= 2 {
			muon = "429"
		}
		if co, _ := goi(ctx, admin, "PATCH", duyet, `{}`, uuid.NewString()); !strings.HasPrefix(co, muon) {
			t.Errorf("lượt %d: %s, muốn %s", i+4, co, muon)
		}
	}
}

func cungJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		t.Fatalf("thân không phải JSON: %s %s", a, b)
	}
	return fmt.Sprint(x) == fmt.Sprint(y)
}
