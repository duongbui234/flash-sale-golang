package order

// store_dynamic.go là file DUY NHẤT của module được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6): findByUserCursor và findByShopCursor của
// OrderRepository. Chữ SQL chỉ ghép từ hằng, pg.IdentQuote và hàm không
// export; mọi giá trị là tham số bind.
//
// Keyset là OR tự viết của Nest trên giá trị createdAt trong con trỏ, KHÔNG
// phải cursor của Prisma: không dùng pagination.KeysetPrisma.

import (
	"context"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	schemaTrading = "trading"
	tenBangDon    = "orders"
)

// locDon là WHERE của một trang đơn.
type locDon struct {
	theoShop bool      // shop_id thay cho user_id
	chu      uuid.UUID // user_id hay shop_id
	statuses []string  // rỗng ⇒ không lọc
	groupID  string    // "" ⇒ không lọc
	conTro   *conTro   // nil ⇒ trang 1
	lay      int
}

type storeDong struct{ db *pgxpool.Pool }

func (s *storeDong) danhSach(ctx context.Context, l locDon) ([]dongDon, error) {
	if l.conTro != nil && l.conTro.Hong != nil {
		return nil, l.conTro.Hong
	}
	sql, args, err := cauDon(l).ToSql()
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
	var ra []dongDon
	for rows.Next() {
		var d dongDon
		if err := rows.Scan(&d.ID, &d.OrderNumber, &d.GroupID, &d.UserID, &d.ShopID, &d.ShopName, &d.SubTotal,
			&d.ShippingFee, &d.Discount, &d.TotalPrice, &d.CurrencyCode, &d.ShippingAddress, &d.Status, &d.AppliedCoupon,
			&d.IdempotencyKey, &d.Version, &d.CreatedAt, &d.UpdatedAt, &d.DeliveredAt); err != nil {
			return nil, err
		}
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

func cauDon(l locDon) sq.SelectBuilder {
	cotChu := cotDon("user_id")
	if l.theoShop {
		cotChu = cotDon("shop_id")
	}
	dk := sq.And{sq.Expr(cotChu+" = ?", l.chu)}
	if len(l.statuses) > 0 {
		dk = append(dk, sq.Expr(cotDon("status")+"::text = ANY(?::text[])", l.statuses))
	}
	if l.groupID != "" {
		dk = append(dk, sq.Expr(cotDon("group_id")+" = ?::text::uuid", l.groupID))
	}
	if c := l.conTro; c != nil {
		cung := sq.And{sq.Expr(cotDon("created_at")+" = ?", c.Luc)}
		if c.ID != nil {
			cung = append(cung, sq.Expr(cotDon("id")+" < ?::text::uuid", *c.ID))
		}
		dk = append(dk, sq.Or{sq.Expr(cotDon("created_at")+" < ?", c.Luc), cung})
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cotDon("id"), cotDon("order_number"), cotDon("group_id"), cotDon("user_id"), cotDon("shop_id"),
			cotDon("shop_name"), cotDon("sub_total"), cotDon("shipping_fee"), cotDon("discount"), cotDon("total_price"),
			cotDon("currency_code"), cotDon("shipping_address"), cotDon("status")+"::text", cotDon("applied_coupon"),
			cotDon("idempotency_key"), cotDon("version"), cotDon("created_at"), cotDon("updated_at"), cotDon("delivered_at")).
		From(pg.IdentQuote(schemaTrading, tenBangDon)).
		Where(dk).OrderBy(cotDon("created_at")+" DESC", cotDon("id")+" DESC").Suffix("LIMIT ?", l.lay)
}

func cotDon(ten string) string { return pg.IdentQuote(schemaTrading, tenBangDon, ten) }
