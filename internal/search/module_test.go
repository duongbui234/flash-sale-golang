package search

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// New nối Redis, ES, logger của Deps vào service và helper cache, và dựng
// store popular (sqlc searchdb) trên Pool với hạn chờ lấy kết nối
// pg.HanLayKetNoi (như connectionTimeoutMillis của Nest).
func TestNew_NoiDeps(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1"})
	defer rdb.Close()
	esc, err := es.New(&config.Config{ElasticsearchNode: "http://127.0.0.1:9"})
	if err != nil {
		t.Fatal(err)
	}
	// pgxpool không nối lúc dựng: cổng 1 không ai nghe cũng được.
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: "postgresql://u:p@127.0.0.1:1/flashsale"})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, ok := New(Deps{Pool: pool, Redis: rdb, ES: esc, Log: l}).h.svc.(*service)
	if !ok {
		t.Fatalf("handler không giữ *service")
	}
	if s.rdb != rdb || s.es != timKiemES(esc) || s.log != l || s.cache.rdb != rdb || s.cache.log != l {
		t.Errorf("service = %+v, cache = %+v; muốn Redis, ES, logger của Deps", s, s.cache)
	}
	if st, ok := s.kho.(*store); !ok || st.nguon != (poolCoHan{pool: pool, han: pg.HanLayKetNoi}) {
		t.Errorf("kho = %#v, muốn *store trên poolCoHan{Pool của Deps, pg.HanLayKetNoi}", s.kho)
	}
}

// Mount gắn đúng hai route bên dưới /api/v1 — GET /search/popular bọc
// PublicTB("popular"), GET /search/suggest bọc PublicTB("suggest") — mỗi
// route một middleware. Tên bucket lạ thì panic lúc dựng, nên cấu hình thiếu
// bucket nào của hai route cũng làm Mount panic.
func TestMount_HaiRouteSearch(t *testing.T) {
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
	slices.Sort(routes)
	if muon := []string{"GET /search/popular", "GET /search/suggest"}; !slices.Equal(routes, muon) {
		t.Errorf("route = %q, muốn %q", routes, muon)
	}

	for _, thieu := range []string{"suggest", "popular"} {
		cfg := ratelimit.CauHinhTokenBucket(&config.Config{})
		delete(cfg.Buckets, thieu)
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Mount với TokenBucket không có bucket %s không panic", thieu)
				}
			}()
			New(Deps{Guards: guard.Set{Limiter: g.Limiter, TB: ratelimit.NewTokenBucket(nil, cfg, l)}}).Mount(chi.NewRouter())
		}()
	}
}
