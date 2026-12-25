package payment

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/trading/order"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// quaHan đặt expired_at = now + lech.
func (k *kho) quaHan(id uuid.UUID, lech time.Duration) {
	k.t.Helper()
	k.chay(`UPDATE trading.payments SET expired_at = $2 WHERE id = $1`, id, dongHoThu().Add(lech))
}

func (k *kho) hetHan(lo int) *HetHan {
	return NewHetHan(DepsHetHan{DB: k.pool, Redis: testredis.DB15(k.t), Env: "development", Now: dongHoThu, Logger: logRong,
		Chuyen: order.NewChuyen(order.ChuyenDeps{Now: dongHoThu, Logger: logRong}), PhutHan: 15, LoToiDa: lo, GiuKhoa: 50 * time.Second})
}

func (k *kho) nhip(h *HetHan, muon int) {
	k.t.Helper()
	if n, err := h.MotNhip(context.Background()); err != nil || n != muon {
		k.t.Fatalf("một nhịp = %d, %v; muốn %d", n, err, muon)
	}
}

func TestHetHan_Bien(t *testing.T) {
	k := moKho(t)
	var ds []uuid.UUID
	for _, lech := range []time.Duration{-time.Millisecond, 0, time.Millisecond} {
		id, _ := k.nhom("VNPAY", "PENDING", `null`, "PENDING")
		k.quaHan(id, lech)
		ds = append(ds, id)
	}
	k.nhip(k.hetHan(100), 1)
	for i, muon := range []string{"EXPIRED", "PENDING", "PENDING"} {
		if d := k.docPay(ds[i]); d.st != muon {
			t.Errorf("payment %d: %s, muốn %s", i, d.st, muon)
		}
	}
}

func TestHetHan_DongPaymentVaDon(t *testing.T) {
	k := moKho(t)
	pay, dons := k.nhom("MOMO", "PENDING", `{"returnUrl":"u"}`, "PENDING", "PAID", "PENDING", "CANCELLED")
	k.quaHan(pay, -time.Minute)
	daDong, _ := k.nhom("MOMO", "FAILED", `null`, "PENDING") // không còn PENDING: bỏ qua
	k.quaHan(daDong, -time.Hour)
	h := k.hetHan(100)
	k.nhip(h, 1)
	if d := k.docPay(pay); d.st != "EXPIRED" || d.maLoi != "TIMEOUT" || d.ver != 1 || d.hong == nil || !d.hong.Equal(dongHoThu()) || d.meta != `{"returnUrl": "u"}` {
		t.Errorf("payment %+v", d)
	}
	if d := k.docPay(daDong); d.st != "FAILED" || d.ver != 0 {
		t.Errorf("payment đã đóng bị đụng: %+v", d)
	}
	if st := k.trangThaiDon(dons); st != "CANCELLED,PAID,CANCELLED,CANCELLED" {
		t.Errorf("đơn %s", st)
	}
	if n := k.dem(`SELECT count(*) FROM trading.order_status_histories WHERE order_id = ANY($1) AND changed_by = 'PAYMENT_EXPIRY_CRON'
		AND reason = 'Payment timeout 15 phút' AND metadata = jsonb_build_object('paymentId', $2::text, 'expiredAt', '2026-11-14T03:03:05.678Z')`, dons, pay.String()); n != 2 {
		t.Errorf("%d dòng lịch sử đúng, muốn 2", n)
	}
	if n := k.dem(`SELECT count(*) FROM platform.outbox_events WHERE event_type = 'order.cancelled'`); n != 2 {
		t.Errorf("%d sự kiện order.cancelled, muốn 2", n)
	}
	if n := h.d.Redis.Exists(context.Background(), khoaHetHan).Val(); n != 0 {
		t.Error("nhịp xong mà khoá Redis còn")
	}
	k.nhip(h, 0)
}

// Một payment hỏng thì lùi trọn phần của nó, các payment sau vẫn đóng.
func TestHetHan_MotCaiHong_LamTiep(t *testing.T) {
	k := moKho(t)
	var pays []uuid.UUID
	var dons [][]uuid.UUID
	for i := range 3 {
		p, d := k.nhom("MOCK", "PENDING", `null`, "PENDING")
		k.quaHan(p, -time.Duration(3-i)*time.Minute)
		pays, dons = append(pays, p), append(dons, d)
	}
	k.chay(fmt.Sprintf(`ALTER TABLE trading.order_status_histories ADD CONSTRAINT hong CHECK (order_id <> '%s')`, dons[1][0]))
	k.nhip(k.hetHan(100), 2)
	for i, muon := range []string{"EXPIRED CANCELLED", "PENDING PENDING", "EXPIRED CANCELLED"} {
		if co := k.docPay(pays[i]).st + " " + k.trangThaiDon(dons[i]); co != muon {
			t.Errorf("payment %d: %s, muốn %s", i, co, muon)
		}
	}
}

func TestHetHan_LoCuTruoc(t *testing.T) {
	k := moKho(t)
	var ds []uuid.UUID
	for _, phut := range []int{1, 3, 2} {
		p, _ := k.nhom("MOCK", "PENDING", `null`, "PENDING")
		k.quaHan(p, -time.Duration(phut)*time.Minute)
		ds = append(ds, p)
	}
	h := k.hetHan(2)
	k.nhip(h, 2)
	if a, b, c := k.docPay(ds[0]).st, k.docPay(ds[1]).st, k.docPay(ds[2]).st; a != "PENDING" || b != "EXPIRED" || c != "EXPIRED" {
		t.Errorf("sau nhịp đầu: %s %s %s", a, b, c)
	}
	k.nhip(h, 1)
}

func TestHetHan_KhoaDangGiu_BoQua(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	p, _ := k.nhom("MOCK", "PENDING", `null`, "PENDING")
	k.quaHan(p, -time.Minute)
	h := k.hetHan(100)
	rdb := h.d.Redis
	if err := rdb.Set(ctx, khoaHetHan, "pod-nest", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	k.nhip(h, 0)
	if d := k.docPay(p); d.st != "PENDING" || rdb.Get(ctx, khoaHetHan).Val() != "pod-nest" {
		t.Errorf("payment %s, khoá %q", d.st, rdb.Get(ctx, khoaHetHan).Val())
	}
	rdb.Del(ctx, khoaHetHan)
	k.nhip(h, 1)
}

// Webhook chốt payment sau khi cron đã đọc danh sách: cron thua, không huỷ đơn.
func TestHetHan_ThuaIPN(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	p, dons := k.nhom("VNPAY", "PENDING", `null`, "PENDING")
	k.quaHan(p, -time.Minute)
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE trading.payments SET status = 'COMPLETED', version = version + 1 WHERE id = $1`, p); err != nil {
		t.Fatal(err)
	}
	h, xong := k.hetHan(100), make(chan string, 1)
	go func() {
		n, err := h.MotNhip(ctx)
		xong <- fmt.Sprint(n, err)
	}()
	k.choKhoa(1)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if co := <-xong; co != "0 <nil>" {
		t.Errorf("một nhịp = %s, muốn 0", co)
	}
	if d := k.docPay(p); d.st != "COMPLETED" || d.ver != 1 || k.trangThaiDon(dons) != "PENDING" {
		t.Errorf("payment %+v, đơn %s", d, k.trangThaiDon(dons))
	}
}

func TestHetHan_Job(t *testing.T) {
	j := NewHetHan(DepsHetHan{}).Job()
	if j.Ten != "payment-expiry" || j.BieuThuc != "0 * * * * *" {
		t.Errorf("job %q %q", j.Ten, j.BieuThuc)
	}
}
