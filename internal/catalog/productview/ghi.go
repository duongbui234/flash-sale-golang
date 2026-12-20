// internal/catalog/productview/ghi.go
//
// Phía GHI của read-model catalog.product_view (SP4a Task 10, spec SP4 §4.4):
// port product-view.service.ts của Nest 475ac71 — rebuild (INSERT … SELECT …
// ON CONFLICT, một query cho cả rebuild lẫn backfill), markDeleted,
// applyRatingUpdate và applyStockUpdate (hai hàm sau có nhánh P2025 ⇒
// rebuild), cộng emitViewUpdated của consumer (sự kiện product-view.updated
// vào outbox cùng tx dispatch).
//
// `tx ?? this.prisma` của Nest (product-view.service.ts:21,138; spec tổng
// §7.5 ③) tách thành hai họ hàm tên rõ: …Tx nhận pgx.Tx của bên gọi (tx
// dispatch của inbox); ApDiem/ApTonKho — Nest chạy trên PrismaService toàn
// cục, NGOÀI tx dispatch — mở tx riêng có hạn kiểu Prisma (pg.BatDauTxHan,
// phán quyết R-12), cam kết ngay cả khi tx dispatch sau đó rollback.
//
// productId luôn là CHUỖI đi thẳng tới Postgres rồi ép ::uuid phía server,
// như Prisma gửi chuỗi thô: uuid_in nhận chữ hoa, ngoặc nhọn, không gạch;
// chuỗi hỏng ⇒ 22P02 (tx hỏng). aggregateId của outbox giữ nguyên văn chuỗi.
package productview

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// Hằng của outbox-aggregate-types.ts và product-view-events.ts.
const (
	loaiProductView   = "ProductView"          // OUTBOX_AGGREGATE_TYPES.PRODUCT_VIEW
	suKienViewCapNhat = "product-view.updated" // PRODUCT_VIEW_ROUTING_KEYS.UPDATED
)

// Ghi là phía ghi của product_view. pool chỉ dùng cho hai hàm chạy ngoài tx
// dispatch (ApDiem, ApTonKho), mỗi lần một tx có hạn han.
type Ghi struct {
	pool *pgxpool.Pool
	han  pg.HanTx
	now  func() time.Time
	log  *slog.Logger
}

// NewGhi: han là hạn tx của PrismaService (pg.HanTxTheoEnv); now nil ⇒
// clock.NowUTC (new Date() của Nest); log nil ⇒ slog.Default().
func NewGhi(pool *pgxpool.Pool, han pg.HanTx, now func() time.Time, log *slog.Logger) *Ghi {
	if now == nil {
		now = clock.NowUTC
	}
	if log == nil {
		log = slog.Default()
	}
	return &Ghi{pool: pool, han: han, now: now, log: log}
}

// luc: new Date() — đồng hồ app cắt mili giây (viewedAt, @updatedAt, outbox
// created_at).
func (g *Ghi) luc() time.Time { return g.now().UTC().Truncate(time.Millisecond) }

// RebuildTx = rebuild(productId, tx): UPSERT một dòng từ catalog.products và
// các bảng liên quan trên tx của bên gọi. Sản phẩm không có hay đã xoá mềm ⇒
// 0 dòng, không lỗi (view cũ giữ nguyên). productId KHÔNG được rỗng-nghĩa-NULL:
// query chung với backfill coi NULL là "mọi sản phẩm".
func (g *Ghi) RebuildTx(ctx context.Context, tx pgx.Tx, productID string) error {
	return catalogdb.New(tx).RebuildProductView(ctx, &productID)
}

// MarkDeletedTx = markDeleted(productId, tx): deleted = 1, viewed_at và
// updated_at (@updatedAt) = đồng hồ app. Không có dòng (P2025) ⇒ bỏ qua.
func (g *Ghi) MarkDeletedTx(ctx context.Context, tx pgx.Tx, productID string) error {
	_, err := catalogdb.New(tx).DanhDauXoaProductView(ctx, catalogdb.DanhDauXoaProductViewParams{Luc: g.luc(), ID: productID})
	return err
}

// PhepDanhGia là reviewCount sau kiểu Int của Prisma: phep "" (undefined ⇒
// giữ cột), "set", "increment", "decrement", "multiply", "divide"; n đã cắt
// phần lẻ, nằm trong int4.
type PhepDanhGia struct {
	phep string
	n    int32
}

// ApDiem = applyRatingUpdate(productId, avgRating, reviewCount): NGOÀI tx
// dispatch. avg là văn bản thập phân của Prisma.Decimal (kể cả "NaN",
// "Infinity"), nil ⇒ NULL. UPDATE viewed_at/updated_at theo đồng hồ app;
// không có dòng (P2025) ⇒ rebuild trong cùng tx riêng (Nest: rebuild trên
// PrismaService toàn cục).
func (g *Ghi) ApDiem(ctx context.Context, productID string, avg *string, d PhepDanhGia) error {
	return g.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q := catalogdb.New(tx)
		if avg != nil {
			// Ép numeric(3,2) trước, độc lập số dòng khớp (catalogdb KiemDiemProductView).
			if err := q.KiemDiemProductView(ctx, avg); err != nil {
				return err
			}
		}
		n, err := q.CapNhatDiemProductView(ctx, catalogdb.CapNhatDiemProductViewParams{
			Avg: avg, Phep: d.phep, N: d.n, Luc: g.luc(), ID: productID,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return g.RebuildTx(ctx, tx, productID)
		}
		return nil
	})
}

// ApTonKho = applyStockUpdate(productId): NGOÀI tx dispatch. Tổng lại tồn
// kho các SKU active rồi UPDATE total_stock; không có dòng (P2025) ⇒ rebuild.
func (g *Ghi) ApTonKho(ctx context.Context, productID string) error {
	return g.trongTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q := catalogdb.New(tx)
		tong, err := q.TinhTonKhoProductView(ctx, &productID)
		if err != nil {
			return err
		}
		n, err := q.CapNhatTonKhoProductView(ctx, catalogdb.CapNhatTonKhoProductViewParams{
			TotalStock: tong, Luc: g.luc(), ID: productID,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return g.RebuildTx(ctx, tx, productID)
		}
		return nil
	})
}

// GhiSuKienTx = emitViewUpdated(tx, productId): outbox ProductView /
// product-view.updated, payload JSON.stringify({ productId }), trên tx của
// bên gọi.
func (g *Ghi) GhiSuKienTx(ctx context.Context, tx pgx.Tx, productID string) error {
	payload := append(jsjson.AppendChuoi([]byte(`{"productId":`), productID), '}')
	return outbox.Ghi(ctx, tx, outbox.SuKien{
		AggregateType: loaiProductView, AggregateID: productID, EventType: suKienViewCapNhat, Payload: payload,
	}, g.luc())
}

// trongTx: tx riêng có hạn (R-12) cho các câu Nest chạy trên PrismaService
// toàn cục: BEGIN, f, COMMIT; lỗi ⇒ ROLLBACK.
func (g *Ghi) trongTx(ctx context.Context, f func(context.Context, pgx.Tx) error) error {
	t, err := pg.BatDauTxHan(ctx, g.pool, g.han, g.log)
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback(ctx) }()
	if err := t.Chay(ctx, f); err != nil {
		return err
	}
	return t.Commit(ctx)
}
