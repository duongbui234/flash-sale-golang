package authn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

const dongDauPhien = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-phien.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

// cfgCI: secret CI công khai — đúng khoá probe dùng.
var cfgCI = &config.Config{JWTSecret: "ci-secret", JWTRefreshSecret: "ci-refresh-secret"}

type truocPhien struct {
	Kieu      string  `json:"kieu"`
	Khoa      string  `json:"khoa"`
	GiaTri    *string `json:"giaTri"`
	GiaTriHex *string `json:"giaTriHex"`
	TTL       int64   `json:"ttl"`
	ThanhVien [][]any `json:"thanhVien"`
}

// giaTriTho: byte thô của một giá trị string trong truoc.
func (tr truocPhien) giaTriTho(t *testing.T) string {
	t.Helper()
	if tr.GiaTriHex != nil {
		b, err := hex.DecodeString(*tr.GiaTriHex)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if tr.GiaTri == nil {
		t.Fatalf("truoc %s: thiếu giá trị", tr.Khoa)
	}
	return *tr.GiaTri
}

type khoaSau struct {
	Khoa   string          `json:"khoa"`
	Kieu   string          `json:"kieu"`
	GiaTri json.RawMessage `json:"giaTri"`
	TTL    int64           `json:"ttl"`
}

type cookiePhien struct {
	Sub      string `json:"sub"`
	Sid      string `json:"sid"`
	DongHoMs int64  `json:"dongHoMs"`
	Sha256   string `json:"sha256"`
}

type ketQuaPhien struct {
	Sid     string         `json:"sid"`
	Access  *phanTokenNode `json:"access"`
	Refresh *phanTokenNode `json:"refresh"`
	Khop    *bool          `json:"khop"`
}

// dongPhien là một dòng của testdata/phien-node.jsonl (định dạng ở đầu
// scripts/probe/p-phien.mjs).
type dongPhien struct {
	Loai      string       `json:"loai"`
	Ten       string       `json:"ten"`
	Ham       string       `json:"ham"`
	DongHo    []int64      `json:"dongHo"`
	UUID      []string     `json:"uuid"`
	NguoiDung *NguoiDung   `json:"nguoiDung"`
	SidCu     string       `json:"sidCu"`
	Sid       string       `json:"sid"`
	UID       string       `json:"uid"`
	Exp       *float64     `json:"exp"`
	Cookie    *cookiePhien `json:"cookie"`
	Truoc     []truocPhien `json:"truoc"`
	Vet       [][]string   `json:"vet"`
	Loi       bool         `json:"loi"`
	KetQua    ketQuaPhien  `json:"ketQua"`
	Sau       []khoaSau    `json:"sau"`
}

func docCorpusPhien(t *testing.T) []dongPhien {
	t.Helper()
	f, err := os.Open("testdata/phien-node.jsonl")
	if err != nil {
		t.Fatalf("mở corpus (sinh bằng node scripts/probe/p-phien.mjs --ghi): %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var ra []dongPhien
	for i := 0; sc.Scan(); i++ {
		if i == 0 {
			if sc.Text() != dongDauPhien {
				t.Fatalf("dòng đầu corpus = %s\n                muốn %s", sc.Text(), dongDauPhien)
			}
			continue
		}
		d := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		d.DisallowUnknownFields()
		var dong dongPhien
		if err := d.Decode(&dong); err != nil {
			t.Fatalf("dòng %d: %v", i+1, err)
		}
		ra = append(ra, dong)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ra) < 50 {
		t.Fatalf("corpus phiên chỉ có %d dòng", len(ra))
	}
	return ra
}

// dongHoHang: đồng hồ giả trả lần lượt các mốc ms; đọc quá số mốc ⇒ Fatal.
type dongHoHang struct {
	t    *testing.T
	hang []int64
	da   int
}

func (d *dongHoHang) now() time.Time {
	if d.da >= len(d.hang) {
		d.t.Fatalf("đọc đồng hồ lần %d, Nest chỉ đọc %d lần", d.da+1, len(d.hang))
	}
	v := d.hang[d.da]
	d.da++
	return time.UnixMilli(v)
}

func hangSID(t *testing.T, ds []string) func() string {
	i := 0
	return func() string {
		if i >= len(ds) {
			t.Fatalf("sinhSID gọi lần %d, Nest chỉ gọi randomUUID %d lần", i+1, len(ds))
		}
		i++
		return ds[i-1]
	}
}

// cookieCuaDong dựng lại cookie refresh của dòng LayVaXoaRefresh và kiểm sha256.
func cookieCuaDong(t *testing.T, d dongPhien) string {
	t.Helper()
	c := KyRefresh(cfgCI.JWTRefreshSecret, d.Cookie.Sub, d.Cookie.Sid, time.UnixMilli(d.Cookie.DongHoMs))
	if got := sha256Hex(c); got != d.Cookie.Sha256 {
		t.Fatalf("cookie dựng lại có sha256 %s, Node %s", got, d.Cookie.Sha256)
	}
	return c
}

// chayDong gọi đúng primitive của dòng trên b; trả kết quả theo dạng của corpus.
func chayDong(t *testing.T, b *BoPhien, d dongPhien) (ketQuaPhien, error) {
	t.Helper()
	ctx := context.Background()
	switch d.Ham {
	case "PhatHanh":
		tok, err := b.PhatHanh(ctx, *d.NguoiDung, d.SidCu)
		if err != nil {
			return ketQuaPhien{}, err
		}
		return ketQuaPhien{Sid: tok.SID, Access: phanCuaToken(tok.Access), Refresh: phanCuaToken(tok.Refresh)}, nil
	case "LayVaXoaRefresh":
		khop, err := b.LayVaXoaRefresh(ctx, d.Sid, cookieCuaDong(t, d))
		return ketQuaPhien{Khop: &khop}, err
	case "ThuHoi":
		return ketQuaPhien{}, b.ThuHoi(ctx, d.Sid, d.UID)
	case "DangXuat":
		return ketQuaPhien{}, b.DangXuat(ctx, d.Sid, d.UID, d.Exp)
	}
	t.Fatalf("ham lạ %q", d.Ham)
	return ketQuaPhien{}, nil
}

func phanCuaToken(tok string) *phanTokenNode {
	p := strings.Split(tok, ".")
	h, _ := base64.RawURLEncoding.DecodeString(p[0])
	pl, _ := base64.RawURLEncoding.DecodeString(p[1])
	return &phanTokenNode{Header: string(h), Payload: string(pl), Sha256: sha256Hex(tok)}
}

// soKetQua so kết quả và lỗi của Go với dòng Node.
func soKetQua(t *testing.T, d dongPhien, kq ketQuaPhien, err error) {
	t.Helper()
	if d.Loi != (err != nil) {
		t.Fatalf("lỗi: Node ném = %v, Go err = %v", d.Loi, err)
	}
	if err != nil {
		return
	}
	got, _ := json.Marshal(kq)
	muon, _ := json.Marshal(d.KetQua)
	if !bytes.Equal(got, muon) {
		t.Fatalf("kết quả = %s\n      Node %s", got, muon)
	}
}

// ---------- Redis giả không mạng (hook go-redis), cùng ngữ nghĩa Redis giả của probe ----------

type khoaGia struct {
	chuoi *string
	zset  map[string]float64
	ttl   int64
}

type redisPhienGia struct {
	mu     sync.Mutex
	kho    map[string]*khoaGia
	lenh   [][]string
	loiTai int // lệnh thứ loiTai (đếm từ 0) trả lỗi; -1: không
}

func moiRedisPhienGia(t *testing.T) (*goredis.Client, *redisPhienGia) {
	t.Helper()
	g := &redisPhienGia{kho: map[string]*khoaGia{}, loiTai: -1}
	// Addr không ai nghe: hook lỡ gọi tiếp thì lệnh lỗi, không chạm Redis thật.
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	rdb.AddHook(g)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, g
}

func (g *redisPhienGia) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (g *redisPhienGia) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(context.Context, []goredis.Cmder) error { return errors.New("redisPhienGia: không có pipeline") }
}
func (g *redisPhienGia) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error {
		err := g.xuLy(cmd)
		if err != nil {
			cmd.SetErr(err)
		}
		return err
	}
}

// thamSoTrenDay: tham số như go-redis ghi lên dây (số thực dạng 'f' ngắn nhất).
func thamSoTrenDay(a any) string {
	switch v := a.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(a)
}

func (g *redisPhienGia) layChuoi(k string) (*khoaGia, error) {
	e := g.kho[k]
	if e != nil && e.chuoi == nil {
		return nil, errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")
	}
	return e, nil
}

func (g *redisPhienGia) layZset(k string) (*khoaGia, error) {
	e := g.kho[k]
	if e != nil && e.zset == nil {
		return nil, errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")
	}
	return e, nil
}

func xepZsetGia(z map[string]float64) []string {
	ds := make([]string, 0, len(z))
	for m := range z {
		ds = append(ds, m)
	}
	sort.Slice(ds, func(i, j int) bool {
		if z[ds[i]] != z[ds[j]] {
			return z[ds[i]] < z[ds[j]]
		}
		return ds[i] < ds[j]
	})
	return ds
}

var reSoNguyen = regexp.MustCompile(`^-?[0-9]+$`)

func (g *redisPhienGia) xuLy(cmd goredis.Cmder) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := make([]string, len(cmd.Args()))
	for i, a := range cmd.Args() {
		l[i] = thamSoTrenDay(a)
	}
	l[0] = strings.ToUpper(l[0])
	i := 0 // số lệnh Redis đã gửi (dòng NGAT không phải lệnh)
	for _, x := range g.lenh {
		if x[0] != "NGAT" {
			i++
		}
	}
	g.lenh = append(g.lenh, l)
	if i == g.loiTai {
		return errors.New("redisPhienGia: lỗi tiêm")
	}
	switch l[0] {
	case "GET", "GETDEL":
		e, err := g.layChuoi(l[1])
		if err != nil {
			return err
		}
		if e == nil {
			return goredis.Nil
		}
		if l[0] == "GETDEL" {
			delete(g.kho, l[1])
		}
		cmd.(*goredis.StringCmd).SetVal(*e.chuoi)
	case "SET":
		ttl := int64(-1)
		if len(l) == 5 && l[3] == "EX" {
			if !reSoNguyen.MatchString(l[4]) {
				return errors.New("ERR value is not an integer or out of range")
			}
			n, err := strconv.ParseInt(l[4], 10, 64)
			if err != nil {
				return errors.New("ERR value is not an integer or out of range")
			}
			if n <= 0 || n > (1<<63-1)/1000 {
				return errors.New("ERR invalid expire time in 'set' command")
			}
			ttl = n
		} else if len(l) != 3 {
			return fmt.Errorf("redisPhienGia: SET lạ %v", l)
		}
		v := l[2]
		g.kho[l[1]] = &khoaGia{chuoi: &v, ttl: ttl}
		cmd.(*goredis.Cmd).SetVal("OK")
	case "DEL":
		var n int64
		for _, k := range l[1:] {
			if _, co := g.kho[k]; co {
				delete(g.kho, k)
				n++
			}
		}
		cmd.(*goredis.IntCmd).SetVal(n)
	case "ZADD":
		e, err := g.layZset(l[1])
		if err != nil {
			return err
		}
		if e == nil {
			e = &khoaGia{zset: map[string]float64{}, ttl: -1}
			g.kho[l[1]] = e
		}
		d, _ := strconv.ParseFloat(l[2], 64)
		_, co := e.zset[l[3]]
		e.zset[l[3]] = d
		cmd.(*goredis.IntCmd).SetVal(map[bool]int64{true: 0, false: 1}[co])
	case "ZCARD":
		e, err := g.layZset(l[1])
		if err != nil {
			return err
		}
		var n int64
		if e != nil {
			n = int64(len(e.zset))
		}
		cmd.(*goredis.IntCmd).SetVal(n)
	case "ZRANGE":
		e, err := g.layZset(l[1])
		if err != nil {
			return err
		}
		var ds []string
		if e != nil {
			ds = xepZsetGia(e.zset)
		}
		a, _ := strconv.Atoi(l[2])
		b, _ := strconv.Atoi(l[3])
		if b >= len(ds) {
			b = len(ds) - 1
		}
		var ra []string
		if a >= 0 && a <= b {
			ra = ds[a : b+1]
		}
		cmd.(*goredis.StringSliceCmd).SetVal(ra)
	case "ZREM":
		e, err := g.layZset(l[1])
		if err != nil {
			return err
		}
		var n int64
		if e != nil {
			if _, co := e.zset[l[2]]; co {
				delete(e.zset, l[2])
				n = 1
			}
			if len(e.zset) == 0 {
				delete(g.kho, l[1])
			}
		}
		cmd.(*goredis.IntCmd).SetVal(n)
	default:
		return fmt.Errorf("redisPhienGia: lệnh chưa hỗ trợ %v", l)
	}
	return nil
}

func (g *redisPhienGia) nap(t *testing.T, truoc []truocPhien) {
	t.Helper()
	for _, tr := range truoc {
		switch tr.Kieu {
		case "string":
			v := tr.giaTriTho(t)
			g.kho[tr.Khoa] = &khoaGia{chuoi: &v, ttl: tr.TTL}
		case "zset":
			z := map[string]float64{}
			for _, p := range tr.ThanhVien {
				z[p[0].(string)] = p[1].(float64)
			}
			g.kho[tr.Khoa] = &khoaGia{zset: z, ttl: -1}
		default:
			t.Fatalf("truoc kiểu lạ %q", tr.Kieu)
		}
	}
}

// dump: trạng thái theo dạng "sau" của corpus; chuỗi đọc như ioredis (UTF-8 của Node).
func (g *redisPhienGia) dump() []khoaSau {
	var ra []khoaSau
	for k, e := range g.kho {
		if e.chuoi != nil {
			v, _ := json.Marshal(chuoiUTF8Node([]byte(*e.chuoi)))
			ra = append(ra, khoaSau{Khoa: k, Kieu: "string", GiaTri: v, TTL: e.ttl})
			continue
		}
		var tv [][2]string
		for _, m := range xepZsetGia(e.zset) {
			tv = append(tv, [2]string{m, strconv.FormatFloat(e.zset[m], 'f', -1, 64)})
		}
		v, _ := json.Marshal(tv)
		ra = append(ra, khoaSau{Khoa: k, Kieu: "zset", GiaTri: v, TTL: e.ttl})
	}
	sort.Slice(ra, func(i, j int) bool { return ra[i].Khoa < ra[j].Khoa })
	return ra
}

// soSau so trạng thái sau với corpus; dungSaiTTL cho Redis thật (TTL đếm lùi).
func soSau(t *testing.T, got, muon []khoaSau, dungSaiTTL int64) {
	t.Helper()
	chuan := func(ds []khoaSau) []string {
		var ra []string
		for _, k := range ds {
			var v any
			_ = json.Unmarshal(k.GiaTri, &v)
			b, _ := json.Marshal(v)
			ra = append(ra, k.Khoa+" "+k.Kieu+" "+string(b))
		}
		return ra
	}
	g, m := chuan(got), chuan(muon)
	if !slices.Equal(g, m) {
		t.Fatalf("Redis sau:\n  %s\nNode:\n  %s", strings.Join(g, "\n  "), strings.Join(m, "\n  "))
	}
	for i := range got {
		if d := muon[i].TTL - got[i].TTL; d < 0 || d > dungSaiTTL {
			t.Fatalf("TTL %s = %d, Node %d (dung sai %d)", got[i].Khoa, got[i].TTL, muon[i].TTL, dungSaiTTL)
		}
	}
}

// ---------- test ----------

// Spec SP2 §4.3 (vết lệnh, key, kiểu, TTL), A18, A34, A38: trên Redis giả
// cùng ngữ nghĩa với Redis giả của probe, mọi primitive gửi ĐÚNG chuỗi lệnh
// AuthService THẬT gửi (từng lệnh, từng tham số, cả "EX" viết hoa), đọc đồng
// hồ đúng số lần (đồng hồ giả Fatal khi đọc quá, test đòi đọc hết), trả đúng
// kết quả và để lại đúng trạng thái. Bản chạy trên Redis thật:
// TestBoPhien_RedisThat_KhopCorpusNode.
func TestBoPhien_KhopCorpusNode_RedisGia(t *testing.T) {
	for _, d := range docCorpusPhien(t) {
		t.Run(d.Ten, func(t *testing.T) {
			rdb, g := moiRedisPhienGia(t)
			g.nap(t, d.Truoc)
			dh := &dongHoHang{t: t, hang: d.DongHo}
			b := NewBoPhien(rdb, cfgCI, dh.now, hangSID(t, d.UUID)).VoiNgat(ngatGia{g})
			kq, err := chayDong(t, b, d)
			if !slices.EqualFunc(g.lenh, d.Vet, slices.Equal[[]string]) {
				t.Fatalf("vết:\n  %v\nNode:\n  %v", g.lenh, d.Vet)
			}
			if dh.da != len(d.DongHo) {
				t.Fatalf("đọc đồng hồ %d lần, Nest %d lần", dh.da, len(d.DongHo))
			}
			soKetQua(t, d, kq, err)
			soSau(t, g.dump(), d.Sau, 0)
		})
	}
}

// A38 (parseSessionMetadata + `??`), A39: JSON phiên Go ghi trùng byte JSON
// Nest ghi cho mọi giá trị session:<sid> cũ của corpus — hỏng, 5, null, mảng,
// chuỗi, "", createdAt chuỗi/null/1e400/-0/object/key trùng, UTF-8 hỏng,
// surrogate lẻ, U+2028 thô, BOM, __proto__ — không cần Redis.
func TestJSONPhien_KhopCorpusNode(t *testing.T) {
	so := 0
	for _, d := range docCorpusPhien(t) {
		if d.Ham != "PhatHanh" {
			continue
		}
		so++
		sid := d.KetQua.Sid
		var cu SessionMeta
		if d.SidCu != "" {
			for _, tr := range d.Truoc {
				if tr.Khoa == "session:"+sid {
					cu = phanTichPhien(tr.giaTriTho(t))
				}
			}
		}
		got, err := jsonPhien(*d.NguoiDung, cu, d.DongHo[2])
		if err != nil {
			t.Fatalf("%s: %v", d.Ten, err)
		}
		var muon string
		for _, l := range d.Vet {
			if l[0] == "SET" && l[1] == "session:"+sid {
				muon = l[2]
			}
		}
		if string(got) != muon {
			t.Errorf("%s: JSON phiên = %s\n          Node %s", d.Ten, got, muon)
		}
	}
	if so < 30 {
		t.Fatalf("chỉ %d dòng PhatHanh", so)
	}
}

// SessionMeta (định nghĩa duy nhất, SP3 dùng lại): field nil ⇔ key vắng hay
// null; khác nil là dạng JSON.stringify của giá trị JSON.parse ra (số theo
// Number::toString, escape giải, key chỉ số mảng lên trước, 1e400 thành
// null); phiên không phải object hay không parse được ⇒ mọi field nil.
func TestPhanTichPhien_MocDaChuanHoa(t *testing.T) {
	bs := "\\"
	type moc struct{ c, a, s string } // "" ⇔ nil
	for _, ca := range []struct {
		vao  string
		muon moc
	}{
		{`{"createdAt":1.50e1,"lastAuthAt":"` + bs + `u003c","lastSeenAt":-0}`, moc{`15`, `"<"`, `0`}},
		{`{"createdAt":{"b":1,"1":[2.0]},"lastAuthAt":null}`, moc{`{"1":[2],"b":1}`, "", ""}},
		{`{"lastSeenAt":1e400,"lastAuthAt":false}`, moc{"", `false`, `null`}},
		{`{"createdAt":"a` + bs + `ud800"}`, moc{`"a` + bs + `ud800"`, "", ""}},
		{`[{"createdAt":1}]`, moc{}},
		{`"{\"createdAt\":1}"`, moc{}},
		{``, moc{}},
		{`{`, moc{}},
	} {
		m := phanTichPhien(ca.vao)
		got := moc{string(m.CreatedAt), string(m.LastAuthAt), string(m.LastSeenAt)}
		if got != ca.muon || (ca.muon.c == "") != (m.CreatedAt == nil) || (ca.muon.a == "") != (m.LastAuthAt == nil) || (ca.muon.s == "") != (m.LastSeenAt == nil) {
			t.Errorf("phanTichPhien(%s) = %+v, muốn %+v", ca.vao, got, ca.muon)
		}
	}
}

// A38 (isRefreshTokenMatch): so như Buffer.from(hex) của Node — hex hoa khớp,
// ký tự lẻ cuối bị bỏ, dừng ở cặp hỏng đầu, khác độ dài ⇒ lệch, rỗng ⇒ lệch.
func TestKhopRefresh_KhopCorpusNode(t *testing.T) {
	so := 0
	for _, d := range docCorpusPhien(t) {
		if d.Ham != "LayVaXoaRefresh" || len(d.Truoc) == 0 {
			continue
		}
		so++
		if got := khopRefresh(d.Truoc[0].giaTriTho(t), cookieCuaDong(t, d)); got != *d.KetQua.Khop {
			t.Errorf("%s: khopRefresh = %v, Node %v", d.Ten, got, *d.KetQua.Khop)
		}
	}
	if so < 10 {
		t.Fatalf("chỉ %d dòng so refresh", so)
	}
}

// Logout gửi TTL là String(exp − floor(now/1000)) của JS: 840, 839.5,
// 999999999998209200000 — đúng tham số cuối của SET blocklist trong vết Node.
func TestSoJS_TTLDangXuatNhuNode(t *testing.T) {
	so := 0
	for _, d := range docCorpusPhien(t) {
		if d.Ham != "DangXuat" || d.Exp == nil {
			continue
		}
		cuoi := d.Vet[len(d.Vet)-1]
		if cuoi[0] != "SET" {
			continue
		}
		so++
		ttl := *d.Exp - float64(time.UnixMilli(d.DongHo[0]).Unix())
		if got := soJS(ttl); got != cuoi[4] {
			t.Errorf("%s: soJS(%v) = %s, Node gửi %s", d.Ten, ttl, got, cuoi[4])
		}
	}
	if so < 5 {
		t.Fatalf("chỉ %d dòng có SET blocklist", so)
	}
}

// A18: lệnh lỗi ⇒ primitive trả lỗi NGAY, không gửi lệnh nào sau đó (Nest ném
// ⇒ 500). Thử lỗi ở từng vị trí của mọi dòng corpus.
func TestBoPhien_DungNgayKhiLenhLoi(t *testing.T) {
	for _, d := range docCorpusPhien(t) {
		var viTri []int // vị trí trong vết của từng lệnh Redis (bỏ dòng NGAT)
		for j, l := range d.Vet {
			if l[0] != "NGAT" {
				viTri = append(viTri, j)
			}
		}
		for i, vt := range viTri {
			t.Run(fmt.Sprintf("%s/loi-%d", d.Ten, i), func(t *testing.T) {
				rdb, g := moiRedisPhienGia(t)
				g.nap(t, d.Truoc)
				g.loiTai = i
				dh := &dongHoHang{t: t, hang: d.DongHo}
				_, err := chayDong(t, NewBoPhien(rdb, cfgCI, dh.now, hangSID(t, d.UUID)).VoiNgat(ngatGia{g}), d)
				if err == nil || !strings.Contains(err.Error(), "lỗi tiêm") {
					t.Fatalf("err = %v, muốn lỗi tiêm ở lệnh %d", err, i)
				}
				// Dừng ngay sau lệnh lỗi: không lệnh nào sau, không ngắt socket.
				if !slices.EqualFunc(g.lenh, d.Vet[:vt+1], slices.Equal[[]string]) {
					t.Fatalf("vết %v, muốn dừng sau lệnh lỗi thứ %d: %v", g.lenh, i+1, d.Vet[:vt+1])
				}
			})
		}
	}
}

// ngatGia ghi lời gọi NgatPhien vào vết của redisPhienGia như dòng
// ["NGAT", sid] của corpus (p-phien.mjs), để khoá vị trí giữa các lệnh.
type ngatGia struct{ g *redisPhienGia }

func (n ngatGia) NgatPhien(_ context.Context, sid string) {
	n.g.mu.Lock()
	defer n.g.mu.Unlock()
	n.g.lenh = append(n.g.lenh, []string{"NGAT", sid})
}

// CoPhien = `if (!session)`: vắng và "" đều là không có; giá trị bất kỳ khác
// rỗng (kể cả JSON hỏng) là có. Một lệnh GET, không đọc đồng hồ.
func TestCoPhien_ChuoiRongLaVang(t *testing.T) {
	for _, ca := range []struct {
		ten   string
		truoc []truocPhien
		muon  bool
	}{
		{"vang", nil, false},
		{"rong", []truocPhien{{Kieu: "string", Khoa: "session:s1", GiaTri: ptrChuoi(""), TTL: -1}}, false},
		{"rac", []truocPhien{{Kieu: "string", Khoa: "session:s1", GiaTri: ptrChuoi("{"), TTL: -1}}, true},
	} {
		rdb, g := moiRedisPhienGia(t)
		g.nap(t, ca.truoc)
		dh := &dongHoHang{t: t}
		co, err := NewBoPhien(rdb, cfgCI, dh.now, nil).CoPhien(context.Background(), "s1")
		if err != nil || co != ca.muon {
			t.Errorf("%s: CoPhien = %v, %v; muốn %v", ca.ten, co, err, ca.muon)
		}
		if !slices.EqualFunc(g.lenh, [][]string{{"GET", "session:s1"}}, slices.Equal[[]string]) {
			t.Errorf("%s: vết %v", ca.ten, g.lenh)
		}
	}
}

func ptrChuoi(s string) *string { return &s }

// NewBoPhien(nil, nil): đồng hồ thật và sid UUID v4 của crypto/rand (A41).
func TestNewBoPhien_MacDinh(t *testing.T) {
	rdb, _ := moiRedisPhienGia(t)
	truoc := time.Now()
	tok, err := NewBoPhien(rdb, cfgCI, nil, nil).PhatHanh(context.Background(), NguoiDung{ID: "u-1", Role: "USER"}, "")
	sau := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(tok.SID) {
		t.Errorf("sid = %q, muốn UUID v4", tok.SID)
	}
	var p struct{ Iat int64 }
	_ = json.Unmarshal([]byte(phanCuaToken(tok.Access).Payload), &p)
	if p.Iat < truoc.Unix() || p.Iat > sau.Unix() {
		t.Errorf("iat %d ngoài [%d, %d]: không dùng đồng hồ thật", p.Iat, truoc.Unix(), sau.Unix())
	}
}
