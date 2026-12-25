// internal/platform/httpx/errmap.go
package httpx

import (
	"errors"
	"net/http"
)

// Sentinel error cho tầng service. Store trả lỗi pgx thô; service dịch sang
// sentinel khi muốn thông báo tiếng Việt riêng.
var (
	ErrNotFound   = errors.New("không tìm thấy")
	ErrConflict   = errors.New("xung đột")
	ErrBadRequest = errors.New("yêu cầu không hợp lệ")
	// ErrUnauthorized ⇒ 401, msg mặc định "Unauthorized" (UnauthorizedException()
	// không tham số của Nest). Dịch vụ luôn kèm UserMessager mang chuỗi đã chụp
	// ("Refresh token không hợp lệ", "Phiên đăng nhập đã bị thu hồi"…; spec SP2
	// §11.3); chuỗi mặc định chỉ là phao cứu sinh như ba sentinel kia.
	ErrUnauthorized = errors.New("chưa xác thực")
	// ErrForbidden ⇒ 403, msg mặc định "Forbidden" (ForbiddenException() không
	// tham số của Nest; spec SP2 §13.1 M3). guard.Perm luôn kèm UserMessager
	// mang chuỗi đã chụp ("Permission denied: <role> lacks '<p>'", "User not
	// authenticated"); chuỗi mặc định chỉ là phao cứu sinh.
	ErrForbidden = errors.New("cấm")
	// ErrGone ⇒ 410, msg mặc định "Gone" (GoneException của Nest; lát 3f:
	// claim voucher hết hạn). Dịch vụ kèm UserMessager mang chuỗi đã chụp.
	ErrGone = errors.New("đã hết hiệu lực")
	// ErrUnprocessable ⇒ 422, msg mặc định "Unprocessable Entity"
	// (UnprocessableEntityException; lát 3g: Idempotency-Key dùng lại với
	// body khác). Dịch vụ kèm UserMessager mang chuỗi đã chụp.
	ErrUnprocessable = errors.New("không xử lý được")
	// ErrBadGateway ⇒ 502 (BadGatewayException), ErrUnavailable ⇒ 503
	// (ServiceUnavailableException): cổng thanh toán lỗi (SP4b lát 3). Khác 500,
	// chúng là HttpException nên giữ code và thông điệp của dịch vụ.
	ErrBadGateway  = errors.New("dịch vụ ngoài trả lỗi")
	ErrUnavailable = errors.New("dịch vụ tạm ngưng")
)

// UserMessager là lỗi mang sẵn thông báo dành cho người dùng cuối.
// Tầng validation (DecodeStrict) dùng nó để đưa nguyên văn thông báo
// class-validator sinh ra ra tới client, thay vì một câu chung chung.
type UserMessager interface{ UserMessage() string }

// NguyenVan là UserMessager mà chuỗi rỗng cũng là thông điệp thật, không phải "dùng
// câu mặc định" (vd câu do cổng thanh toán trả).
type NguyenVan interface {
	UserMessager
	NguyenVan()
}

// classify quyết định status HTTP + thông báo mặc định cho một lỗi.
//
// MẶC ĐỊNH LÀ 500 "Internal server error" — CÓ CHỦ ĐÍCH, và đây là thay đổi
// so với bảng ở spec §5.1 (spec đã được sửa lại cho khớp; xem mục 5.1).
//
// Tiền đề của spec SAI. Spec trình bày `P2002 → 409` / `P2025 → 404` như
// hành vi TOÀN CỤC của NestJS. Không phải: filter toàn cục DUY NHẤT là
// HttpExceptionFilter với `@Catch()` rỗng (backend/src/app.module.ts:129) và
// nó KHÔNG có bất kỳ ánh xạ Prisma nào. Mã lỗi Prisma được bắt TỪNG SERVICE
// MỘT (review-vote.service.ts:48, payment.service.ts:355,
// flash-sale-campaign.service.ts:121); thứ KHÔNG được bắt sẽ thành 500.
//
// Nên một bảng SQLSTATE → 404/409 kèm thông báo tự chế ("Không tìm thấy tài
// nguyên", "Dữ liệu đã tồn tại", "Tham chiếu không hợp lệ", "Dữ liệu vi phạm
// ràng buộc") phát ra những chuỗi mà frontend CHƯA BAO GIỜ nhận được.
//
// Lý lẽ chọn hướng sai-thì-sai-cho-to (quan trọng khi xử các ca biên sau
// này): mặc định sai phải hỏng ỒN ÀO ở shadow mode chứ đừng hỏng HỢP LÝ.
// Một 500 đứng cạnh 404 của Nest là một diff không thể bỏ qua. Một 404 kèm
// chữ tự chế đứng cạnh 404 của Nest trông "gần đúng" — nó lọt qua mắt người
// đọc diff và ship thẳng ra production, nơi frontend hiển thị một câu tiếng
// Việt chưa từng tồn tại.
//
// Muốn 404 hay 409? Service PHẢI opt-in TƯỜNG MINH, bằng cách bọc lỗi thô
// vào một trong ba sentinel khai ở đầu file:
//
//	if errors.Is(err, pgx.ErrNoRows) {
//	    return fmt.Errorf("sku %s: %w", id, httpx.ErrNotFound)
//	}
//
// Và nên đi xa hơn một bước: kèm nguyên văn message NestJS bằng cách cho
// kiểu lỗi của service triển khai UserMessager (xem validationErr trong
// decode.go làm mẫu) — StatusFor sẽ lấy status từ sentinel nhưng msg từ
// UserMessage(). Chuỗi đó phải là chuỗi ĐÃ CHỤP (test/golden/responses/),
// không phải chuỗi tự nghĩ ra. Ba thông báo chung chung gắn với sentinel bên
// dưới là PHAO CỨU SINH cho trường hợp chưa chụp được, KHÔNG phải mục tiêu.
//
// SQLSTATE CỐ Ý KHÔNG được ánh xạ ở đây (ghi lại để lần sau đừng "thêm lại
// cho đủ"): 23505 unique_violation (Prisma P2002), 23503
// foreign_key_violation (P2003), 23514 check_violation. Tất cả rơi xuống
// 500 — đúng như NestJS làm với một lỗi DB không ai bắt. CẢNH BÁO kèm theo
// vẫn còn giá trị: review-vote.service.ts:48 bắt P2002 và coi là race LÀNH
// TÍNH (trả THÀNH CÔNG) — chỗ như vậy phải xử lý tại service, và một bảng
// máy móc 23505 → 409 sẽ làm SAI chính endpoint đó.
//
// pgx.ErrNoRows cũng KHÔNG còn tự động thành 404, cùng lý do: một `:one`
// không trả row là lỗi DB thô chưa ai diễn giải, không phải một quyết định
// hợp đồng. Service nào muốn nó là 404 thì dịch sang ErrNotFound.
func classify(err error) (int, string) {
	switch {
	case err == nil:
		return http.StatusOK, ""
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, "Không tìm thấy tài nguyên"
	case errors.Is(err, ErrConflict):
		return http.StatusConflict, "Xung đột dữ liệu"
	case errors.Is(err, ErrBadRequest):
		return http.StatusBadRequest, "Yêu cầu không hợp lệ"
	case errors.Is(err, ErrUnauthorized):
		return http.StatusUnauthorized, "Unauthorized"
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, "Forbidden"
	case errors.Is(err, ErrGone):
		return http.StatusGone, "Gone"
	case errors.Is(err, ErrUnprocessable):
		return http.StatusUnprocessableEntity, "Unprocessable Entity"
	case errors.Is(err, ErrBadGateway):
		return http.StatusBadGateway, "Bad Gateway"
	case errors.Is(err, ErrUnavailable):
		return http.StatusServiceUnavailable, "Service Unavailable"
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
		_, nguyenVan := um.(NguyenVan)
		if custom := um.UserMessage(); custom != "" || nguyenVan {
			msg = custom
		}
	}

	return status, msg
}

// WriteError là lối tắt: dịch err (ThanLoiTu) rồi ghi thân lỗi.
//
// PRECONDITION: err không được là nil, cùng lý do như StatusFor — gọi với nil
// sẽ ghi ra status 200 kèm msg rỗng, một envelope lỗi vô nghĩa.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	WriteLoi(w, r, ThanLoiTu(err))
}
