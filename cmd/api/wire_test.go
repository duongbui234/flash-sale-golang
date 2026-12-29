// cmd/api/wire_test.go
//
// Đồng hồ và bộ sinh tiêm qua routerDeps (spec SP2 A34, §11.2 N2): field
// mới, và guards(d, ck) đưa d.Now vào Verifier, Limiter, TokenBucket. Lát 2c
// (spec SP2 §13.1 M4): guards(d, ck) gán Set.Quyen = ck; buildMux dựng
// iam/rbac đúng một lần.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Kiểu của ba field mới khớp hàm mặc định mà constructor dùng khi field nil.
var _ = routerDeps{Now: clock.NowUTC, SinhSID: authn.SIDNgauNhien, SinhHex32: authn.Hex32NgauNhien}

// routerDeps.Now đi vào cả ba guard của guards(d, ck): RateLimit (mốc
// ZREMRANGEBYSCORE, score và member ZADD), TokenBucket (ARGV cuối của Lua),
// Verifier (exp so với Now). Redis là cổng chết 127.0.0.1:9 kèm
// testredis.GhiVet: lệnh vẫn vào vết dù gửi lỗi, nên đọc được tham số mà
// không cần hạ tầng. Now nil ⇒ đồng hồ thật.
func TestGuards_DongHoTiem(t *testing.T) {
	const ms = int64(1790675283159) // 2026-09-29T09:48:03.159Z: đã qua so với đồng hồ thật
	const key = "rate_limit:10.9.8.7:/api/v1/x"
	moi := func(t *testing.T, now func() time.Time) (routerDeps, *testredis.Vet) {
		d := testDeps()
		cfg := *d.Cfg
		cfg.JWTSecret = "test-secret-wire"
		d.Cfg, d.Now = &cfg, now
		d.Redis = goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
		t.Cleanup(func() { _ = d.Redis.Close() })
		return d, testredis.GhiVet(d.Redis)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	goi := func(h http.Handler, authz string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
		req.RemoteAddr = "10.9.8.7:5555"
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	codinh := func() time.Time { return time.UnixMilli(ms).UTC() }
	// exp = ms/1000 + 300: còn hạn theo đồng hồ tiêm, đã hết hạn theo đồng hồ thật.
	tok, err := testauth.MintAccess("test-secret-wire", "user-wire", "USER", "sid-wire", time.UnixMilli(ms), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	coLenh := func(lenh [][]string, muon ...string) bool {
		return slices.ContainsFunc(lenh, func(l []string) bool { return slices.Equal(l, muon) })
	}

	t.Run("RateLimit và TokenBucket", func(t *testing.T) {
		d, vet := moi(t, codinh)
		g := guards(d, d.Quyen)
		if code := goi(g.Public()(ok), ""); code != http.StatusOK { // Redis chết ⇒ fail-open
			t.Fatalf("Public: status %d, muốn 200", code)
		}
		lenh := vet.Lay()
		if len(lenh) != 4 || !coLenh(lenh, "ZREMRANGEBYSCORE", key, "0", strconv.FormatInt(ms-60000, 10)) ||
			!coLenh(lenh, "EXPIRE", key, "61") || len(lenh[2]) != 4 || lenh[2][0] != "ZADD" || lenh[2][2] != strconv.FormatInt(ms, 10) ||
			!regexp.MustCompile(`^1790675283159-[0-9a-z]{6}$`).MatchString(lenh[2][3]) {
			t.Errorf("vết RateLimit = %q, muốn pipeline 4 lệnh theo mốc %d", lenh, ms)
		}
		vet.Xoa()
		_ = goi(g.PublicTB("popular")(ok), "") // TokenBucket lỗi kết nối ⇒ 500; ARGV đã vào vết
		lenh = vet.Lay()
		if len(lenh) != 5 || lenh[4][0] != "EVALSHA" || lenh[4][len(lenh[4])-1] != strconv.FormatInt(ms, 10) {
			t.Errorf("vết PublicTB = %q, muốn RateLimit rồi EVALSHA có ARGV cuối %d", lenh, ms)
		}
	})

	t.Run("Verifier", func(t *testing.T) {
		d, vet := moi(t, codinh)
		// JWT qua theo đồng hồ tiêm ⇒ GET session:<sid> ⇒ Redis chết ⇒ 500.
		if code := goi(guards(d, d.Quyen).Protected()(ok), "Bearer "+tok); code != http.StatusInternalServerError {
			t.Errorf("Protected: status %d, muốn 500 (qua JWT rồi lỗi Redis)", code)
		}
		if lenh := vet.Lay(); !coLenh(lenh, "GET", "session:sid-wire") {
			t.Errorf("vết = %q, muốn có GET session:sid-wire", lenh)
		}
	})

	t.Run("Now nil ⇒ đồng hồ thật", func(t *testing.T) {
		d, vet := moi(t, nil)
		g := guards(d, d.Quyen)
		if code := goi(g.Protected()(ok), "Bearer "+tok); code != http.StatusUnauthorized {
			t.Errorf("Protected: status %d, muốn 401 (token hết hạn theo giờ thật)", code)
		}
		if lenh := vet.Lay(); len(lenh) != 0 {
			t.Errorf("token hết hạn mà vẫn có lệnh Redis: %q", lenh)
		}
		truoc := time.Now().UnixMilli()
		_ = goi(g.Public()(ok), "")
		sau := time.Now().UnixMilli()
		lenh := vet.Lay()
		if len(lenh) != 4 || len(lenh[2]) != 4 {
			t.Fatalf("vết RateLimit = %q", lenh)
		}
		if score, err := strconv.ParseInt(lenh[2][2], 10, 64); err != nil || score < truoc || score > sau {
			t.Errorf("score ZADD = %s, muốn trong [%d, %d] (giờ thật)", lenh[2][2], truoc, sau)
		}
	})
}

// routerDeps.DummyBcrypt đi qua mountIAM vào auth.Deps.DummyBcrypt (spec SP2
// §12.1 M7, §12.4; hợp đồng 2b §3 mục 2): rỗng ⇒ buildRouter panic với thông
// điệp của auth.New — lỗi nối dây lộ ngay lúc boot, không đợi request login
// đầu tiên; có giá trị (testDeps: dummyBcryptThu) ⇒ dựng được và route login
// phục vụ (thân {} ⇒ 400 DTO trước mọi lệnh Redis; testDeps không Redis nên
// RateLimit, TokenBucket cho qua).
func TestBuildRouter_DummyBcryptVaoAuth(t *testing.T) {
	d := testDeps()
	d.DummyBcrypt = ""
	func() {
		defer func() {
			if r := recover(); fmt.Sprint(r) != "auth: Deps.DummyBcrypt rỗng — run() phải gọi auth.SinhDummy" {
				t.Errorf("buildRouter với DummyBcrypt rỗng: recover = %v, muốn panic của auth.New", r)
			}
		}()
		buildRouter(d)
	}()
	h := buildRouter(voiObsMoi(testDeps()))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if muon := `{"success":false,"data":null,"msg":"Email không được để trống"}`; rec.Code != http.StatusBadRequest || httpxtest.Cu(rec.Body.String()) != muon {
		t.Errorf("POST /api/v1/auth/login {} = %d %s, muốn 400 %s", rec.Code, rec.Body, muon)
	}
}

// guards(d, ck) gán Set.Quyen = ck (spec SP2 §13.1 M4) và bước guard.Perm của
// bộ đó gọi đúng ck, không Checker nào khác; Verifier, Limiter, TB vẫn dựng từ
// d. ck nil ⇒ Set.Quyen nil ⇒ Perm panic lúc dựng route (thông điệp của Task
// 1). testDeps() đặt Quyen là checkerGia.
func TestGuards_SetQuyenLaChecker(t *testing.T) {
	d, ckDeps, _ := depsHopDong(t)
	ck := moiCheckerGia()
	g := guards(d, ck)
	if g.Quyen != authz.Checker(ck) {
		t.Fatalf("guards(d, ck).Quyen = %v, muốn ck", g.Quyen)
	}
	if g.Verifier == nil || g.Limiter == nil || g.TB == nil {
		t.Errorf("guards(d, ck) = %+v, muốn đủ Verifier, Limiter, TB", g)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := g.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.UserAnonymize))(ok)
	if rec := goiHD(h, http.MethodPost, "/x", tokenHD(t, "ADMIN"), true); rec.Code != http.StatusOK {
		t.Errorf("ADMIN qua Perm(user:anonymize) = %d %s, muốn 200", rec.Code, rec.Body)
	}
	if goi := ck.LoiGoi(); !slices.Equal(goi, []goiQuyen{{"ADMIN", authz.UserAnonymize}}) || len(ckDeps.LoiGoi()) != 0 {
		t.Errorf("ck nhận %v, d.Quyen nhận %v; muốn ck nhận đúng [{ADMIN user:anonymize}], d.Quyen không gì", goi, ckDeps.LoiGoi())
	}

	g = guards(d, nil)
	if g.Quyen != nil {
		t.Fatalf("guards(d, nil).Quyen = %v, muốn nil", g.Quyen)
	}
	func() {
		defer func() {
			if r := recover(); fmt.Sprint(r) != "guard: Perm cần Set.Quyen (authz.Checker) — nối routerDeps.Quyen hay rbac.Module" {
				t.Errorf("Perm trên guards(d, nil): recover = %v, muốn panic lúc dựng", r)
			}
		}()
		g.ProtectedCSRF(guard.Perm(authz.UserAnonymize))
	}()
	if _, la := testDeps().Quyen.(*checkerGia); !la {
		t.Errorf("testDeps().Quyen = %T, muốn *checkerGia", testDeps().Quyen)
	}
}

// buildMux dựng iam/rbac ĐÚNG MỘT lần (spec SP2 §13.1 M4): trong mã không phải
// test của package main chỉ có hai lời gọi rbac.New, một ở func buildMux cho
// router, một ở viecBoot để đồng bộ lúc boot; và buildMux nối: q := rbac.New(…); ck := d.Quyen; nil ⇒ ck = q;
// g := guards(d, ck); mountIAM(r, d, g, q). run() (main.go) để Quyen nil. Đọc
// cây cú pháp vì testDeps đặt checkerGia: hai rbac.Module (một cho Perm, một
// cho auth.Deps.Quyen) không lộ ra ở test hành vi nào không có hạ tầng.
func TestBuildMux_MotRbacModule(t *testing.T) {
	tep, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	in := func(n ast.Node) string {
		var b bytes.Buffer
		if err := printer.Fprint(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	var goi []string
	var buildMux, run *ast.FuncDecl
	for _, p := range tep {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, dc := range f.Decls {
			fd, la := dc.(*ast.FuncDecl)
			if !la {
				continue
			}
			switch {
			case fd.Recv == nil && fd.Name.Name == "buildMux":
				buildMux = fd
			case fd.Recv == nil && fd.Name.Name == "run":
				run = fd
			}
			ast.Inspect(fd, func(n ast.Node) bool {
				if c, la := n.(*ast.CallExpr); la && in(c.Fun) == "rbac.New" {
					goi = append(goi, p+": "+fd.Name.Name)
				}
				return true
			})
		}
	}
	if !slices.Equal(goi, []string{"wire.go: buildMux", "wire_boot.go: viecBoot"}) {
		t.Errorf("lời gọi rbac.New (file: hàm) = %q, muốn đúng [wire.go: buildMux, wire_boot.go: viecBoot]", goi)
	}
	if buildMux == nil || run == nil {
		t.Fatal("không thấy func buildMux hay func run")
	}
	than := in(buildMux.Body)
	for _, can := range []string{
		"q := rbac.New(rbac.Deps{Pool: d.Pool, Redis: d.Redis, Logger: d.Logger})",
		"ck := d.Quyen",
		"if ck == nil {\n\t\tck = q\n\t}",
		"g := guards(d, ck)",
		"mountIAM(r, d, g, q)",
	} {
		if !strings.Contains(than, can) {
			t.Errorf("thân buildMux thiếu %q:\n%s", can, than)
		}
	}
	ast.Inspect(run.Body, func(n ast.Node) bool {
		if kv, la := n.(*ast.KeyValueExpr); la && in(kv.Key) == "Quyen" {
			t.Errorf("run() đặt routerDeps.Quyen (%s), muốn để nil: buildMux dùng rbac.Module", in(kv))
		}
		return true
	})
}
