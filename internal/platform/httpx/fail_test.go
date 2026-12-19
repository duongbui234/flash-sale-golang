package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func goiFail(ctxCoSlot bool, err error) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	if ctxCoSlot {
		req = req.WithContext(WithErrSlot(req.Context()))
	}
	rec := httptest.NewRecorder()
	Fail(rec, req, err)
	return rec, req
}

// Fail ghi envelope y như WriteError, và cất lỗi vào slot khi status ≥ 500 để
// AccessLog ghi nguyên nhân (spec SP1 §11.4). Client vẫn chỉ thấy
// "Internal server error".
func TestFail_500CatLoiVaoSlot(t *testing.T) {
	goc := errors.New("pg sập")
	err := fmt.Errorf("category tree: %w", goc)
	rec, req := goiFail(true, err)

	want := thanLoiMong(500, "INTERNAL_SERVER_ERROR", "Internal server error")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := ErrFrom(req.Context()); got != err {
		t.Errorf("ErrFrom = %v, muốn đúng lỗi đã truyền cho Fail (%v)", got, err)
	}
}

// Lỗi dưới 500 là hợp đồng HTTP bình thường (404, 400...), không phải sự cố:
// không cất vào slot, envelope giống hệt WriteError.
func TestFail_Duoi500KhongCatLoi(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		msg    string
		code   string
	}{
		{fmt.Errorf("category x: %w", ErrNotFound), http.StatusNotFound, "Không tìm thấy tài nguyên", "NOT_FOUND"},
		{&localValidationErr{msg: "property hacker should not exist"}, http.StatusBadRequest, "property hacker should not exist", "BAD_REQUEST"},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			rec, req := goiFail(true, tc.err)
			want := thanLoiMong(tc.status, tc.code, tc.msg)
			if rec.Code != tc.status || rec.Body.String() != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.status, want)
			}
			if got := ErrFrom(req.Context()); got != nil {
				t.Errorf("ErrFrom = %v, muốn nil cho status %d", got, tc.status)
			}
		})
	}
}

// Không có slot (handler gọi ngoài AccessLog, vd test đơn vị): Fail vẫn ghi
// envelope, không panic; ErrFrom trả nil.
func TestFail_KhongCoSlot(t *testing.T) {
	rec, req := goiFail(false, errors.New("bùm"))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, muốn 500", rec.Code)
	}
	if got := ErrFrom(req.Context()); got != nil {
		t.Errorf("ErrFrom = %v, muốn nil khi ctx không có slot", got)
	}
}

// ErrForbidden ⇒ 403 (spec SP2 §13.1 M3; hợp đồng 2c §2 Task 1), msg mặc định
// "Forbidden" như ForbiddenException() không tham số của Nest; lỗi kèm
// UserMessager (cách guard.Perm trả "Permission denied: …") ⇒ msg đó, status
// vẫn 403; bọc qua %w vẫn nhận ra. Dưới 500: không cất vào slot.
func TestFail_ErrForbidden403(t *testing.T) {
	const (
		thieu  = "Permission denied: USER lacks 'user:anonymize'"
		khongU = "User not authenticated"
	)
	for _, tc := range []struct {
		ten string
		err error
		msg string
	}{
		{"trần", ErrForbidden, "Forbidden"},
		{"bọc %w", fmt.Errorf("perm: %w", ErrForbidden), "Forbidden"},
		{"kèm chuỗi đã chụp", loiNguoiDungThu{ErrForbidden, thieu}, thieu},
		{"chuỗi đã chụp bọc %w", fmt.Errorf("x: %w", loiNguoiDungThu{ErrForbidden, khongU}), khongU},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rec, req := goiFail(true, tc.err)
			want := thanLoiMong(403, "FORBIDDEN", tc.msg)
			if rec.Code != http.StatusForbidden || rec.Body.String() != want {
				t.Errorf("= %d %s\nmuốn 403 %s", rec.Code, rec.Body.String(), want)
			}
			if got := ErrFrom(req.Context()); got != nil {
				t.Errorf("ErrFrom = %v, muốn nil cho 403", got)
			}
		})
	}
	if ErrForbidden.Error() != "cấm" {
		t.Errorf("ErrForbidden.Error() = %q", ErrForbidden.Error())
	}
}
