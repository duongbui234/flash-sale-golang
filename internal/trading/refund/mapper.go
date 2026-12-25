// internal/trading/refund/mapper.go
package refund

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// dongYeuCau là các cột trading.refund_requests mà toRefundRequestDto đọc.
type dongYeuCau struct {
	ID               uuid.UUID
	OrderID          uuid.UUID
	UserID           uuid.UUID
	ReasonCode       string
	ReasonText       string
	EvidenceUrls     []string // tên theo sqlc để ép kiểu dòng
	Status           string
	AdminNote        *string
	PaymentID        *uuid.UUID
	RefundedAmount   decimal.NullDecimal
	ProviderRefundID *string
	CreatedAt        time.Time
	ProcessedAt      *time.Time
}

func gio(t *time.Time) *httpx.Time {
	if t == nil {
		return nil
	}
	x := httpx.NewTime(*t)
	return &x
}

func yeuCauTu(d dongYeuCau) YeuCau {
	y := YeuCau{ID: d.ID, OrderID: d.OrderID, UserID: d.UserID, ReasonCode: d.ReasonCode, ReasonText: d.ReasonText,
		EvidenceURLs: d.EvidenceUrls, Status: d.Status, AdminNote: d.AdminNote, PaymentID: d.PaymentID,
		ProviderRefundID: d.ProviderRefundID, CreatedAt: httpx.NewTime(d.CreatedAt), ProcessedAt: gio(d.ProcessedAt)}
	if y.EvidenceURLs == nil { // cột nullable; Prisma trả [] cho NULL
		y.EvidenceURLs = []string{}
	}
	if d.RefundedAmount.Valid {
		s := d.RefundedAmount.Decimal.String()
		y.RefundedAmount = &s
	}
	return y
}

// tenHang port getItemName: skuInfo.name khi là chuỗi không toàn dấu trắng
// (trả nguyên văn, không cắt), không thì "SKU " và 8 ký tự đầu của id.
func tenHang(skuInfo []byte, sku uuid.UUID) (string, error) {
	if skuInfo != nil {
		v, err := jsbody.Parse(skuInfo)
		if err != nil {
			return "", fmt.Errorf("refund: sku_info của SKU %s: %w", sku, err)
		}
		if ten, co := v.Lay("name"); co && ten.Kieu() == jsbody.KieuChuoi {
			if s := ten.ChuoiUTF8(); jsquery.TrimJS(s) != "" {
				return s, nil
			}
		}
	}
	return "SKU " + sku.String()[:8], nil
}
