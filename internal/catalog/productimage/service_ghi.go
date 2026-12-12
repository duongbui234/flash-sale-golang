package productimage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

// SP3 lát 3d.1: POST/PATCH/DELETE ảnh sản phẩm (product-image.service.ts:45-138,
// spec docs/superpowers/specs/2026-12-12-sp3d-anh-upload.md).

type loiCam string

func (e loiCam) Error() string        { return string(e) }
func (e loiCam) Is(target error) bool { return target == httpx.ErrForbidden }
func (e loiCam) UserMessage() string  { return string(e) }

const (
	errKhongTimThayAnh = loiKhongTimThay("Không tìm thấy ảnh")
	errKhongPhaiChu    = loiCam("Bạn không có quyền chỉnh sửa ảnh của sản phẩm này")
	roleAdmin          = "ADMIN"
)

type ghi struct {
	pool *pgxpool.Pool
	q    *catalogdb.Queries
	now  func() time.Time
	han  pg.HanTx
	log  *slog.Logger
}

func (s *ghi) luc() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// chuSoHuu là assertOwnership (service.ts:126-137): sản phẩm không có hay
// deleted ≠ 0 ⇒ 404 (cả với ADMIN); ADMIN bỏ qua chủ; người khác phải là
// owner_id của shop. So chuỗi id của JWT với uuid DB dạng chuẩn như `!==` của
// Nest (sub trong JWT luôn là uuid thường do Nest ký).
func (s *ghi) chuSoHuu(ctx context.Context, productID string, u *authn.User) (uuid.UUID, error) {
	row, err := s.q.GetProductOwnerForImages(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, errKhongTimThaySanPham
	}
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("product images: chủ sản phẩm: %w", err)
	}
	if u.Role != roleAdmin && row.OwnerID.String() != u.ID {
		return uuid.UUID{}, errKhongPhaiChu
	}
	return row.ID, nil
}

func (s *ghi) tx(ctx context.Context, f func(context.Context, *catalogdb.Queries) error) error {
	tx, err := pg.BatDauTxHan(ctx, s.pool, s.han, s.log)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.Chay(ctx, func(ctx context.Context, c pgx.Tx) error { return f(ctx, catalogdb.New(c)) }); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func anhTu(r catalogdb.CatalogProductImage) *Image {
	return &Image{
		ID: r.ID, ProductID: r.ProductID, URL: r.Url, Alt: r.Alt, Position: r.Position, IsMain: r.IsMain,
		CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
	}
}

// Create port create() (service.ts:45-69): một transaction — isMain ⇒ bỏ main
// cũ trước rồi INSERT (partial unique ux_product_images_main).
func (s *ghi) Create(ctx context.Context, productID string, in AnhMoi, u *authn.User) (*Image, error) {
	pid, err := s.chuSoHuu(ctx, productID, u)
	if err != nil {
		return nil, err
	}
	var row catalogdb.CatalogProductImage
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries) error {
		luc := s.luc()
		if in.IsMain {
			if err := q.ClearMainProductImages(ctx, catalogdb.ClearMainProductImagesParams{Luc: luc, ProductID: pid}); err != nil {
				return err
			}
		}
		var err error
		row, err = q.InsertProductImage(ctx, catalogdb.InsertProductImageParams{
			ProductID: pid, Url: in.URL, Alt: in.Alt, Pos: in.Position, IsMain: in.IsMain, Luc: luc,
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("product images: thêm ảnh: %w", err)
	}
	return anhTu(row), nil
}

// timAnh là findFirst { id: imageId, productId } (service.ts:84-87, :109-113).
func (s *ghi) timAnh(ctx context.Context, imageID string, pid uuid.UUID) (uuid.UUID, error) {
	id, err := s.q.FindProductImage(ctx, catalogdb.FindProductImageParams{ImageID: imageID, ProductID: pid})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, errKhongTimThayAnh
	}
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("product images: tìm ảnh: %w", err)
	}
	return id, nil
}

// SetMain port setMain() (service.ts:80-102): đọc ngoài tx, rồi một tx bỏ main
// MỌI ảnh khác và đặt main ảnh đích. update 0 dòng (ảnh bị xoá giữa chừng) là
// P2025 mà Nest không bắt ⇒ 500.
func (s *ghi) SetMain(ctx context.Context, productID, imageID string, u *authn.User) (*Image, error) {
	pid, err := s.chuSoHuu(ctx, productID, u)
	if err != nil {
		return nil, err
	}
	id, err := s.timAnh(ctx, imageID, pid)
	if err != nil {
		return nil, err
	}
	var row catalogdb.CatalogProductImage
	err = s.tx(ctx, func(ctx context.Context, q *catalogdb.Queries) error {
		luc := s.luc()
		if err := q.ClearOtherProductImages(ctx, catalogdb.ClearOtherProductImagesParams{Luc: luc, ProductID: pid, ImageID: id}); err != nil {
			return err
		}
		var err error
		row, err = q.SetMainProductImage(ctx, catalogdb.SetMainProductImageParams{Luc: luc, ImageID: id})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("product images: đặt ảnh chính: %w", err)
	}
	return anhTu(row), nil
}

// Delete port delete() (service.ts:107-117): trả `{ id: imageId }` THÔ. Không
// đụng MinIO (Nest cũng không). DELETE 0 dòng là P2025 ⇒ 500.
func (s *ghi) Delete(ctx context.Context, productID, imageID string, u *authn.User) (*XoaAnh, error) {
	pid, err := s.chuSoHuu(ctx, productID, u)
	if err != nil {
		return nil, err
	}
	id, err := s.timAnh(ctx, imageID, pid)
	if err != nil {
		return nil, err
	}
	n, err := s.q.DeleteProductImage(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("product images: xoá ảnh: %w", err)
	}
	if n == 0 {
		return nil, errors.New("product images: xoá ảnh: không còn dòng (P2025)")
	}
	return &XoaAnh{ID: imageID}, nil
}
