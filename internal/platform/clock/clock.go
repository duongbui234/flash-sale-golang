package clock

import "time"

// NowUTC là đường DUY NHẤT được phép lấy thời gian hiện tại để GHI hay TRẢ RA
// (cột DB, log nghiệp vụ, response) trong toàn bộ codebase.
//
// Lý do: 84 cột trong schema là TIMESTAMP(3) WITHOUT TIME ZONE và NestJS ghi
// giá trị UTC vào đó. Trong cửa sổ strangler hai backend cùng ghi một cột; nếu
// Go ghi giờ local (+07) thì dữ liệu lệch 7 tiếng mà KHÔNG có lỗi nào báo.
// Xem docs/superpowers/specs/2026-09-12-flash-sale-go-migration-design.md §5.2.
//
// .UTC() bỏ số đọc đồng hồ đơn điệu của time.Now(): hiệu của hai giá trị
// NowUTC là hiệu giờ tường, nhảy theo NTP hay chỉnh giờ. Đo thời gian đã trôi
// thì dùng NowMono.
func NowUTC() time.Time { return time.Now().UTC() }

// NowMono trả time.Now() nguyên văn, GIỮ số đọc đồng hồ đơn điệu: t.Sub(u)
// giữa hai giá trị của NowMono dùng số đọc đó, nên NTP hay chỉnh giờ tường
// (tới hay lùi) không làm nó nhảy. Chỉ dùng để đo thời gian đã trôi (ví dụ
// bucket của platform/breaker); giá trị ở múi giờ local, KHÔNG ghi vào DB hay
// trả ra ngoài — việc đó dùng NowUTC.
func NowMono() time.Time { return time.Now() }
