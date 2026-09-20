package productview

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

const (
	idDu    = "019ea7e7-736c-753f-a134-600cdf4d7387"
	idNull  = "019ea7e7-736c-753f-a134-600cdf4d7388"
	slugDu  = "ao-thun-nam-600cdf4d7387"
	catGoc  = "019ea7e7-70d7-77b2-9815-aee09d13ccd0"
	catCha  = "019ea7e7-70d7-77b2-9815-aee09d13ccd1"
	catLa   = "019ea7e7-70d7-77b2-9815-aee09d13ccde"
	shopDu  = "019ea7e7-6e96-719b-8d0f-c4849ec277db"
	shopNul = "019ea7e7-6e96-719b-8d0f-c4849ec277dc"
)

// chenHaiView chèn hai dòng catalog.product_view (bảng không có khoá ngoại):
//   - idDu: mọi cột có giá trị; category_path cố ý KHÔNG theo thứ tự tăng dần
//     (gốc → cha, như Nest dựng: ORDER BY depth DESC) để bắt việc sắp lại;
//   - idNull: mọi cột nullable là NULL, category_path theo DEFAULT (mảng rỗng),
//     viewed_at theo DEFAULT.
//
// search_vector là cột GENERATED: không chèn.
func chenHaiView(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.product_view
		(id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, total_stock, sku_count,
		 avg_rating, review_count, is_flash_sale, flash_sale_price, flash_sale_stock, slug, description,
		 thumbnail_url, sold_count, sku_attributes, category_path, created_at, updated_at, viewed_at)
		VALUES ($1, 'Áo thun <b>&</b> nam', 1, 0, $2, 'Trung tâm Đỗ Store', $3, 199000.0000, 1500.5000, 30, 3,
		 4.50, 2, true, 99000.0000, 5, $4, 'Mô tả sản phẩm',
		 'https://cdn.example/t.png', 7, '{"Size": ["M", "S"], "10": ["x"], "he_so": [1.0]}', $5::uuid[],
		 '2026-09-19 09:00:00.205', '2026-09-19 09:00:01', '2026-09-19 09:00:02.6')`,
		idDu, shopDu, catLa, slugDu, []uuid.UUID{uuid.MustParse(catGoc), uuid.MustParse(catCha)}); err != nil {
		t.Fatalf("chèn view đủ cột: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.product_view
		(id, name, status, shop_id, shop_name, created_at, updated_at)
		VALUES ($1, 'Không có gì', 0, $2, 'Shop khác', '2026-09-19 09:00:00', '2026-09-19 09:00:00')`,
		idNull, shopNul); err != nil {
		t.Fatalf("chèn view cột NULL: %v", err)
	}
}

// 25 cột ra đúng giá trị và đúng kiểu qua codec thật của pg.New:
//   - numeric giữ scale của cột (199000.0000) — String() của shopspring cắt số
//     0 cuối thành "199000", "1500.5", "4.5" như Prisma Decimal;
//   - TIMESTAMP(3) không múi giờ đọc ra UTC, giữ mili giây;
//   - jsonb ra đúng văn bản PG in (key ngắn trước, số 1.0 giữ nguyên) — việc
//     chuẩn hoá theo JS là của bên gọi (jsjson.Normalize);
//   - uuid[] giữ thứ tự phần tử.
//
// ByID nhận id thường lẫn HOA (::text::uuid phía server, KS1b mảng detail
// §1 ý 2).
func TestStore_ByID_DuCotVaIDHoa(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	r := NewReader(pool)

	for _, id := range []string{idDu, strings.ToUpper(idDu)} {
		t.Run(id, func(t *testing.T) {
			v, found, err := r.ByID(context.Background(), id)
			if err != nil || !found {
				t.Fatalf("ByID(%q): found=%v err=%v", id, found, err)
			}
			if v.ID.String() != idDu || v.Name != "Áo thun <b>&</b> nam" || v.Status != 1 || v.Deleted != 0 ||
				v.ShopID.String() != shopDu || v.ShopName != "Trung tâm Đỗ Store" ||
				v.CategoryID == nil || v.CategoryID.String() != catLa {
				t.Errorf("cột định danh: %+v", v)
			}
			for ten, c := range map[string]struct {
				got  string
				hopL bool
				want string
			}{
				"min_price":        {v.MinPrice.Decimal.String(), v.MinPrice.Valid, "199000"},
				"max_price":        {v.MaxPrice.Decimal.String(), v.MaxPrice.Valid, "1500.5"},
				"avg_rating":       {v.AvgRating.Decimal.String(), v.AvgRating.Valid, "4.5"},
				"flash_sale_price": {v.FlashSalePrice.Decimal.String(), v.FlashSalePrice.Valid, "99000"},
			} {
				if !c.hopL || c.got != c.want {
					t.Errorf("%s = %q (Valid=%v), muốn %q", ten, c.got, c.hopL, c.want)
				}
			}
			if v.TotalStock != 30 || v.SkuCount != 3 || v.ReviewCount != 2 || !v.IsFlashSale || v.SoldCount != 7 ||
				v.FlashSaleStock == nil || *v.FlashSaleStock != 5 {
				t.Errorf("cột số: %+v", v)
			}
			if v.Slug == nil || *v.Slug != slugDu || v.Description == nil || *v.Description != "Mô tả sản phẩm" ||
				v.ThumbnailURL == nil || *v.ThumbnailURL != "https://cdn.example/t.png" {
				t.Errorf("cột text nullable: slug=%v description=%v thumbnail=%v", v.Slug, v.Description, v.ThumbnailURL)
			}
			if want := `{"10": ["x"], "Size": ["M", "S"], "he_so": [1.0]}`; string(v.SkuAttributes) != want {
				t.Errorf("sku_attributes = %s\nmuốn văn bản PG in: %s", v.SkuAttributes, want)
			}
			if len(v.CategoryPath) != 2 || v.CategoryPath[0].String() != catGoc || v.CategoryPath[1].String() != catCha {
				t.Errorf("category_path = %v, muốn [%s %s] đúng thứ tự", v.CategoryPath, catGoc, catCha)
			}
			for ten, c := range map[string]struct{ got, want time.Time }{
				"created_at": {v.CreatedAt, time.Date(2026, 9, 19, 9, 0, 0, 205_000_000, time.UTC)},
				"updated_at": {v.UpdatedAt, time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC)},
				"viewed_at":  {v.ViewedAt, time.Date(2026, 9, 19, 9, 0, 2, 600_000_000, time.UTC)},
			} {
				if !c.got.Equal(c.want) || c.got.Location() != time.UTC {
					t.Errorf("%s = %v, muốn %v (UTC)", ten, c.got, c.want)
				}
			}
		})
	}
}

// Cột NULL ra nil / Valid=false; category_path rỗng ra slice NON-NIL (DTO in
// [] chứ không null); sku_attributes NULL ra nil (DTO in null).
func TestStore_ByID_CotNull(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	v, found, err := NewReader(pool).ByID(context.Background(), idNull)
	if err != nil || !found {
		t.Fatalf("ByID: found=%v err=%v", found, err)
	}
	if v.CategoryID != nil || v.MinPrice.Valid || v.MaxPrice.Valid || v.AvgRating.Valid || v.FlashSalePrice.Valid ||
		v.FlashSaleStock != nil || v.Slug != nil || v.Description != nil || v.ThumbnailURL != nil || v.SkuAttributes != nil {
		t.Errorf("cột NULL phải ra nil/Valid=false: %+v", v)
	}
	if v.CategoryPath == nil || len(v.CategoryPath) != 0 {
		t.Errorf("category_path = %#v, muốn slice rỗng non-nil", v.CategoryPath)
	}
	if v.Status != 0 || v.Deleted != 0 || v.TotalStock != 0 || v.IsFlashSale || v.ViewedAt.IsZero() {
		t.Errorf("cột có DEFAULT: %+v", v)
	}
}

// BySlug so BẰNG và phân biệt hoa thường (product-view.repository.ts:74-76,
// findUnique({where:{slug}})); dòng slug NULL không khớp chuỗi nào, kể cả "".
func TestStore_BySlug(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	r := NewReader(pool)
	ctx := context.Background()

	v, found, err := r.BySlug(ctx, slugDu)
	if err != nil || !found || v.ID.String() != idDu {
		t.Fatalf("BySlug(%q) = (id %s, %v, %v), muốn id %s", slugDu, v.ID, found, err, idDu)
	}
	for _, slug := range []string{strings.ToUpper(slugDu), slugDu + " ", "", "khong-co", idDu, "{" + idDu + "}"} {
		if v, found, err := r.BySlug(ctx, slug); found || err != nil {
			t.Errorf("BySlug(%q) = (id %s, %v, %v), muốn không có dòng", slug, v.ID, found, err)
		}
	}
}

// Không có dòng ⇒ found=false, err=nil. Chuỗi không phải UUID là lỗi của bên
// gọi (hợp đồng: chỉ truyền chuỗi đã khớp regex UUID): PG trả 22P02, đi lên
// nguyên để thành 500 chứ không bị nuốt thành "không tìm thấy".
func TestStore_ByID_KhongCoDongVaIDRac(t *testing.T) {
	pool := poolTrang(t)
	chenHaiView(t, pool)
	r := NewReader(pool)
	ctx := context.Background()

	if v, found, err := r.ByID(ctx, uuid.NewString()); found || err != nil {
		t.Errorf("ByID(uuid lạ) = (id %s, %v, %v), muốn không có dòng", v.ID, found, err)
	}
	_, found, err := r.ByID(ctx, "abc")
	var pgErr *pgconn.PgError
	if found || !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
		t.Errorf("ByID(\"abc\") = (found=%v, %v), muốn PgError 22P02", found, err)
	}
}
