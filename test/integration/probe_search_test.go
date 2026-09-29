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
)

const (
	probeESBody  = "scripts/probe/p-search-es-body.mjs" // chạy với cmd.Dir = gốc repo
	probeOffline = "scripts/probe/p-search-offline.mjs" // chạy với cmd.Dir = gốc repo
)

// canNestDist: Skip ở -short; Skip BÁO TO khi thiếu node hay dist của NestJS.
func canNestDist(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	be := os.Getenv("NEST_BACKEND")
	if be == "" {
		be = "/home/ddevtk/code/flash-sale/backend"
	}
	if _, err := os.Stat(filepath.Join(be, "dist", "modules", "search", "services", "search-suggest.service.js")); err != nil {
		t.Skipf("KHÔNG CHẠY — thiếu dist của NestJS (%v): probe search chỉ chạy ở máy có repo NestJS đã build (CI không có). "+
			"Chạy local trước khi chụp golden search.", err)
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
	const loi500 = `{"success":false,"data":null,"msg":"Internal server error"}`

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
		if code != 0 || k.Status != 500 || k.Body != loi500 || k.ESLuot != 0 || k.header("X-RateLimit-Limit") != "300" {
			t.Errorf("exit %d, %d %s esLuot %d, X-RateLimit-Limit %q", code, k.Status, k.Body, k.ESLuot, k.header("X-RateLimit-Limit"))
		}
	})
	t.Run("v1 là JSON null: 500 (NB-027)", func(t *testing.T) {
		k, _, code := chupOffline(t, muc("vcr", "null"), vcr(200, hitsSuggestThu))
		if code != 0 || k.Status != 500 || k.Body != loi500 {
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
// nào thì exit 1, không bao giờ "xanh rỗng".
func TestProbeSearchOffline_KiemThieuGoldenSong(t *testing.T) {
	canNestDist(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "responses"), 0o700); err != nil {
		t.Fatal(err)
	}
	out, loi, code := chayNode(t, []string{"GOLDEN_DIR=" + dir}, probeOffline, "--kiem")
	if code != 1 || !strings.Contains(out, "THIẾU  suggest: 0 golden sống") || !strings.Contains(out, "THIẾU  popular: 0 golden sống") {
		t.Errorf("exit %d, stdout %q, stderr %q; muốn exit 1 và báo thiếu cho cả hai route", code, out, loi)
	}
}
