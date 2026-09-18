// spike/engineio-poll/main.go — THROWAWAY SPIKE CODE. KHÔNG BAO GIỜ import vào internal/ hay cmd/.
//
// Mở rộng của spike/engineio: thêm HTTP long-polling + transport upgrade, tức là
// đường mà namespace /notifications dùng (socket.io-client mặc định: polling trước,
// rồi upgrade lên websocket).
//
// Mục đích: ĐO thật số việc còn lại cho long-polling thay vì ước lượng bằng cảm tính.
// Vẫn là code vứt đi: không auth thật, không room thật, không binary, không
// sticky-session cho nhiều instance, không backpressure, không giới hạn bộ nhớ.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Engine.IO v4 packet type.
const (
	eioOpen    = "0"
	eioClose   = "1"
	eioPing    = "2"
	eioPong    = "3"
	eioMsg     = "4"
	eioUpgrade = "5"
	eioNoop    = "6"
)

// Socket.IO v5 packet type.
const (
	sioConnect    = "0"
	sioDisconnect = "1"
	sioEvent      = "2"
	sioAck        = "3"
)

// Engine.IO v4 dùng RS (0x1e) để nối nhiều packet trong một payload polling.
const recordSeparator = "\x1e"

var (
	pingInterval = 1500
	pingTimeout  = 20000
)

type session struct {
	id string

	mu    sync.Mutex
	queue []string // packet chờ gửi qua polling

	notify chan struct{} // báo có packet mới cho poll đang treo

	transportMu sync.Mutex
	transport   string // "polling" | "websocket"
	ws          *websocket.Conn
	wsWriteMu   sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc
}

type sessionStore struct {
	mu sync.Mutex
	m  map[string]*session
	n  int64
}

func (st *sessionStore) create() *session {
	st.mu.Lock()
	st.n++
	id := fmt.Sprintf("spike-poll-%d", st.n)
	st.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	s := &session{
		id:        id,
		notify:    make(chan struct{}, 1),
		transport: "polling",
		ctx:       ctx,
		cancel:    cancel,
	}
	st.mu.Lock()
	st.m[id] = s
	st.mu.Unlock()
	go s.pingLoop()
	return s
}

func (st *sessionStore) get(id string) *session {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.m[id]
}

func (st *sessionStore) drop(id string) {
	st.mu.Lock()
	s := st.m[id]
	delete(st.m, id)
	st.mu.Unlock()
	if s != nil {
		s.cancel()
	}
}

// send đẩy một packet tới client, tự chọn đường theo transport hiện tại.
func (s *session) send(frame string) {
	s.transportMu.Lock()
	t, c := s.transport, s.ws
	s.transportMu.Unlock()

	if t == "websocket" && c != nil {
		s.wsWriteMu.Lock()
		err := c.Write(s.ctx, websocket.MessageText, []byte(frame))
		s.wsWriteMu.Unlock()
		log.Printf("[%s ws ->] %q err=%v", s.id, frame, err)
		return
	}

	s.mu.Lock()
	s.queue = append(s.queue, frame)
	s.mu.Unlock()
	log.Printf("[%s queue+] %q", s.id, frame)
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// drain lấy hết packet đang chờ; nếu chưa có thì TREO poll lại (long-polling)
// tối đa maxWait.
func (s *session) drain(ctx context.Context, maxWait time.Duration) []string {
	deadline := time.NewTimer(maxWait)
	defer deadline.Stop()
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			out := s.queue
			s.queue = nil
			s.mu.Unlock()
			return out
		}
		s.mu.Unlock()

		select {
		case <-s.notify:
		case <-deadline.C:
			return nil
		case <-ctx.Done():
			return nil
		case <-s.ctx.Done():
			return nil
		}
	}
}

// pingLoop: Engine.IO v4 — SERVER chủ động PING, client trả PONG. Đúng cho cả
// hai transport.
func (s *session) pingLoop() {
	t := time.NewTicker(time.Duration(pingInterval) * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
			s.send(eioPing)
		}
	}
}

func parseSioPacket(rest string) (ns string, ackID int, body string) {
	ns, ackID = "/", -1
	if strings.HasPrefix(rest, "/") {
		if i := strings.IndexByte(rest, ','); i >= 0 {
			ns, rest = rest[:i], rest[i+1:]
		} else {
			return rest, -1, ""
		}
	}
	n := 0
	for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
		n++
	}
	if n > 0 {
		if v, err := strconv.Atoi(rest[:n]); err == nil {
			ackID, rest = v, rest[n:]
		}
	}
	return ns, ackID, rest
}

// handlePacket xử lý một packet Engine.IO đến, dùng chung cho polling lẫn websocket.
func handlePacket(s *session, frame string) {
	if frame == "" {
		return
	}
	log.Printf("[%s <-] %q", s.id, frame)

	switch frame[:1] {
	case eioPong:
		log.Printf("[%s] keepalive: PONG", s.id)
		return
	case eioClose:
		log.Printf("[%s] client CLOSE", s.id)
		s.cancel()
		return
	case eioMsg:
		// xuống dưới
	default:
		return
	}

	if len(frame) < 2 {
		return
	}
	sioType := frame[1:2]
	ns, ackID, body := parseSioPacket(frame[2:])

	switch sioType {
	case sioConnect:
		log.Printf("[%s] CONNECT ns=%s auth=%s", s.id, ns, body)
		s.send(fmt.Sprintf(`%s%s%s,{"sid":"%s-nsp"}`, eioMsg, sioConnect, ns, s.id))

		go func() {
			time.Sleep(300 * time.Millisecond)
			switch ns {
			case "/notifications":
				s.send(fmt.Sprintf(`%s%s%s,["notification:unread-count",{"count":3}]`, eioMsg, sioEvent, ns))
				time.Sleep(200 * time.Millisecond)
				s.send(fmt.Sprintf(`%s%s%s,["notification:new",{"id":"probe-1","title":"Probe","body":"từ server Go"}]`, eioMsg, sioEvent, ns))
			default:
				s.send(fmt.Sprintf(`%s%s%s,["stock_update",{"skuId":"probe","remaining":42}]`, eioMsg, sioEvent, ns))
			}
		}()

	case sioEvent:
		log.Printf("[%s] EVENT ns=%s ackID=%d payload=%s", s.id, ns, ackID, body)
		if ackID >= 0 {
			s.send(fmt.Sprintf(`%s%s%s,%d[{"ok":true,"echo":%s}]`, eioMsg, sioAck, ns, ackID, body))
		}

	case sioDisconnect:
		log.Printf("[%s] DISCONNECT ns=%s", s.id, ns)
	}
}

func cors(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = "*"
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Vary", "Origin")
}

func main() {
	if v := os.Getenv("SPIKE_PING_INTERVAL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			pingInterval = n
		}
	}
	store := &sessionStore{m: map[string]*session{}}

	http.HandleFunc("/socket.io/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		transport, sid := q.Get("transport"), q.Get("sid")
		log.Printf("HTTP %s %s transport=%s sid=%s", r.Method, r.URL.Path, transport, sid)

		cors(w, r)
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "content-type")
			w.WriteHeader(http.StatusNoContent)
			return
		}

		switch transport {
		case "polling":
			servePolling(store, w, r, sid)
		case "websocket":
			serveWebsocket(store, w, r, sid)
		default:
			http.Error(w, `{"code":0,"message":"Transport unknown"}`, http.StatusBadRequest)
		}
	})

	log.Printf("spike engine.io (polling + upgrade) listening :8300 pingInterval=%dms", pingInterval)
	log.Fatal(http.ListenAndServe(":8300", nil))
}

func servePolling(store *sessionStore, w http.ResponseWriter, r *http.Request, sid string) {
	w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
	w.Header().Set("Cache-Control", "no-store")

	// (1) Handshake: GET không kèm sid → tạo session, trả packet OPEN.
	if sid == "" {
		if r.Method != http.MethodGet {
			http.Error(w, `{"code":1,"message":"Session ID unknown"}`, http.StatusBadRequest)
			return
		}
		s := store.create()
		hs, _ := json.Marshal(map[string]any{
			"sid":          s.id,
			"upgrades":     []string{"websocket"}, // BẮT BUỘC, nếu không client ở lại polling mãi
			"pingInterval": pingInterval,
			"pingTimeout":  pingTimeout,
			"maxPayload":   1000000,
		})
		body := eioOpen + string(hs)
		log.Printf("[%s poll ->] %q (handshake)", s.id, body)
		_, _ = w.Write([]byte(body))
		return
	}

	s := store.get(sid)
	if s == nil {
		http.Error(w, `{"code":1,"message":"Session ID unknown"}`, http.StatusBadRequest)
		return
	}

	switch r.Method {
	// (2) GET có sid = vòng long-poll: treo tới khi có packet.
	case http.MethodGet:
		pkts := s.drain(r.Context(), time.Duration(pingInterval)*time.Millisecond+2*time.Second)
		if len(pkts) == 0 {
			pkts = []string{eioNoop}
		}
		body := strings.Join(pkts, recordSeparator)
		log.Printf("[%s poll ->] %q", s.id, body)
		_, _ = w.Write([]byte(body))

	// (3) POST = client gửi packet lên, nhiều packet nối bằng RS 0x1e.
	case http.MethodPost:
		b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		log.Printf("[%s poll <-] %q", s.id, string(b))
		for _, p := range strings.Split(string(b), recordSeparator) {
			handlePacket(s, p)
		}
		_, _ = w.Write([]byte("ok"))

	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}

func serveWebsocket(store *sessionStore, w http.ResponseWriter, r *http.Request, sid string) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"*"}})
	if err != nil {
		log.Println("accept:", err)
		return
	}
	defer c.CloseNow()

	var s *session
	upgrading := false

	if sid == "" {
		// websocket thẳng (đường /flash-sale): tạo session mới + gửi OPEN.
		s = store.create()
		s.transportMu.Lock()
		s.transport, s.ws = "websocket", c
		s.transportMu.Unlock()
		hs, _ := json.Marshal(map[string]any{
			"sid": s.id, "upgrades": []string{},
			"pingInterval": pingInterval, "pingTimeout": pingTimeout, "maxPayload": 1000000,
		})
		s.send(eioOpen + string(hs))
	} else {
		// (4) UPGRADE: client mở ws với sid của session polling đang chạy.
		s = store.get(sid)
		if s == nil {
			log.Printf("upgrade: sid %q không tồn tại", sid)
			return
		}
		upgrading = true
		log.Printf("[%s] bắt đầu UPGRADE polling -> websocket", s.id)
	}
	// Tắt hẳn session khi ws đóng. Đây là đơn giản hóa của spike: nếu ws probe
	// gãy giữa chừng thì session polling cũng chết theo, trong khi engine.io thật
	// sẽ để client tiếp tục polling. Đủ dùng cho mục đích đo khả thi.
	defer store.drop(s.id)

	ctx := s.ctx
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			log.Printf("[%s] ws read: %v", s.id, err)
			return
		}
		frame := string(data)

		if upgrading {
			switch {
			// (4a) probe ping: client hỏi "đường này sống không?"
			case frame == eioPing+"probe":
				log.Printf("[%s ws <-] %q (probe)", s.id, frame)
				s.wsWriteMu.Lock()
				_ = c.Write(ctx, websocket.MessageText, []byte(eioPong+"probe"))
				s.wsWriteMu.Unlock()
				log.Printf("[%s ws ->] %q (probe pong)", s.id, eioPong+"probe")

				// (4b) BẮT BUỘC: đẩy NOOP vào hàng đợi polling để kết thúc vòng
				// poll đang treo. socket.io-client gọi polling.pause() và chỉ gửi
				// UPGRADE sau khi poll đó xong. Thiếu bước này upgrade KHÔNG hỏng,
				// nhưng bị hoãn tới khi có packet kế tiếp hoặc hết hạn giữ poll
				// (đã đo — xem B9 trong ADR-003).
				// SPIKE_NO_NOOP=1 bỏ qua bước này để đo lại kết luận đó.
				if os.Getenv("SPIKE_NO_NOOP") == "1" {
					log.Printf("[%s] SPIKE_NO_NOOP=1: KHÔNG đẩy NOOP vào vòng poll", s.id)
					continue
				}
				s.mu.Lock()
				s.queue = append(s.queue, eioNoop)
				s.mu.Unlock()
				select {
				case s.notify <- struct{}{}:
				default:
				}
				continue

			// (4c) client xác nhận chuyển transport.
			case frame == eioUpgrade:
				log.Printf("[%s ws <-] %q (UPGRADE confirmed)", s.id, frame)
				s.transportMu.Lock()
				s.transport, s.ws = "websocket", c
				s.transportMu.Unlock()
				upgrading = false

				// flush những packet lỡ rơi vào hàng đợi polling trong lúc upgrade
				s.mu.Lock()
				pending := s.queue
				s.queue = nil
				s.mu.Unlock()
				for _, p := range pending {
					if p == eioNoop {
						continue
					}
					s.send(p)
				}
				continue
			}
		}

		handlePacket(s, frame)
	}
}
