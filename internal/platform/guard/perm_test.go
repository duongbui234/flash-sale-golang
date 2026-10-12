package guard

// Test -short của bước Perm (PoliciesGuard cục bộ; spec SP2 §8.2, §8.3,
// §13.1 M3; A21, ID-025, ID-028; hợp đồng soạn plan 2c §2 Task 1, §4 dòng 3).
// Checker giả tại chỗ (checkerThu): Task 1 không cần iam/rbac. Redis là
// moRedisHook (không mạng), Verifier thật với đồng hồ tiêm, token ký bằng
// secretGhi. Khi checkerThu có rdb, mỗi lời gọi gửi SISMEMBER perms:<role> <p>
// như enforcePermission, nên vết lệnh cho thấy Perm chạy ở đâu trong chuỗi.

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

// pathAnon: route anonymize với uuid đích không tồn tại (hợp đồng 2c §0).
const pathAnon = "/api/v1/auth/5b2c0000-0000-7000-8000-00000000dead/anonymize"

var rlAnon = pipelineRL(uidGhi, pathAnon, "1790675223159", "61")

// checkerThu: authz.Checker giả. Ghi mọi lời gọi "<role> <p>" theo thứ tự;
// co[p] là kết quả; loi khác nil ⇒ trả lỗi đó. rdb khác nil ⇒ gửi SISMEMBER
// perms:<role> <p> qua client đó trước khi trả.
type checkerThu struct {
	mu  sync.Mutex
	goi []string
	co  map[authz.Permission]bool
	loi error
	rdb *goredis.Client
}

func (c *checkerThu) CoQuyen(ctx context.Context, role string, p authz.Permission) (bool, error) {
	c.mu.Lock()
	c.goi = append(c.goi, role+" "+string(p))
	c.mu.Unlock()
	if c.rdb != nil {
		if err := c.rdb.SIsMember(ctx, "perms:"+role, string(p)).Err(); err != nil {
			return false, err
		}
	}
	if c.loi != nil {
		return false, c.loi
	}
	return c.co[p], nil
}

func (c *checkerThu) layGoi() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.goi)
}

func setPerm(rdb *goredis.Client, ck authz.Checker) Set {
	s := setGhi(rdb)
	s.Quyen = ck
	return s
}

// tokenRole: access token hợp lệ (secretGhi, uidGhi, sidGhi) với claim role
// là chuỗi role.
func tokenRole(t *testing.T, role string) string {
	t.Helper()
	tok, err := testauth.MintAccess(secretGhi, uidGhi, role, sidGhi, dongHoGhi(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// tokenTho: access token ký đúng secret, claim role viết tay: cuaRole là đoạn
// JSON chèn vào payload (`"role":null,`, `"role":5,`; rỗng ⇒ không có claim).
func tokenTho(t *testing.T, cuaRole string) string {
	t.Helper()
	payload := `{"sub":"` + uidGhi + `",` + cuaRole + `"sid":"` + sidGhi + `","tokenType":"access","iat":1790675283,"exp":1790675583}`
	tok, err := testauth.KyTho("HS256", secretGhi, []byte(`{"alg":"HS256","typ":"JWT"}`), []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// goiPerm: như goiGhi, cộng CorrelationID ngoài cùng và slot lỗi của
// httpx.Fail; trả lỗi Fail đã cất (chỉ khi status ≥ 500).
func goiPerm(mw func(http.Handler) http.Handler, y yeuCauGhi) (*httptest.ResponseRecorder, bool, error) {
	vao := false
	h := middleware.CorrelationID(mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		vao = true
		w.WriteHeader(http.StatusOK)
	})))
	req := httptest.NewRequest(y.method, y.path, nil)
	req = req.WithContext(httpx.WithErrSlot(req.Context()))
	req.RemoteAddr = "10.0.0.1:5555"
	if y.auth != "" {
		req.Header.Set("Authorization", y.auth)
	}
	if y.cookie != "" {
		req.Header.Set("Cookie", authn.CSRFCookieName+"="+y.cookie)
	}
	if y.xsrf != "" {
		req.Header.Set(authn.CSRFHeaderName, y.xsrf)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, vao, httpx.ErrFrom(req.Context())
}

// kiemLoi: status, thân envelope đúng từng byte, có X-Correlation-ID, không
// header X-RateLimit-* nào (spec SP2 §8.4 dòng "Header").
func kiemLoi(t *testing.T, rec *httptest.ResponseRecorder, status int, m string) {
	t.Helper()
	if muon := `{"success":false,"data":null,"msg":"` + m + `"}`; rec.Code != status || rec.Body.String() != muon {
		t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), status, muon)
	}
	if rec.Header().Get("X-Correlation-ID") == "" {
		t.Errorf("thiếu X-Correlation-ID")
	}
	for k := range rec.Header() {
		if strings.HasPrefix(strings.ToLower(k), "x-ratelimit-") {
			t.Errorf("có header %s, Policies không gắn X-RateLimit-*", k)
		}
	}
}

func dungAnon(tok string) yeuCauGhi {
	return yeuCauGhi{http.MethodPost, pathAnon, "Bearer " + tok, "abc", "abc"}
}

// Role thiếu quyền ⇒ 403 MsgThieuQuyen(role, p) qua httpx.Fail (d01: thân 403
// USER dài 84 byte), handler không chạy, lỗi không cất vào slot; Checker
// nhận đúng (role của token, p) một lần, sau hai lượt JWT và RateLimit.
func TestPerm_ThieuQuyen403(t *testing.T) {
	for _, role := range []string{"USER", "SELLER"} {
		t.Run(role, func(t *testing.T) {
			rdb, g := moRedisHook(t, phienCon, 0)
			ck := &checkerThu{}
			rec, vao, loi := goiPerm(setPerm(rdb, ck).ProtectedCSRF(JWTLai(), Perm(authz.UserAnonymize)), dungAnon(tokenRole(t, role)))
			if vao || loi != nil {
				t.Errorf("handler chạy = %v, lỗi slot = %v; muốn không chạy, slot rỗng", vao, loi)
			}
			kiemLoi(t, rec, http.StatusForbidden, "Permission denied: "+role+" lacks 'user:anonymize'")
			if role == "USER" && rec.Body.Len() != 84 {
				t.Errorf("thân 403 USER dài %d byte, muốn 84", rec.Body.Len())
			}
			if got := ck.layGoi(); !slices.Equal(got, []string{role + " user:anonymize"}) {
				t.Errorf("Checker nhận %v", got)
			}
			soVet(t, g, ghep(jwtLuot, rlAnon, jwtLuot)...)
		})
	}
}

// Không có user trong context (Perm đặt không sau JWT; không route nào của
// Go như vậy) ⇒ 403 "User not authenticated" (policies.guard.ts:24), không
// gọi Checker.
func TestPerm_KhongUser403(t *testing.T) {
	ck := &checkerThu{}
	rec, vao, loi := goiPerm(Perm(authz.UserAnonymize)(Set{Quyen: ck}), dungAnon("khong-dung-toi"))
	if vao || loi != nil {
		t.Errorf("handler chạy = %v, lỗi slot = %v", vao, loi)
	}
	kiemLoi(t, rec, http.StatusForbidden, authz.MsgChuaXacThuc)
	if got := ck.layGoi(); len(got) != 0 {
		t.Errorf("Checker nhận %v, muốn không lời gọi nào", got)
	}
}

// Role ngoài enum (khuyết, null, "", "admin", "ADMIN ", "GHOST") ⇒ 500
// "Internal server error" ở bước Policies, KHÔNG gọi Checker nên không
// SISMEMBER (A21, ID-025; Nest gửi SISMEMBER perms:<chuỗi> rồi mới 500, hay
// 201 khi role khuyết: NB-050). Lỗi cất vào slot cho AccessLog. Hai lượt JWT
// và RateLimit đã chạy (ZADD trước 500).
func TestPerm_RoleKhongHopLe500_KhongGoiChecker(t *testing.T) {
	for _, tc := range []struct {
		ten string
		tok func(t *testing.T) string
	}{
		{"claim role vắng", func(t *testing.T) string { return tokenTho(t, "") }},
		{"role null", func(t *testing.T) string { return tokenTho(t, `"role":null,`) }},
		{"role rỗng", func(t *testing.T) string { return tokenRole(t, "") }},
		{"admin chữ thường", func(t *testing.T) string { return tokenRole(t, "admin") }},
		{"ADMIN có dấu cách", func(t *testing.T) string { return tokenRole(t, "ADMIN ") }},
		{"GHOST", func(t *testing.T) string { return tokenRole(t, "GHOST") }},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, g := moRedisHook(t, phienCon, 0)
			ck := &checkerThu{co: map[authz.Permission]bool{authz.UserAnonymize: true}, rdb: rdb}
			rec, vao, loi := goiPerm(setPerm(rdb, ck).ProtectedCSRF(JWTLai(), Perm(authz.UserAnonymize)), dungAnon(tc.tok(t)))
			if vao {
				t.Errorf("handler chạy với role ngoài enum")
			}
			kiemLoi(t, rec, http.StatusInternalServerError, "Internal server error")
			if !errors.Is(loi, errRoleNgoaiEnum) {
				t.Errorf("lỗi slot = %v, muốn errRoleNgoaiEnum", loi)
			}
			if got := ck.layGoi(); len(got) != 0 {
				t.Errorf("Checker nhận %v, muốn không lời gọi nào", got)
			}
			soVet(t, g, ghep(jwtLuot, rlAnon, jwtLuot)...)
		})
	}
}

// Checker lỗi (Redis/SQL) ⇒ 500 qua httpx.Fail, lỗi gốc nằm trong slot,
// handler không chạy, không thử permission sau.
func TestPerm_CheckerLoi500(t *testing.T) {
	rdb, _ := moRedisHook(t, phienCon, 0)
	goc := errors.New("redis sập ở SISMEMBER")
	ck := &checkerThu{loi: goc}
	rec, vao, loi := goiPerm(setPerm(rdb, ck).ProtectedCSRF(JWTLai(), Perm(authz.UserAnonymize, authz.ProductRead)), dungAnon(tokenRole(t, "ADMIN")))
	if vao {
		t.Errorf("handler chạy dù Checker lỗi")
	}
	kiemLoi(t, rec, http.StatusInternalServerError, "Internal server error")
	if !errors.Is(loi, goc) {
		t.Errorf("lỗi slot = %v, muốn bọc %v", loi, goc)
	}
	if got := ck.layGoi(); !slices.Equal(got, []string{"ADMIN user:anonymize"}) {
		t.Errorf("Checker nhận %v", got)
	}
}

// Nhiều permission: AND theo thứ tự khai, dừng ở quyền thiếu đầu tiên
// (policies.guard.ts:27-31): msg nêu đúng quyền đó, quyền sau không hỏi.
func TestPerm_NhieuQuyen_DungOQuyenThieuDau(t *testing.T) {
	ps := []authz.Permission{authz.ProductRead, authz.UserAnonymize, authz.ProductCreate}
	for _, tc := range []struct {
		ten  string
		role string
		co   map[authz.Permission]bool
		code int
		msg  string
		goi  []string
	}{
		{"thiếu quyền giữa", "USER", map[authz.Permission]bool{authz.ProductRead: true, authz.ProductCreate: true}, 403,
			"Permission denied: USER lacks 'user:anonymize'", []string{"USER product:read", "USER user:anonymize"}},
		{"thiếu quyền đầu", "SELLER", map[authz.Permission]bool{authz.UserAnonymize: true}, 403,
			"Permission denied: SELLER lacks 'product:read'", []string{"SELLER product:read"}},
		{"đủ cả ba ⇒ handler", "ADMIN", map[authz.Permission]bool{authz.ProductRead: true, authz.UserAnonymize: true, authz.ProductCreate: true}, 200,
			"", []string{"ADMIN product:read", "ADMIN user:anonymize", "ADMIN product:create"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, _ := moRedisHook(t, phienCon, 0)
			ck := &checkerThu{co: tc.co}
			rec, vao, _ := goiPerm(setPerm(rdb, ck).ProtectedCSRF(JWTLai(), Perm(ps...)), dungAnon(tokenRole(t, tc.role)))
			if vao != (tc.code == http.StatusOK) {
				t.Errorf("handler chạy = %v, muốn %v", vao, tc.code == http.StatusOK)
			}
			if tc.code == http.StatusOK {
				if rec.Code != http.StatusOK {
					t.Errorf("status %d, muốn 200", rec.Code)
				}
			} else {
				kiemLoi(t, rec, tc.code, tc.msg)
			}
			if got := ck.layGoi(); !slices.Equal(got, tc.goi) {
				t.Errorf("Checker nhận %v, muốn %v", got, tc.goi)
			}
		})
	}
}

// batPanic: thông điệp panic của f (rỗng ⇒ không panic).
func batPanic(f func()) (m string) {
	defer func() {
		if r := recover(); r != nil {
			m = r.(string)
		}
	}()
	f()
	return ""
}

// Lỗi nối dây lộ lúc dựng route, không đợi request: Set.Quyen nil ⇒ panic
// (như DummyBcrypt rỗng của iam/auth); Perm() không permission nào ⇒ panic
// (Nest coi metadata rỗng là cho qua, Go không cho khai như vậy).
func TestPerm_QuyenNil_Panic(t *testing.T) {
	rdb, _ := moRedisHook(t, phienCon, 0)
	if m := batPanic(func() { setGhi(rdb).ProtectedCSRF(JWTLai(), Perm(authz.UserAnonymize)) }); m != "guard: Perm cần Set.Quyen (authz.Checker) — nối routerDeps.Quyen hay rbac.Module" {
		t.Errorf("Set.Quyen nil: panic %q", m)
	}
	if m := batPanic(func() { Perm() }); m != "guard: Perm cần ít nhất một permission" {
		t.Errorf("Perm(): panic %q", m)
	}
	if m := batPanic(func() { setPerm(rdb, &checkerThu{}).ProtectedCSRF(JWTLai(), Perm(authz.UserAnonymize)) }); m != "" {
		t.Errorf("Set.Quyen có: panic %q", m)
	}
}

// ProtectedCSRF(JWTLai(), Perm(p)) là guard của anonymize (spec SP2 §13.2):
// JWT → RateLimit → CSRF → JWT lượt hai → Perm, đo bằng vết lệnh Redis (Checker
// gửi SISMEMBER). 401 trước 429 trước 403 CSRF trước Policies; 403 CSRF thắng
// lỗi quyền (không SISMEMBER, d16, d17); 403 Policies sau ZADD; role không
// phải chuỗi ⇒ 401 ở Verifier lượt một, trước ZADD (ID-028, §13.7 điểm 3).
func TestProtectedCSRF_PermSauJWTLai(t *testing.T) {
	user, admin := tokenRole(t, "USER"), tokenRole(t, "ADMIN")
	sisUser := []string{"SISMEMBER perms:USER user:anonymize"}
	for _, tc := range []struct {
		ten   string
		get   func(string, int) (string, error)
		zcard int64
		y     yeuCauGhi
		code  int
		msg   string
		vet   []string
		goi   []string
		co    bool // Checker trả true
	}{
		{"không token ⇒ 401, không lệnh", phienCon, 0, yeuCauGhi{http.MethodPost, pathAnon, "", "abc", "abc"},
			401, "Token không tồn tại", nil, nil, false},
		{"role là số ⇒ 401 trước ZADD", phienCon, 0, dungAnon(tokenTho(t, `"role":5,`)),
			401, "Token không hợp lệ", nil, nil, false},
		{"ZCARD 100 ⇒ 429 trước CSRF và Policies", phienCon, 100, yeuCauGhi{http.MethodPost, pathAnon, "Bearer " + user, "", ""},
			429, "Quá nhiều request. Vui lòng thử lại sau 60 giây.", ghep(jwtLuot, rlAnon), nil, false},
		{"thiếu CSRF ⇒ 403 CSRF sau ZADD, không Policies", phienCon, 0, yeuCauGhi{http.MethodPost, pathAnon, "Bearer " + user, "", ""},
			403, msgCSRF, ghep(jwtLuot, rlAnon), nil, false},
		{"CSRF lệch, role ADMIN ⇒ 403 CSRF", phienCon, 0, yeuCauGhi{http.MethodPost, pathAnon, "Bearer " + admin, "abc", "abd"},
			403, msgCSRF, ghep(jwtLuot, rlAnon), nil, false},
		{"phiên mất giữa hai lượt ⇒ 401 sau ZADD, không Policies", func(k string, lan int) (string, error) {
			if strings.HasPrefix(k, "session:") && lan == 1 {
				return "1", nil
			}
			return "", goredis.Nil
		}, 0, dungAnon(user), 401, "Phiên đăng nhập đã bị thu hồi", ghep(jwtLuot, rlAnon, jwtLuot[:1]), nil, false},
		{"role ngoài enum ⇒ 500 sau JWT lượt hai, không SISMEMBER", phienCon, 0, dungAnon(tokenRole(t, "GHOST")),
			500, "Internal server error", ghep(jwtLuot, rlAnon, jwtLuot), nil, false},
		{"USER ⇒ 403 Policies sau JWT lượt hai", phienCon, 0, dungAnon(user),
			403, "Permission denied: USER lacks 'user:anonymize'", ghep(jwtLuot, rlAnon, jwtLuot, sisUser), []string{"USER user:anonymize"}, false},
		{"ADMIN ⇒ handler", phienCon, 0, dungAnon(admin),
			200, "", ghep(jwtLuot, rlAnon, jwtLuot, []string{"SISMEMBER perms:ADMIN user:anonymize"}), []string{"ADMIN user:anonymize"}, true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rdb, g := moRedisHook(t, tc.get, tc.zcard)
			ck := &checkerThu{co: map[authz.Permission]bool{authz.UserAnonymize: tc.co}, rdb: rdb}
			rec, vao := goiGhi(setPerm(rdb, ck).ProtectedCSRF(JWTLai(), Perm(authz.UserAnonymize)), tc.y)
			if rec.Code != tc.code || vao != (tc.code == http.StatusOK) {
				t.Fatalf("status=%d vao=%v body=%s, muốn %d", rec.Code, vao, rec.Body.String(), tc.code)
			}
			if tc.msg != "" {
				if got := msg(t, rec); got != tc.msg {
					t.Errorf("msg = %q, muốn %q", got, tc.msg)
				}
			}
			soVet(t, g, tc.vet...)
			if got := ck.layGoi(); !slices.Equal(got, tc.goi) {
				t.Errorf("Checker nhận %v, muốn %v", got, tc.goi)
			}
		})
	}
}

// ThuTuToanCuc là thứ tự năm APP_GUARD của Nest (app.module.ts:133-134,
// throttler.module.ts:16, feature-flags.module.ts:21, csrf.module.ts:8;
// ADR-001), nguồn của comment đầu package: comment phải nêu đúng thứ tự đó
// (bỏ hậu tố Guard) và nêu bước Perm của 2c. Test hợp đồng route↔guard của
// cmd/api so hằng này với nest-app-guards.json (lát 2c Task 4).
func TestThuTuToanCuc_KhopCommentPackage(t *testing.T) {
	if ThuTuToanCuc != [5]string{"JwtAuthGuard", "RateLimitGuard", "TokenBucketGuard", "FeatureFlagGuard", "CsrfGuard"} {
		t.Fatalf("ThuTuToanCuc = %v", ThuTuToanCuc)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "guard.go", nil, parser.ParseComments|parser.PackageClauseOnly)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Join(strings.Fields(f.Doc.Text()), " ")
	var ten []string
	for _, g := range ThuTuToanCuc {
		ten = append(ten, strings.TrimSuffix(g, "Guard"))
	}
	for _, can := range []string{strings.Join(ten, " → "), "2c: Perm(ps…)"} {
		if !strings.Contains(doc, can) {
			t.Errorf("comment đầu package guard thiếu %q", can)
		}
	}
}
