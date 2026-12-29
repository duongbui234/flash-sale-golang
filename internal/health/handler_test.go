// internal/health/handler_test.go
package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// ketQuaGia là kết quả một check giả trả về: entry, hoặc lỗi thô.
type ketQuaGia struct {
	entry map[string]any
	err   error
}

// entryUpTuGolden lấy entry "up" của từng indicator từ CHÍNH golden
// health-ready (chụp từ NestJS thật), không gõ tay: check giả trả đúng thứ
// NestJS trả khi mọi thứ up.
func entryUpTuGolden(t *testing.T) map[string]map[string]any {
	t.Helper()
	rec, err := golden.Load("health-ready")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := rec.Body.(map[string]any)
	data, _ := body["data"].(map[string]any)
	details, _ := data["details"].(map[string]any)
	out := make(map[string]map[string]any, len(details))
	for ten, v := range details {
		entry, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("golden health-ready: data.details.%s không phải object: %#v", ten, v)
		}
		out[ten] = entry
	}
	if len(out) == 0 {
		t.Fatal("golden health-ready: data.details rỗng")
	}
	return out
}

// Ready phải cho đúng response NestJS ở từng kịch bản, lấy từ golden:
//   - health-ready: chụp từ app NestJS thật (scripts/capture-golden.sh);
//   - health-ready-{db,redis,rabbitmq,elasticsearch}-down,
//     health-ready-shutting-down: chụp bằng scripts/probe/p-health-down.mjs
//     từ app Nest tối giản (spec §7.7).
//
// Hai nhánh lỗi của NestJS KHÁC status (health-check-executor.service.js):
// indicator ném HealthCheckError ⇒ 503 "Service Unavailable Exception";
// indicator ném lỗi thô (Prisma, ioredis) ⇒ executor ném tiếp ⇒
// HttpExceptionFilter ⇒ 500 "Internal server error". Readiness=false ⇒ 503
// TRƯỚC mọi indicator (health.controller.ts:52-60).
//
// Indicator được thay bằng check giả: bài này khoá cách Ready GOM kết quả.
// Indicator thật nào ném lỗi thô thì checks_test.go khoá bằng driver thật.
// Header của middleware.Base (helmet, CORS) không do handler đặt;
// cmd/api/router_test.go khoá chúng qua golden health-live.
func TestReady_KhopGoldenNestJS(t *testing.T) {
	up := entryUpTuGolden(t)
	loiTho := errors.New("dial tcp 127.0.0.1:1: connect: connection refused")

	var tenThat []string
	for _, c := range readyChecks(Deps{}) {
		tenThat = append(tenThat, c.name)
	}

	tests := []struct {
		ten      string
		golden   string
		notReady bool
		// daoThuTu: chạy indicator theo thứ tự ngược, để indicator down đứng
		// TRƯỚC indicator lỗi thô.
		daoThuTu bool
		ghiDe    map[string]ketQuaGia
	}{
		{ten: "mọi indicator up", golden: "health-ready"},
		{
			ten: "DB sập: lỗi thô ⇒ 500", golden: "health-ready-db-down",
			ghiDe: map[string]ketQuaGia{"database": {err: loiTho}},
		},
		{
			ten: "Redis sập: lỗi thô ⇒ 500", golden: "health-ready-redis-down",
			ghiDe: map[string]ketQuaGia{"redis": {err: loiTho}},
		},
		{
			ten: "RabbitMQ down ⇒ 503", golden: "health-ready-rabbitmq-down",
			ghiDe: map[string]ketQuaGia{"rabbitmq": {entry: map[string]any{"status": "down", "connected": false}}},
		},
		{
			ten: "Elasticsearch down ⇒ 503", golden: "health-ready-elasticsearch-down",
			ghiDe: map[string]ketQuaGia{"elasticsearch": {entry: map[string]any{"status": "down", "message": "connection refused"}}},
		},
		{
			// Probe ca db-down+rabbitmq-down: NestJS trả ĐÚNG response của
			// db-down (so cả byte body) — lỗi thô thắng HealthCheckError bất
			// kể thứ tự, vì executor ném ngay ở lỗi thô đầu tiên nó gặp.
			ten: "RabbitMQ down đứng trước DB sập: vẫn 500", golden: "health-ready-db-down",
			daoThuTu: true,
			ghiDe: map[string]ketQuaGia{
				"database": {err: loiTho},
				"rabbitmq": {entry: map[string]any{"status": "down", "connected": false}},
			},
		},
		{ten: "đang shutdown ⇒ 503, không gọi indicator nào", golden: "health-ready-shutting-down", notReady: true},
	}

	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			rec, err := golden.Load(tc.golden)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Request.Method != http.MethodGet || rec.Request.Path != "/api/v1/health/ready" {
				t.Fatalf("golden %q ghi %s %s, không phải GET /api/v1/health/ready",
					tc.golden, rec.Request.Method, rec.Request.Path)
			}

			daGoi := map[string]bool{}
			var checks []check
			for _, ten := range tenThat {
				kq, co := tc.ghiDe[ten]
				if !co {
					e, ok := up[ten]
					if !ok {
						t.Fatalf("golden health-ready không có indicator %q mà readyChecks có", ten)
					}
					kq = ketQuaGia{entry: e}
				}
				checks = append(checks, check{name: ten, fn: func(context.Context) (map[string]any, error) {
					daGoi[ten] = true
					return kq.entry, kq.err
				}})
			}
			if tc.daoThuTu {
				slices.Reverse(checks)
			}

			rd := lifecycle.NewReadiness()
			if tc.notReady {
				rd.MarkNotReady()
			}
			h := &Handler{d: Deps{Readiness: rd}, checks: checks}

			w := httptest.NewRecorder()
			h.Ready(w, httptest.NewRequest(http.MethodGet, rec.Request.Path, nil))

			if w.Code != rec.Status {
				t.Errorf("status = %d, golden NestJS = %d; body Go: %s", w.Code, rec.Status, w.Body.Bytes())
			}
			var got any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("body Go không phải JSON (%v): %q", err, w.Body.Bytes())
			}
			chuanHoaThanLoi(got)
			chuanHoaThanLoi(rec.Body)
			if !reflect.DeepEqual(got, rec.Body) {
				t.Errorf("body khác golden:\n  Go     = %#v\n  golden = %#v", got, rec.Body)
			}
			for _, k := range []string{"cache-control", "content-type"} {
				want, co := rec.Headers[k]
				if !co {
					t.Fatalf("golden %q không có header %q", tc.golden, k)
				}
				if g := w.Header().Get(k); g != want {
					t.Errorf("header %s = %q, golden NestJS = %q", k, g, want)
				}
			}
			if tc.notReady && len(daGoi) > 0 {
				t.Errorf("đang shutdown mà vẫn gọi indicator %v — NestJS ném 503 trước health.check", daGoi)
			}
		})
	}
}

// chuanHoaThanLoi bỏ khỏi thân lỗi (đã parse) các phần không so được giữa hai
// runtime: correlationId (id của request, shadow cũng bỏ qua) và thông điệp
// lỗi của client ES trong entry elasticsearch down (Node: "connect
// ECONNREFUSED …", Go: lỗi của net/http). Trả entry ES down đã bỏ (nil nếu
// không có) để test kiểm riêng.
func chuanHoaThanLoi(body any) map[string]any {
	m, ok := body.(map[string]any)
	if !ok {
		return nil
	}
	delete(m, "correlationId")
	dt, _ := m["details"].(map[string]any)
	if dt == nil {
		return nil
	}
	ds, _ := dt["details"].(map[string]any)
	es, _ := ds["elasticsearch"].(map[string]any)
	if es == nil || es["status"] != "down" {
		return nil
	}
	if _, co := es["message"]; co {
		es["message"] = "<lỗi client ES>"
	}
	return es
}

// Golden JSON không giữ thứ tự khoá, nên thứ tự trong thân 200 khoá riêng bằng
// bytes chụp từ Nest 7919b98 chạy thật (diễn tập cắt SP6 lát 1): indicator theo
// thứ tự kiểm, status đứng đầu mỗi entry.
func TestReady_200_TungByteNhuNest(t *testing.T) {
	const muon = `{"success":true,"data":{"status":"ok","info":{"database":{"status":"up"},"redis":{"status":"up"},"rabbitmq":{"status":"up","connected":true},"elasticsearch":{"status":"up","cluster":"green"}},"error":{},"details":{"database":{"status":"up"},"redis":{"status":"up"},"rabbitmq":{"status":"up","connected":true},"elasticsearch":{"status":"up","cluster":"green"}}},"msg":"Thao tác thành công"}`
	entry := map[string]map[string]any{
		"database":      {"status": "up"},
		"redis":         {"status": "up"},
		"rabbitmq":      {"status": "up", "connected": true},
		"elasticsearch": {"status": "up", "cluster": "green"},
	}
	var checks []check
	for _, c := range readyChecks(Deps{}) {
		checks = append(checks, check{name: c.name, fn: func(context.Context) (map[string]any, error) { return entry[c.name], nil }})
	}
	h := &Handler{d: Deps{Readiness: lifecycle.NewReadiness()}, checks: checks}
	w := httptest.NewRecorder()
	h.Ready(w, httptest.NewRequest(http.MethodGet, "/api/v1/health/ready", nil))
	if got := strings.TrimSuffix(w.Body.String(), "\n"); w.Code != http.StatusOK || got != muon {
		t.Errorf("%d\n  Go   = %s\n  Nest = %s", w.Code, got, muon)
	}
}
