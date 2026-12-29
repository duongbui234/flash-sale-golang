// cmd/api/wire.go
//
// Wiring HTTP của cmd/api (ADR-004 §5: "Wiring → cmd/api/wire.go,
// cmd/api/wire_<ctx>.go"). main.go chỉ boot hạ tầng + lifecycle rồi gọi
// buildRouter; mọi thứ về cây route nằm ở đây để cmd/api/router_test.go dựng
// được router THẬT mà không cần hạ tầng.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/health"
	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	"github.com/ddevtk/flash-sale-golang/internal/platform/uuidv7"
)

// routerDeps gom mọi thứ buildRouter/buildMux cần: các handle hạ tầng ĐÃ
// dựng sẵn ở run(). Dựng router KHÔNG dial/ping gì — Mount của module chỉ
// đăng ký route, handler chỉ chạm dependency khi được gọi — nên test truyền
// Pool/Redis/MQ/ES = nil được (xem router_test.go: testDeps).
//
// Để các handle hạ tầng ở dạng phẳng (không lồng health.Deps): khi SP1+ có
// module domain, wire_<ctx>.go lấy Pool/Redis/... từ đây để dựng module của
// context đó, không phải mở rộng một struct Deps của module khác.
type routerDeps struct {
	Cfg    *config.Config
	Logger *slog.Logger
	Drain  *lifecycle.DrainTracker
	Obs    *obs.Obs
	// MetricBreaker: bộ metric cb_* (cb_state, cb_calls_total,
	// cb_state_transitions_total) đăng ký MỘT lần vào registry của Obs, dùng
	// chung cho mọi breaker của process — es-search (search.New),
	// rabbitmq-publish và es-bulk-index (wire_workers.go) — nhãn name phân biệt
	// từng breaker, như ResilienceMetrics của Nest. run() dựng; nil (test) ⇒
	// search.New tự đăng ký cho es-search vào Obs, breaker của worker không
	// phát metric.
	MetricBreaker *breaker.Metric

	Pool      *pgxpool.Pool
	Redis     *goredis.Client
	MQ        *mq.Conn
	ES        *es.Client
	Readiness *lifecycle.Readiness

	// ChoPha2 nhận việc mà một module cần chờ ở pha 2 (drain) của lifecycle
	// khi shutdown: bộ ghi search_log (spec SP1 §13.B, wire_search.go,
	// "drain-search-log"), bộ ghi audit (spec SP2 A36, wire_iam.go,
	// "drain-audit") và IPN mock tự gửi (wire_trading.go, "drain-mock-payment"),
	// theo thứ tự mount. run() truyền choSauHTTP; nil
	// (router_test) ⇒ không đăng ký.
	ChoPha2 func(ten string, cho func(context.Context) error)

	// Ngat ngắt socket realtime của phiên bị thu hồi qua redis-adapter của
	// các pod Nest (Nest 475ac71, 4c6c34b). run() dựng trên client Pub/Sub
	// riêng; nil (test) ⇒ không ngắt.
	Ngat authn.NgatPhien
	// RedisNgam là client của ba worker flash sale và của đường mua (appredis.NewNgam):
	// không gửi lại lệnh. Không dùng Redis thay cho nó.
	RedisNgam *goredis.Client
	// PhatSuKien gửi sự kiện flash sale tới client Socket.IO qua các pod Nest (SP5 lát
	// 2), cùng client Pub/Sub với Ngat (realtime.BoPhat; replaydiff ghi lại để so);
	// nil (test) ⇒ không gửi.
	PhatSuKien interface {
		Phat(ctx context.Context, nsp string, ds ...realtime.SuKien)
	}

	// Đồng hồ và bộ sinh tiêm được (spec SP2 A34): golden offline, authdiff và
	// test vết lệnh đặt giá trị cố định. nil ⇒ mặc định, do CONSTRUCTOR nhận
	// nil tự đặt (wire.go không chuẩn hoá); main.go để nil. Không biến env nào
	// bật đồng hồ giả trong binary.
	Now       func() time.Time // nil ⇒ clock.NowUTC
	SinhSID   func() string    // nil ⇒ authn.SIDNgauNhien
	SinhHex32 func() string    // nil ⇒ authn.Hex32NgauNhien
	// SinhUUID là randomUUID() của MinioService (object key) và của cổng MoMo,
	// MOCK (requestId, mã giao dịch); S3HTTP là client gọi MinIO (replaydiff trỏ
	// vào S3 giả). nil ⇒ mặc định của từng module.
	SinhUUID func() string
	S3HTTP   *http.Client
	// SinhV7 là uuidv7() của product.service (id sản phẩm mới, lát 3e) và
	// checkout.service (id đơn, SP4b lát 3); replaydiff đặt rng tất định. nil ⇒
	// uuidv7.Moi(Now, nil) trong từng module.
	SinhV7 *uuidv7.Sinh
	// NhomDon, Ngau3 là randomUUID() (groupId) và randomBytes(3) (số đơn) của
	// checkout; nil ⇒ ngẫu nhiên.
	NhomDon func() uuid.UUID
	Ngau3   func() [3]byte
	// Loc là múi giờ dùng cho `new Date(chuỗi không offset)` của voucher (lát
	// 3f); nil ⇒ time.Local (cùng TZ container với Nest). Replaydiff đặt UTC
	// như Node chạy với TZ=UTC.
	Loc *time.Location

	// DummyBcrypt: hash bcrypt hợp lệ cost 12 mà login so mật khẩu khi email
	// không có user (spec SP2 §12.1 M7, M11; NB-040) và so thêm khi hash của
	// user không phải bcrypt chuẩn (ID-037). run() sinh một lần lúc
	// boot bằng auth.SinhDummy, trước buildRouter; test dùng dummyBcryptThu
	// (cost 4). mountIAM đưa vào auth.Deps; rỗng ⇒ auth.New panic.
	DummyBcrypt string

	// Quyen: Checker của guard.Perm (spec SP2 §13.1 M4). nil ⇒ rbac.Module
	// dựng trong buildMux (main.go để nil); testDeps() đặt checkerGia đọc
	// internal/platform/authz/testdata/permissions-node.json.
	Quyen authz.Checker
}

// choSauHTTP trả hàm đăng ký một việc chờ ở pha 2 của sd, chạy SAU khi
// request HTTP đang bay đã xong (drain.AwaitDrain nguồn
// middleware.DrainSourceHTTP), rồi mới chờ cho. Các hook của một pha chạy
// song song, mà request còn bay vẫn tạo việc mới (ghi search_log sau khi có
// kết quả): chờ bộ ghi trước khi HTTP xong thì cho có thể thấy 0 việc và về
// sớm, để lần ghi của request cuối rơi vào pha 3 lúc pool Postgres đã đóng.
// HTTP chưa xong trong budget thì vẫn chờ cho (ctx của pha giới hạn cả hai).
func choSauHTTP(sd *lifecycle.Shutdown, drain *lifecycle.DrainTracker) func(string, func(context.Context) error) {
	return func(ten string, cho func(context.Context) error) {
		sd.RegisterPhase2(ten, func(c context.Context) error {
			errHTTP := drain.AwaitDrain(c, middleware.DrainSourceHTTP, lifecycle.Phase2Budget)
			return errors.Join(errHTTP, cho(c))
		})
	}
}

// guards dựng bộ guard dùng chung cho mọi module (spec SP1 §7.4, §13.2):
// Verifier, Limiter và TokenBucket dùng CÙNG Redis client (cùng DB index với
// NestJS) và config của routerDeps; Set.Quyen = ck, Checker của bước
// guard.Perm (PoliciesGuard; spec SP2 §13.1 M4) — buildMux truyền
// routerDeps.Quyen hay rbac.Module khi nó nil. Module domain nhận guard.Set qua
// wire_<ctx>.go và bọc MỖI route trong Mount bằng đúng một trong
// Public()/PublicTB(tên)/PublicRL(max, window)/PublicRLTB(max, window,
// tên)/Protected()/ProtectedCSRF(bước…) (spec SP2 §5.4, §5.5, §12.4: route
// ghi của iam/auth dùng PublicRL, PublicRLTB và ProtectedCSRF).
//
// Dựng không dial gì: d.Redis nil (router_test) thì Limiter và TokenBucket
// cho qua. Cả ba đọc đồng hồ d.Now (nil ⇒ clock.NowUTC, mỗi constructor tự
// đặt). ck nil ⇒ Set.Quyen nil: route nào bọc guard.Perm thì panic lúc dựng.
func guards(d routerDeps, ck authz.Checker) guard.Set {
	return guard.Set{
		Verifier: authn.NewVerifier(d.Cfg, d.Redis, d.Now),
		Limiter: ratelimit.New(d.Redis, d.Cfg.RateLimitMax,
			time.Duration(d.Cfg.RateLimitWindowMS)*time.Millisecond, d.Logger, d.Now),
		TB:    ratelimit.NewTokenBucket(d.Redis, ratelimit.CauHinhTokenBucket(d.Cfg), d.Logger, d.Now),
		Quyen: ck,
	}
}

// buildRouter trả handler hoàn chỉnh cho http.Server: middleware.Base bọc
// NGOÀI (qua Apply) cây route chi của buildMux.
//
// middleware.Base() được lắp bằng middleware.Apply() — dùng thẳng hàm đã
// viết cho việc này, không hand-roll lại một vòng lặp r.Use() cho cùng mục
// đích. Base() không đứa nào cần route context của chi, nên bọc chúng từ
// NGOÀI router qua Apply() không đổi hành vi so với r.Use() (thuật toán ghép
// chuỗi bên trong chi giống hệt Apply — mws[0] ngoài cùng) nhưng tách rõ:
// middleware cần route context (obs) đi qua r.Use() trong buildMux;
// middleware không cần đi qua Apply() ở đây.
func buildRouter(d routerDeps) http.Handler {
	return middleware.Apply(middleware.Base(d.Cfg, d.Logger, d.Drain), buildMux(d))
}

// buildMux dựng cây route chi, CHƯA bọc middleware.Base. Tách khỏi
// buildRouter vì chi.Walk cần chi.Routes, còn buildRouter trả http.Handler
// đã bọc — router_test.go Walk trên buildMux và gửi request qua buildRouter.
//
// obs.Middleware() được đăng ký qua r.Use() của CHÍNH chi.Router — KHÔNG
// bọc từ bên ngoài router (task-17). chi ghi route context vào request bên
// trong Mux.ServeHTTP (routeHTTP là "endpoint" trong cùng của chuỗi
// middleware do r.Use() lắp), nên middleware nào bọc router từ NGOÀI sẽ
// không bao giờ thấy route pattern đã khớp — nhãn route sẽ âm thầm suy biến
// về URL thô và cardinality metric nổ. Đã verify với source chi ở task
// observability.
//
// jsbody.Middleware (spec SP2 §5.1 bước 4, §5.3, A16) đứng ngay sau obs và
// TRƯỚC DecodeSegments: body-parser của Express chạy trước lớp forRoutes('*')
// của Nest, cho mọi method khác GET/HEAD (GET giữ ID-020), kể cả khi không
// route nào khớp. Thân JSON hỏng ⇒ 400 thông điệp V8, lỗi khác ⇒ 500, đều
// không X-Correlation-ID, trước mọi guard (không ZADD rate_limit). Handler
// đọc thân bằng jsbody.From(ctx). TestRouter_JSBody_* khoá điều này.
//
// middleware.DecodeSegments, middleware.RoutePath và chimw.GetHead (spec SP1
// §7.5, §11.4) đứng SAU obs. Middleware cấp mux chạy TRƯỚC bước so route,
// nên cả ba đều có tác dụng:
//   - DecodeSegments("/api/v1"): mọi segment dưới /api/v1 phải decode được
//     thành UTF-8 hợp lệ, không thì 400 "Failed to decode param '<segment
//     thô>'" — trước khi so route, nên trước mọi guard và kể cả khi không
//     route nào khớp, như middleware toàn cục forRoutes('*') của Nest.
//     TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute khoá điều này.
//   - RoutePath (P5 của spec gốc, thay StripSlashes của lát 1a): Express
//     strict:false nhận MỘT dấu "/" cuối, và so route trên pathname THÔ.
//     RoutePath LUÔN gán rctx.RoutePath = path thô (RawPath nếu có, không thì
//     EscapedPath()) đã cắt một "/" cuối. KHÔNG dùng chimw.StripSlashes: bản
//     đó lấy r.URL.Path (ĐÃ decode) khi có "/" cuối — nên
//     "/api/v1/health/%6Cive/" từng khớp /health/live (200, Nest 404). Nhờ
//     path thô, param chi luôn ở dạng thô và middleware.DecodePathParams (đầu
//     mỗi guard.Set) decode ĐÚNG MỘT LẦN như Express ("%2541" → "%41").
//     KHÔNG đổi r.URL — nên 404 vẫn in originalUrl, và key rate limit
//     (r.URL.EscapedPath) của "/x/" vẫn khác "/x", đều giống Nest. Hai dấu
//     "/" cuối vẫn 404, cũng giống Nest. TestRouter_GachCheoCuoi_SoTrenPathTho
//     và TestRouter_ParamTongHop_DecodeMotLanTruocGuard khoá điều này.
//   - GetHead: Express chạy handler GET cho HEAD; chi thì không (và 405 bị ép
//     thành 404) — sửa lỗi SP0 "HEAD /health/* trả 404".
//
// iam/rbac dựng ĐÚNG MỘT lần ở đây (spec SP2 §13.1 M4): q là Checker của
// guard.Perm khi d.Quyen nil (main.go) và là auth.Deps.Quyen (QuyenCuaRole của
// refresh, login, register) qua mountIAM. Không dựng rbac.Module thứ hai.
// TestBuildMux_MotRbacModule khoá điều này.
func buildMux(d routerDeps) *chi.Mux {
	r := chi.NewRouter()
	r.Use(d.Obs.Middleware(), jsbody.Middleware(d.Logger), middleware.DecodeSegments("/api/v1"), middleware.RoutePath, chimw.GetHead)

	// Route không khớp / sai method PHẢI đi qua envelope chuẩn (spec §5.1:
	// HttpExceptionFilter có @Catch() rỗng ⇒ MỌI response lỗi là
	// {success,data,msg}). Mặc định của chi thì không: NotFound trả
	// text/plain "404 page not found", MethodNotAllowed trả 405 THÂN RỖNG.
	//
	// Chuỗi + STATUS dưới đây là ĐÃ CHỤP từ NestJS thật ở :8100, không đoán
	// (xem test/golden/responses/route-404-*.json):
	//   GET  /api/v1/nope        -> 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/nope"}
	//   POST /api/v1/health/live -> 404 {"success":false,"data":null,"msg":"Cannot POST /api/v1/health/live"}
	//
	// Điểm quan trọng: NestJS trả 404 CHO CẢ HAI — sai method KHÔNG ra 405.
	// Express match theo (method, path) nên một path chỉ đăng ký GET đơn
	// giản là "không có route" với POST, và NotFoundException của Nest sinh
	// message "Cannot <METHOD> <originalUrl>". chi thì phân biệt được và mặc
	// định trả 405; ta phải ép nó về 404 để khớp. Nếu SP1+ có route nào
	// NestJS thật sự trả 405, hãy chụp lại rồi tách riêng — đừng suy diễn.
	//
	// Chuỗi "Cannot <METHOD> <originalUrl>" (gồm query, không decode) do
	// httpx.WriteRouteNotFound dựng.
	r.NotFound(httpx.WriteRouteNotFound)
	r.MethodNotAllowed(httpx.WriteRouteNotFound)

	q := rbac.New(rbac.Deps{Pool: d.Pool, Redis: d.Redis, Logger: d.Logger})
	ck := d.Quyen
	if ck == nil {
		ck = q
	}
	g := guards(d, ck)
	g.Chu = q // OwnershipGuard (lát 3e): strategy đọc chéo catalog ở iam/rbac
	r.Route("/api/v1", func(r chi.Router) {
		// Mọi module mount bằng ĐƯỜNG DẪN ĐẦY ĐỦ (ADR-004 §3 ý 4), kể cả
		// health từ khi P5 (RoutePath ở trên) xong.
		//
		// health và /metrics cũng qua RateLimit: NestJS gắn RateLimitGuard
		// làm APP_GUARD (app.module.ts:133-134), @Public() chỉ khiến
		// JwtAuthGuard bỏ qua chứ không miễn RateLimit — nên hai route này
		// ZADD theo IP như mọi route public khác.
		pub := r.With(g.Public())
		health.New(health.Deps{
			Pool: d.Pool, Redis: d.Redis, MQ: d.MQ, ES: d.ES, Readiness: d.Readiness,
		}).Mount(pub)
		pub.Method(http.MethodGet, "/metrics", d.Obs.Handler())

		// Module domain: mỗi context một wire_<ctx>.go, nhận chung bộ guard.
		// mountIAM trước: nó dựng bộ ghi audit dùng chung mà catalog (shop,
		// lát 3c) và featureflag cần.
		au := mountIAM(r, d, g, q)
		kho := khoFile(d)
		mountCatalog(r, d, g, au, kho)
		mountUpload(r, g, kho)
		mountSearch(r, d, g)
		mountFeatureFlag(r, d, g, au)
		mountMarketing(r, d, g)
		mountTrading(r, d, g, au)
		mountFlashSale(r, d, g, au)
		mountNotification(r, d, g)
	})
	return r
}
