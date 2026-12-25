package voucher

// Kiểm mã và ví rồi tính giảm giá: port VoucherService.validateAndCompute
// (voucher.service.ts:128-222, Nest 3ed244e). trading/checkout gọi.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/internal/marketingdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// DB là pool hay tx mà bên gọi đưa vào.
type DB = marketingdb.DBTX

// CheDoVi: làm gì khi người dùng chưa có mã trong ví.
type CheDoVi int

const (
	// KhongNhan: chặn (preview-discount, autoClaim=false).
	KhongNhan CheDoVi = iota
	// CoiNhuDaNhan: tính như đã có mà không ghi — bước kiểm trước tx của
	// checkout. Nest ghi ví ngay ở đây, ngoài tx (ID-044).
	CoiNhuDaNhan
	// NhanTrongTx: ghi ví trên db, là tx tạo đơn.
	NhanTrongTx
)

const loaiShip = "SHIPPING" // marketing."CouponKind"

// GiamGia kiểm và áp mã giảm giá cho một lượt đặt hàng.
type GiamGia struct{ now func() time.Time }

// NewGiamGia: now nil ⇒ clock.NowUTC.
func NewGiamGia(now func() time.Time) *GiamGia {
	if now == nil {
		now = clock.NowUTC
	}
	return &GiamGia{now: now}
}

// Tinh kiểm từng mã theo thứ tự gửi (bỏ mã rỗng, mã lặp) rồi áp những mã dùng
// được. Mã không dùng được thành một chuỗi trong Chan, sau các chuỗi "chưa đủ
// mức" của apDung.
func (g *GiamGia) Tinh(ctx context.Context, db DB, uid uuid.UUID, don []DonTinh, ma []string, cd CheDoVi) (KetQuaGiam, error) {
	q := marketingdb.New(db)
	coShop := make(map[uuid.UUID]bool, len(don))
	for _, d := range don {
		coShop[d.ShopID] = true
	}
	var (
		lyDo          []string
		nenTang, ship []maApDung
		shop          []maApDung
		daXet         = map[string]bool{"": true}
		shopCoMa      = map[uuid.UUID]bool{}
	)
	for _, code := range ma {
		if daXet[code] {
			continue
		}
		daXet[code] = true
		c, err := q.CouponTheoCode(ctx, code)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.Deleted != 0) {
			lyDo = append(lyDo, fmt.Sprintf("Voucher %s không tồn tại", code))
			continue
		}
		if err != nil {
			return KetQuaGiam{}, err
		}
		s := g.khongDuDieuKien(c)
		if s == "" {
			if s, err = g.kiemVi(ctx, q, uid, c, cd); err != nil {
				return KetQuaGiam{}, err
			}
		}
		if s != "" {
			lyDo = append(lyDo, s)
			continue
		}
		m := maApDung{ID: c.ID, Code: c.Code, Kind: c.Kind, Type: c.Type, GiaTri: c.DiscountValue,
			ShopID: c.ShopID, ToiThieu: c.MinOrderValue, ToiDa: c.MaxDiscount}
		switch {
		case c.Kind == loaiShip:
			ship = append(ship, m)
		case c.ShopID == nil:
			nenTang = append(nenTang, m)
		case shopCoMa[*c.ShopID]:
			lyDo = append(lyDo, fmt.Sprintf("Mỗi shop chỉ được 1 voucher (%s bị bỏ)", code))
		case !coShop[*c.ShopID]:
			lyDo = append(lyDo, fmt.Sprintf("Voucher %s: shop không có trong đơn", code))
		default:
			shopCoMa[*c.ShopID] = true
			shop = append(shop, m)
		}
	}
	if len(nenTang) > 1 {
		lyDo = append(lyDo, "Chỉ chọn 1 voucher platform")
	}
	if len(ship) > 1 {
		lyDo = append(lyDo, "Chỉ chọn 1 voucher ship")
	}
	kq := apDung(don, dau(nenTang), shop, dau(ship))
	kq.Chan = append(kq.Chan, lyDo...)
	return kq, nil
}

func dau(ds []maApDung) *maApDung {
	if len(ds) == 0 {
		return nil
	}
	return &ds[0]
}

// khongDuDieuKien port checkEligibility; "" khi mã còn dùng được.
func (g *GiamGia) khongDuDieuKien(c marketingdb.CouponTheoCodeRow) string {
	now := g.now()
	switch {
	case !c.IsActive:
		return c.Code + ": " + msgDaTat
	case !c.CampaignActive, !c.CampaignEnd.After(now), c.CampaignStart.After(now):
		return c.Code + ": " + msgHetHan
	case c.UsageLimit > 0 && c.UsageCount >= c.UsageLimit:
		return c.Code + ": " + msgHetLuot
	}
	return ""
}

func (g *GiamGia) kiemVi(ctx context.Context, q *marketingdb.Queries, uid uuid.UUID, c marketingdb.CouponTheoCodeRow, cd CheDoVi) (string, error) {
	now := g.now()
	vi, err := q.ViCuaMa(ctx, marketingdb.ViCuaMaParams{UserID: uid, CouponID: c.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		switch cd {
		case KhongNhan:
			return fmt.Sprintf("Voucher %s chưa có trong ví", c.Code), nil
		case CoiNhuDaNhan:
			return "", nil
		}
		n, err := q.NhanViTrongTx(ctx, marketingdb.NhanViTrongTxParams{UserID: uid, CouponID: c.ID,
			ClaimedAt: now, ExpiresAt: hanVi(c.CampaignEnd, now)})
		if err == nil && n == 0 {
			return c.Code + ": không claim được", nil
		}
		return "", err
	case err != nil:
		return "", err
	case vi.UsedAt != nil:
		return fmt.Sprintf("Voucher %s đã sử dụng", c.Code), nil
	case !vi.ExpiresAt.After(now):
		return fmt.Sprintf("Voucher %s đã hết hạn", c.Code), nil
	}
	return "", nil
}
