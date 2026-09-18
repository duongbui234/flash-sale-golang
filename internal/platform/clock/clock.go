package clock

import "time"

// NowUTC là đường DUY NHẤT được phép lấy thời gian hiện tại trong toàn bộ codebase.
//
// Lý do: 84 cột trong schema là TIMESTAMP(3) WITHOUT TIME ZONE và NestJS ghi
// giá trị UTC vào đó. Trong cửa sổ strangler hai backend cùng ghi một cột; nếu
// Go ghi giờ local (+07) thì dữ liệu lệch 7 tiếng mà KHÔNG có lỗi nào báo.
// Xem docs/superpowers/specs/2026-09-12-flash-sale-go-migration-design.md §5.2.
func NowUTC() time.Time { return time.Now().UTC() }
