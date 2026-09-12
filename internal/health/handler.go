// internal/health/handler.go
package health

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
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

// errDisconnected là lỗi cố định dùng khi MQ.Connected() == false — không
// round-trip broker, chỉ đọc cờ (xem mq.Conn.Connected doc comment).
var errDisconnected = errors.New("RabbitMQ disconnected")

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

	checks := []struct {
		name string
		fn   func() error
	}{
		{"database", func() error {
			var one int
			return h.d.Pool.QueryRow(ctx, `SELECT 1`).Scan(&one)
		}},
		{"redis", func() error { return h.d.Redis.Ping(ctx).Err() }},
		{"rabbitmq", func() error {
			if !h.d.MQ.Connected() {
				return errDisconnected
			}
			return nil
		}},
		// ctx luôn mang deadline (WithTimeout ở trên) — Ping() của es.Client
		// không tự áp deadline, "không bao giờ treo" của nó phụ thuộc hoàn
		// toàn vào ctx truyền vào. KHÔNG BAO GIỜ gọi với context.Background().
		{"elasticsearch", func() error { return h.d.ES.Ping(ctx) }},
	}

	res := result{Status: "ok", Info: map[string]any{}, Error: map[string]any{}, Details: map[string]any{}}
	for _, c := range checks {
		if err := c.fn(); err != nil {
			res.Status = "error"
			entry := map[string]any{"status": "down", "message": err.Error()}
			res.Error[c.name] = entry
			res.Details[c.name] = entry
			continue
		}
		entry := map[string]any{"status": "up"}
		res.Info[c.name] = entry
		res.Details[c.name] = entry
	}

	if res.Status != "ok" {
		httpx.WriteErr(w, http.StatusServiceUnavailable, serviceUnavailableMsg)
		return
	}
	httpx.WriteOK(w, res, "")
}
