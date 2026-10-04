// internal/search/service.go
//
// Luồng của GET /api/v1/search (spec SP1 §13.B "Luồng", "Khi nào chạy FTS",
// "Cache v2", "search_log"; port search và executeWithFallback của
// search.service.ts:70-162; S4, S41, S45, S46, S51, S53). Cùng service với
// suggest và popular (service_suggest.go): nơi duy nhất của module đọc cờ
// mirror.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// ttlTimKiem: getOrFetch(cacheKey, 60, …) của search.service.ts:79.
const ttlTimKiem = 60 * time.Second

// backend của `data` và của log search.executed (search.service.ts:90, :267;
// search-fallback.service.ts:122, :157).
const (
	backendES    = "elasticsearch"
	backendFTS   = "postgres-fts"
	backendCache = "cache" // chỉ log: data trúng cache vẫn mang backend đã lưu
)

// khoFTS là phần store FTS mà service cần (*storeFTS thoả).
type khoFTS interface {
	timFTS(ctx context.Context, d timKiemDTO) ([]itemFTS, error)
}

// boGhiLog là phần bộ ghi search_log mà service cần (*ghiSearchLog thoả).
type boGhiLog interface {
	ghi(ctx context.Context, d timKiemDTO, soItem int)
}

// ketQuaTimKiem: `data` đã tuần tự hoá cùng những gì log và search_log cần.
type ketQuaTimKiem struct {
	data     json.RawMessage
	soItem   int // result.items.length (không phải totalEstimate)
	degraded bool
	backend  string
}

// errKetQuaNull: key search:v2:result:<h> là JSON `null`. Nest: getOrFetch
// trả null, rồi `result.degraded` ném TypeError ⇒ 500, không log
// search.executed, không ghi search_log (NB-027, port — quyết định 3 của
// controller §13.7). Go không bao giờ ghi `null` vào key này.
var errKetQuaNull = errors.New("search: cache search:v2:result là JSON null (NB-027)")

// TimKiem trả `data` của GET /api/v1/search cho d (đã qua docTimKiem) ở dạng
// byte JSON. Chạy dưới ctx không huỷ được (handler bọc context.WithoutCancel,
// S53): client ngắt không thành failure của breaker, không mất dòng
// search_log.
//
//   - Không mirror: layHoacTinh("search:v2:result:<h>", 60 s, tinh), <h> =
//     khoaCacheTimKiem(d). Trúng cache trả NGUYÊN byte đã lưu.
//   - Mirror (S4, S51): gọi thẳng tinh — không GET, SET hay khoá.
//
// tinh = tinhTimKiem: breaker.Do(ES), lỗi bất kỳ ⇒ FTS; kết quả FTS
// (degraded) không được cache (khongCache). Sau khi có data: log
// search.zero_result {query} khi 0 item, rồi search.executed {query,
// resultCount, backend (cache khi trúng), degraded, cacheHit}; rồi ghi
// search_log (bất đồng bộ, bỏ khi mirror — S2), kể cả khi trúng cache, FTS,
// emptyResult và HEAD (NB-013).
//
// Lỗi (500): Redis ở mọi lệnh của layHoacTinh; FTS lỗi (22P02 khi
// category/shopId không phải UUID — NB-009, hết hạn, DB sập); key cache là
// JSON null. Khi lỗi: không log search.executed, không ghi search_log.
//
// Metric (metric.go; không đếm khi mirror): trúng cache ⇒
// search_cache_hit_total{cache_type="search"}; 0 item ⇒
// search_results_zero_total (cùng chỗ log search.zero_result); lỗi ⇒
// search_es_errors_total{error_type=tenLoiTimKiem(err)} như catch ngoài của
// search.service.ts:137-146 (lỗi của ES đã được đếm ở tinhTimKiem).
func (s *service) TimKiem(ctx context.Context, d timKiemDTO) (_ json.RawMessage, err error) {
	laMirror := mirror.Is(ctx)
	if !laMirror {
		defer func() {
			if err != nil {
				s.metric.loi(tenLoiTimKiem(err))
			}
		}()
	}
	var kq ketQuaTimKiem
	daTinh := false // cờ cacheMiss của Nest: fetcher chỉ chạy khi trượt
	tinh := func(ctx context.Context) ([]byte, bool, error) {
		daTinh = true
		var err error
		kq, err = s.tinhTimKiem(ctx, d)
		return kq.data, kq.degraded, err
	}
	var data json.RawMessage
	if laMirror {
		data, _, err = tinh(ctx)
	} else {
		data, err = s.cache.layHoacTinh(ctx, appredis.Keys.SearchV2Result(khoaCacheTimKiem(d)), ttlTimKiem,
			hopLeKetQuaTimKiem, tinh)
	}
	if err != nil {
		return nil, err
	}
	backend := kq.backend
	if !daTinh { // chỉ khi không mirror: nhánh mirror luôn tính
		// Đếm trúng cache TRƯỚC khi đọc giá trị: với JSON null (NB-027) Nest
		// vẫn tăng cacheHit (search.service.ts:90-94 không đọc result khi
		// trúng) rồi mới ném TypeError ở `result.degraded` (:98).
		s.metric.trungCacheTK()
		if kq, err = docKetQuaCache(data); err != nil {
			return nil, ganTen(tenTypeError, err)
		}
		backend = backendCache
	}
	if kq.soItem == 0 {
		s.log.InfoContext(ctx, "search.zero_result", slog.String("query", d.Q))
		if !laMirror {
			s.metric.khong()
		}
	}
	s.log.InfoContext(ctx, "search.executed",
		slog.String("query", d.Q), slog.Int("resultCount", kq.soItem), slog.String("backend", backend),
		slog.Bool("degraded", kq.degraded), slog.Bool("cacheHit", !daTinh))
	if !laMirror {
		s.ghiLog.ghi(ctx, d, kq.soItem)
	}
	return data, nil
}

// tinhTimKiem là executeWithFallback (search.service.ts:149-162):
//
//  1. breaker.Do bọc TOÀN BỘ searchViaElasticsearch như Nest: dựng body, gọi
//     ES (client tự thử lại theo §13.2), map response. Lỗi ES (HTTP ≥ 400,
//     kết nối), hết giờ 1500 ms (ctx của lời gọi ES bị huỷ — ID-017), breaker
//     OPEN, lỗi map (errMapES) hay panic đều là lỗi của Do.
//  2. Do lỗi ⇒ warn search.fallback_triggered {query, error, reason}, tăng
//     search_es_errors_total{error_type=tenLoiFallback(err)} (không mirror)
//     rồi FTS. reason (Go thêm để truy vết, §13.B "Breaker"): open, timeout,
//     error.
//  3. FTS lỗi ⇒ lỗi (500), mang tên Nest của nó (tenLoiFTS) cho catch ngoài
//     của TimKiem. FTS xong ⇒ data degraded, backend postgres-fts.
//
// fn của Do chạy trên goroutine riêng và có thể còn chạy sau khi Do trả lỗi
// hết giờ: nó chỉ ghi vào dataES, soES, và hai biến đó chỉ được đọc khi Do
// trả nil (Do nhận kết quả của fn qua kênh ⇒ ghi xảy ra trước đọc). Nhánh FTS
// dùng biến riêng.
func (s *service) tinhTimKiem(ctx context.Context, d timKiemDTO) (ketQuaTimKiem, error) {
	var dataES json.RawMessage
	var soES int
	err := s.ngat.Do(ctx, func(ctx context.Context) error {
		body, err := dungBodyTimKiem(d)
		if err != nil {
			return ganTen(tenSerializationError, err)
		}
		raw, err := s.es.Search(ctx, aliasSanPham, body)
		if err != nil {
			return ganTen(es.TenLoiNest(err), err)
		}
		if dataES, soES, err = mapKetQuaES(raw, d); err != nil {
			return ganTen(tenLoiMap(err), err)
		}
		return nil
	})
	if err == nil {
		return ketQuaTimKiem{data: dataES, soItem: soES, backend: backendES}, nil
	}
	s.log.WarnContext(ctx, "search.fallback_triggered",
		slog.String("query", d.Q), slog.String("error", err.Error()), slog.String("reason", lyDoFallback(err)))
	if !mirror.Is(ctx) {
		s.metric.loi(tenLoiFallback(err))
	}
	items, err := s.fts.timFTS(ctx, d)
	if err != nil {
		return ketQuaTimKiem{}, ganTen(tenLoiFTS(err), err)
	}
	data, n, err := duLieuFTS(items)
	if err != nil {
		return ketQuaTimKiem{}, ganTen(tenTypeError, err)
	}
	return ketQuaTimKiem{data: data, soItem: n, degraded: true, backend: backendFTS}, nil
}

// lyDoFallback: open (breaker từ chối, không gọi ES), timeout (hết 1500 ms),
// error (mọi lỗi khác: ES, map, panic) — theo đúng thứ tự đó.
func lyDoFallback(err error) string {
	switch {
	case errors.Is(err, breaker.ErrOpen):
		return "open"
	case errors.Is(err, breaker.ErrTimeout):
		return "timeout"
	}
	return "error"
}

// hopLeKetQuaTimKiem là hopLe của layHoacTinh cho key search:v2:result:<h>.
// Dùng được: JSON `null` (TimKiem trả errKetQuaNull — NB-027) hoặc object có
// `items` là mảng — đúng dạng Go ghi. Còn lại ⇒ layHoacTinh cảnh báo `Corrupt
// cache value at <key>, treating as miss` rồi tính lại:
//   - JSON hỏng: Nest cũng cảnh báo rồi coi như trượt;
//   - JSON hợp lệ sai shape (ID-019): Nest đọc `result.items.length` nên tuỳ
//     shape — `{}`, `[]`, `"x"` ⇒ 500 (TypeError); `{"items":{}}`,
//     `{"items":"abc"}` ⇒ 200 kèm nguyên dữ liệu rác đó. Go coi như trượt.
func hopLeKetQuaTimKiem(v []byte) bool {
	if !json.Valid(v) {
		return false
	}
	if laNullJSON(v) {
		return true
	}
	m, err := doiTuong(v)
	if err != nil || m == nil {
		return false
	}
	_, la, err := mang(m["items"])
	return la && err == nil
}

// docKetQuaCache đọc số item và degraded của data trúng cache (đã qua
// hopLeKetQuaTimKiem) cho log và search_log. degraded theo truthy của JS
// (`result.degraded ? …`); Go chỉ ghi degraded false vào cache.
func docKetQuaCache(v []byte) (ketQuaTimKiem, error) {
	if laNullJSON(v) {
		return ketQuaTimKiem{}, errKetQuaNull
	}
	m, err := doiTuong(v)
	if err != nil {
		return ketQuaTimKiem{}, err
	}
	items, _, err := mang(m["items"])
	if err != nil {
		return ketQuaTimKiem{}, err
	}
	return ketQuaTimKiem{data: v, soItem: len(items), degraded: laTruthy(m["degraded"])}, nil
}
