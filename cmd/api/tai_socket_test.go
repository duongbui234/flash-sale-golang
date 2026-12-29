// cmd/api/tai_socket_test.go
//
// Bài tải của máy chủ Socket.IO (SP6 lát 3, spec §8 mục 7): 2.000 client đọc và 50 client không
// đọc cùng ở một phòng chiến dịch, trong khi một loạt stock_update đi qua Redis thật.
//
//	TAI_SOCKET=1 SOCKET_SONG_REDIS=<host:cổng Redis tạm> go test ./cmd/api -count=1 -run TestTaiSocket -v
//
// Khoảng nửa phút, dùng nhiều CPU: chạy một mình.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

const (
	taiDoc, taiCham = 2000, 50
	taiNhip         = 20 * time.Millisecond // 50 stock_update mỗi giây, tức 100.000 khung mỗi giây
	taiSKU          = 12
	taiCD           = "01900000-0000-7000-8000-000000060009"
)

// bufNho thu nhỏ bộ đệm gửi của kernel (mặc định tự nở tới 4 MB), để client không đọc làm nghẽn
// sau một giây chứ không phải một phút. Trên dev client như thế cũng bị ngắt, chỉ muộn hơn.
type bufNho struct{ net.Listener }

func (l bufNho) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		_ = c.(*net.TCPConn).SetWriteBuffer(64 << 10)
	}
	return c, err
}

// wsTai là client WebSocket thô: nhẹ, và cho phép không đọc.
type wsTai struct {
	c  net.Conn
	br *bufio.Reader
}

func noiTai(addr string, bufNhan int) (*wsTai, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	if bufNhan > 0 {
		d.Control = func(_, _ string, rc syscall.RawConn) error {
			return rc.Control(func(fd uintptr) { _ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, bufNhan) })
		}
	}
	c, err := d.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	w := &wsTai{c: c, br: bufio.NewReaderSize(c, 2048)}
	_, _ = fmt.Fprintf(c, "GET /socket.io/?EIO=4&transport=websocket HTTP/1.1\r\nHost: tai\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	res, err := http.ReadResponse(w.br, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	return w, nil
}

func (w *wsTai) gui(op byte, s string) error {
	b := []byte{0x80 | op}
	if len(s) < 126 {
		b = append(b, 0x80|byte(len(s)))
	} else {
		b = binary.BigEndian.AppendUint16(append(b, 0x80|126), uint16(len(s)))
	}
	_, err := w.c.Write(append(append(b, 0, 0, 0, 0), s...)) // mặt nạ 0
	return err
}

// nhan đọc một khung vào buf và trả phần đã đọc.
func (w *wsTai) nhan(buf []byte) (op byte, _ []byte, _ error) {
	var h [8]byte
	if _, err := io.ReadFull(w.br, h[:2]); err != nil {
		return 0, nil, err
	}
	op = h[0] & 15
	n := uint64(h[1])
	switch n {
	case 126:
		if _, err := io.ReadFull(w.br, h[:2]); err != nil {
			return 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(h[:2]))
	case 127:
		if _, err := io.ReadFull(w.br, h[:8]); err != nil {
			return 0, nil, err
		}
		n = binary.BigEndian.Uint64(h[:8])
	}
	if n > uint64(len(buf)) {
		return 0, nil, fmt.Errorf("khung %d byte", n)
	}
	_, err := io.ReadFull(w.br, buf[:n])
	return op, buf[:n], err
}

// vaoPhongTai xác thực rồi đăng ký chiến dịch; "subscribed" về là đã ở trong phòng.
func (w *wsTai) vaoPhongTai(token string) error {
	if err := w.gui(1, `40/flash-sale,{"token":"`+token+`"}`); err != nil {
		return err
	}
	if err := w.gui(1, `42/flash-sale,["subscribe_campaign",{"campaignId":"`+taiCD+`"}]`); err != nil {
		return err
	}
	buf := make([]byte, 4096)
	for _, dau := range []string{`0{`, `40/flash-sale,{`, `42/flash-sale,["subscribed"`} {
		if _, b, err := w.nhan(buf); err != nil || !bytes.HasPrefix(b, []byte(dau)) {
			return fmt.Errorf("nhận %q, muốn %q: %w", b, dau, errors.Join(err))
		}
	}
	return nil
}

func boNho() (heapMB float64, goroutine int) {
	runtime.GC() // sync.Pool sống qua một lượt GC
	debug.FreeOSMemory()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapAlloc) / (1 << 20), runtime.NumGoroutine()
}

func TestTaiSocket(t *testing.T) {
	if os.Getenv("TAI_SOCKET") != "1" {
		t.Skip("cần TAI_SOCKET=1 và SOCKET_SONG_REDIS; dùng nhiều CPU, chạy một mình")
	}
	addr, _, _ := redisTam(t)
	// Pool nhỏ để lượt làm nóng đã mở hết: mỗi kết nối go-redis giữ 64 KB bộ đệm và không trả lại,
	// lẫn vào phép đo bộ nhớ của máy chủ socket.
	rdb, rdbPub := goredis.NewClient(&goredis.Options{Addr: addr, PoolSize: 10}), goredis.NewClient(&goredis.Options{Addr: addr, PoolSize: 10})
	defer func() { _ = rdb.Close(); _ = rdbPub.Close() }()

	d := testDeps()
	d.Cfg.JWTSecret, d.Redis = authn.Hex32NgauNhien(), rdb
	rt := dungRealtime(d, rdbPub)
	if err := rt.BatDau(t.Context()); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := serverAPI("", handlerAPI(d.Cfg, http.NotFoundHandler(), rt))
	go func() { _ = srv.Serve(bufNho{ln}) }()

	metric := func(ten string) float64 {
		ds, err := d.Obs.Registry().Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, mf := range ds {
			if mf.GetName() == ten {
				return mf.GetMetric()[0].GetGauge().GetValue() + mf.GetMetric()[0].GetCounter().GetValue()
			}
		}
		t.Fatalf("không có metric %s", ten)
		return 0
	}
	cho := func(viec string, han time.Duration, f func() bool) {
		t.Helper()
		for het := time.Now().Add(han); !f(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(het) {
				t.Fatalf("chờ quá %v: %s", han, viec)
			}
		}
	}

	// Mỗi client một phiên riêng, như người thật.
	token := make([]string, taiDoc+taiCham)
	pipe := rdb.Pipeline()
	for i := range token {
		sid := "tai-" + authn.Hex32NgauNhien()
		if token[i], err = testauth.MintAccess(d.Cfg.JWTSecret, "tai-"+strconv.Itoa(i), "USER", sid, clock.NowUTC(), 10*time.Minute); err != nil {
			t.Fatal(err)
		}
		pipe.Set(t.Context(), "session:"+sid, "1", 3*time.Minute)
	}
	if _, err := pipe.Exec(t.Context()); err != nil {
		t.Fatal(err)
	}
	// noi mở các client của khoảng [a, b), 100 cái một lúc.
	noi := func(a, b, bufNhan int) []*wsTai {
		t.Helper()
		ds := make([]*wsTai, b-a)
		loi := make([]error, b-a)
		cua := make(chan struct{}, 100)
		var wg sync.WaitGroup
		for i := range ds {
			wg.Go(func() {
				cua <- struct{}{}
				defer func() { <-cua }()
				if ds[i], loi[i] = noiTai(ln.Addr().String(), bufNhan); loi[i] == nil {
					loi[i] = ds[i].vaoPhongTai(token[a+i])
				}
			})
		}
		wg.Wait()
		if err := errors.Join(loi...); err != nil {
			t.Fatal(err)
		}
		return ds
	}

	// Làm nóng để mức đầu đã gồm mọi thứ chỉ cấp phát một lần.
	for _, w := range noi(0, 100, 0) {
		_ = w.c.Close()
	}
	cho("làm nóng xong", 10*time.Second, func() bool { return metric("realtime_connections_open") == 0 })
	heapDau, gorDau := boNho()

	luc := time.Now()
	doc, cham := noi(0, taiDoc, 0), noi(taiDoc, taiDoc+taiCham, 4096)
	t.Logf("%d kết nối vào phòng sau %v", taiDoc+taiCham, time.Since(luc).Round(time.Millisecond))
	if n := metric("realtime_connections_open"); n != taiDoc+taiCham {
		t.Fatalf("đang mở %v", n)
	}

	var (
		treMax, treQua, sai, bon1, nhan atomic.Int64
		wg                              sync.WaitGroup
		cuoi                            = make([]int, taiDoc)
	)
	epoch := time.Now()
	for i, w := range doc {
		wg.Go(func() {
			defer func() { _ = w.c.Close() }()
			buf := make([]byte, 8192)
			for {
				op, b, err := w.nhan(buf)
				if err != nil {
					return
				}
				if op == 8 {
					_ = w.gui(8, "")
					return
				}
				if string(b) == "2" {
					_ = w.gui(1, "3")
					continue
				}
				if bytes.HasPrefix(b, []byte("41")) {
					bon1.Add(1)
					continue
				}
				// …,"i":<số>,"luc":<µs từ epoch>}]
				_, duoi, _ := bytes.Cut(b, []byte(`,"i":`))
				so, gui, ok := bytes.Cut(bytes.TrimSuffix(duoi, []byte("}]")), []byte(`,"luc":`))
				n, _ := strconv.Atoi(string(so))
				us, _ := strconv.ParseInt(string(gui), 10, 64)
				if !ok || n != cuoi[i]+1 {
					sai.Add(1)
				}
				cuoi[i] = n
				nhan.Add(1)
				tre := time.Since(epoch).Microseconds() - us
				for cu := treMax.Load(); tre > cu && !treMax.CompareAndSwap(cu, tre); cu = treMax.Load() {
				}
				if tre > 1e6 {
					treQua.Add(1)
				}
			}
		})
	}

	// Phát tới khi mọi client chậm bị ngắt, ít nhất 15 giây.
	stocks := realtime.Doi{}
	for i := range taiSKU {
		stocks = append(stocks, realtime.Cap{Khoa: fmt.Sprintf("01900000-0000-7000-8000-%012d", i), GiaTri: int64(1000 + i)})
	}
	phat := realtime.NewBoPhat(rdb, "", nil, nil)
	dem := 0
	nhip := time.NewTicker(taiNhip)
	batDau := time.Now()
	var ngatHet time.Duration
	for time.Since(batDau) < 15*time.Second || ngatHet == 0 {
		if time.Since(batDau) > 40*time.Second {
			t.Fatalf("sau 40 giây mới ngắt %v client chậm", metric("realtime_slow_disconnects_total"))
		}
		<-nhip.C
		dem++
		phat.Phat(t.Context(), "/flash-sale", realtime.SuKien{Phong: "campaign:" + taiCD, Ten: "stock_update", DuLieu: realtime.Doi{
			{Khoa: "campaignId", GiaTri: taiCD}, {Khoa: "stocks", GiaTri: stocks}, {Khoa: "i", GiaTri: int64(dem)}, {Khoa: "luc", GiaTri: time.Since(epoch).Microseconds()}}})
		if dem%50 == 0 && ngatHet == 0 && metric("realtime_slow_disconnects_total") >= taiCham {
			ngatHet = time.Since(batDau)
		}
	}
	nhip.Stop()
	cho("người đọc nhận hết", 5*time.Second, func() bool { return nhan.Load() == int64(dem)*taiDoc })
	heapTai, _ := boNho() // sau khi nhận hết: lượt GC này chen vào phép đo độ trễ
	t.Logf("%d sự kiện trong %v tới %d người: trễ nhất %v, %d tin quá 1 giây; %d client chậm bị ngắt sau %v; heap %.1f MB",
		dem, time.Since(batDau).Round(time.Second), taiDoc, time.Duration(treMax.Load())*time.Microsecond, treQua.Load(), taiCham, ngatHet.Round(time.Second), heapTai)
	if treMax.Load() > 1e6 {
		t.Error("có người đọc nhận chậm hơn 1 giây")
	}
	if n := sai.Load(); n != 0 {
		t.Errorf("%d tin mất hay đảo thứ tự", n)
	}
	if n := metric("realtime_slow_disconnects_total"); n != taiCham {
		t.Errorf("metric client chậm = %v, muốn %d", n, taiCham)
	}
	if n := metric("realtime_connections_open"); n != taiDoc {
		t.Errorf("còn %v kết nối, muốn %d", n, taiDoc)
	}
	for _, w := range cham {
		_ = w.c.Close()
	}

	// Tắt máy khi 2.000 người còn nối và 50 client mới lại không đọc.
	cham = noi(taiDoc, taiDoc+taiCham, 4096)
	sd := lifecycle.NewShutdown(d.Logger)
	sd.RegisterPhase1("http-stop-accepting", srv.Shutdown)
	sd.RegisterPhase1("realtime-close", rt.Tat)
	sd.RegisterPhase3("redis-pub-close", func(context.Context) error { rt.DungNghe(); return nil })
	luc = time.Now()
	if err := sd.Run(context.Background(), "thử"); err != nil {
		t.Fatal(err)
	}
	mat := time.Since(luc)
	wg.Wait()
	for _, w := range cham {
		_ = w.c.Close()
	}
	if mat > 27*time.Second || metric("realtime_connections_open") != 0 {
		t.Errorf("tắt máy mất %v, còn %v kết nối", mat, metric("realtime_connections_open"))
	}
	if n := bon1.Load(); n != 0 {
		t.Errorf("%d client nhận 41 lúc tắt máy", n)
	}

	doc, cham, stocks, cuoi, token = nil, nil, nil, nil, nil
	var heapCuoi float64
	var gorCuoi int
	cho("goroutine về mức đầu", 10*time.Second, func() bool { heapCuoi, gorCuoi = boNho(); return gorCuoi <= gorDau })
	t.Logf("tắt máy %v; heap %.1f → %.1f MB, goroutine %d → %d", mat.Round(time.Millisecond), heapDau, heapCuoi, gorDau, gorCuoi)
	if heapCuoi > heapDau+5 {
		t.Errorf("heap không về mức cũ: %.1f → %.1f MB", heapDau, heapCuoi)
	}
	runtime.KeepAlive(rt)
}
