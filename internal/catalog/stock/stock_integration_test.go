package stock

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb); skip khi -short.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

type kho struct {
	t    *testing.T
	pool *pgxpool.Pool
	sp   uuid.UUID
}

func moKho(t *testing.T) *kho {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	k := &kho{t: t, pool: pool, sp: uuid.New()}
	chu, shop := uuid.New(), uuid.New()
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, 'chu@test', '!', now())`, chu)
	k.chay(`INSERT INTO catalog.shops (id, owner_id, name, updated_at) VALUES ($1, $2, 'S', now())`, shop, chu)
	k.chay(`INSERT INTO catalog.products (id, shop_id, name, slug, updated_at) VALUES ($1, $2, 'SP', 'sp', now())`, k.sp, shop)
	return k
}

func (k *kho) chay(sql string, args ...any) {
	k.t.Helper()
	if _, err := k.pool.Exec(context.Background(), sql, args...); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
}

func (k *kho) sku(tong, giu int) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes) VALUES ($1, $2, $3, 1, 1, '{}')`, id, k.sp, id.String())
	k.chay(`INSERT INTO catalog.inventories (sku_id, total_stock, reserved_stock, updated_at) VALUES ($1, $2, $3, '2026-01-01')`, id, tong, giu)
	return id
}

func (k *kho) doc(sql string, args ...any) (s string) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func (k *kho) giu(sku, don uuid.UUID, n int32) error {
	return Giu(context.Background(), k.pool, sku, n, don, "nguoi-mua", "checkout")
}

func TestGiu_VuaDu(t *testing.T) {
	k := moKho(t)
	sku, khac, don := k.sku(10, 7), k.sku(10, 0), uuid.New()
	if err := k.giu(sku, don, 3); err != nil {
		t.Fatal(err)
	}
	if co := k.doc(`SELECT concat_ws(' ', total_stock, reserved_stock, updated_at > '2026-01-01') FROM catalog.inventories WHERE sku_id = $1`, sku); co != "10 10 t" {
		t.Errorf("kho %s", co)
	}
	if co := k.doc(`SELECT reserved_stock::text FROM catalog.inventories WHERE sku_id = $1`, khac); co != "0" {
		t.Errorf("SKU khác bị giữ %s", co)
	}
	h := sha256.Sum256([]byte(don.String() + ":" + sku.String() + ":RESERVE"))
	muon := fmt.Sprintf("%s RESERVE -3 0 %s nguoi-mua checkout %s", sku, don, hex.EncodeToString(h[:]))
	if co := k.doc(`SELECT concat_ws(' ', sku_id, change_type, delta, balance_after, order_id, actor_id, reason, idempotency_key, warehouse_id) FROM catalog.inventory_ledger`); co != muon {
		t.Errorf("ledger\n co   %s\n muốn %s", co, muon)
	}
}

func TestGiu_HetHang(t *testing.T) {
	k := moKho(t)
	thieu1 := k.sku(10, 8)
	for ten, sku := range map[string]uuid.UUID{"thiếu 1": thieu1, "không có dòng kho": uuid.New()} {
		if err := k.giu(sku, uuid.New(), 3); !errors.Is(err, ErrHetHang) {
			t.Errorf("%s: %v, muốn ErrHetHang", ten, err)
		}
	}
	if co := k.doc(`SELECT concat_ws(' ', reserved_stock, (SELECT count(*) FROM catalog.inventory_ledger)) FROM catalog.inventories WHERE sku_id = $1`, thieu1); co != "8 0" {
		t.Errorf("hết hàng mà vẫn ghi: %s", co)
	}
}

// Gọi lại cho cùng đơn và SKU: kho trừ lần hai, ledger thì không (NB-138).
func TestGiu_GoiLai(t *testing.T) {
	k := moKho(t)
	sku, don := k.sku(10, 0), uuid.New()
	for range 2 {
		if err := k.giu(sku, don, 2); err != nil {
			t.Fatal(err)
		}
	}
	if co := k.doc(`SELECT concat_ws(' ', reserved_stock, (SELECT count(*) FROM catalog.inventory_ledger)) FROM catalog.inventories`); co != "4 1" {
		t.Errorf("%s, muốn giữ 4 và một dòng ledger", co)
	}
}

func TestGiu_DongThoi(t *testing.T) {
	k := moKho(t)
	sku := k.sku(10, 0)
	var duoc atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			switch err := k.giu(sku, uuid.New(), 1); {
			case err == nil:
				duoc.Add(1)
			case !errors.Is(err, ErrHetHang):
				t.Error(err)
			}
		})
	}
	wg.Wait()
	co := k.doc(`SELECT concat_ws(' ', reserved_stock, (SELECT count(*) FROM catalog.inventory_ledger), (SELECT min(balance_after) FROM catalog.inventory_ledger)) FROM catalog.inventories`)
	if duoc.Load() != 10 || co != "10 10 0" {
		t.Errorf("%d lượt được, kho %s; muốn 10 và \"10 10 0\"", duoc.Load(), co)
	}
}

var lucBan = time.Date(2026, 11, 14, 3, 4, 5, 678e6, time.UTC)

func (k *kho) ban(sku, don uuid.UUID, n int32) error {
	return pgx.BeginFunc(context.Background(), k.pool, func(tx pgx.Tx) error {
		return BanXong(context.Background(), tx, sku, n, don, "SYSTEM", "order.completed", lucBan)
	})
}

// so đọc "total reserved | sold SKU, sold sản phẩm, updated_at sản phẩm | số dòng ledger".
func (k *kho) so(sku uuid.UUID) string {
	return k.doc(`SELECT concat_ws(' | ', concat_ws(' ', i.total_stock, i.reserved_stock), concat_ws(' ', s.sold_count, p.sold_count, p.updated_at),
			(SELECT count(*) FROM catalog.inventory_ledger))
		FROM catalog.inventories i JOIN catalog.product_skus s ON s.id = i.sku_id JOIN catalog.products p ON p.id = s.product_id WHERE i.sku_id = $1`, sku)
}

func TestBanXong(t *testing.T) {
	k := moKho(t)
	sku, khac, don := k.sku(10, 3), k.sku(5, 5), uuid.New()
	if err := k.ban(sku, don, 2); err != nil {
		t.Fatal(err)
	}
	if co := k.so(sku); co != "8 1 | 2 2 2026-11-14 03:04:05.678 | 1" {
		t.Errorf("sau khi bán: %s", co)
	}
	if co := k.so(khac); !strings.HasPrefix(co, "5 5 | 0 ") {
		t.Errorf("SKU khác bị đổi: %s", co)
	}
	h := sha256.Sum256([]byte(don.String() + ":" + sku.String() + ":COMMIT"))
	muon := fmt.Sprintf("COMMIT -2 7 %s SYSTEM order.completed %s", don, hex.EncodeToString(h[:]))
	if co := k.doc(`SELECT concat_ws(' ', change_type, delta, balance_after, order_id, actor_id, reason, idempotency_key) FROM catalog.inventory_ledger`); co != muon {
		t.Errorf("ledger\n co   %s\n muốn %s", co, muon)
	}
	if co := k.doc(`SELECT (updated_at > '2026-01-01' AND updated_at <> '2026-11-14 03:04:05.678')::text FROM catalog.inventories WHERE sku_id = $1`, sku); co != "true" {
		t.Error("inventories.updated_at phải là giờ của DB")
	}
}

func TestBanXong_ThieuGiu(t *testing.T) {
	k := moKho(t)
	sku := k.sku(10, 1)
	truoc := k.so(sku)
	for ten, s := range map[string]uuid.UUID{"giữ thiếu": sku, "không có dòng kho": uuid.New()} {
		if err := k.ban(s, uuid.New(), 2); !errors.Is(err, ErrThieuGiu) {
			t.Errorf("%s: %v, muốn ErrThieuGiu", ten, err)
		}
	}
	if co := k.so(sku); co != truoc {
		t.Errorf("hỏng mà vẫn ghi: %s, trước %s", co, truoc)
	}
}

// Đơn có hai dòng cùng SKU: kho trừ cả hai, ledger và sold_count chỉ tính dòng
// đầu (NB-146).
func TestBanXong_GoiLai(t *testing.T) {
	k := moKho(t)
	sku, don := k.sku(10, 5), uuid.New()
	for range 2 {
		if err := k.ban(sku, don, 2); err != nil {
			t.Fatal(err)
		}
	}
	if co := k.so(sku); !strings.HasPrefix(co, "6 1 | 2 2 ") || !strings.HasSuffix(co, "| 1") {
		t.Errorf("%s, muốn kho 6 1, sold 2 2, một dòng ledger", co)
	}
}

// Số lượng 0 hay âm là lỗi của bên gọi: không được cộng ngược vào kho.
func TestSoLuongKhongDuong(t *testing.T) {
	k := moKho(t)
	sku := k.sku(10, 5)
	truoc := k.so(sku)
	for _, n := range []int32{0, -1} {
		if err := k.giu(sku, uuid.New(), n); err == nil {
			t.Errorf("Giu %d không báo lỗi", n)
		}
		if err := k.ban(sku, uuid.New(), n); err == nil {
			t.Errorf("BanXong %d không báo lỗi", n)
		}
	}
	if co := k.so(sku); co != truoc {
		t.Errorf("kho đổi: %s, trước %s", co, truoc)
	}
}

// Trả kho: reserved không xuống dưới 0; gọi lại thì ledger giữ một dòng nhưng kho trừ
// nữa (NB-169); SKU không có dòng kho thì bỏ qua.
func TestTra(t *testing.T) {
	k := moKho(t)
	ctx := context.Background()
	sku, don := k.sku(20, 5), uuid.New()
	doc := func() (giu, dong int) {
		t.Helper()
		if err := k.pool.QueryRow(ctx, `SELECT reserved_stock, (SELECT count(*) FROM catalog.inventory_ledger) FROM catalog.inventories WHERE sku_id = $1`, sku).Scan(&giu, &dong); err != nil {
			t.Fatal(err)
		}
		return giu, dong
	}
	co, err := Tra(ctx, k.pool, sku, 3, don, "khach", "huỷ")
	if giu, dong := doc(); err != nil || !co || giu != 2 || dong != 1 {
		t.Fatalf("lần đầu: %v, %v, giữ %d, %d dòng ledger", co, err, giu, dong)
	}
	var loai, nguoi, lyDo, khoa string
	var delta, con int
	if err := k.pool.QueryRow(ctx, `SELECT change_type::text, delta, balance_after, actor_id, reason, idempotency_key FROM catalog.inventory_ledger`).Scan(&loai, &delta, &con, &nguoi, &lyDo, &khoa); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte(don.String() + ":" + sku.String() + ":RELEASE"))
	if loai != "RELEASE" || delta != 3 || con != 18 || nguoi != "khach" || lyDo != "huỷ" || khoa != hex.EncodeToString(h[:]) {
		t.Errorf("ledger = %s %d %d %s %s %s", loai, delta, con, nguoi, lyDo, khoa)
	}
	if _, err := Tra(ctx, k.pool, sku, 3, don, "khach", "huỷ"); err != nil {
		t.Fatal(err)
	}
	if giu, dong := doc(); giu != 0 || dong != 1 {
		t.Errorf("lần hai: giữ %d, %d dòng ledger; muốn 0, 1", giu, dong)
	}
	if co, err := Tra(ctx, k.pool, uuid.New(), 1, don, "khach", "huỷ"); err != nil || co {
		t.Errorf("SKU không có dòng kho ⇒ %v, %v; muốn false, nil", co, err)
	}
	if _, err := Tra(ctx, k.pool, sku, 0, don, "khach", "huỷ"); err == nil {
		t.Error("số lượng 0 phải lỗi")
	}
}
