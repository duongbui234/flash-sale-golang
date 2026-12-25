// internal/trading/order/dto.go
package order

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// ── Response ────────────────────────────────────────────────────────────────

// Don là object Prisma thô của Order rồi items (order.controller.ts trả thẳng,
// không mapper), đúng thứ tự key của model. Decimal in như Decimal.toString()
// (cắt số 0 thừa), khác giỏ hàng (toFixed). Items luôn non-nil ⇒ [].
type Don[D any] struct {
	ID              uuid.UUID       `json:"id"`
	OrderNumber     string          `json:"orderNumber"`
	GroupID         *uuid.UUID      `json:"groupId"`
	UserID          *uuid.UUID      `json:"userId"`
	ShopID          uuid.UUID       `json:"shopId"`
	ShopName        string          `json:"shopName"`
	SubTotal        string          `json:"subTotal"`
	ShippingFee     string          `json:"shippingFee"`
	Discount        string          `json:"discount"`
	TotalPrice      string          `json:"totalPrice"`
	CurrencyCode    string          `json:"currencyCode"`
	ShippingAddress json.RawMessage `json:"shippingAddress"`
	Status          string          `json:"status"`
	AppliedCoupon   *string         `json:"appliedCoupon"`
	IdempotencyKey  *string         `json:"idempotencyKey"`
	Version         int32           `json:"version"`
	CreatedAt       httpx.Time      `json:"createdAt"`
	UpdatedAt       httpx.Time      `json:"updatedAt"`
	DeliveredAt     *httpx.Time     `json:"deliveredAt"`
	Items           []D             `json:"items"`
}

// Dong là một OrderItem thô (GET /orders).
type Dong struct {
	ID         uuid.UUID       `json:"id"`
	OrderID    uuid.UUID       `json:"orderId"`
	SkuID      uuid.UUID       `json:"skuId"`
	SkuInfo    json.RawMessage `json:"skuInfo"`
	ProductImg *string         `json:"productImg"`
	Price      string          `json:"price"`
	Quantity   int32           `json:"quantity"`
}

// DongChiTiet thêm ba key của resolveSkuMeta (GET /orders/{id}); SKU không còn
// ⇒ cả ba null.
type DongChiTiet struct {
	Dong
	ProductID     *uuid.UUID      `json:"productId"`
	ProductName   *string         `json:"productName"`
	SkuAttributes json.RawMessage `json:"skuAttributes"`
}

// TrangDon là `{ items, hasMore, nextCursor }` của GET /orders.
type TrangDon struct {
	Items      []Don[Dong] `json:"items"`
	HasMore    bool        `json:"hasMore"`
	NextCursor *string     `json:"nextCursor"`
}

// LichSu là một OrderStatusHistory thô (GET /orders/{id}/timeline).
type LichSu struct {
	ID         uuid.UUID       `json:"id"`
	OrderID    uuid.UUID       `json:"orderId"`
	FromStatus string          `json:"fromStatus"`
	ToStatus   string          `json:"toStatus"`
	Reason     *string         `json:"reason"`
	ChangedBy  string          `json:"changedBy"`
	Metadata   json.RawMessage `json:"metadata"`
	CreatedAt  httpx.Time      `json:"createdAt"`
}

// thongKe là SellerStats, đúng thứ tự key mà Nest ghi vào Redis.
type thongKe struct {
	Paid       int64 `json:"paid"`
	Processing int64 `json:"processing"`
	Shipped7d  int64 `json:"shipped7d"`
}

// ── DTO ─────────────────────────────────────────────────────────────────────

const (
	scopeBuyer  = "buyer"
	scopeSeller = "seller"

	limitMacDinh = 20
)

var trangThaiDon = []string{"PENDING", "PAID", "PROCESSING", "SHIPPED", "DELIVERED", "COMPLETED", "CANCELLED", "REFUNDED"}

// schemaList là OrderListQueryDto. Thứ tự check = thứ tự BÁO LỖI; corpus
// testdata/dto.jsonl khoá từng byte.
var schemaList = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "cursor", Checks: []jsquery.Check{jsquery.IsString("cursor must be a string")}},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(100, "limit must not be greater than 100"),
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}},
	{Name: "status", BienDoi: strings.ToUpper, Checks: []jsquery.Check{
		jsquery.IsEnum("status phải là 1 trong PENDING|PAID|PROCESSING|...", trangThaiDon...),
	}},
	{Name: "statuses", TachCSV: true, BienDoi: strings.ToUpper, Checks: []jsquery.Check{
		jsquery.EachIsEnum("each value in statuses must be one of the following values: "+strings.Join(trangThaiDon, ", "), trangThaiDon...),
		jsquery.IsArray("statuses must be an array"),
	}},
	{Name: "groupId", Checks: []jsquery.Check{jsquery.IsUUIDAll("groupId must be a UUID")}},
	{Name: "scope", BienDoi: strings.ToLower, Checks: []jsquery.Check{
		jsquery.IsEnum("scope must be one of the following values: buyer, seller", scopeBuyer, scopeSeller),
	}},
}}

// schemaHuy là CancelOrderDto.
var schemaHuy = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "reason", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(500, "reason tối đa 500 ký tự"),
		jsquery.IsStringThan("reason phải là chuỗi"),
	}},
}}

// schemaGiao là ShipOrderDto.
var schemaGiao = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "trackingNumber", Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(100, "trackingNumber tối đa 100 ký tự"),
		jsquery.IsNotEmptyThan("trackingNumber không được rỗng"),
		jsquery.IsStringThan("trackingNumber phải là chuỗi"),
	}},
	{Name: "provider", Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(50, "provider must be shorter than or equal to 50 characters"),
		jsquery.IsNotEmptyThan("provider should not be empty"),
		jsquery.IsStringThan("provider must be a string"),
	}},
	{Name: "note", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(500, "note must be shorter than or equal to 500 characters"),
		jsquery.IsStringThan("note must be a string"),
	}},
}}

// lyDoHuy là `dto.reason ?? 'user-cancel'`: chuỗi rỗng là một lý do.
func lyDoHuy(t jsquery.Than) jsbody.Value {
	if v := t.Lay("reason"); v.Kieu() == jsbody.KieuChuoi {
		return v
	}
	return jsbody.Chuoi("user-cancel")
}

// metadataGiao là metadata của lần giao; note vắng thì không có khoá note.
func metadataGiao(t jsquery.Than) json.RawMessage {
	ten := []string{"trackingNumber", "provider"}
	if t.Lay("note").Kieu() != jsbody.KieuUndefined {
		ten = append(ten, "note")
	}
	vs := make([]jsbody.Value, len(ten))
	for i, k := range ten {
		vs[i] = t.Lay(k)
	}
	return jsbody.TaoObject(ten, vs).JSON()
}

// boLoc là query của GET /orders sau ValidationPipe; "" và nil ⇒ vắng.
type boLoc struct {
	Cursor   string // "" ⇒ trang 1 (`query.cursor ? … : null`)
	Limit    int
	Status   string
	Statuses []string
	GroupID  string
	Scope    string
}

func boLocTu(v jsquery.Values) boLoc {
	b := boLoc{Limit: limitMacDinh}
	if v.Has("cursor") {
		b.Cursor = v.String("cursor")
	}
	if v.Has("limit") {
		b.Limit = int(v.Number("limit"))
	}
	if v.Has("status") {
		b.Status = v.String("status")
	}
	if v.Has("statuses") {
		b.Statuses = v.Mang("statuses")
	}
	if v.Has("groupId") {
		b.GroupID = v.String("groupId")
	}
	if v.Has("scope") {
		b.Scope = v.String("scope")
	}
	return b
}
