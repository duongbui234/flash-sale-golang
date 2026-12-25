package idempotency

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Chay bọc phần sau guard của một route @UseIdempotency: giữ khoá, chạy chay
// (pipe rồi handler của Nest), ghi kết quả rồi trả lời. Khoá đã xong ⇒ phát lại
// status và data cũ; chay lỗi, hay không ghi được kết quả ⇒ nhả khoá rồi trả
// lỗi. msg là @ResponseMessage của route, "" ⇒ httpx.DefaultOKMessage. ctx của r
// phải không bị huỷ khi client ngắt (guard.KhongHuyCtx).
func (s *Service) Chay(w http.ResponseWriter, r *http.Request, userID, mauRoute string, batBuoc bool, status int, msg string, chay func() (any, error)) {
	ctx := r.Context()
	ph, rep, err := s.Bat(ctx, r, userID, mauRoute, batBuoc)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if rep != nil {
		ghi(w, rep.Status, msg, rep.Data)
		return
	}
	nha := func() {
		if ph != nil {
			ph.Nha(ctx)
		}
	}
	panicked := true
	defer func() { // nhả khoá rồi để panic đi tiếp tới middleware Recover
		if panicked {
			nha()
		}
	}()
	var b []byte
	v, err := chay()
	panicked = false
	if err == nil {
		b, err = json.Marshal(v)
	}
	if err == nil && ph != nil {
		err = ph.Xong(ctx, status, b)
	}
	if err != nil {
		nha() // trước khi trả lời: client gửi lại ngay không được gặp 409
		httpx.Fail(w, r, err)
		return
	}
	ghi(w, status, msg, b)
}

// ghi là ResponseDto.success(data) của TransformInterceptor; data nil ⇒ null.
func ghi(w http.ResponseWriter, status int, msg string, data []byte) {
	if data == nil {
		data = []byte("null")
	}
	if msg == "" {
		msg = httpx.DefaultOKMessage
	}
	m, _ := json.Marshal(msg) // hằng của route: không lỗi được
	httpx.WriteRaw(w, status, bytes.Join([][]byte{[]byte(`{"success":true,"data":`), data, []byte(`,"msg":`), m, []byte(`}`)}, nil),
		"application/json; charset=utf-8")
}
