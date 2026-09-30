// internal/health/checks_test.go
package health

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
)

// diaChiChet trả 127.0.0.1:9: không tiến trình nào nghe, dial bị từ chối
// ngay. Đây là "phụ thuộc sập" bằng driver THẬT, không cần hạ tầng, nên chạy
// được trong `make test`.
//
// Cổng 9 (discard) CỐ ĐỊNH, không phải "listen 127.0.0.1:0 rồi Close": cổng
// vừa đóng nằm trong dải cổng tạm, OS cấp lại được cho server giả của một
// package test chạy song song ⇒ nối nhầm (I-1 review cuối 1d.1). Cổng 9 nằm
// ngoài dải cổng tạm (Linux mặc định 32768–60999) nên không bao giờ được cấp
// như vậy; không tiến trình nào nghe cổng 9 trên máy dev lẫn runner CI —
// TestDiaChiESChet_TuChoiNgay (cmd/api, chạy cả ở -short) đỏ ngay nếu có.
func diaChiChet(*testing.T) string { return "127.0.0.1:9" }

// NestJS chia lỗi indicator làm hai loại (health-check-executor.service.js,
// executeHealthIndicators): HealthCheckError được gom vào `error` ⇒ 503; lỗi
// khác bị ném tiếp ⇒ HttpExceptionFilter ⇒ 500. Indicator database và redis
// (health.controller.ts:63-70) để lỗi Prisma/ioredis bay thẳng ra, tức lỗi
// thô. RabbitMqHealthIndicator và ElasticsearchHealthIndicator bọc mọi lỗi
// thành HealthCheckError. Probe scripts/probe/p-health-down.mjs xác nhận:
// database/redis sập ⇒ 500, rabbitmq/elasticsearch down ⇒ 503.
//
// Test khoá đúng phân loại đó trên readyChecks thật, với driver thật (pgx,
// go-redis, go-elasticsearch) trỏ vào cổng không ai nghe.
func TestReadyChecks_PhanLoaiLoiNhuNestJS(t *testing.T) {
	addr := diaChiChet(t)

	pool, err := pgxpool.New(context.Background(), "postgres://probe:probe@"+addr+"/probe?connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	rdb := goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() { _ = rdb.Close() })

	esc, err := es.New(&config.Config{ElasticsearchNode: "http://" + addr})
	if err != nil {
		t.Fatal(err)
	}

	// mq.Conn giá trị 0: Connected() = false, đúng trạng thái sau khi mất
	// kết nối RabbitMQ.
	d := Deps{Pool: pool, Redis: rdb, MQ: &mq.Conn{}, ES: esc}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// true: indicator NestJS ném lỗi thô ⇒ check phải trả err (Ready ⇒ 500).
	// false: indicator NestJS ném HealthCheckError ⇒ check trả entry down.
	loiTho := map[string]bool{
		"database":      true,
		"redis":         true,
		"rabbitmq":      false,
		"elasticsearch": false,
	}

	daThay := map[string]bool{}
	for _, c := range readyChecks(d) {
		muonLoiTho, co := loiTho[c.name]
		if !co {
			t.Errorf("indicator %q chưa được phân loại trong test — NestJS ném lỗi thô hay HealthCheckError?", c.name)
			continue
		}
		daThay[c.name] = true

		entry, err := c.fn(ctx)
		if muonLoiTho {
			if err == nil {
				t.Errorf("%s sập: err = nil, entry = %v; muốn lỗi thô (NestJS trả 500)", c.name, entry)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s down: err = %v; muốn entry down, không lỗi thô (NestJS trả 503)", c.name, err)
			continue
		}
		if entry["status"] != "down" {
			t.Errorf("%s down: entry = %v; muốn status down", c.name, entry)
		}
	}
	for ten := range loiTho {
		if !daThay[ten] {
			t.Errorf("readyChecks không còn indicator %q", ten)
		}
	}
}
