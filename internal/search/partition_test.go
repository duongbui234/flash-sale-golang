package search

// Test của cron search-log-partition (spec SP4 §4.7, NB-015, QĐ4-10): phép
// tính tháng đích và mốc DROP (unit, đường DROP TABLE — lệch một tháng là xoá
// dữ liệu còn hạn), chữ DDL, và XoayPartition trên Postgres THẬT (database
// trắng riêng, test/testdb; skip khi -short).

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	robfig "github.com/robfig/cron/v3"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/cron"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func gioUTC(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// TestThangDich_BienMuiGio (Review Focus 3): nhịp 2027-01-01 01:00 giờ VN =
// 2026-12-31T18:00Z — Nest lấy tháng UTC của `new Date()` (12) + 1 ⇒ tháng
// 2027-01, không phải 2027-02 như nếu tính theo giờ VN (NB-015, port nguyên).
func TestThangDich_BienMuiGio(t *testing.T) {
	ten, tu, den := ThangDich(gioUTC(t, "2026-12-31T18:00:00Z"))
	if ten != "search_log_2027_01" || tu != "2027-01-01" || den != "2027-02-01" {
		t.Fatalf("ThangDich = (%q, %q, %q), muốn (search_log_2027_01, 2027-01-01, 2027-02-01)", ten, tu, den)
	}
	// Cùng thời điểm biểu diễn ở giờ VN: kết quả theo UTC, không theo Location.
	vn := time.FixedZone("ICT", 7*3600)
	if ten2, _, _ := ThangDich(gioUTC(t, "2026-12-31T18:00:00Z").In(vn)); ten2 != ten {
		t.Fatalf("ThangDich theo Location %q ≠ %q", ten2, ten)
	}
}

// TestThangDich_ThangMuoiHai: tháng 12 sang năm sau; các ca biên khác của
// Date.UTC(y, m + 1, 1).
func TestThangDich_ThangMuoiHai(t *testing.T) {
	cases := []struct{ luc, ten, tu, den string }{
		{"2026-12-15T00:00:00Z", "search_log_2027_01", "2027-01-01", "2027-02-01"},
		{"2026-11-14T03:04:05.678Z", "search_log_2026_12", "2026-12-01", "2027-01-01"},
		{"2027-01-01T00:00:00Z", "search_log_2027_02", "2027-02-01", "2027-03-01"},
		{"2026-12-31T23:59:59.999Z", "search_log_2027_01", "2027-01-01", "2027-02-01"},
		{"2028-01-31T17:00:00Z", "search_log_2028_02", "2028-02-01", "2028-03-01"},
		{"2026-06-30T17:00:00Z", "search_log_2026_07", "2026-07-01", "2026-08-01"},
	}
	for _, c := range cases {
		ten, tu, den := ThangDich(gioUTC(t, c.luc))
		if ten != c.ten || tu != c.tu || den != c.den {
			t.Errorf("ThangDich(%s) = (%q, %q, %q), muốn (%q, %q, %q)", c.luc, ten, tu, den, c.ten, c.tu, c.den)
		}
	}
}

// TestHetPartition: tên khớp ^search_log_(\d{4})_(\d{2})$ ⇒ cuối partition
// = Date.UTC(năm, số tháng, 1) — số tháng 1-based dùng như tháng 0-based của
// JS, tràn được chuẩn hoá (00 ⇒ 01-01 của năm đó, 13 ⇒ 02-01 năm sau); năm
// 0–99 thành 1900–1999 như Date.UTC.
func TestHetPartition(t *testing.T) {
	cases := []struct {
		ten string
		het string // "" ⇒ không khớp
	}{
		{"search_log_2026_05", "2026-06-01T00:00:00Z"},
		{"search_log_2026_12", "2027-01-01T00:00:00Z"},
		{"search_log_2026_00", "2026-01-01T00:00:00Z"},
		{"search_log_2026_13", "2027-02-01T00:00:00Z"},
		{"search_log_2026_99", "2034-04-01T00:00:00Z"},
		{"search_log_0050_01", "1950-02-01T00:00:00Z"},
		{"search_log_0099_12", "2000-01-01T00:00:00Z"},
		{"search_log_0100_01", "0100-02-01T00:00:00Z"},
		{"search_log_2026_7", ""},
		{"search_log_2026_07_x", ""},
		{"search_log_default", ""},
		{"x_search_log_2026_07", ""},
		{"search_log_２０２６_07", ""}, // \d chỉ ASCII như JS không cờ u
		{"search_log_2026_07\n", ""},
	}
	for _, c := range cases {
		het, ok := hetPartition(c.ten)
		if c.het == "" {
			if ok {
				t.Errorf("hetPartition(%q) khớp (%v), muốn không", c.ten, het)
			}
			continue
		}
		if !ok || !het.Equal(gioUTC(t, c.het)) {
			t.Errorf("hetPartition(%q) = (%v, %v), muốn %s", c.ten, het, ok, c.het)
		}
	}
}

// ── Integration ─────────────────────────────────────────────────────────────

func poolPartition(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration: cần Postgres")
	}
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// partitionCua: tên partition hiện có của search.search_log, đã sắp.
func partitionCua(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT c.relname FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent
		WHERE p.oid = 'search.search_log'::regclass ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func taoPartitionThu(t *testing.T, pool *pgxpool.Pool, nam, thang int) {
	t.Helper()
	tu := time.Date(nam, time.Month(thang), 1, 0, 0, 0, 0, time.UTC)
	ten := "search_log_" + tu.Format("2006_01")
	if _, err := pool.Exec(context.Background(), `CREATE TABLE "search"."`+ten+`" PARTITION OF search.search_log
		FOR VALUES FROM ('`+tu.Format("2006-01-02")+`') TO ('`+tu.AddDate(0, 1, 0).Format("2006-01-02")+`')`); err != nil {
		t.Fatal(err)
	}
}

func cronThu(pool *pgxpool.Pool, luc time.Time) *Cron {
	return NewCron(DepsCron{Pool: pool, Now: func() time.Time { return luc },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

// TestXoaPartitionCu_90Ngay: partition bị DROP khi cuối partition (độc quyền)
// < now − 90 ngày, theo đồng hồ app. Mốc: cuối 2026_08 là 2026-09-01; now
// 2026-11-29 ⇒ cutoff 2026-08-31 (cuối − 1 ngày: giữ), now 2026-11-30 ⇒
// cutoff = cuối (không <: giữ), now 2026-11-30 00:00:00.001 ⇒ cutoff qua
// cuối 1 ms (xoá), now 2026-12-01 ⇒ cutoff 2026-09-02 (cuối + 1 ngày: xoá).
// Mỗi lần còn tạo đúng partition tháng UTC kế tiếp (IF NOT EXISTS).
func TestXoaPartitionCu_90Ngay(t *testing.T) {
	cases := []struct {
		luc  string
		muon []string
	}{
		{"2026-11-29T00:00:00Z", []string{"search_log_2026_08", "search_log_2026_09", "search_log_2026_12"}},
		{"2026-11-30T00:00:00Z", []string{"search_log_2026_08", "search_log_2026_09", "search_log_2026_12"}},
		{"2026-11-30T00:00:00.001Z", []string{"search_log_2026_09", "search_log_2026_12"}},
		{"2026-12-01T00:00:00Z", []string{"search_log_2026_09", "search_log_2027_01"}},
	}
	for _, c := range cases {
		t.Run(c.luc, func(t *testing.T) {
			pool := poolPartition(t)
			taoPartitionThu(t, pool, 2026, 8)
			taoPartitionThu(t, pool, 2026, 9)
			if err := cronThu(pool, gioUTC(t, c.luc)).XoayPartition(context.Background()); err != nil {
				t.Fatalf("XoayPartition: %v", err)
			}
			// 2026_05 và 2026_06 của schema luôn quá hạn ở các mốc này.
			if got := partitionCua(t, pool); !slices.Equal(got, c.muon) {
				t.Fatalf("partition còn %v, muốn %v", got, c.muon)
			}
		})
	}
}

// TestXoayPartition_DaCoVaTenLa: partition tháng kế đã có (kèm dòng) ⇒ IF NOT
// EXISTS giữ nguyên; tên không khớp mẫu (DEFAULT, sai số chữ số) không bao
// giờ bị DROP dù cũ.
func TestXoayPartition_DaCoVaTenLa(t *testing.T) {
	pool := poolPartition(t)
	ctx := context.Background()
	taoPartitionThu(t, pool, 2026, 12)
	for _, c := range []string{
		`CREATE TABLE search.search_log_2020_1 PARTITION OF search.search_log FOR VALUES FROM ('2020-01-01') TO ('2020-02-01')`,
		`CREATE TABLE search.search_log_mac_dinh PARTITION OF search.search_log DEFAULT`,
		`INSERT INTO search.search_log (query, result_count, created_at) VALUES ('iphone', 1, '2026-12-05 00:00:00')`,
	} {
		if _, err := pool.Exec(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := cronThu(pool, gioUTC(t, "2026-11-14T03:04:05.678Z")).XoayPartition(ctx); err != nil {
		t.Fatalf("XoayPartition: %v", err)
	}
	muon := []string{"search_log_2020_1", "search_log_2026_12", "search_log_mac_dinh"}
	if got := partitionCua(t, pool); !slices.Equal(got, muon) {
		t.Fatalf("partition còn %v, muốn %v", got, muon)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search.search_log_2026_12`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("dòng của search_log_2026_12 = (%d, %v), muốn 1", n, err)
	}
}

// TestXoayPartition_TaoLoi_KhongXoa: CREATE lỗi (khoảng của tháng đích chồng
// một partition tên khác) ⇒ trả lỗi, không chạy bước DROP — như Nest ném ở
// ensureNextMonthPartition trước dropPartitionsOlderThan.
func TestXoayPartition_TaoLoi_KhongXoa(t *testing.T) {
	pool := poolPartition(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE TABLE search.chong PARTITION OF search.search_log
		FOR VALUES FROM ('2026-12-15') TO ('2027-01-15')`); err != nil {
		t.Fatal(err)
	}
	err := cronThu(pool, gioUTC(t, "2026-11-14T03:04:05.678Z")).XoayPartition(ctx)
	if err == nil || !strings.Contains(err.Error(), "42P17") {
		t.Fatalf("XoayPartition = %v, muốn lỗi 42P17 (partition chồng)", err)
	}
	muon := []string{"chong", "search_log_2026_05", "search_log_2026_06"}
	if got := partitionCua(t, pool); !slices.Equal(got, muon) {
		t.Fatalf("partition còn %v, muốn %v (DROP không được chạy)", got, muon)
	}
}

// TestDDLPartition_BienVaQuote: câu CREATE tạo đúng partition Nest tạo (tên,
// khoảng [2027-01-01, 2027-02-01) — Review Focus 3) và định danh đi qua %I
// của format(): tên có nháy kép vẫn là MỘT định danh (DROP đúng bảng đó, không
// thành chữ SQL khác); biến phiên không lọt ra ngoài tx.
func TestDDLPartition_BienVaQuote(t *testing.T) {
	pool := poolPartition(t)
	ctx := context.Background()
	c := cronThu(pool, gioUTC(t, "2026-12-31T18:00:00Z"))
	if err := c.XoayPartition(ctx); err != nil {
		t.Fatal(err)
	}
	var bien string
	if err := pool.QueryRow(ctx, `SELECT pg_get_expr(c.relpartbound, c.oid) FROM pg_class c
		WHERE c.oid = 'search.search_log_2027_01'::regclass`).Scan(&bien); err != nil {
		t.Fatal(err)
	}
	if bien != "FOR VALUES FROM ('2027-01-01 00:00:00') TO ('2027-02-01 00:00:00')" {
		t.Fatalf("biên của search_log_2027_01 = %s", bien)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE search."a""b; DROP TABLE x" PARTITION OF search.search_log
		FOR VALUES FROM ('2001-01-01') TO ('2001-02-01')`); err != nil {
		t.Fatal(err)
	}
	if err := c.kho.xoaPartition(ctx, `a"b; DROP TABLE x`); err != nil {
		t.Fatalf("xoaPartition: %v", err)
	}
	if got := partitionCua(t, pool); !slices.Equal(got, []string{"search_log_2027_01"}) {
		t.Fatalf("partition còn %v, muốn [search_log_2027_01]", got)
	}
	var v *string
	if err := pool.QueryRow(ctx, `SELECT current_setting('flashsale.partition_ten', true)`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != nil && *v != "" {
		t.Fatalf("biến phiên flashsale.partition_ten lọt ra ngoài tx: %q", *v)
	}
}

// TestJob_LichNhuNest: '0 1 1 * *' và '0 2 * * *' với timeZone
// 'Asia/Ho_Chi_Minh' — 01:00 ICT ngày 1 (= 18:00Z hôm trước) và 02:00 ICT mỗi
// ngày (= 19:00Z), parse như platform/cron (6 trường có giây).
func TestJob_LichNhuNest(t *testing.T) {
	p := robfig.NewParser(robfig.Second | robfig.Minute | robfig.Hour | robfig.Dom | robfig.Month | robfig.Dow | robfig.Descriptor)
	c := cronThu(nil, time.Time{})
	for _, ca := range []struct {
		job       cron.Job
		ten       string
		tu, muon1 string
		muon2     string
	}{
		{c.JobPartition(), worker.SearchLogPartition, "2026-11-30T17:59:59Z", "2026-11-30T18:00:00Z", "2026-12-31T18:00:00Z"},
		{c.JobPopular(), worker.SearchPopular, "2026-11-30T18:30:00Z", "2026-11-30T19:00:00Z", "2026-12-01T19:00:00Z"},
	} {
		if ca.job.Ten != ca.ten || ca.job.Loc == nil || ca.job.Loc.String() != "Asia/Ho_Chi_Minh" {
			t.Fatalf("job %q Loc %v", ca.job.Ten, ca.job.Loc)
		}
		s, err := p.Parse(ca.job.BieuThuc)
		if err != nil {
			t.Fatal(err)
		}
		s.(*robfig.SpecSchedule).Location = ca.job.Loc
		n1 := s.Next(gioUTC(t, ca.tu))
		n2 := s.Next(n1)
		if !n1.Equal(gioUTC(t, ca.muon1)) || !n2.Equal(gioUTC(t, ca.muon2)) {
			t.Errorf("%s: Next = %v, %v; muốn %s, %s", ca.ten, n1.UTC(), n2.UTC(), ca.muon1, ca.muon2)
		}
	}
}
