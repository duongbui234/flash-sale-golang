package ratelimit

// TokenBucket port nguyên TokenBucketGuard + TokenBucketRedisStore của
// NestJS (throttler/token-bucket.guard.ts, throttler/token-bucket-redis.store.ts),
// spec SP1 §13.2 (S44, S52).
//
// Hai backend dùng CHUNG key tb:<tên>:<subject> trên CHUNG Redis và chạy
// CÙNG một file Lua (chép từng byte, cùng SHA1 mà Nest đã SCRIPT LOAD): sau
// khi cắt route, state Go ghi là state Nest đọc và ngược lại, nên rollback
// liền mạch (KS1d Nn §2.7).

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// luaTokenBucket là throttler/token-bucket.lua của Nest, chép TỪNG BYTE. Sửa
// một byte là hai backend chạy hai script khác nhau trên cùng key; test khoá
// SHA1 (ShaLuaTokenBucket).
//
//go:embed token_bucket.lua
var luaTokenBucket string

// ShaLuaTokenBucket là SHA1 của luaTokenBucket, trùng SHA mà Nest đã SCRIPT
// LOAD trên Redis dev (SCRIPT EXISTS = 1; KS1d Nn TB-4).
const ShaLuaTokenBucket = "aaf85aa75566f0f94d53665f884e56bb96504181"

// scriptTokenBucket.Run gọi EVALSHA theo SHA tính sẵn; gặp NOSCRIPT thì EVAL
// (Redis nạp luôn script vào cache). Nest gặp NOSCRIPT thì SCRIPT LOAD rồi
// EVALSHA lại (token-bucket-redis.store.ts:42-55): cùng kết quả.
var scriptTokenBucket = goredis.NewScript(luaTokenBucket)

// HanMuc là một tier (RouteLimit) của Nest: Capacity token, nạp Rate token
// mỗi giây.
type HanMuc struct {
	Capacity float64
	Rate     float64
}

// Bucket là RouteConfig của một tên bucket (throttler.config.ts:5-8). Auth
// nil nghĩa là không có tier auth riêng: dùng Anon.
type Bucket struct {
	Anon HanMuc
	Auth *HanMuc
}

// TokenBucketConfig là throttlerConfig của Nest, thu về các bucket Go dùng.
type TokenBucketConfig struct {
	FailOpen bool
	Buckets  map[string]Bucket
}

// CauHinhTokenBucket dựng năm bucket từ config (throttler.config.ts:27-45):
// search có tier auth riêng; suggest, popular và checkout có hai tier cùng một
// cặp env nên chỉ cần Anon; login (spec SP2 §6.3, §12.1 M2) chỉ khai anon ở Nest và
// route login là @Public (không req.user), nên key luôn tb:login:<ip>.
func CauHinhTokenBucket(c *config.Config) TokenBucketConfig {
	return TokenBucketConfig{
		FailOpen: c.ThrottlerFailOpen,
		Buckets: map[string]Bucket{
			"search": {
				Anon: HanMuc{Capacity: c.ThrottlerSearchAnonCap, Rate: c.ThrottlerSearchAnonRate},
				Auth: &HanMuc{Capacity: c.ThrottlerSearchAuthCap, Rate: c.ThrottlerSearchAuthRate},
			},
			"suggest":  {Anon: HanMuc{Capacity: c.ThrottlerSuggestCap, Rate: c.ThrottlerSuggestRate}},
			"popular":  {Anon: HanMuc{Capacity: c.ThrottlerPopularCap, Rate: c.ThrottlerPopularRate}},
			"login":    {Anon: HanMuc{Capacity: c.ThrottlerLoginCap, Rate: c.ThrottlerLoginRate}},
			"checkout": {Anon: HanMuc{Capacity: c.ThrottlerCheckoutCap, Rate: c.ThrottlerCheckoutRate}},
		},
	}
}

// TokenBucket: một instance cho mọi route (guard.Set.TB), mỗi route chọn
// bucket bằng tên qua Middleware(name).
type TokenBucket struct {
	rdb      *goredis.Client
	failOpen bool
	buckets  map[string]Bucket
	logger   *slog.Logger
	now      func() time.Time // đồng hồ tiêm (routerDeps.Now); mặc định clock.NowUTC
}

// NewTokenBucket dựng TokenBucket. rdb nil chỉ khi test dựng router không hạ
// tầng: mọi request cho qua, không header. now là đồng hồ tiêm (spec SP2
// A34): lần đọc thứ nhất vào ARGV của Lua, lần thứ hai vào X-RateLimit-Reset;
// nil ⇒ clock.NowUTC.
func NewTokenBucket(rdb *goredis.Client, cfg TokenBucketConfig, logger *slog.Logger, now func() time.Time) *TokenBucket {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = clock.NowUTC
	}
	return &TokenBucket{rdb: rdb, failOpen: cfg.FailOpen, buckets: cfg.Buckets, logger: logger, now: now}
}

// MessageTokenBucket khớp nguyên văn ThrottlerException
// (throttler.exceptions.ts:11): số giây là Math.ceil(resetMs / 1000).
func MessageTokenBucket(name string, resetMs int64) string {
	return fmt.Sprintf("Rate limit exceeded for '%s'. Retry after %ds.", name, chiaTran(resetMs, 1000))
}

// chiaTran = Math.ceil(a / b) với b > 0.
func chiaTran(a, b int64) int64 {
	q := a / b
	if a%b != 0 && a > 0 {
		q++
	}
	return q
}

// soJS in số như String(number) của JS. Joi của Nest giữ rate >= 0.001
// (THROTTLER_LOGIN_RATE; các bucket khác >= 0.01) và capacity trong [1,
// 2^53−1] (config.docSoJoi), tức trong [1e-6, 1e21): ở đó dạng 'f' ngắn nhất
// của Go trùng Number.prototype.toString ("60", "1", "0.5", "0.083",
// "0.001").
func soJS(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// loiRedisChoQua: đúng ba chuỗi con của token-bucket-redis.store.ts:60, so
// PHÂN BIỆT hoa thường trên chữ lỗi (S52). KHÔNG map ngữ nghĩa lỗi go-redis:
// go-redis báo "connect: connection refused" (chữ thường) nên ra 500 — khớp
// Nest, nơi ioredis có offline queue và Redis sập cho MaxRetriesPerRequestError
// ⇒ 500 (KS1d Nn §2.6, TB-5; NB-025). Map ngữ nghĩa thì Go trả 200 đúng lúc
// Nest trả 500.
func loiRedisChoQua(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "ECONNREFUSED") ||
		strings.Contains(msg, "Connection is closed") ||
		strings.Contains(msg, "READONLY")
}

// ketQuaTieu là ConsumeResult của store.
type ketQuaTieu struct {
	choQua  bool
	conLai  int64 // math.floor(tokens) sau khi trừ; có thể âm nếu hash bị ghi tay
	resetMs int64
}

// tieu port consume() (token-bucket-redis.store.ts:36-64): KEYS = [key],
// ARGV = String(capacity), String(rate), String(cost = 1), String(Date.now()).
// Chạy dưới context.WithoutCancel: Node không theo dõi client ngắt, Lua của
// Nest luôn chạy xong và tiêu token (S53).
func (tb *TokenBucket) tieu(ctx context.Context, key string, han HanMuc) (ketQuaTieu, error) {
	args := []any{soJS(han.Capacity), soJS(han.Rate), "1", strconv.FormatInt(tb.now().UnixMilli(), 10)}
	v, err := scriptTokenBucket.Run(context.WithoutCancel(ctx), tb.rdb, []string{key}, args...).Int64Slice()
	if err != nil {
		return ketQuaTieu{}, err
	}
	if len(v) != 3 {
		return ketQuaTieu{}, fmt.Errorf("lua token bucket trả %d phần tử, muốn 3", len(v))
	}
	return ketQuaTieu{choQua: v[0] == 1, conLai: v[1], resetMs: v[2]}, nil
}

// Middleware port canActivate của TokenBucketGuard cho bucket name:
//   - mirror.Is (S3) hay rdb nil: gọi thẳng next — không chạm Redis, không
//     header.
//   - Subject: authn.UserFrom có user thì user.ID, không thì req.ip của Node
//     (token-bucket.guard.ts:38-39): httpx.ClientIP đọc theo latin1
//     (httpx.ChuoiHeaderNode, như Limiter; spec SP2 §12.1 M2). Route public
//     không qua authn nên luôn là IP, kể cả khi có Bearer rác. Tier: có user
//     và bucket có Auth thì Auth, không thì Anon (pickTier, :66-83). Key
//     không chứa path: HEAD, "/" cuối và biến thể hoa thường dùng chung một
//     bucket.
//   - Header (attachHeaders, :85-93) gắn TRƯỚC khi quyết định, nên có trên
//     200, 400/500 của handler và 429 này. Ghi thẳng vào map để giữ đúng chữ
//     X-RateLimit-* (Header().Set canonical hoá thành X-Ratelimit-*).
//     X-RateLimit-Reset đọc đồng hồ LẦN HAI, sau Lua, như Date.now() của Nest.
//   - Bị từ chối: 429 MessageTokenBucket, log warn throttler_deny.
//   - Redis lỗi: failOpen và chữ lỗi chứa đúng một trong ba chuỗi
//     (loiRedisChoQua) thì log warn throttler_fail_open rồi cho qua, không
//     header; còn lại 500 qua httpx.Fail (S52).
//
// name phải có trong TokenBucketConfig, không thì panic lúc dựng route. Nest
// với tên lạ thì cho qua im lặng (pickTier trả undefined); Go gắn route
// tường minh nên tên lạ là lỗi lập trình.
func (tb *TokenBucket) Middleware(name string) func(http.Handler) http.Handler {
	b, ok := tb.buckets[name]
	if !ok {
		panic(fmt.Sprintf("ratelimit: bucket %q chưa khai trong TokenBucketConfig", name))
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if tb.rdb == nil || mirror.Is(ctx) {
				next.ServeHTTP(w, r)
				return
			}

			subject, han := httpx.ChuoiHeaderNode(httpx.ClientIP(r)), b.Anon
			if u, ok := authn.UserFrom(ctx); ok {
				subject = u.ID
				if u.ID != "" && b.Auth != nil {
					han = *b.Auth
				}
			}
			key := appredis.Keys.TokenBucket(name, subject)

			kq, err := tb.tieu(ctx, key, han)
			if err != nil {
				if tb.failOpen && loiRedisChoQua(err) {
					tb.logger.WarnContext(ctx, "throttler_fail_open",
						slog.String("name", name), slog.String("err", err.Error()))
					next.ServeHTTP(w, r)
					return
				}
				httpx.Fail(w, r, fmt.Errorf("token bucket %s: %w", name, err))
				return
			}

			h := w.Header()
			h["X-RateLimit-Limit"] = []string{soJS(han.Capacity)}
			h["X-RateLimit-Remaining"] = []string{strconv.FormatInt(max(0, kq.conLai), 10)}
			reset := chiaTran(tb.now().UnixMilli()+kq.resetMs, 1000)
			h["X-RateLimit-Reset"] = []string{strconv.FormatInt(reset, 10)}
			if kq.resetMs > 0 && kq.conLai == 0 {
				h["Retry-After"] = []string{strconv.FormatInt(chiaTran(kq.resetMs, 1000), 10)}
			}

			if !kq.choQua {
				tb.logger.WarnContext(ctx, "throttler_deny",
					slog.String("name", name), slog.String("key", key),
					slog.Int("remaining", 0), slog.Int64("reset_ms", kq.resetMs))
				httpx.WriteErr(w, r, http.StatusTooManyRequests, MessageTokenBucket(name, kq.resetMs))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
