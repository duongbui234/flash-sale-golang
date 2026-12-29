package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Chuyển tiếp WebSocket (SP6 lát 3): máy chủ Socket.IO ở Nest hay Go đều đứng sau proxy này.

const luatWS = "- match: \"GET /socket.io/\"\n  mode: %MODE%\n- match: \"*\"\n  mode: nest\n"

// beWS là backend dội lại mỗi tin kèm tên mình, và ghi request nâng cấp cuối cùng.
type beWS struct {
	srv  *httptest.Server
	req  chan *http.Request
	dong chan struct{} // một giá trị mỗi khi một kết nối đứt
}

func moBeWS(t *testing.T, ten string) *beWS {
	t.Helper()
	b := &beWS{req: make(chan *http.Request, 10), dong: make(chan struct{}, 10)}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.req <- r.Clone(context.WithoutCancel(r.Context()))
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:3000")
		if r.Header.Get("Upgrade") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(ten))
			return
		}
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow(); b.dong <- struct{}{} }()
		_ = ws.Write(context.Background(), websocket.MessageText, []byte(ten+" chào")) // máy chủ nói trước, như engine.io
		for {
			loai, x, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			if string(x) == "đóng" {
				_ = ws.Close(websocket.StatusNoStatusRcvd, "")
				return
			}
			_ = ws.Write(context.Background(), loai, append([]byte(ten+" "), x...))
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

type proxyWS struct {
	t         *testing.T
	bang      *Table
	duong     string
	srv       *httptest.Server
	nest, go_ *beWS
}

func (p *proxyWS) dat(mode string) {
	p.t.Helper()
	if err := os.WriteFile(p.duong, []byte(strings.ReplaceAll(luatWS, "%MODE%", mode)), 0o600); err != nil {
		p.t.Fatal(err)
	}
	if err := p.bang.Reload(p.duong); err != nil {
		p.t.Fatal(err)
	}
}

func moProxyWS(t *testing.T, mode string) *proxyWS {
	t.Helper()
	p := &proxyWS{t: t, bang: &Table{}, duong: filepath.Join(t.TempDir(), "routes.yaml"), nest: moBeWS(t, "nest"), go_: moBeWS(t, "go")}
	p.dat(mode)
	px, err := New(p.bang, p.nest.srv.URL, p.go_.srv.URL, strings.Repeat("x", MinMirrorSecretLen), nil, silentLogger())
	if err != nil {
		t.Fatal(err)
	}
	p.srv = httptest.NewServer(px)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *proxyWS) noi() *websocket.Conn {
	p.t.Helper()
	ws, res, err := websocket.Dial(p.t.Context(), "ws"+strings.TrimPrefix(p.srv.URL, "http")+"/socket.io/?EIO=4&transport=websocket&t=%2F",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer abc"}, "Origin": {"http://localhost:3000"}}})
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { _ = ws.CloseNow() })
	if res.Header.Get("Access-Control-Allow-Origin") == "" {
		p.t.Error("mất header CORS của phản hồi 101")
	}
	return ws
}

func nhanWS(t *testing.T, ws *websocket.Conn, muon string) {
	t.Helper()
	ctx, huy := context.WithTimeout(t.Context(), 3*time.Second)
	defer huy()
	if _, b, err := ws.Read(ctx); err != nil || string(b) != muon {
		t.Fatalf("nhận %q, %v; muốn %q", b, err, muon)
	}
}

func guiWS(t *testing.T, ws *websocket.Conn, s string) {
	t.Helper()
	if err := ws.Write(t.Context(), websocket.MessageText, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

// Cắt và lùi: kết nối mới theo bảng mới, kết nối đang mở ở lại bên cũ và vẫn chạy hai chiều.
func TestProxyWS_CatVaLui(t *testing.T) {
	p := moProxyWS(t, "nest")
	a := p.noi()
	nhanWS(t, a, "nest chào")
	r := <-p.nest.req
	if r.URL.RawQuery != "EIO=4&transport=websocket&t=%2F" || r.Header.Get("Authorization") != "Bearer abc" || r.Header.Get("Origin") != "http://localhost:3000" {
		t.Errorf("request tới Nest: %s %v", r.URL, r.Header)
	}
	p.dat("go")
	b := p.noi()
	nhanWS(t, b, "go chào")
	p.dat("nest")
	c := p.noi()
	nhanWS(t, c, "nest chào")
	for i, x := range []struct {
		ws  *websocket.Conn
		ben string
	}{{a, "nest"}, {b, "go"}, {c, "nest"}} {
		guiWS(t, x.ws, "tin")
		nhanWS(t, x.ws, x.ben+" tin")
		if i == 0 { // client bỏ đi thì backend biết ngay
			_ = x.ws.CloseNow()
			select {
			case <-p.nest.dong:
			case <-time.After(3 * time.Second):
				t.Error("client đứt mà backend không thấy")
			}
		}
	}
	// Máy chủ đóng không mã: client thấy đúng khung đóng đó.
	guiWS(t, b, "đóng")
	if _, _, err := b.Read(t.Context()); websocket.CloseStatus(err) != websocket.StatusNoStatusRcvd {
		t.Errorf("khung đóng: %v", err)
	}
}

// Rule shadow gặp request nâng cấp: đi thẳng Nest, không mirror. Recorder của shadow không
// Hijack được nên trước đây client nhận 502.
func TestProxyWS_Shadow_DiThangNest(t *testing.T) {
	p := moProxyWS(t, "shadow")
	ws := p.noi()
	nhanWS(t, ws, "nest chào")
	guiWS(t, ws, "tin")
	nhanWS(t, ws, "nest tin")
	select {
	case <-p.go_.req:
		t.Error("request nâng cấp bị mirror sang Go")
	case <-time.After(100 * time.Millisecond):
	}
}

// Go tắt thì lỗi ra 502, client tự thử lại; lùi về Nest là nối được ngay.
func TestProxyWS_GoTat_502(t *testing.T) {
	p := moProxyWS(t, "go")
	p.go_.srv.Close()
	_, res, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(p.srv.URL, "http")+"/socket.io/?EIO=4&transport=websocket", nil)
	if err == nil || res == nil || res.StatusCode != http.StatusBadGateway {
		t.Fatalf("res = %v, err = %v; muốn 502", res, err)
	}
	p.dat("nest")
	nhanWS(t, p.noi(), "nest chào")
}

// Polling cũng theo rule này, và phản hồi 400 của backend đi qua nguyên vẹn.
func TestProxyWS_PollingTheoRule(t *testing.T) {
	p := moProxyWS(t, "go")
	res, err := http.Get(p.srv.URL + "/socket.io/?EIO=4&transport=polling")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b := make([]byte, 10)
	n, _ := res.Body.Read(b)
	if res.StatusCode != 400 || string(b[:n]) != "go" || res.Header.Get("Access-Control-Allow-Origin") == "" {
		t.Errorf("%d %q %v", res.StatusCode, b[:n], res.Header)
	}
}
