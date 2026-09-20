package integration

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// scripts/dump-fixture.sh (spec SP1 §10.1, §11.6): phần tử `fixture` dạng
// "<schema.bảng> WHERE <điều kiện>" sinh INSERT từ một SELECT chỉ đọc. Test ở
// đây chạy CHÍNH script đó (docker exec vào container Postgres của
// DIRECT_URL: PG_CONTAINER, mặc định flashsale_postgres; CI đặt biến này là
// id service postgres), nạp fixture vào DB trắng, rồi so từng dòng với nguồn.

const dumpFixtureSh = "../../scripts/dump-fixture.sh"

// chayDumpFixture chạy script với env thêm vào môi trường hiện tại; trả output
// gộp (stdout + stderr) và exit code.
func chayDumpFixture(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(dumpFixtureSh, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	default:
		t.Fatalf("không chạy được %s: %v", dumpFixtureSh, err)
		return "", -1
	}
}

// envDB: PG_USER và PG_DB để script đọc database ten, trên cùng server với
// DIRECT_URL. PG_CONTAINER lấy từ môi trường (script có mặc định).
func envDB(t *testing.T, ten string) []string {
	t.Helper()
	u, err := url.Parse(os.Getenv("DIRECT_URL"))
	if err != nil {
		t.Fatalf("parse DIRECT_URL: %v", err)
	}
	return []string{"PG_USER=" + u.User.Username(), "PG_DB=" + ten}
}

// dongJSON: mọi dòng của bang thoả dieuKien, dạng JSON sắp theo khoá chính —
// cùng biểu diễn với row_to_json mà script dùng, nên so được hai database.
func dongJSON(t *testing.T, conn *pgx.Conn, bang, dieuKien, khoa string) string {
	t.Helper()
	var s string
	q := "SELECT coalesce(json_agg(row_to_json(_d) ORDER BY " + khoa + ")::text, '[]') FROM " +
		bang + " AS _d WHERE " + dieuKien
	if err := conn.QueryRow(context.Background(), q).Scan(&s); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return s
}

func execSQL(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Mục sai dạng bị từ chối TRƯỚC khi chạm Postgres (exit 2): PG_CONTAINER trỏ
// vào container không tồn tại, nên script mà gọi docker thì ra exit 1. Chạy
// cả ở -short (không cần DB). Cùng luật với docYeuCauChup của test/golden.
func TestDumpFixture_TuChoiMucSaiDang(t *testing.T) {
	env := []string{"PG_CONTAINER=khong-co-container-nay"}
	out := filepath.Join(t.TempDir(), "f.sql")
	for _, tc := range []struct {
		name string
		muc  []string
		loi  string
	}{
		{"thiếu schema", []string{"categories"}, "sai dạng"},
		{"chữ hoa trong tên bảng", []string{"catalog.Shops"}, "sai dạng"},
		{"where viết thường", []string{"catalog.shops where id = 1"}, "sai dạng"},
		{"hai dấu cách trước WHERE", []string{"catalog.shops  WHERE id = 1"}, "sai dạng"},
		{"xuống dòng trong điều kiện", []string{"catalog.shops WHERE id = 1\nOR true"}, "sai dạng"},
		{"điều kiện rỗng", []string{"catalog.shops WHERE   "}, "điều kiện WHERE rỗng"},
		{"có dấu chấm phẩy", []string{"catalog.shops WHERE id = 1; DELETE FROM catalog.shops"}, "không được chứa ';'"},
		{"bảng khai hai lần", []string{"catalog.shops", "catalog.shops WHERE id = 1"}, "khai hơn một lần"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ra, code := chayDumpFixture(t, env, append([]string{out}, tc.muc...)...)
			if code != 2 || !strings.Contains(ra, tc.loi) {
				t.Errorf("exit=%d output=%q; muốn exit 2 và chứa %q", code, ra, tc.loi)
			}
		})
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("mục sai dạng mà vẫn ghi file ra (%v)", err)
	}
}

// Dữ liệu tổng hợp đủ ca khó, trên một database nguồn riêng:
//   - con có id NHỎ hơn cha nhưng chèn SAU cha: ORDER BY khoá chính (không
//     phải thứ tự vật lý) xếp con trước ⇒ nạp chỉ qua được nhờ DISABLE
//     TRIGGER; chuỗi có nháy đơn và gạch ngược, mili giây;
//   - numeric(19,4) giữ literal, jsonb tiếng Việt có số 1.0 và ký tự escape,
//     dòng mồ côi (product_skus không có product cha);
//   - product_view có cột GENERATED (search_vector) và mảng uuid[];
//   - category_closures ở dạng nguyên bảng (pg_dump) đi chung lượt với WHERE.
//
// Dòng ngoài điều kiện KHÔNG được vào fixture.
func TestDumpFixture_LocWhere_NapLaiDungDuLieu(t *testing.T) {
	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, "SET session_replication_role = replica")
	execSQL(t, src.Conn, `INSERT INTO catalog.categories
  (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES
  ('00000000-0000-7000-8000-00000000000c', 'Cha ''nháy'' và \ gạch', 'cha', 'https://x.test/a.png', 0, 1, NULL, false, '2026-01-02 03:04:05.001', '2026-01-02 03:04:05.999'),
  ('00000000-0000-7000-8000-00000000000b', 'Con', 'con', NULL, 1, 0, '00000000-0000-7000-8000-00000000000c', true, '2026-01-02 03:04:05.678', '2026-01-02 03:04:05.678'),
  ('00000000-0000-7000-8000-00000000000d', 'Ngoài điều kiện', 'ngoai', NULL, 0, 2, NULL, true, '2026-01-02 03:04:05.000', '2026-01-02 03:04:05.000')`)
	execSQL(t, src.Conn, `INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES
  ('00000000-0000-7000-8000-00000000000c', '00000000-0000-7000-8000-00000000000c', 0),
  ('00000000-0000-7000-8000-00000000000c', '00000000-0000-7000-8000-00000000000b', 1)`)
	execSQL(t, src.Conn, `INSERT INTO catalog.product_skus
  (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('00000000-0000-7000-8000-000000000101', '00000000-0000-7000-8000-0000000000ff', 'SKU-1', 2376120.0000, 2500000.5000, 'VND',
   '{"màu": "Đỏ", "size": 42, "tỉ lệ": 1.0, "ghi chú": "a\"b\nc"}', 0, 7),
  ('00000000-0000-7000-8000-000000000102', '00000000-0000-7000-8000-0000000000ff', 'SKU-0', 0, 0, 'VND', '{}', 1, 0)`)
	execSQL(t, src.Conn, `INSERT INTO catalog.product_view
  (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, avg_rating,
   created_at, updated_at, viewed_at, slug, sku_attributes, category_path) VALUES
  ('00000000-0000-7000-8000-000000000201', 'Áo thun', 1, 0, '00000000-0000-7000-8000-000000000301', 'Shop Ánh', NULL, NULL, 99.5000, 4.50,
   '2026-01-02 03:04:05.123', '2026-01-02 03:04:05.456', '2026-01-02 03:04:05.789', 'ao-thun', '{"k": [1, 2.50]}',
   ARRAY['00000000-0000-7000-8000-00000000000c', '00000000-0000-7000-8000-00000000000b']::uuid[])`)

	type bangThu struct{ bang, dieuKien, khoa string }
	cacBang := []bangThu{
		{"catalog.category_closures", "true", "ancestor_id, descendant_id"},
		{"catalog.categories", "slug IN ('con', 'cha')", "id"},
		{"catalog.product_skus", "price > 0", "id"},
		{"catalog.product_view", "id = '00000000-0000-7000-8000-000000000201'", "id"},
	}
	muc := []string{"catalog.category_closures"}
	for _, b := range cacBang[1:] {
		muc = append(muc, b.bang+" WHERE "+b.dieuKien)
	}
	f := filepath.Join(t.TempDir(), "fixture.sql")
	ra, code := chayDumpFixture(t, envDB(t, src.Ten), append([]string{f}, muc...)...)
	if code != 0 {
		t.Fatalf("dump-fixture exit=%d:\n%s", code, ra)
	}
	t.Log(strings.TrimSpace(ra))
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	fixture := string(raw)

	con := strings.Index(fixture, "00000000-0000-7000-8000-00000000000b\",\"name\":\"Con\"")
	cha := strings.Index(fixture, "00000000-0000-7000-8000-00000000000c\",\"name\":\"Cha")
	if con < 0 || cha < 0 || con > cha {
		t.Errorf("categories phải theo khoá chính (con …0b trước cha …0c): con=%d cha=%d", con, cha)
	}
	// search_vector vẫn có trong JSON của row_to_json, nhưng không được nằm
	// trong danh sách cột INSERT.
	if strings.Contains(fixture, ", search_vector") || strings.Contains(fixture, "Ngoài điều kiện") {
		t.Error("fixture INSERT cột GENERATED, hoặc chứa dòng ngoài điều kiện")
	}

	dst := testdb.TaoDatabaseCoSchema(t)
	if err := testdb.NapSchema(context.Background(), dst.Conn, fixture); err != nil {
		t.Fatalf("nạp fixture vào DB trắng: %v\n%s", err, fixture)
	}
	for _, b := range cacBang {
		nguon := dongJSON(t, src.Conn, b.bang, b.dieuKien, b.khoa)
		dich := dongJSON(t, dst.Conn, b.bang, "true", b.khoa)
		if nguon == "[]" {
			t.Fatalf("%s WHERE %s: nguồn không có dòng nào — test không kiểm được gì", b.bang, b.dieuKien)
		}
		if nguon != dich {
			t.Errorf("%s: nạp lại khác nguồn\n nguồn: %s\n  đích: %s", b.bang, nguon, dich)
		}
	}
	var tatTrigger int
	if err := dst.Conn.QueryRow(context.Background(),
		"SELECT count(*) FROM pg_trigger WHERE tgenabled = 'D'").Scan(&tatTrigger); err != nil {
		t.Fatal(err)
	}
	if tatTrigger != 0 {
		t.Errorf("sau khi nạp còn %d trigger bị tắt — thiếu ENABLE TRIGGER ALL", tatTrigger)
	}
}

// Script chỉ đọc (default_transaction_read_only): điều kiện gọi hàm ghi bị
// Postgres từ chối, sequence không nhích. Bảng không tồn tại và bảng không có
// khoá chính là lỗi, không phải fixture rỗng.
func TestDumpFixture_LoiTuPostgres(t *testing.T) {
	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, "CREATE SEQUENCE public.thu_chi_doc")
	execSQL(t, src.Conn, "CREATE TABLE public.khong_khoa (x int)")
	execSQL(t, src.Conn, "INSERT INTO public.khong_khoa VALUES (1)")
	execSQL(t, src.Conn, `INSERT INTO catalog.categories (id, name, slug, updated_at)
  VALUES ('00000000-0000-7000-8000-00000000000a', 'A', 'a', '2026-01-01')`)
	env := envDB(t, src.Ten)
	f := filepath.Join(t.TempDir(), "f.sql")

	for _, tc := range []struct {
		name string
		muc  string
		loi  string
	}{
		{"hàm ghi trong điều kiện", "catalog.categories WHERE nextval('public.thu_chi_doc') > 0", "read-only transaction"},
		{"bảng không tồn tại", "catalog.khong_co WHERE true", `relation "catalog.khong_co" does not exist`},
		{"bảng không có khoá chính", "public.khong_khoa WHERE true", "không có khoá chính"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ra, code := chayDumpFixture(t, env, f, tc.muc)
			if code != 1 || !strings.Contains(ra, tc.loi) {
				t.Errorf("exit=%d output=%q; muốn exit 1 và chứa %q", code, ra, tc.loi)
			}
		})
	}
	var daGoi bool
	if err := src.Conn.QueryRow(context.Background(), "SELECT is_called FROM public.thu_chi_doc").Scan(&daGoi); err != nil {
		t.Fatal(err)
	}
	if daGoi {
		t.Error("sequence đã nhích: script không chạy trong giao dịch chỉ đọc")
	}
	if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lỗi mà vẫn ghi file ra (%v)", err)
	}
}

// Dump THẬT trên database của DIRECT_URL (DB dev ở local; trên CI là DB chỉ có
// schema), chỉ đọc, với điều kiện nhỏ, rồi nạp vào DB trắng và so. Điều kiện
// chọn các id NHỎ nhất (ORDER BY id LIMIT), nên dòng seed 5b1b… (Task 11) và
// dòng mới không làm đổi tập được chọn.
func TestDumpFixture_DBDev_DieuKienNho(t *testing.T) {
	dst := testdb.TaoDatabaseCoSchema(t)
	ctx := context.Background()
	src, err := pgx.Connect(ctx, os.Getenv("DIRECT_URL"))
	if err != nil {
		t.Fatalf("nối DIRECT_URL: %v", err)
	}
	t.Cleanup(func() { _ = src.Close(ctx) })
	u, err := url.Parse(os.Getenv("DIRECT_URL"))
	if err != nil {
		t.Fatal(err)
	}

	cacBang := []struct{ bang, dieuKien string }{
		{"catalog.categories", "id IN (SELECT id FROM catalog.categories ORDER BY id LIMIT 3)"},
		{"catalog.shops", "id IN (SELECT id FROM catalog.shops ORDER BY id LIMIT 3)"},
		{"catalog.product_images", "product_id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1)"},
	}
	var muc []string
	for _, b := range cacBang {
		muc = append(muc, b.bang+" WHERE "+b.dieuKien)
	}
	f := filepath.Join(t.TempDir(), "fixture.sql")
	ra, code := chayDumpFixture(t, envDB(t, strings.TrimPrefix(u.Path, "/")), append([]string{f}, muc...)...)
	if code != 0 {
		t.Fatalf("dump-fixture exit=%d:\n%s", code, ra)
	}
	t.Log(strings.TrimSpace(ra))
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := testdb.NapSchema(ctx, dst.Conn, string(raw)); err != nil {
		t.Fatalf("nạp fixture vào DB trắng: %v", err)
	}
	for _, b := range cacBang {
		nguon := dongJSON(t, src, b.bang, b.dieuKien, "id")
		dich := dongJSON(t, dst.Conn, b.bang, "true", "id")
		if nguon != dich {
			t.Errorf("%s: nạp lại khác nguồn\n nguồn: %s\n  đích: %s", b.bang, nguon, dich)
		}
	}
}
