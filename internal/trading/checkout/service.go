package checkout

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/voucher"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/uuidv7"
	"github.com/ddevtk/flash-sale-golang/internal/trading/cart"
	"github.com/ddevtk/flash-sale-golang/internal/trading/internal/tradingdb"
)

const msgGioTrong = "Cart trống"

type service struct {
	pool  *pgxpool.Pool
	q     *tradingdb.Queries
	gg    *voucher.GiamGia
	gio   *cart.MuaHang
	au    *audit.Bo
	han   pg.HanTx
	now   func() time.Time
	log   *slog.Logger
	v7    *uuidv7.Sinh
	uuid  func() uuid.UUID
	ngau3 func() [3]byte
}

// XemTruoc port previewDiscount (checkout.controller.ts:84-157): tính giảm giá
// cho các dòng đã chọn của giỏ ACTIVE. Không ghi gì: không tạo giỏ, không nhận
// mã vào ví.
func (s *service) XemTruoc(ctx context.Context, uid uuid.UUID, ma []string) (*XemTruoc, error) {
	gio, err := s.q.GioDangDung(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return xemTruocGioTrong(), nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.q.DongDeTinhTien(ctx, gio)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return xemTruocGioTrong(), nil
	}
	ds := make([]dongChon, len(rows))
	for i, r := range rows {
		ds[i] = dongChon(r)
	}
	kq, err := s.gg.Tinh(ctx, s.pool, uid, donTheoShop(ds), ma, voucher.KhongNhan)
	if err != nil {
		return nil, err
	}
	return xemTruocTu(kq), nil
}

func xemTruocGioTrong() *XemTruoc {
	return &XemTruoc{PerOrder: []DonXemTruoc{}, Breakdown: ChiaTheoLoai{Platform: "0", Shipping: "0"},
		TotalDiscount: "0", FinalAmount: "0", Warnings: []string{}, Blocking: []string{msgGioTrong}}
}

func xemTruocTu(kq voucher.KetQuaGiam) *XemTruoc {
	x := &XemTruoc{PerOrder: make([]DonXemTruoc, len(kq.Don)),
		Breakdown:     ChiaTheoLoai{Platform: kq.NenTang.String(), Shipping: kq.VanChuyen.String()},
		TotalDiscount: kq.TongGiam.String(), FinalAmount: kq.PhaiTra.String(), Warnings: kq.CanhBao, Blocking: kq.Chan}
	for i, d := range kq.Don {
		x.PerOrder[i] = DonXemTruoc{ShopID: d.ShopID, Discount: d.Giam.String(), ShippingFee: d.PhiShip.String()}
	}
	for _, s := range kq.Shop {
		x.Breakdown.Shop = append(x.Breakdown.Shop, TienShop{ShopID: s.ShopID.String(), Tien: s.Tien.String()})
	}
	return x
}
