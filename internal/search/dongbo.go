// internal/search/dongbo.go
//
// Phía ghi ES của search (SP4a Task 11, spec SP4 §4.5–§4.6): port
// search/services/search-sync.service.ts (upsertProduct, deleteProduct,
// bulkUpsert), search/domain/search-document.ts (toSearchDocument) và
// reindexCategoryBatch của search/services/search-backfill.service.ts tại
// Nest 475ac71. Hai consumer gọi vào đây ở dongbo_consumer.go.
//
// Mọi lệnh ghi ES đi qua ResilientCallService.execute('es-bulk-index', …,
// {retry: {maxAttempts 3, baseDelayMs 300, maxDelayMs 3000}}): breaker
// es-bulk-index (opossum, dùng chung cả process) bọc vòng thử lại của
// RetryService (full jitter, retryOn = isRetryable của error-classifier.ts)
// — goiES, thuLai và phân loại lỗi ở loi_es.go. Đọc view và gọi ES chạy NGOÀI tx dispatch như Nest (PrismaService toàn cục,
// client ES không biết tx): ctx của chúng bỏ hạn tx (context.WithoutCancel).
package search

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

// aliasIndex: SEARCH_INDEX_ALIAS (search/constants/search-events.ts).
const aliasIndex = "products"

// loReindex: CATEGORY_REINDEX_BATCH_SIZE (search-backfill.service.ts).
const loReindex = 200

// RetryService.execute với ES_WRITE_OPTS (search-sync.service.ts:9-11).
const (
	soLanThuES = 3
	treCoSoES  = 300 * time.Millisecond
	treToiDaES = 3000 * time.Millisecond
)

// CauHinhBreakerESBulkIndex là cfg.targets['es-bulk-index'] của
// resilience.config.ts: baseDefaults với timeout = RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS
// (config.ResilienceESBulkIndexTimeoutMS, mặc định 3000), cộng số bucket mặc
// định của opossum.
//
// timeoutMS ≤ 0 (chỉ gặp khi test dựng config.Config bằng literal;
// config.Load luôn ≥ 100) là mặc định 3000.
func CauHinhBreakerESBulkIndex(timeoutMS float64) breaker.Config {
	if timeoutMS <= 0 {
		timeoutMS = 3000
	}
	return breaker.Config{
		Ten:               "es-bulk-index",
		Timeout:           time.Duration(timeoutMS * float64(time.Millisecond)),
		NguongLoiPhanTram: 50,
		NguongLuot:        5,
		CuaSo:             10 * time.Second,
		SoBucket:          10,
		ThoiGianMo:        30 * time.Second,
	}
}

// ghiES là ba lệnh ghi của *es.Client mà DongBo dùng (test thay bằng bản giả
// được, nhưng test của package dùng es.Client thật trên httptest).
type ghiES interface {
	Index(ctx context.Context, index, id string, doc []byte, refresh string) error
	Delete(ctx context.Context, index, id string) error
	Bulk(ctx context.Context, ndjson []byte, refresh string) ([]byte, error)
}

// docView là phần của productview.Reader mà DongBo đọc (ProductViewRepository
// của Nest: findById, findAllCursor).
type docView interface {
	ChoIndexTheoID(ctx context.Context, id string) (productview.ViewChoIndex, bool, error)
	FindAllCursorChoIndex(ctx context.Context, b productview.BoLocDanhSach) ([]productview.ViewChoIndex, error)
}

// DongBo = SearchSyncService + reindexCategoryBatch của SearchBackfillService.
type DongBo struct {
	es    ghiES
	views docView
	ngat  *breaker.Breaker
	log   *slog.Logger
	// ngauNhien là Math.random của computeDelay; ngu là setTimeout của
	// RetryService (không huỷ được: Nest không có AbortSignal). Test thay.
	ngauNhien func() float64
	ngu       func(time.Duration)
}

func moiDongBo(c ghiES, views docView, ngat *breaker.Breaker, log *slog.Logger) *DongBo {
	if log == nil {
		log = slog.Default()
	}
	return &DongBo{es: c, views: views, ngat: ngat, log: log, ngauNhien: rand.Float64, ngu: time.Sleep}
}

// UpsertProduct = upsertProduct(productId): đọc view (findById, id nguyên văn
// tới Postgres); không có hay deleted !== 0 ⇒ DeleteProduct; còn lại PUT doc
// toSearchDocument vào alias products qua es-bulk-index. Lỗi đọc view (vd id
// hỏng ⇒ 22P02) đi lên.
func (s *DongBo) UpsertProduct(ctx context.Context, productID string) error {
	ctx = context.WithoutCancel(ctx)
	v, co, err := s.views.ChoIndexTheoID(ctx, productID)
	if err != nil {
		return err
	}
	if !co || v.Deleted != 0 {
		s.log.DebugContext(ctx, "search-sync: product không có trong view hay đã xoá mềm ⇒ xoá khỏi ES",
			slog.String("productId", productID))
		return s.DeleteProduct(ctx, productID)
	}
	doc := taiLieuTimKiem(v)
	return s.goiES(ctx, func(c context.Context) error { return s.es.Index(c, aliasIndex, productID, doc, "false") })
}

// DeleteProduct = deleteProduct(productId): DELETE doc qua es-bulk-index;
// lỗi có statusCode 404 (theo getter statusCode của @elastic/transport) ⇒ bỏ
// qua — 404 vẫn là một failure của breaker như ở Nest (NB-112).
func (s *DongBo) DeleteProduct(ctx context.Context, productID string) error {
	err := s.goiES(context.WithoutCancel(ctx), func(c context.Context) error { return s.es.Delete(c, aliasIndex, productID) })
	if err != nil && maTrangThaiES(err) == 404 {
		return nil
	}
	return err
}

// KetQuaLo là CategoryReindexBatchResult của reindexCategoryBatch.
type KetQuaLo struct {
	SoLuong, DaIndex, Loi int
	// CursorSau: nextCursor (encodeCursor của dòng cuối lô) khi còn lô sau;
	// nil khi hết.
	CursorSau *string
}

// ReindexCategoryBatch = reindexCategoryBatch(categoryId, cursor): một lô
// (tối đa 200) view chưa xoá, kể cả ẩn, của cây con danh mục (category_id
// hay category_path chứa nó), sắp created_at DESC, id DESC, rồi bulkUpsert.
// categoryID nil ⇒ không lọc danh mục (`opts.categoryId ? … : {}` của
// findAllCursor với giá trị falsy — NB-111); cursorID nil ⇒ lô đầu (cursor
// vắng hay decodeCursor trả null). Bên gọi (consumer) đã ép kiểu payload như
// JS.
func (s *DongBo) ReindexCategoryBatch(ctx context.Context, categoryID, cursorID *string) (KetQuaLo, error) {
	ctx = context.WithoutCancel(ctx)
	vs, err := s.views.FindAllCursorChoIndex(ctx, productview.BoLocDanhSach{
		CategoryID: categoryID, CursorID: cursorID, SapXep: productview.SapXepRecent, Take: loReindex + 1, BaoGomAn: true,
	})
	if err != nil {
		return KetQuaLo{}, err
	}
	var kq KetQuaLo
	if len(vs) > loReindex {
		vs = vs[:loReindex]
		cuoi := vs[len(vs)-1]
		c := pagination.Encode(cuoi.ID, cuoi.CreatedAt)
		kq.CursorSau = &c
	}
	kq.SoLuong = len(vs)
	kq.DaIndex, kq.Loi, err = s.bulkUpsert(ctx, vs)
	if err != nil {
		return KetQuaLo{}, err
	}
	if kq.Loi > 0 {
		s.log.WarnContext(ctx, "search: category reindex có doc lỗi trong lô", slog.Int("errors", kq.Loi), slog.Int("count", kq.SoLuong))
	}
	return kq, nil
}

// bulkUpsert: lô rỗng ⇒ không gọi ES. Thân NDJSON {"index":{"_index","_id"}}
// rồi doc cho từng view; response đọc như JS: `if (result.errors)` rồi `for
// (const item of result.items)` đếm `item.index?.error`.
func (s *DongBo) bulkUpsert(ctx context.Context, vs []productview.ViewChoIndex) (daIndex, loi int, err error) {
	if len(vs) == 0 {
		return 0, 0, nil
	}
	var b []byte
	for _, v := range vs {
		b = append(b, `{"index":{"_index":"`+aliasIndex+`","_id":`...)
		b = jsjson.AppendChuoi(b, v.ID)
		b = append(b, "}}\n"...)
		b = append(b, taiLieuTimKiem(v)...)
		b = append(b, '\n')
	}
	var than []byte
	if err := s.goiES(ctx, func(c context.Context) error {
		r, err := s.es.Bulk(c, b, "false")
		than = r
		return err
	}); err != nil {
		return 0, 0, err
	}
	loi, err = demLoiBulk(than)
	if err != nil {
		return 0, 0, err
	}
	return len(vs) - loi, loi, nil
}

// errTypeErrorBulk: response bulk làm vòng đếm lỗi của Nest ném TypeError
// (result null, items không lặp được, phần tử null).
var errTypeErrorBulk = errors.New("search: TypeError khi đọc response bulk (result/items không như ES trả)")

// demLoiBulk đọc thân response bulk theo ngữ nghĩa JS của bulkUpsert.
func demLoiBulk(than []byte) (int, error) {
	r, err := jsbody.Parse(than)
	if err != nil {
		// Thân 2xx không phải JSON: DeserializationError của client Nest.
		return 0, fmt.Errorf("search: response bulk không phải JSON: %w", err)
	}
	if r.Kieu() == jsbody.KieuNull {
		return 0, errTypeErrorBulk
	}
	if !truthy(truong(r, "errors")) {
		return 0, nil
	}
	items := truong(r, "items")
	switch items.Kieu() {
	case jsbody.KieuChuoi:
		return 0, nil // lặp theo ký tự; "x".index là undefined
	case jsbody.KieuMang:
	default:
		return 0, errTypeErrorBulk // không lặp được
	}
	loi := 0
	for _, it := range items.Mang() {
		if it.Kieu() == jsbody.KieuNull {
			return 0, errTypeErrorBulk
		}
		if truthy(truong(truong(it, "index"), "error")) {
			loi++
		}
	}
	return loi, nil
}

// ── toSearchDocument ─────────────────────────────────────────────────────────

// taiLieuTimKiem = JSON.stringify(toSearchDocument(view)), key theo thứ tự
// literal của Nest.
func taiLieuTimKiem(v productview.ViewChoIndex) []byte {
	b := make([]byte, 0, 512)
	chuoi := func(k, s string) {
		b = append(b, `"`+k+`":`...)
		b = jsjson.AppendChuoi(b, s)
		b = append(b, ',')
	}
	so := func(k string, f float64) {
		b = append(b, `"`+k+`":`...)
		b = jsjson.AppendSo(b, f)
		b = append(b, ',')
	}
	b = append(b, '{')
	chuoi("productId", v.ID)
	chuoi("shopId", v.ShopID)
	cat := ""
	if v.CategoryID != nil {
		cat = *v.CategoryID
	}
	chuoi("categoryId", cat)
	path := v.CategoryPath
	if len(path) == 0 {
		path = nil
		if cat != "" {
			path = []string{cat}
		}
	}
	b = append(b, `"categoryPath":[`...)
	for i, p := range path {
		if i > 0 {
			b = append(b, ',')
		}
		b = jsjson.AppendChuoi(b, p)
	}
	b = append(b, "],"...)
	chuoi("name", v.Name)
	chuoi("description", chuoiHoacRong(v.Description))
	so("minPrice", soCuaNumeric(v.MinPrice))
	so("maxPrice", soCuaNumeric(v.MaxPrice))
	so("avgRating", soCuaNumeric(v.AvgRating))
	so("reviewCount", float64(v.ReviewCount))
	so("soldCount", float64(v.SoldCount))
	if v.Status == 1 {
		chuoi("status", "ACTIVE")
	} else {
		chuoi("status", "INACTIVE")
	}
	b = append(b, `"isFlashSale":`+strconv.FormatBool(v.IsFlashSale)+`,"isDeleted":`+strconv.FormatBool(v.Deleted != 0)+`,`...)
	chuoi("thumbnailUrl", chuoiHoacRong(v.ThumbnailURL))
	slug := v.ID
	if v.Slug != nil {
		slug = *v.Slug
	}
	chuoi("slug", slug)
	b = append(b, `"skuAttributes":`...)
	b = thuocTinhSKU(b, v.SkuAttributes)
	b = append(b, ',')
	chuoi("createdAt", httpx.ChuoiISO(v.CreatedAt))
	b = append(b, `"updatedAt":`...)
	b = jsjson.AppendChuoi(b, httpx.ChuoiISO(v.UpdatedAt))
	return append(b, '}')
}

func chuoiHoacRong(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// soCuaNumeric = toNumber(Prisma.Decimal): NULL ⇒ 0; Number(văn bản) không
// hữu hạn (NaN) ⇒ 0; còn lại số float64 gần nhất của giá trị thập phân chính
// xác (Number của chuỗi Decimal.toString, cũng chính xác).
func soCuaNumeric(s *string) float64 {
	if s == nil {
		return 0
	}
	f, err := strconv.ParseFloat(*s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// thuocTinhSKU = flattenSkuAttributes: jsonb object `{"Size":["S","M"]}` ⇒
// `[{"key":"Size","value":"S"},…]` theo thứ tự Object.entries (key dạng chỉ số
// mảng tăng dần trước, rồi thứ tự chèn — jsbody giữ đúng thứ tự đó), chỉ giá
// trị là mảng, chỉ phần tử chuỗi. NULL, JSON null, mảng hay giá trị nguyên
// thuỷ ⇒ [].
func thuocTinhSKU(b []byte, raw []byte) []byte {
	b = append(b, '[')
	v, err := jsbody.Parse(raw)
	if raw == nil || err != nil || v.Kieu() != jsbody.KieuObject {
		return append(b, ']')
	}
	dau := true
	for k, ds := range v.CacCap() {
		if ds.Kieu() != jsbody.KieuMang {
			continue
		}
		for _, x := range ds.Mang() {
			if x.Kieu() != jsbody.KieuChuoi {
				continue
			}
			if !dau {
				b = append(b, ',')
			}
			dau = false
			b = append(b, `{"key":`...)
			b = jsjson.AppendChuoi(b, k)
			b = append(b, `,"value":`...)
			b = jsjson.AppendChuoi(b, x.ChuoiUTF8())
			b = append(b, '}')
		}
	}
	return append(b, ']')
}

// ── Ngữ nghĩa JS trên jsbody.Value ───────────────────────────────────────────

// truong = v[k]: object ⇒ thuộc tính riêng; kiểu khác ⇒ undefined (không tên
// trường nào ở đây có trên prototype của chúng). null/undefined cũng trả
// undefined: bên gọi tự kiểm khi JS sẽ ném.
func truong(v jsbody.Value, k string) jsbody.Value {
	x, _ := v.Lay(k)
	return x
}

// laObject = isObject của @elastic/transport: typeof 'object' và khác null
// (mảng cũng là object).
func laObject(v jsbody.Value) bool {
	k := v.Kieu()
	return k == jsbody.KieuObject || k == jsbody.KieuMang
}

// laCoGiaTri = `x != null`.
func laCoGiaTri(v jsbody.Value) bool {
	k := v.Kieu()
	return k != jsbody.KieuNull && k != jsbody.KieuUndefined
}

// truthy = Boolean(v) trên giá trị JSON.parse sinh.
func truthy(v jsbody.Value) bool {
	switch v.Kieu() {
	case jsbody.KieuBool:
		return v.Bool()
	case jsbody.KieuSo:
		f := v.So()
		return f != 0 && !math.IsNaN(f)
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8() != ""
	case jsbody.KieuMang, jsbody.KieuObject:
		return true
	}
	return false
}

// chuoiJS = String(v) (cũng là `${v}`): như chuoiJS của catalog/review.
func chuoiJS(v jsbody.Value) string {
	switch v.Kieu() {
	case jsbody.KieuNull:
		return "null"
	case jsbody.KieuBool:
		return strconv.FormatBool(v.Bool())
	case jsbody.KieuSo:
		f := v.So()
		switch {
		case math.IsNaN(f):
			return "NaN"
		case math.IsInf(f, 1):
			return "Infinity"
		case math.IsInf(f, -1):
			return "-Infinity"
		}
		return string(jsjson.AppendSo(nil, f))
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8()
	case jsbody.KieuMang: // Array.prototype.join(','): null/undefined ⇒ ''
		m := v.Mang()
		p := make([]string, len(m))
		for i, x := range m {
			if laCoGiaTri(x) {
				p[i] = chuoiJS(x)
			}
		}
		return strings.Join(p, ",")
	case jsbody.KieuObject:
		return "[object Object]"
	}
	return "undefined"
}
