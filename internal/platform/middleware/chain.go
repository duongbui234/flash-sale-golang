package middleware

import (
	"log/slog"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

// Base trả về middleware chain toàn cục, THEO ĐÚNG THỨ TỰ ĐÃ CHỐT Ở ADR-001
// (docs/adr/001-thu-tu-middleware-chain.md). Đừng đổi thứ tự ở đây mà không
// cập nhật ADR — frontend xử lý 401 khác 403 (401 kích hoạt /auth/refresh).
//
// ADR-001 chỉ đo và chốt thứ tự 5 guard phụ thuộc I/O (JwtAuth → RateLimit →
// TokenBucket → FeatureFlag → Csrf); 5 middleware I/O-free dưới đây không
// nằm trong phạm vi đo của ADR-001 (chúng không phải APP_GUARD của NestJS)
// nhưng thứ tự của chúng vẫn phải tôn trọng hệ quả của ADR-001: security
// header + CORS phải áp cho MỌI response kể cả response lỗi do guard/handler
// panic (nên đứng ngoài cùng); correlation ID phải có mặt trước khi Recover
// log panic hay AccessLog log request (nên đứng trước cả hai); Recover phải
// bọc ngoài AccessLog + toàn bộ chain phía trong (guard I/O của Task 18 +
// handler) để không có gì phía trong panic mà thoát khỏi envelope lỗi chuẩn.
//
// Các middleware phụ thuộc I/O (rate limit, CSRF, JWT) được thêm ở Task 18,
// chèn vào đúng vị trí ADR-001 chỉ định — tức là SAU AccessLog, TRƯỚC handler.
func Base(cfg *config.Config, logger *slog.Logger) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		func(next http.Handler) http.Handler { return SecurityHeaders(next) },
		CORS(cfg),
		func(next http.Handler) http.Handler { return CorrelationID(next) },
		Recover(logger),
		AccessLog(logger),
	}
}
