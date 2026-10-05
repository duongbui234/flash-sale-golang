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

// tableShadowLau dựng bảng từ yamlBody (rule match khai mode go), rồi đổi rule
// match sang mode shadow NGAY TRONG BỘ NHỚ — đường mà parseRules không bao
// giờ cho đi: rule shadow có method khác GET bị từ chối lúc nạp (spec SP2
// A46). Chỉ để test chốt GET/HEAD của serveShadow, lớp phòng thủ thứ hai khi
// một bảng như vậy lọt vào (lỗi tương lai của parseRules, hay Table dựng tay).
func tableShadowLau(t *testing.T, yamlBody, match string) *Table {
	t.Helper()
	tbl := tableWithMode(t, yamlBody)
	rules := *tbl.rules.Load()
	n := 0
	for i := range rules {
		if rules[i].Match == match {
			if rules[i].Mode != ModeGo {
				t.Fatalf("rule %q phải khai mode go trong yamlBody, đang là %s", match, rules[i].Mode)
			}
			rules[i].Mode = ModeShadow
			n++
		}
	}
	if n != 1 {
		t.Fatalf("yamlBody có %d rule %q, muốn đúng 1", n, match)
	}
	method, path, _ := strings.Cut(match, " ")
	if got := tbl.Match(method, path); got.Match != match || got.Mode != ModeShadow {
		t.Fatalf("Match(%s) sau khi đổi = %+v, muốn rule %q mode shadow", match, got, match)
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
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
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
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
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
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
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
// task: dù bảng có rule "shadow" cho một route POST/PUT/DELETE/PATCH, proxy
// PHẢI từ chối mirror — mirror một mutation nghĩa là chạy nó hai lần: hai
// order, hai lần trừ kho, hai outbox row. parseRules đã từ chối rule như vậy
// lúc nạp (spec SP2 A46, TestParseRules_ShadowChiNhanGET), nên test dựng bảng
// bằng tableShadowLau để thử riêng lớp thứ hai: Go upstream không bao giờ bị
// chạm, dù đợi hẳn nửa giây để loại trừ khả năng mirror chạy nền chậm.
func TestProxy_ModeShadow_KhongMirrorMutation(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream("nest-response").handler())
	defer nest.Close()
	goUp := newRecordingUpstream("go-response")
	goSrv := httptest.NewServer(goUp.handler())
	defer goSrv.Close()

	// Bảng (dù có sai) mang rule "shadow" cho một POST — code phải chặn
	// cứng bất kể bảng nói gì.
	tbl := tableShadowLau(t, `- match: "POST /api/v1/checkout"
  mode: go
- match: "*"
  mode: nest
`, "POST /api/v1/checkout")
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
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
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger()) // diff == nil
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
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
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

// closeSensitiveBody bọc một io.Reader và, giống *http.body THẬT của
// net/http (khác với io.NopCloser), làm Read() lỗi SAU KHI Close() đã được
// gọi. Đây chính là lý do bug gốc (đọc lại r.Body sau khi đã Close() nó)
// không lộ ra khi test qua httptest.NewRequest với body kiểu *bytes.Reader
// — httptest.NewRequest bọc body đó bằng io.NopCloser, mà Close() của
// io.NopCloser là no-op, không hề vô hiệu hoá Read() tiếp theo, nên một
// unit test "ngây thơ" dùng httptest.NewRequest trực tiếp SẼ PASS dù code
// có bug — đúng như đã xảy ra khi review chỉ ra rằng bug chỉ lộ diện qua
// tiến trình HTTP thật (server thật của net/http trả
// http.ErrBodyReadAfterClose sau Close(), không phải no-op).
type closeSensitiveBody struct {
	r      io.Reader
	closed bool
}

func (b *closeSensitiveBody) Read(p []byte) (int, error) {
	if b.closed {
		return 0, http.ErrBodyReadAfterClose
	}
	return b.r.Read(p)
}
func (b *closeSensitiveBody) Close() error {
	b.closed = true
	return nil
}

// TestProxy_ModeShadow_BodyVuotNguong_VanPhucVuNestDayDu tái hiện bug thật
// bị code review bắt được: một GET có body vượt maxMirrorBodyBytes trên
// route shadow từng làm HỎNG LUÔN path client — code cũ đọc "head" rồi
// Close() r.Body, sau đó cố ghép phần còn lại bằng
// io.MultiReader(head, r.Body-đã-đóng); Read trên Body đã Close() luôn lỗi
// (http: invalid Read on closed Body / ErrBodyReadAfterClose), khiến
// ReverseProxy không forward được cho Nest và trả 502 RỖNG thẳng cho
// client — đúng cái path mà cả proxy này tồn tại để không bao giờ được
// hỏng. Dùng closeSensitiveBody (không phải httptest.NewRequest mặc định)
// để test này thực sự bắt được lỗi thay vì pass giả nhờ io.NopCloser.
//
// Bất biến phải giữ: GET với body > ngưỡng trên route shadow vẫn phải tới
// Nest với body ĐẦY ĐỦ, y nguyên byte-for-byte, và client phải nhận đúng
// response THẬT của Nest — không phải 502.
func TestProxy_ModeShadow_BodyVuotNguong_VanPhucVuNestDayDu(t *testing.T) {
	big := bytes.Repeat([]byte("x"), maxMirrorBodyBytes+1024) // vượt ngưỡng ~1KiB

	var nestGotLen int
	var nestGotBody []byte
	var nestReadErr error
	nestDone := make(chan struct{}, 1)
	nest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		nestGotLen = len(b)
		nestGotBody = b
		nestReadErr = err
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("nest-response-that-must-reach-client"))
		nestDone <- struct{}{}
	}))
	defer nest.Close()

	goSrv := httptest.NewServer(newRecordingUpstream("go-response").handler())
	defer goSrv.Close()

	tbl := tableWithMode(t, `- match: "GET /api/v1/upload"
  mode: shadow
- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/upload", nil)
	req.ContentLength = int64(len(big))
	req.Body = &closeSensitiveBody{r: bytes.NewReader(big)}
	p.ServeHTTP(rec, req)

	select {
	case <-nestDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Nest không nhận được request trong 2s")
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("client status = %d (%s), want 200 — client phải nhận response THẬT của Nest, không phải 502",
			rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "nest-response-that-must-reach-client" {
		t.Errorf("client body = %q, want response thật của Nest", got)
	}
	if nestReadErr != nil {
		t.Errorf("Nest đọc body lỗi: %v (body phải tới đủ, không cụt)", nestReadErr)
	}
	if nestGotLen != len(big) {
		t.Errorf("Nest nhận %d byte, want %d (đủ, không bị cắt cụt)", nestGotLen, len(big))
	}
	if !bytes.Equal(nestGotBody, big) {
		t.Errorf("Nest nhận body khác với body client gửi — không byte-for-byte")
	}
}

// erroringBody yields đúng len(data) byte rồi trả lỗi ở lần Read tiếp theo —
// mô phỏng kết nối đứt giữa chừng dù Content-Length đã hứa hẹn đủ hơn.
type erroringBody struct {
	data []byte
	err  error
	pos  int
}

func (b *erroringBody) Read(p []byte) (int, error) {
	if b.pos >= len(b.data) {
		return 0, b.err
	}
	n := copy(p, b.data[b.pos:])
	b.pos += n
	return n, nil
}
func (b *erroringBody) Close() error { return nil }

// TestProxy_ModeShadow_DocBodyLoiGiuaChung: Content-Length hứa hẹn một body
// nằm trong ngưỡng, nhưng đọc thật sự lỗi giữa chừng (kết nối đứt). Không
// còn body đáng tin để mirror LẪN để forward — proxy phải báo lỗi cho
// client thay vì mirror hoặc forward một body bị cụt trong im lặng.
func TestProxy_ModeShadow_DocBodyLoiGiuaChung(t *testing.T) {
	nestHit := false
	nest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nestHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer nest.Close()
	goSrv := httptest.NewServer(newRecordingUpstream("go-response").handler())
	defer goSrv.Close()

	tbl := tableWithMode(t, `- match: "GET /api/v1/flaky"
  mode: shadow
- match: "*"
  mode: nest
`)
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/flaky", nil)
	req.ContentLength = 100 // hứa 100 byte
	req.Body = &erroringBody{data: []byte("only 10 b"), err: io.ErrUnexpectedEOF}

	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)

	if nestHit {
		t.Error("Nest không nên nhận request khi body đọc lỗi giữa chừng — không có body đáng tin để forward")
	}
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}
