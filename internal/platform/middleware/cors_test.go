package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

// R-17: 3 header CORS PHẢI xuất hiện y hệt bất kể request có Origin hay
// không, và bất kể Origin đó có khớp FRONTEND_URL hay không — đã verify thực
// nghiệm trên NestJS thật (scripts/probe/p8-security-headers-capture.mjs).
// Test này khoá lại hành vi đó: không có test case "no Origin" hay "Origin
// sai" nào được phép cho ra kết quả khác case "Origin khớp".
func TestCORS_HeaderTinhBatKeOrigin(t *testing.T) {
	cfg := &config.Config{FrontendURL: "http://localhost:3000"}
	h := CORS(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := map[string]string{
		"không có Origin":   "",
		"Origin khớp":       "http://localhost:3000",
		"Origin không khớp": "http://evil.example.com",
	}
	for name, origin := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/v1/products", nil)
			if origin != "" {
				req.Header.Set("Origin", origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != cfg.FrontendURL {
				t.Errorf("Access-Control-Allow-Origin = %q, muốn %q (luôn tĩnh, không echo Origin request)", got, cfg.FrontendURL)
			}
			if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
				t.Errorf("Access-Control-Allow-Credentials = %q, muốn %q", got, "true")
			}
			if got := rec.Header().Get("Vary"); got != "Origin" {
				t.Errorf("Vary = %q, muốn %q", got, "Origin")
			}
		})
	}
}

// R-17 — preflight (OPTIONS) chụp thật từ NestJS
// (scripts/probe/p8-security-headers-capture.mjs, xem transcript trong
// task-8-report.md): status 204, Access-Control-Allow-Methods cố định,
// Access-Control-Allow-Headers CHỈ có mặt khi request gửi
// Access-Control-Request-Headers (echo nguyên văn), và Vary có thêm token
// "Access-Control-Request-Headers" so với response thường.
func TestCORS_Preflight_KhopNestJS(t *testing.T) {
	cfg := &config.Config{FrontendURL: "http://localhost:3000"}
	h := CORS(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("preflight phải tự trả lời, không được gọi tới handler phía trong")
	}))

	t.Run("có Access-Control-Request-Headers", func(t *testing.T) {
		req := httptest.NewRequest("OPTIONS", "/api/v1/products", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		req.Header.Set("Access-Control-Request-Method", "GET")
		req.Header.Set("Access-Control-Request-Headers", "content-type,authorization")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("status = %d, muốn %d", rec.Code, http.StatusNoContent)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != cfg.FrontendURL {
			t.Errorf("Access-Control-Allow-Origin = %q, muốn %q", got, cfg.FrontendURL)
		}
		if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
			t.Errorf("Access-Control-Allow-Credentials = %q, muốn %q", got, "true")
		}
		if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET,HEAD,PUT,PATCH,POST,DELETE" {
			t.Errorf("Access-Control-Allow-Methods = %q, muốn %q", got, "GET,HEAD,PUT,PATCH,POST,DELETE")
		}
		if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "content-type,authorization" {
			t.Errorf("Access-Control-Allow-Headers = %q, muốn echo nguyên văn %q", got, "content-type,authorization")
		}
		if got := rec.Header().Get("Vary"); got != "Origin, Access-Control-Request-Headers" {
			t.Errorf("Vary = %q, muốn %q", got, "Origin, Access-Control-Request-Headers")
		}
	})

	t.Run("không gửi Access-Control-Request-Headers", func(t *testing.T) {
		req := httptest.NewRequest("OPTIONS", "/api/v1/products", nil)
		req.Header.Set("Access-Control-Request-Method", "GET")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("status = %d, muốn %d", rec.Code, http.StatusNoContent)
		}
		if _, ok := rec.Header()["Access-Control-Allow-Headers"]; ok {
			t.Errorf("Access-Control-Allow-Headers không được có mặt khi request không gửi Access-Control-Request-Headers; có: %q",
				rec.Header().Get("Access-Control-Allow-Headers"))
		}
		if got := rec.Header().Get("Vary"); got != "Origin, Access-Control-Request-Headers" {
			t.Errorf("Vary = %q, muốn %q (vẫn có mặt kể cả không Origin/ACRH)", got, "Origin, Access-Control-Request-Headers")
		}
	})
}
