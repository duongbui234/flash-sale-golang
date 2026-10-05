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
// (config). SP1 chưa có route nào dùng @RateLimit override nên chưa có tham số
// override theo route. now là đồng hồ tiêm (spec SP2 A34): đọc một lần mỗi
// request, ra mốc của pipeline; nil ⇒ clock.NowUTC.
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

// Middleware port canActivate của RateLimitGuard:
//   - Subject: authn.UserFrom có user thì user.ID, không thì httpx.ClientIP.
//     Route public không qua authn nên luôn dùng IP, giống jwt-auth.guard.ts:35
//     return trước khi gán req.user.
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
func (l *Limiter) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if l.rdb == nil || mirror.Is(ctx) {
				next.ServeHTTP(w, r)
				return
			}

			subject := httpx.ClientIP(r)
			if u, ok := authn.UserFrom(ctx); ok {
				subject = u.ID
			}
			path := r.URL.EscapedPath()
			key := appredis.Keys.RateLimit(subject, path)

			nowMs := l.now().UnixMilli()
			windowStart := nowMs - l.window.Milliseconds()
			member := strconv.FormatInt(nowMs, 10) + "-" + hauToNgauNhien()

			pipe := l.rdb.Pipeline()
			pipe.ZRemRangeByScore(ctx, key, "0", strconv.FormatInt(windowStart, 10))
			card := pipe.ZCard(ctx, key)
			pipe.ZAdd(ctx, key, goredis.Z{Score: float64(nowMs), Member: member})
			pipe.Expire(ctx, key, time.Duration(windowSec(l.window)+1)*time.Second)
			if _, err := pipe.Exec(ctx); err != nil {
				l.logger.WarnContext(ctx, "rate limit: Redis lỗi, cho qua (fail-open)",
					slog.String("path", path), slog.Any("error", err))
			}

			count := card.Val()
			if card.Err() != nil {
				count = 0 // results[1][1] ?? 0
			}
			if count >= int64(l.max) {
				httpx.WriteErr(w, http.StatusTooManyRequests, Message(l.window))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
