// internal/trading/payment/dto.go
package payment

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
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

// PaymentMoi là CreatePaymentResponseDto.
type PaymentMoi struct {
	PaymentID    uuid.UUID  `json:"paymentId"`
	PaymentURL   string     `json:"paymentUrl"`
	Amount       string     `json:"amount"`
	CurrencyCode string     `json:"currencyCode"`
	Provider     string     `json:"provider"`
	ExpiredAt    httpx.Time `json:"expiredAt"`
}

// KetQuaHoan là RefundResponseDto.
type KetQuaHoan struct {
	Success             bool       `json:"success"`
	RefundTransactionID uuid.UUID  `json:"refundTransactionId"`
	ProviderRefundID    *string    `json:"providerRefundId"`
	Amount              string     `json:"amount"`
	RefundedAt          httpx.Time `json:"refundedAt"`
}

// KetQuaChot là thân PATCH /admin/payments/{id}/refund-transactions/{txnId}/resolve.
type KetQuaChot struct {
	RefundTransactionID uuid.UUID `json:"refundTransactionId"`
	Result              string    `json:"result"`
	Amount              string    `json:"amount"`
	PaymentStatus       string    `json:"paymentStatus"`
	RefundRequestID     *string   `json:"refundRequestId"`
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

// schemaTao là CreatePaymentDto.
var schemaTao = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "groupId", Checks: []jsquery.CheckThan{jsquery.IsUUIDAllThan("groupId must be a UUID")}},
	{Name: "provider", Checks: []jsquery.CheckThan{
		jsquery.IsEnumThan("provider must be one of the following values: VNPAY, MOCK, MOMO", "VNPAY", "MOCK", "MOMO"),
	}},
	{Name: "returnUrl", Checks: []jsquery.CheckThan{jsquery.IsUrlThan(jsquery.TuyChonURL{RequireTLD: false}, "returnUrl must be a URL address")}},
	{Name: "locale", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsEnumThan("locale must be one of the following values: vn, en", "vn", "en"),
	}},
}}

// schemaHoan là RefundPaymentDto, schemaChot là ResolveRefundDto.
var (
	schemaHoan = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
		{Name: "reason", Checks: []jsquery.CheckThan{
			jsquery.MaxLengthThan(500, "reason must be shorter than or equal to 500 characters"),
			jsquery.MinLengthThan(10, "Lý do tối thiểu 10 ký tự"),
			jsquery.IsStringThan("reason must be a string"),
		}},
	}}
	schemaChot = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
		{Name: "result", Checks: []jsquery.CheckThan{
			jsquery.IsEnumThan("result must be one of the following values: SUCCESS, FAILED", gdXong, gdHong),
		}},
		{Name: "note", Checks: []jsquery.CheckThan{
			jsquery.MaxLengthThan(500, "note must be shorter than or equal to 500 characters"),
			jsquery.MinLengthThan(1, "note must be longer than or equal to 1 characters"),
			jsquery.IsStringThan("note must be a string"),
		}},
	}}
)

// yeuCauTao là CreatePaymentDto. Locale phân biệt null với vắng: metadata ghi
// null như Nest.
type yeuCauTao struct {
	GroupID, Provider string
	ReturnURL, Locale jsbody.Value
}

func yeuCauTaoTu(t jsquery.Than) yeuCauTao {
	return yeuCauTao{GroupID: t.Lay("groupId").ChuoiUTF8(), Provider: t.Lay("provider").ChuoiUTF8(), ReturnURL: t.Lay("returnUrl"), Locale: t.Lay("locale")}
}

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
