// internal/platform/httpx/envelope.go
package httpx

import (
	"encoding/json"
	"net/http"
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

func WriteErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, envelope{Success: false, Data: nil, Msg: msg})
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
func WriteRouteNotFound(w http.ResponseWriter, r *http.Request) {
	WriteErr(w, http.StatusNotFound, "Cannot "+r.Method+" "+r.URL.RequestURI())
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
		_, _ = w.Write([]byte(`{"success":false,"data":null,"msg":"Internal server error"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
