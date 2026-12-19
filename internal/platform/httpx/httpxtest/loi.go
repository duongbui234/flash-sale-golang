// Package httpxtest dựng thân lỗi mong đợi cho test, đúng định dạng
// httpx.WriteLoi (buildErrorBody của Nest 475ac71).
package httpxtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

func ghi(t httpx.ThanLoi, id string) string {
	rec := httptest.NewRecorder()
	var r *http.Request
	if id != "" {
		r = httptest.NewRequest(http.MethodGet, "/", nil)
		r = r.WithContext(httpx.VoiCorrelationID(r.Context(), id))
	}
	httpx.WriteLoi(rec, r, t)
	return rec.Body.String()
}

// Loi là thân lỗi status/msg, code theo tên HttpStatus, correlationId
// "unknown" (handler gọi thẳng, không qua middleware.CorrelationID).
func Loi(status int, msg string) string {
	return ghi(httpx.ThanLoi{Status: status, Msg: msg}, "")
}

// LoiMa là thân lỗi có code riêng của exception.
func LoiMa(status int, msg, code string) string {
	return ghi(httpx.ThanLoi{Status: status, Msg: msg, Code: code}, "")
}

// LoiID là Loi với correlationId id.
func LoiID(status int, msg, id string) string {
	return ghi(httpx.ThanLoi{Status: status, Msg: msg}, id)
}

// LoiKiemTra là lỗi 400 của ValidationPipe: msg = errs[0], code
// VALIDATION_FAILED, errors = errs.
func LoiKiemTra(errs ...string) string {
	return ghi(httpx.ThanLoi{Status: 400, Msg: errs[0], Errors: errs, CoErrors: true}, "")
}

// LoiKiemTraID là LoiKiemTra với correlationId id.
func LoiKiemTraID(id string, errs ...string) string {
	return ghi(httpx.ThanLoi{Status: 400, Msg: errs[0], Errors: errs, CoErrors: true}, id)
}

var reCorrelation = regexp.MustCompile(`"correlationId":"[^"]*"\}$`)

// BoCorrelation thay correlationId cuối thân lỗi bằng "unknown" để so với
// Loi/LoiKiemTra khi request đi qua middleware sinh id ngẫu nhiên.
func BoCorrelation(than string) string {
	return reCorrelation.ReplaceAllString(than, `"correlationId":"unknown"}`)
}

// KhopKiemTra báo than có đúng là thân lỗi 400 của ValidationPipe với
// message msg (= errors[0]) hay không, từng byte (dựng lại bằng LoiKiemTraID
// từ errors và correlationId đọc trong than). Mảng errors đủ được khoá riêng
// bằng corpus DTO sinh từ Nest (tatCa/tatCaJSON); test route chỉ khoá msg.
func KhopKiemTra(than, msg string) bool {
	var v struct {
		Errors        []json.RawMessage `json:"errors"`
		CorrelationID string            `json:"correlationId"`
	}
	if err := json.Unmarshal([]byte(than), &v); err != nil || len(v.Errors) == 0 {
		return false
	}
	var dau string
	if json.Unmarshal(v.Errors[0], &dau) != nil || dau != msg {
		return false
	}
	// Dựng lại từ byte thô của từng phần tử errors (giữ nguyên escape như
	// \ud800 lẻ mà json.Marshal sẽ thay bằng U+FFFD).
	var b strings.Builder
	b.WriteString(`{"success":false,"data":null,"msg":`)
	b.Write(v.Errors[0])
	b.WriteString(`,"message":`)
	b.Write(v.Errors[0])
	b.WriteString(`,"code":"VALIDATION_FAILED","statusCode":400,"errors":[`)
	for i, e := range v.Errors {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(e)
	}
	b.WriteString(`],"correlationId":`)
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v.CorrelationID) // thêm '\n' cuối
	return than == strings.TrimSuffix(b.String(), "\n")+"}"
}

var reKiemTra = regexp.MustCompile(`^\{"success":false,"data":null,"msg":("(?:[^"\\]|\\.)*"),"message":.*,"code":"VALIDATION_FAILED","statusCode":400,"errors":\[`)

var reThanMoi = regexp.MustCompile(`^\{"success":false,"data":null,"msg":(.*),"message":(.*),"code":"([A-Z_]+)","statusCode":([0-9]+),"correlationId":"[^"]*"\}$`)

// Cu kiểm than là thân lỗi buildErrorBody nhất quán rồi trả dạng cũ
// {"success":false,"data":null,"msg":M} với M giữ nguyên byte — để test viết
// cho envelope cũ so tiếp msg. Nhất quán: không details; hoặc không errors,
// message = msg, code = tên HttpStatus của statusCode; hoặc lỗi 400 của
// ValidationPipe đúng từng byte (KhopKiemTra; mảng errors khoá bằng corpus
// DTO). than không đúng dạng ⇒ trả nguyên (so sẽ lệch). Lỗi có code riêng
// dùng LoiMa.
func Cu(than string) string {
	if v := reKiemTra.FindStringSubmatch(than); v != nil {
		var msg string
		if json.Unmarshal([]byte(v[1]), &msg) == nil && KhopKiemTra(than, msg) {
			return `{"success":false,"data":null,"msg":` + v[1] + `}`
		}
		return than
	}
	m := reThanMoi.FindStringSubmatch(than)
	if m == nil || m[1] != m[2] {
		return than
	}
	st, err := strconv.Atoi(m[4])
	if err != nil || m[3] != httpx.TenTrangThai(st) {
		return than
	}
	return `{"success":false,"data":null,"msg":` + m[1] + `}`
}

// CuID như Cu nhưng chỉ hạ về dạng cũ khi correlationId của than đúng là id
// (id rỗng ⇒ "unknown") — test router đặt X-Correlation-ID khoá luôn id.
func CuID(than, id string) string {
	if id == "" {
		id = httpx.CorrelationIDVang
	}
	var v struct {
		CorrelationID *string `json:"correlationId"`
	}
	if json.Unmarshal([]byte(than), &v) != nil || v.CorrelationID == nil || *v.CorrelationID != id {
		return than
	}
	return Cu(than)
}

// Khop báo than (thân Go) khớp muon theo một trong ba cách: đúng từng byte;
// sau BoCorrelation (muon dựng bằng Loi/LoiKiemTra, id "unknown"); hoặc sau
// Cu (muon là thân lỗi cũ 3 trường của test viết trước 19055f1).
func Khop(than, muon string) bool {
	return than == muon || BoCorrelation(than) == muon || Cu(than) == muon
}
