package search

import (
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// New nối Redis, ES và logger của Deps vào service và helper cache.
func TestNew_NoiDeps(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1"})
	defer rdb.Close()
	esc, err := es.New(&config.Config{ElasticsearchNode: "http://127.0.0.1:9"})
	if err != nil {
		t.Fatal(err)
	}
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, ok := New(Deps{Redis: rdb, ES: esc, Log: l}).h.svc.(*service)
	if !ok {
		t.Fatalf("handler không giữ *service")
	}
	if s.rdb != rdb || s.es != timKiemES(esc) || s.log != l || s.cache.rdb != rdb || s.cache.log != l {
		t.Errorf("service = %+v, cache = %+v; muốn Redis, ES, logger của Deps", s, s.cache)
	}
}

// Mount gắn đúng một route GET /search/suggest (bên dưới /api/v1), bọc
// PublicTB("suggest"): tên bucket lạ thì panic lúc dựng, nên cấu hình thiếu
// bucket suggest làm Mount panic.
func TestMount_MotRouteSuggest(t *testing.T) {
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	g := guard.Set{
		Limiter: ratelimit.New(nil, 100, time.Minute, l),
		TB:      ratelimit.NewTokenBucket(nil, ratelimit.CauHinhTokenBucket(&config.Config{}), l),
	}
	r := chi.NewRouter()
	New(Deps{Guards: g}).Mount(r)
	var routes []string
	_ = chi.Walk(r, func(method, route string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		if len(mws) != 1 {
			t.Errorf("%s %s có %d middleware, muốn 1 (PublicTB)", method, route, len(mws))
		}
		return nil
	})
	if len(routes) != 1 || routes[0] != "GET /search/suggest" {
		t.Errorf("route = %q, muốn [GET /search/suggest]", routes)
	}

	thieu := guard.Set{
		Limiter: g.Limiter,
		TB:      ratelimit.NewTokenBucket(nil, ratelimit.TokenBucketConfig{}, l),
	}
	defer func() {
		if recover() == nil {
			t.Error("Mount với TokenBucket không có bucket suggest không panic")
		}
	}()
	New(Deps{Guards: thieu}).Mount(chi.NewRouter())
}
