// cmd/api/search_suggest_integration_test.go
//
// GET /api/v1/search/suggest trên router THẬT, Redis THẬT và ES giả (spec SP1
// §13.A "Integration"; Review Focus (1), (2), (4), (5) của plan 1d.1):
//   - chuỗi lệnh GET / SET NX / chờ / Lua của layHoacTinh qua route, TTL,
//     byte cache trùng byte `data`, lần sau trúng cache không gọi ES;
//   - mirror không tạo key search:v2:* hay lock:* nào, chỉ GET key popular v1;
//   - key queries không được SET khi danh sách popular rỗng; nil ⇒ [];
//   - v1 vắng, "[]", hỏng, null, sai shape ở cả hai mode;
//   - ES 4xx/5xx/sập ⇒ 500 sau đúng số lượt, header TokenBucket vẫn có.
//
// Redis của router là DB RIÊNG của replay golden search (dbRedisGoldenSearch,
// dưới khoá file DB 15 — redisGoldenSearch): route đọc/ghi search:*,
// lock:search:* và key popular v1, mà trên DB 0 đó là cache và key v1 của
// NestJS. ES giả là esGia của golden_search_test.go: body Go gửi phải bằng
// body Nest (so bằng JSON) và số lượt phải đúng.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

const (
	khoaV1Thu = "search:popular:v1:top20"
	// v1BaThu: danh sách popular của golden offline (spec §13.A "Golden").
	v1BaThu = `[{"query":"Soft Bronze","searchCount":5},{"query":"ΣΑΣ","searchCount":3},{"query":"ʰΣΑ","searchCount":2}]`
	// esHaiHitThu: hai hit, hit sau thiếu slug và thumbnailUrl.
	esHaiHitThu = `{"took":2,"timed_out":false,"hits":{"total":{"value":2,"relation":"eq"},"hits":[` +
		`{"_id":"1","_score":3.1,"_source":{"productId":"p1","name":"Soft Bronze Chair","slug":"soft-bronze-chair","thumbnailUrl":"","minPrice":120000.5}},` +
		`{"_id":"2","_score":3.1,"_source":{"productId":"p2","name":"Soft Towel","minPrice":0}}]}}`
	spHaiHitThu = `[{"productId":"p1","name":"Soft Bronze Chair","slug":"soft-bronze-chair","thumbnailUrl":"","minPrice":120000.5},` +
		`{"productId":"p2","name":"Soft Towel","slug":"p2","thumbnailUrl":"","minPrice":0}]`
	esRongThu = `{"took":1,"timed_out":false,"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`
)

var loi500Thu = httpxtest.Loi(500, "Internal server error")

func okSuggest(sp, gy string) string {
	return `{"success":true,"data":{"products":` + sp + `,"suggestions":` + gy + `},"msg":"Thao tác thành công"}`
}

// vcrSuggest: cặp VCR cho q — body là body Nest (spec §13.A; esGia so bằng
// JSON), response cho trước.
func vcrSuggest(t *testing.T, q string, status int, response string) golden.VCR {
	t.Helper()
	qJSON, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	return golden.VCR{
		Path: "/api/v1/search/suggest",
		Request: golden.VCRRequest{Index: "products", Body: json.RawMessage(
			`{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":` + string(qJSON) + `,"operator":"and"}}},` +
				`"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,` +
				`"_source":["productId","name","slug","thumbnailUrl","minPrice"]}`)},
		Response: golden.VCRResponse{Status: status, Body: json.RawMessage(response)},
	}
}

// lenhRedis ghi mọi lệnh (kể cả trong pipeline) đi qua client rồi cho đi
// tiếp; token khoá thay bằng <uuid>, script Lua bằng <lua>.
type lenhRedis struct {
	mu   sync.Mutex
	lenh []string
}

var reUUIDThu = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func (h *lenhRedis) ghi(cmd goredis.Cmder) {
	a := cmd.Args()
	p := make([]string, 0, len(a))
	for i, x := range a {
		s := fmtThamSo(x)
		switch {
		case i == 1 && (p[0] == "eval" || p[0] == "evalsha"):
			s = "<lua>"
		case reUUIDThu.MatchString(s):
			s = "<uuid>"
		}
		p = append(p, s)
	}
	h.mu.Lock()
	h.lenh = append(h.lenh, strings.Join(p, " "))
	h.mu.Unlock()
}

func fmtThamSo(x any) string {
	switch v := x.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}
	b, _ := json.Marshal(x)
	return string(b)
}

func (h *lenhRedis) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *lenhRedis) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		h.ghi(cmd)
		return next(ctx, cmd)
	}
}
func (h *lenhRedis) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		for _, c := range cmds {
			h.ghi(c)
		}
		return next(ctx, cmds)
	}
}

// layVaXoa trả các lệnh đã ghi (chỉ lệnh chạm key search:* hay lock:search:*
// khi chiSearch) rồi xoá nhật ký.
func (h *lenhRedis) layVaXoa(chiSearch bool) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, l := range h.lenh {
		f := strings.Fields(l)
		k := ""
		if len(f) > 1 {
			k = f[1]
		}
		if len(f) > 3 && (f[0] == "eval" || f[0] == "evalsha") {
			k = f[3]
		}
		if !chiSearch || strings.HasPrefix(k, "search:") || strings.HasPrefix(k, "lock:search:") {
			out = append(out, l)
		}
	}
	h.lenh = nil
	return out
}

// moiTruongSuggest: router thật trên Redis DB riêng (đã dọn, SET v1 nếu có,
// giữ khoá tới khi test xong) và ES giả, qua server thật với IP riêng.
type moiTruongSuggest struct {
	rdb  *goredis.Client
	lenh *lenhRedis
	srv  *httptest.Server
	ip   string // IP riêng mà server gán cho mọi request (subject của RateLimit, TokenBucket)
}

// moSuggest dựng môi trường. v1 nil ⇒ key vắng. vcr nil ⇒ ES trỏ cổng chết
// (diaChiESChet). thuLai < 0 ⇒ ELASTICSEARCH_MAX_RETRIES của môi trường.
func moSuggest(t *testing.T, v1 *string, vcr *golden.VCR, itLuot bool, thuLai int) *moiTruongSuggest {
	t.Helper()
	d, _ := depsRedisThat(t)
	cfg := *d.Cfg
	if thuLai >= 0 {
		cfg.ElasticsearchMaxRetries = thuLai
	}
	d.Cfg = &cfg
	rdb := redisGoldenSearch(t, d.Cfg)
	r := golden.Request{ID: "suggest-integration", Method: http.MethodGet, Path: "/api/v1/search/suggest", Redis: map[string]string{}}
	if v1 != nil {
		r.Redis[khoaV1Thu] = *v1
	}
	datRedisGoldenSearch(t, rdb, r)
	m := &moiTruongSuggest{rdb: rdb, lenh: &lenhRedis{}}
	rdb.AddHook(m.lenh)
	d.Redis = rdb
	url := diaChiESChet
	if vcr != nil {
		url = taoESGia(t, *vcr, itLuot, d.Cfg.ElasticsearchMaxRetries).URL()
	}
	d.ES = clientESToi(t, d.Cfg, url)
	m.ip = ipRieng(t, rdb, "/api/v1/search/suggest", "/api/v1/search/suggest/")
	h := buildRouter(d)
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = m.ip + ":40000"
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *moiTruongSuggest) goi(t *testing.T, method, path string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	resp, body := replayQuaServer(t, m.srv, golden.Request{Method: method, Path: path, Headers: headers})
	return resp, string(body)
}

func soLenh(t *testing.T, got []string, muon ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("lệnh Redis:\n  %s\nmuốn:\n  %s", strings.Join(got, "\n  "), strings.Join(muon, "\n  "))
	}
}

// Trượt rồi trúng qua route: đúng chuỗi lệnh của layHoacTinh và
// suggestQueries, TTL 300 s, byte cache trùng byte `data` trên dây, khoá đã
// nhả, header TokenBucket; HEAD và q khác hoa thường (cùng lc) trúng cache —
// ES chỉ nhận MỘT lượt (esGia kiểm khi test xong).
func TestSuggest_RouterThat_TruotRoiTrung(t *testing.T) {
	v := vcrSuggest(t, "so", 200, esHaiHitThu)
	m := moSuggest(t, ptrThu(v1BaThu), &v, false, -1)
	ctx := context.Background()

	resp, body := m.goi(t, http.MethodGet, "/api/v1/search/suggest?q=so", nil)
	muon := okSuggest(spHaiHitThu, `["Soft Bronze"]`)
	if resp.StatusCode != 200 || body != muon {
		t.Fatalf("= %d %s\nmuốn 200 %s", resp.StatusCode, body, muon)
	}
	if l, c := resp.Header.Get("X-RateLimit-Limit"), resp.Header.Get("X-RateLimit-Remaining"); l != "300" || c != "299" {
		t.Errorf("X-RateLimit-Limit/Remaining = %q/%q, muốn 300/299", l, c)
	}
	data := `{"products":` + spHaiHitThu + `,"suggestions":["Soft Bronze"]}`
	soLenh(t, m.lenh.layVaXoa(true),
		"get search:v2:suggest:result:so",
		"set lock:search:v2:suggest:result:so <uuid> ex 5 nx",
		"get search:v2:suggest:queries:so",
		"get "+khoaV1Thu,
		`set search:v2:suggest:queries:so ["Soft Bronze"] ex 300`,
		"set search:v2:suggest:result:so "+data+" ex 300",
		"eval <lua> 1 lock:search:v2:suggest:result:so <uuid>",
	)
	for k, gt := range map[string]string{"search:v2:suggest:result:so": data, "search:v2:suggest:queries:so": `["Soft Bronze"]`} {
		if v, err := m.rdb.Get(ctx, k).Result(); err != nil || v != gt {
			t.Errorf("GET %s = %q (%v), muốn %q", k, v, err, gt)
		}
		if ttl := m.rdb.TTL(ctx, k).Val(); ttl <= 290*time.Second || ttl > 300*time.Second {
			t.Errorf("TTL %s = %v, muốn ≈ 300 s", k, ttl)
		}
	}
	if n := m.rdb.Exists(ctx, "lock:search:v2:suggest:result:so").Val(); n != 0 {
		t.Error("khoá chưa được nhả")
	}
	if v := m.rdb.Get(ctx, khoaV1Thu).Val(); v != v1BaThu {
		t.Errorf("v1 bị đổi: %q", v)
	}
	m.lenh.layVaXoa(false) // bỏ lệnh kiểm của chính test

	resp, body = m.goi(t, http.MethodHead, "/api/v1/search/suggest/?q=SO", nil)
	if resp.StatusCode != 200 || body != "" || resp.Header.Get("X-RateLimit-Limit") != "300" {
		t.Errorf("HEAD /suggest/?q=SO = %d %q, X-RateLimit-Limit %q; muốn 200 thân rỗng, 300",
			resp.StatusCode, body, resp.Header.Get("X-RateLimit-Limit"))
	}
	_, body = m.goi(t, http.MethodGet, "/api/v1/search/suggest?q=So", map[string]string{"Authorization": "Bearer rac"})
	if body != muon {
		t.Errorf("lần 3 (trúng cache, Bearer rác) = %s\nmuốn %s", body, muon)
	}
	soLenh(t, m.lenh.layVaXoa(true), "get search:v2:suggest:result:so", "get search:v2:suggest:result:so")
}

func ptrThu(s string) *string { return &s }

// Mirror (S4, S33): cùng body; không RateLimit, không TokenBucket, không
// header X-RateLimit-*; lệnh Redis duy nhất là GET key v1; không key
// search:v2:* hay lock:* nào được tạo, v1 không đổi.
func TestSuggest_RouterThat_Mirror(t *testing.T) {
	v := vcrSuggest(t, "so", 200, esHaiHitThu)
	d, _ := depsRedisThat(t)
	m := moSuggest(t, ptrThu(v1BaThu), &v, false, -1)
	resp, body := m.goi(t, http.MethodGet, "/api/v1/search/suggest?q=so", map[string]string{mirror.Header: d.Cfg.ShadowMirrorSecret})
	if muon := okSuggest(spHaiHitThu, `["Soft Bronze"]`); resp.StatusCode != 200 || body != muon {
		t.Fatalf("= %d %s\nmuốn 200 %s", resp.StatusCode, body, muon)
	}
	if v := resp.Header.Get("X-RateLimit-Limit"); v != "" {
		t.Errorf("mirror có X-RateLimit-Limit %q", v)
	}
	soLenh(t, m.lenh.layVaXoa(false), "get "+khoaV1Thu)
	ctx := context.Background()
	for _, mau := range []string{"search:v2:*", "lock:*"} {
		if keys, _, err := m.rdb.Scan(ctx, 0, mau, 1000).Result(); err != nil || len(keys) != 0 {
			t.Errorf("SCAN %s = %q (%v), muốn rỗng", mau, keys, err)
		}
	}
	if v := m.rdb.Get(ctx, khoaV1Thu).Val(); v != v1BaThu {
		t.Errorf("v1 bị đổi: %q", v)
	}
}

// Key v1 ở mọi dạng, cả hai mode, qua route (Review Focus (4)): vắng, "[]",
// hỏng, sai shape (ID-019) ⇒ 200 `suggestions: []` và KHÔNG SET key queries;
// null ⇒ 500 (NB-027) có header TokenBucket (không mirror); v1 không bao giờ
// bị ghi; mirror không tạo key search:v2:* hay lock:* nào. ES nhận đúng một
// lượt ở mọi ca, kể cả null: Go chờ cả hai nhánh song song (songSong) nên
// nhánh sản phẩm luôn chạy xong (esGia kiểm, itLuot false).
func TestSuggest_RouterThat_DanhSachV1(t *testing.T) {
	d, _ := depsRedisThat(t)
	for _, ca := range []struct {
		ten  string
		v1   *string
		body string
	}{
		{"vắng", nil, okSuggest(`[]`, `[]`)},
		{"[]", ptrThu(`[]`), okSuggest(`[]`, `[]`)},
		{"hỏng", ptrThu(`[{"query":`), okSuggest(`[]`, `[]`)},
		{"sai shape (ID-019)", ptrThu(`[{"query":5,"searchCount":1}]`), okSuggest(`[]`, `[]`)},
		{"null (NB-027)", ptrThu(`null`), loi500Thu},
	} {
		for _, laMirror := range []bool{false, true} {
			t.Run(ca.ten+map[bool]string{false: "", true: "/mirror"}[laMirror], func(t *testing.T) {
				v := vcrSuggest(t, "so", 200, esRongThu)
				m := moSuggest(t, ca.v1, &v, false, -1)
				var hdr map[string]string
				if laMirror {
					hdr = map[string]string{mirror.Header: d.Cfg.ShadowMirrorSecret}
				}
				resp, body := m.goi(t, http.MethodGet, "/api/v1/search/suggest?q=so", hdr)
				if !httpxtest.Khop(body, ca.body) {
					t.Errorf("= %d %s\nmuốn %s", resp.StatusCode, body, ca.body)
				}
				if muon := map[bool]string{false: "300", true: ""}[laMirror]; resp.Header.Get("X-RateLimit-Limit") != muon {
					t.Errorf("X-RateLimit-Limit = %q, muốn %q", resp.Header.Get("X-RateLimit-Limit"), muon)
				}
				ctx := context.Background()
				if n := m.rdb.Exists(ctx, "search:v2:suggest:queries:so").Val(); n != 0 {
					t.Error("key queries bị SET khi danh sách popular rỗng hay hỏng")
				}
				if ca.v1 != nil && m.rdb.Get(ctx, khoaV1Thu).Val() != *ca.v1 {
					t.Errorf("v1 bị ghi: %q", m.rdb.Get(ctx, khoaV1Thu).Val())
				}
				if n := m.rdb.Exists(ctx, khoaV1Thu).Val(); ca.v1 == nil && n != 0 {
					t.Error("v1 vắng mà route tạo key v1")
				}
				if laMirror {
					for _, mau := range []string{"search:v2:*", "lock:*"} {
						if keys, _, err := m.rdb.Scan(ctx, 0, mau, 1000).Result(); err != nil || len(keys) != 0 {
							t.Errorf("mirror: SCAN %s = %q (%v), muốn rỗng", mau, keys, err)
						}
					}
				}
			})
		}
	}
}

// ES lỗi qua route (Review Focus (5); NB-022: không breaker, không fallback):
// 400 ⇒ 1 lượt, 503 ⇒ 1 + ELASTICSEARCH_MAX_RETRIES lượt (esGia kiểm), ES
// sập ⇒ 500; mọi ca có header TokenBucket, không ghi key result, khoá đã nhả.
func TestSuggest_RouterThat_ESLoi(t *testing.T) {
	for _, ca := range []struct {
		ten    string
		status int // 0 ⇒ ES cổng chết
		thuLai int
	}{
		{"400", 400, -1},
		{"503 theo env", 503, -1},
		{"503 MAX_RETRIES 1", 503, 1},
		{"503 MAX_RETRIES 0", 503, 0},
		{"ES sập", 0, -1},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			var vcr *golden.VCR
			if ca.status != 0 {
				v := vcrSuggest(t, "so", ca.status, `{"error":{"type":"x"},"status":`+strconv.Itoa(ca.status)+`}`)
				vcr = &v
			}
			m := moSuggest(t, ptrThu(v1BaThu), vcr, false, ca.thuLai)
			resp, body := m.goi(t, http.MethodGet, "/api/v1/search/suggest?q=so", nil)
			if resp.StatusCode != 500 || !httpxtest.Khop(body, loi500Thu) || resp.Header.Get("X-RateLimit-Limit") != "300" {
				t.Errorf("= %d %s, X-RateLimit-Limit %q; muốn 500 %s, 300", resp.StatusCode, body, resp.Header.Get("X-RateLimit-Limit"), loi500Thu)
			}
			ctx := context.Background()
			if n := m.rdb.Exists(ctx, "search:v2:suggest:result:so", "lock:search:v2:suggest:result:so").Val(); n != 0 {
				t.Errorf("còn %d key result/khoá sau khi ES lỗi", n)
			}
		})
	}
}

// Bucket suggest cạn (chưa chụp sống được: cần 301 request — spec §13.6; mẫu
// golden 429 của popular): 429 `Retry after 1s.` (rate 5/s ⇒ resetMs 200),
// Remaining 0, Retry-After 1; query sai vẫn 429 (guard trước pipe); HEAD 429
// thân rỗng; không chạm cache hay ES (ES trỏ cổng chết). `updated` ở tương lai
// xa nên Lua không nạp thêm token, bất kể đồng hồ.
func TestSuggest_RouterThat_TokenBucketCan_429(t *testing.T) {
	m := moSuggest(t, nil, nil, false, -1)
	ctx := context.Background()
	muon := httpxtest.Loi(429, "Rate limit exceeded for 'suggest'. Retry after 1s.")
	for _, ca := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/search/suggest?q=so", muon},
		{http.MethodGet, "/api/v1/search/suggest/?q=a", muon},
		{http.MethodHead, "/api/v1/search/suggest?q=so", ""},
	} {
		if err := m.rdb.HSet(ctx, appredis.Keys.TokenBucket("suggest", m.ip), "tokens", "0", "updated", "9999999999999").Err(); err != nil {
			t.Fatal(err)
		}
		m.lenh.layVaXoa(false)
		resp, body := m.goi(t, ca.method, ca.path, nil)
		h := resp.Header
		if resp.StatusCode != 429 || !httpxtest.Khop(body, ca.body) || h.Get("X-RateLimit-Limit") != "300" ||
			h.Get("X-RateLimit-Remaining") != "0" || h.Get("Retry-After") != "1" {
			t.Errorf("%s %s = %d %q, Limit %q Remaining %q Retry-After %q; muốn 429 %q, 300, 0, 1",
				ca.method, ca.path, resp.StatusCode, body, h.Get("X-RateLimit-Limit"), h.Get("X-RateLimit-Remaining"), h.Get("Retry-After"), ca.body)
		}
		if l := m.lenh.layVaXoa(true); len(l) != 0 {
			t.Errorf("429 mà chạm cache: %q", l)
		}
	}
}

// Review Focus (1), (2) qua route: q ngoài Unicode 15 và khoảng trắng JS ⇒ 200,
// ES nhận đúng q (esGia so body), key cache là ToLowerJS(q) (Garay hạ chữ
// theo Unicode 17); NFD ⇒ 400 Matches, có header TokenBucket, không chạm ES
// (ES trỏ cổng chết: gọi là 500) hay cache.
func TestSuggest_RouterThat_UnicodeTheoV8(t *testing.T) {
	for _, ca := range []struct {
		query, q string
	}{
		{"q=a%F0%90%B5%90", "a" + string(rune(0x10D50))},
		{"q=%F0%B2%8E%B0%F0%B2%8E%B1", string([]rune{0x323B0, 0x323B1})},
		{"q=%E2%80%A8ab", string(rune(0x2028)) + "ab"},
		{"q=%EF%BB%BFab", string(rune(0xFEFF)) + "ab"},
		{"q=%0Bab", "\vab"},
		{"q=" + strings.Repeat("%F0%9D%90%80", 26), strings.Repeat(string(rune(0x1D400)), 26)},
	} {
		t.Run(ca.query, func(t *testing.T) {
			v := vcrSuggest(t, ca.q, 200, esRongThu)
			m := moSuggest(t, nil, &v, false, -1)
			resp, body := m.goi(t, http.MethodGet, "/api/v1/search/suggest?"+ca.query, nil)
			if resp.StatusCode != 200 || body != okSuggest(`[]`, `[]`) {
				t.Fatalf("= %d %s", resp.StatusCode, body)
			}
			k := appredis.Keys.SearchV2SuggestResult(jsquery.ToLowerJS(ca.q))
			if n := m.rdb.Exists(context.Background(), k).Val(); n != 1 {
				t.Errorf("không có key %q", k)
			}
		})
	}
	t.Run("NFD", func(t *testing.T) {
		m := moSuggest(t, nil, nil, false, -1)
		resp, body := m.goi(t, http.MethodGet, "/api/v1/search/suggest?q=die%CC%82%CC%A3n", nil)
		muon := `{"success":false,"data":null,"msg":"q must match /^[\\p{L}\\p{N}\\s\\-_.,]+$/u regular expression"}`
		if resp.StatusCode != 400 || !httpxtest.Khop(body, muon) || resp.Header.Get("X-RateLimit-Limit") != "300" {
			t.Errorf("= %d %s, X-RateLimit-Limit %q", resp.StatusCode, body, resp.Header.Get("X-RateLimit-Limit"))
		}
		if l := m.lenh.layVaXoa(true); len(l) != 0 {
			t.Errorf("400 mà chạm cache: %q", l)
		}
	})
}

// Hạ tầng golden search (chuanBiGoldenSearch, như replayGoldenFixture dùng)
// nối vào route suggest: Redis riêng có `redis` của golden, ES giả phát lại VCR
// — router trả đúng data dựng từ response đã ghi, và esGia nhận đúng một lượt
// với body bằng body Nest.
func TestSuggest_RouterThat_QuaChuanBiGoldenSearch(t *testing.T) {
	d, _ := depsRedisThat(t)
	r := golden.Request{ID: "thu-vcr", Method: http.MethodGet, Path: "/api/v1/search/suggest?q=bronze",
		ES: golden.ESVCR, Redis: map[string]string{khoaV1Thu: `[{"query":"Bronze Age","searchCount":2},{"query":"x","searchCount":1}]`}}
	docVCR := func(id string) (golden.VCR, error) { return vcrThu(200, responseThu), nil }
	dd := chuanBiGoldenSearch(t, d, golden.Record{Request: r, Status: 200}, docVCR)
	ip := ipRieng(t, dd.Redis, "/api/v1/search/suggest")
	h := buildRouter(dd)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		rq.RemoteAddr = ip + ":40000"
		h.ServeHTTP(w, rq)
	}))
	defer srv.Close()
	resp, body := replayQuaServer(t, srv, r)
	muon := okSuggest(`[{"productId":"p1","name":"Bronze","slug":"p1","thumbnailUrl":"","minPrice":120000.5}]`, `["Bronze Age"]`)
	if resp.StatusCode != 200 || string(body) != muon {
		t.Errorf("= %d %s\nmuốn 200 %s", resp.StatusCode, body, muon)
	}
}
