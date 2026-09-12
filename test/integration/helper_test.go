package integration

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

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
