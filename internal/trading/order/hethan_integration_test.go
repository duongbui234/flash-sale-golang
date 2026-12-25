package order

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

var logIm = slog.New(slog.DiscardHandler)

func (k *kho) hetHan() *HetHan {
	return NewHetHan(DepsHetHan{DB: k.pool, Chuyen: NewChuyen(ChuyenDeps{Now: dongHoThu, Logger: logIm}), Now: dongHoThu, Logger: logIm})
}

// donCu thêm một đơn trạng thái st, tạo từ HanGiuDon + tre trước bây giờ.
func (k *kho) donCu(st string, tre time.Duration) uuid.UUID {
	k.t.Helper()
	id := k.don(k.shop(k.nguoi()), nil, func(o *donTuy) { o.trangThai = st })
	k.chay(`UPDATE trading.orders SET created_at = $2 WHERE id = $1`, id, dongHoThu().Add(-HanGiuDon-tre))
	return id
}

func (k *kho) nhip(h *HetHan, muon int) {
	k.t.Helper()
	if n, err := h.MotNhip(context.Background()); err != nil || n != muon {
		k.t.Fatalf("một nhịp = %d, %v; muốn %d", n, err, muon)
	}
}

func (k *kho) chuoi(sql string, args ...any) (s string) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func TestHetHanDon_Bien(t *testing.T) {
	k := moKho(t, nil)
	truoc, dung, chua, daTra := k.donCu("PENDING", time.Millisecond), k.donCu("PENDING", 0), k.donCu("PENDING", -time.Millisecond), k.donCu("PAID", time.Hour)
	h := k.hetHan()
	k.nhip(h, 1)
	for id, muon := range map[uuid.UUID]string{truoc: "CANCELLED", dung: "PENDING", chua: "PENDING", daTra: "PAID"} {
		if co := k.chuoi(`SELECT status::text FROM trading.orders WHERE id = $1`, id); co != muon {
			t.Errorf("đơn %s: %s, muốn %s", id, co, muon)
		}
	}
	if co := k.chuoi(`SELECT string_agg(concat_ws(' ', order_id, changed_by, reason, metadata), '|') FROM trading.order_status_histories`); co !=
		truoc.String()+` SYSTEM auto-cancel-timeout {"timeoutMinutes": 15, "gracePeriodSeconds": 30}` {
		t.Errorf("lịch sử %s", co)
	}
	if co := k.chuoi(`SELECT string_agg(event_type || ' ' || aggregate_id, '|') FROM platform.outbox_events`); co != "order.cancelled "+truoc.String() {
		t.Errorf("outbox %s", co)
	}
	k.nhip(h, 0)
}

func TestHetHanDon_101(t *testing.T) {
	k := moKho(t, nil)
	var moiNhat uuid.UUID
	for i := range 101 {
		moiNhat = k.donCu("PENDING", time.Duration(101-i)*time.Second)
	}
	h := k.hetHan()
	k.nhip(h, 100)
	if co := k.chuoi(`SELECT string_agg(id::text, ',') FROM trading.orders WHERE status = 'PENDING'`); co != moiNhat.String() {
		t.Errorf("còn %s, muốn đơn mới nhất %s", co, moiNhat)
	}
	k.nhip(h, 1)
}

// Go và Nest (hay hai pod) cùng quét: SKIP LOCKED chia đơn, mỗi đơn huỷ một lần.
func TestHetHanDon_HaiTienTrinh(t *testing.T) {
	k := moKho(t, nil)
	for i := range 150 {
		k.donCu("PENDING", time.Duration(i+1)*time.Second)
	}
	n := make([]int, 2)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			var err error
			if n[i], err = k.hetHan().MotNhip(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	k.hetHanHet()
	if co := k.chuoi(`SELECT concat_ws(' ', count(*), count(DISTINCT order_id), max(o.version)) FROM trading.order_status_histories h JOIN trading.orders o ON o.id = h.order_id`); co != "150 150 1" {
		t.Errorf("lượt %v: dòng lịch sử, đơn, version = %s; muốn 150 150 1", n, co)
	}
}

func (k *kho) hetHanHet() {
	k.t.Helper()
	for {
		n, err := k.hetHan().MotNhip(context.Background())
		if err != nil {
			k.t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

// Một đơn hỏng làm cả lô lùi lại, nhịp sau thử lại (NB-135): lỗi chỉ vào log.
func TestHetHanDon_MotDonHong_RollbackCaLo(t *testing.T) {
	k := moKho(t, nil)
	k.donCu("PENDING", 3*time.Second)
	hong := k.donCu("PENDING", 2*time.Second)
	k.donCu("PENDING", time.Second)
	k.chay(fmt.Sprintf(`ALTER TABLE trading.order_status_histories ADD CONSTRAINT hong CHECK (order_id <> '%s')`, hong))
	h := k.hetHan()
	if n, err := h.MotNhip(context.Background()); err == nil || n != 0 {
		t.Errorf("một nhịp = %d, %v; muốn lỗi", n, err)
	}
	if co := k.chuoi(`SELECT concat_ws(' ', count(*) FILTER (WHERE status = 'PENDING'), (SELECT count(*) FROM trading.order_status_histories), (SELECT count(*) FROM platform.outbox_events)) FROM trading.orders`); co != "3 0 0" {
		t.Errorf("PENDING, lịch sử, outbox = %s; muốn 3 0 0", co)
	}
	k.chay(`ALTER TABLE trading.order_status_histories DROP CONSTRAINT hong`)
	k.nhip(h, 3)
}

// Webhook đang giữ đơn thì bỏ qua đơn đó, không chờ.
func TestHetHanDon_DonDangKhoa_BoQua(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	giu, tuDo := k.donCu("PENDING", 2*time.Second), k.donCu("PENDING", time.Second)
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM trading.orders WHERE id = $1 FOR UPDATE`, giu); err != nil {
		t.Fatal(err)
	}
	k.nhip(k.hetHan(), 1)
	if co := k.chuoi(`SELECT status::text FROM trading.orders WHERE id = $1`, tuDo); co != "CANCELLED" {
		t.Errorf("đơn tự do: %s", co)
	}
}

func TestHetHanDon_Job(t *testing.T) {
	if j := NewHetHan(DepsHetHan{}).Job(); j.Ten != "order-expiry" || j.BieuThuc != "0 * * * * *" {
		t.Errorf("job %q %q", j.Ten, j.BieuThuc)
	}
}
