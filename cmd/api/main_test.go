package main

import (
	"net/http"
	"testing"
	"time"
)

// Timeout của server api (spec SP2 §18 mục 10): ReadHeaderTimeout 10 s chặn
// Slowloris; ReadTimeout 300 s = server.requestTimeout mặc định của Node —
// jsbody đọc thân trong handler nên thiếu nó thì member gzip rỗng liên tiếp,
// FNAME/FCOMMENT không NUL hay client gửi chậm giữ goroutine mãi. WriteTimeout
// và IdleTimeout không đặt; IdleTimeout = 0 nên kết nối keep-alive rảnh cũng
// đóng sau ReadTimeout (hành vi của net/http).
func TestServerAPI_TimeoutNhuNode(t *testing.T) {
	h := http.NotFoundHandler()
	s := serverAPI(":0", h)
	if s.Addr != ":0" || s.Handler == nil {
		t.Fatalf("Addr = %q, Handler = %v", s.Addr, s.Handler)
	}
	if s.ReadHeaderTimeout != 10*time.Second || s.ReadTimeout != 300*time.Second ||
		s.WriteTimeout != 0 || s.IdleTimeout != 0 {
		t.Errorf("timeout = header %v, read %v, write %v, idle %v; muốn 10s, 300s, 0, 0",
			s.ReadHeaderTimeout, s.ReadTimeout, s.WriteTimeout, s.IdleTimeout)
	}
}
