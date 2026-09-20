// cmd/api/golden_fixture_test.go
//
// Golden kèm fixture (spec SP1 §10.1): route đọc DB chỉ so được với golden
// NestJS khi Go đọc ĐÚNG dữ liệu lúc chụp. capture-golden.sh dump data các
// bảng trong `fixture` của mục requests.yaml CÙNG LƯỢT chụp, vào
// test/golden/fixtures/<id>.sql. Test ở đây dựng DB trắng từ db/schema.sql +
// fixture đó, dựng router THẬT (buildRouter) với pool và Redis thật, replay
// đúng request đã chụp qua một server thật (httptest.NewServer — net/http bỏ
// thân của HEAD như server thật), rồi so:
//   - status + body bằng CHÍNH proxy.JSONDiffer mà shadowproxy dùng (có cấu
//     trúc, lá tuyệt đối, số so theo literal) — "khớp" ở đây và "match" trong
//     phiên shadow là một định nghĩa;
//   - header hai chiều trừ volatile (soSanhHeaderGolden, router_test.go).
//
// Chốt máy (chạy cả ở -short): mọi rule mode shadow/go trong routes.yaml phải
// có ít nhất một golden kèm fixture mà request của nó khớp rule đó theo
// proxy.Table.Match (TestGoldenFixture_MoiRuleShadowGoCoGolden) — đưa route
// sang shadow/go mà chưa chụp golden là đỏ.
//
// test/contract bỏ qua các golden này TƯỜNG MINH (golden_replay_test.go):
// GO_UPSTREAM đang chạy đọc DB dev, không phải fixture.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// lechCoChuY: golden kèm fixture mà Go CỐ Ý trả khác NestJS (sai khác đã đăng
// ký ở docs/intentional-diffs.md). Test không bỏ qua chúng: nó khoá (1) golden
// vẫn đúng status Nest đã ghi ở đây — Nest đổi hành vi thì đỏ để xem lại — và
// (2) Go trả ĐÚNG như golden `giong` (status, body, header).
var lechCoChuY = map[string]struct {
	ma         string // mã trong docs/intentional-diffs.md
	nestStatus int    // status golden NestJS phải có
	giong      string // golden mà response Go phải khớp
}{
	"categories-tree-if-none-match": {ma: "ID-001", nestStatus: http.StatusNotModified, giong: "categories-tree"},
}

// goldenCoFixture: id các golden có request.fixture, đã sắp xếp.
func goldenCoFixture(t *testing.T) []string {
	t.Helper()
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(rec.Request.Fixture) > 0 {
			out = append(out, id)
		}
	}
	return out
}

// Chạy cả ở -short (chỉ đọc file): requests.yaml, golden và fixture phải khớp
// nhau theo cả hai chiều, và lechCoChuY không được mục. Nhờ vậy xoá một golden
// kèm fixture (hay quên chụp một mục mới) là đỏ, thay vì replay bên dưới lặng
// lẽ bớt đi một ca.
func TestGoldenFixture_KhopRequestsYAMLVaFile(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	khai := map[string][]string{}
	for _, r := range reqs {
		if len(r.Fixture) > 0 {
			khai[r.ID] = r.Fixture
		}
	}
	coFixture := goldenCoFixture(t)

	for id, bang := range khai {
		rec, err := golden.Load(id)
		if err != nil {
			t.Errorf("requests.yaml khai %q kèm fixture %v nhưng chưa có golden (%v) — chạy scripts/capture-golden.sh", id, bang, err)
			continue
		}
		if !slices.Equal(rec.Request.Fixture, bang) {
			t.Errorf("golden %q ghi fixture %v, requests.yaml khai %v — chụp lại", id, rec.Request.Fixture, bang)
		}
	}
	for _, id := range coFixture {
		if _, co := khai[id]; !co {
			t.Errorf("golden %q kèm fixture nhưng requests.yaml không khai mục đó kèm fixture", id)
		}
		if _, err := golden.FixtureSQL(id); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
	}

	files, err := os.ReadDir(golden.FixturesDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	for _, f := range files {
		id := strings.TrimSuffix(f.Name(), ".sql")
		if !slices.Contains(coFixture, id) {
			t.Errorf("fixtures/%s không thuộc golden nào kèm fixture — xoá hoặc chụp lại", f.Name())
		}
	}

	for id, l := range lechCoChuY {
		for _, can := range []string{id, l.giong} {
			if !slices.Contains(coFixture, can) {
				t.Errorf("lechCoChuY[%q] (%s) trỏ tới golden %q không có (hoặc không kèm fixture)", id, l.ma, can)
			}
		}
	}
}

// Chốt máy, chạy cả ở -short (chỉ đọc file): MỌI rule mode shadow/go trong
// routes.yaml phải có ít nhất một golden kèm fixture mà request của nó khớp
// rule đó. Không có thì route đó nhận traffic thật (go) hay bị so trong phiên
// shadow mà CI chưa từng so Go với NestJS trên đúng dữ liệu lúc chụp —
// TestGoldenFixture_ReplayRouterThat chỉ replay những gì có golden.
func TestGoldenFixture_MoiRuleShadowGoCoGolden(t *testing.T) {
	tbl, err := proxy.LoadRoutes(routesYAML)
	if err != nil {
		t.Fatalf("nạp %s: %v", routesYAML, err)
	}
	var reqs []golden.Request
	for _, id := range goldenCoFixture(t) {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		reqs = append(reqs, rec.Request)
	}
	n := 0
	for _, r := range tbl.Rules() {
		if r.Mode != proxy.ModeNest {
			n++
		}
	}
	t.Logf("%s: %d rule shadow/go được đối chiếu với %d golden kèm fixture", routesYAML, n, len(reqs))

	for _, v := range ruleThieuGoldenFixture(tbl, reqs) {
		t.Error(v)
	}
}

// ruleThieuGoldenFixture trả vi phạm: rule mode shadow/go của tbl mà không
// request nào trong reqs khớp. "Khớp" là CHÍNH tbl.Match trên (method, path
// dạng escape bỏ query) — đúng lời gọi proxy dùng để chọn rule cho một
// request (proxy.go: p.table.Match(r.Method, r.URL.EscapedPath())): rule đầu
// tiên thắng, HEAD theo rule GET, bỏ một "/" cuối, "%2F" không tách segment.
// Nhờ vậy golden của một path mà rule đứng trước "nuốt" mất không được tính
// cho rule sau. Path golden không parse được là vi phạm, không bị bỏ qua.
func ruleThieuGoldenFixture(tbl *proxy.Table, reqs []golden.Request) []string {
	var bad []string
	phu := map[proxy.Rule]bool{}
	for _, r := range reqs {
		u, err := url.Parse(r.Path)
		if err != nil {
			bad = append(bad, fmt.Sprintf("golden %q: path %q không parse được: %v", r.ID, r.Path, err))
			continue
		}
		phu[tbl.Match(r.Method, u.EscapedPath())] = true
	}
	for _, rule := range tbl.Rules() {
		if rule.Mode == proxy.ModeNest || phu[rule] {
			continue
		}
		bad = append(bad, fmt.Sprintf(
			"rule %q mode %s: không golden kèm fixture nào có request khớp rule này (theo proxy.Table.Match) — "+
				"thêm mục kèm fixture vào test/golden/requests.yaml rồi chụp bằng scripts/capture-golden.sh",
			rule.Match, rule.Mode))
	}
	return bad
}

// Luật trên phải bắt được rule shadow/go không golden nào khớp — chạy trên
// routes.yaml và golden TỔNG HỢP.
func TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu(t *testing.T) {
	get := func(id, path string) golden.Request {
		return golden.Request{ID: id, Method: http.MethodGet, Path: path}
	}
	tests := []struct {
		name string
		yaml string
		reqs []golden.Request
		want []string // chuỗi con phải có, mỗi vi phạm một chuỗi, đúng thứ tự
	}{
		{
			name: "rule shadow có golden khớp thì không vi phạm; rule nest không cần golden",
			yaml: `
- match: "GET /api/v1/categories/tree"
  mode: shadow
- match: "GET /api/v1/cart"
  mode: nest
- match: "*"
  mode: nest
`,
			reqs: []golden.Request{get("tree", "/api/v1/categories/tree")},
			want: nil,
		},
		{
			name: "HEAD, dấu / cuối và query string khớp rule GET như proxy thật",
			yaml: `
- match: "GET /api/v1/a"
  mode: go
- match: "GET /api/v1/b"
  mode: shadow
- match: "GET /api/v1/c/{id}"
  mode: go
`,
			reqs: []golden.Request{
				{ID: "a-head", Method: http.MethodHead, Path: "/api/v1/a"},
				get("b-gach-cuoi", "/api/v1/b/"),
				get("c-query", "/api/v1/c/42?x=1"),
			},
			want: nil,
		},
		{
			name: "rule go không golden nào khớp",
			yaml: `
- match: "GET /api/v1/categories/tree"
  mode: shadow
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "*"
  mode: nest
`,
			reqs: []golden.Request{get("tree", "/api/v1/categories/tree")},
			want: []string{`rule "GET /api/v1/products/{id}" mode go`},
		},
		{
			name: "golden khớp rule ĐỨNG TRƯỚC không phủ rule sau (rule đầu tiên thắng)",
			yaml: `
- match: "GET /api/v1/x/{id}"
  mode: shadow
- match: "GET /api/v1/x/moi"
  mode: go
`,
			reqs: []golden.Request{get("x-moi", "/api/v1/x/moi")},
			want: []string{`rule "GET /api/v1/x/moi" mode go`},
		},
		{
			// P7: proxy so trên EscapedPath, "%2F" nằm trong MỘT segment.
			// So trên u.Path (đã decode thành /api/v1/x/a/y) sẽ tính nhầm
			// golden này cho rule, trong khi proxy không bao giờ đẩy request
			// đó vào rule ấy.
			name: "path golden so theo EscapedPath như proxy: %2F không tách segment",
			yaml: `
- match: "GET /api/v1/x/{id}/y"
  mode: shadow
`,
			reqs: []golden.Request{get("x-2f", "/api/v1/x/a%2Fy")},
			want: []string{`rule "GET /api/v1/x/{id}/y" mode shadow`},
		},
		{
			name: "sai method không phủ rule",
			yaml: `
- match: "GET /api/v1/a"
  mode: shadow
`,
			reqs: []golden.Request{{ID: "a-post", Method: http.MethodPost, Path: "/api/v1/a"}},
			want: []string{`rule "GET /api/v1/a" mode shadow`},
		},
		{
			name: "không có golden kèm fixture nào thì mọi rule shadow/go đều vi phạm",
			yaml: `
- match: "GET /api/v1/a"
  mode: shadow
- match: "GET /api/v1/b"
  mode: nest
- match: "GET /api/v1/c"
  mode: go
`,
			reqs: nil,
			want: []string{`rule "GET /api/v1/a" mode shadow`, `rule "GET /api/v1/c" mode go`},
		},
		{
			name: "path golden không parse được là vi phạm, không bị bỏ qua",
			yaml: `
- match: "GET /api/v1/a"
  mode: shadow
`,
			reqs: []golden.Request{get("hong", "/api/v1/a%zz")},
			want: []string{`golden "hong": path "/api/v1/a%zz"`, `rule "GET /api/v1/a" mode shadow`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "routes.yaml")
			if err := os.WriteFile(p, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			tbl, err := proxy.LoadRoutes(p)
			if err != nil {
				t.Fatalf("LoadRoutes: %v", err)
			}
			assertViolations(t, ruleThieuGoldenFixture(tbl, tc.reqs), tc.want)
		})
	}
}

// replayQuaServer gửi đúng request đã chụp tới srv và trả response (thân đã đọc).
func replayQuaServer(t *testing.T, srv *httptest.Server, r golden.Request) (*http.Response, []byte) {
	t.Helper()
	var body io.Reader
	if r.Body != "" {
		body = strings.NewReader(r.Body)
	}
	req, err := http.NewRequest(r.Method, srv.URL+r.Path, body)
	if err != nil {
		t.Fatal(err)
	}
	if r.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("gọi router (%s %s): %v", r.Method, r.Path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

func TestGoldenFixture_ReplayRouterThat(t *testing.T) {
	// depsRedisThat trước: Skip khi -short, Fatal khi thiếu env.
	d, rdb := depsRedisThat(t)
	ids := goldenCoFixture(t)
	if len(ids) == 0 {
		// Fatal, không Skip: SKIP ở job integration trông như xanh trong khi
		// không golden nào được replay (vd lỡ xoá cả thư mục golden kèm fixture).
		t.Fatal("không có golden nào kèm fixture — replay không kiểm được gì; chụp bằng " +
			"CHI_MUC=<tiền tố id> NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh")
	}
	// Spec so sánh lấy từ rule routes.yaml khớp request golden, như proxy.
	tbl, err := proxy.LoadRoutes(routesYAML)
	if err != nil {
		t.Fatalf("nạp %s: %v", routesYAML, err)
	}
	ctx := context.Background()

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			rec, err := golden.Load(id)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Request.Special != "" {
				t.Fatalf("golden %q là special %q — không replay được bằng một request", id, rec.Request.Special)
			}

			db := testdb.TaoDatabaseCoSchema(t)
			fixture, err := golden.FixtureSQL(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := testdb.NapSchema(ctx, db.Conn, fixture); err != nil {
				t.Fatalf("nạp fixtures/%s.sql: %v", id, err)
			}
			pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)

			u, err := url.Parse(rec.Request.Path)
			if err != nil {
				t.Fatal(err)
			}
			// IP riêng cho subject rate limit: không đụng bucket của NestJS
			// thật hay test song song; key được xoá khi test xong.
			ip := ipRieng(t, rdb, u.EscapedPath())
			dd := d
			dd.Pool = pool
			h := buildRouter(dd)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.RemoteAddr = ip + ":40000"
				h.ServeHTTP(w, r)
			}))
			defer srv.Close()

			resp, goBody := replayQuaServer(t, srv, rec.Request)

			muon, muonID := rec, id
			if l, co := lechCoChuY[id]; co {
				if rec.Status != l.nestStatus {
					t.Fatalf("golden %q: NestJS trả %d, lechCoChuY (%s) ghi %d — Nest đổi hành vi? xem lại sai khác đã đăng ký",
						id, rec.Status, l.ma, l.nestStatus)
				}
				t.Logf("%s: NestJS %d; Go cố ý trả như golden %q", l.ma, rec.Status, l.giong)
				if muon, err = golden.Load(l.giong); err != nil {
					t.Fatal(err)
				}
				muonID = l.giong
			}
			nestBody, err := golden.BodyNest(muonID)
			if err != nil {
				t.Fatal(err)
			}

			// Golden chỉ áp unordered của rule khớp, KHÔNG áp volatile: dữ
			// liệu fixture đóng băng nên mọi lệch vẫn phải là match (spec
			// §11.5).
			spec := tbl.Match(rec.Request.Method, u.EscapedPath()).Spec.ChiUnordered()
			var out bytes.Buffer
			req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
			proxy.NewDiffer(&out, nil).Compare(proxy.Rule{Match: "golden:" + id, Spec: spec}, req,
				&proxy.Captured{Status: muon.Status, Body: nestBody},
				&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
			var kq proxy.Result
			if err := json.Unmarshal(out.Bytes(), &kq); err != nil {
				t.Fatalf("đọc kết quả differ %q: %v", out.String(), err)
			}
			if kq.Outcome != proxy.OutcomeMatch {
				t.Errorf("differ: outcome=%s diffs=%q\n  Go body = %s", kq.Outcome, kq.Diffs, goBody)
			}
			soSanhHeaderGolden(t, muon, resp.Header)
		})
	}
}
