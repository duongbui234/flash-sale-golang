package refund

// store_dynamic.go là file DUY NHẤT của module được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6): hai findMany có cursor của RefundService
// (list, listWithDetails). Chữ SQL chỉ ghép từ hằng, pg.IdentQuote và hàm
// không export; mọi giá trị là tham số bind. Keyset theo
// pagination.KeysetPrisma (mốc KHÔNG mang WHERE ngoài).

import (
	"context"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	schemaTrading = "trading"
	tenBangYeuCau = "refund_requests"
	bangYeuCau    = schemaTrading + "." + tenBangYeuCau
)

var thuTuYeuCau = []pagination.CotSapXep{{Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}}

// locYeuCau là WHERE của một danh sách; nil và "" ⇒ không lọc.
type locYeuCau struct {
	userID *uuid.UUID
	status string
	cursor string
	lay    int
}

type storeDong struct{ db *pgxpool.Pool }

func (s *storeDong) danhSach(ctx context.Context, l locYeuCau) ([]dongYeuCau, error) {
	sql, args, err := cauYeuCau(l).ToSql()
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
	var ra []dongYeuCau
	for rows.Next() {
		var d dongYeuCau
		if err := rows.Scan(&d.ID, &d.OrderID, &d.UserID, &d.ReasonCode, &d.ReasonText, &d.EvidenceUrls, &d.Status,
			&d.AdminNote, &d.PaymentID, &d.RefundedAmount, &d.ProviderRefundID, &d.CreatedAt, &d.ProcessedAt); err != nil {
			return nil, err
		}
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

func cauYeuCau(l locYeuCau) sq.SelectBuilder {
	dk := sq.And{}
	if l.userID != nil {
		dk = append(dk, sq.Expr(cot("user_id")+" = ?", *l.userID))
	}
	if l.status != "" {
		dk = append(dk, sq.Expr(cot("status")+"::text = ?", l.status))
	}
	var boQua int64
	if l.cursor != "" {
		dk = append(dk, pagination.KeysetPrisma(bangYeuCau, thuTuYeuCau, l.cursor))
		boQua = 1
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cot("id"), cot("order_id"), cot("user_id"), cot("reason_code")+"::text", cot("reason_text"),
			cot("evidence_urls"), cot("status")+"::text", cot("admin_note"), cot("payment_id"), cot("refunded_amount"),
			cot("provider_refund_id"), cot("created_at"), cot("processed_at")).
		From(pg.IdentQuote(schemaTrading, tenBangYeuCau)).
		Where(dk).OrderBy(cot("created_at")+" DESC", cot("id")+" DESC").Suffix("LIMIT ? OFFSET ?", l.lay, boQua)
}

func cot(ten string) string { return pg.IdentQuote(schemaTrading, tenBangYeuCau, ten) }
