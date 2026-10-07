package auth

// Test của dem.go (M8; spec SP2 §12.1, §6.2, §4.3 khối LOGIN; A12, NB-042):
//   - parseIntJS và khoaDem so với corpus Node testdata/parseint-node.jsonl
//     (scripts/probe/p-login-dem.mjs: parseInt THẬT của V8, khoá THẬT của
//     AuthService.login) — -short;
//   - docDem trên *goredis.Client không mạng (hook trả lời, không gọi tiếp):
//     hai GET rời, tuần tự, lệnh hai vẫn gửi khi lệnh một lỗi — -short;
//   - tangDem, xoaDem trên Redis DB 15 thật (testredis.DB15, khoá file chung;
//     vết theo thứ tự trên dây bằng testredis.GhiVet; TTL thật) — skip -short.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Corpus Node của parseInt (hợp đồng 2b §2 Task 6): dòng _dau rồi mỗi ca
// {"id","u16","parseInt","khoa5","khoa20"}.
const (
	fileCorpusDem = "testdata/parseint-node.jsonl"
	dauCorpusDem  = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-login-dem.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
)

type caCorpusDem struct {
	ID       string          `json:"id"`
	U16      []uint16        `json:"u16"`
	ParseInt json.RawMessage `json:"parseInt"`
	Khoa5    bool            `json:"khoa5"`
	Khoa20   bool            `json:"khoa20"`
}

func docCorpusDem(t *testing.T) []caCorpusDem {
	t.Helper()
	b, err := os.ReadFile(fileCorpusDem)
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if dong[0] != dauCorpusDem {
		t.Fatalf("dòng đầu của %s = %s, muốn %s", fileCorpusDem, dong[0], dauCorpusDem)
	}
	var ds []caCorpusDem
	for i, d := range dong[1:] {
		dec := json.NewDecoder(strings.NewReader(d))
		dec.DisallowUnknownFields()
		var ca caCorpusDem
		if err := dec.Decode(&ca); err != nil {
			t.Fatalf("%s dòng %d: %v", fileCorpusDem, i+2, err)
		}
		ds = append(ds, ca)
	}
	return ds
}

// soCorpusDem đọc trường parseInt: "NaN" ⇒ (_, false); "Infinity", "-Infinity"
// ⇒ ±Inf; số JSON (JSON.stringify in số ngắn nhất khứ hồi) ⇒ đúng double đó.
func soCorpusDem(t *testing.T, raw json.RawMessage) (float64, bool) {
	t.Helper()
	var chu string
	if json.Unmarshal(raw, &chu) == nil {
		switch chu {
		case "NaN":
			return math.NaN(), false
		case "Infinity":
			return math.Inf(1), true
		case "-Infinity":
			return math.Inf(-1), true
		}
		t.Fatalf("parseInt dạng chuỗi lạ: %s", raw)
	}
	v, err := strconv.ParseFloat(string(raw), 64)
	if err != nil {
		t.Fatalf("parseInt %s: %v", raw, err)
	}
	return v, true
}

// parseInt và hai phép khoá của AuthService.login (auth.service.ts:81-82) trên
// mọi ca của corpus Node: khoảng trắng JS (đủ 25 code point, cả ở sau dấu),
// dấu, "0x", thập phân, mũ, rỗng, điều khiển, NBSP, BOM, chữ số không phải
// ASCII, làm tròn quanh 2^53 và quanh số thực lớn nhất, tràn ra ±Infinity.
// Chuỗi Go là byte UTF-8 của chuỗi JS (Redis giữ byte, ioredis giải UTF-8).
func TestParseIntJS_KhopCorpusNode(t *testing.T) {
	ds := docCorpusDem(t)
	if len(ds) < 150 {
		t.Fatalf("corpus có %d ca, muốn ≥ 150", len(ds))
	}
	co := map[string]bool{}
	nhom := map[string]int{}
	for _, ca := range ds {
		if co[ca.ID] {
			t.Errorf("id trùng: %s", ca.ID)
		}
		co[ca.ID] = true
		nhom[strings.SplitN(ca.ID, "-", 2)[0]]++
		if !slices.Equal(utf16.Encode(utf16.Decode(ca.U16)), ca.U16) {
			t.Fatalf("%s: u16 có surrogate lẻ (ioredis không bao giờ trả)", ca.ID)
		}
		s := string(utf16.Decode(ca.U16))
		muon, muonOK := soCorpusDem(t, ca.ParseInt)
		v, ok := parseIntJS(s)
		if ok != muonOK || (ok && v != muon) {
			t.Errorf("%s: parseIntJS(%q) = (%v, %v), Node %s", ca.ID, s, v, ok, ca.ParseInt)
		}
		if got := khoaDem(s, nguongDemEmail); got != ca.Khoa5 {
			t.Errorf("%s: khoaDem(%q, 5) = %v, AuthService %v", ca.ID, s, got, ca.Khoa5)
		}
		if got := khoaDem(s, nguongDemIP); got != ca.Khoa20 {
			t.Errorf("%s: khoaDem(%q, 20) = %v, AuthService %v", ca.ID, s, got, ca.Khoa20)
		}
	}
	// Phủ lớp (hợp đồng 2b §2 Task 6): bảy ví dụ của spec §12.1 M8, 25 khoảng
	// trắng JS, và đủ các nhóm.
	for _, id := range []string{"spec-5abc", "spec-0x14", "spec-5.9", "spec-nbsp-5", "spec-1e3", "spec-am-5", "spec-abc",
		"khac-rong", "thap-phan-1e", "hex-chi-0x", "ws-ufeff-20", "ws-u00a0-20", "khong-ws-u0000-20"} {
		if !co[id] {
			t.Errorf("corpus thiếu ca %s", id)
		}
	}
	if nhom["ws"] < 25+3 || nhom["khong"] < 10 || nhom["hex"] < 20 || nhom["lon"] < 10 || nhom["dau"] < 10 {
		t.Errorf("corpus thiếu nhóm: %v", nhom)
	}
}

// Redis giữ byte, ioredis giải UTF-8 (redis-parser 3.0.0: buffer.toString
// ('utf8', …)): byte hỏng thành U+FFFD — không phải khoảng trắng, không phải
// chữ số. parseIntJS đọc rune lỗi của Go cùng nghĩa. Đo bằng Node v24.15.0:
// [A0 35] ⇒ U+FFFD "5" ⇒ NaN; [C2 A0 35] ⇒ NBSP "5" ⇒ 5; [35 FF] ⇒ 5;
// [EF BB BF 35] (BOM) ⇒ 5; [ED A0 80 35] (surrogate mã hoá kiểu WTF-8) ⇒
// ba U+FFFD ⇒ NaN.
func TestParseIntJS_ByteRedis_DemNhuIoredis(t *testing.T) {
	for _, ca := range []struct {
		vao  string
		muon float64
		ok   bool
	}{
		{"\xa05", 0, false},
		{"\xc2\xa05", 5, true},
		{"5\xff", 5, true},
		{"\xef\xbb\xbf5", 5, true},
		{"\xed\xa0\x805", 0, false},
		{"\xa0" + "20", 0, false},
	} {
		v, ok := parseIntJS(ca.vao)
		if ok != ca.ok || (ok && v != ca.muon) {
			t.Errorf("parseIntJS(%q) = (%v, %v), muốn (%v, %v)", ca.vao, v, ok, ca.muon, ca.ok)
		}
	}
}

// redisDem: *goredis.Client không mạng (cổng 9; hook không gọi tiếp). GET trả
// theo bảng giaTri (vắng ⇒ goredis.Nil) hay lỗi theo bảng loi; ghi mỗi lệnh
// kèm đường gửi: "roi" (ProcessHook, lệnh rời) hay "pipeline".
type redisDem struct {
	mu     sync.Mutex
	vet    []string
	giaTri map[string]string
	loi    map[string]error
}

func moiRedisDem(t *testing.T, giaTri map[string]string, loi map[string]error) (*goredis.Client, *redisDem) {
	t.Helper()
	g := &redisDem{giaTri: giaTri, loi: loi}
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	rdb.AddHook(g)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, g
}

func (g *redisDem) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (g *redisDem) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(_ context.Context, cmd goredis.Cmder) error { return g.tra("roi", cmd) }
}

func (g *redisDem) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(_ context.Context, cmds []goredis.Cmder) error {
		for _, c := range cmds {
			_ = g.tra("pipeline", c)
		}
		return nil
	}
}

func (g *redisDem) tra(duong string, cmd goredis.Cmder) error {
	ten := strings.ToLower(fmt.Sprint(cmd.Args()[0]))
	key := fmt.Sprint(cmd.Args()[1:]...)
	g.mu.Lock()
	g.vet = append(g.vet, duong+" "+ten+" "+key)
	g.mu.Unlock()
	c, ok := cmd.(*goredis.StringCmd)
	if ten != "get" || !ok {
		err := fmt.Errorf("redisDem: chỉ trả lời GET, nhận %v", cmd.Args())
		cmd.SetErr(err)
		return err
	}
	if err := g.loi[key]; err != nil {
		c.SetErr(err)
		return err
	}
	v, co := g.giaTri[key]
	if !co {
		c.SetErr(goredis.Nil)
		return goredis.Nil
	}
	c.SetVal(v)
	return nil
}

func (g *redisDem) lay() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.vet)
}

// docDem (auth.service.ts:80-82, spec SP2 §12.1 M8): GET email rồi GET ip, hai
// lệnh RỜI (không pipeline, không MULTI — A18), đúng thứ tự; lệnh hai vẫn gửi
// khi lệnh một lỗi, lỗi xét sau khi cả hai trả: lỗi của lệnh một thắng (như
// Promise.all trên một kết nối: trả lời về theo thứ tự gửi). Khoá: !!v &&
// parseInt(v) ≥ 5 (email), ≥ 20 (ip); key vắng ⇒ không khoá.
func TestDocDem_HaiGETTuanTu(t *testing.T) {
	kE := redis.Keys.LoginAttemptsEmail("dem@dem.test")
	kI := redis.Keys.LoginAttemptsIP("10.123.0.1")
	errA := errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")
	errB := errors.New("redis: connection pool timeout")
	for _, ca := range []struct {
		ten          string
		giaTri       map[string]string
		loi          map[string]error
		khoaE, khoaI bool
		muonLoi      error
	}{
		{ten: "vang", giaTri: map[string]string{}},
		{ten: "5-va-19", giaTri: map[string]string{kE: "5", kI: "19"}, khoaE: true},
		{ten: "4-va-20", giaTri: map[string]string{kE: "4", kI: "20"}, khoaI: true},
		{ten: "hex-ca-hai", giaTri: map[string]string{kE: "0x14", kI: "0x14"}, khoaE: true, khoaI: true},
		{ten: "rong-va-nbsp", giaTri: map[string]string{kE: "", kI: "\xc2\xa020"}, khoaI: true},
		{ten: "la", giaTri: map[string]string{kE: "abc", kI: "1e3"}},
		{ten: "loi-email", giaTri: map[string]string{kE: "5", kI: "20"}, loi: map[string]error{kE: errA}, muonLoi: errA},
		{ten: "loi-ip", giaTri: map[string]string{kE: "5", kI: "20"}, loi: map[string]error{kI: errB}, muonLoi: errB},
		{ten: "loi-ca-hai", loi: map[string]error{kE: errA, kI: errB}, muonLoi: errA},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			rdb, g := moiRedisDem(t, ca.giaTri, ca.loi)
			s := &service{rdb: rdb}
			khoaE, khoaI, err := s.docDem(context.Background(), kE, kI)
			if !errors.Is(err, ca.muonLoi) || (ca.muonLoi == nil && err != nil) {
				t.Errorf("lỗi %v, muốn %v", err, ca.muonLoi)
			}
			if ca.muonLoi == nil && (khoaE != ca.khoaE || khoaI != ca.khoaI) {
				t.Errorf("khoá (%v, %v), muốn (%v, %v)", khoaE, khoaI, ca.khoaE, ca.khoaI)
			}
			if got, muon := g.lay(), []string{"roi get " + kE, "roi get " + kI}; !slices.Equal(got, muon) {
				t.Errorf("vết %q, muốn %q", got, muon)
			}
		})
	}
}

// keyDemThu: hai key của một request thử và key email của người khác.
func keyDemThu() (kE, kI, kKhac string) {
	return redis.Keys.LoginAttemptsEmail("dem@dem.test"), redis.Keys.LoginAttemptsIP("10.123.0.1"),
		redis.Keys.LoginAttemptsEmail("khac@dem.test")
}

// kiemTTLDem: TTL của key nằm trong (duoi, tren] giây.
func kiemTTLDem(t *testing.T, rdb *goredis.Client, key string, duoi, tren time.Duration) {
	t.Helper()
	ttl, err := rdb.TTL(context.Background(), key).Result()
	if err != nil || ttl <= duoi || ttl > tren {
		t.Errorf("TTL %s = %v (%v), muốn trong (%v, %v]", key, ttl, err, duoi, tren)
	}
}

func kiemGiaTriDem(t *testing.T, rdb *goredis.Client, key, muon string) {
	t.Helper()
	if v, err := rdb.Get(context.Background(), key).Result(); err != nil || v != muon {
		t.Errorf("GET %s = %q (%v), muốn %q", key, v, err, muon)
	}
}

func kiemVetDem(t *testing.T, vet *testredis.Vet, muon [][]string) {
	t.Helper()
	if got := vet.Lay(); !reflect.DeepEqual(got, muon) {
		t.Errorf("vết %q,\nmuốn %q", got, muon)
	}
}

// tangDem (auth.service.ts:126-133, spec SP2 §4.3 khối LOGIN SAI, §6.2): INCR
// email; = 1 ⇒ EXPIRE email 900; INCR ip; = 1 ⇒ EXPIRE ip 3600 — bốn lệnh rời
// theo thứ tự, số giây dạng chuỗi. INCR ≠ 1 (sai-dem-4: 4 ⇒ 5) ⇒ không EXPIRE,
// giữ TTL cũ; INCR = 1 trên key "0" vẫn EXPIRE (Nest chỉ so emailCount === 1).
func TestTangDem_VetVaTTL(t *testing.T) {
	rdb := testredis.DB15(t)
	vet := testredis.GhiVet(rdb)
	s := &service{rdb: rdb}
	ctx := context.Background()
	kE, kI, _ := keyDemThu()

	vet.Xoa()
	if err := s.tangDem(ctx, kE, kI); err != nil {
		t.Fatal(err)
	}
	kiemVetDem(t, vet, [][]string{{"INCR", kE}, {"EXPIRE", kE, "900"}, {"INCR", kI}, {"EXPIRE", kI, "3600"}})
	kiemGiaTriDem(t, rdb, kE, "1")
	kiemGiaTriDem(t, rdb, kI, "1")
	kiemTTLDem(t, rdb, kE, 890*time.Second, 900*time.Second)
	kiemTTLDem(t, rdb, kI, 3590*time.Second, 3600*time.Second)

	if err := rdb.Set(ctx, kE, "4", 100*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Set(ctx, kI, "7", 50*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	if err := s.tangDem(ctx, kE, kI); err != nil {
		t.Fatal(err)
	}
	kiemVetDem(t, vet, [][]string{{"INCR", kE}, {"INCR", kI}})
	kiemGiaTriDem(t, rdb, kE, "5")
	kiemGiaTriDem(t, rdb, kI, "8")
	kiemTTLDem(t, rdb, kE, 90*time.Second, 100*time.Second)
	kiemTTLDem(t, rdb, kI, 40*time.Second, 50*time.Second)

	if err := rdb.Set(ctx, kE, "0", 100*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	if err := s.tangDem(ctx, kE, kI); err != nil {
		t.Fatal(err)
	}
	kiemVetDem(t, vet, [][]string{{"INCR", kE}, {"EXPIRE", kE, "900"}, {"INCR", kI}})
	kiemTTLDem(t, rdb, kE, 890*time.Second, 900*time.Second)
}

// hookExpireLoiDem: EXPIRE trả lỗi mà không gửi (Redis lỗi giữa INCR và
// EXPIRE); lệnh khác đi tiếp.
type hookExpireLoiDem struct{ loi error }

func (h hookExpireLoiDem) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h hookExpireLoiDem) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if strings.EqualFold(fmt.Sprint(cmd.Args()[0]), "expire") {
			cmd.SetErr(h.loi)
			return h.loi
		}
		return next(ctx, cmd)
	}
}

func (h hookExpireLoiDem) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

// NB-042 (port nguyên): INCR rồi EXPIRE không nguyên tử. EXPIRE lỗi ⇒ tangDem
// trả lỗi ngay (500), key email đã tăng mà KHÔNG có TTL (sống mãi), không INCR
// ip.
func TestTangDem_ExpireLoi_KeyKhongTTL(t *testing.T) {
	rdb := testredis.DB15(t)
	vet := testredis.GhiVet(rdb)
	loi := errors.New("thử: Redis lỗi giữa INCR và EXPIRE")
	rdb.AddHook(hookExpireLoiDem{loi: loi})
	s := &service{rdb: rdb}
	ctx := context.Background()
	kE, kI, _ := keyDemThu()

	vet.Xoa()
	if err := s.tangDem(ctx, kE, kI); !errors.Is(err, loi) {
		t.Fatalf("tangDem lỗi %v, muốn %v", err, loi)
	}
	kiemVetDem(t, vet, [][]string{{"INCR", kE}, {"EXPIRE", kE, "900"}})
	kiemGiaTriDem(t, rdb, kE, "1")
	if ttl, err := rdb.TTL(ctx, kE).Result(); err != nil || ttl != -1 {
		t.Errorf("TTL %s = %v (%v), muốn -1 (không TTL)", kE, ttl, err)
	}
	if n, err := rdb.Exists(ctx, kI).Result(); err != nil || n != 0 {
		t.Errorf("EXISTS %s = %d (%v), muốn 0", kI, n, err)
	}
}

// INCR trên giá trị không phải số nguyên (dem-la: email = "abc") ⇒ lỗi Redis
// ⇒ trả ngay (500, không audit ở Task 7): không EXPIRE, không INCR ip, key giữ
// nguyên. Lỗi ở key ip thì key email đã tăng (và có TTL) như Nest.
func TestTangDem_IncrGiaTriLa_Loi(t *testing.T) {
	rdb := testredis.DB15(t)
	vet := testredis.GhiVet(rdb)
	s := &service{rdb: rdb}
	ctx := context.Background()
	kE, kI, _ := keyDemThu()

	if err := rdb.Set(ctx, kE, "abc", 0).Err(); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	err := s.tangDem(ctx, kE, kI)
	if err == nil || !strings.Contains(err.Error(), "not an integer") {
		t.Fatalf("tangDem trên \"abc\": lỗi %v, muốn lỗi Redis \"not an integer\"", err)
	}
	kiemVetDem(t, vet, [][]string{{"INCR", kE}})
	kiemGiaTriDem(t, rdb, kE, "abc")
	if n, err := rdb.Exists(ctx, kI).Result(); err != nil || n != 0 {
		t.Errorf("EXISTS %s = %d (%v), muốn 0", kI, n, err)
	}

	if err := rdb.Del(ctx, kE).Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Set(ctx, kI, "abc", 0).Err(); err != nil {
		t.Fatal(err)
	}
	vet.Xoa()
	if err := s.tangDem(ctx, kE, kI); err == nil || !strings.Contains(err.Error(), "not an integer") {
		t.Fatalf("tangDem với ip \"abc\": lỗi %v, muốn lỗi Redis \"not an integer\"", err)
	}
	kiemVetDem(t, vet, [][]string{{"INCR", kE}, {"EXPIRE", kE, "900"}, {"INCR", kI}})
	kiemGiaTriDem(t, rdb, kE, "1")
	kiemTTLDem(t, rdb, kE, 890*time.Second, 900*time.Second)
}

// xoaDem (auth.service.ts:112): MỘT lệnh DEL hai key của request này, theo
// thứ tự email rồi ip; key của người khác giữ nguyên; key vắng không lỗi.
func TestXoaDem_MotLenhDEL(t *testing.T) {
	rdb := testredis.DB15(t)
	vet := testredis.GhiVet(rdb)
	s := &service{rdb: rdb}
	ctx := context.Background()
	kE, kI, kKhac := keyDemThu()

	for k, v := range map[string]string{kE: "3", kI: "7", kKhac: "4"} {
		if err := rdb.Set(ctx, k, v, 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
	vet.Xoa()
	if err := s.xoaDem(ctx, kE, kI); err != nil {
		t.Fatal(err)
	}
	kiemVetDem(t, vet, [][]string{{"DEL", kE, kI}})
	if n, err := rdb.Exists(ctx, kE, kI).Result(); err != nil || n != 0 {
		t.Errorf("EXISTS hai key = %d (%v), muốn 0", n, err)
	}
	kiemGiaTriDem(t, rdb, kKhac, "4")

	vet.Xoa()
	if err := s.xoaDem(ctx, kE, kI); err != nil {
		t.Fatalf("DEL key vắng: %v", err)
	}
	kiemVetDem(t, vet, [][]string{{"DEL", kE, kI}})
}
