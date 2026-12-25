package order

// Bốn thao tác của OrderController: huỷ, xác nhận, giao, nhận. Mỗi thao tác đọc
// đơn, kiểm chủ, rồi giao cho Chuyen.

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// KetQuaNhan là phản hồi của confirm-delivered, đọc lại từ DB.
type KetQuaNhan struct {
	OrderID     uuid.UUID  `json:"orderId"`
	DeliveredAt httpx.Time `json:"deliveredAt"`
}

func (s *service) Huy(ctx context.Context, id string, u nguoi, lyDo jsbody.Value, ng audit.Nguon) (KetQuaChuyen, error) {
	return s.thaoTac(ctx, id, u, s.kiemNguoiMua, YeuCauChuyen{Sang: daHuy, LyDo: lyDo.ChuoiUTF8(), LyDoJSON: lyDo.JSON(), Nguon: ng})
}

func (s *service) XacNhan(ctx context.Context, id string, u nguoi) (KetQuaChuyen, error) {
	return s.thaoTac(ctx, id, u, s.kiemNguoiBan, YeuCauChuyen{Sang: dangXuLy, LyDo: "seller-confirm"})
}

func (s *service) Giao(ctx context.Context, id string, u nguoi, vanDon json.RawMessage) (KetQuaChuyen, error) {
	return s.thaoTac(ctx, id, u, s.kiemNguoiBan, YeuCauChuyen{Sang: daGui, LyDo: "seller-ship", Metadata: vanDon})
}

func (s *service) DaNhan(ctx context.Context, id string, u nguoi) (*KetQuaNhan, error) {
	if _, err := s.thaoTac(ctx, id, u, s.kiemNguoiMua, YeuCauChuyen{Sang: daGiao, LyDo: "buyer-confirm-delivered"}); err != nil {
		return nil, err
	}
	d, err := s.docDon(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.DeliveredAt == nil {
		return nil, errors.New("order: đơn vừa giao không có delivered_at")
	}
	return &KetQuaNhan{OrderID: d.ID, DeliveredAt: httpx.NewTime(*d.DeliveredAt)}, nil
}

// thaoTac điền id và người đổi vào y rồi chuyển trạng thái.
func (s *service) thaoTac(ctx context.Context, id string, u nguoi, kiem func(context.Context, dongDon, nguoi) error, y YeuCauChuyen) (KetQuaChuyen, error) {
	d, err := s.docDon(ctx, id)
	if err != nil {
		return KetQuaChuyen{}, err
	}
	if u.Role != vaiTroAdmin {
		if err := kiem(ctx, d, u); err != nil {
			return KetQuaChuyen{}, err
		}
	}
	y.DonID, y.IDTho, y.NguoiDoi = d.ID, id, u.ID.String()
	return s.chuyen.Chay(ctx, y)
}

func (s *service) kiemNguoiMua(_ context.Context, d dongDon, u nguoi) error {
	if d.UserID == nil || *d.UserID != u.ID {
		return loiChiNguoiMua()
	}
	return nil
}

// kiemNguoiBan: `.catch(() => null)` của Nest, lỗi DB ở bước này cũng là 403.
func (s *service) kiemNguoiBan(ctx context.Context, d dongDon, u nguoi) error {
	if chu, err := s.q.ChuShop(ctx, d.ShopID); err != nil || chu != u.ID {
		return loiChiNguoiBan()
	}
	return nil
}
