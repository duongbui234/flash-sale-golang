package payment

// Hoàn tiền và chốt tay trên Postgres THẬT; skip khi -short. Cổng là bản giả trong
// tiến trình; cổng thật (thân gửi, mã trả lời) khoá ở provider/hoan_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/internal/trading/payment/provider"
)

// congGia trả kq sau khi chạy lucGoi, đếm số lần bị gọi.
type congGia struct {
	kq     provider.KetQuaHoan
	lucGoi func()
	goi    atomic.Int32
	cuoi   provider.YeuCauHoan
	mu     sync.Mutex
}

func (c *congGia) HanHoan() time.Duration { return 15 * time.Second }

func (c *congGia) Hoan(_ context.Context, y provider.YeuCauHoan) provider.KetQuaHoan {
	c.goi.Add(1)
	c.mu.Lock()
	c.cuoi = y
	c.mu.Unlock()
	if c.lucGoi != nil {
		c.lucGoi()
	}
	return c.kq
}

func kqXong(ma string) provider.KetQuaHoan {
	return provider.KetQuaHoan{KetCuc: provider.HoanXong, MaHoan: &ma, Tho: json.RawMessage(`{"ok":true}`)}
}

func kqHong(k provider.KetCuc, ma, msg string) provider.KetQuaHoan {
	return provider.KetQuaHoan{KetCuc: k, MaLoi: &ma, Loi: jsbody.Chuoi(msg), Tho: json.RawMessage(`{"ma":"` + ma + `"}`)}
}

type khoHoan struct {
	*kho
	h     *HoanTien
	cong  *congGia
	admin uuid.UUID
	luc   time.Time
	log   *bytes.Buffer // log của h; handler của slog tự khoá lúc ghi
}

func (k *khoHoan) coLog(ds ...string) {
	k.t.Helper()
	for l := range strings.Lines(k.log.String()) {
		if !slices.ContainsFunc(ds, func(s string) bool { return !strings.Contains(l, s) }) {
			return
		}
	}
	k.t.Errorf("không dòng log nào có đủ %q", ds)
}

func moKhoHoan(t *testing.T) *khoHoan {
	k := &khoHoan{kho: moKho(t), cong: &congGia{kq: kqXong("HOAN-1")}, luc: dongHoThu(), log: &bytes.Buffer{}}
	k.admin = k.nguoi()
	k.h = k.hoanTien(k.pool)
	return k
}

func (k *khoHoan) hoanTien(pool *pgxpool.Pool) *HoanTien {
	now := func() time.Time { return k.luc }
	return &HoanTien{pool: pool, q: tradingdb.New(pool), cong: map[string]provider.CongHoan{"VNPAY": k.cong, "MOMO": k.cong, "MOCK": k.cong}, tenCac: []string{"VNPAY", "MOMO", "MOCK"},
		chuyen: order.NewChuyen(order.ChuyenDeps{Now: now, Logger: logRong}), voucher: voucher.NewGiamGia(now),
		au:  audit.New(k.pool, now, logRong),
		han: pg.HanTx{Cho: 10 * time.Second, Tong: 10 * time.Second}, now: now, log: slog.New(slog.NewTextHandler(k.log, nil)), khongRo: metricKhongRo(nil)}
}

// payTuy là payment COMPLETED 300000 qua MOCK có mã giao dịch, trừ khi sua đổi.
type payTuy struct {
	cong, st, maGD, meta string
	tien, daHoan         string
}

type nhomHoan struct {
	id, pay, mua uuid.UUID
	don          []uuid.UUID
	coupon       uuid.UUID
}

// nhomHoan dựng một nhóm: mỗi phần tử don là "TRẠNG_THÁI TIỀN". Nhóm có một mã giảm
// giá đã dùng (lượt 5, ví của người mua đánh dấu đã dùng).
func (k *khoHoan) nhomHoan(sua func(*payTuy), don ...string) (n nhomHoan) {
	k.t.Helper()
	pay := uuid.New()
	o := payTuy{cong: "MOCK", st: "COMPLETED", maGD: "GD-" + pay.String(), meta: "null", tien: "300000", daHoan: "0"}
	if sua != nil {
		sua(&o)
	}
	n = nhomHoan{id: uuid.New(), pay: pay, mua: k.nguoi(), coupon: uuid.New()}
	for _, d := range don {
		st, tien, _ := strings.Cut(d, " ")
		n.don = append(n.don, k.kho.don(n.id, n.mua, func(x *donTuy) { x.st, x.tien = st, tien }))
	}
	k.chay(`INSERT INTO trading.payments (id, group_id, user_id, amount, refunded_amount, provider, provider_txn_id, status, expired_at, metadata, created_at, updated_at)
		VALUES ($1, $2, $3, $4::text::numeric, $5::text::numeric, $6::text::trading."PaymentProvider", nullif($7::text, ''), $8::text::trading."PaymentStatus", now(), $9::text::jsonb, '2026-11-01 17:00:01', '2026-01-01')`,
		n.pay, n.id, n.mua, o.tien, o.daHoan, o.cong, o.maGD, o.st, o.meta)
	cd := uuid.New()
	k.chay(`INSERT INTO marketing.campaigns (id, name, start_date, end_date) VALUES ($1, 'c', now(), now())`, cd)
	k.chay(`INSERT INTO marketing.coupons (id, campaign_id, code, kind, type, discount_value, usage_limit, usage_count) VALUES ($1, $2, $3, 'DISCOUNT', 'FIXED_AMOUNT', 1, 9, 5)`, n.coupon, cd, n.coupon.String())
	k.chay(`INSERT INTO marketing.payment_discounts (group_id, coupon_id, coupon_code, coupon_kind, discount_amount) VALUES ($1, $2, 'x', 'DISCOUNT', 1)`, n.id, n.coupon)
	k.chay(`INSERT INTO marketing.voucher_wallets (user_id, coupon_id, used_at, order_group_id, expires_at) VALUES ($1, $2, now(), $3, now())`, n.mua, n.coupon, n.id)
	return n
}

func (k *khoHoan) giaoDich(pay uuid.UUID, loai, st, ref, raw string, tuoi time.Duration) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO trading.payment_transactions (id, payment_id, type, status, amount, provider_ref, raw_request, raw_response, created_at)
		VALUES ($1, $2, $3::text::trading."PaymentTransactionType", $4::text::trading."PaymentTransactionStatus", 1, $5, $6::text::jsonb, $6::text::jsonb, $7)`,
		id, pay, loai, st, ref, raw, k.luc.Add(-tuoi))
	return id
}

func (k *khoHoan) lenh(n nhomHoan, don *uuid.UUID) LenhHoan {
	return LenhHoan{PaymentID: n.pay.String(), NguoiGoi: k.admin.String(), IP: "10.0.0.9", LyDo: jsbody.Chuoi("Khách trả hàng"), DonDich: don}
}

func (k *khoHoan) hoan(n nhomHoan, don *uuid.UUID) (*KetQuaHoan, error) {
	return k.h.Hoan(context.Background(), k.lenh(n, don))
}

func (k *khoHoan) chuoi(sql string, args ...any) (s string) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

// tomTat: trạng thái payment, số đã hoàn, version | đơn | các lượt hoàn | lượt mã, ví đã dùng.
func (k *khoHoan) tomTat(n nhomHoan) string {
	k.t.Helper()
	return k.chuoi(`SELECT concat_ws(' ', p.status, trim_scale(p.refunded_amount), p.version, '|',
		(SELECT string_agg(status::text, ',' ORDER BY array_position($2::uuid[], id)) FROM trading.orders WHERE group_id = p.group_id), '|',
		coalesce((SELECT string_agg(status::text || ':' || trim_scale(amount), ',' ORDER BY id) FROM trading.payment_transactions WHERE payment_id = p.id AND type = 'REFUND'), '-'), '|',
		(SELECT usage_count FROM marketing.coupons WHERE id = $3), (SELECT count(used_at) FROM marketing.voucher_wallets WHERE coupon_id = $3))
		FROM trading.payments p WHERE id = $1`, n.pay, n.don, n.coupon)
}

func (k *khoHoan) muonTomTat(ten string, n nhomHoan, muon string) {
	k.t.Helper()
	if co := k.tomTat(n); co != muon {
		k.t.Errorf("%s:\n co   %s\n muốn %s", ten, co, muon)
	}
}

func muonMa(t *testing.T, ten string, err error, muon string) {
	t.Helper()
	co := httpx.ThanLoiTu(err)
	if s := fmt.Sprintf("%d %s", co.Status, co.Code); err == nil || s != muon {
		t.Errorf("%s: %s (%v), muốn %s", ten, s, err, muon)
	}
}

// Mỗi ca vi phạm cả các luật đứng sau: lỗi đầu tiên thắng. Không ca nào gọi cổng hay
// đổi dữ liệu.
func TestHoan_ThuTuLoi(t *testing.T) {
	k := moKhoHoan(t)
	for _, c := range []struct {
		ten  string
		sua  func(*payTuy)
		cho  bool // đã có lượt hoàn PENDING
		dich int  // -1 không đơn đích, -2 đơn ngoài nhóm
		don  []string
		muon string
	}{
		{"chưa thu tiền", func(p *payTuy) { p.st, p.maGD = "PENDING", "" }, true, -1, []string{"SHIPPED 1"}, "400 CANNOT_REFUND"},
		{"hết hạn không cờ", func(p *payTuy) { p.st = "EXPIRED" }, true, -1, nil, "400 CANNOT_REFUND"},
		{"đang hoàn", func(p *payTuy) { p.maGD = "" }, true, -1, []string{"SHIPPED 1"}, "409 REFUND_IN_PROGRESS"},
		{"thiếu mã giao dịch", func(p *payTuy) { p.maGD = "" }, false, -1, []string{"SHIPPED 1"}, "400 "},
		{"thu muộn thiếu dòng WEBHOOK", func(p *payTuy) { p.st, p.meta = "FAILED", `{"needsRefund":true}` }, false, -1, nil, "400 "},
		{"đã giao", nil, false, -1, []string{"SHIPPED 1", "PROCESSING 1", "COMPLETED 1"}, "400 CANNOT_FULL_REFUND"},
		{"đơn ngoài nhóm", nil, false, -2, []string{"SHIPPED 1"}, "400 REFUND_TARGET_ORDER_NOT_FOUND"},
		{"đơn đích chưa giao", nil, false, 0, []string{"SHIPPED 400000"}, "400 REFUND_TARGET_ORDER_NOT_FULFILLED"},
		{"hết tiền", func(p *payTuy) { p.daHoan = "300000" }, false, -1, []string{"PROCESSING 1"}, "400 ALREADY_REFUNDED"},
		{"vượt số còn lại", func(p *payTuy) { p.daHoan = "1" }, false, 0, []string{"DELIVERED 300000"}, "400 REFUND_AMOUNT_EXCEEDED"},
		{"đơn đang xử lý", nil, false, -1, []string{"PAID 1", "PROCESSING 1"}, "400 REFUND_ORDER_NOT_REFUNDABLE"},
	} {
		n := k.nhomHoan(c.sua, c.don...)
		if c.cho {
			k.giaoDich(n.pay, "REFUND", "PENDING", "x", `{}`, 0)
		}
		var dich *uuid.UUID
		if c.dich == -2 {
			dich = con(uuid.New())
		} else if c.dich >= 0 {
			dich = &n.don[c.dich]
		}
		truoc := k.tomTat(n)
		_, err := k.hoan(n, dich)
		muonMa(t, c.ten, err, c.muon)
		k.muonTomTat(c.ten, n, truoc)
	}
	n := k.nhomHoan(nil, "PAID 300000")
	delete(k.h.cong, "MOCK")
	_, err := k.hoan(n, nil)
	muonMa(t, "cổng không đăng ký", err, "400 UNSUPPORTED_PROVIDER")
	k.muonTomTat("cổng không đăng ký", n, "COMPLETED 0 0 | PAID | - | 5 1")

	l := LenhHoan{PaymentID: strings.ToUpper(uuid.New().String())}
	if _, err := k.h.Hoan(context.Background(), l); httpx.ThanLoiTu(err).Msg != "Payment "+l.PaymentID+" not found" {
		t.Errorf("payment lạ: %v", err)
	}
	if n := k.cong.goi.Load(); n != 0 {
		t.Errorf("cổng bị gọi %d lần", n)
	}
}

func TestHoan_CaPayment(t *testing.T) {
	k := moKhoHoan(t)
	n := k.nhomHoan(nil, "PAID 200000", "CANCELLED 1", "PAID 100000")
	kq, err := k.h.HoanChoAdmin(context.Background(), k.lenh(n, nil), audit.Nguon{IP: "1.1.1.1"})
	if err != nil {
		t.Fatal(err)
	}
	if !kq.Success || *kq.ProviderRefundID != "HOAN-1" || kq.Amount != "300000" || !kq.RefundedAt.Time().Equal(k.luc) {
		t.Errorf("trả về %+v", kq)
	}
	y := k.cong.cuoi
	if y.PaymentID != n.pay.String() || y.MaGD != "GD-"+n.pay.String() || !y.HoanDu || y.SoTien.String() != "300000" || y.IP != "10.0.0.9" || y.NguoiGoi != k.admin.String() || y.LyDo.ChuoiUTF8() != "Khách trả hàng" {
		t.Errorf("gửi cổng %+v", y)
	}
	k.muonTomTat("xong", n, "REFUNDED 300000 2 | REFUNDED,CANCELLED,REFUNDED | SUCCESS:300000 | 4 0")
	if co := k.chuoi(`SELECT concat_ws(' ', refunded_at = $2, updated_at = $2) FROM trading.payments WHERE id = $1`, n.pay, k.luc); co != "t t" {
		t.Errorf("mốc giờ payment: %s", co)
	}
	if co := k.chuoi(`SELECT concat_ws(' ', raw_request, provider_ref, provider_code, error_message, raw_response) FROM trading.payment_transactions WHERE id = $1`, kq.RefundTransactionID); co !=
		`{"amount": "300000", "reason": "Khách trả hàng", "initiatedBy": "`+k.admin.String()+`"} HOAN-1 {"ok": true}` {
		t.Errorf("dòng REFUND: %s", co)
	}
	if c := k.dem(`SELECT count(*) FROM trading.order_status_histories WHERE order_id = ANY($1) AND to_status = 'REFUNDED' AND changed_by = $2 AND reason = 'Refund: Khách trả hàng'
		AND metadata = jsonb_build_object('paymentId', $3::text, 'refundTxnId', $4::text, 'refundAmount', '300000')`, n.don, k.admin.String(), n.pay.String(), kq.RefundTransactionID.String()); c != 2 {
		t.Errorf("%d dòng lịch sử đơn, muốn 2", c)
	}
	k.choAudit()
	if co := k.chuoi(`SELECT concat_ws(' ', user_id = $2, entity_type, entity_id = $1::text, new_value, ip_address) FROM platform.audit_logs WHERE action = 'payment.refund'`, n.pay, k.admin); co !=
		`t Payment t {"amount": "300000", "reason": "Khách trả hàng", "providerRefundId": "HOAN-1"} 1.1.1.1` {
		t.Errorf("audit: %s", co)
	}
	if _, err := k.hoan(n, nil); err == nil || k.cong.goi.Load() != 1 {
		t.Errorf("hoàn lần hai: %v, cổng bị gọi %d lần", err, k.cong.goi.Load())
	}
}

func (k *khoHoan) choAudit() {
	k.t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	if err := k.h.au.Cho(ctx); err != nil {
		k.t.Fatal(err)
	}
}

// Nhóm nhiều đơn: mỗi đơn hoàn đúng tiền của nó một lần; payment đóng và mã giảm giá
// được trả đúng lúc đơn cuối xong.
func TestHoan_TungDon_DuCaNhom(t *testing.T) {
	k := moKhoHoan(t)
	n := k.nhomHoan(nil, "CANCELLED 100000.5", "COMPLETED 99999.5", "DELIVERED 100000")
	for i, muon := range []string{
		"COMPLETED 100000.5 1 | CANCELLED,COMPLETED,DELIVERED | SUCCESS:100000.5 | 5 1",
		"COMPLETED 200000 2 | CANCELLED,REFUNDED,DELIVERED | SUCCESS:100000.5,SUCCESS:99999.5 | 5 1",
		"REFUNDED 300000 4 | CANCELLED,REFUNDED,REFUNDED | SUCCESS:100000.5,SUCCESS:99999.5,SUCCESS:100000 | 4 0",
	} {
		if _, err := k.hoan(n, &n.don[i]); err != nil {
			t.Fatalf("đơn %d: %v", i, err)
		}
		if k.cong.cuoi.HoanDu {
			t.Errorf("đơn %d: gửi cổng là hoàn toàn phần", i)
		}
		k.muonTomTat(fmt.Sprintf("sau đơn %d", i), n, muon)
		_, err := k.hoan(n, &n.don[i])
		muonMa(t, "hoàn lại cùng đơn", err, "400 "+[]string{"ALREADY_REFUNDED", "REFUND_TARGET_ORDER_NOT_FULFILLED", "CANNOT_REFUND"}[i])
	}
}

func TestHoan_NeedsRefund(t *testing.T) {
	k := moKhoHoan(t)
	co := func(p *payTuy) { p.meta = `{"giu":1,"needsRefund":true}` }

	// COMPLETED: chỉ trả các đơn đã huỷ, bỏ đơn đã trả và đơn đang có yêu cầu hoàn; đơn
	// đã giao không cản.
	n := k.nhomHoan(co, "SHIPPED 100000", "CANCELLED 30000", "CANCELLED 20000", "CANCELLED 7", "CANCELLED 9")
	k.giaoDich(n.pay, "REFUND", "SUCCESS", "x", `{"coveredOrderIds":["`+n.don[3].String()+`"]}`, time.Hour)
	k.chay(`UPDATE trading.payments SET refunded_amount = 7 WHERE id = $1`, n.pay)
	k.chay(`INSERT INTO trading.refund_requests (order_id, user_id, reason_code, reason_text, payment_id) VALUES ($1, $2, 'OTHER', 'x', $3)`, n.don[4], n.mua, n.pay)
	kq, err := k.hoan(n, nil)
	if err != nil {
		t.Fatal(err)
	}
	if co := k.chuoi(`SELECT concat_ws(' ', trim_scale(amount), raw_request->'needsRefund', raw_request->'coveredOrderIds') FROM trading.payment_transactions WHERE id = $1`, kq.RefundTransactionID); co !=
		`50000 true ["`+n.don[1].String()+`", "`+n.don[2].String()+`"]` {
		t.Errorf("lượt hoàn: %s", co)
	}
	muonMeta := `{"giu": 1, "needsRefund": false, "needsRefundClearedAt": "2026-11-14T03:04:05.678Z", "needsRefundClearedByTxnId": "` + kq.RefundTransactionID.String() + `"}`
	if d := k.docPay(n.pay); d.st != "COMPLETED" || d.meta != muonMeta || k.trangThaiDon(n.don) != "SHIPPED,CANCELLED,CANCELLED,CANCELLED,CANCELLED" {
		t.Errorf("payment %+v, đơn %s", d, k.trangThaiDon(n.don))
	}

	if co := k.tomTat(n); !strings.HasSuffix(co, "| 5 1") {
		t.Errorf("chưa hoàn đủ mà đã trả lượt mã: %s", co)
	}

	// Còn đơn huỷ khác chưa trả thì giữ cờ.
	n = k.nhomHoan(co, "CANCELLED 30000", "CANCELLED 20000")
	if _, err := k.hoan(n, &n.don[0]); err != nil || !strings.Contains(k.docPay(n.pay).meta, `"needsRefund": true`) {
		t.Errorf("%v, metadata %s", err, k.docPay(n.pay).meta)
	}

	// EXPIRED: mã giao dịch lấy từ dòng WEBHOOK mới nhất, hoàn hết, không chuyển đơn nào.
	n = k.nhomHoan(func(p *payTuy) { co(p); p.st, p.maGD = "EXPIRED", "" }, "CANCELLED 100000", "CANCELLED 200000")
	k.giaoDich(n.pay, "WEBHOOK", "SUCCESS", "CU", `{}`, time.Hour)
	k.giaoDich(n.pay, "WEBHOOK", "SUCCESS", "MOI", `{}`, time.Minute)
	k.giaoDich(n.pay, "WEBHOOK", "FAILED", "HONG", `{}`, 0)
	if _, err := k.hoan(n, nil); err != nil || k.cong.cuoi.MaGD != "MOI" || !k.cong.cuoi.HoanDu {
		t.Errorf("%v, gửi cổng %+v", err, k.cong.cuoi)
	}
	k.muonTomTat("EXPIRED", n, "REFUNDED 300000 2 | CANCELLED,CANCELLED | SUCCESS:300000 | 4 0")
}

// Bốn lượt cùng lúc, cùng hoàn cả payment hay cùng hoàn một đơn đích: cổng bị gọi đúng
// một lần. Hai kiểu đua nhau: cmd/api/hoan_xuyen_test.go.
func TestHoan_HaiAdminCungLuc(t *testing.T) {
	k := moKhoHoan(t)
	for vong := range 20 {
		n := k.nhomHoan(nil, []string{"PAID 300000", "DELIVERED 300000"}[vong%2])
		k.cong.goi.Store(0)
		loi := make([]error, 4)
		var wg sync.WaitGroup
		for i := range loi {
			wg.Go(func() {
				var dich *uuid.UUID
				if vong%2 == 1 {
					dich = &n.don[0]
				}
				_, loi[i] = k.hoan(n, dich)
			})
		}
		wg.Wait()
		duoc := 0
		for _, err := range loi {
			if err == nil {
				duoc++
			} else if st := httpx.ThanLoiTu(err).Status; st != 409 && st != 400 {
				t.Fatalf("vòng %d: %v", vong, err)
			}
		}
		if g := k.cong.goi.Load(); duoc != 1 || g != 1 {
			t.Fatalf("vòng %d: %d lượt thành công, cổng bị gọi %d lần: %v", vong, duoc, g, loi)
		}
		k.muonTomTat(fmt.Sprintf("vòng %d", vong), n, "REFUNDED 300000 2 | REFUNDED | SUCCESS:300000 | 4 0")
	}
}

// Payment đổi (hay một lượt hoàn khác xong) giữa lúc đọc và lúc giành quyền: 409, cổng
// không bị gọi.
func TestHoan_ThuaPhienBan(t *testing.T) {
	k := moKhoHoan(t)
	n := k.nhomHoan(nil, "PAID 300000")
	p, err := k.h.paymentTheoID(context.Background(), n.pay.String())
	if err != nil {
		t.Fatal(err)
	}
	k.chay(`UPDATE trading.payments SET version = version + 1 WHERE id = $1`, n.pay)
	_, err = k.h.gianhQuyen(context.Background(), p, k.lenh(n, nil), phanHoan{soTien: p.Amount})
	muonMa(t, "version cũ", err, "409 REFUND_IN_PROGRESS")
	k.giaoDich(n.pay, "REFUND", "PENDING", "x", `{}`, 0)
	p.Version++
	_, err = k.h.gianhQuyen(context.Background(), p, k.lenh(n, nil), phanHoan{soTien: p.Amount})
	muonMa(t, "lượt khác vừa giữ", err, "409 REFUND_IN_PROGRESS")
	k.muonTomTat("sau hai lượt thua", n, "COMPLETED 0 1 | PAID | PENDING:1 | 5 1")
}

func TestHoan_TuChoi_NhaSoGiu(t *testing.T) {
	k := moKhoHoan(t)
	n := k.nhomHoan(nil, "PAID 300000")
	k.cong.kq = kqHong(provider.HoanTuChoi, "02", "Sai số tiền")
	_, err := k.hoan(n, nil)
	co := httpx.ThanLoiTu(err)
	if co.Status != 422 || co.Code != "REFUND_FAILED" || co.Msg != "Sai số tiền" || len(co.Details) != 1 || co.Details[0].Key != "providerErrorCode" || string(co.Details[0].GiaTri) != `"02"` {
		t.Errorf("%+v", co)
	}
	k.muonTomTat("từ chối", n, "COMPLETED 0 2 | PAID | FAILED:300000 | 5 1")
	if co := k.chuoi(`SELECT concat_ws(' ', provider_code, error_message, raw_response) FROM trading.payment_transactions WHERE payment_id = $1`, n.pay); co != `02 Sai số tiền {"ma": "02"}` {
		t.Errorf("dòng REFUND: %s", co)
	}
	k.cong.kq = kqHong(provider.HoanTuChoi, "11", "")
	if _, err = k.hoan(n, nil); httpx.ThanLoiTu(err).Status != 422 || httpx.ThanLoiTu(err).Msg != "" {
		t.Errorf("câu rỗng của cổng: %+v", httpx.ThanLoiTu(err))
	}
	k.cong.kq = kqXong("HOAN-2")
	if _, err := k.hoan(n, nil); err != nil {
		t.Errorf("hoàn lại sau khi bị từ chối: %v", err)
	}
}

// Cổng không trả lời rõ: 502, tiền vẫn bị giữ, mọi lượt mới bị chặn. Chỉ admin chốt
// tay FAILED mới hoàn lại được.
func TestHoan_KhongRo_RoiChot(t *testing.T) {
	k := moKhoHoan(t)
	reg := prometheus.NewRegistry()
	k.h.khongRo = metricKhongRo(reg)
	n := k.nhomHoan(nil, "DELIVERED 100000", "DELIVERED 200000")
	k.cong.kq = kqHong(provider.HoanKhongRo, "94", "đang xử lý")
	_, err := k.hoan(n, &n.don[0])
	co := httpx.ThanLoiTu(err)
	var txn string
	if len(co.Details) == 1 {
		_ = json.Unmarshal(co.Details[0].GiaTri, &txn)
	}
	if co.Status != 502 || co.Code != "REFUND_OUTCOME_UNKNOWN" || txn == "" || co.Details[0].Key != "refundTransactionId" {
		t.Fatalf("%+v", co)
	}
	if ds, err := reg.Gather(); err != nil || len(ds) != 1 || ds[0].GetName() != "refund_unknown_outcome_total" ||
		ds[0].Metric[0].Label[0].GetValue() != "MOCK" || ds[0].Metric[0].GetCounter().GetValue() != 1 {
		t.Errorf("metric %v, %v", ds, err)
	}
	k.coLog("REFUND_OUTCOME_UNKNOWN", txn)
	giu := "COMPLETED 100000 1 | DELIVERED,DELIVERED | PENDING:100000 | 5 1"
	k.muonTomTat("không rõ", n, giu)
	if co := k.chuoi(`SELECT concat_ws(' ', provider_code, error_message, raw_response) FROM trading.payment_transactions WHERE id = $1`, txn); co != `94 đang xử lý {"ma": "94"}` {
		t.Errorf("dòng REFUND: %s", co)
	}
	for i := range 2 {
		_, err := k.hoan(n, &n.don[i])
		muonMa(t, "hoàn khi đang chờ", err, "409 REFUND_IN_PROGRESS")
	}

	k.luc = k.luc.Add(time.Minute)
	if _, err := k.chot(n, txn, gdHong); err != nil {
		t.Fatal(err)
	}
	k.muonTomTat("chốt FAILED", n, "COMPLETED 0 2 | DELIVERED,DELIVERED | FAILED:100000 | 5 1")
	k.cong.kq = kqXong("HOAN-3")
	if _, err := k.hoan(n, &n.don[0]); err != nil {
		t.Errorf("hoàn lại sau khi chốt FAILED: %v", err)
	}
}

// Không ghi được kết quả (cổng đã trả tiền mà đơn vừa đổi; hay câu từ chối không phải
// chuỗi): lượt hoàn ở lại PENDING, số vẫn giữ, để admin chốt tay.
func TestHoan_ChotHong_ConPending(t *testing.T) {
	k := moKhoHoan(t)
	giu := "COMPLETED 300000 1 | PAID | PENDING:300000 | 5 1"
	n := k.nhomHoan(nil, "PAID 300000")
	k.cong.lucGoi = func() { k.chay(`UPDATE trading.orders SET status = 'PROCESSING' WHERE id = $1`, n.don[0]) }
	_, err := k.hoan(n, nil)
	muonMa(t, "đơn đổi trạng thái lúc gọi cổng", err, "400 INVALID_ORDER_TRANSITION")
	k.coLog("REFUND_SETTLE_FAILED", n.pay.String())
	k.muonTomTat("đơn đổi", n, strings.Replace(giu, "PAID", "PROCESSING", 1))

	n = k.nhomHoan(nil, "PAID 300000")
	k.cong.lucGoi = nil
	k.cong.kq = provider.KetQuaHoan{KetCuc: provider.HoanTuChoi, MaLoi: con("1088"), Loi: jsbody.So(5), Tho: json.RawMessage(`{}`)}
	if _, err := k.hoan(n, nil); httpx.ThanLoiTu(err).Status != 500 {
		t.Errorf("thông điệp cổng là số: %v", err)
	}
	k.muonTomTat("thông điệp lạ", n, giu)
}

// Trong lúc cổng chưa trả lời, lượt hoàn không giữ kết nối nào của pool.
func TestHoan_KhongGiuKetNoi(t *testing.T) {
	k := moKhoHoan(t)
	cfg := k.pool.Config().Copy()
	cfg.MaxConns = 1
	mot, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mot.Close()
	n := k.nhomHoan(nil, "PAID 300000")
	var loi error
	k.cong.lucGoi = func() {
		ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
		defer huy()
		loi = mot.Ping(ctx)
	}
	h := k.hoanTien(mot)
	if _, err := h.Hoan(context.Background(), k.lenh(n, nil)); err != nil || loi != nil {
		t.Errorf("hoàn: %v; truy vấn khác trong lúc chờ cổng: %v", err, loi)
	}
}

// Không đọc được ngày gốc thì chưa gửi gì: từ chối, không phải "không rõ".
func TestNgayGoc_DocHong_KhongGui(t *testing.T) {
	k := moKhoHoan(t)
	dong, err := pgxpool.NewWithConfig(context.Background(), k.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	dong.Close()
	txn := uuid.New()
	kq := k.hoanTien(dong).goiCong(context.Background(), k.cong, tradingdb.PaymentTheoIDRow{ID: uuid.New(), Provider: "VNPAY"}, txn, provider.YeuCauHoan{})
	if kq.KetCuc != provider.HoanTuChoi || *kq.MaLoi != "REFUND_NOT_SENT" || k.cong.goi.Load() != 0 ||
		!strings.HasPrefix(kq.Loi.ChuoiUTF8(), "Không đọc được ngày thanh toán gốc, chưa gửi yêu cầu hoàn: ") {
		t.Errorf("%s %v %s, cổng bị gọi %d lần", kq.KetCuc, *kq.MaLoi, kq.Loi.ChuoiUTF8(), k.cong.goi.Load())
	}
	k.coLog("Refund not sent", txn.String())
}

func TestNgayGoc(t *testing.T) {
	k := moKhoHoan(t)
	tao := time.Date(2026, 11, 1, 17, 0, 1, 0, time.UTC)
	url := func(s string) string { return `{"paymentUrl":"https://vnpay.thu/pay?vnp_Amount=1&` + s + `"}` }
	for _, c := range []struct {
		ten, cong, raw string
		muon           time.Time
	}{
		{"URL cũ", "VNPAY", url("vnp_CreateDate=20261031235959&vnp_X=1"), time.Date(2026, 10, 31, 16, 59, 59, 0, time.UTC)},
		{"rạng sáng", "VNPAY", url("vnp_CreateDate=20261101065959"), time.Date(2026, 10, 31, 23, 59, 59, 0, time.UTC)},
		{"thiếu tham số", "VNPAY", url("vnp_X=1"), tao},
		{"13 chữ số", "VNPAY", url("vnp_CreateDate=2026103123595"), tao},
		{"không phải số", "VNPAY", url("vnp_CreateDate=2026103123595x"), tao},
		{"không phải URL", "VNPAY", `{"paymentUrl":"khong-phai-url"}`, tao},
		{"paymentUrl là số", "VNPAY", `{"paymentUrl":1}`, tao},
		{"raw_response null", "VNPAY", `null`, tao},
		{"không dòng CHARGE", "VNPAY", "", tao},
		{"MoMo không đọc", "MOMO", url("vnp_CreateDate=20261031235959"), tao},
	} {
		n := k.nhomHoan(func(p *payTuy) { p.cong = c.cong }, "PAID 300000")
		if c.raw != "" {
			k.giaoDich(n.pay, "CHARGE", "SUCCESS", "x", c.raw, time.Hour)
			k.giaoDich(n.pay, "CHARGE", "SUCCESS", "x", url("vnp_CreateDate=20200101000000"), time.Minute)
		}
		if _, err := k.hoan(n, nil); err != nil || !k.cong.cuoi.TaoGoc.Equal(c.muon) {
			t.Errorf("%s: %v, %v; muốn %v", c.ten, err, k.cong.cuoi.TaoGoc, c.muon)
		}
	}
}

// ── Chốt tay ────────────────────────────────────────────────────────────────

func (k *khoHoan) chot(n nhomHoan, txn, kq string) (*KetQuaChot, error) {
	return k.h.Chot(context.Background(), LenhChot{PaymentID: n.pay.String(), TxnID: txn, KetQua: kq, GhiChu: jsbody.Chuoi("Đã đối chiếu"), NguoiGoi: k.admin.String(),
		Nguon: audit.Nguon{IP: "1.1.1.1"}})
}

// luotCho giữ soTien của n bằng một lượt hoàn PENDING tuổi tuoi.
func (k *khoHoan) luotCho(n nhomHoan, soTien, raw string, tuoi time.Duration) string {
	k.t.Helper()
	id := k.giaoDich(n.pay, "REFUND", "PENDING", "x", raw, tuoi)
	k.chay(`UPDATE trading.payment_transactions SET amount = $2::text::numeric, raw_response = '{"cu":1}' WHERE id = $1`, id, soTien)
	k.chay(`UPDATE trading.payments SET refunded_amount = refunded_amount + $2::text::numeric WHERE id = $1`, n.pay, soTien)
	return id.String()
}

func TestChot_ThuTuLoi(t *testing.T) {
	k := moKhoHoan(t)
	n, khac := k.nhomHoan(nil, "PAID 300000"), k.nhomHoan(nil)
	la := strings.ToUpper(uuid.NewString())
	if _, err := k.chot(nhomHoan{pay: uuid.New()}, la, gdXong); httpx.ThanLoiTu(err).Status != 404 || httpx.ThanLoiTu(err).Code != "" && httpx.ThanLoiTu(err).Code != "NOT_FOUND" {
		t.Errorf("payment lạ: %+v", httpx.ThanLoiTu(err))
	}
	_, err := k.chot(n, la, gdXong)
	muonMa(t, "giao dịch lạ", err, "404 REFUND_TXN_NOT_FOUND")
	if msg := httpx.ThanLoiTu(err).Msg; msg != "Refund transaction "+la+" not found" {
		t.Errorf("thông điệp %q", msg)
	}
	_, err = k.chot(n, k.giaoDich(khac.pay, "REFUND", "PENDING", "x", `{}`, time.Hour).String(), gdXong)
	muonMa(t, "của payment khác", err, "404 REFUND_TXN_NOT_FOUND")
	_, err = k.chot(n, k.giaoDich(n.pay, "WEBHOOK", "PENDING", "x", `{}`, time.Hour).String(), gdXong)
	muonMa(t, "không phải REFUND", err, "404 REFUND_TXN_NOT_FOUND")
	_, err = k.chot(n, k.giaoDich(n.pay, "REFUND", "SUCCESS", "x", `{}`, 0).String(), gdXong)
	muonMa(t, "đã chốt", err, "409 REFUND_TXN_NOT_PENDING")

	// Cổng chậm nhất 15 s, cộng 30 s: tới đúng mốc mới chốt được.
	txn := k.luotCho(n, "300000", `{}`, 45*time.Second-time.Millisecond)
	_, err = k.chot(n, txn, gdXong)
	co := httpx.ThanLoiTu(err)
	if co.Status != 409 || co.Code != "REFUND_TXN_IN_FLIGHT" || !strings.HasSuffix(co.Msg, "chỉ chốt tay được từ 2026-11-14T03:04:05.679Z") || string(co.Details[0].GiaTri) != `"2026-11-14T03:04:05.679Z"` {
		t.Errorf("còn 1 ms: %+v", co)
	}
	k.luc = k.luc.Add(time.Millisecond)
	if _, err := k.chot(n, txn, gdXong); err != nil {
		t.Errorf("đúng mốc: %v", err)
	}
}

func (k *khoHoan) yeuCau(n nhomHoan, don uuid.UUID, st string) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO trading.refund_requests (id, order_id, user_id, reason_code, reason_text, status, payment_id) VALUES ($1, $2, $3, 'OTHER', 'x', $4::text::trading."RefundRequestStatus", $5)`,
		id, don, n.mua, st, n.pay)
	return id
}

func TestChot_Xong_DuyetYeuCau(t *testing.T) {
	k := moKhoHoan(t)
	n := k.nhomHoan(nil, "DELIVERED 100000", "DELIVERED 200000")
	yc := k.yeuCau(n, n.don[0], "PENDING")
	hoa := strings.ToUpper(yc.String())
	txn := k.luotCho(n, "100000", `{"reason":"Lý do gốc","targetOrderId":"`+n.don[0].String()+`","refundRequestId":"`+hoa+`"}`, time.Hour)
	kq, err := k.chot(n, txn, gdXong)
	if err != nil {
		t.Fatal(err)
	}
	if kq.RefundTransactionID.String() != txn || kq.Result != "SUCCESS" || kq.Amount != "100000" || kq.PaymentStatus != "COMPLETED" || *kq.RefundRequestID != hoa {
		t.Errorf("%+v", kq)
	}
	k.muonTomTat("chốt SUCCESS", n, "COMPLETED 100000 0 | REFUNDED,DELIVERED | SUCCESS:100000 | 5 1")
	if co := k.chuoi(`SELECT concat_ws(' ', raw_response, error_message) FROM trading.payment_transactions WHERE id = $1`, txn); co !=
		`{"cu": 1, "resolution": {"note": "Đã đối chiếu", "result": "SUCCESS", "resolvedAt": "2026-11-14T03:04:05.678Z", "resolvedBy": "`+k.admin.String()+`"}}` {
		t.Errorf("dòng REFUND: %s", co)
	}
	if co := k.chuoi(`SELECT concat_ws(' ', status, admin_user_id = $2, admin_note, trim_scale(refunded_amount), coalesce(provider_refund_id, '-'), processed_at = $3) FROM trading.refund_requests WHERE id = $1`,
		yc, k.admin, k.luc); co != "APPROVED t Đã đối chiếu 100000 - t" {
		t.Errorf("yêu cầu: %s", co)
	}
	if co := k.chuoi(`SELECT concat_ws(' ', aggregate_type, aggregate_id, payload) FROM platform.outbox_events WHERE event_type = 'refund.approved'`); co !=
		fmt.Sprintf(`RefundRequest %s {"amount": "100000", "buyerId": "%s", "orderId": "%s", "paymentId": "%s", "refundRequestId": "%s"}`, hoa, n.mua, n.don[0], n.pay, hoa) {
		t.Errorf("outbox: %s", co)
	}
	if c := k.dem(`SELECT count(*) FROM trading.order_status_histories WHERE order_id = $1 AND reason = 'Refund: Lý do gốc'`, n.don[0]); c != 1 {
		t.Error("lịch sử đơn không giữ lý do gốc")
	}
	k.choAudit()
	if co := k.chuoi(`SELECT string_agg(concat_ws(' ', action, entity_id, old_value, new_value), '|' ORDER BY action) FROM platform.audit_logs`); co !=
		fmt.Sprintf(`payment.refund.resolve %s {"note": "Đã đối chiếu", "amount": "100000", "result": "SUCCESS", "refundRequestId": "%s", "refundTransactionId": "%s"}|`+
			`refund.approved %s {"status": "PENDING"} {"amount": "100000", "status": "APPROVED"}`, n.pay, hoa, txn, hoa) {
		t.Errorf("audit: %s", co)
	}

	// Yêu cầu đã xử lý từ trước: không duyệt lại, không sự kiện, vẫn trả id của nó.
	yc2 := k.yeuCau(n, n.don[1], "REJECTED")
	txn = k.luotCho(n, "200000", `{"targetOrderId":"`+n.don[1].String()+`","refundRequestId":"`+yc2.String()+`"}`, time.Hour)
	if kq, err := k.chot(n, txn, gdXong); err != nil || *kq.RefundRequestID != yc2.String() || kq.PaymentStatus != "REFUNDED" {
		t.Errorf("%+v, %v", kq, err)
	}
	k.muonTomTat("đủ cả nhóm", n, "REFUNDED 300000 1 | REFUNDED,REFUNDED | "+k.chuoi(`SELECT string_agg('SUCCESS:' || trim_scale(amount), ',' ORDER BY id) FROM trading.payment_transactions WHERE payment_id = $1`, n.pay)+" | 4 0")
	if c := k.dem(`SELECT count(*) FROM platform.outbox_events WHERE event_type = 'refund.approved'`); c != 1 {
		t.Errorf("%d sự kiện refund.approved", c)
	}
}

// Chốt một lượt hoàn phần thu thừa: đơn PAID của nhóm vẫn đi tiếp, chỉ gỡ cờ.
func TestChot_NeedsRefund_KhongChuyenDon(t *testing.T) {
	k := moKhoHoan(t)
	n := k.nhomHoan(func(p *payTuy) { p.meta = `{"needsRefund":true}` }, "PAID 200000", "CANCELLED 100000")
	txn := k.luotCho(n, "100000", `{"needsRefund":true,"coveredOrderIds":["`+n.don[1].String()+`"]}`, time.Hour)
	if _, err := k.chot(n, txn, gdXong); err != nil {
		t.Fatal(err)
	}
	k.muonTomTat("chốt phần thu thừa", n, "COMPLETED 100000 1 | PAID,CANCELLED | SUCCESS:100000 | 5 1")
	if m := k.docPay(n.pay).meta; !strings.Contains(m, `"needsRefund": false`) {
		t.Errorf("metadata %s", m)
	}
}

func TestChot_ThatBai_NhaSoGiu(t *testing.T) {
	k := moKhoHoan(t)
	n := k.nhomHoan(nil, "DELIVERED 300000")
	yc := k.yeuCau(n, n.don[0], "PENDING")
	txn := k.luotCho(n, "300000", `{"targetOrderId":"`+n.don[0].String()+`","refundRequestId":"`+yc.String()+`"}`, time.Hour)
	if kq, err := k.chot(n, txn, gdHong); err != nil || kq.Result != "FAILED" || kq.PaymentStatus != "COMPLETED" || *kq.RefundRequestID != yc.String() {
		t.Fatalf("%+v, %v", kq, err)
	}
	k.muonTomTat("chốt FAILED", n, "COMPLETED 0 1 | DELIVERED | FAILED:300000 | 5 1")
	if co := k.chuoi(`SELECT concat_ws(' ', error_message, raw_response->'resolution'->>'result', (SELECT status FROM trading.refund_requests WHERE id = $2)) FROM trading.payment_transactions WHERE id = $1`, txn, yc); co !=
		"Admin chốt FAILED: Đã đối chiếu FAILED PENDING" {
		t.Errorf("%s", co)
	}
}

// Hai admin chốt ngược nhau: đúng một người được, số giữ chỉ được tính một lần.
func TestChot_HaiLanCungLuc(t *testing.T) {
	k := moKhoHoan(t)
	for vong := range 20 {
		n := k.nhomHoan(nil, "PAID 300000")
		txn := k.luotCho(n, "300000", `{}`, time.Hour)
		loi := make([]error, 2)
		var wg sync.WaitGroup
		for i, kq := range []string{gdXong, gdHong} {
			wg.Go(func() { _, loi[i] = k.chot(n, txn, kq) })
		}
		wg.Wait()
		muon := map[bool]string{true: "REFUNDED 300000 1 | REFUNDED | SUCCESS:300000 | 4 0", false: "COMPLETED 0 1 | PAID | FAILED:300000 | 5 1"}[loi[0] == nil]
		if (loi[0] == nil) == (loi[1] == nil) {
			t.Fatalf("vòng %d: %v", vong, loi)
		}
		thua := loi[0]
		if thua == nil {
			thua = loi[1]
		}
		muonMa(t, "người thua", thua, "409 REFUND_TXN_NOT_PENDING")
		k.muonTomTat(fmt.Sprintf("vòng %d", vong), n, muon)
	}
}

// ── HTTP ────────────────────────────────────────────────────────────────────

// Hai route admin qua guard thật và cổng MOCK thật.
func TestHoan_HTTP(t *testing.T) {
	k, ctx := moKhoHoan(t), context.Background()
	d := k.deps(nil)
	d.Voucher = voucher.NewGiamGia(dongHoThu)
	x := k.mayTao(d)
	goi := func(ctx context.Context, method, path, than, tok string) (string, string) {
		rec := x.goi(ctx, "", than, func(r *http.Request) {
			r.Method, r.URL.Path = method, "/api/v1/admin/payments/"+path
			r.Header.Set("Authorization", "Bearer "+tok)
		})
		var tv struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &tv)
		return strings.TrimSpace(fmt.Sprintf("%d %s", rec.Code, tv.Code)), rec.Body.String()
	}
	n := k.nhomHoan(nil, "PAID 300000")
	hoan, lyDo := n.pay.String()+"/refund", `{"reason":"Khách trả hàng"}`
	chot := n.pay.String() + "/refund-transactions/"
	for _, c := range []struct{ ten, method, path, than, tok, muon string }{
		{"hoàn, phiên cũ", "POST", "rac/refund", `{}`, x.tokCu, "401 UNAUTHORIZED"},
		{"hoàn, thân sai trước id rác", "POST", "rac/refund", `{"reason":"ngắn"}`, x.tok, "400 VALIDATION_FAILED"},
		{"hoàn, id rác", "POST", "rac/refund", lyDo, x.tok, "400 BAD_REQUEST"},
		{"chốt, phiên cũ", "PATCH", chot + "rac/resolve", `{}`, x.tokCu, "401 UNAUTHORIZED"},
		{"chốt, thân sai trước id rác", "PATCH", chot + "rac/resolve", `{"result":"x","note":"x"}`, x.tok, "400 VALIDATION_FAILED"},
		{"chốt, id giao dịch rác", "PATCH", chot + "rac/resolve", `{"result":"SUCCESS","note":"x"}`, x.tok, "400 BAD_REQUEST"},
		{"chốt, giao dịch lạ", "PATCH", chot + uuid.NewString() + "/resolve", `{"result":"SUCCESS","note":"x"}`, x.tok, "404 REFUND_TXN_NOT_FOUND"},
	} {
		if co, than := goi(ctx, c.method, c.path, c.than, c.tok); co != c.muon {
			t.Errorf("%s: %s %s, muốn %s", c.ten, co, than, c.muon)
		}
	}
	huy, cancel := context.WithCancel(ctx) // client ngắt giữa chừng: vẫn hoàn trọn
	cancel()
	if co, than := goi(huy, "POST", hoan, lyDo, x.tok); co != "201" || !strings.Contains(than, `"providerRefundId":"MOCK-RFND-`) || !strings.Contains(than, `"amount":"300000"`) {
		t.Errorf("hoàn: %s %s", co, than)
	}
	k.muonTomTat("sau khi hoàn", n, "REFUNDED 300000 2 | REFUNDED | SUCCESS:300000 | 4 0")
	for i := range 5 {
		muon := "400 CANNOT_REFUND"
		if i == 4 {
			muon = "429 TOO_MANY_REQUESTS"
		}
		if co, _ := goi(ctx, "POST", hoan, lyDo, x.tok); co != muon {
			t.Errorf("lượt %d: %s, muốn %s", i+2, co, muon)
		}
	}
	n = k.nhomHoan(nil, "PAID 300000")
	txn := k.luotCho(n, "300000", `{}`, 61*time.Second) // đã quá hạn chờ cổng
	if co, than := goi(ctx, "PATCH", n.pay.String()+"/refund-transactions/"+txn+"/resolve", `{"result":"FAILED","note":"x"}`, x.tok); co != "200" || !strings.Contains(than, `"paymentStatus":"COMPLETED"`) {
		t.Errorf("chốt: %s %s", co, than)
	}
}
