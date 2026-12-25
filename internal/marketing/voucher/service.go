// internal/marketing/voucher/service.go
//
// SP3 lát 3f: port voucher.service.ts, phần dùng bởi 15 route (kiểm mã cho
// checkout ở dungma.go). Không transaction ở đâu cả — như Nest:
// createSellerVoucher tạo campaign rồi coupon bằng hai lệnh rời (code trùng ⇒
// campaign ở lại, 500), update đổi end_date campaign trước rồi mới sửa coupon.
package voucher

import (
	"context"
	"errors"
	"strconv"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/marketing/internal/marketingdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

const (
	maNotFound     = "VOUCHER_NOT_FOUND"
	maInactive     = "VOUCHER_INACTIVE"
	maExpired      = "VOUCHER_EXPIRED"
	maExhausted    = "VOUCHER_EXHAUSTED"
	maDaClaim      = "VOUCHER_ALREADY_CLAIMED"
	maEditConflict = "VOUCHER_EDIT_CONFLICT"
	maTienLe       = "VOUCHER_AMOUNT_NOT_INTEGER"

	msgKhongTonTai = "Voucher không tồn tại"
	msgDaTat       = "Voucher đã bị tắt"
	msgHetHan      = "Voucher hết hạn hoặc chưa bắt đầu"
	msgHetLuot     = "Voucher đã hết lượt"
	msgDaCoTrongVi = "Voucher đã có trong ví"
	msgKhongCuaBan = "Không phải voucher của bạn"
	msgGiamLimit   = "Không thể giảm usageLimit khi đã có người dùng"
	msgChiGiaHan   = "Chỉ được gia hạn (extend only)"
	msgChuaCoShop  = "Chưa có shop"
	msgTienLe      = "discountValue phải là số nguyên đồng khi type = FIXED_AMOUNT"

	// Exception Nest chỉ mang { code } (không message): HttpExceptionFilter
	// lấy exception.message — tên lớp tách chữ.
	msgNotFoundException = "Not Found Exception"
	msgConflictException = "Conflict Exception"

	ngayViMs = 30 * 86_400_000 // WALLET_EXPIRY_DAYS
)

var epoch = time.UnixMilli(0).UTC()

// loi là HttpException của Nest: sentinel cho mã HTTP, msg nguyên văn, ma là
// code của object response (VOUCHER_*; rỗng ⇒ exception ném chuỗi) — thân lỗi
// Nest 475ac71 ghi nó vào code.
type loi struct {
	sentinel error
	msg      string
	ma       string
}

func (e loi) Error() string        { return e.msg }
func (e loi) Is(target error) bool { return target == e.sentinel }
func (e loi) UserMessage() string  { return e.msg }
func (e loi) MaLoi() string        { return e.ma }

func loiMoi(s error, m, ma string) error { return loi{s, m, ma} }

// errNoi là lỗi không phải HttpException (Prisma validation, Invalid Date…)
// ⇒ 500 "Internal server error".
var errNoi = errors.New("voucher: lỗi nội bộ (port lỗi không phải HttpException của Nest)")

func soChuoi(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

type service struct {
	db   *pgxpool.Pool
	q    *marketingdb.Queries
	dong *storeDong
	now  func() time.Time
	loc  *time.Location
}

// ngayPrisma là `new Date(chuỗi)` rồi Prisma gửi làm tham số: Invalid Date ⇒
// Prisma ném trước khi chạy query (500, không tiêu id); năm <= 0 ⇒ Postgres từ
// chối lúc bind (22008/22009) — cũng 500 và cũng chưa tiêu id.
func (s *service) ngayPrisma(chuoi string) (time.Time, bool) {
	ms, ok := jsquery.NgayJS(chuoi, s.loc)
	if !ok {
		return time.Time{}, false
	}
	t := time.UnixMilli(ms).UTC()
	if t.Year() <= 0 {
		return time.Time{}, false
	}
	return t, true
}

func trangTu[T any, D any](rows []D, lay int64, id func(D) uuid.UUID, doi func(D) T) *Trang[T] {
	tr := &Trang[T]{Items: []T{}}
	if int64(len(rows)) > lay {
		rows = rows[:lay]
		c := id(rows[len(rows)-1]).String()
		tr.NextCursor = &c
	}
	for _, r := range rows {
		tr.Items = append(tr.Items, doi(r))
	}
	return tr
}

func idCoupon(d dongCoupon) uuid.UUID { return d.ID }

func (s *service) ListPublic(ctx context.Context, b BoLoc) (*Trang[Voucher], error) {
	lay := b.lay()
	rows, err := s.dong.coupons(ctx, locCoupon{conHieuLuc: true, now: s.now(), kind: b.Kind,
		coShop: b.CoShopID, shopID: b.ShopID, campaignTen: true, campaignHet: true},
		trangDong{cursor: b.Cursor, lay: lay + 1})
	if err != nil {
		return nil, err
	}
	return trangTu(rows, lay, idCoupon, voucherTu), nil
}

func (s *service) ListMy(ctx context.Context, uid string, b BoLoc) (*Trang[ViEntry], error) {
	lay := b.lay()
	rows, err := s.dong.vi(ctx, locVi{userID: uid, status: b.Status, now: s.now()}, trangDong{cursor: b.Cursor, lay: lay + 1})
	if err != nil {
		return nil, err
	}
	return trangTu(rows, lay, func(d dongVi) uuid.UUID { return d.ID }, viTu), nil
}

// listShop là findByShop (không include ⇒ campaign/shop null, end epoch).
func (s *service) listShop(ctx context.Context, shopID string, b BoLoc, chiActive bool) (*Trang[Voucher], error) {
	lay := b.lay()
	rows, err := s.dong.coupons(ctx, locCoupon{coShop: true, shopID: shopID, chiActive: chiActive},
		trangDong{cursor: b.Cursor, lay: lay + 1})
	if err != nil {
		return nil, err
	}
	return trangTu(rows, lay, idCoupon, voucherTu), nil
}

func (s *service) ListShop(ctx context.Context, shopID string, b BoLoc) (*Trang[Voucher], error) {
	return s.listShop(ctx, shopID, b, true)
}

// ListOwner là GET /dashboard/vouchers: shop.findFirst({ownerId}); không có
// shop ⇒ trang rỗng; kind/shopId của query bị bỏ qua.
func (s *service) ListOwner(ctx context.Context, uid uuid.UUID, b BoLoc) (*Trang[Voucher], error) {
	shopID, err := s.q.ShopCuaChu(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return &Trang[Voucher]{Items: []Voucher{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return s.listShop(ctx, shopID.String(), BoLoc{Cursor: b.Cursor, CoLimit: b.CoLimit, Limit: b.Limit}, false)
}

func (s *service) ListAdmin(ctx context.Context, b BoLoc) (*Trang[Voucher], error) {
	lay := b.lay()
	rows, err := s.dong.coupons(ctx, locCoupon{kind: b.Kind, coShop: b.CoShopID, shopID: b.ShopID,
		campaignTen: true, shopTen: true}, trangDong{cursor: b.Cursor, lay: lay + 1})
	if err != nil {
		return nil, err
	}
	return trangTu(rows, lay, idCoupon, voucherTu), nil
}

func voucherTuCode(c marketingdb.CouponTheoCodeRow) Voucher {
	end := c.CampaignEnd
	return voucherTu(dongCoupon{ID: c.ID, Code: c.Code, Kind: c.Kind, Type: c.Type,
		DiscountValue: c.DiscountValue, MinOrderValue: c.MinOrderValue, MaxDiscount: c.MaxDiscount,
		UsageLimit: c.UsageLimit, UsageCount: c.UsageCount, PerUserLimit: c.PerUserLimit,
		IsActive: c.IsActive, ShopID: c.ShopID, CreatedAt: c.CreatedAt,
		CampaignName: &c.CampaignName, CampaignEnd: &end, ShopName: c.ShopName})
}

func (s *service) GetByCode(ctx context.Context, code string) (*Voucher, error) {
	c, err := s.q.CouponTheoCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.Deleted != 0) {
		return nil, loiMoi(httpx.ErrNotFound, msgKhongTonTai, maNotFound)
	}
	if err != nil {
		return nil, err
	}
	v := voucherTuCode(c)
	return &v, nil
}

// Claim port claim(): kiểm theo đúng thứ tự Nest rồi INSERT ví (claimedAt do
// Prisma đặt = now()).
func (s *service) Claim(ctx context.Context, uid uuid.UUID, code string) (*ViEntry, error) {
	c, err := s.q.CouponTheoCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.Deleted != 0) {
		return nil, loiMoi(httpx.ErrNotFound, msgKhongTonTai, maNotFound)
	}
	if err != nil {
		return nil, err
	}
	if !c.IsActive {
		return nil, loiMoi(httpx.ErrConflict, msgDaTat, maInactive)
	}
	now := s.now()
	if !c.CampaignEnd.After(now) || c.CampaignStart.After(now) || !c.CampaignActive {
		return nil, loiMoi(httpx.ErrGone, msgHetHan, maExpired)
	}
	if c.UsageLimit > 0 && c.UsageCount >= c.UsageLimit {
		return nil, loiMoi(httpx.ErrConflict, msgHetLuot, maExhausted)
	}
	co, err := s.q.CoTrongVi(ctx, marketingdb.CoTrongViParams{UserID: uid, CouponID: c.ID})
	if err != nil {
		return nil, err
	}
	if co {
		return nil, loiMoi(httpx.ErrConflict, msgDaCoTrongVi, maDaClaim)
	}
	w, err := s.q.ThemVaoVi(ctx, marketingdb.ThemVaoViParams{UserID: uid, CouponID: c.ID,
		ClaimedAt: s.now(), ExpiresAt: hanVi(c.CampaignEnd, now)})
	if err != nil {
		return nil, err
	}
	e := viTu(dongVi{ID: w.ID, ClaimedAt: w.ClaimedAt, UsedAt: w.UsedAt, ExpiresAt: w.ExpiresAt})
	e.Coupon = voucherTuCode(c)
	return &e, nil
}

// hanVi: hạn dòng ví = min(hết campaign, bây giờ + 30 ngày), cắt mili giây.
func hanVi(hetCampaign, now time.Time) time.Time {
	return time.UnixMilli(min(hetCampaign.UnixMilli(), now.UnixMilli()+ngayViMs)).UTC()
}

// taoCoupon là coupon.create + include {campaign{name,endDate}, shop}.
func (s *service) taoCoupon(ctx context.Context, campaignID uuid.UUID, shopID *uuid.UUID, tv TaoVoucher) (*Voucher, error) {
	now := s.now()
	id, err := s.q.TaoCoupon(ctx, marketingdb.TaoCouponParams{
		CampaignID: campaignID, ShopID: shopID, Code: tv.Code, Kind: tv.Kind, Type: tv.Type,
		DiscountValue: tv.DiscountValue, MinOrderValue: tv.MinOrderValue, MaxDiscount: tv.MaxDiscount,
		UsageLimit: tv.UsageLimit, PerUserLimit: tv.PerUserLimit, Now: now,
	})
	if err != nil {
		return nil, err
	}
	return s.docVoucher(ctx, id)
}

// docVoucher đọc lại coupon kèm campaign{name,endDate} và shop{name} — dạng
// include của create/update.
func (s *service) docVoucher(ctx context.Context, id uuid.UUID) (*Voucher, error) {
	c, err := s.q.CouponTheoID(ctx, id)
	if err != nil {
		return nil, err
	}
	v := voucherTuID(c)
	return &v, nil
}

func voucherTuID(c marketingdb.CouponTheoIDRow) Voucher {
	end := c.CampaignEnd
	return voucherTu(dongCoupon{ID: c.ID, Code: c.Code, Kind: c.Kind, Type: c.Type,
		DiscountValue: c.DiscountValue, MinOrderValue: c.MinOrderValue, MaxDiscount: c.MaxDiscount,
		UsageLimit: c.UsageLimit, UsageCount: c.UsageCount, PerUserLimit: c.PerUserLimit,
		IsActive: c.IsActive, ShopID: c.ShopID, CreatedAt: c.CreatedAt,
		CampaignName: &c.CampaignName, CampaignEnd: &end, ShopName: c.ShopName})
}

func (s *service) taoCampaign(ctx context.Context, ten string, tv TaoVoucher) (uuid.UUID, error) {
	bd, ok1 := s.ngayPrisma(tv.StartDate)
	kt, ok2 := s.ngayPrisma(tv.EndDate)
	if !ok1 || !ok2 {
		return uuid.UUID{}, errNoi
	}
	return s.q.TaoCampaign(ctx, marketingdb.TaoCampaignParams{Name: ten, StartDate: bd, EndDate: kt})
}

// kiemTienNguyen là assertFixedAmountIsInteger của Nest 3533369 (QĐ4b-16):
// FIXED_AMOUNT thì discountValue là tiền nên phải là số nguyên đồng
// (/^\d+$/); PERCENTAGE vẫn nhận số lẻ ("12.5"). Gọi trước mọi lệnh ghi.
func kiemTienNguyen(tv TaoVoucher) error {
	if tv.Type == "FIXED_AMOUNT" && !chuSoASCII(utf16.Encode([]rune(tv.DiscountValue))) {
		return loiMoi(httpx.ErrBadRequest, msgTienLe, maTienLe)
	}
	return nil
}

// CreateSeller là POST /dashboard/vouchers (controller tìm shop, rồi
// createSellerVoucher).
func (s *service) CreateSeller(ctx context.Context, uid uuid.UUID, tv TaoVoucher) (*Voucher, error) {
	shopID, err := s.q.ShopCuaChu(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, loiMoi(httpx.ErrForbidden, msgChuaCoShop, "")
	}
	if err != nil {
		return nil, err
	}
	if err := kiemTienNguyen(tv); err != nil {
		return nil, err
	}
	ten := "Shop " + shopID.String() + " voucher"
	if tv.CampaignName != nil {
		ten = *tv.CampaignName
	}
	campID, err := s.taoCampaign(ctx, ten, tv)
	if err != nil {
		return nil, err
	}
	tv.Kind = "DISCOUNT"
	return s.taoCoupon(ctx, campID, &shopID, tv)
}

// CreateAdmin là createAdminVoucher: campaignId có ⇒ KHÔNG đọc ngày.
func (s *service) CreateAdmin(ctx context.Context, tv TaoVoucher) (*Voucher, error) {
	if err := kiemTienNguyen(tv); err != nil {
		return nil, err
	}
	var campID uuid.UUID
	if tv.CampaignID != "" {
		id, err := uuid.Parse(tv.CampaignID)
		if err != nil {
			return nil, err
		}
		campID = id
	} else {
		ten := "Platform " + tv.Kind
		if tv.CampaignName != nil {
			ten = *tv.CampaignName
		}
		id, err := s.taoCampaign(ctx, ten, tv)
		if err != nil {
			return nil, err
		}
		campID = id
	}
	return s.taoCoupon(ctx, campID, nil, tv)
}

// timChu là findById + kiểm chủ của bốn route seller. kiemXoa: deleted ≠ 0
// tính là không có (stats KHÔNG kiểm).
func (s *service) timChu(ctx context.Context, id, uid uuid.UUID, kiemXoa bool, msgConflict string) (marketingdb.CouponTheoIDRow, error) {
	c, err := s.q.CouponTheoID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && kiemXoa && c.Deleted != 0) {
		return c, loiMoi(httpx.ErrNotFound, msgNotFoundException, maNotFound)
	}
	if err != nil {
		return c, err
	}
	if c.ShopOwner == nil || *c.ShopOwner != uid {
		return c, loiMoi(httpx.ErrConflict, msgConflict, maEditConflict)
	}
	return c, nil
}

// suaCoupon là phần cuối của update: đổi end_date (nếu có) rồi coupon.update.
// Prisma ném lỗi validate cho null ở cột NOT NULL SAU khi campaign.update đã
// chạy ⇒ 500 với end_date đã đổi.
func (s *service) suaCoupon(ctx context.Context, c marketingdb.CouponTheoIDRow, sv SuaVoucher, ngay *time.Time, ngayHong bool) (*Voucher, error) {
	if ngayHong {
		return nil, errNoi
	}
	if ngay != nil {
		if _, err := s.q.DoiEndDateCampaign(ctx, marketingdb.DoiEndDateCampaignParams{ID: c.CampaignID, EndDate: *ngay}); err != nil {
			return nil, err
		}
	}
	if sv.NullUsage || sv.NullActive {
		return nil, errNoi
	}
	if sv.UsageLimit == nil && sv.IsActive == nil {
		// Prisma: data rỗng thì không chạy UPDATE, updated_at giữ nguyên.
		return s.docVoucher(ctx, c.ID)
	}
	n, err := s.q.SuaCoupon(ctx, marketingdb.SuaCouponParams{UsageLimit: sv.UsageLimit, IsActive: sv.IsActive, Now: s.now(), ID: c.ID})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errNoi // P2025
	}
	return s.docVoucher(ctx, c.ID)
}

func (s *service) UpdateOwner(ctx context.Context, id, uid uuid.UUID, sv SuaVoucher) (*Voucher, error) {
	c, err := s.timChu(ctx, id, uid, true, msgKhongCuaBan)
	if err != nil {
		return nil, err
	}
	if sv.UsageLimit != nil || sv.NullUsage {
		var moi int32 // null < x của JS: null ⇒ 0
		if sv.UsageLimit != nil {
			moi = *sv.UsageLimit
		}
		if moi < c.UsageLimit && c.UsageCount > 0 {
			return nil, loiMoi(httpx.ErrConflict, msgGiamLimit, maEditConflict)
		}
	}
	var ngay *time.Time
	ngayHong := false
	if sv.EndDate != "" {
		ms, ok := jsquery.NgayJS(sv.EndDate, s.loc)
		// Invalid Date: `newEnd < end` là false ⇒ đi tiếp, campaign.update ném.
		if ok && ms < c.CampaignEnd.UnixMilli() {
			return nil, loiMoi(httpx.ErrConflict, msgChiGiaHan, maEditConflict)
		}
		t, ok := s.ngayPrisma(sv.EndDate)
		if ok {
			ngay = &t
		} else {
			ngayHong = true
		}
	}
	return s.suaCoupon(ctx, c, sv, ngay, ngayHong)
}

func (s *service) UpdateAdmin(ctx context.Context, id uuid.UUID, sv SuaVoucher) (*Voucher, error) {
	c, err := s.q.CouponTheoID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, loiMoi(httpx.ErrNotFound, msgNotFoundException, maNotFound)
	}
	if err != nil {
		return nil, err
	}
	var ngay *time.Time
	ngayHong := false
	if sv.EndDate != "" {
		t, ok := s.ngayPrisma(sv.EndDate)
		if ok {
			ngay = &t
		} else {
			ngayHong = true
		}
	}
	return s.suaCoupon(ctx, c, sv, ngay, ngayHong)
}

func (s *service) DeleteOwner(ctx context.Context, id, uid uuid.UUID) error {
	if _, err := s.timChu(ctx, id, uid, true, msgConflictException); err != nil {
		return err
	}
	return s.xoaMem(ctx, id)
}

// DeleteAdmin: coupon.update không kiểm tồn tại ⇒ id lạ là P2025 ⇒ 500.
func (s *service) DeleteAdmin(ctx context.Context, id uuid.UUID) error { return s.xoaMem(ctx, id) }

func (s *service) xoaMem(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.XoaMemCoupon(ctx, marketingdb.XoaMemCouponParams{ID: id, Now: s.now()})
	if err != nil {
		return err
	}
	if n == 0 {
		return errNoi
	}
	return nil
}

func (s *service) StatsOwner(ctx context.Context, id, uid uuid.UUID) (*ThongKe, error) {
	if _, err := s.timChu(ctx, id, uid, false, msgConflictException); err != nil {
		return nil, err
	}
	r, err := s.q.ThongKeCoupon(ctx, id)
	if err != nil {
		return nil, err
	}
	return &ThongKe{Claimed: r.Claimed, Used: r.Used, TotalDiscount: r.Total.String()}, nil
}

func (s *service) Audit(ctx context.Context, id uuid.UUID) ([]DongAudit, error) {
	rows, err := s.q.AuditCoupon(ctx, id)
	if err != nil {
		return nil, err
	}
	ra := make([]DongAudit, 0, len(rows))
	for _, r := range rows {
		ra = append(ra, DongAudit{ID: r.ID, GroupID: r.GroupID, CouponID: r.CouponID, CouponCode: r.CouponCode,
			CouponKind: r.CouponKind, ShopID: r.ShopID, DiscountAmount: r.DiscountAmount.String(),
			CreatedAt: httpx.NewTime(r.CreatedAt)})
	}
	return ra, nil
}
