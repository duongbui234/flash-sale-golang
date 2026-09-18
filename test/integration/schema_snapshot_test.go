package integration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// db/schema.sql là input của sqlc VÀ (từ R-42) là thứ job CI `integration`
// nạp thẳng vào Postgres trắng để dựng schema. Hai vai trò đó chỉ đúng khi
// file TỰ ĐỦ: mọi object nó tham chiếu phải được định nghĩa ngay trong nó.
//
// Trước R-42, pg_dump chỉ dump 6 schema nghiệp vụ. Schema `public` — nơi có
// extension unaccent và hàm plpgsql uuid_generate_v7() mà 34 cột dùng làm
// DEFAULT — bị bỏ ngoài. Hệ quả kép: file không nạp được vào DB trắng, và
// drift gate mù hoàn toàn với mọi thay đổi ở `public`.

const schemaSQLPath = "../../db/schema.sql"

func docSchemaSQL(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(schemaSQLPath)
	if err != nil {
		t.Fatalf("db/schema.sql phải tồn tại (đã commit) nhưng đọc lỗi: %v", err)
	}
	return string(raw)
}

// Đỏ khi: bỏ `-n public -e unaccent` khỏi pg_dump trong
// scripts/schema-snapshot.sh rồi sinh lại. Không cần database — chạy cả ở
// -short, tức là cả trên CI job `unit`.
func TestSchemaSQL_CoDuPhuThuocSchemaPublic(t *testing.T) {
	s := docSchemaSQL(t)
	for _, can := range []string{
		// catalog.immutable_unaccent() gọi unaccent('public.unaccent', ...) —
		// không có extension thì CREATE FUNCTION đó lỗi ngay lúc nạp.
		"CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;",
		// DEFAULT của 34 cột uuid.
		"CREATE FUNCTION public.uuid_generate_v7() RETURNS uuid",
	} {
		if !strings.Contains(s, can) {
			t.Errorf("db/schema.sql thiếu %q — file không tự đủ và drift gate mù với schema public", can)
		}
	}
}

var dongPhuThuocMoiTruongRx = regexp.MustCompile(`(?m)^(-- Dumped (from database|by pg_dump) version .*|CREATE SCHEMA public;)$`)

// Đỏ khi: bỏ các pattern lọc tương ứng trong awk của
// scripts/schema-snapshot.sh.
//
//   - "-- Dumped from/by ... version X": chứa phiên bản minor của Postgres
//     (vd "16.15 (Debian 16.15-1.pgdg13+2)"). Giữ lại thì drift gate ĐỎ GIẢ
//     khi image postgres đổi bản dù schema không đổi.
//   - "CREATE SCHEMA public;": mọi database trắng đều đã có schema public,
//     nên dòng này làm việc nạp file lỗi "schema "public" already exists".
func TestSchemaSQL_KhongCoDongPhuThuocMoiTruong(t *testing.T) {
	if ms := dongPhuThuocMoiTruongRx.FindAllString(docSchemaSQL(t), -1); len(ms) > 0 {
		t.Errorf("db/schema.sql còn %d dòng phụ thuộc môi trường: %q", len(ms), ms)
	}
}

// Đỏ khi: db/schema.sql tham chiếu một object không được định nghĩa trong
// chính nó (thiếu -n public / -e unaccent), hoặc còn dòng CREATE SCHEMA
// public. Đây là định nghĩa trực tiếp của "tự đủ": nạp vào một database
// trắng với ON_ERROR_STOP và mọi thứ phải chạy.
func TestSchemaSQL_NapDuocVaoDatabaseTrang(t *testing.T) {
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	// DIRECT_URL (Postgres thật, cổng 5432), KHÔNG phải DATABASE_URL: PgBouncer
	// chỉ biết các database khai trong cấu hình của nó, nên không nối được vào
	// database vừa tạo.
	url := os.Getenv("DIRECT_URL")
	if url == "" {
		t.Fatal("DIRECT_URL chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("nối Postgres: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })

	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	ten := "schema_selftest_" + hex.EncodeToString(b)
	// template0: database hoàn toàn trắng — template1 có thể đã bị ai đó cài
	// extension, làm test pass nhờ may mắn.
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ten+" TEMPLATE template0"); err != nil {
		t.Fatalf("tạo database thử: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+ten+" WITH (FORCE)"); err != nil {
			t.Errorf("dọn database thử %s: %v", ten, err)
		}
	})

	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse DIRECT_URL: %v", err)
	}
	cfg.Database = ten
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("nối database thử: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	// Không tham số ⇒ pgx dùng simple protocol ⇒ chạy được nhiều câu lệnh
	// trong một lần gửi, dừng ở lỗi đầu tiên — tương đương psql ON_ERROR_STOP.
	if _, err := conn.Exec(ctx, docSchemaSQL(t)); err != nil {
		t.Fatalf("nạp db/schema.sql vào database trắng lỗi — file không tự đủ: %v", err)
	}

	var id string
	if err := conn.QueryRow(ctx, "SELECT public.uuid_generate_v7()::text").Scan(&id); err != nil {
		t.Fatalf("gọi public.uuid_generate_v7(): %v", err)
	}
	// Ký tự thứ 15 (sau "xxxxxxxx-xxxx-") là nibble version của UUID.
	if len(id) != 36 || id[14] != '7' {
		t.Errorf("uuid_generate_v7() = %q, muốn UUID version 7", id)
	}

	var bo string
	if err := conn.QueryRow(ctx, "SELECT catalog.immutable_unaccent('Điện thoại')").Scan(&bo); err != nil {
		t.Fatalf("gọi catalog.immutable_unaccent(): %v", err)
	}
	if bo != "Dien thoai" {
		t.Errorf("immutable_unaccent('Điện thoại') = %q, muốn %q", bo, "Dien thoai")
	}
}
