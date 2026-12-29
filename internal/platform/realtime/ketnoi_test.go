package realtime

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
)

// xacThucGia: token là "<user>:<sid>"; phiên nằm trong tập song.
type xacThucGia struct {
	mu    sync.Mutex
	song  map[string]bool
	exp   float64
	loi   error              // lỗi của XacThucSocket, như Redis hỏng
	loiKL error              // lỗi của PhienConSong
	truoc func(token string) // chạy trước khi xác thực trả về
	kiem  func(sid string)   // chạy trước khi kiểm lại phiên trả về
}

func moiXacThucGia(sids ...string) *xacThucGia {
	x := &xacThucGia{song: map[string]bool{}, exp: float64(time.Now().Add(time.Hour).Unix())}
	for _, s := range sids {
		x.song[s] = true
	}
	return x
}

func (x *xacThucGia) XacThucSocket(ctx context.Context, token string) (authn.PhienSocket, error) {
	if x.truoc != nil {
		x.truoc(token)
	}
	if err := ctx.Err(); err != nil {
		return authn.PhienSocket{}, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	uid, sid, ok := strings.Cut(token, ":")
	if x.loi != nil {
		return authn.PhienSocket{}, x.loi
	}
	if !ok || !x.song[sid] {
		return authn.PhienSocket{}, authn.ErrTokenSocket
	}
	return authn.PhienSocket{UserID: uid, SID: sid, Exp: x.exp}, nil
}

func (x *xacThucGia) PhienConSong(_ context.Context, sid string) (bool, error) {
	if x.kiem != nil {
		x.kiem(sid)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.song[sid], x.loiKL
}

// redis đặt hay gỡ lỗi Redis của cả hai bước.
func (x *xacThucGia) redis(err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.loi, x.loiKL = err, err
}

func (x *xacThucGia) thuHoi(sid string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.song, sid)
}

type mayThu struct {
	*MayChu
	reg *prometheus.Registry
	url string // ws://…/socket.io/?EIO=4&transport=websocket
	srv *httptest.Server
}

func moMayThu(t testing.TB, xt XacThuc, n nhip) *mayThu {
	t.Helper()
	reg := prometheus.NewRegistry()
	m := NewMayChu(CauHinh{XacThuc: xt, Reg: reg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), nhip: n})
	srv := httptest.NewServer(m)
	t.Cleanup(func() {
		ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
		defer huy()
		if err := m.Tat(ctx); err != nil {
			t.Error(err)
		}
		srv.Close()
	})
	return &mayThu{MayChu: m, reg: reg, srv: srv, url: "ws" + strings.TrimPrefix(srv.URL, "http") + "/socket.io/?EIO=4&transport=websocket"}
}

// metric đọc một gauge hay counter không nhãn từ registry.
func (m *mayThu) metric(t testing.TB, ten string) float64 {
	t.Helper()
	ds, err := m.reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range ds {
		if mf.GetName() == ten {
			x := mf.GetMetric()[0]
			return x.GetGauge().GetValue() + x.GetCounter().GetValue()
		}
	}
	t.Fatalf("không có metric %s", ten)
	return 0
}

// khach là client thô: đọc nền, giữ từng khung text.
type khach struct {
	t    testing.TB
	ws   *websocket.Conn
	vao  chan string
	dong chan error // lỗi của lần đọc cuối
}

var reSid = regexp.MustCompile(`"sid":"[A-Za-z0-9_-]{20}"`)

func (m *mayThu) noi(t testing.TB, h http.Header) *khach {
	t.Helper()
	ws, _, err := websocket.Dial(context.Background(), m.url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(-1)
	k := &khach{t: t, ws: ws, vao: make(chan string, 4096), dong: make(chan error, 1)}
	go func() {
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				k.dong <- err
				close(k.vao)
				return
			}
			k.vao <- reSid.ReplaceAllString(string(b), `"sid":"S"`)
		}
	}()
	t.Cleanup(func() { _ = ws.CloseNow() })
	return k
}

func (k *khach) gui(ds ...string) {
	k.t.Helper()
	for _, s := range ds {
		if err := k.ws.Write(context.Background(), websocket.MessageText, []byte(s)); err != nil {
			k.t.Fatalf("gửi %q: %v", s, err)
		}
	}
}

// nhan chờ đúng dãy khung này.
func (k *khach) nhan(muon ...string) {
	k.t.Helper()
	for _, m := range muon {
		select {
		case s, ok := <-k.vao:
			if !ok {
				k.t.Fatalf("kết nối đã đóng, muốn %s", m)
			}
			if s != m {
				k.t.Fatalf("nhận %s, muốn %s", s, m)
			}
		case <-time.After(3 * time.Second):
			k.t.Fatalf("chờ mãi không có %s", m)
		}
	}
}

func (k *khach) im(lau time.Duration) {
	k.t.Helper()
	select {
	case s, ok := <-k.vao:
		k.t.Fatalf("nhận %q (mở: %v), muốn im", s, ok)
	case <-time.After(lau):
	}
}

// biDong chờ máy chủ đóng, trả mã đóng (1005: khung đóng không mã; -1: đứt TCP).
func (k *khach) biDong() websocket.StatusCode {
	k.t.Helper()
	select {
	case s, ok := <-k.vao:
		if ok {
			k.t.Fatalf("nhận %q, muốn bị đóng", s)
		}
	case <-time.After(3 * time.Second):
		k.t.Fatal("chờ mãi không bị đóng")
	}
	return websocket.CloseStatus(<-k.dong)
}

const khungMoChuan = `0{"sid":"S","upgrades":[],"pingInterval":25000,"pingTimeout":20000,"maxPayload":1000000}`

func TestBatTay_LoiNhuEngineIO(t *testing.T) {
	m := moMayThu(t, moiXacThucGia(), nhip{})
	for _, tc := range []struct {
		ten, method, query string
		nangCap            bool
		loai, than         string
	}{
		{"polling", "GET", "EIO=4&transport=polling", false, "application/json", `{"code":0,"message":"Transport unknown"}`},
		{"không transport", "GET", "EIO=4", false, "application/json", `{"code":0,"message":"Transport unknown"}`},
		{"transport trùng, cái cuối thắng", "GET", "transport=websocket&transport=polling", false, "application/json", `{"code":0,"message":"Transport unknown"}`},
		{"POST polling", "POST", "EIO=4&transport=polling", false, "application/json", `{"code":0,"message":"Transport unknown"}`},
		{"sid lạ", "GET", "EIO=4&transport=websocket&sid=x", false, "application/json", `{"code":1,"message":"Session ID unknown"}`},
		{"POST", "POST", "EIO=4&transport=websocket", false, "application/json", `{"code":2,"message":"Bad handshake method"}`},
		{"không nâng cấp", "GET", "EIO=4&transport=websocket", false, "application/json", `{"code":3,"message":"Bad request"}`},
		{"nâng cấp, polling", "GET", "EIO=4&transport=polling", true, "text/html", "Transport unknown"},
		{"nâng cấp, sid lạ", "GET", "EIO=4&transport=websocket&sid=x", true, "text/html", "Session ID unknown"},
		{"nâng cấp, EIO 3", "GET", "EIO=3&transport=websocket", true, "text/html", "Unsupported protocol version"},
	} {
		req, _ := http.NewRequest(tc.method, m.srv.URL+DuongDan+"?"+tc.query, nil)
		if tc.nangCap {
			req.Header.Set("Connection", "keep-alive, Upgrade")
			req.Header.Set("Upgrade", "websocket")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(tc.ten, err)
		}
		than, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 400 || string(than) != tc.than || res.Header.Get("Content-Type") != tc.loai {
			t.Errorf("%s: %d %s %q", tc.ten, res.StatusCode, res.Header.Get("Content-Type"), than)
		}
	}
	if n := m.metric(t, "realtime_connections_open"); n != 0 {
		t.Errorf("realtime_connections_open = %v", n)
	}
}

func TestBatTay_GoiMoVaMetric(t *testing.T) {
	m := moMayThu(t, moiXacThucGia(), nhip{})
	// Origin lạ vẫn vào được: Nest không kiểm ở lớp này.
	k := m.noi(t, http.Header{"Origin": {"http://la.example"}})
	k.nhan(khungMoChuan)
	if n := m.metric(t, "realtime_connections_open"); n != 1 {
		t.Errorf("realtime_connections_open = %v, muốn 1", n)
	}
	_ = k.ws.Close(websocket.StatusNormalClosure, "")
	choToi(t, "gauge về 0", func() bool { return m.metric(t, "realtime_connections_open") == 0 })
}

func choToi(t testing.TB, viec string, xong func() bool) {
	t.Helper()
	for het := time.Now().Add(5 * time.Second); !xong(); {
		if time.Now().After(het) {
			t.Fatalf("chờ mãi: %s", viec)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// noiTho nâng cấp bằng tay, để gửi được khung dở mà thư viện client không cho gửi.
func (m *mayThu) noiTho(t testing.TB) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", strings.TrimPrefix(m.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_, _ = io.WriteString(c, "GET "+DuongDan+"?EIO=4&transport=websocket HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	b := make([]byte, 0, 1024)
	for !strings.Contains(string(b), "\r\n\r\n") {
		n, err := c.Read(b[len(b):cap(b)])
		if err != nil {
			t.Fatalf("bắt tay: %v (%q)", err, b)
		}
		b = b[:len(b)+n]
	}
	return c
}

// Client gửi khung dở rồi im. Bước đóng của thư viện đọc bỏ phần thân còn thiếu mà không có
// hạn, nên chỉ cắt TCP mới thoát được: thiếu bước đó thì ai cũng giữ được kết nối vô hạn,
// không cần token.
func TestKhungDo_VanDongDungHan(t *testing.T) {
	khongMat := []byte{0, 0, 0, 0} // mặt nạ 0: thân gửi nguyên văn
	saiGiaoThuc := slices.Concat([]byte{0x81, 0x80 | 1}, khongMat, []byte("9"), []byte{0x81, 0x80 | 100}, khongMat, []byte("abc"))
	quaLon := slices.Concat([]byte{0x81, 0x80 | 127, 0, 0, 0, 0, 0, 0x20, 0, 0}, khongMat, make([]byte, maxPayload+100))
	for ten, than := range map[string][]byte{"sai giao thức rồi khung dở": saiGiaoThuc, "khung quá lớn gửi dở": quaLon} {
		t.Run(ten, func(t *testing.T) {
			m := moMayThu(t, moiXacThucGia(), nhip{ghi: 200 * time.Millisecond})
			if _, err := m.noiTho(t).Write(than); err != nil {
				t.Fatal(err)
			}
			choToi(t, "kết nối đóng", func() bool { return m.metric(t, "realtime_connections_open") == 0 })
		})
		t.Run(ten+", tắt máy", func(t *testing.T) {
			m := moMayThu(t, moiXacThucGia(), nhip{tat: 100 * time.Millisecond})
			if _, err := m.noiTho(t).Write(than); err != nil {
				t.Fatal(err)
			}
			choToi(t, "máy chủ đang đóng kết nối", func() bool {
				m.mu.Lock()
				defer m.mu.Unlock()
				for k := range m.kn {
					k.mu.Lock()
					dong := k.dong
					k.mu.Unlock()
					return dong
				}
				return false
			})
			ctx, huy := context.WithTimeout(t.Context(), 2*time.Second)
			defer huy()
			if err := m.Tat(ctx); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestPing(t *testing.T) {
	n := nhip{ping: 100 * time.Millisecond, pong: 200 * time.Millisecond}
	mo := `0{"sid":"S","upgrades":[],"pingInterval":100,"pingTimeout":200,"maxPayload":1000000}`

	t.Run("trả pong thì sống, im thì đóng", func(t *testing.T) {
		k := moMayThu(t, moiXacThucGia(), n).noi(t, nil)
		k.nhan(mo)
		for range 4 {
			k.nhan("2")
			k.gui("3")
		}
		k.nhan("2")
		luc := time.Now()
		if ma := k.biDong(); ma != websocket.StatusNoStatusRcvd {
			t.Errorf("mã đóng %d, muốn khung không mã", ma)
		}
		if d := time.Since(luc); d < 150*time.Millisecond {
			t.Errorf("đóng sau %v, sớm hơn pingTimeout", d)
		}
	})
	t.Run("gói khác gia hạn đúng một lần", func(t *testing.T) {
		k := moMayThu(t, moiXacThucGia(), n).noi(t, nil)
		k.nhan(mo, "2")
		luc := time.Now()
		dung := make(chan struct{})
		go func() { // gửi noop liên tục, không bao giờ pong
			defer close(dung)
			for k.ws.Write(context.Background(), websocket.MessageText, []byte("6")) == nil {
				time.Sleep(20 * time.Millisecond)
			}
		}()
		k.biDong()
		if d := time.Since(luc); d < 190*time.Millisecond || d > 900*time.Millisecond {
			t.Errorf("đóng sau %v, muốn khoảng một pingTimeout tính từ gói đầu", d)
		}
		_ = k.ws.CloseNow()
		<-dung
	})
	t.Run("pong tự ý hẹn lại nhịp", func(t *testing.T) {
		k := moMayThu(t, moiXacThucGia(), nhip{ping: 300 * time.Millisecond, pong: time.Second}).noi(t, nil)
		k.nhan(`0{"sid":"S","upgrades":[],"pingInterval":300,"pingTimeout":1000,"maxPayload":1000000}`)
		time.Sleep(200 * time.Millisecond)
		k.gui("3")
		k.im(200 * time.Millisecond)
		k.nhan("2")
	})
}

func TestKhungLa_Dong(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	for ten, s := range map[string]string{
		"client gửi ping": "2", "gói lạ": "9", "rỗng": "", "nhị phân base64": "bAAA=", "message rỗng": "4", "JSON hỏng": `42/flash-sale,{`,
		"loại lạ": "49", "sự kiện nhị phân": `451-["e",{"_placeholder":true,"num":0}]`, "chưa vào namespace": `42/flash-sale,["x"]`,
		"rời khi chưa vào": "41/flash-sale,", "auth là mảng": "40/flash-sale,[]", "UTF-8 hỏng": "42/flash-sale,[\"\xff\"]",
	} {
		k := m.noi(t, nil)
		k.nhan(khungMoChuan)
		k.gui(s)
		if ma := k.biDong(); ma != websocket.StatusNoStatusRcvd {
			t.Errorf("%s: mã đóng %d, muốn khung không mã", ten, ma)
		}
	}
	k := m.noi(t, nil)
	k.nhan(khungMoChuan)
	_ = k.ws.Write(context.Background(), websocket.MessageBinary, []byte("4"))
	if ma := k.biDong(); ma != websocket.StatusNoStatusRcvd {
		t.Errorf("khung nhị phân: mã đóng %d", ma)
	}
	k = m.noi(t, nil)
	k.gui("0", "1", "5", "6") // bị bỏ qua
	k.nhan(khungMoChuan)
	k.im(50 * time.Millisecond)
}

func TestQuaCo_1009(t *testing.T) {
	m := moMayThu(t, moiXacThucGia(), nhip{})
	k := m.noi(t, nil)
	k.nhan(khungMoChuan)
	k.gui("6" + strings.Repeat("a", maxPayload-1)) // đúng trần
	k.im(50 * time.Millisecond)
	_ = k.ws.Write(context.Background(), websocket.MessageText, []byte("6"+strings.Repeat("a", maxPayload)))
	if ma := k.biDong(); ma != websocket.StatusMessageTooBig {
		t.Errorf("mã đóng %d, muốn 1009", ma)
	}
}

func TestKhongVaoNamespace_Dong(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{vaoNsp: 200 * time.Millisecond})
	im, roi := m.noi(t, nil), m.noi(t, nil)
	im.nhan(khungMoChuan)
	im.gui("40/khong-co,") // namespace lạ không tính là đã vào
	im.nhan(`44/khong-co,{"message":"Invalid namespace"}`)
	roi.nhan(khungMoChuan)
	roi.gui(`40/flash-sale,{"token":"u1:s1"}`, "41/flash-sale,")
	roi.nhan(`40/flash-sale,{"sid":"S"}`)
	if ma := im.biDong(); ma != websocket.StatusNoStatusRcvd {
		t.Errorf("mã đóng %d", ma)
	}
	roi.im(300 * time.Millisecond) // đã từng vào thì không còn hẹn giờ này
}

// Client không đọc: hàng đợi đầy thì bị cắt, người khác trong phòng không bị ảnh hưởng.
func TestClientCham_HangDay_BiNgat(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1", "s2"), nhip{hang: 50, ghi: time.Minute})
	nhanh := m.noi(t, nil)
	nhanh.nhan(khungMoChuan)
	nhanh.gui(`40/flash-sale,{"token":"u1:s1"}`)
	nhanh.nhan(`40/flash-sale,{"sid":"S"}`)
	cham := m.noiKhongDoc(t, `40/flash-sale,{"token":"u1:s2"}`)
	defer func() { _ = cham.Close() }()
	ns := m.nsp["/flash-sale"]
	choToi(t, "hai người trong phòng", func() bool { return demPhong(ns, "user:u1") == 2 })

	khung := khungGoi(goiSuKien, "/flash-sale", []byte(`["stock_update","`+strings.Repeat("x", 60_000)+`"]`))
	gui := 0
	for ; demPhong(ns, "user:u1") == 2; gui++ {
		luc := time.Now()
		ns.phat([]string{"user:u1"}, nil, khung)
		if d := time.Since(luc); d > time.Second {
			t.Fatalf("phát mất %v: client chậm giữ người phát", d)
		}
		nhanh.nhan(string(khung))
		if gui > 5000 {
			t.Fatal("client không đọc mãi không bị ngắt")
		}
	}
	if n := m.metric(t, "realtime_slow_disconnects_total"); n != 1 {
		t.Errorf("realtime_slow_disconnects_total = %v, muốn 1", n)
	}
	ns.phat([]string{"user:u1"}, nil, []byte("cuối"))
	nhanh.nhan("cuối")
}

// Vài sự kiện mà không ghi nổi trong hạn ghi thì cũng là client chậm.
func TestClientCham_HetHanGhi_BiNgat(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s2"), nhip{ghi: 300 * time.Millisecond})
	cham := m.noiKhongDoc(t, `40/flash-sale,{"token":"u1:s2"}`)
	defer func() { _ = cham.Close() }()
	ns := m.nsp["/flash-sale"]
	choToi(t, "vào phòng", func() bool { return demPhong(ns, "user:u1") == 1 })
	khung := khungGoi(goiSuKien, "/flash-sale", []byte(`["stock_update","`+strings.Repeat("x", 900_000)+`"]`))
	for range 30 {
		ns.phat([]string{"user:u1"}, nil, khung)
	}
	choToi(t, "bị ngắt", func() bool { return m.metric(t, "realtime_connections_open") == 0 })
	if n := m.metric(t, "realtime_slow_disconnects_total"); n != 1 {
		t.Errorf("realtime_slow_disconnects_total = %v, muốn 1", n)
	}
}

// khongCon chờ tới khi không phòng nào còn ai.
func (m *mayThu) khongCon(t testing.TB) {
	t.Helper()
	for ten, ns := range m.nsp {
		choToi(t, ten+" trống", func() bool {
			ns.mu.RLock()
			defer ns.mu.RUnlock()
			return len(ns.phong) == 0 && len(ns.oDay) == 0
		})
	}
}

func demPhong(ns *khongGian, p string) int {
	ns.mu.RLock()
	defer ns.mu.RUnlock()
	return len(ns.phong[p])
}

// noiKhongDoc bắt tay, gửi các khung rồi không bao giờ đọc nữa; bộ đệm nhận nhỏ nhất.
func (m *mayThu) noiKhongDoc(t testing.TB, ds ...string) net.Conn {
	t.Helper()
	var tcp *net.TCPConn
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, mang, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, mang, addr)
		if err == nil {
			tcp = c.(*net.TCPConn)
			_ = tcp.SetReadBuffer(4096)
		}
		return c, err
	}}}
	ws, _, err := websocket.Dial(context.Background(), m.url, &websocket.DialOptions{HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range ds {
		if err := ws.Write(context.Background(), websocket.MessageText, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { runtime.KeepAlive(ws) })
	return tcp
}

func TestDong_KhongRoGoroutine(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	truoc := runtime.NumGoroutine()
	var ds []*khach
	for range 50 {
		k := m.noi(t, nil)
		k.gui(`40/flash-sale,{"token":"u1:s1"}`, `40/notifications,{"token":"u1:s1"}`)
		k.nhan(khungMoChuan, `40/flash-sale,{"sid":"S"}`, `40/notifications,{"sid":"S"}`)
		ds = append(ds, k)
	}
	for i, k := range ds {
		if i%2 == 0 {
			_ = k.ws.CloseNow() // đứt mạng
		} else {
			_ = k.ws.Close(websocket.StatusNormalClosure, "")
		}
	}
	choToi(t, "goroutine về mức đầu", func() bool { return runtime.NumGoroutine() <= truoc+2 })
	m.khongCon(t)
}

func TestTat_KhongGui41(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{})
	k := m.noi(t, nil)
	k.gui(`40/flash-sale,{"token":"u1:s1"}`, `40/notifications,{"token":"u1:s1"}`)
	k.nhan(khungMoChuan, `40/flash-sale,{"sid":"S"}`, `40/notifications,{"sid":"S"}`)
	if err := m.Tat(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ma := k.biDong(); ma != websocket.StatusNoStatusRcvd {
		t.Errorf("mã đóng %d, muốn khung không mã và không 41", ma)
	}
	_, res, err := websocket.Dial(t.Context(), m.url, nil)
	if err == nil || res == nil || res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("nối lúc đang tắt: %v, %v; muốn 503", res, err)
	}
}

// Client treo không giữ được việc tắt máy.
func TestTat_ClientKhongDoc_TrongHan(t *testing.T) {
	m := moMayThu(t, moiXacThucGia("s1"), nhip{tat: 200 * time.Millisecond})
	for range 5 {
		cham := m.noiKhongDoc(t, `40/flash-sale,{"token":"u1:s1"}`)
		defer func() { _ = cham.Close() }()
	}
	ns := m.nsp["/flash-sale"]
	choToi(t, "vào phòng", func() bool { return demPhong(ns, "user:u1") == 5 })
	khung := khungGoi(goiSuKien, "/flash-sale", []byte(`["x","`+strings.Repeat("x", 900_000)+`"]`))
	for range 20 {
		ns.phat([]string{"user:u1"}, nil, khung)
	}
	luc := time.Now()
	ctx, huy := context.WithTimeout(t.Context(), 2*time.Second)
	defer huy()
	if err := m.Tat(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(luc); d > 1500*time.Millisecond {
		t.Errorf("tắt mất %v", d)
	}
}
