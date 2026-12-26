// internal/catalog/product/dto_timsku.go
//
// SP5 lát 1: GET /products/skus/search, ô chọn SKU của trang quản trị flash sale.
// Port searchSkus của Nest b3212fc (product.controller.ts, product.service.ts,
// product.repository.ts).
package product

import (
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// SkuTim là một phần tử của kết quả, đúng thứ tự select của Nest.
type SkuTim struct {
	ID            uuid.UUID       `json:"id"`
	Sku           string          `json:"sku"`
	Price         string          `json:"price"`
	OriginalPrice string          `json:"originalPrice"`
	Attributes    json.RawMessage `json:"attributes"`
	Product       SanPhamCuaSku   `json:"product"`
}

type SanPhamCuaSku struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

const (
	gioiHanSkuMacDinh = 20
	gioiHanSkuToiDa   = 50
)

// errLimitNaN: parseInt(limit) ra NaN, Nest đưa thẳng vào `take` của Prisma và nhận
// 500 (NB-162).
var errLimitNaN = errors.New("product tìm sku: limit không phải số")

// thamSoTimSku đọc q và limit như controller và service của Nest. Hai tham số là
// @Query() kiểu String: ValidationPipe đổi khoá lặp thành String(mảng), tức nối
// bằng dấu phẩy; khoá lạ bị bỏ qua. tu nil ⇒ không lọc.
func thamSoTimSku(q jsquery.Query) (tu *string, gioiHan int32, err error) {
	chuoi := func(ten string) string {
		e, _ := q.Get(ten)
		return strings.Join(e.Vals, ",")
	}
	gioiHan = gioiHanSkuMacDinh
	if l := chuoi("limit"); l != "" {
		n := jsquery.ParseInt10(l)
		if math.IsNaN(n) {
			return nil, 0, errLimitNaN
		}
		gioiHan = int32(min(max(n, 1), gioiHanSkuToiDa))
	}
	if s := jsquery.TrimJS(chuoi("q")); s != "" {
		tu = &s
	}
	return tu, gioiHan, nil
}
