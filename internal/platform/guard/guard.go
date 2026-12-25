// Package guard gom chồng guard theo route (spec SP1 §7.4, SP2 §5.1 bước 7),
// đúng thứ tự ADR-001 (docs/adr/001-thu-tu-middleware-chain.md, đo bằng
// probe P1): năm APP_GUARD toàn cục JwtAuth → RateLimit → TokenBucket →
// FeatureFlag → Csrf, rồi tới guard cục bộ (@UseGuards cấp class, rồi cấp
// method), chạy SAU cả năm guard toàn cục — log [GUARD-ORDER-PROBE] của
// ADR-001 thấy JwtAuthGuard chạy lần nữa sau CsrfGuard ở route có
// @UseGuards(JwtAuthGuard, …) (spec SP2 A35, KS2 M4 §1.5). Hệ quả, ở mọi
// route:
//   - thiếu hay sai JWT ⇒ 401 trước 429 và trước 403 CSRF, không ZADD;
//   - 429 của RateLimit đứng trước 403 CSRF, và request bị 403 CSRF đã ZADD;
//   - 403 CSRF thắng mọi lỗi của guard cục bộ (lượt JWT thứ hai; Policies).
//
// Thứ tự năm APP_GUARD là hằng ThuTuToanCuc; test hợp đồng route↔guard của
// cmd/api so nó với nest-app-guards.json chụp từ dist (spec SP2 §13.1 M5).
//
// Go gắn guard theo route, không toàn cục. Bảy bộ, mỗi bộ ứng với một cách
// khai của Nest:
//   - Public(): @Public() — RateLimit mặc định.
//   - PublicTB(tên): @Public() @TokenBucket({name}) — RateLimit → TokenBucket.
//   - PublicRL(max, window): @Public() @CsrfExempt() @RateLimit({max,
//     windowMs}) — RateLimit với ngưỡng của route.
//   - PublicRLTB(max, window, tên): @Public() @CsrfExempt() @RateLimit({max,
//     windowMs}) @TokenBucket({name}) — RateLimit với ngưỡng của route →
//     TokenBucket.
//   - Protected(): route đọc cần JWT — JWT → RateLimit.
//   - ProtectedCSRF(bước…): route ghi cần JWT — JWT → RateLimit → CSRF →
//     guard cục bộ. Bước cục bộ: JWTLai() (@UseGuards(JwtAuthGuard)); 2c:
//     Perm(ps…) (PoliciesGuard + @RequirePermissions(ps…), perm.go), luôn
//     sau JWTLai.
//   - ProtectedCSRFTB(tên, bước…): như ProtectedCSRF, thêm @TokenBucket({name})
//     giữa RateLimit và CSRF.
//
// TokenBucket chỉ có ở route khai @TokenBucket; FeatureFlag là no-op ở mọi
// route của Nest (ADR-001: chưa route nào dùng @FeatureFlag) nên chưa có
// bước. Route ghi nào sau này cần chúng thì thêm bước đúng vị trí: sau
// RateLimit, trước CSRF.
//
// Trước mọi guard là middleware.DecodePathParams (spec SP1 §11.4): Express
// decode param và loại param rỗng ngay lúc khớp route, trước APP_GUARD — nên
// param rỗng ra 404, không 401, không ZADD. Mọi bộ trên đều có bước này. Việc
// bọc là QUY ƯỚC, máy ép một phần:
//   - router_test luật (b) buộc route ngoài publicRoutes trả 401 khi thiếu
//     token (tức phải qua Protected() hay ProtectedCSRF());
//   - csrf_router_test luật (c) (spec SP2 §3.4) buộc route có method khác
//     GET/HEAD và không thuộc csrfMienGo trả 403 CSRF khi có JWT hợp lệ mà
//     thiếu cặp CSRF (tức phải qua ProtectedCSRF()); luật (d) buộc csrfMienGo
//     ⊆ danh sách @CsrfExempt() của Nest.
//
// Một route public mount trần (`r.Get` không qua Public()) vẫn qua mọi test
// chung — và mất cả DecodePathParams lẫn RateLimit. Bốn route có param của
// 1b.1 được TestRouter_*_KhopRouteVaParam khoá riêng (param rỗng ⇒ 404).
//
// Mỗi route trong Mount phải bọc bằng ĐÚNG MỘT bộ trên. NestJS áp
// JwtAuthGuard, RateLimitGuard, TokenBucketGuard (no-op khi route không có
// @TokenBucket) và CsrfGuard (no-op với GET/HEAD/OPTIONS và route
// @CsrfExempt) làm APP_GUARD toàn cục (app.module.ts:133-134,
// throttler.module.ts:16, csrf.module.ts:8); Go gắn theo route, nên 404 do
// không khớp route không đi qua guard và không ZADD — giống Nest
// (routes-resolver.js:72-82).
package guard

import (
	"context"
	"net/http"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// ThuTuToanCuc: thứ tự năm APP_GUARD của Nest (app.module.ts:133-134,
// throttler.module.ts:16, feature-flags.module.ts:21, csrf.module.ts:8;
// ADR-001, đo bằng DependenciesScanner trên dist: spec SP2 §13 Node offline
// mục 4) — nguồn của comment đầu package và của thứ tự trong ProtectedCSRF.
var ThuTuToanCuc = [5]string{"JwtAuthGuard", "RateLimitGuard", "TokenBucketGuard", "FeatureFlagGuard", "CsrfGuard"}

type Set struct {
	Verifier *authn.Verifier
	Limiter  *ratelimit.Limiter
	TB       *ratelimit.TokenBucket
	Quyen    authz.Checker // 2c: PoliciesGuard (bước Perm)
	Chu      authz.KiemChu // 3e: OwnershipGuard (bước Ownership)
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

// PublicTB cho route @Public() có @TokenBucket({ name }) (spec SP1 §13.2):
// DecodePathParams → RateLimit → TokenBucket(name) → handler, đúng ADR-001
// (RateLimitGuard chạy trước TokenBucketGuard; KS1d Nn TB-3). Validation
// chạy trong handler nên 400 vẫn tiêu token và có header X-RateLimit-*; 400
// decode, 404 và 429 của RateLimit không tới TokenBucket nên không có. Như
// Public(), không chạy authn: subject luôn là IP.
func (s Set) PublicTB(name string) func(http.Handler) http.Handler {
	rl := s.Limiter.Middleware()
	tb := s.TB.Middleware(name)
	return func(next http.Handler) http.Handler {
		return middleware.DecodePathParams(rl(tb(next)))
	}
}

// PublicRL cho route @Public() @CsrfExempt() có @RateLimit({ max, windowMs })
// (spec SP2 §5.4, §6.4; refresh: 20/60 s): DecodePathParams →
// Limiter.Voi(max, window) → handler. Không JWT (kể cả request có Bearer:
// subject luôn là IP, như Public()), không CSRF (@CsrfExempt; luật (d) của
// csrf_router_test buộc route Go miễn CSRF phải là route Nest miễn), không
// TokenBucket, không header X-RateLimit-*. 429 mang số giây của window.
func (s Set) PublicRL(max int, window time.Duration) func(http.Handler) http.Handler {
	rl := s.Limiter.Voi(max, window)
	return func(next http.Handler) http.Handler {
		return middleware.DecodePathParams(rl(next))
	}
}

// PublicRLTB cho route @Public() @CsrfExempt() @RateLimit({ max, windowMs })
// @TokenBucket({ name }) (spec SP2 §12.1 M3; login: 5/60 s, bucket "login",
// auth.controller.ts:60-64): DecodePathParams → Limiter.Voi(max, window) →
// TB.Middleware(ten) → handler. Không JWT (kể cả request có Bearer: subject
// luôn là IP, như Public()), không CSRF (@CsrfExempt). RateLimit chạy trước
// TokenBucket (ADR-001, như PublicTB): 429 của RateLimit không tới
// TokenBucket — không EVALSHA, không X-RateLimit-*; 400, 401, 500 của handler
// có X-RateLimit-* vì TokenBucket gắn header trước khi gọi next. RateLimit
// đếm cả request 400 nên với ngưỡng mặc định TokenBucket gần như không bao
// giờ chặn trước (NB-043). ten phải có trong TokenBucketConfig, không thì
// panic lúc dựng route (như PublicTB).
func (s Set) PublicRLTB(max int, window time.Duration, ten string) func(http.Handler) http.Handler {
	rl := s.Limiter.Voi(max, window)
	tb := s.TB.Middleware(ten)
	return func(next http.Handler) http.Handler {
		return middleware.DecodePathParams(rl(tb(next)))
	}
}

// Protected: DecodePathParams ngoài cùng, rồi authn, RateLimit trong cùng.
// Request bị 401 không bao giờ tới Limiter nên không ZADD; request qua authn
// thì Limiter thấy user và dùng user.ID làm subject. Không có CSRF: chỉ dùng
// cho route đọc (GET); route ghi dùng ProtectedCSRF().
func (s Set) Protected() func(http.Handler) http.Handler {
	jwt := s.Verifier.Middleware()
	rl := s.Limiter.Middleware()
	return func(next http.Handler) http.Handler {
		return middleware.DecodePathParams(jwt(rl(next)))
	}
}

// Buoc là một guard cục bộ — @UseGuards cấp class hay method của Nest — chạy
// SAU năm guard toàn cục (ADR-001), tức sau CSRF trong ProtectedCSRF. Nhận
// Set để dùng chính Verifier, Limiter, TB, Quyen của bộ guard. ProtectedCSRF
// gọi mỗi Buoc MỘT lần, lúc dựng route. Hai bước: JWTLai() và Perm(ps…)
// (PoliciesGuard, perm.go).
type Buoc func(s Set) func(http.Handler) http.Handler

// JWTLai là JwtAuthGuard cục bộ (@UseGuards(JwtAuthGuard) của logout,
// auth.controller.ts:96; anonymize ở 2c): chạy lại s.Verifier.Middleware()
// sau CSRF (spec SP2 A35, AZ-C1). Lượt hai đọc lại session:<sid> rồi
// blocklist:sid:<sid> — vết lệnh có 2× GET mỗi key — và có thể từ chối khi
// phiên bị xoá hay bị blocklist giữa hai lượt (401 như lượt một, sau ZADD).
// User trong context là của lượt hai.
func JWTLai() Buoc {
	return func(s Set) func(http.Handler) http.Handler {
		return s.Verifier.Middleware()
	}
}

// ProtectedCSRF cho route ghi không @Public(), không @CsrfExempt() (spec SP2
// §5.5; logout: ProtectedCSRF(JWTLai())): DecodePathParams →
// Verifier.Middleware → Limiter.Middleware (ngưỡng mặc định, subject uid) →
// Verifier.CSRF → buoc[0] → … → handler. CSRF chỉ kiểm method khác
// GET/HEAD/OPTIONS (csrf.guard.ts:8); thiếu hay lệch cặp CSRF ⇒ 403
// `CSRF token invalid or missing` sau ZADD, guard cục bộ không chạy.
func (s Set) ProtectedCSRF(buoc ...Buoc) func(http.Handler) http.Handler {
	return s.chuoiGhi(s.Limiter.Middleware(), buoc)
}

// chuoiGhi: DecodePathParams → JWT → han (các bước giới hạn lượt) → CSRF →
// buoc[0] → … → handler.
func (s Set) chuoiGhi(han func(http.Handler) http.Handler, buoc []Buoc) func(http.Handler) http.Handler {
	jwt := s.Verifier.Middleware()
	csrf := s.Verifier.CSRF()
	cucBo := make([]func(http.Handler) http.Handler, len(buoc))
	for i, b := range buoc {
		cucBo[i] = b(s)
	}
	return func(next http.Handler) http.Handler {
		h := next
		for i := len(cucBo) - 1; i >= 0; i-- {
			h = cucBo[i](h)
		}
		return middleware.DecodePathParams(jwt(han(csrf(h))))
	}
}

// KhongHuyCtx thay ctx của request bằng context.WithoutCancel(r.Context())
// TRƯỚC chuỗi guard (spec SP2 A37; dời từ iam/auth để route ghi SP3 dùng
// chung — plan sp3a Task 7). Nest không huỷ guard hay handler khi client ngắt:
// RateLimit vẫn ZADD, JwtAuthGuard vẫn đọc phiên, transaction đã mở vẫn chạy
// xong. Giá trị của ctx (correlation id, user, logger) giữ nguyên; chỉ bỏ tín
// hiệu huỷ và deadline.
func KhongHuyCtx(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithoutCancel(r.Context())))
	})
}

// ProtectedCSRFRL là ProtectedCSRF cho route ghi có @RateLimit({ max,
// windowMs }) (lát 3g: POST /reviews 3/giờ, POST /reviews/:id/reports
// 5/ngày, POST /reviews/:id/votes 30/phút): như ProtectedCSRF nhưng bước
// RateLimit dùng Limiter.Voi(max, window) — cùng key, subject là user.ID vì
// chạy sau authn; 429 mang số giây của window. RateLimitGuard của Nest đọc
// ngưỡng từ metadata của route bằng getAllAndOverride (rate-limit.guard.ts:
// 31-37), không đổi vị trí trong chuỗi APP_GUARD.
func (s Set) ProtectedCSRFRL(max int, window time.Duration, buoc ...Buoc) func(http.Handler) http.Handler {
	return s.chuoiGhi(s.Limiter.Voi(max, window), buoc)
}

// ProtectedCSRFTB là ProtectedCSRF cho route ghi có @TokenBucket({ name: ten })
// (SP4b lát 3: POST /checkout): RateLimit mặc định → TokenBucket(ten) → CSRF, đúng
// thứ tự ThuTuToanCuc. Vì vậy request thiếu CSRF vẫn tiêu một token, và 429 của
// bucket đứng trước 403 CSRF. ten phải có trong TokenBucketConfig, không thì
// panic lúc dựng route (như PublicTB).
func (s Set) ProtectedCSRFTB(ten string, buoc ...Buoc) func(http.Handler) http.Handler {
	rl, tb := s.Limiter.Middleware(), s.TB.Middleware(ten)
	return s.chuoiGhi(func(next http.Handler) http.Handler { return rl(tb(next)) }, buoc)
}
