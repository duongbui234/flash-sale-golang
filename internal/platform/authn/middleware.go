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
				// R-34: khớp nguyên văn jwt-auth.guard.ts:42. Message này hiếm khi
				// tới mắt người dùng thật (interceptors.ts:60-97 nuốt mọi 401 vào
				// luồng refresh-and-retry, không đọc msg) nhưng vẫn phải đúng —
				// không có gì đảm bảo mọi caller tương lai đều đi qua interceptor đó.
				httpx.WriteErr(w, http.StatusUnauthorized, "Token không tồn tại")
				return
			}
			user, err := v.parseAccessToken(raw)
			if err != nil {
				// R-34: khớp nguyên văn jwt-auth.guard.ts:47,51,78 — nhánh catch-all
				// dùng chung một message cho mọi lý do parse thất bại (sai chữ ký,
				// sai alg, hết hạn, sai tokenType, thiếu sid).
				httpx.WriteErr(w, http.StatusUnauthorized, "Token không hợp lệ")
				return
			}
			active, err := v.sessionActive(r.Context(), user.SID)
			if err != nil {
				httpx.WriteErr(w, http.StatusInternalServerError, "Internal server error")
				return
			}
			if !active {
				// R-34 (ghi chú, CHƯA sửa trong lượt này): NestJS phân biệt 2 message
				// ở đây — "Phiên đăng nhập đã bị thu hồi" khi session:{sid} vắng mặt
				// (jwt-auth.guard.ts:58) và "Token / Phiên đăng nhập đã bị thu hồi"
				// khi có trong blocklist (jwt-auth.guard.ts:64) — sessionActive() ở
				// đây trả về cùng một bool cho cả 2 case nên đã collapse thành 1
				// message, và message generic "Unauthorized" bên dưới không khớp
				// NGUYÊN VĂN với NestJS ở cả 2 case. Cả 2 message NestJS đều nằm
				// trên đường 401 mà interceptors.ts nuốt im lặng (không đọc msg),
				// nên việc tách case + sửa message chính xác bị hoãn sang task
				// golden-capture (cần bằng chứng sống phân biệt 2 case, không suy
				// luận) thay vì đoán một trong hai chuỗi ở đây — xem task-18-report.md.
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
				// R-34: khớp nguyên văn csrf.guard.ts:29. Khác với các message 401 ở
				// Middleware() (nuốt im lặng bởi interceptors.ts), message 403 này
				// LÀ user-visible — 6 call site FE render e.response?.data?.msg qua
				// toast.error cho mọi lỗi không phải 401.
				httpx.WriteErr(w, http.StatusForbidden, "CSRF token invalid or missing")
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
