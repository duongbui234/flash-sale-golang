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

// Đỏ khi: bỏ `-n public` hoặc `-e '*'` khỏi pg_dump trong
// scripts/schema-snapshot.sh rồi sinh lại. Không cần database — chạy cả ở
// -short, tức là cả trên CI job `unit`.
func TestSchemaSQL_CoDuPhuThuocSchemaPublic(t *testing.T) {
	s := docSchemaSQL(t)
	for _, can := range []string{
		// catalog.immutable_unaccent() gọi unaccent('public.unaccent', ...).
		// Thiếu extension thì việc nạp đỏ ở CREATE TABLE catalog.product_view
		// (cột GENERATED inline immutable_unaccent), không phải ở CREATE
		// FUNCTION — loader đặt check_function_bodies=off.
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

// Đỏ khi: bỏ `-T public._prisma_migrations` khỏi pg_dump rồi sinh lại. Bảng
// đó là sổ sách nội bộ của Prisma; lọt vào schema.sql thì sqlc sinh thêm một
// model thừa và job CI integration tạo một bảng rỗng vô nghĩa — trong khi
// bốn test còn lại vẫn xanh (review R-42 đã chứng minh bằng mutant).
func TestSchemaSQL_KhongChuaSoSachPrisma(t *testing.T) {
	if strings.Contains(docSchemaSQL(t), "_prisma_migrations") {
		t.Error("db/schema.sql chứa _prisma_migrations — thiếu cờ `-T public._prisma_migrations` trong scripts/schema-snapshot.sh?")
	}
}

// taoDatabaseTrang tạo một database HOÀN TOÀN trắng (template0) trên Postgres
// thật, tự xoá khi test kết thúc, và trả về connection tới nó.
//
// Giới hạn đã biết: khi `go test` bị giết giữa chừng (-timeout, Ctrl-C),
// t.Cleanup không chạy nên database schema_selftest_* sót lại. CI không bị
// (runner mới mỗi lần); trên Postgres dev dùng chung thì dọn tay:
// `SELECT 'DROP DATABASE ' || datname || ';' FROM pg_database WHERE datname LIKE 'schema_selftest_%'`.
func taoDatabaseTrang(t *testing.T) *pgx.Conn {
	t.Helper()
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
	// Đăng ký SAU cleanup DROP ⇒ chạy TRƯỚC nó (LIFO): đóng connection rồi mới
	// xoá database.
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return conn
}

// napSchema nạp một file SQL do pg_dump sinh ra, giống bước "Nạp db/schema.sql"
// của job CI integration.
//
// check_function_bodies=off: đúng điều pg_dump tự đặt ở đầu dump (awk của
// scripts/schema-snapshot.sh đã bỏ dòng SET đó). CI đặt cùng giá trị qua
// PGOPTIONS ở bước nạp.
//
// Không tham số ⇒ pgx dùng simple protocol ⇒ chạy được nhiều câu lệnh trong
// một lần gửi, dừng ở lỗi đầu tiên — tương đương psql ON_ERROR_STOP.
func napSchema(ctx context.Context, conn *pgx.Conn, sql string) error {
	if _, err := conn.Exec(ctx, "SET check_function_bodies = off"); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, sql)
	return err
}

// Đỏ khi: loader nạp schema với check_function_bodies=on (mặc định của server).
// pg_dump mặc định xếp hàm trước bảng; chỉ hàm có dependency được ghi
// nhận vào bảng (kiểu trả về/tham số là rowtype của bảng, thân BEGIN ATOMIC)
// mới bị đẩy ra sau. Thân `AS $$…$$` là chuỗi, không tạo dependency.
// pg_dump cũng tự thêm `SET check_function_bodies = false;` ở đầu dump.
// Nhưng awk trong scripts/schema-snapshot.sh bỏ mọi dòng `^SET `, nên loader
// phải tự đặt lại. Thiếu nó, một hàm LANGUAGE sql đọc bảng (hợp lệ hoàn toàn)
// làm việc nạp đỏ với "relation does not exist" dù dump trung thực.
func TestNapSchema_ChapNhanHamThamChieuBangKhaiBaoSau(t *testing.T) {
	ctx := context.Background()
	conn := taoDatabaseTrang(t)
	// Tự dựng điều kiện RED thay vì dựa vào mặc định của môi trường: nếu shell
	// có sẵn PGOPTIONS='-c check_function_bodies=off' (vd vừa chép lệnh nạp của
	// CI) hay role/database đặt sẵn giá trị đó, một napSchema quên SET vẫn xanh
	// giả. Review R-42 đã chứng minh bằng mutant.
	if _, err := conn.Exec(ctx, "SET check_function_bodies = on"); err != nil {
		t.Fatalf("đặt tiền điều kiện: %v", err)
	}
	// Hàm trước, bảng sau: thứ tự pg_dump sinh cho hàm có thân `AS $$…$$` (chuỗi,
	// không tạo dependency) — xem comment của napSchema.
	const sql = `CREATE FUNCTION public.dem_t() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT count(*) FROM public.t $$;
CREATE TABLE public.t (a integer);`
	if err := napSchema(ctx, conn, sql); err != nil {
		t.Fatalf("nạp dump có hàm tham chiếu bảng khai báo sau lỗi: %v", err)
	}
	var n int64
	if err := conn.QueryRow(ctx, "SELECT public.dem_t()").Scan(&n); err != nil || n != 0 {
		t.Fatalf("gọi public.dem_t() = (%d, %v), muốn (0, nil)", n, err)
	}
}

// Đỏ khi: db/schema.sql tham chiếu một object không được định nghĩa trong
// chính nó mà việc TẠO object phụ thuộc cần tới (vd thiếu -n public), hoặc còn
// dòng CREATE SCHEMA public. Đây là định nghĩa trực tiếp của "nạp được": nạp
// vào một database trắng và mọi thứ phải chạy.
//
// Giới hạn: object chỉ được tham chiếu TRONG THÂN hàm — plpgsql, hoặc sql dạng
// chuỗi vì loader đặt check_function_bodies=off — mà không bị inline lúc nạp
// thì không làm việc nạp đỏ; nó chỉ hỏng khi hàm được gọi. Riêng với
// extension, lỗ đó do bước tự kiểm trong scripts/schema-snapshot.sh chặn.
func TestSchemaSQL_NapDuocVaoDatabaseTrang(t *testing.T) {
	ctx := context.Background()
	conn := taoDatabaseTrang(t)
	if err := napSchema(ctx, conn, docSchemaSQL(t)); err != nil {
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
