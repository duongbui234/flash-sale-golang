// cmd/api/golden_search_test.go
//
// Hạ tầng replay golden search (spec SP1 §13.2, S34, S40), dùng trong
// replayGoldenFixture (golden_fixture_test.go) cho mọi golden mà
// golden.Request.LaGoldenSearch() nhận:
//   - `es: vcr`: client ES của Go trỏ vào một ES GIẢ (esGia) phát lại cặp mà
//     scripts/capture-golden.sh ghi ở test/golden/es/<id>.json. ES giả giải
//     gzip, kiểm `POST /products/_search` không query, so body Go gửi với body
//     Nest đã ghi BẰNG JSON (thứ tự mảng có nghĩa — filter, sort, functions —,
//     thứ tự key thì không, số so theo giá trị), trả response đã ghi kèm
//     `X-Elastic-Product: Elasticsearch`, và đếm lượt gọi: đúng 1, hoặc
//     1 + ELASTICSEARCH_MAX_RETRIES khi status đã ghi là 502/503/504 (§13.2;
//     mặc định 2 ⇒ 3 lượt) — golden 5xx thì không quá số đó (nhánh chạy song
//     song lỗi trước, như v1 là `null`, có thể làm route trả 500 khi lượt ES
//     chưa tới). Lệch thì golden đỏ kèm diff.
//   - `es: chet`, hoặc golden search không khai `es`: client ES trỏ vào cổng
//     đóng cố định diaChiESChet — route gọi ES thì nhận lỗi kết nối như Nest ở
//     app offline, và golden 400 mà Go lỡ gọi ES thì đỏ.
//   - Redis: golden search chạy trên DB Redis RIÊNG (dbRedisGoldenSearch),
//     dưới một khoá liên tiến trình; trước golden DEL `search:*`,
//     `lock:search:*`, `tb:*` rồi SET trường `redis`, sau golden DEL lại.
//     Không dọn trên DB 0: Redis của test là Redis dev dùng chung DB 0 với
//     NestJS (REDIS_DB=0), nơi `search:*` là cache và key popular v1 của Nest,
//     `tb:*` là bucket của mọi IP.
//   - special tb-het (spec SP1 §13.A2, test/golden/tbhet.go): trên DB đó,
//     lamCanBucketTbHet làm cạn bucket tb:<tên>:<ip> của X-Forwarded-For ghi
//     trong golden trước khi gửi request.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// diaChiESChet: cổng đóng CỐ ĐỊNH cho `es: chet` (spec SP1 §13.2). Cổng 9
// (discard) không có tiến trình nào nghe trên máy dev lẫn runner CI, nên dial
// bị từ chối ngay, tất định. scripts/probe/p-search-offline.mjs dùng cùng địa
// chỉ (DIA_CHI_ES_CHET) khi chụp golden `es: chet`.
const diaChiESChet = "http://127.0.0.1:9"

// dbRedisGoldenSearch: DB index Redis mà replay golden search dùng. NestJS và
// mọi integration test khác dùng DB 0 (REDIS_DB=0; BullMQ, pub/sub cũng là DB
// 0), nên dọn `search:*`, `tb:*` ở đây không chạm cache, key popular v1 hay
// bucket của Nest trên Redis dev. CI (redis:7) có sẵn 16 DB.
const dbRedisGoldenSearch = 15

// khoaReplaySearch: khoá liên tiến trình trên dbRedisGoldenSearch. Hai lượt
// `make test-int` chạy song song (hai worktree) cùng dọn `search:*` của một DB
// thì golden của lượt này thấy v1 do lượt kia SET, nên mỗi golden search giữ
// khoá từ lúc dọn tới lúc dọn lại.
const khoaReplaySearch = "golden:replay-search:khoa"

// esGia là ES giả phát lại MỘT cặp VCR.
type esGia struct {
	srv *httptest.Server
	vcr golden.VCR
	// itLuotDuoc: golden có status 5xx — số lượt được phép ÍT hơn
	// soLuotESMuon (route trả lỗi trước khi lượt ES tới), không được nhiều hơn.
	itLuotDuoc bool
	// thuLai: ELASTICSEARCH_MAX_RETRIES của client ES mà route dùng.
	thuLai int

	mu   sync.Mutex
	luot int
	loi  []string
}

// moESGia dựng ES giả cho v, phục vụ client ES có thuLai lượt thử lại. Bên
// gọi phải dong(); taoESGia làm việc đó và báo viPham khi test xong.
func moESGia(v golden.VCR, itLuotDuoc bool, thuLai int) *esGia {
	e := &esGia{vcr: v, itLuotDuoc: itLuotDuoc, thuLai: thuLai}
	e.srv = httptest.NewServer(http.HandlerFunc(e.phucVu))
	return e
}

// taoESGia: moESGia, đóng và báo mọi vi phạm (t.Error) khi test xong — không
// thể quên bước kiểm.
func taoESGia(t *testing.T, v golden.VCR, itLuotDuoc bool, thuLai int) *esGia {
	t.Helper()
	e := moESGia(v, itLuotDuoc, thuLai)
	t.Cleanup(func() {
		e.dong()
		for _, l := range e.viPham() {
			t.Error(l)
		}
	})
	return e
}

func (e *esGia) URL() string { return e.srv.URL }
func (e *esGia) dong()       { e.srv.Close() }

func (e *esGia) phucVu(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	e.luot++
	n := e.luot
	e.mu.Unlock()

	var loi []string
	muon := "/" + e.vcr.Request.Index + "/_search"
	if r.Method != http.MethodPost || r.URL.Path != muon || r.URL.RawQuery != "" {
		loi = append(loi, fmt.Sprintf("ES giả lượt %d: nhận %s %s, muốn POST %s không query", n, r.Method, r.URL.RequestURI(), muon))
	}
	var doc io.Reader = r.Body
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			loi = append(loi, fmt.Sprintf("ES giả lượt %d: body gzip hỏng: %v", n, err))
		} else {
			doc = gz
		}
	}
	if than, err := io.ReadAll(doc); err != nil {
		loi = append(loi, fmt.Sprintf("ES giả lượt %d: đọc body: %v", n, err))
	} else {
		loi = append(loi, soBodyES(n, e.vcr.Request.Body, than)...)
	}
	e.mu.Lock()
	e.loi = append(e.loi, loi...)
	e.mu.Unlock()

	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.vcr.Response.Status)
	_, _ = w.Write(e.vcr.Response.Body)
}

// soBodyES so body Go gửi (than) với body Nest đã ghi, bằng JSON.
func soBodyES(luot int, nest json.RawMessage, than []byte) []string {
	a, err := docJSONSo(nest)
	if err != nil {
		return []string{fmt.Sprintf("ES giả lượt %d: body Nest trong VCR hỏng: %v", luot, err)}
	}
	b, err := docJSONSo(than)
	if err != nil {
		return []string{fmt.Sprintf("ES giả lượt %d: body Go gửi không phải JSON (%v): %s", luot, err, than)}
	}
	if d := soJSON("$", a, b); len(d) > 0 {
		return []string{fmt.Sprintf("ES giả lượt %d: body Go gửi lệch body Nest đã ghi:\n  %s\n  Go gửi: %s",
			luot, strings.Join(d, "\n  "), than)}
	}
	return nil
}

// viPham: lỗi của từng lượt, và số lượt khác soLuotESMuon (itLuotDuoc: chỉ
// khi nhiều hơn).
func (e *esGia) viPham() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := slices.Clone(e.loi)
	muon := soLuotESMuon(e.vcr.Response.Status, e.thuLai)
	if e.luot > muon || (e.luot < muon && !e.itLuotDuoc) {
		out = append(out, fmt.Sprintf("ES giả nhận %d lượt, muốn %d (response đã ghi có status %d)",
			e.luot, muon, e.vcr.Response.Status))
	}
	return out
}

// soLuotESMuon: số lượt client ES của Go gửi cho một response có status này
// (spec SP1 §13.2): 502/503/504 được thử lại thuLai lần (ELASTICSEARCH_MAX_RETRIES
// của config; 0 hay âm ⇒ es.New tắt thử lại), mọi status khác chỉ một lượt.
// App Nest offline đọc cùng biến env nên golden chụp và replay cùng số lượt.
func soLuotESMuon(status, thuLai int) int {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return 1 + max(0, thuLai)
	}
	return 1
}

// docJSONSo giải JSON, giữ số dạng json.Number (so theo giá trị ở soJSON).
func docJSONSo(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("còn dữ liệu sau giá trị JSON đầu tiên")
	}
	return v, nil
}

// soJSON so hai giá trị JSON (docJSONSo): thứ tự key không có nghĩa, thứ tự
// phần tử mảng có nghĩa, số bằng nhau khi cùng giá trị (5 = 5.0 = 5e0), mọi
// khác biệt khác là lệch. Trả danh sách lệch theo đường dẫn, rỗng khi bằng.
func soJSON(duong string, nest, goGui any) []string {
	switch a := nest.(type) {
	case map[string]any:
		b, ok := goGui.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: Nest là object, Go là %s", duong, kieuJSON(goGui))}
		}
		var out []string
		khoa := maps.Clone(a)
		maps.Copy(khoa, b)
		for _, k := range slices.Sorted(maps.Keys(khoa)) {
			va, coA := a[k]
			vb, coB := b[k]
			switch {
			case !coB:
				out = append(out, fmt.Sprintf("%s.%s: Go thiếu key (Nest = %s)", duong, k, inJSON(va)))
			case !coA:
				out = append(out, fmt.Sprintf("%s.%s: Go thừa key (Go = %s)", duong, k, inJSON(vb)))
			default:
				out = append(out, soJSON(duong+"."+k, va, vb)...)
			}
		}
		return out
	case []any:
		b, ok := goGui.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: Nest là mảng, Go là %s", duong, kieuJSON(goGui))}
		}
		if len(a) != len(b) {
			return []string{fmt.Sprintf("%s: mảng Nest %d phần tử, Go %d: Nest = %s, Go = %s", duong, len(a), len(b), inJSON(a), inJSON(b))}
		}
		var out []string
		for i := range a {
			out = append(out, soJSON(fmt.Sprintf("%s[%d]", duong, i), a[i], b[i])...)
		}
		return out
	case json.Number:
		b, ok := goGui.(json.Number)
		if !ok {
			return []string{fmt.Sprintf("%s: Nest là số %s, Go là %s", duong, a, kieuJSON(goGui))}
		}
		ra, okA := new(big.Rat).SetString(string(a))
		rb, okB := new(big.Rat).SetString(string(b))
		if !okA || !okB || ra.Cmp(rb) != 0 {
			return []string{fmt.Sprintf("%s: Nest = %s, Go = %s", duong, a, b)}
		}
		return nil
	default: // string, bool, nil
		if kieuJSON(nest) != kieuJSON(goGui) || nest != goGui {
			return []string{fmt.Sprintf("%s: Nest = %s, Go = %s", duong, inJSON(nest), inJSON(goGui))}
		}
		return nil
	}
}

func kieuJSON(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "mảng"
	case json.Number:
		return "số"
	case string:
		return "chuỗi"
	case bool:
		return "bool"
	case nil:
		return "null"
	}
	return fmt.Sprintf("%T", v)
}

func inJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// clientESToi dựng client ES của Go bằng CHÍNH es.New như binary thật, với
// config của môi trường test (MaxRetries, timeout… theo env) và node = url.
func clientESToi(t *testing.T, cfg *config.Config, url string) *es.Client {
	t.Helper()
	c := *cfg
	c.ElasticsearchNode = url
	esc, err := es.New(&c)
	if err != nil {
		t.Fatalf("es.New(%s): %v", url, err)
	}
	return esc
}

// redisGoldenSearch mở client Redis thật (config của môi trường test) trên
// dbRedisGoldenSearch; đóng khi test xong. Từ chối khi DB đó trùng DB của
// môi trường (REDIS_DB, dùng chung với NestJS): dọn `search:*` ở đó là xoá
// cache và key popular v1 của Nest.
func redisGoldenSearch(t *testing.T, cfg *config.Config) *goredis.Client {
	t.Helper()
	if cfg.RedisDB == dbRedisGoldenSearch {
		t.Fatalf("REDIS_DB = %d trùng DB của replay golden search — đổi dbRedisGoldenSearch, không dọn DB mà NestJS dùng", cfg.RedisDB)
	}
	c := *cfg
	c.RedisDB = dbRedisGoldenSearch
	rdb := appredis.New(&c)
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("nối Redis DB %d: %v", dbRedisGoldenSearch, err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// nhaKhoaLua: compare-and-delete, chỉ người giữ khoá nhả được.
var nhaKhoaLua = goredis.NewScript(`if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) end return 0`)

// giuKhoaGoldenSearch giữ khoaReplaySearch (SET NX PX 60 s, chờ tối đa 90 s)
// tới khi test xong. rdb phải là client của dbRedisGoldenSearch.
func giuKhoaGoldenSearch(t *testing.T, rdb *goredis.Client) {
	t.Helper()
	ctx := context.Background()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	tok := hex.EncodeToString(b)
	for i := 0; ; i++ {
		ok, err := rdb.SetNX(ctx, khoaReplaySearch, tok, 60*time.Second).Result()
		if err != nil {
			t.Fatalf("giữ khoá %s: %v", khoaReplaySearch, err)
		}
		if ok {
			break
		}
		if i >= 900 {
			t.Fatalf("chờ khoá %s quá 90 s — một lượt replay golden search khác đang chạy trên DB %d, hoặc khoá mồ côi (tự hết hạn sau 60 s)",
				khoaReplaySearch, dbRedisGoldenSearch)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Cleanup(func() { _ = nhaKhoaLua.Run(context.Background(), rdb, []string{khoaReplaySearch}, tok).Err() })
}

// mauDonSearch: các key mà golden search dọn trước và sau (spec SP1 §13.2).
var mauDonSearch = []string{"search:*", "lock:search:*", "tb:*"}

// donRedisSearch DEL mọi key khớp mauDonSearch trên rdb (SCAN, không KEYS).
func donRedisSearch(ctx context.Context, rdb *goredis.Client) error {
	for _, mau := range mauDonSearch {
		iter := rdb.Scan(ctx, 0, mau, 1000).Iterator()
		var keys []string
		for iter.Next(ctx) {
			keys = append(keys, iter.Val())
		}
		if err := iter.Err(); err != nil {
			return fmt.Errorf("SCAN %s: %w", mau, err)
		}
		if len(keys) > 0 {
			if err := rdb.Del(ctx, keys...).Err(); err != nil {
				return fmt.Errorf("DEL %s: %w", mau, err)
			}
		}
	}
	return nil
}

// datRedisGoldenSearch: dưới khoá, dọn mauDonSearch rồi SET trường `redis` của
// r; khi test xong thì dọn lại (key của `redis` đều khớp "search:*").
func datRedisGoldenSearch(t *testing.T, rdb *goredis.Client, r golden.Request) {
	t.Helper()
	ctx := context.Background()
	giuKhoaGoldenSearch(t, rdb)
	if err := donRedisSearch(ctx, rdb); err != nil {
		t.Fatalf("golden %q: dọn Redis trước replay: %v", r.ID, err)
	}
	t.Cleanup(func() {
		if err := donRedisSearch(context.Background(), rdb); err != nil {
			t.Errorf("golden %q: dọn Redis sau replay: %v", r.ID, err)
		}
	})
	for _, k := range slices.Sorted(maps.Keys(r.Redis)) {
		if err := rdb.Set(ctx, k, r.Redis[k], 0).Err(); err != nil {
			t.Fatalf("golden %q: SET %s: %v", r.ID, k, err)
		}
	}
}

// chuanBiGoldenSearch trả deps của router cho golden search rec (spec SP1
// §13.2): Redis là client của dbRedisGoldenSearch đã dọn và SET `redis`; ES là
// ES giả phát lại VCR của golden (`es: vcr`, đọc bằng docVCR) hoặc client trỏ
// diaChiESChet (còn lại). d.Cfg là config thật của môi trường test.
func chuanBiGoldenSearch(t *testing.T, d routerDeps, rec golden.Record, docVCR func(id string) (golden.VCR, error)) routerDeps {
	t.Helper()
	r := rec.Request
	rdb := redisGoldenSearch(t, d.Cfg)
	datRedisGoldenSearch(t, rdb, r)
	d.Redis = rdb
	url := diaChiESChet
	if r.ES == golden.ESVCR {
		v, err := docVCR(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		url = taoESGia(t, v, rec.Status >= 500, d.Cfg.ElasticsearchMaxRetries).URL()
	}
	d.ES = clientESToi(t, d.Cfg, url)
	return d
}

// updatedTuongLai: trường `updated` (mili giây) của bucket mà replay golden
// tb-het ghi — ở tương lai xa, nên Lua tính thời gian trôi âm, lấy max(0, …) và
// không nạp thêm token (cách của TestPopular_RouterThat_TokenBucketCan_429).
const updatedTuongLai = "9999999999999"

// lamCanBucketTbHet: golden special tb-het (spec SP1 §13.A2) — bucket
// tb:<tên>:<ip> của golden (golden.Request.TbHet: tên theo route, ip là
// X-Forwarded-For) còn 0 token và không nạp lại, nên request của golden nhận
// 429 "Retry after <ceil(1/rate)>s.". rdb là client của dbRedisGoldenSearch mà
// router dùng; khi test xong xoá key bucket và key RateLimit của ip trên path
// (key RateLimit không thuộc mauDonSearch).
func lamCanBucketTbHet(t *testing.T, rdb *goredis.Client, r golden.Request, path string) {
	t.Helper()
	ten, ip, err := r.TbHet()
	if err != nil {
		t.Fatal(err)
	}
	key := appredis.Keys.TokenBucket(ten, ip)
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key, appredis.Keys.RateLimit(ip, path)).Err() })
	if err := rdb.HSet(context.Background(), key, "tokens", "0", "updated", updatedTuongLai).Err(); err != nil {
		t.Fatalf("golden %q: HSET %s: %v", r.ID, key, err)
	}
}
