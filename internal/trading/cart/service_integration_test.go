package cart

// Integration test trên Postgres THẬT (database trắng dựng từ db/schema.sql,
// test/testdb); skip khi -short. Đồng hồ tiêm qua kho.ms.

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

type kho struct {
	t    *testing.T
	pool *pgxpool.Pool
	s    *service
	ms   atomic.Int64
	seq  atomic.Int64
}

const msGoc int64 = 1794625445678

func moKho(t *testing.T) *kho {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó.
	t.Cleanup(pool.Close)
	k := &kho{t: t, pool: pool}
	k.ms.Store(msGoc)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := func() time.Time { return time.UnixMilli(k.ms.Load()).UTC() }
	au := audit.New(pool, now, log)
	t.Cleanup(func() { // chạy trước pool.Close: chờ goroutine audit
		if err := au.Cho(context.Background()); err != nil {
			t.Error(err)
		}
	})
	k.s = &service{pool: pool, q: tradingdb.New(pool), au: au, now: now, han: pg.HanTxTheoEnv("development"), log: log}
	return k
}

func (k *kho) chay(sql string, args ...any) {
	k.t.Helper()
	if _, err := k.pool.Exec(context.Background(), sql, args...); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
}

func (k *kho) dem(sql string, args ...any) int {
	k.t.Helper()
	var n int
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (k *kho) nguoi() uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO iam.users (id, email, password, updated_at) VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`,
		id, id.String()+"@cart.test")
	return id
}

// skuTuy là một SKU đang bán 88000, kho 10, trừ khi sua đổi.
type skuTuy struct {
	gia                                                   string
	tong, giu                                             int32
	khongKho                                              bool
	trangThai, spTrangThai, spXoa, shopTrangThai, shopXoa int32
	tenShop, thuocTinh                                    string
}

type skuSeed struct{ id, shop uuid.UUID }

func (k *kho) sku(sua func(*skuTuy)) skuSeed {
	k.t.Helper()
	o := skuTuy{gia: "88000", tong: 10, trangThai: 1, spTrangThai: 1, shopTrangThai: 1,
		tenShop: "Shop giỏ", thuocTinh: `{"Size":"M"}`}
	if sua != nil {
		sua(&o)
	}
	chu, shop, sp, sku := k.nguoi(), uuid.New(), uuid.New(), uuid.New()
	k.chay(`INSERT INTO catalog.shops (id, owner_id, name, status, deleted, updated_at)
		VALUES ($1, $2, $3, $4, $5, '2026-09-19 09:00:00')`, shop, chu, o.tenShop, o.shopTrangThai, o.shopXoa)
	k.chay(`INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, updated_at)
		VALUES ($1, $2, 'Sản phẩm giỏ', $3, $4, $5, '2026-09-19 09:00:00')`, sp, shop, "sp-"+sp.String(), o.spTrangThai, o.spXoa)
	k.chay(`INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, attributes, status)
		VALUES ($1, $2, $3, $4::text::numeric, $4::text::numeric, $5::text::jsonb, $6)`,
		sku, sp, "SKU-"+sku.String(), o.gia, o.thuocTinh, o.trangThai)
	if !o.khongKho {
		k.chay(`INSERT INTO catalog.inventories (sku_id, total_stock, reserved_stock, updated_at)
			VALUES ($1, $2, $3, '2026-09-19 09:00:00')`, sku, o.tong, o.giu)
	}
	return skuSeed{id: sku, shop: shop}
}

// gio chèn giỏ; uid nil ⇒ giỏ khách.
func (k *kho) gio(uid *uuid.UUID, status string) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	k.chay(`INSERT INTO trading.carts (id, user_id, status, created_at, updated_at)
		VALUES ($1, $2, $3::text::trading."CartStatus", '2026-10-01 00:00:00', '2026-10-01 00:00:00')`, id, uid, status)
	return id
}

// dong chèn một dòng giỏ; created_at tăng dần theo thứ tự gọi.
func (k *kho) dong(cart uuid.UUID, s skuSeed, soLuong int32, chon bool, gia string) uuid.UUID {
	k.t.Helper()
	id := uuid.New()
	luc := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(k.seq.Add(1)) * time.Second)
	k.chay(`INSERT INTO trading.cart_items (id, cart_id, shop_id, shop_name, sku_id, sku_info, price, quantity, is_selected, version, created_at, updated_at)
		VALUES ($1, $2, $3, 'Shop giỏ', $4, '{"Size":"M"}', $5::text::numeric, $6, $7, 0, $8, $8)`,
		id, cart, s.shop, s.id, gia, soLuong, chon, luc)
	return id
}

// ── Đường đọc ───────────────────────────────────────────────────────────────

func TestXemGio_ChuaCoGio_TaoMotGio(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	a, err := k.s.XemGio(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	k.ms.Store(msGoc + 1000)
	b, err := k.s.XemGio(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if a.CartID != b.CartID || a.Status != "ACTIVE" || len(a.Shops) != 0 {
		t.Errorf("lần 1 = %+v, lần 2 = %+v", a, b)
	}
	if n := k.dem(`SELECT count(*) FROM trading.carts WHERE user_id = $1`, uid); n != 1 {
		t.Errorf("số giỏ = %d, muốn 1", n)
	}
	luc := time.UnixMilli(msGoc).UTC()
	if n := k.dem(`SELECT count(*) FROM trading.carts WHERE id = $1 AND created_at = $2 AND updated_at = $2`,
		a.CartID, luc); n != 1 {
		t.Error("created_at, updated_at không bằng đồng hồ tiêm")
	}
	if !a.UpdatedAt.Time().Equal(luc) {
		t.Errorf("updatedAt = %v, muốn %v", a.UpdatedAt.Time(), luc)
	}
}

func TestXemGio_BoQuaGioKhoa(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	cu := k.gio(&uid, "CHECKOUT")
	k.dong(cu, k.sku(nil), 1, true, "88000")
	g, err := k.s.XemGio(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if g.CartID == cu || g.TotalItemCount != 0 {
		t.Errorf("giỏ trả về = %+v", g)
	}
	if n := k.dem(`SELECT count(*) FROM trading.cart_items WHERE cart_id = $1`, cu); n != 1 {
		t.Errorf("giỏ CHECKOUT bị sửa: %d dòng", n)
	}
	if n := k.dem(`SELECT count(*) FROM trading.carts WHERE user_id = $1`, uid); n != 2 {
		t.Errorf("số giỏ = %d, muốn 2", n)
	}
}

func TestKiemGio_ChiDongDaChon(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g := k.gio(&uid, "ACTIVE")
	tat := k.sku(func(o *skuTuy) { o.trangThai = 0 })
	k.dong(g, tat, 1, false, "88000")
	chon := k.dong(g, k.sku(nil), 2, true, "88000")
	kq, err := k.s.KiemGio(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if !kq.OK || len(kq.Blocking) != 0 || len(kq.LatestPrices) != 1 || kq.LatestPrices[0].ItemID != chon.String() {
		t.Errorf("kết quả = %+v", kq)
	}
}

// ── Đường ghi ───────────────────────────────────────────────────────────────

var nguonThu = audit.Nguon{IP: "10.0.0.9", UserAgent: "cart-test", CorrelationID: "cid-cart"}

func (k *kho) chuoi(sql string, args ...any) string {
	k.t.Helper()
	var s string
	if err := k.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		k.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func (k *kho) soLuong(dong uuid.UUID) (soLuong, phienBan int) {
	k.t.Helper()
	if err := k.pool.QueryRow(context.Background(),
		`SELECT quantity, version FROM trading.cart_items WHERE id = $1`, dong).Scan(&soLuong, &phienBan); err != nil {
		k.t.Fatal(err)
	}
	return soLuong, phienBan
}

// muonMa: err phải là lỗi HTTP status với code ma.
func muonMa(t *testing.T, err error, status int, ma string) httpx.ThanLoi {
	t.Helper()
	if err == nil {
		t.Fatalf("không lỗi, muốn %d %s", status, ma)
	}
	than := httpx.ThanLoiTu(err)
	if than.Status != status || than.Code != ma {
		t.Fatalf("= %d %s %q (%v), muốn %d %s", than.Status, than.Code, than.Msg, err, status, ma)
	}
	return than
}

// muon500: lỗi không mang mã HTTP (500, không code, không details).
func muon500(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("không lỗi, muốn 500")
	}
	if than := httpx.ThanLoiTu(err); than.Status != 500 || than.Code != "" || len(than.Details) != 0 {
		t.Fatalf("= %+v (%v), muốn 500 trơn", than, err)
	}
}

func TestThemDong_Moi(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	s := k.sku(func(o *skuTuy) { o.gia, o.tenShop, o.thuocTinh = "250000.5", "Shop <b>", `{"10":"x","2":1.0}` })
	g, err := k.s.ThemDong(ctx, uid, s.id.String(), 3, nguonThu)
	if err != nil {
		t.Fatal(err)
	}
	if g.TotalItemCount != 1 || g.SelectedSubtotal != "750001.5000" {
		t.Errorf("tóm tắt = %+v", g)
	}
	got := k.chuoi(`SELECT concat_ws('|', cart_id, shop_id, shop_name, sku_id, sku_info::text, product_img IS NULL,
		price, quantity, is_selected, version, created_at, updated_at) FROM trading.cart_items`)
	muon := strings.Join([]string{g.CartID.String(), s.shop.String(), "Shop <b>", s.id.String(), `{"2": 1, "10": "x"}`,
		"t", "250000.5000", "3", "t", "0", "2026-11-14 03:04:05.678", "2026-11-14 03:04:05.678"}, "|")
	if got != muon {
		t.Errorf("dòng = %s\nmuốn   %s", got, muon)
	}
}

func TestThemDong_CongDon(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	s := k.sku(nil)
	if _, err := k.s.ThemDong(ctx, uid, s.id.String(), 2, nguonThu); err != nil {
		t.Fatal(err)
	}
	k.chay(`UPDATE catalog.product_skus SET price = 99000 WHERE id = $1`, s.id)
	k.ms.Store(msGoc + 5000)
	g, err := k.s.ThemDong(ctx, uid, strings.ToUpper(s.id.String()), 3, nguonThu)
	if err != nil {
		t.Fatal(err)
	}
	if g.TotalItemCount != 1 {
		t.Fatalf("số dòng = %d", g.TotalItemCount)
	}
	it := g.Shops[0].Items[0]
	if it.Quantity != 5 || it.Version != 1 || it.Price != "88000.0000" {
		t.Errorf("dòng = %+v, muốn 5, version 1, giá chụp 88000", it)
	}
	if got := k.chuoi(`SELECT updated_at::text FROM trading.cart_items`); got != "2026-11-14 03:04:10.678" {
		t.Errorf("updated_at = %s", got)
	}
}

func TestThemDong_ThuTuLoi(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	them := func(s skuSeed, n int32) error {
		_, err := k.s.ThemDong(ctx, uid, s.id.String(), n, nguonThu)
		return err
	}

	muonMa(t, them(k.sku(func(o *skuTuy) { o.trangThai, o.shopTrangThai = 0, 0 }), 1), 400, "SKU_INACTIVE")
	muonMa(t, them(k.sku(func(o *skuTuy) { o.spXoa, o.shopTrangThai = 1, 0 }), 1), 400, "PRODUCT_DELETED")
	muonMa(t, them(k.sku(func(o *skuTuy) { o.spTrangThai = 0 }), 1), 400, "PRODUCT_DELETED")
	muonMa(t, them(k.sku(func(o *skuTuy) { o.shopXoa = 1 }), 1), 400, "SHOP_INACTIVE")
	muonMa(t, them(k.sku(func(o *skuTuy) { o.khongKho = true }), 1), 409, "OUT_OF_STOCK")
	het := muonMa(t, them(k.sku(func(o *skuTuy) { o.tong, o.giu = 10, 4 }), 7), 409, "OUT_OF_STOCK")
	if got := chiTietChuoi(het); got != "available=6" {
		t.Errorf("details = %s", got)
	}

	s := k.sku(func(o *skuTuy) { o.tong = 1 })
	g := k.gio(&uid, "ACTIVE")
	k.chay(`DELETE FROM trading.carts WHERE user_id = $1 AND id <> $2`, uid, g)
	k.dong(g, s, 97, true, "88000")
	qua := muonMa(t, them(s, 3), 400, "QUANTITY_INVALID")
	if got := chiTietChuoi(qua); got != "received=100" {
		t.Errorf("details = %s", got)
	}
	muonMa(t, them(s, 2), 409, "OUT_OF_STOCK") // 99 ≤ 99 nhưng quá kho
}

func TestThemDong_Loi_KhongDeLaiGio(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	la := "AB000000-0000-7000-8000-000000000001"
	than := muonMa(t, func() error { _, err := k.s.ThemDong(ctx, uid, la, 1, nguonThu); return err }(), 404, "SKU_NOT_FOUND")
	if than.Msg != "SKU "+la+" not found" {
		t.Errorf("msg = %q", than.Msg)
	}
	if n := k.dem(`SELECT count(*) FROM trading.carts`); n != 0 {
		t.Errorf("còn %d giỏ sau khi thêm lỗi", n)
	}
}

func TestThemDong_DongThu101(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g := k.gio(&uid, "ACTIVE")
	co := k.sku(nil)
	k.dong(g, co, 1, true, "88000")
	for range 99 {
		k.dong(g, skuSeed{id: uuid.New(), shop: uuid.New()}, 1, true, "1")
	}
	moi := k.sku(nil)
	than := muonMa(t, func() error { _, err := k.s.ThemDong(ctx, uid, moi.id.String(), 1, nguonThu); return err }(),
		400, "ITEM_LIMIT_EXCEEDED")
	if got := chiTietChuoi(than); got != "limit=100 current=100" {
		t.Errorf("details = %s", got)
	}
	if _, err := k.s.ThemDong(ctx, uid, co.id.String(), 1, nguonThu); err != nil {
		t.Errorf("thêm SKU đã có trong giỏ đầy: %v", err)
	}
}

func TestSuaSoLuong_VersionNgoaiInt4(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g := k.gio(&uid, "ACTIVE")
	d := k.dong(g, k.sku(func(o *skuTuy) { o.tong = 5 }), 1, true, "88000")
	_, err := k.s.SuaSoLuong(ctx, uid, d.String(), 2, 3e9, nguonThu)
	muon500(t, err)
	_, err = k.s.ChonDong(ctx, uid, d.String(), false, 3e9)
	muon500(t, err)
	if n, v := k.soLuong(d); n != 1 || v != 0 {
		t.Errorf("dòng đổi: %d/%d", n, v)
	}
	_, err = k.s.SuaSoLuong(ctx, uid, d.String(), 6, 3e9, nguonThu)
	muonMa(t, err, 409, "OUT_OF_STOCK")
}

func TestSuaVaChon_DatDungGiaTri(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g := k.gio(&uid, "ACTIVE")
	// SKU đã tắt: sửa số lượng vẫn được (NB-118).
	d := k.dong(g, k.sku(func(o *skuTuy) { o.trangThai = 0 }), 1, true, "88000")
	kq, err := k.s.SuaSoLuong(ctx, uid, strings.ToUpper(d.String()), 4, 0, nguonThu)
	if err != nil {
		t.Fatal(err)
	}
	if it := kq.Shops[0].Items[0]; it.Quantity != 4 || it.Version != 1 {
		t.Errorf("sau sửa = %+v", it)
	}
	_, err = k.s.SuaSoLuong(ctx, uid, d.String(), 5, 0, nguonThu)
	muonMa(t, err, 409, "CART_ITEM_VERSION_CONFLICT")
	kq, err = k.s.ChonDong(ctx, uid, d.String(), false, 1)
	if err != nil {
		t.Fatal(err)
	}
	if it := kq.Shops[0].Items[0]; it.IsSelected || it.Version != 2 || kq.SelectedItemCount != 0 {
		t.Errorf("sau bỏ chọn = %+v", it)
	}
	_, err = k.s.ChonDong(ctx, uid, d.String(), true, 1)
	muonMa(t, err, 409, "CART_ITEM_VERSION_CONFLICT")
	kq, err = k.s.XoaDong(ctx, uid, d.String(), nguonThu)
	if err != nil {
		t.Fatal(err)
	}
	if kq.TotalItemCount != 0 {
		t.Errorf("còn %d dòng", kq.TotalItemCount)
	}
	_, err = k.s.XoaDong(ctx, uid, d.String(), nguonThu)
	than := muonMa(t, err, 404, "CART_ITEM_NOT_FOUND")
	if than.Msg != "CartItem "+d.String()+" not found" {
		t.Errorf("msg = %q", than.Msg)
	}
}

func TestXoaHet_ChiGioCuaMinh(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid, khac := k.nguoi(), k.nguoi()
	g, g2 := k.gio(&uid, "ACTIVE"), k.gio(&khac, "ACTIVE")
	s := k.sku(nil)
	k.dong(g, s, 1, true, "88000")
	k.dong(g, s, 2, false, "88000")
	k.dong(g2, s, 1, true, "88000")
	kq, err := k.s.XoaHet(ctx, uid, nguonThu)
	if err != nil {
		t.Fatal(err)
	}
	if kq.CartID != g || kq.TotalItemCount != 0 || len(kq.Shops) != 0 {
		t.Errorf("tóm tắt = %+v", kq)
	}
	if n := k.dem(`SELECT count(*) FROM trading.cart_items WHERE cart_id = $1`, g2); n != 1 {
		t.Errorf("giỏ người khác còn %d dòng", n)
	}
}

func TestGioKhoa_MoiThaoTac(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	for _, st := range []string{"CHECKOUT", "CONVERTED", "ABANDONED"} {
		t.Run(st, func(t *testing.T) {
			k.t = t
			uid := k.nguoi()
			g := k.gio(&uid, st)
			d := k.dong(g, k.sku(nil), 1, true, "88000")
			_, errSua := k.s.SuaSoLuong(ctx, uid, d.String(), 2, 0, nguonThu)
			_, errChon := k.s.ChonDong(ctx, uid, d.String(), false, 0)
			_, errXoa := k.s.XoaDong(ctx, uid, d.String(), nguonThu)
			for _, err := range []error{errSua, errChon, errXoa} {
				than := muonMa(t, err, 409, "CART_LOCKED")
				if got := chiTietChuoi(than); got != `cartId="`+g.String()+`" currentStatus="`+st+`"` {
					t.Errorf("details = %s", got)
				}
			}
			if n, v := k.soLuong(d); n != 1 || v != 0 {
				t.Errorf("dòng đổi: %d/%d", n, v)
			}
		})
	}
}

func TestDongNguoiKhac_403(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid, khac := k.nguoi(), k.nguoi()
	s := k.sku(nil)
	cuaKhac := k.dong(k.gio(&khac, "ACTIVE"), s, 1, true, "88000")
	cuaKhach := k.dong(k.gio(nil, "ACTIVE"), s, 1, true, "88000")
	// giỏ khoá của người khác: quyền sở hữu xét trước trạng thái
	khoa := k.dong(k.gio(&khac, "CHECKOUT"), s, 1, true, "88000")
	for _, d := range []uuid.UUID{cuaKhac, cuaKhach, khoa} {
		_, errSua := k.s.SuaSoLuong(ctx, uid, d.String(), 2, 0, nguonThu)
		_, errChon := k.s.ChonDong(ctx, uid, d.String(), false, 0)
		_, errXoa := k.s.XoaDong(ctx, uid, d.String(), nguonThu)
		for _, err := range []error{errSua, errChon, errXoa} {
			muonMa(t, err, 403, "CART_FORBIDDEN")
		}
	}
}

func TestAudit(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	s := k.sku(nil)
	raw := strings.ToUpper(s.id.String())
	buoc := int64(0)
	tiep := func() { buoc++; k.ms.Store(msGoc + buoc*1000) }
	g, err := k.s.ThemDong(ctx, uid, raw, 2, nguonThu)
	if err != nil {
		t.Fatal(err)
	}
	item := g.Shops[0].Items[0].ID.String()
	itemRaw := strings.ToUpper(item)
	tiep()
	if _, err := k.s.SuaSoLuong(ctx, uid, itemRaw, 3, 0, nguonThu); err != nil {
		t.Fatal(err)
	}
	tiep()
	if _, err := k.s.ChonDong(ctx, uid, item, false, 1); err != nil {
		t.Fatal(err)
	}
	tiep()
	if _, err := k.s.SuaSoLuong(ctx, uid, item, 3, 0, nguonThu); err == nil {
		t.Fatal("muốn xung đột version")
	}
	if _, err := k.s.ThemDong(ctx, uid, uuid.NewString(), 1, nguonThu); err == nil {
		t.Fatal("muốn SKU_NOT_FOUND")
	}
	tiep()
	if _, err := k.s.XoaDong(ctx, uid, itemRaw, nguonThu); err != nil {
		t.Fatal(err)
	}
	tiep()
	if _, err := k.s.XoaHet(ctx, uid, nguonThu); err != nil {
		t.Fatal(err)
	}
	if err := k.s.au.Cho(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := k.pool.Query(ctx, `SELECT concat_ws('|', user_id, action, entity_type, entity_id,
		coalesce(new_value::text, '-'), ip_address, user_agent, correlation_id)
		FROM platform.audit_logs ORDER BY created_at`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		got = append(got, d)
	}
	cart := g.CartID.String()
	dong := func(action, loai, id, moi string) string {
		return strings.Join([]string{uid.String(), action, loai, id, moi, "10.0.0.9", "cart-test", "cid-cart"}, "|")
	}
	muon := []string{
		dong("cart.item.added", "Cart", cart, `{"skuId": "`+raw+`", "quantity": 2}`),
		dong("cart.item.quantity_updated", "CartItem", itemRaw, `{"quantity": 3, "expectedVersion": `+strconv.Itoa(0)+`}`),
		dong("cart.item.removed", "CartItem", itemRaw, "-"),
		dong("cart.cleared", "Cart", cart, "-"),
	}
	if strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("audit =\n%s\nmuốn\n%s", strings.Join(got, "\n"), strings.Join(muon, "\n"))
	}
}

// ── Đua ─────────────────────────────────────────────────────────────────────

func haiLuot(f func() error) (a, b error) {
	var wg sync.WaitGroup
	batDau := make(chan struct{})
	for _, p := range []*error{&a, &b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-batDau
			*p = f()
		}()
	}
	close(batDau)
	wg.Wait()
	return a, b
}

func TestSuaSoLuong_HaiLuotCungVersion_MotThang(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g := k.gio(&uid, "ACTIVE")
	d := k.dong(g, k.sku(nil), 1, true, "88000")
	for vong := range 20 {
		a, b := haiLuot(func() error {
			_, err := k.s.SuaSoLuong(ctx, uid, d.String(), 2, float64(vong), nguonThu)
			return err
		})
		if (a == nil) == (b == nil) {
			t.Fatalf("vòng %d: a=%v b=%v, muốn đúng một thành công", vong, a, b)
		}
		thua := a
		if thua == nil {
			thua = b
		}
		muonMa(t, thua, 409, "CART_ITEM_VERSION_CONFLICT")
		if _, v := k.soLuong(d); v != vong+1 {
			t.Fatalf("vòng %d: version = %d", vong, v)
		}
	}
}

func TestThemDong_HaiLuotSongSong_KhongMatCapNhat(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g := k.gio(&uid, "ACTIVE")
	s := k.sku(func(o *skuTuy) { o.tong = 1000 })
	d := k.dong(g, s, 1, true, "88000")
	thanhCong := 0
	for range 20 {
		a, b := haiLuot(func() error {
			_, err := k.s.ThemDong(ctx, uid, s.id.String(), 1, nguonThu)
			return err
		})
		for _, err := range []error{a, b} {
			if err == nil {
				thanhCong++
				continue
			}
			muonMa(t, err, 409, "CART_ITEM_VERSION_CONFLICT")
		}
	}
	if n, v := k.soLuong(d); n != 1+thanhCong || v != thanhCong {
		t.Errorf("số lượng %d version %d sau %d lượt thành công", n, v, thanhCong)
	}
}

func TestXoaDong_BiXoaTruoc_500(t *testing.T) {
	k, ctx := moKho(t), context.Background()
	uid := k.nguoi()
	g := k.gio(&uid, "ACTIVE")
	d := k.dong(g, k.sku(nil), 1, true, "88000")
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM trading.cart_items WHERE id = $1`, d); err != nil {
		t.Fatal(err)
	}
	xong := make(chan error, 1)
	go func() {
		_, err := k.s.XoaDong(ctx, uid, d.String(), nguonThu)
		xong <- err
	}()
	k.choBiChan(xong)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	muon500(t, <-xong)
}

// choBiChan chờ tới khi có backend của database test đang đợi khoá; goroutine
// kết thúc trước đó là test sai.
func (k *kho) choBiChan(xong <-chan error) {
	k.t.Helper()
	for range 500 {
		select {
		case err := <-xong:
			k.t.Fatalf("lượt ghi không bị chặn, trả về: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
		if k.dem(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0 {
			return
		}
	}
	k.t.Fatal("không thấy lượt ghi bị chặn sau 5 s")
}
