package order

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb) và Redis DB 15 (test/testredis); skip khi -short.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

const msGoc int64 = 1794625445678

var dongHoThu = func() time.Time { return time.UnixMilli(msGoc).UTC() }

type kho struct {
	t    *testing.T
	pool *pgxpool.Pool
	s    *service
	seq  int
}

func moKho(t *testing.T, rdb *goredis.Client) *kho {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	return &kho{t: t, pool: pool, s: &service{q: tradingdb.New(pool), dong: &storeDong{db: pool}, rdb: rdb,
		now: dongHoThu, loc: time.UTC}}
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
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`,
		id, id.String()+"@order.test")
	return id
}

func (k *kho) shop(chu uuid.UUID) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO catalog.shops (id, owner_id, name, status, deleted, updated_at)
		VALUES ($1, $2, 'Shop đơn', 1, 0, '2026-09-19 09:00:00')`, id, chu)
	return id
}

// donTuy là một đơn PENDING tạo lúc msGoc, trừ khi sua đổi.
type donTuy struct {
	nguoi, nhom *uuid.UUID
	trangThai   string
	tao, sua    time.Time
}

func (k *kho) don(shop uuid.UUID, nguoi *uuid.UUID, sua func(*donTuy)) uuid.UUID {
	k.t.Helper()
	o := donTuy{nguoi: nguoi, trangThai: "PENDING", tao: dongHoThu(), sua: dongHoThu()}
	if sua != nil {
		sua(&o)
	}
	k.seq++
	id := uuid.New()
	k.chay(`INSERT INTO trading.orders (id, order_number, group_id, user_id, shop_id, shop_name, sub_total, total_price, shipping_address, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 'Shop đơn', 100000, 100000, '{"city":"HN"}', $6::text::trading."OrderStatus", $7, $8)`,
		id, fmt.Sprintf("ORD-%d", k.seq), o.nhom, o.nguoi, shop, o.trangThai, o.tao, o.sua)
	return id
}

func (k *kho) hang(don, sku uuid.UUID) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO trading.order_items (id, order_id, sku_id, sku_info, price, quantity) VALUES ($1, $2, $3, '{"Size":"M"}', 100000, 1)`, id, don, sku)
	return id
}

func muonMa(t *testing.T, err error, status int, ma, msg string) httpx.ThanLoi {
	t.Helper()
	if err == nil {
		t.Fatalf("không lỗi, muốn %d %s", status, ma)
	}
	than := httpx.ThanLoiTu(err)
	if than.Status != status || than.Code != ma || than.Msg != msg {
		t.Fatalf("= %d %s %q (%v), muốn %d %s %q", than.Status, than.Code, than.Msg, err, status, ma, msg)
	}
	return than
}

func idCua(tr *TrangDon) []uuid.UUID {
	ra := make([]uuid.UUID, len(tr.Items))
	for i, d := range tr.Items {
		ra[i] = d.ID
	}
	return ra
}

func conTroHong() string { return b64(`{"id":1,"createdAt":"2026-12-01T00:00:00.000Z"}`) }

// ── GET /orders ─────────────────────────────────────────────────────────────

func TestDanhSach_TrungGioTao(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	mua := k.nguoi()
	shop := k.shop(k.nguoi())
	var muon []uuid.UUID
	for range 7 {
		id := k.don(shop, &mua, nil)
		k.hang(id, uuid.New())
		muon = append(muon, id)
	}
	slices.SortFunc(muon, func(a, b uuid.UUID) int { return -slices.Compare(a[:], b[:]) })

	var co []uuid.UUID
	b := boLoc{Limit: 3}
	for i, con := range []bool{true, true, false} {
		tr, err := k.s.DanhSach(ctx, mua, b)
		if err != nil {
			t.Fatal(err)
		}
		if tr.HasMore != con || (tr.NextCursor != nil) != con {
			t.Fatalf("trang %d: hasMore=%v nextCursor=%v", i+1, tr.HasMore, tr.NextCursor)
		}
		for _, d := range tr.Items {
			if len(d.Items) != 1 || d.Items[0].OrderID != d.ID {
				t.Errorf("đơn %s mang dòng %+v", d.ID, d.Items)
			}
		}
		co = append(co, idCua(tr)...)
		if con {
			b.Cursor = *tr.NextCursor
		}
	}
	if !slices.Equal(co, muon) {
		t.Errorf("ba trang = %v, muốn %v", co, muon)
	}
}

func TestDanhSach_Loc(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	mua, chu := k.nguoi(), k.nguoi()
	shop := k.shop(chu)
	nhom := uuid.New()
	voi := func(tt string, nh *uuid.UUID) uuid.UUID {
		return k.don(shop, &mua, func(o *donTuy) { o.trangThai, o.nhom = tt, nh })
	}
	paid, ship, huy := voi("PAID", &nhom), voi("SHIPPED", nil), voi("CANCELLED", &nhom)
	k.don(k.shop(k.nguoi()), &chu, nil) // đơn chu mua ở shop khác

	for _, c := range []struct {
		ten  string
		uid  uuid.UUID
		b    boLoc
		muon []uuid.UUID
	}{
		{"khong-loc", mua, boLoc{}, []uuid.UUID{paid, ship, huy}},
		{"status", mua, boLoc{Status: "PAID"}, []uuid.UUID{paid}},
		{"statuses-thang-status", mua, boLoc{Status: "PAID", Statuses: []string{"SHIPPED", "CANCELLED"}}, []uuid.UUID{ship, huy}},
		{"groupId", mua, boLoc{GroupID: nhom.String()}, []uuid.UUID{paid, huy}},
		{"groupId-status", mua, boLoc{GroupID: nhom.String(), Status: "PAID"}, []uuid.UUID{paid}},
		{"buyer-tuong-minh", mua, boLoc{Scope: scopeBuyer, Status: "SHIPPED"}, []uuid.UUID{ship}},
		{"seller", chu, boLoc{Scope: scopeSeller}, []uuid.UUID{paid, ship, huy}},
		{"seller-status", chu, boLoc{Scope: scopeSeller, Status: "PAID"}, []uuid.UUID{paid}},
		{"seller-bo-statuses-groupId", chu, boLoc{Scope: scopeSeller, Status: "PAID", Statuses: []string{"SHIPPED"}, GroupID: uuid.NewString()}, []uuid.UUID{paid}},
		{"seller-khong-shop", mua, boLoc{Scope: scopeSeller}, nil},
		{"seller-khong-shop-con-tro-hong", mua, boLoc{Scope: scopeSeller, Cursor: conTroHong()}, nil},
	} {
		c.b.Limit = 20
		tr, err := k.s.DanhSach(ctx, c.uid, c.b)
		if err != nil {
			t.Errorf("%s: %v", c.ten, err)
			continue
		}
		co := idCua(tr)
		sx := func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }
		slices.SortFunc(co, sx)
		slices.SortFunc(c.muon, sx)
		if !slices.Equal(co, c.muon) || tr.Items == nil || tr.HasMore || tr.NextCursor != nil {
			t.Errorf("%s: %v (hasMore=%v), muốn %v", c.ten, co, tr.HasMore, c.muon)
		}
	}
}

func TestDanhSach_ConTro(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	mua := k.nguoi()
	shop := k.shop(k.nguoi())
	cu := k.don(shop, &mua, func(o *donTuy) { o.tao = dongHoThu().Add(-time.Hour) })
	cung := k.don(shop, &mua, nil)

	_, err := k.s.DanhSach(ctx, mua, boLoc{Limit: 20, Cursor: b64("x")})
	muonMa(t, err, 400, "INVALID_CURSOR", "Cursor không hợp lệ — vui lòng dùng nextCursor từ response trước")
	luc, _ := httpx.NewTime(dongHoThu()).MarshalJSON()
	for ten, ct := range map[string]string{
		"hong":          conTroHong(),
		"id-khong-uuid": b64(`{"id":"abc","createdAt":` + string(luc) + `}`),
	} {
		if _, err := k.s.DanhSach(ctx, mua, boLoc{Limit: 20, Cursor: ct}); err == nil || httpx.ThanLoiTu(err).Status != 500 {
			t.Errorf("%s: err = %v, muốn 500", ten, err)
		}
	}
	// thiếu id: `created_at < luc OR created_at = luc`.
	tr, err := k.s.DanhSach(ctx, mua, boLoc{Limit: 20, Cursor: b64(`{"createdAt":` + string(luc) + `}`)})
	if err != nil {
		t.Fatal(err)
	}
	if co := idCua(tr); !slices.Equal(co, []uuid.UUID{cung, cu}) {
		t.Errorf("thiếu id: %v, muốn %v", co, []uuid.UUID{cung, cu})
	}
}

// ── GET /orders/{id}, /timeline ─────────────────────────────────────────────

func TestChiTiet_Quyen(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	mua, chu, la := k.nguoi(), k.nguoi(), k.nguoi()
	shop := k.shop(chu)
	k.shop(la)
	don := k.don(shop, &mua, nil)
	khach := k.don(shop, nil, nil)
	k.chay(`INSERT INTO trading.order_status_histories (order_id, from_status, to_status, changed_by, created_at) VALUES
		($1, 'PAID', 'PROCESSING', 'b', '2026-12-02 00:00:00'), ($1, 'PENDING', 'PAID', 'a', '2026-12-01 00:00:00')`, don)

	for _, c := range []struct {
		ten string
		don uuid.UUID
		u   nguoi
		cam bool
	}{
		{"chu-don", don, nguoi{mua, "USER"}, false},
		{"chu-shop", don, nguoi{chu, "USER"}, false},
		{"admin", don, nguoi{la, "ADMIN"}, false},
		{"nguoi-khac", don, nguoi{la, "SELLER"}, true},
		{"don-khach-nguoi-mua", khach, nguoi{mua, "USER"}, true},
		{"don-khach-chu-shop", khach, nguoi{chu, "USER"}, false},
	} {
		ct, err := k.s.ChiTiet(ctx, c.don.String(), c.u)
		ls, errLS := k.s.DongThoiGian(ctx, c.don.String(), c.u)
		if c.cam {
			muonMa(t, err, 403, "ORDER_ACCESS_DENIED", "Bạn không có quyền xem order này")
			muonMa(t, errLS, 403, "ORDER_ACCESS_DENIED", "Bạn không có quyền xem order này")
			continue
		}
		if err != nil || errLS != nil || ct.ID != c.don || ct.Items == nil || ls == nil {
			t.Errorf("%s: %+v %v %v %v", c.ten, ct, err, ls, errLS)
			continue
		}
		if c.don == don && (len(ls) != 2 || ls[0].ChangedBy != "a" || ls[1].ChangedBy != "b") {
			t.Errorf("%s: timeline = %+v", c.ten, ls)
		}
	}

	const khong = "0192A4C4-7C5E-7D10-8A3B-1F2E3D4C5B6A" // nguyên văn, giữ chữ hoa
	_, err := k.s.ChiTiet(ctx, khong, nguoi{la, "ADMIN"})
	_, errLS := k.s.DongThoiGian(ctx, khong, nguoi{la, "ADMIN"})
	for _, e := range []error{err, errLS} {
		than := muonMa(t, e, 404, "ORDER_NOT_FOUND", "Order "+khong+" không tồn tại")
		if len(than.Details) != 1 || than.Details[0].Key != "orderId" || string(than.Details[0].GiaTri) != `"`+khong+`"` {
			t.Errorf("details = %+v", than.Details)
		}
	}
}

func TestChiTiet_SKUMat(t *testing.T) {
	k, ctx := moKho(t, nil), context.Background()
	mua := k.nguoi()
	shop := k.shop(k.nguoi())
	sp, sku := uuid.New(), uuid.New()
	k.chay(`INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, updated_at)
		VALUES ($1, $2, 'Áo thun', 'ao-thun', 0, 1, '2026-09-19 09:00:00')`, sp, shop)
	k.chay(`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status)
		VALUES ($1, $2, 'SKU-1', 1, 1, '{"Size":"M"}', 0)`, sku, sp)
	don := k.don(shop, &mua, nil)
	con, mat := k.hang(don, sku), k.hang(don, uuid.New())

	d, err := k.s.ChiTiet(ctx, don.String(), nguoi{mua, "USER"})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 2 {
		t.Fatalf("items = %+v", d.Items)
	}
	for _, h := range d.Items {
		switch h.ID {
		case con:
			if h.ProductID == nil || *h.ProductID != sp || h.ProductName == nil || *h.ProductName != "Áo thun" ||
				string(h.SkuAttributes) != `{"Size":"M"}` {
				t.Errorf("dòng còn SKU = %+v", h)
			}
		case mat:
			if h.ProductID != nil || h.ProductName != nil || string(h.SkuAttributes) != "null" {
				t.Errorf("dòng mất SKU = %+v", h)
			}
		}
	}
}

// ── GET /orders/seller/stats ────────────────────────────────────────────────

func TestThongKe(t *testing.T) {
	rdb := testredis.DB15(t)
	k, ctx := moKho(t, rdb), context.Background()
	chu, trang := k.nguoi(), k.nguoi()
	shop := k.shop(chu)
	khoa := appredis.Keys.StatsSeller(chu.String())

	_, err := k.s.ThongKe(ctx, nguoi{chu, "USER"})
	muonMa(t, err, 403, "SELLER_ONLY", "Chỉ seller được truy cập stats")

	kq, err := k.s.ThongKe(ctx, nguoi{trang, "SELLER"})
	if err != nil || string(kq) != `{"paid":0,"processing":0,"shipped7d":0}` {
		t.Errorf("không shop = %s, %v", kq, err)
	}
	if n := rdb.DBSize(ctx).Val(); n != 0 {
		t.Errorf("không shop mà Redis có %d key", n)
	}

	moc := dongHoThu().Add(-7 * 24 * time.Hour)
	voi := func(tt string, sua time.Time) {
		k.don(shop, nil, func(o *donTuy) { o.trangThai, o.sua = tt, sua })
	}
	voi("PAID", moc.Add(-time.Hour))
	voi("PROCESSING", moc)
	voi("PROCESSING", moc)
	voi("SHIPPED", moc)
	voi("SHIPPED", moc.Add(time.Millisecond))
	voi("DELIVERED", dongHoThu())
	k.don(k.shop(trang), nil, func(o *donTuy) { o.trangThai = "PAID" })
	const muon = `{"paid":1,"processing":2,"shipped7d":1}`
	for range 2 {
		if kq, err := k.s.ThongKe(ctx, nguoi{chu, "ADMIN"}); err != nil || string(kq) != muon {
			t.Errorf("có shop = %s, %v, muốn %s", kq, err, muon)
		}
	}
	if got := rdb.Get(ctx, khoa).Val(); got != muon {
		t.Errorf("Redis = %q, muốn %q", got, muon)
	}
	if ttl := rdb.TTL(ctx, khoa).Val(); ttl <= 55*time.Second || ttl > 60*time.Second {
		t.Errorf("TTL = %v, muốn 60s", ttl)
	}

	// cache của Nest thắng DB, in như JSON.parse rồi JSON.stringify.
	for co, ra := range map[string]string{
		`{ "paid": 9, "processing": 1.0, "shipped7d": 0 }`: `{"paid":9,"processing":1,"shipped7d":0}`,
		`null`: `null`,
	} {
		if err := rdb.Set(ctx, khoa, co, time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
		if kq, err := k.s.ThongKe(ctx, nguoi{chu, "SELLER"}); err != nil || string(kq) != ra {
			t.Errorf("cache %s = %s, %v, muốn %s", co, kq, err, ra)
		}
	}
	if err := rdb.Set(ctx, khoa, "{hỏng", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := k.s.ThongKe(ctx, nguoi{chu, "SELLER"}); err == nil || httpx.ThanLoiTu(err).Status != 500 {
		t.Errorf("cache hỏng: err = %v, muốn 500", err)
	}
	// chuỗi rỗng là falsy ⇒ đọc DB.
	if err := rdb.Set(ctx, khoa, "", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if kq, err := k.s.ThongKe(ctx, nguoi{chu, "SELLER"}); err != nil || string(kq) != muon {
		t.Errorf("cache rỗng = %s, %v", kq, err)
	}
}

func TestThongKe_RedisChet(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	s := &service{rdb: rdb, now: dongHoThu}
	kq, err := s.ThongKe(context.Background(), nguoi{uuid.New(), "SELLER"})
	if err == nil || httpx.ThanLoiTu(err).Status != 500 || errors.Is(err, httpx.ErrForbidden) {
		t.Errorf("= %s, %v, muốn 500", kq, err)
	}
}
