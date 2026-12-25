package voucher

// Trừ lượt và đánh dấu đã dùng khi đặt hàng: port VoucherService.consume
// (voucher.service.ts:244-373, Nest 3ed244e).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/internal/marketingdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

const (
	maKhongKetHop = "VOUCHER_STACKING_VIOLATION"
	maDaDung      = "VOUCHER_ALREADY_USED"
	loaiGiam      = "DISCOUNT" // marketing."CouponKind"
)

// TieuThu kiểm lại các mã trên tx (tự nhận mã chưa có trong ví), trừ một lượt
// mỗi mã, đánh dấu ví đã dùng cho nhóm đơn và ghi payment_discounts. Lỗi 409 thì
// bên gọi phải ROLLBACK cả đơn.
//
// ma đi nguyên danh sách khách gửi: mã lặp bị trừ hai lần với cùng version nên
// lần sau thua, ra 409 (NB-131).
func (g *GiamGia) TieuThu(ctx context.Context, tx DB, uid, nhomID uuid.UUID, don []DonTinh, ma []string) (KetQuaGiam, error) {
	kq, err := g.Tinh(ctx, tx, uid, don, ma, NhanTrongTx)
	if err != nil {
		return KetQuaGiam{}, err
	}
	if len(kq.Chan) > 0 {
		return KetQuaGiam{}, loiMoi(httpx.ErrConflict, strings.Join(kq.Chan, "; "), maKhongKetHop)
	}
	q := marketingdb.New(tx)
	luc := g.now().UTC().Truncate(time.Millisecond)

	type maCo struct {
		marketingdb.PhienBanCouponRow
		code string
	}
	var ds []maCo // mã có thật, theo thứ tự gửi, giữ cả mã lặp
	for _, code := range ma {
		c, err := q.PhienBanCoupon(ctx, code)
		if errors.Is(err, pgx.ErrNoRows) {
			continue // chỉ mã rỗng tới được đây: mã lạ đã bị chặn ở trên
		}
		if err != nil {
			return KetQuaGiam{}, err
		}
		ds = append(ds, maCo{c, code})
	}
	for _, c := range ds {
		n, err := q.TruLuotCoupon(ctx, marketingdb.TruLuotCouponParams{ID: c.ID, Version: c.Version})
		if err != nil {
			return KetQuaGiam{}, err
		}
		if n == 0 {
			return KetQuaGiam{}, loiMoi(httpx.ErrConflict, fmt.Sprintf("Voucher %s đã hết lượt hoặc bị tắt", c.code), maExhausted)
		}
	}
	for _, c := range ds {
		n, err := q.DungVi(ctx, marketingdb.DungViParams{UserID: uid, CouponID: c.ID, GroupID: nhomID, Luc: luc})
		if err != nil {
			return KetQuaGiam{}, err
		}
		if n == 0 {
			return KetQuaGiam{}, loiMoi(httpx.ErrConflict, fmt.Sprintf("Voucher %s đã dùng", c.code), maDaDung)
		}
	}

	// ghi lưu phần giảm của mã đầu tiên khớp loc.
	ghi := func(shop *uuid.UUID, tien decimal.Decimal, loc func(maCo) bool) error {
		i := slices.IndexFunc(ds, loc)
		if i < 0 {
			return nil
		}
		return q.ThemGiamGia(ctx, marketingdb.ThemGiamGiaParams{GroupID: nhomID, CouponID: ds[i].ID, CouponCode: ds[i].code,
			CouponKind: ds[i].Kind, ShopID: shop, DiscountAmount: tien, Luc: luc})
	}
	if kq.NenTang.IsPositive() {
		if err := ghi(nil, kq.NenTang, func(c maCo) bool { return c.Kind == loaiGiam && c.ShopID == nil }); err != nil {
			return KetQuaGiam{}, err
		}
	}
	for _, s := range kq.Shop {
		if err := ghi(&s.ShopID, s.Tien, func(c maCo) bool { return c.Kind == loaiGiam && c.ShopID != nil && *c.ShopID == s.ShopID }); err != nil {
			return KetQuaGiam{}, err
		}
	}
	if kq.VanChuyen.IsPositive() {
		if err := ghi(nil, kq.VanChuyen, func(c maCo) bool { return c.Kind == loaiShip }); err != nil {
			return KetQuaGiam{}, err
		}
	}
	return kq, nil
}
