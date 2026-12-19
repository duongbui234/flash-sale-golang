package health

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// Chỉ thay các dependency ngoài ES; giữ nguyên client, indicator và handler ES.
func handlerESThu(t *testing.T, url string) *Handler {
	t.Helper()
	c, err := es.New(&config.Config{ElasticsearchNode: url, ElasticsearchMaxRetries: 0})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(Deps{ES: c, Readiness: lifecycle.NewReadiness()})
	up := entryUpTuGolden(t)
	for i, c := range h.checks {
		if c.name != "elasticsearch" {
			entry := up[c.name]
			h.checks[i].fn = func(context.Context) (map[string]any, error) { return entry, nil }
		}
	}
	return h
}

func soResponseES(t *testing.T, w *httptest.ResponseRecorder, cluster string) {
	t.Helper()
	id := "health-ready"
	if cluster == "" {
		id = "health-ready-elasticsearch-down"
	}
	rec, err := golden.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if cluster != "" {
		data := rec.Body.(map[string]any)["data"].(map[string]any)
		for _, key := range []string{"info", "details"} {
			data[key].(map[string]any)["elasticsearch"].(map[string]any)["cluster"] = cluster
		}
	}
	if w.Code != rec.Status {
		t.Fatalf("status = %d, muốn %d; body: %s", w.Code, rec.Status, w.Body.String())
	}
	var body any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	esGo := chuanHoaThanLoi(body)
	if esNest := chuanHoaThanLoi(rec.Body); esGo != nil && esNest != nil {
		// Cluster red: Nest ném HealthCheckError với {status:down,
		// cluster:red}; mất kết nối: {status:down, message}. Golden chụp ca
		// mất kết nối, nên ca red so entry riêng.
		if c, co := esGo["cluster"]; co {
			if c != "red" {
				t.Errorf("entry ES down = %v", esGo)
			}
			delete(esGo, "cluster")
			esGo["message"] = esNest["message"]
		}
	}
	if !reflect.DeepEqual(body, rec.Body) {
		t.Errorf("envelope = %#v, muốn %#v", body, rec.Body)
	}
	for _, key := range []string{"cache-control", "content-type"} {
		if got := w.Header().Get(key); got != rec.Headers[key] {
			t.Errorf("header %s = %q, muốn %q", key, got, rec.Headers[key])
		}
	}
}

// Bắt lỗi bỏ kiểm tra màu cluster hoặc giữ trạng thái down sau khi ES phục hồi.
func TestReady_ESLoiRoiPhucHoi_CungHandler(t *testing.T) {
	var state atomic.Int32
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/_cluster/health" {
			t.Errorf("request ES = %s %s", r.Method, r.URL.Path)
		}
		if state.Load() == 0 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		cluster := []string{"", "red", "yellow", "green"}[state.Load()]
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"status":%q}`, cluster)
	}))
	t.Cleanup(srv.Close)
	h := handlerESThu(t, srv.URL)
	for i, cluster := range []string{"", "red", "yellow", "green", "red", "green"} {
		state.Store(map[string]int32{"": 0, "red": 1, "yellow": 2, "green": 3}[cluster])
		w := httptest.NewRecorder()
		h.Ready(w, httptest.NewRequest(http.MethodGet, "/api/v1/health/ready", nil))
		want := cluster
		if cluster == "red" {
			want = ""
		}
		soResponseES(t, w, want)
		if got := requests.Load(); got != int32(i+1) {
			t.Fatalf("số request ES = %d, muốn %d (không retry/cache)", got, i+1)
		}
	}
}

// Bắt lỗi mất deadline của handler, mất deadline caller hoặc bỏ truyền cancellation tới ES.
func TestReady_ESDeadlineVaCancellation(t *testing.T) {
	for _, mode := range []string{"handler-5s", "caller-deadline", "caller-cancel"} {
		t.Run(mode, func(t *testing.T) {
			started := make(chan struct{})
			aborted := make(chan struct{})
			release := make(chan struct{})
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if requests.Add(1) == 1 {
					close(started)
				}
				select {
				case <-r.Context().Done():
					if requests.Load() == 1 {
						close(aborted)
					}
				case <-release:
				}
			}))
			t.Cleanup(srv.Close)
			t.Cleanup(func() { close(release) })
			h := handlerESThu(t, srv.URL)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "caller-deadline" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 250*time.Millisecond)
				defer stop()
			}
			// Ghi deadline ngay tại indicator thật; không thêm deadline cho HTTP client.
			var remaining time.Duration
			for i, c := range h.checks {
				if c.name == "elasticsearch" {
					h.checks[i].fn = func(ctx context.Context) (map[string]any, error) {
						if deadline, ok := ctx.Deadline(); ok {
							remaining = time.Until(deadline)
						}
						return c.fn(ctx)
					}
				}
			}
			w := httptest.NewRecorder()
			done := make(chan struct{})
			begin := time.Now()
			go func() {
				defer close(done)
				h.Ready(w, httptest.NewRequest(http.MethodGet, "/api/v1/health/ready", nil).WithContext(ctx))
			}()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("ES không nhận request")
			}
			if mode == "caller-cancel" {
				cancel()
			}
			limit := 2 * time.Second
			if mode == "handler-5s" {
				limit = 7 * time.Second
			}
			select {
			case <-done:
			case <-time.After(limit):
				t.Fatal("Ready không kết thúc trong giới hạn")
			}
			elapsed := time.Since(begin)
			if mode == "handler-5s" && (remaining < 4*time.Second || remaining > 5*time.Second || elapsed < 4*time.Second) {
				t.Errorf("deadline handler: remaining=%s, elapsed=%s; muốn khoảng 5 giây", remaining, elapsed)
			}
			if mode == "caller-deadline" && (remaining <= 0 || remaining > 250*time.Millisecond || elapsed < 200*time.Millisecond) {
				t.Errorf("deadline caller: remaining=%s, elapsed=%s", remaining, elapsed)
			}
			soResponseES(t, w, "")
			select {
			case <-aborted:
			case <-time.After(time.Second):
				t.Error("request tới ES không bị hủy")
			}
			if got := requests.Load(); got != 1 {
				t.Errorf("số request ES = %d, muốn 1", got)
			}
		})
	}
}
