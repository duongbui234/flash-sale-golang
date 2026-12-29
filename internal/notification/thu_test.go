package notification

// Bộ dựng dữ liệu cho test tích hợp: Postgres thật (database trắng), bộ ghi sự kiện thay
// cho BoPhat, đồng hồ đứng yên.

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

type bo struct {
	t    *testing.T
	pool *pgxpool.Pool
	phat *ghiSuKien
	nhat *nhatKy
	luc  time.Time
}

func moBo(t *testing.T) *bo {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return &bo{t: t, pool: pool, phat: &ghiSuKien{}, nhat: &nhatKy{}, luc: time.Date(2026, 11, 14, 3, 4, 5, 678_000_000, time.UTC)}
}

func (b *bo) now() time.Time    { return b.luc }
func (b *bo) log() *slog.Logger { return slog.New(slog.NewTextHandler(b.nhat, nil)) }

func (b *bo) chay(sql string, args ...any) {
	b.t.Helper()
	if _, err := b.pool.Exec(context.Background(), sql, args...); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
}

// dong trả mỗi dòng kết quả thành một chuỗi, các cột cách nhau bằng "|".
func (b *bo) dong(sql string, args ...any) []string {
	b.t.Helper()
	rows, err := b.pool.Query(context.Background(), sql, args...)
	if err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
	defer rows.Close()
	var ra []string
	for rows.Next() {
		v, err := rows.Values()
		if err != nil {
			b.t.Fatal(err)
		}
		cot := make([]string, len(v))
		for i, x := range v {
			if u, ok := x.([16]byte); ok {
				x = uuid.UUID(u)
			}
			cot[i] = fmt.Sprint(x)
		}
		ra = append(ra, strings.Join(cot, "|"))
	}
	if err := rows.Err(); err != nil {
		b.t.Fatalf("%s: %v", sql, err)
	}
	return ra
}

// nhatKy là buffer log dùng được từ nhiều goroutine.
type nhatKy struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (n *nhatKy) Write(p []byte) (int, error) { n.mu.Lock(); defer n.mu.Unlock(); return n.b.Write(p) }
func (n *nhatKy) String() string              { n.mu.Lock(); defer n.mu.Unlock(); return n.b.String() }

// ghiSuKien thay BoPhat: "phòng tên {dữ liệu}" theo thứ tự gửi. khi chạy trước mỗi lần ghi.
type ghiSuKien struct {
	mu  sync.Mutex
	ds  []string
	khi func()
}

func (g *ghiSuKien) Phat(_ context.Context, nsp string, ds ...realtime.SuKien) {
	if g.khi != nil {
		g.khi()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, s := range ds {
		if nsp != "/notifications" {
			panic("namespace lạ " + nsp)
		}
		g.ds = append(g.ds, s.Phong+" "+s.Ten+" "+vanBan(s.DuLieu))
	}
}

func (g *ghiSuKien) lay() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	ds := g.ds
	g.ds = nil
	return ds
}

func vanBan(v any) string {
	switch v := v.(type) {
	case realtime.Doi:
		ds := make([]string, len(v))
		for i, c := range v {
			ds[i] = c.Khoa + ":" + vanBan(c.GiaTri)
		}
		return "{" + strings.Join(ds, ",") + "}"
	case time.Time:
		return v.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	return fmt.Sprint(v)
}

// nguoi, ma: uuid đọc được trong test.
func nguoi(i int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("5b2c0000-0000-7000-8000-%012d", i))
}
func ma(i int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("01900000-0000-7000-8000-%012d", i)) }
