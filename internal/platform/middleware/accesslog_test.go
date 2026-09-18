package middleware

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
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
