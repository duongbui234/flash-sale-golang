// cmd/api/search_popular_integration_test.go
//
// GET /api/v1/search/popular trên router THẬT, Redis THẬT và Postgres THẬT
// (spec SP1 §13.A2 "Service", "Lỗi", "HEAD, / cuối, biến thể"; Review Focus
// (4) của plan 1d.1):
//   - trượt: GET v1 → aggregate → SET v1 … EX 3600 → GET v1; byte v1 đúng
//     JSON.stringify của Nest; lần sau trúng: chỉ GET, kể cả HEAD, "/" cuối,
//     query lạ, Bearer rác;
//   - "[]" là trượt ở MỌI request (NB-016);
//   - mirror: chỉ đúng một lệnh GET v1 — không RateLimit, TokenBucket, SET;
//   - v1 null ⇒ 500 (NB-027); hỏng hay sai shape ⇒ làm mới (ID-019); khác thứ
//     tự key ⇒ trả nguyên như Nest;
//   - DB lỗi ⇒ 200 `{items: []}`, không SET (S15);
//   - bucket popular cạn ⇒ 429 `Retry after 2s.`.
//
// Redis của router là DB RIÊNG của replay golden search (dbRedisGoldenSearch,
// dưới khoá file DB 15 — redisGoldenSearch), như test suggest: trên DB
// 0, key popular v1 là của NestJS. Postgres là database trắng của testdb; test
// tự tạo partition search_log cho tháng hiện tại (DDL trong file _test.go).
package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// v1BaPopularThu: JSON.stringify của ba dòng aggregate của dongBaThu (count
// khác nhau nên thứ tự không tuỳ plan).
const v1BaPopularThu = `[{"query":"iphone","searchCount":5},{"query":"áo \"thun\"","searchCount":3},{"query":"Iphone","searchCount":2}]`

// dongLogThu: soLan dòng search_log cùng query, result_count > 0, created_at
// là giờ UTC của now() lùi 1 giờ (như Prisma ghi).
type dongLogThu struct {
	query string
	soLan int
}

var dongBaThu = []dongLogThu{{"iphone", 5}, {`áo "thun"`, 3}, {"Iphone", 2}}

func okPopularThu(items string) string {
	return `{"success":true,"data":{"items":` + items + `},"msg":"Thao tác thành công"}`
}

// taoPartitionThu tạo partition tháng (như SearchLogPartitionService của Nest)
// cho tháng của now() - 1 ngày tới tháng của now(), giờ UTC: dòng thử cũ nhất
// là 1 giờ trước.
func taoPartitionThu(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	rows, err := conn.Query(ctx, `SELECT to_char(m, 'YYYY_MM'), to_char(m, 'YYYY-MM-DD'), to_char(m + interval '1 month', 'YYYY-MM-DD')
		FROM generate_series(date_trunc('month', (now() AT TIME ZONE 'UTC') - interval '1 day'),
		                     date_trunc('month', now() AT TIME ZONE 'UTC'), interval '1 month') AS m`)
	if err != nil {
		t.Fatalf("liệt kê tháng: %v", err)
	}
	var thang [][3]string
	for rows.Next() {
		var x [3]string
		if err := rows.Scan(&x[0], &x[1], &x[2]); err != nil {
			t.Fatal(err)
		}
		thang = append(thang, x)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, x := range thang {
		ddl := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS search.search_log_%s PARTITION OF search.search_log FOR VALUES FROM ('%s') TO ('%s')`, x[0], x[1], x[2])
		if _, err := conn.Exec(ctx, ddl); err != nil {
			t.Fatalf("%s: %v", ddl, err)
		}
	}
}

// moiTruongPopular: router thật trên Redis DB riêng (đã dọn, SET v1 nếu có,
// giữ khoá tới khi test xong) và database trắng có dòng search_log, qua server
// thật với IP riêng.
type moiTruongPopular struct {
	rdb  *goredis.Client
	conn *pgx.Conn // connection quản trị database thử
	lenh *lenhRedis
	srv  *httptest.Server
	ip   string // subject của RateLimit và TokenBucket
}

// moPopular dựng môi trường. v1 nil ⇒ key vắng. ES trỏ cổng chết: popular
// không gọi ES.
func moPopular(t *testing.T, v1 *string, dong []dongLogThu) *moiTruongPopular {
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
	for _, x := range dong {
		if _, err := db.Conn.Exec(ctx, `INSERT INTO search.search_log (query, result_count, source, created_at)
			SELECT $1, 1, 'search-bar', (now() AT TIME ZONE 'UTC') - interval '1 hour' FROM generate_series(1, $2)`,
			x.query, x.soLan); err != nil {
			t.Fatalf("chèn %+v: %v", x, err)
		}
	}
	rdb := redisGoldenSearch(t, d.Cfg)
	r := golden.Request{ID: "popular-integration", Method: http.MethodGet, Path: "/api/v1/search/popular", Redis: map[string]string{}}
	if v1 != nil {
		r.Redis[khoaV1Thu] = *v1
	}
	datRedisGoldenSearch(t, rdb, r)
	m := &moiTruongPopular{rdb: rdb, conn: db.Conn, lenh: &lenhRedis{}}
	rdb.AddHook(m.lenh)
	d.Redis, d.Pool = rdb, pool
	d.ES = clientESToi(t, d.Cfg, diaChiESChet)
	m.ip = ipRieng(t, rdb, "/api/v1/search/popular", "/api/v1/search/popular/")
	h := buildRouter(d)
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = m.ip + ":40000"
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *moiTruongPopular) goi(t *testing.T, method, path string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	resp, body := replayQuaServer(t, m.srv, golden.Request{Method: method, Path: path, Headers: headers})
	return resp, string(body)
}

// v1Sau trả giá trị key v1 (nil khi vắng).
func (m *moiTruongPopular) v1Sau(t *testing.T) *string {
	t.Helper()
	v, err := m.rdb.Get(context.Background(), khoaV1Thu).Result()
	if err == goredis.Nil {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

// Trượt rồi trúng qua route: GET v1 → aggregate → SET v1 EX 3600 → GET v1
// (search-popular.service.ts:94-100); v1 là đúng byte JSON.stringify của Nest;
// header TokenBucket popular (30). Lần sau (HEAD "/" cuối kèm query, GET kèm
// query lạ và Bearer rác) chỉ GET v1.
func TestPopular_RouterThat_TruotRoiTrung(t *testing.T) {
	m := moPopular(t, nil, dongBaThu)
	resp, body := m.goi(t, http.MethodGet, "/api/v1/search/popular", nil)
	if muon := okPopularThu(v1BaPopularThu); resp.StatusCode != 200 || body != muon {
		t.Fatalf("= %d %s\nmuốn 200 %s", resp.StatusCode, body, muon)
	}
	if l, c := resp.Header.Get("X-RateLimit-Limit"), resp.Header.Get("X-RateLimit-Remaining"); l != "30" || c != "29" {
		t.Errorf("X-RateLimit-Limit/Remaining = %q/%q, muốn 30/29", l, c)
	}
	soLenh(t, m.lenh.layVaXoa(true),
		"get "+khoaV1Thu,
		"set "+khoaV1Thu+" "+v1BaPopularThu+" ex 3600",
		"get "+khoaV1Thu,
	)
	if v := m.v1Sau(t); v == nil || *v != v1BaPopularThu {
		t.Errorf("v1 = %v, muốn %s", v, v1BaPopularThu)
	}
	if ttl := m.rdb.TTL(context.Background(), khoaV1Thu).Val(); ttl <= 3590*time.Second || ttl > 3600*time.Second {
		t.Errorf("TTL v1 = %v, muốn ≈ 3600 s", ttl)
	}
	m.lenh.layVaXoa(false) // bỏ lệnh kiểm của chính test

	resp, body = m.goi(t, http.MethodHead, "/api/v1/search/popular/?x=1", nil)
	if resp.StatusCode != 200 || body != "" || resp.Header.Get("X-RateLimit-Limit") != "30" {
		t.Errorf("HEAD /popular/?x=1 = %d %q, X-RateLimit-Limit %q; muốn 200 thân rỗng, 30",
			resp.StatusCode, body, resp.Header.Get("X-RateLimit-Limit"))
	}
	resp, body = m.goi(t, http.MethodGet, "/api/v1/search/popular?%FF=1&a[b]=c&limit=5", map[string]string{"Authorization": "Bearer rac"})
	if muon := okPopularThu(v1BaPopularThu); resp.StatusCode != 200 || body != muon {
		t.Errorf("lần 3 (trúng, query lạ, Bearer rác) = %d %s\nmuốn 200 %s", resp.StatusCode, body, muon)
	}
	soLenh(t, m.lenh.layVaXoa(true), "get "+khoaV1Thu, "get "+khoaV1Thu)
}

// Danh sách rỗng là trượt ở MỌI request, kể cả khi v1 là "[]" (NB-016): mỗi
// lượt chạy aggregate rồi SET "[]" EX 3600. Thân rỗng 67 byte.
func TestPopular_RouterThat_RongLamMoiMoiLan(t *testing.T) {
	m := moPopular(t, nil, nil)
	for i := range 2 {
		resp, body := m.goi(t, http.MethodGet, "/api/v1/search/popular", nil)
		if resp.StatusCode != 200 || body != okPopularThu(`[]`) || len(body) != 67 {
			t.Errorf("lượt %d = %d %s", i+1, resp.StatusCode, body)
		}
		soLenh(t, m.lenh.layVaXoa(true), "get "+khoaV1Thu, "set "+khoaV1Thu+" [] ex 3600", "get "+khoaV1Thu)
	}
}

// Mirror (S3, S33): cùng thân; lệnh Redis DUY NHẤT (mọi key) là GET v1 — không
// RateLimit, TokenBucket, SET; không header X-RateLimit-*; v1 không đổi. Vắng
// hay "[]" ⇒ dòng aggregate; khác rỗng ⇒ trả nguyên v1.
func TestPopular_RouterThat_Mirror(t *testing.T) {
	d, _ := depsRedisThat(t)
	for _, ca := range []struct {
		ten   string
		v1    *string
		items string
	}{
		{"vắng", nil, v1BaPopularThu},
		{"[]", ptrThu(`[]`), v1BaPopularThu},
		{"có dữ liệu", ptrThu(`[{"query":"cached","searchCount":7}]`), `[{"query":"cached","searchCount":7}]`},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			m := moPopular(t, ca.v1, dongBaThu)
			resp, body := m.goi(t, http.MethodGet, "/api/v1/search/popular", map[string]string{mirror.Header: d.Cfg.ShadowMirrorSecret})
			if muon := okPopularThu(ca.items); resp.StatusCode != 200 || body != muon {
				t.Errorf("= %d %s\nmuốn 200 %s", resp.StatusCode, body, muon)
			}
			if v := resp.Header.Get("X-RateLimit-Limit"); v != "" {
				t.Errorf("mirror có X-RateLimit-Limit %q", v)
			}
			soLenh(t, m.lenh.layVaXoa(false), "get "+khoaV1Thu)
			if v := m.v1Sau(t); (v == nil) != (ca.v1 == nil) || (v != nil && *v != *ca.v1) {
				t.Errorf("v1 sau = %v, muốn %v", v, ca.v1)
			}
		})
	}
}

// Key v1 ở các dạng lạ, cả hai mode, qua route (Review Focus (4)): null ⇒ 500
// (NB-027), có header TokenBucket khi không mirror; hỏng hay sai shape
// (ID-019) ⇒ dòng aggregate — không mirror thì SET đè, mirror thì không ghi;
// đúng shape mà khác thứ tự key, key thừa ⇒ trả nguyên như Nest.
func TestPopular_RouterThat_DanhSachV1(t *testing.T) {
	d, _ := depsRedisThat(t)
	const khacThuTu = `[{"searchCount":9,"query":"x","extra":true}]`
	for _, ca := range []struct {
		ten   string
		v1    string
		body  string
		datLa bool // không mirror: v1 bị SET đè bằng dòng aggregate
		code  int
	}{
		{"null (NB-027)", `null`, loi500Thu, false, 500},
		{"hỏng", `xyz`, okPopularThu(v1BaPopularThu), true, 200},
		{"sai shape (ID-019)", `"ab"`, okPopularThu(v1BaPopularThu), true, 200},
		{"khác thứ tự key, key thừa", khacThuTu, okPopularThu(khacThuTu), false, 200},
	} {
		for _, laMirror := range []bool{false, true} {
			t.Run(ca.ten+map[bool]string{false: "", true: "/mirror"}[laMirror], func(t *testing.T) {
				m := moPopular(t, ptrThu(ca.v1), dongBaThu)
				var hdr map[string]string
				if laMirror {
					hdr = map[string]string{mirror.Header: d.Cfg.ShadowMirrorSecret}
				}
				resp, body := m.goi(t, http.MethodGet, "/api/v1/search/popular", hdr)
				if resp.StatusCode != ca.code || !httpxtest.Khop(body, ca.body) {
					t.Errorf("= %d %s\nmuốn %d %s", resp.StatusCode, body, ca.code, ca.body)
				}
				if muon := map[bool]string{false: "30", true: ""}[laMirror]; resp.Header.Get("X-RateLimit-Limit") != muon {
					t.Errorf("X-RateLimit-Limit = %q, muốn %q", resp.Header.Get("X-RateLimit-Limit"), muon)
				}
				muonV1 := ca.v1
				if ca.datLa && !laMirror {
					muonV1 = v1BaPopularThu
				}
				if v := m.v1Sau(t); v == nil || *v != muonV1 {
					t.Errorf("v1 sau = %v, muốn %s", v, muonV1)
				}
			})
		}
	}
}

// DB lỗi (bảng search_log bị xoá khỏi database thử ⇒ 42P01) ⇒ 200 `{items:
// []}` (S15): lỗi bị nuốt, không SET, GET v1 lần hai (không mirror); mirror chỉ
// GET một lần.
func TestPopular_RouterThat_DBLoi(t *testing.T) {
	d, _ := depsRedisThat(t)
	for _, laMirror := range []bool{false, true} {
		t.Run(fmt.Sprintf("mirror=%v", laMirror), func(t *testing.T) {
			m := moPopular(t, nil, dongBaThu)
			if _, err := m.conn.Exec(context.Background(), `DROP TABLE search.search_log`); err != nil {
				t.Fatal(err)
			}
			var hdr map[string]string
			muonLenh := []string{"get " + khoaV1Thu, "get " + khoaV1Thu}
			if laMirror {
				hdr = map[string]string{mirror.Header: d.Cfg.ShadowMirrorSecret}
				muonLenh = muonLenh[:1]
			}
			resp, body := m.goi(t, http.MethodGet, "/api/v1/search/popular", hdr)
			if resp.StatusCode != 200 || body != okPopularThu(`[]`) {
				t.Errorf("= %d %s", resp.StatusCode, body)
			}
			soLenh(t, m.lenh.layVaXoa(true), muonLenh...)
			if v := m.v1Sau(t); v != nil {
				t.Errorf("v1 bị ghi %q khi DB lỗi", *v)
			}
		})
	}
}

// Bucket popular cạn (golden `special: tb-het` của spec §13.A2): 429 `Retry
// after 2s.` (rate 0,5/s ⇒ resetMs 2000), Remaining 0, Retry-After 2; "/" cuối
// kèm query vẫn 429 (key tb không chứa path); HEAD 429 thân rỗng; không chạm
// v1. Còn đúng 1 token (request thứ 30 của Nest) ⇒ 200, Remaining 0, KHÔNG
// Retry-After. `updated` ở tương lai xa nên Lua không nạp thêm token.
func TestPopular_RouterThat_TokenBucketCan_429(t *testing.T) {
	m := moPopular(t, nil, nil)
	ctx := context.Background()
	muon := httpxtest.Loi(429, "Rate limit exceeded for 'popular'. Retry after 2s.")
	dat := func(tokens string) {
		if err := m.rdb.HSet(ctx, appredis.Keys.TokenBucket("popular", m.ip), "tokens", tokens, "updated", "9999999999999").Err(); err != nil {
			t.Fatal(err)
		}
		m.lenh.layVaXoa(false)
	}
	for _, ca := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/search/popular", muon},
		{http.MethodGet, "/api/v1/search/popular/?x=1", muon},
		{http.MethodHead, "/api/v1/search/popular", ""},
	} {
		dat("0")
		resp, body := m.goi(t, ca.method, ca.path, nil)
		h := resp.Header
		if resp.StatusCode != 429 || !httpxtest.Khop(body, ca.body) || h.Get("X-RateLimit-Limit") != "30" ||
			h.Get("X-RateLimit-Remaining") != "0" || h.Get("Retry-After") != "2" {
			t.Errorf("%s %s = %d %q, Limit %q Remaining %q Retry-After %q; muốn 429 %q, 30, 0, 2",
				ca.method, ca.path, resp.StatusCode, body, h.Get("X-RateLimit-Limit"), h.Get("X-RateLimit-Remaining"), h.Get("Retry-After"), ca.body)
		}
		if l := m.lenh.layVaXoa(true); len(l) != 0 {
			t.Errorf("429 mà chạm key search: %q", l)
		}
	}
	dat("1")
	resp, body := m.goi(t, http.MethodGet, "/api/v1/search/popular", nil)
	if h := resp.Header; resp.StatusCode != 200 || body != okPopularThu(`[]`) ||
		h.Get("X-RateLimit-Remaining") != "0" || h.Get("Retry-After") != "" {
		t.Errorf("token cuối = %d %s, Remaining %q Retry-After %q; muốn 200, 0, không Retry-After",
			resp.StatusCode, body, h.Get("X-RateLimit-Remaining"), h.Get("Retry-After"))
	}
}
