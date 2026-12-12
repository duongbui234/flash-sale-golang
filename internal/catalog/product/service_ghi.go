package product

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/uuidv7"
)

// SP3 lát 3e: bảy route ghi của ProductController (product.service.ts:28-205,
// product.repository.ts:16-358; spec docs/superpowers/specs/2026-12-12-sp3e-product-ghi.md).
// Mọi lỗi không phải HttpException của Nest (Prisma, PG, slug) ⇒ 500
// "Internal server error" qua HttpExceptionFilter: ở Go là lỗi thường.

type loiCamSP string

func (e loiCamSP) Error() string        { return string(e) }
func (e loiCamSP) Is(target error) bool { return target == httpx.ErrForbidden }
func (e loiCamSP) UserMessage() string  { return string(e) }

type loiSaiSP string

func (e loiSaiSP) Error() string        { return string(e) }
func (e loiSaiSP) Is(target error) bool { return target == httpx.ErrBadRequest }
func (e loiSaiSP) UserMessage() string  { return string(e) }

const (
	errChuaCoShop      = loiCamSP("Bạn chưa có cửa hàng đang hoạt động")
	errAdminThieuShop  = loiSaiSP("ADMIN phải chỉ định shopId")
	errShopKhongTonTai = loiKhongTimThay("Shop không tồn tại")
	errSkuKhongTonTai  = loiKhongTimThay("SKU không tồn tại")
	roleSeller         = "SELLER"

	loaiTongHop  = "ProductWrite" // OUTBOX_AGGREGATE_TYPES.PRODUCT_WRITE
	suKienTao    = "product.created"
	suKienSua    = "product.updated"
	suKienXoaMem = "product.deleted"
)

// errPrisma đứng cho lỗi Prisma/PG mà Nest để rơi thành 500.
var errPrisma = errors.New("product ghi: lỗi tầng dữ liệu (Nest: 500)")

type ghi struct {
	pool *pgxpool.Pool
	q    *catalogdb.Queries
	now  func() time.Time
	han  pg.HanTx
	log  *slog.Logger
	v7   *uuidv7.Sinh
}

func (s *ghi) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// tx mở transaction có hạn; f nhận cả Queries lẫn pgx.Tx (outbox.Ghi cần DBTX).
func (s *ghi) tx(ctx context.Context, f func(context.Context, *catalogdb.Queries, pgx.Tx) error) error {
	t, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback(ctx) }()
	if err := t.Chay(ctx, func(ctx context.Context, c pgx.Tx) error { return f(ctx, catalogdb.New(c), c) }); err != nil {
		return err
	}
	return t.Commit(ctx)
}

// ── create ───────────────────────────────────────────────────────────────

// Tao = ProductService.create (service.ts:28-82).
func (s *ghi) Tao(ctx context.Context, t jsquery.Than, u *authn.User) (*SanPhamTao, error) {
	var shopID uuid.UUID
	if u.Role == roleSeller {
		ids, err := s.q.ShopDangBanCuaChu(ctx, u.ID)
		if err != nil {
			return nil, fmt.Errorf("product create: shop của chủ: %w", err)
		}
		if len(ids) == 0 {
			return nil, errChuaCoShop
		}
		shopID = ids[0]
	} else {
		v := t.Lay("shopId")
		if !truthyChuoi(v) {
			return nil, errAdminThieuShop
		}
		ids, err := s.q.ShopTheoIDChoSanPham(ctx, v.ChuoiUTF8())
		if err != nil {
			return nil, fmt.Errorf("product create: shop: %w", err)
		}
		if len(ids) == 0 {
			return nil, errShopKhongTonTai
		}
		shopID = ids[0]
	}

	attrs := t.Lay("attributes").Mang()
	skus := t.Lay("skus").Mang()
	khai := make([]string, 0, len(attrs))
	for _, a := range attrs {
		n, _ := a.Lay("name")
		khai = append(khai, n.ChuoiWTF8())
	}
	sapUTF16(khai)
	for _, k := range skus {
		tt, _ := k.Lay("attributes")
		if err := khopThuocTinh(k, tt.Keys(), khai); err != nil {
			return nil, err
		}
	}

	id := s.v7.Moi1()
	ten := t.Lay("name")
	slug, err := slugSanPham(ten.ChuoiWTF8(), id)
	if err != nil {
		return nil, fmt.Errorf("product create: slug: %w", err)
	}
	luc := s.luc()

	var out *SanPhamTao
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, c pgx.Tx) error {
		if err := q.ThemSanPham(ctx, catalogdb.ThemSanPhamParams{
			ID: id, ShopID: shopID, CategoryID: t.Lay("categoryId").ChuoiUTF8(), Name: ten.ChuoiUTF8(),
			Slug: slug, Description: chuoiHayNil(t.Lay("description")), Luc: luc,
		}); err != nil {
			return err
		}
		for i, a := range attrs {
			vt := int32(i)
			if p, _ := a.Lay("position"); p.Kieu() == jsbody.KieuSo {
				var ok bool
				if vt, ok = int32JS(p); !ok {
					return errPrisma
				}
			}
			n, _ := a.Lay("name")
			aid, err := q.ThemThuocTinh(ctx, catalogdb.ThemThuocTinhParams{ProductID: id, Name: n.ChuoiUTF8(), Position: vt})
			if err != nil {
				return err
			}
			vs, _ := a.Lay("values")
			if err := themGiaTri(ctx, q, aid, vs.Mang()); err != nil {
				return err
			}
		}
		for _, k := range skus {
			if _, err := themSku(ctx, q, id, k, luc); err != nil {
				return err
			}
		}
		if err := outbox.Ghi(ctx, c, suKienSP(suKienTao, id.String()), luc); err != nil {
			return err
		}
		var err error
		out, err = docSanPhamTao(ctx, q, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("product create: %w", err)
	}
	return out, nil
}

// khopThuocTinh: Object.keys(sku.attributes).sort() so JSON.stringify với
// declared (đã sort). Lệch ⇒ 400 nguyên văn service.ts:57-59 / 197-202.
func khopThuocTinh(sku jsbody.Value, keys, khai []string) error {
	sapUTF16(keys)
	if slices.Equal(keys, khai) {
		return nil
	}
	ma, _ := sku.Lay("sku")
	return loiSaiSP(`SKU "` + ma.ChuoiWTF8() + `" phải có đủ attributes: [` + strings.Join(khai, ", ") + `]`)
}

// themGiaTri = values.create của một attribute: Prisma gộp thành MỘT INSERT
// nhiều dòng, nên chuỗi có NUL làm hỏng cả câu trước khi tốn nextval nào. Ở
// đây chèn từng dòng (cùng thứ tự nextval) và chặn NUL trước dòng đầu.
func themGiaTri(ctx context.Context, q *catalogdb.Queries, aid uuid.UUID, vs []jsbody.Value) error {
	for _, v := range vs {
		if strings.IndexByte(v.ChuoiWTF8(), 0) >= 0 {
			return errPrisma
		}
	}
	for j, v := range vs {
		if err := q.ThemGiaTriThuocTinh(ctx, catalogdb.ThemGiaTriThuocTinhParams{
			AttributeID: aid, Value: v.ChuoiUTF8(), Position: int32(j),
		}); err != nil {
			return err
		}
	}
	return nil
}

// themSku = skus.create một phần tử: SKU rồi inventory (totalStock = stock).
// stock ngoài int4 ⇒ Prisma lỗi lúc bind câu inventory (SKU đã chèn).
func themSku(ctx context.Context, q *catalogdb.Queries, pid uuid.UUID, k jsbody.Value, luc time.Time) (uuid.UUID, error) {
	ma, _ := k.Lay("sku")
	gia, _ := k.Lay("price")
	goc, _ := k.Lay("originalPrice")
	tt, _ := k.Lay("attributes")
	sid, err := q.ThemSku(ctx, catalogdb.ThemSkuParams{
		ProductID: pid, Sku: ma.ChuoiUTF8(), Price: decimalJS(gia.So()), OriginalPrice: decimalJS(goc.So()),
		Attributes: tt.JSON(),
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	kho, _ := k.Lay("stock")
	n, ok := int32JS(kho)
	if !ok {
		return uuid.UUID{}, errPrisma
	}
	if _, err := q.ThemTonKhoSku(ctx, catalogdb.ThemTonKhoSkuParams{SkuID: sid, TotalStock: n, Luc: luc}); err != nil {
		return uuid.UUID{}, err
	}
	return sid, nil
}

// docSanPhamTao = include của create: dòng product, attributes và skus KHÔNG
// ORDER BY (thứ tự heap), values và inventory ghép theo id.
func docSanPhamTao(ctx context.Context, q *catalogdb.Queries, id uuid.UUID) (*SanPhamTao, error) {
	rows, err := q.LaySanPhamGhi(ctx, id.String())
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errPrisma
	}
	goc, err := sanPhamGocTu(rows[0])
	if err != nil {
		return nil, err
	}
	out := &SanPhamTao{SanPhamGoc: *goc}
	attrs, err := q.ListThuocTinhKhongSapXep(ctx, id)
	if err != nil {
		return nil, err
	}
	if out.Attributes, err = ghepThuocTinh(ctx, q, attrs); err != nil {
		return nil, err
	}
	skus, err := q.ListSkusForDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	if out.Skus, err = (&service{q: q}).ghepSkus(ctx, skus); err != nil {
		return nil, err
	}
	return out, nil
}

func ghepThuocTinh(ctx context.Context, q *catalogdb.Queries, attrs []catalogdb.CatalogProductAttribute) ([]Attribute, error) {
	out := make([]Attribute, 0, len(attrs))
	if len(attrs) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(attrs))
	viTri := make(map[uuid.UUID]int, len(attrs))
	for i, a := range attrs {
		ids = append(ids, a.ID)
		viTri[a.ID] = i
		out = append(out, Attribute{ID: a.ID, ProductID: a.ProductID, Name: a.Name, Position: a.Position, Values: []AttributeValue{}})
	}
	vals, err := q.ListGiaTriKhongSapXep(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, v := range vals {
		if i, co := viTri[v.AttributeID]; co {
			out[i].Values = append(out[i].Values, AttributeValue{ID: v.ID, AttributeID: v.AttributeID, Value: v.Value, Position: v.Position})
		}
	}
	return out, nil
}

// ── update / softDelete / restore ───────────────────────────────────────

func (s *ghi) tonTai(ctx context.Context, id string, caDaXoa bool) (uuid.UUID, error) {
	ids, err := s.q.SanPhamGhiTonTai(ctx, catalogdb.SanPhamGhiTonTaiParams{ID: id, CaDaXoa: caDaXoa})
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("product: findOne: %w", err)
	}
	if len(ids) == 0 {
		return uuid.UUID{}, errKhongTimThaySanPham
	}
	return ids[0], nil
}

// Sua = ProductService.update (service.ts:138-155). Thân rỗng ⇒ Prisma không
// UPDATE (không đổi updated_at), chỉ SELECT; outbox vẫn ghi.
func (s *ghi) Sua(ctx context.Context, id string, t jsquery.Than) (*SanPhamGoc, error) {
	pid, err := s.tonTai(ctx, id, false)
	if err != nil {
		return nil, err
	}
	p := catalogdb.SuaSanPhamParams{ID: pid.String()}
	ten, mo, dm := t.Lay("name"), t.Lay("description"), t.Lay("categoryId")
	if ten.Kieu() == jsbody.KieuNull {
		return nil, fmt.Errorf("product update: name null: %w", errPrisma) // Argument `name` must not be null
	}
	if t.LaMang() {
		return nil, fmt.Errorf("product update: data là mảng: %w", errPrisma)
	}
	p.CoName, p.Name = ten.Kieu() != jsbody.KieuUndefined, ten.ChuoiUTF8()
	p.CoDescription, p.Description = mo.Kieu() != jsbody.KieuUndefined, chuoiHayNil(mo)
	p.CoCategory, p.CategoryID = dm.Kieu() != jsbody.KieuUndefined, chuoiHayNil(dm)
	luc := s.luc()
	var out *SanPhamGoc
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, c pgx.Tx) error {
		var row catalogdb.LaySanPhamGhiRow
		if p.CoName || p.CoDescription || p.CoCategory {
			p.Luc = luc
			rows, err := q.SuaSanPham(ctx, p)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return errPrisma
			}
			row = catalogdb.LaySanPhamGhiRow(rows[0])
		} else {
			rows, err := q.LaySanPhamGhi(ctx, pid.String())
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return errPrisma
			}
			row = rows[0]
		}
		if err := outbox.Ghi(ctx, c, suKienSP(suKienSua, id), luc); err != nil {
			return err
		}
		var err error
		out, err = sanPhamGocTu(row)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("product update: %w", err)
	}
	return out, nil
}

// XoaMem = ProductService.softDelete (service.ts:157-176).
func (s *ghi) XoaMem(ctx context.Context, id string) (*SanPhamGoc, error) {
	pid, err := s.tonTai(ctx, id, false)
	if err != nil {
		return nil, err
	}
	luc := s.luc()
	var out *SanPhamGoc
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, c pgx.Tx) error {
		if _, err := q.DatTrangThaiSkuCuaSanPham(ctx, catalogdb.DatTrangThaiSkuCuaSanPhamParams{Status: 0, ProductID: pid.String()}); err != nil {
			return err
		}
		rows, err := q.DatXoaSanPham(ctx, catalogdb.DatXoaSanPhamParams{Deleted: 1, DeletedAt: &luc, Luc: luc, ID: pid.String()})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errPrisma
		}
		if err := outbox.Ghi(ctx, c, suKienSP(suKienXoaMem, id), luc); err != nil {
			return err
		}
		out, err = sanPhamGocTu(catalogdb.LaySanPhamGhiRow(rows[0]))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("product softDelete: %w", err)
	}
	return out, nil
}

// KhoiPhuc = ProductService.restore (service.ts:178-184): $transaction mảng ⇒
// data là [{count}, product]; không outbox.
func (s *ghi) KhoiPhuc(ctx context.Context, id string) ([]any, error) {
	pid, err := s.tonTai(ctx, id, true)
	if err != nil {
		return nil, err
	}
	luc := s.luc()
	var out []any
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, _ pgx.Tx) error {
		n, err := q.DatTrangThaiSkuCuaSanPham(ctx, catalogdb.DatTrangThaiSkuCuaSanPhamParams{Status: 1, ProductID: pid.String()})
		if err != nil {
			return err
		}
		rows, err := q.DatXoaSanPham(ctx, catalogdb.DatXoaSanPhamParams{Deleted: 0, Luc: luc, ID: pid.String()})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errPrisma
		}
		sp, err := sanPhamGocTu(catalogdb.LaySanPhamGhiRow(rows[0]))
		if err != nil {
			return err
		}
		out = []any{DemCapNhat{Count: n}, sp}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("product restore: %w", err)
	}
	return out, nil
}

// ── SKU / attribute ──────────────────────────────────────────────────────

// SuaSku = ProductService.updateSku (service.ts:186-190): findFirst ngoài tx,
// rồi update có include (Prisma tự mở tx). Field null ⇒ Prisma validation
// (500) trước câu UPDATE; thân rỗng ⇒ chỉ SELECT.
func (s *ghi) SuaSku(ctx context.Context, id, skuID string, t jsquery.Than) (*Sku, error) {
	ids, err := s.q.SkuCuaSanPhamTonTai(ctx, catalogdb.SkuCuaSanPhamTonTaiParams{SkuID: skuID, ProductID: id})
	if err != nil {
		return nil, fmt.Errorf("product updateSku: findSku: %w", err)
	}
	if len(ids) == 0 {
		return nil, errSkuKhongTonTai
	}
	sid := ids[0]
	p := catalogdb.SuaSkuParams{ID: sid}
	gia, goc, tt := t.Lay("price"), t.Lay("originalPrice"), t.Lay("status")
	for _, v := range []jsbody.Value{gia, goc, tt} {
		if v.Kieu() == jsbody.KieuNull {
			return nil, fmt.Errorf("product updateSku: field null: %w", errPrisma)
		}
	}
	if t.LaMang() {
		return nil, fmt.Errorf("product updateSku: data là mảng: %w", errPrisma)
	}
	if p.CoPrice = gia.Kieu() == jsbody.KieuSo; p.CoPrice {
		p.Price = decimalJS(gia.So())
	}
	if p.CoOriginalPrice = goc.Kieu() == jsbody.KieuSo; p.CoOriginalPrice {
		p.OriginalPrice = decimalJS(goc.So())
	}
	if p.CoStatus = tt.Kieu() == jsbody.KieuSo; p.CoStatus {
		var ok bool
		if p.Status, ok = int32JS(tt); !ok {
			return nil, fmt.Errorf("product updateSku: status ngoài int4: %w", errPrisma)
		}
	}
	var out *Sku
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, _ pgx.Tx) error {
		if p.CoPrice || p.CoOriginalPrice || p.CoStatus {
			n, err := q.SuaSku(ctx, p)
			if err != nil {
				return err
			}
			if n == 0 {
				return errPrisma
			}
		}
		var err error
		out, err = docSku(ctx, q, sid)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("product updateSku: %w", err)
	}
	return out, nil
}

func docSku(ctx context.Context, q *catalogdb.Queries, sid uuid.UUID) (*Sku, error) {
	rows, err := q.LaySkuGhi(ctx, sid)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errPrisma
	}
	ks, err := (&service{q: q}).ghepSkus(ctx, []catalogdb.CatalogProductSku{catalogdb.CatalogProductSku(rows[0])})
	if err != nil {
		return nil, err
	}
	return &ks[0], nil
}

// ThemThuocTinh = ProductService.addAttribute (service.ts:192-196):
// position ?? 0, values theo thứ tự với position = chỉ số.
func (s *ghi) ThemThuocTinh(ctx context.Context, id string, t jsquery.Than) (*Attribute, error) {
	pid, err := s.tonTai(ctx, id, false)
	if err != nil {
		return nil, err
	}
	var vt int32
	if p := t.Lay("position"); p.Kieu() == jsbody.KieuSo {
		var ok bool
		if vt, ok = int32JS(p); !ok {
			return nil, fmt.Errorf("product addAttribute: position ngoài int4: %w", errPrisma)
		}
	}
	var out *Attribute
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, _ pgx.Tx) error {
		aid, err := q.ThemThuocTinh(ctx, catalogdb.ThemThuocTinhParams{ProductID: pid, Name: t.Lay("name").ChuoiUTF8(), Position: vt})
		if err != nil {
			return err
		}
		if err := themGiaTri(ctx, q, aid, t.Lay("values").Mang()); err != nil {
			return err
		}
		rows, err := q.LayThuocTinhGhi(ctx, aid)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errPrisma
		}
		as, err := ghepThuocTinh(ctx, q, rows)
		if err != nil {
			return err
		}
		out = &as[0]
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("product addAttribute: %w", err)
	}
	return out, nil
}

// ThemSkuMoi = ProductService.addSku (service.ts:198-205): so key attributes
// với tên attribute của product (findOne), rồi create SKU + inventory.
func (s *ghi) ThemSkuMoi(ctx context.Context, id string, t jsquery.Than) (*Sku, error) {
	pid, err := s.tonTai(ctx, id, false)
	if err != nil {
		return nil, err
	}
	khai, err := s.q.TenThuocTinhSanPham(ctx, pid)
	if err != nil {
		return nil, fmt.Errorf("product addSku: attributes: %w", err)
	}
	sapUTF16(khai)
	tt := t.Lay("attributes")
	if err := khopThuocTinh(thanThanhObject(t), tt.Keys(), khai); err != nil {
		return nil, err
	}
	luc := s.luc()
	var out *Sku
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries, _ pgx.Tx) error {
		sid, err := themSku(ctx, q, pid, thanThanhObject(t), luc)
		if err != nil {
			return err
		}
		out, err = docSku(ctx, q, sid)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("product addSku: %w", err)
	}
	return out, nil
}

// thanThanhObject dựng lại object {sku, price, originalPrice, attributes,
// stock} từ Than của CreateSkuDto để dùng chung themSku/khopThuocTinh.
func thanThanhObject(t jsquery.Than) jsbody.Value {
	keys := []string{"sku", "price", "originalPrice", "attributes", "stock"}
	vals := make([]jsbody.Value, len(keys))
	for i, k := range keys {
		vals[i] = t.Lay(k)
	}
	return jsbody.TaoObject(keys, vals)
}

// ── tiện ích ────────────────────────────────────────────────────────────

func suKienSP(loai, id string) outbox.SuKien {
	b := append([]byte(`{"productId":`), jsjson.AppendChuoi(nil, id)...)
	b = append(b, '}')
	return outbox.SuKien{AggregateType: loaiTongHop, AggregateID: id, EventType: loai, Payload: b}
}

func sanPhamGocTu(r catalogdb.LaySanPhamGhiRow) (*SanPhamGoc, error) {
	sao, err := jsjson.Normalize(r.StarDistribution)
	if err != nil {
		return nil, err
	}
	return &SanPhamGoc{
		ID: r.ID, ShopID: r.ShopID, CategoryID: r.CategoryID, Name: r.Name, Slug: r.Slug, Description: r.Description,
		Status: r.Status, Deleted: r.Deleted, AvgRating: chuoiDecimal(r.AvgRating), ReviewCount: r.ReviewCount,
		StarDistribution: sao, RatingUpdatedAt: thoiGianHayNil(r.RatingUpdatedAt), SoldCount: r.SoldCount,
		CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt), DeletedAt: thoiGianHayNil(r.DeletedAt),
	}, nil
}

func thoiGianHayNil(t *time.Time) *httpx.Time {
	if t == nil {
		return nil
	}
	x := httpx.NewTime(*t)
	return &x
}

// chuoiHayNil: chuỗi ⇒ UTF-8 (surrogate lẻ ⇒ U+FFFD như pg của Node); null
// (IsOptional cho qua) hay undefined ⇒ nil (NULL / bỏ cột).
func chuoiHayNil(v jsbody.Value) *string {
	if v.Kieu() != jsbody.KieuChuoi {
		return nil
	}
	s := v.ChuoiUTF8()
	return &s
}

// truthyChuoi là `!!data.shopId` với shopId đã qua IsString (hoặc null/undefined).
func truthyChuoi(v jsbody.Value) bool {
	return v.Kieu() == jsbody.KieuChuoi && v.ChuoiWTF8() != ""
}

// int32JS: số nguyên của JS (đã qua IsInt) vừa int4 thì trả, ngoài miền ⇒
// false (PG báo "out of range for type integer" lúc bind câu của Prisma).
func int32JS(v jsbody.Value) (int32, bool) {
	f := v.So()
	if f < math.MinInt32 || f > math.MaxInt32 {
		return 0, false
	}
	return int32(f), true
}

// decimalJS là số JS ⇒ Prisma.Decimal ⇒ chuỗi tham số: chữ số ngắn nhất của
// Number#toString viết dạng thường (1e21 ⇒ "1000000000000000000000", 1e-7 ⇒
// "0.0000001"; chụp bằng client Prisma thật). PG làm tròn về numeric(19,4)
// hay báo tràn như với Nest.
func decimalJS(f float64) decimal.Decimal {
	if f == 0 {
		return decimal.Zero
	}
	return decimal.RequireFromString(strconv.FormatFloat(f, 'e', -1, 64))
}

// sapUTF16 là Array#sort mặc định trên mảng chuỗi: so theo đơn vị UTF-16.
func sapUTF16(a []string) {
	slices.SortStableFunc(a, func(x, y string) int { return slices.Compare(donViUTF16(x), donViUTF16(y)) })
}

// donViUTF16 giải chuỗi WTF-8 (UTF-8 hợp lệ là trường hợp riêng) ra đơn vị
// UTF-16; surrogate lẻ (ED A0..BF xx) giữ nguyên đơn vị.
func donViUTF16(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		c := s[i]
		var cp rune
		switch {
		case c < 0x80:
			cp, i = rune(c), i+1
		case c < 0xE0 && i+1 < len(s):
			cp, i = rune(c&0x1F)<<6|rune(s[i+1]&0x3F), i+2
		case c < 0xF0 && i+2 < len(s):
			cp, i = rune(c&0x0F)<<12|rune(s[i+1]&0x3F)<<6|rune(s[i+2]&0x3F), i+3
		case i+3 < len(s):
			cp, i = rune(c&0x07)<<18|rune(s[i+1]&0x3F)<<12|rune(s[i+2]&0x3F)<<6|rune(s[i+3]&0x3F), i+4
		default:
			cp, i = 0xFFFD, i+1
		}
		if cp >= 0x10000 {
			cp -= 0x10000
			out = append(out, uint16(0xD800+(cp>>10)), uint16(0xDC00+(cp&0x3FF)))
			continue
		}
		out = append(out, uint16(cp))
	}
	return out
}
