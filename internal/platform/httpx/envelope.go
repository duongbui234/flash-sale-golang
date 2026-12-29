// internal/platform/httpx/envelope.go
package httpx

import (
	"encoding/json"
	"net/http"
	"strings"
)

// DefaultOKMessage khớp giá trị mặc định của TransformInterceptor bên NestJS
// (src/common/interceptors/transform.interceptor.ts:22).
const DefaultOKMessage = "Thao tác thành công"

// envelope khớp ResponseDto của NestJS (src/shared/dto/response.dto.ts).
// Thứ tự field cố ý trùng thứ tự gán trong constructor bên đó.
// Key là `msg` — KHÔNG phải `message`.
type envelope struct {
	Success bool   `json:"success"`
	Data    any    `json:"data"`
	Msg     string `json:"msg"`
}

func WriteOK(w http.ResponseWriter, data any, msg string) {
	if msg == "" {
		msg = DefaultOKMessage
	}
	writeJSON(w, http.StatusOK, envelope{Success: true, Data: data, Msg: msg})
}

func WriteCreated(w http.ResponseWriter, data any, msg string) {
	if msg == "" {
		msg = DefaultOKMessage
	}
	writeJSON(w, http.StatusCreated, envelope{Success: true, Data: data, Msg: msg})
}

// envelopeKhongData là ResponseDto.success(undefined, msg) sau JSON.stringify:
// key data mang undefined bị bỏ, còn success rồi msg.
type envelopeKhongData struct {
	Success bool   `json:"success"`
	Msg     string `json:"msg"`
}

// WriteCreatedKhongData ghi 201 {"success":true,"msg":<msg>} cho handler Nest
// trả undefined (logout, auth.controller.ts:116; KS2 M1 §2.1, spec SP2 A9).
// Thân không có key data. msg rỗng ⇒ DefaultOKMessage như WriteCreated.
func WriteCreatedKhongData(w http.ResponseWriter, msg string) {
	if msg == "" {
		msg = DefaultOKMessage
	}
	writeJSON(w, http.StatusCreated, envelopeKhongData{Success: true, Msg: msg})
}

// WriteOKKhongData là bản 200 của WriteCreatedKhongData (@Delete trả void).
func WriteOKKhongData(w http.ResponseWriter, msg string) {
	if msg == "" {
		msg = DefaultOKMessage
	}
	writeJSON(w, http.StatusOK, envelopeKhongData{Success: true, Msg: msg})
}

// WriteErr ghi thân lỗi (loi.go) cho một HttpException của Nest chỉ có
// status và message chuỗi (code là tên HttpStatus, không errors, không
// details). correlationId lấy từ r.
func WriteErr(w http.ResponseWriter, r *http.Request, status int, msg string) {
	WriteLoi(w, r, ThanLoi{Status: status, Msg: msg})
}

// WriteRouteNotFound ghi 404 của NestJS cho request không khớp route nào:
// NotFoundException với message "Cannot <METHOD> <originalUrl>" (chuỗi đã
// chụp: test/golden/responses/route-404-*.json). Nest trả 404 cả khi SAI
// METHOD, nên router dùng hàm này cho cả NotFound lẫn MethodNotAllowed.
//
// originalUrl gồm CẢ query string và KHÔNG decode:
// `GET /api/v1/nope?x=1&y=2` → "Cannot GET /api/v1/nope?x=1&y=2";
// `GET /api/v1/nope/%3Cscript%3E` giữ nguyên "%3Cscript%3E". r.URL.RequestURI()
// cho đúng chuỗi đó (EscapedPath + RawQuery), khác r.URL.Path (đã decode).
//
// Ngoài '/api/v1/{*path}' thì correlation middleware của Nest không chạy: không
// có X-Correlation-ID, correlationId là "unknown" (ID-011).
func WriteRouteNotFound(w http.ResponseWriter, r *http.Request) {
	ngoai := !trongAPIV1(r.URL.EscapedPath())
	if ngoai {
		w.Header().Del("X-Correlation-ID")
	}
	WriteLoi(w, r, ThanLoi{Status: http.StatusNotFound, Msg: "Cannot " + r.Method + " " + r.URL.RequestURI(), NgoaiNguCanh: ngoai})
}

// trongAPIV1: path (dạng escape) thuộc '/api/v1/{*path}' của Express, tức
// "/api/v1" hay "/api/v1/…", không phân biệt hoa thường.
func trongAPIV1(p string) bool {
	const goc = "/api/v1"
	return len(p) >= len(goc) && strings.EqualFold(p[:len(goc)], goc) && (len(p) == len(goc) || p[len(goc)] == '/')
}

// WriteRaw bỏ qua envelope — dùng cho webhook (tương đương @SkipResponseTransform)
// và cho /metrics (Prometheus cần text/plain).
func WriteRaw(w http.ResponseWriter, status int, body []byte, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"success":false,"data":null,"msg":"Internal server error","message":"Internal server error","code":"INTERNAL_SERVER_ERROR","statusCode":500,"correlationId":"unknown"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
