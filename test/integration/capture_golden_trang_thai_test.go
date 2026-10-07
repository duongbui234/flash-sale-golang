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

import (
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
			// Ngoài hai route ghi: status nào cũng ghi (chốt Set-Cookie của 2a vẫn giữ).
			muc("auth-chung-get-login", "GET", "/api/v1/auth/login", "201", "6") +
			muc("auth-chung-loginx", "POST", "/api/v1/auth/loginx", "201", "7") +
			muc("auth-refresh-201", "POST", "/api/v1/auth/refresh", "201", "8")
		out, code, dir := chayCapture(t, n, yaml, envSeed...)
		if code != 0 || strings.Contains(out, "ĐỔI TRẠNG THÁI") {
			t.Fatalf("exit=%d, muốn 0 và không báo đổi trạng thái:\n%s", code, out)
		}
		for id, muon := range map[string]int{"auth-login-a": 400, "auth-login-110kb": 500, "auth-register-a": 400,
			"auth-register-b": 409, "auth-register-email-surrogate": 500, "auth-chung-get-login": 201, "auth-chung-loginx": 201,
			"auth-refresh-201": 201} {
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
// tới login hay register (route_ghi_auth, sau lọc CHI_MUC) chạy LENH_KIEM_LOP1
// — mặc định `go test -short -count=1 -run '^TestYeuCauGoldenSong_'
// ./internal/iam/auth` — TRƯỚC mọi request mạng và trước khi đọc DB
// (kiem_user_409); đỏ hay không chạy được ⇒ exit 2, NestJS giả không nhận gì.
// lenhCapture đặt LENH_KIEM_LOP1=true cho các test khác; ca "lệnh mặc định"
// chạy go test thật trên requests.yaml của repo.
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
			khongCoGolden(t, dir, "auth-login-a", "auth-register-a", "auth-login-b")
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
		out, code, dir := chayCapture(t, n, mucThuStatus("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1"), "LENH_KIEM_LOP1=")
		if code != 0 || !strings.Contains(out, "lớp chốt 1 xanh") || !strings.Contains(out, "TestYeuCauGoldenSong_") {
			t.Fatalf("exit=%d, muốn 0 và báo lớp chốt 1 xanh (go test thật):\n%s", code, out)
		}
		docGoldenTam(t, dir, "auth-login-a")
	})
}
