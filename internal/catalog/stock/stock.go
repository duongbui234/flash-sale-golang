// Package stock giữ kho cho đơn hàng: port StockService.reserveStock
// (backend/src/modules/stock/stock.service.ts, Nest 3ed244e).
package stock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// DB là tx của bên gọi: giữ kho và ghi đơn phải cùng thành hay cùng hỏng.
type DB = catalogdb.DBTX

// ErrHetHang: kho không đủ, hay SKU không có dòng kho.
var ErrHetHang = errors.New("stock: không đủ hàng")

const giuCho = "RESERVE" // catalog."LedgerChangeType"

// Giu giữ soLuong SKU cho đơn và ghi một dòng inventory_ledger. Câu UPDATE có
// điều kiện nên không bao giờ giữ quá kho, dù bao nhiêu bên cùng đặt. Bên gọi
// giữ nhiều SKU phải đi theo skuID tăng dần để hai đơn không khoá chéo nhau.
//
// Gọi lại cho cùng đơn và SKU vẫn trừ kho lần nữa: khoá idempotency chỉ chặn
// dòng ledger (NB-138). Checkout sinh id đơn mới mỗi lượt nên không gặp.
func Giu(ctx context.Context, tx DB, skuID uuid.UUID, soLuong int32, donID uuid.UUID, nguoi, lyDo string) error {
	q := catalogdb.New(tx)
	con, err := q.GiuKho(ctx, catalogdb.GiuKhoParams{SkuID: skuID, SoLuong: soLuong})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrHetHang
	}
	if err != nil {
		return err
	}
	h := sha256.Sum256([]byte(donID.String() + ":" + skuID.String() + ":" + giuCho))
	return q.GhiSoKho(ctx, catalogdb.GhiSoKhoParams{SkuID: skuID, Loai: giuCho, Delta: -soLuong, ConLai: con, OrderID: donID,
		ActorID: nguoi, Reason: lyDo, IdempotencyKey: hex.EncodeToString(h[:])})
}
