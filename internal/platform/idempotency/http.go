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
// lỗi. ctx của r phải không bị huỷ khi client ngắt (guard.KhongHuyCtx).
func (s *Service) Chay(w http.ResponseWriter, r *http.Request, userID, mauRoute string, batBuoc bool, status int, chay func() (any, error)) {
	ctx := r.Context()
	ph, rep, err := s.Bat(ctx, r, userID, mauRoute, batBuoc)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if rep != nil {
		ghi(w, rep.Status, rep.Data)
		return
	}
	var b []byte
	v, err := chay()
	if err == nil {
		b, err = json.Marshal(v)
	}
	if err == nil && ph != nil {
		err = ph.Xong(ctx, status, b)
	}
	if err != nil {
		if ph != nil {
			ph.Nha(ctx)
		}
		httpx.Fail(w, r, err)
		return
	}
	ghi(w, status, b)
}

// ghi là ResponseDto.success(data) của TransformInterceptor; data nil ⇒ null.
func ghi(w http.ResponseWriter, status int, data []byte) {
	if data == nil {
		data = []byte("null")
	}
	msg, _ := json.Marshal(httpx.DefaultOKMessage) // hằng: không lỗi được
	httpx.WriteRaw(w, status, bytes.Join([][]byte{[]byte(`{"success":true,"data":`), data, []byte(`,"msg":`), msg, []byte(`}`)}, nil),
		"application/json; charset=utf-8")
}
