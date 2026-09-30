package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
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

type boLocTim struct {
	Category string `json:"category"`
	MinPrice *int   `json:"minPrice"`
	Address  string `json:"address"`
}

// TestHandler_P6_KhopMaskPiiDeep (P6, S43; KS1d Nn §4.1): mỗi dòng của bảng
// "cái gì lọt qua correlationHandler" đi qua chuỗi handler thật. want là JSON
// mà maskPiiDeep của Nest cho ra với cùng giá trị JS (attr cấp ngoài là khoá
// cấp ngoài của info Winston), trừ hai ca Go giữ cách riêng, chỉ khác ở log:
// giá trị không marshal được ra "[không serialize được <kiểu>]" (spec §13.2;
// Nest bỏ key chứa function), và error dưới khoá thường giữ err.Error() như
// trước P6 (Nest ra {}). Ca đỏ trước P6: struct, *struct, map có kiểu, map
// lồng map có kiểu, address là map, số và bool dưới khoá PII, slice và
// Stringer dưới token/password, error và group dưới khoá PII, nil dưới token,
// giá trị không marshal được. Ca xanh từ trước, giữ nguyên: q, query (Nest
// cũng ghi thô) và error dưới khoá thường.
func TestHandler_P6_KhopMaskPiiDeep(t *testing.T) {
	tests := []struct {
		ten  string
		attr slog.Attr
		want string // JSON của giá trị tại khoá attr.Key
	}{
		{"struct có tag json", slog.Any("user", nguoiDung{ID: "u1", Email: "foo@bar.com", Phone: "0912345678"}),
			`{"ID":"u1","email":"fo***@bar.com","phone":"09****5678"}`},
		{"*struct", slog.Any("user", &nguoiDung{ID: "u1", Email: "foo@bar.com", Phone: "0912345678"}),
			`{"ID":"u1","email":"fo***@bar.com","phone":"09****5678"}`},
		{"struct filters có address", slog.Any("filters", boLocTim{Category: "c", Address: "12 Ly Thuong Kiet"}),
			`{"category":"c","minPrice":null,"address":"********"}`},
		{"map[string]string", slog.Any("m", map[string]string{"email": "foo@bar.com", "password": "p@ss"}),
			`{"email":"fo***@bar.com","password":"********"}`},
		{"map[string]any lồng map[string]string", slog.Any("m", map[string]any{"inner": map[string]string{"token": "abc"}}),
			`{"inner":{"token":"********"}}`},
		{"address là map", slog.Any("m", map[string]any{"address": map[string]any{"street": "12 LTK"}}),
			`{"address":"********"}`},
		{"phone là số trong map", slog.Any("m", map[string]any{"phone": 912345678}), `{"phone":"91****5678"}`},
		{"slog.Int phone", slog.Int("phone", 912345678), `"91****5678"`},
		{"slog.Float64 phone", slog.Float64("phone", 912345678.5), `"91****78.5"`},
		{"slog.Uint64 cmnd", slog.Uint64("cmnd", 1234567890123), `"12****0123"`},
		{"slog.Bool secret", slog.Bool("secret", true), `"********"`},
		{"[]string dưới token", slog.Any("token", []string{"abc"}), `"********"`},
		{"[]any dưới token", slog.Any("token", []any{"abc"}), `"********"`},
		{"Stringer dưới password", slog.Any("password", fmt.Stringer(matKhau("hunter2"))), `"********"`},
		{"error dưới password", slog.Any("password", errors.New("hunter2")), `"********"`},
		{"group tên address", slog.Group("address", slog.String("street", "12 LTK")), `"********"`},
		{"nil dưới token", slog.Any("token", nil), `""`},
		{"không marshal được", slog.Any("m", map[string]any{"c": make(chan int)}),
			`{"c":"[không serialize được chan int]"}`},
		{"q giữ thô", slog.String("q", "nguyen van a 0912345678"), `"nguyen van a 0912345678"`},
		{"query giữ thô", slog.String("query", "foo@bar.com"), `"foo@bar.com"`},
		{"error dưới khoá thường", slog.Any("error", errors.New("es: query [foo@bar.com] failed")),
			`"es: query [foo@bar.com] failed"`},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			var buf bytes.Buffer
			newTestLogger(&buf).LogAttrs(context.Background(), slog.LevelInfo, "p6", tc.attr)
			var want any
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatalf("want không phải JSON: %v", err)
			}
			if got := decodeLine(t, &buf)[tc.attr.Key]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s = %#v, muốn %s; dòng log: %s", tc.attr.Key, got, tc.want, buf.String())
			}
		})
	}
}

// TestHandler_P6_QuaWithAttrs: attr gắn bằng logger.With đi đường WithAttrs,
// không qua Handle; số dưới khoá PII và struct cũng phải bị che ở đường đó.
func TestHandler_P6_QuaWithAttrs(t *testing.T) {
	var buf bytes.Buffer
	newTestLogger(&buf).With("phone", 912345678, "user", nguoiDung{Email: "foo@bar.com"}).Info("x")
	rec := decodeLine(t, &buf)
	if rec["phone"] != "91****5678" {
		t.Errorf("phone (qua With) = %#v, muốn %q", rec["phone"], "91****5678")
	}
	if u, _ := rec["user"].(map[string]any); u == nil || u["email"] != "fo***@bar.com" {
		t.Errorf("user (qua With) = %#v, muốn email bị che", rec["user"])
	}
}

// TestHandler_P6_SoGiuNguyenChuSo: JSON round-trip của P6 không làm tròn số
// ngoài khoá PII (int64 vượt 2^53 vẫn in đúng từng chữ số).
func TestHandler_P6_SoGiuNguyenChuSo(t *testing.T) {
	var buf bytes.Buffer
	newTestLogger(&buf).Info("x", slog.Any("m", map[string]int64{"n": 1<<60 + 1}))
	if !strings.Contains(buf.String(), `"m":{"n":1152921504606846977}`) {
		t.Errorf("dòng log: %s; muốn \"m\":{\"n\":1152921504606846977}", buf.String())
	}
}

// Map tự tham chiếu đi qua ĐÚNG chuỗi handler của New() (M-1 review cuối lát
// 1d.1): dòng log vẫn được ghi, là JSON hợp lệ, có "[quá sâu]" và PII vẫn che —
// không tràn stack.
func TestHandler_MapTuThamChieu_KhongTranStack(t *testing.T) {
	var buf bytes.Buffer
	m := map[string]any{"email": "foo@bar.com"}
	m["body"] = m
	newTestLogger(&buf).Info("req", "body", m)
	line := buf.String()
	if !strings.Contains(line, `"[quá sâu]"`) || strings.Contains(line, "foo@bar.com") {
		t.Errorf("log thiếu \"[quá sâu]\" hay lộ email (%d byte)", len(line))
	}
	decodeLine(t, &buf)
}
