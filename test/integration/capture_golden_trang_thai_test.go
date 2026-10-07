package integration

// scripts/capture-golden.sh — hậu kiểm "không đổi trạng thái" của golden sống
// login, register (SP2 lát 2b; hợp đồng 2b §2 Task 9, lớp 2; spec SP2 §12.5.2,
// §10.7): sau TỪNG request sống tới POST /api/v1/auth/login hay /register (path
// không phân biệt hoa thường, bỏ query, nhận "/" cuối — như router Express của
// Nest), status ngoài tập được phép (login {400, 429, 500}, register {400, 409,
// 429, 500}) nghĩa là Nest dev đã đổi trạng thái (phiên, login_attempts, audit,
// user mới): script in "ĐỔI TRẠNG THÁI TRÊN DEV", không ghi golden của mục đó,
// không gửi mục sau, exit 1. Chốt theo status, không theo Set-Cookie: 401 sai
// mật khẩu không có Set-Cookie mà vẫn ghi login_attempts và audit. Chạy CHÍNH
// script với NestJS giả (capture_golden_test.go): path biến thể (hoa thường,
// "/" cuối) đi vào route "/" của NestJS giả — POST /api/v1/auth/login đúng chữ
// là route login giả của lượt `auth` — và traLoi trả status theo header
// X-Thu-Status của mục. Cộng luật path của golden sống auth trong script
// (TestCaptureGolden_LuatPathAuthSong).

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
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

func TestCaptureGolden_HauKiemTrangThai(t *testing.T) {
	canPythonYAML(t)
	muc := func(id, method, path, status, xff string) string {
		return "- id: " + id + "\n  method: " + method + "\n  path: " + path + "\n  body: '{}'\n  headers:\n" +
			"    X-Thu-Status: '" + status + "'\n    X-Forwarded-For: '10.120.5." + xff + "'\n"
	}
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
	} {
		t.Run(tc.ten+" → ĐỔI TRẠNG THÁI, exit 1, không ghi", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			n.traLoi = traStatusThu
			out, code, dir := chayCapture(t, n, muc("auth-login-thu", tc.method, tc.path, tc.status, "1")+sau)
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
		yaml := muc("auth-login-a", "POST", "/api/v1/auth/Login", "400", "1") +
			muc("auth-login-b", "POST", "/api/v1/auth/login/", "500", "2") +
			muc("auth-register-a", "POST", "/api/v1/auth/register", "400", "3") +
			muc("auth-register-b", "POST", "/api/v1/auth/register?x=1", "409", "4") +
			muc("auth-register-c", "POST", "/api/v1/auth/REGISTER", "500", "5") +
			// Ngoài hai route ghi: status nào cũng ghi (chốt Set-Cookie của 2a vẫn giữ).
			muc("auth-chung-get-login", "GET", "/api/v1/auth/login", "201", "6") +
			muc("auth-chung-loginx", "POST", "/api/v1/auth/loginx", "201", "7") +
			muc("auth-refresh-201", "POST", "/api/v1/auth/refresh", "201", "8")
		out, code, dir := chayCapture(t, n, yaml)
		if code != 0 || strings.Contains(out, "ĐỔI TRẠNG THÁI") {
			t.Fatalf("exit=%d, muốn 0 và không báo đổi trạng thái:\n%s", code, out)
		}
		for id, muon := range map[string]int{"auth-login-a": 400, "auth-login-b": 500, "auth-register-a": 400,
			"auth-register-b": 409, "auth-register-c": 500, "auth-chung-get-login": 201, "auth-chung-loginx": 201,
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

// Luật path của golden sống auth trong script (la_auth_song, MAU_PATH_AUTH_SONG;
// hợp đồng 2b §2 Task 9): mục Nest sống tới /api/v1/auth/* dù id không có tiền
// tố auth- (validation-* của SP0) cần đúng một X-Forwarded-For 10.120.5.<n>, và
// được dùng dải đó; kiểm trên cả file trước khi gọi mạng (exit 2).
func TestCaptureGolden_LuatPathAuthSong(t *testing.T) {
	canPythonYAML(t)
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
			"  headers:\n    X-Thu-Status: '400'\n    X-Forwarded-For: '10.120.5.7'\n")
		if code != 0 {
			t.Fatalf("exit=%d, muốn 0:\n%s", code, out)
		}
		if rec := docGoldenTam(t, dir, "validation-b"); rec.Status != http.StatusBadRequest {
			t.Errorf("golden ghi status %d, muốn 400", rec.Status)
		}
	})
}
