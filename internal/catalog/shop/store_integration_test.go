package shop

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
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

// chenShop chèn một shop kèm user chủ (FK owner_id → iam.users, UNIQUE).
// desc/logo nil ⇒ NULL.
func chenShop(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status, deleted int32, desc, logo *string) {
	t.Helper()
	ctx := context.Background()
	chu := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO iam.users (id, email, password, updated_at)
		VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`, chu, chu.String()+"@shop.test"); err != nil {
		t.Fatalf("chèn user chủ: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.shops
		(id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at)
		VALUES ($1, $2, 'Shop <b>&</b> Việt', $3, $4, $5, $6, '2026-09-19 09:00:00', '2026-09-19 09:00:01.23')`,
		id, chu, desc, logo, status, deleted); err != nil {
		t.Fatalf("chèn shop: %v", err)
	}
}

// Nhánh 200 trên PG thật (spec SP1 §11.A; KS1b mảng shops, bản sửa C2): lọc
// status = 1 và KHÔNG lọc deleted; id đi dạng text để PG uuid_in quyết định —
// HOA, {…}, 32 hex liền, nhóm 4 đều hợp lệ như Nest (C3). description NULL,
// logo_url có giá trị, mili giây .000 ra đúng DTO.
func TestStore_GetPublic_200VaDangID(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	id := uuid.MustParse("019ea7e7-6e96-719b-8d0f-c4849ec277db")
	chenShop(t, pool, id, 1, 1, nil, ptr("https://cdn.example/logo.png"))

	s := id.String()
	hex := strings.ReplaceAll(s, "-", "")
	for _, tc := range []struct{ ten, id string }{
		{"thuong", s},
		{"HOA", strings.ToUpper(s)},
		{"ngoac-nhon", "{" + s + "}"},
		{"hex32-lien", hex},
		{"nhom-4", hex[0:4] + "-" + hex[4:8] + "-" + hex[8:12] + "-" + hex[12:16] + "-" + hex[16:20] + "-" + hex[20:24] + "-" + hex[24:28] + "-" + hex[28:32]},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			got, err := svc.GetPublic(context.Background(), tc.id)
			if err != nil {
				t.Fatalf("GetPublic(%q): %v", tc.id, err)
			}
			if got.ID != id || got.Deleted != 1 {
				t.Errorf("GetPublic(%q) = id %s deleted %d, muốn %s deleted 1", tc.id, got.ID, got.Deleted, id)
			}
		})
	}

	got, err := svc.GetPublic(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"019ea7e7-6e96-719b-8d0f-c4849ec277db","ownerId":"` + got.OwnerID.String() + `","name":"Shop <b>&</b> Việt",` +
		`"description":null,"logoUrl":"https://cdn.example/logo.png","status":1,"deleted":1,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:01.230Z"}`
	if b := jsonNest(t, got); b != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", b, want)
	}
}

// Không có dòng id + status = 1 ⇒ 404 nguyên văn: status 0, -1, 2 (có dòng
// nhưng bị lọc), uuid không tồn tại, nil uuid. id PG không nhận ("abc",
// "admin", "urn:uuid:…", khoảng trắng đầu/cuối) ⇒ 22P02 ⇒ 500; NUL (%00 sau
// decode) ⇒ 22021 ⇒ 500 — Nest cũng 500 (KS1b mảng shops §3.2, §7).
func TestStore_GetPublic_404Va500(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	var locMat []string
	for _, st := range []int32{0, -1, 2} {
		id := uuid.New()
		chenShop(t, pool, id, st, 0, ptr("mô tả"), nil)
		locMat = append(locMat, id.String())
	}
	for _, id := range append(locMat, uuid.NewString(), "00000000-0000-0000-0000-000000000000") {
		_, err := svc.GetPublic(context.Background(), id)
		if status, msg := httpx.StatusFor(err); status != 404 || msg != "Shop không tồn tại hoặc đã ngừng hoạt động" {
			t.Errorf("GetPublic(%q): err=%v ⇒ %d %q, muốn 404", id, err, status, msg)
		}
	}
	for _, tc := range []struct{ id, ma string }{
		{"abc", "22P02"},
		{"admin", "22P02"},
		{"urn:uuid:" + uuid.NewString(), "22P02"},
		{" " + uuid.NewString(), "22P02"},
		{uuid.NewString() + " ", "22P02"},
		{"\x00", "22021"},
	} {
		_, err := svc.GetPublic(context.Background(), tc.id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != tc.ma {
			t.Errorf("GetPublic(%q): err=%v, muốn PgError %s", tc.id, err, tc.ma)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("GetPublic(%q): %d %q, muốn 500", tc.id, status, msg)
		}
	}
}
