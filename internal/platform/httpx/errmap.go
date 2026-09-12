// internal/platform/httpx/errmap.go
package httpx

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Sentinel error cho tầng service. Store trả lỗi pgx thô; service dịch sang
// sentinel khi muốn thông báo tiếng Việt riêng.
var (
	ErrNotFound   = errors.New("không tìm thấy")
	ErrConflict   = errors.New("xung đột")
	ErrBadRequest = errors.New("yêu cầu không hợp lệ")
)

// UserMessager là lỗi mang sẵn thông báo dành cho người dùng cuối.
// Tầng validation (DecodeStrict) dùng nó để đưa nguyên văn thông báo
// class-validator sinh ra ra tới client, thay vì một câu chung chung.
type UserMessager interface{ UserMessage() string }

// classify quyết định status HTTP + thông báo mặc định cho một lỗi, theo
// đúng bảng ánh xạ SQLSTATE → HTTP của spec §5.1.
//
// CẢNH BÁO (spec §5.1): không phải chỗ nào 23505 cũng là 409.
// review-vote.service.ts:48 bắt P2002 và coi là race LÀNH TÍNH (trả thành công).
// Những chỗ như vậy phải xử lý tại service TRƯỚC khi lỗi tới đây.
func classify(err error) (int, string) {
	switch {
	case err == nil:
		return http.StatusOK, ""
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, ErrNotFound):
		return http.StatusNotFound, "Không tìm thấy tài nguyên"
	case errors.Is(err, ErrConflict):
		return http.StatusConflict, "Xung đột dữ liệu"
	case errors.Is(err, ErrBadRequest):
		return http.StatusBadRequest, "Yêu cầu không hợp lệ"
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique_violation — tương đương Prisma P2002
			return http.StatusConflict, "Dữ liệu đã tồn tại"
		case "23503": // foreign_key_violation — tương đương P2003
			return http.StatusConflict, "Tham chiếu không hợp lệ"
		case "23514": // check_violation — NestJS chưa xử lý riêng, ta map 400
			return http.StatusBadRequest, "Dữ liệu vi phạm ràng buộc"
		}
	}

	// Không bao giờ lộ chi tiết lỗi nội bộ — khớp HttpExceptionFilter.
	return http.StatusInternalServerError, "Internal server error"
}

// StatusFor thay cho HttpExceptionFilter + bộ dịch mã lỗi Prisma của NestJS.
//
// Nếu err (hoặc một lỗi trong chuỗi wrap của nó) triển khai UserMessager và
// trả về một thông báo không rỗng, thông báo đó được dùng thay cho thông báo
// chung chung mà classify chọn — nhưng status HTTP vẫn do classify quyết định.
// Điều này cho phép tầng validation (Task 7) đưa nguyên văn thông báo cụ thể
// (vd. "property hacker should not exist") tới client, thay vì một câu chung
// chung như "Yêu cầu không hợp lệ".
//
// Lỗi nội bộ thường (không triển khai UserMessager) không bao giờ lộ chi tiết
// ra ngoài — status 500 luôn kèm "Internal server error".
//
// PRECONDITION: err không được là nil. Nhánh err == nil trong classify chỉ
// tồn tại cho đầy đủ về mặt phòng thủ; nếu gọi với nil, msg trả về sẽ rỗng và
// (kết hợp với WriteError) tạo ra thân response vô nghĩa
// {"success":false,"data":null,"msg":""} với status 200.
func StatusFor(err error) (int, string) {
	status, msg := classify(err)

	var um UserMessager
	if errors.As(err, &um) {
		if custom := um.UserMessage(); custom != "" {
			msg = custom
		}
	}

	return status, msg
}

// WriteError là lối tắt: dịch err rồi ghi envelope.
//
// PRECONDITION: err không được là nil, cùng lý do như StatusFor — gọi với nil
// sẽ ghi ra status 200 kèm msg rỗng, một envelope lỗi vô nghĩa.
func WriteError(w http.ResponseWriter, err error) {
	status, msg := StatusFor(err)
	WriteErr(w, status, msg)
}
