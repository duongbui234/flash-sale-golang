package order

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const khoaHoanTatThu = "cron:order-auto-complete"

func (k *kho) hoanTat(rdb *goredis.Client, log *slog.Logger) *HoanTat {
	c, _ := k.chuyenDu(rdb)
	return NewHoanTat(DepsHoanTat{DB: k.pool, Redis: rdb, Chuyen: c, Now: dongHoThu, Logger: log})
}

// daGiaoLuc tạo đơn DELIVERED đã giao lúc luc, một dòng n cái của sku.
func (k *kho) daGiaoLuc(shop uuid.UUID, luc *time.Time, sku uuid.UUID, n int) uuid.UUID {
	k.t.Helper()
	id := k.don(shop, nil, func(o *donTuy) { o.trangThai = "DELIVERED" })
	k.chay(`UPDATE trading.orders SET delivered_at = $2 WHERE id = $1`, id, luc)
	k.hangTu(id, sku, n, `{}`)
	return id
}

func (k *kho) trangThai(id uuid.UUID) (st string) {
	k.t.Helper()
	k.mot(&st, `SELECT status::text FROM trading.orders WHERE id = $1`, id)
	return st
}

func moHoanTat(t *testing.T) (*kho, *goredis.Client, uuid.UUID, uuid.UUID) {
	t.Helper()
	rdb := testredis.DB15(t)
	k := moKho(t, rdb)
	shop := k.shop(k.nguoi())
	return k, rdb, shop, k.skuKho(shop, "00000000-0000-4000-8000-00000000000a", 1000, 500)
}

func TestTuHoanTat_Bien(t *testing.T) {
	k, rdb, shop, sku := moHoanTat(t)
	han := dongHoThu().Add(-7 * 24 * time.Hour)
	truoc, sau := han.Add(-time.Millisecond), han.Add(time.Millisecond)
	qua, dung, chua, rong := k.daGiaoLuc(shop, &truoc, sku, 2), k.daGiaoLuc(shop, &han, sku, 1), k.daGiaoLuc(shop, &sau, sku, 1), k.daGiaoLuc(shop, nil, sku, 1)
	n, err := k.hoanTat(rdb, slog.New(slog.DiscardHandler)).MotNhip(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("n = %d, %v", n, err)
	}
	if co := strings.Join([]string{k.trangThai(qua), k.trangThai(dung), k.trangThai(chua), k.trangThai(rong)}, " "); co != "COMPLETED DELIVERED DELIVERED DELIVERED" {
		t.Errorf("quá 1 ms, đúng 7 ngày, còn 1 ms, thiếu delivered_at: %s", co)
	}
	var ls string
	k.mot(&ls, `SELECT concat_ws(' ', h.reason, h.changed_by, h.metadata, (SELECT concat_ws(' ', total_stock, reserved_stock) FROM catalog.inventories))
		FROM trading.order_status_histories h`)
	if ls != "auto-complete-7d SYSTEM null 998 498" {
		t.Errorf("lịch sử, kho: %s", ls)
	}
	if rdb.Exists(context.Background(), khoaHoanTatThu).Val() != 0 {
		t.Error("khoá chưa nhả")
	}
}

func TestTuHoanTat_101(t *testing.T) {
	k, rdb, shop, sku := moHoanTat(t)
	goc := dongHoThu().Add(-30 * 24 * time.Hour)
	var moiNhat uuid.UUID
	for i := range 101 {
		luc := goc.Add(time.Duration(i) * time.Minute)
		moiNhat = k.daGiaoLuc(shop, &luc, sku, 1)
	}
	h := k.hoanTat(rdb, slog.New(slog.DiscardHandler))
	for i, muon := range []int{100, 1, 0} {
		if n, err := h.MotNhip(context.Background()); err != nil || n != muon {
			t.Fatalf("nhịp %d: %d, %v; muốn %d", i+1, n, err, muon)
		}
		if st := k.trangThai(moiNhat); i == 0 && st != "DELIVERED" {
			t.Errorf("nhịp đầu lấy cả đơn mới nhất (%s): phải cũ trước", st)
		}
	}
}

// Một đơn thiếu số giữ: nó ở nguyên DELIVERED, các đơn khác vẫn hoàn tất, kho không âm.
func TestTuHoanTat_MotDonHong_LamTiep(t *testing.T) {
	k, rdb, shop, sku := moHoanTat(t)
	thieu := k.skuKho(shop, "00000000-0000-4000-8000-00000000000b", 10, 1)
	luc := []time.Time{dongHoThu().Add(-10 * 24 * time.Hour), dongHoThu().Add(-9 * 24 * time.Hour), dongHoThu().Add(-8 * 24 * time.Hour)}
	a, hong, b := k.daGiaoLuc(shop, &luc[0], sku, 1), k.daGiaoLuc(shop, &luc[1], sku, 1), k.daGiaoLuc(shop, &luc[2], sku, 1)
	k.hangTu(hong, thieu, 2, `{}`)
	var log strings.Builder
	n, err := k.hoanTat(rdb, slog.New(slog.NewTextHandler(&log, nil))).MotNhip(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("n = %d, %v", n, err)
	}
	if co := strings.Join([]string{k.trangThai(a), k.trangThai(hong), k.trangThai(b)}, " "); co != "COMPLETED DELIVERED COMPLETED" {
		t.Errorf("%s", co)
	}
	var kho string
	k.mot(&kho, `SELECT string_agg(concat_ws(' ', total_stock, reserved_stock), ', ' ORDER BY sku_id) FROM catalog.inventories`)
	if kho != "998 498, 10 1" {
		t.Errorf("kho: %s", kho)
	}
	if !strings.Contains(log.String(), "level=WARN") || !strings.Contains(log.String(), hong.String()) {
		t.Errorf("không cảnh báo đơn hỏng: %s", log.String())
	}
}

func TestTuHoanTat_KhoaDangGiu_BoQua(t *testing.T) {
	k, rdb, shop, sku := moHoanTat(t)
	ctx, luc := context.Background(), dongHoThu().Add(-8*24*time.Hour)
	id := k.daGiaoLuc(shop, &luc, sku, 1)
	if err := rdb.Set(ctx, khoaHoanTatThu, "pod-khac", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	n, err := k.hoanTat(rdb, slog.New(slog.DiscardHandler)).MotNhip(ctx)
	if err != nil || n != 0 || k.trangThai(id) != "DELIVERED" || rdb.Get(ctx, khoaHoanTatThu).Val() != "pod-khac" {
		t.Errorf("n = %d, %v; đơn %s, khoá %q", n, err, k.trangThai(id), rdb.Get(ctx, khoaHoanTatThu).Val())
	}
}

func TestTuHoanTat_Job(t *testing.T) {
	k, rdb, shop, sku := moHoanTat(t)
	luc := dongHoThu().Add(-8 * 24 * time.Hour)
	id := k.daGiaoLuc(shop, &luc, sku, 1)
	j := k.hoanTat(rdb, slog.New(slog.DiscardHandler)).Job()
	if worker.OrderAutoComplete != "order-auto-complete" || j.Ten != worker.OrderAutoComplete || j.BieuThuc != "0 0 * * * *" {
		t.Errorf("job %s %q", j.Ten, j.BieuThuc)
	}
	j.Chay(context.Background())
	if st := k.trangThai(id); st != "COMPLETED" {
		t.Errorf("đơn %s", st)
	}
	chet := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	defer chet.Close()
	if _, err := k.hoanTat(chet, slog.New(slog.DiscardHandler)).MotNhip(context.Background()); err == nil {
		t.Error("Redis chết mà nhịp không báo lỗi")
	}
}
