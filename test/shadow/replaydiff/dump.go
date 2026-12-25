// Package replaydiff là parallel replay của route ghi SP3 (spec SP3 §4.3;
// plan sp3a Task 9–10): cùng kịch bản chạy lên app Nest offline
// (scripts/probe/p-offline.mjs) và router Go, mỗi bên một database có id tất
// định, so response và dump bảng.
//
// dump.go: dump bảng dạng văn bản PG — cùng luật với dump() và thayNowServer()
// của p-offline.mjs, để golden offline chụp ở Nest so được với Go.
package replaydiff

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Bang là một bảng được dump: tên "schema.bảng", khoá sắp. Bo là các cột không
// so (id của dòng ghi chạy nền, thứ tự giữa chúng không cố định).
type Bang struct {
	Ten     string
	SapTheo []string
	Bo      []string
}

// Dump: bảng ⇒ dòng theo thứ tự khoá ⇒ cột ⇒ văn bản ::text (nil = NULL).
type Dump map[string][]map[string]*string

// NowServer là giá trị thay cho thời gian do NOW() của Postgres ghi.
const NowServer = "<now-server>"

func tachBang(ten string) (pgx.Identifier, error) {
	p := strings.Split(ten, ".")
	if len(p) != 2 {
		return nil, fmt.Errorf("replaydiff: tên bảng %q phải dạng schema.bảng", ten)
	}
	return pgx.Identifier(p), nil
}

type cot struct {
	ten      string
	thoiGian bool
}

// khoCot nhớ cột theo (pool, bảng): schema của database thử không đổi giữa hai
// lần dump, mà information_schema.columns chiếm phần lớn thời gian dump.
var khoCot sync.Map

type khoaCot struct {
	pool *pgxpool.Pool
	ten  string
}

func cotCua(ctx context.Context, pool *pgxpool.Pool, ten string) ([]cot, error) {
	khoa := khoaCot{pool, ten}
	if v, ok := khoCot.Load(khoa); ok {
		return v.([]cot), nil
	}
	ra, err := docCot(ctx, pool, ten)
	if err == nil {
		khoCot.Store(khoa, ra)
	}
	return ra, err
}

func docCot(ctx context.Context, pool *pgxpool.Pool, ten string) ([]cot, error) {
	id, err := tachBang(ten)
	if err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, `SELECT column_name, data_type FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2 ORDER BY ordinal_position`, id[0], id[1])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []cot
	for rows.Next() {
		var c, kieu string
		if err := rows.Scan(&c, &kieu); err != nil {
			return nil, err
		}
		ra = append(ra, cot{c, strings.HasPrefix(kieu, "timestamp")})
	}
	if len(ra) == 0 && rows.Err() == nil {
		return nil, fmt.Errorf("replaydiff: bảng %s không có cột (không tồn tại?)", ten)
	}
	return ra, rows.Err()
}

// DumpBang dump từng bảng: mọi cột ::text, ORDER BY khoá.
func DumpBang(ctx context.Context, pool *pgxpool.Pool, bs []Bang) (Dump, error) {
	ra := Dump{}
	for _, b := range bs {
		cs, err := cotCua(ctx, pool, b.Ten)
		if err != nil {
			return nil, err
		}
		if len(b.Bo) > 0 {
			cs = slices.DeleteFunc(slices.Clone(cs), func(c cot) bool { return slices.Contains(b.Bo, c.ten) })
		}
		id, _ := tachBang(b.Ten)
		chon := make([]string, len(cs))
		for i, c := range cs {
			q := pgx.Identifier{c.ten}.Sanitize()
			chon[i] = q + "::text AS " + q
		}
		sap := make([]string, len(b.SapTheo))
		for i, k := range b.SapTheo {
			sap[i] = pgx.Identifier{k}.Sanitize()
		}
		rows, err := pool.Query(ctx, "SELECT "+strings.Join(chon, ", ")+" FROM "+id.Sanitize()+" ORDER BY "+strings.Join(sap, ", "))
		if err != nil {
			return nil, err
		}
		dong := []map[string]*string{}
		for rows.Next() {
			gt := make([]*string, len(cs))
			dich := make([]any, len(cs))
			for i := range gt {
				dich[i] = &gt[i]
			}
			if err := rows.Scan(dich...); err != nil {
				rows.Close()
				return nil, err
			}
			m := make(map[string]*string, len(cs))
			for i, c := range cs {
				m[c.ten] = gt[i]
			}
			dong = append(dong, m)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		ra[b.Ten] = dong
	}
	return ra, nil
}

// CotThoiGian: bảng ⇒ tên các cột timestamp.
func CotThoiGian(ctx context.Context, pool *pgxpool.Pool, bs []Bang) (map[string][]string, error) {
	ra := map[string][]string{}
	for _, b := range bs {
		cs, err := cotCua(ctx, pool, b.Ten)
		if err != nil {
			return nil, err
		}
		ra[b.Ten] = []string{}
		for _, c := range cs {
			if c.thoiGian {
				ra[b.Ten] = append(ra[b.Ten], c.ten)
			}
		}
	}
	return ra, nil
}

// VanBanTimestamp: văn bản timestamp::text của PG cho t (UTC, ms; phần lẻ bỏ
// số 0 cuối, bỏ hẳn khi bằng 0) — như vanBanTimestamp của p-offline.mjs.
func VanBanTimestamp(t time.Time) string {
	t = t.UTC().Truncate(time.Millisecond)
	s := t.Format("2006-01-02 15:04:05")
	if ms := t.Nanosecond() / int(time.Millisecond); ms != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%03d", ms), "0")
	}
	return s
}

// ThayNowServer (tại chỗ trên sau): giá trị của cột thời gian không NULL,
// khác đồng hồ ảo ao, không có trong truoc (bất kỳ ô nào) và nằm trong cửa sổ
// giờ thật [t0 − 1 s, t1 + 1 s] ⇒ NowServer. Ngoài cửa sổ giữ nguyên (lộ thành
// diff). Cùng luật với thayNowServer của p-offline.mjs.
func ThayNowServer(truoc, sau Dump, cotTG map[string][]string, ao, t0, t1 time.Time) {
	cu := map[string]bool{}
	for _, dong := range truoc {
		for _, m := range dong {
			for _, v := range m {
				if v != nil {
					cu[*v] = true
				}
			}
		}
	}
	aoText := VanBanTimestamp(ao)
	tu, den := t0.Add(-time.Second), t1.Add(time.Second)
	for bang, dong := range sau {
		for _, m := range dong {
			for _, c := range cotTG[bang] {
				v := m[c]
				if v == nil || *v == aoText || cu[*v] {
					continue
				}
				x, err := time.Parse("2006-01-02 15:04:05.999999", *v)
				if err != nil || x.Before(tu) || x.After(den) {
					continue
				}
				s := NowServer
				m[c] = &s
			}
		}
	}
}

// DemMoiBang: số dòng của mọi bảng thường thuộc schema ứng dụng (không
// pg_catalog, information_schema) — bắt ghi lọt ra bảng ngoài danh sách dump.
func DemMoiBang(ctx context.Context, pool *pgxpool.Pool) (map[string]int64, error) {
	rows, err := pool.Query(ctx, `SELECT table_schema || '.' || table_name FROM information_schema.tables
		WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema')`)
	if err != nil {
		return nil, err
	}
	ten, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	ra := make(map[string]int64, len(ten))
	for _, t := range ten {
		id, _ := tachBang(t)
		var n int64
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+id.Sanitize()).Scan(&n); err != nil {
			return nil, err
		}
		ra[t] = n
	}
	return ra, nil
}

// BangDoiSoDong: bảng có số dòng khác nhau giữa truoc và sau, đã sắp.
func BangDoiSoDong(truoc, sau map[string]int64) []string {
	var ra []string
	for t, n := range sau {
		if truoc[t] != n {
			ra = append(ra, t)
		}
	}
	for t := range truoc {
		if _, co := sau[t]; !co {
			ra = append(ra, t)
		}
	}
	slices.Sort(ra)
	return ra
}
