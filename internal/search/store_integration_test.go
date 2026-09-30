package search

// Integration của store popular trên Postgres THẬT (spec SP1 §13.A2
// "Integration test"; S50, NB-018, NB-019, NB-020): database trắng riêng của
// test (test/testdb) dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production. db/schema.sql chỉ có partition 2026_05 và 2026_06 (không có
// DEFAULT), nên test tự tạo partition cho các tháng mà dòng thử rơi vào — DDL
// nằm trong file _test.go, được miễn L6-sql. Dòng thử có created_at tương đối
// theo now(), ghi giờ UTC không múi giờ như Prisma. `make test-int` phủ
// ./internal/...; skip khi -short.

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// poolPopular: database trắng có partition cho tháng hiện tại (và tháng trước
// khi cần), cùng pool của production và connection quản trị của testdb.
func poolPopular(t *testing.T) (*pgxpool.Pool, *pgx.Conn) {
	t.Helper()
	return poolPopularCo(t, nil)
}

// poolPopularCo như poolPopular, thêm tham số vào URL của pool (vd.
// pool_max_conns của pgxpool).
func poolPopularCo(t *testing.T, thamSo url.Values) (*pgxpool.Pool, *pgx.Conn) {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	u, err := url.Parse(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, v := range thamSo {
		q[k] = v
	}
	u.RawQuery = q.Encode()
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: u.String()})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	taoPartitionThang(t, db.Conn)
	return pool, db.Conn
}

// taoPartitionThang tạo partition tháng như SearchLogPartitionService của Nest
// (search_log_YYYY_MM, [đầu tháng, đầu tháng sau)) cho mọi tháng từ tháng của
// now() - 8 ngày tới tháng của now(), theo giờ UTC. Dòng cũ nhất của test là 7
// ngày 1 giờ trước, nên mấy ngày đầu tháng cần cả partition tháng trước.
func taoPartitionThang(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	rows, err := conn.Query(ctx, `SELECT to_char(m, 'YYYY_MM'), to_char(m, 'YYYY-MM-DD'), to_char(m + interval '1 month', 'YYYY-MM-DD')
		FROM generate_series(date_trunc('month', (now() AT TIME ZONE 'UTC') - interval '8 days'),
		                     date_trunc('month', now() AT TIME ZONE 'UTC'), interval '1 month') AS m`)
	if err != nil {
		t.Fatalf("liệt kê tháng: %v", err)
	}
	var thang [][3]string
	for rows.Next() {
		var x [3]string
		if err := rows.Scan(&x[0], &x[1], &x[2]); err != nil {
			t.Fatal(err)
		}
		thang = append(thang, x)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, x := range thang {
		ddl := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS search.search_log_%s PARTITION OF search.search_log FOR VALUES FROM ('%s') TO ('%s')`, x[0], x[1], x[2])
		if _, err := conn.Exec(ctx, ddl); err != nil {
			t.Fatalf("%s: %v", ddl, err)
		}
	}
}

// dongLog: soLan dòng search_log cùng query, result_count, created_at = giờ
// UTC của now() lùi tuoi (một interval của Postgres).
type dongLog struct {
	query  string
	ketQua int
	tuoi   string
	soLan  int
}

func chenDong(t *testing.T, conn *pgx.Conn, ds []dongLog) {
	t.Helper()
	for _, d := range ds {
		if _, err := conn.Exec(context.Background(), `INSERT INTO search.search_log (query, result_count, source, created_at)
			SELECT $1, $2, 'search-bar', (now() AT TIME ZONE 'UTC') - $3::text::interval FROM generate_series(1, $4)`,
			d.query, d.ketQua, d.tuoi, d.soLan); err != nil {
			t.Fatalf("chèn %+v: %v", d, err)
		}
	}
}

// dongPopularThu: cửa sổ 7 ngày (1 giờ lệch mỗi phía), result_count = 0 bị
// loại, query nhóm NGUYÊN VĂN (iphone, Iphone, " iphone" là ba nhóm — NB-020),
// và 25 query cùng count 1 ở biên LIMIT 20 (NB-018).
func dongPopularThu() []dongLog {
	ds := []dongLog{
		{"iphone", 3, "1 hour", 5},
		{"iphone", 3, "7 days 1 hour", 4},
		{"iphone", 0, "1 hour", 3},
		{"Iphone", 1, "2 hours", 4},
		{" iphone", 2, "3 hours", 3},
		{`áo "thun"`, 5, "6 days 23 hours", 2},
		{"cu", 1, "7 days 1 hour", 9},
		{"rong", 0, "1 hour", 9},
	}
	for i := 1; i <= 25; i++ {
		ds = append(ds, dongLog{fmt.Sprintf("q%02d", i), 1, "30 minutes", 1})
	}
	return ds
}

// chayCauNest chạy câu Nest nguyên văn trên q, quét như Prisma (query chuỗi,
// searchCount int4).
func chayCauNest(t *testing.T, q truyVanThu) []mucPopular {
	t.Helper()
	rows, err := q.Query(context.Background(), cauNestPopular)
	if err != nil {
		t.Fatalf("câu Nest: %v", err)
	}
	ds := []mucPopular{}
	for rows.Next() {
		var m mucPopular
		if err := rows.Scan(&m.Query, &m.SearchCount); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, m)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

// truyVanThu là phần của pgx.Tx mà chayCauNest và explain dùng.
type truyVanThu interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func explain(t *testing.T, q truyVanThu, cau string) string {
	t.Helper()
	rows, err := q.Query(context.Background(), "EXPLAIN "+cau)
	if err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

// Câu Go (sqlc, qua store) và câu Nest nguyên văn ra CÙNG dãy trên cùng
// database, dưới hai plan (S50): mặc định (HashAggregate) và enable_hashagg =
// off (GroupAggregate) — EXPLAIN xác nhận hai plan khác nhau thật. Không có
// tie-break (NB-018): tập 16 phần tử count 1 ở biên LIMIT tuỳ plan, nhưng hai
// câu cùng plan luôn ra cùng thứ tự. Nội dung: đúng 4 nhóm đầu, dòng 6 ngày 23
// giờ được tính, dòng 7 ngày 1 giờ và result_count = 0 thì không.
func TestStore_TopPopular_KhopCauNestNguyenVan_HaiPlan(t *testing.T) {
	pool, conn := poolPopular(t)
	chenDong(t, conn, dongPopularThu())
	ctx := context.Background()
	dau := []mucPopular{{"iphone", 5}, {"Iphone", 4}, {" iphone", 3}, {`áo "thun"`, 2}}
	var bien []string
	for _, plan := range []struct{ ten, set, nut string }{
		{"mặc định", "", "HashAggregate"},
		{"enable_hashagg = off", "SET LOCAL enable_hashagg = off", "GroupAggregate"},
	} {
		t.Run(plan.ten, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if plan.set != "" {
				if _, err := tx.Exec(ctx, plan.set); err != nil {
					t.Fatal(err)
				}
			}
			if ke := explain(t, tx, cauNestPopular); !strings.Contains(ke, plan.nut) {
				t.Fatalf("plan %s không có %s:\n%s", plan.ten, plan.nut, ke)
			}
			goDs, err := newStore(giaoDich{tx}).topPopular(ctx)
			if err != nil {
				t.Fatal(err)
			}
			nestDs := chayCauNest(t, tx)
			if !slices.Equal(goDs, nestDs) {
				t.Errorf("câu Go:\n%v\ncâu Nest:\n%v", goDs, nestDs)
			}
			if len(goDs) != 20 || !slices.Equal(goDs[:4], dau) {
				t.Fatalf("= %v, muốn 20 phần tử bắt đầu bằng %v", goDs, dau)
			}
			var tap []string
			for _, m := range goDs[4:] {
				if m.SearchCount != 1 || len(m.Query) != 3 || m.Query[0] != 'q' || slices.Contains(tap, m.Query) {
					t.Errorf("phần tử biên %v, muốn q01…q25 count 1, không trùng", m)
				}
				tap = append(tap, m.Query)
			}
			bien = append(bien, strings.Join(tap, " "))
		})
	}
	if len(bien) == 2 {
		t.Logf("tập biên theo thứ tự trả về — mặc định: %s; enable_hashagg = off: %s", bien[0], bien[1])
	}
}

// Không dòng nào trong cửa sổ: sqlc trả nil slice (KS1d Pp P9), store trả mảng
// rỗng KHÁC nil — json của nó là `[]`, không bao giờ `null` (NB-027: `null`
// trong key v1 làm Nest 500).
func TestStore_TopPopular_KhongDong_LaMangRongKhacNil(t *testing.T) {
	pool, conn := poolPopular(t)
	chenDong(t, conn, []dongLog{{"cu", 1, "7 days 1 hour", 2}, {"rong", 0, "1 hour", 2}})
	ds, err := storeHan(pool, pg.HanLayKetNoi).topPopular(context.Background())
	if err != nil || ds == nil || len(ds) != 0 {
		t.Errorf("= %#v (%v), muốn mảng rỗng khác nil", ds, err)
	}
}

// Cửa sổ 7 ngày phụ thuộc TimeZone của phiên (NB-019; KS1d Pp §3.2): cột
// timestamp không múi giờ bị đổi sang timestamptz theo TimeZone để so với
// NOW() - 7 ngày. Pool thử qua pg.SelfTest (TimeZone UTC) đếm đúng; cùng câu
// trong phiên Asia/Ho_Chi_Minh (+07) làm dòng 6 ngày 23 giờ rơi khỏi cửa sổ,
// trong phiên America/New_York (−04/−05) làm dòng 7 ngày 1 giờ lọt vào — không
// lỗi nào báo. Vì vậy SelfTest chặn TimeZone khác UTC lúc boot.
func TestStore_CuaSo7Ngay_TheoTimeZone(t *testing.T) {
	pool, conn := poolPopular(t)
	chenDong(t, conn, []dongLog{
		{"gan", 1, "1 hour", 3},
		{"mep", 1, "6 days 23 hours", 2},
		{"ngoai", 1, "7 days 1 hour", 1},
	})
	ctx := context.Background()
	if err := pg.SelfTest(ctx, pool); err != nil {
		t.Fatalf("SelfTest của pool thử: %v", err)
	}
	for _, ca := range []struct {
		tz   string
		muon []mucPopular
	}{
		{"", []mucPopular{{"gan", 3}, {"mep", 2}}},
		{"Asia/Ho_Chi_Minh", []mucPopular{{"gan", 3}}},
		{"America/New_York", []mucPopular{{"gan", 3}, {"mep", 2}, {"ngoai", 1}}},
	} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if ca.tz != "" {
			if _, err := tx.Exec(ctx, "SET LOCAL TimeZone = '"+ca.tz+"'"); err != nil {
				t.Fatal(err)
			}
		}
		ds, err := newStore(giaoDich{tx}).topPopular(ctx)
		_ = tx.Rollback(ctx)
		if err != nil || !slices.Equal(ds, ca.muon) {
			t.Errorf("TimeZone %q: = %v (%v), muốn %v", ca.tz, ds, err, ca.muon)
		}
	}
}

// poolCan: pool thật MaxConns 1 có dữ liệu popular, kết nối duy nhất bị test
// giữ. nha trả kết nối (gọi nhiều lần được); Cleanup cũng gọi nó, TRƯỚC
// pool.Close (Close chờ mọi kết nối được trả).
func poolCan(t *testing.T) (pool *pgxpool.Pool, nha func()) {
	t.Helper()
	pool, conn := poolPopularCo(t, url.Values{"pool_max_conns": {"1"}})
	chenDong(t, conn, []dongLog{{"iphone", 3, "1 hour", 2}})
	giu, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	daNha := false
	nha = func() {
		if !daNha {
			daNha = true
			giu.Release()
		}
	}
	t.Cleanup(nha)
	return pool, nha
}

// Pool cạn (hạn lấy kết nối như connectionTimeoutMillis của Nest): kết nối duy
// nhất bị giữ, ctx gốc KHÔNG hạn (handler chạy service dưới
// context.WithoutCancel, S53). Store chờ lấy kết nối đúng han rồi trả
// context.DeadlineExceeded; nhả kết nối ⇒ lần sau chạy được.
func TestStore_TopPopular_PoolCan_HetHanLayKetNoi(t *testing.T) {
	pool, nha := poolCan(t)
	const han = 300 * time.Millisecond
	s := storeHan(pool, han)
	type kq struct {
		ds  []mucPopular
		err error
	}
	chay := func() kq { ds, err := s.topPopular(context.Background()); return kq{ds, err} }

	r, troi := trongTran(t, 3*time.Second, chay)
	if !errors.Is(r.err, context.DeadlineExceeded) || r.ds != nil {
		t.Errorf("pool cạn: = %v (%v), muốn lỗi context.DeadlineExceeded", r.ds, r.err)
	}
	if troi < han || troi > 2*time.Second {
		t.Errorf("pool cạn: trả sau %v, muốn khoảng %v", troi, han)
	}

	nha()
	r, _ = trongTran(t, 3*time.Second, chay)
	if muon := []mucPopular{{"iphone", 2}}; r.err != nil || !slices.Equal(r.ds, muon) {
		t.Errorf("sau khi nhả: = %v (%v), muốn %v", r.ds, r.err, muon)
	}
}

// Cùng ca pool cạn ở mức handler + service THẬT: popular đi nhánh "DB lỗi ⇒
// []" có sẵn (S15) như refreshPopular của Nest sau 10 s — 200 `items: []`
// trong khoảng han, log ERROR search.popular.refresh_failed, không SET v1. Cả
// mirror lẫn không mirror (cùng đi qua store). Nhả kết nối ⇒ không mirror
// chạy aggregate và SET v1 như thường.
func TestHandlerPopular_PoolCan_200RongTrongHan(t *testing.T) {
	pool, nha := poolCan(t)
	const han = 300 * time.Millisecond
	for _, ca := range []struct {
		ten string
		ctx context.Context
	}{
		{"không mirror", context.Background()},
		{"mirror", mirror.With(context.Background())},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			s, g, buf := moiServicePopular(t, storeHan(pool, han))
			rec, troi := trongTran(t, 3*time.Second, func() *httptest.ResponseRecorder {
				rec, _ := goiPopular(s, ca.ctx, "/api/v1/search/popular")
				return rec
			})
			if rec.Code != 200 || rec.Body.String() != okPopular(`[]`) {
				t.Errorf("= %d %s, muốn 200 %s", rec.Code, rec.Body.String(), okPopular(`[]`))
			}
			if troi < han || troi > 2*time.Second {
				t.Errorf("trả sau %v, muốn khoảng %v", troi, han)
			}
			muonLog := []string{"ERROR search.popular.refresh_failed errorType=context.deadlineExceededError error=context deadline exceeded"}
			if got := tomTatLog(t, buf); !slices.Equal(got, muonLog) {
				t.Errorf("log = %q, muốn %q", got, muonLog)
			}
			if v, co := g.kho[khoaV1]; co {
				t.Errorf("v1 = %q, muốn không SET", v)
			}
		})
	}

	nha()
	s, g, _ := moiServicePopular(t, storeHan(pool, han))
	rec, _ := trongTran(t, 3*time.Second, func() *httptest.ResponseRecorder {
		rec, _ := goiPopular(s, context.Background(), "/api/v1/search/popular")
		return rec
	})
	const v1 = `[{"query":"iphone","searchCount":2}]`
	if rec.Code != 200 || rec.Body.String() != okPopular(v1) || g.kho[khoaV1] != v1 {
		t.Errorf("sau khi nhả: = %d %s, v1 = %q; muốn 200 %s và SET v1", rec.Code, rec.Body.String(), g.kho[khoaV1], okPopular(v1))
	}
}
