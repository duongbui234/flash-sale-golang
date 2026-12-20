// internal/search/service_suggest.go
//
// Luồng của GET /api/v1/search/suggest (spec SP1 §13.A "Service"; port
// search-suggest.service.ts:37-104 và getCachedPopular của
// search-popular.service.ts:78-88). Là nơi DUY NHẤT của module đọc cờ mirror
// (bảng bố cục §13.2).
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// timKiemES là phần client ES mà service cần; *es.Client thoả (một client
// dùng chung, cấu hình như Nest: lượt thử, timeout, gzip — §13.2).
type timKiemES interface {
	Search(ctx context.Context, index string, body []byte) ([]byte, error)
}

// service gom Redis, ES, store popular và helper cache của module search.
// Bốn field ngat…metric chỉ /search dùng (service.go); New gán chúng sau
// newService.
type service struct {
	rdb   *goredis.Client
	es    timKiemES
	kho   khoPopular
	cache *boNhoDem
	log   *slog.Logger

	ngat   *breaker.Breaker // breaker es-search, một cho cả process (S41)
	fts    khoFTS           // nhánh FTS (store_dynamic.go)
	ghiLog boGhiLog         // search_log bất đồng bộ (search_log.go)
	metric *metricTimKiem   // metric search_* của /search (metric.go); nil: không phát

	// loiPopular: search_popular_refresh_errors_total{error_type} của
	// lamMoiPopular (popular_cron.go); nil: không phát.
	loiPopular *prometheus.CounterVec
}

func newService(rdb *goredis.Client, es timKiemES, kho khoPopular, log *slog.Logger) *service {
	if log == nil {
		log = slog.Default()
	}
	return &service{rdb: rdb, es: es, kho: kho, cache: moiBoNhoDem(rdb, log), log: log}
}

// ttlGoiY: TTL của hai key cache suggest (EX 300, search-suggest.service.ts:42,
// :103).
const ttlGoiY = 300 * time.Second

// Suggest trả data `{products, suggestions}` cho q (đã qua schemaSuggest) ở
// dạng byte JSON. Cache hit trả NGUYÊN byte đã ghi (kể cả JSON `null`: Nest
// trả `data: null`, NB-027). Chạy dưới ctx không huỷ được (handler bọc
// context.WithoutCancel, S53).
//
//   - lc = jsquery.ToLowerJS(q): key cache hạ chữ theo V8, không trim.
//   - Không mirror: layHoacTinh("search:v2:suggest:result:<lc>", 300 s).
//   - Mirror (S4): tính thẳng — không cache, không khoá; nhánh gợi ý chỉ GET
//     key popular v1.
//
// Lỗi (500): ES (mọi kiểu, sau lượt thử của client — NB-022, không breaker,
// không fallback), hit thiếu _source, Redis ở mọi lệnh, v1 là JSON null.
func (s *service) Suggest(ctx context.Context, q string) (json.RawMessage, error) {
	lc := jsquery.ToLowerJS(q)
	if mirror.Is(ctx) {
		v, _, err := s.tinhGoiY(ctx, q, lc, true)
		return v, err
	}
	v, err := s.cache.layHoacTinh(ctx, appredis.Keys.SearchV2SuggestResult(lc), ttlGoiY, hopLeKetQuaGoiY,
		func(ctx context.Context) ([]byte, bool, error) { return s.tinhGoiY(ctx, q, lc, false) })
	return v, err
}

// tinhGoiY là fetcher của suggest: `Promise.all([suggestProducts(q),
// suggestQueries(q)])`. Hai nhánh chạy song song; nhánh nào lỗi thì cả lượt
// lỗi. Go chờ CẢ HAI nhánh xong rồi mới trả (Promise.all trả lỗi ngay, nhánh
// kia vẫn chạy nền tới hết): tác dụng phụ như nhau, chỉ thời điểm trả 500 có
// thể muộn hơn khi một nhánh lỗi còn nhánh kia chậm. Không bao giờ
// khongCache (suggest không dùng `__noCache`).
func (s *service) tinhGoiY(ctx context.Context, q, lc string, laMirror bool) ([]byte, bool, error) {
	var (
		sp    []sanPhamGoiY
		gy    []string
		errSP error
		errGY error
	)
	songSong(
		func() { sp, errSP = s.sanPham(ctx, q) },
		func() { gy, errGY = s.goiY(ctx, lc, laMirror) },
	)
	if errSP != nil {
		return nil, false, errSP
	}
	if errGY != nil {
		return nil, false, errGY
	}
	// json.Marshal (escape HTML như envelope của httpx): byte cache trùng
	// byte `data` trên dây, hit hay miss đều ra cùng response.
	v, err := json.Marshal(duLieuGoiY{Products: sp, Suggestions: gy})
	if err != nil {
		return nil, false, err
	}
	return v, false, nil
}

// songSong chạy a (goroutine riêng) và b đồng thời rồi chờ CẢ HAI xong. Panic
// của mỗi nhánh được bắt ngay trong nhánh, kèm stack (*panicNhanh), rồi ném
// lại trên goroutine gọi sau khi cả hai đã xong, để Recover của router bắt như
// panic của handler: panic ở goroutine khác làm sập cả tiến trình. Cả hai cùng
// panic thì ném panic của a, mang panic của b ở kemTheo.
func songSong(a, b func()) {
	var pa, pb *panicNhanh
	xong := make(chan struct{})
	go func() {
		defer close(xong)
		defer func() {
			if r := recover(); r != nil {
				pa = &panicNhanh{nhanh: "a", giaTri: r, stack: debug.Stack()}
			}
		}()
		a()
	}()
	func() {
		// Chờ a cả khi b thoát bằng runtime.Goexit (defer chạy ngược thứ tự:
		// bắt panic trước, chờ sau).
		defer func() { <-xong }()
		defer func() {
			if r := recover(); r != nil {
				pb = &panicNhanh{nhanh: "b", giaTri: r, stack: debug.Stack()}
			}
		}()
		b()
	}()
	switch {
	case pa != nil:
		pa.kemTheo = pb
		panic(pa)
	case pb != nil:
		panic(pb)
	}
}

// panicNhanh: panic của một nhánh songSong, ném lại trên goroutine gọi (M-2
// review cuối lát 1d.1).
//   - giaTri: giá trị panic gốc. Unwrap trả nó khi nó là error (runtime.Error…),
//     nên errors.As/Is vẫn tới được.
//   - stack: debug.Stack() chụp ngay trong defer của nhánh, khi khung gây panic
//     còn trên stack. Stack mà Recover của router chụp lúc bắt panic ném lại chỉ
//     còn khung của songSong trở lên.
//   - kemTheo: panic của nhánh kia khi cả hai cùng panic.
//
// Là error: Recover log `error` bằng slog.Any, maskAttr (internal/platform/log)
// giữ nguyên giá trị error và JSONHandler in Error() — có giá trị lẫn stack gốc
// của mọi nhánh đã panic.
type panicNhanh struct {
	nhanh   string
	giaTri  any
	stack   []byte
	kemTheo *panicNhanh
}

func (p *panicNhanh) Error() string {
	s := fmt.Sprintf("panic ở nhánh %s của songSong: %v\n%s", p.nhanh, p.giaTri, p.stack)
	if p.kemTheo != nil {
		s += "\ncùng lúc, " + p.kemTheo.Error()
	}
	return s
}

func (p *panicNhanh) Unwrap() error {
	e, _ := p.giaTri.(error)
	return e
}

// sanPham là suggestProducts: một lời gọi ES (client tự thử lại theo §13.2)
// rồi map hit.
func (s *service) sanPham(ctx context.Context, q string) ([]sanPhamGoiY, error) {
	body, err := dungBodyGoiY(q)
	if err != nil {
		return nil, err
	}
	raw, err := s.es.Search(ctx, aliasSanPham, body)
	if err != nil {
		return nil, fmt.Errorf("search suggest: elasticsearch: %w", err)
	}
	return sanPhamTuKetQuaES(raw)
}

// goiY là suggestQueries (search-suggest.service.ts:76-104):
//  1. Không mirror: GET search:v2:suggest:queries:<lc>. Chuỗi khác rỗng dùng
//     được (giaiGoiYCache) thì trả luôn; không dùng được thì cảnh báo
//     `Corrupt suggest cache at <key>, recompute` rồi đi tiếp.
//  2. docV1 (mọi mode, chỉ đọc — S33). Danh sách rỗng ⇒ [] và KHÔNG ghi key
//     queries.
//  3. Lọc phần tử có ToLowerJS(query) bắt đầu bằng lc, lấy 5 phần tử đầu, giữ
//     query nguyên chữ hoa/thường.
//  4. Không mirror: SET key queries <JSON> EX 300, kể cả khi kết quả là [].
func (s *service) goiY(ctx context.Context, lc string, laMirror bool) ([]string, error) {
	khoa := appredis.Keys.SearchV2SuggestQueries(lc)
	if !laMirror {
		v, err := s.rdb.Get(ctx, khoa).Bytes()
		switch {
		case errors.Is(err, goredis.Nil):
		case err != nil:
			return nil, fmt.Errorf("search suggest: GET %s: %w", khoa, err)
		case len(v) > 0:
			if ds, ok := giaiGoiYCache(v); ok {
				return ds, nil
			}
			s.log.WarnContext(ctx, "Corrupt suggest cache at "+khoa+", recompute")
		}
	}

	ds, _, err := s.docV1(ctx)
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return []string{}, nil
	}
	khop := []string{}
	for _, p := range ds {
		if len(khop) == soGoiY {
			break
		}
		if strings.HasPrefix(jsquery.ToLowerJS(p.Query), lc) {
			khop = append(khop, p.Query)
		}
	}
	if !laMirror {
		v, err := json.Marshal(khop)
		if err != nil {
			return nil, err
		}
		if err := s.rdb.Set(ctx, khoa, v, ttlGoiY).Err(); err != nil {
			return nil, fmt.Errorf("search suggest: SET %s: %w", khoa, err)
		}
	}
	return khop, nil
}

// mucV1 là một phần tử của search:popular:v1:top20 (`{query, searchCount}`,
// search-popular.service.ts:8-11): đúng dạng Nest và Go ghi.
type mucV1 struct {
	Query       string
	SearchCount json.Number
}

// errV1Null: key v1 là JSON `null`. Nest: getCachedPopular trả null, rồi
// `.length` ném TypeError ⇒ 500 ở cả suggest lẫn popular (NB-027, port).
var errV1Null = errors.New("search: search:popular:v1:top20 là JSON null (NB-027)")

// docV1 port getCachedPopular (search-popular.service.ts:78-88): chỉ GET,
// không bao giờ làm mới. Dùng chung cho suggest và popular (spec §13.A,
// §13.A2):
//   - lỗi Redis ⇒ lỗi (500);
//   - vắng hay chuỗi rỗng ⇒ [] (`if (!cached)`), không cảnh báo;
//   - JSON null ⇒ errV1Null;
//   - JSON hỏng, hay JSON hợp lệ mà sai shape (ID-019: Nest suggest 500;
//     popular chỉ trả nguyên văn khi `.length > 0` — chuỗi, mảng dù sai
//     shape; `{}`, `0`… (length không phải số dương) thì Nest tự làm mới,
//     không cảnh báo — không port cả hai nhánh) ⇒ cảnh báo `Corrupt popular
//     cache at search:popular:v1:top20, treating as empty` rồi [].
//
// tho là byte đã GET khi danh sách dùng được (popular trả lại nguyên văn qua
// jsjson.Normalize); nil ở mọi nhánh khác.
func (s *service) docV1(ctx context.Context) (ds []mucV1, tho []byte, err error) {
	khoa := appredis.Keys.SearchPopularV1()
	v, err := s.rdb.Get(ctx, khoa).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("search: GET %s: %w", khoa, err)
	}
	if len(v) == 0 {
		return nil, nil, nil
	}
	ds, laNull, ok := giaiV1(v)
	if laNull {
		return nil, nil, errV1Null
	}
	if !ok {
		s.log.WarnContext(ctx, "Corrupt popular cache at "+khoa+", treating as empty")
		return nil, nil, nil
	}
	return ds, v, nil
}

// giaiV1 đọc giá trị key v1. laNull: JSON `null`. ok: mảng mà mọi phần tử là
// object có `query` là chuỗi và `searchCount` là số (key khác bỏ qua).
func giaiV1(v []byte) (ds []mucV1, laNull, ok bool) {
	if !json.Valid(v) {
		return nil, false, false
	}
	if laNullJSON(v) {
		return nil, true, false
	}
	var mang []map[string]json.RawMessage
	if err := json.Unmarshal(v, &mang); err != nil {
		return nil, false, false
	}
	ds = make([]mucV1, 0, len(mang))
	for _, m := range mang {
		qRaw, coQ := m["query"]
		nRaw, coN := m["searchCount"]
		if m == nil || !coQ || !coN || !laChuoiJSON(qRaw) || !laSoJSON(nRaw) {
			return nil, false, false
		}
		var q string
		if err := json.Unmarshal(qRaw, &q); err != nil {
			return nil, false, false
		}
		ds = append(ds, mucV1{Query: q, SearchCount: json.Number(nRaw)})
	}
	return ds, false, true
}

// giaiGoiYCache đọc giá trị key queries. Dùng được: JSON `null` (Nest trả
// `suggestions: null` rồi cache tiếp trong key result — NB-027, port; kết quả
// nil) hoặc mảng chuỗi. Còn lại (JSON hỏng, sai shape — ID-019) ⇒ false.
func giaiGoiYCache(v []byte) ([]string, bool) {
	if !json.Valid(v) {
		return nil, false
	}
	if laNullJSON(v) {
		return nil, true
	}
	var mang []json.RawMessage
	if err := json.Unmarshal(v, &mang); err != nil {
		return nil, false
	}
	ds := make([]string, 0, len(mang))
	for _, r := range mang {
		var s string
		if !laChuoiJSON(r) || json.Unmarshal(r, &s) != nil {
			return nil, false
		}
		ds = append(ds, s)
	}
	return ds, true
}

// hopLeKetQuaGoiY là hopLe của layHoacTinh cho key result. Dùng được: JSON
// `null` (Nest trả `data: null` — NB-027, port) hoặc object có `products` là
// mảng object và `suggestions` như giaiGoiYCache — đúng dạng Go ghi. Còn lại
// là sai shape (ID-019): layHoacTinh cảnh báo rồi coi như trượt.
func hopLeKetQuaGoiY(v []byte) bool {
	if !json.Valid(v) {
		return false
	}
	if laNullJSON(v) {
		return true
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(v, &m); err != nil {
		return false
	}
	sp, coSP := m["products"]
	gy, coGY := m["suggestions"]
	if !coSP || !coGY || laNullJSON(sp) {
		return false
	}
	var ds []map[string]json.RawMessage
	if err := json.Unmarshal(sp, &ds); err != nil {
		return false
	}
	for _, x := range ds {
		if x == nil {
			return false
		}
	}
	_, ok := giaiGoiYCache(gy)
	return ok
}

// laChuoiJSON, laSoJSON: văn bản một giá trị JSON (đã qua json.Valid) là chuỗi
// hay số.
func laChuoiJSON(r json.RawMessage) bool {
	r = bytes.TrimLeft(r, " \t\r\n")
	return len(r) > 0 && r[0] == '"'
}

func laSoJSON(r json.RawMessage) bool {
	r = bytes.TrimLeft(r, " \t\r\n")
	return len(r) > 0 && (r[0] == '-' || r[0] >= '0' && r[0] <= '9')
}
