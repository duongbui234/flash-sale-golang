// Package ratelimit port nguyên RateLimitGuard của NestJS
// (common/guards/rate-limit.guard.ts), spec SP1 §7.3.
//
// Hai backend dùng CHUNG key trên CHUNG Redis trong cửa sổ strangler, nên key,
// lệnh và quyết định phải khớp từng chi tiết: lệch một ký tự trong key là hai
// bên đếm hai bucket khác nhau; lệch thứ tự ZCARD/ZADD là lệch ngưỡng 429.
package ratelimit

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// Limiter là sliding window trên Redis sorted set, một ZSET cho mỗi
// (subject, path).
type Limiter struct {
	rdb    *goredis.Client
	max    int
	window time.Duration
	logger *slog.Logger
	now    func() time.Time // đồng hồ tiêm (routerDeps.Now); mặc định clock.NowUTC
}

// New dựng Limiter. max/window lấy từ RATE_LIMIT_MAX/RATE_LIMIT_WINDOW_MS
// (config): ngưỡng mặc định của Middleware(). Route có @RateLimit({max,
// windowMs}) dùng Voi(max, window) trên CÙNG Limiter (spec SP2 §6.4). now là
// đồng hồ tiêm (spec SP2 A34): đọc một lần mỗi request, ra mốc của pipeline;
// nil ⇒ clock.NowUTC.
func New(rdb *goredis.Client, max int, window time.Duration, logger *slog.Logger, now func() time.Time) *Limiter {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = clock.NowUTC
	}
	return &Limiter{rdb: rdb, max: max, window: window, logger: logger, now: now}
}

// windowSec = Math.ceil(windowMs / 1000) (rate-limit.guard.ts:37).
func windowSec(window time.Duration) int64 {
	ms := window.Milliseconds()
	sec := ms / 1000
	if ms%1000 > 0 {
		sec++
	}
	return sec
}

// Message khớp nguyên văn thông báo 429 của rate-limit.guard.ts:57.
func Message(window time.Duration) string {
	return fmt.Sprintf("Quá nhiều request. Vui lòng thử lại sau %d giây.", windowSec(window))
}

const base36 = "0123456789abcdefghijklmnopqrstuvwxyz"

// hauToNgauNhien thay `Math.random().toString(36).slice(2, 8)`: 6 ký tự
// base36 để member ZSET không trùng khi hai request cùng mili giây. (Bản JS
// hiếm khi ra ít hơn 6 ký tự; member chỉ cần duy nhất, không ai đọc nó.)
func hauToNgauNhien() string {
	var b [6]byte
	for i := range b {
		b[i] = base36[rand.IntN(len(base36))]
	}
	return string(b[:])
}

// Middleware là RateLimitGuard với ngưỡng mặc định của config
// (RATE_LIMIT_MAX, RATE_LIMIT_WINDOW_MS): Voi(l.max, l.window). Route không
// khai @RateLimit dùng nó (Public, PublicTB, Protected, ProtectedCSRF của
// platform/guard).
func (l *Limiter) Middleware() func(http.Handler) http.Handler {
	return l.Voi(l.max, l.window)
}

// Voi port canActivate của RateLimitGuard với ngưỡng max trong cửa sổ window
// của route: `perEndpoint?.max`, `perEndpoint?.windowMs` của @RateLimit({max,
// windowMs}) (rate-limit.guard.ts:31-37; spec SP2 §6.4: refresh 20/60 s,
// register 10/60 s, login 5/60 s). Không đổi l: một Limiter phục vụ mọi
// route, mỗi route một ngưỡng. Ngưỡng chỉ quyết định so ZCARD, mốc
// ZREMRANGEBYSCORE, EXPIRE và số giây của message 429; key không mang ngưỡng.
//   - Subject: authn.UserFrom có user thì user.ID, không thì req.ip của Node:
//     httpx.ClientIP đọc theo latin1 (httpx.ChuoiHeaderNode; spec SP2 §12.1
//     M2): Node đọc byte header theo latin1 rồi ioredis ghi key bằng UTF-8,
//     nên byte E9 của XFF thành C3 A9 trong key. Route public không qua authn
//     nên luôn dùng IP, giống jwt-auth.guard.ts:35 return trước khi gán
//     req.user.
//   - Key: redis.Keys.RateLimit(subject, r.URL.EscapedPath()) — req.path thô
//     của Express. middleware.RoutePath không đổi r.URL nên "/x/" có key riêng.
//   - MỘT pipeline (không MULTI, như ioredis pipeline()): ZREMRANGEBYSCORE key
//     0 now-window → ZCARD → ZADD now "<now>-<6 ký tự>" → EXPIRE
//     ceil(window/1000)+1. Quyết định theo ZCARD đọc TRƯỚC ZADD, nên request
//     bị 429 vẫn được ghi.
//
// Các nhánh cho qua:
//   - mirror.Is: return ngay, không chạm Redis (spec §4.4);
//   - rdb nil: chỉ khi test dựng router không hạ tầng; không log;
//   - Redis lỗi: log warn rồi quyết định với ZCARD = 0, khớp ioredis
//     `results[1][1] ?? 0` (khảo sát KS-R1) — tức fail-open.
func (l *Limiter) Voi(max int, window time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if l.rdb == nil || mirror.Is(ctx) {
				next.ServeHTTP(w, r)
				return
			}

			subject := httpx.ChuoiHeaderNode(httpx.ClientIP(r))
			if u, ok := authn.UserFrom(ctx); ok {
				subject = u.ID
			}
			path := r.URL.EscapedPath()
			key := appredis.Keys.RateLimit(subject, path)

			nowMs := l.now().UnixMilli()
			windowStart := nowMs - window.Milliseconds()
			member := strconv.FormatInt(nowMs, 10) + "-" + hauToNgauNhien()

			pipe := l.rdb.Pipeline()
			pipe.ZRemRangeByScore(ctx, key, "0", strconv.FormatInt(windowStart, 10))
			card := pipe.ZCard(ctx, key)
			pipe.ZAdd(ctx, key, goredis.Z{Score: float64(nowMs), Member: member})
			pipe.Expire(ctx, key, time.Duration(windowSec(window)+1)*time.Second)
			if _, err := pipe.Exec(ctx); err != nil {
				l.logger.WarnContext(ctx, "rate limit: Redis lỗi, cho qua (fail-open)",
					slog.String("path", path), slog.Any("error", err))
			}

			count := card.Val()
			if card.Err() != nil {
				count = 0 // results[1][1] ?? 0
			}
			if count >= int64(max) {
				httpx.WriteErr(w, r, http.StatusTooManyRequests, Message(window))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
