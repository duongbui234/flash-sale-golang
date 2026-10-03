// internal/search/search_log.go
//
// Port SearchLogService.log (services/search-log.service.ts:31-51) cho GET
// /api/v1/search (spec SP1 §13.B "search_log"; S46; KS1d Sr §6, C5; Pp P8):
// mỗi response 200 đi qua service ghi một dòng search.search_log, fire-and-
// forget. Service (Task 6) gọi ghi sau khi có kết quả và KHÔNG gọi khi mirror
// (S2); ghiSearchLog không tự đọc cờ mirror.
package search

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// hanGhiSearchLog là hạn của một lần ghi, bọc cả lấy kết nối lẫn câu INSERT.
// Nest không có hạn này (Prisma chờ tới khi xong): mở rộng ID-015 (spec §13.B).
const hanGhiSearchLog = 5 * time.Second

// nguonSearchLog là cột source: SearchService luôn truyền 'search-bar'
// (search.service.ts:133).
const nguonSearchLog = "search-bar"

// dongSearchLog là một dòng search.search_log của /search. user_id và
// session_id luôn NULL (NB-014: route công khai không gán req.user hay
// sessionId) nên không có field.
type dongSearchLog struct {
	query       string
	filtersHash string
	resultCount int32
	source      string
	createdAt   time.Time
}

// khoSearchLog là phần store mà bộ ghi cần (store.themSearchLog).
type khoSearchLog interface {
	themSearchLog(ctx context.Context, d dongSearchLog) error
}

// ghiSearchLog ghi search_log bất đồng bộ. Mỗi lần ghi chạy trong một
// goroutine được đếm; cho chờ chúng ở pha drain của lifecycle (cmd/api đăng
// ký, Task 6), trước khi pool Postgres đóng ở pha 3.
type ghiSearchLog struct {
	kho khoSearchLog
	log *slog.Logger
	// gio là đồng hồ tiêm được (production: clock.NowUTC); han là hạn mỗi lần
	// ghi (production: hanGhiSearchLog). Test đổi cả hai.
	gio func() time.Time
	han time.Duration
	dem boDemViec
}

func moiGhiSearchLog(kho khoSearchLog, log *slog.Logger) *ghiSearchLog {
	if log == nil {
		log = slog.Default()
	}
	return &ghiSearchLog{kho: kho, log: log, gio: clock.NowUTC, han: hanGhiSearchLog}
}

// ghi dựng dòng NGAY (created_at lấy lúc gọi, như Prisma tính @default(now())
// khi create được gọi) rồi INSERT trong goroutine, không chờ:
//   - query = q nguyên văn. q.slice(0, 200) của Nest không bao giờ cắt: q đã
//     qua Matches (không có U+FE0E/U+FE0F) và MaxLength(100) nên dài tối đa
//     100 code point, tức 200 đơn vị UTF-16;
//   - filters_hash = filtersHash(d); result_count = soItem (số item của
//     response, không phải totalEstimate); source = 'search-bar';
//   - created_at = đồng hồ app, UTC, cắt về mili giây như Date của JS (pgx gửi
//     giờ treo tường của time.Time, nên phải là UTC).
//
// Goroutine chạy dưới context.WithTimeout(context.WithoutCancel(ctx), han):
// giữ giá trị của request (correlation id cho log) nhưng không bị huỷ khi
// client ngắt hay handler trả về (S53). Lỗi (chưa có partition cho tháng,
// DB sập, hết hạn) ⇒ log warn `Failed to write search_log: <msg>` rồi nuốt.
//
// Panic trong goroutine (lỗi lập trình ở store hay driver) được bắt: panic
// không bắt ở goroutine riêng làm sập cả tiến trình api. Log Error
// `search_log: lần ghi panic` kèm stack (như chay của platform/breaker), rồi
// bộ đếm vẫn giảm nên cho không treo.
func (g *ghiSearchLog) ghi(ctx context.Context, d timKiemDTO, soItem int) {
	dong := dongSearchLog{
		query:       d.Q,
		filtersHash: filtersHash(d),
		resultCount: int32(soItem),
		source:      nguonSearchLog,
		createdAt:   g.gio().UTC().Truncate(time.Millisecond),
	}
	g.dem.them()
	go func() {
		defer g.dem.xong() // chạy SAU khi recover đã log
		defer func() {
			if r := recover(); r != nil {
				g.log.ErrorContext(ctx, "search_log: lần ghi panic",
					slog.String("panic", fmt.Sprint(r)),
					slog.String("stack", string(debug.Stack())))
			}
		}()
		ctxGhi, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.han)
		defer cancel()
		if err := g.kho.themSearchLog(ctxGhi, dong); err != nil {
			g.log.WarnContext(ctxGhi, "Failed to write search_log: "+err.Error())
		}
	}()
}

// cho chờ mọi lần ghi đang chạy xong, kể cả lần bắt đầu trong lúc đang chờ,
// hoặc tới khi ctx xong (budget pha 2 của lifecycle).
func (g *ghiSearchLog) cho(ctx context.Context) error { return g.dem.cho(ctx) }

// boDemViec đếm việc đang chạy như sync.WaitGroup, nhưng cho phép thêm việc
// trong lúc có người đang chờ. sync.WaitGroup cấm điều đó ("calls with a
// positive delta that occur when the counter is zero must happen before a
// Wait"; Add từ 0 trong lúc một Wait cũ chưa trả về làm Wait panic "WaitGroup
// is reused before previous Wait has returned"), mà ở pha 2 request đang bay
// vẫn gọi ghi trong lúc cho đang chờ. Giá trị 0 dùng được ngay.
type boDemViec struct {
	mu  sync.Mutex
	n   int
	het chan struct{} // đóng khi n về 0; tạo mới mỗi lần n rời 0
}

func (b *boDemViec) them() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n == 0 {
		b.het = make(chan struct{})
	}
	b.n++
}

func (b *boDemViec) xong() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n--
	if b.n == 0 {
		close(b.het)
	}
}

// cho trả nil khi thấy n = 0; việc thêm vào sau khi kênh cũ đóng thì chờ tiếp
// trên kênh mới. ctx xong trước ⇒ lỗi bọc ctx.Err(). Kênh het đóng cùng lúc
// ctx xong thì select có thể chọn nhánh ctx: đọc lại n, về 0 rồi thì trả nil
// thay vì lỗi giả "còn 0 lần ghi".
func (b *boDemViec) cho(ctx context.Context) error {
	for {
		b.mu.Lock()
		n, het := b.n, b.het
		b.mu.Unlock()
		if n == 0 {
			return nil
		}
		select {
		case <-het:
		case <-ctx.Done():
			b.mu.Lock()
			n = b.n
			b.mu.Unlock()
			if n == 0 {
				return nil
			}
			return fmt.Errorf("search_log: còn %d lần ghi chưa xong: %w", n, ctx.Err())
		}
	}
}
