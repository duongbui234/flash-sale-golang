// internal/trading/payment/mapper.go
package payment

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

const envProduction = "production"

// congTheoEnv port listProviders trên gatewayTokens (payment.module.ts:48):
// Mock chỉ ngoài production.
func congTheoEnv(env string) []Cong {
	ds := []Cong{
		{Name: "VNPAY", DisplayName: "VNPay", LogoURL: "/logos/vnpay.svg", Enabled: true},
		{Name: "MOMO", DisplayName: "MoMo", LogoURL: "/logos/momo.svg", Enabled: true},
	}
	if env != envProduction {
		ds = append(ds, Cong{Name: "MOCK", DisplayName: "Mock (Dev)", LogoURL: "/logos/mock.svg", Enabled: true})
	}
	return ds
}

// dongPayment là một dòng trading.payments, đủ cột và đúng thứ tự model.
type dongPayment struct {
	ID             uuid.UUID
	GroupID        uuid.UUID
	UserID         *uuid.UUID
	Amount         decimal.Decimal
	RefundedAmount decimal.Decimal
	CurrencyCode   string
	Provider       string
	ProviderTxnID  *string
	Status         string
	PaidAt         *time.Time
	ExpiredAt      time.Time
	FailedAt       *time.Time
	RefundedAt     *time.Time
	Metadata       []byte
	FailureCode    *string
	Version        int32
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// dongGiaoDich là một dòng trading.payment_transactions.
type dongGiaoDich struct {
	ID           uuid.UUID
	PaymentID    uuid.UUID
	Type         string
	Status       string
	Amount       decimal.Decimal
	ProviderRef  *string
	ProviderCode *string
	ErrorMessage *string
	RawRequest   []byte
	RawResponse  []byte
	CreatedAt    time.Time
}

func gio(t *time.Time) *httpx.Time {
	if t == nil {
		return nil
	}
	x := httpx.NewTime(*t)
	return &x
}

// cotJSON: cột jsonb như JSON.stringify của giá trị Prisma trả; NULL ⇒ null.
func cotJSON(raw []byte) (json.RawMessage, error) {
	if raw == nil {
		return json.RawMessage("null"), nil
	}
	return jsjson.Normalize(raw)
}

func thanhToanTu(d dongPayment) ThanhToan {
	return ThanhToan{ID: d.ID, GroupID: d.GroupID, Status: d.Status, Provider: d.Provider, Amount: d.Amount.String(),
		RefundedAmount: d.RefundedAmount.String(), CurrencyCode: d.CurrencyCode, PaidAt: gio(d.PaidAt), FailedAt: gio(d.FailedAt),
		RefundedAt: gio(d.RefundedAt), ExpiredAt: httpx.NewTime(d.ExpiredAt), FailureCode: d.FailureCode, CreatedAt: httpx.NewTime(d.CreatedAt)}
}

func thanhToanAdminTu(d dongPayment) (ThanhToanAdmin, error) {
	meta, err := cotJSON(d.Metadata)
	if err != nil {
		return ThanhToanAdmin{}, fmt.Errorf("payment: metadata của %s: %w", d.ID, err)
	}
	return ThanhToanAdmin{ID: d.ID, GroupID: d.GroupID, UserID: d.UserID, Amount: d.Amount.String(),
		RefundedAmount: d.RefundedAmount.String(), CurrencyCode: d.CurrencyCode, Provider: d.Provider, ProviderTxnID: d.ProviderTxnID,
		Status: d.Status, PaidAt: gio(d.PaidAt), ExpiredAt: httpx.NewTime(d.ExpiredAt), FailedAt: gio(d.FailedAt),
		RefundedAt: gio(d.RefundedAt), Metadata: meta, FailureCode: d.FailureCode, Version: d.Version,
		CreatedAt: httpx.NewTime(d.CreatedAt), UpdatedAt: httpx.NewTime(d.UpdatedAt)}, nil
}

func giaoDichTu(d dongGiaoDich) (GiaoDich, error) {
	gui, err := cotJSON(d.RawRequest)
	if err != nil {
		return GiaoDich{}, fmt.Errorf("payment: raw_request của %s: %w", d.ID, err)
	}
	nhan, err := cotJSON(d.RawResponse)
	if err != nil {
		return GiaoDich{}, fmt.Errorf("payment: raw_response của %s: %w", d.ID, err)
	}
	return GiaoDich{ID: d.ID, PaymentID: d.PaymentID, Type: d.Type, Status: d.Status, Amount: d.Amount.String(),
		ProviderRef: d.ProviderRef, ProviderCode: d.ProviderCode, ErrorMessage: d.ErrorMessage, RawRequest: gui, RawResponse: nhan,
		CreatedAt: httpx.NewTime(d.CreatedAt)}, nil
}
