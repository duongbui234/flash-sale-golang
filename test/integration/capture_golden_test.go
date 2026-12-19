package integration

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// scripts/capture-golden.sh với mục `auth` (spec SP1 §11.2, §11.6). Test ở đây
// chạy CHÍNH script đó — bash + python3 + PyYAML, không cần Postgres hay Redis —
// với một NestJS GIẢ (httptest) và GOLDEN_DIR trỏ vào thư mục tạm, nên không
// đăng nhập tài khoản thật nào và không đụng golden của repo. Khoá các điều mà
// một lượt chụp thật không được sai:
//   - login ĐÚNG MỘT lần mỗi lượt, trước request đầu tiên, chỉ khi lượt có mục
//     `auth`; logout LUÔN được gọi, kể cả khi lượt chụp hỏng giữa chừng;
//   - login hỏng thì dừng, không thử lại;
//   - Authorization chỉ gắn lúc gửi; golden ghi `request.auth`, không ghi
//     token; token, cookie và mật khẩu không xuất hiện ở file ra hay output;
//   - tài khoản và mật khẩu chỉ đến từ biến môi trường.
//
// Mật khẩu, token và cookie dưới đây đều GIẢ, sinh ngẫu nhiên mỗi lần chạy.

const captureGoldenSh = "scripts/capture-golden.sh" // chạy với cmd.Dir = gốc repo

// pgDBKhongCo: PG_DB mặc định của lenhCapture — tên không khớp database nào.
const pgDBKhongCo = "khong_co_database_cua_test_capture"

// nestGia: NestJS giả, ghi lại mọi request theo thứ tự nhận. Ba trường cấu
// hình đặt TRƯỚC khi chạy script (server chưa nhận request nào), đọc trong
// handler.
type nestGia struct {
	srv                  *httptest.Server
	matKhau              string // mật khẩu "đúng" của mọi tài khoản
	token, refresh, xsrf string

	cho        time.Duration // ngủ trước khi trả /api/v1/thu/cham (ca bị ngắt giữa lượt)
	khongXSRF  bool          // login 201 nhưng không có cookie XSRF-TOKEN
	thieuToken bool          // login 201 nhưng thân không có data.accessToken
	// khiNhan (nếu có) chạy khi route mặc định nhận request, trước khi trả —
	// ca Nest ghi Redis trong lúc xử lý (capture_golden_search_test.go).
	khiNhan func(*http.Request)
	// traLoi (nếu có) chạy sau khiNhan; trả true khi nó đã tự viết response —
	// ca TokenBucket theo X-Forwarded-For (capture_golden_search_test.go).
	traLoi func(http.ResponseWriter, *http.Request) bool

	mu      sync.Mutex
	suKien  []string      // "login <email>", "logout", "<METHOD> <path[?query]> [<Authorization>]"
	logouts []http.Header // header của từng lần logout
}

func taoNestGia(t *testing.T) *nestGia {
	t.Helper()
	h := randSuffix(t)
	n := &nestGia{
		matKhau: "mat-khau-gia-" + h,
		token:   "token-gia-" + h,
		refresh: "refresh-gia-" + h,
		xsrf:    "xsrf-gia-" + h,
	}
	ghi := func(s string) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.suKien = append(n.suKien, s)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Email, Password string }
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &b)
		ghi("login " + b.Email)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if b.Password != n.matKhau {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, httpxtest.Loi(401, "Email hoặc mật khẩu không đúng"))
			return
		}
		// Đúng dạng KS1b mảng golden JWT §1.2: 201, refreshToken HttpOnly có
		// Path riêng, XSRF-TOKEN Path=/, accessToken trong data.
		w.Header().Add("Set-Cookie", "refreshToken="+n.refresh+"; Max-Age=604800; Path=/api/v1/auth/refresh; HttpOnly; SameSite=Lax")
		if !n.khongXSRF {
			w.Header().Add("Set-Cookie", "XSRF-TOKEN="+n.xsrf+"; Max-Age=604800; Path=/; SameSite=Strict")
		}
		w.WriteHeader(http.StatusCreated)
		if n.thieuToken {
			// 201 nên PHIÊN ĐÃ ĐƯỢC TẠO, nhưng thân không dùng được.
			_, _ = io.WriteString(w, `{"success":true,"data":{"permissions":[]},"msg":"Đăng nhập thành công"}`)
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"data":{"accessToken":"`+n.token+`","permissions":[]},"msg":"Đăng nhập thành công"}`)
	})
	mux.HandleFunc("POST /api/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		ghi("logout")
		n.mu.Lock()
		n.logouts = append(n.logouts, r.Header.Clone())
		n.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"success":true,"data":null,"msg":"Đăng xuất thành công"}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		ghi(strings.TrimSpace(r.Method + " " + r.URL.RequestURI() + " " + authz))
		if n.khiNhan != nil {
			n.khiNhan(r)
		}
		if n.traLoi != nil && n.traLoi(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/api/v1/thu/trang": // danh sách 3 trang, nối bằng query cursor
			var next any // trang cuối (cursor p3) hay cursor lạ ⇒ null
			switch r.URL.Query().Get("cursor") {
			case "":
				next = cursorGia("p2")
			case cursorGia("p2"):
				next = cursorGia("p3")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true,
				"data": map[string]any{"items": []int{1}, "nextCursor": next}, "msg": "ok"})
		case "/api/v1/thu/cursor-la": // nextCursor không phải base64url
			_, _ = io.WriteString(w, `{"success":true,"data":{"items":[1],"nextCursor":"a+b/c="},"msg":"ok"}`)
		case "/api/v1/thu/429":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, httpxtest.Loi(429, "Quá nhiều request."))
		case "/api/v1/thu/401": // phiên bị đá / token hết hạn giữa lượt
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, httpxtest.Loi(401, "Token không tồn tại"))
		case "/api/v1/thu/cham": // trả chậm: ca gửi tín hiệu giữa lượt
			time.Sleep(n.cho)
			_, _ = io.WriteString(w, `{"success":true,"data":{"ok":1},"msg":"ok"}`)
		case "/api/v1/thu/vong": // vọng lại header Authorization trong thân
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": authz, "msg": "ok"})
		default:
			_, _ = io.WriteString(w, `{"success":true,"data":{"ok":1},"msg":"ok"}`)
		}
	})
	n.srv = httptest.NewServer(mux)
	t.Cleanup(n.srv.Close)
	return n
}

// cursorGia: cursor đúng dạng Nest (base64url không padding của JSON {id,
// createdAt}) — bắt đầu bằng "eyJ" như một JWT nhưng không có dấu chấm.
func cursorGia(id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(`{"id":"` + id + `","createdAt":"2026-09-01T00:00:00.000Z"}`))
}

func (n *nestGia) cacSuKien() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.suKien)
}

// canPythonYAML: script cần python3 + PyYAML. Thiếu thì Skip ở -short (make
// test trên máy không chụp golden), Fatal ở make test-int (CI cài sẵn).
func canPythonYAML(t *testing.T) {
	t.Helper()
	if err := exec.Command("python3", "-c", "import yaml").Run(); err != nil {
		if testing.Short() {
			t.Skipf("thiếu python3 hoặc PyYAML (%v) — bỏ qua ở -short", err)
		}
		t.Fatalf("thiếu python3 hoặc PyYAML (%v) — scripts/capture-golden.sh không chạy được", err)
	}
}

// chayCapture ghi requests.yaml vào một GOLDEN_DIR tạm rồi chạy script với n là
// NestJS. Môi trường: bỏ hết biến tài khoản/mật khẩu thật của phiên (nạp từ
// .env), chỉ giữ những gì env đưa vào. Trả output gộp, exit code và GOLDEN_DIR.
func chayCapture(t *testing.T, n *nestGia, yamlReqs string, env ...string) (string, int, string) {
	t.Helper()
	dir := taoGoldenDirTam(t, yamlReqs)
	cmd := lenhCapture(t, n, dir, env...)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0, dir
	case errors.As(err, &ee):
		return string(out), ee.ExitCode(), dir
	default:
		t.Fatalf("không chạy được %s: %v", captureGoldenSh, err)
		return "", -1, ""
	}
}

// taoGoldenDirTam: một GOLDEN_DIR tạm chỉ có requests.yaml.
func taoGoldenDirTam(t *testing.T, yamlReqs string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "requests.yaml"), []byte(yamlReqs), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// lenhCapture dựng lệnh chạy script với n là NestJS và dir là GOLDEN_DIR. Môi
// trường: bỏ hết biến tài khoản/mật khẩu thật của phiên (nạp từ .env), chỉ giữ
// những gì env đưa vào.
func lenhCapture(t *testing.T, n *nestGia, dir string, env ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(captureGoldenSh)
	cmd.Dir = "../.."
	boQua := []string{"SEED_USER_PASSWORD=", "SMOKE_USER_PASSWORD=", "SMOKE_USER_EMAIL=",
		"GOLDEN_USER_EMAIL=", "CHI_MUC=", "CHUP_TOAN_BO=", "NEST_UPSTREAM=", "GOLDEN_DIR=", "LENH_KIEM_LOP1="}
	for _, kv := range os.Environ() {
		if !slices.ContainsFunc(boQua, func(p string) bool { return strings.HasPrefix(kv, p) }) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	// Mặc định chụp toàn bộ có cờ rõ ràng: script exit 2 khi thiếu CHI_MUC mà không
	// có cờ này. Test của chính chốt đó (capture_golden_chi_muc_test.go) ghi đè
	// "CHUP_TOAN_BO=" ở env.
	cmd.Env = append(cmd.Env, "NEST_UPSTREAM="+n.srv.URL, "GOLDEN_DIR="+dir, "CHUP_TOAN_BO=1")
	// Test không bao giờ đọc DB dev: mặc định PG_DB là database không có (chốt
	// user_049900 của lượt có POST register, dump fixture ⇒ không đọc được).
	// Test cần DB thì truyền envDB(t, <database test>) — biến sau đè biến trước.
	cmd.Env = append(cmd.Env, "PG_DB="+pgDBKhongCo)
	// Lớp chốt 1 (go test -v TestYeuCauGoldenSong_* trên requests.yaml của repo)
	// chạy trước lượt có POST login/register/anonymize: test dùng lệnh giả in
	// đúng hai dòng PASS mà script đòi (R2, lenhLop1Gia), trừ test của chính
	// chốt đó (capture_golden_trang_thai_test.go) ghi đè ở env.
	cmd.Env = append(cmd.Env, lenhLop1Gia)
	cmd.Env = append(cmd.Env, env...)
	return cmd
}

// lenhLop1Gia: LENH_KIEM_LOP1 giả — exit 0 và in hai dòng "--- PASS" mà
// kiem_lop1 của script đòi (DONG_PASS_LOP1; R2 của lát 2c, hợp đồng 2c §2 Task
// 8), không chạy go test.
const lenhLop1Gia = "LENH_KIEM_LOP1=python3 -c \"print('--- PASS: TestYeuCauGoldenSong_KhongDoiTrangThai (0.00s)'); " +
	"print('--- PASS: TestYeuCauGoldenSong_Anonymize (0.00s)')\""

// khongCoGolden: các id KHÔNG được có file golden trong dir.
func khongCoGolden(t *testing.T, dir string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if _, err := os.Stat(filepath.Join(dir, "responses", id+".json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("golden %q được ghi dù không được phép (%v)", id, err)
		}
	}
}

// khongRo: không chuỗi bí mật nào của n (và các chuỗi thêm) nằm trong output
// hay trong bất kỳ file nào script ghi ra.
func khongRo(t *testing.T, n *nestGia, out, dir string, them ...string) {
	t.Helper()
	biMat := append([]string{n.matKhau, n.token, n.refresh, n.xsrf}, them...)
	kiem := func(ten, noiDung string) {
		for _, b := range biMat {
			if strings.Contains(noiDung, b) {
				t.Errorf("%s chứa một chuỗi bí mật (mật khẩu, token hoặc cookie)", ten)
			}
		}
	}
	kiem("output của script", out)
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "requests.yaml" {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		kiem(p, string(raw))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func docGoldenTam(t *testing.T, dir, id string) golden.Record {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "responses", id+".json"))
	if err != nil {
		t.Fatalf("golden %q không được ghi: %v", id, err)
	}
	var rec golden.Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("golden %q hỏng: %v", id, err)
	}
	return rec
}

const reqsCoAuth = `
- id: mo
  method: GET
  path: /api/v1/thu/mo
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: kin-thua
  method: GET
  path: /api/v1/thu/kin-thua
  auth: golden-thua
  headers:
    X-Thu: '1'
- id: rac
  method: GET
  path: /api/v1/thu/rac
  headers:
    Authorization: 'Bearer rac'
`

func TestCaptureGolden_MucAuth(t *testing.T) {
	canPythonYAML(t)

	t.Run("login một lần trước request đầu, gắn header lúc gửi, logout sau cùng, golden không có token", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqsCoAuth, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		muon := []string{
			"login user_049900@flashsale.com",
			"GET /api/v1/thu/mo",
			"GET /api/v1/thu/kin Bearer " + n.token,
			"GET /api/v1/thu/kin-thua Bearer " + n.token + " thua",
			"GET /api/v1/thu/rac Bearer rac",
			"logout",
		}
		if got := n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %d request, muốn %d theo đúng thứ tự login → các mục → logout", len(got), len(muon))
		}
		// Logout như capture_session_revoked của SP0: Bearer + cookie của lần
		// login + header X-XSRF-TOKEN bằng cookie XSRF-TOKEN (CsrfGuard).
		if len(n.logouts) != 1 {
			t.Fatalf("logout được gọi %d lần, muốn đúng 1", len(n.logouts))
		}
		lo := n.logouts[0]
		if lo.Get("Authorization") != "Bearer "+n.token || lo.Get("X-Xsrf-Token") != n.xsrf ||
			!strings.Contains(lo.Get("Cookie"), "XSRF-TOKEN="+n.xsrf) ||
			!strings.Contains(lo.Get("Cookie"), "refreshToken="+n.refresh) {
			t.Error("logout thiếu Bearer, cookie của phiên, hoặc header X-XSRF-TOKEN khác cookie")
		}
		for id, auth := range map[string]string{"mo": "", "kin": golden.AuthGolden, "kin-thua": golden.AuthGoldenThua, "rac": ""} {
			rec := docGoldenTam(t, dir, id)
			if rec.Request.Auth != auth || rec.Status != http.StatusOK {
				t.Errorf("golden %q: auth = %q, status = %d; muốn auth %q, status 200", id, rec.Request.Auth, rec.Status, auth)
			}
			if _, co := rec.Request.Headers["Authorization"]; co != (id == "rac") {
				t.Errorf("golden %q: request.headers có Authorization = %v", id, co)
			}
		}
		if rec := docGoldenTam(t, dir, "kin-thua"); rec.Request.Headers["X-Thu"] != "1" {
			t.Errorf("golden kin-thua mất header tự khai: %v", rec.Request.Headers)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("lượt không có mục auth thì không login", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		// CHI_MUC chỉ giữ mục "mo" và không có biến mật khẩu nào: vẫn phải chạy được.
		out, code, _ := chayCapture(t, n, reqsCoAuth, "CHI_MUC=mo")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got, muon := n.cacSuKien(), []string{"GET /api/v1/thu/mo"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
	})

	t.Run("GOLDEN_USER_EMAIL đổi tài khoản; mật khẩu mặc định lấy SMOKE_USER_PASSWORD", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqsCoAuth, "CHI_MUC=kin",
			"GOLDEN_USER_EMAIL=user_049950@flashsale.com", "SMOKE_USER_PASSWORD="+n.matKhau)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 4 || got[0] != "login user_049950@flashsale.com" || got[3] != "logout" {
			t.Errorf("NestJS giả nhận %d request, muốn login user_049950 → 2 mục → logout", len(got))
		}
		khongRo(t, n, out, dir)
	})

	t.Run("hỏng giữa chừng (429) vẫn logout, mục sau không được chụp", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, `
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: bi-429
  method: GET
  path: /api/v1/thu/429
- id: sau
  method: GET
  path: /api/v1/thu/sau
`, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 1 || !strings.Contains(out, "bi-429 bị rate limit (429)") {
			t.Fatalf("exit=%d, muốn 1 và báo 429:\n%s", code, out)
		}
		got := n.cacSuKien()
		if len(got) != 4 || got[0] != "login user_049900@flashsale.com" || got[2] != "GET /api/v1/thu/429" || got[3] != "logout" {
			t.Errorf("NestJS giả nhận %d request; muốn login → kin → 429 → logout (không có mục `sau`)", len(got))
		}
		if _, err := os.Stat(filepath.Join(dir, "responses", "bi-429.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("mục bị 429 mà vẫn ghi golden (%v)", err)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("response vọng lại token: không ghi golden, vẫn logout", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, `
- id: vong
  method: GET
  path: /api/v1/thu/vong
  auth: golden
`, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 1 || !strings.Contains(out, "KHÔNG ghi") {
			t.Fatalf("exit=%d, muốn 1 và từ chối ghi:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 3 || got[2] != "logout" {
			t.Errorf("NestJS giả nhận %d request, muốn login → vong → logout", len(got))
		}
		if _, err := os.Stat(filepath.Join(dir, "responses", "vong.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("golden chứa token mà vẫn được ghi (%v)", err)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("login 401: dừng ngay, không thử lại, không chụp gì", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		sai := "mat-khau-sai-" + randSuffix(t)
		out, code, dir := chayCapture(t, n, reqsCoAuth, "SEED_USER_PASSWORD="+sai)
		if code != 1 || !strings.Contains(out, "login user_049900@flashsale.com thất bại (status=401)") {
			t.Fatalf("exit=%d, muốn 1 và báo login thất bại:\n%s", code, out)
		}
		if got, muon := n.cacSuKien(), []string{"login user_049900@flashsale.com"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %d request, muốn đúng 1 lần login", len(got))
		}
		khongRo(t, n, out, dir, sai)
	})

	t.Run("thiếu biến mật khẩu: exit 2 trước khi gọi mạng", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, _ := chayCapture(t, n, reqsCoAuth)
		if code != 2 || !strings.Contains(out, "SEED_USER_PASSWORD") || !strings.Contains(out, "SMOKE_USER_PASSWORD") {
			t.Fatalf("exit=%d, muốn 2 và nêu tên hai biến:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 0 {
			t.Errorf("thiếu mật khẩu mà vẫn gọi mạng: %d request", len(got))
		}
	})

	for _, tc := range []struct{ name, muc, loi string }{
		{"auth lạ", "  auth: access\n", "auth 'access' không hợp lệ"},
		{"auth kèm special", "  auth: golden\n  special: login-logout-reuse\n", "không được kèm special"},
		{"auth kèm header Authorization", "  auth: golden\n  headers:\n    authorization: 'Bearer rac'\n", "không được tự khai header Authorization"},
		{"token thật trong headers", "  headers:\n    Authorization: 'Bearer eyJ-dang-token-that'\n", "dạng token thật"},
		{"special không rõ", "  special: khong-co\n", "special case không rõ"},
	} {
		t.Run("mục sai luật: "+tc.name+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			reqs := "- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n- id: sai\n  method: GET\n  path: /api/v1/thu/sai\n" + tc.muc
			out, code, _ := chayCapture(t, n, reqs, "SEED_USER_PASSWORD="+n.matKhau)
			if code != 2 || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 và chứa %q:\n%s", code, tc.loi, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("mục sai luật mà vẫn gọi mạng: %d request", len(got))
			}
		})
	}
}

// Ca special login-logout-reuse (golden authn-401-session-revoked của SP0):
// từ lát 2a (spec SP2 §11.3, hợp đồng 2a Task 13) login bằng tài khoản golden
// như mục `auth` — GOLDEN_USER_EMAIL (mặc định user_049900), mật khẩu
// SEED_USER_PASSWORD (mặc định SMOKE_USER_PASSWORD) — trong một phiên riêng;
// không còn đọc SMOKE_USER_EMAIL. Tài khoản lẫn mật khẩu đều đến từ biến môi
// trường — script không còn hằng nào ngoài email golden mặc định.
func TestCaptureGolden_SpecialDungTaiKhoanGolden(t *testing.T) {
	canPythonYAML(t)
	const reqs = `
- id: thu-hoi
  method: GET
  path: /api/v1/cart
  special: login-logout-reuse
`
	t.Run("login → logout → gửi lại token đã thu hồi, bằng GOLDEN_USER_EMAIL", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqs, "GOLDEN_USER_EMAIL=golden-gia@flashsale.com",
			"SEED_USER_PASSWORD="+n.matKhau, "SMOKE_USER_EMAIL=smoke-gia@flashsale.com")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		muon := []string{"login golden-gia@flashsale.com", "logout", "GET /api/v1/cart Bearer " + n.token}
		if got := n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %d request, muốn login golden-gia → logout → GET /api/v1/cart", len(got))
		}
		if rec := docGoldenTam(t, dir, "thu-hoi"); rec.Request.Special != "login-logout-reuse" || len(rec.Request.Headers) != 0 {
			t.Errorf("golden thu-hoi ghi request %+v", rec.Request)
		}
		khongRo(t, n, out, dir)
	})

	t.Run("mặc định user_049900, mật khẩu từ SMOKE_USER_PASSWORD", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, reqs, "SMOKE_USER_PASSWORD="+n.matKhau)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 3 || got[0] != "login user_049900@flashsale.com" || got[1] != "logout" {
			t.Errorf("NestJS giả nhận %d request, muốn login user_049900 → logout → GET", len(got))
		}
		khongRo(t, n, out, dir)
	})

	t.Run("thiếu mật khẩu: exit 2 trước khi gọi mạng", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, _ := chayCapture(t, n, reqs, "SMOKE_USER_EMAIL=smoke-gia@flashsale.com")
		if code != 2 || !strings.Contains(out, "SEED_USER_PASSWORD") || !strings.Contains(out, "SMOKE_USER_PASSWORD") {
			t.Fatalf("exit=%d, muốn 2 và nêu SEED_USER_PASSWORD, SMOKE_USER_PASSWORD:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 0 {
			t.Errorf("thiếu biến mà vẫn gọi mạng: %d request", len(got))
		}
	})
}

// M1: tín hiệu gửi vào PID của script phải tới thẳng python (script `exec
// python3 -`), nếu không thì bash chết mà python mồ côi vẫn chạy tiếp: gọi
// NestJS và GHI ĐÈ golden cho tới hết lượt. Đây là ca tương ứng của
// TestRebuildProductView_BiNgat_VanLogout bên script rebuild.
func TestCaptureGolden_BiNgat_VanLogout(t *testing.T) {
	canPythonYAML(t)
	if testing.Short() {
		t.Skip("chờ thật 2 giây — bỏ qua ở chế độ -short")
	}
	n := taoNestGia(t)
	n.cho = 2 * time.Second
	dir := taoGoldenDirTam(t, `
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: cham
  method: GET
  path: /api/v1/thu/cham
- id: sau
  method: GET
  path: /api/v1/thu/sau
`)
	cmd := lenhCapture(t, n, dir, "SEED_USER_PASSWORD="+n.matKhau)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("không chạy được %s: %v", captureGoldenSh, err)
	}
	// Đợi NestJS giả nhận mục chậm rồi mới ngắt.
	han := time.Now().Add(20 * time.Second)
	for !slices.Contains(n.cacSuKien(), "GET /api/v1/thu/cham") {
		if time.Now().After(han) {
			_ = cmd.Process.Kill()
			t.Fatalf("script không tới mục `cham`; output:\n%s", buf.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("gửi SIGTERM: %v", err)
	}
	err := cmd.Wait() // Wait xong thì buf mới đủ
	out := buf.String()
	var ee *exec.ExitError
	code := 0
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("chờ script: %v", err)
	}
	if code != 143 {
		t.Errorf("exit=%d, muốn 143 (128+SIGTERM):\n%s", code, out)
	}
	muon := []string{
		"login user_049900@flashsale.com",
		"GET /api/v1/thu/kin Bearer " + n.token,
		"GET /api/v1/thu/cham",
		"logout",
	}
	if got := n.cacSuKien(); !slices.Equal(got, muon) {
		t.Errorf("NestJS giả nhận %q; muốn login → kin → cham → logout (không có mục `sau`)", got)
	}
	// Mục đang dở lúc nhận tín hiệu và mục sau nó KHÔNG được ghi.
	khongCoGolden(t, dir, "cham", "sau")
	if _, err := os.Stat(filepath.Join(dir, "responses", "kin.json")); err != nil {
		t.Errorf("mục chụp xong trước tín hiệu phải còn: %v", err)
	}
	khongRo(t, n, out, dir)
}

// M3(a): phiên bị đá hoặc token hết hạn giữa lượt ⇒ mọi mục `auth` còn lại
// nhận 401. Chốt §11.6 miễn `auth` cho status 401, tức mục CÓ `auth` không bao
// giờ hợp lệ ở 401: dừng với lỗi rõ ràng, KHÔNG ghi đè golden 200 bằng 401.
func TestCaptureGolden_MucAuthNhan401_KhongGhiGolden(t *testing.T) {
	canPythonYAML(t)
	n := taoNestGia(t)
	out, code, dir := chayCapture(t, n, `
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: kin-401
  method: GET
  path: /api/v1/thu/401
  auth: golden
- id: sau
  method: GET
  path: /api/v1/thu/sau
`, "SEED_USER_PASSWORD="+n.matKhau)
	if code != 1 || !strings.Contains(out, "kin-401") || !strings.Contains(out, "401") {
		t.Fatalf("exit=%d, muốn 1 và báo mục `auth` nhận 401:\n%s", code, out)
	}
	if got := n.cacSuKien(); len(got) != 4 || got[3] != "logout" {
		t.Errorf("NestJS giả nhận %q; muốn login → kin → kin-401 → logout", got)
	}
	khongCoGolden(t, dir, "kin-401", "sau")
	khongRo(t, n, out, dir)
}

// M3(b), M8: login 201 (PHIÊN ĐÃ TẠO) nhưng thiếu cookie XSRF-TOKEN. CsrfGuard
// của Nest là double-submit không trạng thái, nên cặp tự sinh cũng logout
// được — như class Phien của scripts/rebuild-product-view.sh. Thà vậy còn hơn
// bỏ dở với một phiên sống 7 ngày.
func TestCaptureGolden_LoginThieuXSRF_TuSinhVanLogout(t *testing.T) {
	canPythonYAML(t)
	n := taoNestGia(t)
	n.khongXSRF = true
	out, code, dir := chayCapture(t, n, reqsCoAuth, "CHI_MUC=kin", "SEED_USER_PASSWORD="+n.matKhau)
	if code != 0 || !strings.Contains(out, "CẢNH BÁO") || !strings.Contains(out, "XSRF-TOKEN") {
		t.Fatalf("exit=%d, muốn 0 và một dòng CẢNH BÁO về XSRF-TOKEN:\n%s", code, out)
	}
	if len(n.logouts) != 1 {
		t.Fatalf("logout được gọi %d lần, muốn đúng 1", len(n.logouts))
	}
	lo := n.logouts[0]
	tu := lo.Get("X-Xsrf-Token")
	if tu == "" || !strings.Contains(lo.Get("Cookie"), "XSRF-TOKEN="+tu) {
		t.Errorf("logout thiếu cặp cookie/header XSRF tự sinh: cookie=%q", lo.Get("Cookie"))
	}
	khongRo(t, n, out, dir, tu)
}

// M3(c), M8: login 201 nhưng thân không có data.accessToken — không cứu được
// phiên (không có token), nhưng phải in CẢNH BÁO "phiên còn trong Redis" thay
// vì traceback.
func TestCaptureGolden_LoginThieuAccessToken_CanhBaoKhongTraceback(t *testing.T) {
	canPythonYAML(t)
	n := taoNestGia(t)
	n.thieuToken = true
	out, code, dir := chayCapture(t, n, reqsCoAuth, "CHI_MUC=kin", "SEED_USER_PASSWORD="+n.matKhau)
	if code != 1 || !strings.Contains(out, "accessToken") || !strings.Contains(out, "phiên") {
		t.Fatalf("exit=%d, muốn 1 và báo thiếu data.accessToken:\n%s", code, out)
	}
	if strings.Contains(out, "Traceback") {
		t.Errorf("script ném traceback thay vì báo lỗi:\n%s", out)
	}
	if got, muon := n.cacSuKien(), []string{"login user_049900@flashsale.com"}; !slices.Equal(got, muon) {
		t.Errorf("NestJS giả nhận %q, muốn đúng một lần login", got)
	}
	khongCoGolden(t, dir, "kin")
}

// M0 (phần Python): vòng kiểm trước-khi-gọi-mạng chỉ neo `^Bearer eyJ` trên
// headers.Authorization, nên chính ba dạng header lát 1b.2 ghi lại (hai dấu
// cách, scheme thường, tab) và mọi vị trí khác (Cookie, body, note) đều lọt.
// Quét mẫu JWT ba phần trên cả mục — cùng luật với kiemRoToken của Go.
func TestCaptureGolden_QuetJWTTrenToanMuc(t *testing.T) {
	canPythonYAML(t)
	// Ghép mảnh: mã nguồn không chứa chuỗi khớp mẫu JWT ba phần, nên lượt quét bí
	// mật của hợp đồng 2a (regex JWT trên mọi file đổi) không báo nhầm token giả này.
	const jwt = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9" + "." + "eyJzdWIiOiJnaWEiLCJzaWQiOiJnaWEifQ.chu-ky-gia-khong-that"
	for _, tc := range []struct{ name, muc string }{
		{"Authorization hai dấu cách", "  headers:\n    Authorization: 'Bearer  " + jwt + "'\n"},
		{"Authorization scheme thường", "  headers:\n    authorization: 'bearer " + jwt + "'\n"},
		{"Cookie", "  headers:\n    Cookie: 'refreshToken=" + jwt + "'\n"},
		{"note", "  note: 'token dùng khi probe: " + jwt + "'\n"},
	} {
		t.Run(tc.name+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			reqs := "- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n- id: ro\n  method: GET\n  path: /api/v1/thu/ro\n" + tc.muc
			out, code, _ := chayCapture(t, n, reqs, "SEED_USER_PASSWORD="+n.matKhau)
			if code != 2 || !strings.Contains(out, "dạng JWT") {
				t.Fatalf("exit=%d, muốn 2 và báo chuỗi dạng JWT:\n%s", code, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("mục rò token mà vẫn gọi mạng: %d request", len(got))
			}
		})
	}
}

// T3(b): mục khai `auth` bằng CHUỖI RỖNG xử như không khai, đúng luật kiemAuth
// của Go (Auth ∈ {"", "golden", "golden-thua"}). Trước đây script coi chuỗi
// rỗng là giá trị lạ và exit 2, nên `make test` xanh mà lượt chụp vẫn hỏng.
func TestCaptureGolden_AuthRong_NhuKhongKhai(t *testing.T) {
	canPythonYAML(t)
	n := taoNestGia(t)
	out, code, dir := chayCapture(t, n, `
- id: rong
  method: GET
  path: /api/v1/thu/mo
  auth: ''
`)
	if code != 0 {
		t.Fatalf("exit=%d:\n%s", code, out)
	}
	if got, muon := n.cacSuKien(), []string{"GET /api/v1/thu/mo"}; !slices.Equal(got, muon) {
		t.Errorf("NestJS giả nhận %q, muốn %q (không login, không gắn Authorization)", got, muon)
	}
	if rec := docGoldenTam(t, dir, "rong"); rec.Request.Auth != "" {
		t.Errorf("golden rong: auth = %q, muốn rỗng", rec.Request.Auth)
	}
}

// anhThuMuc: tên file → nội dung của mọi file trong dir (không đệ quy).
func anhThuMuc(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		m[e.Name()] = string(raw)
	}
	return m
}

// Fixture theo hash nội dung (spec SP1 §12.5): chạy CHÍNH capture-golden.sh với
// NestJS giả, và scripts/dump-fixture.sh THẬT trên một database tổng hợp (như
// dump_fixture_test.go: docker exec vào container của DIRECT_URL). Khoá:
//   - hai mục dump ra cùng byte dùng chung MỘT file, tên = sha256 nội dung; chỉ
//     mục ghi đúng ánh xạ; golden không mang tên file; thư mục qua được CHÍNH
//     chốt của Go (golden.KiemThuMucFixture);
//   - chụp lại mà dữ liệu không đổi: fixtures/ không đổi một byte;
//   - dữ liệu đổi rồi chụp lại một mục: file mới, file cũ không còn mục nào trỏ
//     tới bị xoá, file của mục khác giữ nguyên;
//   - mục bỏ `fixture` rồi chụp lại: mục chỉ mục của nó bị bỏ, file không còn
//     ai trỏ tới bị xoá.
func TestCaptureGolden_FixtureTheoHash(t *testing.T) {
	canPythonYAML(t)
	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, `INSERT INTO catalog.categories (id, name, slug, updated_at) VALUES
  ('00000000-0000-7000-8000-00000000000a', 'A', 'a', '2026-01-01'),
  ('00000000-0000-7000-8000-00000000000b', 'B', 'b', '2026-01-01')`)
	n := taoNestGia(t)
	const muc = `
- id: a-1
  method: GET
  path: /api/v1/thu/a-1
  fixture: ["catalog.categories WHERE slug = 'a'"]
- id: a-2
  method: GET
  path: /api/v1/thu/a-2
  fixture: ["catalog.categories WHERE slug = 'a'"]
- id: b
  method: GET
  path: /api/v1/thu/b
  fixture: ["catalog.categories WHERE slug = 'b'"]
- id: mo
  method: GET
  path: /api/v1/thu/mo
`
	dir := taoGoldenDirTam(t, muc)
	fx := filepath.Join(dir, "fixtures")
	chup := func(env ...string) {
		t.Helper()
		out, err := lenhCapture(t, n, dir, append(envDB(t, src.Ten), env...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("capture-golden.sh: %v\n%s", err, out)
		}
	}
	chiMuc := func() map[string]string {
		t.Helper()
		m, err := golden.DocChiMuc(fx)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	// Lượt đầu.
	chup()
	m := chiMuc()
	fa, fb := m["a-1"], m["b"]
	if len(m) != 3 || m["a-2"] != fa || fa == fb {
		t.Fatalf("chỉ mục = %v; muốn a-1 và a-2 chung một file, b file riêng, mo không có mục", m)
	}
	if v := golden.KiemThuMucFixture(fx, []string{"a-1", "a-2", "b"}); len(v) != 0 {
		t.Errorf("thư mục capture vừa ghi không qua chốt của Go: %q", v)
	}
	truoc := anhThuMuc(t, fx)
	if len(truoc) != 3 {
		t.Errorf("fixtures/ có %d file, muốn 3 (2 fixture + chỉ mục): %v", len(truoc), slices.Sorted(maps.Keys(truoc)))
	}
	if !strings.Contains(truoc[fa], "-- Lọc: catalog.categories WHERE slug = 'a'") ||
		!strings.Contains(truoc[fb], "-- Lọc: catalog.categories WHERE slug = 'b'") {
		t.Error("nội dung fixture không phải bản dump của đúng mục")
	}
	for _, id := range []string{"a-1", "a-2", "b"} {
		raw, err := os.ReadFile(filepath.Join(dir, "responses", id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), strings.TrimSuffix(m[id], ".sql")) {
			t.Errorf("golden %q mang tên file fixture — ánh xạ chỉ được nằm ở chỉ mục", id)
		}
	}

	// Chụp lại, dữ liệu không đổi: không đổi một byte.
	chup()
	if sau := anhThuMuc(t, fx); !maps.Equal(sau, truoc) {
		t.Errorf("chụp lại trên cùng dữ liệu mà fixtures/ đổi: trước %v, sau %v",
			slices.Sorted(maps.Keys(truoc)), slices.Sorted(maps.Keys(sau)))
	}

	// Dữ liệu của b đổi, chụp lại riêng b.
	execSQL(t, src.Conn, "UPDATE catalog.categories SET name = 'B mới' WHERE slug = 'b'")
	chup("CHI_MUC=b")
	m = chiMuc()
	if m["b"] == fb || m["a-1"] != fa || m["a-2"] != fa || len(m) != 3 {
		t.Errorf("chỉ mục sau khi chụp lại b = %v; muốn b trỏ file mới, a-1/a-2 giữ %s", m, fa)
	}
	if _, err := os.Stat(filepath.Join(fx, fb)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("fixtures/%s không còn mục nào trỏ tới mà chưa bị xoá (%v)", fb, err)
	}
	if v := golden.KiemThuMucFixture(fx, []string{"a-1", "a-2", "b"}); len(v) != 0 {
		t.Errorf("sau khi chụp lại b: %q", v)
	}

	// a-1 và a-2 bỏ `fixture`, chụp lại cả hai: hai mục rời chỉ mục, file của a bị xoá.
	boFixture := strings.ReplaceAll(muc, "  fixture: [\"catalog.categories WHERE slug = 'a'\"]\n", "")
	if err := os.WriteFile(filepath.Join(dir, "requests.yaml"), []byte(boFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	chup("CHI_MUC=a-")
	if m = chiMuc(); len(m) != 1 || m["b"] == "" {
		t.Errorf("chỉ mục = %v; muốn chỉ còn b", m)
	}
	if _, err := os.Stat(filepath.Join(fx, fa)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("fixtures/%s không còn mục nào trỏ tới mà chưa bị xoá (%v)", fa, err)
	}
	if v := golden.KiemThuMucFixture(fx, []string{"b"}); len(v) != 0 {
		t.Errorf("sau khi a-1, a-2 bỏ fixture: %q", v)
	}
}

// Chỉ mục hỏng thì dừng (exit 2) TRƯỚC khi gọi mạng hay dump: ghi đè một chỉ mục
// không đọc được là xoá ánh xạ fixture của mọi golden ngoài lượt.
func TestCaptureGolden_ChiMucHong_Exit2TruocKhiGoiMang(t *testing.T) {
	canPythonYAML(t)
	for _, tc := range []struct{ name, chiMuc string }{
		{"không phải YAML", "a: [\n"},
		{"không phải map", "- a\n"},
		{"tên file sai dạng", "a: a.sql\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			dir := taoGoldenDirTam(t, "- id: mo\n  method: GET\n  path: /api/v1/thu/mo\n")
			if err := os.MkdirAll(filepath.Join(dir, "fixtures"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "fixtures", golden.TenChiMucFixture), []byte(tc.chiMuc), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := lenhCapture(t, n, dir).CombinedOutput()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 2 || !strings.Contains(string(out), "chi-muc.yaml hỏng") {
				t.Fatalf("err=%v, muốn exit 2 và báo chỉ mục hỏng:\n%s", err, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("chỉ mục hỏng mà vẫn gọi mạng: %q", got)
			}
		})
	}
}

// Trường `cursorFrom` (spec SP1 §12.5): capture thay {cursor} trong path bằng
// data.nextCursor mà NestJS vừa trả cho mục nguồn, gửi đúng path đó, và ghi path
// THẬT cùng cursorFrom vào golden.
func TestCaptureGolden_CursorFrom(t *testing.T) {
	canPythonYAML(t)
	c2, c3 := cursorGia("p2"), cursorGia("p3")

	t.Run("nối ba trang: path thật vào golden, cursor lấy đúng từ mục nguồn", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, `
- id: trang-1
  method: GET
  path: /api/v1/thu/trang?limit=2
- id: trang-2
  method: GET
  path: /api/v1/thu/trang?limit=2&cursor={cursor}
  cursorFrom: trang-1
- id: trang-3
  method: GET
  path: /api/v1/thu/trang?cursor={cursor}&limit=2
  cursorFrom: trang-2
`)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		muon := []string{
			"GET /api/v1/thu/trang?limit=2",
			"GET /api/v1/thu/trang?limit=2&cursor=" + c2,
			"GET /api/v1/thu/trang?cursor=" + c3 + "&limit=2",
		}
		if got := n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
		for _, tc := range []struct{ id, path, tu string }{
			{"trang-1", muon[0][4:], ""},
			{"trang-2", muon[1][4:], "trang-1"},
			{"trang-3", muon[2][4:], "trang-2"},
		} {
			rec := docGoldenTam(t, dir, tc.id)
			if rec.Request.Path != tc.path || rec.Request.CursorFrom != tc.tu {
				t.Errorf("golden %q: path %q, cursorFrom %q; muốn %q, %q", tc.id, rec.Request.Path, rec.Request.CursorFrom, tc.path, tc.tu)
			}
		}
		// Cùng điều kiện mà chốt -short của test/golden kiểm trên golden đã commit.
		cur, err := docGoldenTam(t, dir, "trang-1").NextCursor()
		if err != nil || cur != c2 || strings.Count(docGoldenTam(t, dir, "trang-2").Request.Path, cur) != 1 {
			t.Errorf("nextCursor của golden nguồn = %q (%v); path trang-2 phải chứa đúng một lần", cur, err)
		}
	})

	t.Run("nguồn trả nextCursor null: exit 1, không chụp mục đó và mục sau, vẫn logout", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, `
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: trang-cuoi
  method: GET
  path: /api/v1/thu/trang?cursor=`+c3+`
- id: sau-trang-cuoi
  method: GET
  path: /api/v1/thu/trang?cursor={cursor}
  cursorFrom: trang-cuoi
- id: sau
  method: GET
  path: /api/v1/thu/sau
`, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 1 || !strings.Contains(out, "sau-trang-cuoi: cursorFrom 'trang-cuoi'") || !strings.Contains(out, "nextCursor") ||
			strings.Contains(out, "Traceback") {
			t.Fatalf("exit=%d, muốn 1 và báo nguồn không có nextCursor (không traceback):\n%s", code, out)
		}
		muon := []string{
			"login user_049900@flashsale.com",
			"GET /api/v1/thu/kin Bearer " + n.token,
			"GET /api/v1/thu/trang?cursor=" + c3,
			"logout",
		}
		if got := n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q; muốn login → kin → trang-cuoi → logout", got)
		}
		khongCoGolden(t, dir, "sau-trang-cuoi", "sau")
		khongRo(t, n, out, dir)
	})

	t.Run("nextCursor không phải base64url: exit 1, không chụp mục sau", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, dir := chayCapture(t, n, `
- id: la
  method: GET
  path: /api/v1/thu/cursor-la
- id: sau-la
  method: GET
  path: /api/v1/thu/trang?cursor={cursor}
  cursorFrom: la
`)
		if code != 1 || !strings.Contains(out, "không phải base64url") || strings.Contains(out, "Traceback") {
			t.Fatalf("exit=%d, muốn 1 và báo nextCursor không phải base64url (không traceback):\n%s", code, out)
		}
		if got, muon := n.cacSuKien(), []string{"GET /api/v1/thu/cursor-la"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
		khongCoGolden(t, dir, "sau-la")
	})

	const nguon = "- id: nguon\n  method: GET\n  path: /api/v1/thu/trang\n"
	for _, tc := range []struct{ name, yaml, loi string }{
		{"trỏ tới mục đứng sau",
			"- id: sai\n  method: GET\n  path: /api/v1/thu/trang?cursor={cursor}\n  cursorFrom: nguon\n" + nguon,
			"không phải mục chụp TRƯỚC trong lượt này"},
		{"trỏ tới chính nó",
			nguon + "- id: sai\n  method: GET\n  path: /api/v1/thu/trang?cursor={cursor}\n  cursorFrom: sai\n",
			"không phải mục chụp TRƯỚC trong lượt này"},
		{"path không có {cursor}",
			nguon + "- id: sai\n  method: GET\n  path: /api/v1/thu/trang?cursor=abc\n  cursorFrom: nguon\n",
			"phải chứa đúng một {cursor} (có 0)"},
		{"path có hai {cursor}",
			nguon + "- id: sai\n  method: GET\n  path: /api/v1/thu/trang?cursor={cursor}&c={cursor}\n  cursorFrom: nguon\n",
			"phải chứa đúng một {cursor} (có 2)"},
		{"{cursor} mà không khai cursorFrom",
			nguon + "- id: sai\n  method: GET\n  path: /api/v1/thu/trang?cursor={cursor}\n",
			"không khai cursorFrom"},
		{"kèm special",
			nguon + "- id: sai\n  method: GET\n  path: /api/v1/thu/trang?cursor={cursor}\n  cursorFrom: nguon\n  special: login-logout-reuse\n",
			"không được kèm special"},
		{"id trùng",
			nguon + "- id: sai\n  method: GET\n  path: /api/v1/thu/a\n- id: sai\n  method: GET\n  path: /api/v1/thu/b\n",
			"id khai hơn một lần"},
	} {
		t.Run("khai sai: "+tc.name+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			out, code, _ := chayCapture(t, n, tc.yaml)
			if code != 2 || !strings.Contains(out, "sai: ") || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 và chứa %q:\n%s", code, tc.loi, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("khai sai mà vẫn gọi mạng: %q", got)
			}
		})
	}

	t.Run("CHI_MUC lọc mất mục nguồn → exit 2 trước khi gọi mạng", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		out, code, _ := chayCapture(t, n, nguon+"- id: dich\n  method: GET\n  path: /api/v1/thu/trang?cursor={cursor}\n  cursorFrom: nguon\n",
			"CHI_MUC=dich")
		if code != 2 || !strings.Contains(out, "dich: cursorFrom 'nguon' không phải mục chụp TRƯỚC trong lượt này") {
			t.Fatalf("exit=%d, muốn 2 và báo nguồn không nằm trong lượt:\n%s", code, out)
		}
		if got := n.cacSuKien(); len(got) != 0 {
			t.Errorf("nguồn bị lọc mà vẫn gọi mạng: %q", got)
		}
	})
}
