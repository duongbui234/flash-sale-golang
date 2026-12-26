// Package stock giữ kho cho đơn hàng, chốt đã bán và trả kho: port
// StockService.reserveStock, confirmSold, releaseStock
// (backend/src/modules/stock/stock.service.ts, Nest 3ed244e).
package stock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// DB là tx của bên gọi: giữ kho và ghi đơn phải cùng thành hay cùng hỏng.
type DB = catalogdb.DBTX

var (
	// ErrHetHang: kho không đủ, hay SKU không có dòng kho.
	ErrHetHang = errors.New("stock: không đủ hàng")
	// ErrThieuGiu: số đang giữ ít hơn số bán.
	ErrThieuGiu = errors.New("stock: số đang giữ ít hơn số bán")
)

// catalog."LedgerChangeType".
const (
	giuCho = "RESERVE"
	daBan  = "COMMIT"
	traLai = "RELEASE"
)

// errSoLuong: số không dương sẽ cộng ngược vào kho.
func errSoLuong(n int32) error { return fmt.Errorf("stock: số lượng phải > 0, có %d", n) }

// Giu giữ soLuong SKU cho đơn và ghi một dòng inventory_ledger. Câu UPDATE có
// điều kiện nên không bao giờ giữ quá kho, dù bao nhiêu bên cùng đặt. Bên gọi
// giữ nhiều SKU phải đi theo skuID tăng dần để hai đơn không khoá chéo nhau.
//
// Gọi lại cho cùng đơn và SKU vẫn trừ kho lần nữa: khoá idempotency chỉ chặn
// dòng ledger (NB-138). Checkout sinh id đơn mới mỗi lượt nên không gặp.
func Giu(ctx context.Context, tx DB, skuID uuid.UUID, soLuong int32, donID uuid.UUID, nguoi, lyDo string) error {
	if soLuong <= 0 {
		return errSoLuong(soLuong)
	}
	q := catalogdb.New(tx)
	con, err := q.GiuKho(ctx, catalogdb.GiuKhoParams{SkuID: skuID, SoLuong: soLuong})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrHetHang
	}
	if err != nil {
		return err
	}
	_, err = ghiSo(ctx, q, giuCho, skuID, -soLuong, con, donID, nguoi, lyDo)
	return err
}

// BanXong chốt soLuong SKU đã giữ cho đơn thành đã bán: trừ cả tồn lẫn số giữ,
// ghi ledger, cộng sold_count của SKU và của sản phẩm. luc là products.updated_at.
// Thứ tự SKU như Giu.
//
// Ledger đã có dòng của cùng đơn và SKU thì sold_count không cộng nữa, nhưng kho
// vẫn trừ (NB-146).
func BanXong(ctx context.Context, tx DB, skuID uuid.UUID, soLuong int32, donID uuid.UUID, nguoi, lyDo string, luc time.Time) error {
	if soLuong <= 0 {
		return errSoLuong(soLuong)
	}
	q := catalogdb.New(tx)
	con, err := q.BanKho(ctx, catalogdb.BanKhoParams{SkuID: skuID, SoLuong: soLuong})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrThieuGiu
	}
	if err != nil {
		return err
	}
	n, err := ghiSo(ctx, q, daBan, skuID, -soLuong, con, donID, nguoi, lyDo)
	if err != nil || n == 0 {
		return err
	}
	sp, err := q.CongDaBanSKU(ctx, catalogdb.CongDaBanSKUParams{SkuID: skuID, SoLuong: soLuong})
	if err != nil {
		return err
	}
	return q.CongDaBanSanPham(ctx, catalogdb.CongDaBanSanPhamParams{ProductID: sp, SoLuong: soLuong, Luc: luc})
}

// Tra trả soLuong SKU mà đơn đang giữ về kho và ghi ledger. Số đang giữ không xuống
// dưới 0. co false: SKU không có dòng kho, không ghi gì và không phải lỗi, để một SKU đã
// xoá không chặn việc trả các SKU khác của đơn.
//
// Gọi lại cho cùng đơn và SKU vẫn trừ số đang giữ lần nữa: khoá idempotency chỉ chặn
// dòng ledger (NB-169). Consumer khử trùng theo id tin nên không gặp.
func Tra(ctx context.Context, tx DB, skuID uuid.UUID, soLuong int32, donID uuid.UUID, nguoi, lyDo string) (co bool, err error) {
	if soLuong <= 0 {
		return false, errSoLuong(soLuong)
	}
	q := catalogdb.New(tx)
	con, err := q.TraKho(ctx, catalogdb.TraKhoParams{SkuID: skuID, SoLuong: soLuong})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = ghiSo(ctx, q, traLai, skuID, soLuong, con, donID, nguoi, lyDo)
	return err == nil, err
}

// ghiSo thêm một dòng ledger, mỗi (đơn, SKU, loại) một lần; trả số dòng đã thêm. delta
// là thay đổi của số còn bán được: âm khi giữ hay bán, dương khi trả.
func ghiSo(ctx context.Context, q *catalogdb.Queries, loai string, skuID uuid.UUID, delta, con int32, donID uuid.UUID, nguoi, lyDo string) (int64, error) {
	h := sha256.Sum256([]byte(donID.String() + ":" + skuID.String() + ":" + loai))
	return q.GhiSoKho(ctx, catalogdb.GhiSoKhoParams{SkuID: skuID, Loai: loai, Delta: delta, ConLai: con, OrderID: donID,
		ActorID: nguoi, Reason: lyDo, IdempotencyKey: hex.EncodeToString(h[:])})
}
