// cmd/api/golden_search_kiem_test.go
//
// Test của hạ tầng replay golden search (golden_search_test.go, spec SP1
// §13.2), bằng client ES THẬT (go-elasticsearch) và Redis THẬT, không qua
// golden nào. Route suggest (lát 1d.1 Task 8) đi qua đúng hạ tầng này ở
// search_suggest_integration_test.go.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	elastic "github.com/elastic/go-elasticsearch/v8"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

func TestSoJSON(t *testing.T) {
	for _, tc := range []struct {
		ten       string
		nest, goJ string
		lech      []string // chuỗi con, mỗi lệch một chuỗi, đúng thứ tự
	}{
		{"thứ tự key không có nghĩa", `{"query":{"a":1,"b":2},"size":5}`, `{"size":5,"query":{"b":2,"a":1}}`, nil},
		{"số so theo giá trị", `{"size":5,"gte":1e21,"x":120000.5}`, `{"size":5.0,"gte":1000000000000000000000,"x":1.200005e5}`, nil},
		{"thứ tự mảng có nghĩa", `{"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}`,
			`{"filter":[{"term":{"status":"ACTIVE"}},{"term":{"isDeleted":false}}]}`,
			[]string{"$.filter[0].term.isDeleted: Go thiếu key", "$.filter[0].term.status: Go thừa key",
				"$.filter[1].term.isDeleted: Go thừa key", "$.filter[1].term.status: Go thiếu key"}},
		{"mảng khác độ dài", `{"_source":["productId","name"]}`, `{"_source":["productId"]}`, []string{"$._source: mảng Nest 2 phần tử, Go 1"}},
		{"object thành mảng (must là object ở Nest)", `{"must":{"match":{}}}`, `{"must":[{"match":{}}]}`, []string{"$.must: Nest là object, Go là mảng"}},
		{"số khác giá trị", `{"size":5}`, `{"size":6}`, []string{"$.size: Nest = 5, Go = 6"}},
		{"số thành chuỗi", `{"size":5}`, `{"size":"5"}`, []string{"$.size: Nest là số 5, Go là chuỗi"}},
		{"bool khác", `{"isDeleted":false}`, `{"isDeleted":true}`, []string{"$.isDeleted: Nest = false, Go = true"}},
		{"null khác vắng", `{"a":null}`, `{}`, []string{"$.a: Go thiếu key (Nest = null)"}},
		{"chuỗi Unicode so đúng từng rune", `{"query":"ΣΑΣ"}`, `{"query":"σας"}`, []string{`$.query: Nest = "ΣΑΣ", Go = "σας"`}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			a, err := docJSONSo([]byte(tc.nest))
			if err != nil {
				t.Fatal(err)
			}
			b, err := docJSONSo([]byte(tc.goJ))
			if err != nil {
				t.Fatal(err)
			}
			got := soJSON("$", a, b)
			if len(got) != len(tc.lech) {
				t.Fatalf("lệch = %q, muốn %d lệch %q", got, len(tc.lech), tc.lech)
			}
			for i := range tc.lech {
				if !strings.Contains(got[i], tc.lech[i]) {
					t.Errorf("lệch [%d] = %q, muốn chứa %q", i, got[i], tc.lech[i])
				}
			}
		})
	}
	if _, err := docJSONSo([]byte(`{"a":1} {"b":2}`)); err == nil {
		t.Error("docJSONSo nhận hai giá trị JSON liền nhau")
	}
}

// vcrThu: cặp VCR tổng hợp đúng dạng suggest (spec SP1 §13.A).
func vcrThu(status int, response string) golden.VCR {
	return golden.VCR{
		Path: "/api/v1/search/suggest?q=bronze",
		Request: golden.VCRRequest{Index: "products", Body: json.RawMessage(
			`{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"bronze","operator":"and"}}},` +
				`"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,` +
				`"_source":["productId","name","slug","thumbnailUrl","minPrice"]}`)},
		Response: golden.VCRResponse{Status: status, Body: json.RawMessage(response)},
	}
}

// Cùng body, key đảo thứ tự: bằng nhau theo JSON.
const bodyGoThu = `{"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"],` +
	`"query":{"bool":{"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}],` +
	`"must":{"match":{"name.autocomplete":{"operator":"and","query":"bronze"}}}}}}`

const responseThu = `{"timed_out":false,"hits":{"total":{"value":1,"relation":"eq"},"hits":[` +
	`{"_id":"a","_score":16.169092,"_source":{"productId":"p1","name":"Bronze","minPrice":120000.5}}]}}`

// ES giả + client go-elasticsearch THẬT (có và không gzip, như
// CompressRequestBody của Nest): client qua được product check nhờ header
// X-Elastic-Product, nhận đúng status và byte body đã ghi, và ES giả không có
// vi phạm khi body bằng JSON với body Nest.
func TestESGia_PhatLaiVCRChoClientThat(t *testing.T) {
	for _, gzip := range []bool{false, true} {
		t.Run(map[bool]string{false: "khong-gzip", true: "gzip"}[gzip], func(t *testing.T) {
			e := moESGia(vcrThu(200, responseThu), false, 2)
			defer e.dong()
			raw, err := elastic.NewClient(elastic.Config{Addresses: []string{e.URL()}, CompressRequestBody: gzip})
			if err != nil {
				t.Fatal(err)
			}
			res, err := raw.Search(raw.Search.WithIndex("products"), raw.Search.WithBody(strings.NewReader(bodyGoThu)))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			than, _ := io.ReadAll(res.Body)
			if res.StatusCode != 200 || string(than) != responseThu {
				t.Errorf("client nhận %d %s, muốn 200 %s", res.StatusCode, than, responseThu)
			}
			if v := e.viPham(); len(v) != 0 {
				t.Errorf("vi phạm = %q, muốn không có", v)
			}
		})
	}
	// Client của platform/es (es.New như binary) cũng qua được ES giả.
	e := moESGia(vcrThu(200, responseThu), false, 2)
	defer e.dong()
	esc := clientESToi(t, &config.Config{}, e.URL())
	res, err := esc.Raw().Search(esc.Raw().Search.WithIndex("products"), esc.Raw().Search.WithBody(strings.NewReader(bodyGoThu)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if v := e.viPham(); res.StatusCode != 200 || len(v) != 0 {
		t.Errorf("es.New: status %d, vi phạm %q", res.StatusCode, v)
	}
}

// ES giả phải bắt được mọi lệch: body, method, path, query, số lượt.
func TestESGia_BatDuocLech(t *testing.T) {
	gui := func(t *testing.T, e *esGia, method, path, body string) {
		t.Helper()
		req, err := http.NewRequest(method, e.URL()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.Header.Get("X-Elastic-Product") != "Elasticsearch" || res.Header.Get("Content-Type") != "application/json" {
			t.Errorf("header ES giả = %v", res.Header)
		}
	}
	for _, tc := range []struct {
		ten    string
		status int
		itLuot bool        // golden 5xx: được ít lượt hơn
		thuLai int         // ELASTICSEARCH_MAX_RETRIES của client
		goi    [][3]string // method, path, body
		viPham []string
	}{
		{"đúng một lượt", 200, false, 2, [][3]string{{"POST", "/products/_search", bodyGoThu}}, nil},
		{"body đảo thứ tự filter", 200, false, 2,
			[][3]string{{"POST", "/products/_search", strings.Replace(bodyGoThu,
				`{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}`, `{"term":{"status":"ACTIVE"}},{"term":{"isDeleted":false}}`, 1)}},
			[]string{"lượt 1: body Go gửi lệch body Nest đã ghi"}},
		{"q khác", 200, false, 2, [][3]string{{"POST", "/products/_search", strings.Replace(bodyGoThu, `"bronze"`, `"Bronze"`, 1)}},
			[]string{`$.query.bool.must.match.name.autocomplete.query: Nest = "bronze", Go = "Bronze"`}},
		{"body không phải JSON", 200, false, 2, [][3]string{{"POST", "/products/_search", "{"}}, []string{"body Go gửi không phải JSON"}},
		{"sai index", 200, false, 2, [][3]string{{"POST", "/products_v1_202609290942/_search", bodyGoThu}},
			[]string{"nhận POST /products_v1_202609290942/_search, muốn POST /products/_search không query"}},
		{"có query param", 200, false, 2, [][3]string{{"POST", "/products/_search?typed_keys=true", bodyGoThu}}, []string{"muốn POST /products/_search không query"}},
		{"GET thay POST", 200, false, 2, [][3]string{{"GET", "/products/_search", bodyGoThu}}, []string{"nhận GET /products/_search"}},
		{"gọi hai lần với response 200", 200, false, 2,
			[][3]string{{"POST", "/products/_search", bodyGoThu}, {"POST", "/products/_search", bodyGoThu}},
			[]string{"ES giả nhận 2 lượt, muốn 1"}},
		{"không gọi lần nào", 200, false, 2, nil, []string{"ES giả nhận 0 lượt, muốn 1"}},
		{"503 phải được thử lại đủ 3 lượt", 503, false, 2, [][3]string{{"POST", "/products/_search", bodyGoThu}},
			[]string{"ES giả nhận 1 lượt, muốn 3 (response đã ghi có status 503)"}},
		{"503 ba lượt", 503, false, 2, slices.Repeat([][3]string{{"POST", "/products/_search", bodyGoThu}}, 3), nil},
		{"400 chỉ một lượt", 400, false, 2, [][3]string{{"POST", "/products/_search", bodyGoThu}}, nil},
		{"MAX_RETRIES 1: 503 hai lượt", 503, false, 1, slices.Repeat([][3]string{{"POST", "/products/_search", bodyGoThu}}, 2), nil},
		{"MAX_RETRIES 1: 503 ba lượt là thừa", 503, false, 1, slices.Repeat([][3]string{{"POST", "/products/_search", bodyGoThu}}, 3),
			[]string{"ES giả nhận 3 lượt, muốn 2 (response đã ghi có status 503)"}},
		{"MAX_RETRIES 0: 503 một lượt", 503, false, 0, [][3]string{{"POST", "/products/_search", bodyGoThu}}, nil},
		{"MAX_RETRIES 0: 400 vẫn một lượt", 400, false, 0, nil, []string{"ES giả nhận 0 lượt, muốn 1"}},
		{"golden 5xx: 0 lượt được (route lỗi trước lượt ES)", 200, true, 2, nil, nil},
		{"golden 5xx: vẫn không được nhiều lượt hơn", 200, true, 2,
			[][3]string{{"POST", "/products/_search", bodyGoThu}, {"POST", "/products/_search", bodyGoThu}},
			[]string{"ES giả nhận 2 lượt, muốn 1"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			e := moESGia(vcrThu(tc.status, `{"error":{"type":"x"},"status":1}`), tc.itLuot, tc.thuLai)
			defer e.dong()
			for _, g := range tc.goi {
				gui(t, e, g[0], g[1], g[2])
			}
			got := e.viPham()
			if len(got) != len(tc.viPham) {
				t.Fatalf("vi phạm = %q, muốn %d vi phạm %q", got, len(tc.viPham), tc.viPham)
			}
			for i := range tc.viPham {
				if !strings.Contains(got[i], tc.viPham[i]) {
					t.Errorf("vi phạm [%d] = %q, muốn chứa %q", i, got[i], tc.viPham[i])
				}
			}
		})
	}
}

// golden.KhoaRedisDuocKhai (trường `redis` của requests.yaml, capture-golden.sh
// KHOA_V1) là ĐÚNG key popular v1 mà route search đọc (redis.Keys, S33): lệch
// thì golden SET một key mà Go không bao giờ đọc.
func TestKhoaRedisDuocKhai_TrungKeyV1CuaRoute(t *testing.T) {
	if len(golden.KhoaRedisDuocKhai) != 1 || golden.KhoaRedisDuocKhai[0] != appredis.Keys.SearchPopularV1() {
		t.Errorf("golden.KhoaRedisDuocKhai = %q, muốn [%q]", golden.KhoaRedisDuocKhai, appredis.Keys.SearchPopularV1())
	}
}

// `es: chet` (spec SP1 §13.2): cổng cố định từ chối kết nối ngay, và client ES
// của Go nhận lỗi kết nối (không treo).
func TestDiaChiESChet_TuChoiNgay(t *testing.T) {
	c, err := net.DialTimeout("tcp", strings.TrimPrefix(diaChiESChet, "http://"), 2*time.Second)
	if err == nil {
		c.Close()
		t.Fatalf("có tiến trình đang nghe %s — golden `es: chet` không còn tất định; dừng tiến trình đó", diaChiESChet)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("dial %s: %v, muốn connection refused ngay", diaChiESChet, err)
	}
	esc := clientESToi(t, &config.Config{}, diaChiESChet)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = esc.Raw().Search(esc.Raw().Search.WithContext(ctx), esc.Raw().Search.WithIndex("products"),
		esc.Raw().Search.WithBody(strings.NewReader(bodyGoThu)))
	if err == nil || !strings.Contains(err.Error(), "connection refused") || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("client ES trỏ cổng chết: err = %v, muốn connection refused", err)
	}
}

// Golden `es: chet` chỉ đúng khi app Nest offline (lúc chụp) và replay Go dùng
// CÙNG một cổng chết: so văn bản hằng của scripts/probe/p-search-offline.mjs.
func TestDiaChiESChet_KhopAppOffline(t *testing.T) {
	raw, err := os.ReadFile("../../scripts/probe/p-search-offline.mjs")
	if err != nil {
		t.Fatal(err)
	}
	if muon := "const DIA_CHI_ES_CHET = '" + diaChiESChet + "';"; !slices.Contains(strings.Split(string(raw), "\n"), muon) {
		t.Errorf("scripts/probe/p-search-offline.mjs không có dòng %q — cổng ES chết hai bên đã lệch", muon)
	}
}

// chuanBiGoldenSearch giữ khoá file DB 15 (testredis.DuongDanKhoa) suốt test
// con. Test cha KHÔNG giữ DB 15 (depsRedisThat dùng REDIS_DB), nên phép kiểm
// đỏ được khi replay không khoá: test cha giữ thì testredis.KhoaBan luôn true.
// Tiến trình khác giữ khoá cùng lúc chỉ làm phép kiểm đúng nhờ may, không đỏ
// giả. Golden không khai `redis` và ES chết: không lệnh Redis nào ngoài
// CLIENT INFO + FLUSHDB của DB15.
func TestChuanBiGoldenSearch_GiuKhoaDB15(t *testing.T) {
	d, _ := depsRedisThat(t)
	r := golden.Request{ID: "thu-khoa", Method: http.MethodGet, Path: "/api/v1/search/suggest?q=a"}
	t.Run("replay", func(t *testing.T) {
		_ = chuanBiGoldenSearch(t, d, golden.Record{Request: r, Status: 400}, nil)
		if !testredis.KhoaBan(t, testredis.DuongDanKhoa()) {
			t.Errorf("không giữ khoá file %s trong lúc replay", testredis.DuongDanKhoa())
		}
	})
}

// chuanBiGoldenSearch trên Redis THẬT: Redis của router là DB riêng qua
// testredis.DB15 — dưới khoá file DB 15, đã FLUSHDB (rác của golden trước biến
// mất) rồi SET `redis`; ES theo `es`. Khi golden xong: FLUSHDB lại; DB 0 không
// bị đụng. Test cha giữ DB 15 suốt test (redisGoldenSearch), nên rác ghi trước
// và phép kiểm sau golden không bị tiến trình khác chen vào.
func TestChuanBiGoldenSearch_RedisRiengVaES(t *testing.T) {
	d, rdb0 := depsRedisThat(t)
	ctx := context.Background()
	rdb := redisGoldenSearch(t, d.Cfg)
	const v1 = "search:popular:v1:top20"
	giaTriV1 := `[{"query":"Soft Bronze","searchCount":5}]`
	rac := []string{"search:v2:suggest:result:ab", "lock:search:v2:suggest:result:ab", "tb:suggest:10.1.2.3", "golden-search-thu:khac"}
	for _, k := range rac {
		if err := rdb.Set(ctx, k, "rac", time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
	}

	docVCR := func(id string) (golden.VCR, error) {
		if id != "thu-vcr" {
			return golden.VCR{}, errors.New("không có VCR " + id)
		}
		return vcrThu(200, responseThu), nil
	}
	t.Run("vcr", func(t *testing.T) {
		r := golden.Request{ID: "thu-vcr", Method: http.MethodGet, Path: "/api/v1/search/suggest?q=bronze",
			ES: golden.ESVCR, Redis: map[string]string{v1: giaTriV1}}
		dd := chuanBiGoldenSearch(t, d, golden.Record{Request: r, Status: 200}, docVCR)
		if dd.Redis.Options().DB != dbRedisGoldenSearch || dd.Redis.Options().DB == d.Cfg.RedisDB || d.Redis != rdb0 {
			t.Fatalf("Redis của router ở DB %d (muốn %d, khác DB %d của NestJS); deps gốc bị sửa: %v",
				dd.Redis.Options().DB, dbRedisGoldenSearch, d.Cfg.RedisDB, d.Redis != rdb0)
		}
		if got, err := dd.Redis.Get(ctx, v1).Result(); err != nil || got != giaTriV1 {
			t.Errorf("GET %s = %q (%v), muốn %q", v1, got, err, giaTriV1)
		}
		if n := dd.Redis.DBSize(ctx).Val(); n != 1 {
			t.Errorf("DB %d có %d key, muốn đúng 1 (key của `redis`) — rác của golden trước phải bị FLUSHDB", dbRedisGoldenSearch, n)
		}
		// Khoá DB 15 trong lúc replay: TestChuanBiGoldenSearch_GiuKhoaDB15
		// (ở đây test cha đang giữ khoá nên phép kiểm luôn đúng).
		res, err := dd.ES.Raw().Search(dd.ES.Raw().Search.WithIndex("products"), dd.ES.Raw().Search.WithBody(strings.NewReader(bodyGoThu)))
		if err != nil {
			t.Fatal(err)
		}
		than, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || string(than) != responseThu {
			t.Errorf("ES của router trả %d %s, muốn VCR", res.StatusCode, than)
		}
	})
	if n := rdb.DBSize(ctx).Val(); n != 0 {
		t.Errorf("sau golden DB %d còn %d key — FLUSHDB cuối của testredis.DB15", dbRedisGoldenSearch, n)
	}

	for _, r := range []golden.Request{
		{ID: "thu-chet", Method: http.MethodGet, Path: "/api/v1/search/suggest?q=ab", ES: golden.ESChet, Probe: golden.ProbeSearchOffline},
		{ID: "thu-400", Method: http.MethodGet, Path: "/api/v1/search/suggest?q=a"},
	} {
		t.Run(r.ID, func(t *testing.T) {
			dd := chuanBiGoldenSearch(t, d, golden.Record{Request: r, Status: 500}, docVCR)
			if n := dd.Redis.Exists(ctx, v1).Val(); n != 0 {
				t.Errorf("golden không khai redis mà %s tồn tại", v1)
			}
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_, err := dd.ES.Raw().Search(dd.ES.Raw().Search.WithContext(cctx), dd.ES.Raw().Search.WithIndex("products"),
				dd.ES.Raw().Search.WithBody(strings.NewReader(bodyGoThu)))
			if err == nil || !strings.Contains(err.Error(), "connection refused") {
				t.Errorf("golden %s: ES của router err = %v, muốn connection refused (%s)", r.ID, err, diaChiESChet)
			}
		})
	}
}

// kiemDonTbHet đăng ký phép kiểm "cleanup của lamCanBucketTbHet đã xoá keyTB,
// keyRL". Gọi SAU chuanBiGoldenSearch và TRƯỚC lamCanBucketTbHet: cleanup chạy
// ngược thứ tự đăng ký, nên phép kiểm chạy sau Del của lamCanBucketTbHet mà
// trước FLUSHDB của DB15 lồng (đăng ký trong chuanBiGoldenSearch) — FLUSHDB
// không che được key còn sót.
func kiemDonTbHet(t *testing.T, rdb *goredis.Client, keyTB, keyRL string) {
	t.Helper()
	t.Cleanup(func() {
		if n := rdb.Exists(context.Background(), keyTB, keyRL).Val(); n != 0 {
			t.Errorf("sau test con còn %d key trong %v — lamCanBucketTbHet phải dọn", n, []string{keyTB, keyRL})
		}
	})
}

// Golden special tb-het (spec SP1 §13.A2) replay bằng MỘT request: sau
// lamCanBucketTbHet, request của golden (X-Forwarded-For riêng) qua router THẬT
// nhận 429 `Retry after 2s.` của bucket popular (rate 0,5/s), Limit 30,
// Remaining 0, Retry-After 2 — HEAD thì thân rỗng. RateLimit đếm theo đúng IP
// đó (subject là XFF, không phải IP của kết nối). Khi test con xong, key bucket
// và key RateLimit của IP đó không còn (kiemDonTbHet: kiểm TRƯỚC FLUSHDB của
// DB15 lồng).
func TestLamCanBucketTbHet_Popular429(t *testing.T) {
	d, _ := depsRedisThat(t)
	ctx := context.Background()
	const ip, path = "10.77.99.31", "/api/v1/search/popular"
	keyTB, keyRL := appredis.Keys.TokenBucket("popular", ip), appredis.Keys.RateLimit(ip, path)
	muon := httpxtest.Loi(429, "Rate limit exceeded for 'popular'. Retry after 2s.")
	for _, ca := range []struct{ method, body string }{{http.MethodGet, muon}, {http.MethodHead, ""}} {
		t.Run(ca.method, func(t *testing.T) {
			r := golden.Request{ID: "thu-tb-het", Method: ca.method, Path: path, Special: golden.SpecialTbHet,
				Headers: map[string]string{"X-Forwarded-For": ip}}
			dd := chuanBiGoldenSearch(t, d, golden.Record{Request: r, Status: http.StatusTooManyRequests}, nil)
			kiemDonTbHet(t, dd.Redis, keyTB, keyRL)
			lamCanBucketTbHet(t, dd.Redis, r, path)
			if got := dd.Redis.HGet(ctx, keyTB, "tokens").Val(); got != "0" {
				t.Fatalf("HGET %s tokens = %q, muốn 0", keyTB, got)
			}
			srv := httptest.NewServer(buildRouter(voiObsMoi(dd))) // mỗi lượt một router: Obs mới
			defer srv.Close()
			resp, body := replayQuaServer(t, srv, r)
			h := resp.Header
			if resp.StatusCode != http.StatusTooManyRequests || !httpxtest.Khop(string(body), ca.body) || h.Get("X-RateLimit-Limit") != "30" ||
				h.Get("X-RateLimit-Remaining") != "0" || h.Get("Retry-After") != "2" {
				t.Errorf("%s = %d %q, Limit %q Remaining %q Retry-After %q; muốn 429 %q, 30, 0, 2", ca.method,
					resp.StatusCode, body, h.Get("X-RateLimit-Limit"), h.Get("X-RateLimit-Remaining"), h.Get("Retry-After"), ca.body)
			}
			if n := dd.Redis.Exists(ctx, keyRL).Val(); n != 1 {
				t.Errorf("EXISTS %s = %d, muốn 1 — RateLimit phải đếm theo X-Forwarded-For của golden", keyRL, n)
			}
		})
	}
}

// Golden tb-het của GET /api/v1/search (lát 1d.2): bucket `search` (60 token,
// 1 token/s) — cùng đường replay với popular, path có query. Router THẬT trả
// 429 `Retry after 1s.`, Limit 60, Remaining 0, Retry-After 1; HEAD thân rỗng.
// Key RateLimit theo path không query; hai key được dọn khi test con xong
// (kiemDonTbHet).
func TestLamCanBucketTbHet_Search429(t *testing.T) {
	d, _ := depsRedisThat(t)
	ctx := context.Background()
	const ip, path = "10.77.99.41", "/api/v1/search"
	keyTB, keyRL := appredis.Keys.TokenBucket("search", ip), appredis.Keys.RateLimit(ip, path)
	muon := httpxtest.Loi(429, "Rate limit exceeded for 'search'. Retry after 1s.")
	for _, ca := range []struct{ method, body string }{{http.MethodGet, muon}, {http.MethodHead, ""}} {
		t.Run(ca.method, func(t *testing.T) {
			r := golden.Request{ID: "thu-tb-het-search", Method: ca.method, Path: path + "?q=zzqy", Special: golden.SpecialTbHet,
				Headers: map[string]string{"X-Forwarded-For": ip}}
			dd := chuanBiGoldenSearch(t, d, golden.Record{Request: r, Status: http.StatusTooManyRequests}, nil)
			kiemDonTbHet(t, dd.Redis, keyTB, keyRL)
			lamCanBucketTbHet(t, dd.Redis, r, path)
			srv := httptest.NewServer(buildRouter(voiObsMoi(dd))) // mỗi lượt một router: Obs mới
			defer srv.Close()
			resp, body := replayQuaServer(t, srv, r)
			h := resp.Header
			if resp.StatusCode != http.StatusTooManyRequests || !httpxtest.Khop(string(body), ca.body) || h.Get("X-RateLimit-Limit") != "60" ||
				h.Get("X-RateLimit-Remaining") != "0" || h.Get("Retry-After") != "1" {
				t.Errorf("%s = %d %q, Limit %q Remaining %q Retry-After %q; muốn 429 %q, 60, 0, 1", ca.method,
					resp.StatusCode, body, h.Get("X-RateLimit-Limit"), h.Get("X-RateLimit-Remaining"), h.Get("Retry-After"), ca.body)
			}
			if n := dd.Redis.Exists(ctx, keyRL).Val(); n != 1 {
				t.Errorf("EXISTS %s = %d, muốn 1 — RateLimit phải đếm theo X-Forwarded-For của golden", keyRL, n)
			}
		})
	}
}

// soCapGolden: golden 429 (special tb-het) so được thân — differ của
// shadowproxy xếp mọi cặp có 429 vào skip_429. Cùng 429 và cùng thân ⇒ match;
// cùng 429 mà thân khác (vd "1s." thay "2s.") ⇒ diff nêu đường lệch; Go trả
// status khác ⇒ không bao giờ match. Cặp không có 429 đi đúng đường cũ.
func TestSoCapGolden_429SoThan(t *testing.T) {
	than2s := httpxtest.Loi(429, "Rate limit exceeded for 'popular'. Retry after 2s.")
	than1s := httpxtest.Loi(429, "Rate limit exceeded for 'popular'. Retry after 1s.")
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/search/popular", nil)
	rule := proxy.Rule{Match: "golden:thu"}
	for _, tc := range []struct {
		ten              string
		nest, goResp     proxy.Captured
		outcome, diffDau string
	}{
		{"cùng 429, cùng thân", proxy.Captured{Status: 429, Body: []byte(than2s)}, proxy.Captured{Status: 429, Body: []byte(than2s)}, proxy.OutcomeMatch, ""},
		{"cùng 429, thân rỗng (HEAD)", proxy.Captured{Status: 429}, proxy.Captured{Status: 429}, proxy.OutcomeMatch, ""},
		{"cùng 429, thân khác", proxy.Captured{Status: 429, Body: []byte(than2s)}, proxy.Captured{Status: 429, Body: []byte(than1s)}, proxy.OutcomeDiff, "message: "},
		{"golden 429, Go 200", proxy.Captured{Status: 429, Body: []byte(than2s)}, proxy.Captured{Status: 200, Body: []byte(than2s)}, proxy.OutcomeSkip429, ""},
		{"không 429: như differ", proxy.Captured{Status: 200, Body: []byte(`{"a":1}`)}, proxy.Captured{Status: 200, Body: []byte(`{"a":2}`)}, proxy.OutcomeDiff, "a: "},
	} {
		kq := soCapGolden(t, rule, req, &tc.nest, &tc.goResp)
		if kq.Outcome != tc.outcome || (tc.diffDau != "" && (len(kq.Diffs) == 0 || !strings.HasPrefix(kq.Diffs[0], tc.diffDau))) {
			t.Errorf("%s: outcome=%s diffs=%q, muốn %s (diff bắt đầu %q)", tc.ten, kq.Outcome, kq.Diffs, tc.outcome, tc.diffDau)
		}
	}
}
