package auth

// Race NB-031 — hai refresh đồng thời cùng cookie (spec SP2 §5.4 "Hai refresh
// đồng thời", §10.1 "vết race NB-031"; KS2 PT-C3, DN-C3; hợp đồng 2a §2
// "Task 12", §3 lệch 2: đặt ở iam/auth vì xen kẽ trải qua cả luồng dịch vụ
// GETDEL → SQL → audit → PhatHanh).
//
// Unit (-short, không hạ tầng): hai service.LamMoi THẬT — authn.BoPhien và
// rbac.Module THẬT — trên MỘT *goredis.Client có hook giữ MỌI lệnh tới lượt và
// trả lời từ một Redis giả trong bộ nhớ (không mạng); kho user và audit giả.
// Luồng của lệnh đi trong ctx. Thứ tự xen kẽ đọc từ oracle
// testdata/dua-nb031.jsonl — output của `scripts/probe/p-auth-offline.mjs
// --dua` (AuthService.refreshTokens THẬT của dist Nest trên Redis DB 15 và
// database test): đoạn "L:n" cho luồng L chạy n lệnh ("*": tới khi xong), rồi
// chờ L dừng ở lệnh kế (hay xong) — nên SQL, audit giữa hai lệnh rơi đúng chỗ
// ở cả hai phía. Mỗi ca so: kết quả hai luồng (201 kèm token theo sha256, hay
// 401 + msg), vết lệnh (luồng, lệnh sau ChuanVet, giá trị trả), thứ tự và cột
// audit, Redis sau (SoDump, TTL ±3 s), và Verifier THẬT trên access token của
// bên thắng. Bốn nhánh (a)–(d) của PT-C3 (bảy lớp của DN-C3) đều phải có ca.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/iam/rbac"
	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

const fileOracleDua = "testdata/dua-nb031.jsonl"

// caDua là một dòng của oracle (một lần chạy --dua).
type caDua struct {
	Ten         string   `json:"ten"`
	Nhanh       string   `json:"nhanh"`
	XenKe       []string `json:"xenKe"`
	DongHoLogin int64    `json:"dongHoLogin"`
	DongHo      int64    `json:"dongHo"`
	Cookie      struct {
		Header  string `json:"header"`
		Payload string `json:"payload"`
		Sha256  string `json:"sha256"`
	} `json:"cookie"`
	Nguon map[string]struct {
		IP            string `json:"ip"`
		UserAgent     string `json:"userAgent"`
		CorrelationID string `json:"correlationId"`
	} `json:"nguon"`
	RedisTruoc []authdiff.KhoaRedis `json:"redisTruoc"`
	KetQua     map[string]any       `json:"ketQua"`
	Vet        []lenhDua            `json:"vet"`
	Audit      []any                `json:"audit"`
	RedisSau   []authdiff.KhoaRedis `json:"redisSau"`
	Sau        *struct {
		AccessThang string `json:"accessThang"`
	} `json:"sau"`
}

// lenhDua là một lệnh trong vết: luồng gửi, lệnh (tên + tham số), giá trị trả
// (JSON: chuỗi, null, số, mảng chuỗi).
type lenhDua struct {
	Luong string   `json:"luong"`
	Lenh  []string `json:"lenh"`
	TraVe any      `json:"traVe"`
}

// docOracleDua đọc testdata/dua-nb031.jsonl: dòng đầu là header "_dau" (hợp
// đồng 2a "Cách viết phần plan": sinh từ Node, script p-auth-offline.mjs), mỗi
// dòng sau là một ca, đọc strict.
func docOracleDua(t *testing.T) []caDua {
	t.Helper()
	f, err := os.Open(fileOracleDua)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<24)
	if !sc.Scan() {
		t.Fatalf("%s rỗng", fileOracleDua)
	}
	var dau struct {
		Dau struct {
			Node, Script, GhiChu string
		} `json:"_dau"`
	}
	if err := json.Unmarshal(sc.Bytes(), &dau); err != nil || dau.Dau.Node != "v24.15.0" ||
		dau.Dau.Script != "scripts/probe/p-auth-offline.mjs" || dau.Dau.GhiChu != "Sinh từ Node — KHÔNG sửa tay" {
		t.Fatalf("%s: dòng đầu không phải header _dau của p-auth-offline.mjs (Node v24.15.0): %s", fileOracleDua, sc.Bytes())
	}
	var ra []caDua
	for sc.Scan() {
		var ca caDua
		dec := json.NewDecoder(strings.NewReader(sc.Text()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&ca); err != nil {
			t.Fatalf("%s dòng %d: %v", fileOracleDua, len(ra)+2, err)
		}
		ra = append(ra, ca)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ra
}

// muonNhanh: hệ quả của mỗi nhánh PT-C3 mà oracle phải thể hiện (khoá cả việc
// sinh lại oracle): (a), (b) phiên ma — phiên còn + blocklist, access của bên
// thắng nhận "Token / Phiên…"; (a) createdAt về lúc đua, (b) giữ createdAt của
// login; (c) phiên mất mà refresh_token (hash bên thắng) còn; (d) thu hồi sạch.
var muonNhanh = map[string]struct {
	phienCon, refreshCon, giuCreatedAt bool
	sau                                string
}{
	"a": {phienCon: true, refreshCon: true, sau: "401 Token / Phiên đăng nhập đã bị thu hồi"},
	"b": {phienCon: true, refreshCon: true, giuCreatedAt: true, sau: "401 Token / Phiên đăng nhập đã bị thu hồi"},
	"c": {refreshCon: true, sau: "401 Phiên đăng nhập đã bị thu hồi"},
	"d": {sau: "401 Phiên đăng nhập đã bị thu hồi"},
}

// caDuaChot: ĐÚNG 8 ca (tên, xen kẽ) của oracle lúc chốt lát 2a, đúng thứ tự.
// Oracle bị cắt, thêm ca hay đổi lịch xen kẽ ⇒ đỏ (sinh lại oracle thì sửa
// bảng này cùng lúc).
var caDuaChot = []struct {
	ten   string
	xenKe []string
}{
	{"a-reset-zset-co", []string{"A:2", "B:*", "A:*"}},
	{"a-reset-zset-khong", []string{"A:2", "B:3", "A:4", "B:*", "A:*"}},
	{"b-giu-zset-co", []string{"A:3", "B:*", "A:*"}},
	{"b-giu-zset-khong", []string{"A:3", "B:3", "A:3", "B:*", "A:*"}},
	{"c-mat-phien-zset-co", []string{"A:4", "B:*", "A:*"}},
	{"c-mat-phien-zset-khong", []string{"A:5", "B:*", "A:*"}},
	{"d-thu-hoi-sach", []string{"A:6", "B:*", "A:*"}},
	{"d-tuan-tu", []string{"A:*", "B:*"}},
}

func TestDua_NB031_KhopOracle(t *testing.T) {
	cacCa := docOracleDua(t)
	if len(cacCa) != len(caDuaChot) {
		t.Errorf("oracle có %d ca, muốn đúng %d", len(cacCa), len(caDuaChot))
	}
	for i, c := range caDuaChot {
		if i >= len(cacCa) || cacCa[i].Ten != c.ten || !slices.Equal(cacCa[i].XenKe, c.xenKe) {
			var got any = "vắng"
			if i < len(cacCa) {
				got = fmt.Sprintf("%s %q", cacCa[i].Ten, cacCa[i].XenKe)
			}
			t.Errorf("ca %d của oracle = %v, muốn %s %q", i, got, c.ten, c.xenKe)
		}
	}
	co := map[string]int{}
	for _, ca := range cacCa {
		co[ca.Nhanh]++
	}
	for _, n := range slices.Sorted(maps.Keys(muonNhanh)) {
		if co[n] == 0 {
			t.Errorf("oracle không có ca nào của nhánh (%s) PT-C3", n)
		}
	}
	for _, ca := range cacCa {
		t.Run(ca.Ten, func(t *testing.T) { chayCaDua(t, ca) })
	}
}

// ── Redis giả có lập lịch ───────────────────────────────────────────────────

// khoaLuong: khoá ctx mang tên luồng ("A", "B") của lệnh. Lệnh không có luồng
// (Verifier sau khi đua) chạy ngay.
type khoaLuong struct{}

type lenhCho struct {
	luong string
	cmd   goredis.Cmder
	xong  chan error
}

// redisDua là Redis giả trong bộ nhớ (string, set, zset, hash, TTL theo ms
// không đếm lùi) cộng hook: lệnh có luồng gửi vào yeuCau và chờ bộ lập lịch.
type redisDua struct {
	mu     sync.Mutex
	chuoi  map[string]string
	tap    map[string][]string
	zset   map[string]map[string]float64
	bam    map[string][][2]string
	han    map[string]int64
	yeuCau chan *lenhCho
}

func moiRedisDua(t *testing.T, truoc []authdiff.KhoaRedis) (*redisDua, *goredis.Client) {
	t.Helper()
	r := &redisDua{chuoi: map[string]string{}, tap: map[string][]string{}, zset: map[string]map[string]float64{},
		bam: map[string][][2]string{}, han: map[string]int64{}, yeuCau: make(chan *lenhCho)}
	for _, k := range truoc {
		if err := r.nap(k); err != nil {
			t.Fatalf("nạp redisTruoc %s: %v", k.Key, err)
		}
	}
	// Cổng 9 (discard): hook không gọi tiếp nên không lệnh nào ra mạng.
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	rdb.AddHook(r)
	t.Cleanup(func() { _ = rdb.Close() })
	return r, rdb
}

func (r *redisDua) nap(k authdiff.KhoaRedis) error {
	raw, err := json.Marshal(k.GiaTri)
	if err != nil {
		return err
	}
	switch k.Kieu {
	case "string":
		var s string
		err = json.Unmarshal(raw, &s)
		r.chuoi[k.Key] = s
	case "set":
		var ds []string
		err = json.Unmarshal(raw, &ds)
		r.tap[k.Key] = ds
	case "zset":
		var ds [][2]any
		err = json.Unmarshal(raw, &ds)
		r.zset[k.Key] = map[string]float64{}
		for _, d := range ds {
			m, ok1 := d[0].(string)
			s, ok2 := d[1].(float64)
			if !ok1 || !ok2 {
				return fmt.Errorf("phần tử zset %v", d)
			}
			r.zset[k.Key][m] = s
		}
	case "hash":
		var ds [][2]string
		err = json.Unmarshal(raw, &ds)
		r.bam[k.Key] = ds
	default:
		return fmt.Errorf("kiểu %q", k.Kieu)
	}
	if k.TTLMs >= 0 {
		r.han[k.Key] = k.TTLMs
	}
	return err
}

func (r *redisDua) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (r *redisDua) ProcessHook(goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		luong, _ := ctx.Value(khoaLuong{}).(string)
		if luong == "" {
			r.mu.Lock()
			defer r.mu.Unlock()
			_, err := r.chay(cmd)
			return err
		}
		c := &lenhCho{luong: luong, cmd: cmd, xong: make(chan error, 1)}
		r.yeuCau <- c
		return <-c.xong
	}
}

func (r *redisDua) ProcessPipelineHook(goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(_ context.Context, cmds []goredis.Cmder) error {
		err := errors.New("redisDua: không có pipeline/MULTI nào trong refresh")
		for _, c := range cmds {
			c.SetErr(err)
		}
		return err
	}
}

func (r *redisDua) xoaKhoa(k string) bool {
	_, c1 := r.chuoi[k]
	_, c2 := r.tap[k]
	_, c3 := r.zset[k]
	_, c4 := r.bam[k]
	delete(r.chuoi, k)
	delete(r.tap, k)
	delete(r.zset, k)
	delete(r.bam, k)
	delete(r.han, k)
	return c1 || c2 || c3 || c4
}

// chay thi hành một lệnh trên dữ liệu (gọi khi giữ mu), đặt kết quả vào cmd và
// trả giá trị ở dạng JSON của vết.
func (r *redisDua) chay(cmd goredis.Cmder) (any, error) {
	a := argsChuoi(cmd)
	ten := strings.ToLower(a[0])
	var tra any
	var err error
	switch {
	case (ten == "get" || ten == "getdel") && len(a) == 2:
		v, co := r.chuoi[a[1]]
		if ten == "getdel" {
			r.xoaKhoa(a[1])
		}
		if !co {
			err = goredis.Nil
		} else {
			tra = v
		}
	case ten == "set" && (len(a) == 3 || len(a) == 5 && strings.EqualFold(a[3], "EX")):
		r.xoaKhoa(a[1])
		r.chuoi[a[1]] = a[2]
		if len(a) == 5 {
			giay, e := strconv.ParseInt(a[4], 10, 64)
			if e != nil || giay <= 0 {
				err = errors.New("ERR invalid expire time in 'set' command")
				break
			}
			r.han[a[1]] = giay * 1000
		}
		tra = "OK"
	case ten == "del":
		n := int64(0)
		for _, k := range a[1:] {
			if r.xoaKhoa(k) {
				n++
			}
		}
		tra = n
	case ten == "zadd" && len(a) == 4:
		diem, e := strconv.ParseFloat(a[2], 64)
		if e != nil {
			err = e
			break
		}
		if r.zset[a[1]] == nil {
			r.zset[a[1]] = map[string]float64{}
		}
		_, cu := r.zset[a[1]][a[3]]
		r.zset[a[1]][a[3]] = diem
		tra = int64(1)
		if cu {
			tra = int64(0)
		}
	case ten == "zrem" && len(a) == 3:
		tra = int64(0)
		if z := r.zset[a[1]]; z != nil {
			if _, co := z[a[2]]; co {
				delete(z, a[2])
				tra = int64(1)
			}
			if len(z) == 0 {
				r.xoaKhoa(a[1])
			}
		}
	case ten == "zcard" && len(a) == 2:
		tra = int64(len(r.zset[a[1]]))
	case ten == "zrange" && len(a) == 4:
		ds := r.zsetTheoDiem(a[1])
		dau, _ := strconv.Atoi(a[2])
		cuoi, _ := strconv.Atoi(a[3])
		if dau < 0 {
			dau += len(ds)
		}
		if cuoi < 0 {
			cuoi += len(ds)
		}
		ra := []string{}
		for i := max(dau, 0); i <= cuoi && i < len(ds); i++ {
			ra = append(ra, ds[i])
		}
		tra = ra
	case ten == "smembers" && len(a) == 2:
		tra = slices.Clone(r.tap[a[1]])
		if tra.([]string) == nil {
			tra = []string{}
		}
	default:
		err = fmt.Errorf("redisDua: lệnh chưa hỗ trợ %q", a)
	}
	if err != nil {
		cmd.SetErr(err)
		if errors.Is(err, goredis.Nil) {
			return nil, err
		}
		return map[string]any{"loi": err.Error()}, err
	}
	switch c := cmd.(type) {
	case *goredis.StringCmd:
		c.SetVal(tra.(string))
	case *goredis.IntCmd:
		c.SetVal(tra.(int64))
	case *goredis.StringSliceCmd:
		c.SetVal(tra.([]string))
	case *goredis.Cmd:
		c.SetVal(tra)
	default:
		err = fmt.Errorf("redisDua: kiểu lệnh chưa hỗ trợ %T", cmd)
		cmd.SetErr(err)
	}
	return tra, err
}

// zsetTheoDiem: thành viên theo điểm tăng dần, cùng điểm thì theo thứ tự byte.
func (r *redisDua) zsetTheoDiem(k string) []string {
	z := r.zset[k]
	ds := slices.Collect(maps.Keys(z))
	sort.Slice(ds, func(i, j int) bool {
		if z[ds[i]] != z[ds[j]] {
			return z[ds[i]] < z[ds[j]]
		}
		return ds[i] < ds[j]
	})
	return ds
}

// dump: mọi key theo dạng authdiff.KhoaRedis, sắp theo key.
func (r *redisDua) dump() []authdiff.KhoaRedis {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ra []authdiff.KhoaRedis
	them := func(k, kieu string, gt any) {
		ttl, co := r.han[k]
		if !co {
			ttl = -1
		}
		ra = append(ra, authdiff.KhoaRedis{Key: k, Kieu: kieu, GiaTri: gt, TTLMs: ttl})
	}
	for k, v := range r.chuoi {
		them(k, "string", v)
	}
	for k, v := range r.tap {
		them(k, "set", slices.Clone(v))
	}
	for k := range r.zset {
		var doi [][]any
		for _, m := range r.zsetTheoDiem(k) {
			doi = append(doi, []any{m, r.zset[k][m]})
		}
		them(k, "zset", doi)
	}
	for k, v := range r.bam {
		var doi [][]any
		for _, f := range v {
			doi = append(doi, []any{f[0], f[1]})
		}
		them(k, "hash", doi)
	}
	slices.SortFunc(ra, func(a, b authdiff.KhoaRedis) int { return strings.Compare(a.Key, b.Key) })
	return ra
}

// argsChuoi: tham số của lệnh dạng chuỗi như go-redis ghi lên dây (số thực
// dạng 'f' ngắn nhất).
func argsChuoi(cmd goredis.Cmder) []string {
	ra := make([]string, len(cmd.Args()))
	for i, a := range cmd.Args() {
		switch x := a.(type) {
		case float64:
			ra[i] = strconv.FormatFloat(x, 'f', -1, 64)
		default:
			ra[i] = fmt.Sprint(x)
		}
	}
	return ra
}

var mauDoan = regexp.MustCompile(`^([AB]):(\*|[1-9][0-9]*)$`)

// lapLich đi qua xenKe như bộ lập lịch của p-auth-offline.mjs --dua: đoạn
// "L:n" thi hành n lệnh của L (mỗi lệnh xong mới cho L chạy tiếp), rồi chờ L
// dừng ở lệnh kế hay xong. Trả vết theo thứ tự thi hành.
func (r *redisDua) lapLich(t *testing.T, xenKe []string, ketThuc <-chan string) []lenhDua {
	t.Helper()
	cho := map[string]*lenhCho{}
	xong := map[string]bool{}
	nhan := func() {
		select {
		case c := <-r.yeuCau:
			if cho[c.luong] != nil {
				t.Fatalf("luồng %s gửi hai lệnh cùng lúc", c.luong)
			}
			cho[c.luong] = c
		case l := <-ketThuc:
			xong[l] = true
		case <-time.After(10 * time.Second):
			t.Fatalf("lập lịch: chờ quá 10 s (đang chờ lệnh: %v, xong: %v)", slices.Sorted(maps.Keys(cho)), xong)
		}
	}
	doi := func(l string) {
		for cho[l] == nil && !xong[l] {
			nhan()
		}
	}
	var vet []lenhDua
	for _, doan := range xenKe {
		m := mauDoan.FindStringSubmatch(doan)
		if m == nil {
			t.Fatalf("xenKe: đoạn %q không dạng A:n, B:n, A:*, B:*", doan)
		}
		l, n := m[1], -1
		if m[2] != "*" {
			n, _ = strconv.Atoi(m[2])
		}
		for da := 0; n < 0 || da < n; da++ {
			doi(l)
			if xong[l] {
				break
			}
			c := cho[l]
			delete(cho, l)
			r.mu.Lock()
			tra, err := r.chay(c.cmd)
			r.mu.Unlock()
			vet = append(vet, lenhDua{Luong: l, Lenh: argsChuoi(c.cmd), TraVe: tra})
			c.xong <- err
		}
		doi(l)
	}
	if !xong["A"] || !xong["B"] {
		t.Fatalf("xenKe %q hết mà luồng chưa xong (xong: %v)", xenKe, xong)
	}
	return vet
}

// ── Audit giả có luồng ──────────────────────────────────────────────────────

type auditDua struct {
	mu   sync.Mutex
	dong []map[string]any
}

// Ghi: một dòng theo dạng dongAuditGoi của p-auth-offline.mjs (cột mà
// AuditService.log đưa vào prisma.auditLog.create), kèm luồng của ctx.
func (a *auditDua) Ghi(ctx context.Context, m audit.Muc) {
	var nv any
	if m.NewValue != nil {
		_ = json.Unmarshal(m.NewValue, &nv)
	}
	luong, _ := ctx.Value(khoaLuong{}).(string)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dong = append(a.dong, map[string]any{"luong": luong, "action": m.Action, "userId": m.UserID,
		"entityType": m.EntityType, "entityId": m.EntityID, "newValue": nv, "ipAddress": m.Nguon.IP,
		"userAgent": m.Nguon.UserAgent, "correlationId": m.Nguon.CorrelationID})
}

// ── Một ca ──────────────────────────────────────────────────────────────────

func chayCaDua(t *testing.T, ca caDua) {
	// Cookie R0: dựng lại từ header/payload của oracle bằng oracle ký độc lập
	// (testauth.KyTho, secret CI) và kiểm trùng sha256 Nest đã dùng.
	cookie, err := testauth.KyTho("HS256", secretRefreshThu, []byte(ca.Cookie.Header), []byte(ca.Cookie.Payload))
	if err != nil {
		t.Fatal(err)
	}
	if bam := bamHexDua(cookie); bam != ca.Cookie.Sha256 {
		t.Fatalf("cookie dựng lại có sha256 %s, oracle ghi %s", bam, ca.Cookie.Sha256)
	}
	var pl struct{ Sub, Sid string }
	if err := json.Unmarshal([]byte(ca.Cookie.Payload), &pl); err != nil {
		t.Fatal(err)
	}
	r, rdb := moiRedisDua(t, ca.RedisTruoc)
	var phien struct{ Role string }
	if err := json.Unmarshal([]byte(r.chuoi["session:"+pl.Sid]), &phien); err != nil || phien.Role == "" {
		t.Fatalf("redisTruoc không có session:%s đọc được role: %v", pl.Sid, err)
	}
	moc := time.UnixMilli(ca.DongHo).UTC()
	now := func() time.Time { return moc }
	cfg := &config.Config{Env: "test", JWTSecret: secretAccessThu, JWTRefreshSecret: secretRefreshThu}
	lg := slog.New(slog.DiscardHandler)
	ad := &auditDua{}
	svc := &service{phien: authn.NewBoPhien(rdb, cfg, now, nil),
		kho: &khoGia{u: authn.NguoiDung{ID: pl.Sub, Role: phien.Role}, co: true}, audit: ad,
		quyen: rbac.New(rbac.Deps{Redis: rdb, Logger: lg}), secretRefresh: secretRefreshThu, now: now, log: lg}

	ketThuc := make(chan string, 2)
	var mu sync.Mutex
	ketQua := map[string]any{}
	accessThang := ""
	for _, l := range []string{"A", "B"} {
		ng := ca.Nguon[l]
		go func() {
			ctx := context.WithValue(context.Background(), khoaLuong{}, l)
			kq, err := svc.LamMoi(ctx, cookie, audit.Nguon{IP: ng.IP, UserAgent: ng.UserAgent, CorrelationID: ng.CorrelationID})
			mu.Lock()
			if err == nil {
				ketQua[l] = map[string]any{"status": float64(201), "data": authdiff.BieuDienJWT(map[string]any{
					"accessToken": kq.Access, "refreshToken": kq.Refresh, "permissions": dsAny(kq.Permissions)})}
				accessThang = kq.Access
			} else {
				st, msg := httpx.StatusFor(err)
				ketQua[l] = map[string]any{"status": float64(st), "msg": msg}
			}
			mu.Unlock()
			ketThuc <- l
		}()
	}
	vet := r.lapLich(t, ca.XenKe, ketThuc)

	mu.Lock()
	defer mu.Unlock()
	for _, l := range []string{"A", "B"} {
		if !reflect.DeepEqual(ketQua[l], ca.KetQua[l]) {
			t.Errorf("kết quả luồng %s:\n  Go:     %s\n  oracle: %s", l, jsonDua(ketQua[l]), jsonDua(ca.KetQua[l]))
		}
	}
	soVetDua(t, ca.Vet, vet)
	if g := jsonVaLai(ad.dong); !reflect.DeepEqual(g, jsonVaLai(ca.Audit)) {
		t.Errorf("audit (thứ tự gọi):\n  Go:     %s\n  oracle: %s", jsonDua(g), jsonDua(ca.Audit))
	}
	sau := r.dump()
	for _, l := range authdiff.SoDump(ca.RedisSau, sau, 3*time.Second) {
		t.Errorf("redisSau: %s", l)
	}
	if ca.Sau == nil || accessThang == "" {
		t.Fatalf("không có bên thắng (oracle sau = %v)", ca.Sau)
	}
	if g := verifierSau(cfg, rdb, now, accessThang); g != ca.Sau.AccessThang {
		t.Errorf("Verifier trên access của bên thắng: Go %q, oracle (JwtAuthGuard) %q", g, ca.Sau.AccessThang)
	}
	kiemNhanh(t, ca, pl.Sid)
}

// verifierSau: authn.Verifier THẬT (ctx không có luồng ⇒ lệnh chạy ngay) trên
// Bearer tok: "qua" hay "<status> <msg>".
func verifierSau(cfg *config.Config, rdb *goredis.Client, now func() time.Time, tok string) string {
	qua := false
	h := authn.NewVerifier(cfg, rdb, now).Middleware()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { qua = true }))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if qua {
		return "qua"
	}
	var env struct{ Msg string }
	_ = json.NewDecoder(io.LimitReader(w.Body, 1<<16)).Decode(&env)
	return fmt.Sprintf("%d %s", w.Code, env.Msg)
}

// soVetDua so vết theo từng lệnh: luồng, lệnh sau authdiff.ChuanVet (tên
// hoa, số theo giá trị), giá trị trả theo JSON.
func soVetDua(t *testing.T, oracle, goV []lenhDua) {
	t.Helper()
	lenh := func(v []lenhDua) [][]string {
		ra := make([][]string, len(v))
		for i, l := range v {
			ra[i] = l.Lenh
		}
		return authdiff.ChuanVet(ra)
	}
	ln, lg := lenh(oracle), lenh(goV)
	if len(ln) != len(oracle) || len(lg) != len(goV) {
		t.Fatalf("ChuanVet bỏ lệnh khỏi vết race (oracle %d→%d, Go %d→%d)", len(oracle), len(ln), len(goV), len(lg))
	}
	var b strings.Builder
	lech := false
	for i := range max(len(oracle), len(goV)) {
		var dn, dg string
		if i < len(oracle) {
			dn = oracle[i].Luong + ": " + strings.Join(ln[i], " ") + " ⇒ " + jsonDua(jsonVaLai(oracle[i].TraVe))
		}
		if i < len(goV) {
			dg = goV[i].Luong + ": " + strings.Join(lg[i], " ") + " ⇒ " + jsonDua(jsonVaLai(goV[i].TraVe))
		}
		dau := "  "
		if dn != dg {
			dau, lech = "≠ ", true
		}
		fmt.Fprintf(&b, "%s%2d oracle: %s\n%s   Go:     %s\n", dau, i, catDaiDua(dn), dau, catDaiDua(dg))
	}
	if lech {
		t.Errorf("vết lệnh Redis của hai luồng lệch:\n%s", b.String())
	}
}

// kiemNhanh: trạng thái cuối của Go khớp hệ quả của nhánh (muonNhanh).
func kiemNhanh(t *testing.T, ca caDua, sid string) {
	t.Helper()
	m, co := muonNhanh[ca.Nhanh]
	if !co {
		t.Fatalf("nhánh %q không thuộc (a)–(d)", ca.Nhanh)
	}
	var phien, refresh *authdiff.KhoaRedis
	for i, k := range ca.RedisSau {
		switch k.Key {
		case "session:" + sid:
			phien = &ca.RedisSau[i]
		case "refresh_token:" + sid:
			refresh = &ca.RedisSau[i]
		}
	}
	if (phien != nil) != m.phienCon || (refresh != nil) != m.refreshCon {
		t.Errorf("nhánh (%s): phiên còn %v, refresh_token còn %v; muốn %v, %v", ca.Nhanh, phien != nil, refresh != nil, m.phienCon, m.refreshCon)
	}
	if phien != nil {
		var p struct{ CreatedAt int64 }
		_ = json.Unmarshal([]byte(fmt.Sprint(phien.GiaTri)), &p)
		if giu := p.CreatedAt == ca.DongHoLogin; giu != m.giuCreatedAt {
			t.Errorf("nhánh (%s): createdAt %d, giữ mốc login %v, muốn %v", ca.Nhanh, p.CreatedAt, giu, m.giuCreatedAt)
		}
	}
	if ca.Sau.AccessThang != m.sau {
		t.Errorf("nhánh (%s): access của bên thắng %q, muốn %q", ca.Nhanh, ca.Sau.AccessThang, m.sau)
	}
}

func bamHexDua(s string) string {
	b := sha256.Sum256([]byte(s))
	return hex.EncodeToString(b[:])
}

func dsAny(ds []string) []any {
	ra := make([]any, len(ds))
	for i, s := range ds {
		ra[i] = s
	}
	return ra
}

// jsonVaLai: v qua JSON rồi về any (số là float64), để so có cấu trúc.
func jsonVaLai(v any) any {
	raw, _ := json.Marshal(v)
	var ra any
	_ = json.Unmarshal(raw, &ra)
	return ra
}

func jsonDua(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func catDaiDua(s string) string {
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
