package payment

// store_dynamic.go là file DUY NHẤT của module được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6): listForAdmin của PaymentRepository. Chữ SQL
// chỉ ghép từ hằng, pg.IdentQuote và hàm không export; mọi giá trị là tham số
// bind. Keyset theo pagination.KeysetPrisma (mốc KHÔNG mang WHERE ngoài).

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	schemaTrading  = "trading"
	tenBangPayment = "payments"
	bangPayment    = schemaTrading + "." + tenBangPayment
)

var thuTuPayment = []pagination.CotSapXep{{Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}}

// locAdmin là WHERE của listForAdmin; "" và nil ⇒ không lọc.
type locAdmin struct {
	status, provider, userID, groupID string
	tu, den                           *time.Time
	tienTu, tienDen                   string // văn bản numeric của jsquery.DecimalJS
	cursor                            string
	lay                               int
}

type storeDong struct{ db *pgxpool.Pool }

func (s *storeDong) danhSachAdmin(ctx context.Context, l locAdmin) ([]dongPayment, error) {
	sql, args, err := cauAdmin(l).ToSql()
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
	var ra []dongPayment
	for rows.Next() {
		var d dongPayment
		if err := rows.Scan(&d.ID, &d.GroupID, &d.UserID, &d.Amount, &d.RefundedAmount, &d.CurrencyCode, &d.Provider,
			&d.ProviderTxnID, &d.Status, &d.PaidAt, &d.ExpiredAt, &d.FailedAt, &d.RefundedAt, &d.Metadata, &d.FailureCode,
			&d.Version, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

func cauAdmin(l locAdmin) sq.SelectBuilder {
	dk := sq.And{}
	if l.status != "" {
		dk = append(dk, sq.Expr(cot("status")+"::text = ?", l.status))
	}
	if l.provider != "" {
		dk = append(dk, sq.Expr(cot("provider")+"::text = ?", l.provider))
	}
	if l.userID != "" {
		dk = append(dk, sq.Expr(cot("user_id")+" = ?::text::uuid", l.userID))
	}
	if l.groupID != "" {
		dk = append(dk, sq.Expr(cot("group_id")+" = ?::text::uuid", l.groupID))
	}
	if l.tu != nil {
		dk = append(dk, sq.Expr(cot("created_at")+" >= ?", *l.tu))
	}
	if l.den != nil {
		dk = append(dk, sq.Expr(cot("created_at")+" <= ?", *l.den))
	}
	if l.tienTu != "" {
		dk = append(dk, sq.Expr(cot("amount")+" >= ?::text::numeric", l.tienTu))
	}
	if l.tienDen != "" {
		dk = append(dk, sq.Expr(cot("amount")+" <= ?::text::numeric", l.tienDen))
	}
	var boQua int64
	if l.cursor != "" {
		dk = append(dk, pagination.KeysetPrisma(bangPayment, thuTuPayment, l.cursor))
		boQua = 1
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cot("id"), cot("group_id"), cot("user_id"), cot("amount"), cot("refunded_amount"), cot("currency_code"),
			cot("provider")+"::text", cot("provider_txn_id"), cot("status")+"::text", cot("paid_at"), cot("expired_at"),
			cot("failed_at"), cot("refunded_at"), cot("metadata"), cot("failure_code"), cot("version"), cot("created_at"),
			cot("updated_at")).
		From(pg.IdentQuote(schemaTrading, tenBangPayment)).
		Where(dk).OrderBy(cot("created_at")+" DESC", cot("id")+" DESC").Suffix("LIMIT ? OFFSET ?", l.lay, boQua)
}

func cot(ten string) string { return pg.IdentQuote(schemaTrading, tenBangPayment, ten) }
