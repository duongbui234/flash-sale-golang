package integration

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// newConfig tải config thật từ môi trường (không mock — Global Constraints).
// Cùng lý do t.Fatal thay vì t.Skip như newPool bên dưới.
func newConfig(t *testing.T) *config.Config {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("DATABASE_URL") == "" {
		t.Fatal("biến môi trường chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	return cfg
}

// newRedis nối tới Redis THẬT — CÙNG instance, CÙNG DB index mà NestJS đang
// dùng (xem Global Constraints: "Redis dùng chung DB index với NestJS").
// Không mock.
func newRedis(t *testing.T) *appredis.Client {
	t.Helper()
	cfg := newConfig(t)
	rdb := appredis.New(cfg)
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("nối Redis: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// newPool nối tới Postgres THẬT qua PgBouncer. Không mock (Global Constraints).
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("DATABASE_URL") == "" {
		// Cố ý dùng t.Fatal ở đây, KHÔNG t.Skip (khác brief gốc — xem
		// task-11-report.md mục "judgement call"): `make test-int` là lệnh
		// người dùng gọi TƯỜNG MINH để chạy integration test. Nếu skip êm khi
		// thiếu cấu hình, `go test` vẫn thoát mã 0 (PASS) — một script/CI chỉ
		// nhìn exit code sẽ không phân biệt được "đã chạy và qua" với "chưa hề
		// chạy". Thiếu DATABASE_URL khi đã tường minh yêu cầu integration test
		// là lỗi setup, phải kêu to. (Test vẫn skip êm khi `-short`, vì đó là
		// cách `make test` — lệnh unit test — cố ý loại integration test ra.)
		t.Fatal("DATABASE_URL chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	pool, err := pg.New(context.Background(), cfg)
	if err != nil {
		t.Fatalf("nối DB: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// msgOf đọc `msg` của envelope JSON trong response đã ghi. Thân không phải
// JSON ⇒ Fatal kèm thân, để lỗi của handler không bị đọc thành msg rỗng.
func msgOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("parse envelope lỗi: %v; body=%s", err, rec.Body.String())
	}
	return env.Msg
}
