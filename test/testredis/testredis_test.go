package testredis

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// ---- Đồ nghề của test ----

// khoaBan báo khoá file duong đang bị một fd khác giữ: mở fd MỚI rồi thử
// LOCK_EX|LOCK_NB. flock(2) gắn với open file description, nên fd mới của
// cùng tiến trình cũng bị chặn như tiến trình khác.
func khoaBan(t *testing.T, duong string) bool {
	t.Helper()
	f, err := os.OpenFile(duong, os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return false
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("thử khoá %s: %v", duong, err)
	}
	return true
}

// tbGia bọc một testing.TB thật: Name, Helper, Logf đi qua t thật; Fatal ghi
// lại rồi runtime.Goexit (như testing.T), Errorf ghi lại; Cleanup gom hàm để
// test tự chạy (donDep). Hàm cần thử phải chạy bằng chay (goroutine riêng).
type tbGia struct {
	testing.TB
	mu     sync.Mutex
	loi    []string
	cuoi   []func()
	daDung bool
}

func (g *tbGia) ghi(s string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loi = append(g.loi, s)
}
func (g *tbGia) dung(s string) {
	g.ghi(s)
	g.daDung = true
	runtime.Goexit()
}
func (g *tbGia) Fatal(a ...any)            { g.dung(fmt.Sprint(a...)) }
func (g *tbGia) Fatalf(f string, a ...any) { g.dung(fmt.Sprintf(f, a...)) }
func (g *tbGia) Skip(a ...any)             { g.dung("SKIP " + fmt.Sprint(a...)) }
func (g *tbGia) Errorf(f string, a ...any) { g.ghi(fmt.Sprintf(f, a...)) }
func (g *tbGia) Cleanup(f func())          { g.cuoi = append(g.cuoi, f) }

// chay chạy f(g) trong goroutine riêng (Fatal ⇒ runtime.Goexit); true khi f
// chạy hết mà không Fatal hay Skip.
func (g *tbGia) chay(f func(tb testing.TB)) bool {
	xong := make(chan struct{})
	go func() {
		defer close(xong)
		f(g)
	}()
	<-xong
	return !g.daDung
}
func (g *tbGia) donDep() {
	for i := len(g.cuoi) - 1; i >= 0; i-- {
		g.cuoi[i]()
	}
	g.cuoi = nil
}
func (g *tbGia) cacLoi() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.loi)
}

// redisGia là server RESP2 tối giản cho test -short (mẫu
// internal/platform/ratelimit/tokenbucket_test.go): chỉ nhận kết nối mở bằng
// HELLO … AUTH hay AUTH mang đúng token ngẫu nhiên của test, trả lỗi cho HELLO
// (go-redis lùi về RESP2 rồi gửi AUTH), không ghi lệnh bắt tay (HELLO, AUTH,
// SELECT, CLIENT SETINFO), ghi mọi lệnh khác kèm số thứ tự kết nối và trả lời
// theo tên lệnh. CLIENT INFO trả infoClient.
type redisGia struct {
	mu         sync.Mutex
	token      string
	lenh       [][]string
	ketNoi     []int
	infoClient string
}

func (g *redisGia) cacLenh() ([][]string, []int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.lenh), slices.Clone(g.ketNoi)
}

func moRedisGia(t *testing.T, infoClient string) (*redisGia, *goredis.Options) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	g := &redisGia{token: "redis-gia-" + hex.EncodeToString(b), infoClient: infoClient}
	var so int
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			so++
			go g.phucVu(c, so)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return g, &goredis.Options{Addr: ln.Addr().String(), Password: g.token, DB: soDB, MaxRetries: -1, DialTimeout: time.Second}
}

func (g *redisGia) phucVu(c net.Conn, so int) {
	defer c.Close()
	br := bufio.NewReader(c)
	daAuth, trongMulti := false, 0
	for {
		lenh, err := docLenhRESP(br)
		if err != nil {
			return
		}
		ten := strings.ToLower(lenh[0])
		if !daAuth {
			ok := (ten == "auth" && lenh[len(lenh)-1] == g.token) ||
				(ten == "hello" && len(lenh) >= 5 && strings.EqualFold(lenh[2], "auth") && lenh[4] == g.token)
			if !ok {
				return
			}
		}
		daAuth = true
		var tra string
		switch {
		case ten == "hello":
			tra = "-ERR unknown command 'HELLO'\r\n"
		case ten == "auth":
			tra = "+OK\r\n"
		case ten == "select", ten == "client" && len(lenh) > 1 && strings.EqualFold(lenh[1], "setinfo"):
			tra = "+OK\r\n"
		default:
			g.mu.Lock()
			g.lenh = append(g.lenh, lenh)
			g.ketNoi = append(g.ketNoi, so)
			g.mu.Unlock()
			switch {
			case ten == "multi":
				trongMulti, tra = 1, "+OK\r\n"
			case ten == "exec":
				tra = fmt.Sprintf("*%d\r\n%s", trongMulti-1, strings.Repeat(":1\r\n", trongMulti-1))
				trongMulti = 0
			case trongMulti > 0:
				trongMulti++
				tra = "+QUEUED\r\n"
			case ten == "client":
				tra = fmt.Sprintf("$%d\r\n%s\r\n", len(g.infoClient), g.infoClient)
			case ten == "get":
				tra = "$-1\r\n"
			case ten == "zcard", ten == "zadd", ten == "expire", ten == "zremrangebyscore", ten == "del", ten == "sadd":
				tra = ":1\r\n"
			default:
				tra = "+OK\r\n"
			}
		}
		if _, err := io.WriteString(c, tra); err != nil {
			return
		}
	}
}

// docLenhRESP đọc một lệnh dạng *N\r\n rồi N lần $len\r\n<byte>\r\n.
func docLenhRESP(br *bufio.Reader) ([]string, error) {
	dong, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(dong, "*") {
		return nil, fmt.Errorf("không phải mảng RESP: %q", dong)
	}
	n, err := strconv.Atoi(strings.TrimSpace(dong[1:]))
	if err != nil || n < 1 {
		return nil, fmt.Errorf("độ dài mảng hỏng: %q", dong)
	}
	out := make([]string, n)
	for i := range out {
		if dong, err = br.ReadString('\n'); err != nil {
			return nil, err
		}
		l, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(dong, "$")))
		if err != nil || l < 0 {
			return nil, fmt.Errorf("bulk string hỏng: %q", dong)
		}
		buf := make([]byte, l+2)
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, err
		}
		out[i] = string(buf[:l])
	}
	return out, nil
}

// vietHoaTen: bản sao của lenh với tên lệnh viết HOA (như Vet ghi).
func vietHoaTen(ds [][]string) [][]string {
	out := make([][]string, len(ds))
	for i, l := range ds {
		out[i] = append([]string{strings.ToUpper(l[0])}, l[1:]...)
	}
	return out
}

func inLenh(ds [][]string) string {
	var b strings.Builder
	for _, l := range ds {
		fmt.Fprintf(&b, "\n  %q", l)
	}
	return b.String()
}

// ---- Unit (-short) ----

// CLIENT INFO là chuỗi các trường "tên=giá trị" cách nhau bằng khoảng trắng;
// chỉ trường đúng bằng "db=15" mới tính.
func TestLaDB15(t *testing.T) {
	for _, tc := range []struct {
		info string
		muon bool
	}{
		{"id=7 addr=127.0.0.1:5000 laddr=127.0.0.1:6379 fd=8 name= age=0 idle=0 flags=N db=15 sub=0 psub=0", true},
		{"id=7 db=15\n", true},
		{"db=15", true},
		{"id=7 db=0 sub=0", false},
		{"id=7 db=150 sub=0", false},
		{"id=7 db=1 sub=0", false},
		{"id=7 xdb=15 sub=0", false},
		{"id=7 name=db=15 db=0", false},
		{"", false},
	} {
		if got := laDB15(tc.info); got != tc.muon {
			t.Errorf("laDB15(%q) = %v, muốn %v", tc.info, got, tc.muon)
		}
	}
}

// Env theo config (REDIS_HOST bắt buộc, REDIS_PORT vắng thì 6379,
// REDIS_PASSWORD), DB luôn 15 bất kể REDIS_DB; REDIS_DB = 15 (DB của môi
// trường trùng DB thử) thì từ chối.
func TestTuyChonTuEnv(t *testing.T) {
	for _, tc := range []struct {
		ten                  string
		host, port, pass, db string
		addr                 string
		loi                  string // chuỗi con của lỗi; "" = không lỗi
	}{
		{"đủ", "redis.local", "6380", "mk", "0", "redis.local:6380", ""},
		{"port vắng", "localhost", "", "", "", "localhost:6379", ""},
		{"REDIS_DB khác 15 bị bỏ qua", "localhost", "6379", "", "3", "localhost:6379", ""},
		{"thiếu host", "", "6379", "", "0", "", "REDIS_HOST chưa set"},
		{"REDIS_DB = 15", "localhost", "6379", "", "15", "", "REDIS_DB = 15"},
		{"REDIS_DB = 015", "localhost", "6379", "", "015", "", "REDIS_DB = 15"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			t.Setenv("REDIS_HOST", tc.host)
			t.Setenv("REDIS_PORT", tc.port)
			t.Setenv("REDIS_PASSWORD", tc.pass)
			t.Setenv("REDIS_DB", tc.db)
			opt, err := tuyChonTuEnv()
			if tc.loi != "" {
				if err == nil || !strings.Contains(err.Error(), tc.loi) {
					t.Fatalf("err = %v, muốn chứa %q", err, tc.loi)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if opt.Addr != tc.addr || opt.Password != tc.pass || opt.DB != 15 {
				t.Errorf("Addr=%q Password khớp=%v DB=%d; muốn %q, khớp, 15", opt.Addr, opt.Password == tc.pass, opt.DB, tc.addr)
			}
		})
	}
	if DuongDanKhoa() != filepath.Join(os.TempDir(), "flash-sale-golang-redis-db15.lock") {
		t.Errorf("DuongDanKhoa() = %q", DuongDanKhoa())
	}
}

// Hai test không lồng nhau (ở đây: hai test con anh em, mỗi bên một fd) loại
// trừ nhau: người sau chờ tới khi người đầu xong. Tên người sau bắt đầu bằng
// tên người đầu ("…/nguoi" và "…/nguoi-sau") mà vẫn không phải lồng: tổ tiên
// là tiền tố kèm "/".
func TestGiuKhoa_NguoiSauCho(t *testing.T) {
	duong := filepath.Join(t.TempDir(), "db15.lock")
	nha, daGiu := make(chan struct{}), make(chan struct{})
	go func() {
		t.Run("nguoi", func(t *testing.T) {
			giuKhoa(t, duong)
			close(daGiu)
			<-nha
		})
	}()
	<-daGiu
	xong := make(chan time.Duration)
	go func() {
		bd := time.Now()
		t.Run("nguoi-sau", func(t *testing.T) { giuKhoa(t, duong) })
		xong <- time.Since(bd)
	}()
	time.Sleep(300 * time.Millisecond)
	select {
	case <-xong:
		t.Fatal("người sau giữ được khoá khi người đầu chưa nhả")
	default:
	}
	close(nha)
	if cho := <-xong; cho < 300*time.Millisecond {
		t.Errorf("người sau chờ %v, muốn ≥ 300 ms", cho)
	}
	if khoaBan(t, duong) {
		t.Error("khoá còn bị giữ sau khi cả hai xong")
	}
}

// trongHan chạy f trong goroutine riêng; quá 5 s chưa xong thì Fatal: gọi
// lồng mà tự khoá thì flock chờ chính tiến trình này mãi.
func trongHan(t *testing.T, mo string, f func()) {
	t.Helper()
	xong := make(chan struct{})
	go func() {
		defer close(xong)
		f()
	}()
	select {
	case <-xong:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: chờ khoá mà chính test hay test cha đang giữ — gọi lồng tự khoá", mo)
	}
}

// Gọi lồng (test cha đã giữ, test con gọi lại; hay cùng một test gọi hai lần)
// không tự chờ mình: không khoá lại, và khoá vẫn của test cha tới khi test cha
// xong. Test con anh em vẫn chạy được trong lúc cha giữ (cùng cây).
func TestGiuKhoa_LongNhau_KhongTuCho(t *testing.T) {
	duong := filepath.Join(t.TempDir(), "db15.lock")
	t.Run("cha", func(t *testing.T) {
		giuKhoa(t, duong)
		trongHan(t, "cùng test gọi lần hai", func() { giuKhoa(t, duong) })
		for _, ten := range []string{"con-1", "con-2"} {
			trongHan(t, ten, func() {
				t.Run(ten, func(t *testing.T) {
					giuKhoa(t, duong)
					t.Run("chau", func(t *testing.T) { giuKhoa(t, duong) })
				})
			})
			if !khoaBan(t, duong) {
				t.Fatalf("sau %s khoá đã nhả, muốn vẫn của test cha", ten)
			}
		}
	})
	if khoaBan(t, duong) {
		t.Error("test cha xong mà khoá còn bị giữ")
	}
}

// Khoá là flock(2) trên DuongDanKhoa(): tiến trình khác dùng lệnh shell
// `flock` (cách hợp đồng 2a giao cho probe Node/Python) bị chặn trong lúc giữ
// và vào được khi đã nhả.
func TestGiuKhoa_TienTrinhKhacBiChan(t *testing.T) {
	if _, err := exec.LookPath("flock"); err != nil {
		t.Fatalf("thiếu lệnh flock (util-linux): %v", err)
	}
	duong := filepath.Join(t.TempDir(), "db15.lock")
	thu := func() int {
		err := exec.Command("flock", "--nonblock", "--conflict-exit-code", "7", duong, "true").Run()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0
	}
	t.Run("giu", func(t *testing.T) {
		giuKhoa(t, duong)
		if ma := thu(); ma != 7 {
			t.Errorf("flock --nonblock lúc đang giữ: exit %d, muốn 7 (bị chặn)", ma)
		}
	})
	if ma := thu(); ma != 0 {
		t.Errorf("flock --nonblock sau khi nhả: exit %d, muốn 0", ma)
	}
}

// moDB15 trên Redis giả: CLIENT INFO có db=15 ⇒ FLUSHDB trên CHÍNH kết nối
// vừa kiểm, ở đầu và ở cuối (Cleanup); khoá giữ suốt từ trước lệnh đầu tới
// sau lệnh cuối.
func TestMoDB15_CoDB15_FlushDauVaCuoi(t *testing.T) {
	g, opt := moRedisGia(t, "id=3 addr=127.0.0.1:1 db=15 sub=0")
	duong := filepath.Join(t.TempDir(), "db15.lock")
	tb := &tbGia{TB: t}
	var rdb *goredis.Client
	if !tb.chay(func(tb testing.TB) { rdb = moDB15(tb, opt, duong) }) {
		t.Fatalf("moDB15 dừng: %v", tb.cacLoi())
	}
	if !khoaBan(t, duong) {
		t.Error("khoá không bị giữ sau moDB15")
	}
	if rdb.Options().DB != 15 {
		t.Errorf("client ở DB %d, muốn 15", rdb.Options().DB)
	}
	lenh, kn := g.cacLenh()
	if muon := [][]string{{"CLIENT", "INFO"}, {"flushdb"}}; inLenh(lenh) != inLenh(muon) || kn[0] != kn[1] {
		t.Fatalf("lệnh đầu test = %s (kết nối %v), muốn %s trên CÙNG một kết nối", inLenh(lenh), kn, inLenh(muon))
	}
	tb.donDep()
	lenh, kn = g.cacLenh()
	if muon := [][]string{{"CLIENT", "INFO"}, {"flushdb"}, {"CLIENT", "INFO"}, {"flushdb"}}; inLenh(lenh) != inLenh(muon) || kn[2] != kn[3] {
		t.Errorf("lệnh sau Cleanup = %s (kết nối %v), muốn %s", inLenh(lenh), kn, inLenh(muon))
	}
	if l := tb.cacLoi(); len(l) != 0 {
		t.Errorf("lỗi: %v", l)
	}
	if khoaBan(t, duong) {
		t.Error("khoá còn bị giữ sau Cleanup")
	}
}

// CLIENT INFO không phải db=15 (hay lỗi) ⇒ Fatal, KHÔNG gửi FLUSHDB; Cleanup
// vẫn đóng client và nhả khoá.
func TestMoDB15_KhongPhaiDB15_KhongFlush(t *testing.T) {
	for _, info := range []string{"id=3 addr=127.0.0.1:1 db=0 sub=0", "id=3 db=150", ""} {
		t.Run(fmt.Sprintf("%q", info), func(t *testing.T) {
			g, opt := moRedisGia(t, info)
			duong := filepath.Join(t.TempDir(), "db15.lock")
			tb := &tbGia{TB: t}
			if tb.chay(func(tb testing.TB) { moDB15(tb, opt, duong) }) {
				t.Fatal("moDB15 phải Fatal khi kết nối không ở DB 15")
			}
			if l := tb.cacLoi(); len(l) != 1 || !strings.Contains(l[0], "không có db=15") {
				t.Errorf("lỗi = %q, muốn một lỗi nêu \"không có db=15\"", l)
			}
			tb.donDep()
			lenh, _ := g.cacLenh()
			for _, l := range lenh {
				if strings.EqualFold(l[0], "flushdb") {
					t.Fatalf("đã gửi FLUSHDB dù CLIENT INFO = %q: %s", info, inLenh(lenh))
				}
			}
			if khoaBan(t, duong) {
				t.Error("khoá còn bị giữ sau Cleanup")
			}
		})
	}
}

// Vết ghi đúng chuỗi go-redis gửi lên dây, theo thứ tự gửi: lệnh rời, từng
// lệnh của pipeline (không dòng bao), và TxPipeline có MULTI … EXEC (go-redis
// v9.22.0 bọc MULTI/EXEC trước khi gọi hook — wrapMultiExec, tx.go).
func TestGhiVet_TrungLenhTrenDay(t *testing.T) {
	g, opt := moRedisGia(t, "db=15")
	rdb := goredis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil { // kết nối đã bắt tay xong trước khi gắn hook
		t.Fatal(err)
	}
	v := GhiVet(rdb)
	moc := time.Date(2026, 10, 5, 1, 2, 3, 456000000, time.UTC)
	var rong *string
	_ = rdb.Set(ctx, "session:s1", `{"userId":"u"}`, 604800*time.Second).Err()
	_ = rdb.Do(ctx, "x", 1.7e12, 0.083, float32(0.5), int64(-5), uint8(7), true, false, []byte("b\x00y"),
		1500*time.Millisecond, moc, nil, rong, 42).Err()
	_, _ = rdb.Pipelined(ctx, func(p goredis.Pipeliner) error {
		p.ZRemRangeByScore(ctx, "rate_limit:1.2.3.4:/x", "0", "1790675223159")
		p.ZCard(ctx, "rate_limit:1.2.3.4:/x")
		p.ZAdd(ctx, "rate_limit:1.2.3.4:/x", goredis.Z{Score: 1790675283159, Member: "1790675283159-abc123"})
		p.Expire(ctx, "rate_limit:1.2.3.4:/x", 61*time.Second)
		return nil
	})
	_, _ = rdb.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Del(ctx, "perms:USER")
		p.SAdd(ctx, "perms:USER", "product:read", "order:create")
		p.Expire(ctx, "perms:USER", time.Hour)
		return nil
	})
	_ = rdb.Get(ctx, "blocklist:sid:s1").Err()

	tren, _ := g.cacLenh()
	tren = vietHoaTen(tren[1:]) // bỏ PING khởi động
	if got := v.Lay(); inLenh(got) != inLenh(tren) {
		t.Errorf("vết khác lệnh trên dây:\nvết:%s\ntrên dây:%s", inLenh(got), inLenh(tren))
	}
	muon := [][]string{
		{"SET", "session:s1", `{"userId":"u"}`, "ex", "604800"},
		{"X", "1700000000000", "0.083", "0.5", "-5", "7", "1", "0", "b\x00y", "1500000000", "2026-10-05T01:02:03.456Z", "", "", "42"},
		{"ZREMRANGEBYSCORE", "rate_limit:1.2.3.4:/x", "0", "1790675223159"},
		{"ZCARD", "rate_limit:1.2.3.4:/x"},
		{"ZADD", "rate_limit:1.2.3.4:/x", "1790675283159", "1790675283159-abc123"},
		{"EXPIRE", "rate_limit:1.2.3.4:/x", "61"},
		{"MULTI"},
		{"DEL", "perms:USER"},
		{"SADD", "perms:USER", "product:read", "order:create"},
		{"EXPIRE", "perms:USER", "3600"},
		{"EXEC"},
		{"GET", "blocklist:sid:s1"},
	}
	if got := v.Lay(); inLenh(got) != inLenh(muon) {
		t.Errorf("vết =%s\nmuốn%s", inLenh(got), inLenh(muon))
	}
	// Lay trả bản sao; Xoa làm rỗng.
	got := v.Lay()
	got[0][0] = "SUA"
	if v.Lay()[0][0] != "SET" {
		t.Error("Lay không trả bản sao")
	}
	v.Xoa()
	if n := len(v.Lay()); n != 0 {
		t.Errorf("sau Xoa còn %d lệnh", n)
	}
	_ = rdb.Get(ctx, "k").Err()
	if got := v.Lay(); inLenh(got) != inLenh([][]string{{"GET", "k"}}) {
		t.Errorf("sau Xoa vẫn ghi tiếp: %s", inLenh(got))
	}
}

// Kết nối MỚI mở sau khi gắn hook: lệnh bắt tay của go-redis (HELLO, AUTH,
// SELECT, CLIENT SETINFO) cũng đi qua hook (initConn dùng bản sao hook của
// client) — ghi lại theo thứ tự trên dây, TRƯỚC lệnh đã cần kết nối đó, mật
// khẩu thay bằng "***"; token không bao giờ nằm trong vết.
func TestGhiVet_BatTayKetNoiMoi_AnMatKhau(t *testing.T) {
	g, opt := moRedisGia(t, "db=15")
	rdb := goredis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })
	v := GhiVet(rdb)
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	got := v.Lay()
	for _, l := range got {
		for _, a := range l {
			if strings.Contains(a, g.token) {
				t.Fatalf("vết chứa mật khẩu: %s", inLenh(got))
			}
		}
	}
	// LIB-NAME mang phiên bản Go của bộ dịch: chỉ so tên lệnh.
	if len(got) != 6 || inLenh(got[:3]) != inLenh([][]string{{"HELLO", "3", "auth", "default", "***"}, {"AUTH", "***"}, {"SELECT", "15"}}) ||
		inLenh([][]string{got[3][:3], got[4][:3], got[5]}) != inLenh([][]string{{"CLIENT", "setinfo", "LIB-NAME"}, {"CLIENT", "setinfo", "LIB-VER"}, {"PING"}}) {
		t.Errorf("vết của kết nối mới =%s\nmuốn HELLO 3 auth default ***, AUTH ***, SELECT 15, CLIENT setinfo LIB-NAME …, CLIENT setinfo LIB-VER …, PING", inLenh(got))
	}
	t.Logf("vết bắt tay đo được (go-redis v9.22.0, Redis giả không nhận HELLO):%s", inLenh(got))
}

// anMatKhau chỉ thay mật khẩu: tham số thứ hai sau "auth" của HELLO, tham số
// cuối của AUTH; lệnh khác giữ nguyên.
func TestAnMatKhau(t *testing.T) {
	for _, tc := range []struct{ vao, ra []string }{
		{[]string{"HELLO", "3", "auth", "default", "p", "setname", "n"}, []string{"HELLO", "3", "auth", "default", "***", "setname", "n"}},
		{[]string{"HELLO", "3", "AUTH", "u", "p"}, []string{"HELLO", "3", "AUTH", "u", "***"}},
		{[]string{"HELLO", "3"}, []string{"HELLO", "3"}},
		{[]string{"AUTH", "p"}, []string{"AUTH", "***"}},
		{[]string{"AUTH", "u", "p"}, []string{"AUTH", "u", "***"}},
		{[]string{"SET", "auth", "x", "y"}, []string{"SET", "auth", "x", "y"}},
	} {
		if got := anMatKhau(slices.Clone(tc.vao)); !slices.Equal(got, tc.ra) {
			t.Errorf("anMatKhau(%q) = %q, muốn %q", tc.vao, got, tc.ra)
		}
	}
}

// ---- Integration (Redis thật, DB 15) ----

// DB15 trên Redis thật: client ở DB 15, CLIENT INFO có db=15, DB trống lúc
// bắt đầu (rác ghi trước đó bị FLUSHDB) và lúc kết thúc (FLUSHDB cuối), khoá
// file bị giữ suốt test. Test cha chỉ giữ khoá (không FLUSHDB) để phép kiểm
// sau test con không bị tiến trình khác chen vào.
func TestDB15_RedisThat_FlushDauCuoiVaGiuKhoa(t *testing.T) {
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	opt, err := tuyChonTuEnv()
	if err != nil {
		t.Fatal(err)
	}
	giuKhoa(t, DuongDanKhoa())
	tho := goredis.NewClient(opt)
	t.Cleanup(func() { _ = tho.Close() })
	ctx := context.Background()
	if err := tho.Set(ctx, "testredis:rac-truoc", "1", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	t.Run("db15", func(t *testing.T) {
		rdb := DB15(t)
		if rdb.Options().DB != 15 {
			t.Errorf("client ở DB %d, muốn 15", rdb.Options().DB)
		}
		info, err := rdb.Do(ctx, "CLIENT", "INFO").Text()
		if err != nil || !laDB15(info) {
			t.Fatalf("CLIENT INFO không có db=15 (%v)", err)
		}
		if n := rdb.DBSize(ctx).Val(); n != 0 {
			t.Errorf("DBSIZE lúc đầu = %d, muốn 0 (FLUSHDB đầu)", n)
		}
		if err := rdb.Set(ctx, "testredis:trong-test", "1", time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
		if !khoaBan(t, DuongDanKhoa()) {
			t.Error("khoá file không bị giữ trong lúc test")
		}
	})
	if n := tho.DBSize(ctx).Val(); n != 0 {
		t.Errorf("DBSIZE sau test con = %d, muốn 0 (FLUSHDB cuối)", n)
	}
}

// Độc quyền thật: trong lúc một test giữ DB 15, không tiến trình nào FLUSHDB
// hay ghi chen vào. Mỗi vòng ghi 20 key, chờ, rồi phải thấy đúng 20 key đó.
// Chạy song song với replay golden search của cmd/api (hai tiến trình) là
// phép thử của hợp đồng 2a (Task 1).
func TestDB15_RedisThat_DocQuyenTrongLucGiu(t *testing.T) {
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	ctx := context.Background()
	for vong := range 20 {
		t.Run(strconv.Itoa(vong), func(t *testing.T) {
			rdb := DB15(t)
			for k := range 20 {
				if err := rdb.Set(ctx, fmt.Sprintf("testredis:vong:%d:%d", vong, k), k, time.Minute).Err(); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(20 * time.Millisecond)
			if n := rdb.DBSize(ctx).Val(); n != 20 {
				t.Fatalf("DBSIZE = %d, muốn 20 — có người FLUSHDB hay ghi chen vào DB 15", n)
			}
			for k := range 20 {
				if got := rdb.Get(ctx, fmt.Sprintf("testredis:vong:%d:%d", vong, k)).Val(); got != strconv.Itoa(k) {
					t.Fatalf("key %d = %q, muốn %d", k, got, k)
				}
			}
		})
	}
}

// GhiVet trên Redis thật (DB 15): pipeline và MULTI … EXEC như Redis chạy
// thật; MULTI/EXEC có trong vết.
func TestGhiVet_RedisThat_PipelineVaMulti(t *testing.T) {
	rdb := DB15(t)
	ctx := context.Background()
	v := GhiVet(rdb)
	_ = rdb.Set(ctx, "session:s1", "{}", 604800*time.Second).Err()
	_, err := rdb.Pipelined(ctx, func(p goredis.Pipeliner) error {
		p.ZRemRangeByScore(ctx, "rate_limit:u1:/api/v1/auth/logout", "0", "1790675223159")
		p.ZCard(ctx, "rate_limit:u1:/api/v1/auth/logout")
		p.ZAdd(ctx, "rate_limit:u1:/api/v1/auth/logout", goredis.Z{Score: 1790675283159, Member: "1790675283159-abc123"})
		p.Expire(ctx, "rate_limit:u1:/api/v1/auth/logout", 61*time.Second)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rdb.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Del(ctx, "perms:USER")
		p.SAdd(ctx, "perms:USER", "product:read", "order:create")
		p.Expire(ctx, "perms:USER", time.Hour)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	muon := [][]string{
		{"SET", "session:s1", "{}", "ex", "604800"},
		{"ZREMRANGEBYSCORE", "rate_limit:u1:/api/v1/auth/logout", "0", "1790675223159"},
		{"ZCARD", "rate_limit:u1:/api/v1/auth/logout"},
		{"ZADD", "rate_limit:u1:/api/v1/auth/logout", "1790675283159", "1790675283159-abc123"},
		{"EXPIRE", "rate_limit:u1:/api/v1/auth/logout", "61"},
		{"MULTI"},
		{"DEL", "perms:USER"},
		{"SADD", "perms:USER", "product:read", "order:create"},
		{"EXPIRE", "perms:USER", "3600"},
		{"EXEC"},
	}
	if got := v.Lay(); inLenh(got) != inLenh(muon) {
		t.Errorf("vết =%s\nmuốn%s", inLenh(got), inLenh(muon))
	}
	if got := rdb.SMembers(ctx, "perms:USER").Val(); len(got) != 2 || rdb.TTL(ctx, "perms:USER").Val() != time.Hour {
		t.Errorf("MULTI không chạy thật: SMEMBERS = %q, TTL = %v", got, rdb.TTL(ctx, "perms:USER").Val())
	}

	// Kết nối mới trên Redis thật: bắt tay vào vết trước lệnh đầu, không lộ
	// REDIS_PASSWORD.
	opt, err := tuyChonTuEnv()
	if err != nil {
		t.Fatal(err)
	}
	moi := goredis.NewClient(opt)
	t.Cleanup(func() { _ = moi.Close() })
	vm := GhiVet(moi)
	if err := moi.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	got := vm.Lay()
	if len(got) < 3 || got[0][0] != "HELLO" || !slices.ContainsFunc(got, func(l []string) bool { return slices.Equal(l, []string{"SELECT", "15"}) }) ||
		!slices.Equal(got[len(got)-1], []string{"PING"}) {
		t.Errorf("vết kết nối mới =%s\nmuốn HELLO …, SELECT 15, …, PING", inLenh(got))
	}
	if mk := os.Getenv("REDIS_PASSWORD"); mk != "" && strings.Contains(inLenh(got), mk) {
		t.Error("vết chứa REDIS_PASSWORD")
	}
	t.Logf("vết bắt tay đo được (go-redis v9.22.0, Redis thật):%s", inLenh(got))
}
