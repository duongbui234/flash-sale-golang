package log

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
)

// newTestLogger dựng ĐÚNG chuỗi handler mà New() dựng (correlationHandler bọc
// JSONHandler), chỉ đổi đích ghi để test đọc lại được. Nếu test tự dựng một
// chuỗi khác, nó sẽ kiểm một thứ không ai chạy trong production.
func newTestLogger(buf *bytes.Buffer) *slog.Logger {
	base := slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(correlationHandler{base})
}

func decodeLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	line := strings.TrimSpace(buf.String())
	if line == "" {
		t.Fatal("không có dòng log nào được ghi")
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		t.Fatalf("log không phải JSON hợp lệ: %v; raw=%s", err, line)
	}
	return rec
}

// MaskValue/MaskDeep tồn tại, có test riêng, và KHÔNG có call site nào ngoài
// test của chính chúng — log.New chỉ lắp correlationHandler, nên mọi attribute
// tới thẳng log nguyên văn. Spec §4.1 ghi log/ là "slog handler + PII masking"
// và DoD đánh dấu đã xong. Test này khoá phần "được lắp thật".
func TestHandler_MaskAttributeString(t *testing.T) {
	var buf bytes.Buffer
	newTestLogger(&buf).Info("đăng nhập",
		"password", "SieuBiMat123!",
		"email", "user_000006@flashsale.com",
		"phone", "0912345678",
		"userId", "019ea7e7-5a6d-73e0-9dd1-5766fae854b3",
	)
	rec := decodeLine(t, &buf)

	if got := rec["password"]; got != "********" {
		t.Errorf("password = %v, muốn %q — mật khẩu thô ĐANG đi thẳng vào log", got, "********")
	}
	if got := rec["email"]; got != "us***@flashsale.com" {
		t.Errorf("email = %v, muốn %q", got, "us***@flashsale.com")
	}
	if got := rec["phone"]; got != "09****5678" {
		t.Errorf("phone = %v, muốn %q", got, "09****5678")
	}
	// Không phải PII field ⇒ PHẢI giữ nguyên. Che quá tay cũng là lỗi: log
	// mất giá trị forensic.
	if got := rec["userId"]; got != "019ea7e7-5a6d-73e0-9dd1-5766fae854b3" {
		t.Errorf("userId = %v — field không phải PII không được che", got)
	}
}

// Giá trị có cấu trúc (map lồng, slice) đi qua MaskDeep: một payload request
// log ra nguyên khối là đường rò rỉ PII rộng nhất.
func TestHandler_MaskGiaTriCoCauTruc(t *testing.T) {
	var buf bytes.Buffer
	newTestLogger(&buf).Info("payload", "body", map[string]any{
		"email":    "a.long.local@example.com",
		"password": "hunter2",
		"quantity": 3,
		"items": []any{
			map[string]any{"accessToken": "eyJhbGciOi...", "skuId": "sku-1"},
		},
	})
	rec := decodeLine(t, &buf)

	body, ok := rec["body"].(map[string]any)
	if !ok {
		t.Fatalf("body = %#v, muốn object", rec["body"])
	}
	if body["email"] != "a.***@example.com" {
		t.Errorf("body.email = %v, muốn %q", body["email"], "a.***@example.com")
	}
	if body["password"] != "********" {
		t.Errorf("body.password = %v, muốn %q", body["password"], "********")
	}
	if body["quantity"] != float64(3) {
		t.Errorf("body.quantity = %v, muốn 3 (không phải PII, giữ nguyên)", body["quantity"])
	}
	items, ok := body["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("body.items = %#v, muốn array 1 phần tử", body["items"])
	}
	item := items[0].(map[string]any)
	if item["accessToken"] != "********" {
		t.Errorf("body.items[0].accessToken = %v, muốn %q", item["accessToken"], "********")
	}
	if item["skuId"] != "sku-1" {
		t.Errorf("body.items[0].skuId = %v — không phải PII, giữ nguyên", item["skuId"])
	}
}

// logger.With("password", ...) KHÔNG đi qua Handle — slog đẩy attr đó xuống
// handler bằng WithAttrs. Nếu chỉ che trong Handle, đây là lỗ rò rỉ y hệt,
// chỉ khác đường vào.
func TestHandler_MaskWithAttrs(t *testing.T) {
	var buf bytes.Buffer
	newTestLogger(&buf).With("password", "SieuBiMat123!").Info("có attr dính sẵn")
	if got := decodeLine(t, &buf)["password"]; got != "********" {
		t.Errorf("password (qua With) = %v, muốn %q", got, "********")
	}
}

// slog.Group lồng: che phải đi vào trong nhóm, không dừng ở cấp ngoài.
func TestHandler_MaskTrongGroup(t *testing.T) {
	var buf bytes.Buffer
	newTestLogger(&buf).Info("nested", slog.Group("user",
		slog.String("email", "us@flashsale.com"),
		slog.String("role", "ADMIN"),
	))
	rec := decodeLine(t, &buf)
	user, ok := rec["user"].(map[string]any)
	if !ok {
		t.Fatalf("user = %#v, muốn object", rec["user"])
	}
	if user["email"] != "us***@flashsale.com" {
		t.Errorf("user.email = %v, muốn %q", user["email"], "us***@flashsale.com")
	}
	if user["role"] != "ADMIN" {
		t.Errorf("user.role = %v — không phải PII, giữ nguyên", user["role"])
	}
}

// Che KHÔNG được làm mất correlationId — hai việc này cùng nằm trong một
// handler, sửa cái này rất dễ đánh rơi cái kia.
func TestHandler_VanGanCorrelationId(t *testing.T) {
	// Lấy ctx ĐÚNG cách production lấy: cho một request đi qua chính
	// middleware.CorrelationID — key của nó unexported, và đó là chủ ý.
	var ctx context.Context
	h := middleware.CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx = r.Context()
	}))
	req := httptest.NewRequest("GET", "/api/v1/whatever", nil)
	req.Header.Set("X-Correlation-Id", "req-abc")
	h.ServeHTTP(httptest.NewRecorder(), req)

	var buf bytes.Buffer
	newTestLogger(&buf).InfoContext(ctx, "x", "password", "p")
	rec := decodeLine(t, &buf)
	if rec["correlationId"] != "req-abc" {
		t.Errorf("correlationId = %v, muốn %q", rec["correlationId"], "req-abc")
	}
	if rec["password"] != "********" {
		t.Errorf("password = %v, muốn %q", rec["password"], "********")
	}
}
