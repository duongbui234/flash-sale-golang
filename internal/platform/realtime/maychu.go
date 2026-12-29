package realtime

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"
)

// DuongDan là path của engine.io. Khớp theo tiền tố như Nest: "/socket.io" không có dấu "/"
// cuối thì không phải của máy chủ này.
const DuongDan = "/socket.io/"

// maxPayload là maxHttpBufferSize mặc định của engine.io.
const maxPayload = 1_000_000

// CauHinh của MayChu.
type CauHinh struct {
	XacThuc XacThuc
	// Redis là client Pub/Sub (appredis.NewPubSub); MayChu mở kết nối nghe riêng từ nó.
	Redis *goredis.Client
	// TienTo "" ⇒ "socket.io". Test PHẢI đặt khác: Pub/Sub của Redis không theo DB.
	TienTo string
	Reg    prometheus.Registerer
	Log    *slog.Logger
	Now    func() time.Time // nil ⇒ clock.NowUTC; so với exp của token

	nhip nhip // test rút ngắn; trường 0 ⇒ mặc định
}

// nhip là các hạn của một kết nối.
type nhip struct {
	ping, pong, vaoNsp time.Duration // mặc định của engine.io và socket.io
	ghi                time.Duration // một khung không ghi xong trong hạn ⇒ client chậm
	xacThuc            time.Duration
	hang               int // số khung chờ ghi tối đa
	// Tắt máy: chờ client đáp khung đóng bao lâu trước khi cắt.
	tat time.Duration
	// Cầu Redis: im bao lâu thì gửi PING, và chờ trả lời bao lâu.
	nghe time.Duration
}

var nhipMacDinh = nhip{
	ping: 25 * time.Second, pong: 20 * time.Second, vaoNsp: 45 * time.Second,
	ghi: 10 * time.Second, xacThuc: 10 * time.Second, hang: 1024,
	tat: time.Second, nghe: 10 * time.Second,
}

func (n nhip) day() nhip {
	d := nhipMacDinh
	dat := func(dich *time.Duration, gt time.Duration) {
		if gt != 0 {
			*dich = gt
		}
	}
	dat(&d.ping, n.ping)
	dat(&d.pong, n.pong)
	dat(&d.vaoNsp, n.vaoNsp)
	dat(&d.ghi, n.ghi)
	dat(&d.xacThuc, n.xacThuc)
	dat(&d.tat, n.tat)
	dat(&d.nghe, n.nghe)
	if n.hang != 0 {
		d.hang = n.hang
	}
	return d
}

// MayChu là máy chủ Socket.IO của Go: Engine.IO 4 chỉ trên WebSocket, hai namespace
// /flash-sale và /notifications. Sự kiện tới qua cầu Redis (cau.go), kể cả sự kiện do chính
// process này phát, nên client nối vào Nest hay Go đều nhận như nhau.
type MayChu struct {
	ch   CauHinh
	nhip nhip
	log  *slog.Logger
	nsp  map[string]*khongGian

	dangMo prometheus.Gauge
	cham   prometheus.Counter

	mu      sync.Mutex
	kn      map[*ketNoi]struct{}
	dangTat bool
	het     chan struct{} // đóng khi đang tắt và không còn kết nối nào

	dungNghe context.CancelFunc
	ngheXong chan struct{}
}

// NewMayChu dựng máy chủ, chưa nghe Redis: gọi BatDau trước khi nhận HTTP.
func NewMayChu(ch CauHinh) *MayChu {
	if ch.TienTo == "" {
		ch.TienTo = "socket.io"
	}
	if ch.Log == nil {
		ch.Log = slog.Default()
	}
	m := &MayChu{ch: ch, nhip: ch.nhip.day(), log: ch.Log, kn: map[*ketNoi]struct{}{}, het: make(chan struct{}),
		nsp: map[string]*khongGian{
			"/":              newKhongGian("/", nspTrong),
			"/flash-sale":    newKhongGian("/flash-sale", nspFlashSale),
			"/notifications": newKhongGian("/notifications", nspThongBao),
		},
		dangMo: prometheus.NewGauge(prometheus.GaugeOpts{Name: "realtime_connections_open", Help: "Open Socket.IO connections"}),
		cham:   prometheus.NewCounter(prometheus.CounterOpts{Name: "realtime_slow_disconnects_total", Help: "Socket.IO connections dropped because the client did not read fast enough"}),
	}
	if ch.Reg != nil {
		ch.Reg.MustRegister(m.dangMo, m.cham)
	}
	return m
}

// loiBatTay là một mã trong Server.errors của engine.io.
type loiBatTay struct {
	ma      int
	message string
}

// kiemBatTay là Server.verify của engine.io, cùng thứ tự kiểm. Khác Nest (ID-064): polling
// và mọi sid đều bị từ chối, và sai EIO trả lỗi ngay thay vì nâng cấp rồi mới báo.
func kiemBatTay(r *http.Request, nangCap bool) *loiBatTay {
	q, _ := url.ParseQuery(r.URL.RawQuery)
	cuoi := func(k string) string { // Object.fromEntries: trùng tên thì lấy giá trị cuối
		if ds := q[k]; len(ds) > 0 {
			return ds[len(ds)-1]
		}
		return ""
	}
	switch {
	case cuoi("transport") != "websocket":
		return &loiBatTay{0, "Transport unknown"}
	case cuoi("sid") != "":
		return &loiBatTay{1, "Session ID unknown"}
	case r.Method != http.MethodGet:
		return &loiBatTay{2, "Bad handshake method"}
	case !nangCap:
		return &loiBatTay{3, "Bad request"}
	case cuoi("EIO") != "4":
		return &loiBatTay{5, "Unsupported protocol version"}
	}
	return nil
}

// ServeHTTP nhận mọi request dưới DuongDan và giữ goroutine tới khi kết nối đóng. Header CORS
// do bên gọi đặt trước.
func (m *MayChu) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	nangCap := LaNangCap(r)
	if loi := kiemBatTay(r, nangCap); loi != nil {
		if nangCap { // abortUpgrade
			w.Header().Set("Connection", "close")
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(loi.message))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"code":%d,"message":%q}`, loi.ma, loi.message)
		return
	}
	if m.tatRoi() {
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	// Nest không kiểm Origin ở lớp này: token trong gói CONNECT mới là thứ cho vào.
	g := &giuTCP{ResponseWriter: w}
	ws, err := websocket.Accept(g, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return // Accept đã trả lỗi cho client
	}
	ws.SetReadLimit(maxPayload)
	k := newKetNoi(m, ws, g.tcp, r.Header.Get("Authorization"))
	if !m.them(k) {
		k.huy()
		_ = ws.CloseNow()
		return
	}
	defer m.bot(k)
	k.chay()
}

// giuTCP giữ lại net.Conn lúc thư viện chiếm kết nối; thư viện không cho lấy ra.
type giuTCP struct {
	http.ResponseWriter
	tcp net.Conn
}

func (g *giuTCP) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, rw, err := http.NewResponseController(g.ResponseWriter).Hijack()
	g.tcp = c
	return c, rw, err
}

// LaNangCap: request xin nâng cấp lên WebSocket.
func LaNangCap(r *http.Request) bool {
	co := func(h, muon string) bool {
		for _, v := range r.Header.Values(h) {
			for t := range strings.SplitSeq(v, ",") {
				if strings.EqualFold(strings.TrimSpace(t), muon) {
					return true
				}
			}
		}
		return false
	}
	return co("Connection", "upgrade") && co("Upgrade", "websocket")
}

func (m *MayChu) tatRoi() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dangTat
}

func (m *MayChu) them(k *ketNoi) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dangTat {
		return false
	}
	m.kn[k] = struct{}{}
	m.dangMo.Inc()
	return true
}

func (m *MayChu) bot(k *ketNoi) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.kn, k)
	m.dangMo.Dec()
	if m.dangTat && len(m.kn) == 0 {
		close(m.het)
	}
}

// Tat ngừng nhận kết nối mới rồi đóng mọi kết nối, không gửi "41": client thấy "transport
// close" thì tự nối lại, thấy "41" thì đi làm mới token vô ích. Client không đáp trong
// nhip.tat thì bị cắt. Trả lỗi khi ctx hết mà vẫn còn kết nối.
func (m *MayChu) Tat(ctx context.Context) error {
	m.mu.Lock()
	ds := make([]*ketNoi, 0, len(m.kn))
	for k := range m.kn {
		ds = append(ds, k)
	}
	if !m.dangTat {
		m.dangTat = true
		if len(ds) == 0 {
			close(m.het)
		}
	}
	m.mu.Unlock()
	for _, k := range ds {
		k.dongEm()
	}
	hen := time.NewTimer(m.nhip.tat)
	defer hen.Stop()
	select {
	case <-m.het:
		return nil
	case <-ctx.Done():
	case <-hen.C:
	}
	for _, k := range ds {
		k.huy()
	}
	select {
	case <-m.het:
		return nil
	case <-ctx.Done():
		m.mu.Lock()
		defer m.mu.Unlock()
		return fmt.Errorf("realtime: còn %d kết nối chưa đóng: %w", len(m.kn), ctx.Err())
	}
}

// khungMo là gói "open" của engine.io.
func (m *MayChu) khungMo(sid string) []byte {
	return []byte(`0{"sid":"` + sid + `","upgrades":[],"pingInterval":` + strconv.FormatInt(m.nhip.ping.Milliseconds(), 10) +
		`,"pingTimeout":` + strconv.FormatInt(m.nhip.pong.Milliseconds(), 10) + `,"maxPayload":` + strconv.Itoa(maxPayload) + `}`)
}

// sidNgauNhien cho 20 ký tự base64url như base64id.
func sidNgauNhien() string {
	var b [15]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
