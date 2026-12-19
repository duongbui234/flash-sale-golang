// internal/platform/httpx/envelope_test.go
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestWriteOK_HopDongEnvelope(t *testing.T) {
	w := httptest.NewRecorder()
	WriteOK(w, map[string]any{"id": "x"}, "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, muốn 200", w.Code)
	}
	// Key là `msg`, KHÔNG phải `message`. Msg rỗng → mặc định của NestJS.
	want := `{"success":true,"data":{"id":"x"},"msg":"Thao tác thành công"}`
	if got := w.Body.String(); got != want {
		t.Errorf("body:\n got %s\nwant %s", got, want)
	}
}

func TestWriteErr_DataLuonNull(t *testing.T) {
	w := httptest.NewRecorder()
	WriteErr(w, nil, http.StatusConflict, "Hết hàng")
	want := thanLoiMong(409, "CONFLICT", "Hết hàng")
	if got := w.Body.String(); got != want {
		t.Errorf("body:\n got %s\nwant %s", got, want)
	}
}

// NotFoundException của Nest cho route không khớp: "Cannot <METHOD>
// <originalUrl>", originalUrl gồm cả query và KHÔNG decode (golden
// route-404-unmatched, route-404-wrong-method; probe KS1b
// "/api/v1/categories//breadcrumb"). So msg sau khi parse JSON: writeJSON
// (encoding/json) escape "&" thành chuỗi thoát unicode, khác byte nhưng cùng
// giá trị JSON với Nest.
func TestWriteRouteNotFound_CannotMethodOriginalUrl(t *testing.T) {
	for _, tc := range []struct{ method, target, msg string }{
		{http.MethodGet, "/api/v1/nope", "Cannot GET /api/v1/nope"},
		{http.MethodPost, "/api/v1/health/live", "Cannot POST /api/v1/health/live"},
		{http.MethodGet, "/api/v1/nope?x=1&y=2", "Cannot GET /api/v1/nope?x=1&y=2"},
		{http.MethodGet, "/api/v1/nope/%3Cscript%3E", "Cannot GET /api/v1/nope/%3Cscript%3E"},
		{http.MethodGet, "/api/v1/categories//breadcrumb", "Cannot GET /api/v1/categories//breadcrumb"},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			w := httptest.NewRecorder()
			WriteRouteNotFound(w, httptest.NewRequest(tc.method, tc.target, nil))
			var env envelope
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
				t.Fatalf("body không phải JSON: %v; %s", err, w.Body.String())
			}
			if w.Code != http.StatusNotFound || env.Success || env.Data != nil || env.Msg != tc.msg {
				t.Errorf("= %d %s\nmuốn 404 msg %q", w.Code, w.Body.String(), tc.msg)
			}
		})
	}
}

// R-10 (final review) ĐỔI KỲ VỌNG của test này, không phải sửa cho khớp code.
//
// Bốn dòng đầu trước đây kỳ vọng pgx.ErrNoRows → 404 và SQLSTATE
// 23505/23503/23514 → 409/409/400, theo bảng ở spec §5.1. Tiền đề của spec
// sai: NestJS KHÔNG có ánh xạ Prisma toàn cục nào (HttpExceptionFilter
// @Catch() rỗng, app.module.ts:129); mã lỗi được bắt từng service một và
// thứ không ai bắt thì thành 500. Nên ánh xạ tự động ấy phát ra status VÀ
// chuỗi mà frontend chưa bao giờ nhận. Xem doc comment của classify().
//
// Ba sentinel giữ nguyên — chúng vốn đã là opt-in tường minh.
func TestStatusFor(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		// Lỗi DB THÔ, chưa service nào diễn giải ⇒ 500, y như NestJS.
		{"ErrNoRows (thô) → 500", pgx.ErrNoRows, http.StatusInternalServerError, "Internal server error"},
		{"23505 unique (thô) → 500", &pgconn.PgError{Code: "23505"}, http.StatusInternalServerError, "Internal server error"},
		{"23503 fk (thô) → 500", &pgconn.PgError{Code: "23503"}, http.StatusInternalServerError, "Internal server error"},
		{"23514 check (thô) → 500", &pgconn.PgError{Code: "23514"}, http.StatusInternalServerError, "Internal server error"},
		// Opt-in tường minh của service ⇒ giữ nguyên hành vi cũ.
		{"sentinel NotFound → 404", ErrNotFound, http.StatusNotFound, "Không tìm thấy tài nguyên"},
		{"sentinel Conflict → 409", ErrConflict, http.StatusConflict, "Xung đột dữ liệu"},
		{"sentinel BadRequest → 400", ErrBadRequest, http.StatusBadRequest, "Yêu cầu không hợp lệ"},
		// UnauthorizedException() của Nest không tham số: message "Unauthorized".
		{"sentinel Unauthorized → 401", ErrUnauthorized, http.StatusUnauthorized, "Unauthorized"},
		{"lỗi lạ → 500", errors.New("bùm"), http.StatusInternalServerError, "Internal server error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, msg := StatusFor(tc.err)
			if got != tc.wantStatus {
				t.Errorf("status = %d, muốn %d", got, tc.wantStatus)
			}
			// So NGUYÊN VĂN msg, không chỉ "khác rỗng": bản trước chỉ kiểm
			// msg != "" nên 4 chuỗi tự chế ("Dữ liệu đã tồn tại", "Tham chiếu
			// không hợp lệ"...) trôi qua mà không ai nhìn. Đúng cái test đó lẽ
			// ra phải là nơi chặn chúng lại.
			if msg != tc.wantMsg {
				t.Errorf("msg = %q, muốn %q", msg, tc.wantMsg)
			}
		})
	}
}

// Một lỗi DB thô đi qua wrap vẫn phải ra 500 — errors.As/Is xuyên qua wrap,
// nên nếu ánh xạ SQLSTATE bị thêm lại "cho đủ" thì test này cũng đỏ.
func TestStatusFor_LoiDBThoQuaWrapVanLa500(t *testing.T) {
	err := fmt.Errorf("lấy sku: %w", &pgconn.PgError{Code: "23505"})
	status, msg := StatusFor(err)
	if status != http.StatusInternalServerError || msg != "Internal server error" {
		t.Errorf("status=%d msg=%q, muốn 500 / %q — SQLSTATE KHÔNG được tự ánh xạ "+
			"sang 4xx kèm chuỗi tự chế; service phải opt-in bằng sentinel",
			status, msg, "Internal server error")
	}
}

// Service opt-in + kèm nguyên văn message NestJS: status từ sentinel, msg từ
// UserMessage(). Đây là đường đi ĐÚNG mà doc comment của classify mô tả.
func TestStatusFor_OptInKemMessageThat(t *testing.T) {
	err := &localValidationErr{msg: "Sản phẩm không tồn tại"}
	// localValidationErr.Is chỉ khớp ErrBadRequest; dựng một lỗi 404 opt-in
	// bằng wrap sentinel để kiểm đúng đường service sẽ dùng.
	notFound := fmt.Errorf("sku abc: %w", ErrNotFound)
	if status, msg := StatusFor(notFound); status != http.StatusNotFound || msg != "Không tìm thấy tài nguyên" {
		t.Errorf("wrap ErrNotFound: status=%d msg=%q, muốn 404 + msg chung chung", status, msg)
	}
	if status, msg := StatusFor(err); status != http.StatusBadRequest || msg != "Sản phẩm không tồn tại" {
		t.Errorf("UserMessager: status=%d msg=%q, muốn 400 + nguyên văn message", status, msg)
	}
}

// 500 tuyệt đối không được lộ chi tiết lỗi ra ngoài — NestJS trả đúng chuỗi này.
func TestStatusFor_500KhongLoChiTiet(t *testing.T) {
	_, msg := StatusFor(errors.New("connection refused to 10.0.0.5:5432"))
	if msg != "Internal server error" {
		t.Errorf("msg = %q, muốn %q", msg, "Internal server error")
	}
}

// localValidationErr mô phỏng cách Task 7's validationErr sẽ hoạt động: nó
// vừa là ErrBadRequest (qua Is), vừa mang thông báo cụ thể riêng của nó qua
// UserMessage(). StatusFor phải trả status 400 (từ classify) NHƯNG msg phải
// là thông báo riêng, không phải chuỗi chung chung "Yêu cầu không hợp lệ".
type localValidationErr struct{ msg string }

func (e *localValidationErr) Error() string        { return e.msg }
func (e *localValidationErr) UserMessage() string  { return e.msg }
func (e *localValidationErr) Is(target error) bool { return target == ErrBadRequest }

func TestStatusFor_UserMessagerGhiDeThongBaoChung(t *testing.T) {
	err := &localValidationErr{msg: "property hacker should not exist"}
	status, msg := StatusFor(err)
	if status != http.StatusBadRequest {
		t.Errorf("status = %d, muốn %d", status, http.StatusBadRequest)
	}
	if msg != "property hacker should not exist" {
		t.Errorf("msg = %q, muốn thông báo riêng của lỗi, không phải chuỗi chung chung", msg)
	}
}

// loiNguoiDungThu: lỗi dịch vụ bọc một sentinel và mang chuỗi đã chụp
// (UserMessager) — cách module auth dùng ErrUnauthorized (spec SP2 §11.3).
type loiNguoiDungThu struct {
	sentinel error
	msg      string
}

func (e loiNguoiDungThu) Error() string       { return "dịch vụ: " + e.msg }
func (e loiNguoiDungThu) Unwrap() error       { return e.sentinel }
func (e loiNguoiDungThu) UserMessage() string { return e.msg }

// ErrUnauthorized ⇒ 401; kèm UserMessager thì msg là chuỗi đã chụp, status vẫn
// 401; bọc qua %w vẫn nhận ra. Envelope như mọi lỗi khác.
func TestStatusFor_Unauthorized(t *testing.T) {
	for _, tc := range []struct {
		ten     string
		err     error
		muonMsg string
	}{
		{"trần", ErrUnauthorized, "Unauthorized"},
		{"bọc %w", fmt.Errorf("refresh: %w", ErrUnauthorized), "Unauthorized"},
		{"kèm chuỗi đã chụp", loiNguoiDungThu{ErrUnauthorized, "Refresh token không hợp lệ"}, "Refresh token không hợp lệ"},
		{"chuỗi đã chụp bọc %w", fmt.Errorf("x: %w", loiNguoiDungThu{ErrUnauthorized, "Phiên đăng nhập đã bị thu hồi"}), "Phiên đăng nhập đã bị thu hồi"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			if status, msg := StatusFor(tc.err); status != http.StatusUnauthorized || msg != tc.muonMsg {
				t.Errorf("StatusFor = %d %q, muốn 401 %q", status, msg, tc.muonMsg)
			}
			rec := httptest.NewRecorder()
			WriteError(rec, nil, tc.err)
			if muon := thanLoiMong(401, "UNAUTHORIZED", tc.muonMsg); rec.Code != http.StatusUnauthorized || rec.Body.String() != muon {
				t.Errorf("WriteError = %d %s, muốn 401 %s", rec.Code, rec.Body.String(), muon)
			}
		})
	}
	if ErrUnauthorized.Error() != "chưa xác thực" {
		t.Errorf("ErrUnauthorized.Error() = %q", ErrUnauthorized.Error())
	}
}

// Logout trả undefined: TransformInterceptor dựng ResponseDto.success(undefined,
// msg) và JSON.stringify bỏ key data. Handler không có @ResponseMessage ⇒ msg
// mặc định, tương ứng WriteCreatedKhongData(w, "").
func TestWriteCreatedKhongData_KhopNest(t *testing.T) {
	type caThan struct {
		Loai string `json:"loai"`
		ID   string `json:"id"`
		Msg  string `json:"msg"`
		Than string `json:"than"`
	}
	for _, raw := range docCorpusCookie(t)["than"] {
		ca := giaiChat[caThan](t, raw)
		msg := ca.Msg
		if ca.ID == "khong-response-message" {
			msg = ""
		}
		w := httptest.NewRecorder()
		WriteCreatedKhongData(w, msg)
		if w.Code != http.StatusCreated || w.Body.String() != ca.Than {
			t.Errorf("%s: %d %s\nmuốn 201 %s", ca.ID, w.Code, w.Body.String(), ca.Than)
		}
		if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("%s: Content-Type = %q", ca.ID, ct)
		}
	}
}

// thanLoiMong là thân lỗi buildErrorBody (Nest 475ac71) không errors, không
// details, ngoài ngữ cảnh correlation.
func thanLoiMong(status int, code, msg string) string {
	m, _ := json.Marshal(msg)
	return `{"success":false,"data":null,"msg":` + string(m) + `,"message":` + string(m) +
		`,"code":"` + code + `","statusCode":` + strconv.Itoa(status) + `,"correlationId":"unknown"}`
}
