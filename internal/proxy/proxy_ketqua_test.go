package proxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
)

// traVe là handler upstream trả status và body cố định.
func traVe(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

// treoToiKhiHuy là upstream Go treo cho tới khi proxy huỷ request (hết
// mirrorTimeout). coThanDo = true: gửi header và một phần thân rồi mới treo.
func treoToiKhiHuy(coThanDo bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if coThanDo {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[`))
			w.(http.Flusher).Flush()
		}
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
}

// catGiuaThan là upstream trả 200 với Content-Length 100 nhưng chỉ gửi
// dauThan rồi đóng kết nối (hijack): bên đọc gặp io.ErrUnexpectedEOF giữa
// thân — "đứt giữa thân".
func catGiuaThan(dauThan string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			panic(err)
		}
		defer conn.Close()
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n" + dauThan)
		_ = buf.Flush()
	})
}

// quaDiffer đẩy một GET /api/v1/products (rule mode shadow) qua proxy có
// JSONDiffer thật, chờ mirror xong bằng Shutdown, rồi trả dòng kết quả duy
// nhất cùng response client nhận. mirrorTimeout rút xuống 200ms để ca timeout
// chạy nhanh.
func quaDiffer(t *testing.T, nestH http.Handler, goURL string) (Result, *httptest.ResponseRecorder) {
	t.Helper()
	nest := httptest.NewServer(nestH)
	t.Cleanup(nest.Close)
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`), nest.URL, goURL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.mirrorTimeout = 200 * time.Millisecond

	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.Shutdown(ctx)

	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	return kq[0], rec
}

// goServer dựng upstream Go từ handler, trả URL.
func goServer(t *testing.T, h http.Handler) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

// urlChet: upstream "chết" (từ chối kết nối).
//
// Cổng 9 (discard) CỐ ĐỊNH, không phải "listen 127.0.0.1:0 rồi Close": cổng
// vừa đóng nằm trong dải cổng tạm, OS cấp lại được cho server giả của một
// package test chạy song song ⇒ nối nhầm (I-1 review cuối 1d.1). Cổng 9 nằm
// ngoài dải cổng tạm (Linux mặc định 32768–60999) nên không bao giờ được cấp
// như vậy; không tiến trình nào nghe cổng 9 trên máy dev lẫn runner CI —
// TestDiaChiESChet_TuChoiNgay (cmd/api, chạy cả ở -short) đỏ ngay nếu có.
const urlChet = "http://127.0.0.1:9"

// TestProxy_KetQua_TungDongBangOutcome (spec §6.1, §6.2): đi trọn đường
// proxy → hai upstream → JSONDiffer, mỗi dòng của bảng phân loại một ca.
// go_error gồm bốn nguồn: Go chết (từ chối kết nối), Go không trả header
// trong mirrorTimeout, Go trả header rồi treo giữa thân, và Go đứt kết nối
// giữa thân (spec §11.5). Nest trả 429 thì proxy không mirror nên goStatus
// là 0 (S42); Go trả 429 vẫn là skip_429 như luật 2 của §6.2. Ở mọi ca client
// vẫn nhận nguyên response của Nest, và dòng kết quả mang rule mẫu cùng
// correlation id proxy sinh.
func TestProxy_KetQua_TungDongBangOutcome(t *testing.T) {
	goChetURL := urlChet

	tests := []struct {
		ten      string
		nest     http.Handler
		goURL    func(t *testing.T) string
		want     string
		goStatus int
	}{
		{"go_error Go chết", traVe(200, `{"a":1}`),
			func(*testing.T) string { return goChetURL }, OutcomeGoError, 0},
		{"go_error Go không trả header", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, treoToiKhiHuy(false)) }, OutcomeGoError, 0},
		{"go_error Go treo giữa thân", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, treoToiKhiHuy(true)) }, OutcomeGoError, 0},
		{"go_error Go đứt giữa thân", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, catGiuaThan(`{"data":[`)) }, OutcomeGoError, 0},
		{"skip_429 Nest (không mirror, S42)", traVe(429, `{"msg":"chậm lại"}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeSkip429, 0},
		{"skip_429 Go", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, traVe(429, `{}`)) }, OutcomeSkip429, 429},
		{"skip_304 Nest", traVe(304, ``),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeSkip304, 200},
		{"match", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeMatch, 200},
		{"diff", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":2}`)) }, OutcomeDiff, 200},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			r, rec := quaDiffer(t, tc.nest, tc.goURL(t))
			if r.Outcome != tc.want {
				t.Errorf("outcome %q, muốn %q (diffs %q)", r.Outcome, tc.want, r.Diffs)
			}
			if r.GoStatus != tc.goStatus {
				t.Errorf("goStatus %d, muốn %d", r.GoStatus, tc.goStatus)
			}
			if tc.want == OutcomeGoError && len(r.Diffs) == 0 {
				t.Error("go_error phải mang thông điệp lỗi trong diffs")
			}
			if r.Rule != "GET /api/v1/products" || r.Method != "GET" || r.URI != "/api/v1/products" {
				t.Errorf("rule/method/uri = %q %q %q", r.Rule, r.Method, r.URI)
			}
			if !reqUUID.MatchString(r.CorrelationID) {
				t.Errorf("correlationId = %q, muốn dạng req-<uuid> do proxy sinh", r.CorrelationID)
			}
			if r.NestStatus != rec.Code {
				t.Errorf("nestStatus %d khác status client nhận %d", r.NestStatus, rec.Code)
			}
			if strings.Contains(rec.Body.String(), `"a":2`) {
				t.Errorf("client nhận thân của Go: %s", rec.Body.String())
			}
		})
	}
}

// TestProxy_MirrorLoi_CapturedErr: Differ nhận Captured.Err khác nil (và
// không có status/thân giả) khi ErrorHandler của reverse proxy phía Go chạy.
func TestProxy_MirrorLoi_CapturedErr(t *testing.T) {
	nest := httptest.NewServer(traVe(200, `{"a":1}`))
	t.Cleanup(nest.Close)
	goChetURL := urlChet

	d := newFakeDiffer()
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
`), nest.URL, goChetURL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))

	c := d.cho(t)
	if c.goResp.Err == nil {
		t.Fatal("goResp.Err = nil, muốn lỗi kết nối")
	}
	if c.goResp.Status != 0 || c.goResp.Body != nil {
		t.Errorf("goResp có status %d, thân %q; muốn rỗng khi Err khác nil", c.goResp.Status, c.goResp.Body)
	}
	if c.nest.Err != nil || c.nest.Status != 200 {
		t.Errorf("nest = %+v, muốn 200 không lỗi", c.nest)
	}
}

// TestProxy_NestLoi_KhongMirror_GhiSkipNestError (spec §6.2): khi leg Nest
// lỗi (ErrorHandler của reverse proxy phía Nest chạy) thì KHÔNG có response
// Nest để so — không được mirror, và không được đổ cho Go bằng một dòng
// "diff" (nest=502, go=200). Differ ghi đúng một dòng skip_nest_error, Go
// không nhận request nào, client vẫn nhận 502 của ErrorHandler như trước.
//   - Nest chết: từ chối kết nối.
//   - Client huỷ giữa chừng: ctx của client hết hạn khi Nest chưa trả header.
func TestProxy_NestLoi_KhongMirror_GhiSkipNestError(t *testing.T) {
	nestChetURL := urlChet

	tests := []struct {
		ten    string
		nest   func(t *testing.T) string
		ctxReq func() (context.Context, context.CancelFunc)
	}{
		{"Nest chết", func(*testing.T) string { return nestChetURL },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }},
		{"client huỷ giữa chừng", func(t *testing.T) string { return goServer(t, treoToiKhiHuy(false)) },
			func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 50*time.Millisecond)
			}},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			goUp := newRecordingUpstream(`{"a":1}`)
			var buf bytes.Buffer
			p, err := New(tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
`), tc.nest(t), goServer(t, goUp.handler()), testMirrorSecret, newTestDiffer(&buf, nil), silentLogger())
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			ctx, cancel := tc.ctxReq()
			defer cancel()
			rec := httptest.NewRecorder()
			p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil).WithContext(ctx))
			sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer scancel()
			p.Shutdown(sctx)

			if rec.Code != http.StatusBadGateway {
				t.Errorf("client nhận %d, muốn 502 của ErrorHandler như trước", rec.Code)
			}
			if n := goUp.hitCount(); n != 0 {
				t.Errorf("Go nhận %d request, muốn 0 — lỗi phía Nest thì không mirror", n)
			}
			kq := docKetQua(t, &buf)
			if len(kq) != 1 {
				t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
			}
			r := kq[0]
			if r.Outcome != OutcomeSkipNestError {
				t.Errorf("outcome %q, muốn %q (diffs %q)", r.Outcome, OutcomeSkipNestError, r.Diffs)
			}
			if r.NestStatus != http.StatusBadGateway || r.GoStatus != 0 {
				t.Errorf("nestStatus=%d goStatus=%d, muốn 502 và 0", r.NestStatus, r.GoStatus)
			}
			if len(r.Diffs) != 1 || !strings.HasPrefix(r.Diffs[0], "nest: ") {
				t.Errorf("diffs = %q, muốn một thông điệp lỗi dạng nest: …", r.Diffs)
			}
			if r.Rule != "GET /api/v1/products" || !reqUUID.MatchString(r.CorrelationID) {
				t.Errorf("rule=%q correlationId=%q", r.Rule, r.CorrelationID)
			}
		})
	}
}

// TestProxy_Nest429_KhongMirror (S42, spec §13.2): Nest trả 429 (RateLimit
// hay TokenBucket của Nest từ chối) thì proxy KHÔNG gửi bản mirror. Bản mirror
// bỏ qua RateLimit và TokenBucket (S3), nên Go sẽ chạy đủ handler — ES, FTS,
// breaker — cho một request mà Nest đã từ chối. Go nhận 0 request; differ ghi
// đúng một dòng skip_429 với goStatus 0 và diffs []; client nhận nguyên 429 của
// Nest (status, header, thân). HEAD đi rule của GET (P5) nên cũng vậy. Status
// khác của Nest (404, 500) vẫn mirror như cũ: chỉ 429 bị bỏ.
func TestProxy_Nest429_KhongMirror(t *testing.T) {
	than := httpxtest.Loi(429, "Rate limit exceeded for 'suggest'. Retry after 1s.")
	tests := []struct {
		ten        string
		method     string
		nestStatus int
		mirror     bool
	}{
		{"GET 429", http.MethodGet, http.StatusTooManyRequests, false},
		{"HEAD 429", http.MethodHead, http.StatusTooManyRequests, false},
		{"GET 404 vẫn mirror", http.MethodGet, http.StatusNotFound, true},
		{"GET 500 vẫn mirror", http.MethodGet, http.StatusInternalServerError, true},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			nest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-RateLimit-Limit", "300")
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(tc.nestStatus)
				_, _ = w.Write([]byte(than))
			}))
			t.Cleanup(nest.Close)
			goUp := newRecordingUpstream(`{"a":1}`)
			var buf bytes.Buffer
			p, err := New(tableWithMode(t, `- match: "GET /api/v1/search/suggest"
  mode: shadow
`), nest.URL, goServer(t, goUp.handler()), testMirrorSecret, newTestDiffer(&buf, nil), silentLogger())
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			req := httptest.NewRequest(tc.method, "/api/v1/search/suggest?q=ao", nil)
			req.Header.Set(correlationHeader, "req-429")
			rec := httptest.NewRecorder()
			p.ServeHTTP(rec, req)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			p.Shutdown(ctx)

			muonGo := 0
			if tc.mirror {
				muonGo = 1
			}
			if n := goUp.hitCount(); n != muonGo {
				t.Errorf("Go nhận %d request, muốn %d", n, muonGo)
			}
			if rec.Code != tc.nestStatus || rec.Header().Get("Retry-After") != "1" || rec.Header().Get("X-RateLimit-Limit") != "300" {
				t.Errorf("client nhận %d, Retry-After %q, X-RateLimit-Limit %q; muốn nguyên response của Nest",
					rec.Code, rec.Header().Get("Retry-After"), rec.Header().Get("X-RateLimit-Limit"))
			}
			if tc.method == http.MethodGet && rec.Body.String() != than {
				t.Errorf("client nhận thân %q, muốn thân của Nest", rec.Body.String())
			}
			if !tc.mirror {
				want := fmt.Sprintf(`{"ts":"2026-09-20T03:04:05.123Z","rule":"GET /api/v1/search/suggest","method":%q,`+
					`"uri":"/api/v1/search/suggest?q=ao","correlationId":"req-429","nestStatus":429,"goStatus":0,`+
					`"outcome":"skip_429","diffs":[]}`+"\n", tc.method)
				if buf.String() != want {
					t.Errorf("dòng kết quả:\n nhận %s muốn %s", buf.String(), want)
				}
				return
			}
			kq := docKetQua(t, &buf)
			if len(kq) != 1 || kq[0].NestStatus != tc.nestStatus || kq[0].GoStatus != http.StatusOK {
				t.Errorf("kết quả %+v, muốn đúng 1 dòng nestStatus %d, goStatus 200", kq, tc.nestStatus)
			}
		})
	}
}

// TestProxy_GoDutGiuaThan_LoiDocThan (spec §11.5): Go gửi header rồi đứt
// kết nối giữa thân. ReverseProxy không gọi ErrorHandler cho lỗi chép thân,
// và ctx của mirror không có http.ServerContextKey nên nó cũng không panic —
// Transport của mirror phải tự ghi lỗi đọc thân, để cặp ra go_error kèm lỗi
// thay vì "diff" (JSON hỏng) đổ cho Go.
func TestProxy_GoDutGiuaThan_LoiDocThan(t *testing.T) {
	r, rec := quaDiffer(t, traVe(200, `{"a":1}`), goServer(t, catGiuaThan(`{"data":[`)))
	if r.Outcome != OutcomeGoError || len(r.Diffs) != 1 || !strings.HasPrefix(r.Diffs[0], "go: đọc thân response của Go: ") {
		t.Errorf("outcome=%q diffs=%q, muốn go_error với diffs [\"go: đọc thân response của Go: …\"]", r.Outcome, r.Diffs)
	}
	if rec.Code != 200 || rec.Body.String() != `{"a":1}` {
		t.Errorf("client nhận %d %q, muốn nguyên response Nest", rec.Code, rec.Body.String())
	}
}

// TestProxy_NestDutGiuaThan_SkipNestErrorVaCatClient (spec §11.5): ở mode
// shadow, leg Nest chạy trong ctx của server nên Nest đứt giữa thân làm
// ReverseProxy panic(http.ErrAbortHandler). Proxy phải: ghi đúng một dòng
// skip_nest_error ("nest đứt giữa thân"), KHÔNG mirror, rồi panic lại để
// client bị cắt kết nối y như ở mode nest — không nhận một 200 trọn vẹn.
// Proxy chạy sau httptest.NewServer để có ctx server thật.
func TestProxy_NestDutGiuaThan_SkipNestErrorVaCatClient(t *testing.T) {
	nest := httptest.NewServer(catGiuaThan(`{"data":[`))
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream(`{"a":1}`)
	var buf bytes.Buffer
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
`), nest.URL, goServer(t, goUp.handler()), testMirrorSecret, newTestDiffer(&buf, nil), silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	front := httptest.NewServer(p)

	resp, err := front.Client().Get(front.URL + "/api/v1/products")
	if err == nil {
		_, err = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	if err == nil {
		t.Error("client đọc trọn response, muốn bị cắt kết nối như mode nest")
	}
	// Close chờ handler của proxy chạy xong: dòng kết quả được ghi trong
	// goroutine của server, trước khi nó panic lại.
	front.Close()
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer scancel()
	p.Shutdown(sctx)

	if n := goUp.hitCount(); n != 0 {
		t.Errorf("Go nhận %d request, muốn 0 — Nest đứt thì không mirror", n)
	}
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	if r := kq[0]; r.Outcome != OutcomeSkipNestError || r.GoStatus != 0 ||
		len(r.Diffs) != 1 || r.Diffs[0] != "nest: nest đứt giữa thân" {
		t.Errorf("outcome=%q goStatus=%d diffs=%q, muốn skip_nest_error, 0, [\"nest: nest đứt giữa thân\"]",
			r.Outcome, r.GoStatus, r.Diffs)
	}
}

// panicTransport là Transport panic với giá trị cho trước.
type panicTransport struct{ v any }

func (p panicTransport) RoundTrip(*http.Request) (*http.Response, error) { panic(p.v) }

// TestProxy_NestPanicKhac_PanicLaiNguyen: recover ở leg Nest chỉ xử lý
// http.ErrAbortHandler. Panic khác đi tiếp nguyên giá trị, differ không nhận
// gì (net/http của server sẽ log và cắt kết nối như trước).
func TestProxy_NestPanicKhac_PanicLaiNguyen(t *testing.T) {
	p, d, _ := shadowProxy(t, `- match: "GET /api/v1/products"
  mode: shadow
`)
	p.nest.Transport = panicTransport{v: "boom"}

	func() {
		defer func() {
			if rec := recover(); rec != "boom" {
				t.Errorf("recover() = %v, muốn panic nguyên giá trị \"boom\"", rec)
			}
		}()
		p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))
	}()
	select {
	case c := <-d.calls:
		t.Errorf("differ nhận %+v, muốn không có lời gọi nào", c)
	default:
	}
}
