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
	"time"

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
		{"ORDER BY không có WHERE", []string{"catalog.shops ORDER BY id"}, "sai dạng"},
		{"ORDER BY có DESC", []string{"catalog.shops WHERE true ORDER BY id DESC"}, "ORDER BY sai dạng"},
		{"ORDER BY chữ hoa trong định danh", []string{"catalog.shops WHERE true ORDER BY Id"}, "ORDER BY sai dạng"},
		{"ORDER BY thiếu dấu cách sau phẩy", []string{"catalog.shops WHERE true ORDER BY status,ctid"}, "ORDER BY sai dạng"},
		{"ORDER BY hai dấu cách", []string{"catalog.shops WHERE true ORDER BY  id"}, "ORDER BY sai dạng"},
		{"ORDER BY rỗng", []string{"catalog.shops WHERE true ORDER BY "}, "ORDER BY sai dạng"},
		{"order by viết thường", []string{"catalog.shops WHERE true order by id"}, "ORDER BY sai dạng"},
		{"ORDER BY ngay sau WHERE", []string{"catalog.shops WHERE ORDER BY id"}, "ORDER BY sai dạng"},
		// M11: dưới locale UTF-8, `[a-z]` của bash đi theo collation của glibc
		// nên chữ có dấu lọt qua, trong khi RE2 của Go so theo byte và từ
		// chối. Script phải `export LC_ALL=C` để hai bên cùng một luật.
		{"ORDER BY định danh có dấu", []string{"catalog.a WHERE x = 1 ORDER BY é"}, "ORDER BY sai dạng"},
		{"tên bảng có dấu", []string{"catalog.é"}, "sai dạng"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ra, code := chayDumpFixture(t, env, append([]string{out}, tc.muc...)...)
			if code != 2 || !strings.Contains(ra, tc.loi) {
				t.Errorf("exit=%d output=%q; muốn exit 2 và chứa %q", code, ra, tc.loi)
			}
		})
	}
	// DUMP_TIMEOUT đi vào PGOPTIONS và cờ pg_dump: chỉ nhận số + đơn vị (vắng
	// hay rỗng thì mặc định 60s).
	for _, han := range []string{"60", "1 s", "1s -c default_transaction_read_only=off", "-1s"} {
		t.Run("DUMP_TIMEOUT="+han, func(t *testing.T) {
			ra, code := chayDumpFixture(t, append(env, "DUMP_TIMEOUT="+han), out, "catalog.shops")
			if code != 2 || !strings.Contains(ra, "DUMP_TIMEOUT") {
				t.Errorf("exit=%d output=%q; muốn exit 2 và nhắc DUMP_TIMEOUT", code, ra)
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

// Giá trị JSON null của cột json/jsonb KHÁC SQL NULL (lát 1c.1, Task 9): review
// seed 7027 có images = 'null'::jsonb trên cột NOT NULL, và quirk hasMedia của
// route reviews dựa đúng vào giá trị đó. row_to_json in cả hai thành null, rồi
// json_populate_record đọc null thành SQL NULL: fixture nạp vỡ NOT NULL (cột
// images), hay lặng lẽ đổi JSON null thành SQL NULL (cột profanity_hits cho
// phép NULL). So hai database bằng dạng text của cột (SQL NULL ⇒ null, JSON
// null ⇒ "null"), không bằng row_to_json như dongJSON.
//
// Dòng không có JSON null giữ NGUYÊN dạng INSERT cũ, để fixture đã commit (hash
// theo nội dung) không đổi byte khi chụp lại.
func TestDumpFixture_LocWhere_GiuJsonNull(t *testing.T) {
	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, "SET session_replication_role = replica")
	execSQL(t, src.Conn, `INSERT INTO catalog.product_reviews
  (id, product_id, order_id, order_item_id, user_id, shop_id, rating, images, profanity_hits, created_at, updated_at) VALUES
  ('00000000-0000-7000-8000-000000000a01', '00000000-0000-7000-8000-0000000000ff', '00000000-0000-7000-8000-000000000b01',
   '00000000-0000-7000-8000-000000000c01', '00000000-0000-7000-8000-000000000d01', '00000000-0000-7000-8000-000000000e01',
   4, 'null', NULL, '2026-01-02 03:04:05.001', '2026-01-02 03:04:05.001'),
  ('00000000-0000-7000-8000-000000000a02', '00000000-0000-7000-8000-0000000000ff', '00000000-0000-7000-8000-000000000b02',
   '00000000-0000-7000-8000-000000000c02', '00000000-0000-7000-8000-000000000d01', '00000000-0000-7000-8000-000000000e01',
   5, '[]', 'null', '2026-01-02 03:04:05.002', '2026-01-02 03:04:05.002'),
  ('00000000-0000-7000-8000-000000000a03', '00000000-0000-7000-8000-0000000000ff', '00000000-0000-7000-8000-000000000b03',
   '00000000-0000-7000-8000-000000000c03', '00000000-0000-7000-8000-000000000d01', '00000000-0000-7000-8000-000000000e01',
   3, '["x", null]', '{"hits": null}', '2026-01-02 03:04:05.003', '2026-01-02 03:04:05.003')`)

	f := filepath.Join(t.TempDir(), "fixture.sql")
	ra, code := chayDumpFixture(t, envDB(t, src.Ten), f, "catalog.product_reviews WHERE true")
	if code != 0 {
		t.Fatalf("dump-fixture exit=%d:\n%s", code, ra)
	}
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	fixture := string(raw)

	// Dạng dòng INSERT: danh sách cột, rồi danh sách chọn — chỉ khác danh sách
	// cột ở đúng các cột mang JSON null của dòng đó.
	const ds = "id, product_id, order_id, order_item_id, user_id, shop_id, rating, comment, images, video_url, " +
		"status, is_verified, profanity_hits, seller_reply, seller_reply_at, helpful_count, edited_at, edit_count, " +
		"created_at, updated_at, deleted_at"
	for _, c := range []struct{ ma, chon string }{
		{"0a01", strings.Replace(ds, " images,", " 'null'::jsonb,", 1)},
		{"0a02", strings.Replace(ds, " profanity_hits,", " 'null'::jsonb,", 1)},
		{"0a03", ds},
	} {
		muon := "INSERT INTO catalog.product_reviews (" + ds + ") SELECT " + c.chon +
			" FROM json_populate_record(NULL::catalog.product_reviews, '"
		var dong string
		for _, l := range strings.Split(fixture, "\n") {
			if strings.Contains(l, "00000000-0000-7000-8000-00000000"+c.ma+`"`) {
				dong = l
			}
		}
		if !strings.HasPrefix(dong, muon) {
			t.Errorf("dòng …%s:\n  có:  %.400s\n  muốn bắt đầu bằng: %s", c.ma, dong, muon)
		}
	}

	dst := testdb.TaoDatabaseCoSchema(t)
	if err := testdb.NapSchema(context.Background(), dst.Conn, fixture); err != nil {
		t.Fatalf("nạp fixture vào DB trắng: %v", err)
	}
	const q = `SELECT coalesce(json_agg(json_build_array(id::text, images::text, profanity_hits::text) ORDER BY id)::text, '[]')
FROM catalog.product_reviews`
	var nguon, dich string
	if err := src.Conn.QueryRow(context.Background(), q).Scan(&nguon); err != nil {
		t.Fatal(err)
	}
	if err := dst.Conn.QueryRow(context.Background(), q).Scan(&dich); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(nguon, `"null", null]`) || !strings.Contains(nguon, `"[]", "null"]`) {
		t.Fatalf("nguồn thiếu ca JSON null — test không kiểm được gì: %s", nguon)
	}
	if nguon != dich {
		t.Errorf("nạp lại khác nguồn (dạng text của cột):\n nguồn: %s\n  đích: %s", nguon, dich)
	}
}

// thuTuSKU: 4 hex cuối của id các SKU thuộc sản phẩm sp, nối bằng dấu cách,
// theo thứ tự PG trả cho câu SELECT ghép từ duoi. dat là các tham số planner đặt
// bằng SET LOCAL trong cùng giao dịch. Chạy bằng SIMPLE protocol: câu không có
// tham số mà đi extended protocol thì pgx giữ prepared statement và Postgres giữ
// luôn plan của lần đầu, nên SET enable_* về sau không còn tác dụng.
func thuTuSKU(t *testing.T, conn *pgx.Conn, sp, duoi string, dat ...string) string {
	t.Helper()
	execSQL(t, conn, "BEGIN")
	defer execSQL(t, conn, "ROLLBACK")
	for _, d := range dat {
		execSQL(t, conn, "SET LOCAL "+d)
	}
	q := "SELECT right(id::text, 4) FROM catalog.product_skus WHERE product_id IN ('" + sp + "') " + duoi
	return strings.Join(cacDong(t, conn, q, pgx.QueryExecModeSimpleProtocol), " ")
}

// Dạng thứ ba của phần tử fixture (spec SP1 §11.6, mở rộng ở lát 1b.2):
// "… WHERE <điều kiện> ORDER BY <định danh>[, …]" sắp dòng theo danh sách đó
// THAY cho khoá chính. Detail trả `skus` KHÔNG ORDER BY, nên thứ tự Nest trả là
// thứ tự của plan trên thứ tự vật lý; fixture sắp theo khoá chính sẽ dựng một
// DB trả thứ tự id, lệch golden.
//
// Nguồn: 5 SKU của một sản phẩm, chèn theo id GIẢM dần, status lẫn lộn, rồi
// UPDATE …0104 (bản mới của dòng nằm CUỐI heap) ⇒ thứ tự heap khác thứ tự id.
func TestDumpFixture_OrderBy_NapLaiDungThuTuHeap(t *testing.T) {
	const sp = "00000000-0000-7000-8000-0000000000aa"
	// OFFSET 0: đuôi của câu SQL nguyên văn Prisma (KS1b mảng detail §2.2 Q3).
	const khongSap = "OFFSET 0"
	epIndex := []string{"enable_seqscan = off", "enable_bitmapscan = off"}
	epSeq := []string{"enable_indexscan = off", "enable_bitmapscan = off"}

	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, "SET session_replication_role = replica")
	execSQL(t, src.Conn, `INSERT INTO catalog.product_skus
  (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('00000000-0000-7000-8000-000000000105', '`+sp+`', 'S5', 5, 5, 'VND', '{}', 1, 0),
  ('00000000-0000-7000-8000-000000000104', '`+sp+`', 'S4', 4, 4, 'VND', '{}', 0, 0),
  ('00000000-0000-7000-8000-000000000103', '`+sp+`', 'S3', 3, 3, 'VND', '{}', 1, 0),
  ('00000000-0000-7000-8000-000000000102', '`+sp+`', 'S2', 2, 2, 'VND', '{}', 0, 0),
  ('00000000-0000-7000-8000-000000000101', '`+sp+`', 'S1', 1, 1, 'VND', '{}', 1, 0),
  ('00000000-0000-7000-8000-000000000100', '00000000-0000-7000-8000-0000000000bb', 'S0', 1, 1, 'VND', '{}', 1, 0)`)
	execSQL(t, src.Conn, "UPDATE catalog.product_skus SET sold_count = 9 WHERE id = '00000000-0000-7000-8000-000000000104'")

	theoID := thuTuSKU(t, src.Conn, sp, "ORDER BY id")
	theoHeap := thuTuSKU(t, src.Conn, sp, "ORDER BY ctid")
	theoStatusHeap := thuTuSKU(t, src.Conn, sp, "ORDER BY status, ctid")
	if theoID != "0101 0102 0103 0104 0105" || theoHeap != "0105 0103 0102 0101 0104" ||
		theoStatusHeap != "0102 0104 0105 0103 0101" {
		t.Fatalf("tiền đề sai: theo id = %q, theo heap = %q, theo (status, heap) = %q", theoID, theoHeap, theoStatusHeap)
	}

	napLai := func(t *testing.T, muc string) *testdb.DB {
		t.Helper()
		f := filepath.Join(t.TempDir(), "fixture.sql")
		ra, code := chayDumpFixture(t, envDB(t, src.Ten), f, muc)
		if code != 0 {
			t.Fatalf("dump-fixture exit=%d:\n%s", code, ra)
		}
		t.Log(strings.TrimSpace(ra))
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "-- Lọc: "+muc+"\n") {
			t.Errorf("fixture thiếu dòng `-- Lọc: %s`", muc)
		}
		dst := testdb.TaoDatabaseCoSchema(t)
		if err := testdb.NapSchema(context.Background(), dst.Conn, string(raw)); err != nil {
			t.Fatalf("nạp fixture vào DB trắng: %v\n%s", err, raw)
		}
		// ORDER BY chỉ đổi THỨ TỰ dòng INSERT: dữ liệu vẫn đúng từng dòng, và
		// dòng ngoài điều kiện (sản phẩm …bb) không vào fixture.
		nguon := dongJSON(t, src.Conn, "catalog.product_skus", "product_id = '"+sp+"'", "id")
		if dich := dongJSON(t, dst.Conn, "catalog.product_skus", "true", "id"); nguon != dich {
			t.Errorf("nạp lại khác nguồn\n nguồn: %s\n  đích: %s", nguon, dich)
		}
		return dst
	}
	dk := "catalog.product_skus WHERE product_id = '" + sp + "'"

	t.Run("không ORDER BY: sắp theo khoá chính như lát 1b.1, MẤT thứ tự heap", func(t *testing.T) {
		dst := napLai(t, dk)
		if got := thuTuSKU(t, dst.Conn, sp, "ORDER BY ctid"); got != theoID {
			t.Errorf("heap của DB fixture = %q, muốn thứ tự khoá chính %q", got, theoID)
		}
	})

	t.Run("ORDER BY ctid: heap của DB fixture trùng heap nguồn", func(t *testing.T) {
		dst := napLai(t, dk+" ORDER BY ctid")
		if got := thuTuSKU(t, dst.Conn, sp, "ORDER BY ctid"); got != theoHeap {
			t.Errorf("heap của DB fixture = %q, muốn heap nguồn %q", got, theoHeap)
		}
		if got := thuTuSKU(t, dst.Conn, sp, khongSap, epSeq...); got != theoHeap {
			t.Errorf("seq scan trên DB fixture = %q, muốn heap nguồn %q", got, theoHeap)
		}
	})

	t.Run("ORDER BY status, ctid: seq scan và index scan trên DB fixture cùng một thứ tự", func(t *testing.T) {
		dst := napLai(t, dk+" ORDER BY status, ctid")
		for _, ep := range [][]string{epSeq, epIndex} {
			if got := thuTuSKU(t, dst.Conn, sp, khongSap, ep...); got != theoStatusHeap {
				t.Errorf("%v trên DB fixture = %q, muốn %q", ep, got, theoStatusHeap)
			}
		}
	})

	// GIỚI HẠN đã biết, khoá bằng test để không ai tin quá lời: `status, ctid`
	// là thứ tự index scan (product_id, status, TID) của NGUỒN chỉ khi không
	// dòng nào bị HOT update vượt qua dòng khác cùng status. Sau HOT update,
	// mục index vẫn trỏ vào line pointer GỐC (0,2) trong khi ctid của bản sống
	// là (0,6): index scan của nguồn trả …0104 TRƯỚC …0102, còn `status, ctid`
	// xếp nó SAU. Golden detail (Task 8) vì vậy phải chọn sản phẩm mà hai thứ
	// tự này trùng nhau trên DB dev — replay sẽ đỏ nếu không.
	t.Run("giới hạn: sau HOT update, index scan của nguồn khác (status, ctid)", func(t *testing.T) {
		got := thuTuSKU(t, src.Conn, sp, khongSap, epIndex...)
		if muon := "0104 0102 0105 0103 0101"; got != muon {
			t.Errorf("index scan trên nguồn = %q, muốn %q (mục index giữ TID gốc của dòng đã HOT update)", got, muon)
		}
		if got == theoStatusHeap {
			t.Error("index scan của nguồn trùng (status, ctid): giới hạn ghi trong comment không còn đúng, sửa comment và spec")
		}
	})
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
		{"ORDER BY cột không tồn tại", "catalog.categories WHERE true ORDER BY khong_co", `column _dong.khong_co does not exist`},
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

	// Có ORDER BY thì không cần khoá chính: danh sách đó đã định thứ tự dòng.
	ra, code := chayDumpFixture(t, env, f, "public.khong_khoa WHERE true ORDER BY x, ctid")
	if code != 0 || !strings.Contains(ra, "1 dòng INSERT") {
		t.Errorf("bảng không khoá chính kèm ORDER BY: exit=%d output=%q; muốn exit 0 và 1 dòng INSERT", code, ra)
	}
}

// DB dev không đặt timeout nào (global constraints của lát 1c.1; review cuối
// M6): bảng bị giữ khoá ACCESS EXCLUSIVE thì script phải báo lỗi sau
// DUMP_TIMEOUT, không treo cả lượt capture. Cả hai đường: pg_dump (mục nguyên
// bảng, --lock-wait-timeout) và psql_doc (mục WHERE, statement_timeout).
func TestDumpFixture_HetHan_KhongTreo(t *testing.T) {
	src := testdb.TaoDatabaseCoSchema(t)
	ctx := context.Background()
	tx, err := src.Conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	if _, err := tx.Exec(ctx, "LOCK TABLE catalog.categories IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	env := append(envDB(t, src.Ten), "DUMP_TIMEOUT=1s")
	f := filepath.Join(t.TempDir(), "f.sql")
	for _, tc := range []struct {
		name string
		muc  string
	}{
		{"pg_dump nguyên bảng", "catalog.categories"},
		{"psql_doc mục WHERE", "catalog.categories WHERE true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctxHan, huy := context.WithTimeout(ctx, 30*time.Second)
			defer huy()
			cmd := exec.CommandContext(ctxHan, dumpFixtureSh, f, tc.muc)
			cmd.Env = append(os.Environ(), env...)
			// Hết hạn thì kill bash, nhưng docker exec con còn giữ pipe:
			// WaitDelay để CombinedOutput không chờ theo.
			cmd.WaitDelay = 2 * time.Second
			bd := time.Now()
			out, err := cmd.CombinedOutput()
			var ee *exec.ExitError
			if ctxHan.Err() != nil || !errors.As(err, &ee) || ee.ExitCode() != 1 {
				t.Fatalf("sau %v: err=%v output=%q; muốn exit 1 trước 30 s (treo chờ khoá?)", time.Since(bd), err, out)
			}
			if !strings.Contains(string(out), "canceling statement due to statement timeout") {
				t.Errorf("output=%q; muốn lỗi statement timeout của Postgres", out)
			}
		})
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
