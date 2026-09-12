// internal/platform/authn/middleware.go
package authn

import (
	"context"
	"net/http"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Verifier thay JwtAuthGuard + CsrfGuard của NestJS phía Go. Nó chỉ VERIFY —
// việc PHÁT HÀNH token (/auth/login, /auth/refresh, /auth/logout) ở lại
// NestJS cho tới khi module auth thật sự được port (xem task-18-brief.md).
type Verifier struct {
	secret string
	rdb    *goredis.Client
}

// NewVerifier dựng Verifier dùng CÙNG JWT_SECRET và CÙNG Redis client (cùng
// DB index) với phần còn lại của service — xem redis.New.
func NewVerifier(cfg *config.Config, rdb *goredis.Client) *Verifier {
	return &Verifier{secret: cfg.JWTSecret, rdb: rdb}
}

// Middleware thay JwtAuthGuard.
//
// KHÁC BIỆT CÓ CHỦ ĐÍCH so với NestJS: NestJS đăng ký JwtAuthGuard làm
// APP_GUARD toàn cục rồi dùng @Public() để OPT-OUT từng route; Go gắn
// middleware này theo kiểu OPT-IN — route nào cần gọi Middleware() thì mới
// được bảo vệ. Đây là lựa chọn AN TOÀN HƠN cho pha strangler: quên gắn ở Go
// khiến route đó CHẶT HƠN (không ai vào được, lỗi lộ ra ngay bằng 401 hàng
// loạt khi test) chứ không lỏng hơn (lộ route đáng ra phải bảo vệ) như quên
// @Public() lại làm — quên đánh dấu bên NestJS vô tình làm route trở thành
// public. RỦI RO đánh đổi: vì không có một nguồn sự thật toàn cục duy nhất
// liệt kê "route nào cần auth" (NestJS có annotation ngay trên handler, dò
// được bằng cách đọc guard), Go phụ thuộc hoàn toàn vào người viết router
// nhớ gắn đúng — không có cơ chế nào tự động phát hiện một route MỚI quên
// gắn Middleware() (khác với NestJS: một route mới không có @Public() vẫn
// tự động được bảo vệ do guard toàn cục). Giảm thiểu rủi ro này cần một bài
// test cấp router liệt kê route công khai đã biết rồi assert mọi route khác
// đều có middleware — nằm ngoài phạm vi task này (chưa có route domain nào ở
// Go để mà kiểm).
func (v *Verifier) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := bearerToken(r)
			if raw == "" {
				httpx.WriteErr(w, http.StatusUnauthorized, "Unauthorized")
				return
			}
			user, err := v.parseAccessToken(raw)
			if err != nil {
				httpx.WriteErr(w, http.StatusUnauthorized, "Unauthorized")
				return
			}
			active, err := v.sessionActive(r.Context(), user.SID)
			if err != nil {
				httpx.WriteErr(w, http.StatusInternalServerError, "Internal server error")
				return
			}
			if !active {
				httpx.WriteErr(w, http.StatusUnauthorized, "Unauthorized")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, user)))
		})
	}
}

// CSRF thay CsrfGuard: double-submit cookie XSRF-TOKEN phải khớp header
// X-XSRF-TOKEN, constant-time, chỉ áp dụng cho method không an toàn. Vị trí
// của middleware này trong chain (SAU JwtAuth) do ADR-001 quyết định — xem
// docs/adr/001-thu-tu-middleware-chain.md, KHÔNG đổi vị trí ở đây mà không
// cập nhật ADR đó (đảo thứ tự đổi 401 thành 403 khi thiếu cả JWT lẫn CSRF).
func (v *Verifier) CSRF() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !csrfRequired(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			c, err := r.Cookie(CSRFCookieName)
			if err != nil || !csrfMatch(c.Value, r.Header.Get(CSRFHeaderName)) {
				httpx.WriteErr(w, http.StatusForbidden, "Invalid CSRF token")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// VerifyForTest lộ đường verify (parse + session) cho integration test xuyên
// backend. KHÔNG dùng trong đường xử lý request thật — request thật đi qua
// Middleware(), middleware này còn phải ghi User vào context và viết envelope
// lỗi đúng định dạng httpx khi từ chối, hai việc VerifyForTest không làm.
func (v *Verifier) VerifyForTest(ctx context.Context, raw string) (*User, error) {
	user, err := v.parseAccessToken(raw)
	if err != nil {
		return nil, err
	}
	active, err := v.sessionActive(ctx, user.SID)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, errBadToken
	}
	return user, nil
}
