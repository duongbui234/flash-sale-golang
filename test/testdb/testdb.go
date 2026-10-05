// Package testdb dựng database Postgres TRẮNG cho integration test: mỗi test
// một database riêng (hậu tố ngẫu nhiên) trên Postgres thật, nạp
// db/schema.sql, tự xoá khi test xong.
//
// Dời từ test/integration/schema_snapshot_test.go (spec SP1 §10.1 ý 3) để
// store_integration_test.go của module và golden-fixture ở cmd/api dùng
// chung. File không phải _test.go nhưng chỉ file test import package này.
//
// Chỉ phụ thuộc pgx: test/arch cấm package ngoài platform import platformdb
// (ADR-004 §5 luật 8) và cấm mọi package ngoài allowlist import
// platform/mirror (spec SP1 §4.3).
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jackc/pgx/v5"
)

// DB là một database trắng trên Postgres thật.
type DB struct {
	// Ten là tên database: schema_selftest_<12 ký tự hex>.
	Ten string
	// URL là DIRECT_URL trỏ vào database này — để dựng pgxpool (pg.New) cho
	// router thật.
	URL string
	// Conn là connection tới database này, đóng tự động khi test xong.
	Conn *pgx.Conn
}

// TaoDatabaseTrang tạo một database HOÀN TOÀN trắng (template0) trên Postgres
// thật, tự xoá khi test kết thúc. Skip khi -short, Fatal khi thiếu DIRECT_URL.
//
// Giới hạn đã biết: khi `go test` bị giết giữa chừng (-timeout, Ctrl-C),
// t.Cleanup không chạy nên database schema_selftest_* sót lại. CI không bị
// (runner mới mỗi lần); trên Postgres dev dùng chung thì dọn tay:
// `SELECT 'DROP DATABASE ' || datname || ';' FROM pg_database WHERE datname LIKE 'schema_selftest_%'`.
func TaoDatabaseTrang(t testing.TB) *DB {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	// DIRECT_URL (Postgres thật, cổng 5432), KHÔNG phải DATABASE_URL: PgBouncer
	// chỉ biết các database khai trong cấu hình của nó, nên không nối được vào
	// database vừa tạo.
	goc := os.Getenv("DIRECT_URL")
	if goc == "" {
		t.Fatal("DIRECT_URL chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, goc)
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

	u, err := url.Parse(goc)
	if err != nil {
		t.Fatalf("parse DIRECT_URL: %v", err)
	}
	u.Path = "/" + ten
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatalf("nối database thử: %v", err)
	}
	// Đăng ký SAU cleanup DROP ⇒ chạy TRƯỚC nó (LIFO): đóng connection rồi mới
	// xoá database. Pool nào mở vào URL cũng phải đóng trước (Cleanup đăng ký
	// sau lệnh gọi này); DROP ... WITH (FORCE) cắt nốt connection còn sót.
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return &DB{Ten: ten, URL: u.String(), Conn: conn}
}

// NapSchema nạp một file SQL do pg_dump sinh ra, giống bước "Nạp db/schema.sql"
// của job CI integration.
//
// check_function_bodies=off: đúng điều pg_dump tự đặt ở đầu dump (awk của
// scripts/schema-snapshot.sh đã bỏ dòng SET đó). CI đặt cùng giá trị qua
// PGOPTIONS ở bước nạp.
//
// Không tham số ⇒ pgx dùng simple protocol ⇒ chạy được nhiều câu lệnh trong
// một lần gửi, dừng ở lỗi đầu tiên — tương đương psql ON_ERROR_STOP.
func NapSchema(ctx context.Context, conn *pgx.Conn, sql string) error {
	if _, err := conn.Exec(ctx, "SET check_function_bodies = off"); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, sql)
	return err
}

// DuongDanSchemaSQL trả đường dẫn tuyệt đối tới db/schema.sql của repo. Dùng
// runtime.Caller vì package này được import từ nhiều thư mục, mỗi nơi một
// working directory khi `go test` chạy.
func DuongDanSchemaSQL() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("testdb: không xác định được vị trí package")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "db", "schema.sql")
}

// DuongDanSeed trả đường dẫn tuyệt đối tới test/testdb/seed/<ten>: seed của
// database test (hợp đồng lát 2a §2 Task 8; spec SP2 A50), ví dụ rbac.sql
// dump chỉ đọc iam.permissions và iam.role_permissions của dev bằng
// scripts/dump-fixture.sh. Không đặt ở test/golden/fixtures/:
// golden.KiemThuMucFixture chỉ nhận file <12 hex>.sql ở đó.
func DuongDanSeed(ten string) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("testdb: không xác định được vị trí package")
	}
	return filepath.Join(filepath.Dir(file), "seed", ten)
}

// NapSeed nạp test/testdb/seed/<ten> vào db bằng NapSchema (SQL thuần, nhiều
// câu một lần gửi, dừng ở lỗi đầu tiên). Fatal khi ten không phải tên file
// trơn (rỗng, có dấu phân cách, "." hay ".."), khi đọc lỗi hay nạp lỗi.
//
// Seed nạp trên db.Conn: câu SET trong seed (dump-fixture.sh mở đầu bằng
// `SET search_path = public;`) chỉ đổi phiên đó, không đổi pool mở sau.
func NapSeed(t testing.TB, db *DB, ten string) {
	t.Helper()
	if ten == "" || ten == "." || ten == ".." || filepath.Base(ten) != ten {
		t.Fatalf("NapSeed: tên seed %q không phải tên file trong test/testdb/seed", ten)
	}
	raw, err := os.ReadFile(DuongDanSeed(ten))
	if err != nil {
		t.Fatalf("đọc seed %s: %v", ten, err)
	}
	if err := NapSchema(context.Background(), db.Conn, string(raw)); err != nil {
		t.Fatalf("nạp seed %s vào %s: %v", ten, db.Ten, err)
	}
}

// TaoDatabaseCoSchema = TaoDatabaseTrang + nạp db/schema.sql của repo: một
// database có đủ schema mà không có dòng dữ liệu nào.
func TaoDatabaseCoSchema(t testing.TB) *DB {
	t.Helper()
	db := TaoDatabaseTrang(t)
	raw, err := os.ReadFile(DuongDanSchemaSQL())
	if err != nil {
		t.Fatalf("đọc db/schema.sql: %v", err)
	}
	if err := NapSchema(context.Background(), db.Conn, string(raw)); err != nil {
		t.Fatalf("nạp db/schema.sql vào %s: %v", db.Ten, err)
	}
	return db
}
