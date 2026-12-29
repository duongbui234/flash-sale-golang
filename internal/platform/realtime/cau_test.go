package realtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"
)

// Gói do chính @socket.io/redis-adapter 8.3.0 gửi (scripts/probe/p-socket-adapter.mjs).
func TestCau_GoiCuaNest(t *testing.T) {
	raw, err := os.ReadFile("testdata/adapter.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	type goiNest struct {
		Ten, Kenh, Khung string
		Goi              []byte
	}
	goi := map[string]goiNest{}
	for sc := bufio.NewScanner(bytes.NewReader(raw)); sc.Scan(); {
		var g goiNest
		if err := json.Unmarshal(sc.Bytes(), &g); err != nil {
			t.Fatal(err)
		}
		goi[g.Ten] = g
	}
	m := moMayThu(t, moiXacThucGia("s1", "s2", "s3"), nhip{})
	a, b, c := m.vao(t, "a:s1", "/flash-sale", "/notifications"), m.vao(t, "b:s2", "/flash-sale"), m.vao(t, "c:s3", "/flash-sale")
	tin := func(g goiNest) *goredis.Message {
		x := &goredis.Message{Channel: g.Kenh, Payload: string(g.Goi)}
		if nsp, _, _ := strings.Cut(strings.TrimPrefix(g.Kenh, "socket.io#"), "#"); strings.HasPrefix(g.Kenh, "socket.io#") {
			x.Pattern = "socket.io#" + nsp + "#*"
		}
		return x
	}
	ca := []*khach{a, b, c}
	for _, tc := range []struct {
		ten string
		ai  []*khach
	}{
		{"mot-phong", ca[:1]}, {"nhieu-phong", ca[:2]}, {"except", ca[1:2]}, {"khong-phong", ca}, {"khong-phong-except", []*khach{a, c}},
		{"phong-la", nil}, {"ngay", ca[:1]}, {"khong-du-lieu", ca[:1]}, {"nhieu-tham-so", ca[:1]},
		// Loại khác 4 không có ai dùng: không ai nhận gì, không ai rời phòng.
		{"vao-phong", nil}, {"roi-phong", nil}, {"su-kien-may-chu", nil},
	} {
		g, co := goi[tc.ten]
		if !co {
			t.Fatalf("corpus thiếu %s", tc.ten)
		}
		m.nhanTuRedis(tin(g))
		for _, k := range tc.ai {
			k.nhan(g.Khung)
		}
		m.nsp["/flash-sale"].phat(nil, nil, []byte("hết "+tc.ten))
		for _, k := range ca {
			k.nhan("hết " + tc.ten)
		}
	}
	m.nhanTuRedis(tin(goi["ngat-except"])) // a bị trừ, b bị ngắt
	b.nhan("41/flash-sale,")
	b.biDong()
	m.nhanTuRedis(tin(goi["ngat-mot-nsp"]))
	a.nhan("41/flash-sale,")
	a.im(30 * time.Millisecond)
	a.gui(`40/flash-sale,{"token":"a:s1"}`)
	a.nhan(voFS)
	choToi(t, "a vào lại", func() bool { return demPhong(m.nsp["/flash-sale"], "user:a") == 1 })
	// Cùng yêu cầu ấy viết bằng MessagePack.
	mp := maHoa(nil, Doi{{"type", int64(4)}, {"opts", Doi{{"rooms", []any{"session:s1"}}, {"except", []any{}}}}, {"close", int64(1)}})
	mp[len(mp)-1] = 0xc3 // true
	m.nhanTuRedis(&goredis.Message{Channel: "socket.io-request#/flash-sale#", Payload: string(mp)})
	a.nhan("41/notifications,", "41/flash-sale,")
	a.biDong()
	c.im(10 * time.Millisecond)
}

// Gói hỏng: ghi log, bỏ, không panic, không ai nhận gì.
func TestCau_GoiHong_BoQua(t *testing.T) {
	var nhat khoaBuf
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	m.log = slog.New(slog.NewTextHandler(&nhat, nil))
	k := m.vao(t, "a:s1", "/flash-sale")
	goiTot := goi("uid", "/flash-sale", SuKien{Phong: "user:a", Ten: "x"})
	opts := Doi{{"rooms", []any{}}, {"except", []any{}}}
	sk := func(duoi string, b []byte) *goredis.Message {
		return &goredis.Message{Pattern: "socket.io#/flash-sale#*", Channel: "socket.io#/flash-sale#" + duoi, Payload: string(b)}
	}
	yc := func(s string) *goredis.Message {
		return &goredis.Message{Channel: "socket.io-request#/flash-sale#", Payload: s}
	}
	hong := []*goredis.Message{
		sk("", nil), sk("user:a#", goiTot[:len(goiTot)-3]), sk("", []byte("{}")), sk("", maHoa(nil, []any{"u"})), sk("", maHoa(nil, []any{"u", "x", opts})),
		sk("", maHoa(nil, []any{"u", Doi{{"type", int64(2)}, {"nsp", "/flash-sale"}}, opts})),
		sk("", maHoa(nil, []any{"u", Doi{{"type", int64(3)}, {"data", []any{"x"}}, {"nsp", "/flash-sale"}}, opts})),
		// Tên phòng không phải chuỗi: bỏ cả gói. Bỏ riêng tên đó thì danh sách rỗng, tức gửi cho mọi người.
		sk("", maHoa(nil, []any{"u", Doi{{"type", int64(2)}, {"data", []any{"x"}}, {"nsp", "/flash-sale"}}, Doi{{"rooms", []any{int64(123)}}, {"except", []any{}}}})),
		sk("", maHoa(nil, []any{"u", Doi{{"type", int64(2)}, {"data", []any{"x"}}, {"nsp", "/flash-sale"}}, Doi{{"rooms", []any{}}, {"except", []any{int64(123)}}}})),
		sk("", maHoa(nil, []any{"u", Doi{{"type", int64(2)}, {"data", []any{"x"}}, {"nsp", "/flash-sale"}}, Doi{{"rooms", "user:a"}, {"except", []any{}}}})),
		yc(""), yc("{"), yc(`{"type":4,"opts":{"rooms":"x"}}`),
	}
	boQua := []*goredis.Message{
		sk("user:khong-co#", nil), // phòng không có ai: bỏ trước khi giải mã
		sk("", maHoa(nil, []any{"u", Doi{{"type", int64(2)}, {"data", []any{"x"}}}, opts})),                            // vắng nsp ⇒ "/"
		sk("", maHoa(nil, []any{"u", Doi{{"type", int64(2)}, {"data", []any{"x"}}, {"nsp", "/notifications"}}, opts})), // khác namespace
		yc(`{"type":4,"sid":"x","close":true}`), yc(`{"type":"4","opts":{"rooms":[]}}`), yc(`{}`),
	}
	for _, x := range append(hong, boQua...) {
		m.nhanTuRedis(x)
	}
	m.nhanTuRedis(&goredis.Subscription{})
	m.nhanTuRedis(sk("user:a#", goiTot))
	k.nhan(`42/flash-sale,["x",{}]`)
	if n := strings.Count(nhat.String(), "level=WARN"); n != len(hong) {
		t.Errorf("%d cảnh báo, muốn %d:\n%s", n, len(hong), nhat.String())
	}
}

type khoaBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (k *khoaBuf) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.b.Write(p)
}

func (k *khoaBuf) String() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.b.String()
}

// moMayRedis là mayThu nghe Redis thật tại addr với tiền tố kênh riêng: Pub/Sub không theo
// DB, nên dùng "socket.io" là chung kênh với mọi pod của server Redis đó.
func moMayRedis(t testing.TB, addr string, n nhip) (*mayThu, *BoPhat) {
	t.Helper()
	tienTo := "l3-" + uidNgauNhien()
	rdb, rdbPhat := redisThu(t, addr), redisThu(t, diaChiRedis())
	reg := prometheus.NewRegistry()
	m := NewMayChu(CauHinh{XacThuc: moiXacThucGia("s1", "s2"), Redis: rdb, TienTo: tienTo, Reg: reg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), nhip: n})
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	if err := m.BatDau(ctx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(m)
	t.Cleanup(func() {
		ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
		defer huy()
		if err := m.Tat(ctx); err != nil {
			t.Error(err)
		}
		m.DungNghe()
		srv.Close()
	})
	return &mayThu{MayChu: m, reg: reg, srv: srv, url: "ws" + strings.TrimPrefix(srv.URL, "http") + "/socket.io/?EIO=4&transport=websocket"},
		NewBoPhat(rdbPhat, tienTo, nil, nil)
}

func redisThu(t testing.TB, addr string) *goredis.Client {
	t.Helper()
	if testing.Short() || os.Getenv("REDIS_HOST") == "" {
		t.Skip("cần REDIS_HOST (không chạy ở -short)")
	}
	rdb := goredis.NewClient(&goredis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD"), ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// Bộ phát của Go qua Redis thật tới đúng người; lệnh ngắt phiên tới trong một giây.
func TestCau_PhatVaNgatQuaRedis(t *testing.T) {
	redisThu(t, "")
	m, phat := moMayRedis(t, diaChiRedis(), nhip{})
	a, b := m.vao(t, "a:s1", "/flash-sale", "/notifications"), m.vao(t, "b:s2", "/flash-sale")
	phat.Phat(t.Context(), "/flash-sale", SuKien{Phong: "user:a", Ten: "x", DuLieu: Doi{{"n", int64(1)}}}, SuKien{Phong: "user:b", Ten: "y"})
	phat.Phat(t.Context(), "/notifications", SuKien{Phong: "user:a", Ten: "z"})
	a.nhan(`42/flash-sale,["x",{"n":1}]`, `42/notifications,["z",{}]`)
	b.nhan(`42/flash-sale,["y",{}]`)

	luc := time.Now()
	if err := phat.rdb.Publish(t.Context(), phat.tienTo+"-request#/flash-sale#", ThongDiepNgat("uid", "s1")).Err(); err != nil {
		t.Fatal(err)
	}
	a.nhan("41/flash-sale,", "41/notifications,")
	a.biDong()
	if d := time.Since(luc); d > time.Second {
		t.Errorf("ngắt sau %v", d)
	}
	b.im(20 * time.Millisecond)
}

// Loạt dài hơn mọi bộ đệm của go-redis: không rơi, không đảo.
func TestCau_LoatDai_KhongRoiKhongDao(t *testing.T) {
	redisThu(t, "")
	m, phat := moMayRedis(t, diaChiRedis(), nhip{hang: 1 << 20})
	k := m.vao(t, "a:s1", "/flash-sale")
	const n, lo = 20_000, 500
	go func() {
		for i := 0; i < n; i += lo {
			ds := make([]SuKien, lo)
			for j := range ds {
				ds[j] = SuKien{Phong: "user:a", Ten: "x", DuLieu: Doi{{"i", int64(i + j)}}}
			}
			phat.Phat(context.Background(), "/flash-sale", ds...)
		}
	}()
	for i := range n {
		k.nhan(`42/flash-sale,["x",{"i":` + strconv.Itoa(i) + `}]`)
	}
}

// cauTCP đứng giữa Go và Redis để cắt hay làm treo đường truyền.
type cauTCP struct {
	addr string
	treo atomic.Bool // nuốt mọi byte, không đóng: như rút dây mạng
	noi  atomic.Int32
	mu   sync.Mutex
	ds   []net.Conn
}

func moCauTCP(t testing.TB, toi string) *cauTCP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &cauTCP{addr: ln.Addr().String()}
	t.Cleanup(func() { _ = ln.Close(); c.cat() })
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", toi)
			if err != nil {
				_ = a.Close()
				continue
			}
			c.noi.Add(1)
			c.mu.Lock()
			c.ds = append(c.ds, a, b)
			c.mu.Unlock()
			for _, x := range [][2]net.Conn{{a, b}, {b, a}} {
				go func() {
					buf := make([]byte, 32<<10)
					for {
						n, err := x[0].Read(buf)
						if err != nil {
							_ = x[1].Close()
							return
						}
						if !c.treo.Load() {
							_, _ = x[1].Write(buf[:n])
						}
					}
				}()
			}
		}
	}()
	return c
}

func (c *cauTCP) cat() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, x := range c.ds {
		_ = x.Close()
	}
	c.ds = nil
}

// Redis đứt, hay treo mà không báo: tự nghe lại, client đang nối không bị sao.
func TestCau_RedisHong_NgheLai(t *testing.T) {
	redisThu(t, "")
	for _, tc := range []struct {
		ten string
		lam func(*cauTCP)
	}{
		{"cắt", func(c *cauTCP) { c.cat() }},
		{"treo", func(c *cauTCP) {
			c.treo.Store(true)
			time.Sleep(700 * time.Millisecond) // quá hai lần nhip.nghe
			c.treo.Store(false)
		}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			c := moCauTCP(t, diaChiRedis())
			m, phat := moMayRedis(t, c.addr, nhip{nghe: 200 * time.Millisecond})
			k := m.vao(t, "a:s1", "/flash-sale")
			truoc := c.noi.Load()
			time.Sleep(500 * time.Millisecond) // im lâu hơn nhip.nghe: PING giữ kết nối cũ
			if n := c.noi.Load(); n != truoc {
				t.Errorf("đường truyền tốt mà nối lại %d lần", n-truoc)
			}
			phat.Phat(t.Context(), "/flash-sale", SuKien{Phong: "user:a", Ten: "truoc"})
			k.nhan(`42/flash-sale,["truoc",{}]`)
			tc.lam(c)
			choToi(t, "nghe lại", func() bool {
				n, err := phat.rdb.PubSubNumSub(t.Context(), phat.tienTo+"-request#/flash-sale#").Result()
				return err == nil && n[phat.tienTo+"-request#/flash-sale#"] > 0 && c.noi.Load() > truoc
			})
			choToi(t, "nhận lại sự kiện", func() bool {
				phat.Phat(t.Context(), "/flash-sale", SuKien{Phong: "user:a", Ten: "sau"})
				select {
				case s := <-k.vao:
					return s == `42/flash-sale,["sau",{}]`
				case <-time.After(50 * time.Millisecond):
					return false
				}
			})
		})
	}
}

// Không nghe được Redis thì không boot.
func TestCau_BatDau_RedisChet(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1, DialTimeout: 200 * time.Millisecond})
	t.Cleanup(func() { _ = rdb.Close() })
	m := NewMayChu(CauHinh{XacThuc: moiXacThucGia(), Redis: rdb, nhip: nhip{nghe: time.Second}})
	if err := m.BatDau(t.Context()); err == nil {
		t.Fatal("BatDau không báo lỗi")
	}
	m.DungNghe() // chưa nghe: không treo
}
