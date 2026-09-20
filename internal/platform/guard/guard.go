// Package guard gom chồng guard theo route (spec SP1 §7.4), đúng thứ tự
// ADR-001: JWT → RateLimit → (TokenBucket, FeatureFlag, CSRF: thêm ở lát hoặc
// SP sau).
//
// Trước mọi guard là middleware.DecodePathParams (spec SP1 §11.4): Express
// decode param và loại param rỗng ngay lúc khớp route, trước APP_GUARD — nên
// param rỗng ra 404, không 401, không ZADD. Route nào bọc Public() hoặc
// Protected() thì có bước này. Việc bọc là QUY ƯỚC, máy ép chỉ một phần:
// router_test luật (b) buộc route ngoài publicRoutes trả 401 khi thiếu token
// (tức phải qua Protected()), nhưng một route public mount trần (`r.Get` không
// qua Public()) vẫn qua mọi test chung — và mất cả DecodePathParams lẫn
// RateLimit. Bốn route có param của 1b.1 được TestRouter_*_KhopRouteVaParam
// khoá riêng (param rỗng ⇒ 404).
//
// Mỗi route trong Mount phải bọc bằng ĐÚNG MỘT trong hai: Public() hoặc
// Protected(). NestJS áp JwtAuthGuard và RateLimitGuard làm APP_GUARD toàn cục
// (app.module.ts:133-134); Go gắn theo route, nên 404 do không khớp route
// không đi qua guard và không ZADD — giống Nest (routes-resolver.js:72-82).
package guard

import (
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

type Set struct {
	Verifier *authn.Verifier
	Limiter  *ratelimit.Limiter
}

// Public cho route @Public() của Nest: DecodePathParams rồi chỉ RateLimit.
// JwtAuthGuard của Nest return true trước khi gán req.user
// (jwt-auth.guard.ts:35), nên subject rate limit của route public luôn là IP —
// Go không chạy authn ở đây là đúng điều đó.
func (s Set) Public() func(http.Handler) http.Handler {
	rl := s.Limiter.Middleware()
	return func(next http.Handler) http.Handler {
		return middleware.DecodePathParams(rl(next))
	}
}

// Protected: DecodePathParams ngoài cùng, rồi authn, RateLimit trong cùng.
// Request bị 401 không bao giờ tới Limiter nên không ZADD; request qua authn
// thì Limiter thấy user và dùng user.ID làm subject.
func (s Set) Protected() func(http.Handler) http.Handler {
	jwt := s.Verifier.Middleware()
	rl := s.Limiter.Middleware()
	return func(next http.Handler) http.Handler {
		return middleware.DecodePathParams(jwt(rl(next)))
	}
}
