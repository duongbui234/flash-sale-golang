package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// Header bảo mật của Go phải khớp helmet của NestJS. Golden chụp từ Nest đang
// chạy (xem scripts/probe/p8-security-headers-capture.mjs) — KHÔNG sửa golden
// cho khớp code, sửa code cho khớp golden.
//
// Golden đã được commit vào repo (test/golden/headers/api-v1.json), nên một
// khi test này chạy, file đó PHẢI tồn tại. Nếu thiếu, đó là một hồi quy thật
// (bị xoá nhầm, hoặc test chạy sai working directory) — không phải trạng thái
// bình thường cần bỏ qua êm ái. Vì vậy dùng t.Fatalf, không phải t.Skipf: một
// golden test lặng lẽ skip là chính xác kiểu "loại trừ không giải thích" có
// thể che giấu một khác biệt header thật.
func TestSecurityHeaders_KhopGoldenNestJS(t *testing.T) {
	raw, err := os.ReadFile("../../../test/golden/headers/api-v1.json")
	if err != nil {
		t.Fatalf("golden test/golden/headers/api-v1.json phải tồn tại (đã commit) nhưng đọc lỗi: %v", err)
	}
	var want map[string]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("golden hỏng: %v", err)
	}
	if len(want) == 0 {
		t.Fatal("golden rỗng — chụp lại bằng scripts/probe/p8-security-headers-capture.mjs")
	}

	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/products", nil))

	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("header %q:\n got %q\nwant %q", k, got, v)
		}
	}
}

func TestCorrelationID_GiuHeaderUpstream(t *testing.T) {
	var seen string
	h := CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = CorrelationIDFrom(r.Context())
	}))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Correlation-Id", "from-gateway")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if seen != "from-gateway" {
		t.Errorf("context = %q, muốn %q", seen, "from-gateway")
	}
	if got := rec.Header().Get("X-Correlation-ID"); got != "from-gateway" {
		t.Errorf("response header = %q, muốn %q", got, "from-gateway")
	}
}

func TestCorrelationID_TuSinhTienToReq(t *testing.T) {
	h := CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))

	got := rec.Header().Get("X-Correlation-ID")
	// NestJS sinh `req-${randomUUID()}` (correlation-id.middleware.ts:11)
	if len(got) != len("req-")+36 || got[:4] != "req-" {
		t.Errorf("id tự sinh = %q, muốn dạng req-<uuid>", got)
	}
}
