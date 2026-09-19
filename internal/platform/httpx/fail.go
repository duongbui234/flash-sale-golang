package httpx

import (
	"context"
	"net/http"
)

// errSlotKey là khoá context của slot lỗi; kiểu không export nên chỉ package
// này đặt/đọc được.
type errSlotKey struct{}

// errSlot giữ lỗi 5xx mà handler trả qua Fail, để AccessLog (bọc ngoài
// handler) ghi nguyên nhân sau khi handler xong. Một request một slot, handler
// và AccessLog chạy trên cùng goroutine nên không cần khoá.
type errSlot struct{ err error }

// WithErrSlot trả ctx có slot lỗi rỗng. AccessLog gọi nó trước next.
func WithErrSlot(ctx context.Context) context.Context {
	return context.WithValue(ctx, errSlotKey{}, &errSlot{})
}

// ErrFrom trả lỗi Fail đã cất trong slot của ctx; nil khi ctx không có slot
// hoặc chưa có lỗi 5xx nào.
func ErrFrom(ctx context.Context) error {
	if s, ok := ctx.Value(errSlotKey{}).(*errSlot); ok {
		return s.err
	}
	return nil
}

// Fail là WriteError có ghi nhận nguyên nhân (spec SP1 §11.4, việc hoãn từ
// 1a): dịch err bằng StatusFor rồi ghi envelope y như WriteError. Khi status ≥
// 500, err được cất vào slot của r.Context() (nếu có) để AccessLog ghi attr
// error — client vẫn chỉ thấy "Internal server error" như Nest. Dưới 500 là
// hợp đồng HTTP bình thường (404, 400...), không cất.
//
// Handler dùng Fail thay WriteError. Thông điệp lỗi pgx có thể chứa input của
// người dùng (`invalid input syntax for type uuid: "abc"`); che thông tin
// nhạy cảm thuộc P6.
//
// PRECONDITION: err không được là nil, cùng lý do như StatusFor.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	status, msg := StatusFor(err)
	if status >= http.StatusInternalServerError {
		if s, ok := r.Context().Value(errSlotKey{}).(*errSlot); ok {
			s.err = err
		}
	}
	WriteErr(w, status, msg)
}
