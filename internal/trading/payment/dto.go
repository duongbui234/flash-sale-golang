// internal/trading/payment/dto.go
package payment

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// ── Response ────────────────────────────────────────────────────────────────

// Cong là PaymentProviderInfoDto.
type Cong struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	LogoURL     string `json:"logoUrl"`
	Enabled     bool   `json:"enabled"`
}

// ThanhToan là thân GET /payments/{id} (payment.controller.ts).
type ThanhToan struct {
	ID             uuid.UUID   `json:"id"`
	GroupID        uuid.UUID   `json:"groupId"`
	Status         string      `json:"status"`
	Provider       string      `json:"provider"`
	Amount         string      `json:"amount"`
	RefundedAmount string      `json:"refundedAmount"`
	CurrencyCode   string      `json:"currencyCode"`
	PaidAt         *httpx.Time `json:"paidAt"`
	FailedAt       *httpx.Time `json:"failedAt"`
	RefundedAt     *httpx.Time `json:"refundedAt"`
	ExpiredAt      httpx.Time  `json:"expiredAt"`
	FailureCode    *string     `json:"failureCode"`
	CreatedAt      httpx.Time  `json:"createdAt"`
}

// ThanhToanAdmin là object Prisma thô của Payment (GET /admin/payments trả
// thẳng findMany), đúng thứ tự key của model.
type ThanhToanAdmin struct {
	ID             uuid.UUID       `json:"id"`
	GroupID        uuid.UUID       `json:"groupId"`
	UserID         *uuid.UUID      `json:"userId"`
	Amount         string          `json:"amount"`
	RefundedAmount string          `json:"refundedAmount"`
	CurrencyCode   string          `json:"currencyCode"`
	Provider       string          `json:"provider"`
	ProviderTxnID  *string         `json:"providerTxnId"`
	Status         string          `json:"status"`
	PaidAt         *httpx.Time     `json:"paidAt"`
	ExpiredAt      httpx.Time      `json:"expiredAt"`
	FailedAt       *httpx.Time     `json:"failedAt"`
	RefundedAt     *httpx.Time     `json:"refundedAt"`
	Metadata       json.RawMessage `json:"metadata"`
	FailureCode    *string         `json:"failureCode"`
	Version        int32           `json:"version"`
	CreatedAt      httpx.Time      `json:"createdAt"`
	UpdatedAt      httpx.Time      `json:"updatedAt"`
}

// GiaoDich là object Prisma thô của PaymentTransaction.
type GiaoDich struct {
	ID           uuid.UUID       `json:"id"`
	PaymentID    uuid.UUID       `json:"paymentId"`
	Type         string          `json:"type"`
	Status       string          `json:"status"`
	Amount       string          `json:"amount"`
	ProviderRef  *string         `json:"providerRef"`
	ProviderCode *string         `json:"providerCode"`
	ErrorMessage *string         `json:"errorMessage"`
	RawRequest   json.RawMessage `json:"rawRequest"`
	RawResponse  json.RawMessage `json:"rawResponse"`
	CreatedAt    httpx.Time      `json:"createdAt"`
}

// ── DTO ─────────────────────────────────────────────────────────────────────

const limitMacDinh = 20 // `filter.limit ?? 20`

// schemaAdmin là AdminPaymentFilterDto. Thứ tự check = thứ tự BÁO LỖI; corpus
// testdata/dto.jsonl khoá từng byte. provider thiếu MOMO như Nest. minAmount,
// maxAmount, cursor chỉ có @IsOptional: mọi giá trị qua, sai thì ném lúc chạy
// (500).
var schemaAdmin = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "status", Checks: []jsquery.Check{
		jsquery.IsEnum("status must be one of the following values: PENDING, COMPLETED, FAILED, EXPIRED, REFUNDED",
			"PENDING", "COMPLETED", "FAILED", "EXPIRED", "REFUNDED"),
	}},
	{Name: "provider", Checks: []jsquery.Check{
		jsquery.IsEnum("provider must be one of the following values: VNPAY, MOCK", "VNPAY", "MOCK"),
	}},
	{Name: "userId", Checks: []jsquery.Check{jsquery.IsUUIDAll("userId must be a UUID")}},
	{Name: "groupId", Checks: []jsquery.Check{jsquery.IsUUIDAll("groupId must be a UUID")}},
	{Name: "fromDate", Checks: []jsquery.Check{jsquery.IsDateString("fromDate must be a valid ISO 8601 date string")}},
	{Name: "toDate", Checks: []jsquery.Check{jsquery.IsDateString("toDate must be a valid ISO 8601 date string")}},
	{Name: "minAmount", KhongKiem: true},
	{Name: "maxAmount", KhongKiem: true},
	{Name: "cursor", KhongKiem: true},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(100, "limit must not be greater than 100"),
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}},
}}

// boLoc là query của GET /admin/payments sau ValidationPipe; "" và nil ⇒ vắng.
// Ba field mảng: nhiều phần tử ⇒ key lặp (giá trị JS là mảng).
type boLoc struct {
	Status, Provider, UserID, GroupID, FromDate, ToDate string
	MinAmount, MaxAmount, Cursor                        []string
	Limit                                               int
}

func boLocTu(v jsquery.Values) boLoc {
	b := boLoc{Limit: limitMacDinh}
	for ten, dich := range map[string]*string{"status": &b.Status, "provider": &b.Provider, "userId": &b.UserID,
		"groupId": &b.GroupID, "fromDate": &b.FromDate, "toDate": &b.ToDate} {
		if v.Has(ten) {
			*dich = v.String(ten)
		}
	}
	for ten, dich := range map[string]*[]string{"minAmount": &b.MinAmount, "maxAmount": &b.MaxAmount, "cursor": &b.Cursor} {
		if v.Has(ten) {
			*dich = v.Mang(ten)
		}
	}
	if v.Has("limit") {
		b.Limit = int(v.Number("limit"))
	}
	return b
}
