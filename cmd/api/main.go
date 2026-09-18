// cmd/api/main.go
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/health"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	applog "github.com/ddevtk/flash-sale-golang/internal/platform/log"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

// bootTimeout chặn trần cho TOÀN BỘ chuỗi boot phụ thuộc I/O (pg.New +
// SelfTest + Redis ping + RabbitMQ dial). Không có nó, một Postgres/Redis
// treo (TCP không RST, chỉ im lặng) giữ tiến trình lại vô thời hạn: không
// deadline, không log, không crash — K8s không restart vì process vẫn sống,
// và readiness probe không bao giờ được mount vì ListenAndServe chưa chạy.
// 30s rộng hơn nhiều lần thời gian boot thật (đo được ~0.3s local) nhưng
// hữu hạn, và thất bại vì hết hạn sẽ nói rõ nó hết hạn.
const bootTimeout = 30 * time.Second

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := applog.New(cfg.Env)

	// CỐ Ý tách khỏi sigCtx bên dưới: sigCtx KHÔNG được mang deadline này,
	// nếu không thì đúng bootTimeout giây sau khi khởi động xong, sigCtx tự
	// Done và tiến trình tưởng mình nhận SIGTERM rồi tự tắt.
	ctx, cancelBoot := context.WithTimeout(context.Background(), bootTimeout)
	defer cancelBoot()

	pool, err := pg.New(ctx, cfg)
	if err != nil {
		return fmt.Errorf("postgres: %w", err)
	}
	// Self-test lúc boot: sai codec decimal/uuid/enum thì KHÔNG nhận traffic.
	if err := pg.SelfTest(ctx, pool); err != nil {
		return fmt.Errorf("self-test postgres: %w", err)
	}
	logger.Info("postgres sẵn sàng, self-test pass")

	rdb := appredis.New(cfg)
	if err := rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis: %w", err)
	}

	amqpConn, err := mq.New(cfg)
	if err != nil {
		return fmt.Errorf("rabbitmq: %w", err)
	}
	// es.New KHÔNG dial/ping — chỉ dựng client object, nên err ở đây gần như
	// chỉ bắt lỗi cấu hình (URL sai dạng), KHÔNG bắt được ES không reachable.
	// Đây là CỐ Ý, không phải thiếu sót (R-33): NestJS's
	// ProductIndexBootstrap.onApplicationBootstrap() (product-index.
	// bootstrap.ts:26-28) bắt lỗi bootstrap ES và ăn nó với comment "Do NOT
	// throw — app should still start so admins can fix" — app NestJS khởi
	// động được ngay cả khi Elasticsearch chết, vì module search có circuit
	// breaker + fallback full-text sang Postgres. Việc Go không fail-fast ở
	// đây, khác với pg/redis/rabbitmq (đều fail-fast), là ĐÚNG PARITY với
	// NestJS chứ không phải bất đối xứng cần sửa — bắt Go fail-fast ở ES sẽ
	// tạo ra một khác biệt hành vi mới: Go từ chối khởi động trong tình huống
	// NestJS vẫn phục vụ traffic (ở chế độ suy giảm).
	esClient, err := es.New(cfg)
	if err != nil {
		return fmt.Errorf("elasticsearch: %w", err)
	}

	readiness := lifecycle.NewReadiness()
	drain := lifecycle.NewDrainTracker()
	observability := obs.New()

	// Kiến trúc router (task-17, hai điểm phải đúng):
	//
	//  1. obs.Middleware() được đăng ký qua r.Use() của CHÍNH chi.Router —
	//     KHÔNG bọc từ bên ngoài router. chi ghi route context vào request
	//     bên trong Mux.ServeHTTP (routeHTTP là "endpoint" trong cùng của
	//     chuỗi middleware do r.Use() lắp), nên middleware nào bọc router
	//     từ NGOÀI sẽ không bao giờ thấy route pattern đã khớp — nhãn
	//     route sẽ âm thầm suy biến về URL thô và cardinality metric nổ.
	//     Đã verify với source chi ở task observability.
	//  2. middleware.Base() được lắp bằng middleware.Apply() — dùng thẳng
	//     hàm đã viết cho việc này, không hand-roll lại một vòng lặp
	//     r.Use() cho cùng mục đích. Base() không đứa nào cần route
	//     context của chi, nên bọc chúng từ NGOÀI router qua Apply() không
	//     đổi hành vi so với r.Use() (thuật toán ghép chuỗi bên trong chi
	//     giống hệt Apply — mws[0] ngoài cùng) nhưng tách rõ: middleware
	//     cần route context (obs) đi qua r.Use(); middleware không cần đi
	//     qua Apply().
	r := chi.NewRouter()
	r.Use(observability.Middleware())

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
	// originalUrl gồm CẢ query string và KHÔNG được decode:
	// `GET /api/v1/nope?x=1&y=2` -> "Cannot GET /api/v1/nope?x=1&y=2";
	// `GET /api/v1/nope/%3Cscript%3E` -> giữ nguyên "%3Cscript%3E".
	// r.URL.RequestURI() cho đúng chuỗi đó (RawPath/EscapedPath + RawQuery),
	// khác r.URL.Path (đã decode).
	notFoundEnvelope := func(w http.ResponseWriter, req *http.Request) {
		httpx.WriteErr(w, http.StatusNotFound,
			fmt.Sprintf("Cannot %s %s", req.Method, req.URL.RequestURI()))
	}
	r.NotFound(notFoundEnvelope)
	r.MethodNotAllowed(notFoundEnvelope)

	r.Route("/api/v1", func(r chi.Router) {
		health.New(health.Deps{
			Pool: pool, Redis: rdb, MQ: amqpConn, ES: esClient, Readiness: readiness,
		}).Mount(r)
		r.Method(http.MethodGet, "/metrics", observability.Handler())
		// SP1+ mount thêm module domain ở đây.
	})

	handler := middleware.Apply(middleware.Base(cfg, logger, drain), r)

	// ReadHeaderTimeout chặn Slowloris: không có nó, một client mở connection
	// rồi nhỏ giọt header mãi mãi sẽ giữ một goroutine + một slot connection
	// vô thời hạn (Go KHÔNG có timeout mặc định nào ở đây). 10s rộng rãi so
	// với mọi client thật nhưng hữu hạn.
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Shutdown 3 pha — thứ tự hook khớp main.ts:98-124 của NestJS.
	sd := lifecycle.NewShutdown(logger)
	sd.RegisterPhase1("readiness-flip", func(context.Context) error {
		readiness.MarkNotReady()
		return nil
	})
	sd.RegisterPhase1("http-stop-accepting", func(c context.Context) error {
		return srv.Shutdown(c)
	})
	// middleware.DrainSourceHTTP, KHÔNG phải literal "http": middleware.Drain
	// tăng bộ đếm ở CHÍNH tên đó. Dùng hằng số chung để hai đầu không thể
	// lệch chuỗi mà vẫn compile — lệch chuỗi = pha 2 chờ một nguồn rỗng và
	// về ngay, tức là quay lại đúng bug "pha 2 là no-op".
	sd.RegisterPhase2("drain-http", func(c context.Context) error {
		return drain.AwaitDrain(c, middleware.DrainSourceHTTP, lifecycle.Phase2Budget)
	})
	sd.RegisterPhase3("pg-close", func(context.Context) error { pool.Close(); return nil })
	sd.RegisterPhase3("redis-close", func(context.Context) error { return rdb.Close() })
	sd.RegisterPhase3("mq-close", func(context.Context) error { return amqpConn.Close() })

	// context.Background(), KHÔNG phải ctx: ctx mang bootTimeout (xem trên).
	// Boot đã xong ở điểm này, deadline đó không còn nghĩa gì với vòng đời
	// phục vụ — kế thừa nó sẽ biến "boot xong 30s" thành một SIGTERM giả.
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api đang lắng nghe", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-sigCtx.Done():
		return sd.Run(context.Background(), "SIGTERM")
	}
}
