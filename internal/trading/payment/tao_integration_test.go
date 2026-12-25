package payment

// Tạo payment trên Postgres THẬT; skip khi -short. MoMo là máy chủ cục bộ.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/idempotency"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const traVeThu = "http://localhost:3000/tra?x=1"

// donTuy là một đơn PENDING 100000 VND tạo 5 phút trước, trừ khi sua đổi.
type donTuy struct {
	st, tien, te, so string
	tao              time.Time
}

func (k *kho) don(nhom, mua uuid.UUID, sua func(*donTuy)) uuid.UUID {
	k.t.Helper()
	o := donTuy{st: "PENDING", tien: "100000", te: "VND", tao: dongHoThu().Add(-5 * time.Minute)}
	if sua != nil {
		sua(&o)
	}
	chu, shop, id := k.nguoi(), uuid.New(), uuid.New()
	if o.so == "" {
		o.so = "ORD-" + id.String()
	}
	k.chay(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'S', now())`, shop, chu)
	k.chay(`INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, currency_code, shipping_address, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'S', 1, $6::text::numeric, $7, '{}', $8::text::trading."OrderStatus", $9, $9)`, id, o.so, nhom, mua, shop, o.tien, o.te, o.st, o.tao)
	return id
}

// momoThu trả tra với status st; than là thân request cuối.
type momoThu struct {
	srv  *httptest.Server
	st   int
	tra  string
	than []byte
}

func moMoMoThu(t *testing.T) *momoThu {
	g := &momoThu{st: 200, tra: `{"resultCode":0,"payUrl":"https://momo.thu/pay","requestId":"RQ-1"}`}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.than, _ = io.ReadAll(r.Body)
		w.WriteHeader(g.st)
		_, _ = io.WriteString(w, g.tra)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (k *kho) deps(g *momoThu) Deps {
	d := Deps{DB: k.pool, Env: "development", Now: dongHoThu, Logger: logRong, Chuyen: order.NewChuyen(order.ChuyenDeps{Now: dongHoThu, Logger: logRong}),
		HanThanhToan: 15 * time.Minute, MockTre: time.Hour,
		VNPay: provider.VNPay{MaMay: con("THU4B3"), BiMat: bmVNPay, URL: "https://vnpay.thu/pay", Locale: "vn"},
		Mock:  provider.Mock{BiMat: bmMock, FrontendURL: "http://localhost:3000"},
		Idem:  idempotency.New(idempotency.Deps{Pool: k.pool, Han: pg.HanTxTheoEnv("development"), Logger: logRong, Now: dongHoThu})}
	if g != nil {
		d.MoMo = provider.MoMo{MaDoiTac: con("MOMOTHU"), KhoaTruyCap: con(khoaMoMo), BiMat: con(bmMoMo), Endpoint: &g.srv.URL, IPNURL: con("http://ipn"), RedirectURL: con("http://fe"),
			HTTP: g.srv.Client(), CB: breaker.New(provider.CauHinhBreaker("momo-charge", 0, 0), logRong, nil)}
	}
	return d
}

func yeuCauThu(nhom uuid.UUID, cong string) yeuCauTao {
	return yeuCauTao{GroupID: nhom.String(), Provider: cong, ReturnURL: jsbody.Chuoi(traVeThu)}
}

var khachThu = khach{IP: "10.0.0.9", UserAgent: con("UA-1")}

func (k *kho) tao(m *Module, mua, nhom uuid.UUID, cong string) (*PaymentMoi, error) {
	return m.h.tao.Tao(context.Background(), mua, yeuCauThu(nhom, cong), "khoa-idempotency", khachThu)
}

func thamSo(t *testing.T, u string) url.Values {
	t.Helper()
	x, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	return x.Query()
}

func TestTao_BaCong(t *testing.T) {
	k, g := moKho(t), moMoMoThu(t)
	m := New(k.deps(g))
	for _, cong := range baCong {
		mua, nhom := k.nguoi(), uuid.New()
		for i, tien := range []string{"100000", "50000.5", "1", "2"} {
			k.don(nhom, mua, func(o *donTuy) { o.tien, o.so = tien, fmt.Sprintf("%s-%d", cong, i) })
		}
		p, err := k.tao(m, mua, nhom, cong)
		if err != nil {
			t.Fatalf("%s: %v", cong, err)
		}
		if p.Amount != "150003.5" || p.CurrencyCode != "VND" || p.Provider != cong || !p.ExpiredAt.Time().Equal(dongHoThu().Add(10*time.Minute+30*time.Second)) {
			t.Errorf("%s: %+v", cong, p)
		}
		moTa := fmt.Sprintf("Thanh toan 4 don: %s-0, %s-1, %s-2 (+1 đơn)", cong, cong, cong)
		maGD := "-"
		switch cong {
		case "VNPAY":
			q := thamSo(t, p.PaymentURL)
			if q.Get("vnp_Amount") != "15000350" || q.Get("vnp_OrderInfo") != moTa || q.Get("vnp_IpAddr") != "10.0.0.9" || q.Get("vnp_ReturnUrl") != traVeThu ||
				q.Get("vnp_TxnRef") != p.PaymentID.String() || q.Get("vnp_CreateDate") != "20261114100405" || q.Get("vnp_ExpireDate") != "20261114101435" {
				t.Errorf("URL %s", p.PaymentURL)
			}
		case "MOMO":
			var b struct {
				OrderID, OrderInfo string
				Amount             int64
			}
			if err := json.Unmarshal(g.than, &b); err != nil || b.OrderID != p.PaymentID.String() || b.OrderInfo != moTa || b.Amount != 150004 || p.PaymentURL != "https://momo.thu/pay" {
				t.Errorf("gửi MoMo %s, URL %s", g.than, p.PaymentURL)
			}
			maGD = "RQ-1"
		case "MOCK":
			if p.PaymentURL != "http://localhost:3000/payment/mock-pending?paymentId="+p.PaymentID.String() {
				t.Errorf("URL %s", p.PaymentURL)
			}
			if maGD = k.docPay(p.PaymentID).maGD; !strings.HasPrefix(maGD, "MOCK-") || len(maGD) != 13 {
				t.Errorf("mã %q", maGD)
			}
		}
		d := k.docPay(p.PaymentID)
		if d.st != "PENDING" || d.maGD != maGD || d.ver != 0 ||
			d.meta != `{"clientIp": "10.0.0.9", "returnUrl": "`+traVeThu+`", "userAgent": "UA-1", "idempotencyKey": "khoa-idempotency"}` {
			t.Errorf("%s: payment %+v", cong, d)
		}
		var req, res string
		if err := k.pool.QueryRow(context.Background(), `SELECT raw_request::text, raw_response::text FROM trading.payment_transactions
			WHERE payment_id = $1 AND type = 'CHARGE' AND status = 'SUCCESS' AND amount = 150003.5 AND coalesce(provider_ref, '-') = $2 AND created_at = $3`,
			p.PaymentID, maGD, dongHoThu()).Scan(&req, &res); err != nil {
			t.Fatalf("%s: dòng CHARGE: %v", cong, err)
		}
		if req != `{"groupId": "`+nhom.String()+`", "provider": "`+cong+`", "returnUrl": "`+traVeThu+`"}` || strings.Contains(res, "providerTxnId") != (maGD != "-") {
			t.Errorf("%s: raw %s %s", cong, req, res)
		}
	}
	if n := k.dem(`SELECT count(*) FROM trading.payments`); n != 3 {
		t.Errorf("%d payment", n)
	}
}

// Mỗi ca vi phạm cả các luật đứng sau: lỗi đầu tiên thắng.
func TestTao_ThuTuLoi(t *testing.T) {
	k := moKho(t)
	d := k.deps(nil)
	d.Env = "production"
	m := New(d)
	quaHan := dongHoThu().Add(-order.HanGiuDon)
	mua := k.nguoi()
	for _, c := range []struct {
		ten  string
		dung func(nhom uuid.UUID)
		muon httpx.ThanLoi
	}{
		{"nhóm của người khác", func(n uuid.UUID) { k.don(n, k.nguoi(), nil) }, httpx.ThanLoi{Status: 404, Code: "GROUP_NOT_FOUND", Msg: `Không tìm thấy orders cho groupId="<nhom>"`}},
		{"đơn đã đổi trạng thái", func(n uuid.UUID) {
			k.don(n, mua, func(o *donTuy) { o.st, o.tao = "CANCELLED", quaHan })
			k.don(n, mua, func(o *donTuy) { o.te = "USD" })
		}, httpx.ThanLoi{Status: 409, Code: "ORDERS_NOT_PENDING", Msg: "1/2 orders đã thay đổi trạng thái"}},
		{"hai loại tiền", func(n uuid.UUID) {
			k.don(n, mua, func(o *donTuy) { o.te, o.tao = "USD", quaHan })
			k.don(n, mua, nil)
		}, httpx.ThanLoi{Status: 400, Code: "MIXED_CURRENCY", Msg: "Orders trong cùng group phải cùng currency", Details: []httpx.CapKV{{Key: "currencies", GiaTri: json.RawMessage(`["USD","VND"]`)}}}},
		{"MOCK ở production", func(n uuid.UUID) { k.don(n, mua, func(o *donTuy) { o.tao = quaHan }) },
			httpx.ThanLoi{Status: 403, Code: "MOCK_NOT_ALLOWED", Msg: "Mock provider không khả dụng ở production"}},
	} {
		nhom := uuid.New()
		c.dung(nhom)
		_, err := k.tao(m, mua, nhom, "MOCK")
		c.muon.Msg = strings.ReplaceAll(c.muon.Msg, "<nhom>", nhom.String())
		if co := httpx.ThanLoiTu(err); fmt.Sprintf("%+v", co) != fmt.Sprintf("%+v", c.muon) {
			t.Errorf("%s: %+v, muốn %+v", c.ten, co, c.muon)
		}
	}

	// Đơn tới hạn: không mở thanh toán, kể cả khi còn payment PENDING.
	for _, c := range []struct {
		lech time.Duration
		muon int
	}{{0, 409}, {time.Millisecond, 200}} {
		nhom := uuid.New()
		k.don(nhom, mua, nil)
		k.don(nhom, mua, func(o *donTuy) { o.tao = quaHan.Add(c.lech) })
		k.chay(`INSERT INTO trading.payments (group_id, user_id, amount, provider, expired_at, updated_at) VALUES ($1, $2, 1, 'VNPAY', now(), now())`, nhom, mua)
		_, err := k.tao(m, mua, nhom, "VNPAY")
		if co := httpx.ThanLoiTu(err); co.Status != c.muon || c.muon == 409 && (co.Code != "PAYMENT_ORDER_EXPIRED" || co.Msg != "Đơn trong nhóm đã quá hạn thanh toán") {
			t.Errorf("đơn còn %v: %+v", c.lech, co)
		}
	}

	// Payment PENDING của một cổng mà môi trường này không đăng ký.
	nhom := uuid.New()
	k.don(nhom, mua, nil)
	k.chay(`INSERT INTO trading.payments (group_id, user_id, amount, provider, expired_at, updated_at) VALUES ($1, $2, 1, 'MOCK', now(), now())`, nhom, mua)
	_, err := k.tao(m, mua, nhom, "VNPAY")
	muon := httpx.ThanLoi{Status: 400, Code: "UNSUPPORTED_PROVIDER", Msg: `Provider "MOCK" không được hỗ trợ. Available: VNPAY, MOMO`,
		Details: []httpx.CapKV{{Key: "requestedProvider", GiaTri: json.RawMessage(`"MOCK"`)}, {Key: "availableProviders", GiaTri: json.RawMessage(`["VNPAY","MOMO"]`)}}}
	if co := httpx.ThanLoiTu(err); fmt.Sprintf("%+v", co) != fmt.Sprintf("%+v", muon) {
		t.Errorf("cổng không đăng ký: %+v", co)
	}
}

func TestTao_KepHan(t *testing.T) {
	k := moKho(t)
	m := New(k.deps(nil))
	for _, c := range []struct {
		tuoi, con time.Duration
		vnp       string
	}{
		{12*time.Minute + 30*time.Second, 3 * time.Minute, "20261114100705"}, // đơn còn 3 phút
		{0, 15 * time.Minute, "20261114101905"},
		{30 * time.Second, 15 * time.Minute, "20261114101905"},
		{31 * time.Second, 14*time.Minute + 59*time.Second, "20261114101904"},
	} {
		mua, nhom := k.nguoi(), uuid.New()
		k.don(nhom, mua, func(o *donTuy) { o.tao = dongHoThu().Add(-c.tuoi) })
		k.don(nhom, mua, func(o *donTuy) { o.tao = dongHoThu() })
		p, err := k.tao(m, mua, nhom, "VNPAY")
		if err != nil {
			t.Fatal(err)
		}
		if con := p.ExpiredAt.Time().Sub(dongHoThu()); con != c.con || thamSo(t, p.PaymentURL).Get("vnp_ExpireDate") != c.vnp {
			t.Errorf("đơn tạo %v trước: hạn còn %v (muốn %v), URL %s", c.tuoi, con, c.con, p.PaymentURL)
		}
	}
}

// Còn payment PENDING: trả lại nó, URL dựng bằng cổng cũ (NB-130).
func TestTao_TraLaiPending(t *testing.T) {
	k, g := moKho(t), moMoMoThu(t)
	d := k.deps(g)
	gio := dongHoThu()
	d.Now = func() time.Time { return gio }
	m := New(d)
	mua, nhom := k.nguoi(), uuid.New()
	k.don(nhom, mua, nil)
	dau, err := k.tao(m, mua, nhom, "VNPAY")
	if err != nil {
		t.Fatal(err)
	}
	// Payment tạo trước bản sửa: hạn đã lưu vượt hạn đơn.
	k.chay(`UPDATE trading.payments SET expired_at = $2, amount = 7 WHERE id = $1`, dau.PaymentID, gio.Add(time.Hour))
	gio = gio.Add(2 * time.Minute)
	y := yeuCauThu(nhom, "MOMO")
	y.ReturnURL, y.Locale = jsbody.Chuoi("http://khac"), jsbody.Chuoi("en")
	sau, err := m.h.tao.Tao(context.Background(), mua, y, "khoa-khac-hoan-toan", khachThu)
	if err != nil {
		t.Fatal(err)
	}
	q := thamSo(t, sau.PaymentURL)
	if sau.PaymentID != dau.PaymentID || sau.Provider != "VNPAY" || sau.Amount != "7" || g.than != nil || q.Get("vnp_Amount") != "700" || q.Get("vnp_ReturnUrl") != traVeThu ||
		q.Get("vnp_Locale") != "en" || q.Get("vnp_CreateDate") != "20261114100405" || q.Get("vnp_ExpireDate") != "20261114101435" {
		t.Errorf("lượt hai %+v", sau)
	}
	if !sau.ExpiredAt.Time().Equal(dongHoThu().Add(time.Hour)) {
		t.Errorf("expiredAt %v, muốn hạn đã lưu", sau.ExpiredAt.Time())
	}
	if n := k.dem(`SELECT count(*) FROM trading.payment_transactions`); n != 1 {
		t.Errorf("%d dòng CHARGE, muốn 1", n)
	}

	// metadata không có returnUrl ⇒ lấy của request.
	k.chay(`UPDATE trading.payments SET metadata = 'null' WHERE id = $1`, dau.PaymentID)
	if sau, err = m.h.tao.Tao(context.Background(), mua, y, "khoa-khac-hoan-toan", khachThu); err != nil || thamSo(t, sau.PaymentURL).Get("vnp_ReturnUrl") != "http://khac" {
		t.Errorf("metadata null: %+v, %v", sau, err)
	}
}

func TestTao_CongLoi(t *testing.T) {
	k, g := moKho(t), moMoMoThu(t)
	m := New(k.deps(g))
	mua, nhom := k.nguoi(), uuid.New()
	k.don(nhom, mua, nil)
	g.tra = `{"resultCode":41}`
	_, err := k.tao(m, mua, nhom, "MOMO")
	muon := httpx.ThanLoi{Status: 503, Code: "PROVIDER_UNAVAILABLE", Msg: "Provider tạm thời không khả dụng, vui lòng thử lại"}
	if co := httpx.ThanLoiTu(err); fmt.Sprint(co) != fmt.Sprint(muon) {
		t.Errorf("%+v, muốn %+v", co, muon)
	}
	if n := k.dem(`SELECT count(*) FROM trading.payments WHERE group_id = $1 AND status = 'FAILED' AND failure_code = 'PROVIDER_ERROR' AND failed_at = $2 AND version = 0`, nhom, dongHoThu()); n != 1 {
		t.Errorf("%d payment FAILED, muốn 1", n)
	}
	if n := k.dem(`SELECT count(*) FROM trading.payment_transactions`); n != 0 {
		t.Errorf("%d dòng CHARGE, muốn 0", n)
	}

	// Payment hỏng không chặn lượt sau; còn PENDING mà cổng lỗi thì ra thẳng 502.
	g.tra = `{"resultCode":0,"payUrl":"https://momo.thu/pay"}`
	p, err := k.tao(m, mua, nhom, "MOMO")
	if err != nil {
		t.Fatal(err)
	}
	if d := k.docPay(p.PaymentID); d.maGD != "-" {
		t.Errorf("MoMo không trả requestId mà payment có mã %q", d.maGD)
	}
	g.st = 500
	_, err = k.tao(m, mua, nhom, "VNPAY")
	muon = httpx.ThanLoi{Status: 502, Msg: "MoMo createPayment failed: Request failed with status code 500"}
	if co := httpx.ThanLoiTu(err); fmt.Sprint(co) != fmt.Sprint(muon) {
		t.Errorf("%+v, muốn %+v", co, muon)
	}
	if d := k.docPay(p.PaymentID); d.st != "PENDING" || d.ver != 0 {
		t.Errorf("cổng lỗi mà payment đổi: %+v", d)
	}
}

func TestTao_ThieuCauHinhCong(t *testing.T) {
	k := moKho(t)
	d := k.deps(nil)
	d.VNPay.BiMat = ""
	d.MoMo.CB = breaker.New(provider.CauHinhBreaker("momo-charge", 0, 0), logRong, nil)
	m := New(d)
	for _, cong := range []string{"VNPAY", "MOMO"} {
		mua, nhom := k.nguoi(), uuid.New()
		k.don(nhom, mua, nil)
		if _, err := k.tao(m, mua, nhom, cong); httpx.ThanLoiTu(err).Status != 503 {
			t.Errorf("%s: %v", cong, err)
		}
		if n := k.dem(`SELECT count(*) FROM trading.payments WHERE group_id = $1 AND status = 'FAILED'`, nhom); n != 1 {
			t.Errorf("%s: %d payment FAILED", cong, n)
		}
		k.chay(`INSERT INTO trading.payments (group_id, user_id, amount, provider, expired_at, updated_at) VALUES ($1, $2, 1, $3::text::trading."PaymentProvider", now(), now())`, nhom, mua, cong)
		if _, err := k.tao(m, mua, nhom, cong); httpx.ThanLoiTu(err).Status != 500 {
			t.Errorf("%s, còn PENDING: %v", cong, err)
		}
	}
}

func TestTao_TongBang0(t *testing.T) {
	k := moKho(t)
	mua, nhom := k.nguoi(), uuid.New()
	k.don(nhom, mua, func(o *donTuy) { o.tien = "0" })
	if _, err := k.tao(New(k.deps(nil)), mua, nhom, "VNPAY"); httpx.ThanLoiTu(err).Status != 500 {
		t.Errorf("tổng 0: %v", err)
	}
	if n := k.dem(`SELECT count(*) FROM trading.payments`); n != 0 {
		t.Errorf("%d payment còn lại", n)
	}
}

// Mock không chờ: đơn PAID, giao dịch CHARGE đứng trước WEBHOOK.
func TestTao_MockTuXacNhan(t *testing.T) {
	k := moKho(t)
	d := k.deps(nil)
	d.MockTre = 0
	m := New(d)
	mua, nhom := k.nguoi(), uuid.New()
	don := k.don(nhom, mua, nil)
	p, err := k.tao(m, mua, nhom, "MOCK")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ChoMock(t.Context()); err != nil {
		t.Fatal(err)
	}
	if d := k.docPay(p.PaymentID); d.st != "COMPLETED" || d.ver != 1 || k.trangThaiDon([]uuid.UUID{don}) != "PAID" {
		t.Errorf("payment %+v", d)
	}
	var loai string
	if err := k.pool.QueryRow(context.Background(), `SELECT string_agg(type::text, ',' ORDER BY id) FROM trading.payment_transactions`).Scan(&loai); err != nil || loai != "CHARGE,WEBHOOK" {
		t.Errorf("giao dịch %s, %v", loai, err)
	}
}

// ── HTTP ────────────────────────────────────────────────────────────────────

type mayTao struct {
	k          *kho
	h          http.Handler
	mua        uuid.UUID
	tok, tokCu string
}

func (k *kho) mayTao(d Deps) *mayTao {
	k.t.Helper()
	rdb, ctx := testredis.DB15(k.t), context.Background()
	x := &mayTao{k: k, mua: k.nguoi()}
	phien := func(sid string, tuoi time.Duration) string {
		if err := testauth.SeedSession(ctx, rdb, sid, x.mua.String(), "USER", dongHoThu().Add(-tuoi), time.Minute); err != nil {
			k.t.Fatal(err)
		}
		tok, err := testauth.MintAccess(secretThu, x.mua.String(), "USER", sid, dongHoThu(), 300*time.Second)
		if err != nil {
			k.t.Fatal(err)
		}
		return tok
	}
	x.tok, x.tokCu = phien(sidThu, 0), phien("phien-cu", 16*time.Minute)
	d.Guards = guard.Set{Verifier: authn.NewVerifier(&config.Config{JWTSecret: secretThu}, rdb, dongHoThu),
		Limiter: ratelimit.New(rdb, 1000, time.Minute, logRong, dongHoThu), Quyen: quyenHet{}}
	r := chi.NewRouter()
	r.Use(jsbody.Middleware(logRong))
	r.Route("/api/v1", New(d).Mount)
	x.h = r
	return x
}

func (x *mayTao) goi(ctx context.Context, khoa, than string, sua func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/payments", strings.NewReader(than))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+x.tok)
	req.Header.Set("Cookie", "XSRF-TOKEN=abc")
	req.Header.Set("X-XSRF-TOKEN", "abc")
	if khoa != "" {
		req.Header.Set("Idempotency-Key", khoa)
	}
	if sua != nil {
		sua(req)
	}
	rec := httptest.NewRecorder()
	x.h.ServeHTTP(rec, req)
	return rec
}

func thanTao(nhom uuid.UUID, cong string) string {
	return fmt.Sprintf(`{"groupId":%q,"provider":%q,"returnUrl":%q}`, nhom, cong, traVeThu)
}

func TestTao_HTTP(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	x := k.mayTao(k.deps(nil))
	nhom := uuid.New()
	k.don(nhom, x.mua, nil)
	ma := func(rec *httptest.ResponseRecorder) string {
		var tv struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &tv)
		return fmt.Sprintf("%d %s", rec.Code, tv.Code)
	}
	for _, c := range []struct{ ten, khoa, than, muon string }{
		{"thiếu khoá", "", thanTao(nhom, "VNPAY"), "400 IDEMPOTENCY_KEY_MISSING"},
		{"thân sai, khoá ngắn", "123456789", `{}`, "400 VALIDATION_FAILED"},
		{"khoá 9 ký tự", "123456789", thanTao(nhom, "VNPAY"), "400 MISSING_IDEMPOTENCY_KEY"},
		{"nhóm lạ", "1234567890", thanTao(uuid.New(), "VNPAY"), "404 GROUP_NOT_FOUND"},
	} {
		if co := ma(x.goi(ctx, c.khoa, c.than, nil)); co != c.muon {
			t.Errorf("%s: %s, muốn %s", c.ten, co, c.muon)
		}
	}
	if co := ma(x.goi(ctx, "1234567890", thanTao(nhom, "VNPAY"), func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+x.tokCu) })); co != "401 UNAUTHORIZED" {
		t.Errorf("phiên cũ quá 15 phút: %s", co)
	}
	if n := k.dem(`SELECT count(*) FROM platform.idempotency_keys`); n != 0 {
		t.Errorf("%d khoá còn giữ sau các lượt lỗi", n)
	}

	// Client ngắt giữa chừng vẫn ghi trọn; gửi lại cùng khoá trả đúng thân cũ.
	huy, cancel := context.WithCancel(ctx)
	cancel()
	dau := x.goi(huy, "khoa-thu-10", thanTao(nhom, "VNPAY"), func(r *http.Request) { r.Header.Del("User-Agent") })
	if dau.Code != 201 {
		t.Fatalf("tạo: %d %s", dau.Code, dau.Body)
	}
	if n := k.dem(`SELECT count(*) FROM trading.payments WHERE metadata = $1::text::jsonb`,
		`{"returnUrl":"`+traVeThu+`","clientIp":"192.0.2.1","idempotencyKey":"khoa-thu-10"}`); n != 1 {
		t.Error("metadata của request không User-Agent sai")
	}
	if n := k.dem(`SELECT count(*) FROM platform.idempotency_keys WHERE key = 'khoa-thu-10' AND endpoint = 'POST /api/v1/payments' AND status = 'COMPLETED' AND status_code = 201`); n != 1 {
		t.Error("khoá idempotency chưa COMPLETED")
	}
	lai := x.goi(ctx, "khoa-thu-10", thanTao(nhom, "VNPAY"), nil)
	var a, b any
	if err := json.Unmarshal(dau.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(lai.Body.Bytes(), &b); err != nil || lai.Code != 201 || fmt.Sprint(a) != fmt.Sprint(b) {
		t.Errorf("gửi lại: %d %s\nlần đầu %s", lai.Code, lai.Body, dau.Body)
	}
	if co := ma(x.goi(ctx, "khoa-thu-10", thanTao(nhom, "MOCK"), nil)); co != "422 IDEMPOTENCY_KEY_REUSE" {
		t.Errorf("khác thân: %s", co)
	}
	if n := k.dem(`SELECT count(*) FROM trading.payments`); n != 1 {
		t.Errorf("%d payment, muốn 1", n)
	}
}

// Hai khoá khác nhau cùng một nhóm, cùng lúc: đúng một payment PENDING; lượt
// thua là 500 (unique uq_one_pending_payment_per_group, NB-132) và nhả khoá.
func TestTao_HaiKhoaSongSong(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	for vong := range 20 {
		x, nhom := k.mayTao(k.deps(nil)), uuid.New() // người mua mới: ngưỡng 10 lượt mỗi phút
		k.don(nhom, x.mua, nil)
		// Giữ một payment PENDING chưa COMMIT của nhóm: hai lượt cùng đọc "chưa
		// có", cùng chờ ở unique index, rồi mới tranh nhau.
		giu, err := k.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := giu.Exec(ctx, `INSERT INTO trading.payments (group_id, amount, provider, expired_at, updated_at) VALUES ($1, 1, 'VNPAY', now(), now())`, nhom); err != nil {
			t.Fatal(err)
		}
		st := make([]int, 2)
		var wg sync.WaitGroup
		for i := range st {
			wg.Go(func() {
				st[i] = x.goi(ctx, fmt.Sprintf("song-song-%d-%d", vong, i), thanTao(nhom, "VNPAY"), func(r *http.Request) {
					r.Header.Set("X-Forwarded-For", "10.0.0.1")
				}).Code
			})
		}
		k.choKhoa(2)
		if err := giu.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if slices.Sort(st); st[0] != 201 || st[1] != 500 {
			t.Fatalf("vòng %d: %v, muốn 201 và 500", vong, st)
		}
		if n := k.dem(`SELECT count(*) FROM trading.payments WHERE group_id = $1 AND status = 'PENDING'`, nhom); n != 1 {
			t.Fatalf("vòng %d: %d payment PENDING", vong, n)
		}
		if n := k.dem(`SELECT count(*) FROM platform.idempotency_keys WHERE key LIKE $1`, fmt.Sprintf("song-song-%d-%%", vong)); n != 1 {
			t.Fatalf("vòng %d: %d khoá còn, muốn 1 (lượt thua nhả khoá)", vong, n)
		}
	}
}
