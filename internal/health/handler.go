// internal/health/handler.go
package health

import (
	"context"
	"net/http"
	"runtime"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// heapThreshold khớp MemoryHealthIndicator.checkHeap('memory_heap', 512MB)
// của NestJS (health/health.controller.ts:37).
const heapThreshold = 512 * 1024 * 1024

// serviceUnavailableMsg là msg mà envelope lỗi phải mang cho CẢ BA nhánh 503
// dưới đây (Live() vượt ngưỡng heap, Ready() đang shutdown, Ready() có
// indicator down kiểu HealthCheckError: RabbitMQ, Elasticsearch) — R-32, sửa
// lại sau khi review chỉ ra brief gốc ("Service Unavailable") sai. DB/Redis
// sập KHÔNG thuộc nhánh này: đó là 500 (xem Ready).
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
// Probe p-health-down.mjs xác nhận chuỗi này cho Ready() (golden
// health-ready-{shutting,rabbitmq,elasticsearch}-down.json).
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
// Nhánh 500 (DB/Redis sập) cũng mang header này: Nest đặt header của
// @Header() ngay sau guard, trước khi gọi handler, nên lỗi ném từ handler
// vẫn giữ nó (golden health-ready-{db,redis}-down.json, chụp bằng probe).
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

// checks là các indicator của Ready, dựng một lần từ Deps. Là field (không
// gọi readyChecks ngay trong Ready) để handler_test.go thay bằng check giả mà
// không cần hạ tầng.
type Handler struct {
	d      Deps
	checks []check
}

func NewHandler(d Deps) *Handler { return &Handler{d: d, checks: readyChecks(d)} }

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

	res := result{Status: "ok", Info: map[string]any{}, Error: map[string]any{}, Details: map[string]any{}}
	for _, c := range h.checks {
		entry, err := c.fn(ctx)
		if err != nil {
			// Lỗi thô (DB/Redis sập) ⇒ 500 "Internal server error", KHÔNG
			// phải 503: HealthCheckExecutor ném tiếp mọi lỗi không phải
			// HealthCheckError và HttpExceptionFilter (@Catch() rỗng) biến
			// nó thành 500 — httpx.WriteError là bản Go của filter đó.
			// Trả ngay được: executor ném ở lỗi thô ĐẦU TIÊN nó gặp, nên một
			// indicator down đứng trước hay sau cũng không đổi kết quả (probe
			// ca db-down+rabbitmq-down cho đúng response của db-down).
			httpx.WriteError(w, err)
			return
		}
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
