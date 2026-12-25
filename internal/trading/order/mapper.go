// internal/trading/order/mapper.go
package order

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// dongDon là một dòng trading.orders, đủ cột và đúng thứ tự model Prisma.
type dongDon struct {
	ID              uuid.UUID
	OrderNumber     string
	GroupID         *uuid.UUID
	UserID          *uuid.UUID
	ShopID          uuid.UUID
	ShopName        string
	SubTotal        decimal.Decimal
	ShippingFee     decimal.Decimal
	Discount        decimal.Decimal
	TotalPrice      decimal.Decimal
	CurrencyCode    string
	ShippingAddress []byte
	Status          string
	AppliedCoupon   *string
	IdempotencyKey  *string
	Version         int32
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeliveredAt     *time.Time
}

// dongHang là một dòng trading.order_items.
type dongHang struct {
	ID         uuid.UUID
	OrderID    uuid.UUID
	SkuID      uuid.UUID
	SkuInfo    []byte
	ProductImg *string
	Price      decimal.Decimal
	Quantity   int32
}

// dongLichSu là một dòng trading.order_status_histories.
type dongLichSu struct {
	ID         uuid.UUID
	OrderID    uuid.UUID
	FromStatus string
	ToStatus   string
	Reason     *string
	ChangedBy  string
	Metadata   []byte
	CreatedAt  time.Time
}

// cotJSON: cột jsonb như JSON.stringify của giá trị Prisma trả; NULL ⇒ null.
func cotJSON(raw []byte) (json.RawMessage, error) {
	if raw == nil {
		return json.RawMessage("null"), nil
	}
	return jsjson.Normalize(raw)
}

func gio(t *time.Time) *httpx.Time {
	if t == nil {
		return nil
	}
	x := httpx.NewTime(*t)
	return &x
}

// dungDon dựng response của một đơn; items phải non-nil.
func dungDon[D any](d dongDon, items []D) (Don[D], error) {
	diaChi, err := cotJSON(d.ShippingAddress)
	if err != nil {
		return Don[D]{}, fmt.Errorf("order: shipping_address của %s: %w", d.ID, err)
	}
	return Don[D]{
		ID: d.ID, OrderNumber: d.OrderNumber, GroupID: d.GroupID, UserID: d.UserID, ShopID: d.ShopID, ShopName: d.ShopName,
		SubTotal: d.SubTotal.String(), ShippingFee: d.ShippingFee.String(), Discount: d.Discount.String(),
		TotalPrice: d.TotalPrice.String(), CurrencyCode: d.CurrencyCode, ShippingAddress: diaChi, Status: d.Status,
		AppliedCoupon: d.AppliedCoupon, IdempotencyKey: d.IdempotencyKey, Version: d.Version,
		CreatedAt: httpx.NewTime(d.CreatedAt), UpdatedAt: httpx.NewTime(d.UpdatedAt), DeliveredAt: gio(d.DeliveredAt),
		Items: items,
	}, nil
}

// DonTho, DongTho là dòng đọc thẳng từ trading.orders, trading.order_items.
type (
	DonTho  = dongDon
	DongTho = dongHang
)

// DungDon dựng JSON của một đơn kèm dòng hàng cho module khác (POST /checkout
// trả đơn thô của Prisma, cùng dạng với GET /orders).
func DungDon(d DonTho, hs []DongTho) (Don[Dong], error) {
	items := make([]Dong, len(hs))
	for i, h := range hs {
		var err error
		if items[i], err = dongTu(h); err != nil {
			return Don[Dong]{}, err
		}
	}
	return dungDon(d, items)
}

func dongTu(h dongHang) (Dong, error) {
	info, err := cotJSON(h.SkuInfo)
	if err != nil {
		return Dong{}, fmt.Errorf("order: sku_info của %s: %w", h.ID, err)
	}
	return Dong{ID: h.ID, OrderID: h.OrderID, SkuID: h.SkuID, SkuInfo: info, ProductImg: h.ProductImg,
		Price: h.Price.String(), Quantity: h.Quantity}, nil
}

func lichSuTu(d dongLichSu) (LichSu, error) {
	meta, err := cotJSON(d.Metadata)
	if err != nil {
		return LichSu{}, fmt.Errorf("order: metadata của lịch sử %s: %w", d.ID, err)
	}
	return LichSu{ID: d.ID, OrderID: d.OrderID, FromStatus: d.FromStatus, ToStatus: d.ToStatus, Reason: d.Reason,
		ChangedBy: d.ChangedBy, Metadata: meta, CreatedAt: httpx.NewTime(d.CreatedAt)}, nil
}
