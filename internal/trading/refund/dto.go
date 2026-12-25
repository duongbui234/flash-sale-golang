// internal/trading/refund/dto.go
package refund

import (
	"strings"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// ── Response ────────────────────────────────────────────────────────────────

// YeuCau là RefundRequestDto (refund.mapper.ts: toRefundRequestDto).
type YeuCau struct {
	ID               uuid.UUID   `json:"id"`
	OrderID          uuid.UUID   `json:"orderId"`
	UserID           uuid.UUID   `json:"userId"`
	ReasonCode       string      `json:"reasonCode"`
	ReasonText       string      `json:"reasonText"`
	EvidenceURLs     []string    `json:"evidenceUrls"` // luôn non-nil
	Status           string      `json:"status"`
	AdminNote        *string     `json:"adminNote"`
	PaymentID        *uuid.UUID  `json:"paymentId"`
	RefundedAmount   *string     `json:"refundedAmount"`
	ProviderRefundID *string     `json:"providerRefundId"`
	CreatedAt        httpx.Time  `json:"createdAt"`
	ProcessedAt      *httpx.Time `json:"processedAt"`
}

// YeuCauAdmin là kết quả toAdminRefundRequestDto.
type YeuCauAdmin struct {
	YeuCau
	Order DonHoan  `json:"order"`
	User  NguoiMua `json:"user"`
}

type DonHoan struct {
	ID          uuid.UUID    `json:"id"`
	OrderNumber string       `json:"orderNumber"`
	Status      string       `json:"status"`
	DeliveredAt *httpx.Time  `json:"deliveredAt"`
	TotalPrice  string       `json:"totalPrice"`
	Items       []DongHoan   `json:"items"` // luôn non-nil
	Payment     *PaymentHoan `json:"payment"`
}

type DongHoan struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Quantity     int32     `json:"quantity"`
	UnitPrice    string    `json:"unitPrice"`
	ThumbnailURL *string   `json:"thumbnailUrl"`
}

type PaymentHoan struct {
	ID       uuid.UUID `json:"id"`
	Provider string    `json:"provider"`
	Amount   string    `json:"amount"`
	Status   string    `json:"status"`
}

type NguoiMua struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
	Name  *string   `json:"name"`
}

// Trang là `{ items, nextCursor }`; con trỏ là id dòng cuối trang.
type Trang[T any] struct {
	Items      []T        `json:"items"` // luôn non-nil
	NextCursor *uuid.UUID `json:"nextCursor"`
}

// ── DTO ─────────────────────────────────────────────────────────────────────

const limitMacDinh = 20

// schemaList là RefundRequestFilterDto. Thứ tự check = thứ tự BÁO LỖI; corpus
// testdata/dto.jsonl khoá từng byte.
var schemaList = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "status", BienDoi: strings.ToUpper, Checks: []jsquery.Check{
		jsquery.IsEnum("status must be one of the following values: PENDING, APPROVED, REJECTED, CANCELLED",
			"PENDING", "APPROVED", "REJECTED", "CANCELLED"),
	}},
	{Name: "cursor", Checks: []jsquery.Check{jsquery.IsString("cursor must be a string")}},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(50, "limit must not be greater than 50"),
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}},
}}

// boLoc là query của hai danh sách sau ValidationPipe; "" ⇒ vắng.
type boLoc struct {
	Status string
	Cursor string
	Limit  int
}

func boLocTu(v jsquery.Values) boLoc {
	b := boLoc{Limit: limitMacDinh}
	if v.Has("status") {
		b.Status = v.String("status")
	}
	if v.Has("cursor") {
		b.Cursor = v.String("cursor")
	}
	if v.Has("limit") {
		b.Limit = int(v.Number("limit"))
	}
	return b
}

const maxURL = 5

// schemaTao là CreateRefundRequestDto, schemaDuyet là ApproveRefundRequestDto,
// schemaTuChoi là RejectRefundRequestDto.
var (
	schemaTao = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
		{Name: "reasonCode", Checks: []jsquery.CheckThan{
			jsquery.IsEnumThan("reasonCode must be one of the following values: WRONG_ITEM, DAMAGED, NOT_AS_DESCRIBED, QUALITY_ISSUE, OTHER",
				"WRONG_ITEM", "DAMAGED", "NOT_AS_DESCRIBED", "QUALITY_ISSUE", "OTHER"),
		}},
		{Name: "reasonText", Checks: []jsquery.CheckThan{jsquery.LengthThan("reasonText", 10, 500), jsquery.IsStringThan("reasonText must be a string")}},
		{Name: "evidenceUrls", Optional: true, Checks: []jsquery.CheckThan{
			jsquery.EachIsUrlThan(jsquery.TuyChonURL{RequireTLD: true}, "each value in evidenceUrls must be a URL address"),
			jsquery.ArrayMaxSizeThan(maxURL, "evidenceUrls must contain no more than 5 elements"),
			jsquery.IsArrayThan("evidenceUrls must be an array"),
		}},
	}}
	schemaDuyet = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
		{Name: "adminNote", Optional: true, Checks: []jsquery.CheckThan{
			jsquery.MaxLengthThan(500, "adminNote must be shorter than or equal to 500 characters"),
			jsquery.IsStringThan("adminNote must be a string"),
		}},
	}}
	schemaTuChoi = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
		{Name: "adminNote", Checks: []jsquery.CheckThan{jsquery.LengthThan("adminNote", 10, 500), jsquery.IsStringThan("adminNote must be a string")}},
	}}
)

// yeuCauMoi là CreateRefundRequestDto; EvidenceURLs luôn non-nil.
type yeuCauMoi struct {
	ReasonCode, ReasonText string
	EvidenceURLs           []string
}

func yeuCauMoiTu(t jsquery.Than) yeuCauMoi {
	y := yeuCauMoi{ReasonCode: t.Lay("reasonCode").ChuoiUTF8(), ReasonText: t.Lay("reasonText").ChuoiUTF8(), EvidenceURLs: []string{}}
	for _, v := range t.Lay("evidenceUrls").Mang() {
		y.EvidenceURLs = append(y.EvidenceURLs, v.ChuoiUTF8())
	}
	return y
}
