package search

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// New nối Redis, ES, logger của Deps vào service và helper cache, và dựng
// store popular (sqlc searchdb) trên Pool với hạn chờ lấy kết nối
// pg.HanLayKetNoi (như connectionTimeoutMillis của Nest). Ba phụ thuộc của
// /search: một breaker, store FTS trên Pool (lấy kết nối 10 s, câu 8 s), bộ
// ghi search_log trên CHÍNH store của popular, cũng là bộ ghi mà ChoGhiLog
// chờ.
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
	m := New(Deps{Pool: pool, Redis: rdb, ES: esc, Log: l})
	s, ok := m.h.svc.(*service)
	if !ok {
		t.Fatalf("handler không giữ *service")
	}
	if s.rdb != rdb || s.es != timKiemES(esc) || s.log != l || s.cache.rdb != rdb || s.cache.log != l {
		t.Errorf("service = %+v, cache = %+v; muốn Redis, ES, logger của Deps", s, s.cache)
	}
	st, ok := s.kho.(*store)
	if !ok || st.nguon != (poolCoHan{pool: pool, han: pg.HanLayKetNoi}) {
		t.Errorf("kho = %#v, muốn *store trên poolCoHan{Pool của Deps, pg.HanLayKetNoi}", s.kho)
	}
	if s.ngat == nil {
		t.Error("service không có breaker")
	}
	if f, ok := s.fts.(*storeFTS); !ok || f.nguon != (poolCoHan{pool: pool, han: pg.HanLayKetNoi}) || f.han != pg.TimeoutTruyVanDong {
		t.Errorf("fts = %#v, muốn newStoreFTS(Pool của Deps)", s.fts)
	}
	g, ok := s.ghiLog.(*ghiSearchLog)
	if !ok || g != m.ghiLog || g.kho != khoSearchLog(st) || g.log != l || g.han != hanGhiSearchLog {
		t.Errorf("ghiLog = %#v, muốn moiGhiSearchLog(store của popular, logger của Deps), chung với Module", s.ghiLog)
	}
}

// Breaker của module là es-search: hết giờ ở 1500 ms (đồng hồ giả của
// synctest), cùng một breaker cho mọi request (volume 5 rồi mở).
func TestNew_BreakerESSearch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).h.svc.(*service)
		batDau := time.Now()
		err := s.ngat.Do(context.Background(), func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		if err == nil || err.Error() != "Timed out after 1500ms" || time.Since(batDau) != 1500*time.Millisecond {
			t.Errorf("Do = %v sau %v, muốn Timed out after 1500ms sau 1500ms", err, time.Since(batDau))
		}
		for range 4 {
			_ = s.ngat.Do(context.Background(), func(context.Context) error { return errors.New("es sập") })
		}
		if err := s.ngat.Do(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, breaker.ErrOpen) {
			t.Errorf("sau 5 lỗi: Do = %v, muốn ErrOpen", err)
		}
	})
}

// ChoGhiLog chờ lần ghi search_log đang chạy của module: chưa xong thì trả
// lỗi khi ctx hết hạn; xong thì trả nil.
func TestModule_ChoGhiLog(t *testing.T) {
	m := New(Deps{})
	kho := &khoLogGia{mo: make(chan struct{})}
	m.ghiLog.kho = kho
	m.ghiLog.ghi(context.Background(), timKiemDTO{Q: "seed", Sort: sapXepMacDinh, Limit: soMucMacDinh}, 1)
	ctx, huy := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer huy()
	if err := m.ChoGhiLog(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("ChoGhiLog khi lần ghi chưa xong = %v, muốn hết hạn", err)
	}
	close(kho.mo)
	if err := m.ChoGhiLog(context.Background()); err != nil {
		t.Errorf("ChoGhiLog = %v", err)
	}
	kho.mu.Lock()
	defer kho.mu.Unlock()
	if len(kho.dong) != 1 || kho.dong[0].query != "seed" {
		t.Errorf("store nhận %+v, muốn một dòng seed", kho.dong)
	}
}

type quyenHet struct{}

func (quyenHet) CoQuyen(context.Context, string, authz.Permission) (bool, error) { return true, nil }

// Mount gắn đúng sáu route bên dưới /api/v1: ba route quản trị bọc
// ProtectedCSRF (hai route ghi thêm KhongHuyCtx), và GET /search bọc
// PublicTB("search"), GET /search/popular bọc PublicTB("popular"), GET
// /search/suggest bọc PublicTB("suggest"). Tên
// bucket lạ thì panic lúc dựng, nên cấu hình thiếu bucket nào của ba route
// cũng làm Mount panic.
func TestMount_SauRouteSearch(t *testing.T) {
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	g := guard.Set{
		Limiter: ratelimit.New(nil, 100, time.Minute, l, nil),
		TB:      ratelimit.NewTokenBucket(nil, ratelimit.CauHinhTokenBucket(&config.Config{}), l, nil),
		Quyen:   quyenHet{},
	}
	r := chi.NewRouter()
	New(Deps{Guards: g}).Mount(r)
	var routes []string
	_ = chi.Walk(r, func(method, route string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		muon := 1
		if method == http.MethodPost {
			muon = 2
		}
		if len(mws) != muon {
			t.Errorf("%s %s có %d middleware, muốn %d", method, route, len(mws), muon)
		}
		return nil
	})
	slices.Sort(routes)
	if muon := []string{"GET /admin/search/dlq/size", "GET /search", "GET /search/popular", "GET /search/suggest",
		"POST /admin/search/dlq/replay", "POST /admin/search/reindex"}; !slices.Equal(routes, muon) {
		t.Errorf("route = %q, muốn %q", routes, muon)
	}

	for _, thieu := range []string{"search", "suggest", "popular"} {
		cfg := ratelimit.CauHinhTokenBucket(&config.Config{})
		delete(cfg.Buckets, thieu)
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Mount với TokenBucket không có bucket %s không panic", thieu)
				}
			}()
			New(Deps{Guards: guard.Set{Limiter: g.Limiter, TB: ratelimit.NewTokenBucket(nil, cfg, l, nil), Quyen: g.Quyen}}).Mount(chi.NewRouter())
		}()
	}
}
