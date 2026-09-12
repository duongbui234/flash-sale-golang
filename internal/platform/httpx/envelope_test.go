// internal/platform/httpx/envelope_test.go
package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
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
	WriteErr(w, http.StatusConflict, "Hết hàng")
	want := `{"success":false,"data":null,"msg":"Hết hàng"}`
	if got := w.Body.String(); got != want {
		t.Errorf("body:\n got %s\nwant %s", got, want)
	}
}

func TestStatusFor(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{"ErrNoRows → 404", pgx.ErrNoRows, http.StatusNotFound},
		{"23505 unique → 409", &pgconn.PgError{Code: "23505"}, http.StatusConflict},
		{"23503 fk → 409", &pgconn.PgError{Code: "23503"}, http.StatusConflict},
		{"23514 check → 400", &pgconn.PgError{Code: "23514"}, http.StatusBadRequest},
		{"sentinel NotFound → 404", ErrNotFound, http.StatusNotFound},
		{"lỗi lạ → 500", errors.New("bùm"), http.StatusInternalServerError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, msg := StatusFor(tc.err)
			if got != tc.wantStatus {
				t.Errorf("status = %d, muốn %d", got, tc.wantStatus)
			}
			if msg == "" {
				t.Error("msg không được rỗng")
			}
		})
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
