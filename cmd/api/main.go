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

	"github.com/ddevtk/flash-sale-golang/internal/featureflag"
	"github.com/ddevtk/flash-sale-golang/internal/iam/auth"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	applog "github.com/ddevtk/flash-sale-golang/internal/platform/log"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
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

	amqpConn, err := mq.New(cfg, logger)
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
	// Bộ metric cb_* đăng ký MỘT lần, chung cho mọi breaker của process
	// (es-search, rabbitmq-publish, es-bulk-index — routerDeps.MetricBreaker).
	metricBreaker := breaker.DangKyMetric(observability.Registry())
	// Shutdown dựng TRƯỚC router: module đăng ký việc chờ ở pha 2 lúc mount
	// (bộ ghi search_log — routerDeps.ChoPha2).
	sd := lifecycle.NewShutdown(logger)
	sd.DangKyMetric(observability.Registry())
	featureflag.MoMetric(ctx, pool, observability.Registry(), logger)

	// Hash dummy của login (spec SP2 §12.1 M7, NB-040): bcrypt cost 12 hợp lệ
	// của 32 byte ngẫu nhiên, sinh MỘT lần trước khi dựng router (khoảng
	// 180 ms). auth.New không trả error nên lỗi được bắt ở đây: không boot.
	dummy, err := auth.SinhDummy()
	if err != nil {
		return fmt.Errorf("bcrypt dummy: %w", err)
	}

	// Dựng router ở cmd/api/wire.go (ADR-004 §5) — kiến trúc router (obs qua
	// r.Use, Base qua Apply, 404/405 → envelope) được giải thích tại đó.
	// Client Pub/Sub riêng cho request ngắt socket của redis-adapter (Nest
	// 475ac71): như pubClient của RedisIoAdapter, không đụng vết lệnh phiên.
	rdbPub := appredis.NewPubSub(cfg)
	rdbNgam := appredis.NewNgam(cfg)

	deps := routerDeps{
		Cfg: cfg, Logger: logger, Drain: drain, Obs: observability, MetricBreaker: metricBreaker,
		Pool: pool, Redis: rdb, RedisNgam: rdbNgam, MQ: amqpConn, ES: esClient, Readiness: readiness,
		ChoPha2: choSauHTTP(sd, drain), DummyBcrypt: dummy,
		Ngat:       realtime.NewBoNgat(rdbPub, logger),
		PhatSuKien: realtime.NewBoPhat(rdbPub, "", observability.Registry(), logger),
	}
	handler := buildRouter(deps)

	// Ba việc boot của Nest (wire_boot.go): đồng bộ quyền, gieo cờ, index
	// Elasticsearch. Trước worker và trước khi nhận HTTP.
	if err := viecBoot(ctx, deps); err != nil {
		return err
	}

	// Worker chạy ngầm bật theo GO_WORKERS_ON (spec SP4 §3.4,
	// wire_workers.go): tên chưa port hay topology RabbitMQ lỗi ⇒ không boot.
	workers, err := dungWorkers(deps, cfg.WorkersOn)
	if err != nil {
		return err
	}

	// Nghe Redis xong mới nhận HTTP: client vào được là không lỡ sự kiện nào.
	rt := dungRealtime(deps, rdbPub)
	if err := rt.BatDau(ctx); err != nil {
		return err
	}

	srv := serverAPI(fmt.Sprintf(":%d", cfg.Port), handlerAPI(cfg, handler, rt))

	// Shutdown 3 pha — thứ tự hook khớp main.ts:98-124 của NestJS.
	sd.RegisterPhase1("readiness-flip", func(context.Context) error {
		readiness.MarkNotReady()
		return nil
	})
	sd.RegisterPhase1("http-stop-accepting", func(c context.Context) error {
		return srv.Shutdown(c)
	})
	// srv.Shutdown không đụng tới kết nối đã nâng cấp, nên socket đóng ở đây.
	sd.RegisterPhase1("realtime-close", rt.Tat)
	// Pha 1 "workers-stop" (Dung: ngừng nhận việc mới) và pha 2
	// "workers-drain" (Cho), đăng ký trước drain-http.
	dangKyTatWorkers(sd, workers)
	// middleware.DrainSourceHTTP, KHÔNG phải literal "http": middleware.Drain
	// tăng bộ đếm ở CHÍNH tên đó. Dùng hằng số chung để hai đầu không thể
	// lệch chuỗi mà vẫn compile — lệch chuỗi = pha 2 chờ một nguồn rỗng và
	// về ngay, tức là quay lại đúng bug "pha 2 là no-op".
	sd.RegisterPhase2("drain-http", func(c context.Context) error {
		return drain.AwaitDrain(c, middleware.DrainSourceHTTP, lifecycle.Phase2Budget)
	})
	sd.RegisterPhase3("pg-close", func(context.Context) error { pool.Close(); return nil })
	sd.RegisterPhase3("redis-close", func(context.Context) error { return rdb.Close() })
	sd.RegisterPhase3("redis-pub-close", func(context.Context) error {
		rt.DungNghe()
		return rdbPub.Close()
	})
	sd.RegisterPhase3("redis-ngam-close", func(context.Context) error { return rdbNgam.Close() })
	sd.RegisterPhase3("mq-close", func(context.Context) error { return amqpConn.Close() })

	// Khởi động worker sau khi đã đăng ký tắt máy, trước khi nhận HTTP. ctx
	// boot chặn thời gian đăng ký; việc nền của worker không theo ctx này
	// (inbox, cron đều bỏ huỷ).
	if err := chayWorkers(ctx, logger, workers); err != nil {
		return err
	}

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

// hanDocRequest = server.requestTimeout mặc định của Node (300 s, Node ≥ 18;
// lib/_http_server.js): hạn nhận TRỌN request, header lẫn thân. jsbody đọc
// thân trong handler nên thiếu hạn này thì member gzip rỗng nối tiếp,
// FNAME/FCOMMENT không có NUL (jsbody/giaima.go) hay client gửi chậm giữ
// goroutine vô hạn; Node cắt ở mốc này (spec SP2 §18 mục 10).
const hanDocRequest = 300 * time.Second

// serverAPI dựng http.Server của api. ReadHeaderTimeout chặn Slowloris:
// không có nó, một client mở connection rồi nhỏ giọt header mãi mãi sẽ giữ
// một goroutine + một slot connection vô thời hạn (Go KHÔNG có timeout mặc
// định nào ở đây). 10s rộng rãi so với mọi client thật nhưng hữu hạn.
// ReadTimeout = hanDocRequest. WriteTimeout, IdleTimeout không đặt; IdleTimeout
// = 0 thì net/http dùng ReadTimeout cho kết nối keep-alive rảnh (server.go,
// idleTimeout), nên kết nối rảnh bị đóng sau 300 s — vô hại: shadowproxy giữ
// kết nối rảnh 90 s, Node keepAliveTimeout 5 s.
func serverAPI(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       hanDocRequest,
	}
}
