// internal/catalog/product/service.go
package product

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

// viewReader là phần của productview.Reader mà service dùng — interface nhỏ
// không export (ADR-004 §5). catalog.product_view thuộc catalog/productview;
// product đọc nó qua cạnh allowlist {catalog/product → catalog/productview}
// (S23), như ProductController của Nest dùng ProductViewRepository: ByID,
// BySlug cho detail, FindAllCursor (SQL động) cho listing.
type viewReader interface {
	ByID(ctx context.Context, id string) (productview.View, bool, error)
	BySlug(ctx context.Context, slug string) (productview.View, bool, error)
	FindAllCursor(ctx context.Context, b productview.BoLocDanhSach) ([]productview.View, error)
}

// store là phần của catalogdb.Queries mà service dùng. Cả năm method sinh từ
// db/query/catalog/product.sql (luật (c)); Q5 đọc chéo catalog.inventories qua
// header `-- cross-read` của file đó.
type store interface {
	GetLiveProductID(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
	ListAttributesForDetail(ctx context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductAttribute, error)
	ListSkusForDetail(ctx context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductSku, error)
	ListAttributeValuesForDetail(ctx context.Context, attributeIds []uuid.UUID) ([]catalogdb.CatalogAttributeValue, error)
	ListInventoriesForDetail(ctx context.Context, skuIds []uuid.UUID) ([]catalogdb.CatalogInventory, error)
}

type service struct {
	views viewReader
	q     store
}

func newService(views viewReader, q store) *service { return &service{views: views, q: q} }

// loiKhongTimThay là NotFoundException của Nest kèm nguyên văn message: Is
// cho StatusFor ra 404, UserMessage thay câu chung (mẫu validationErr của
// httpx/decode.go).
type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errKhongTimThaySanPham: NotFoundException của product.controller.ts:105
// (KS1b mảng detail §3.1, đã probe).
const errKhongTimThaySanPham = loiKhongTimThay("Không tìm thấy sản phẩm")

// reUUID port NGUYÊN VĂN UUID_REGEX của product.controller.ts:32
// (/^[0-9a-f]{8}-…-[0-9a-f]{12}$/i): lỏng, không xét version/variant, mọi
// hoa/thường. `$` của Go (không cờ m) chỉ khớp cuối chuỗi như JS; không ký tự
// ngoài ASCII nào fold về a-f (KS1b §4 ý 6).
var reUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Detail port ProductController.findOne (product.controller.ts:86-114) cùng
// findAttributesAndSkus (product.repository.ts:188-200):
//
//  1. idOrSlug (đã decode một lần bởi DecodePathParams) khớp reUUID ⇒ tra view
//     theo id, ngược lại theo slug. "{uuid}", 32 hex liền, "abc" đi nhánh slug
//     ⇒ 404, không phải 500 như các route ép ::uuid thẳng từ param.
//  2. `!view || view.deleted === 1 || view.status !== 1` ⇒ 404 nguyên văn. So
//     sánh là "=== 1": view deleted=2, status=1 vẫn 200. KHÁC route images
//     (deleted = 0) — không dùng chung helper "sản phẩm còn sống".
//  3. Q1 products (id, deleted = 0). Không có dòng (view còn sống mà product
//     đã xoá) ⇒ 200 với attributes: [] và skus: [].
//  4. Q2 attributes, Q3 skus, rồi Q4 values và Q5 inventories cho các id vừa
//     đọc. Nest chạy nhánh attributes và nhánh skus song song (KS1b bản sửa
//     C6); ở đây tuần tự, kết quả như nhau. Không transaction, như Nest.
//  5. Ghép theo ĐÚNG thứ tự hàng PG trả, KHÔNG sort lại (ghepAttributes,
//     ghepSkus): attributes theo Q2, values gom theo attribute_id giữ thứ tự
//     Q4, skus theo Q3 (cố ý không ORDER BY — S6), inventory 1-1 theo
//     sku_id, thiếu ⇒ null.
//
// Lỗi của view hay của query nào cũng đi lên nguyên (bọc %w) ⇒ 500 như Prisma
// ném lỗi thô: vd idOrSlug chứa byte NUL ("%00") ⇒ PG 22021.
func (s *service) Detail(ctx context.Context, idOrSlug string) (*Detail, error) {
	var (
		v     productview.View
		found bool
		err   error
	)
	if reUUID.MatchString(idOrSlug) {
		v, found, err = s.views.ByID(ctx, idOrSlug)
	} else {
		v, found, err = s.views.BySlug(ctx, idOrSlug)
	}
	if err != nil {
		return nil, fmt.Errorf("product detail: view: %w", err)
	}
	if !found || v.Deleted == 1 || v.Status != 1 {
		return nil, errKhongTimThaySanPham
	}

	vd, err := tuViewDTO(v)
	if err != nil {
		return nil, fmt.Errorf("product detail: %w", err)
	}
	// Attributes và Skus khởi tạo rỗng non-nil (`variants?.attributes ?? []`).
	d := &Detail{ViewDTO: vd, Attributes: []Attribute{}, Skus: []Sku{}}

	if _, err := s.q.GetLiveProductID(ctx, v.ID); errors.Is(err, pgx.ErrNoRows) {
		return d, nil
	} else if err != nil {
		return nil, fmt.Errorf("product detail: kiểm sản phẩm: %w", err)
	}

	attrs, err := s.q.ListAttributesForDetail(ctx, v.ID)
	if err != nil {
		return nil, fmt.Errorf("product detail: attributes: %w", err)
	}
	skus, err := s.q.ListSkusForDetail(ctx, v.ID)
	if err != nil {
		return nil, fmt.Errorf("product detail: skus: %w", err)
	}

	if d.Attributes, err = s.ghepAttributes(ctx, attrs); err != nil {
		return nil, err
	}
	if d.Skus, err = s.ghepSkus(ctx, skus); err != nil {
		return nil, err
	}
	return d, nil
}

// List port ProductController.findAll (product.controller.ts:57-74) cùng phần
// ngoài DB của ProductViewRepository.findAllCursor
// (product-view.repository.ts:22-66):
//
//  1. `opts.cursor ? decodeCursor(opts.cursor) : null`: pagination.Decode;
//     không giải được (kể cả chuỗi rỗng) ⇒ trang 1, không bao giờ 400. Chỉ id
//     của cursor được dùng, NGUYÊN VĂN: cursor không mang sort, nên cursor
//     phát ở sort này dùng cho sort khác vẫn là mỏ neo theo id (KS1c C6); id
//     chữ HOA, {uuid} hay rác để FindAllCursor và Postgres quyết định.
//  2. MỘT lần FindAllCursor với Take = limit + 1. Bộ lọc đi nguyên:
//     categoryId, shopId giữ chữ HOA; isFlashSale false vẫn lọc;
//     minPrice/maxPrice có thể là +Inf.
//  3. Có hơn limit dòng ⇒ cắt còn limit, nextCursor = cursor(id, createdAt)
//     của ITEM CUỐI trang, ở mọi sort; ngược lại null (kể cả trang vừa khít
//     limit). hasMore = nextCursor != null.
//  4. Mỗi dòng thành item bằng tuViewDTO (25 key, như detail).
//
// Lỗi nào cũng đi lên nguyên (bọc "product list: %w") ⇒ 500, như Prisma ném
// lỗi thô: id cursor bị uuid_in từ chối (22P02), hết hạn context do handler
// đặt (pg.TimeoutTruyVanDong).
func (s *service) List(ctx context.Context, b BoLoc) (*TrangSanPham, error) {
	bl := productview.BoLocDanhSach{
		CategoryID: b.CategoryID, ShopID: b.ShopID, IsFlashSale: b.IsFlashSale,
		MinPrice: b.MinPrice, MaxPrice: b.MaxPrice,
		SapXep: productview.SapXep(b.Sort), Take: b.Limit + 1,
	}
	if c, ok := pagination.Decode(b.Cursor); ok {
		bl.CursorID = &c.ID
	}
	rows, err := s.views.FindAllCursor(ctx, bl)
	if err != nil {
		return nil, fmt.Errorf("product list: %w", err)
	}
	coTrangSau := len(rows) > b.Limit
	if coTrangSau {
		rows = rows[:b.Limit]
	}
	trang := &TrangSanPham{Items: make([]ViewDTO, 0, len(rows))}
	for _, v := range rows {
		item, err := tuViewDTO(v)
		if err != nil {
			return nil, fmt.Errorf("product list: %w", err)
		}
		trang.Items = append(trang.Items, item)
	}
	if coTrangSau && len(rows) > 0 {
		cuoi := rows[len(rows)-1]
		c := pagination.Encode(cuoi.ID.String(), cuoi.CreatedAt)
		trang.NextCursor = &c
	}
	trang.HasMore = trang.NextCursor != nil
	return trang, nil
}

// ghepAttributes là nửa attributes của bước 4–5 trong Detail: Q4 đọc values
// cho id attribute theo thứ tự hàng Q2, rồi gom values theo attribute_id, giữ
// thứ tự hàng Q4; attribute không có value nào vẫn có values: []. attrs rỗng
// ⇒ [] và không phát Q4.
func (s *service) ghepAttributes(ctx context.Context, attrs []catalogdb.CatalogProductAttribute) ([]Attribute, error) {
	out := make([]Attribute, 0, len(attrs))
	if len(attrs) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(attrs))
	viTri := make(map[uuid.UUID]int, len(attrs))
	for i, a := range attrs {
		ids = append(ids, a.ID)
		viTri[a.ID] = i
		out = append(out, Attribute{
			ID: a.ID, ProductID: a.ProductID, Name: a.Name, Position: a.Position, Values: []AttributeValue{},
		})
	}
	vals, err := s.q.ListAttributeValuesForDetail(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("product detail: attribute values: %w", err)
	}
	for _, val := range vals {
		if i, co := viTri[val.AttributeID]; co {
			out[i].Values = append(out[i].Values, AttributeValue{
				ID: val.ID, AttributeID: val.AttributeID, Value: val.Value, Position: val.Position,
			})
		}
	}
	return out, nil
}

// ghepSkus là nửa skus của bước 4–5 trong Detail: Q5 đọc inventory cho id SKU
// theo thứ tự hàng Q3, ghép 1-1 theo sku_id (thiếu ⇒ null), attributes của
// từng SKU qua jsjson.Normalize; giữ thứ tự hàng Q3. skus rỗng ⇒ [] và không
// phát Q5.
func (s *service) ghepSkus(ctx context.Context, skus []catalogdb.CatalogProductSku) ([]Sku, error) {
	out := make([]Sku, 0, len(skus))
	if len(skus) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(skus))
	for _, k := range skus {
		ids = append(ids, k.ID)
	}
	invs, err := s.q.ListInventoriesForDetail(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("product detail: inventories: %w", err)
	}
	theoSku := make(map[uuid.UUID]*Inventory, len(invs))
	for _, r := range invs {
		theoSku[r.SkuID] = &Inventory{
			ID: r.ID, SkuID: r.SkuID, TotalStock: r.TotalStock, ReservedStock: r.ReservedStock,
			IsFlashSale: r.IsFlashSale, FlashSaleStock: r.FlashSaleStock,
			FlashSaleReserved: r.FlashSaleReserved, FlashSaleSold: r.FlashSaleSold,
			CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
		}
	}
	for _, k := range skus {
		thuocTinh, err := jsjson.Normalize(k.Attributes)
		if err != nil {
			return nil, fmt.Errorf("product detail: attributes của sku %s: %w", k.ID, err)
		}
		out = append(out, Sku{
			ID: k.ID, ProductID: k.ProductID, Sku: k.Sku,
			Price: k.Price.String(), OriginalPrice: k.OriginalPrice.String(), CurrencyCode: k.CurrencyCode,
			Attributes: thuocTinh, Status: k.Status, SoldCount: k.SoldCount,
			Inventory: theoSku[k.ID],
		})
	}
	return out, nil
}

// tuViewDTO dựng 25 key của ViewDTO từ dòng view — item của listing và 25 key
// đầu của Detail: sku_attributes qua jsjson.Normalize, decimal ⇒ chuỗi qua
// chuoiDecimal, category_path nil ⇒ [] (không null). Lỗi không mang tiền tố
// route: bên gọi tự bọc (Detail bọc "product detail: ", List bọc "product
// list: ").
func tuViewDTO(v productview.View) (ViewDTO, error) {
	skuAttributes, err := jsjson.Normalize(v.SkuAttributes)
	if err != nil {
		return ViewDTO{}, fmt.Errorf("sku_attributes của view %s: %w", v.ID, err)
	}
	path := v.CategoryPath
	if path == nil {
		path = []uuid.UUID{}
	}
	return ViewDTO{
		ID: v.ID, Name: v.Name, Status: v.Status, Deleted: v.Deleted,
		ShopID: v.ShopID, ShopName: v.ShopName, CategoryID: v.CategoryID,
		MinPrice: chuoiDecimal(v.MinPrice), MaxPrice: chuoiDecimal(v.MaxPrice),
		TotalStock: v.TotalStock, SkuCount: v.SkuCount,
		AvgRating: chuoiDecimal(v.AvgRating), ReviewCount: v.ReviewCount,
		IsFlashSale: v.IsFlashSale, FlashSalePrice: chuoiDecimal(v.FlashSalePrice), FlashSaleStock: v.FlashSaleStock,
		Slug: v.Slug, Description: v.Description, ThumbnailURL: v.ThumbnailURL, SoldCount: v.SoldCount,
		SkuAttributes: skuAttributes, CategoryPath: path,
		CreatedAt: httpx.NewTime(v.CreatedAt), UpdatedAt: httpx.NewTime(v.UpdatedAt), ViewedAt: httpx.NewTime(v.ViewedAt),
	}, nil
}

// chuoiDecimal đổi numeric nullable sang chuỗi như Prisma.Decimal qua
// JSON.stringify: String() của shopspring cắt số 0 cuối ("199000.0000" →
// "199000", "4.50" → "4.5", "0.0000" → "0"). NUMERIC(19,4) và (3,2) không bao
// giờ tới ngưỡng decimal.js chuyển sang dạng mũ (≥1e21, <1e-7). NULL ⇒ nil.
func chuoiDecimal(d decimal.NullDecimal) *string {
	if !d.Valid {
		return nil
	}
	s := d.Decimal.String()
	return &s
}
