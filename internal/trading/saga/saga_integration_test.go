package saga

// Integration test trên Postgres THẬT; skip khi -short.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func moPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestBat(t *testing.T) {
	pool, ctx := moPool(t), context.Background()
	luc := time.UnixMilli(1794625445678).UTC()
	don, nhom, mua, shop := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	d := Don{ID: don, NhomID: nhom, UserID: mua, ShopID: shop, SoDon: "ORD-1", TenShop: `Shop "Hai" <b>`, TongTien: "1.5000", TienTe: "VND", SoDong: 2, TaoLuc: luc}
	for range 2 { // đơn đã có saga thì bỏ qua
		if err := Bat(ctx, pool, luc.Add(1500*time.Microsecond), d); err != nil {
			t.Fatal(err)
		}
	}
	var co string
	if err := pool.QueryRow(ctx, `SELECT string_agg(concat_ws(' ', saga_type, aggregate_id, current_step, status, completed_steps, compensations_run, coalesce(last_error, '-'),
		started_at, updated_at, completed_at IS NULL, payload = jsonb_build_object('orderNumber', 'ORD-1', 'groupId', $1::text, 'userId', $2::text, 'shopId', $3::text,
		'shopName', 'Shop "Hai" <b>', 'totalPrice', '1.5000', 'currencyCode', 'VND', 'itemCount', 2, 'occurredAt', '2026-11-14T03:04:05.678Z')), '|') FROM trading.saga_states`,
		nhom.String(), mua.String(), shop.String()).Scan(&co); err != nil {
		t.Fatal(err)
	}
	if muon := "OrderPlaced " + don.String() + " order_placed RUNNING {} {} - 2026-11-14 03:04:05.679 2026-11-14 03:04:05.679 t t"; co != muon {
		t.Errorf("saga_states\n co   %s\n muốn %s", co, muon)
	}
}
