// internal/platform/httpx/loi.go
//
// Thân lỗi của HttpExceptionFilter từ Nest 475ac71 (commit 19055f1,
// common/filters/http-exception.filter.ts buildErrorBody): giữ
// success/data/msg cho FE cũ, thêm message, code, statusCode, errors,
// details, correlationId. Thứ tự key đúng thứ tự gán trong object literal của
// buildErrorBody:
//
//		{"success":false,"data":null,"msg":m,"message":m,"code":c,"statusCode":s,
//		 "errors":[…]?,"details":{…}?,"correlationId":id}
//
//	  - message = errors[0] khi message của exception là mảng (ValidationPipe),
//	    không thì message chuỗi khác rỗng, không thì exception.message;
//	  - code = code chuỗi khác rỗng của exception (vd VOUCHER_NOT_FOUND), không
//	    thì VALIDATION_FAILED khi có mảng errors và status 400, không thì tên
//	    HttpStatus (404 ⇒ NOT_FOUND); lỗi không phải HttpException ⇒ 500
//	    INTERNAL_SERVER_ERROR, không errors, không details;
//	  - errors chỉ có khi message là mảng (kể cả mảng rỗng);
//	  - details chỉ có khi object response có key ngoài code, message, error,
//	    statusCode;
//	  - correlationId = RequestContext.getCorrelationId(): id của
//	    CorrelationIdMiddleware, "unknown" khi lỗi xảy ra ngoài ngữ cảnh đó
//	    (body-parser chạy trước middleware của Nest).
package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"unicode/utf8"
)

// CorrelationIDVang là RequestContext.getCorrelationId() ngoài ngữ cảnh.
const CorrelationIDVang = "unknown"

type khoaCorrelation struct{}

// VoiCorrelationID gắn id của CorrelationIdMiddleware vào ctx
// (middleware.CorrelationID gọi; thay AsyncLocalStorage của Nest).
func VoiCorrelationID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, khoaCorrelation{}, id)
}

// CorrelationID là id của request trong ctx; "" khi ctx không qua
// middleware.CorrelationID.
func CorrelationID(ctx context.Context) string {
	id, _ := ctx.Value(khoaCorrelation{}).(string)
	return id
}

// CapKV là một key của details, theo thứ tự key của object response Nest.
// GiaTri là JSON đã mã hoá (JSON.stringify của giá trị).
type CapKV struct {
	Key    string
	GiaTri json.RawMessage
}

// ThanLoi là dữ liệu của một thân lỗi.
type ThanLoi struct {
	Status int
	Msg    string
	// Code: code của exception; rỗng ⇒ VALIDATION_FAILED hay tên HttpStatus.
	Code string
	// Errors, CoErrors: message mảng của exception (CoErrors phân biệt mảng
	// rỗng với không có mảng).
	Errors   []string
	CoErrors bool
	Details  []CapKV
	// NgoaiNguCanh: lỗi xảy ra trước CorrelationIdMiddleware ⇒ correlationId
	// "unknown" dù request có id.
	NgoaiNguCanh bool
}

// MaLoier là lỗi mang code của exception Nest (`{ code, message }`).
type MaLoier interface{ MaLoi() string }

// Ma500Loier là InternalServerErrorException mang code: một HttpException của
// Nest, nên thân 500 giữ code. MaLoier không đủ: lỗi 500 thường không lộ code.
type Ma500Loier interface{ MaLoi500() string }

// DanhSachLoier là lỗi 400 của ValidationPipe: mọi thông điệp đã làm phẳng,
// theo thứ tự (UserMessage là phần tử đầu).
type DanhSachLoier interface{ DanhSachLoi() []string }

// ChiTietLoier là lỗi mang key thêm của object response (details).
type ChiTietLoier interface{ ChiTietLoi() []CapKV }

// TenTrangThai là HttpStatus[status] của @nestjs/common 11.2.10; mã không có
// tên ⇒ "ERROR".
func TenTrangThai(status int) string {
	if t, co := tenTrangThai[status]; co {
		return t
	}
	return "ERROR"
}

var tenTrangThai = map[int]string{
	100: "CONTINUE", 101: "SWITCHING_PROTOCOLS", 102: "PROCESSING", 103: "EARLYHINTS",
	200: "OK", 201: "CREATED", 202: "ACCEPTED", 203: "NON_AUTHORITATIVE_INFORMATION", 204: "NO_CONTENT",
	205: "RESET_CONTENT", 206: "PARTIAL_CONTENT", 207: "MULTI_STATUS", 208: "ALREADY_REPORTED",
	210: "CONTENT_DIFFERENT", 300: "AMBIGUOUS", 301: "MOVED_PERMANENTLY", 302: "FOUND", 303: "SEE_OTHER",
	304: "NOT_MODIFIED", 307: "TEMPORARY_REDIRECT", 308: "PERMANENT_REDIRECT",
	400: "BAD_REQUEST", 401: "UNAUTHORIZED", 402: "PAYMENT_REQUIRED", 403: "FORBIDDEN", 404: "NOT_FOUND",
	405: "METHOD_NOT_ALLOWED", 406: "NOT_ACCEPTABLE", 407: "PROXY_AUTHENTICATION_REQUIRED",
	408: "REQUEST_TIMEOUT", 409: "CONFLICT", 410: "GONE", 411: "LENGTH_REQUIRED", 412: "PRECONDITION_FAILED",
	413: "PAYLOAD_TOO_LARGE", 414: "URI_TOO_LONG", 415: "UNSUPPORTED_MEDIA_TYPE",
	416: "REQUESTED_RANGE_NOT_SATISFIABLE", 417: "EXPECTATION_FAILED", 418: "I_AM_A_TEAPOT",
	421: "MISDIRECTED", 422: "UNPROCESSABLE_ENTITY", 423: "LOCKED", 424: "FAILED_DEPENDENCY",
	428: "PRECONDITION_REQUIRED", 429: "TOO_MANY_REQUESTS", 456: "UNRECOVERABLE_ERROR",
	500: "INTERNAL_SERVER_ERROR", 501: "NOT_IMPLEMENTED", 502: "BAD_GATEWAY", 503: "SERVICE_UNAVAILABLE",
	504: "GATEWAY_TIMEOUT", 505: "HTTP_VERSION_NOT_SUPPORTED", 507: "INSUFFICIENT_STORAGE",
	508: "LOOP_DETECTED",
}

// ThanLoiTu dịch err thành ThanLoi: status và msg như StatusFor, cộng code,
// errors, details từ các interface MaLoier, DanhSachLoier, ChiTietLoier của
// err. Lỗi 500 (không phải HttpException của Nest) không mang các phần đó, trừ
// code của Ma500Loier.
func ThanLoiTu(err error) ThanLoi {
	status, msg := StatusFor(err)
	t := ThanLoi{Status: status, Msg: msg}
	if status == http.StatusInternalServerError {
		var m Ma500Loier
		if errors.As(err, &m) {
			t.Code = m.MaLoi500()
		}
		return t
	}
	var ml MaLoier
	if errors.As(err, &ml) {
		t.Code = ml.MaLoi()
	}
	var ds DanhSachLoier
	if errors.As(err, &ds) {
		t.Errors, t.CoErrors = ds.DanhSachLoi(), true
	}
	var ct ChiTietLoier
	if errors.As(err, &ct) {
		t.Details = ct.ChiTietLoi()
	}
	return t
}

// WriteLoi ghi thân lỗi t với status t.Status. correlationId lấy từ r (nil
// hay ngoài ngữ cảnh ⇒ "unknown").
func WriteLoi(w http.ResponseWriter, r *http.Request, t ThanLoi) {
	id := ""
	if r != nil && !t.NgoaiNguCanh {
		id = CorrelationID(r.Context())
	}
	if id == "" {
		id = CorrelationIDVang
	}
	code := t.Code
	if code == "" {
		if t.CoErrors && t.Status == http.StatusBadRequest {
			code = "VALIDATION_FAILED"
		} else {
			code = TenTrangThai(t.Status)
		}
	}
	var b bytes.Buffer
	b.WriteString(`{"success":false,"data":null,"msg":`)
	ghiChuoiLoi(&b, t.Msg)
	b.WriteString(`,"message":`)
	ghiChuoiLoi(&b, t.Msg)
	b.WriteString(`,"code":`)
	ghiChuoiLoi(&b, code)
	b.WriteString(`,"statusCode":`)
	b.WriteString(strconv.Itoa(t.Status))
	if t.CoErrors {
		b.WriteString(`,"errors":[`)
		for i, e := range t.Errors {
			if i > 0 {
				b.WriteByte(',')
			}
			ghiChuoiLoi(&b, e)
		}
		b.WriteByte(']')
	}
	if len(t.Details) > 0 {
		b.WriteString(`,"details":{`)
		for i, kv := range t.Details {
			if i > 0 {
				b.WriteByte(',')
			}
			ghiChuoiLoi(&b, kv.Key)
			b.WriteByte(':')
			b.Write(kv.GiaTri)
		}
		b.WriteByte('}')
	}
	b.WriteString(`,"correlationId":`)
	ghiChuoiLoi(&b, id)
	b.WriteByte('}')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(t.Status)
	_, _ = w.Write(b.Bytes())
}

// ghiChuoiLoi ghi một chuỗi của thân lỗi: UTF-8 hợp lệ (hay byte hỏng không
// phải WTF-8, ID-010) ⇒ json.Marshal như mọi envelope (ID-009); chuỗi JS
// WTF-8 có surrogate lẻ ⇒ ChuoiJSONNode như JSON.stringify của Express (M4).
func ghiChuoiLoi(b *bytes.Buffer, s string) {
	if utf8.ValidString(s) || !laWTF8(s) {
		j, _ := json.Marshal(s)
		b.Write(j)
		return
	}
	ChuoiJSONNode(b, s)
}
