package checkout

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb); skip khi -short.

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

var dongHoThu = func() time.Time { return time.UnixMilli(1794625445678).UTC() }

type kho struct {
	t    *testing.T
	pool *pgxpool.Pool
	au   *audit.Bo
	s    *service
}

var logRong = slog.New(slog.DiscardHandler)

func (k *kho) deps() Deps {
	return Deps{DB: k.pool, Now: dongHoThu, Env: "development", Logger: logRong, Audit: k.au, Gio: cart.NewMuaHang(k.pool, dongHoThu)}
}

func moKho(t *testing.T) *kho {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	k := &kho{t: t, pool: pool, au: audit.New(pool, dongHoThu, logRong)}
	t.Cleanup(func() { // chạy trước pool.Close: chờ goroutine audit
		if err := k.au.Cho(context.Background()); err != nil {
			t.Error(err)
		}
	})
	k.s = newService(k.deps())
	return k
}

func (k *kho) chay(sql string, args ...any) {
	k.t.Helper()
	if _, err := k.pool.Exec(context.Background(), sql, args...); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
}

func (k *kho) nguoi() uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!', now())`, id, id.String()+"@test")
	return id
}

// gio tạo giỏ của uid với các dòng (shop, giá, số lượng, chọn).
func (k *kho) gio(uid uuid.UUID, status string, dong ...dongGioThu) {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO trading.carts (id, user_id, status, updated_at) VALUES ($1, $2, $3::text::trading."CartStatus", now())`, id, uid, status)
	for _, d := range dong {
		k.chay(`INSERT INTO trading.cart_items (cart_id, shop_id, shop_name, sku_id, price, quantity, is_selected, updated_at)
			VALUES ($1, $2, 'S', $3, $4::text::numeric, $5, $6, now())`, id, d.shop, uuid.New(), d.gia, d.so, d.chon)
	}
}

type dongGioThu struct {
	shop uuid.UUID
	gia  string
	so   int
	chon bool
}

func (k *kho) xemTruoc(uid uuid.UUID, ma ...string) string {
	k.t.Helper()
	x, err := k.s.XemTruoc(context.Background(), uid, ma)
	if err != nil {
		k.t.Fatal(err)
	}
	b, err := json.Marshal(x)
	if err != nil {
		k.t.Fatal(err)
	}
	return string(b)
}

const gioTrong = `{"perOrder":[],"breakdown":{"platform":"0","shop":{},"shipping":"0"},"totalDiscount":"0","finalAmount":"0","warnings":[],"blocking":["Cart trống"]}`

func TestXemTruoc_KhongTaoGio(t *testing.T) {
	k := moKho(t)
	chuaCo, khongChon, daKhoa := k.nguoi(), k.nguoi(), k.nguoi()
	k.gio(khongChon, "ACTIVE", dongGioThu{uuid.New(), "1000", 1, false})
	k.gio(daKhoa, "CHECKOUT", dongGioThu{uuid.New(), "1000", 1, true})
	for ten, uid := range map[string]uuid.UUID{"chưa có giỏ": chuaCo, "không chọn dòng nào": khongChon, "giỏ không ACTIVE": daKhoa} {
		if co := k.xemTruoc(uid, "X"); co != gioTrong {
			t.Errorf("%s: %s", ten, co)
		}
	}
	var n int
	if err := k.pool.QueryRow(context.Background(), `SELECT count(*) FROM trading.carts`).Scan(&n); err != nil || n != 2 {
		t.Errorf("số giỏ = %d (%v), muốn vẫn 2", n, err)
	}
}

func TestXemTruoc_CoMa(t *testing.T) {
	k := moKho(t)
	uid, shop, camp, cp := k.nguoi(), uuid.New(), uuid.New(), uuid.New()
	k.gio(uid, "ACTIVE", dongGioThu{shop, "120000.5", 3, true}, dongGioThu{uuid.New(), "5000", 9, false})
	k.chay(`INSERT INTO marketing.campaigns (id, name, start_date, end_date) VALUES ($1, 'c', '2026-01-01', '2027-01-01')`, camp)
	k.chay(`INSERT INTO marketing.coupons (id, campaign_id, code, type, discount_value) VALUES ($1, $2, 'PT', 'PERCENTAGE', 12.5)`, cp, camp)
	k.chay(`INSERT INTO marketing.voucher_wallets (user_id, coupon_id, expires_at) VALUES ($1, $2, '2027-01-01')`, uid, cp)
	// 360001.5 × 12,5% = 45000.1875 ⇒ 45000.
	muon := `{"perOrder":[{"shopId":"` + shop.String() + `","discount":"45000","shippingFee":"30000"}],` +
		`"breakdown":{"platform":"45000","shop":{},"shipping":"0"},"totalDiscount":"45000","finalAmount":"345001.5","warnings":[],"blocking":[]}`
	if co := k.xemTruoc(uid, "PT"); co != muon {
		t.Errorf("co   %s\nmuốn %s", co, muon)
	}
}
