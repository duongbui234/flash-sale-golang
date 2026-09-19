package productimage

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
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

// chenSanPham chèn một sản phẩm kèm shop và user chủ (FK products.shop_id →
// catalog.shops, shops.owner_id → iam.users; slug và email UNIQUE).
func chenSanPham(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status, deleted int32) {
	t.Helper()
	ctx := context.Background()
	chu, shop := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO iam.users (id, email, password, updated_at)
		VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`, chu, chu.String()+"@anh.test"); err != nil {
		t.Fatalf("chèn user chủ: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.shops (id, owner_id, name, updated_at)
		VALUES ($1, $2, 'Shop ảnh', '2026-09-19 09:00:00')`, shop, chu); err != nil {
		t.Fatalf("chèn shop: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, updated_at)
		VALUES ($1, $2, 'Sản phẩm ảnh', $3, $4, $5, '2026-09-19 09:00:00')`, id, shop, "sp-"+id.String(), status, deleted); err != nil {
		t.Fatalf("chèn sản phẩm: %v", err)
	}
}

// chenAnh chèn một ảnh; alt nil ⇒ NULL. created_at là literal TIMESTAMP(3).
func chenAnh(t *testing.T, pool *pgxpool.Pool, id, sp uuid.UUID, url string, alt *string, pos int32, main bool, taoLuc string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO catalog.product_images
		(id, product_id, url, alt, "position", is_main, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::timestamp, '2026-09-19 10:00:00.5')`,
		id, sp, url, alt, pos, main, taoLuc); err != nil {
		t.Fatalf("chèn ảnh: %v", err)
	}
}

// Nhánh 200 trên PG thật (spec SP1 §11.A; KS1b mảng images, bản sửa C1):
//   - Q1 lọc deleted = 0 và KHÔNG xét status: sản phẩm status=0 vẫn 200;
//   - Q2 ORDER BY position ASC, created_at ASC: ảnh chèn lệch thứ tự vật lý
//     (position 1 trước, hai ảnh position 0 chèn ngược created_at) vẫn ra
//     đúng thứ tự; ảnh của sản phẩm khác không lọt vào;
//   - id đi dạng text để PG uuid_in quyết định — HOA, {…}, 32 hex liền,
//     nhóm 4 đều hợp lệ như Nest (C5).
func TestStore_List_200ThuTuVaDangID(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	sp := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7387")
	chenSanPham(t, pool, sp, 0, 0)
	khac := uuid.New()
	chenSanPham(t, pool, khac, 1, 0)

	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	chenAnh(t, pool, a, sp, "https://cdn.example/a.png", ptr("A"), 1, false, "2026-09-19 09:00:00.100")
	chenAnh(t, pool, b, sp, "https://cdn.example/b.png?x=<b>&y=1", nil, 0, false, "2026-09-19 09:00:00.300")
	chenAnh(t, pool, d, sp, "https://cdn.example/d.png", ptr("D"), 2, false, "2026-09-19 09:00:00")
	chenAnh(t, pool, c, sp, "https://cdn.example/c.png", ptr("C"), 0, true, "2026-09-19 09:00:00.200")
	chenAnh(t, pool, uuid.New(), khac, "https://cdn.example/khac.png", nil, 0, true, "2026-09-19 08:00:00")

	s := sp.String()
	hex := strings.ReplaceAll(s, "-", "")
	for _, tc := range []struct{ ten, id string }{
		{"thuong", s},
		{"HOA", strings.ToUpper(s)},
		{"ngoac-nhon", "{" + s + "}"},
		{"hex32-lien", hex},
		{"nhom-4", hex[0:4] + "-" + hex[4:8] + "-" + hex[8:12] + "-" + hex[12:16] + "-" + hex[16:20] + "-" + hex[20:24] + "-" + hex[24:28] + "-" + hex[28:32]},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			imgs, err := svc.List(context.Background(), tc.id)
			if err != nil {
				t.Fatalf("List(%q): %v", tc.id, err)
			}
			var got []uuid.UUID
			for _, im := range imgs {
				got = append(got, im.ID)
			}
			if want := []uuid.UUID{c, b, a, d}; !slices.Equal(got, want) {
				t.Errorf("List(%q) = %v, muốn %v (position ASC, created_at ASC)", tc.id, got, want)
			}
		})
	}

	imgs, err := svc.List(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"` + b.String() + `","productId":"019ea7e7-736c-753f-a134-600cdf4d7387",` +
		`"url":"https://cdn.example/b.png?x=<b>&y=1","alt":null,"position":0,"isMain":false,` +
		`"createdAt":"2026-09-19T09:00:00.300Z","updatedAt":"2026-09-19T10:00:00.500Z"}`
	if got := jsonNest(t, imgs[1]); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
	if got := jsonNest(t, imgs[3]); !strings.Contains(got, `"createdAt":"2026-09-19T09:00:00.000Z"`) {
		t.Errorf("DTO mili giây .000: %s", got)
	}
}

// Sản phẩm còn sống mà không ảnh ⇒ 200 với data [] (không phải null).
func TestStore_List_KhongAnh_MangRong(t *testing.T) {
	pool := poolTrang(t)
	sp := uuid.New()
	chenSanPham(t, pool, sp, 1, 0)
	imgs, err := newService(catalogdb.New(pool)).List(context.Background(), sp.String())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := jsonNest(t, imgs); got != "[]" {
		t.Errorf("List không ảnh = %s, muốn []", got)
	}
}

// Không có dòng id + deleted = 0 ⇒ 404 nguyên văn: deleted 1 và 2 (so BẰNG 0,
// có ảnh vẫn 404), uuid không tồn tại, nil uuid. id PG không nhận ("abc", "a/b"
// sau decode, "urn:uuid:…", khoảng trắng đầu/cuối) ⇒ 22P02 ⇒ 500; NUL (%00
// sau decode) ⇒ 22021 ⇒ 500 — Nest cũng 500 (KS1b mảng images §2, C5).
func TestStore_List_404Va500(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	var daXoa []string
	for _, del := range []int32{1, 2} {
		id := uuid.New()
		chenSanPham(t, pool, id, 1, del)
		chenAnh(t, pool, uuid.New(), id, "https://cdn.example/x.png", nil, 0, true, "2026-09-19 09:00:00")
		daXoa = append(daXoa, id.String())
	}
	for _, id := range append(daXoa, uuid.NewString(), "00000000-0000-0000-0000-000000000000") {
		_, err := svc.List(context.Background(), id)
		if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
			t.Errorf("List(%q): err=%v ⇒ %d %q, muốn 404", id, err, status, msg)
		}
	}
	for _, tc := range []struct{ id, ma string }{
		{"abc", "22P02"},
		{"a/b", "22P02"},
		{"urn:uuid:" + uuid.NewString(), "22P02"},
		{" " + uuid.NewString(), "22P02"},
		{uuid.NewString() + " ", "22P02"},
		{"\x00", "22021"},
	} {
		_, err := svc.List(context.Background(), tc.id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != tc.ma {
			t.Errorf("List(%q): err=%v, muốn PgError %s", tc.id, err, tc.ma)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("List(%q): %d %q, muốn 500", tc.id, status, msg)
		}
	}
}
