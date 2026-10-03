// internal/search/dto_fts.go
package search

import (
	"encoding/json"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// duLieuFTSJSON là `data` degraded của GET /api/v1/search khi chạy FTS
// (search-fallback.service.ts:114-123, emptyResult :148-159; spec SP1 §13.B
// "FTS", "Shape"), đúng thứ tự key: items, totalEstimate (= số item),
// nextCursor, facets, didYouMean (luôn null), degraded (true),
// degradedReason, backend.
type duLieuFTSJSON struct {
	Items          []itemFTSJSON `json:"items"`
	TotalEstimate  int           `json:"totalEstimate"`
	NextCursor     *string       `json:"nextCursor"`
	Facets         *struct{}     `json:"facets"`
	DidYouMean     *string       `json:"didYouMean"`
	Degraded       bool          `json:"degraded"`
	DegradedReason string        `json:"degradedReason"`
	Backend        string        `json:"backend"`
}

// itemFTSJSON là một item FTS (:98-112): 11 key theo thứ tự productId,
// shopId, name, slug, thumbnailUrl, minPrice, maxPrice, avgRating,
// reviewCount, soldCount, isFlashSale; KHÔNG BAO GIỜ có nameHighlight. Không
// omitempty: số 0 và chuỗi rỗng vẫn có key.
type itemFTSJSON struct {
	ProductID    uuid.UUID `json:"productId"`
	ShopID       uuid.UUID `json:"shopId"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	ThumbnailURL string    `json:"thumbnailUrl"`
	MinPrice     float64   `json:"minPrice"`
	MaxPrice     float64   `json:"maxPrice"`
	AvgRating    float64   `json:"avgRating"`
	ReviewCount  int32     `json:"reviewCount"`
	SoldCount    int32     `json:"soldCount"`
	IsFlashSale  bool      `json:"isFlashSale"`
}

// duLieuFTS dựng `data` degraded từ các dòng FTS, đúng byte JSON.stringify
// của Nest (jsjson.Normalize: số theo Number::toString, không escape <, >, &,
// U+2028, U+2029), và trả số item (cho log search.executed và result_count
// của search_log). Không dòng nào ⇒ đúng emptyResult của Nest.
//   - slug = slug ?? id (chuỗi rỗng giữ nguyên); thumbnailUrl = thumbnail_url
//     ?? chuỗi rỗng.
//   - Numeric như toNumber (:142-146): Number(Decimal.toString()) — số gần
//     nhất của giá trị thập phân (120000.5000 ⇒ 120000.5, 4.50 ⇒ 4.5); NULL,
//     NaN hay vô hạn ⇒ 0.
func duLieuFTS(items []itemFTS) (json.RawMessage, int, error) {
	ds := make([]itemFTSJSON, 0, len(items))
	for _, it := range items {
		slug := it.ID.String()
		if it.Slug != nil {
			slug = *it.Slug
		}
		anh := ""
		if it.ThumbnailURL != nil {
			anh = *it.ThumbnailURL
		}
		ds = append(ds, itemFTSJSON{
			ProductID: it.ID, ShopID: it.ShopID, Name: it.Name, Slug: slug, ThumbnailURL: anh,
			MinPrice: soFTS(it.MinPrice), MaxPrice: soFTS(it.MaxPrice), AvgRating: soFTS(it.AvgRating),
			ReviewCount: it.ReviewCount, SoldCount: it.SoldCount, IsFlashSale: it.IsFlashSale,
		})
	}
	raw, err := json.Marshal(duLieuFTSJSON{
		Items: ds, TotalEstimate: len(ds), Degraded: true,
		DegradedReason: "search_engine_unavailable", Backend: "postgres-fts",
	})
	if err != nil {
		return nil, 0, err
	}
	data, err := jsjson.Normalize(raw)
	if err != nil {
		return nil, 0, err
	}
	return data, len(ds), nil
}

// soFTS là toNumber của Nest trên một cột numeric: Float64Value của pgtype
// đọc đúng giá trị thập phân (ParseFloat của chữ số nguyên + số mũ), cùng
// double với Number(Decimal.toString()).
func soFTS(n pgtype.Numeric) float64 {
	if !n.Valid {
		return 0
	}
	f, err := n.Float64Value()
	if err != nil || !f.Valid || math.IsNaN(f.Float64) || math.IsInf(f.Float64, 0) {
		return 0
	}
	return f.Float64
}
