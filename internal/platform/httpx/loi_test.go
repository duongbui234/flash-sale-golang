package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

type loiDayDu struct{}

func (loiDayDu) Error() string         { return "x" }
func (loiDayDu) Is(t error) bool       { return t == ErrBadRequest }
func (loiDayDu) UserMessage() string   { return "a must be a string" }
func (loiDayDu) DanhSachLoi() []string { return []string{"a must be a string", "b must be an integer"} }

type loiMa struct{}

func (loiMa) Error() string       { return "x" }
func (loiMa) Is(t error) bool     { return t == ErrNotFound }
func (loiMa) UserMessage() string { return "Voucher không tồn tại" }
func (loiMa) MaLoi() string       { return "VOUCHER_NOT_FOUND" }
func (loiMa) ChiTietLoi() []CapKV {
	return []CapKV{{"voucherId", json.RawMessage(`"v1"`)}, {"limit", json.RawMessage(`3`)}}
}

type loi503 struct{}

func (loi503) Error() string       { return "x" }
func (loi503) Is(t error) bool     { return t == ErrUnavailable }
func (loi503) UserMessage() string { return "Bảo trì" }
func (loi503) MaLoi() string       { return "PROVIDER_UNAVAILABLE" }

// loi500Ma là InternalServerErrorException({ code, message }).
type loi500Ma struct{}

func (loi500Ma) Error() string       { return "x" }
func (loi500Ma) UserMessage() string { return "Hỏng lúc tạo" }
func (loi500Ma) MaLoi() string       { return "KHONG_DUNG" }
func (loi500Ma) MaLoi500() string    { return "ORDER_DB_FAIL" }

// Thân lỗi buildErrorBody (Nest 475ac71, 19055f1): thứ tự key, code theo
// exception / VALIDATION_FAILED / tên HttpStatus, errors đủ mảng, details,
// correlationId lấy từ ngữ cảnh.
func TestWriteLoi_ThuTuKeyVaCode(t *testing.T) {
	voiID := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		return r.WithContext(VoiCorrelationID(r.Context(), "cid-1"))
	}
	for _, tc := range []struct {
		ten  string
		r    *http.Request
		t    ThanLoi
		muon string
	}{
		{"404 tên HttpStatus, có id", voiID(), ThanLoiTu(fmt.Errorf("x: %w", ErrNotFound)),
			`{"success":false,"data":null,"msg":"Không tìm thấy tài nguyên","message":"Không tìm thấy tài nguyên","code":"NOT_FOUND","statusCode":404,"correlationId":"cid-1"}`},
		{"400 ValidationPipe ⇒ VALIDATION_FAILED, errors đủ", voiID(), ThanLoiTu(loiDayDu{}),
			`{"success":false,"data":null,"msg":"a must be a string","message":"a must be a string","code":"VALIDATION_FAILED","statusCode":400,"errors":["a must be a string","b must be an integer"],"correlationId":"cid-1"}`},
		{"code riêng và details", nil, ThanLoiTu(loiMa{}),
			`{"success":false,"data":null,"msg":"Voucher không tồn tại","message":"Voucher không tồn tại","code":"VOUCHER_NOT_FOUND","statusCode":404,"details":{"voucherId":"v1","limit":3},"correlationId":"unknown"}`},
		{"500 không mang code/errors", voiID(), ThanLoiTu(fmt.Errorf("bọc: %w", loiDayDu{})),
			`{"success":false,"data":null,"msg":"a must be a string","message":"a must be a string","code":"VALIDATION_FAILED","statusCode":400,"errors":["a must be a string","b must be an integer"],"correlationId":"cid-1"}`},
		{"503 mang code của exception", voiID(), ThanLoiTu(fmt.Errorf("bọc: %w", loi503{})),
			`{"success":false,"data":null,"msg":"Bảo trì","message":"Bảo trì","code":"PROVIDER_UNAVAILABLE","statusCode":503,"correlationId":"cid-1"}`},
		{"502 tên HttpStatus", nil, ThanLoiTu(ErrBadGateway),
			`{"success":false,"data":null,"msg":"Bad Gateway","message":"Bad Gateway","code":"BAD_GATEWAY","statusCode":502,"correlationId":"unknown"}`},
		{"lỗi lạ ⇒ 500 INTERNAL_SERVER_ERROR", voiID(), ThanLoiTu(fmt.Errorf("pg sập")),
			`{"success":false,"data":null,"msg":"Internal server error","message":"Internal server error","code":"INTERNAL_SERVER_ERROR","statusCode":500,"correlationId":"cid-1"}`},
		{"500 của HttpException giữ code", voiID(), ThanLoiTu(fmt.Errorf("bọc: %w", loi500Ma{})),
			`{"success":false,"data":null,"msg":"Hỏng lúc tạo","message":"Hỏng lúc tạo","code":"ORDER_DB_FAIL","statusCode":500,"correlationId":"cid-1"}`},
		{"ngoài ngữ cảnh ⇒ unknown dù có id", voiID(), ThanLoi{Status: 400, Msg: "Unexpected end of JSON input", NgoaiNguCanh: true},
			`{"success":false,"data":null,"msg":"Unexpected end of JSON input","message":"Unexpected end of JSON input","code":"BAD_REQUEST","statusCode":400,"correlationId":"unknown"}`},
		{"mảng errors rỗng vẫn ghi", nil, ThanLoi{Status: 400, Msg: "Bad Request", CoErrors: true},
			`{"success":false,"data":null,"msg":"Bad Request","message":"Bad Request","code":"VALIDATION_FAILED","statusCode":400,"errors":[],"correlationId":"unknown"}`},
		{"mã không tên ⇒ ERROR", nil, ThanLoi{Status: 499, Msg: "x"},
			`{"success":false,"data":null,"msg":"x","message":"x","code":"ERROR","statusCode":499,"correlationId":"unknown"}`},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			w := httptest.NewRecorder()
			WriteLoi(w, tc.r, tc.t)
			if w.Code != tc.t.Status || w.Body.String() != tc.muon {
				t.Errorf("= %d %s\nmuốn %d %s", w.Code, w.Body.String(), tc.t.Status, tc.muon)
			}
		})
	}
}
