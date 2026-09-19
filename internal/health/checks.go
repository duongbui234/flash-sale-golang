// internal/health/checks.go
package health

import (
	"context"
	"fmt"

	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// check là một indicator của /health/ready: tên (khoá trong info/error/
// details) + hàm dựng ENTRY ĐẦY ĐỦ cho indicator đó.
//
// Tách khỏi handler.go (ADR-004 §5 luật 5: file handler*.go không chạm DB):
// mọi thứ gọi Postgres/Redis/RabbitMQ/Elasticsearch nằm ở đây, handler.go chỉ
// còn phần HTTP (no-store, readiness short-circuit, gom kết quả, envelope).
// Cùng package nên hành vi không đổi — golden/contract test của /health canh.
//
// fn trả entry, HOẶC err != nil khi indicator NestJS tương ứng ném LỖI THÔ
// (không phải HealthCheckError). Hai loại cho hai status khác nhau
// (health-check-executor.service.js, executeHealthIndicators):
// HealthCheckError được gom vào `error` rồi HealthCheckService ném 503; lỗi
// khác bị executor ném tiếp, HttpExceptionFilter biến thành 500 "Internal
// server error". Probe scripts/probe/p-health-down.mjs đã chạy cả hai
// (golden health-ready-*-down.json).
type check struct {
	name string
	fn   func(ctx context.Context) (map[string]any, error)
}

// R-34: mỗi check tự dựng ENTRY ĐẦY ĐỦ của nó (không chỉ status/message
// chung chung) — differ shadow-mode bắt được Go thiếu field lá
// (rabbitmq.connected, elasticsearch.cluster) mà contract test cũ (chỉ so
// tập khoá của details) không thấy. Mỗi hàm bên dưới mirror ĐÚNG field mà
// NestJS's HealthIndicator tương ứng đưa vào getStatus(key, isUp, data)
// — data merge vào entry CẢ KHI up lẫn down, không chỉ khi down.
func readyChecks(d Deps) []check {
	return []check{
		// Gọi qua platformdb.Queries (sqlc) chứ KHÔNG Pool.QueryRow thẳng:
		// HealthPing (internal/platform/platformdb/health.sql.go, sinh từ
		// db/query/platform/health.sql) trước đây không có call site nào, nên
		// đường sqlc→pgx CHƯA TỪNG chạy ở runtime. Health check là chỗ rẻ
		// nhất và sớm nhất để đường đó được thực thi thật mỗi lần probe —
		// một lỗi trong lớp sinh code (sai kiểu scan, sai sql_package) sẽ lộ
		// ra ở /health/ready thay vì ở query nghiệp vụ đầu tiên của SP1.
		//
		// Lỗi là lỗi THÔ: health.controller.ts:63-66 `await
		// this.prisma.$queryRaw...` không bọc gì, lỗi Prisma bay thẳng ra
		// (probe: PrismaClientKnownRequestError P2010 ⇒ 500).
		{"database", func(ctx context.Context) (map[string]any, error) {
			if _, err := platformdb.New(d.Pool).HealthPing(ctx); err != nil {
				return nil, fmt.Errorf("health database: %w", err)
			}
			return map[string]any{"status": "up"}, nil
		}},
		// Lỗi là lỗi THÔ, cùng lý do: health.controller.ts:67-70 `await
		// this.redis.getClient().ping()` (probe: MaxRetriesPerRequestError
		// của ioredis ⇒ 500).
		{"redis", func(ctx context.Context) (map[string]any, error) {
			if err := d.Redis.Ping(ctx).Err(); err != nil {
				return nil, fmt.Errorf("health redis: %w", err)
			}
			return map[string]any{"status": "up"}, nil
		}},
		// connected LUÔN xuất hiện (true khi up, false khi down) — khớp
		// RabbitMqHealthIndicator.isHealthy (rabbitmq.health.ts:18-23):
		// `getStatus(key, connected, { connected })`, tức data merge vào entry
		// là {connected} bất kể connected true hay false. Khi down, indicator
		// ném HealthCheckError ⇒ entry down, không bao giờ lỗi thô.
		{"rabbitmq", func(ctx context.Context) (map[string]any, error) {
			connected := d.MQ.Connected()
			status := "down"
			if connected {
				status = "up"
			}
			return map[string]any{"status": status, "connected": connected}, nil
		}},
		// ctx luôn mang deadline (WithTimeout ở trên) — ClusterHealth() của
		// es.Client không tự áp deadline, "không bao giờ treo" của nó phụ
		// thuộc hoàn toàn vào ctx truyền vào. KHÔNG BAO GIỜ gọi với
		// context.Background().
		//
		// Mirror ElasticsearchHealthIndicator.isHealthy (elasticsearch.
		// health.ts:16-33) CHÍNH XÁC hai nhánh của nó:
		//   - request cluster health THÀNH CÔNG (dù màu gì): entry luôn có
		//     "cluster" (health.status), không có "message" — kể cả khi màu
		//     là 'red' (down nhưng vẫn có cluster, không phải message).
		//   - request THẤT BẠI (lỗi mạng/timeout): entry có "message", KHÔNG
		//     có "cluster" — khác nhánh trên, không gộp chung.
		// 'green' và 'yellow' đều coi là up (single-node dev luôn 'yellow'
		// vì không có replica) — khớp `['green','yellow'].includes(status)`.
		// Indicator bọc MỌI lỗi thành HealthCheckError (khối catch) ⇒ entry
		// down, không bao giờ lỗi thô.
		{"elasticsearch", func(ctx context.Context) (map[string]any, error) {
			cluster, err := d.ES.ClusterHealth(ctx)
			if err != nil {
				return map[string]any{"status": "down", "message": err.Error()}, nil
			}
			status := "down"
			if cluster == "green" || cluster == "yellow" {
				status = "up"
			}
			return map[string]any{"status": status, "cluster": cluster}, nil
		}},
	}
}
