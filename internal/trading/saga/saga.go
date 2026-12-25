// Package saga ghi dòng saga_states khi đơn vừa đặt: port OrderSagaOrchestrator
// và SagaStateRepository.start (backend/src/modules/saga, Nest 3ed244e).
package saga

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

const (
	loaiDatHang = "OrderPlaced"
	buocDatHang = "order_placed"
)

// Don là phần của OrderPlacedEvent mà saga lưu lại.
type Don struct {
	ID, NhomID, UserID, ShopID       uuid.UUID
	SoDon, TenShop, TongTien, TienTe string // TongTien bốn chữ số thập phân
	SoDong                           int
	TaoLuc                           time.Time
}

// Bat mở saga "OrderPlaced" cho đơn d; đã có thì bỏ qua. Gọi sau khi đơn COMMIT.
func Bat(ctx context.Context, db tradingdb.DBTX, now time.Time, d Don) error {
	q := tradingdb.New(db)
	if co, err := q.CoSaga(ctx, tradingdb.CoSagaParams{SagaType: loaiDatHang, AggregateID: d.ID}); err != nil || co {
		return err
	}
	than, err := json.Marshal(struct {
		OrderNumber  string    `json:"orderNumber"`
		GroupID      uuid.UUID `json:"groupId"`
		UserID       uuid.UUID `json:"userId"`
		ShopID       uuid.UUID `json:"shopId"`
		ShopName     string    `json:"shopName"`
		TotalPrice   string    `json:"totalPrice"`
		CurrencyCode string    `json:"currencyCode"`
		ItemCount    int       `json:"itemCount"`
		OccurredAt   string    `json:"occurredAt"`
	}{d.SoDon, d.NhomID, d.UserID, d.ShopID, d.TenShop, d.TongTien, d.TienTe, d.SoDong, httpx.ChuoiISO(d.TaoLuc)})
	if err != nil {
		return fmt.Errorf("saga: payload của đơn %s: %w", d.ID, err)
	}
	return q.MoSaga(ctx, tradingdb.MoSagaParams{SagaType: loaiDatHang, AggregateID: d.ID, CurrentStep: buocDatHang, Payload: than,
		Luc: now.UTC().Truncate(time.Millisecond)})
}
