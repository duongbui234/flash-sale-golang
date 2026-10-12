package integration

// scripts/capture-golden.sh — hậu kiểm "không đổi trạng thái" của golden sống
// login, register (SP2 lát 2b; hợp đồng 2b §2 Task 9, lớp 2; spec SP2 §12.5.2,
// §10.7): sau TỪNG request sống tới POST /api/v1/auth/login hay /register (path
// không phân biệt hoa thường, bỏ query, nhận "/" cuối — như router Express của
// Nest), status ngoài tập được phép (login {400, 429, 500}, register {400, 409,
// 429, 500}; 500 chỉ với id của ID_500_KHONG_DOI — 500 có thể đến sau bước đổi
// trạng thái) nghĩa là Nest dev đã đổi trạng thái (phiên, login_attempts, audit,
// user mới): script in "ĐỔI TRẠNG THÁI TRÊN DEV", không ghi golden của mục đó,
// không gửi mục sau, exit 1. Chốt theo status, không theo Set-Cookie: 401 sai
// mật khẩu không có Set-Cookie mà vẫn ghi login_attempts và audit. Chạy CHÍNH
// script với NestJS giả (capture_golden_test.go): path biến thể (hoa thường,
// "/" cuối) đi vào route "/" của NestJS giả — POST /api/v1/auth/login đúng chữ
// là route login giả của lượt `auth` — và traLoi trả status theo header
// X-Thu-Status của mục. Cộng luật path của golden sống auth trong script
// (TestCaptureGolden_LuatPathAuthSong) và chốt tài khoản golden của
// auth-register-409 trước mọi request (TestCaptureGolden_ChotUser409). Lượt có
// POST register đọc database test nạp auth-seed.sql (envDB, như
// TestCaptureGolden_FixtureTheoHash) — không bao giờ đọc DB dev.
//
// Lát 2c (hợp đồng 2c §2 Task 8; spec SP2 §13.4.2): POST
// /api/v1/auth/:userId/anonymize chỉ nhận 401, 403 ("ĐỔI TRẠNG THÁI TRÊN DEV (có
// thể)" với status khác); lớp chốt 2 kiem_anon_song (TestCaptureGolden_ChotAnonSong:
// tài khoản golden USER chưa anonymize, uuid đích 0 dòng — database test đóng
// vai DB dev); lớp chốt 1 chạy cả cho lượt có POST anonymize và đòi hai dòng
// "--- PASS" (R2, TestCaptureGolden_Lop1DoiDongPass). Mọi ca đỏ chạy với NestJS
// giả: không request nào tới Nest sống.

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// traStatusThu: NestJS giả trả status của header X-Thu-Status (không Set-Cookie)
// cho mọi request có header đó.
func traStatusThu(w http.ResponseWriter, r *http.Request) bool {
	s := r.Header.Get("X-Thu-Status")
	if s == "" {
		return false
	}
	ma, err := strconv.Atoi(s)
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(ma)
	_, _ = io.WriteString(w, `{"success":false,"data":null,"msg":"thu `+s+`"}`)
	return true
}

// mucThuStatus: một mục requests.yaml thân {} mà NestJS giả trả status (qua
// X-Thu-Status), XFF 10.120.5.<xff>.
func mucThuStatus(id, method, path, status, xff string) string {
	return "- id: " + id + "\n  method: " + method + "\n  path: " + path + "\n  body: '{}'\n  headers:\n" +
		"    X-Thu-Status: '" + status + "'\n    X-Forwarded-For: '10.120.5." + xff + "'\n"
}

// pathAnonThu: path anonymize tới uuid đích không tồn tại (hợp đồng 2c §0
// "Tài khoản") — NestJS giả trả status theo X-Thu-Status.
const pathAnonThu = "/api/v1/auth/5b2c0000-0000-7000-8000-00000000dead/anonymize"

// dbAuthSeed: database test (schema + auth-seed.sql, có user_049900) cho chốt
// tài khoản golden của script ở lượt có POST register.
func dbAuthSeed(t *testing.T) *testdb.DB {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	testdb.NapSeed(t, db, "auth-seed.sql")
	return db
}

func TestCaptureGolden_HauKiemTrangThai(t *testing.T) {
	canPythonYAML(t)
	muc := mucThuStatus
	envSeed := envDB(t, dbAuthSeed(t).Ten)
	const sau = "- id: auth-chung-sau\n  method: GET\n  path: /api/v1/thu/sau\n  headers:\n    X-Forwarded-For: '10.120.5.99'\n"

	for _, tc := range []struct {
		ten, method, path, status string
	}{
		{"login 201", "POST", "/api/v1/auth/Login", "201"},
		{"login 401 (sai mật khẩu: không Set-Cookie)", "POST", "/api/v1/auth/login/", "401"},
		{"login 409", "POST", "/API/V1/AUTH/LOGIN?x=1", "409"},
		{"login 200", "POST", "/api/v1/auth/LOGIN/", "200"},
		{"register 201", "POST", "/api/v1/auth/register", "201"},
		{"register 401", "POST", "/api/v1/auth/register/?a=b", "401"},
		{"register 403", "POST", "/api/v1/auth/REGISTER", "403"},
		// 500 của id ngoài ID_500_KHONG_DOI: có thể đến sau INCR login_attempts
		// hay INSERT user (Redis, audit, COMMIT lỗi) ⇒ coi như đổi trạng thái.
		{"login 500, id ngoài ID_500_KHONG_DOI", "POST", "/api/v1/auth/login/", "500"},
		{"register 500, id ngoài ID_500_KHONG_DOI", "POST", "/api/v1/auth/Register", "500"},
	} {
		t.Run(tc.ten+" → ĐỔI TRẠNG THÁI, exit 1, không ghi", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			out, code, dir := chayCapture(t, n, muc("auth-login-thu", tc.method, tc.path, tc.status, "1")+sau, envSeed...)
			if code != 1 || !strings.Contains(out, "ĐỔI TRẠNG THÁI TRÊN DEV") || !strings.Contains(out, "auth-login-thu") {
				t.Fatalf("exit=%d, muốn 1 và báo ĐỔI TRẠNG THÁI TRÊN DEV cho auth-login-thu:\n%s", code, out)
			}
			khongCoGolden(t, dir, "auth-login-thu", "auth-chung-sau")
			if got := n.cacSuKien(); len(got) != 1 {
				t.Errorf("NestJS giả nhận %q — script phải dừng ngay sau request đổi trạng thái", got)
			}
		})
	}

	// Lát 2c: POST :userId/anonymize chỉ nhận 401, 403 (ca dừng ở guard); status
	// khác ⇒ Nest có thể đã chạy handler (scrub user, audit, huỷ phiên).
	for _, tc := range []struct{ ten, path, status string }{
		{"anonymize 201", pathAnonThu, "201"},
		{"anonymize 404 (path hoa, / cuối)", "/api/v1/auth/x/Anonymize/", "404"},
		{"anonymize 500 (query)", pathAnonThu + "?x=1", "500"},
		{"anonymize 200 (path hoa)", "/API/V1/AUTH/khong-phai-uuid/ANONYMIZE", "200"},
		{"anonymize 400", pathAnonThu, "400"},
		{"anonymize 429", pathAnonThu, "429"},
	} {
		t.Run(tc.ten+" → ĐỔI TRẠNG THÁI (có thể), exit 1, không ghi", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			out, code, dir := chayCapture(t, n, muc("auth-anonymize-thu", "POST", tc.path, tc.status, "1")+sau, envSeed...)
			if code != 1 || !strings.Contains(out, "ĐỔI TRẠNG THÁI TRÊN DEV (có thể)") || !strings.Contains(out, "auth-anonymize-thu") {
				t.Fatalf("exit=%d, muốn 1 và báo ĐỔI TRẠNG THÁI TRÊN DEV (có thể) cho auth-anonymize-thu:\n%s", code, out)
			}
			khongCoGolden(t, dir, "auth-anonymize-thu", "auth-chung-sau")
			if got := n.cacSuKien(); len(got) != 1 {
				t.Errorf("NestJS giả nhận %q — script phải dừng ngay sau request có thể đổi trạng thái", got)
			}
		})
	}

	t.Run("status được phép: ghi golden, exit 0", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		// 500 chỉ với id của ID_500_KHONG_DOI (500 đến từ body-parser, isEmail ném).
		yaml := muc("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1") +
			muc("auth-login-110kb", "POST", "/api/v1/auth/login/", "500", "2") +
			muc("auth-register-a", "POST", "/api/v1/auth/register", "400", "3") +
			muc("auth-register-b", "POST", "/api/v1/auth/register?x=1", "409", "4") +
			muc("auth-register-email-surrogate", "POST", "/api/v1/auth/REGISTER", "500", "5") +
			// anonymize: 401, 403 (lát 2c).
			muc("auth-anonymize-a", "POST", pathAnonThu, "401", "9") +
			muc("auth-anonymize-b", "POST", "/api/v1/auth/khong-phai-uuid/Anonymize/", "403", "10") +
			// Ngoài các route ghi: status nào cũng ghi (chốt Set-Cookie của 2a vẫn giữ).
			muc("auth-chung-get-login", "GET", "/api/v1/auth/login", "201", "6") +
			muc("auth-chung-loginx", "POST", "/api/v1/auth/loginx", "201", "7") +
			muc("auth-refresh-201", "POST", "/api/v1/auth/refresh", "201", "8") +
			muc("auth-chung-get-anonymize", "GET", pathAnonThu, "201", "11")
		out, code, dir := chayCapture(t, n, yaml, envSeed...)
		if code != 0 || strings.Contains(out, "ĐỔI TRẠNG THÁI") {
			t.Fatalf("exit=%d, muốn 0 và không báo đổi trạng thái:\n%s", code, out)
		}
		for id, muon := range map[string]int{"auth-login-a": 400, "auth-login-110kb": 500, "auth-register-a": 400,
			"auth-register-b": 409, "auth-register-email-surrogate": 500, "auth-chung-get-login": 201, "auth-chung-loginx": 201,
			"auth-refresh-201": 201, "auth-anonymize-a": 401, "auth-anonymize-b": 403, "auth-chung-get-anonymize": 201} {
			if rec := docGoldenTam(t, dir, id); rec.Status != muon {
				t.Errorf("%s: golden ghi status %d, muốn %d", id, rec.Status, muon)
			}
		}
	})

	t.Run("login 429: dừng vì rate limit, không báo đổi trạng thái", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, dir := chayCapture(t, n, muc("auth-login-a", "POST", "/api/v1/auth/LOGIN", "429", "1")+sau)
		if code != 1 || !strings.Contains(out, "bị rate limit (429)") || strings.Contains(out, "ĐỔI TRẠNG THÁI") {
			t.Fatalf("exit=%d, muốn 1, báo rate limit, không báo đổi trạng thái:\n%s", code, out)
		}
		khongCoGolden(t, dir, "auth-login-a", "auth-chung-sau")
		if got := n.cacSuKien(); !slices.Equal(got, []string{"POST /api/v1/auth/LOGIN"}) {
			t.Errorf("NestJS giả nhận %q", got)
		}
	})
}

// Path của mục (kiem_muc, cùng luật với kiemPath của test/golden): phải mở đầu
// bằng "/" (absolute-form "http://…/api/v1/auth/login" thì Express vẫn khớp
// route login mà MAU_ROUTE_GHI_AUTH không thấy), và mục method ghi (khác
// GET/HEAD) không được có "#" (parseurl của Express cắt ở "#": route login vẫn
// khớp). Sai ⇒ exit 2 trước khi gọi mạng.
func TestCaptureGolden_PathLa_Exit2(t *testing.T) {
	canPythonYAML(t)
	for _, tc := range []struct{ ten, method, path, thongDiep string }{
		{"absolute-form tới login", "POST", "http://localhost:8100/api/v1/auth/login", "path phải mở đầu bằng"},
		{"không mở đầu bằng /", "POST", "api/v1/auth/register", "path phải mở đầu bằng"},
		{"POST login có #", "POST", "/api/v1/auth/login#x", "không được có '#'"},
		{"POST register có ?#", "POST", "/api/v1/auth/register?a#b", "không được có '#'"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			out, code, dir := chayCapture(t, n, mucThuStatus("auth-login-a", tc.method, tc.path, "400", "1"))
			if code != 2 || !strings.Contains(out, tc.thongDiep) {
				t.Fatalf("exit=%d, muốn 2 và báo %q:\n%s", code, tc.thongDiep, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("NestJS giả nhận %q — chốt path phải chạy trước mọi request", got)
			}
			khongCoGolden(t, dir, "auth-login-a")
		})
	}
	t.Run("GET có # vẫn chụp (products-reviews-thang)", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, _ := chayCapture(t, n, "- id: get-thang\n  method: GET\n  path: /api/v1/thu/x?limit=5#&x=1\n"+
			"  headers:\n    X-Thu-Status: '200'\n")
		if code != 0 {
			t.Fatalf("exit=%d, muốn 0:\n%s", code, out)
		}
	})
}

// Luật path của golden sống auth trong script (la_auth_song, MAU_PATH_AUTH_SONG;
// hợp đồng 2b §2 Task 9): mục Nest sống tới /api/v1/auth/* dù id không có tiền
// tố auth- (validation-* của SP0) cần đúng một X-Forwarded-For 10.120.5.<n>, và
// được dùng dải đó; kiểm trên cả file trước khi gọi mạng (exit 2).
func TestCaptureGolden_LuatPathAuthSong(t *testing.T) {
	canPythonYAML(t)
	envSeed := envDB(t, dbAuthSeed(t).Ten)
	t.Run("validation-* tới /auth/login thiếu XFF → exit 2 trước khi gọi mạng", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, _ := chayCapture(t, n, "- id: validation-a\n  method: POST\n  path: /api/v1/auth/login\n  body: '{}'\n")
		if code != 2 || !strings.Contains(out, "golden sống auth cần đúng một header X-Forwarded-For") {
			t.Fatalf("exit=%d, muốn 2 và báo thiếu X-Forwarded-For:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 0 {
			t.Errorf("mục sai luật mà vẫn gọi mạng: %q", got)
		}
	})
	t.Run("validation-* tới /auth/register dùng dải 10.120.5 → ghi golden", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, dir := chayCapture(t, n, "- id: validation-b\n  method: POST\n  path: /api/v1/auth/register\n  body: '{}'\n"+
			"  headers:\n    X-Thu-Status: '400'\n    X-Forwarded-For: '10.120.5.7'\n", envSeed...)
		if code != 0 {
			t.Fatalf("exit=%d, muốn 0:\n%s", code, out)
		}
		if rec := docGoldenTam(t, dir, "validation-b"); rec.Status != http.StatusBadRequest {
			t.Errorf("golden ghi status %d, muốn 400", rec.Status)
		}
	})
}

// Chốt tài khoản golden của auth-register-409 (hợp đồng 2b §2 Task 9; spec SP2
// §10.7): 409 chỉ ra khi user_049900@flashsale.com đã có trên dev — vắng (bị
// xoá, hay anonymize: email thành deleted-…@anonymized.local) thì POST register
// sống TẠO user, phiên và audit. Lượt có POST sống tới register (sau lọc
// CHI_MUC) đọc DB một lần, CHỈ ĐỌC, TRƯỚC mọi request: không đúng một dòng
// chưa anonymize (password '__anonymized__' hay deleted khác 0), hay không đọc
// được ⇒ exit 2, NestJS giả không nhận request nào. Database test đóng vai DB
// dev (envDB: PG_USER, PG_DB).
func TestCaptureGolden_ChotUser409(t *testing.T) {
	canPythonYAML(t)
	const email = "user_049900@flashsale.com"
	// /auth/Login (không phải /auth/login đúng chữ: route login giả của lượt
	// `auth`) tới route "/" của NestJS giả, như TestCaptureGolden_HauKiemTrangThai.
	yaml := mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1") +
		mucThuStatus("auth-register-409", "POST", "/api/v1/auth/register", "409", "2")
	dbSua := func(sql string) *testdb.DB {
		t.Helper()
		db := dbAuthSeed(t)
		if !strings.HasPrefix(db.Ten, "schema_selftest_") {
			t.Fatalf("database %q không phải database test — không sửa", db.Ten)
		}
		execSQL(t, db.Conn, sql)
		return db
	}
	vang := testdb.TaoDatabaseCoSchema(t)
	anDanh := dbSua(`UPDATE iam.users SET email = 'deleted-0123456789abcdef@anonymized.local', name = 'Deleted User',
  phone = NULL, avatar = NULL, password = '__anonymized__', deleted = 1, status = 0 WHERE email = '` + email + `'`)
	danhDau := dbSua(`UPDATE iam.users SET password = '__anonymized__', deleted = 1 WHERE email = '` + email + `'`)
	xoaMem := dbSua(`UPDATE iam.users SET deleted = 1 WHERE email = '` + email + `'`)

	for _, tc := range []struct {
		ten  string
		env  []string
		muon []string // chuỗi phải có trong output
	}{
		{"user vắng", envDB(t, vang.Ten), []string{email, "0 dòng"}},
		{"anonymize như UserAnonymizationService (email đổi)", envDB(t, anDanh.Ten), []string{email, "0 dòng"}},
		{"còn email nhưng đã anonymize", envDB(t, danhDau.Ten), []string{email, "1 dòng", "1 dòng đã anonymize"}},
		{"còn email nhưng deleted = 1", envDB(t, xoaMem.Ten), []string{email, "1 dòng đã anonymize"}},
		{"không đọc được DB (database không có)", nil, []string{email, "không đọc được"}},
	} {
		t.Run(tc.ten+" → exit 2, không gửi request nào", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			out, code, dir := chayCapture(t, n, yaml, tc.env...)
			if code != 2 {
				t.Fatalf("exit=%d, muốn 2:\n%s", code, out)
			}
			for _, m := range tc.muon {
				if !strings.Contains(out, m) {
					t.Errorf("output không có %q:\n%s", m, out)
				}
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("NestJS giả nhận %q — chốt phải chạy TRƯỚC mọi request", got)
			}
			khongCoGolden(t, dir, "auth-login-a", "auth-register-409")
		})
	}

	t.Run("user có (auth-seed.sql) → chụp, exit 0", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, dir := chayCapture(t, n, yaml, envDB(t, dbAuthSeed(t).Ten)...)
		if code != 0 {
			t.Fatalf("exit=%d, muốn 0:\n%s", code, out)
		}
		if rec := docGoldenTam(t, dir, "auth-register-409"); rec.Status != http.StatusConflict {
			t.Errorf("golden ghi status %d, muốn 409", rec.Status)
		}
		if got := n.cacSuKien(); len(got) != 2 {
			t.Errorf("NestJS giả nhận %q, muốn 2 request", got)
		}
	})

	t.Run("lượt không có POST register → không đọc DB", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		yamlLogin := mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1") +
			mucThuStatus("auth-chung-get-register", "GET", "/api/v1/auth/register", "200", "3")
		out, code, _ := chayCapture(t, n, yamlLogin) // PG_DB mặc định của lenhCapture: database không có
		if code != 0 {
			t.Fatalf("exit=%d, muốn 0 (lượt không có POST register không cần DB):\n%s", code, out)
		}
	})
}

// Lớp chốt 1 chạy TRONG script (B1-6, đợt sửa cuối lát 2b): lượt có POST sống
// tới login, register hay anonymize (route_ghi_auth, sau lọc CHI_MUC; anonymize
// từ lát 2c) chạy LENH_KIEM_LOP1 — mặc định `go test -short -count=1 -v -run
// '^TestYeuCauGoldenSong_' ./internal/iam/auth` — TRƯỚC mọi request mạng và
// trước khi đọc DB (kiem_user_409, kiem_anon_song); đỏ hay không chạy được ⇒
// exit 2, NestJS giả không nhận gì. lenhCapture đặt lệnh giả lenhLop1Gia cho
// các test khác; ca "lệnh mặc định" chạy go test thật trên requests.yaml của
// repo.
func TestCaptureGolden_Lop1TruocMoiRequest(t *testing.T) {
	canPythonYAML(t)
	lenhDo := func(t *testing.T) (string, string) {
		dau := filepath.Join(t.TempDir(), "lop1-da-chay")
		return "LENH_KIEM_LOP1=python3 -c \"import sys; open('" + dau + "', 'w').close(); print('FAIL giả của lớp 1'); sys.exit(1)\"", dau
	}
	for _, tc := range []struct{ ten, yaml string }{
		{"POST login", mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1")},
		{"POST register (trước cả chốt DB của 409)", mucThuStatus("auth-register-a", "POST", "/api/v1/auth/register", "400", "2")},
		{"POST login path biến thể có query", mucThuStatus("auth-login-b", "POST", "/API/v1/auth/login/?x=1", "400", "3")},
		{"POST anonymize (trước cả chốt DB của anonymize)", mucThuStatus("auth-anonymize-a", "POST", pathAnonThu, "403", "6")},
	} {
		t.Run(tc.ten+": lớp 1 đỏ → exit 2, không gửi request nào", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			env, dau := lenhDo(t)
			out, code, dir := chayCapture(t, n, tc.yaml, env)
			if code != 2 || !strings.Contains(out, "lớp chốt 1") || !strings.Contains(out, "FAIL giả của lớp 1") {
				t.Fatalf("exit=%d, muốn 2 và báo lớp chốt 1 đỏ:\n%s", code, out)
			}
			if _, err := os.Stat(dau); err != nil {
				t.Errorf("LENH_KIEM_LOP1 không chạy: %v", err)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("NestJS giả nhận %q — lớp 1 phải chạy trước mọi request", got)
			}
			khongCoGolden(t, dir, "auth-login-a", "auth-register-a", "auth-login-b", "auth-anonymize-a")
		})
	}
	t.Run("lượt không có POST login/register: không chạy lớp 1", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		env, dau := lenhDo(t)
		out, code, _ := chayCapture(t, n, mucThuStatus("auth-refresh-a", "POST", "/api/v1/auth/refresh", "401", "4")+
			mucThuStatus("auth-chung-get-login", "GET", "/api/v1/auth/login", "404", "5"), env)
		if code != 0 {
			t.Fatalf("exit=%d, muốn 0:\n%s", code, out)
		}
		if _, err := os.Stat(dau); err == nil {
			t.Error("lượt không có POST login/register mà vẫn chạy LENH_KIEM_LOP1")
		}
	})
	t.Run("lệnh mặc định (go test thật) xanh → chụp", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		// Lệnh mặc định viết tường minh: LENH_KIEM_LOP1 vắng với GOLDEN_DIR tạm
		// thì script exit 2 (T8-3, TestCaptureGolden_GoldenDirKhacRepo_Exit2).
		out, code, dir := chayCapture(t, n, mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1"),
			"LENH_KIEM_LOP1=go test -short -count=1 -v -run '^TestYeuCauGoldenSong_' ./internal/iam/auth")
		if code != 0 || !strings.Contains(out, "lớp chốt 1 xanh") || !strings.Contains(out, "TestYeuCauGoldenSong_") {
			t.Fatalf("exit=%d, muốn 0 và báo lớp chốt 1 xanh (go test thật):\n%s", code, out)
		}
		docGoldenTam(t, dir, "auth-login-a")
	})
}

// R2 (PR #32 "Việc để sau"; hợp đồng 2c §2 Task 8, §5 mục 4): lớp chốt 1 chỉ
// xanh khi output của LENH_KIEM_LOP1 có dòng "--- PASS: <tên> (" của
// TestYeuCauGoldenSong_KhongDoiTrangThai VÀ TestYeuCauGoldenSong_Anonymize —
// kể cả khi lệnh bị ghi đè. Lệnh exit 0 mà chỉ in "ok" (go test không -v, -run
// không khớp test nào), thiếu một dòng, dòng thụt lề (subtest), tên dài hơn hay
// --- FAIL ⇒ exit 2, NestJS giả không nhận request nào.
func TestCaptureGolden_Lop1DoiDongPass(t *testing.T) {
	canPythonYAML(t)
	const (
		passA = "--- PASS: TestYeuCauGoldenSong_KhongDoiTrangThai (0.01s)"
		passB = "--- PASS: TestYeuCauGoldenSong_Anonymize (0.01s)"
	)
	lenhIn := func(t *testing.T, dong ...string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "lop1.sh")
		noi := "#!/bin/sh\n"
		for _, d := range dong {
			noi += "printf '%s\\n' '" + d + "'\n"
		}
		if err := os.WriteFile(p, []byte(noi), 0o700); err != nil {
			t.Fatal(err)
		}
		return "LENH_KIEM_LOP1=" + p
	}
	envSeed := envDB(t, dbAuthSeed(t).Ten)
	yamlTheoRoute := map[string]string{
		"login":     mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1"),
		"register":  mucThuStatus("auth-register-a", "POST", "/api/v1/auth/register", "400", "2"),
		"anonymize": mucThuStatus("auth-anonymize-a", "POST", pathAnonThu, "403", "3"),
	}
	for _, tc := range []struct {
		ten  string
		dong []string
	}{
		{"chỉ ok (go test không -v)", []string{"ok  \tgithub.com/ddevtk/flash-sale-golang/internal/iam/auth\t0.05s"}},
		{"không in gì", nil},
		{"thiếu dòng Anonymize", []string{passA, "PASS", "ok"}},
		{"thiếu dòng KhongDoiTrangThai", []string{passB}},
		{"dòng thụt lề (subtest)", []string{"    " + passA, "    " + passB}},
		{"tên dài hơn", []string{passA, "--- PASS: TestYeuCauGoldenSong_Anonymize2 (0.00s)"}},
		{"test đỏ (dòng đỏ thay dòng đạt)", []string{passA, "--- FAIL: TestYeuCauGoldenSong_Anonymize (0.00s)"}},
	} {
		for _, route := range []string{"login", "register", "anonymize"} {
			t.Run(route+": "+tc.ten+" → exit 2, không gửi request nào", func(t *testing.T) {
				t.Parallel()
				n := taoNestGia(t)
				n.traLoi = traStatusThu
				out, code, dir := chayCapture(t, n, yamlTheoRoute[route], append([]string{lenhIn(t, tc.dong...)}, envSeed...)...)
				if code != 2 || !strings.Contains(out, "thiếu dòng") {
					t.Fatalf("exit=%d, muốn 2 và báo thiếu dòng PASS:\n%s", code, out)
				}
				if got := n.cacSuKien(); len(got) != 0 {
					t.Errorf("NestJS giả nhận %q — lớp 1 phải chặn trước mọi request", got)
				}
				khongCoGolden(t, dir, "auth-login-a", "auth-register-a", "auth-anonymize-a")
			})
		}
	}
	t.Run("đủ hai dòng PASS (thứ tự bất kỳ, kèm dòng khác) → chụp", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, dir := chayCapture(t, n, yamlTheoRoute["anonymize"],
			append([]string{lenhIn(t, "=== RUN x", passB, "    --- PASS: TestYeuCauGoldenSong_Anonymize/a (0.00s)", passA, "PASS")},
				envSeed...)...)
		if code != 0 || !strings.Contains(out, "lớp chốt 1 xanh") {
			t.Fatalf("exit=%d, muốn 0 và báo lớp chốt 1 xanh:\n%s", code, out)
		}
		if rec := docGoldenTam(t, dir, "auth-anonymize-a"); rec.Status != http.StatusForbidden {
			t.Errorf("golden ghi status %d, muốn 403", rec.Status)
		}
	})
}

// dbAuthSeedSua: database test nạp auth-seed.sql rồi chạy sql (chỉ sau khi
// kiểm tên database là database test) — đóng vai DB dev ở trạng thái hỏng.
func dbAuthSeedSua(t *testing.T, sql string) *testdb.DB {
	t.Helper()
	db := dbAuthSeed(t)
	if !strings.HasPrefix(db.Ten, "schema_selftest_") {
		t.Fatalf("database %q không phải database test — không sửa", db.Ten)
	}
	execSQL(t, db.Conn, sql)
	return db
}

// Lớp chốt 2 của golden sống anonymize (kiem_anon_song; hợp đồng 2c §2 Task 8;
// spec SP2 §13.4.2): lượt có POST sống tới anonymize (sau lọc CHI_MUC) đọc DB
// MỘT lần, CHỈ ĐỌC, sau lớp 1 và TRƯỚC mọi request: tài khoản golden phải là
// user_049900@flashsale.com, có đúng một dòng role USER chưa anonymize; mỗi uuid
// của UUID_DICH_ANON 0 dòng. Không đạt hay không đọc được ⇒ exit 2, NestJS giả
// không nhận request nào. Database test đóng vai DB dev (envDB: PG_USER,
// PG_DB); ca hỏng chỉ sửa database test.
func TestCaptureGolden_ChotAnonSong(t *testing.T) {
	canPythonYAML(t)
	const email = "user_049900@flashsale.com"
	yaml := mucThuStatus("auth-anonymize-a", "POST", pathAnonThu, "401", "1") +
		mucThuStatus("auth-anonymize-b", "POST", "/api/v1/auth/khong-phai-uuid/anonymize", "403", "2")
	vang := testdb.TaoDatabaseCoSchema(t)
	seller := dbAuthSeedSua(t, `UPDATE iam.users SET role = 'SELLER' WHERE email = '`+email+`'`)
	admin := dbAuthSeedSua(t, `UPDATE iam.users SET role = 'ADMIN' WHERE email = '`+email+`'`)
	danhDau := dbAuthSeedSua(t, `UPDATE iam.users SET password = '__anonymized__', deleted = 1 WHERE email = '`+email+`'`)
	xoaMem := dbAuthSeedSua(t, `UPDATE iam.users SET deleted = 1 WHERE email = '`+email+`'`)
	dichCo := dbAuthSeedSua(t, `INSERT INTO iam.users (id, email, password, name, role, status, deleted, created_at,
  updated_at) VALUES ('5b2c0000-0000-7000-8000-00000000dead', 'sp2-dich-co@flashsale.test', 'khong-phai-bcrypt',
  'uuid đích có dòng', 'USER', 1, 0, '2026-10-12 00:00:00.000', '2026-10-12 00:00:00.000')`)
	envSeed := envDB(t, dbAuthSeed(t).Ten)

	for _, tc := range []struct {
		ten  string
		env  []string
		muon []string // chuỗi phải có trong output
	}{
		{"user vắng", envDB(t, vang.Ten), []string{email, "0 dòng, 0 dòng USER"}},
		{"role SELLER", envDB(t, seller.Ten), []string{email, "1 dòng, 0 dòng USER"}},
		{"role ADMIN (Policies sẽ cho qua)", envDB(t, admin.Ten), []string{email, "1 dòng, 0 dòng USER"}},
		{"đã anonymize", envDB(t, danhDau.Ten), []string{email, "1 dòng, 0 dòng USER"}},
		{"deleted = 1", envDB(t, xoaMem.Ten), []string{email, "1 dòng, 0 dòng USER"}},
		{"uuid đích có dòng", envDB(t, dichCo.Ten), []string{"UUID_DICH_ANON", "có 1 dòng"}},
		{"không đọc được DB (database không có)", nil, []string{email, "không đọc được"}},
		{"GOLDEN_USER_EMAIL khác user_049900", append([]string{"GOLDEN_USER_EMAIL=sp2-admin@flashsale.test"}, envSeed...),
			[]string{"GOLDEN_USER_EMAIL", "sp2-admin@flashsale.test"}},
	} {
		t.Run(tc.ten+" → exit 2, không gửi request nào", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			out, code, dir := chayCapture(t, n, yaml, tc.env...)
			if code != 2 {
				t.Fatalf("exit=%d, muốn 2:\n%s", code, out)
			}
			for _, m := range tc.muon {
				if !strings.Contains(out, m) {
					t.Errorf("output không có %q:\n%s", m, out)
				}
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("NestJS giả nhận %q — chốt phải chạy TRƯỚC mọi request", got)
			}
			khongCoGolden(t, dir, "auth-anonymize-a", "auth-anonymize-b")
		})
	}

	t.Run("đạt (auth-seed.sql: user_049900 USER, uuid đích vắng) → chụp, exit 0", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, dir := chayCapture(t, n, yaml, envSeed...)
		if code != 0 || !strings.Contains(out, "lớp chốt 2 anonymize xanh") {
			t.Fatalf("exit=%d, muốn 0 và báo lớp chốt 2 anonymize xanh:\n%s", code, out)
		}
		for id, muon := range map[string]int{"auth-anonymize-a": 401, "auth-anonymize-b": 403} {
			if rec := docGoldenTam(t, dir, id); rec.Status != muon {
				t.Errorf("%s: golden ghi status %d, muốn %d", id, rec.Status, muon)
			}
		}
		if got := n.cacSuKien(); len(got) != 2 {
			t.Errorf("NestJS giả nhận %q, muốn 2 request", got)
		}
	})

	t.Run("lượt không có POST anonymize → không đọc DB", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, _ := chayCapture(t, n, mucThuStatus("auth-chung-get-anonymize", "GET", pathAnonThu, "404", "4")+
			mucThuStatus("auth-chung-anonymizex", "POST", pathAnonThu+"x", "404", "5")) // PG_DB mặc định: database không có
		if code != 0 || strings.Contains(out, "lớp chốt 2 anonymize") {
			t.Fatalf("exit=%d, muốn 0 và không chạy chốt 2 (lượt không có POST anonymize):\n%s", code, out)
		}
	})
}

// T8-3 của review lát 2c (từ 2b): lớp chốt 1 mặc định (go test
// TestYeuCauGoldenSong_*) kiểm requests.yaml CỦA REPO, không phải GOLDEN_DIR —
// lượt có POST sống tới login, register hay anonymize mà GOLDEN_DIR khác
// test/golden của repo ⇒ exit 2 TRƯỚC mọi I/O (không chạy lớp 1, không đọc DB,
// NestJS giả không nhận gì). Chỉ test của script (LENH_KIEM_LOP1 ghi đè) với
// NEST_UPSTREAM khác cổng sống 8000, 8100, 8180 được dùng GOLDEN_DIR tạm. Ca
// cổng sống: lớp 1 giả ĐỎ và PG_DB không có — chốt thiếu thì script vẫn dừng ở
// lớp 1 (thông điệp khác), không bao giờ gửi request tới :8100.
func TestCaptureGolden_GoldenDirKhacRepo_Exit2(t *testing.T) {
	canPythonYAML(t)
	lenhDanhDau := func(t *testing.T, exit int) (string, string) {
		dau := filepath.Join(t.TempDir(), "lop1-da-chay")
		return fmt.Sprintf("LENH_KIEM_LOP1=python3 -c \"import sys; open('%s', 'w').close(); "+
			"print('--- PASS: TestYeuCauGoldenSong_KhongDoiTrangThai (0.00s)'); "+
			"print('--- PASS: TestYeuCauGoldenSong_Anonymize (0.00s)'); sys.exit(%d)\"", dau, exit), dau
	}
	for _, tc := range []struct {
		ten, yaml string
		env       func(t *testing.T) ([]string, string)
	}{
		{"lệnh lớp 1 mặc định, POST login", mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1"),
			func(*testing.T) ([]string, string) { return []string{"LENH_KIEM_LOP1="}, "" }},
		{"lệnh lớp 1 mặc định, POST register", mucThuStatus("auth-register-a", "POST", "/api/v1/auth/register", "400", "2"),
			func(*testing.T) ([]string, string) { return []string{"LENH_KIEM_LOP1="}, "" }},
		{"lệnh lớp 1 mặc định, POST anonymize", mucThuStatus("auth-anonymize-a", "POST", pathAnonThu, "403", "3"),
			func(*testing.T) ([]string, string) { return []string{"LENH_KIEM_LOP1="}, "" }},
		{"lệnh ghi đè nhưng NEST_UPSTREAM cổng sống 8100", mucThuStatus("auth-anonymize-a", "POST", pathAnonThu, "403", "4"),
			func(t *testing.T) ([]string, string) {
				l, dau := lenhDanhDau(t, 1)
				return []string{l, "NEST_UPSTREAM=http://127.0.0.1:8100"}, dau
			}},
	} {
		t.Run(tc.ten+" → exit 2 trước mọi I/O", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			env, dau := tc.env(t)
			out, code, dir := chayCapture(t, n, tc.yaml, env...)
			if code != 2 || !strings.Contains(out, "GOLDEN_DIR") || !strings.Contains(out, "requests.yaml của repo") {
				t.Fatalf("exit=%d, muốn 2 và báo GOLDEN_DIR khác test/golden của repo:\n%s", code, out)
			}
			if strings.Contains(out, "lớp chốt 1 (") || strings.Contains(out, "lớp chốt 1 xanh") {
				t.Errorf("lớp chốt 1 đã chạy — chốt GOLDEN_DIR phải đứng trước:\n%s", out)
			}
			if dau != "" {
				if _, err := os.Stat(dau); err == nil {
					t.Error("LENH_KIEM_LOP1 đã chạy — chốt GOLDEN_DIR phải đứng trước")
				}
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("NestJS giả nhận %q — chốt phải chặn trước mọi request", got)
			}
			khongCoGolden(t, dir, "auth-login-a", "auth-register-a", "auth-anonymize-a")
		})
	}
	t.Run("lượt không POST login/register/anonymize: GOLDEN_DIR tạm vẫn chạy", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = traStatusThu
		out, code, _ := chayCapture(t, n, mucThuStatus("auth-refresh-a", "POST", "/api/v1/auth/refresh", "401", "5"),
			"LENH_KIEM_LOP1=")
		if code != 0 {
			t.Fatalf("exit=%d, muốn 0 (lượt không có route ghi auth):\n%s", code, out)
		}
	})
}
