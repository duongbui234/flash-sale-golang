package search

// Unit test của boNhoDem so với SearchCacheService.getOrFetch của Nest
// (search-cache.service.ts:60-109; KS1d Sg §1 bước 6.1, Sr §7). Redis giả là
// một hook trên *goredis.Client THẬT: tham số lệnh đi qua đúng đường mã hoá
// của go-redis, nhưng hook không gọi tiếp nên không bao giờ chạm mạng.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// redisImLang bỏ mọi dòng log của logger TOÀN CỤC của go-redis.
type redisImLang struct{}

func (redisImLang) Printf(context.Context, string, ...any) {}

// TestMain tắt logger toàn cục của go-redis cho CẢ binary test của package
// (như internal/platform/ratelimit/redislog_test.go): test Redis sập làm
// go-redis in "failed to dial … connection refused" ra stderr.
func TestMain(m *testing.M) {
	goredis.SetLogger(redisImLang{})
	os.Exit(m.Run())
}

const khoaThu = "search:v2:suggest:result:ab"

// redisGia: kho key → chuỗi, nhật ký lệnh, và hàm tiêm lỗi theo số thứ tự lệnh.
type redisGia struct {
	mu   sync.Mutex
	kho  map[string]string
	lenh [][]string
	loi  func(i int, lenh []string) error
}

func moiRedisGia(t *testing.T) (*goredis.Client, *redisGia) {
	t.Helper()
	g := &redisGia{kho: map[string]string{}}
	// Addr không ai nghe: nếu hook lỡ gọi tiếp thì lệnh lỗi, không chạm Redis thật.
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1"})
	rdb.AddHook(g)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, g
}

func (g *redisGia) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (g *redisGia) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}
func (g *redisGia) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error {
		err := g.xuLy(cmd)
		if err != nil {
			cmd.SetErr(err)
		}
		return err
	}
}

func chuoiThamSo(a any) string {
	switch v := a.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return fmt.Sprint(v)
	}
}

func (g *redisGia) xuLy(cmd goredis.Cmder) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	lenh := make([]string, 0, len(cmd.Args()))
	for _, a := range cmd.Args() {
		lenh = append(lenh, chuoiThamSo(a))
	}
	i := len(g.lenh)
	g.lenh = append(g.lenh, lenh)
	if g.loi != nil {
		if err := g.loi(i, lenh); err != nil {
			return err
		}
	}
	switch lenh[0] {
	case "get":
		v, co := g.kho[lenh[1]]
		if !co {
			return goredis.Nil
		}
		cmd.(*goredis.StringCmd).SetVal(v)
	case "set":
		if lenh[len(lenh)-1] == "nx" {
			_, co := g.kho[lenh[1]]
			if !co {
				g.kho[lenh[1]] = lenh[2]
			}
			cmd.(*goredis.BoolCmd).SetVal(!co)
			return nil
		}
		g.kho[lenh[1]] = lenh[2]
		cmd.(*goredis.StatusCmd).SetVal("OK")
	case "eval": // eval <lua> 1 <khoá> <token>
		var n int64
		if v, co := g.kho[lenh[3]]; co && v == lenh[4] {
			delete(g.kho, lenh[3])
			n = 1
		}
		cmd.(*goredis.Cmd).SetVal(n)
	default:
		return fmt.Errorf("redisGia: lệnh chưa hỗ trợ %v", lenh)
	}
	return nil
}

var reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// nhatKy trả lệnh đã nhận, token UUID thay bằng <uuid>, Lua thay bằng <lua>.
// Kiểm luôn: mọi token trong một lượt là CÙNG một UUID v4.
func (g *redisGia) nhatKy(t *testing.T) []string {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	token := ""
	for _, l := range g.lenh {
		p := append([]string(nil), l...)
		for j, s := range p {
			switch {
			case s == luaNhaKhoa:
				p[j] = "<lua>"
			case reUUID.MatchString(s):
				if token != "" && s != token {
					t.Errorf("token khoá đổi giữa các lệnh: %s rồi %s", token, s)
				}
				token = s
				p[j] = "<uuid>"
			}
		}
		out = append(out, strings.Join(p, " "))
	}
	return out
}

func soNhatKy(t *testing.T, g *redisGia, muon ...string) {
	t.Helper()
	got := g.nhatKy(t)
	if strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("chuỗi lệnh Redis:\n%s\nmuốn:\n%s", strings.Join(got, "\n"), strings.Join(muon, "\n"))
	}
}

// moiThu dựng boNhoDem trên Redis giả, sleeper ghi lại thời gian chờ (không
// ngủ thật), log JSON vào bộ đệm.
func moiThu(t *testing.T) (*boNhoDem, *redisGia, *[]time.Duration, *bytes.Buffer) {
	t.Helper()
	rdb, g := moiRedisGia(t)
	var buf bytes.Buffer
	b := moiBoNhoDem(rdb, slog.New(slog.NewJSONHandler(&buf, nil)))
	cho := &[]time.Duration{}
	b.ngu = func(_ context.Context, d time.Duration) error {
		*cho = append(*cho, d)
		return nil
	}
	return b, g, cho, &buf
}

// canhBao trả msg của mọi dòng log level WARN.
func canhBao(t *testing.T, buf *bytes.Buffer) []string {
	t.Helper()
	var out []string
	for _, dong := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(dong) == 0 {
			continue
		}
		var m struct{ Level, Msg string }
		if err := json.Unmarshal(dong, &m); err != nil {
			t.Fatalf("dòng log không phải JSON: %s", dong)
		}
		if m.Level == "WARN" {
			out = append(out, m.Msg)
		}
	}
	return out
}

// tinhDem trả giá trị cố định và đếm số lần được gọi.
type tinhDem struct {
	n          int
	giaTri     []byte
	khongCache bool
	err        error
}

func (d *tinhDem) tinh(context.Context) ([]byte, bool, error) {
	d.n++
	return d.giaTri, d.khongCache, d.err
}

var hopLeJSON = json.Valid

func TestLuaNhaKhoa_DungVanBanNest(t *testing.T) {
	// search-cache.service.ts:30-36, template literal gồm cả xuống dòng đầu.
	muon := "\nif redis.call('GET', KEYS[1]) == ARGV[1] then\n    return redis.call('DEL', KEYS[1])\nelse\n    return 0\nend\n"
	if luaNhaKhoa != muon {
		t.Errorf("luaNhaKhoa = %q\nmuốn %q", luaNhaKhoa, muon)
	}
}

// Hit: trả đúng byte trong Redis, không lấy khoá, không tính.
func TestLayHoacTinh_Trung_TraNguyenByte(t *testing.T) {
	b, g, _, _ := moiThu(t)
	g.kho[khoaThu] = `{"products":[] ,"suggestions":["Soft Bronze"]}`
	d := &tinhDem{giaTri: []byte(`{}`)}
	got, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != g.kho[khoaThu] || d.n != 0 {
		t.Errorf("got = %s, số lần tính = %d; muốn nguyên byte trong Redis, 0 lần tính", got, d.n)
	}
	soNhatKy(t, g, "get "+khoaThu)
}

// Miss: GET → SET lock NX EX 5 → tính → SET EX ttl → Lua nhả khoá; trả đúng
// byte đã SET, và lần sau hit ra cùng byte.
func TestLayHoacTinh_Truot_LayKhoaTinhGhiNhaKhoa(t *testing.T) {
	b, g, cho, buf := moiThu(t)
	d := &tinhDem{giaTri: []byte(`{"products":[],"suggestions":[]}`)}
	got, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(d.giaTri) || d.n != 1 {
		t.Errorf("got = %s, số lần tính = %d; muốn %s, 1 lần", got, d.n, d.giaTri)
	}
	soNhatKy(t, g,
		"get "+khoaThu,
		"set lock:"+khoaThu+" <uuid> ex 5 nx",
		"set "+khoaThu+` {"products":[],"suggestions":[]} ex 300`,
		"eval <lua> 1 lock:"+khoaThu+" <uuid>",
	)
	if _, co := g.kho["lock:"+khoaThu]; co {
		t.Error("khoá còn sau khi nhả")
	}
	if len(*cho) != 0 || len(canhBao(t, buf)) != 0 {
		t.Errorf("không được chờ hay cảnh báo: chờ %v, cảnh báo %v", *cho, canhBao(t, buf))
	}

	lai, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
	if err != nil || string(lai) != string(got) || d.n != 1 {
		t.Errorf("lần 2: got = %s, lỗi %v, số lần tính %d; muốn cùng byte, không tính lại", lai, err, d.n)
	}
}

// `if (cached)`: chuỗi rỗng là miss, không cảnh báo. Giá trị không hopLe:
// cảnh báo đúng chữ Nest rồi coi như miss (tính và ghi đè).
func TestLayHoacTinh_RongHayHong_LaTruot(t *testing.T) {
	for _, tc := range []struct {
		ten, coSan  string
		muonCanhBao []string
	}{
		{"chuỗi rỗng", "", nil},
		{"JSON hỏng", "{không phải json", []string{"Corrupt cache value at " + khoaThu + ", treating as miss"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			b, g, _, buf := moiThu(t)
			g.kho[khoaThu] = tc.coSan
			d := &tinhDem{giaTri: []byte(`{"a":1}`)}
			got, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
			if err != nil || string(got) != `{"a":1}` || d.n != 1 {
				t.Errorf("got = %s, lỗi %v, số lần tính %d; muốn giá trị mới, 1 lần tính", got, err, d.n)
			}
			if g.kho[khoaThu] != `{"a":1}` {
				t.Errorf("Redis sau = %q, muốn giá trị mới", g.kho[khoaThu])
			}
			if w := canhBao(t, buf); strings.Join(w, "|") != strings.Join(tc.muonCanhBao, "|") {
				t.Errorf("cảnh báo = %q, muốn %q", w, tc.muonCanhBao)
			}
		})
	}
}

// hopLe nhận đúng byte trong Redis; sai shape (hopLe false dù JSON hợp lệ)
// cũng là miss — hopLe do service quyết định (ID-019).
func TestLayHoacTinh_HopLeNhanNguyenByte(t *testing.T) {
	b, g, _, buf := moiThu(t)
	g.kho[khoaThu] = `{"sai":"shape"}`
	var daThay []byte
	hopLe := func(v []byte) bool { daThay = append([]byte(nil), v...); return false }
	d := &tinhDem{giaTri: []byte(`{"dung":1}`)}
	if _, err := b.layHoacTinh(context.Background(), khoaThu, time.Minute, hopLe, d.tinh); err != nil {
		t.Fatal(err)
	}
	if string(daThay) != `{"sai":"shape"}` || d.n != 1 {
		t.Errorf("hopLe nhận %q, số lần tính %d", daThay, d.n)
	}
	if len(canhBao(t, buf)) != 1 {
		t.Errorf("cảnh báo = %q, muốn 1 dòng Corrupt", canhBao(t, buf))
	}
	soNhatKy(t, g,
		"get "+khoaThu,
		"set lock:"+khoaThu+" <uuid> ex 5 nx",
		"set "+khoaThu+` {"dung":1} ex 60`,
		"eval <lua> 1 lock:"+khoaThu+" <uuid>",
	)
}

// Không lấy được khoá: 3 lần {chờ 250 ms, GET}, rồi tự tính, tự SET, và KHÔNG
// đụng khoá của người khác.
func TestLayHoacTinh_KhongLayDuocKhoa_Cho3LanRoiTuTinh(t *testing.T) {
	b, g, cho, _ := moiThu(t)
	g.kho["lock:"+khoaThu] = "khoa-cua-nguoi-khac"
	d := &tinhDem{giaTri: []byte(`[]`)}
	got, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
	if err != nil || string(got) != `[]` || d.n != 1 {
		t.Errorf("got = %s, lỗi %v, số lần tính %d", got, err, d.n)
	}
	if fmt.Sprint(*cho) != "[250ms 250ms 250ms]" {
		t.Errorf("chờ = %v, muốn 3 × 250ms", *cho)
	}
	soNhatKy(t, g,
		"get "+khoaThu,
		"set lock:"+khoaThu+" <uuid> ex 5 nx",
		"get "+khoaThu, "get "+khoaThu, "get "+khoaThu,
		"set "+khoaThu+" [] ex 300",
	)
	if g.kho["lock:"+khoaThu] != "khoa-cua-nguoi-khac" {
		t.Errorf("khoá của người khác bị đổi: %q", g.kho["lock:"+khoaThu])
	}
}

// Giá trị xuất hiện ở lần chờ thứ 2: trả luôn, không tính, không chờ tiếp.
// Giá trị hỏng trong lúc chờ: cảnh báo rồi chờ tiếp.
func TestLayHoacTinh_KhongLayDuocKhoa_GiaTriXuatHienKhiCho(t *testing.T) {
	b, g, cho, buf := moiThu(t)
	g.kho["lock:"+khoaThu] = "khac"
	b.ngu = func(_ context.Context, d time.Duration) error {
		*cho = append(*cho, d)
		g.mu.Lock()
		defer g.mu.Unlock()
		if len(*cho) == 1 {
			g.kho[khoaThu] = "rác"
		} else {
			g.kho[khoaThu] = `{"tu":"nguoi-giu-khoa"}`
		}
		return nil
	}
	d := &tinhDem{giaTri: []byte(`{}`)}
	got, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
	if err != nil || string(got) != `{"tu":"nguoi-giu-khoa"}` || d.n != 0 {
		t.Errorf("got = %s, lỗi %v, số lần tính %d; muốn giá trị của người giữ khoá, 0 lần tính", got, err, d.n)
	}
	if len(*cho) != 2 {
		t.Errorf("số lần chờ = %d, muốn 2", len(*cho))
	}
	soNhatKy(t, g,
		"get "+khoaThu,
		"set lock:"+khoaThu+" <uuid> ex 5 nx",
		"get "+khoaThu, "get "+khoaThu,
	)
	if w := canhBao(t, buf); len(w) != 1 || w[0] != "Corrupt cache value at "+khoaThu+", treating as miss" {
		t.Errorf("cảnh báo = %q", w)
	}
}

// khongCache (degraded, `__noCache` của Nest): trả mà không SET, vẫn nhả khoá.
func TestLayHoacTinh_KhongCache_KhongGhiVanNhaKhoa(t *testing.T) {
	b, g, _, _ := moiThu(t)
	d := &tinhDem{giaTri: []byte(`{"degraded":true}`), khongCache: true}
	got, err := b.layHoacTinh(context.Background(), khoaThu, 60*time.Second, hopLeJSON, d.tinh)
	if err != nil || string(got) != `{"degraded":true}` {
		t.Errorf("got = %s, lỗi %v", got, err)
	}
	soNhatKy(t, g,
		"get "+khoaThu,
		"set lock:"+khoaThu+" <uuid> ex 5 nx",
		"eval <lua> 1 lock:"+khoaThu+" <uuid>",
	)
	if _, co := g.kho[khoaThu]; co {
		t.Error("kết quả khongCache bị ghi vào Redis")
	}
}

// Không bao giờ ghi thứ gì khác object/mảng JSON (nhất là `null`): báo lỗi,
// không SET, vẫn nhả khoá.
func TestLayHoacTinh_KhongBaoGioGhiNull(t *testing.T) {
	for _, v := range []string{"null", "", `"chuoi"`, "12", "true", `{"a":`, " null "} {
		b, g, _, _ := moiThu(t)
		var giaTri []byte
		if v != "" {
			giaTri = []byte(v)
		}
		d := &tinhDem{giaTri: giaTri}
		_, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
		if err == nil {
			t.Errorf("%q: muốn lỗi, nhận nil", v)
		}
		if _, co := g.kho[khoaThu]; co {
			t.Errorf("%q: đã ghi vào Redis", v)
		}
		if _, co := g.kho["lock:"+khoaThu]; co {
			t.Errorf("%q: khoá không được nhả", v)
		}
	}
	for _, v := range []string{"[]", "{}", ` {"a":null} `} {
		b, g, _, _ := moiThu(t)
		d := &tinhDem{giaTri: []byte(v)}
		if _, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh); err != nil {
			t.Errorf("%q: lỗi %v", v, err)
		}
		if g.kho[khoaThu] != v {
			t.Errorf("%q: Redis = %q", v, g.kho[khoaThu])
		}
	}
}

// Lỗi Redis ở GET, SET khoá, GET khi chờ hay SET giá trị: ném tiếp (500 như
// Nest), kể cả READONLY — chuỗi mà TokenBucket fail-open (S52), cache thì
// không. Lỗi của tinh: ném tiếp, không SET, vẫn nhả khoá. Nhả khoá lỗi: cảnh
// báo rồi nuốt.
func TestLayHoacTinh_LoiRedis(t *testing.T) {
	loiGia := errors.New("READONLY You can't write against a read only replica.")
	for _, tc := range []struct {
		ten         string
		khoaNguoi   bool  // khoá đã bị người khác giữ
		loiLenh     int   // số thứ tự lệnh bị tiêm lỗi (-1: không)
		loiTinh     error // lỗi của tinh
		muonLoi     bool  // layHoacTinh trả lỗi
		muonTinh    int   // số lần tính
		muonLenh    []string
		muonCanhBao string // "" nếu không
	}{
		{ten: "GET đầu", loiLenh: 0, muonLoi: true, muonTinh: 0,
			muonLenh: []string{"get " + khoaThu}},
		{ten: "SET khoá", loiLenh: 1, muonLoi: true, muonTinh: 0,
			muonLenh: []string{"get " + khoaThu, "set lock:" + khoaThu + " <uuid> ex 5 nx"}},
		{ten: "GET khi chờ", khoaNguoi: true, loiLenh: 3, muonLoi: true, muonTinh: 0,
			muonLenh: []string{"get " + khoaThu, "set lock:" + khoaThu + " <uuid> ex 5 nx", "get " + khoaThu, "get " + khoaThu}},
		{ten: "SET giá trị", loiLenh: 2, muonLoi: true, muonTinh: 1,
			muonLenh: []string{"get " + khoaThu, "set lock:" + khoaThu + " <uuid> ex 5 nx",
				"set " + khoaThu + ` {"a":1} ex 300`, "eval <lua> 1 lock:" + khoaThu + " <uuid>"}},
		{ten: "SET giá trị khi không có khoá", khoaNguoi: true, loiLenh: 5, muonLoi: true, muonTinh: 1,
			muonLenh: []string{"get " + khoaThu, "set lock:" + khoaThu + " <uuid> ex 5 nx",
				"get " + khoaThu, "get " + khoaThu, "get " + khoaThu, "set " + khoaThu + ` {"a":1} ex 300`}},
		{ten: "nhả khoá", loiLenh: 3, muonLoi: false, muonTinh: 1,
			muonLenh: []string{"get " + khoaThu, "set lock:" + khoaThu + " <uuid> ex 5 nx",
				"set " + khoaThu + ` {"a":1} ex 300`, "eval <lua> 1 lock:" + khoaThu + " <uuid>"},
			muonCanhBao: "Lock release failed for lock:" + khoaThu + ": " + loiGia.Error()},
		{ten: "tinh lỗi", loiLenh: -1, loiTinh: errors.New("es sập"), muonLoi: true, muonTinh: 1,
			muonLenh: []string{"get " + khoaThu, "set lock:" + khoaThu + " <uuid> ex 5 nx",
				"eval <lua> 1 lock:" + khoaThu + " <uuid>"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			b, g, _, buf := moiThu(t)
			if tc.khoaNguoi {
				g.kho["lock:"+khoaThu] = "khac"
			}
			g.loi = func(i int, _ []string) error {
				if i == tc.loiLenh {
					return loiGia
				}
				return nil
			}
			d := &tinhDem{giaTri: []byte(`{"a":1}`), err: tc.loiTinh}
			got, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
			if tc.muonLoi {
				muon := loiGia
				if tc.loiTinh != nil {
					muon = tc.loiTinh
				}
				if !errors.Is(err, muon) || got != nil {
					t.Errorf("got = %s, lỗi = %v; muốn nil, %v", got, err, muon)
				}
			} else if err != nil || string(got) != `{"a":1}` {
				t.Errorf("got = %s, lỗi = %v; muốn giá trị, không lỗi", got, err)
			}
			if d.n != tc.muonTinh {
				t.Errorf("số lần tính = %d, muốn %d", d.n, tc.muonTinh)
			}
			soNhatKy(t, g, tc.muonLenh...)
			w := canhBao(t, buf)
			if tc.muonCanhBao == "" && len(w) != 0 || tc.muonCanhBao != "" && (len(w) != 1 || w[0] != tc.muonCanhBao) {
				t.Errorf("cảnh báo = %q, muốn %q", w, tc.muonCanhBao)
			}
		})
	}
}

// Sleeper lỗi (ctx xong khi đang chờ): ném tiếp, không tính.
func TestLayHoacTinh_NguLoi_NemTiep(t *testing.T) {
	b, g, _, _ := moiThu(t)
	g.kho["lock:"+khoaThu] = "khac"
	b.ngu = func(context.Context, time.Duration) error { return context.Canceled }
	d := &tinhDem{giaTri: []byte(`{}`)}
	_, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
	if !errors.Is(err, context.Canceled) || d.n != 0 {
		t.Errorf("lỗi = %v, số lần tính = %d; muốn context.Canceled, 0", err, d.n)
	}
}

func TestNguThat(t *testing.T) {
	if err := nguThat(context.Background(), time.Millisecond); err != nil {
		t.Errorf("chờ 1ms: lỗi %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := nguThat(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("ctx đã huỷ: lỗi = %v, muốn context.Canceled", err)
	}
}

// moiBoNhoDem: sleeper mặc định là nguThat, log nil thì dùng slog.Default.
func TestMoiBoNhoDem_MacDinh(t *testing.T) {
	b := moiBoNhoDem(nil, nil)
	if b.ngu == nil || b.log == nil {
		t.Fatalf("ngu hay log nil: %+v", b)
	}
	if fmt.Sprintf("%p", b.ngu) != fmt.Sprintf("%p", nguThat) {
		t.Error("sleeper mặc định phải là nguThat")
	}
}

// Redis sập (driver thật, cổng không ai nghe): lỗi ném tiếp — cache không
// fail-open, không tính (500 như Nest: ioredis ném MaxRetriesPerRequestError).
//
// Cổng 9 cố định, không phải cổng vừa đóng: cổng vừa đóng nằm trong dải cổng
// tạm, OS cấp lại được cho server giả của package test chạy song song (I-1
// review cuối 1d.1); cổng 9 nằm ngoài dải đó và không ai nghe
// (TestDiaChiESChet_TuChoiNgay của cmd/api).
func TestLayHoacTinh_RedisSap_NemTiep(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	b := moiBoNhoDem(rdb, nil)
	d := &tinhDem{giaTri: []byte(`{}`)}
	_, err := b.layHoacTinh(context.Background(), khoaThu, 300*time.Second, hopLeJSON, d.tinh)
	if err == nil || !strings.Contains(err.Error(), "connection refused") || d.n != 0 {
		t.Errorf("lỗi = %v, số lần tính = %d; muốn connection refused, 0", err, d.n)
	}
}
