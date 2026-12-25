package stock

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb); skip khi -short.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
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
