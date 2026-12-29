package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestProxy_KhopRuleTrenEscapedPath (P7): ServeHTTP tra bảng bằng
// r.URL.EscapedPath(), không phải r.URL.Path đã decode. tre%65 và
// categories%2Ftree decode ra đúng "tree", nhưng Express và chi (sau
// RoutePath) đều so trên path thô nên không coi chúng là route tree: chúng
// phải về Nest, không đi Go.
func TestProxy_KhopRuleTrenEscapedPath(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream("nest-response").handler())
	t.Cleanup(nest.Close)
	goSrv := httptest.NewServer(newRecordingUpstream("go-response").handler())
	t.Cleanup(goSrv.Close)
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`), nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	tests := []struct{ path, want string }{
		{"/api/v1/categories/tree", "go-response"},
		{"/api/v1/categories/tree/", "go-response"},
		{"/api/v1/categories/tre%65", "nest-response"},
		{"/api/v1/categories%2Ftree", "nest-response"},
		{"/api/v1/categories/tree//", "nest-response"},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if got := rec.Body.String(); got != tc.want {
			t.Errorf("GET %s: client nhận %q, muốn %q", tc.path, got, tc.want)
		}
	}
}

// TestProxy_UpstreamNhanEscapedPath (spec §11.3; KS1b nền Go §1.3, §4): khoá
// TIỀN ĐỀ của quyết định "key rate limit giữ EscapedPath()". ReverseProxy ghi
// request-line xuống upstream bằng URL.RequestURI() = EscapedPath() + "?" +
// RawQuery, nên Nest đứng sau proxy thấy req.path ở dạng escape, trùng với
// cái Go dùng làm key. Đúng ở cả ba reverse proxy (nest, go, mirror). Go đổi
// cách ghi request-line thì test này đỏ, và quyết định trên phải xét lại.
func TestProxy_UpstreamNhanEscapedPath(t *testing.T) {
	tests := []struct{ vao, muon string }{
		{"/api/v1/shops/{a}?q=1", "/api/v1/shops/%7Ba%7D?q=1"},
		{"/api/v1/shops/a|b", "/api/v1/shops/a%7Cb"},
		{"/api/v1/shops/é", "/api/v1/shops/%C3%A9"},
		{"/api/v1/shops/a#b?c", "/api/v1/shops/a%23b?c"},
		{"/api/v1/shops/%7e", "/api/v1/shops/%7e"},
		{"/api/v1/shops/a;b?x=1;y=2", "/api/v1/shops/a;b?x=1;y=2"},
	}
	for _, mode := range cacMode {
		for _, tc := range tests {
			t.Run(string(mode)+" "+tc.vao, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, tc.vao, nil)
				tuTinh := req.URL.EscapedPath()
				if req.URL.RawQuery != "" {
					tuTinh += "?" + req.URL.RawQuery
				}
				if tuTinh != tc.muon {
					t.Fatalf("EscapedPath()+?RawQuery của request vào = %q, bảng ghi %q", tuTinh, tc.muon)
				}
				for _, u := range quaProxyRule(t, "GET /api/v1/shops/{id}", mode, req) {
					if u.req.RequestURI != tc.muon {
						t.Errorf("%s nhận request-line %q, muốn %q", u.ten, u.req.RequestURI, tc.muon)
					}
				}
			})
		}
	}
}

// TestProxy_WildcardGo_NestChet (SP6 §7.5): "*" ở go và Nest đã tắt (cổng chết)
// thì mọi request vẫn được Go trả lời, không request nào ra 502 vì còn gửi sang
// Nest.
func TestProxy_WildcardGo_NestChet(t *testing.T) {
	goSrv := httptest.NewServer(newRecordingUpstream("go-response").handler())
	t.Cleanup(goSrv.Close)
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: go
`), "http://127.0.0.1:9", goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/categories/tree"}, {"GET", "/api/v1/categories/TREE"}, {"GET", "/api/v1/categories/tree//"},
		{"GET", "/"}, {"GET", "//"}, {"GET", "/api//v1/x"}, {"GET", "/api/docs"}, {"OPTIONS", "/api/v1/cart"},
		{"OPTIONS", "*"}, {"POST", "/api/v1/nope"}, {"PROPFIND", "/zzz"},
	} {
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "go-response" {
			t.Errorf("%s %s: %d %q, muốn 200 từ Go", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}
