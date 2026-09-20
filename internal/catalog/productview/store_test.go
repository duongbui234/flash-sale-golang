package productview

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// truyVanGia thay catalogdb.Queries: trả dong/err cho cả hai query và ghi lại
// tham số nhận được (idNhan cho ByID, slugNhan cho BySlug).
type truyVanGia struct {
	dong     catalogdb.GetProductViewByIDRow
	err      error
	idNhan   *string
	slugNhan *string
}

func (g truyVanGia) GetProductViewByID(_ context.Context, id string) (catalogdb.GetProductViewByIDRow, error) {
	if g.idNhan != nil {
		*g.idNhan = id
	}
	return g.dong, g.err
}

func (g truyVanGia) GetProductViewBySlug(_ context.Context, slug string) (catalogdb.GetProductViewBySlugRow, error) {
	if g.slugNhan != nil {
		*g.slugNhan = slug
	}
	return catalogdb.GetProductViewBySlugRow(g.dong), g.err
}

func ptr[T any](v T) *T { return &v }

// dongDu là một dòng mà MỌI cột đều khác giá trị zero của Go, để test bắt được
// field bị quên khi chép sang View.
func dongDu() catalogdb.GetProductViewByIDRow {
	gia := func(s string) decimal.NullDecimal {
		return decimal.NullDecimal{Decimal: decimal.RequireFromString(s), Valid: true}
	}
	return catalogdb.GetProductViewByIDRow{
		ID:             uuid.MustParse("5b1b0000-0000-7000-8000-000000000205"),
		Name:           "Áo <b>&</b> thun",
		Status:         1,
		Deleted:        2,
		ShopID:         uuid.MustParse("5b1b0000-0000-7000-8000-000000000104"),
		ShopName:       "Seed Store",
		CategoryID:     ptr(uuid.MustParse("5b1b0000-0000-7000-8000-000000000406")),
		MinPrice:       gia("199000.0000"),
		MaxPrice:       gia("1500.5000"),
		TotalStock:     30,
		SkuCount:       3,
		AvgRating:      gia("4.50"),
		ReviewCount:    2,
		IsFlashSale:    true,
		FlashSalePrice: gia("99000.0000"),
		FlashSaleStock: ptr(int32(5)),
		Slug:           ptr("ao-thun-000000000205"),
		Description:    ptr("mô tả"),
		ThumbnailUrl:   ptr("https://cdn.example/t.png"),
		SoldCount:      7,
		SkuAttributes:  []byte(`{"10": ["x"], "Size": ["M"]}`),
		CategoryPath:   []uuid.UUID{uuid.MustParse("5b1b0000-0000-7000-8000-000000000401")},
		CreatedAt:      time.Date(2026, 9, 19, 9, 0, 0, 205_000_000, time.UTC),
		UpdatedAt:      time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
		ViewedAt:       time.Date(2026, 9, 19, 9, 0, 2, 600_000_000, time.UTC),
	}
}

// Dòng sqlc → View: đủ 25 field, đúng thứ tự model Prisma, không field nào bị
// quên (so tên và thứ tự field với dòng sqlc bằng reflect; tên chỉ khác ở
// ThumbnailUrl → ThumbnailURL). id đi NGUYÊN tới query (không uuid.Parse, giữ
// chữ HOA — spec §11.A).
func TestReader_ByID_DongSangViewDu25Field(t *testing.T) {
	var id string
	r := &Reader{q: truyVanGia{dong: dongDu(), idNhan: &id}}
	v, found, err := r.ByID(context.Background(), "5B1B0000-0000-7000-8000-000000000205")
	if err != nil || !found {
		t.Fatalf("ByID: found=%v err=%v", found, err)
	}
	if id != "5B1B0000-0000-7000-8000-000000000205" {
		t.Errorf("query nhận id %q, muốn nguyên chuỗi bên gọi truyền", id)
	}

	dong := reflect.ValueOf(dongDu())
	got := reflect.ValueOf(v)
	if got.NumField() != 25 || dong.NumField() != 25 {
		t.Fatalf("View có %d field, dòng sqlc có %d; muốn 25 và 25", got.NumField(), dong.NumField())
	}
	for i := range got.NumField() {
		ten, tenDong := got.Type().Field(i).Name, dong.Type().Field(i).Name
		if tenDong == "ThumbnailUrl" {
			tenDong = "ThumbnailURL"
		}
		if ten != tenDong {
			t.Errorf("field %d của View là %s, của dòng sqlc là %s — lệch thứ tự model Prisma", i, ten, tenDong)
		}
		if got.Field(i).IsZero() {
			t.Errorf("View.%s là giá trị zero — quên chép từ dòng sqlc?", ten)
		}
		if !reflect.DeepEqual(got.Field(i).Interface(), dong.Field(i).Interface()) {
			t.Errorf("View.%s = %v, muốn %v", ten, got.Field(i).Interface(), dong.Field(i).Interface())
		}
	}
}

// BySlug đi qua query slug với cùng phép chép; slug đi NGUYÊN (so bằng, phân
// biệt hoa thường là việc của PG).
func TestReader_BySlug_DungQuerySlug(t *testing.T) {
	var id, slug string
	r := &Reader{q: truyVanGia{dong: dongDu(), idNhan: &id, slugNhan: &slug}}
	v, found, err := r.BySlug(context.Background(), "Ao-Thun-000000000205")
	if err != nil || !found {
		t.Fatalf("BySlug: found=%v err=%v", found, err)
	}
	if slug != "Ao-Thun-000000000205" || id != "" {
		t.Errorf("query slug nhận %q, query id nhận %q; muốn chỉ query slug được gọi, nguyên chuỗi", slug, id)
	}
	if want := tuDong(dongDu()); !reflect.DeepEqual(v, want) {
		t.Errorf("BySlug = %+v\nmuốn %+v", v, want)
	}
}

// Không có dòng ⇒ found=false, err=nil: "không tìm thấy" là một kết quả, bên
// gọi (catalog/product) tự quyết định 404. Lỗi khác đi lên nguyên (bọc %w).
func TestReader_KhongCoDongVaLoi(t *testing.T) {
	ctx := context.Background()
	r := &Reader{q: truyVanGia{err: pgx.ErrNoRows}}
	if v, found, err := r.ByID(ctx, uuid.NewString()); found || err != nil || !reflect.DeepEqual(v, View{}) {
		t.Errorf("ByID không có dòng = (%+v, %v, %v), muốn (View{}, false, nil)", v, found, err)
	}
	if v, found, err := r.BySlug(ctx, "khong-co"); found || err != nil || !reflect.DeepEqual(v, View{}) {
		t.Errorf("BySlug không có dòng = (%+v, %v, %v), muốn (View{}, false, nil)", v, found, err)
	}

	loi := errors.New("pool sập")
	r = &Reader{q: truyVanGia{err: loi}}
	if _, found, err := r.ByID(ctx, uuid.NewString()); found || !errors.Is(err, loi) {
		t.Errorf("ByID lỗi = (found=%v, %v), muốn (false, bọc %v)", found, err, loi)
	}
	if _, found, err := r.BySlug(ctx, "x"); found || !errors.Is(err, loi) {
		t.Errorf("BySlug lỗi = (found=%v, %v), muốn (false, bọc %v)", found, err, loi)
	}
}

// CategoryPath luôn non-nil (DTO in [] chứ không null), SkuAttributes NULL giữ
// nil (DTO in null).
func TestReader_CategoryPathNonNil_SkuAttributesNilGiuNil(t *testing.T) {
	dong := dongDu()
	dong.CategoryPath, dong.SkuAttributes = nil, nil
	v, _, err := (&Reader{q: truyVanGia{dong: dong}}).ByID(context.Background(), dong.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if v.CategoryPath == nil || len(v.CategoryPath) != 0 {
		t.Errorf("CategoryPath = %#v, muốn slice rỗng non-nil", v.CategoryPath)
	}
	if v.SkuAttributes != nil {
		t.Errorf("SkuAttributes = %q, muốn nil", v.SkuAttributes)
	}
}
