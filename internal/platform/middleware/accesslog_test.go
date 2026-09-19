package middleware

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// flushHijackRecorder tái sử dụng httptest.ResponseRecorder (đã implement
// http.Flusher qua field Flushed) và thêm Hijack() để đóng vai một
// ResponseWriter thật hỗ trợ cả hai capability.
type flushHijackRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (f *flushHijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	f.hijacked = true
	return nil, nil, nil
}

// R-26: statusRecorder phải trong suốt với http.Flusher/http.Hijacker qua
// Unwrap() — nếu không, AccessLog bọc quanh một handler cần hijack (vd:
// server Engine.IO/Socket.IO viết tay ở sub-project sau) sẽ âm thầm mất khả
// năng đó. Test này KHÔNG chỉ kiểm tra method Unwrap tồn tại — nó thực sự
// gọi http.NewResponseController(w).Flush()/.Hijack() TỪ BÊN TRONG handler
// bị bọc và xác nhận lệnh gọi chạm tới recorder thật bên dưới.
func TestAccessLog_FlushHijackXuyenQuaWrapper(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fw := &flushHijackRecorder{ResponseRecorder: httptest.NewRecorder()}

	var flushErr, hijackErr error
	h := AccessLog(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		flushErr = rc.Flush()
		_, _, hijackErr = rc.Hijack()
		w.WriteHeader(http.StatusOK)
	}))
	h.ServeHTTP(fw, httptest.NewRequest("GET", "/x", nil))

	if flushErr != nil {
		t.Errorf("Flush() qua wrapper lỗi: %v", flushErr)
	}
	if !fw.Flushed {
		t.Error("Flush() không tới được recorder thật — Unwrap() không hoạt động")
	}
	if hijackErr != nil {
		t.Errorf("Hijack() qua wrapper lỗi: %v", hijackErr)
	}
	if !fw.hijacked {
		t.Error("Hijack() không tới được recorder thật — Unwrap() không hoạt động")
	}
}

// Spec SP1 §7.1: access log gắn attr mirror=true|false. Log KHÔNG bị tắt cho
// request mirror, chỉ được gắn nhãn (spec §4.4).
func TestAccessLog_GhiAttrMirror(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx  func(*http.Request) *http.Request
		want string
	}{
		"request thường": {func(r *http.Request) *http.Request { return r }, `"mirror":false`},
		"request mirror": {func(r *http.Request) *http.Request { return r.WithContext(mirror.With(r.Context())) }, `"mirror":true`},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			h := AccessLog(slog.New(slog.NewJSONHandler(&buf, nil)))(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
			h.ServeHTTP(httptest.NewRecorder(), tc.ctx(httptest.NewRequest(http.MethodGet, "/x", nil)))
			if !strings.Contains(buf.String(), tc.want) {
				t.Errorf("access log thiếu %s:\n%s", tc.want, buf.String())
			}
		})
	}
}

// Spec SP1 §11.4 (hoãn từ 1a): handler trả 5xx qua httpx.Fail thì access log
// ghi thêm attr error = nguyên nhân — client chỉ thấy "Internal server error".
// Dưới 500, hoặc 5xx không qua Fail, thì không có attr error.
func TestAccessLog_GhiLoiKhi5xxQuaFail(t *testing.T) {
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		level   string
		coLoi   bool
	}{
		"Fail 500": {func(w http.ResponseWriter, r *http.Request) {
			httpx.Fail(w, r, errors.New(`pg: invalid input syntax for type uuid: "abc"`))
		}, `"level":"ERROR"`, true},
		"Fail 404": {func(w http.ResponseWriter, r *http.Request) {
			httpx.Fail(w, r, fmt.Errorf("x: %w", httpx.ErrNotFound))
		}, `"level":"WARN"`, false},
		"500 không qua Fail": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}, `"level":"ERROR"`, false},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			h := AccessLog(slog.New(slog.NewJSONHandler(&buf, nil)))(tc.handler)
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
			log := buf.String()
			if !strings.Contains(log, tc.level) {
				t.Errorf("access log thiếu %s:\n%s", tc.level, log)
			}
			want := `"error":"pg: invalid input syntax for type uuid: \"abc\""`
			if got := strings.Contains(log, `"error":`); got != tc.coLoi {
				t.Errorf("có attr error = %v, muốn %v:\n%s", got, tc.coLoi, log)
			}
			if tc.coLoi && !strings.Contains(log, want) {
				t.Errorf("access log thiếu %s:\n%s", want, log)
			}
		})
	}
}
