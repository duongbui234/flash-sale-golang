package search

// Unit test của service popular so với SearchPopularService.getPopular của
// Nest (spec SP1 §13.A2 "Service", "Unit test"; KS1d Pp §4, §7). Kỳ vọng của
// các ca A–L lấy nguyên từ PROBE-PRISMA của KS1d (probe-popular.out: service
// thật của dist, Prisma thật trên pool giả, Redis giả): chuỗi lệnh GET/SET/GET,
// kết quả trả về, log. Redis là redisGia của cache_test.go; store là khoGia.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// khoGia thay store: trả ds/err cố định và đếm số lần chạy aggregate.
type khoGia struct {
	ds  []mucPopular
	err error
	goi int
}

func (k *khoGia) topPopular(context.Context) ([]mucPopular, error) {
	k.goi++
	return k.ds, k.err
}

// moiServicePopular: service trên Redis giả với store k, log JSON vào bộ đệm.
func moiServicePopular(t *testing.T, k khoPopular) (*service, *redisGia, *bytes.Buffer) {
	t.Helper()
	rdb, g := moiRedisGia(t)
	var buf bytes.Buffer
	return newService(rdb, nil, k, slog.New(slog.NewJSONHandler(&buf, nil))), g, &buf
}

// banGhiLog là một dòng log JSON của slog: level, msg và hai attr của
// search.popular.refresh_failed.
type banGhiLog struct {
	Level, Msg string
	ErrorType  string `json:"errorType"`
	Error      string `json:"error"`
}

func docLog(t *testing.T, buf *bytes.Buffer) []banGhiLog {
	t.Helper()
	var out []banGhiLog
	for _, dong := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(dong) == 0 {
			continue
		}
		var b banGhiLog
		if err := json.Unmarshal(dong, &b); err != nil {
			t.Fatalf("dòng log không phải JSON: %s", dong)
		}
		out = append(out, b)
	}
	return out
}

// tomTatLog: "LEVEL msg" từng dòng; dòng refresh_failed thêm errorType và error.
func tomTatLog(t *testing.T, buf *bytes.Buffer) []string {
	t.Helper()
	var out []string
	for _, b := range docLog(t, buf) {
		s := b.Level + " " + b.Msg
		if b.ErrorType != "" || b.Error != "" {
			s += fmt.Sprintf(" errorType=%s error=%s", b.ErrorType, b.Error)
		}
		out = append(out, s)
	}
	return out
}

const (
	// v1BaNest: giá trị Nest SET ở ca B của probe (JSON.stringify của 3 dòng).
	v1BaNest = `[{"query":"iphone","searchCount":5},{"query":"áo \"thun\"","searchCount":2},{"query":"Iphone","searchCount":2}]`
	// canhBaoV1: cảnh báo nguyên văn của getCachedPopular (:85).
	canhBaoV1 = "WARN Corrupt popular cache at search:popular:v1:top20, treating as empty"
)

var baDongNest = []mucPopular{{"iphone", 5}, {`áo "thun"`, 2}, {"Iphone", 2}}

// Các ca A–L của probe (không mirror), đúng thứ tự của probe-popular.out.
// Khác Nest (ID-019, chỉ khi có người ghi rác vào v1): J, K thêm một cảnh báo
// (Nest lặng lẽ làm mới vì `.length` là undefined); L trả [] sau khi làm mới
// (Nest trả nguyên chuỗi "ab" làm items). I (mảng đúng shape, khác thứ tự key,
// key thừa) trả NGUYÊN như Nest.
//
// M không thuộc probe: khoá nhánh GET LẦN HAI (sau SET, service_popular.go
// :73) lỗi Redis ⇒ 500, khác ca G (GET lần đầu lỗi) — aggregate và SET đã
// chạy xong (log INFO như làm mới thành công) trước khi GET lần hai mới lỗi.
func TestPopular_CacCaProbeNest(t *testing.T) {
	loiDB := &pgconn.PgError{Severity: "FATAL", Code: "57P01", Message: "boom"}
	const set = "set " + khoaV1 + " "
	for _, ca := range []struct {
		ten     string
		v1      *string
		kho     khoGia
		loiLenh map[int]error // số thứ tự lệnh Redis → lỗi
		items   string        // "" ⇒ muốn lỗi
		loi     error         // lỗi muốn (errors.Is), khi items ""
		lenh    []string
		sql     int
		log     []string
	}{
		{ten: "A. vắng, DB 0 dòng", kho: khoGia{ds: []mucPopular{}}, items: `[]`,
			lenh: []string{"get " + khoaV1, set + "[] ex 3600", "get " + khoaV1}, sql: 1,
			log: []string{"INFO Refreshed 0 popular searches"}},
		{ten: "B. vắng, DB 3 dòng (tie, chữ Việt, nháy kép)", kho: khoGia{ds: baDongNest}, items: v1BaNest,
			lenh: []string{"get " + khoaV1, set + v1BaNest + " ex 3600", "get " + khoaV1}, sql: 1,
			log: []string{"INFO Refreshed 3 popular searches"}},
		{ten: `C. "[]" là trượt (NB-016)`, v1: ptr(`[]`), kho: khoGia{ds: []mucPopular{}}, items: `[]`,
			lenh: []string{"get " + khoaV1, set + "[] ex 3600", "get " + khoaV1}, sql: 1,
			log: []string{"INFO Refreshed 0 popular searches"}},
		{ten: `D. hỏng "xyz"`, v1: ptr(`xyz`), kho: khoGia{ds: []mucPopular{{"a", 1}}}, items: `[{"query":"a","searchCount":1}]`,
			lenh: []string{"get " + khoaV1, set + `[{"query":"a","searchCount":1}] ex 3600`, "get " + khoaV1}, sql: 1,
			log: []string{canhBaoV1, "INFO Refreshed 1 popular searches"}},
		{ten: `E. "null" ⇒ 500 (NB-027)`, v1: ptr(`null`), kho: khoGia{ds: baDongNest}, loi: errV1Null,
			lenh: []string{"get " + khoaV1}},
		{ten: "F. DB lỗi ⇒ [] không SET (S15)", kho: khoGia{err: loiDB}, items: `[]`,
			lenh: []string{"get " + khoaV1, "get " + khoaV1}, sql: 1,
			log: []string{"ERROR search.popular.refresh_failed errorType=*pgconn.PgError error=FATAL: boom (SQLSTATE 57P01)"}},
		{ten: "G. GET lỗi ⇒ 500", kho: khoGia{ds: baDongNest}, loiLenh: map[int]error{0: errors.New("Connection is closed.")},
			loi: errors.New("Connection is closed."), lenh: []string{"get " + khoaV1}},
		{ten: "H. SET lỗi, DB có dòng ⇒ [] (NB-017)", kho: khoGia{ds: []mucPopular{{"a", 1}}},
			loiLenh: map[int]error{1: errors.New("READONLY You can't write against a read only replica.")}, items: `[]`,
			lenh: []string{"get " + khoaV1, set + `[{"query":"a","searchCount":1}] ex 3600`, "get " + khoaV1}, sql: 1,
			log: []string{"ERROR search.popular.refresh_failed errorType=*errors.errorString error=READONLY You can't write against a read only replica."}},
		{ten: "I. khác thứ tự key, key thừa ⇒ trả nguyên", v1: ptr(`[{"searchCount":9,"query":"x","extra":true}]`), kho: khoGia{ds: baDongNest},
			items: `[{"searchCount":9,"query":"x","extra":true}]`, lenh: []string{"get " + khoaV1}},
		{ten: `J. "{}" (ID-019: thêm cảnh báo)`, v1: ptr(`{}`), kho: khoGia{ds: []mucPopular{}}, items: `[]`,
			lenh: []string{"get " + khoaV1, set + "[] ex 3600", "get " + khoaV1}, sql: 1,
			log: []string{canhBaoV1, "INFO Refreshed 0 popular searches"}},
		{ten: `K. "0" (ID-019: thêm cảnh báo)`, v1: ptr(`0`), kho: khoGia{ds: []mucPopular{}}, items: `[]`,
			lenh: []string{"get " + khoaV1, set + "[] ex 3600", "get " + khoaV1}, sql: 1,
			log: []string{canhBaoV1, "INFO Refreshed 0 popular searches"}},
		{ten: `L. chuỗi JSON "ab" (ID-019: Nest trả "ab")`, v1: ptr(`"ab"`), kho: khoGia{ds: []mucPopular{}}, items: `[]`,
			lenh: []string{"get " + khoaV1, set + "[] ex 3600", "get " + khoaV1}, sql: 1,
			log: []string{canhBaoV1, "INFO Refreshed 0 popular searches"}},
		{ten: "M. GET lần hai lỗi ⇒ 500", kho: khoGia{ds: baDongNest}, loiLenh: map[int]error{2: errors.New("Connection is closed.")},
			loi: errors.New("Connection is closed."), lenh: []string{"get " + khoaV1, set + v1BaNest + " ex 3600", "get " + khoaV1}, sql: 1,
			log: []string{"INFO Refreshed 3 popular searches"}},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			k := ca.kho
			s, g, buf := moiServicePopular(t, &k)
			if ca.v1 != nil {
				g.kho[khoaV1] = *ca.v1
			}
			g.loi = func(i int, _ []string) error { return ca.loiLenh[i] }
			got, err := s.Popular(context.Background())
			switch {
			case ca.items == "" && ca.loi == errV1Null:
				if !errors.Is(err, errV1Null) || got != nil {
					t.Errorf("= %s (%v), muốn lỗi errV1Null", got, err)
				}
			case ca.items == "":
				if err == nil || !strings.Contains(err.Error(), ca.loi.Error()) || got != nil {
					t.Errorf("= %s (%v), muốn lỗi %v", got, err, ca.loi)
				}
			case err != nil || string(got) != ca.items:
				t.Errorf("= %s (%v), muốn %s", got, err, ca.items)
			}
			soNhatKy(t, g, ca.lenh...)
			if k.goi != ca.sql {
				t.Errorf("aggregate chạy %d lần, muốn %d", k.goi, ca.sql)
			}
			if got := tomTatLog(t, buf); strings.Join(got, "\n") != strings.Join(ca.log, "\n") {
				t.Errorf("log:\n%s\nmuốn:\n%s", strings.Join(got, "\n"), strings.Join(ca.log, "\n"))
			}
		})
	}
}

// Mirror (S33): v1 chỉ đọc — đúng một lệnh GET, KHÔNG SET, không đọc lần hai.
// Khác rỗng ⇒ trả nguyên, không chạy aggregate; vắng, [] hay hỏng ⇒ trả thẳng
// dòng aggregate (nil ⇒ []); DB lỗi ⇒ [] (S15); GET lỗi, null ⇒ lỗi (500).
func TestPopular_Mirror_KhongBaoGioGhi(t *testing.T) {
	const coSan = `[{"query":"cached","searchCount":7}]`
	for _, ca := range []struct {
		ten     string
		v1      *string
		kho     khoGia
		loiGet  error
		items   string // "" ⇒ muốn lỗi
		sql     int
		canhBao bool
	}{
		{ten: "vắng", kho: khoGia{ds: baDongNest}, items: v1BaNest, sql: 1},
		{ten: "[]", v1: ptr(`[]`), kho: khoGia{ds: baDongNest}, items: v1BaNest, sql: 1},
		{ten: "chuỗi rỗng", v1: ptr(``), kho: khoGia{ds: baDongNest}, items: v1BaNest, sql: 1},
		{ten: "hỏng", v1: ptr(`xyz`), kho: khoGia{ds: baDongNest}, items: v1BaNest, sql: 1, canhBao: true},
		{ten: "sai shape (ID-019)", v1: ptr(`[1]`), kho: khoGia{ds: baDongNest}, items: v1BaNest, sql: 1, canhBao: true},
		{ten: "có dữ liệu", v1: ptr(coSan), kho: khoGia{ds: baDongNest}, items: coSan},
		{ten: "DB 0 dòng, store trả nil", kho: khoGia{}, items: `[]`, sql: 1},
		{ten: "DB lỗi", kho: khoGia{err: errors.New("pool đóng")}, items: `[]`, sql: 1},
		{ten: "null (NB-027)", v1: ptr(`null`), kho: khoGia{ds: baDongNest}},
		{ten: "GET lỗi", kho: khoGia{ds: baDongNest}, loiGet: errors.New("Connection is closed.")},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			k := ca.kho
			s, g, buf := moiServicePopular(t, &k)
			if ca.v1 != nil {
				g.kho[khoaV1] = *ca.v1
			}
			g.loi = func(int, []string) error { return ca.loiGet }
			truoc := fmt.Sprint(g.kho)
			got, err := s.Popular(mirror.With(context.Background()))
			if ca.items == "" {
				if err == nil || got != nil {
					t.Errorf("= %s (%v), muốn lỗi", got, err)
				}
			} else if err != nil || string(got) != ca.items {
				t.Errorf("= %s (%v), muốn %s", got, err, ca.items)
			}
			soNhatKy(t, g, "get "+khoaV1)
			if sau := fmt.Sprint(g.kho); sau != truoc {
				t.Errorf("Redis đổi khi mirror:\n  trước %s\n  sau   %s", truoc, sau)
			}
			if k.goi != ca.sql {
				t.Errorf("aggregate chạy %d lần, muốn %d", k.goi, ca.sql)
			}
			if w := canhBao(t, buf); (len(w) == 1) != ca.canhBao || len(w) > 1 {
				t.Errorf("cảnh báo = %q, muốn %v", w, ca.canhBao)
			}
		})
	}
}

// Không bao giờ ghi `null` vào v1 (spec §13.A2; KS1d Pp P9): store trả nil
// (sqlc với 0 dòng) thì Go vẫn SET `[]` và trả `[]`.
func TestPopular_KhongBaoGioGhiNull(t *testing.T) {
	s, g, _ := moiServicePopular(t, &khoGia{})
	got, err := s.Popular(context.Background())
	if err != nil || string(got) != `[]` {
		t.Errorf("= %s (%v), muốn []", got, err)
	}
	if v := g.kho[khoaV1]; v != `[]` {
		t.Errorf("v1 = %q, muốn []", v)
	}
}

// Lần đọc thứ hai trả thẳng JSON.parse như Nest (getPopular :99): v1 thành
// `null` chen giữa SET và GET (người ghi thứ ba) ⇒ items null, không 500 — chỉ
// lần đọc đầu mới ném TypeError ở `.length` (NB-027).
func TestPopular_V1NullChenGiuaSetVaGet(t *testing.T) {
	s, g, _ := moiServicePopular(t, &khoGia{ds: baDongNest})
	g.loi = func(i int, _ []string) error {
		if i == 2 {
			g.kho[khoaV1] = "null"
		}
		return nil
	}
	got, err := s.Popular(context.Background())
	if err != nil || string(got) != `null` {
		t.Errorf("= %s (%v), muốn null", got, err)
	}
}

// v1 khác rỗng được trả như JSON.stringify(JSON.parse(v1)) — Nest trả nguyên
// mảng đã parse: bỏ khoảng trắng, giữ thứ tự key và key thừa, key dạng chỉ số
// mảng lên đầu, số in như Number.prototype.toString, chuỗi escape như
// JSON.stringify (không escape <, >, &, U+2028). Escape HTML của envelope là
// việc của httpx (ID-009).
func TestPopular_V1CoDuLieu_TraNhuJSONStringify(t *testing.T) {
	ls := string(rune(0x2028))
	esc := string([]byte{'\\', 'u', '2', '0', '2', '8'})
	for _, ca := range []struct{ v1, muon string }{
		{` [ {"searchCount" : 9 , "query" : "x", "extra" : [1, {"b":2}]} ] `, `[{"searchCount":9,"query":"x","extra":[1,{"b":2}]}]`},
		{`[{"query":"a b <&>","searchCount":3.0}]`, `[{"query":"a b <&>","searchCount":3}]`},
		{`[{"query":"x","searchCount":1e2}]`, `[{"query":"x","searchCount":100}]`},
		{`[{"query":"x","searchCount":1,"2":"a","1":"b"}]`, `[{"1":"b","2":"a","query":"x","searchCount":1}]`},
		{`[{"query":"a` + esc + `b","searchCount":1}]`, `[{"query":"a` + ls + `b","searchCount":1}]`},
		{`[{"query":"a` + ls + `b","searchCount":1}]`, `[{"query":"a` + ls + `b","searchCount":1}]`},
	} {
		for _, laMirror := range []bool{false, true} {
			k := &khoGia{ds: baDongNest}
			s, g, _ := moiServicePopular(t, k)
			g.kho[khoaV1] = ca.v1
			ctx := context.Background()
			if laMirror {
				ctx = mirror.With(ctx)
			}
			got, err := s.Popular(ctx)
			if err != nil || string(got) != ca.muon || k.goi != 0 {
				t.Errorf("v1 %q mirror=%v: = %s (%v), aggregate %d lần; muốn %s, 0 lần", ca.v1, laMirror, got, err, k.goi, ca.muon)
			}
		}
	}
}

// Giá trị Go ghi vào v1 trùng từng byte giá trị Nest ghi (JSON.stringify của
// dòng aggregate; app-offline.out ca 1, 7, 8): không escape <, >, &, U+2028;
// key query rồi searchCount; rỗng là [].
func TestMangPopular_TrungByteJSONStringify(t *testing.T) {
	ls := string(rune(0x2028))
	haiMuoi := make([]mucPopular, 20)
	var muon20 []string
	for i := range haiMuoi {
		haiMuoi[i] = mucPopular{fmt.Sprintf("q%d", i), int32(100 - i)}
		muon20 = append(muon20, fmt.Sprintf(`{"query":"q%d","searchCount":%d}`, i, 100-i))
	}
	for _, ca := range []struct {
		ds   []mucPopular
		muon string
	}{
		{nil, `[]`},
		{[]mucPopular{}, `[]`},
		{baDongNest, v1BaNest},
		{[]mucPopular{{"a" + ls + "b <&>", 3}, {"x", 1}}, `[{"query":"a` + ls + `b <&>","searchCount":3},{"query":"x","searchCount":1}]`},
		{haiMuoi, "[" + strings.Join(muon20, ",") + "]"},
		{[]mucPopular{{"a" + ls + "b", 2147483647}}, `[{"query":"a` + ls + `b","searchCount":2147483647}]`},
	} {
		got, err := mangPopular(ca.ds)
		if err != nil || string(got) != ca.muon {
			t.Errorf("mangPopular(%v) = %s (%v), muốn %s", ca.ds, got, err, ca.muon)
		}
	}
}
