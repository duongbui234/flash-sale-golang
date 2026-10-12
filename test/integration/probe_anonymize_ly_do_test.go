package integration

// Corpus `reason` của POST /api/v1/auth/:userId/anonymize (SP2 lát 2c Task 2(b);
// spec SP2 §13.1 M7, §13.4.1, §13.7 điểm 5): scripts/probe/p-anonymize-ly-do.mjs
// chạy anonymize THẬT của app Nest offline (dist + Prisma 7.8.0 + adapter-pg)
// trên database thử, Redis giả trong bộ nhớ, mỗi ca một nạn nhân riêng; ghi
// internal/iam/auth/testdata/ly-do-node.jsonl mà TestJsonLyDo_KhopCorpusNode
// (internal/iam/auth, Task 6) so từng dòng. Máy không có repo NestJS đã build
// (CI) thì Skip báo to. Khoá:
//   - chạy lại (hạn treo 5 s) ra ĐÚNG từng byte file đã commit, và file mang
//     đúng hành vi addendum đã đo (muonLyDo: NUL ⇒ 22P05, surrogate ⇒ 22P02,
//     String(reason) ném sau khi xong, bộ tuần tự ném, lồng sâu, ID-036 ở
//     y10/y12/x08/x10, ba ca không phải ID-036, NB-058 treo sau UPDATE);
//   - chốt an toàn exit 2 TRƯỚC mọi I/O (secret dev, tên database sai, TZ khác
//     UTC, PROBE_CONG_APP là cổng sống, đối số sai) — chứng minh "không I/O"
//     bằng địa chỉ chết 127.0.0.1:9 như TestProbeAuthOffline_ChotAnToanExit2TruocIO;
//   - ca treo NB-058 bị giết ở hạn cứng (3 s) trong khi đối chứng Decimal hợp
//     lệ cùng hạn ra 201; probe vẫn thoát 0 và DROP database thử nó tạo;
//   - đường truyền con → cha (đợt sửa cuối 2c): dòng dài nhiều byte không hỏng
//     ở ranh giới mảnh pipe (StringDecoder), con không thừa kế REDIS_*, dòng
//     giao thức hỏng ⇒ exit 1 mà vẫn DROP database thử;
//   - Task 2(c) (spec §13.7 điểm 2, ID-034 mở rộng): một tiến trình lạnh
//     --do-sau-mot ở biên T_a đọc từ dòng tomTat của
//     internal/iam/auth/testdata/do-sau-ly-do-node.jsonl: reason mảng T_a−1 tầng
//     ⇒ 201, T_a và 5000 tầng ⇒ 500 quaSau; mảng có lá số (mang-la, đợt sửa cuối
//     2c) ⇒ 201 dưới ngưỡng của nó, 500 quaSau ở ngưỡng. Không tái tạo cả
//     --do-sau (≈ 900 tiến trình; file không tất định ở dải giữa).

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	probeLyDo     = "scripts/probe/p-anonymize-ly-do.mjs"                      // chạy với cmd.Dir = gốc repo
	fileLyDoNode  = "../../internal/iam/auth/testdata/ly-do-node.jsonl"        // từ test/integration
	fileDoSauLyDo = "../../internal/iam/auth/testdata/do-sau-ly-do-node.jsonl" // từ test/integration
)

// dauLyDo: dòng đầu mà p-anonymize-ly-do.mjs in cho mọi oracle, đúng từng byte.
const dauLyDo = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-anonymize-ly-do.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

// dongLyDo: một dòng ca của ly-do-node.jsonl.
type dongLyDo struct {
	ID       string  `json:"id"`
	ThanB64  string  `json:"thanB64"`
	DongHo   int64   `json:"dongHo"`
	Status   *int    `json:"status"`
	NewValue *string `json:"newValue"`
	Loi      string  `json:"loi"`
	Scrub    bool    `json:"scrub"`
	Audit    int     `json:"audit"`
	ID036    bool    `json:"id036"`
}

func canNestDistLyDo(t *testing.T) {
	t.Helper()
	canNestDistCo(t, "probe anonymize-ly-do", "Build lại backend/dist từ commit Nest đang chạy ở :8100 rồi chạy lại.",
		"modules/auth/auth.controller.js", "modules/auth/services/user-anonymization.service.js",
		"modules/authz/guards/policies.guard.js", "core/database/prisma.service.js")
}

// docDongLyDo tách văn bản jsonl: dòng đầu phải đúng dauLyDo; các dòng sau
// strict (không trường lạ).
func docDongLyDo(t *testing.T, nguon, vanBan string) []dongLyDo {
	t.Helper()
	dong := strings.Split(strings.TrimRight(vanBan, "\n"), "\n")
	if len(dong) < 2 || dong[0] != dauLyDo {
		t.Fatalf("%s: dòng đầu phải là %s (có %d dòng)", nguon, dauLyDo, len(dong))
	}
	var ra []dongLyDo
	for i, d := range dong[1:] {
		dec := json.NewDecoder(strings.NewReader(d))
		dec.DisallowUnknownFields()
		var x dongLyDo
		if err := dec.Decode(&x); err != nil {
			t.Fatalf("%s dòng %d: %v", nguon, i+2, err)
		}
		ra = append(ra, x)
	}
	return ra
}

// muonLyDo: hành vi đã đo ở addendum (Node offline mục 1, 10; spec §13.1 M7,
// §13.7 điểm 5) mà oracle phải mang: status (0 = treo), loi, có newValue,
// scrub, audit, id036.
var muonLyDo = []struct {
	id         string
	status     int
	loi        string
	coNewValue bool
	scrub      bool
	audit      int
	id036      bool
}{
	{"a03-object-rong", 201, "", true, true, 1, false},
	{"a11-reason-null", 201, "", true, true, 1, false},
	{"a18-reason-nul", 500, "pg22P05", true, true, 0, false},
	{"a19-reason-surrogate", 500, "pg22P02", true, true, 0, false},
	{"g14-reason-nul-trong-key", 500, "pg22P05", true, true, 0, false},
	{"a25-reason-sau-mang-5000", 500, "quaSau", false, true, 0, false},
	{"a27-reason-sau-object-3000", 500, "quaSau", false, true, 0, false},
	{"z03-type-sau-3000", 500, "quaSau", false, true, 0, false},
	{"z28-raw-params-top-sau", 500, "quaSau", false, true, 0, false},
	{"h02-proto-null", 500, "nem", false, true, 0, false},
	{"y01-type-rong", 500, "nem", false, true, 0, false},
	{"y09-kc-type-la", 500, "nem", false, true, 0, false},
	{"y13-kc-bigint-hong", 500, "nem", false, true, 0, false},
	{"y15-kc-fieldref", 500, "nem", false, true, 0, false},
	{"z07-type-rong-proto-null", 500, "nem", false, true, 0, false},
	{"z15-decimal-tag", 500, "nem", false, true, 0, false},
	{"i01-tostring-so", 500, "logNem", true, true, 1, false},
	{"z14-type-tostring", 500, "logNem", true, true, 1, false},
	{"i02-valueof-so", 201, "", true, true, 1, false},
	{"i06-mang-null", 201, "", true, true, 1, false},
	{"y10-kc-datetime-hong", 201, "", true, true, 1, true},
	{"y12-kc-decimal", 201, "", true, true, 1, true},
	{"x08-proto-kc-datetime", 201, "", true, true, 1, true},
	{"x10-kc-datetime-iso", 201, "", true, true, 1, true},
	{"s4-tagged-trong-mang-datetime", 201, "", true, true, 1, true},
	{"s4-khong-chuoi-trong-mang-bigint-so", 201, "", true, true, 1, true},
	{"y07-kc-bigint", 201, "", true, true, 1, false},
	{"y08-kc-json", 201, "", true, true, 1, false},
	{"y11-kc-bytes", 201, "", true, true, 1, false},
	{"g01-type-datetime", 201, "", true, true, 1, false},
	{"g07-type-decimal", 201, "", true, true, 1, false},
	{"g11-mang-type", 201, "", true, true, 1, false},
	{"s8-khong-id036-giu-kc-datetime", 201, "", true, true, 1, false},
	{"s8-khong-id036-enum-chua-datetime", 201, "", true, true, 1, false},
	{"x05-kc-key-thua-sau", 201, "", true, true, 1, false},
	{"x06-tagged-key-thua-sau", 201, "", true, true, 1, false},
	{"x07-key-trung-ghi-de-sau", 201, "", true, true, 1, false},
	{"x09-kc-proto-kc-mang-sau", 201, "", true, true, 1, false},
	{"t01-doi-chung-decimal-hop-le", 201, "", true, true, 1, true},
	{"t02-decimal-gia-d-1-0", 0, "treo", false, true, 0, true},
	{"t03-decimal-gia-d-null", 0, "treo", false, true, 0, true},
	{"t04-decimal-gia-d-false", 0, "treo", false, true, 0, true},
}

// kiemLyDoNhuAddendum: dòng của các ca trong muonLyDo đúng hành vi đã đo;
// mọi dòng cùng đồng hồ, id không trùng, luật có/vắng newValue của hợp đồng.
func kiemLyDoNhuAddendum(t *testing.T, ds []dongLyDo) {
	t.Helper()
	theoID := map[string]dongLyDo{}
	for _, d := range ds {
		if _, co := theoID[d.ID]; co {
			t.Errorf("id trùng: %s", d.ID)
		}
		theoID[d.ID] = d
		if d.DongHo != ds[0].DongHo {
			t.Errorf("%s: dongHo %d khác dòng đầu %d", d.ID, d.DongHo, ds[0].DongHo)
		}
		vang := d.Loi == "nem" || d.Loi == "quaSau" || d.Loi == "treo"
		if (d.NewValue == nil) != vang {
			t.Errorf("%s: loi %q mà newValue có = %v", d.ID, d.Loi, d.NewValue != nil)
		}
		if (d.Status == nil) != (d.Loi == "treo") || (d.Status != nil && (*d.Status == 201) != (d.Loi == "")) {
			t.Errorf("%s: status %v không khớp loi %q", d.ID, d.Status, d.Loi)
		}
	}
	for _, m := range muonLyDo {
		d, co := theoID[m.id]
		if !co {
			t.Errorf("oracle thiếu ca %s", m.id)
			continue
		}
		st := 0
		if d.Status != nil {
			st = *d.Status
		}
		if st != m.status || d.Loi != m.loi || (d.NewValue != nil) != m.coNewValue || d.Scrub != m.scrub ||
			d.Audit != m.audit || d.ID036 != m.id036 {
			t.Errorf("%s = status %d loi %q newValue %v scrub %v audit %d id036 %v; muốn %d %q %v %v %d %v", m.id, st, d.Loi,
				d.NewValue != nil, d.Scrub, d.Audit, d.ID036, m.status, m.loi, m.coNewValue, m.scrub, m.audit, m.id036)
		}
	}
}

// envProbeLyDo: database thử do Go dựng (schema + rbac.sql + auth-seed.sql),
// secret CI, TZ=UTC. Không Redis (probe dùng Redis giả).
func envProbeLyDo(t *testing.T) []string {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "rbac.sql")
	testdb.NapSeed(t, db, "auth-seed.sql")
	return []string{"PROBE_DATABASE_URL=" + db.URL, "JWT_SECRET=ci-secret", "JWT_REFRESH_SECRET=ci-refresh-secret",
		"NODE_ENV=development", "TZ=UTC", "PROBE_CONG_APP=0"}
}

func TestProbeAnonymizeLyDo_TaiTaoCorpus(t *testing.T) {
	canNestDistLyDo(t)
	raw, err := os.ReadFile(fileLyDoNode)
	if err != nil {
		t.Fatal(err)
	}
	kiemLyDoNhuAddendum(t, docDongLyDo(t, fileLyDoNode, string(raw)))
	out, loi, code := chayNode(t, envProbeLyDo(t), probeLyDo, "--han-treo", "5")
	if code != 0 {
		t.Fatalf("probe exit %d:\n%s", code, loi)
	}
	if out == string(raw) {
		return
	}
	// Chỉ ra dòng lệch đầu tiên.
	moi := strings.Split(out, "\n")
	cu := strings.Split(string(raw), "\n")
	for i := range max(len(moi), len(cu)) {
		var a, b string
		if i < len(moi) {
			a = moi[i]
		}
		if i < len(cu) {
			b = cu[i]
		}
		if a != b {
			t.Fatalf("chạy lại khác %s ở dòng %d (dist Nest hay probe đổi — sinh lại bằng lệnh của plan rồi chạy "+
				"TestJsonLyDo_KhopCorpusNode):\n  chạy lại: %.400s\n  oracle:   %.400s", fileLyDoNode, i+1, a, b)
		}
	}
}

func TestProbeAnonymizeLyDo_ChotAnToanExit2TruocIO(t *testing.T) {
	canNestDistLyDo(t)
	env := func(ghiDe ...string) []string {
		return append([]string{
			"JWT_SECRET=ci-secret", "JWT_REFRESH_SECRET=ci-refresh-secret", "NODE_ENV=development", "TZ=UTC",
			"PROBE_DATABASE_URL=" + urlDBChetHopLe, "DIRECT_URL=postgres://probe:probe@127.0.0.1:9/flashsale",
			"PROBE_CONG_APP=0", "REDIS_HOST=127.0.0.1", "REDIS_PORT=9",
		}, ghiDe...)
	}
	cases := []struct {
		ten       string
		env       []string
		args      []string
		thongDiep string
	}{
		{"secret_dev_access", env("JWT_SECRET=secret-dev-khong-phai-ci"), nil, "chỉ chạy với secret CI công khai"},
		{"secret_dev_refresh", env("JWT_REFRESH_SECRET=refresh-dev-khong-phai-ci"), nil, "chỉ chạy với secret CI công khai"},
		{"secret_thieu", env("JWT_SECRET="), nil, "chỉ chạy với secret CI công khai"},
		{"db_ten_sai", env("PROBE_DATABASE_URL=" + urlDBTenSai), nil, "chỉ nhận database test schema_selftest_<12 hex>"},
		{"db_ten_dev", env("PROBE_DATABASE_URL=postgres://probe:probe@127.0.0.1:9/flashsale"), nil, "chỉ nhận database test schema_selftest_<12 hex>"},
		{"db_ten_hex_ngan", env("PROBE_DATABASE_URL=postgres://probe:probe@127.0.0.1:9/schema_selftest_0123"), nil, "chỉ nhận database test schema_selftest_<12 hex>"},
		{"tz_ho_chi_minh", env("TZ=Asia/Ho_Chi_Minh"), nil, "TZ phải là UTC"},
		{"tz_rong", env("TZ="), nil, "TZ phải là UTC"},
		{"cong_8100", env("PROBE_CONG_APP=8100"), nil, "không bao giờ 8000, 8100, 8180"},
		{"cong_8000", env("PROBE_CONG_APP=8000"), nil, "không bao giờ 8000, 8100, 8180"},
		{"cong_8180", env("PROBE_CONG_APP=8180"), nil, "không bao giờ 8000, 8100, 8180"},
		{"cong_08100", env("PROBE_CONG_APP=08100"), nil, "không bao giờ 8000, 8100, 8180"},
		{"cong_khong_so", env("PROBE_CONG_APP=abc"), nil, "không bao giờ 8000, 8100, 8180"},
		{"cong_qua_lon", env("PROBE_CONG_APP=70000"), nil, "không bao giờ 8000, 8100, 8180"},
		{"ca_la", env(), []string{"--ca", "a03-object-rong,khong-co"}, "ca lạ: khong-co"},
		{"han_treo_0", env(), []string{"--han-treo", "0"}, "dùng: p-anonymize-ly-do.mjs"},
		{"co_la", env(), []string{"--chup", "x"}, "dùng: p-anonymize-ly-do.mjs"},
		{"con_ca_la", env(), []string{"--con", "khong-co"}, "dùng: p-anonymize-ly-do.mjs"},
		{"con_thua_ke_redis", env(), []string{"--con", "a03-object-rong"}, "--con: môi trường có REDIS_"},
		{"do_sau_mot_thua_ke_redis", env(), []string{"--do-sau-mot", "mang", "10", "1"}, "--do-sau-mot: môi trường có REDIS_"},
		{"do_sau_hinh_la", env(), []string{"--do-sau", "--hinh", "mang,tron"}, "dùng: p-anonymize-ly-do.mjs"},
		{"do_sau_mot_hinh_la", env(), []string{"--do-sau-mot", "tron", "10", "1"}, "dùng: p-anonymize-ly-do.mjs"},
		{"do_sau_mot_hau_to_la_sai", env(), []string{"--do-sau-mot", "mang-la-la", "10", "1"}, "dùng: p-anonymize-ly-do.mjs"},
		{"do_sau_mot_qua_sau", env(), []string{"--do-sau-mot", "mang", "50001", "1"}, "dùng: p-anonymize-ly-do.mjs"},
		{"do_sau_mot_khong_duyet_sai_do_sau", env(), []string{"--do-sau-mot", "x05-kc-key-thua-sau", "3000", "1"}, "dùng: p-anonymize-ly-do.mjs"},
		{"do_sau_mot_tz", env("TZ=Asia/Ho_Chi_Minh"), []string{"--do-sau-mot", "mang", "10", "1"}, "TZ phải là UTC"},
		{"do_sau_cong_8180", env("PROBE_CONG_APP=8180"), []string{"--do-sau"}, "không bao giờ 8000, 8100, 8180"},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			_, loi, code := chayNode(t, c.env, append([]string{probeLyDo}, c.args...)...)
			if code != 2 {
				t.Errorf("exit %d, muốn 2:\n%s", code, loi)
			}
			if !strings.Contains(loi, c.thongDiep) {
				t.Errorf("stderr thiếu %q:\n%s", c.thongDiep, loi)
			}
			for _, dau := range []string{"ECONNREFUSED", "127.0.0.1:9", "connect ", "database thử"} {
				if strings.Contains(loi, dau) {
					t.Errorf("stderr có dấu vết I/O %q:\n%s", dau, loi)
				}
			}
		})
	}
}

// TestProbeAnonymizeLyDo_CaTreoBiGiet: ca NB-058 (Decimal giả d:[1,0]) và đối
// chứng Decimal "1.50", cùng hạn cứng 3 s, mỗi ca một tiến trình con. Probe tự
// dựng database thử (không PROBE_DATABASE_URL) để kiểm cả đường DROP.
func TestProbeAnonymizeLyDo_CaTreoBiGiet(t *testing.T) {
	canNestDistLyDo(t)
	goc := os.Getenv("DIRECT_URL")
	if goc == "" {
		t.Fatal("DIRECT_URL chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	// Bỏ hẳn PROBE_DATABASE_URL (đặt rỗng là "có đặt" ⇒ exit 2): probe tự dựng
	// database thử trên DIRECT_URL rồi DROP.
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PROBE_DATABASE_URL=") {
			env = append(env, kv)
		}
	}
	env = append(env, "JWT_SECRET=ci-secret", "JWT_REFRESH_SECRET=ci-refresh-secret", "NODE_ENV=development", "TZ=UTC",
		"PROBE_CONG_APP=0")
	bat := time.Now()
	out, loi, code := chayNodeEnv(t, env, probeLyDo, "--ca", "t01-doi-chung-decimal-hop-le,t02-decimal-gia-d-1-0",
		"--han-treo", "3")
	if code != 0 {
		t.Fatalf("probe exit %d (muốn 0 dù ca bị giết):\n%s", code, loi)
	}
	ds := docDongLyDo(t, "stdout", out)
	if len(ds) != 2 || ds[0].ID != "t01-doi-chung-decimal-hop-le" || ds[1].ID != "t02-decimal-gia-d-1-0" {
		t.Fatalf("stdout có %d ca, muốn đối chứng rồi NB-058:\n%s", len(ds), out)
	}
	if ds[0].Status == nil || *ds[0].Status != 201 {
		t.Fatalf("máy quá chậm cho hạn 3 s: đối chứng Decimal hợp lệ không ra 201 (%+v) — không kết luận được ca treo", ds[0])
	}
	if d := ds[1]; d.Status != nil || d.Loi != "treo" || d.NewValue != nil || !d.Scrub || d.Audit != 0 || !d.ID036 {
		t.Errorf("ca NB-058 = %+v, muốn status null, loi treo, không newValue, đã scrub, 0 audit, id036", d)
	}
	if !strings.Contains(loi, "ca t02-decimal-gia-d-1-0 không trả sau 3 s — SIGKILL") {
		t.Errorf("stderr thiếu dòng giết ca treo:\n%s", loi)
	}
	if d := time.Since(bat); d > 60*time.Second {
		t.Errorf("probe chạy %v — hạn cứng 3 s không có tác dụng?", d)
	}
	m := regexp.MustCompile(`database thử (schema_selftest_[0-9a-f]{12})\n`).FindStringSubmatch(loi)
	if m == nil || !strings.Contains(loi, "đã DROP "+m[1]+", còn 0") {
		t.Fatalf("stderr thiếu dòng tạo/DROP database thử:\n%s", loi)
	}
	// Kiểm độc lập (chỉ đọc catalog pg_database): database thử không còn.
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	conn, err := pgx.Connect(ctx, goc)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '5s'"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM pg_database WHERE datname = $1", m[1]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("database thử %s còn %d dòng trong pg_database sau khi probe thoát", m[1], n)
	}
}

// TestProbeAnonymizeLyDo_ConKhongThuaKeRedis (đợt sửa cuối 2c, T2-m5, T2-I1):
// cha chạy với REDIS_* (địa chỉ chết 127.0.0.1:9) mà tiến trình con không thấy
// chúng (con --con exit 2 khi thấy REDIS_*: chỉ dùng Redis giả); dòng dài nhiều
// byte (s7, 90 kB ký tự 3 byte, dòng ≈ 210 kB qua pipe 64 KiB) ra đúng từng byte
// dòng của oracle, không U+FFFD ở ranh giới mảnh (cha giải stdout bằng
// StringDecoder).
func TestProbeAnonymizeLyDo_ConKhongThuaKeRedis(t *testing.T) {
	canNestDistLyDo(t)
	raw, err := os.ReadFile(fileLyDoNode)
	if err != nil {
		t.Fatal(err)
	}
	ca := []string{"a03-object-rong", "s7-chuoi-90kb-ba-byte"}
	muon := map[string]string{}
	for _, d := range strings.Split(string(raw), "\n") {
		for _, id := range ca {
			if strings.HasPrefix(d, `{"id":"`+id+`",`) {
				muon[id] = d
			}
		}
	}
	if len(muon) != len(ca) {
		t.Fatalf("oracle thiếu ca: có %d/%d", len(muon), len(ca))
	}
	env := append(envProbeLyDo(t), "REDIS_HOST=127.0.0.1", "REDIS_PORT=9", "REDIS_PASSWORD=khong-dung", "REDIS_DB=0")
	out, loi, code := chayNode(t, env, probeLyDo, "--ca", strings.Join(ca, ","))
	if code != 0 {
		t.Fatalf("probe exit %d (con thừa kế REDIS_*?):\n%s", code, loi)
	}
	dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(dong) != 1+len(ca) || dong[0] != dauLyDo {
		t.Fatalf("stdout có %d dòng, muốn _dau + %d ca", len(dong), len(ca))
	}
	for i, id := range ca {
		if dong[1+i] != muon[id] {
			t.Errorf("ca %s: dòng chạy lại (%d byte, %d U+FFFD) khác oracle (%d byte)", id, len(dong[1+i]),
				strings.Count(dong[1+i], "\xef\xbf\xbd"), len(muon[id]))
		}
	}
}

// TestProbeAnonymizeLyDo_DongGiaoThucHong_DropDB (đợt sửa cuối 2c, T2-m4): dòng
// giao thức hỏng từ tiến trình con (PROBE_THU_DONG_HONG=1 — móc test: con in
// một dòng không phải JSON trước ca đầu) ⇒ cha giết con, exit 1 có lỗi rõ, và
// vẫn DROP database thử nó tạo (JSON.parse ném trong handler "data" không được
// thoát khỏi finally).
func TestProbeAnonymizeLyDo_DongGiaoThucHong_DropDB(t *testing.T) {
	canNestDistLyDo(t)
	goc := os.Getenv("DIRECT_URL")
	if goc == "" {
		t.Fatal("DIRECT_URL chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PROBE_DATABASE_URL=") {
			env = append(env, kv)
		}
	}
	env = append(env, "JWT_SECRET=ci-secret", "JWT_REFRESH_SECRET=ci-refresh-secret", "NODE_ENV=development", "TZ=UTC",
		"PROBE_CONG_APP=0", "PROBE_THU_DONG_HONG=1")
	_, loi, code := chayNodeEnv(t, env, probeLyDo, "--ca", "a03-object-rong")
	m := regexp.MustCompile(`database thử (schema_selftest_[0-9a-f]{12})\n`).FindStringSubmatch(loi)
	if m == nil {
		t.Fatalf("stderr thiếu dòng tạo database thử (exit %d):\n%s", code, loi)
	}
	ctx, huy := context.WithTimeout(context.Background(), 30*time.Second)
	defer huy()
	conn, err := pgx.Connect(ctx, goc)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	// Dọn database thử nếu probe để sót (lượt đỏ): tên đã khớp schema_selftest_<12 hex>.
	defer func() {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+m[1]+" WITH (FORCE)"); err != nil {
			t.Errorf("dọn database thử %s: %v", m[1], err)
		}
	}()
	if code != 1 || !strings.Contains(loi, "dòng giao thức hỏng") {
		t.Errorf("exit %d, muốn 1 với lỗi \"dòng giao thức hỏng\":\n%s", code, loi)
	}
	if !strings.Contains(loi, "đã DROP "+m[1]+", còn 0") {
		t.Errorf("stderr thiếu dòng DROP database thử %s:\n%s", m[1], loi)
	}
	var n int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM pg_database WHERE datname = $1", m[1]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("database thử %s còn %d dòng trong pg_database sau khi probe thoát", m[1], n)
	}
}

// chayNodeEnv: như chayNode nhưng env là TOÀN BỘ môi trường (không nối vào
// os.Environ), để bỏ hẳn một biến.
func chayNodeEnv(t *testing.T, env []string, thamSo ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("node", thamSo...)
	cmd.Dir = "../.."
	cmd.Env = env
	var out, loi strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &loi
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return out.String(), loi.String(), 0
	case errors.As(err, &ee):
		return out.String(), loi.String(), ee.ExitCode()
	}
	t.Fatalf("không chạy được node %v: %v", thamSo, err)
	return "", "", -1
}

// hinhDoSauLyDo: chín hình của hợp đồng 2c §2 Task 2(c), rồi chín biến thể "-la"
// (đợt sửa cuối 2c, T6-I1: phần trong cùng có thêm lá số 0), đúng thứ tự đo.
var (
	hinhGocLyDo   = []string{"mang", "object", "xen", "type", "raw", "proto", "giu", "enum", "json"}
	hinhDoSauLyDo = append(append([]string{}, hinhGocLyDo...), "mang-la", "object-la", "xen-la", "type-la", "raw-la",
		"proto-la", "giu-la", "enum-la", "json-la")
)

// docDoSauLyDo đọc do-sau-ly-do-node.jsonl (dòng _dau đúng byte): T_a của dòng
// tomTat duy nhất (mọi kiểm đạt), mười tám dòng nguong đúng thứ tự hình với T_a
// ≤ ngưỡng nhỏ nhất của chín hình gốc; mỗi hình gốc có ≥ 5 điểm ở T_a−1 đều
// 201, mang có ≥ 5 điểm ở T_a đều 500 (T2-m1); mỗi hình "-la" có ≥ 8 điểm ở
// ngưỡng−1 của nó đều 201; bốn ca khongDuyet 201. Trả T_a và ngưỡng từng hình.
func docDoSauLyDo(t *testing.T) (int, map[string]int) {
	t.Helper()
	raw, err := os.ReadFile(fileDoSauLyDo)
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(dong) < 2 || dong[0] != dauLyDo {
		t.Fatalf("%s: dòng đầu phải là %s", fileDoSauLyDo, dauLyDo)
	}
	type dongDoSau struct {
		Loai, Hinh, Ca, Loi            string
		DoSau, Lan, Nguong, Ta, Status int
		KhongTatDinh                   *bool
	}
	var ds []dongDoSau
	Ta := -1
	for i, d := range dong[1:] {
		var m map[string]any
		if err := json.Unmarshal([]byte(d), &m); err != nil {
			t.Fatalf("%s dòng %d: %v", fileDoSauLyDo, i+2, err)
		}
		var x dongDoSau
		if err := json.Unmarshal([]byte(d), &x); err != nil {
			t.Fatalf("%s dòng %d: %v", fileDoSauLyDo, i+2, err)
		}
		if x.Loai == "tomTat" {
			if Ta >= 0 {
				t.Fatalf("%s có hơn một dòng tomTat", fileDoSauLyDo)
			}
			if jsonGon(m["kiemTa1"]) != `{"lan":5,"tatCa201":true}` || jsonGon(m["kiemLa"]) != `{"lan":8,"tatCa201":true}` ||
				m["kiem5000"] != true || m["kiem12000Proto"] != true || m["khongDuyet40000"] != true {
				t.Fatalf("tomTat có kiểm không đạt: %s", d)
			}
			Ta = x.Ta
		}
		ds = append(ds, x)
	}
	var thuTu []string
	nguong := map[string]int{}
	nhoNhat := 1 << 30
	for _, x := range ds {
		if x.Loai == "nguong" {
			thuTu = append(thuTu, x.Hinh)
			nguong[x.Hinh] = x.Nguong
			if slices.Contains(hinhGocLyDo, x.Hinh) {
				nhoNhat = min(nhoNhat, x.Nguong)
			}
		}
	}
	duoi, taiMang := map[string]int{}, 0
	khongDuyet := 0
	for _, x := range ds {
		switch x.Loai {
		case "diem":
			if x.KhongTatDinh == nil {
				t.Fatalf("điểm %s %d thiếu khongTatDinh", x.Hinh, x.DoSau)
			}
			bien := Ta
			if !slices.Contains(hinhGocLyDo, x.Hinh) {
				bien = nguong[x.Hinh]
			}
			if x.DoSau == bien-1 {
				if x.Status != 201 {
					t.Fatalf("điểm %s %d (biên−1) ra %d, muốn 201", x.Hinh, x.DoSau, x.Status)
				}
				duoi[x.Hinh]++
			}
			if x.Hinh == "mang" && x.DoSau == Ta {
				if x.Status != 500 || x.Loi != "quaSau" {
					t.Fatalf("điểm mang %d (T_a) ra %d %q, muốn 500 quaSau", x.DoSau, x.Status, x.Loi)
				}
				taiMang++
			}
		case "khongDuyet":
			if x.DoSau != 40000 || x.Status != 201 {
				t.Fatalf("ca không duyệt %s: %d tầng ra %d, muốn 40000 tầng ra 201", x.Ca, x.DoSau, x.Status)
			}
			khongDuyet++
		}
	}
	if Ta < 2 || jsonGon(thuTu) != jsonGon(hinhDoSauLyDo) || Ta > nhoNhat || khongDuyet != 4 {
		t.Fatalf("%s: T_a %d, nguong %q (muốn đúng mười tám hình %q), ngưỡng nhỏ nhất của hình gốc %d, %d ca không duyệt (muốn 4)",
			fileDoSauLyDo, Ta, thuTu, hinhDoSauLyDo, nhoNhat, khongDuyet)
	}
	for _, h := range hinhDoSauLyDo {
		muon := 5
		if !slices.Contains(hinhGocLyDo, h) {
			muon = 8
		}
		if duoi[h] < muon {
			t.Fatalf("hình %s có %d điểm ở biên−1, muốn ≥ %d", h, duoi[h], muon)
		}
	}
	if taiMang < 5 {
		t.Fatalf("mang có %d điểm ở T_a = %d, muốn ≥ 5 (đều 500)", taiMang, Ta)
	}
	return Ta, nguong
}

// TestProbeAnonymizeLyDo_DoSauMot_BienTa: mỗi điểm một tiến trình lạnh
// --do-sau-mot (ID-034 mở rộng, spec §13.7 điểm 2): reason mảng T_a−1 tầng ⇒
// 201; T_a (T2-m1) và 5000 tầng ⇒ 500 quaSau (RangeError của bộ tuần tự Prisma,
// sau UPDATE); mảng có lá số (mang-la) ⇒ 201 ở ngưỡng−1 của nó, 500 quaSau ở
// ngưỡng (= T_a − 1: lá tốn một tầng của K).
func TestProbeAnonymizeLyDo_DoSauMot_BienTa(t *testing.T) {
	canNestDistLyDo(t)
	Ta, nguong := docDoSauLyDo(t)
	// --do-sau-mot từ chối REDIS_* (chỉ dùng Redis giả): bỏ chúng khỏi môi trường của tiến trình.
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "REDIS_") {
			env = append(env, kv)
		}
	}
	env = append(env, envProbeLyDo(t)...)
	for _, ca := range []struct {
		hinh          string
		doSau, status int
		loi           string
	}{
		{"mang", Ta - 1, 201, ""},
		{"mang", Ta, 500, "quaSau"},
		{"mang", 5000, 500, "quaSau"},
		{"mang-la", nguong["mang-la"] - 1, 201, ""},
		{"mang-la", nguong["mang-la"], 500, "quaSau"},
	} {
		out, loi, code := chayNodeEnv(t, env, probeLyDo, "--do-sau-mot", ca.hinh, strconv.Itoa(ca.doSau), "1")
		if code != 0 {
			t.Fatalf("--do-sau-mot %s %d exit %d: %s", ca.hinh, ca.doSau, code, loi)
		}
		var kq struct {
			Status int    `json:"status"`
			Loi    string `json:"loi"`
		}
		dong := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if err := json.Unmarshal([]byte(dong[len(dong)-1]), &kq); err != nil {
			t.Fatalf("dòng JSON cuối hỏng: %v", err)
		}
		if kq.Status != ca.status || kq.Loi != ca.loi {
			t.Errorf("--do-sau-mot %s %d (T_a = %d) = %d %q, muốn %d %q", ca.hinh, ca.doSau, Ta, kq.Status, kq.Loi, ca.status, ca.loi)
		}
	}
}
