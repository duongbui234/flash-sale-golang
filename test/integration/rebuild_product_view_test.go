package integration

// scripts/rebuild-product-view.sh (spec SP1 §11.1, §12.1; S17, S26): dựng
// lại catalog.product_view bằng chính NestJS — login admin, POST
// /admin/product-view/_rebuild-all (hoặc /admin/product-view/:id/rebuild với
// --id) kèm cặp CSRF, logout, rồi kiểm view bằng psql chỉ đọc. Test ở đây
// chạy CHÍNH script đó với một NestJS GIẢ (httptest): lượt chạy thật trên dev
// chỉ có ở giai đoạn rebuild của từng lát (1b.2: _rebuild-all; 1c.1: --id của
// 209), nên luồng, header, mã thoát và việc KHÔNG rò bí mật phải được khoá
// trước bằng máy. NestJS giả kiểm header như guard thật của Nest: Bearer đúng
// token, cookie XSRF-TOKEN bằng header x-xsrf-token và khác rỗng.
//
// Các ca không tới bước đếm chạy cả ở -short (chỉ cần bash và python3):
// PG_CONTAINER trỏ vào container không tồn tại, nên script mà đụng DB là đỏ.
// Hai ca phải chờ thật (quá timeout, bị ngắt) bỏ qua ở -short.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const rebuildSh = "../../scripts/rebuild-product-view.sh"

// Bí mật GIẢ của NestJS giả. Không giá trị nào được xuất hiện trong output
// của script (rbKetQua kiểm ở MỌI lượt chạy).
const (
	rbEmail    = "admin-gia@flashsale.test"
	rbMatKhau  = "MatKhauGia-123"
	rbToken1   = "eyJGIA.token-lan-1.chu-ky"
	rbToken2   = "eyJGIA.token-lan-2.chu-ky"
	rbRefresh1 = "refresh-gia-lan-1"
	rbRefresh2 = "refresh-gia-lan-2"
)

var (
	rbXSRF1 = strings.Repeat("ab", 32)
	rbXSRF2 = strings.Repeat("cd", 32)
	rbBiMat = []string{rbMatKhau, rbToken1, rbToken2, rbRefresh1, rbRefresh2, rbXSRF1, rbXSRF2}
)

const (
	rbLogin   = "POST /api/v1/auth/login"
	rbRefresh = "POST /api/v1/auth/refresh"
	rbLogout  = "POST /api/v1/auth/logout"
	rbRebuild = "POST /api/v1/admin/product-view/_rebuild-all"

	rbTienToView = "/api/v1/admin/product-view/"
	// rbID209: product nhiều đánh giá của seed lát 1c (spec §12.1), thứ --id
	// dựng view thật ở giai đoạn 3.
	rbID209 = "5b1b0000-0000-7000-8000-000000000209"
)

// rbRebuildMot: "<METHOD> <path>" của rebuild MỘT sản phẩm (--id).
func rbRebuildMot(id string) string { return "POST " + rbTienToView + id + "/rebuild" }

// rbIDRebuildMot: id của POST /api/v1/admin/product-view/:id/rebuild (đúng
// một segment, như route của Nest).
func rbIDRebuildMot(r *http.Request) (string, bool) {
	con, ok := strings.CutPrefix(r.URL.Path, rbTienToView)
	if !ok || r.Method != http.MethodPost {
		return "", false
	}
	id, ok := strings.CutSuffix(con, "/rebuild")
	return id, ok && id != "" && !strings.Contains(id, "/")
}

// rbNestGia: NestJS giả cho 5 endpoint script gọi. Trường cấu hình đặt TRƯỚC
// khi chạy script; goi và thanRebuild đọc SAU khi script thoát.
type rbNestGia struct {
	mu          sync.Mutex
	goi         []string // "<METHOD> <path>" theo thứ tự nhận
	thanRebuild []string // thân thô của từng request rebuild (_rebuild-all hay :id/rebuild)

	rebuildStatus   int           // 0 ⇒ 201
	rebuildBody     string        // "" ⇒ rebuilt=5, failed=0 (hay ok, productId với --id)
	rebuildCho      time.Duration // ngủ trước khi trả (ca quá REBUILD_TIMEOUT)
	token1HetHan    bool          // logout bằng token lần 1 ra 401 (rebuild lâu hơn 900 s)
	khongXSRF       bool          // login không trả cookie XSRF-TOKEN
	logoutDutKetNoi bool          // logout: đóng phắt kết nối (Nest chết đúng lúc logout)
}

func (n *rbNestGia) cacGoi() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.goi)
}

func rbTraJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// rbCSRFHopLe: CsrfGuard của Nest là double-submit không trạng thái — cookie
// và header bằng nhau, khác rỗng; giá trị nào cũng qua (csrf.service.ts).
func rbCSRFHopLe(r *http.Request) bool {
	c, err := r.Cookie("XSRF-TOKEN")
	return err == nil && c.Value != "" && c.Value == r.Header.Get("x-xsrf-token")
}

func (n *rbNestGia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	than, _ := io.ReadAll(r.Body)
	n.mu.Lock()
	n.goi = append(n.goi, r.Method+" "+r.URL.Path)
	n.mu.Unlock()

	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	datCookie := func(refresh, xsrf string) {
		http.SetCookie(w, &http.Cookie{Name: "refreshToken", Value: refresh, Path: "/api/v1/auth/refresh",
			MaxAge: 604800, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		if !n.khongXSRF {
			http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: xsrf, Path: "/",
				MaxAge: 604800, SameSite: http.SameSiteStrictMode})
		}
	}
	switch r.Method + " " + r.URL.Path {
	case rbLogin:
		var b struct{ Email, Password string }
		if json.Unmarshal(than, &b) != nil || b.Email != rbEmail || b.Password != rbMatKhau {
			rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Email hoặc mật khẩu không chính xác"}`)
			return
		}
		datCookie(rbRefresh1, rbXSRF1)
		rbTraJSON(w, 201, `{"success":true,"data":{"accessToken":"`+rbToken1+`","permissions":[]},"msg":"Đăng nhập thành công"}`)
	case rbRefresh:
		if c, err := r.Cookie("refreshToken"); err != nil || c.Value != rbRefresh1 {
			rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Refresh token không hợp lệ"}`)
			return
		}
		datCookie(rbRefresh2, rbXSRF2)
		rbTraJSON(w, 201, `{"success":true,"data":{"accessToken":"`+rbToken2+`","permissions":[]},"msg":"Làm mới token thành công"}`)
	case rbRebuild:
		n.traRebuild(w, r, bearer, string(than), `{"success":true,"data":{"rebuilt":5,"failed":0},"msg":"Thao tác thành công"}`)
	case rbLogout:
		if n.logoutDutKetNoi {
			// Không trả gì: đóng phắt kết nối TCP ⇒ phía python là một OSError
			// (http.client.RemoteDisconnected), không phải một status.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
			panic(http.ErrAbortHandler)
		}
		switch {
		case bearer == rbToken1 && n.token1HetHan, bearer != rbToken1 && bearer != rbToken2:
			rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Token không hợp lệ"}`)
		case !rbCSRFHopLe(r):
			rbTraJSON(w, 403, `{"success":false,"data":null,"msg":"CSRF token invalid or missing"}`)
		default:
			rbTraJSON(w, 201, `{"success":true,"data":null,"msg":"Đăng xuất thành công"}`)
		}
	default:
		if id, ok := rbIDRebuildMot(r); ok {
			// rebuildOne của Nest: 201 {ok: true, productId: <id của path>},
			// kể cả khi product không tồn tại hay deleted≠0.
			n.traRebuild(w, r, bearer, string(than), `{"success":true,"data":{"ok":true,"productId":"`+id+`"},"msg":"Thao tác thành công"}`)
			return
		}
		rbTraJSON(w, 404, `{"success":false,"data":null,"msg":"Cannot `+r.Method+` `+r.URL.Path+`"}`)
	}
}

// traRebuild: phần chung của hai endpoint rebuild — ghi thân, kiểm Bearer và
// CSRF như guard của Nest, chờ rebuildCho, rồi trả rebuildStatus/rebuildBody
// (mặc định 201 và macDinh).
func (n *rbNestGia) traRebuild(w http.ResponseWriter, r *http.Request, bearer, than, macDinh string) {
	n.mu.Lock()
	n.thanRebuild = append(n.thanRebuild, than)
	n.mu.Unlock()
	switch {
	case bearer != rbToken1:
		rbTraJSON(w, 401, `{"success":false,"data":null,"msg":"Token không hợp lệ"}`)
		return
	case !rbCSRFHopLe(r):
		rbTraJSON(w, 403, `{"success":false,"data":null,"msg":"CSRF token invalid or missing"}`)
		return
	}
	time.Sleep(n.rebuildCho)
	status, body := n.rebuildStatus, n.rebuildBody
	if status == 0 {
		status = 201
	}
	if body == "" {
		body = macDinh
	}
	rbTraJSON(w, status, body)
}

// rbBienCuaScript: biến script đọc. Test gỡ hết khỏi môi trường thừa hưởng
// (make test-int đã nạp .env thật, có SMOKE_USER_PASSWORD), rồi mới thêm biến
// của từng ca — script không bao giờ thấy tài khoản thật.
var rbBienCuaScript = []string{"NEST_URL", "NEST_UPSTREAM", "SEED_ADMIN_EMAIL", "SEED_USER_PASSWORD",
	"SMOKE_USER_PASSWORD", "REBUILD_TIMEOUT", "REBUILD_BATCH", "ENV_FILE", "PG_CONTAINER", "PG_USER", "PG_DB"}

// rbEnv: môi trường hiện tại trừ rbBienCuaScript, cộng them. ENV_FILE mặc
// định là /dev/null để script không đọc .env thật.
func rbEnv(them []string) []string {
	env := []string{"ENV_FILE=/dev/null"}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(rbBienCuaScript, k) {
			env = append(env, kv)
		}
	}
	return append(env, them...)
}

// rbKetQua: output gộp và exit code của script đã chạy xong; đỏ nếu output
// chứa bất kỳ bí mật giả nào.
func rbKetQua(t *testing.T, out []byte, err error) (string, int) {
	t.Helper()
	for _, s := range rbBiMat {
		if strings.Contains(string(out), s) {
			t.Errorf("output của script RÒ bí mật %q:\n%s", s, out)
		}
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	default:
		t.Fatalf("không chạy được %s: %v", rebuildSh, err)
		return "", -1
	}
}

// chayRebuild chạy script tới khi thoát (tối đa 60 s).
func chayRebuild(t *testing.T, them []string, args ...string) (string, int) {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 60*time.Second)
	defer huy()
	cmd := exec.CommandContext(ctx, rebuildSh, args...)
	cmd.Env = rbEnv(them)
	out, err := cmd.CombinedOutput()
	return rbKetQua(t, out, err)
}

// rbEnvNest: cấu hình đủ để script nói chuyện với NestJS giả. PG_CONTAINER
// trỏ vào container không tồn tại: ca nào tới được bước đếm thì tự ghi đè.
func rbEnvNest(url string) []string {
	return []string{"NEST_URL=" + url, "SEED_ADMIN_EMAIL=" + rbEmail, "SEED_USER_PASSWORD=" + rbMatKhau,
		"PG_CONTAINER=khong-co-container-nay"}
}

func rbMuon(t *testing.T, out string, code, muonCode int, chua ...string) {
	t.Helper()
	if code != muonCode {
		t.Errorf("exit=%d, muốn %d; output:\n%s", code, muonCode, out)
	}
	for _, s := range chua {
		if !strings.Contains(out, s) {
			t.Errorf("output thiếu %q:\n%s", s, out)
		}
	}
}

// congDong trả "http://127.0.0.1:9": cổng không ai nghe.
//
// Cổng 9 (discard) CỐ ĐỊNH, không phải "listen 127.0.0.1:0 rồi Close": cổng
// vừa đóng nằm trong dải cổng tạm, OS cấp lại được cho server giả của một
// package test chạy song song ⇒ nối nhầm (I-1 review cuối 1d.1). Cổng 9 nằm
// ngoài dải cổng tạm (Linux mặc định 32768–60999) nên không bao giờ được cấp
// như vậy; không tiến trình nào nghe cổng 9 trên máy dev lẫn runner CI —
// TestDiaChiESChet_TuChoiNgay (cmd/api, chạy cả ở -short) đỏ ngay nếu có.
func congDong(*testing.T) string { return "http://127.0.0.1:9" }

// Sai tham số hay cấu hình: exit 2 TRƯỚC khi chạm mạng (NEST_URL trỏ cổng
// đóng, nên script mà nối thử là ra exit 1 chứ không phải 2).
func TestRebuildProductView_TuChoiCauHinhSai(t *testing.T) {
	nest := congDong(t)
	du := []string{"NEST_URL=" + nest, "SEED_USER_PASSWORD=" + rbMatKhau}
	for _, tc := range []struct {
		name string
		env  []string
		args []string
		loi  string
	}{
		{"tham số lạ", du, []string{"--that"}, "tham số lạ"},
		{"thiếu mật khẩu", []string{"NEST_URL=" + nest}, []string{"--dry-run"}, "SEED_USER_PASSWORD"},
		{"NEST_URL không phải http", []string{"NEST_URL=ftp://localhost:8100", "SEED_USER_PASSWORD=" + rbMatKhau}, []string{"--dry-run"}, "NEST_URL"},
		{"REBUILD_TIMEOUT không phải số", append([]string{"REBUILD_TIMEOUT=lau"}, du...), []string{"--dry-run"}, "REBUILD_TIMEOUT"},
		{"REBUILD_TIMEOUT bằng 0", append([]string{"REBUILD_TIMEOUT=0"}, du...), []string{"--dry-run"}, "REBUILD_TIMEOUT"},
		{"REBUILD_BATCH âm", append([]string{"REBUILD_BATCH=-5"}, du...), []string{"--dry-run"}, "REBUILD_BATCH"},
		// --id: uuid dạng 8-4-4-4-12 hex như ParseUUIDPipe của Nest; kiểm
		// trước khi login, để không tốn một phiên admin cho một 400.
		{"--id thiếu uuid", du, []string{"--dry-run", "--id"}, "--id cần một uuid"},
		{"--id không phải uuid", du, []string{"--dry-run", "--id", "abc"}, "không phải uuid"},
		{"--id 32 hex liền", du, []string{"--dry-run", "--id", "5b1b0000000070008000000000000209"}, "không phải uuid"},
		{"--id rỗng", du, []string{"--dry-run", "--id", ""}, "không phải uuid"},
		{"--id hai lần", du, []string{"--id", rbID209, "--id", rbID209}, "--id chỉ được một lần"},
		{"--id cùng REBUILD_BATCH", append([]string{"REBUILD_BATCH=500"}, du...), []string{"--dry-run", "--id", rbID209}, "REBUILD_BATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, code := chayRebuild(t, tc.env, tc.args...)
			rbMuon(t, out, code, 2, "LỖI", tc.loi)
		})
	}
}

// Biến chưa có trong môi trường thì đọc từ ENV_FILE; SEED_USER_PASSWORD mặc
// định lấy SMOKE_USER_PASSWORD, NEST_URL mặc định lấy NEST_UPSTREAM. Biến môi
// trường thắng file. Dòng tóm tắt nói NGUỒN của mật khẩu, không in giá trị.
func TestRebuildProductView_DocEnvFile(t *testing.T) {
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	f := filepath.Join(t.TempDir(), "env")
	noiDung := "# file env thử\nNEST_UPSTREAM=" + srv.URL + "\nexport SMOKE_USER_PASSWORD='" + rbMatKhau + "'\nSEED_ADMIN_EMAIL=tu-file@flashsale.test\n"
	if err := os.WriteFile(f, []byte(noiDung), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := chayRebuild(t, []string{"ENV_FILE=" + f, "SEED_ADMIN_EMAIL=" + rbEmail}, "--dry-run")
	rbMuon(t, out, code, 0, "nest="+srv.URL, "admin="+rbEmail, "SMOKE_USER_PASSWORD", f)
	if strings.Contains(out, "tu-file@") {
		t.Errorf("biến môi trường phải thắng ENV_FILE:\n%s", out)
	}
}

// --dry-run: chỉ kiểm cấu hình và cổng NestJS. Không một request HTTP nào
// (nối TCP thử rồi đóng), không đụng DB.
func TestRebuildProductView_DryRun(t *testing.T) {
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), "REBUILD_BATCH=500"), "--dry-run")
	rbMuon(t, out, code, 0, "nest="+srv.URL, "admin="+rbEmail, "timeout=1800s", "batch=500", "dry-run", "KHÔNG login")
	if goi := n.cacGoi(); len(goi) != 0 {
		t.Errorf("dry-run mà vẫn gọi NestJS: %q", goi)
	}

	out, code = chayRebuild(t, rbEnvNest(congDong(t)), "--dry-run")
	rbMuon(t, out, code, 1, "không nghe", "KHÔNG tự khởi động")

	// --id: dòng tóm tắt nói id thay cho batch; vẫn không một request nào.
	out, code = chayRebuild(t, rbEnvNest(srv.URL), "--id", rbID209, "--dry-run")
	rbMuon(t, out, code, 0, "nest="+srv.URL, "timeout=1800s", "id="+rbID209, "dry-run", "KHÔNG login")
	if strings.Contains(out, "batch=") {
		t.Errorf("--id mà dòng tóm tắt vẫn nói batch:\n%s", out)
	}
	if goi := n.cacGoi(); len(goi) != 0 {
		t.Errorf("dry-run mà vẫn gọi NestJS: %q", goi)
	}
}

// NestJS không nghe: dừng trước khi login, exit 1.
func TestRebuildProductView_NestKhongNghe(t *testing.T) {
	out, code := chayRebuild(t, rbEnvNest(congDong(t)))
	rbMuon(t, out, code, 1, "không nghe")
}

// Login sai: dừng NGAY, không thử lại (5 lần sai/email là khoá 15 phút),
// không rebuild, và không có phiên nào để logout.
func TestRebuildProductView_LoginSai_DungNgay(t *testing.T) {
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	env := append(rbEnvNest(srv.URL), "SEED_USER_PASSWORD=SaiMatKhau-999")
	out, code := chayRebuild(t, env)
	rbMuon(t, out, code, 1, "login: 401", "Email hoặc mật khẩu không chính xác")
	if strings.Contains(out, "SaiMatKhau-999") {
		t.Errorf("output rò mật khẩu:\n%s", out)
	}
	soDong(t, "các request", n.cacGoi(), []string{rbLogin})
}

// Rebuild bị từ chối (vd tài khoản không phải ADMIN → 403): exit 1, in status
// và msg của Nest, VẪN logout, không tới bước đếm.
func TestRebuildProductView_RebuildBiTuChoi_VanLogout(t *testing.T) {
	n := &rbNestGia{rebuildStatus: 403,
		rebuildBody: `{"success":false,"data":null,"msg":"Permission denied: USER lacks 'product-view:rebuild'"}`}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, rbEnvNest(srv.URL))
	rbMuon(t, out, code, 1, "rebuild: 403", "Permission denied: USER lacks 'product-view:rebuild'", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Quá REBUILD_TIMEOUT: script bỏ chờ (Nest có thể vẫn đang rebuild), exit 1,
// VẪN logout.
func TestRebuildProductView_QuaTimeout_VanLogout(t *testing.T) {
	if testing.Short() {
		t.Skip("chờ thật 2 giây — bỏ qua ở chế độ -short")
	}
	n := &rbNestGia{rebuildCho: 2 * time.Second}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), "REBUILD_TIMEOUT=1"))
	rbMuon(t, out, code, 1, "quá REBUILD_TIMEOUT=1s", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Bị ngắt giữa lúc chờ rebuild (tín hiệu vào PID của script): vẫn logout rồi
// mới thoát 128+signum. Script `exec python3` nên tín hiệu tới thẳng python.
//
// SIGHUP cũng phải được bắt (M2, M9): rebuild giữ MỘT PHIÊN ADMIN trong
// 180–354 giây, nên đóng terminal hay rớt SSH giữa lượt mà không chạy finally
// là bỏ lại phiên admin trong Redis 7 ngày, không một dòng cảnh báo nào.
func TestRebuildProductView_BiNgat_VanLogout(t *testing.T) {
	if testing.Short() {
		t.Skip("chờ thật 2 giây — bỏ qua ở chế độ -short")
	}
	for _, tc := range []struct {
		name string
		sig  syscall.Signal
	}{
		{"SIGTERM", syscall.SIGTERM},
		{"SIGHUP", syscall.SIGHUP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := &rbNestGia{rebuildCho: 2 * time.Second}
			srv := httptest.NewServer(n)
			defer srv.Close()

			var out bytes.Buffer
			cmd := exec.Command(rebuildSh)
			cmd.Env = rbEnv(rbEnvNest(srv.URL))
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatalf("không chạy được %s: %v", rebuildSh, err)
			}
			// Đợi NestJS giả nhận request rebuild rồi mới ngắt.
			han := time.Now().Add(20 * time.Second)
			for !slices.Contains(n.cacGoi(), rbRebuild) {
				if time.Now().After(han) {
					_ = cmd.Process.Kill()
					t.Fatalf("script không tới bước rebuild; output:\n%s", out.String())
				}
				time.Sleep(20 * time.Millisecond)
			}
			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatalf("gửi %v: %v", tc.sig, err)
			}
			err := cmd.Wait() // Wait xong thì out mới đủ
			ra, code := rbKetQua(t, out.Bytes(), err)
			rbMuon(t, ra, code, 128+int(tc.sig), "login: 201", "logout: 201")
			soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
		})
	}
}

// T4(b): Nest chết (hay mạng đứt) ĐÚNG LÚC logout. Lỗi mạng của logout phải
// thành một dòng LỖI + dòng CẢNH BÁO "phiên admin CÒN trong Redis", không
// phải traceback che mất lý do — phiên admin bỏ lại sống 7 ngày.
func TestRebuildProductView_LogoutLoiMang_VanCanhBao(t *testing.T) {
	n := &rbNestGia{logoutDutKetNoi: true}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, rbEnvNest(srv.URL))
	rbMuon(t, out, code, 1, "rebuild: 201 rebuilt=5 failed=0",
		"LỖI: logout thất bại", "CẢNH BÁO: phiên admin CÒN trong Redis")
	if strings.Contains(out, "Traceback") {
		t.Errorf("script ném traceback thay vì báo lỗi:\n%s", out)
	}
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// T4(a): thiếu docker (hoặc không có quyền vào socket docker) ⇒ subprocess.run
// ném OSError. Bước đếm phải ra dòng `LỖI: không đếm được…` và exit 1, không
// phải traceback.
func TestRebuildProductView_ThieuDocker_BaoLoiKhongTraceback(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skipf("không có python3: %v", err)
	}
	bin := t.TempDir()
	if err := os.Symlink(py, filepath.Join(bin, "python3")); err != nil {
		t.Fatalf("symlink python3: %v", err)
	}
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	// Go tìm `bash` bằng PATH của chính tiến trình test; PATH của script chỉ
	// có python3, nên lệnh `docker` của bước đếm không tồn tại.
	var env []string
	for _, kv := range rbEnv(rbEnvNest(srv.URL)) {
		if k, _, _ := strings.Cut(kv, "="); k != "PATH" {
			env = append(env, kv)
		}
	}
	cmd := exec.Command("bash", rebuildSh)
	cmd.Env = append(env, "PATH="+bin)
	raw, err := cmd.CombinedOutput()
	out, code := rbKetQua(t, raw, err)
	rbMuon(t, out, code, 1, "rebuild: 201 rebuilt=5 failed=0", "logout: 201", "LỖI: không đếm được")
	if strings.Contains(out, "Traceback") {
		t.Errorf("script ném traceback thay vì báo lỗi:\n%s", out)
	}
}

// rbEnvPG: biến để bước đếm của script đọc database ten. chayRebuild đã gỡ
// PG_CONTAINER khỏi môi trường thừa hưởng (và rbEnvNest đặt giá trị "không
// tồn tại"), nên đặt lại ở đây: của môi trường (CI đặt id service postgres),
// không có thì mặc định của script.
func rbEnvPG(t *testing.T, ten string) []string {
	t.Helper()
	c := os.Getenv("PG_CONTAINER")
	if c == "" {
		c = "flashsale_postgres"
	}
	return append(envDB(t, ten), "PG_CONTAINER="+c)
}

// rbDBCoView: DB trắng có schema và hai dòng product_view, không product nào
// — sau "rebuild" giả, bước đếm phải ra 2 dòng view, 0 product thiếu view.
func rbDBCoView(t *testing.T) []string {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, db.Conn, `
		INSERT INTO catalog.product_view (id, name, status, shop_id, shop_name, created_at, updated_at) VALUES
		  ('019ea7e7-0000-7000-8000-000000000001', 'a', 1, '019ea7e7-0000-7000-8000-0000000000f1', 's', '2026-09-20 09:00:00', '2026-09-20 09:00:00'),
		  ('019ea7e7-0000-7000-8000-000000000002', 'b', 1, '019ea7e7-0000-7000-8000-0000000000f1', 's', '2026-09-20 09:00:00', '2026-09-20 09:00:00')`)
	return rbEnvPG(t, db.Ten)
}

// Luồng đủ: login → rebuild → logout, đúng header, thân {} khi không có
// REBUILD_BATCH; in rebuilt/failed, thời gian, và số dòng view.
func TestRebuildProductView_LuongDayDu(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 0, "login: 201", "rebuild: 201 rebuilt=5 failed=0", "logout: 201",
		"product_view: 2 dòng", "chưa có view: 0")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
	soDong(t, "thân _rebuild-all", n.thanRebuild, []string{"{}"})

	// REBUILD_BATCH ⇒ body {"batchSize": N}.
	n2 := &rbNestGia{}
	srv2 := httptest.NewServer(n2)
	defer srv2.Close()
	out, code = chayRebuild(t, append(append(rbEnvNest(srv2.URL), envPG...), "REBUILD_BATCH=500"))
	rbMuon(t, out, code, 0, "batch=500", "rebuild: 201 rebuilt=5 failed=0")
	soDong(t, "thân _rebuild-all có batch", n2.thanRebuild, []string{`{"batchSize": 500}`})
}

// failed > 0: exit 1 dù status 201; vẫn logout và vẫn đếm.
func TestRebuildProductView_CoFailed_Exit1(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{rebuildBody: `{"success":true,"data":{"rebuilt":3,"failed":2},"msg":"Thao tác thành công"}`}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 1, "rebuild: 201 rebuilt=3 failed=2", "logout: 201", "product_view: 2 dòng", "failed=2")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Rebuild lâu hơn tuổi access token (900 s): logout bằng token cũ ra 401 thì
// script refresh (cookie refreshToken, giữ nguyên sid) rồi logout lại bằng
// token và cookie CSRF mới — không để sót phiên admin.
func TestRebuildProductView_TokenHetHan_RefreshRoiLogout(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{token1HetHan: true}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 0, "rebuild: 201 rebuilt=5 failed=0", "logout: 401", "refresh: 201", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout, rbRefresh, rbLogout})
}

// Login không trả cookie XSRF-TOKEN: script tự sinh cặp cookie/header (CSRF
// của Nest là double-submit không trạng thái) thay vì bỏ dở với một phiên
// không logout được.
func TestRebuildProductView_LoginKhongCoXSRF_TuSinh(t *testing.T) {
	envPG := rbDBCoView(t)
	n := &rbNestGia{khongXSRF: true}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 0, "CẢNH BÁO", "XSRF-TOKEN", "rebuild: 201 rebuilt=5 failed=0", "logout: 201")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuild, rbLogout})
}

// Còn product deleted=0 chưa có view sau rebuild: exit 1. Dùng chính seed lát
// 1b và 1c: 6 product deleted=0 (202–206, 209) không có view, 3 dòng view
// viết tay.
func TestRebuildProductView_ConProductThieuView_Exit1(t *testing.T) {
	db := testdb.TaoDatabaseCoSchema(t)
	chayScriptSeed(t, db.Conn, seedSP1BPath)
	envPG := rbEnvPG(t, db.Ten)
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...))
	rbMuon(t, out, code, 1, "rebuild: 201 rebuilt=5 failed=0", "product_view: 3 dòng", "chưa có view: 6")
}

// rbDBSeed: DB trắng đã nạp seed lát 1b + 1c; them là SQL chạy thêm (vd chèn
// dòng view mà rebuild của Nest sẽ dựng — NestJS giả không ghi DB).
func rbDBSeed(t *testing.T, them string) []string {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	chayScriptSeed(t, db.Conn, seedSP1BPath)
	if them != "" {
		execSQL(t, db.Conn, them)
	}
	return rbEnvPG(t, db.Ten)
}

// --id (spec §12.1): login → POST /admin/product-view/<id>/rebuild, KHÔNG
// thân → logout → kiểm bằng psql chỉ đọc rằng product còn deleted=0 và đã có
// dòng view; in avg_rating, review_count của dòng đó. Không đếm toàn bảng
// như _rebuild-all.
func TestRebuildProductView_MotSanPham_LuongDayDu(t *testing.T) {
	envPG := rbDBSeed(t, `
		INSERT INTO catalog.product_view (id, name, status, shop_id, shop_name, avg_rating, review_count, created_at, updated_at)
		SELECT id, name, status, shop_id, 'Seed 1b Có Logo Store', avg_rating, review_count, created_at, updated_at
		FROM catalog.products WHERE id = '`+rbID209+`'`)
	n := &rbNestGia{}
	srv := httptest.NewServer(n)
	defer srv.Close()

	out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...), "--id", rbID209)
	rbMuon(t, out, code, 0, "id="+rbID209, "login: 201", "rebuild: 201 productId="+rbID209, "logout: 201",
		"product_view "+rbID209+": có dòng; avg_rating=3.68 review_count=62")
	soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuildMot(rbID209), rbLogout})
	soDong(t, "thân rebuild một sản phẩm", n.thanRebuild, []string{""})
	if strings.Contains(out, "chưa có view:") {
		t.Errorf("--id mà vẫn đếm product thiếu view toàn bảng:\n%s", out)
	}
}

// --id: Nest trả 201 {ok: true} CẢ KHI product không tồn tại hay deleted≠0
// (câu UPSERT của rebuild lọc p.deleted = 0 nên không ghi gì), nên script tự
// kiểm và exit 1: 209 vẫn chưa có view; 201 đã xoá (dòng view viết tay của
// seed không cứu được); product không tồn tại. Vẫn logout.
func TestRebuildProductView_MotSanPham_KhongDungDuocView_Exit1(t *testing.T) {
	envPG := rbDBSeed(t, "")
	for _, tc := range []struct{ ten, id, loi string }{
		{"209 chưa có view", rbID209, "chưa có dòng catalog.product_view cho " + rbID209},
		{"201 đã xoá, có view viết tay", tienToSeedSP1B + "000000000201", "không tồn tại hoặc deleted≠0"},
		{"product không tồn tại", tienToSeedSP1B + "0000000009ff", "không tồn tại hoặc deleted≠0"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			n := &rbNestGia{}
			srv := httptest.NewServer(n)
			defer srv.Close()

			out, code := chayRebuild(t, append(rbEnvNest(srv.URL), envPG...), "--id", tc.id)
			rbMuon(t, out, code, 1, "rebuild: 201 productId="+tc.id, "logout: 201", "LỖI", tc.loi)
			soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuildMot(tc.id), rbLogout})
		})
	}
}

// --id: Nest từ chối (403) hay trả 201 mà thân không đúng {ok: true,
// productId: <id>}: exit 1, VẪN logout, không tới bước kiểm DB (PG_CONTAINER
// trỏ vào container không tồn tại, nên đụng DB là có dòng "không kiểm được").
func TestRebuildProductView_MotSanPham_NestTraSai_VanLogout(t *testing.T) {
	for _, tc := range []struct {
		ten    string
		status int
		body   string
		chua   string
	}{
		{"403", 403, `{"success":false,"data":null,"msg":"Permission denied: USER lacks 'product-view:rebuild'"}`,
			"Permission denied: USER lacks 'product-view:rebuild'"},
		{"ok false", 201, `{"success":true,"data":{"ok":false,"productId":"` + rbID209 + `"},"msg":"Thao tác thành công"}`,
			"không trả 201 {ok: true, productId}"},
		{"productId khác", 201, `{"success":true,"data":{"ok":true,"productId":"` + tienToSeedSP1B + `000000000205"},"msg":"Thao tác thành công"}`,
			"không trả 201 {ok: true, productId}"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			n := &rbNestGia{rebuildStatus: tc.status, rebuildBody: tc.body}
			srv := httptest.NewServer(n)
			defer srv.Close()

			out, code := chayRebuild(t, rbEnvNest(srv.URL), "--id", rbID209)
			rbMuon(t, out, code, 1, "rebuild: "+strconv.Itoa(tc.status), tc.chua, "logout: 201")
			if strings.Contains(out, "không kiểm được") || strings.Contains(out, "product_view ") {
				t.Errorf("Nest trả sai mà script vẫn kiểm DB:\n%s", out)
			}
			soDong(t, "các request", n.cacGoi(), []string{rbLogin, rbRebuildMot(rbID209), rbLogout})
		})
	}
}
