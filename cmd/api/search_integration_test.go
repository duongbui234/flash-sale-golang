// cmd/api/search_integration_test.go
//
// GET /api/v1/search trên router THẬT, Redis THẬT, Postgres THẬT và ES giả
// (spec SP1 §13.B "Luồng", "Khi nào chạy FTS", "Cache v2", "search_log";
// Review Focus (1), (5) của plan 1d.2 ở mức route):
//   - trượt: GET → SET NX khoá → ES (body Go trùng body Nest, esGia kiểm) →
//     SET … EX 60 → Lua nhả khoá; key là key Nest (corpus body của Task 2)
//     thêm "v2:"; data trùng data của Nest (corpus map của Task 2); lần sau
//     (HEAD, "/" cuối) trúng cache; search_log một dòng mỗi 200, kể cả HEAD
//     và trúng cache (NB-013);
//   - ES sập (cổng chết) ⇒ FTS trên product_view thật: data degraded, KHÔNG
//     SET (vẫn GET, khoá, nhả); FTS lỗi (shopId=abc ⇒ 22P02) ⇒ 500, không
//     dòng search_log; emptyResult ⇒ 200 và có dòng;
//   - mirror: không lệnh Redis nào, không key search:v2:*/lock:*, không dòng
//     search_log — cả nhánh ES lẫn FTS;
//   - 400 và 429 TokenBucket: không gọi ES, không dòng search_log;
//   - qua chuanBiGoldenSearch (đường replay golden của Task 7) trên DB chỉ
//     đọc như poolFixtureChiDoc: `es: chet` ⇒ FTS, INSERT search_log bị DB
//     từ chối (25006) thì nuốt, response không đổi.
//
// Redis của router là DB RIÊNG của replay golden search (dbRedisGoldenSearch,
// dưới khoá file DB 15), như test suggest và popular. Postgres là
// database trắng của testdb với partition search_log tháng hiện tại
// (taoPartitionThu) và bốn dòng product_view. Bộ ghi search_log được chờ bằng
// chính hàm mà mountSearch đăng ký qua routerDeps.ChoPha2.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// Corpus của Task 2 (internal/search/testdata, sinh bằng code Nest thật): body
// ES Nest gửi và key cache Nest dùng cho từng path; response ES dev và `data`
// Nest trả cho từng path.
const (
	corpusBodyESTimKiem = "../../internal/search/testdata/body-es-search.jsonl"
	corpusMapESTimKiem  = "../../internal/search/testdata/map-es-search.jsonl"
	// pathESThu: một path 200 của cả hai corpus (dòng es-dev-11): 3 item.
	pathESThu = "/api/v1/search?q=seed&sort=price_asc&limit=3"
	// hashLocGiaTang: filters_hash của {"sort":"price_asc"}.
	hashLocGiaTang = "654e2ce17db273673e71b040c2a5d099"
	// hashLocMacDinh: filters_hash của {"sort":"relevance"} (vector spec §13.B).
	hashLocMacDinh = "10825ba9b057c6bd95bbc5cec97e6aa1"
)

// dongCorpusTheoPath: dòng đầu có path của một corpus JSONL, giải vào v.
func dongCorpusTheoPath(t *testing.T, file, path string, v any) {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var p struct{ Path string }
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if p.Path == path {
			if err := json.Unmarshal(sc.Bytes(), v); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("%s không có path %s (%v)", file, path, sc.Err())
}

// esThuNest: VCR của pathESThu (body Nest, response ES dev), key cache Nest
// (search:result:<h>) và `data` Nest trả.
func esThuNest(t *testing.T) (golden.VCR, string, string) {
	t.Helper()
	var b struct {
		Body      json.RawMessage
		CacheKeys []string
	}
	dongCorpusTheoPath(t, corpusBodyESTimKiem, pathESThu, &b)
	var m struct{ EsRaw, Data string }
	dongCorpusTheoPath(t, corpusMapESTimKiem, pathESThu, &m)
	if len(b.CacheKeys) != 1 || !strings.HasPrefix(b.CacheKeys[0], "search:result:") {
		t.Fatalf("cacheKeys = %q", b.CacheKeys)
	}
	v := golden.VCR{
		Path:     pathESThu,
		Request:  golden.VCRRequest{Index: "products", Body: b.Body},
		Response: golden.VCRResponse{Status: 200, Body: json.RawMessage(m.EsRaw)},
	}
	return v, strings.Replace(b.CacheKeys[0], "search:", "search:v2:", 1), m.Data
}

// ftsHaiDong: data degraded của q=seed trên bốn dòng của chenProductViewThu:
// hai dòng khớp (ts_rank bằng nhau ⇒ theo id), dòng NULL giá ra 0, slug vắng
// ra id, thumbnail vắng ra "".
const ftsHaiDong = `{"items":[` +
	`{"productId":"5b1e0000-0000-7000-8000-000000000001","shopId":"5b1e0000-0000-7000-8000-00000000a001","name":"Seed alpha","slug":"seed-alpha","thumbnailUrl":"https://img/1.jpg","minPrice":120000.5,"maxPrice":150000,"avgRating":4.5,"reviewCount":3,"soldCount":10,"isFlashSale":false},` +
	`{"productId":"5b1e0000-0000-7000-8000-000000000002","shopId":"5b1e0000-0000-7000-8000-00000000a001","name":"Seed beta","slug":"5b1e0000-0000-7000-8000-000000000002","thumbnailUrl":"","minPrice":0,"maxPrice":0,"avgRating":0,"reviewCount":0,"soldCount":0,"isFlashSale":true}],` +
	`"totalEstimate":2,"nextCursor":null,"facets":null,"didYouMean":null,"degraded":true,` +
	`"degradedReason":"search_engine_unavailable","backend":"postgres-fts"}`

// chenProductViewThu chèn bốn dòng product_view: hai dòng khớp "seed", một
// dòng không khớp, một dòng khớp nhưng đã xoá.
func chenProductViewThu(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), `INSERT INTO catalog.product_view
		(id, name, shop_name, status, deleted, shop_id, category_id, min_price, max_price, avg_rating,
		 review_count, is_flash_sale, slug, thumbnail_url, sold_count, created_at, updated_at) VALUES
		('5b1e0000-0000-7000-8000-000000000001', 'Seed alpha', 'Shop A', 1, 0, '5b1e0000-0000-7000-8000-00000000a001', '5b1e0000-0000-7000-8000-00000000c001',
		 120000.5000, 150000.0000, 4.50, 3, false, 'seed-alpha', 'https://img/1.jpg', 10, '2026-09-30 10:00:00', '2026-09-30 10:00:00'),
		('5b1e0000-0000-7000-8000-000000000002', 'Seed beta', 'Shop A', 1, 0, '5b1e0000-0000-7000-8000-00000000a001', NULL,
		 NULL, NULL, NULL, 0, true, NULL, NULL, 0, '2026-09-30 10:00:00', '2026-09-30 10:00:00'),
		('5b1e0000-0000-7000-8000-000000000003', 'Other gamma', 'Shop A', 1, 0, '5b1e0000-0000-7000-8000-00000000a001', NULL,
		 1.0000, 1.0000, 1.00, 1, false, 'other', '', 1, '2026-09-30 10:00:00', '2026-09-30 10:00:00'),
		('5b1e0000-0000-7000-8000-000000000004', 'Seed deleted', 'Shop A', 1, 1, '5b1e0000-0000-7000-8000-00000000a001', NULL,
		 1.0000, 1.0000, 1.00, 1, false, 'seed-deleted', '', 1, '2026-09-30 10:00:00', '2026-09-30 10:00:00')`); err != nil {
		t.Fatalf("chèn product_view: %v", err)
	}
}

// moiTruongTimKiem: router thật trên Redis DB riêng, database trắng (partition
// search_log tháng này, product_view thử), ES giả hay cổng chết, qua server
// thật với IP riêng.
type moiTruongTimKiem struct {
	rdb  *goredis.Client
	pool *pgxpool.Pool
	lenh *lenhRedis
	srv  *httptest.Server
	ip   string
	cho  []func(context.Context) error // việc pha 2 mà mountSearch đăng ký
	obs  *obs.Obs                      // registry của router: /api/v1/metrics
}

// moTimKiem dựng môi trường. vcr nil ⇒ ES trỏ cổng chết (diaChiESChet).
func moTimKiem(t *testing.T, vcr *golden.VCR) *moiTruongTimKiem {
	t.Helper()
	d, _ := depsRedisThat(t)
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó.
	t.Cleanup(pool.Close)
	taoPartitionThu(t, db.Conn)
	chenProductViewThu(t, db.Conn)
	rdb := redisGoldenSearch(t, d.Cfg)
	datRedisGoldenSearch(t, rdb, golden.Request{ID: "search-integration", Method: http.MethodGet, Path: "/api/v1/search"})
	m := &moiTruongTimKiem{rdb: rdb, pool: pool, lenh: &lenhRedis{}, obs: d.Obs}
	rdb.AddHook(m.lenh)
	d.Redis, d.Pool = rdb, pool
	url := diaChiESChet
	if vcr != nil {
		url = taoESGia(t, *vcr, false, d.Cfg.ElasticsearchMaxRetries).URL()
	}
	d.ES = clientESToi(t, d.Cfg, url)
	d.ChoPha2 = func(ten string, cho func(context.Context) error) {
		switch ten {
		case "drain-search-log":
			m.cho = append(m.cho, cho)
		case "drain-audit": // bộ ghi audit của iam (wire_iam.go): route search không ghi audit
		default:
			t.Errorf("ChoPha2 nhận %q, muốn drain-search-log hay drain-audit", ten)
		}
	}
	m.ip = ipRieng(t, rdb, "/api/v1/search", "/api/v1/search/")
	h := buildRouter(d)
	if len(m.cho) != 1 {
		t.Fatalf("mountSearch đăng ký %d việc pha 2, muốn 1", len(m.cho))
	}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = m.ip + ":40000"
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *moiTruongTimKiem) goi(t *testing.T, method, path string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	resp, body := replayQuaServer(t, m.srv, golden.Request{Method: method, Path: path, Headers: headers})
	return resp, string(body)
}

// dongLogThu: "query|filters_hash|result_count|source" của mọi dòng
// search_log theo query rồi created_at (user_id, session_id phải NULL —
// NB-014), sau khi chờ bộ ghi như pha 2 của lifecycle.
func (m *moiTruongTimKiem) dongLogThu(t *testing.T) []string {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
	defer huy()
	for _, cho := range m.cho {
		if err := cho(ctx); err != nil {
			t.Fatalf("chờ bộ ghi search_log: %v", err)
		}
	}
	rows, err := m.pool.Query(context.Background(), `SELECT query || '|' || coalesce(filters_hash, 'NULL') || '|' || result_count
		|| '|' || coalesce(source, 'NULL') || CASE WHEN user_id IS NULL AND session_id IS NULL THEN '' ELSE '|CÓ user/session' END
		FROM search.search_log ORDER BY query, created_at`)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// logAnToan: đích log dùng chung giữa goroutine của server, bộ ghi
// search_log và test.
type logAnToan struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logAnToan) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logAnToan) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func okTimKiem(data string) string {
	return `{"success":true,"data":` + data + `,"msg":"Thao tác thành công"}`
}

// dataTuThan: `data` của envelope 200, qua jsjson.Normalize (bỏ escape HTML
// của json.Marshal — ID-009) để so với JSON.stringify của Nest.
func dataTuThan(t *testing.T, body string) string {
	t.Helper()
	var e struct{ Data json.RawMessage }
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatalf("thân không phải envelope: %s", body)
	}
	n, err := jsjson.Normalize(e.Data)
	if err != nil {
		t.Fatal(err)
	}
	return string(n)
}

// Trượt rồi trúng qua route: body ES trùng body Nest (esGia so, đúng 1 lượt),
// data trùng data Nest, đúng chuỗi lệnh layHoacTinh với key Nest + "v2:" và
// TTL 60 s, khoá đã nhả, header TokenBucket search (60); HEAD và "/" cuối
// trúng cache (chỉ GET); search_log ba dòng (GET, HEAD, GET "/" cuối) với
// filters_hash của {"sort":"price_asc"}, result_count 3.
func TestTimKiem_RouterThat_TruotRoiTrung(t *testing.T) {
	v, khoa, dataNest := esThuNest(t)
	m := moTimKiem(t, &v)
	ctx := context.Background()

	resp, body := m.goi(t, http.MethodGet, pathESThu, nil)
	if resp.StatusCode != 200 || dataTuThan(t, body) != dataNest {
		t.Fatalf("= %d %s\nmuốn data của Nest %s", resp.StatusCode, body, dataNest)
	}
	if l, c := resp.Header.Get("X-RateLimit-Limit"), resp.Header.Get("X-RateLimit-Remaining"); l != "60" || c != "59" {
		t.Errorf("X-RateLimit-Limit/Remaining = %q/%q, muốn 60/59", l, c)
	}
	var e struct{ Data json.RawMessage }
	_ = json.Unmarshal([]byte(body), &e)
	soLenh(t, m.lenh.layVaXoa(true),
		"get "+khoa,
		"set lock:"+khoa+" <uuid> ex 5 nx",
		"set "+khoa+" "+string(e.Data)+" ex 60",
		"eval <lua> 1 lock:"+khoa+" <uuid>",
	)
	if v, err := m.rdb.Get(ctx, khoa).Result(); err != nil || v != string(e.Data) {
		t.Errorf("GET %s = %q (%v), muốn đúng byte data trên dây", khoa, v, err)
	}
	if ttl := m.rdb.TTL(ctx, khoa).Val(); ttl <= 50*time.Second || ttl > 60*time.Second {
		t.Errorf("TTL = %v, muốn ≈ 60 s", ttl)
	}
	if n := m.rdb.Exists(ctx, "lock:"+khoa).Val(); n != 0 {
		t.Error("khoá chưa được nhả")
	}
	m.lenh.layVaXoa(false)

	resp, body = m.goi(t, http.MethodHead, pathESThu, nil)
	if resp.StatusCode != 200 || body != "" || resp.Header.Get("X-RateLimit-Limit") != "60" {
		t.Errorf("HEAD = %d %q, X-RateLimit-Limit %q; muốn 200 thân rỗng, 60", resp.StatusCode, body, resp.Header.Get("X-RateLimit-Limit"))
	}
	_, lai := m.goi(t, http.MethodGet, strings.Replace(pathESThu, "/search?", "/search/?", 1), map[string]string{"Authorization": "Bearer rac"})
	if lai != okTimKiem(string(e.Data)) {
		t.Errorf("lần 3 (trúng cache, / cuối, Bearer rác) = %s", lai)
	}
	soLenh(t, m.lenh.layVaXoa(true), "get "+khoa, "get "+khoa)
	muon := "seed|" + hashLocGiaTang + "|3|search-bar"
	if ds := m.dongLogThu(t); strings.Join(ds, "\n") != strings.Join([]string{muon, muon, muon}, "\n") {
		t.Errorf("search_log = %q, muốn 3 dòng %q", ds, muon)
	}
}

// ES sập (cổng chết, sau lượt thử của client) ⇒ FTS trên product_view thật
// (Review Focus (1), (5)): data degraded đúng từng byte; GET, khoá, nhả nhưng
// KHÔNG SET; dòng search_log có result_count 2. FTS lỗi (shopId=abc ⇒
// 22P02, NB-009) ⇒ 500, không dòng mới. emptyResult (q chỉ dấu câu) ⇒ 200,
// có dòng result_count 0.
func TestTimKiem_RouterThat_ESChet_FTS(t *testing.T) {
	m := moTimKiem(t, nil)
	ctx := context.Background()
	resp, body := m.goi(t, http.MethodGet, "/api/v1/search?q=seed", nil)
	if resp.StatusCode != 200 || body != okTimKiem(ftsHaiDong) {
		t.Fatalf("= %d %s\nmuốn 200 %s", resp.StatusCode, body, okTimKiem(ftsHaiDong))
	}
	l := m.lenh.layVaXoa(true)
	if len(l) != 3 || !strings.HasPrefix(l[0], "get search:v2:result:") || !strings.HasPrefix(l[1], "set lock:search:v2:result:") ||
		!strings.HasPrefix(l[2], "eval <lua> 1 lock:search:v2:result:") {
		t.Errorf("lệnh Redis = %q, muốn GET, SET NX khoá, Lua nhả — không SET giá trị (degraded)", l)
	}
	if keys, _, err := m.rdb.Scan(ctx, 0, "*search:v2:*", 1000).Result(); err != nil || len(keys) != 0 {
		t.Errorf("SCAN *search:v2:* = %q (%v), muốn rỗng", keys, err)
	}

	resp, body = m.goi(t, http.MethodGet, "/api/v1/search?q=seed&shopId=abc", nil)
	if resp.StatusCode != 500 || !httpxtest.Khop(body, loi500Thu) || resp.Header.Get("X-RateLimit-Limit") != "60" {
		t.Errorf("shopId=abc = %d %s, X-RateLimit-Limit %q; muốn 500, 60", resp.StatusCode, body, resp.Header.Get("X-RateLimit-Limit"))
	}
	resp, body = m.goi(t, http.MethodGet, "/api/v1/search?q=...", nil)
	muonRong := `{"items":[],"totalEstimate":0,"nextCursor":null,"facets":null,"didYouMean":null,"degraded":true,` +
		`"degradedReason":"search_engine_unavailable","backend":"postgres-fts"}`
	if resp.StatusCode != 200 || body != okTimKiem(muonRong) {
		t.Errorf("q=... = %d %s", resp.StatusCode, body)
	}
	muon := []string{"...|" + hashLocMacDinh + "|0|search-bar", "seed|" + hashLocMacDinh + "|2|search-bar"}
	if ds := m.dongLogThu(t); strings.Join(ds, "\n") != strings.Join(muon, "\n") {
		t.Errorf("search_log = %q, muốn %q (không dòng nào của 500)", ds, muon)
	}
}

// Mirror (S2, S4, S51; Review Focus (5)): cùng body; không RateLimit,
// TokenBucket hay header X-RateLimit-*; KHÔNG lệnh Redis nào, không key
// search:v2:* hay lock:*; KHÔNG dòng search_log — nhánh ES (esGia nhận đúng
// 1 lượt) lẫn nhánh FTS.
func TestTimKiem_RouterThat_Mirror(t *testing.T) {
	d, _ := depsRedisThat(t)
	hdr := map[string]string{mirror.Header: d.Cfg.ShadowMirrorSecret}
	ctx := context.Background()
	kiem := func(t *testing.T, m *moiTruongTimKiem, resp *http.Response) {
		t.Helper()
		if v := resp.Header.Get("X-RateLimit-Limit"); v != "" {
			t.Errorf("mirror có X-RateLimit-Limit %q", v)
		}
		soLenh(t, m.lenh.layVaXoa(false))
		for _, mau := range []string{"search:v2:*", "lock:*"} {
			if keys, _, err := m.rdb.Scan(ctx, 0, mau, 1000).Result(); err != nil || len(keys) != 0 {
				t.Errorf("SCAN %s = %q (%v), muốn rỗng", mau, keys, err)
			}
		}
		if ds := m.dongLogThu(t); len(ds) != 0 {
			t.Errorf("mirror ghi search_log %q", ds)
		}
	}
	t.Run("ES", func(t *testing.T) {
		v, _, dataNest := esThuNest(t)
		m := moTimKiem(t, &v)
		resp, body := m.goi(t, http.MethodGet, pathESThu, hdr)
		if resp.StatusCode != 200 || dataTuThan(t, body) != dataNest {
			t.Fatalf("= %d %s", resp.StatusCode, body)
		}
		kiem(t, m, resp)
	})
	t.Run("FTS", func(t *testing.T) {
		m := moTimKiem(t, nil)
		resp, body := m.goi(t, http.MethodGet, "/api/v1/search?q=seed", hdr)
		if resp.StatusCode != 200 || body != okTimKiem(ftsHaiDong) {
			t.Fatalf("= %d %s", resp.StatusCode, body)
		}
		kiem(t, m, resp)
	})
}

// 400 validation (có header TokenBucket: guard chạy trước pipe) và 429 khi
// bucket search cạn (`Retry after 1s.`): không chạm key search, không dòng
// search_log (spec §13.B "Khi nào ghi").
func TestTimKiem_RouterThat_400Va429_KhongGhi(t *testing.T) {
	m := moTimKiem(t, nil)
	ctx := context.Background()
	resp, body := m.goi(t, http.MethodGet, "/api/v1/search?q=seed&limit=0", nil)
	if resp.StatusCode != 400 || !httpxtest.Khop(body, `{"success":false,"data":null,"msg":"limit must not be less than 1"}`) ||
		resp.Header.Get("X-RateLimit-Limit") != "60" {
		t.Errorf("limit=0 = %d %s, X-RateLimit-Limit %q", resp.StatusCode, body, resp.Header.Get("X-RateLimit-Limit"))
	}
	if err := m.rdb.HSet(ctx, appredis.Keys.TokenBucket("search", m.ip), "tokens", "0", "updated", "9999999999999").Err(); err != nil {
		t.Fatal(err)
	}
	resp, body = m.goi(t, http.MethodGet, "/api/v1/search?q=seed", nil)
	if h := resp.Header; resp.StatusCode != 429 ||
		!httpxtest.Khop(body, httpxtest.Loi(429, "Rate limit exceeded for 'search'. Retry after 1s.")) ||
		h.Get("X-RateLimit-Limit") != "60" || h.Get("X-RateLimit-Remaining") != "0" || h.Get("Retry-After") != "1" {
		t.Errorf("bucket cạn = %d %s, header %v", resp.StatusCode, body, h)
	}
	for _, l := range m.lenh.layVaXoa(true) {
		t.Errorf("400/429 mà chạm key search: %s", l)
	}
	if ds := m.dongLogThu(t); len(ds) != 0 {
		t.Errorf("400/429 ghi search_log %q", ds)
	}
}

// Đường replay golden của Task 7 cho `es: chet` + fixture (spec §13.B
// "Golden"): chuanBiGoldenSearch (Redis riêng, ES cổng chết) trên DB CHỈ ĐỌC
// như poolFixtureChiDoc ⇒ FTS đọc được product_view; INSERT search_log bị từ
// chối (SQLSTATE 25006) thì bộ ghi nuốt kèm warn, response vẫn là data
// degraded.
func TestTimKiem_RouterThat_QuaChuanBiGoldenSearch(t *testing.T) {
	d, _ := depsRedisThat(t)
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	chenProductViewThu(t, db.Conn)
	if _, err := db.Conn.Exec(ctx, "ALTER DATABASE "+db.Ten+" SET default_transaction_read_only = on"); err != nil {
		t.Fatal(err)
	}
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	logBuf := &logAnToan{}
	d.Logger = slog.New(slog.NewJSONHandler(logBuf, nil))
	d.Pool = pool
	r := golden.Request{ID: "thu-es-chet", Method: http.MethodGet, Path: "/api/v1/search?q=seed", ES: golden.ESChet, Probe: golden.ProbeSearchOffline}
	dd := chuanBiGoldenSearch(t, d, golden.Record{Request: r, Status: 200}, func(string) (golden.VCR, error) {
		t.Fatal("es: chet không đọc VCR")
		return golden.VCR{}, nil
	})
	var cho []func(context.Context) error
	dd.ChoPha2 = func(_ string, f func(context.Context) error) { cho = append(cho, f) }
	ip := ipRieng(t, dd.Redis, "/api/v1/search")
	h := buildRouter(dd)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		rq.RemoteAddr = ip + ":40000"
		h.ServeHTTP(w, rq)
	}))
	defer srv.Close()
	resp, body := replayQuaServer(t, srv, r)
	if resp.StatusCode != 200 || string(body) != okTimKiem(ftsHaiDong) {
		t.Errorf("= %d %s\nmuốn 200 %s", resp.StatusCode, body, okTimKiem(ftsHaiDong))
	}
	cctx, huy := context.WithTimeout(ctx, 5*time.Second)
	defer huy()
	for _, f := range cho {
		if err := f(cctx); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(logBuf.String(), "Failed to write search_log: ") || !strings.Contains(logBuf.String(), "25006") {
		t.Errorf("thiếu warn INSERT bị từ chối (25006):\n%s", logBuf.String())
	}
}

// soMetric so các dòng mẫu của metric ten trong /api/v1/metrics của router
// (handler của obs, như Prometheus scrape; đọc thẳng handler để không để lại
// key rate limit của path /metrics trong Redis).
func (m *moiTruongTimKiem) soMetric(t *testing.T, ten string, muon ...string) {
	t.Helper()
	rec := httptest.NewRecorder()
	m.obs.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics", nil))
	var co []string
	for _, d := range strings.Split(rec.Body.String(), "\n") {
		if strings.HasPrefix(d, ten+"{") || strings.HasPrefix(d, ten+" ") {
			co = append(co, d)
		}
	}
	if strings.Join(co, "\n") != strings.Join(muon, "\n") {
		t.Errorf("%s:\n  %s\nmuốn:\n  %s", ten, strings.Join(co, "\n  "), strings.Join(muon, "\n  "))
	}
}

// Metric cb_* của breaker es-search và search_* của /search qua router thật
// (cùng tên, nhãn với resilience.metrics.ts và search-metrics.ts của Nest):
//   - ES trả: lúc dựng cb_state 0, chưa cb_calls; GET trượt ⇒ cb_calls
//     success 1, cb_state vẫn 0; HEAD trúng cache ⇒ search_cache_hit_total
//     {cache_type="search"} 1, không gọi ES thêm;
//   - ES chết (cổng 9, ConnectionError của Nest sau 3 lượt): mỗi request là
//     một fail và một search_es_errors_total{ConnectionError}, rồi FTS; q=...
//     (FTS emptyResult, 0 item) ⇒ search_results_zero_total 1; shopId=abc ⇒
//     FTS 22P02 ⇒ 500 và thêm PrismaClientKnownRequestError (catch ngoài);
//     lỗi thứ năm trong cửa sổ ⇒ breaker mở: cb_state 2,
//     cb_state_transitions_total{CLOSED→OPEN} 1; request sau ⇒ short-circuit
//     và search_es_errors_total{Error}. Bản mirror vẫn đi qua breaker (cb_calls
//     tăng) nhưng không tăng search_*.
func TestTimKiem_RouterThat_Metric(t *testing.T) {
	t.Run("ES trả rồi trúng cache", func(t *testing.T) {
		v, _, _ := esThuNest(t)
		m := moTimKiem(t, &v)
		m.soMetric(t, "cb_state", `cb_state{name="es-search"} 0`)
		m.soMetric(t, "cb_calls_total")
		if resp, body := m.goi(t, http.MethodGet, pathESThu, nil); resp.StatusCode != 200 {
			t.Fatalf("GET = %d %s", resp.StatusCode, body)
		}
		m.soMetric(t, "cb_calls_total", `cb_calls_total{name="es-search",outcome="success"} 1`)
		m.soMetric(t, "cb_state", `cb_state{name="es-search"} 0`)
		m.soMetric(t, "search_cache_hit_total")
		if resp, body := m.goi(t, http.MethodHead, pathESThu, nil); resp.StatusCode != 200 {
			t.Fatalf("HEAD = %d %s", resp.StatusCode, body)
		}
		m.soMetric(t, "search_cache_hit_total", `search_cache_hit_total{cache_type="search"} 1`)
		m.soMetric(t, "cb_calls_total", `cb_calls_total{name="es-search",outcome="success"} 1`)
		m.soMetric(t, "search_results_zero_total", "search_results_zero_total 0")
		m.soMetric(t, "search_es_errors_total")
		m.soMetric(t, "cb_state_transitions_total")
		m.dongLogThu(t) // chờ bộ ghi search_log trước khi đóng pool
	})

	t.Run("ES chết: FTS, 500, breaker mở", func(t *testing.T) {
		m := moTimKiem(t, nil)
		goi := func(path string, hdr map[string]string, status int) {
			t.Helper()
			if resp, body := m.goi(t, http.MethodGet, path, hdr); resp.StatusCode != status {
				t.Fatalf("%s = %d %s, muốn %d", path, resp.StatusCode, body, status)
			}
		}
		goi("/api/v1/search?q=seed", nil, 200)
		goi("/api/v1/search?q=...", nil, 200)
		goi("/api/v1/search?q=seed&shopId=abc", nil, 500)
		goi("/api/v1/search?q=seed&sort=sold", nil, 200)
		m.soMetric(t, "cb_state", `cb_state{name="es-search"} 0`)
		goi("/api/v1/search?q=seed&sort=newest", nil, 200) // lỗi thứ năm: mở
		m.soMetric(t, "cb_state", `cb_state{name="es-search"} 2`)
		m.soMetric(t, "cb_state_transitions_total",
			`cb_state_transitions_total{from="CLOSED",name="es-search",to="OPEN"} 1`)
		goi("/api/v1/search?q=seed&sort=rating", nil, 200)
		m.soMetric(t, "search_es_errors_total",
			`search_es_errors_total{error_type="ConnectionError"} 5`,
			`search_es_errors_total{error_type="Error"} 1`,
			`search_es_errors_total{error_type="PrismaClientKnownRequestError"} 1`)

		d, _ := depsRedisThat(t)
		goi("/api/v1/search?q=seed", map[string]string{mirror.Header: d.Cfg.ShadowMirrorSecret}, 200)
		m.soMetric(t, "cb_calls_total",
			`cb_calls_total{name="es-search",outcome="fail"} 5`,
			`cb_calls_total{name="es-search",outcome="short-circuit"} 2`)
		m.soMetric(t, "search_es_errors_total",
			`search_es_errors_total{error_type="ConnectionError"} 5`,
			`search_es_errors_total{error_type="Error"} 1`,
			`search_es_errors_total{error_type="PrismaClientKnownRequestError"} 1`)
		m.soMetric(t, "search_results_zero_total", "search_results_zero_total 1")
		m.soMetric(t, "search_cache_hit_total")
		m.dongLogThu(t)
	})
}
