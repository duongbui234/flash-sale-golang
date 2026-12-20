// Package productview là module chủ của bảng catalog.product_view
// (db/ownership.yaml), tương ứng ProductViewModule của NestJS
// (modules/product-view).
//
// Phần ĐỌC phục vụ các route của catalog/product: product import package này
// qua cạnh allowlist {catalog/product → catalog/productview}, như
// ProductController của Nest import ProductViewRepository. Lát 1b.2 thêm đọc
// một dòng theo id hoặc slug cho route detail (spec SP1 §11.B, S23); lát 1c.2
// thêm FindAllCursor cho route listing (SQL động, store_dynamic.go, spec
// §12.B). Phần GHI (ghi.go) và 9 consumer dựng view (consumer.go) là worker
// product-view của SP4a (spec SP4 §4.4). SP4a Task 11 thêm phần đọc cho
// worker search (ChoIndexTheoID, FindAllCursorChoIndex: ViewChoIndex). Module chưa có route HTTP nên chưa
// có module.go/Mount: route admin rebuild thuộc SP sau.
//
// store.go bọc sqlc (ADR-004 §5). Luật (c) của test/arch cấm module khác gọi
// method sinh từ productview.sql, nên họ đọc view qua Reader và nhận View —
// API export không lộ kiểu sqlc hay kiểu dòng của pgx.
package productview

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// View là 25 cột của catalog.product_view, theo ĐÚNG thứ tự model Prisma
// (prisma/models/catalog/product-view.prisma; KS1b mảng detail §3.2) — không
// có search_vector (cột GENERATED, Prisma không đọc). Kiểu theo code sqlc
// sinh với 6 override gốc của sqlc.yaml.
type View struct {
	ID             uuid.UUID
	Name           string
	Status         int32
	Deleted        int32
	ShopID         uuid.UUID
	ShopName       string
	CategoryID     *uuid.UUID
	MinPrice       decimal.NullDecimal
	MaxPrice       decimal.NullDecimal
	TotalStock     int32
	SkuCount       int32
	AvgRating      decimal.NullDecimal
	ReviewCount    int32
	IsFlashSale    bool
	FlashSalePrice decimal.NullDecimal
	FlashSaleStock *int32
	Slug           *string
	Description    *string
	ThumbnailURL   *string
	SoldCount      int32
	// SkuAttributes là văn bản jsonb THÔ như PG in ra; nil khi cột NULL. Bên
	// gọi đưa qua jsjson.Normalize trước khi phát cho client.
	SkuAttributes []byte
	// CategoryPath luôn non-nil (cột NOT NULL, mặc định mảng rỗng).
	CategoryPath []uuid.UUID
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ViewedAt     time.Time
}

// ViewChoIndex là các cột của catalog.product_view mà search đánh index đọc
// (ProductViewForIndex, search/domain/search-document.ts; worker search-sync
// và search-category-moved của SP4a, spec SP4 §4.5–§4.6). Numeric ở dạng VĂN
// BẢN Postgres in ra (nil = NULL): avg_rating có thể là NaN (NB-108, NB-110)
// mà decimal.Decimal không chứa được; bên gọi tự đổi như Number(new
// Prisma.Decimal(v).toString()). uuid dạng văn bản chữ thường.
type ViewChoIndex struct {
	ID          string
	ShopID      string
	CategoryID  *string
	Name        string
	Status      int32
	Deleted     int32
	MinPrice    *string
	MaxPrice    *string
	AvgRating   *string
	ReviewCount int32
	IsFlashSale bool
	Slug        *string
	Description *string
	// ThumbnailURL, SkuAttributes như View (SkuAttributes là jsonb thô, nil
	// khi NULL).
	ThumbnailURL  *string
	SoldCount     int32
	SkuAttributes []byte
	// CategoryPath luôn non-nil.
	CategoryPath []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// truyVan là phần của catalogdb.Queries mà Reader dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng bản giả không cần Postgres. Cả
// hai method sinh từ db/query/catalog/productview.sql (luật (c)).
type truyVan interface {
	GetProductViewByID(ctx context.Context, id string) (catalogdb.GetProductViewByIDRow, error)
	GetProductViewBySlug(ctx context.Context, slug string) (catalogdb.GetProductViewBySlugRow, error)
}

// Reader đọc catalog.product_view. Dựng một lần ở cmd/api/wire_catalog.go rồi
// truyền cho module cần đọc view.
type Reader struct {
	q  truyVan
	db *pgxpool.Pool // SQL động của FindAllCursor (store_dynamic.go)
}

// NewReader dựng Reader trên pool. cmd/api không import được catalogdb (luật
// internal/ của compiler) nên chỉ truyền pool; Reader tự dựng Queries.
func NewReader(db *pgxpool.Pool) *Reader { return &Reader{q: catalogdb.New(db), db: db} }

// ByID port ProductViewRepository.findById (product-view.repository.ts:68-70).
// id là chuỗi ĐÃ khớp regex UUID của product.controller.ts:32-35 (mọi
// hoa/thường), ép ::text::uuid phía server — không uuid.Parse (spec §11.A).
// Chuỗi khác dạng đó làm PG trả 22P02 và đi lên thành err.
//
// found=false khi không có dòng (pgx.ErrNoRows); err chỉ cho lỗi thật.
func (r *Reader) ByID(ctx context.Context, id string) (v View, found bool, err error) {
	row, err := r.q.GetProductViewByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, fmt.Errorf("product view theo id: %w", err)
	}
	return tuDong(row), true, nil
}

// BySlug port ProductViewRepository.findBySlug (product-view.repository.ts:
// 74-76): so BẰNG, phân biệt hoa thường; slug có UNIQUE index nên nhiều nhất
// một dòng. found và err như ByID.
func (r *Reader) BySlug(ctx context.Context, slug string) (v View, found bool, err error) {
	row, err := r.q.GetProductViewBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, false, nil
	}
	if err != nil {
		return View{}, false, fmt.Errorf("product view theo slug: %w", err)
	}
	// Hai query chọn cùng 25 cột nên hai kiểu dòng sqlc sinh có cùng field:
	// ép kiểu struct, không chép tay lần hai. sqlc đổi một trong hai là lỗi
	// biên dịch ở đây.
	return tuDong(catalogdb.GetProductViewByIDRow(row)), true, nil
}

// tuDong chép dòng sqlc sang View. CategoryPath nil (không xảy ra với cột NOT
// NULL, nhưng không để phụ thuộc codec) thành slice rỗng.
func tuDong(r catalogdb.GetProductViewByIDRow) View {
	path := r.CategoryPath
	if path == nil {
		path = []uuid.UUID{}
	}
	return View{
		ID: r.ID, Name: r.Name, Status: r.Status, Deleted: r.Deleted,
		ShopID: r.ShopID, ShopName: r.ShopName, CategoryID: r.CategoryID,
		MinPrice: r.MinPrice, MaxPrice: r.MaxPrice, TotalStock: r.TotalStock, SkuCount: r.SkuCount,
		AvgRating: r.AvgRating, ReviewCount: r.ReviewCount,
		IsFlashSale: r.IsFlashSale, FlashSalePrice: r.FlashSalePrice, FlashSaleStock: r.FlashSaleStock,
		Slug: r.Slug, Description: r.Description, ThumbnailURL: r.ThumbnailUrl, SoldCount: r.SoldCount,
		SkuAttributes: r.SkuAttributes, CategoryPath: path,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ViewedAt: r.ViewedAt,
	}
}
