// internal/search/bam_timkiem.go
//
// Hai giá trị băm của GET /api/v1/search, port từng byte chuỗi mà Nest băm
// (spec SP1 §13.B "search_log", "Cache v2"; S46, S51; KS1d Sr §6, §7, C4, C5,
// Hd §2.3):
//   - filtersHash: cột filters_hash của search_log (search-log.service.ts:33-35);
//   - khoaCacheTimKiem: <h> của key cache (hashKey, search-cache.service.ts:52-58,
//     gọi ở search.service.ts:72 trên CẢ instance DTO).
//
// Cả hai là 32 hex đầu của sha256 một chuỗi dựng bằng JSON.stringify. Giá trị
// JSON đi qua giaTriJS: json.Marshal rồi jsjson.Normalize, tức đúng byte của
// JSON.stringify — số in như Number::toString (1e+21, -0 ⇒ 0), chuỗi chỉ
// escape ", \ và ký tự điều khiển (không escape <, >, &, U+2028, U+2029).
// Test so với corpus do code THẬT của Nest sinh (scripts/probe/p-search-khoa.mjs).
package search

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// filtersHash là sha256(JSON.stringify({category, minPrice, maxPrice, rating,
// sort}))[:32] như search.service.ts:125-131 dựng filters: đúng thứ tự key đó,
// key vắng (undefined) bị bỏ, category rỗng vẫn có mặt (`"category":""`).
// shopId, isFlashSale, cursor, limit không vào hash. Không filter nào:
// `{"sort":"relevance"}` ⇒ 10825ba9b057c6bd95bbc5cec97e6aa1.
func filtersHash(d timKiemDTO) string {
	var b strings.Builder
	b.WriteByte('{')
	them := func(ten string, v any) {
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		b.WriteString(`"` + ten + `":`)
		b.Write(giaTriJS(v))
	}
	if d.Category != nil {
		them("category", *d.Category)
	}
	if d.MinPrice != nil {
		them("minPrice", *d.MinPrice)
	}
	if d.MaxPrice != nil {
		them("maxPrice", *d.MaxPrice)
	}
	if d.Rating != nil {
		them("rating", *d.Rating)
	}
	them("sort", d.Sort)
	b.WriteByte('}')
	return bam32(b.String())
}

// khoaCacheTimKiem là <h> của key cache /search: sha256 của
// chuoiKhoaCacheTimKiem, 32 hex đầu. Key đầy đủ là
// redis.Keys.SearchV2Result(h) (S51). Vector: q=bronze&limit=3 ⇒
// 9bea9796bbaf0939920ab201a8bb6402.
func khoaCacheTimKiem(d timKiemDTO) string { return bam32(chuoiKhoaCacheTimKiem(d)) }

// chuoiKhoaCacheTimKiem là chuỗi mà hashKey băm: `k=JSON.stringify(v ?? "")`
// cho ĐỦ 10 own property của instance DTO (field class khai kiểu ES2022 nên
// field vắng vẫn là property undefined), xếp theo Array.prototype.sort (so
// đơn vị UTF-16; với 10 tên ASCII này là thứ tự byte), nối bằng `&`. Vắng và
// chuỗi rỗng cùng ra `""`: `category=` và không có category dùng chung key;
// isFlashSale=false và =0 cũng vậy (cả hai là false — @ToBoolean() từ Nest
// 475ac71; trước đó cả hai là true, NB-001).
func chuoiKhoaCacheTimKiem(d timKiemDTO) string {
	truong := [...]struct {
		ten    string
		giaTri any
	}{
		{"category", hoacRong(d.Category)},
		{"cursor", hoacRong(d.Cursor)},
		{"isFlashSale", hoacRong(d.IsFlashSale)},
		{"limit", d.Limit},
		{"maxPrice", hoacRong(d.MaxPrice)},
		{"minPrice", hoacRong(d.MinPrice)},
		{"q", d.Q},
		{"rating", hoacRong(d.Rating)},
		{"shopId", hoacRong(d.ShopID)},
		{"sort", d.Sort},
	}
	var b strings.Builder
	for i, t := range truong {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(t.ten + "=")
		b.Write(giaTriJS(t.giaTri))
	}
	return b.String()
}

// hoacRong là `v ?? ""` cho field vắng được (con trỏ nil ⇒ chuỗi rỗng).
func hoacRong[T any](p *T) any {
	if p == nil {
		return ""
	}
	return *p
}

// giaTriJS trả JSON.stringify(v) của V8 cho một giá trị vô hướng (string,
// float64, bool). Số không hữu hạn in `null` như JSON.stringify (DTO đã qua
// IsInt nên không tới được nhánh này). Chuỗi có byte không phải UTF-8 thì
// json.Marshal thay bằng U+FFFD.
func giaTriJS(v any) []byte {
	if f, ok := v.(float64); ok && (math.IsInf(f, 0) || math.IsNaN(f)) {
		return []byte("null")
	}
	raw, err := json.Marshal(v)
	if err == nil {
		raw, err = jsjson.Normalize(raw)
	}
	if err != nil {
		// json.Marshal của string, bool, số hữu hạn không lỗi; Normalize nhận
		// mọi output của json.Marshal.
		panic(fmt.Sprintf("search: giaTriJS(%#v): %v", v, err))
	}
	return raw
}

// bam32 là createHash('sha256').update(s).digest('hex').slice(0, 32).
func bam32(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:16])
}
