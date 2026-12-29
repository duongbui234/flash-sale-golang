package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
)

// Chỉ path thô bắt đầu bằng "/socket.io/" mới tới máy chủ socket, như engine.io so req.url.
func TestHandlerAPI_ChiaDuong(t *testing.T) {
	d := testDeps()
	h := handlerAPI(d.Cfg, buildRouter(d), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, tc := range []struct {
		method, path string
		ma           int
	}{
		{"GET", "/socket.io/?EIO=4&transport=websocket", http.StatusTeapot},
		{"POST", "/socket.io/?EIO=4&transport=polling", http.StatusTeapot},
		{"GET", "/socket.io/socket.io.js", http.StatusTeapot},
		{"OPTIONS", "/socket.io/", http.StatusNoContent}, // gói cors của Nest trả preflight trước
		{"GET", "/socket.io", http.StatusNotFound},
		{"GET", "/socket.io%2F", http.StatusNotFound},
		{"GET", "/api/v1/health/live", http.StatusOK},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.ma {
			t.Errorf("%s %s: %d, muốn %d", tc.method, tc.path, w.Code, tc.ma)
		}
	}
}

// Máy chủ thật sau handlerAPI: đúng ba header CORS như Nest và không header nào của router;
// kết nối đang mở không nằm trong bộ đếm drain và không ăn vào rate limit.
func TestHandlerAPI_SocketNgoaiRouter(t *testing.T) {
	d := testDeps()
	rt := dungRealtime(d, nil)
	srv := httptest.NewServer(serverAPI("", handlerAPI(d.Cfg, buildRouter(d), rt)).Handler)
	defer srv.Close()

	res, err := http.Get(srv.URL + "/socket.io/?EIO=4&transport=polling")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	_, _ = b.ReadFrom(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 400 || b.String() != `{"code":0,"message":"Transport unknown"}` {
		t.Errorf("polling: %d %s", res.StatusCode, b.String())
	}
	res.Header.Del("Date")
	res.Header.Del("Content-Length")
	muon := map[string]string{"Access-Control-Allow-Origin": "http://localhost:3000", "Access-Control-Allow-Credentials": "true", "Vary": "Origin", "Content-Type": "application/json"}
	for k, v := range muon {
		if res.Header.Get(k) != v {
			t.Errorf("%s = %q, muốn %q", k, res.Header.Get(k), v)
		}
	}
	if len(res.Header) != len(muon) {
		t.Errorf("header thừa: %v", res.Header)
	}

	ctx, huy := context.WithTimeout(t.Context(), 5*time.Second)
	defer huy()
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/socket.io/?EIO=4&transport=websocket",
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"http://la.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Errorf("header 101: %v", res.Header)
	}
	if _, khung, err := ws.Read(ctx); err != nil || !strings.HasPrefix(string(khung), `0{"sid":"`) {
		t.Errorf("khung mở %q, %v", khung, err)
	}
	if err := d.Drain.AwaitDrain(ctx, middleware.DrainSourceHTTP, 100*time.Millisecond); err != nil {
		t.Errorf("kết nối socket nằm trong bộ đếm drain: %v", err)
	}
	go func() { _, _, _ = ws.Read(ctx) }() // đáp khung đóng
	if err := rt.Tat(ctx); err != nil {
		t.Error(err)
	}
}

// Cắt là đổi một từ trong routes.yaml. Ba cổng đọc file đó phải xanh ở cả hai trạng thái, nếu
// không commit cắt sẽ đỏ đúng lúc cần nhanh.
func TestCatRealtime_BaCongVanXanh(t *testing.T) {
	raw, err := os.ReadFile(routesYAML)
	if err != nil {
		t.Fatal(err)
	}
	const luat = "- match: \"GET /socket.io/\"\n  mode: "
	if n := bytes.Count(raw, []byte(luat)); n != 1 {
		t.Fatalf("routes.yaml có %d rule GET /socket.io/, muốn 1", n)
	}
	cu := routesYAML
	defer func() { routesYAML = cu }()
	for _, mode := range []string{"nest", "go"} {
		moi := bytes.NewBuffer(nil)
		truoc, sau, _ := bytes.Cut(raw, []byte(luat))
		_, sau, _ = bytes.Cut(sau, []byte("\n"))
		moi.Write(truoc)
		moi.WriteString(luat + mode + "\n")
		moi.Write(sau)
		routesYAML = filepath.Join(t.TempDir(), "routes.yaml")
		if err := os.WriteFile(routesYAML, moi.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Run(mode+"/router", TestRouter_WalkThayMoiRuleShadowGo)
		t.Run(mode+"/golden", TestGoldenFixture_MoiRuleShadowGoCoGolden)
		t.Run(mode+"/guard", TestHopDongRouteGuard_KhopNest)
	}
}
