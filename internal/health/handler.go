// internal/health/handler.go
package health

import (
	"context"
	"net/http"
	"runtime"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// heapThreshold khớp MemoryHealthIndicator.checkHeap('memory_heap', 512MB)
// của NestJS (health/health.controller.ts:37).
const heapThreshold = 512 * 1024 * 1024

// serviceUnavailableMsg là msg mà envelope lỗi phải mang cho CẢ BA nhánh 503
// dưới đây (Live() vượt ngưỡng heap, Ready() đang shutdown, Ready() có
// backend down) — R-32, sửa lại sau khi review chỉ ra brief gốc ("Service
// Unavailable") sai.
//
// Dẫn xuất (đã đọc trực tiếp source, không đoán):
//   - health.controller.ts:52-60 (nhánh đang shutdown) throw
//     `new ServiceUnavailableException({status, info, error, details})` —
//     một OBJECT, không phải string.
//   - health-check.service.js:56-75 (case 'error', dùng CHUNG cho cả
//     Live() vượt ngưỡng heap lẫn Ready() có backend down — cả hai đều đi
//     qua HealthCheckService.check(), không phải hai đường khác nhau) throw
//     `new ServiceUnavailableException(result)`, và
//     health-check-executor.service.js:92-106 (getResult) xác nhận `result`
//     chỉ có đúng 4 field {status, info, error, details} — KHÔNG có
//     "message". Nên cả ba nhánh đều đưa một OBJECT không có "message" vào
//     constructor.
//   - http.exception.js (initMessage()): isString(response) → false (object);
//     isObject(response) && isString(response.message) → false (không có
//     field "message"); rơi xuống nhánh cuối:
//     `this.constructor.name.match(/[A-Z][a-z]+|[0-9]+/g).join(' ')`. Với
//     class ServiceUnavailableException, kết quả là "Service Unavailable
//     Exception" (BA từ, có "Exception") — KHÔNG phải "Service Unavailable".
//   - http-exception.filter.ts:24-33: `body.message ?? exception.message` —
//     body (= exception.getResponse(), chính object trên) không có
//     "message", nên rơi về exception.message vừa tính ở trên.
//
// Kết luận: cả ba nhánh 503 của health controller đều trả CÙNG một chuỗi.
const serviceUnavailableMsg = "Service Unavailable Exception"

// noStoreCacheControl là giá trị @nestjs/terminus gắn cho MỌI response của
// route có @HealthCheck() — golden test/golden/responses/health-{live,ready}
// .json đều ghi lại nó, Go thì không phát gì cả.
//
// Đã xác nhận bằng bằng chứng sống trên NestJS ở :8100, CẢ HAI status:
//
//	GET /api/v1/health/live  -> 200, cache-control: no-cache, no-store, must-revalidate
//	GET /api/v1/health/ready -> 503, cache-control: no-cache, no-store, must-revalidate
//	GET /api/v1/health       -> 503, cache-control: no-cache, no-store, must-revalidate
//
// ⇒ phải đặt TRƯỚC mọi nhánh ghi response, không chỉ nhánh thành công.
//
// CỐ Ý đặt trong handler chứ KHÔNG phải middleware của nhóm route /health:
// decorator @HealthCheck() gắn theo TỪNG handler, không theo controller.
// Đã verify: GET /api/v1/health/nope -> 404 KHÔNG có cache-control. Một
// middleware bọc cả nhóm sẽ gắn nhầm header vào chính 404 đó.
const noStoreCacheControl = "no-cache, no-store, must-revalidate"

// setNoStore phải được gọi ở đầu MỌI handler health, trước mọi nhánh return.
func setNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", noStoreCacheControl)
}

type Deps struct {
	Pool      *pgxpool.Pool
	Redis     *goredis.Client
	MQ        *mq.Conn
	ES        *es.Client
	Readiness *lifecycle.Readiness
}

type Handler struct{ d Deps }

func NewHandler(d Deps) *Handler { return &Handler{d: d} }

// result khớp HealthCheckResult của @nestjs/terminus.
type result struct {
	Status  string         `json:"status"`
	Info    map[string]any `json:"info"`
	Error   map[string]any `json:"error"`
	Details map[string]any `json:"details"`
}

// Live khớp checkHeap('memory_heap', 512MB) của NestJS.
//
// Judgement call (task-17): NestJS's MemoryHealthIndicator.checkHeap so
// process.memoryUsage().heapUsed (bộ nhớ heap V8 ĐANG ĐƯỢC DÙNG bởi object
// còn sống) với ngưỡng, KHÔNG so heapTotal (dung lượng heap V8 đã cấp phát
// từ OS, phần lớn hơn heapUsed). Trong runtime.MemStats của Go, trường
// tương đương về Ý NGHĨA là HeapAlloc — "bytes of allocated heap objects"
// (object còn sống + rác chưa được GC quét dọn), tức là phần heap ĐANG
// SỐNG, đối lập với HeapSys/HeapInuse (bộ nhớ heap đã xin từ OS, tương
// đương khái niệm heapTotal — KHÔNG phải thứ checkHeap so). Vì vậy
// HeapAlloc là lựa chọn đúng về mặt khái niệm, không phải HeapSys/HeapInuse/
// Sys.
//
// Parity tuyệt đối là KHÔNG đạt được: V8 và runtime Go quản lý heap theo
// hai mô hình khác hẳn nhau (V8 có heap giới hạn generational với overhead
// engine cố định; Go compile ra mã máy, không cõng theo một JS engine, nên
// với cùng khối lượng công việc, HeapAlloc của Go thường nhỏ hơn heapUsed
// của Node RẤT NHIỀU). Hệ quả: ngưỡng 512MB vốn có ý nghĩa với Node gần như
// không bao giờ bị Go chạm tới ở tải tương đương — nhưng đó là hệ quả chấp
// nhận được, vì mục đích của chỉ số này là bắt heap ĐANG PHÌNH LÊN bất
// thường (rò rỉ), không phải để hai con số bằng nhau giữa hai runtime.
func (h *Handler) Live(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	res := result{Info: map[string]any{}, Error: map[string]any{}, Details: map[string]any{}}
	if ms.HeapAlloc < heapThreshold {
		res.Status = "ok"
		res.Info["memory_heap"] = map[string]any{"status": "up"}
	} else {
		res.Status = "error"
		res.Error["memory_heap"] = map[string]any{"status": "down"}
	}
	for k, v := range res.Info {
		res.Details[k] = v
	}
	for k, v := range res.Error {
		res.Details[k] = v
	}

	if res.Status != "ok" {
		httpx.WriteErr(w, http.StatusServiceUnavailable, serviceUnavailableMsg)
		return
	}
	httpx.WriteOK(w, res, "")
}

func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)

	// Short-circuit khi đang shutdown pha 1 — khớp health.controller.ts:52-60.
	// NestJS throw ServiceUnavailableException với một object, nhưng
	// HttpExceptionFilter bỏ object đó và chỉ giữ exception.message (xem dẫn
	// xuất đầy đủ ở serviceUnavailableMsg). PHẢI đứng TRƯỚC mọi backend check:
	// Close() đặt cờ MQ/Redis/ES về false sau khi đóng (pha 3), nhưng
	// readiness lật false ngay từ pha 1 — kiểm readiness trước là điều tạo ra
	// cửa sổ ~2s trung thực giữa hai pha đó.
	if !h.d.Readiness.IsReady() {
		httpx.WriteErr(w, http.StatusServiceUnavailable, serviceUnavailableMsg)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// R-34: mỗi check tự dựng ENTRY ĐẦY ĐỦ của nó (không chỉ status/message
	// chung chung) — differ shadow-mode bắt được Go thiếu field lá
	// (rabbitmq.connected, elasticsearch.cluster) mà contract test cũ (chỉ so
	// tập khoá của details) không thấy. Mỗi hàm bên dưới mirror ĐÚNG field mà
	// NestJS's HealthIndicator tương ứng đưa vào getStatus(key, isUp, data)
	// — data merge vào entry CẢ KHI up lẫn down, không chỉ khi down.
	checks := []struct {
		name string
		fn   func() map[string]any
	}{
		// Gọi qua platformdb.Queries (sqlc) chứ KHÔNG Pool.QueryRow thẳng:
		// HealthPing (internal/platform/platformdb/health.sql.go, sinh từ
		// db/query/platform/health.sql) trước đây không có call site nào, nên
		// đường sqlc→pgx CHƯA TỪNG chạy ở runtime. Health check là chỗ rẻ
		// nhất và sớm nhất để đường đó được thực thi thật mỗi lần probe —
		// một lỗi trong lớp sinh code (sai kiểu scan, sai sql_package) sẽ lộ
		// ra ở /health/ready thay vì ở query nghiệp vụ đầu tiên của SP1.
		{"database", func() map[string]any {
			if _, err := platformdb.New(h.d.Pool).HealthPing(ctx); err != nil {
				return map[string]any{"status": "down", "message": err.Error()}
			}
			return map[string]any{"status": "up"}
		}},
		{"redis", func() map[string]any {
			if err := h.d.Redis.Ping(ctx).Err(); err != nil {
				return map[string]any{"status": "down", "message": err.Error()}
			}
			return map[string]any{"status": "up"}
		}},
		// connected LUÔN xuất hiện (true khi up, false khi down) — khớp
		// RabbitMqHealthIndicator.isHealthy (rabbitmq.health.ts:18-23):
		// `getStatus(key, connected, { connected })`, tức data merge vào entry
		// là {connected} bất kể connected true hay false.
		{"rabbitmq", func() map[string]any {
			connected := h.d.MQ.Connected()
			status := "down"
			if connected {
				status = "up"
			}
			return map[string]any{"status": status, "connected": connected}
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
		{"elasticsearch", func() map[string]any {
			cluster, err := h.d.ES.ClusterHealth(ctx)
			if err != nil {
				return map[string]any{"status": "down", "message": err.Error()}
			}
			status := "down"
			if cluster == "green" || cluster == "yellow" {
				status = "up"
			}
			return map[string]any{"status": status, "cluster": cluster}
		}},
	}

	res := result{Status: "ok", Info: map[string]any{}, Error: map[string]any{}, Details: map[string]any{}}
	for _, c := range checks {
		entry := c.fn()
		res.Details[c.name] = entry
		if entry["status"] == "up" {
			res.Info[c.name] = entry
		} else {
			res.Status = "error"
			res.Error[c.name] = entry
		}
	}

	if res.Status != "ok" {
		httpx.WriteErr(w, http.StatusServiceUnavailable, serviceUnavailableMsg)
		return
	}
	httpx.WriteOK(w, res, "")
}
