package middleware

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
)

// R-18: Apply() phải bọc theo đúng quy ước mws[0]=NGOÀI CÙNG — ép bằng code,
// không chỉ bằng comment. Test này không chỉ kiểm tra handler cuối có chạy
// hay không (điều đó đúng dù thứ tự bọc bị đảo ngược) — nó ghi lại THỨ TỰ
// THẬT mỗi middleware chạy pre-code bằng cách mỗi middleware tự thêm tên nó
// vào một slice dùng chung khi request đi qua, rồi so khớp thứ tự quan sát
// được với mws[0], mws[1], ... Nếu Apply() (hay một lần sửa sau này) đảo
// ngược vòng lặp bọc, thứ tự quan sát được sẽ đảo ngược và test này FAIL.
func TestApply_ThuTu_Mws0LaNgoaiCung(t *testing.T) {
	var order []string
	named := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}

	mws := []func(http.Handler) http.Handler{
		named("outer"), named("middle"), named("inner"),
	}
	handler := Apply(mws, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))

	want := []string{"outer", "middle", "inner", "handler"}
	if len(order) != len(want) {
		t.Fatalf("thứ tự quan sát = %v, muốn %v", order, want)
	}
	for i, name := range want {
		if order[i] != name {
			t.Fatalf("thứ tự quan sát = %v, muốn %v (mws[0] phải chạy trước tiên)", order, want)
		}
	}
}

// R-19: main.ts:33 (`app.enableCors(...)`) đăng ký TRƯỚC main.ts:58
// (`app.use(apiHelmet)`); Express chạy middleware theo thứ tự đăng ký nên
// CORS chạy trước helmet, và trên preflight (OPTIONS) gói `cors`
// short-circuit (tự trả lời, không gọi next()) — nghĩa là helmet KHÔNG BAO
// GIỜ chạy cho request OPTIONS thật. Test này ép Base() phải mô phỏng đúng
// hệ quả đó: response OPTIONS đi qua toàn bộ Base() chain phải có đủ 3
// header CORS nhưng KHÔNG được có bất kỳ header bảo mật nào (mọi key khác
// trong golden). Nếu ai đó "dọn dẹp" đổi CORS/SecurityHeaders về lại thứ tự
// cũ, security header sẽ rò rỉ vào response OPTIONS và test này FAIL.
//
// Golden header thật của preflight (đã capture lại từ NestJS ở :8100 —
// không đoán, xem task-8-report.md phần R-19): status 204, đủ
// access-control-allow-origin/-credentials/vary, và xác nhận bằng capture
// thật rằng KHÔNG có content-security-policy, strict-transport-security,
// x-frame-options, referrer-policy, x-content-type-options,
// cross-origin-opener-policy, cross-origin-resource-policy,
// origin-agent-cluster, x-dns-prefetch-control, x-download-options,
// x-permitted-cross-domain-policies, x-xss-protection — tức toàn bộ 12
// header trong test/golden/headers/api-v1.json trừ 3 header CORS.
func TestBase_Preflight_KhongCoSecurityHeaders(t *testing.T) {
	raw, err := os.ReadFile("../../../test/golden/headers/api-v1.json")
	if err != nil {
		t.Fatalf("golden test/golden/headers/api-v1.json phải tồn tại (đã commit) nhưng đọc lỗi: %v", err)
	}
	var golden map[string]string
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("golden hỏng: %v", err)
	}

	corsKeys := map[string]bool{
		"access-control-allow-origin":      true,
		"access-control-allow-credentials": true,
		"vary":                             true,
	}
	var securityKeys []string
	for k := range golden {
		if !corsKeys[k] {
			securityKeys = append(securityKeys, k)
		}
	}
	if len(securityKeys) == 0 {
		t.Fatal("không tách được header bảo mật nào từ golden — golden có đúng cấu trúc không?")
	}

	cfg := &config.Config{FrontendURL: "http://localhost:3000"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := Apply(Base(cfg, logger, lifecycle.NewDrainTracker()), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("preflight phải bị CORS chặn lại từ trước, không được chạm tới handler cuối")
	}))

	req := httptest.NewRequest("OPTIONS", "/api/v1/products", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "GET")
	req.Header.Set("Access-Control-Request-Headers", "content-type")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, muốn %d", rec.Code, http.StatusNoContent)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != cfg.FrontendURL {
		t.Errorf("Access-Control-Allow-Origin = %q, muốn %q", got, cfg.FrontendURL)
	}
	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("Access-Control-Allow-Credentials = %q, muốn %q", got, "true")
	}
	if got := rec.Header().Get("Vary"); got != "Origin, Access-Control-Request-Headers" {
		t.Errorf("Vary = %q, muốn %q", got, "Origin, Access-Control-Request-Headers")
	}

	for _, k := range securityKeys {
		if _, present := rec.Header()[http.CanonicalHeaderKey(k)]; present {
			t.Errorf("header bảo mật %q RÒ RỈ vào response OPTIONS (giá trị %q) — NestJS thật không có header này trên preflight vì helmet không chạy (main.ts:33 CORS đăng ký trước main.ts:58 helmet)",
				k, rec.Header().Get(k))
		}
	}
}
