package integration

// scripts/capture-golden.sh với mục search (spec SP1 §13.2 "Golden VCR và app
// Nest offline", S34, S40). Như capture_golden_test.go: chạy CHÍNH script với
// NestJS giả, cộng một ES giả (httptest), một Redis giả nói RESP chỉ trả lời
// lệnh ĐỌC, và hai probe Node thay bằng script Python giả (LENH_ES_BODY,
// LENH_OFFLINE) — không cần repo NestJS, không chạm ES, Redis hay DB dev. Khoá:
//   - `es: vcr`: body lấy từ probe, POST hai lần lên ES (trước và sau khi
//     chụp), chờ key cache Nest hết hạn, VCR es/<id>.json đúng định dạng mà
//     golden.KiemThuMucES đọc; ES đổi giữa hai lần thì không ghi gì;
//   - v1: GET trước và sau request, ghi giá trị trước vào `redis` của golden;
//     đổi giữa chừng hay lệch giá trị khai thì dừng; vắng và "[]" như nhau;
//   - probe: chụp sau mục sống, sau MỘT lần --kiem; golden ghi nguon; --kiem
//     hỏng thì không ghi golden probe nào;
//   - khai sai thì exit 2 trước khi gọi mạng; script không gửi lệnh ghi Redis.

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

const khoaV1 = "search:popular:v1:top20"

// redisRESPGia: Redis giả nói RESP. Chỉ nhận kết nối mở bằng đúng
// `AUTH <token>` — token ngẫu nhiên của test, script nhận qua REDIS_PASSWORD
// và gửi AUTH khi biến có (RedisChiDoc của scripts/capture-golden.sh). Kết nối
// khác (một test của package khác nối nhầm cổng tạm này) bị đóng ngay, không
// trả lời, không ghi lệnh nào. AUTH mở kết nối không vào nhật ký. Sau đó chỉ
// trả lời AUTH, SELECT, GET, EXISTS, PTTL; lệnh khác được ghi lại và trả lỗi —
// test đòi không có lệnh nào như vậy.
type redisRESPGia struct {
	ln    net.Listener
	token string
	mu    sync.Mutex
	kho   map[string]string
	han   map[string]time.Time
	lenh  []string
}

func taoRedisRESPGia(t *testing.T) *redisRESPGia {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &redisRESPGia{ln: ln, token: "redis-gia-" + randSuffix(t), kho: map[string]string{}, han: map[string]time.Time{}}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go r.phucVu(c)
		}
	}()
	return r
}

func (r *redisRESPGia) port() string { return strconv.Itoa(r.ln.Addr().(*net.TCPAddr).Port) }

func (r *redisRESPGia) dat(k, v string, ttl time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kho[k] = v
	delete(r.han, k)
	if ttl > 0 {
		r.han[k] = time.Now().Add(ttl)
	}
}

func (r *redisRESPGia) cacLenh() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.lenh)
}

func (r *redisRESPGia) phucVu(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	daAuth := false
	for {
		a, err := docLenhRESPGia(br)
		if err != nil {
			return // đọc lỗi, lệnh hỏng hay cụt: đóng kết nối, không panic
		}
		if !daAuth {
			if len(a) != 2 || !strings.EqualFold(a[0], "AUTH") || a[1] != r.token {
				return // kết nối không phải của script trong test: không ghi gì
			}
			daAuth = true
			if _, err := io.WriteString(c, "+OK\r\n"); err != nil {
				return
			}
			continue
		}
		if _, err := io.WriteString(c, r.traLoi(a)); err != nil {
			return
		}
	}
}

// docLenhRESPGia đọc một lệnh `*N\r\n` rồi N lần `$len\r\n<byte>\r\n`. Dòng
// thiếu, cụt (chuỗi rỗng khi kết nối đóng), không đúng tiền tố, mảng rỗng hay
// độ dài âm đều là lỗi, không bao giờ panic.
func docLenhRESPGia(br *bufio.Reader) ([]string, error) {
	dong, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(dong, "*") {
		return nil, fmt.Errorf("không phải mảng RESP: %q", dong)
	}
	n, err := strconv.Atoi(strings.TrimSpace(dong[1:]))
	if err != nil || n < 1 || n > 64 {
		return nil, fmt.Errorf("độ dài mảng hỏng: %q", dong)
	}
	a := make([]string, n)
	for i := range a {
		dl, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if len(dl) < 2 || dl[0] != '$' {
			return nil, fmt.Errorf("bulk string hỏng: %q", dl)
		}
		m, err := strconv.Atoi(strings.TrimSpace(dl[1:]))
		if err != nil || m < 0 || m > 1<<20 {
			return nil, fmt.Errorf("độ dài bulk hỏng: %q", dl)
		}
		b := make([]byte, m+2)
		if _, err := io.ReadFull(br, b); err != nil {
			return nil, err
		}
		a[i] = string(b[:m])
	}
	return a, nil
}

func (r *redisRESPGia) traLoi(a []string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lenh = append(r.lenh, strings.Join(a, " "))
	if len(a) > 1 {
		if h, co := r.han[a[1]]; co && time.Now().After(h) {
			delete(r.kho, a[1])
			delete(r.han, a[1])
		}
	}
	switch strings.ToUpper(a[0]) {
	case "AUTH", "SELECT":
		return "+OK\r\n"
	case "GET":
		v, co := r.kho[a[1]]
		if !co {
			return "$-1\r\n"
		}
		return fmt.Sprintf("$%d\r\n%s\r\n", len(v), v)
	case "EXISTS":
		if _, co := r.kho[a[1]]; co {
			return ":1\r\n"
		}
		return ":0\r\n"
	case "PTTL":
		if _, co := r.kho[a[1]]; !co {
			return ":-2\r\n"
		}
		h, co := r.han[a[1]]
		if !co {
			return ":-1\r\n"
		}
		return fmt.Sprintf(":%d\r\n", time.Until(h).Milliseconds())
	}
	return "-ERR lệnh không được phép trong Redis giả chỉ đọc\r\n"
}

// guiThoRESP nối thẳng vào r, gửi nguyên văn gui, đóng chiều ghi rồi đọc tới
// khi server đóng kết nối; trả mọi byte server gửi về.
func guiThoRESP(t *testing.T, r *redisRESPGia, gui string) string {
	t.Helper()
	c, err := net.DialTimeout("tcp", r.ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(c, gui); err != nil {
		t.Fatal(err)
	}
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	tra, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("đọc trả lời: %v (server phải đóng kết nối)", err)
	}
	return string(tra)
}

// Redis RESP giả chỉ phục vụ script của chính test (I-1 của review cuối 1d.1):
// `go test ./...` chạy nhiều package song song, một client lạ nối nhầm cổng tạm
// này thì lệnh của nó không được lọt vào nhật ký mà các ca của
// TestCaptureGolden_MucSearch so. Kết nối không mở bằng đúng `AUTH <token>`
// bị đóng, không trả lời, không ghi gì. Lệnh RESP hỏng hay cụt chỉ đóng kết
// nối: panic trong goroutine của server làm sập cả binary test.
func TestRedisRESPGia_ChiNhanKetNoiCuaTest(t *testing.T) {
	for _, tc := range []struct{ ten, gui string }{
		{"không AUTH", "*2\r\n$3\r\nGET\r\n$1\r\nk\r\n"},
		{"AUTH sai token", "*2\r\n$4\r\nAUTH\r\n$3\r\nsai\r\n*2\r\n$3\r\nGET\r\n$1\r\nk\r\n"},
		{"AUTH kèm user", "*3\r\n$4\r\nAUTH\r\n$7\r\ndefault\r\n$3\r\nsai\r\n"},
		{"không phải RESP", "GET / HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"cụt sau dòng mảng", "*2\r\n"},
		{"dòng bulk rỗng", "*1\r\n\n"},
		{"cụt giữa bulk", "*1\r\n$3\r\nGE"},
		{"độ dài bulk âm", "*1\r\n$-5\r\n"},
		{"mảng rỗng", "*0\r\n"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			r := taoRedisRESPGia(t)
			if tra := guiThoRESP(t, r, tc.gui); tra != "" {
				t.Errorf("server trả %q, muốn đóng kết nối không trả lời", tra)
			}
			if got := r.cacLenh(); len(got) != 0 {
				t.Errorf("nhật ký có %q từ kết nối không phải của test", got)
			}
		})
	}

	t.Run("AUTH đúng token: phục vụ, AUTH không vào nhật ký", func(t *testing.T) {
		r := taoRedisRESPGia(t)
		gui := fmt.Sprintf("*2\r\n$4\r\nAUTH\r\n$%d\r\n%s\r\n*2\r\n$3\r\nGET\r\n$1\r\nk\r\n", len(r.token), r.token)
		if tra := guiThoRESP(t, r, gui); tra != "+OK\r\n$-1\r\n" {
			t.Errorf("server trả %q, muốn +OK rồi $-1", tra)
		}
		if got := r.cacLenh(); !slices.Equal(got, []string{"GET k"}) {
			t.Errorf("nhật ký %q, muốn [GET k]", got)
		}
	})
}

// esCaptureGia: ES giả ghi lại (url, body) của từng POST; trả lần lượt các
// response trong tra (hết thì lặp cái cuối), với status ma (0 ⇒ 200; datMa).
type esCaptureGia struct {
	srv  *httptest.Server
	mu   sync.Mutex
	nhan []string // "<url> <body>"
	tra  []string
	ma   int
}

func taoESCaptureGia(t *testing.T, tra ...string) *esCaptureGia {
	t.Helper()
	e := &esCaptureGia{tra: tra}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		e.mu.Lock()
		i := min(len(e.nhan), len(e.tra)-1)
		e.nhan = append(e.nhan, r.Method+" "+r.URL.RequestURI()+" "+string(b))
		ma := cmp.Or(e.ma, http.StatusOK)
		e.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ma)
		_, _ = io.WriteString(w, e.tra[i])
	}))
	t.Cleanup(e.srv.Close)
	return e
}

// datMa: mọi response sau đó mang status ma.
func (e *esCaptureGia) datMa(ma int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ma = ma
}

func (e *esCaptureGia) cacLuot() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.nhan)
}

// Hai probe giả: ghi mỗi lần gọi vào STUB_LOG.
const stubESBody = `import json, os, sys
m = json.load(open(os.environ['STUB_ES_BODY'], encoding='utf-8'))
with open(os.environ['STUB_LOG'], 'a', encoding='utf-8') as f:
    f.write('es-body ' + ' '.join(sys.argv[1:]) + '\n')
for p in sys.argv[1:]:
    print(json.dumps(m[p], ensure_ascii=False))
`

const stubOffline = `import json, os, sys
log = open(os.environ['STUB_LOG'], 'a', encoding='utf-8')
if sys.argv[1] == '--kiem':
    log.write('kiem ' + ' '.join(sys.argv[2:]) + ' GOLDEN_DIR=' + os.environ.get('GOLDEN_DIR', '') + '\n')
    print('KHỚP (giả)')
    sys.exit(int(os.environ.get('STUB_KIEM_EXIT', '0')))
vao = json.load(open(sys.argv[2], encoding='utf-8'))
log.write('chup ' + json.dumps(vao, ensure_ascii=False, sort_keys=True) + '\n')
chet = vao['muc'].get('es') == 'chet'
goi_y = json.dumps(os.environ.get('STUB_GOI_Y', 'Soft Bronze'), ensure_ascii=False)
body = ('{"success":false,"data":null,"msg":"Internal server error"}' if chet else
        '{"success":true,"data":{"products":[],"suggestions":[' + goi_y + ']},"msg":"Thao tác thành công"}')
print(json.dumps({'status': 500 if chet else 200, 'body': body, 'esLuot': 0 if chet else 1, 'loiES': [],
                  'headers': [['Content-Type', 'application/json; charset=utf-8'], ['X-RateLimit-Limit', '300'],
                              ['X-RateLimit-Remaining', '299'], ['Date', 'x']]}, ensure_ascii=False))
`

// Body ES của suggest (spec §13.A) mà probe giả trả cho mọi path q=<q>.
func esBodyGia(path, q string) map[string]any {
	raw := `{"query":{"bool":{"must":{"match":{"name.autocomplete":{"query":"` + q + `","operator":"and"}}},` +
		`"filter":[{"term":{"isDeleted":false}},{"term":{"status":"ACTIVE"}}]}},"size":5,` +
		`"_source":["productId","name","slug","thumbnailUrl","minPrice"]}`
	var body any
	_ = json.Unmarshal([]byte(raw), &body)
	return map[string]any{"path": path, "route": "suggest", "status": 200, "method": "POST", "url": "/products/_search",
		"index": "products", "body": body, "bodyRaw": raw,
		"cacheKeys": []string{"search:suggest:result:" + q, "search:suggest:queries:" + q}}
}

const (
	esTraMau  = `{"took":7,"timed_out":false,"hits":{"total":{"value":1,"relation":"eq"},"max_score":16.169092,"hits":[{"_id":"a","_score":16.169092,"_source":{"productId":"p1","minPrice":120000.5}}]}}`
	esTraKhac = `{"took":9,"timed_out":false,"hits":{"total":{"value":0,"relation":"eq"},"max_score":null,"hits":[]}}`
)

// moiTruongSearch: một lượt chụp có ES giả, Redis giả, hai probe giả.
type moiTruongSearch struct {
	n     *nestGia
	es    *esCaptureGia
	redis *redisRESPGia
	log   string
	env   []string
}

func taoMoiTruongSearch(t *testing.T, esBody map[string]any, esTra ...string) *moiTruongSearch {
	t.Helper()
	tam := t.TempDir()
	m := &moiTruongSearch{n: taoNestGia(t), es: taoESCaptureGia(t, esTra...), redis: taoRedisRESPGia(t),
		log: filepath.Join(tam, "stub.log")}
	for ten, nd := range map[string]string{"es_body.py": stubESBody, "offline.py": stubOffline} {
		if err := os.WriteFile(filepath.Join(tam, ten), []byte(nd), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := json.Marshal(esBody)
	if err := os.WriteFile(filepath.Join(tam, "es_body.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	m.env = []string{
		"ES_URL=" + m.es.srv.URL, "ELASTICSEARCH_NODE=http://127.0.0.1:9",
		"REDIS_HOST=127.0.0.1", "REDIS_PORT=" + m.redis.port(), "REDIS_PASSWORD=" + m.redis.token, "REDIS_DB=0",
		"LENH_ES_BODY=python3 " + filepath.Join(tam, "es_body.py"),
		"LENH_OFFLINE=python3 " + filepath.Join(tam, "offline.py"),
		"STUB_ES_BODY=" + filepath.Join(tam, "es_body.json"), "STUB_LOG=" + m.log,
		"CHO_CACHE_NEST_TOI_DA=5",
	}
	return m
}

func (m *moiTruongSearch) chay(t *testing.T, yamlReqs string, env ...string) (string, int, string) {
	t.Helper()
	return chayCapture(t, m.n, yamlReqs, append(slices.Clone(m.env), env...)...)
}

func (m *moiTruongSearch) nhatKyStub(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(m.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// khongGhiRedis: script chỉ gửi lệnh đọc.
func (m *moiTruongSearch) khongGhiRedis(t *testing.T) {
	t.Helper()
	for _, l := range m.redis.cacLenh() {
		if lenh := strings.Fields(l)[0]; !slices.Contains([]string{"GET", "EXISTS", "PTTL", "AUTH", "SELECT"}, lenh) {
			t.Errorf("script gửi lệnh %q tới Redis — chỉ được đọc", l)
		}
	}
}

func docVCRTam(t *testing.T, dir, id string) golden.VCR {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "es", id+".json"))
	if err != nil {
		t.Fatalf("VCR %q không được ghi: %v", id, err)
	}
	var v golden.VCR
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("VCR %q hỏng: %v", id, err)
	}
	return v
}

const pathBronze = "/api/v1/search/suggest?q=bronze"

func TestCaptureGolden_MucSearch(t *testing.T) {
	canPythonYAML(t)
	esBody := map[string]any{pathBronze: esBodyGia(pathBronze, "bronze"), "/api/v1/search/suggest?q=so": esBodyGia("/api/v1/search/suggest?q=so", "so")}

	t.Run("es vcr sống và v1 vắng: VCR, hai lần POST, v1 trước sau, không ghi Redis", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		// Nest GET /popular khi v1 vắng thì SET "[]" (làm mới): vắng → "[]" là đứng yên.
		m.n.khiNhan = func(r *http.Request) {
			if r.URL.Path == "/api/v1/search/popular" {
				m.redis.dat(khoaV1, "[]", time.Hour)
			}
		}
		yaml := "- id: suggest-bronze\n  method: GET\n  path: " + pathBronze + "\n  es: vcr\n" +
			"- id: popular\n  method: GET\n  path: /api/v1/search/popular\n"
		out, code, dir := m.chay(t, yaml)
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if got, muon := m.n.cacSuKien(), []string{"GET " + pathBronze, "GET /api/v1/search/popular"}; !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
		}
		if got, muon := m.nhatKyStub(t), []string{"es-body " + pathBronze}; !slices.Equal(got, muon) {
			t.Errorf("probe được gọi %q, muốn %q", got, muon)
		}
		bodyRaw := esBody[pathBronze].(map[string]any)["bodyRaw"].(string)
		if got, muon := m.es.cacLuot(), slices.Repeat([]string{"POST /products/_search " + bodyRaw}, 2); !slices.Equal(got, muon) {
			t.Errorf("ES giả nhận %q, muốn hai lần %q", got, muon[0])
		}
		muonRedis := []string{"EXISTS search:suggest:result:bronze", "EXISTS search:suggest:queries:bronze",
			"GET " + khoaV1, "GET " + khoaV1, "GET " + khoaV1, "GET " + khoaV1}
		if got := m.redis.cacLenh(); !slices.Equal(got, muonRedis) {
			t.Errorf("lệnh Redis %q, muốn %q", got, muonRedis)
		}
		m.khongGhiRedis(t)
		g := docGoldenTam(t, dir, "suggest-bronze")
		if g.Request.ES != golden.ESVCR || g.Request.Redis != nil || g.Nguon != "" {
			t.Errorf("golden suggest-bronze: es %q, redis %v, nguon %q", g.Request.ES, g.Request.Redis, g.Nguon)
		}
		if g := docGoldenTam(t, dir, "popular"); g.Request.Redis != nil {
			t.Errorf("golden popular: redis %v — v1 vắng trước request thì không ghi", g.Request.Redis)
		}
		v := docVCRTam(t, dir, "suggest-bronze")
		var muonTra map[string]any
		_ = json.Unmarshal([]byte(esTraMau), &muonTra)
		delete(muonTra, "took")
		var traGhi map[string]any
		_ = json.Unmarshal(v.Response.Body, &traGhi)
		if v.Path != pathBronze || v.Request.Index != "products" || v.Response.Status != 200 || fmt.Sprint(traGhi) != fmt.Sprint(muonTra) {
			t.Errorf("VCR = %+v, muốn path, index, status 200, body ES bỏ took", v)
		}
		var bodyGhi any
		_ = json.Unmarshal(v.Request.Body, &bodyGhi)
		if !reflect.DeepEqual(bodyGhi, esBody[pathBronze].(map[string]any)["body"]) || !strings.Contains(string(v.Response.Body), "120000.5") ||
			strings.Index(string(v.Request.Body), `"query"`) > strings.Index(string(v.Request.Body), `"size"`) {
			t.Errorf("VCR mất body, số hay thứ tự key của Nest: %s / %s", v.Request.Body, v.Response.Body)
		}
		reqs := []golden.Request{{ID: "suggest-bronze", Path: pathBronze, ES: golden.ESVCR}, {ID: "popular", Path: "/api/v1/search/popular"}}
		if vp := golden.KiemThuMucES(filepath.Join(dir, "es"), reqs, func(r golden.Request) (string, error) { return r.Path, nil }); len(vp) != 0 {
			t.Errorf("thư mục es/ capture vừa ghi không qua chốt của Go: %q", vp)
		}
	})

	t.Run("v1 có giá trị: ghi vào golden; requests.yaml khai lệch thì dừng", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		const v1 = `[{"query":"Soft Bronze","searchCount":5}]`
		m.redis.dat(khoaV1, v1, time.Hour)
		out, code, dir := m.chay(t, "- id: popular-co\n  method: GET\n  path: /api/v1/search/popular\n"+
			"- id: popular-khai-sai\n  method: GET\n  path: /api/v1/search/popular/\n  redis:\n    "+khoaV1+": '[]'\n")
		if code != 1 || !strings.Contains(out, "popular-khai-sai: requests.yaml khai "+khoaV1+" = '[]' nhưng Redis dev đang là") {
			t.Fatalf("exit=%d, muốn 1 và báo giá trị khai lệch:\n%s", code, out)
		}
		if g := docGoldenTam(t, dir, "popular-co"); g.Request.Redis[khoaV1] != v1 {
			t.Errorf("golden popular-co: redis %v, muốn %q", g.Request.Redis, v1)
		}
		khongCoGolden(t, dir, "popular-khai-sai")
		if got := m.n.cacSuKien(); !slices.Equal(got, []string{"GET /api/v1/search/popular"}) {
			t.Errorf("NestJS giả nhận %q — mục khai lệch phải dừng TRƯỚC khi gọi Nest", got)
		}
		m.khongGhiRedis(t)
	})

	t.Run("v1 đổi trong lúc chụp: dừng, không ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		m.redis.dat(khoaV1, `[{"query":"a","searchCount":1}]`, time.Hour)
		m.n.khiNhan = func(*http.Request) { m.redis.dat(khoaV1, `[{"query":"b","searchCount":1}]`, time.Hour) }
		out, code, dir := m.chay(t, "- id: suggest-bronze\n  method: GET\n  path: "+pathBronze+"\n  es: vcr\n")
		if code != 1 || !strings.Contains(out, khoaV1+" đổi trong lúc chụp") {
			t.Fatalf("exit=%d, muốn 1 và báo v1 đổi:\n%s", code, out)
		}
		khongCoGolden(t, dir, "suggest-bronze")
		if _, err := os.Stat(filepath.Join(dir, "es", "suggest-bronze.json")); !os.IsNotExist(err) {
			t.Errorf("VCR được ghi dù lượt chụp hỏng (%v)", err)
		}
	})

	t.Run("ES trả khác nhau trước và sau khi chụp: dừng, không ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau, esTraKhac)
		out, code, dir := m.chay(t, "- id: suggest-bronze\n  method: GET\n  path: "+pathBronze+"\n  es: vcr\n")
		if code != 1 || !strings.Contains(out, "ES trả khác nhau trước và sau khi chụp") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		khongCoGolden(t, dir, "suggest-bronze")
		if _, err := os.Stat(filepath.Join(dir, "es", "suggest-bronze.json")); !os.IsNotExist(err) {
			t.Errorf("VCR được ghi dù ES không đứng yên (%v)", err)
		}
	})

	// TTL 3 s (dưới CHO_CACHE_NEST_TOI_DA 5 s): lúc máy bận (make test-int chạy
	// song song nhiều package), python3 khởi động và đọc requests.yaml có thể
	// quá 1,2 s — key hết hạn trước lần EXISTS đầu thì script không chờ.
	t.Run("key cache Nest còn: chờ hết hạn rồi mới chụp", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		m.redis.dat("search:suggest:queries:bronze", "[]", 3*time.Second)
		bd := time.Now()
		out, code, _ := m.chay(t, "- id: suggest-bronze\n  method: GET\n  path: "+pathBronze+"\n  es: vcr\n")
		if code != 0 || !strings.Contains(out, "chờ") || !strings.Contains(out, "search:suggest:queries:bronze") || time.Since(bd) < 3*time.Second {
			t.Fatalf("exit=%d sau %v, muốn 0 sau ≥ 3 s và báo chờ:\n%s", code, time.Since(bd), out)
		}
		if got := m.redis.cacLenh(); !slices.Contains(got, "PTTL search:suggest:queries:bronze") {
			t.Errorf("không đọc PTTL của key cache: %q", got)
		}
	})

	t.Run("key cache Nest còn quá lâu: dừng trước khi gọi Nest", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		m.redis.dat("search:suggest:result:bronze", "{}", time.Minute)
		out, code, dir := m.chay(t, "- id: suggest-bronze\n  method: GET\n  path: "+pathBronze+"\n  es: vcr\n")
		if code != 1 || !strings.Contains(out, "quá mức chờ") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		if got := m.n.cacSuKien(); len(got) != 0 {
			t.Errorf("vẫn gọi Nest: %q", got)
		}
		khongCoGolden(t, dir, "suggest-bronze")
	})

	t.Run("probe: chụp sau mục sống, sau một lần --kiem; golden ghi nguon", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		const v1 = `[{"query":"Soft Bronze","searchCount":5}]`
		out, code, dir := m.chay(t, "- id: probe-chet\n  method: GET\n  path: /api/v1/search/suggest?q=ab\n  es: chet\n  probe: search-offline\n"+
			"- id: song\n  method: GET\n  path: "+pathBronze+"\n  es: vcr\n"+
			"- id: probe-vcr\n  method: GET\n  path: /api/v1/search/suggest?q=so\n  es: vcr\n  probe: search-offline\n  redis:\n    "+khoaV1+": '"+v1+"'\n")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		log := m.nhatKyStub(t)
		if len(log) != 5 || log[0] != "es-body "+pathBronze || log[1] != "kiem --route suggest GOLDEN_DIR="+dir ||
			!strings.HasPrefix(log[2], "chup ") || !strings.Contains(log[2], `"es": "chet"`) || !strings.Contains(log[2], `"vcr": null`) ||
			log[3] != "es-body /api/v1/search/suggest?q=so" || !strings.Contains(log[4], `"id": "probe-vcr"`) || !strings.Contains(log[4], `"index": "products"`) {
			t.Errorf("thứ tự gọi probe sai:\n%s", strings.Join(log, "\n"))
		}
		if got := m.n.cacSuKien(); !slices.Equal(got, []string{"GET " + pathBronze}) {
			t.Errorf("NestJS giả nhận %q, muốn chỉ mục sống", got)
		}
		for _, id := range []string{"probe-chet", "probe-vcr"} {
			g := docGoldenTam(t, dir, id)
			if g.Nguon != golden.NguonCuaProbe(golden.ProbeSearchOffline) || g.Request.Probe != golden.ProbeSearchOffline {
				t.Errorf("golden %s: nguon %q, probe %q", id, g.Nguon, g.Request.Probe)
			}
		}
		if g := docGoldenTam(t, dir, "probe-chet"); g.Status != 500 || g.Headers["x-ratelimit-limit"] != "300" || !slices.Contains(g.VolatileHeaders, "x-ratelimit-remaining") {
			t.Errorf("golden probe-chet: %d %v %v", g.Status, g.Headers, g.VolatileHeaders)
		}
		if g := docGoldenTam(t, dir, "probe-vcr"); g.Request.Redis[khoaV1] != v1 || g.Status != 200 {
			t.Errorf("golden probe-vcr: redis %v status %d", g.Request.Redis, g.Status)
		}
		if _, err := os.Stat(filepath.Join(dir, "es", "probe-chet.json")); !os.IsNotExist(err) {
			t.Errorf("es: chet mà có VCR (%v)", err)
		}
		if v := docVCRTam(t, dir, "probe-vcr"); v.Path != "/api/v1/search/suggest?q=so" || v.Response.Status != 200 {
			t.Errorf("VCR probe-vcr = %+v", v)
		}
		if got := len(m.es.cacLuot()); got != 4 {
			t.Errorf("ES giả nhận %d lượt, muốn 4 (hai mục es: vcr, mỗi mục trước và sau)", got)
		}
		m.khongGhiRedis(t)
	})

	// JSON.stringify của Node không escape U+2028, U+2029: dòng JSON mà hai
	// probe in ra chứa nguyên ký tự đó khi q (hay thân) có nó. str.splitlines()
	// của Python coi U+2028 là xuống dòng — script phải tách theo "\n".
	t.Run("q có U+2028: dòng JSON của hai probe tách theo \\n, không theo splitlines", func(t *testing.T) {
		t.Parallel()
		ls := string(rune(0x2028))
		const pathLS = "/api/v1/search/suggest?q=%E2%80%A8ab"
		m := taoMoiTruongSearch(t, map[string]any{pathLS: esBodyGia(pathLS, ls+"ab")}, esTraMau)
		out, code, dir := m.chay(t, "- id: song-ls\n  method: GET\n  path: "+pathLS+"\n  es: vcr\n"+
			"- id: probe-ls\n  method: GET\n  path: "+pathLS+"\n  es: vcr\n  probe: search-offline\n", "STUB_GOI_Y="+ls+"ab")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		for _, id := range []string{"song-ls", "probe-ls"} {
			if v := docVCRTam(t, dir, id); !strings.Contains(string(v.Request.Body), ls+"ab") {
				t.Errorf("VCR %s: body %s, muốn chứa q có U+2028", id, v.Request.Body)
			}
		}
		if g := docGoldenTam(t, dir, "probe-ls"); !strings.Contains(fmt.Sprint(g.Body), ls+"ab") {
			t.Errorf("golden probe-ls: body %v, muốn suggestions chứa q có U+2028", g.Body)
		}
	})

	t.Run("--kiem hỏng: không ghi golden probe nào, mục sống vẫn ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		out, code, dir := m.chay(t, "- id: probe-chet\n  method: GET\n  path: /api/v1/search/suggest?q=ab\n  es: chet\n  probe: search-offline\n"+
			"- id: song\n  method: GET\n  path: "+pathBronze+"\n  es: vcr\n", "STUB_KIEM_EXIT=1")
		if code != 1 || !strings.Contains(out, "app offline chưa trung thực") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		docGoldenTam(t, dir, "song")
		khongCoGolden(t, dir, "probe-chet")
		for _, l := range m.nhatKyStub(t) {
			if strings.HasPrefix(l, "chup ") {
				t.Errorf("--kiem hỏng mà vẫn --chup: %s", l)
			}
		}
	})

	t.Run("es vcr mà Nest không gọi ES (400): dừng trước khi gọi Nest", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, map[string]any{"/api/v1/search/suggest?q=a": map[string]any{
			"path": "/api/v1/search/suggest?q=a", "route": "suggest", "status": 400,
			"msg": []string{"q must be longer than or equal to 2 characters"}}}, esTraMau)
		out, code, dir := m.chay(t, "- id: suggest-a\n  method: GET\n  path: /api/v1/search/suggest?q=a\n  es: vcr\n")
		if code != 1 || !strings.Contains(out, "Nest không gọi ES cho path này (400") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		if got := m.n.cacSuKien(); len(got) != 0 {
			t.Errorf("vẫn gọi Nest: %q", got)
		}
		khongCoGolden(t, dir, "suggest-a")
	})

	// S48: body Nest sẽ gửi làm ES trả khác 2xx (limit > 10000, cursor bịa…) ⇒
	// gửi request vào Nest sống là một failure của breaker es-search dùng chung
	// (NB-010). Dừng (exit 2) ngay sau lần POST đầu lên ES: không chờ key cache
	// Nest, không gọi Nest, không ghi golden hay VCR.
	for _, ma := range []int{http.StatusBadRequest, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("es vcr mà ES trả %d (S48): exit 2 trước khi gọi Nest", ma), func(t *testing.T) {
			t.Parallel()
			const pathTK = "/api/v1/search?q=seed&limit=10001"
			m := taoMoiTruongSearch(t, map[string]any{pathTK: esBodyGia(pathTK, "seed")},
				`{"error":{"type":"illegal_argument_exception"},"status":400}`)
			m.es.datMa(ma)
			out, code, dir := m.chay(t, "- id: tk-es-loi\n  method: GET\n  path: "+pathTK+"\n  es: vcr\n")
			if code != 2 || !strings.Contains(out, "S48") || !strings.Contains(out, fmt.Sprintf("tk-es-loi: ES trả %d", ma)) {
				t.Fatalf("exit=%d, muốn 2 và báo S48:\n%s", code, out)
			}
			if got := m.n.cacSuKien(); len(got) != 0 {
				t.Errorf("NestJS giả nhận %q, muốn 0 request", got)
			}
			if got := m.es.cacLuot(); len(got) != 1 {
				t.Errorf("ES giả nhận %d lượt, muốn 1 (lần POST trước khi chụp)", len(got))
			}
			if got := m.redis.cacLenh(); len(got) != 0 {
				t.Errorf("lệnh Redis %q, muốn không lệnh nào (dừng trước khi chờ key cache Nest)", got)
			}
			khongCoGolden(t, dir, "tk-es-loi")
			if _, err := os.Stat(filepath.Join(dir, "es", "tk-es-loi.json")); !os.IsNotExist(err) {
				t.Errorf("VCR được ghi dù ES trả %d (%v)", ma, err)
			}
		})
	}

	t.Run("VCR cũ của mục không còn es: vcr bị xoá khi chụp lại", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		dir := taoGoldenDirTam(t, "- id: thu\n  method: GET\n  path: /api/v1/thu/x\n")
		if err := os.MkdirAll(filepath.Join(dir, "es"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "es", "thu.json"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := lenhCapture(t, m.n, dir, m.env...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "es", "thu.json")); !os.IsNotExist(err) {
			t.Errorf("es/thu.json còn sau khi chụp lại mục không es (%v)", err)
		}
		if got := m.redis.cacLenh(); len(got) != 0 {
			t.Errorf("mục không phải search mà vẫn nối Redis: %q", got)
		}
	})

	for _, tc := range []struct{ name, muc, loi string }{
		{"es lạ", "  es: that\n", "es 'that' không hợp lệ"},
		{"es chet không có probe", "  es: chet\n", "es 'chet' chỉ đi cùng probe"},
		{"probe lạ", "  probe: health-down\n", "probe 'health-down' không hợp lệ"},
		{"probe kèm auth", "  probe: search-offline\n  auth: golden\n", "không được kèm auth"},
		{"es kèm special", "  es: vcr\n  special: login-logout-reuse\n", "không được kèm special"},
		{"redis key lạ", "  redis:\n    tb:suggest:1.2.3.4: 'x'\n", "key 'tb:suggest:1.2.3.4' không được khai"},
		{"redis không phải map", "  redis: '[]'\n", "redis phải là map khác rỗng"},
		{"redis giá trị số", "  redis:\n    " + khoaV1 + ": 5\n", "phải là chuỗi"},
	} {
		t.Run("khai sai: "+tc.name+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongSearch(t, esBody, esTraMau)
			out, code, _ := m.chay(t, "- id: sai\n  method: GET\n  path: /api/v1/search/suggest?q=ab\n"+tc.muc)
			if code != 2 || !strings.Contains(out, "sai: ") || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 và chứa %q:\n%s", code, tc.loi, out)
			}
			if len(m.n.cacSuKien())+len(m.es.cacLuot())+len(m.redis.cacLenh())+len(m.nhatKyStub(t)) != 0 {
				t.Errorf("khai sai mà vẫn gọi mạng hay probe: nest=%q es=%q redis=%q stub=%q", m.n.cacSuKien(), m.es.cacLuot(), m.redis.cacLenh(), m.nhatKyStub(t))
			}
		})
	}
	for _, path := range []string{"/api/v1/search/x?q=ab", "/api/v1/searchx?q=ab", "/api/v1/search//?q=ab", "/api/v1/Search?q=ab"} {
		t.Run("khai sai: probe ngoài search/suggest/popular ("+path+") → exit 2", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongSearch(t, esBody, esTraMau)
			out, code, _ := m.chay(t, "- id: sai\n  method: GET\n  path: "+path+"\n  probe: search-offline\n")
			if code != 2 || !strings.Contains(out, "chỉ chụp được route search, suggest và popular") {
				t.Fatalf("exit=%d:\n%s", code, out)
			}
			if len(m.nhatKyStub(t)) != 0 {
				t.Errorf("khai sai mà vẫn gọi probe: %q", m.nhatKyStub(t))
			}
		})
	}

	// GET /api/v1/search (lát 1d.2): mục probe của route này được chụp; --kiem
	// chạy MỘT lần cho mọi route của các mục probe trong lượt, tên route sắp xếp.
	t.Run("probe /search: --kiem --route search, cùng suggest thì search,suggest", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, esBody, esTraMau)
		out, code, dir := m.chay(t, "- id: tk-chet\n  method: GET\n  path: /api/v1/search?q=seed\n  es: chet\n  probe: search-offline\n"+
			"- id: tk-gach-cuoi\n  method: GET\n  path: /api/v1/search/?q=seed&limit=100\n  es: chet\n  probe: search-offline\n")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		log := m.nhatKyStub(t)
		if len(log) != 3 || log[0] != "kiem --route search GOLDEN_DIR="+dir || !strings.Contains(log[1], `"id": "tk-chet"`) ||
			!strings.Contains(log[2], `"id": "tk-gach-cuoi"`) {
			t.Errorf("thứ tự gọi probe sai:\n%s", strings.Join(log, "\n"))
		}
		for _, id := range []string{"tk-chet", "tk-gach-cuoi"} {
			if g := docGoldenTam(t, dir, id); g.Nguon != golden.NguonCuaProbe(golden.ProbeSearchOffline) {
				t.Errorf("golden %s: nguon %q", id, g.Nguon)
			}
		}
		if got := m.n.cacSuKien(); len(got) != 0 {
			t.Errorf("mục probe mà vẫn gọi Nest sống: %q", got)
		}

		m2 := taoMoiTruongSearch(t, esBody, esTraMau)
		out, code, dir = m2.chay(t, "- id: tk-chet\n  method: GET\n  path: /api/v1/search?q=seed\n  es: chet\n  probe: search-offline\n"+
			"- id: goi-y-chet\n  method: GET\n  path: /api/v1/search/suggest?q=ab\n  es: chet\n  probe: search-offline\n")
		if code != 0 {
			t.Fatalf("exit=%d:\n%s", code, out)
		}
		if log := m2.nhatKyStub(t); len(log) != 3 || log[0] != "kiem --route search,suggest GOLDEN_DIR="+dir {
			t.Errorf("--kiem hai route sai:\n%s", strings.Join(log, "\n"))
		}
	})
}

// bucketTheoXFF: TokenBucket giả của NestJS cho /api/v1/search/popular* (hay
// GET /api/v1/search, 3 segment, khi search), mỗi X-Forwarded-For một bucket
// `tran` token, không nạp lại (napLai: lượt thứ tran+1 vẫn được cho qua — ca
// bucket nạp kịp). Ghi lại "<METHOD> <XFF>" của mọi request vào route đó.
type bucketTheoXFF struct {
	tran   int
	napLai bool
	search bool
	mu     sync.Mutex
	con    map[string]int
	nhan   []string
}

func (b *bucketTheoXFF) traLoi(w http.ResponseWriter, r *http.Request) bool {
	ten, cho := "popular", "2"
	if b.search {
		if r.URL.Path != "/api/v1/search" && r.URL.Path != "/api/v1/search/" {
			return false
		}
		ten, cho = "search", "1"
	} else if !strings.HasPrefix(r.URL.Path, "/api/v1/search/popular") {
		return false
	}
	xff := r.Header.Get("X-Forwarded-For")
	b.mu.Lock()
	b.nhan = append(b.nhan, r.Method+" "+xff)
	con, co := b.con[xff]
	if !co {
		con = b.tran
	}
	choQua := con > 0 || b.napLai
	if con > 0 {
		con--
	}
	b.con[xff] = con
	b.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(b.tran))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(con))
	if !choQua {
		w.Header().Set("Retry-After", cho)
		w.WriteHeader(http.StatusTooManyRequests)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, `{"success":false,"data":null,"msg":"Rate limit exceeded for '`+ten+`'. Retry after `+cho+`s."}`)
		}
		return true
	}
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, `{"success":true,"data":{"items":[]},"msg":"Thao tác thành công"}`)
	}
	return true
}

func (b *bucketTheoXFF) cacLuot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.nhan)
}

// Mục special tb-het (spec SP1 §13.A2): script làm cạn bucket của XFF riêng
// bằng GET cùng header tới khi Remaining về 0, rồi gửi request của mục và chỉ
// ghi response 429 đó. Bucket còn trên Redis dev thì chờ (quá lâu thì dừng
// trước khi gọi Nest); bucket nạp kịp thì không ghi; chỉ lệnh Redis đọc.
func TestCaptureGolden_TbHet(t *testing.T) {
	canPythonYAML(t)
	const ip = "10.77.10.31"
	muc := func(id, method string) string {
		return "- id: " + id + "\n  method: " + method + "\n  path: /api/v1/search/popular\n  special: tb-het\n" +
			"  headers:\n    X-Forwarded-For: " + ip + "\n"
	}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method+": làm cạn bằng GET cùng XFF, ghi đúng response 429 của request mục", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongSearch(t, nil, esTraMau)
			b := &bucketTheoXFF{tran: 3, con: map[string]int{}}
			m.n.traLoi = b.traLoi
			out, code, dir := m.chay(t, muc("popular-429", method))
			if code != 0 || !strings.Contains(out, "popular-429: làm cạn tb:popular:"+ip+" bằng 3 GET") {
				t.Fatalf("exit=%d:\n%s", code, out)
			}
			muonLuot := []string{"GET " + ip, "GET " + ip, "GET " + ip, method + " " + ip}
			if got := b.cacLuot(); !slices.Equal(got, muonLuot) {
				t.Errorf("NestJS giả nhận %q, muốn %q", got, muonLuot)
			}
			if got := m.redis.cacLenh(); !slices.Equal(got, []string{"EXISTS tb:popular:" + ip}) {
				t.Errorf("lệnh Redis %q, muốn chỉ EXISTS của bucket", got)
			}
			if len(m.es.cacLuot())+len(m.nhatKyStub(t)) != 0 {
				t.Errorf("popular không gọi ES mà script vẫn gọi ES %q hay probe %q", m.es.cacLuot(), m.nhatKyStub(t))
			}
			m.khongGhiRedis(t)
			g := docGoldenTam(t, dir, "popular-429")
			if g.Status != http.StatusTooManyRequests || g.Request.Special != golden.SpecialTbHet ||
				g.Request.Method != method || g.Request.Headers["X-Forwarded-For"] != ip ||
				g.Headers["x-ratelimit-limit"] != "3" || !slices.Contains(g.VolatileHeaders, "retry-after") ||
				!slices.Contains(g.VolatileHeaders, "x-ratelimit-remaining") {
				t.Errorf("golden popular-429 = %+v", g)
			}
			if msg := fmt.Sprint(g.Body); method == http.MethodGet && !strings.Contains(msg, "Retry after 2s.") {
				t.Errorf("golden GET 429: body %v, muốn thông điệp TokenBucket", g.Body)
			}
			if method == http.MethodHead && (g.Body != nil || g.BodyRaw == nil || *g.BodyRaw != "") {
				t.Errorf("golden HEAD 429: body %v bodyRaw %v, muốn thân rỗng", g.Body, g.BodyRaw)
			}
		})
	}

	// GET /api/v1/search (lát 1d.2): bucket `search`, key tb:search:<ip>; path
	// có query và "/" cuối (HEAD). Trước vòng làm cạn: probe body ES của path
	// và MỘT POST body đó lên ES (chỉ đọc, S48).
	const pathTbHetTK = "/api/v1/search/?q=zzqy"
	esBodyTbHetTK := map[string]any{pathTbHetTK: esBodyGia(pathTbHetTK, "zzqy")}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run("search "+method+": bucket tb:search, 429 của bucket search", func(t *testing.T) {
			t.Parallel()
			const ipTK = "10.77.10.41"
			m := taoMoiTruongSearch(t, esBodyTbHetTK, esTraMau)
			b := &bucketTheoXFF{tran: 3, search: true, con: map[string]int{}}
			m.n.traLoi = b.traLoi
			out, code, dir := m.chay(t, "- id: tk-429\n  method: "+method+"\n  path: /api/v1/search/?q=zzqy\n  special: tb-het\n"+
				"  headers:\n    X-Forwarded-For: "+ipTK+"\n")
			if code != 0 || !strings.Contains(out, "tk-429: làm cạn tb:search:"+ipTK+" bằng 3 GET") {
				t.Fatalf("exit=%d:\n%s", code, out)
			}
			if got, muon := b.cacLuot(), []string{"GET " + ipTK, "GET " + ipTK, "GET " + ipTK, method + " " + ipTK}; !slices.Equal(got, muon) {
				t.Errorf("NestJS giả nhận %q, muốn %q", got, muon)
			}
			if got := m.redis.cacLenh(); !slices.Equal(got, []string{"EXISTS tb:search:" + ipTK}) {
				t.Errorf("lệnh Redis %q, muốn chỉ EXISTS của bucket search", got)
			}
			if got, muon := m.nhatKyStub(t), []string{"es-body " + pathTbHetTK}; !slices.Equal(got, muon) {
				t.Errorf("probe được gọi %q, muốn %q", got, muon)
			}
			bodyRaw := esBodyTbHetTK[pathTbHetTK].(map[string]any)["bodyRaw"].(string)
			if got, muon := m.es.cacLuot(), []string{"POST /products/_search " + bodyRaw}; !slices.Equal(got, muon) {
				t.Errorf("ES giả nhận %q, muốn %q", got, muon)
			}
			g := docGoldenTam(t, dir, "tk-429")
			if g.Status != http.StatusTooManyRequests || g.Request.Path != "/api/v1/search/?q=zzqy" || g.Headers["x-ratelimit-limit"] != "3" {
				t.Errorf("golden tk-429 = %+v", g)
			}
			if msg := fmt.Sprint(g.Body); method == http.MethodGet && !strings.Contains(msg, "Rate limit exceeded for 'search'. Retry after 1s.") {
				t.Errorf("golden GET 429: body %v, muốn thông điệp của bucket search", g.Body)
			}
		})
	}

	// S48 (route search): ES khác 2xx với body của path ⇒ GET làm cạn đầu tiên
	// sẽ là một failure của breaker es-search dùng chung. Dừng (exit 2) trước
	// khi gửi request nào tới Nest, và trước khi đọc bucket trên Redis.
	t.Run("search: ES khác 2xx (S48) ⇒ exit 2 trước khi gửi request nào tới Nest", func(t *testing.T) {
		t.Parallel()
		const ipTK = "10.77.10.43"
		m := taoMoiTruongSearch(t, esBodyTbHetTK, `{"error":{"type":"x"},"status":400}`)
		m.es.datMa(http.StatusBadRequest)
		b := &bucketTheoXFF{tran: 3, search: true, con: map[string]int{}}
		m.n.traLoi = b.traLoi
		out, code, dir := m.chay(t, "- id: tk-429\n  method: GET\n  path: "+pathTbHetTK+"\n  special: tb-het\n"+
			"  headers:\n    X-Forwarded-For: "+ipTK+"\n")
		if code != 2 || !strings.Contains(out, "S48") || !strings.Contains(out, "tk-429: ES trả 400") {
			t.Fatalf("exit=%d, muốn 2 và báo S48:\n%s", code, out)
		}
		if got := m.n.cacSuKien(); len(got) != 0 {
			t.Errorf("NestJS giả nhận %q, muốn 0 request", got)
		}
		if got, muon := m.nhatKyStub(t), []string{"es-body " + pathTbHetTK}; !slices.Equal(got, muon) {
			t.Errorf("probe được gọi %q, muốn %q", got, muon)
		}
		if got := m.es.cacLuot(); len(got) != 1 {
			t.Errorf("ES giả nhận %d lượt, muốn 1", len(got))
		}
		if got := m.redis.cacLenh(); len(got) != 0 {
			t.Errorf("lệnh Redis %q, muốn không lệnh nào", got)
		}
		khongCoGolden(t, dir, "tk-429")
	})

	t.Run("bucket nạp kịp: request mục không 429 ⇒ dừng, không ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, nil, esTraMau)
		b := &bucketTheoXFF{tran: 3, napLai: true, con: map[string]int{}}
		m.n.traLoi = b.traLoi
		out, code, dir := m.chay(t, muc("popular-429", http.MethodGet))
		if code != 1 || !strings.Contains(out, "request của mục nhận 200, muốn 429") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		khongCoGolden(t, dir, "popular-429")
	})

	t.Run("GET làm cạn nhận 429 (bucket đã bị dùng) ⇒ dừng, không ghi", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, nil, esTraMau)
		b := &bucketTheoXFF{tran: 3, con: map[string]int{ip: 0}}
		m.n.traLoi = b.traLoi
		out, code, dir := m.chay(t, muc("popular-429", http.MethodGet))
		if code != 1 || !strings.Contains(out, "GET thứ 1 để làm cạn tb:popular:"+ip+" nhận 429") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		khongCoGolden(t, dir, "popular-429")
	})

	t.Run("bucket còn quá lâu trên Redis dev ⇒ dừng trước khi gọi Nest", func(t *testing.T) {
		t.Parallel()
		m := taoMoiTruongSearch(t, nil, esTraMau)
		m.redis.dat("tb:popular:"+ip, "x", time.Minute)
		out, code, dir := m.chay(t, muc("popular-429", http.MethodGet))
		if code != 1 || !strings.Contains(out, "bucket 'tb:popular:"+ip+"' còn") || !strings.Contains(out, "quá mức chờ") {
			t.Fatalf("exit=%d, muốn 1:\n%s", code, out)
		}
		if got := m.n.cacSuKien(); len(got) != 0 {
			t.Errorf("vẫn gọi Nest: %q", got)
		}
		khongCoGolden(t, dir, "popular-429")
	})

	for _, tc := range []struct{ name, muc, loi string }{
		{"thiếu X-Forwarded-For", "- id: sai\n  method: GET\n  path: /api/v1/search/popular\n  special: tb-het\n",
			"thiếu header X-Forwarded-For"},
		{"XFF là danh sách", "- id: sai\n  method: GET\n  path: /api/v1/search/popular\n  special: tb-het\n" +
			"  headers:\n    X-Forwarded-For: '10.0.0.1, 10.0.0.2'\n", "phải là MỘT địa chỉ IP"},
		{"route không có TokenBucket", "- id: sai\n  method: GET\n  path: /api/v1/categories/tree\n  special: tb-het\n" +
			"  headers:\n    X-Forwarded-For: " + ip + "\n", "không phải route có TokenBucket"},
		{"search: segment thứ tư", "- id: sai\n  method: GET\n  path: /api/v1/search/x?q=ab\n  special: tb-het\n" +
			"  headers:\n    X-Forwarded-For: " + ip + "\n", "không phải route có TokenBucket (search, suggest, popular)"},
		{"kèm redis", "- id: sai\n  method: GET\n  path: /api/v1/search/popular\n  special: tb-het\n" +
			"  headers:\n    X-Forwarded-For: " + ip + "\n  redis:\n    " + khoaV1 + ": '[]'\n", "không được kèm redis"},
	} {
		t.Run("khai sai: "+tc.name+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			m := taoMoiTruongSearch(t, nil, esTraMau)
			out, code, _ := m.chay(t, tc.muc)
			if code != 2 || !strings.Contains(out, "sai: special 'tb-het'") || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 và chứa %q:\n%s", code, tc.loi, out)
			}
			if len(m.n.cacSuKien())+len(m.redis.cacLenh()) != 0 {
				t.Errorf("khai sai mà vẫn gọi mạng: nest=%q redis=%q", m.n.cacSuKien(), m.redis.cacLenh())
			}
		})
	}
}
