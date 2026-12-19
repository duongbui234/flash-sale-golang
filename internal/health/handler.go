// internal/health/handler.go
package health

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"sort"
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
//   - http-exception.filter.ts (buildErrorBody, Nest 475ac71): message =
//     body.message chuỗi khác rỗng, không thì exception.message — body
//     (= exception.getResponse(), chính object trên) không có "message",
//     nên rơi về exception.message vừa tính ở trên; các key khác error
//     (status, info, details) vào details của thân lỗi (ghi503).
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
		// check.down(STORAGE_EXCEEDED('heap')) của terminus 11.1.1.
		res.Error["memory_heap"] = map[string]any{"status": "down", "message": "Used heap exceeded the set threshold"}
	}
	for k, v := range res.Info {
		res.Details[k] = v
	}
	for k, v := range res.Error {
		res.Details[k] = v
	}

	if res.Status != "ok" {
		ghi503(w, r, nil, []tenEntry{{"memory_heap", res.Error["memory_heap"].(map[string]any)}})
		return
	}
	httpx.WriteOK(w, res, "")
}

// tenEntry là một indicator theo thứ tự chạy (thứ tự key của info/details).
type tenEntry struct {
	ten   string
	entry map[string]any
}

// ghi503 ghi ServiceUnavailableException(result) qua buildErrorBody của Nest
// 475ac71: details = result trừ key error, tức {status, info, details}, key
// theo thứ tự indicator chạy, mỗi entry "status" trước (getStatus của
// HealthIndicator). Golden health-ready-*-down (p-health-down.mjs).
func ghi503(w http.ResponseWriter, r *http.Request, info, details []tenEntry) {
	httpx.WriteLoi(w, r, httpx.ThanLoi{
		Status: http.StatusServiceUnavailable,
		Msg:    serviceUnavailableMsg,
		Details: []httpx.CapKV{
			{Key: "status", GiaTri: json.RawMessage(`"error"`)},
			{Key: "info", GiaTri: objectTheoThuTu(info)},
			{Key: "details", GiaTri: objectTheoThuTu(details)},
		},
	})
}

func objectTheoThuTu(ds []tenEntry) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, d := range ds {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(d.ten)
		b.Write(k)
		b.WriteString(`:{"status":`)
		s, _ := json.Marshal(d.entry["status"])
		b.Write(s)
		khac := make([]string, 0, len(d.entry))
		for k := range d.entry {
			if k != "status" {
				khac = append(khac, k)
			}
		}
		sort.Strings(khac)
		for _, k := range khac {
			kj, _ := json.Marshal(k)
			vj, _ := json.Marshal(d.entry[k])
			b.WriteByte(',')
			b.Write(kj)
			b.WriteByte(':')
			b.Write(vj)
		}
		b.WriteByte('}')
	}
	b.WriteByte('}')
	return b.Bytes()
}

func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)

	// Short-circuit khi đang shutdown pha 1 — khớp health.controller.ts:52-60.
	// NestJS throw ServiceUnavailableException với một object; msg là
	// exception.message (xem serviceUnavailableMsg), object vào details. PHẢI đứng TRƯỚC mọi backend check:
	// Close() đặt cờ MQ/Redis/ES về false sau khi đóng (pha 3), nhưng
	// readiness lật false ngay từ pha 1 — kiểm readiness trước là điều tạo ra
	// cửa sổ ~2s trung thực giữa hai pha đó.
	if !h.d.Readiness.IsReady() {
		ghi503(w, r, nil, []tenEntry{{"readiness", map[string]any{"status": "down", "reason": "shutting_down"}}})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	res := result{Status: "ok", Info: map[string]any{}, Error: map[string]any{}, Details: map[string]any{}}
	var info, details []tenEntry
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
			httpx.WriteError(w, r, err)
			return
		}
		res.Details[c.name] = entry
		details = append(details, tenEntry{c.name, entry})
		if entry["status"] == "up" {
			res.Info[c.name] = entry
			info = append(info, tenEntry{c.name, entry})
		} else {
			res.Status = "error"
			res.Error[c.name] = entry
		}
	}

	if res.Status != "ok" {
		ghi503(w, r, info, details)
		return
	}
	httpx.WriteOK(w, res, "")
}
