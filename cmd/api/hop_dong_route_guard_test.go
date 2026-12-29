// cmd/api/hop_dong_route_guard_test.go
//
// Test hợp đồng route↔guard (spec SP2 §13.1 M5; A26, AZ-C1; KS2 M3 §6.2 mục
// 1), chạy trong `go test ./... -short` (không DB, không Redis thật). Nguồn
// Nest là hai JSON do scripts/probe/p-route-guard.cjs chụp từ dist
// (DependenciesScanner của @nestjs/core 11.2.10, Task 2(a) của lát 2c):
// test/contract/testdata/nest-route-guards.json (143 route: method, path
// Express, public, csrfExempt, guards cục bộ, permissions…) và
// nest-app-guards.json (thứ tự năm APP_GUARD). Go gắn guard theo route nên
// mọi lệch giữa hai bên phải lộ ở đây, không đợi golden hay authdiff:
//
//	(e) routes.yaml ⇒ Go: mỗi rule go/shadow (trừ "*") ứng đúng một mục JSON
//	    (":x" ⇒ "{x}", so theo vị trí segment như shapeOf) và đúng một route
//	    chi.Walk;
//	(f)–(i) duyệt chi.Walk(buildMux), tức MỌI route Go dù đã có rule hay chưa;
//	    route Go không có đúng một mục JSON ⇒ đỏ;
//	(f) public của JSON ⇔ route Go gọi không token KHÔNG ra 401 "Token không
//	    tồn tại"; publicRoutes (luật (b)) trùng tập route public của JSON;
//	(g) csrfExempt của JSON ⇔ csrfMienGo (luật (c)); gọi với JWT hợp lệ mà
//	    thiếu cặp CSRF: không miễn ⇒ 403 CSRF, miễn ⇒ không 403 CSRF. Luật (d)
//	    dùng csrfMienNest dựng từ JSON (csrf_router_test.go);
//	(h) JWT role ADMIN (quyền "__ALL__") + cặp CSRF ⇒ checkerGia nhận ĐÚNG cả
//	    dãy permissions theo thứ tự; null ⇒ không lời gọi nào. Lượt role USER:
//	    Checker nhận dãy tới quyền USER thiếu đầu tiên, rồi 403
//	    "Permission denied: USER lacks '<p>'";
//	(i) guards có JwtAuthGuard cục bộ ⇔ Go chạy Verifier hai lượt: đếm
//	    GET session:<sid> trên redisPhienGia (2 lần; 1 ở route chỉ có JWT toàn
//	    cục; 0 ở route public — JwtAuthGuard của Nest bỏ qua route @Public(),
//	    kể cả khi gắn cục bộ);
//	(j) appGuards của nest-app-guards.json = guard.ThuTuToanCuc.
//
// Path có param dùng samplePath/sampleParamValues của router_test.go. Mỗi
// luật có test trên router THẬT (TestHopDongRouteGuard_KhopNest) và test "bắt
// được" trên router TỔNG HỢP với JSON giả (TestHopDongRouteGuard_BatDuocLech).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

const (
	duongNestRouteGuards = "../../test/contract/testdata/nest-route-guards.json"
	duongNestAppGuards   = "../../test/contract/testdata/nest-app-guards.json"
	// dauRouteGuard: khoá _dau mà p-route-guard.cjs in ở cả hai JSON.
	dauRouteGuard = `{"node":"v24.15.0","script":"scripts/probe/p-route-guard.cjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}`
	// sidHopDong: sid trong token của luật (f)–(i); bộ đếm chỉ đếm
	// GET session:<sidHopDong>.
	sidHopDong = "go-hop-dong-sid"
	// csrfHopDong: giá trị cặp CSRF (cookie XSRF-TOKEN = header X-XSRF-TOKEN).
	csrfHopDong = "go-hop-dong-csrf"
)

// mucNest là một route của nest-route-guards.json. Permissions null ⇒ nil.
type mucNest struct {
	Controller  string          `json:"controller"`
	Handler     string          `json:"handler"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	Public      bool            `json:"public"`
	CsrfExempt  bool            `json:"csrfExempt"`
	Guards      []string        `json:"guards"`
	Permissions []string        `json:"permissions"`
	Ownership   json.RawMessage `json:"ownership"`
	Roles       json.RawMessage `json:"roles"`
	RateLimit   json.RawMessage `json:"rateLimit"`
	TokenBucket json.RawMessage `json:"tokenBucket"`
	FeatureFlag json.RawMessage `json:"featureFlag"`
}

// phanTichBangNest đọc nest-route-guards.json strict: đúng hai khoá _dau,
// routes; _dau đúng byte của probe; mục không có trường lạ; có ít nhất một mục.
func phanTichBangNest(b []byte) ([]mucNest, error) {
	var f struct {
		Dau    json.RawMessage `json:"_dau"`
		Routes []mucNest       `json:"routes"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	if string(f.Dau) != dauRouteGuard {
		return nil, fmt.Errorf("_dau = %s, muốn %s", f.Dau, dauRouteGuard)
	}
	if len(f.Routes) == 0 {
		return nil, fmt.Errorf("routes rỗng")
	}
	return f.Routes, nil
}

// phanTichAppGuards đọc nest-app-guards.json strict: đúng hai khoá _dau,
// appGuards; _dau đúng byte của probe.
func phanTichAppGuards(b []byte) ([]string, error) {
	var f struct {
		Dau       json.RawMessage `json:"_dau"`
		AppGuards []string        `json:"appGuards"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	if string(f.Dau) != dauRouteGuard {
		return nil, fmt.Errorf("_dau = %s, muốn %s", f.Dau, dauRouteGuard)
	}
	return f.AppGuards, nil
}

func docBangNest(t *testing.T) []mucNest {
	t.Helper()
	b, err := os.ReadFile(duongNestRouteGuards)
	if err != nil {
		t.Fatal(err)
	}
	bang, err := phanTichBangNest(b)
	if err != nil {
		t.Fatalf("%s: %v", duongNestRouteGuards, err)
	}
	return bang
}

func docAppGuards(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(duongNestAppGuards)
	if err != nil {
		t.Fatal(err)
	}
	app, err := phanTichAppGuards(b)
	if err != nil {
		t.Fatalf("%s: %v", duongNestAppGuards, err)
	}
	return app
}

// patternChiNest đổi path Express của Nest sang pattern kiểu chi: mỗi segment
// ":x" thành "{x}".
func patternChiNest(path string) string {
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = "{" + s[1:] + "}"
		}
	}
	return strings.Join(segs, "/")
}

// khoaHinh: method + hình dạng path (shapeOf: param nào cũng thành "{}").
func khoaHinh(method, pattern string) string { return method + " " + shapeOf(pattern) }

// chiMucNest gom mục JSON theo khoaHinh.
func chiMucNest(bang []mucNest) map[string][]mucNest {
	m := map[string][]mucNest{}
	for _, x := range bang {
		k := khoaHinh(x.Method, patternChiNest(x.Path))
		m[k] = append(m[k], x)
	}
	return m
}

// demPhienHD đếm GET session:<sid> — hook đặt TRƯỚC hookPhienGia (go-redis
// gọi hook theo thứ tự thêm; hookPhienGia không gọi tiếp).
type demPhienHD struct {
	sid string
	mu  sync.Mutex
	n   int
}

func (c *demPhienHD) dem(cmd goredis.Cmder) {
	if a := cmd.Args(); cmd.Name() == "get" && len(a) == 2 && fmt.Sprint(a[1]) == "session:"+c.sid {
		c.mu.Lock()
		c.n++
		c.mu.Unlock()
	}
}

func (c *demPhienHD) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (c *demPhienHD) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		c.dem(cmd)
		return next(ctx, cmd)
	}
}

func (c *demPhienHD) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		for _, cmd := range cmds {
			c.dem(cmd)
		}
		return next(ctx, cmds)
	}
}

// layVaXoa trả số lần đếm được rồi đặt về 0.
func (c *demPhienHD) layVaXoa() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.n
	c.n = 0
	return n
}

// depsHopDong: depsLuatCSRF (secret, đồng hồ của luật CSRF) với Redis là
// redisPhienGia có bộ đếm GET session:<sidHopDong> và Quyen là một checkerGia
// mới.
func depsHopDong(t *testing.T) (routerDeps, *checkerGia, *demPhienHD) {
	t.Helper()
	d := depsLuatCSRF(t)
	ck, dem := moiCheckerGia(), &demPhienHD{sid: sidHopDong}
	d.Redis, d.Quyen = redisPhienGia(t, dem), ck
	return d, ck, dem
}

// tokenHD: access token hợp lệ (như tokenLuatCSRF) với role và sid sidHopDong.
func tokenHD(t *testing.T, role string) string {
	t.Helper()
	tok, err := testauth.MintAccess(secretLuatCSRF, "go-hop-dong-"+strings.ToLower(role), role, sidHopDong, dongHoLuatCSRF(), 300*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// goiHD gửi một request không thân qua h: tok rỗng ⇒ không Authorization;
// csrf ⇒ kèm cặp cookie XSRF-TOKEN và header X-XSRF-TOKEN khớp nhau.
func goiHD(h http.Handler, method, path, tok string, csrf bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if csrf {
		req.AddCookie(&http.Cookie{Name: authn.CSRFCookieName, Value: csrfHopDong})
		req.Header.Set(authn.CSRFHeaderName, csrfHopDong)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// moiTruongHD: cây route (Walk, samplePath), handler nhận request, checkerGia
// và bộ đếm của deps đã dựng cây, hai danh sách tay của Go và token ADMIN, USER.
type moiTruongHD struct {
	routes chi.Routes
	h      http.Handler
	ck     *checkerGia
	dem    *demPhienHD
	public map[string]string
	mien   map[string]string
	tokA   string
	tokU   string
}

// soLuatHD: số phép kiểm mỗi luật đã chạy (sàn chống xanh rỗng).
type soLuatHD struct {
	e, f, g, h, hQuyen int
	i                  [4]int // số route theo số lần đọc phiên mong đợi 0, 1, 2, 3 (3: JWT cục bộ + RecentAuth)
}

// quyenMuon: dãy lời gọi Checker mong đợi khi role gọi route m. Route public
// (Nest không gán req.user) hay permissions null/rỗng ⇒ không lời gọi. Với
// role thiếu một quyền: dãy dừng ở quyền thiếu đầu tiên (dung là quyền đó).
func quyenMuon(ck *checkerGia, m mucNest, role string) (goi []goiQuyen, dung authz.Permission) {
	if m.Public {
		return nil, ""
	}
	// Mỗi lần PoliciesGuard có mặt (lớp + method, vd PATCH /reviews/:id của
	// lát 3g) là một lượt kiểm đủ permissions.
	lan := max(1, demGuard(m.Guards, "PoliciesGuard"))
	for range lan {
		for _, p := range m.Permissions {
			goi = append(goi, goiQuyen{role, authz.Permission(p)})
			if !ck.bang[role][authz.Permission(p)] {
				return goi, authz.Permission(p)
			}
		}
	}
	return goi, ""
}

func demGuard(gs []string, ten string) int {
	n := 0
	for _, g := range gs {
		if g == ten {
			n++
		}
	}
	return n
}

// kiemHopDongRouteGuard chạy luật (e)–(j) và trả vi phạm theo thứ tự: (e), mục
// thiếu, (f), (g), (h), (i), (j); trong mỗi luật theo thứ tự route của Walk.
func kiemHopDongRouteGuard(t *testing.T, mt moiTruongHD, rules []proxy.Rule, bang []mucNest, app []string) ([]string, soLuatHD) {
	t.Helper()
	var bad []string
	var so soLuatHD
	idx := chiMucNest(bang)
	walked := walkRoutes(t, mt.routes)
	soGo := map[string]int{}
	for _, w := range walked {
		soGo[khoaHinh(w.method, w.pattern)]++
	}

	// (e)
	for _, r := range rules {
		if r.Mode == proxy.ModeNest || r.Match == "*" || slices.Contains(ngoaiChi, r.Match) {
			continue
		}
		so.e++
		k := khoaHinh(r.Method, r.Path)
		if n := len(idx[k]); n != 1 {
			bad = append(bad, fmt.Sprintf("(e) rule %q mode %s: %d mục Nest cùng method và hình path, muốn đúng 1", r.Match, r.Mode, n))
		}
		if n := soGo[k]; n != 1 {
			bad = append(bad, fmt.Sprintf("(e) rule %q mode %s: %d route Go cùng method và hình path, muốn đúng 1", r.Match, r.Mode, n))
		}
	}

	// Mỗi route Go phải có đúng một mục JSON; luật (f)–(i) chỉ xét route có.
	type capHD struct {
		w    walkedRoute
		m    mucNest
		path string
	}
	var ds []capHD
	for _, w := range walked {
		ms := idx[khoaHinh(w.method, w.pattern)]
		if len(ms) != 1 {
			bad = append(bad, fmt.Sprintf("(f–i) route Go %s: %d mục trong nest-route-guards.json cùng method và hình path, muốn đúng 1 — route Go phải có đúng một route Nest", w.key(), len(ms)))
			continue
		}
		path, ok := samplePath(mt.routes, w.method, w.pattern)
		if !ok {
			bad = append(bad, fmt.Sprintf("(f–i) %s: không dựng được path mẫu (đã thử %q) — thêm giá trị vào sampleParamValues", w.key(), sampleParamValues))
			continue
		}
		ds = append(ds, capHD{w, ms[0], path})
	}

	// (f)
	for _, c := range ds {
		so.f++
		if _, ok := mt.public[c.w.key()]; ok != c.m.Public {
			bad = append(bad, fmt.Sprintf("(f) %s: có trong publicRoutes = %v, JSON public = %v", c.w.key(), ok, c.m.Public))
		}
		rec := goiHD(mt.h, c.w.method, c.path, "", false)
		bi401 := rec.Code == http.StatusUnauthorized && msgEnvelope(rec.Body.Bytes()) == msgThieuTokenNest
		if c.m.Public == bi401 {
			bad = append(bad, fmt.Sprintf("(f) %s (gọi %s %s không token): status %d msg %q — JSON public = %v, muốn %s 401 %q",
				c.w.key(), c.w.method, c.path, rec.Code, msgEnvelope(rec.Body.Bytes()), c.m.Public,
				map[bool]string{true: "KHÔNG", false: "đúng"}[c.m.Public], msgThieuTokenNest))
		}
	}

	// (g)
	for _, c := range ds {
		if c.w.method == http.MethodGet || c.w.method == http.MethodHead {
			continue
		}
		so.g++
		if _, ok := mt.mien[c.w.key()]; ok != c.m.CsrfExempt {
			bad = append(bad, fmt.Sprintf("(g) %s: có trong csrfMienGo = %v, JSON csrfExempt = %v", c.w.key(), ok, c.m.CsrfExempt))
		}
		rec := goiHD(mt.h, c.w.method, c.path, mt.tokA, false)
		biCSRF := rec.Code == http.StatusForbidden && msgEnvelope(rec.Body.Bytes()) == msgCSRFNest
		if c.m.CsrfExempt == biCSRF {
			bad = append(bad, fmt.Sprintf("(g) %s (gọi %s %s, JWT hợp lệ, không cặp CSRF): status %d msg %q — JSON csrfExempt = %v, muốn %s 403 %q",
				c.w.key(), c.w.method, c.path, rec.Code, msgEnvelope(rec.Body.Bytes()), c.m.CsrfExempt,
				map[bool]string{true: "KHÔNG", false: "đúng"}[c.m.CsrfExempt], msgCSRFNest))
		}
	}

	// (h) và (i): một request ADMIN + cặp CSRF cho cả hai luật, rồi một
	// request USER cho (h).
	var badI []string
	for _, c := range ds {
		so.h++
		if len(c.m.Permissions) > 0 {
			so.hQuyen++
		}
		truoc := len(mt.ck.LoiGoi())
		mt.dem.layVaXoa()
		_ = goiHD(mt.h, c.w.method, c.path, mt.tokA, true)
		goi, phien := mt.ck.LoiGoi()[truoc:], mt.dem.layVaXoa()
		if muon, _ := quyenMuon(mt.ck, c.m, "ADMIN"); !slices.Equal(goi, muon) {
			bad = append(bad, fmt.Sprintf("(h) %s role ADMIN + cặp CSRF: Checker nhận %v, muốn %v (JSON permissions %q)", c.w.key(), goi, muon, c.m.Permissions))
		}
		muonPhien := 0
		if !c.m.Public {
			muonPhien = 1
			if slices.Contains(c.m.Guards, "JwtAuthGuard") {
				muonPhien = 2
			}
			// RequireRecentAuthGuard (lát 3e) đọc session:<sid> thêm một lần.
			if slices.Contains(c.m.Guards, "RequireRecentAuthGuard") {
				muonPhien++
			}
		}
		so.i[muonPhien]++
		if phien != muonPhien {
			badI = append(badI, fmt.Sprintf("(i) %s role ADMIN + cặp CSRF: %d lần GET session:<sid>, muốn %d (JSON public = %v, guards %q)", c.w.key(), phien, muonPhien, c.m.Public, c.m.Guards))
		}

		truoc = len(mt.ck.LoiGoi())
		rec := goiHD(mt.h, c.w.method, c.path, mt.tokU, true)
		goi = mt.ck.LoiGoi()[truoc:]
		muon, dung := quyenMuon(mt.ck, c.m, "USER")
		if !slices.Equal(goi, muon) {
			bad = append(bad, fmt.Sprintf("(h) %s role USER + cặp CSRF: Checker nhận %v, muốn %v — Perm phải dừng ở quyền USER thiếu đầu tiên (JSON permissions %q)", c.w.key(), goi, muon, c.m.Permissions))
		} else if dung != "" {
			if m := authz.MsgThieuQuyen("USER", dung); rec.Code != http.StatusForbidden || msgEnvelope(rec.Body.Bytes()) != m {
				bad = append(bad, fmt.Sprintf("(h) %s role USER + cặp CSRF: status %d msg %q, muốn 403 %q", c.w.key(), rec.Code, msgEnvelope(rec.Body.Bytes()), m))
			}
		}
	}
	bad = append(bad, badI...)

	// (j)
	if !slices.Equal(app, guard.ThuTuToanCuc[:]) {
		bad = append(bad, fmt.Sprintf("(j) nest-app-guards.json appGuards = %q, guard.ThuTuToanCuc = %q", app, guard.ThuTuToanCuc))
	}
	return bad, so
}

// Hợp đồng route↔guard trên router THẬT (buildMux, testDeps có checkerGia;
// Redis là redisPhienGia có bộ đếm), với hai JSON chụp từ dist và routes.yaml
// thật. Sàn: mỗi luật xét ít nhất một route; (i) có route ở cả ba mức 0, 1, 2
// lượt JWT; (h) có ít nhất một route Go mang permissions (từ lát 2c: POST
// /auth/{userId}/anonymize với user:anonymize — spec SP2 §13.4.6). Không route
// public nào của JSON có permissions (nên (h) không phải định nghĩa lời gọi
// của PoliciesGuard khi không có user).
func TestHopDongRouteGuard_KhopNest(t *testing.T) {
	bang, app := docBangNest(t), docAppGuards(t)
	for _, m := range bang {
		if m.Public && len(m.Permissions) > 0 {
			t.Errorf("JSON: route public %s %s có permissions %q — luật (h) chưa định nghĩa ca này", m.Method, m.Path, m.Permissions)
		}
	}
	tbl, err := proxy.LoadRoutes(routesYAML)
	if err != nil {
		t.Fatalf("nạp %s: %v", routesYAML, err)
	}
	d, ck, dem := depsHopDong(t)
	mt := moiTruongHD{routes: buildMux(d), h: buildRouter(voiObsMoi(d)), ck: ck, dem: dem,
		public: publicRoutes, mien: csrfMienGo, tokA: tokenHD(t, "ADMIN"), tokU: tokenHD(t, "USER")}
	bad, so := kiemHopDongRouteGuard(t, mt, tbl.Rules(), bang, app)
	for _, v := range bad {
		t.Error(v)
	}
	if so.e < 1 || so.f < 1 || so.g < 1 || so.h < 1 || so.hQuyen < 1 || so.i[0] < 1 || so.i[1] < 1 || so.i[2] < 1 || so.i[3] < 1 {
		t.Errorf("số phép kiểm = %+v, muốn mỗi luật ≥ 1, (h) có route mang permissions và (i) có cả ba mức 0, 1, 2 "+
			"lượt JWT (sàn chống xanh rỗng)", so)
	}
	t.Logf("%d mục JSON; (e) %d rule; (f) %d route; (g) %d route ghi; (h) %d route × ADMIN, USER (%d route có permissions); (i) 0/1/2/3 lần đọc phiên: %d/%d/%d/%d route",
		len(bang), so.e, so.f, so.g, so.h, so.hQuyen, so.i[0], so.i[1], so.i[2], so.i[3])
}

// Luật (e)–(j) phải bắt được mọi kiểu lệch — router TỔNG HỢP với guard THẬT
// (guards(depsHopDong, checkerGia)) và JSON giả khớp nó; mỗi ca sửa JSON (hay
// routes.yaml, appGuards) một chỗ ⇒ đúng các vi phạm mong đợi. Thêm: bộ đọc
// JSON từ chối file hỏng.
func TestHopDongRouteGuard_BatDuocLech(t *testing.T) {
	d, ck, dem := depsHopDong(t)
	g := guards(d, ck)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	mux := chi.NewRouter()
	mux.Use(middleware.RoutePath)
	mux.Route("/api/v1", func(r chi.Router) {
		r.With(g.Public()).Get("/hd/cong-khai", ok)
		r.With(g.Protected()).Get("/hd/doc/{id}", ok)
		r.With(g.ProtectedCSRF()).Post("/hd/ghi", ok)
		r.With(g.ProtectedCSRF(guard.JWTLai())).Post("/hd/ghi-jwt", ok)
		r.With(g.ProtectedCSRF(guard.JWTLai(), guard.Perm(authz.ProductRead, authz.UserAnonymize, authz.ProductCreate))).Patch("/hd/quyen/{id}", ok)
		r.With(g.PublicRL(5, time.Minute)).Post("/hd/mien", ok)
	})
	mt := moiTruongHD{routes: mux, h: mux, ck: ck, dem: dem,
		public: map[string]string{"GET /api/v1/hd/cong-khai": "tổng hợp", "POST /api/v1/hd/mien": "tổng hợp"},
		mien:   map[string]string{"POST /api/v1/hd/mien": "tổng hợp"},
		tokA:   tokenHD(t, "ADMIN"), tokU: tokenHD(t, "USER")}
	muc := func(method, path string, public, mien bool, guards []string, perms ...string) mucNest {
		return mucNest{Controller: "HdController", Handler: "h", Method: method, Path: path, Public: public, CsrfExempt: mien, Guards: guards, Permissions: perms}
	}
	goc := func() []mucNest {
		return []mucNest{
			muc("GET", "/api/v1/hd/cong-khai", true, false, []string{}),
			muc("GET", "/api/v1/hd/doc/:id", false, false, []string{}),
			muc("POST", "/api/v1/hd/ghi", false, false, []string{}),
			muc("POST", "/api/v1/hd/ghi-jwt", false, false, []string{"JwtAuthGuard"}),
			muc("PATCH", "/api/v1/hd/quyen/:id", false, false, []string{"JwtAuthGuard", "PoliciesGuard"}, "product:read", "user:anonymize", "product:create"),
			muc("POST", "/api/v1/hd/mien", true, true, []string{}),
			muc("DELETE", "/api/v1/hd/chi-nest/:id", false, false, []string{"JwtAuthGuard", "PoliciesGuard"}, "shop:delete"),
		}
	}
	rule := func(match string, mode proxy.Mode) proxy.Rule {
		if match == "*" {
			return proxy.Rule{Match: match, Mode: mode}
		}
		m, p, _ := strings.Cut(match, " ")
		return proxy.Rule{Match: match, Method: m, Path: p, Mode: mode}
	}
	ruleGoc := []proxy.Rule{rule("GET /api/v1/hd/doc/{id}", proxy.ModeGo), rule("POST /api/v1/hd/ghi-jwt", proxy.ModeShadow),
		rule("DELETE /api/v1/hd/chi-nest/{id}", proxy.ModeNest), rule("*", proxy.ModeNest)}
	sua := func(bang []mucNest, path string, f func(*mucNest)) []mucNest {
		for i := range bang {
			if bang[i].Path == path {
				f(&bang[i])
				return bang
			}
		}
		t.Fatalf("JSON giả không có %s", path)
		return nil
	}

	for _, tc := range []struct {
		ten   string
		bang  []mucNest
		rules []proxy.Rule
		app   []string
		want  []string
	}{
		{ten: "JSON khớp router ⇒ không vi phạm", bang: goc(), want: nil},
		{ten: "routes.yaml trỏ route chưa có ở Nest lẫn Go", bang: goc(),
			rules: append(slices.Clone(ruleGoc), rule("GET /api/v1/hd/khong-co", proxy.ModeGo)),
			want:  []string{`(e) rule "GET /api/v1/hd/khong-co" mode go: 0 mục Nest`, `(e) rule "GET /api/v1/hd/khong-co" mode go: 0 route Go`}},
		{ten: "routes.yaml đẩy sang Go route chỉ Nest có", bang: goc(),
			rules: []proxy.Rule{rule("DELETE /api/v1/hd/chi-nest/{id}", proxy.ModeShadow)},
			want:  []string{`(e) rule "DELETE /api/v1/hd/chi-nest/{id}" mode shadow: 0 route Go`}},
		{ten: "route Go thiếu mục JSON",
			bang: slices.DeleteFunc(goc(), func(m mucNest) bool { return m.Path == "/api/v1/hd/ghi" }),
			want: []string{"(f–i) route Go POST /api/v1/hd/ghi: 0 mục"}},
		{ten: "hai mục JSON cùng hình với một route Go",
			bang: append(goc(), muc("GET", "/api/v1/hd/doc/:ma", false, false, []string{})),
			want: []string{`(e) rule "GET /api/v1/hd/doc/{id}" mode go: 2 mục Nest`, "(f–i) route Go GET /api/v1/hd/doc/{id}: 2 mục"}},
		{ten: "public lệch: JSON không public",
			bang: sua(goc(), "/api/v1/hd/cong-khai", func(m *mucNest) { m.Public = false }),
			want: []string{"(f) GET /api/v1/hd/cong-khai: có trong publicRoutes = true, JSON public = false",
				"(f) GET /api/v1/hd/cong-khai (gọi GET /api/v1/hd/cong-khai không token): status 200",
				"(i) GET /api/v1/hd/cong-khai role ADMIN + cặp CSRF: 0 lần GET session:<sid>, muốn 1"}},
		{ten: "public lệch: JSON public",
			bang: sua(goc(), "/api/v1/hd/doc/:id", func(m *mucNest) { m.Public = true }),
			want: []string{"(f) GET /api/v1/hd/doc/{id}: có trong publicRoutes = false, JSON public = true",
				`(f) GET /api/v1/hd/doc/{id} (gọi GET /api/v1/hd/doc/1 không token): status 401 msg "Token không tồn tại"`,
				"(i) GET /api/v1/hd/doc/{id} role ADMIN + cặp CSRF: 1 lần GET session:<sid>, muốn 0"}},
		{ten: "csrfExempt lệch: JSON miễn",
			bang: sua(goc(), "/api/v1/hd/ghi", func(m *mucNest) { m.CsrfExempt = true }),
			want: []string{"(g) POST /api/v1/hd/ghi: có trong csrfMienGo = false, JSON csrfExempt = true",
				`(g) POST /api/v1/hd/ghi (gọi POST /api/v1/hd/ghi, JWT hợp lệ, không cặp CSRF): status 403 msg "CSRF token invalid or missing"`}},
		{ten: "csrfExempt lệch: JSON không miễn",
			bang: sua(goc(), "/api/v1/hd/mien", func(m *mucNest) { m.CsrfExempt = false }),
			want: []string{"(g) POST /api/v1/hd/mien: có trong csrfMienGo = true, JSON csrfExempt = false",
				"(g) POST /api/v1/hd/mien (gọi POST /api/v1/hd/mien, JWT hợp lệ, không cặp CSRF): status 200"}},
		{ten: "permission: Go thiếu (JSON có, Go không Perm)",
			bang: sua(goc(), "/api/v1/hd/ghi-jwt", func(m *mucNest) { m.Permissions = []string{"order:read"} }),
			want: []string{"(h) POST /api/v1/hd/ghi-jwt role ADMIN + cặp CSRF: Checker nhận [], muốn [{ADMIN order:read}]",
				"(h) POST /api/v1/hd/ghi-jwt role USER + cặp CSRF: Checker nhận [], muốn [{USER order:read}]"}},
		{ten: "permission: Go thừa (JSON null)",
			bang: sua(goc(), "/api/v1/hd/quyen/:id", func(m *mucNest) { m.Permissions = nil }),
			want: []string{"(h) PATCH /api/v1/hd/quyen/{id} role ADMIN + cặp CSRF: Checker nhận [{ADMIN product:read} {ADMIN user:anonymize} {ADMIN product:create}], muốn []",
				"(h) PATCH /api/v1/hd/quyen/{id} role USER + cặp CSRF: Checker nhận [{USER product:read} {USER user:anonymize}], muốn []"}},
		{ten: "permission: Go thừa một quyền cuối",
			bang: sua(goc(), "/api/v1/hd/quyen/:id", func(m *mucNest) { m.Permissions = m.Permissions[:2] }),
			want: []string{"(h) PATCH /api/v1/hd/quyen/{id} role ADMIN + cặp CSRF: Checker nhận [{ADMIN product:read} {ADMIN user:anonymize} {ADMIN product:create}], muốn [{ADMIN product:read} {ADMIN user:anonymize}]"}},
		{ten: "permission: sai thứ tự",
			bang: sua(goc(), "/api/v1/hd/quyen/:id", func(m *mucNest) {
				m.Permissions = []string{"user:anonymize", "product:read", "product:create"}
			}),
			want: []string{"(h) PATCH /api/v1/hd/quyen/{id} role ADMIN + cặp CSRF: Checker nhận [{ADMIN product:read} {ADMIN user:anonymize} {ADMIN product:create}], muốn [{ADMIN user:anonymize} {ADMIN product:read} {ADMIN product:create}]",
				"(h) PATCH /api/v1/hd/quyen/{id} role USER + cặp CSRF: Checker nhận [{USER product:read} {USER user:anonymize}], muốn [{USER user:anonymize}]"}},
		{ten: "JWT cục bộ lệch: JSON không có, Go chạy hai lượt",
			bang: sua(goc(), "/api/v1/hd/ghi-jwt", func(m *mucNest) { m.Guards = []string{} }),
			want: []string{"(i) POST /api/v1/hd/ghi-jwt role ADMIN + cặp CSRF: 2 lần GET session:<sid>, muốn 1"}},
		{ten: "JWT cục bộ lệch: JSON có, Go một lượt",
			bang: sua(goc(), "/api/v1/hd/ghi", func(m *mucNest) { m.Guards = []string{"JwtAuthGuard"} }),
			want: []string{"(i) POST /api/v1/hd/ghi role ADMIN + cặp CSRF: 1 lần GET session:<sid>, muốn 2"}},
		{ten: "appGuards lệch thứ tự", bang: goc(),
			app:  []string{"JwtAuthGuard", "TokenBucketGuard", "RateLimitGuard", "FeatureFlagGuard", "CsrfGuard"},
			want: []string{"(j) nest-app-guards.json appGuards"}},
		{ten: "appGuards thiếu một guard", bang: goc(),
			app:  []string{"JwtAuthGuard", "RateLimitGuard", "TokenBucketGuard", "CsrfGuard"},
			want: []string{"(j) nest-app-guards.json appGuards"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rules, app := tc.rules, tc.app
			if rules == nil {
				rules = ruleGoc
			}
			if app == nil {
				app = guard.ThuTuToanCuc[:]
			}
			bad, so := kiemHopDongRouteGuard(t, mt, rules, tc.bang, app)
			assertViolations(t, bad, tc.want)
			if muon := (soLuatHD{e: 2, f: 6, g: 4, h: 6, hQuyen: 1, i: [4]int{2, 2, 2, 0}}); tc.want == nil && so != muon {
				t.Errorf("số phép kiểm = %+v, muốn %+v", so, muon)
			}
		})
	}

	// Lượt USER trên JSON gốc dừng ở quyền thiếu đầu tiên và ra 403 của Perm:
	// PATCH /hd/quyen/{id} có product:read (USER có), user:anonymize (USER
	// thiếu), product:create — Checker nhận đúng hai lời gọi đầu.
	truoc := len(ck.LoiGoi())
	rec := goiHD(mux, http.MethodPatch, "/api/v1/hd/quyen/1", mt.tokU, true)
	if goi := ck.LoiGoi()[truoc:]; !slices.Equal(goi, []goiQuyen{{"USER", authz.ProductRead}, {"USER", authz.UserAnonymize}}) ||
		rec.Code != http.StatusForbidden || msgEnvelope(rec.Body.Bytes()) != authz.MsgThieuQuyen("USER", authz.UserAnonymize) {
		t.Errorf("USER PATCH /hd/quyen/1 = %d %s, Checker nhận %v", rec.Code, rec.Body, goi)
	}

	for ten, b := range map[string]string{
		"_dau sai":        `{"_dau":{"node":"v0"},"routes":[{"method":"GET","path":"/x"}]}`,
		"khoá lạ ở gốc":   `{"_dau":` + dauRouteGuard + `,"routes":[{"method":"GET","path":"/x"}],"them":1}`,
		"khoá lạ ở mục":   `{"_dau":` + dauRouteGuard + `,"routes":[{"method":"GET","path":"/x","la":1}]}`,
		"routes rỗng":     `{"_dau":` + dauRouteGuard + `,"routes":[]}`,
		"không phải JSON": `{"_dau":`,
	} {
		if _, err := phanTichBangNest([]byte(b)); err == nil {
			t.Errorf("phanTichBangNest(%s): nhận, muốn lỗi", ten)
		}
	}
	for ten, b := range map[string]string{
		"_dau sai": `{"_dau":{},"appGuards":["JwtAuthGuard"]}`,
		"khoá lạ":  `{"_dau":` + dauRouteGuard + `,"appGuards":[],"them":1}`,
	} {
		if _, err := phanTichAppGuards([]byte(b)); err == nil {
			t.Errorf("phanTichAppGuards(%s): nhận, muốn lỗi", ten)
		}
	}
	if p := patternChiNest("/api/v1/products/:productId/images"); p != "/api/v1/products/{productId}/images" {
		t.Errorf("patternChiNest = %q", p)
	}
}
