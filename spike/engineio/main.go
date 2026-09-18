// spike/engineio/main.go — THROWAWAY SPIKE CODE. KHÔNG BAO GIỜ import vào internal/ hay cmd/.
//
// Mục đích duy nhất: trả lời câu hỏi khả thi của probe P2 — `socket.io-client`
// thật của frontend (v4.8.3 / engine.io-client 6.6.4) có bắt tay được với một
// server Engine.IO v4 + Socket.IO v5 tự viết bằng Go không.
//
// Phạm vi: CHỈ transport `websocket` (đường mà namespace /flash-sale dùng).
// Không có HTTP long-polling, không có transport upgrade, không có binary,
// không có auth thật, không có room thật (room chỉ log lại để quan sát).
//
// Sau khi probe xong, thư mục này bị xóa hoặc giữ nguyên như bằng chứng lịch sử.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Engine.IO v4 packet type — ký tự đầu của frame.
const (
	eioOpen    = "0"
	eioClose   = "1"
	eioPing    = "2"
	eioPong    = "3"
	eioMsg     = "4"
	eioUpgrade = "5"
	eioNoop    = "6"
)

// Socket.IO v5 packet type — ký tự thứ hai, ngay sau eioMsg.
const (
	sioConnect      = "0"
	sioDisconnect   = "1"
	sioEvent        = "2"
	sioAck          = "3"
	sioConnectError = "4"
)

type handshake struct {
	SID          string   `json:"sid"`
	Upgrades     []string `json:"upgrades"`
	PingInterval int      `json:"pingInterval"`
	PingTimeout  int      `json:"pingTimeout"`
	MaxPayload   int      `json:"maxPayload"`
}

// conn bọc websocket + mutex vì coder/websocket không cho ghi đồng thời
// từ nhiều goroutine (ping ticker và read loop cùng ghi).
type conn struct {
	mu sync.Mutex
	c  *websocket.Conn
}

func (w *conn) send(ctx context.Context, frame string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	log.Printf("-> %q", frame)
	return w.c.Write(ctx, websocket.MessageText, []byte(frame))
}

// parseSioPacket tách một Socket.IO packet dạng:
//
//	40/flash-sale,{"token":"..."}      → ns=/flash-sale, ackID=-1,  body={"token":"..."}
//	42/flash-sale,7["ev",{...}]        → ns=/flash-sale, ackID=7,   body=["ev",{...}]
//	42["ev",{...}]                     → ns=/,           ackID=-1,  body=["ev",{...}]
func parseSioPacket(rest string) (ns string, ackID int, body string) {
	ns = "/"
	ackID = -1

	if strings.HasPrefix(rest, "/") {
		if i := strings.IndexByte(rest, ','); i >= 0 {
			ns, rest = rest[:i], rest[i+1:]
		} else {
			// Không có payload: cả phần còn lại là namespace ("40/notifications").
			return rest, -1, ""
		}
	}

	// Ack id là chuỗi chữ số đứng ngay trước payload JSON.
	n := 0
	for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
		n++
	}
	if n > 0 {
		if v, err := strconv.Atoi(rest[:n]); err == nil {
			ackID = v
			rest = rest[n:]
		}
	}
	return ns, ackID, rest
}

func main() {
	// pingInterval ngắn để quan sát được nhiều chu kỳ keepalive trong 1 lần chạy
	// test ngắn. Giá trị thật của socket.io là 25000/20000.
	pingInterval := 1500
	if v := os.Getenv("SPIKE_PING_INTERVAL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			pingInterval = n
		}
	}
	pingTimeout := 20000
	if v := os.Getenv("SPIKE_PING_TIMEOUT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			pingTimeout = n
		}
	}
	// SPIKE_NO_PING=1: cố tình KHÔNG ping, để chứng minh trong Engine.IO v4 server
	// là bên phải chủ động ping (v3 thì ngược lại) — nếu im lặng, client tự ngắt.
	noPing := os.Getenv("SPIKE_NO_PING") == "1"

	var sidSeq int64
	var sidMu sync.Mutex

	http.HandleFunc("/socket.io/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("transport") != "websocket" {
			// Đây chính là chỗ đường long-polling chết: server spike không cài.
			log.Printf("!! từ chối transport=%q (spike chỉ làm websocket) url=%s",
				r.URL.Query().Get("transport"), r.URL.RequestURI())
			http.Error(w, `{"code":0,"message":"Transport unknown"}`, http.StatusBadRequest)
			return
		}

		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			OriginPatterns: []string{"*"},
		})
		if err != nil {
			log.Println("accept:", err)
			return
		}
		defer c.CloseNow()

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		wc := &conn{c: c}

		sidMu.Lock()
		sidSeq++
		sid := fmt.Sprintf("spike-sid-%d", sidSeq)
		sidMu.Unlock()

		// 1. Engine.IO OPEN — client chờ frame này trước mọi thứ khác.
		hs, _ := json.Marshal(handshake{
			SID:          sid,
			Upgrades:     []string{}, // đã là websocket, không upgrade tiếp
			PingInterval: pingInterval,
			PingTimeout:  pingTimeout,
			MaxPayload:   1000000,
		})
		if err := wc.send(ctx, eioOpen+string(hs)); err != nil {
			log.Println("write open:", err)
			return
		}

		// 2. Keepalive: trong Engine.IO v4 SERVER là bên chủ động gửi PING ("2"),
		// client trả PONG ("3"). (v3 thì ngược lại.) Nếu server không ping,
		// client tự đóng với "ping timeout" sau pingInterval+pingTimeout.
		go func() {
			if noPing {
				log.Printf("   SPIKE_NO_PING=1: server KHÔNG gửi ping")
				return
			}
			t := time.NewTicker(time.Duration(pingInterval) * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if err := wc.send(ctx, eioPing); err != nil {
						return
					}
				}
			}
		}()

		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				log.Println("read:", err)
				return
			}
			frame := string(data)
			log.Printf("<- %q", frame)

			if frame == "" {
				continue
			}

			switch frame[:1] {
			case eioPong:
				log.Printf("   keepalive: nhận PONG từ client")
				continue
			case eioPing:
				// EIO v4 client không chủ động ping, nhưng trả lời cho chắc.
				_ = wc.send(ctx, eioPong)
				continue
			case eioClose:
				log.Printf("   client gửi CLOSE")
				return
			case eioMsg:
				// rơi xuống dưới
			default:
				continue
			}

			if len(frame) < 2 {
				continue
			}
			sioType := frame[1:2]
			ns, ackID, body := parseSioPacket(frame[2:])

			switch sioType {
			case sioConnect:
				log.Printf("   CONNECT namespace=%s auth=%s", ns, body)

				// Trả CONNECT kèm sid riêng của namespace (đây là socket.id ở client).
				_ = wc.send(ctx, fmt.Sprintf(`%s%s%s,{"sid":"%s-nsp"}`, eioMsg, sioConnect, ns, sid))

				// Đẩy thử một server→client event để client thấy.
				nsCopy := ns
				go func() {
					time.Sleep(300 * time.Millisecond)
					_ = wc.send(ctx, fmt.Sprintf(
						`%s%s%s,["stock_update",{"skuId":"probe","remaining":42}]`,
						eioMsg, sioEvent, nsCopy))
					time.Sleep(200 * time.Millisecond)
					_ = wc.send(ctx, fmt.Sprintf(
						`%s%s%s,["queue_position",{"position":7,"campaignId":"probe"}]`,
						eioMsg, sioEvent, nsCopy))
				}()

			case sioEvent:
				log.Printf("   EVENT ns=%s ackID=%d payload=%s", ns, ackID, body)
				if ackID >= 0 {
					// Ack round-trip: client emit kèm callback → trả 43<ns>,<id>[...]
					_ = wc.send(ctx, fmt.Sprintf(`%s%s%s,%d[{"ok":true,"echo":%s}]`,
						eioMsg, sioAck, ns, ackID, body))
				}

			case sioDisconnect:
				log.Printf("   DISCONNECT ns=%s", ns)

			default:
				log.Printf("   socket.io packet type %s chưa xử lý: %s", sioType, frame)
			}
		}
	})

	addr := ":8300"
	log.Printf("spike engine.io (websocket-only) listening %s pingInterval=%dms", addr, pingInterval)
	log.Fatal(http.ListenAndServe(addr, nil))
}
