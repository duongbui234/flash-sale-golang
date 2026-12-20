// internal/search/service_popular.go
//
// Luồng của GET /api/v1/search/popular (spec SP1 §13.A2 "Service"; port
// getPopular và refreshPopular của search-popular.service.ts:43-100; S15,
// S33; NB-016, NB-017, NB-027). Cùng service với suggest (service_suggest.go):
// nơi duy nhất của module đọc cờ mirror.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// ttlPopularV1: `SET … EX 3600` của refreshPopular (search-popular.service.ts:34,
// :58).
const ttlPopularV1 = 3600 * time.Second

// khoPopular là phần của store mà service popular cần — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng bản giả không cần Postgres.
type khoPopular interface {
	topPopular(ctx context.Context) ([]mucPopular, error)
}

// mangRong là items khi danh sách popular rỗng: `[]`, không bao giờ `null`.
var mangRong = json.RawMessage(`[]`)

// Popular trả văn bản JSON của `items`. Chạy dưới ctx không huỷ được (handler
// bọc context.WithoutCancel, S53). Không khoá, không singleflight (NB-016,
// giữ 1:1), câu truy vấn không hạn (câu tĩnh, ngoài S30); chỉ việc lấy kết nối
// có hạn pg.HanLayKetNoi như Nest (store.go) — hết hạn là một lỗi DB như mọi
// lỗi khác.
//
// Không mirror (port 1:1 getPopular; sau cắt, Go là người ghi v1):
//  1. docV1Popular. Danh sách khác rỗng ⇒ trả luôn, không đọc DB.
//  2. lamMoiPopular: aggregate rồi `SET v1 <JSON> EX 3600`; mọi lỗi, của DB
//     hay của SET, bị nuốt (log `search.popular.refresh_failed`).
//  3. Đọc v1 LẦN HAI rồi trả (:99): SET lỗi thì trả [] dù DB có dòng
//     (NB-017). Lần này Nest trả thẳng JSON.parse, không qua `.length`: v1 là
//     JSON null (người thứ ba ghi chen giữa SET và GET) ⇒ items null, không
//     500.
//
// Mirror (S33): đọc v1 chỉ-đọc; khác rỗng thì trả. Vắng, [] hay hỏng ⇒ trả
// thẳng dòng aggregate — KHÔNG SET, không đọc lần hai; DB lỗi ⇒ [] (S15).
// Proxy chỉ gửi bản mirror sau khi Nest đã trả lời, nên v1 lúc đó là giá trị
// Nest vừa ghi: hai bên đọc cùng danh sách (KS1d Hd §3.2, nguồn diff D6).
//
// Lỗi (500): Redis ở lệnh GET (mọi mode); v1 là JSON null ở lần đọc đầu —
// `cached.length` ném TypeError (NB-027).
func (s *service) Popular(ctx context.Context) (json.RawMessage, error) {
	v, err := s.docV1Popular(ctx)
	if err != nil || v != nil {
		return v, err
	}
	if mirror.Is(ctx) {
		ds, err := s.kho.topPopular(ctx)
		if err != nil {
			s.logLamMoiLoi(ctx, err)
			return mangRong, nil
		}
		return mangPopular(ds)
	}
	s.lamMoiPopular(ctx)
	v, err = s.docV1Popular(ctx)
	switch {
	case errors.Is(err, errV1Null):
		return json.RawMessage(`null`), nil
	case err != nil || v != nil:
		return v, err
	}
	return mangRong, nil
}

// docV1Popular đọc v1 qua docV1 (getCachedPopular: vắng, "", hỏng hay sai
// shape ⇒ rỗng; JSON null ⇒ errV1Null; lỗi Redis ⇒ lỗi). Danh sách khác rỗng
// ⇒ văn bản JSON.stringify(JSON.parse(v1)): Nest trả NGUYÊN mảng đã parse, giữ
// thứ tự key và key thừa của người ghi (KS1d Pp §4, ca I). Rỗng ⇒ nil.
//
// json.Valid (của docV1) nhận byte không phải UTF-8 trong chuỗi, jsjson thì
// không: v1 như vậy chỉ có khi có người ghi rác, nên coi như hỏng (ID-019) —
// cảnh báo như docV1 rồi trả nil.
func (s *service) docV1Popular(ctx context.Context) (json.RawMessage, error) {
	ds, tho, err := s.docV1(ctx)
	if err != nil || len(ds) == 0 {
		return nil, err
	}
	v, err := jsjson.Normalize(tho)
	if err != nil {
		s.log.WarnContext(ctx, "Corrupt popular cache at "+appredis.Keys.SearchPopularV1()+", treating as empty")
		return nil, nil
	}
	return v, nil
}

// lamMoiPopular port refreshPopular (search-popular.service.ts:43-72):
// aggregate rồi `SET v1 <JSON> EX 3600` — ghi đè, không NX; giá trị luôn là
// mảng (rỗng là `[]`). Thành công thì log `Refreshed <n> popular searches` như
// Nest; lỗi của DB hay của SET đều bị nuốt: log và tăng
// search_popular_refresh_errors_total{error_type} (loiPopular, nil ⇒ không
// đếm) với err.name mà Nest thấy. Dùng chung cho GET /search/popular (cache
// trượt) và cron search-popular (popular_cron.go), như Nest.
func (s *service) lamMoiPopular(ctx context.Context) {
	ds, err := s.kho.topPopular(ctx)
	if err != nil {
		s.loiLamMoi(ctx, err, tenLoiFTS(err))
		return
	}
	v, err := mangPopular(ds)
	if err != nil {
		s.loiLamMoi(ctx, err, tenTypeError)
		return
	}
	if err := s.rdb.Set(ctx, appredis.Keys.SearchPopularV1(), []byte(v), ttlPopularV1).Err(); err != nil {
		s.loiLamMoi(ctx, err, tenLoiTimKiem(err))
		return
	}
	s.log.InfoContext(ctx, fmt.Sprintf("Refreshed %d popular searches", len(ds)))
}

// loiLamMoi là catch của refreshPopular (:60-70): metric với nhãn ten (err.name
// của Nest: câu $queryRaw như FTS — tenLoiFTS; SET của ioredis — ReplyError
// hay MaxRetriesPerRequestError như tenLoiTimKiem) rồi log.
func (s *service) loiLamMoi(ctx context.Context, err error, ten string) {
	if s.loiPopular != nil {
		s.loiPopular.WithLabelValues(ten).Inc()
	}
	s.logLamMoiLoi(ctx, err)
}

// logLamMoiLoi ghi log error như catch của refreshPopular (:63-69): event
// `search.popular.refresh_failed`, errorType (Nest: err.name; Go: kiểu động
// của lỗi, chưa bọc) và error (thông điệp).
func (s *service) logLamMoiLoi(ctx context.Context, err error) {
	s.log.ErrorContext(ctx, "search.popular.refresh_failed",
		slog.String("errorType", fmt.Sprintf("%T", err)), slog.String("error", err.Error()))
}

// mangPopular là ĐÚNG byte JSON.stringify(rows) của Nest
// (search-popular.service.ts:58): `[{"query":…,"searchCount":…}]` theo thứ
// tự dòng, rỗng (kể cả ds nil — sqlc với 0 dòng) là `[]`, không bao giờ
// `null`. json.Marshal escape <, >, &, U+2028, U+2029 thành chuỗi sáu ký tự,
// JSON.stringify thì không: jsjson.Normalize đưa về đúng dạng của
// JSON.stringify(JSON.parse(…)). Nhờ vậy byte Go ghi vào v1 trùng byte Nest
// ghi.
func mangPopular(ds []mucPopular) (json.RawMessage, error) {
	if ds == nil {
		ds = []mucPopular{}
	}
	v, err := json.Marshal(ds)
	if err != nil {
		return nil, err
	}
	return jsjson.Normalize(v)
}
