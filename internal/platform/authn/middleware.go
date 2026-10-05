// internal/platform/authn/middleware.go
package authn

import (
	"context"
	"net/http"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Verifier thay JwtAuthGuard + CsrfGuard của NestJS phía Go. Nó chỉ VERIFY —
// việc PHÁT HÀNH token (/auth/login, /auth/refresh, /auth/logout) ở lại
// NestJS cho tới khi module auth thật sự được port (xem task-18-brief.md).
type Verifier struct {
	secret string
	rdb    *goredis.Client
	now    func() time.Time // đồng hồ so exp/nbf; nil (Verifier dựng tay trong test) ⇒ clock.NowUTC
}

// NewVerifier dựng Verifier dùng CÙNG JWT_SECRET và CÙNG Redis client (cùng
// DB index) với phần còn lại của service — xem redis.New. now là đồng hồ tiêm
// (routerDeps.Now, spec SP2 A34): parser dùng jwt.WithTimeFunc(now); nil ⇒
// clock.NowUTC.
func NewVerifier(cfg *config.Config, rdb *goredis.Client, now func() time.Time) *Verifier {
	if now == nil {
		now = clock.NowUTC
	}
	return &Verifier{secret: cfg.JWTSecret, rdb: rdb, now: now}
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
			state, err := v.checkSession(r.Context(), user.SID)
			if err != nil {
				httpx.WriteErr(w, http.StatusInternalServerError, "Internal server error")
				return
			}
			switch state {
			case sessionMissing:
				// R-34 ĐÃ ĐÓNG bởi Task 20 (golden capture) — bằng chứng sống, không
				// suy luận: login → logout thật qua NestJS (tự DEL session:{sid} +
				// SET blocklist:sid:{sid}) → replay access token cũ vào GET
				// /api/v1/cart → 401 "Phiên đăng nhập đã bị thu hồi", khớp nguyên
				// văn jwt-auth.guard.ts:58. Xem
				// test/golden/responses/authn-401-session-revoked.json. Cùng nhánh
				// với session:{sid} = "" (session.go; golden
				// authn-401-session-rong, SP2 lát 2a.0).
				httpx.WriteErr(w, http.StatusUnauthorized, "Phiên đăng nhập đã bị thu hồi")
				return
			case sessionBlocklisted:
				// R-34 ĐÃ ĐÓNG ở SP2 lát 2a.0 (spec SP2 A19), bằng chứng sống thay
				// cho suy luận cũ của Task 20 ("không luồng thật nào tạo ra phiên
				// còn mà blocklist có" — SAI). Hai refresh đồng thời cùng cookie:
				// bên thua chạy revokeSession (DEL session + SET blocklist 900 s)
				// TRƯỚC khi bên thắng SET session:{sid} lại, để lại "phiên ma" —
				// phiên còn kèm blocklist (KS2 Mảng 2 §0 ý 3–4, L5: 9/9 lần khi
				// request thua tới trễ ≤ 5,5 ms). Trên trạng thái đó Nest trả
				// nguyên văn jwt-auth.guard.ts:64 cho GET /api/v1/products,
				// /products/:idOrSlug, /notifications/unread-count và POST
				// /auth/logout (PT-C4); Go từng trả placeholder ở hai route
				// products đã cắt. Golden test/golden/responses/
				// authn-401-blocklisted.json (probe authn-blocklist: JwtAuthGuard
				// thật của dist trên đúng trạng thái này).
				httpx.WriteErr(w, http.StatusUnauthorized, "Token / Phiên đăng nhập đã bị thu hồi")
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
	state, err := v.checkSession(ctx, user.SID)
	if err != nil {
		return nil, err
	}
	if state != sessionOK {
		return nil, errBadToken
	}
	return user, nil
}
