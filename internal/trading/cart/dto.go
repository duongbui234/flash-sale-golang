// Package cart port module giỏ hàng của Nest (backend/src/modules/cart, oracle
// 3ed244e): 7 route /cart*.
package cart

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// ── Thân request ────────────────────────────────────────────────────────────

// Check đứng theo thứ tự class-validator báo lỗi (decorator dưới đứng trước),
// khoá bằng testdata/dto.jsonl.
func truongSoLuong() jsquery.FieldThan {
	return jsquery.FieldThan{Name: "quantity", Checks: []jsquery.CheckThan{
		jsquery.MaxThan(99, "quantity tối đa là 99"),
		jsquery.MinThan(1, "quantity tối thiểu là 1"),
		jsquery.IsIntThan("quantity phải là số nguyên"),
	}}
}

func truongPhienBan(msgSoNguyen string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: "expectedVersion", Checks: []jsquery.CheckThan{
		jsquery.MinThan(0, "expectedVersion must not be less than 0"),
		jsquery.IsIntThan(msgSoNguyen),
	}}
}

// schemaThem là AddCartItemDto.
var schemaThem = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "skuId", Checks: []jsquery.CheckThan{jsquery.IsUUIDAllThan("skuId phải là UUID hợp lệ")}},
	truongSoLuong(),
}}

// schemaSua là UpdateCartItemDto.
var schemaSua = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	truongSoLuong(),
	truongPhienBan("expectedVersion phải là số nguyên"),
}}

// schemaChon là ToggleSelectDto (@IsInt không kèm thông điệp).
var schemaChon = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "isSelected", Checks: []jsquery.CheckThan{jsquery.IsBooleanThan("isSelected phải là boolean")}},
	truongPhienBan("expectedVersion must be an integer number"),
}}

// ── Response ────────────────────────────────────────────────────────────────

// Gio là CartSummary (cart.mapper.ts), đúng thứ tự key.
type Gio struct {
	CartID            uuid.UUID  `json:"cartId"`
	Status            string     `json:"status"`
	Shops             []NhomShop `json:"shops"` // luôn non-nil
	TotalItemCount    int        `json:"totalItemCount"`
	SelectedItemCount int        `json:"selectedItemCount"`
	SelectedSubtotal  string     `json:"selectedSubtotal"`
	UpdatedAt         httpx.Time `json:"updatedAt"`
}

// NhomShop là CartShopGroup.
type NhomShop struct {
	ShopID            uuid.UUID `json:"shopId"`
	ShopName          *string   `json:"shopName"`
	Items             []DongGio `json:"items"`
	Subtotal          string    `json:"subtotal"`
	SelectedSubtotal  string    `json:"selectedSubtotal"`
	SelectedItemCount int       `json:"selectedItemCount"`
}

// DongGio là CartItemView.
type DongGio struct {
	ID         uuid.UUID       `json:"id"`
	SkuID      uuid.UUID       `json:"skuId"`
	Quantity   int32           `json:"quantity"`
	Price      string          `json:"price"`
	LineTotal  string          `json:"lineTotal"`
	IsSelected bool            `json:"isSelected"`
	Version    int32           `json:"version"`
	ProductImg *string         `json:"productImg"`
	SkuInfo    json.RawMessage `json:"skuInfo"` // NULL ⇒ null; qua jsjson.Normalize
}

// KetQuaKiem là kết quả của CartValidationService.validate.
type KetQuaKiem struct {
	OK           bool    `json:"ok"`
	Blocking     []VanDe `json:"blocking"` // luôn non-nil
	Warnings     []VanDe `json:"warnings"` // luôn non-nil
	LatestPrices BangGia `json:"latestPrices"`
}

// VanDe là CartValidationIssue.
type VanDe struct {
	ItemID   string          `json:"itemId"` // "" ở ca không chọn dòng nào
	SkuID    string          `json:"skuId"`
	Kind     string          `json:"kind"`
	Severity string          `json:"severity"`
	Message  string          `json:"message"`
	Details  json.RawMessage `json:"details,omitempty"`
}

// BangGia là latestPrices: giữ thứ tự chèn như object JS (json.Marshal của map
// Go sắp theo key).
type BangGia []GiaMoi

// GiaMoi là một mục của BangGia.
type GiaMoi struct{ ItemID, Gia string }

// MarshalJSON ghi {itemId: giá} theo thứ tự của slice; rỗng ⇒ {}.
func (b BangGia) MarshalJSON() ([]byte, error) {
	out := []byte{'{'}
	for i, g := range b {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(jsjson.AppendChuoi(out, g.ItemID), ':')
		out = jsjson.AppendChuoi(out, g.Gia)
	}
	return append(out, '}'), nil
}
