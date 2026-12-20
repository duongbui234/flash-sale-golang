package integration

// Hai probe Node của golden search (spec SP1 §13.2, S34, S40) chạy trên dist
// THẬT của NestJS — không mock: đây là oracle mà scripts/capture-golden.sh
// tin. Không cần Postgres, Redis, ES hay NestJS đang chạy (ES giả, Redis giả
// trong probe; các ca ở đây không chạm DB). Máy không có repo NestJS đã build
// (CI) thì Skip với thông điệp to, như test ES thật (spec §13.2).

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx/httpxtest"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

const (
	probeESBody  = "scripts/probe/p-search-es-body.mjs" // chạy với cmd.Dir = gốc repo
	probeOffline = "scripts/probe/p-search-offline.mjs" // chạy với cmd.Dir = gốc repo
)

// canNestDist: Skip ở -short; Skip BÁO TO khi thiếu node hay dist search của
// NestJS.
func canNestDist(t *testing.T) {
	t.Helper()
	canNestDistCo(t, "probe search", "Chạy local trước khi chụp golden search.",
		"modules/search/services/search-suggest.service.js")
}

// canNestDistAuth: như canNestDist cho probe auth (p-auth-offline.mjs,
// p-authn-blocklist.mjs) — dist phải có các class auth mà probe nạp. Dist cũ
// (build trước khi Nest có module auth đó) ⇒ Skip BÁO TO kèm file thiếu, không
// Fatal: build lại dist từ đúng commit Nest đang chạy (runbook cutover-log).
func canNestDistAuth(t *testing.T) {
	t.Helper()
	canNestDistCo(t, "probe auth", "Build lại backend/dist từ commit Nest đang chạy ở :8100 rồi chạy lại.",
		"modules/auth/auth.controller.js", "modules/auth/auth.service.js",
		"common/guards/jwt-auth.guard.js", "common/csrf/csrf.guard.js")
}

// canNestDistCo: Skip ở -short; Skip BÁO TO khi thiếu node hay một trong các
// file (đường dẫn dưới <NEST_BACKEND>/dist) — probe chỉ chạy ở máy có repo
// NestJS đã build (CI không có).
func canNestDistCo(t *testing.T, probe, goiY string, files ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(be, "dist", filepath.FromSlash(f))); err != nil {
			t.Skipf("KHÔNG CHẠY — thiếu dist của NestJS (%v): %s chỉ chạy ở máy có repo NestJS đã build (CI không có). %s",
				err, probe, goiY)
		}
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skipf("KHÔNG CHẠY — thiếu node trên PATH (%v)", err)
	}
}

// chayNode chạy `node <tham số…>` ở gốc repo; env thêm vào môi trường hiện có.
func chayNode(t *testing.T, env []string, thamSo ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("node", thamSo...)
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), env...)
	var out, loi strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &loi
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return out.String(), loi.String(), 0
	case errors.As(err, &ee):
		return out.String(), loi.String(), ee.ExitCode()
	}
	t.Fatalf("không chạy được node %v: %v", thamSo, err)
	return "", "", -1
}

// ketQuaESBody: một dòng output của p-search-es-body.mjs.
type ketQuaESBody struct {
	Path      string          `json:"path"`
	Route     string          `json:"route"`
	Status    int             `json:"status"`
	Msg       []string        `json:"msg"`
	Method    string          `json:"method"`
	URL       string          `json:"url"`
	Index     string          `json:"index"`
	Body      json.RawMessage `json:"body"`
	BodyRaw   string          `json:"bodyRaw"`
	CacheKeys []string        `json:"cacheKeys"`
}

func docESBody(t *testing.T, paths ...string) []ketQuaESBody {
	t.Helper()
	out, loi, code := chayNode(t, nil, append([]string{probeESBody}, paths...)...)
	if code != 0 {
		t.Fatalf("%s exit %d: %s", probeESBody, code, loi)
	}
	var kq []ketQuaESBody
	for _, d := range strings.Split(strings.TrimSpace(out), "\n") {
		var k ketQuaESBody
		if err := json.Unmarshal([]byte(d), &k); err != nil {
			t.Fatalf("dòng output hỏng %q: %v", d, err)
		}
		kq = append(kq, k)
	}
	if len(kq) != len(paths) {
		t.Fatalf("%d dòng output cho %d path", len(kq), len(paths))
	}
	return kq
}

// bodySuggest: body ES của suggest theo spec §13.A (thứ tự key như Nest).
func bodySuggest(q string) string {
	b, _ := json.Marshal(q)
	return `{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":` + string(b) +
		`,"operator":"and"}}},"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},` +
		`"size":5,"_source":["productId","name","slug","thumbnailUrl","minPrice"]}`
}

// p-search-es-body.mjs: body ES nguyên văn (so BYTE với spec §13.A), q đi
// nguyên văn (không trim, không NFC), key cache hạ chữ theo V8 (Garay Unicode
// 16, sigma cuối), route không phân biệt hoa thường và nhận "/" cuối; 400 không
// gọi ES; /search ra key cache đúng hashKey của Nest (KS1d Hd C6).
func TestProbeSearchESBody_BodyVaKhoaCache(t *testing.T) {
	canNestDist(t)
	nbsp := "a" + string(rune(0xA0)) + "b"
	garay, garayThuong := "a"+string(rune(0x10D50)), "a"+string(rune(0x10D70))
	kq := docESBody(t,
		"/api/v1/search/suggest?q=bronze",
		"/api/v1/search/suggest?q=Bronze",
		"/api/v1/Search/Suggest/?q=a%C2%A0b",
		"/api/v1/search/suggest?q=a%F0%90%B5%90",
		"/api/v1/search/suggest?q=%CE%A3%CE%91%CE%A3",
		"/api/v1/search/suggest?q=%20%20",
		"/api/v1/search/suggest?q=a",
		"/api/v1/search/suggest?q=ab&limit=5",
		"/api/v1/search?q=bronze&limit=3",
	)
	for i, tc := range []struct {
		q    string
		khoa string
	}{
		{"bronze", "bronze"}, {"Bronze", "bronze"}, {nbsp, nbsp}, {garay, garayThuong}, {"ΣΑΣ", "σας"}, {"  ", "  "},
	} {
		k := kq[i]
		if k.Status != 200 || k.Route != "suggest" || k.Method != "POST" || k.URL != "/products/_search" || k.Index != "products" {
			t.Errorf("%s: %+v", k.Path, k)
		}
		if k.BodyRaw != bodySuggest(tc.q) {
			t.Errorf("%s: bodyRaw\n  = %s\nmuốn %s", k.Path, k.BodyRaw, bodySuggest(tc.q))
		}
		if muon := []string{"search:suggest:result:" + tc.khoa, "search:suggest:queries:" + tc.khoa}; !slices.Equal(k.CacheKeys, muon) {
			t.Errorf("%s: cacheKeys = %q, muốn %q", k.Path, k.CacheKeys, muon)
		}
	}
	if k := kq[6]; k.Status != 400 || !slices.Equal(k.Msg, []string{"q must be longer than or equal to 2 characters"}) || k.BodyRaw != "" {
		t.Errorf("q=a: %+v, muốn 400 MinLength không body", k)
	}
	if k := kq[7]; k.Status != 400 || !slices.Equal(k.Msg, []string{"property limit should not exist"}) {
		t.Errorf("limit=5: %+v, muốn 400 whitelist", k)
	}
	if k := kq[8]; k.Status != 200 || k.Route != "search" ||
		!slices.Equal(k.CacheKeys, []string{"search:result:9bea9796bbaf0939920ab201a8bb6402"}) ||
		!strings.HasPrefix(k.BodyRaw, `{"query":{"function_score":`) || !strings.Contains(k.BodyRaw, `"size":3,`) {
		t.Errorf("/search: %+v", k)
	}
	_, loi, code := chayNode(t, nil, probeESBody, "/api/v1/products?q=ab")
	if code != 2 || !strings.Contains(loi, "không phải route search") {
		t.Errorf("path ngoài route search: exit %d, stderr %q; muốn exit 2", code, loi)
	}
}

// ketQuaOffline: output --chup của p-search-offline.mjs.
type ketQuaOffline struct {
	Status  int         `json:"status"`
	Headers [][2]string `json:"headers"`
	Body    string      `json:"body"`
	ESLuot  int         `json:"esLuot"`
	LoiES   []string    `json:"loiES"`
}

func (k ketQuaOffline) header(ten string) string {
	for _, h := range k.Headers {
		if strings.EqualFold(h[0], ten) {
			return h[1]
		}
	}
	return ""
}

// chupOffline chạy --chup với muc và vcr (nil ⇒ null).
func chupOffline(t *testing.T, muc map[string]any, vcr any) (ketQuaOffline, string, int) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "chup.json")
	raw, err := json.Marshal(map[string]any{"muc": muc, "vcr": vcr})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, nil, probeOffline, "--chup", f)
	var k ketQuaOffline
	if err := json.Unmarshal([]byte(out), &k); err != nil {
		t.Fatalf("output --chup hỏng (%v): stdout %q stderr %q", err, out, loi)
	}
	return k, loi, code
}

// Hit tổng hợp cho nhánh map của suggest (KS1d Sg §4): minPrice vắng, slug và
// thumbnailUrl null, số 1e21, HTML trong tên.
const hitsSuggestThu = `{"timed_out":false,"hits":{"total":{"value":3,"relation":"eq"},"max_score":2,"hits":[` +
	`{"_index":"products_v1_x","_id":"a","_score":2,"_source":{"minPrice":199000,"thumbnailUrl":"https://x/a.jpg","name":"Soft <A> & \"B\"","productId":"id-a","slug":"soft-a"}},` +
	`{"_index":"products_v1_x","_id":"b","_score":1.5,"_source":{"productId":"id-b","name":"Thiếu minPrice","slug":null,"thumbnailUrl":null}},` +
	`{"_index":"products_v1_x","_id":"c","_score":1.4,"_source":{"productId":"id-c","name":"Số lớn","minPrice":1e21}}]}}`

const v1Thu = `[{"query":"Soft Bronze","searchCount":5},{"query":"ΣΑΣ","searchCount":3},{"query":"ʰΣΑ","searchCount":2}]`

// p-search-offline.mjs --chup: app Nest offline (SearchController, guard,
// filter, interceptor thật của dist) cho đúng response của các nhánh mà Nest
// sống không cho chụp — suggestions khác rỗng từ v1, ES chết, v1 null, ES 502
// thử lại — và từ chối VCR có body lệch.
func TestProbeSearchOffline_Chup(t *testing.T) {
	canNestDist(t)
	eb := docESBody(t, "/api/v1/search/suggest?q=so")[0]
	vcr := func(status int, body string) map[string]any {
		return map[string]any{"path": eb.Path,
			"request":  map[string]any{"index": "products", "body": json.RawMessage(eb.Body)},
			"response": map[string]any{"status": status, "body": json.RawMessage(body)}}
	}
	muc := func(es, v1 string) map[string]any {
		m := map[string]any{"id": "thu", "method": "GET", "path": eb.Path, "es": es, "probe": "search-offline"}
		if v1 != "" {
			m["redis"] = map[string]string{"search:popular:v1:top20": v1}
		}
		return m
	}
	loi500 := httpxtest.Loi(500, "Internal server error")

	t.Run("suggestions khác rỗng từ v1, map hit như Nest", func(t *testing.T) {
		k, loi, code := chupOffline(t, muc("vcr", v1Thu), vcr(200, hitsSuggestThu))
		muon := `{"success":true,"data":{"products":[` +
			`{"productId":"id-a","name":"Soft <A> & \"B\"","slug":"soft-a","thumbnailUrl":"https://x/a.jpg","minPrice":199000},` +
			`{"productId":"id-b","name":"Thiếu minPrice","slug":"id-b","thumbnailUrl":""},` +
			`{"productId":"id-c","name":"Số lớn","slug":"id-c","thumbnailUrl":"","minPrice":1e+21}],` +
			`"suggestions":["Soft Bronze"]},"msg":"Thao tác thành công"}`
		if code != 0 || k.Status != 200 || k.Body != muon || k.ESLuot != 1 || len(k.LoiES) != 0 {
			t.Errorf("exit %d, %d %s (esLuot %d, loiES %q, stderr %q)\nmuốn 200 %s", code, k.Status, k.Body, k.ESLuot, k.LoiES, loi, muon)
		}
		if k.header("X-RateLimit-Limit") != "300" || k.header("Content-Type") != "application/json; charset=utf-8" ||
			k.header("Access-Control-Allow-Origin") != "http://localhost:3000" || k.header("X-Correlation-ID") == "" {
			t.Errorf("header thiếu hay sai: %q", k.Headers)
		}
	})
	t.Run("es chet: 500 sau lỗi kết nối, header TokenBucket vẫn có", func(t *testing.T) {
		k, _, code := chupOffline(t, muc("chet", ""), nil)
		if code != 0 || k.Status != 500 || httpxtest.BoCorrelation(k.Body) != loi500 || k.ESLuot != 0 || k.header("X-RateLimit-Limit") != "300" {
			t.Errorf("exit %d, %d %s esLuot %d, X-RateLimit-Limit %q", code, k.Status, k.Body, k.ESLuot, k.header("X-RateLimit-Limit"))
		}
	})
	t.Run("v1 là JSON null: 500 (NB-027)", func(t *testing.T) {
		k, _, code := chupOffline(t, muc("vcr", "null"), vcr(200, hitsSuggestThu))
		if code != 0 || k.Status != 500 || httpxtest.BoCorrelation(k.Body) != loi500 {
			t.Errorf("exit %d, %d %s", code, k.Status, k.Body)
		}
	})
	t.Run("ES 502: Nest thử lại đủ 3 lượt rồi 500", func(t *testing.T) {
		k, _, code := chupOffline(t, muc("vcr", ""), vcr(502, `{"error":"bad gateway"}`))
		if code != 0 || k.Status != 500 || k.ESLuot != 3 || len(k.LoiES) != 0 {
			t.Errorf("exit %d, %d esLuot %d loiES %q", code, k.Status, k.ESLuot, k.LoiES)
		}
	})
	t.Run("VCR có body lệch: exit 1, báo lỗi ES giả", func(t *testing.T) {
		v := vcr(200, hitsSuggestThu)
		v["request"] = map[string]any{"index": "products", "body": json.RawMessage(bodySuggest("SO"))}
		k, loi, code := chupOffline(t, muc("vcr", ""), v)
		if code != 1 || len(k.LoiES) != 1 || !strings.Contains(loi, "LỖI ES giả: body Nest gửi lệch body của VCR") {
			t.Errorf("exit %d, loiES %q, stderr %q; muốn exit 1 và báo body lệch", code, k.LoiES, loi)
		}
	})
}

// --kiem đòi ≥ 3 golden sống mỗi route: thư mục golden không có golden search
// nào thì exit 1, không bao giờ "xanh rỗng". Không --route ⇒ cả ba route
// (search từ lát 1d.2).
func TestProbeSearchOffline_KiemThieuGoldenSong(t *testing.T) {
	canNestDist(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "responses"), 0o700); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, []string{"GOLDEN_DIR=" + dir}, probeOffline, "--kiem")
	if code != 1 || !strings.Contains(out, "THIẾU  search: 0 golden sống") ||
		!strings.Contains(out, "THIẾU  suggest: 0 golden sống") || !strings.Contains(out, "THIẾU  popular: 0 golden sống") {
		t.Errorf("exit %d, stdout %q, stderr %q; muốn exit 1 và báo thiếu cho cả ba route", code, out, loi)
	}
}

// volatileAppOffline: tập VOLATILE đọc từ chính scripts/probe/p-search-offline.mjs
// (cùng tập của scripts/capture-golden.sh), để golden dựng trong test lọc
// header đúng như lượt chụp thật.
func volatileAppOffline(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("../..", probeOffline))
	if err != nil {
		t.Fatal(err)
	}
	_, sau, ok := strings.Cut(string(raw), "\nconst VOLATILE = new Set([\n")
	khoi, _, ok2 := strings.Cut(sau, "\n]);\n")
	if !ok || !ok2 {
		t.Fatalf("%s: không thấy khối `const VOLATILE = new Set([…]);`", probeOffline)
	}
	m := map[string]bool{}
	for _, d := range strings.Split(khoi, "\n") {
		ten := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(d), "'"), "',")
		if ten == "" || strings.ContainsAny(ten, "' ") {
			t.Fatalf("%s: dòng lạ trong VOLATILE: %q", probeOffline, d)
		}
		m[ten] = true
	}
	if !m["date"] || !m["x-correlation-id"] || m["x-ratelimit-limit"] {
		t.Fatalf("VOLATILE đọc sai: %v", m)
	}
	return m
}

// banGhiGolden dựng golden từ output --chup như write_record của
// scripts/capture-golden.sh: tên header hạ chữ (lặp thì cái sau thắng), header
// volatile chỉ giữ tên, body là JSON nếu parse được, không thì bodyRaw.
func chuanHoaThanGolden(raw string) (any, bool) {
	var body any
	than := strings.TrimSpace(raw)
	if than == "" || than == "null" || !json.Valid([]byte(than)) {
		return nil, false
	}
	if err := json.Unmarshal([]byte(than), &body); err != nil {
		return nil, false
	}
	if m, ok := body.(map[string]any); ok {
		if id, ok := m["correlationId"].(string); ok && id != "unknown" {
			m["correlationId"] = golden.CorrelationIDGolden
		}
	}
	return body, true
}

func banGhiGolden(t *testing.T, muc map[string]any, k ketQuaOffline, volatile map[string]bool) []byte {
	t.Helper()
	gop := map[string]string{}
	for _, h := range k.Headers {
		gop[strings.ToLower(h[0])] = h[1]
	}
	headers, tenVolatile := map[string]string{}, []string{}
	for ten, v := range gop {
		if volatile[ten] {
			tenVolatile = append(tenVolatile, ten)
		} else {
			headers[ten] = v
		}
	}
	slices.Sort(tenVolatile)
	rec := map[string]any{"request": muc, "status": k.Status, "headers": headers, "volatileHeaders": tenVolatile,
		"body": nil, "bodyRaw": k.Body}
	if than, ok := chuanHoaThanGolden(k.Body); ok {
		rec["body"], rec["bodyRaw"] = than, nil
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// --kiem là chốt độ trung thực DUY NHẤT trước khi ghi golden probe (S40): nó
// phải BẮT ĐƯỢC LỆCH, không chỉ nhánh THIẾU. Bốn golden 400 của suggest (không
// cần ES hay DB) dựng bằng chính --chup vào thư mục tạm. Không sửa gì ⇒ exit 0,
// mọi mục KHỚP. Sửa MỘT chỗ của MỘT golden (status, giá trị header, header
// thừa, header thiếu, body JSON, bodyRaw) ⇒ exit 1, dòng LỆCH nêu đúng mục đó
// kèm chi tiết, các mục còn lại vẫn KHỚP.
func TestProbeSearchOffline_KiemBatLech(t *testing.T) {
	canNestDist(t)
	volatile := volatileAppOffline(t)
	cacMuc := []map[string]any{
		{"id": "kiem-400-ngan", "method": "GET", "path": "/api/v1/search/suggest?q=a"},
		{"id": "kiem-400-thieu-q", "method": "GET", "path": "/api/v1/search/suggest"},
		{"id": "kiem-400-whitelist", "method": "GET", "path": "/api/v1/search/suggest?q=ab&limit=5"},
		{"id": "kiem-400-head", "method": "HEAD", "path": "/api/v1/search/suggest?q=a"},
	}
	golden := map[string][]byte{}
	for _, m := range cacMuc {
		k, loi, code := chupOffline(t, m, nil)
		if code != 0 || k.Status != 400 || k.ESLuot != 0 || len(k.LoiES) != 0 || k.header("X-RateLimit-Limit") != "300" {
			t.Fatalf("--chup %s %s: exit %d, %d esLuot %d loiES %q X-RateLimit-Limit %q, stderr %q",
				m["method"], m["path"], code, k.Status, k.ESLuot, k.LoiES, k.header("X-RateLimit-Limit"), loi)
		}
		golden[m["id"].(string)] = banGhiGolden(t, m, k, volatile)
	}
	if g := string(golden["kiem-400-head"]); !strings.Contains(g, `"body":null`) || !strings.Contains(g, `"bodyRaw":""`) {
		t.Fatalf("golden HEAD phải có body null, bodyRaw rỗng: %s", g)
	}
	if g := string(golden["kiem-400-whitelist"]); !strings.Contains(g, `"bodyRaw":null`) || !strings.Contains(g, `"msg":"property limit should not exist"`) {
		t.Fatalf("golden whitelist phải có body JSON: %s", g)
	}

	headerCua := func(g map[string]any) map[string]any { return g["headers"].(map[string]any) }
	for _, tc := range []struct {
		ten, id, chiTiet string
		sua              func(g map[string]any)
	}{
		{"không sửa gì: mọi mục KHỚP", "", "", nil},
		{"đổi status", "kiem-400-ngan", "status 400 ≠ 401",
			func(g map[string]any) { g["status"] = 401 }},
		{"đổi giá trị một header", "kiem-400-thieu-q", `header x-ratelimit-limit: "300" ≠ "301"`,
			func(g map[string]any) { headerCua(g)["x-ratelimit-limit"] = "301" }},
		{"golden có header thừa", "kiem-400-whitelist", `header x-them: undefined ≠ "1"`,
			func(g map[string]any) { headerCua(g)["x-them"] = "1" }},
		{"golden thiếu một header", "kiem-400-ngan", `header x-frame-options: "DENY" ≠ undefined`,
			func(g map[string]any) { delete(headerCua(g), "x-frame-options") }},
		{"đổi body JSON", "kiem-400-whitelist", `"msg":"property limit should exist"`,
			func(g map[string]any) { g["body"].(map[string]any)["msg"] = "property limit should exist" }},
		{"đổi bodyRaw", "kiem-400-head", `body "" ≠ bodyRaw "x"`,
			func(g map[string]any) { g["bodyRaw"] = "x" }},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "responses"), 0o700); err != nil {
				t.Fatal(err)
			}
			for id, raw := range golden {
				if id == tc.id {
					var g map[string]any
					if err := json.Unmarshal(raw, &g); err != nil {
						t.Fatal(err)
					}
					tc.sua(g)
					var err error
					if raw, err = json.Marshal(g); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(filepath.Join(dir, "responses", id+".json"), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, loi, code := chayNode(t, []string{"GOLDEN_DIR=" + dir}, probeOffline, "--kiem", "--route", "suggest")
			dong := strings.Split(out, "\n")
			for _, m := range cacMuc {
				id, muon := m["id"].(string), "KHỚP"
				if id == tc.id {
					muon = "LỆCH"
				}
				if !slices.Contains(dong, muon+"  suggest  "+id) {
					t.Errorf("thiếu dòng %q\nstdout:\n%s\nstderr: %s", muon+"  suggest  "+id, out, loi)
				}
			}
			if tc.id == "" {
				if code != 0 || !strings.Contains(out, "KHỚP: app offline cho đúng response của mọi golden sống đã kiểm.") {
					t.Errorf("exit %d, muốn 0 và dòng KHỚP cuối\nstdout:\n%s\nstderr: %s", code, out, loi)
				}
				return
			}
			if code != 1 || !strings.Contains(out, "\n1 kiểm tra LỆCH hay THIẾU") || !strings.Contains(out, tc.chiTiet) {
				t.Errorf("exit %d, muốn 1, báo 1 kiểm tra LỆCH và chi tiết %q\nstdout:\n%s\nstderr: %s", code, tc.chiTiet, out, loi)
			}
		})
	}
}

// GET /api/v1/search trên app offline (lát 1d.2, spec §13.B "Golden"): ES chết,
// hay VCR mà ES trả 400, ⇒ SearchFallbackService THẬT (FTS). q chỉ có dấu câu
// ⇒ tsquery rỗng ⇒ emptyResult, không chạy SQL, nên các ca ở đây không chạm
// DB. VCR ES 200 ⇒ data của nhánh ES. Header TokenBucket của bucket search
// (Limit 60).
func TestProbeSearchOffline_ChupTimKiem(t *testing.T) {
	canNestDist(t)
	eb := docESBody(t, "/api/v1/search?q=...")[0]
	if eb.Status != 200 || eb.Route != "search" {
		t.Fatalf("p-search-es-body: %+v, muốn 200 route search", eb)
	}
	vcr := func(status int, body string) map[string]any {
		return map[string]any{"path": eb.Path,
			"request":  map[string]any{"index": "products", "body": json.RawMessage(eb.Body)},
			"response": map[string]any{"status": status, "body": json.RawMessage(body)}}
	}
	muc := func(es string) map[string]any {
		return map[string]any{"id": "thu", "method": "GET", "path": eb.Path, "es": es, "probe": "search-offline"}
	}
	const rongFTS = `{"success":true,"data":{"items":[],"totalEstimate":0,"nextCursor":null,"facets":null,` +
		`"didYouMean":null,"degraded":true,"degradedReason":"search_engine_unavailable","backend":"postgres-fts"},` +
		`"msg":"Thao tác thành công"}`
	const loi400 = `{"error":{"root_cause":[{"type":"illegal_argument_exception","reason":"thu"}],` +
		`"type":"search_phase_execution_exception","reason":"all shards failed"},"status":400}`
	const motHit = `{"timed_out":false,"hits":{"total":{"value":1,"relation":"eq"},"max_score":1,"hits":[` +
		`{"_index":"products_v1_x","_id":"a","_score":1,"_source":{"productId":"id-a","shopId":"shop-a","name":"A",` +
		`"slug":"a","thumbnailUrl":"https://x/a.jpg","minPrice":1,"maxPrice":2,"avgRating":0,"reviewCount":0,` +
		`"soldCount":0,"isFlashSale":false},"sort":[1,"id-a"]}]}}`

	for _, tc := range []struct {
		ten    string
		es     string
		vcr    any
		esLuot int
	}{
		{"es chet: FTS, emptyResult", "chet", nil, 0},
		{"VCR ES 400: đúng 1 lượt rồi FTS", "vcr", vcr(400, loi400), 1},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			k, loi, code := chupOffline(t, muc(tc.es), tc.vcr)
			if code != 0 || k.Status != 200 || k.Body != rongFTS || k.ESLuot != tc.esLuot || len(k.LoiES) != 0 ||
				k.header("X-RateLimit-Limit") != "60" {
				t.Errorf("exit %d, %d %s (esLuot %d, loiES %q, X-RateLimit-Limit %q, stderr %q)\nmuốn 200 %s",
					code, k.Status, k.Body, k.ESLuot, k.LoiES, k.header("X-RateLimit-Limit"), loi, rongFTS)
			}
		})
	}
	t.Run("VCR ES 200: data của nhánh ES", func(t *testing.T) {
		k, loi, code := chupOffline(t, muc("vcr"), vcr(200, motHit))
		if code != 0 || k.Status != 200 || k.ESLuot != 1 || len(k.LoiES) != 0 ||
			!strings.Contains(k.Body, `"items":[{"productId":"id-a","shopId":"shop-a","name":"A","slug":"a",`) ||
			!strings.Contains(k.Body, `"degraded":false,"backend":"elasticsearch"}`) || strings.Contains(k.Body, "degradedReason") {
			t.Errorf("exit %d, %d %s (esLuot %d, loiES %q, stderr %q)", code, k.Status, k.Body, k.ESLuot, k.LoiES, loi)
		}
	})
}

// --kiem --route search (lát 1d.2): chỉ golden sống của GET /api/v1/search
// (đúng 3 segment, một "/" cuối) thuộc route search — golden của suggest (path
// dưới /api/v1/search/) thì không. Ba golden 400 của /search và một của suggest
// dựng bằng chính --chup (không cần ES hay DB). Không sửa gì ⇒ exit 0, đúng ba
// dòng KHỚP của route search; đổi status của một golden /search ⇒ LỆCH.
func TestProbeSearchOffline_KiemRouteSearch(t *testing.T) {
	canNestDist(t)
	volatile := volatileAppOffline(t)
	cacMuc := []map[string]any{
		{"id": "tk-400-thieu-q", "method": "GET", "path": "/api/v1/search"},
		{"id": "tk-400-gach-cuoi", "method": "GET", "path": "/api/v1/search/?q=ab&x=1"},
		{"id": "tk-400-head", "method": "HEAD", "path": "/api/v1/search?q=ab&limit=0"},
		{"id": "suggest-400-ngan", "method": "GET", "path": "/api/v1/search/suggest?q=a"},
	}
	golden := map[string][]byte{}
	for _, m := range cacMuc {
		k, loi, code := chupOffline(t, m, nil)
		tran := "60"
		if strings.HasPrefix(m["id"].(string), "suggest-") {
			tran = "300"
		}
		if code != 0 || k.Status != 400 || k.ESLuot != 0 || k.header("X-RateLimit-Limit") != tran {
			t.Fatalf("--chup %s %s: exit %d, %d esLuot %d X-RateLimit-Limit %q, stderr %q",
				m["method"], m["path"], code, k.Status, k.ESLuot, k.header("X-RateLimit-Limit"), loi)
		}
		golden[m["id"].(string)] = banGhiGolden(t, m, k, volatile)
	}
	for _, tc := range []struct{ ten, lech string }{{"không sửa gì", ""}, {"đổi status", "tk-400-head"}} {
		t.Run(tc.ten, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "responses"), 0o700); err != nil {
				t.Fatal(err)
			}
			for id, raw := range golden {
				if id == tc.lech {
					raw = []byte(strings.Replace(string(raw), `"status":400`, `"status":401`, 1))
				}
				if err := os.WriteFile(filepath.Join(dir, "responses", id+".json"), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, loi, code := chayNode(t, []string{"GOLDEN_DIR=" + dir}, probeOffline, "--kiem", "--route", "search")
			var dongRoute []string
			for _, d := range strings.Split(out, "\n") {
				if strings.HasPrefix(d, "KHỚP  ") || strings.HasPrefix(d, "LỆCH  ") {
					dongRoute = append(dongRoute, d)
				}
			}
			muon := []string{"KHỚP  search  tk-400-gach-cuoi", "KHỚP  search  tk-400-head", "KHỚP  search  tk-400-thieu-q"}
			muonCode := 0
			if tc.lech != "" {
				muon[1], muonCode = "LỆCH  search  tk-400-head", 1
			}
			if code != muonCode || !slices.Equal(dongRoute, muon) {
				t.Errorf("exit %d, dòng %q; muốn exit %d, %q\nstdout:\n%s\nstderr: %s", code, dongRoute, muonCode, muon, out, loi)
			}
		})
	}
}
