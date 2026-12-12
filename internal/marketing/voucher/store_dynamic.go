// cross-read: catalog.shops (chủ: catalog/shop)

package voucher

// store_dynamic.go là file DUY NHẤT của module được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6): bốn findMany có cursor của
// VoucherRepository (findActivePublic, listWallet, findByShop, findAllAdmin).
// Chữ SQL chỉ ghép từ hằng, pg.IdentQuote và hàm không export; mọi giá trị là
// tham số bind. Keyset theo pagination.KeysetPrisma (mốc là subselect trên
// bảng gốc, KHÔNG mang WHERE ngoài — như Prisma), LIMIT/OFFSET là bind.
//
// include của Prisma là truy vấn riêng; ở đây JOIN cùng câu — cùng kết quả vì
// mọi quan hệ là khoá ngoại (campaign NOT NULL ⇒ JOIN, shop nullable ⇒ LEFT
// JOIN). Cột của quan hệ Prisma KHÔNG include được chọn NULL để mapper in như
// Nest (campaignName null, campaignEndDate epoch, shopName null).

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	schemaMkt       = "marketing"
	tenBangCoupon   = "coupons"
	tenBangCampaign = "campaigns"
	tenBangVi       = "voucher_wallets"
	schemaCatalog   = "catalog"
	tenBangShop     = "shops"

	bangCoupon = schemaMkt + "." + tenBangCoupon
	bangVi     = schemaMkt + "." + tenBangVi
)

var (
	thuTuCoupon = []pagination.CotSapXep{{Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}}
	thuTuVi     = []pagination.CotSapXep{{Cot: "claimed_at", Giam: true}, {Cot: "id", Giam: true}}
)

// trangDong: cursor (rỗng ⇒ trang 1, như `params.cursor ? … : {}`) và take.
type trangDong struct {
	cursor string
	lay    int64
}

// dongCoupon là một coupon đọc cho toVoucherResponseDto.
type dongCoupon struct {
	ID            uuid.UUID
	Code          string
	Kind          string
	Type          string
	DiscountValue decimal.Decimal
	MinOrderValue decimal.NullDecimal
	MaxDiscount   decimal.NullDecimal
	UsageLimit    int32
	UsageCount    int32
	PerUserLimit  int32
	IsActive      bool
	ShopID        *uuid.UUID
	CreatedAt     time.Time
	CampaignName  *string
	CampaignEnd   *time.Time
	ShopName      *string
}

// dongVi là một dòng ví kèm coupon.
type dongVi struct {
	ID        uuid.UUID
	ClaimedAt time.Time
	UsedAt    *time.Time
	ExpiresAt time.Time
	Coupon    dongCoupon
}

type storeDong struct{ db *pgxpool.Pool }

// locCoupon: điều kiện WHERE của một findMany trên coupons.
type locCoupon struct {
	conHieuLuc bool // findActivePublic: isActive, campaign đang chạy
	now        time.Time
	kind       string // "" ⇒ không lọc
	coShop     bool
	shopID     string
	chiActive  bool // findByShop không includeInactive
	// include
	campaignTen, campaignHet, shopTen bool
}

func (s *storeDong) coupons(ctx context.Context, l locCoupon, t trangDong) ([]dongCoupon, error) {
	sql, args, err := cauCoupon(l, t).ToSql()
	if err != nil {
		return nil, fmt.Errorf("dựng SQL: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, pg.TimeoutTruyVanDong) // ID-015
	defer cancel()
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []dongCoupon
	for rows.Next() {
		var d dongCoupon
		if err := rows.Scan(quetCoupon(&d)...); err != nil {
			return nil, err
		}
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

func quetCoupon(d *dongCoupon) []any {
	return []any{&d.ID, &d.Code, &d.Kind, &d.Type, &d.DiscountValue, &d.MinOrderValue, &d.MaxDiscount,
		&d.UsageLimit, &d.UsageCount, &d.PerUserLimit, &d.IsActive, &d.ShopID, &d.CreatedAt,
		&d.CampaignName, &d.CampaignEnd, &d.ShopName}
}

// cauCoupon: findActivePublic / findByShop / findAllAdmin — WHERE theo thứ tự
// Prisma, ORDER BY created_at DESC, id DESC, LIMIT take OFFSET (1 khi cursor).
func cauCoupon(l locCoupon, t trangDong) sq.SelectBuilder {
	dk := sq.And{}
	if l.conHieuLuc {
		dk = append(dk,
			sq.Expr(cotC("is_active")+" = ?", true),
			sq.Expr(cotCp("is_active")+" = ?", true),
			sq.Expr(cotCp("start_date")+" <= ?", l.now),
			sq.Expr(cotCp("end_date")+" >= ?", l.now),
		)
	}
	dk = append(dk, sq.Expr(cotC("deleted")+" = ?", 0))
	if l.chiActive {
		dk = append(dk, sq.Expr(cotC("is_active")+" = ?", true))
	}
	if l.kind != "" {
		dk = append(dk, sq.Expr(cotC("kind")+`::text = ?`, l.kind))
	}
	if l.coShop {
		dk = append(dk, sq.Expr(cotC("shop_id")+" = ?::text::uuid", l.shopID))
	}
	var boQua int64
	if t.cursor != "" {
		dk = append(dk, pagination.KeysetPrisma(bangCoupon, thuTuCoupon, t.cursor))
		boQua = 1
	}
	campTen := "NULL::text"
	if l.campaignTen {
		campTen = cotCp("name")
	}
	campHet := "NULL::timestamp"
	if l.campaignHet {
		campHet = cotCp("end_date")
	}
	shopTen := "NULL::text"
	if l.shopTen {
		shopTen = cotS("name")
	}
	b := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cotCoupon(), campTen, campHet, shopTen).From(pg.IdentQuote(schemaMkt, tenBangCoupon))
	if l.conHieuLuc || l.campaignTen || l.campaignHet {
		b = b.Join(pg.IdentQuote(schemaMkt, tenBangCampaign) + " ON " + cotCp("id") + " = " + cotC("campaign_id"))
	}
	if l.shopTen {
		b = b.LeftJoin(pg.IdentQuote(schemaCatalog, tenBangShop) + " ON " + cotS("id") + " = " + cotC("shop_id"))
	}
	return b.Where(dk).OrderBy(cotC("created_at")+" DESC", cotC("id")+" DESC").Suffix("LIMIT ? OFFSET ?", t.lay, boQua)
}

// locVi: listWallet — userId rồi trạng thái.
type locVi struct {
	userID string
	status string // "", usable, used, expired
	now    time.Time
}

func (s *storeDong) vi(ctx context.Context, l locVi, t trangDong) ([]dongVi, error) {
	sql, args, err := cauVi(l, t).ToSql()
	if err != nil {
		return nil, fmt.Errorf("dựng SQL: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, pg.TimeoutTruyVanDong) // ID-015
	defer cancel()
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []dongVi
	for rows.Next() {
		var d dongVi
		dich := append([]any{&d.ID, &d.ClaimedAt, &d.UsedAt, &d.ExpiresAt}, quetCoupon(&d.Coupon)...)
		if err := rows.Scan(dich...); err != nil {
			return nil, err
		}
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

func cauVi(l locVi, t trangDong) sq.SelectBuilder {
	dk := sq.And{sq.Expr(cotV("user_id")+" = ?::text::uuid", l.userID)}
	switch l.status {
	case "usable":
		dk = append(dk, sq.Expr(cotV("used_at")+" IS NULL"), sq.Expr(cotV("expires_at")+" > ?", l.now))
	case "used":
		dk = append(dk, sq.Expr(cotV("used_at")+" IS NOT NULL"))
	case "expired":
		dk = append(dk, sq.Expr(cotV("used_at")+" IS NULL"), sq.Expr(cotV("expires_at")+" <= ?", l.now))
	}
	var boQua int64
	if t.cursor != "" {
		dk = append(dk, pagination.KeysetPrisma(bangVi, thuTuVi, t.cursor))
		boQua = 1
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cotV("id"), cotV("claimed_at"), cotV("used_at"), cotV("expires_at"), cotCoupon(),
			cotCp("name"), cotCp("end_date"), cotS("name")).
		From(pg.IdentQuote(schemaMkt, tenBangVi)).
		Join(pg.IdentQuote(schemaMkt, tenBangCoupon)+" ON "+cotC("id")+" = "+cotV("coupon_id")).
		Join(pg.IdentQuote(schemaMkt, tenBangCampaign)+" ON "+cotCp("id")+" = "+cotC("campaign_id")).
		LeftJoin(pg.IdentQuote(schemaCatalog, tenBangShop)+" ON "+cotS("id")+" = "+cotC("shop_id")).
		Where(dk).OrderBy(cotV("claimed_at")+" DESC", cotV("id")+" DESC").Suffix("LIMIT ? OFFSET ?", t.lay, boQua)
}

// cotCoupon là 13 cột coupon mà toVoucherResponseDto đọc, theo thứ tự quét.
func cotCoupon() string {
	return cotC("id") + ", " + cotC("code") + ", " + cotC("kind") + "::text, " + cotC("type") + "::text, " +
		cotC("discount_value") + ", " + cotC("min_order_value") + ", " + cotC("max_discount") + ", " +
		cotC("usage_limit") + ", " + cotC("usage_count") + ", " + cotC("per_user_limit") + ", " +
		cotC("is_active") + ", " + cotC("shop_id") + ", " + cotC("created_at")
}

func cotC(ten string) string  { return pg.IdentQuote(schemaMkt, tenBangCoupon, ten) }
func cotCp(ten string) string { return pg.IdentQuote(schemaMkt, tenBangCampaign, ten) }
func cotV(ten string) string  { return pg.IdentQuote(schemaMkt, tenBangVi, ten) }
func cotS(ten string) string  { return pg.IdentQuote(schemaCatalog, tenBangShop, ten) }
