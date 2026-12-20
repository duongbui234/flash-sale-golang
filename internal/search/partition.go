// internal/search/partition.go
//
// Hai cron của module search (spec SP4 §4.7, §4.8): search-log-partition —
// port SearchLogPartitionService.rotatePartitions
// (search/services/search-log-partition.service.ts, NB-015 port nguyên,
// QĐ4-10) — và search-popular (popular_cron.go). Cron là phần chạy ngầm của
// module, dựng riêng cho worker (wire_workers.go), không mount route.
package search

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"time"
	_ "time/tzdata" // Asia/Ho_Chi_Minh của hai cron search có sẵn trong binary, không phụ thuộc tzdata của image

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// locVN: timeZone 'Asia/Ho_Chi_Minh' của hai @Cron search.
var locVN = func() *time.Location {
	l, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil { // không xảy ra: time/tzdata nhúng sẵn
		panic(err)
	}
	return l
}()

// ngayGiuPartition: dropPartitionsOlderThan(90) của rotatePartitions.
const ngayGiuPartition = 90

// DepsCron là phụ thuộc của Cron.
type DepsCron struct {
	Pool  *pgxpool.Pool
	Redis *goredis.Client
	// Now là đồng hồ app: `new Date()` của Nest (tháng đích, mốc 90 ngày).
	// nil ⇒ clock.NowUTC.
	Now func() time.Time
	Log *slog.Logger
	// Metric: registry nơi đăng ký search_popular_refresh_errors_total (cùng
	// registry với module search: dangKyLoiPopular dùng lại collector đã có).
	// nil ⇒ không phát metric.
	Metric prometheus.Registerer
}

// Cron gom hai cron của module search.
type Cron struct {
	kho *store   // partition: DDL và câu pg_inherits, lấy kết nối như Prisma
	svc *service // popular: lamMoiPopular dùng chung với GET /search/popular
	now func() time.Time
	log *slog.Logger
}

// NewCron dựng Cron trên pool (lấy kết nối chờ tối đa pg.HanLayKetNoi như
// connectionTimeoutMillis 10 000 của PrismaService) và Redis.
func NewCron(d DepsCron) *Cron {
	kho := newStore(poolCoHan{pool: d.Pool, han: pg.HanLayKetNoi})
	return moiCron(kho, kho, d.Redis, d.Now, d.Log, d.Metric)
}

func moiCron(kho *store, pop khoPopular, rdb *goredis.Client, now func() time.Time, log *slog.Logger, reg prometheus.Registerer) *Cron {
	if now == nil {
		now = clock.NowUTC
	}
	if log == nil {
		log = slog.Default()
	}
	svc := newService(rdb, nil, pop, log)
	if reg != nil {
		svc.loiPopular = dangKyLoiPopular(reg)
	}
	return &Cron{kho: kho, svc: svc, now: now, log: log}
}

// luc là `new Date()`: mili giây, UTC.
func (c *Cron) luc() time.Time { return c.now().UTC().Truncate(time.Millisecond) }

// thangDich port ensureNextMonthPartition (:34-38): target =
// Date.UTC(năm UTC, tháng UTC + 1, 1), end = tháng sau target. Tính theo
// tháng UTC của luc — KHÔNG theo giờ VN dù cron chạy 01:00 ICT ngày 1
// (NB-015, port nguyên): nhịp 2027-01-01 01:00 ICT = 2026-12-31T18:00Z tạo
// tháng 2027-01 (đã có từ nhịp trước), không phải 2027-02.
func thangDich(luc time.Time) (ten string, tu, den time.Time) {
	u := luc.UTC()
	tu = time.Date(u.Year(), u.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	den = time.Date(tu.Year(), tu.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return fmt.Sprintf("search_log_%d_%02d", tu.Year(), int(tu.Month())), tu, den
}

// ThangDich: tên partition `search_log_YYYY_MM` của tháng đích và khoảng
// [tu, den) dạng "YYYY-MM-DD" (toISOString().slice(0, 10)) cho nhịp lúc luc.
func ThangDich(luc time.Time) (ten, tu, den string) {
	ten, a, b := thangDich(luc)
	return ten, a.Format(time.DateOnly), b.Format(time.DateOnly)
}

// mauPartition: /^search_log_(\d{4})_(\d{2})$/ của Nest (:79). \d chỉ ASCII
// và $ chỉ khớp cuối chuỗi ở cả RE2 lẫn JS không cờ.
var mauPartition = regexp.MustCompile(`^search_log_(\d{4})_(\d{2})$`)

// hetPartition: cuối (độc quyền) của partition tên ten —
// Date.UTC(Number(year), Number(month), 1) (:83): số tháng 1-based dùng như
// tháng 0-based nên ra ngày 1 của tháng SAU; tràn chuẩn hoá như JS (00 ⇒ ngày
// 1 tháng 1 của năm đó, 13 ⇒ tháng 2 năm sau); năm 0–99 thành 1900–1999 như
// Date.UTC. Tên không khớp mẫu ⇒ false (Nest bỏ qua).
func hetPartition(ten string) (time.Time, bool) {
	m := mauPartition.FindStringSubmatch(ten)
	if m == nil {
		return time.Time{}, false
	}
	nam, _ := strconv.Atoi(m[1])
	thang, _ := strconv.Atoi(m[2])
	if nam <= 99 {
		nam += 1900
	}
	return time.Date(nam, time.Month(thang+1), 1, 0, 0, 0, 0, time.UTC), true
}

// XoayPartition là rotatePartitions: ensureNextMonthPartition rồi
// dropPartitionsOlderThan(90). Không khoá, không tx (Prisma
// $executeRawUnsafe/$queryRaw trên pool). Lỗi đầu tiên dừng nhịp và trả về
// (Nest ném: tạo lỗi thì không DROP; DROP lỗi giữa vòng thì các partition sau
// không xét).
func (c *Cron) XoayPartition(ctx context.Context) error {
	if err := c.damBaoThangSau(ctx); err != nil {
		return err
	}
	return c.xoaPartitionCu(ctx, ngayGiuPartition)
}

// damBaoThangSau là ensureNextMonthPartition: CREATE TABLE IF NOT EXISTS
// partition tháng đích (đã có ⇒ Postgres bỏ qua, chỉ NOTICE).
func (c *Cron) damBaoThangSau(ctx context.Context) error {
	ten, tu, den := thangDich(c.luc())
	if err := c.kho.taoPartition(ctx, ten, tu, den); err != nil {
		return fmt.Errorf("search: tạo partition %s: %w", ten, err)
	}
	c.log.InfoContext(ctx, fmt.Sprintf("Ensured partition %s [%s, %s)", ten, tu.Format(time.DateOnly), den.Format(time.DateOnly)))
	return nil
}

// xoaPartitionCu là dropPartitionsOlderThan(ngay): cutoff = `new Date()`
// (đọc lại đồng hồ) lùi ngay ngày theo UTC; mỗi partition (theo thứ tự
// Postgres trả) có tên khớp mẫu và cuối < cutoff ⇒ DROP TABLE IF EXISTS.
func (c *Cron) xoaPartitionCu(ctx context.Context, ngay int) error {
	cutoff := c.luc().AddDate(0, 0, -ngay)
	ds, err := c.kho.dsPartition(ctx)
	if err != nil {
		return fmt.Errorf("search: liệt kê partition: %w", err)
	}
	for _, ten := range ds {
		het, ok := hetPartition(ten)
		if !ok || !het.Before(cutoff) {
			continue
		}
		if err := c.kho.xoaPartition(ctx, ten); err != nil {
			return fmt.Errorf("search: xoá partition %s: %w", ten, err)
		}
		c.log.InfoContext(ctx, "Dropped old partition "+ten)
	}
	return nil
}

// JobPartition: @Cron('0 1 1 * *', { timeZone: 'Asia/Ho_Chi_Minh' }). Lỗi chỉ
// log, nhịp tháng sau chạy tiếp.
func (c *Cron) JobPartition() cron.Job {
	return cron.Job{Ten: worker.SearchLogPartition, BieuThuc: "0 0 1 1 * *", Loc: locVN, Chay: func(ctx context.Context) {
		if err := c.XoayPartition(ctx); err != nil {
			c.log.ErrorContext(ctx, "search-log-partition: nhịp lỗi", slog.String("err", err.Error()))
		}
	}}
}
