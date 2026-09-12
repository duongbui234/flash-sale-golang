package proxy

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func silentLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func tableWithMode(t *testing.T, yamlBody string) *Table {
	t.Helper()
	tbl, err := LoadRoutes(writeTemp(t, yamlBody))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	return tbl
}

// recordingUpstream trả body cố định và đếm số request nó nhận, kèm một
// channel báo "đã xử lý xong" để test không phải sleep-and-hope khi cần
// chờ goroutine mirror chạy nền.
type recordingUpstream struct {
	mu    sync.Mutex
	hits  int
	body  string
	seen  chan *http.Request
	delay time.Duration
}

func newRecordingUpstream(body string) *recordingUpstream {
	return &recordingUpstream{body: body, seen: make(chan *http.Request, 16)}
}

func (u *recordingUpstream) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u.delay > 0 {
			time.Sleep(u.delay)
		}
		b, _ := io.ReadAll(r.Body)
		u.mu.Lock()
		u.hits++
		u.mu.Unlock()
		clone := r.Clone(r.Context())
		clone.Body = io.NopCloser(bytes.NewReader(b))
		select {
		case u.seen <- clone:
		default:
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(u.body))
	}
}

func (u *recordingUpstream) hitCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.hits
}

// TestProxy_ModeNest_ChiGoiNest: request khớp rule nest chỉ chạm NestJS,
// Go hoàn toàn không thấy request.
func TestProxy_ModeNest_ChiGoiNest(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream("nest-response").handler())
	defer nest.Close()
	goUp := newRecordingUpstream("go-response")
	goSrv := httptest.NewServer(goUp.handler())
	defer goSrv.Close()

	tbl := tableWithMode(t, `- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))

	if got := rec.Body.String(); got != "nest-response" {
		t.Errorf("body = %q, want nest-response", got)
	}
	if goUp.hitCount() != 0 {
		t.Errorf("Go upstream bị gọi %d lần, muốn 0 (mode nest không được chạm Go)", goUp.hitCount())
	}
}

// TestProxy_ModeGo_ChiGoiGo: đã cắt hẳn sang Go — Nest không được chạm tới.
func TestProxy_ModeGo_ChiGoiGo(t *testing.T) {
	nestUp := newRecordingUpstream("nest-response")
	nest := httptest.NewServer(nestUp.handler())
	defer nest.Close()
	goSrv := httptest.NewServer(newRecordingUpstream("go-response").handler())
	defer goSrv.Close()

	tbl := tableWithMode(t, `- match: "GET /api/v1/products"
  mode: go
- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))

	if got := rec.Body.String(); got != "go-response" {
		t.Errorf("body = %q, want go-response", got)
	}
	if nestUp.hitCount() != 0 {
		t.Errorf("Nest bị gọi %d lần, muốn 0 (mode go không được chạm Nest)", nestUp.hitCount())
	}
}

// TestProxy_ModeShadow_ClientChiThayNest: đây là bất biến quan trọng nhất
// của shadow mode — response mirror từ Go KHÔNG BAO GIỜ được tới tay
// client, kể cả khi Go trả body khác hẳn Nest.
func TestProxy_ModeShadow_ClientChiThayNest(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream("nest-response").handler())
	defer nest.Close()
	goUp := newRecordingUpstream("go-response-KHAC-HAN")
	goSrv := httptest.NewServer(goUp.handler())
	defer goSrv.Close()

	tbl := tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))

	if got := rec.Body.String(); got != "nest-response" {
		t.Errorf("client thấy body = %q, want nest-response (Go không bao giờ lộ ra client)", got)
	}

	select {
	case <-goUp.seen:
	case <-time.After(2 * time.Second):
		t.Fatal("Go upstream không nhận được mirror trong 2s")
	}
	if goUp.hitCount() != 1 {
		t.Errorf("Go upstream nhận %d request, want 1 (mirror)", goUp.hitCount())
	}
}

// TestProxy_ModeShadow_KhongMirrorMutation là bất biến AN TOÀN CỨNG của cả
// task: dù routes.yaml khai "shadow" cho một route POST/PUT/DELETE/PATCH,
// proxy PHẢI từ chối mirror — mirror một mutation nghĩa là chạy nó hai
// lần: hai order, hai lần trừ kho, hai outbox row. Test này cấu hình shadow
// trên một route POST và xác nhận Go upstream không bao giờ bị chạm, dù
// đợi hẳn nửa giây để loại trừ khả năng mirror chạy nền chậm.
func TestProxy_ModeShadow_KhongMirrorMutation(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream("nest-response").handler())
	defer nest.Close()
	goUp := newRecordingUpstream("go-response")
	goSrv := httptest.NewServer(goUp.handler())
	defer goSrv.Close()

	// routes.yaml (dù có sai) khai "shadow" cho một POST — code phải chặn
	// cứng bất kể cấu hình nói gì.
	tbl := tableWithMode(t, `- match: "POST /api/v1/checkout"
  mode: shadow
- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"orderId":"x"}`)
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/checkout", body))

	if got := rec.Body.String(); got != "nest-response" {
		t.Errorf("body = %q, want nest-response", got)
	}

	time.Sleep(300 * time.Millisecond)
	if goUp.hitCount() != 0 {
		t.Fatalf("Go upstream bị gọi %d lần cho một POST khai shadow — mirror mutation là KHÔNG ĐƯỢC PHÉP", goUp.hitCount())
	}
}

// TestProxy_ModeShadow_NilDiffer_KhongPanic: Differ chưa cài đặt (nil) ở
// task này (Task 21 mới implement) — mirror goroutine không được panic vì
// điều đó.
func TestProxy_ModeShadow_NilDiffer_KhongPanic(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream("nest-response").handler())
	defer nest.Close()
	goUp := newRecordingUpstream("go-response")
	goSrv := httptest.NewServer(goUp.handler())
	defer goSrv.Close()

	tbl := tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, nil, silentLogger()) // diff == nil
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))

	select {
	case <-goUp.seen:
	case <-time.After(2 * time.Second):
		t.Fatal("Go upstream không nhận được mirror trong 2s")
	}
	// Nếu goroutine panic vì diff==nil, test binary sẽ crash — tới được
	// đây tức là không panic. Chờ thêm một nhịp để chắc chắn không có
	// panic xảy ra muộn sau khi response đã ghi.
	time.Sleep(100 * time.Millisecond)
}

// TestProxy_ModeShadow_MethodVaBodyGiuNguyen: request tới Nest và request
// mirror sang Go phải cùng method, path, query và body — proxy không được
// làm méo request so với những gì NestJS (và Go) lẽ ra phải thấy.
func TestProxy_ModeShadow_MethodVaBodyGiuNguyen(t *testing.T) {
	type seen struct{ query, body string }
	nestSeen := make(chan seen, 1)
	goSeen := make(chan seen, 1)
	nest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		nestSeen <- seen{query: r.URL.RawQuery, body: string(b)}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("nest-response"))
	}))
	defer nest.Close()
	goSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		goSeen <- seen{query: r.URL.RawQuery, body: string(b)}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("go-response"))
	}))
	defer goSrv.Close()

	tbl := tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products?page=2&limit=10", strings.NewReader("ping"))
	p.ServeHTTP(rec, req)

	var nestGot, goGot seen
	select {
	case nestGot = <-nestSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("Nest không nhận được request trong 2s")
	}
	select {
	case goGot = <-goSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("Go upstream không nhận được mirror trong 2s")
	}

	if nestGot.query != "page=2&limit=10" {
		t.Errorf("nest query = %q", nestGot.query)
	}
	if goGot.query != "page=2&limit=10" {
		t.Errorf("go query = %q", goGot.query)
	}
	if nestGot.body != "ping" {
		t.Errorf("nest body = %q, want ping", nestGot.body)
	}
	if goGot.body != "ping" {
		t.Errorf("go body = %q, want ping (mirror phải nhận cùng body đã gửi cho nest)", goGot.body)
	}
}
