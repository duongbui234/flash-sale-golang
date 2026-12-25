package cart

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

// Dong là một dòng giỏ mà trading/checkout đem đặt.
type Dong = dongGio

// MuaHang là phần giỏ hàng mà checkout cần: CartService.getOrCreateCart và
// CartValidationService.validateCart. Đọc ngoài transaction, như Nest.
type MuaHang struct{ s *service }

// NewMuaHang: now nil ⇒ clock.NowUTC.
func NewMuaHang(db *pgxpool.Pool, now func() time.Time) *MuaHang {
	if now == nil {
		now = clock.NowUTC
	}
	return &MuaHang{s: &service{pool: db, q: tradingdb.New(db), now: now}}
}

// LayDong trả id giỏ ACTIVE (tạo nếu chưa có) và các dòng đã chọn.
func (m *MuaHang) LayDong(ctx context.Context, uid uuid.UUID) (uuid.UUID, []Dong, error) {
	return m.s.dongDaChon(ctx, uid)
}

// Kiem kiểm lại SKU, sản phẩm, shop, tồn kho và giá của ds.
func (m *MuaHang) Kiem(ctx context.Context, ds []Dong) (*KetQuaKiem, error) {
	return kiemDong(ctx, m.s.q, ds)
}
