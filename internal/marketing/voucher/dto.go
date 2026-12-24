// internal/marketing/voucher/dto.go
package voucher

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/sanitize"
)

// ── Response ────────────────────────────────────────────────────────────────

// Voucher là VoucherResponseDto (voucher.mapper.ts: toVoucherResponseDto),
// đúng thứ tự key. Decimal in như Decimal.toString() (shopspring .String()
// trùng decimal.js với numeric(19,4)). campaignEndDate là
// `(campaign?.endDate ?? new Date(0))` — quan hệ không include (hay include
// mà không select endDate) ⇒ epoch.
type Voucher struct {
	ID              uuid.UUID  `json:"id"`
	Code            string     `json:"code"`
	Kind            string     `json:"kind"`
	Type            string     `json:"type"`
	DiscountValue   string     `json:"discountValue"`
	MinOrderValue   *string    `json:"minOrderValue"`
	MaxDiscount     *string    `json:"maxDiscount"`
	UsageLimit      int32      `json:"usageLimit"`
	UsageCount      int32      `json:"usageCount"`
	PerUserLimit    int32      `json:"perUserLimit"`
	IsActive        bool       `json:"isActive"`
	ShopID          *uuid.UUID `json:"shopId"`
	ShopName        *string    `json:"shopName"`
	CampaignName    *string    `json:"campaignName"`
	CampaignEndDate httpx.Time `json:"campaignEndDate"`
	CreatedAt       httpx.Time `json:"createdAt"`
}

// ViEntry là WalletEntryDto (toWalletEntryDto).
type ViEntry struct {
	ID        uuid.UUID   `json:"id"`
	ClaimedAt httpx.Time  `json:"claimedAt"`
	UsedAt    *httpx.Time `json:"usedAt"`
	ExpiresAt httpx.Time  `json:"expiresAt"`
	Coupon    Voucher     `json:"coupon"`
}

// Trang là `{ items, nextCursor }` của mọi list; Items luôn non-nil ⇒ [].
type Trang[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// ThongKe là kết quả statsForOwner.
type ThongKe struct {
	Claimed       int64  `json:"claimed"`
	Used          int64  `json:"used"`
	TotalDiscount string `json:"totalDiscount"`
}

// DongAudit là NGUYÊN dòng Prisma PaymentDiscount (auditUsage trả thẳng
// findMany), đúng thứ tự model; Decimal qua toJSON = toString.
type DongAudit struct {
	ID             uuid.UUID  `json:"id"`
	GroupID        uuid.UUID  `json:"groupId"`
	CouponID       uuid.UUID  `json:"couponId"`
	CouponCode     string     `json:"couponCode"`
	CouponKind     string     `json:"couponKind"`
	ShopID         *uuid.UUID `json:"shopId"`
	DiscountAmount string     `json:"discountAmount"`
	CreatedAt      httpx.Time `json:"createdAt"`
}

// OK là `{ ok: true }` của hai DELETE.
type OK struct {
	OK bool `json:"ok"`
}

func chuoiDec(d decimal.NullDecimal) *string {
	if !d.Valid {
		return nil
	}
	s := d.Decimal.String()
	return &s
}

func voucherTu(d dongCoupon) Voucher {
	v := Voucher{
		ID: d.ID, Code: d.Code, Kind: d.Kind, Type: d.Type,
		DiscountValue: d.DiscountValue.String(),
		MinOrderValue: chuoiDec(d.MinOrderValue), MaxDiscount: chuoiDec(d.MaxDiscount),
		UsageLimit: d.UsageLimit, UsageCount: d.UsageCount, PerUserLimit: d.PerUserLimit,
		IsActive: d.IsActive, ShopID: d.ShopID, ShopName: d.ShopName, CampaignName: d.CampaignName,
		CreatedAt: httpx.NewTime(d.CreatedAt),
	}
	if d.CampaignEnd != nil {
		v.CampaignEndDate = httpx.NewTime(*d.CampaignEnd)
	} else {
		v.CampaignEndDate = httpx.NewTime(epoch)
	}
	return v
}

func viTu(d dongVi) ViEntry {
	e := ViEntry{ID: d.ID, ClaimedAt: httpx.NewTime(d.ClaimedAt), ExpiresAt: httpx.NewTime(d.ExpiresAt), Coupon: voucherTu(d.Coupon)}
	if d.UsedAt != nil {
		t := httpx.NewTime(*d.UsedAt)
		e.UsedAt = &t
	}
	return e
}

// ── DTO ─────────────────────────────────────────────────────────────────────
// Thứ tự check = thứ tự BÁO LỖI (decorator viết dưới đứng trước). Corpus
// testdata/dto.jsonl (scripts/probe/p-dto.mjs) khoá từng byte msg.

func truongCampaignName() jsquery.FieldThan {
	return jsquery.FieldThan{Name: "campaignName", Optional: true, BienDoi: sanitize.PlainThan, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(120, "campaignName must be shorter than or equal to 120 characters"),
		jsquery.IsStringThan("campaignName must be a string"),
	}}
}

func truongCode(bienDoi func(jsbody.Value) jsbody.Value) jsquery.FieldThan {
	return jsquery.FieldThan{Name: "code", BienDoi: bienDoi, Checks: []jsquery.CheckThan{
		jsquery.MaxLengthThan(64, "code must be shorter than or equal to 64 characters"),
		jsquery.MinLengthThan(3, "code must be longer than or equal to 3 characters"),
		jsquery.IsStringThan("code must be a string"),
	}}
}

func truongSoChuoi(ten string, tuyChon bool) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: tuyChon, Checks: []jsquery.CheckThan{
		jsquery.IsNumberStringThan(ten + " must be a number string"),
	}}
}

// truongTienNguyen là minOrderValue/maxDiscount từ Nest 3533369 (QĐ4b-16):
// @IsNumberString() rồi @Matches(/^\d+$/) — tiền phải là chuỗi số nguyên đồng.
// Matches viết dưới nên báo lỗi trước.
func truongTienNguyen(ten string) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MatchesThan(chuSoASCII, ten+" must be an integer number string"),
		jsquery.IsNumberStringThan(ten + " must be a number string"),
	}}
}

// chuSoASCII là /^\d+$/ không cờ: một hay nhiều chữ số 0-9 (\d của JS chỉ là
// ASCII), không gì khác — kể cả "\n" cuối (không cờ m, $ chỉ khớp cuối chuỗi).
func chuSoASCII(u []uint16) bool {
	if len(u) == 0 {
		return false
	}
	for _, c := range u {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func truongNguyen(ten string, max float64, tuyChon bool) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: tuyChon, Checks: []jsquery.CheckThan{
		jsquery.MaxThan(max, ten+" must not be greater than "+soChuoi(max)),
		jsquery.MinThan(0, ten+" must not be less than 0"),
		jsquery.IsIntThan(ten + " must be an integer number"),
	}}
}

func truongNgay(ten string, tuyChon bool) jsquery.FieldThan {
	return jsquery.FieldThan{Name: ten, Optional: tuyChon, Checks: []jsquery.CheckThan{
		jsquery.IsDateStringThan(ten + " must be a valid ISO 8601 date string"),
	}}
}

var truongType = jsquery.FieldThan{Name: "type", Checks: []jsquery.CheckThan{
	jsquery.IsEnumThan("type must be one of the following values: PERCENTAGE, FIXED_AMOUNT", "PERCENTAGE", "FIXED_AMOUNT"),
}}

// schemaSeller là CreateSellerVoucherDto.
var schemaSeller = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	truongCampaignName(),
	truongCode(sanitize.PlainThan),
	truongType,
	truongSoChuoi("discountValue", false),
	truongTienNguyen("minOrderValue"),
	truongTienNguyen("maxDiscount"),
	truongNguyen("usageLimit", 1_000_000, false),
	truongNguyen("perUserLimit", 100, false),
	truongNgay("startDate", false),
	truongNgay("endDate", false),
}}

// schemaAdmin là CreateAdminVoucherDto.
var schemaAdmin = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	truongCampaignName(),
	truongCode(sanitize.PlainThan),
	{Name: "kind", Checks: []jsquery.CheckThan{
		jsquery.IsEnumThan("kind must be one of the following values: DISCOUNT, SHIPPING", "DISCOUNT", "SHIPPING"),
	}},
	truongType,
	truongSoChuoi("discountValue", false),
	truongTienNguyen("minOrderValue"),
	truongTienNguyen("maxDiscount"),
	truongNguyen("usageLimit", 10_000_000, false),
	truongNguyen("perUserLimit", 100, false),
	truongNgay("startDate", false),
	truongNgay("endDate", false),
	{Name: "campaignId", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsUUIDAllThan("campaignId must be a UUID"),
	}},
}}

// schemaSua là UpdateVoucherDto.
var schemaSua = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	truongNgay("endDate", true),
	truongNguyen("usageLimit", 1_000_000, true),
	{Name: "isActive", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsBooleanThan("isActive must be a boolean value"),
	}},
}}

// schemaClaim là ClaimVoucherDto (KHÔNG Sanitize).
var schemaClaim = jsquery.SchemaThan{Fields: []jsquery.FieldThan{truongCode(nil)}}

func truongCursor() jsquery.Field {
	return jsquery.Field{Name: "cursor", Checks: []jsquery.Check{jsquery.IsString("cursor must be a string")}}
}

func truongLimit() jsquery.Field {
	return jsquery.Field{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(50, "limit must not be greater than 50"),
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}}
}

// schemaList là ListVouchersDto (GET /vouchers, /dashboard/vouchers,
// /admin/vouchers).
var schemaList = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "kind", Checks: []jsquery.Check{
		jsquery.IsEnum("kind must be one of the following values: DISCOUNT, SHIPPING", "DISCOUNT", "SHIPPING"),
	}},
	{Name: "shopId", Checks: []jsquery.Check{jsquery.IsUUIDAll("shopId must be a UUID")}},
	truongCursor(),
	truongLimit(),
}}

// schemaMy là ListMyVouchersDto: @IsEnum trên MẢNG in danh sách rỗng trong
// msg (class-validator validEntityValues của mảng) — chuỗi chụp nguyên văn.
var schemaMy = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "status", Checks: []jsquery.Check{
		jsquery.IsEnum("status must be one of the following values: ", "usable", "used", "expired"),
	}},
	truongCursor(),
	truongLimit(),
}}

// schemaShop là ShopVoucherQueryDto (lớp không export trong
// shop-voucher.controller.ts).
var schemaShop = jsquery.Schema{Fields: []jsquery.Field{truongCursor(), truongLimit()}}

// BoLoc là query của một list sau ValidationPipe.
type BoLoc struct {
	Kind, ShopID, Status string // "" ⇒ vắng
	CoShopID             bool
	Cursor               string // "" ⇒ trang 1 (`params.cursor ? … : {}`)
	CoLimit              bool
	Limit                float64
}

func boLocTu(v jsquery.Values) BoLoc {
	var b BoLoc
	if v.Has("kind") {
		b.Kind = v.String("kind")
	}
	if v.Has("shopId") {
		b.CoShopID, b.ShopID = true, v.String("shopId")
	}
	if v.Has("status") {
		b.Status = v.String("status")
	}
	if v.Has("cursor") {
		b.Cursor = v.String("cursor")
	}
	if v.Has("limit") {
		b.CoLimit, b.Limit = true, v.Number("limit")
	}
	return b
}

// lay là `Math.min(limit ?? 20, 50)`.
func (b BoLoc) lay() int64 {
	if !b.CoLimit {
		return 20
	}
	return int64(min(b.Limit, 50))
}

// TaoVoucher là CreateSeller/AdminVoucherDto sau validate. Ngày giữ chuỗi gốc
// (new Date(chuỗi) do service tính), số tiền giữ chuỗi gốc (Prisma.Decimal
// của chuỗi IsNumberString cho cùng giá trị numeric).
type TaoVoucher struct {
	CampaignName               *string // vắng hay null ⇒ nil (`??`)
	Code, Kind, Type           string
	DiscountValue              string
	MinOrderValue, MaxDiscount *string // vắng/null ⇒ nil (falsy ⇒ null)
	UsageLimit, PerUserLimit   int32
	StartDate, EndDate         string
	CampaignID                 string // "" ⇒ tạo campaign mới (falsy)
}

func chuoiHayNil(v jsbody.Value) *string {
	if v.Kieu() != jsbody.KieuChuoi {
		return nil
	}
	s := v.ChuoiUTF8()
	return &s
}

func taoTuThan(t jsquery.Than, kind string) TaoVoucher {
	tv := TaoVoucher{
		CampaignName:  chuoiHayNil(t.Lay("campaignName")),
		Code:          t.Lay("code").ChuoiUTF8(),
		Kind:          kind,
		Type:          t.Lay("type").ChuoiUTF8(),
		DiscountValue: t.Lay("discountValue").ChuoiUTF8(),
		MinOrderValue: chuoiHayNil(t.Lay("minOrderValue")),
		MaxDiscount:   chuoiHayNil(t.Lay("maxDiscount")),
		UsageLimit:    int32(t.Lay("usageLimit").So()),
		PerUserLimit:  int32(t.Lay("perUserLimit").So()),
		StartDate:     t.Lay("startDate").ChuoiWTF8(),
		EndDate:       t.Lay("endDate").ChuoiWTF8(),
	}
	if kind == "" {
		tv.Kind = t.Lay("kind").ChuoiUTF8()
	}
	if c := t.Lay("campaignId"); c.Kieu() == jsbody.KieuChuoi {
		tv.CampaignID = c.ChuoiUTF8()
	}
	return tv
}

// SuaVoucher là UpdateVoucherDto sau validate.
type SuaVoucher struct {
	EndDate    string // "" ⇒ không đổi (`if (dto.endDate)`)
	UsageLimit *int32 // vắng ⇒ nil; null ⇒ CoNullUsage
	IsActive   *bool
	// Null: key có mặt với null — `dto.x !== undefined` ĐÚNG, Prisma nhận
	// null cho cột NOT NULL ⇒ lỗi validate của Prisma ⇒ 500.
	NullUsage, NullActive bool
	// NullUsageSoSanh: `null < c.usageLimit` của JS (null ⇒ 0).
}

func suaTuThan(t jsquery.Than) SuaVoucher {
	var s SuaVoucher
	if e := t.Lay("endDate"); e.Kieu() == jsbody.KieuChuoi {
		s.EndDate = e.ChuoiWTF8()
	}
	switch u := t.Lay("usageLimit"); u.Kieu() {
	case jsbody.KieuNull:
		s.NullUsage = true
	case jsbody.KieuUndefined:
	default:
		n := int32(u.So())
		s.UsageLimit = &n
	}
	switch a := t.Lay("isActive"); a.Kieu() {
	case jsbody.KieuNull:
		s.NullActive = true
	case jsbody.KieuUndefined:
	default:
		b := a.Bool()
		s.IsActive = &b
	}
	return s
}
