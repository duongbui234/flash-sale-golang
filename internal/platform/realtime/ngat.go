// Package realtime là phần Socket.IO của Go, nói đúng giao thức của Nest để hai bên chạy song
// song sau cùng một proxy (ADR-003, spec SP6 §7.4).
//
//   - maychu.go, ketnoi.go: Engine.IO 4 trên WebSocket. goi.go: gói Socket.IO 5.
//   - khonggian.go: hai namespace, phòng, xác thực, hai lệnh của client.
//   - cau.go: nghe sự kiện và yêu cầu ngắt phiên từ Redis. giaima.go: đọc MessagePack.
//   - phat.go: phát sự kiện. ngat.go: ngắt socket của phiên bị thu hồi. msgpack.go: ghi MessagePack.
//
// Các pod Nest và Go nối với nhau qua kênh Pub/Sub của @socket.io/redis-adapter 8.3.0, nên
// bên phát không cần biết client đang nối vào bên nào. Pub/Sub không theo DB: test phải dùng
// tiền tố kênh riêng hay một Redis tạm.
//
// Ngắt phiên là disconnectSockets(true) của adapter, một request JSON mà mọi pod tự thi hành:
//
//	PUBLISH socket.io-request#<nsp># {"uid":<6 ký tự>,"type":4,
//	  "opts":{"rooms":["session:<sid>"],"except":[]},"close":true}
package realtime

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// NamespaceDaDangKy là các namespace gọi RealtimeSessionRegistry.register lúc
// afterInit (notification.gateway.ts, flash-sale.gateway.ts).
var NamespaceDaDangKy = []string{"/notifications", "/flash-sale"}

// KenhYeuCau là requestChannel của redis-adapter cho namespace nsp.
func KenhYeuCau(nsp string) string { return "socket.io-request#" + nsp + "#" }

// PhongPhien là sessionRoom(sid) của registry.
func PhongPhien(sid string) string { return "session:" + sid }

// loaiNgatTuXa là RequestType.REMOTE_DISCONNECT của redis-adapter 8.3.0.
const loaiNgatTuXa = 4

// ThongDiepNgat là thân request disconnectSockets(close = true) cho phòng của
// sid, đúng thứ tự key của JSON.stringify trong adapter.
func ThongDiepNgat(uid, sid string) []byte {
	b, _ := json.Marshal(struct {
		UID  string `json:"uid"`
		Type int    `json:"type"`
		Opts struct {
			Rooms  []string `json:"rooms"`
			Except []string `json:"except"`
		} `json:"opts"`
		Close bool `json:"close"`
	}{UID: uid, Type: loaiNgatTuXa, Opts: struct {
		Rooms  []string `json:"rooms"`
		Except []string `json:"except"`
	}{Rooms: []string{PhongPhien(sid)}, Except: []string{}}, Close: true})
	return b
}

// HanGui là hạn của mỗi lượt PUBLISH (ngoài luồng request).
const HanGui = 2 * time.Second

// BoNgat gửi request ngắt socket lên Redis. Một uid cho cả tiến trình như
// adapter (uid2(6)); pod Nest chỉ dùng uid để bỏ response của chính nó.
type BoNgat struct {
	rdb *goredis.Client
	uid string
	log *slog.Logger
	// xong (test): nhận một giá trị sau mỗi lượt NgatPhien gửi xong.
	xong chan<- struct{}
}

// NewBoNgat: rdb là client riêng cho Pub/Sub (như pubClient của
// RedisIoAdapter) — không dùng client của lệnh phiên, để vết lệnh phiên giữ
// đúng vết của ioredis bên Nest; log nil ⇒ slog.Default().
func NewBoNgat(rdb *goredis.Client, log *slog.Logger) *BoNgat {
	if log == nil {
		log = slog.Default()
	}
	return &BoNgat{rdb: rdb, uid: uidNgauNhien(), log: log}
}

// NgatPhien = RealtimeSessionRegistry.disconnectSession(sid): không chặn và
// không trả lỗi (Nest không await publish; logout không hỏng vì adapter lỗi,
// socket tự hết hạn ở exp). Lỗi PUBLISH ⇒ log warn.
func (b *BoNgat) NgatPhien(ctx context.Context, sid string) {
	if b == nil || b.rdb == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, huy := context.WithTimeout(ctx, HanGui)
		defer huy()
		msg := ThongDiepNgat(b.uid, sid)
		for _, nsp := range NamespaceDaDangKy {
			if err := b.rdb.Publish(ctx, KenhYeuCau(nsp), msg).Err(); err != nil {
				b.log.WarnContext(ctx, "realtime.ngat_phien_loi", slog.String("namespace", nsp), slog.String("sid", sid), slog.String("error", err.Error()))
			}
		}
		if b.xong != nil {
			b.xong <- struct{}{}
		}
	}()
}

const kyTuUID = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func uidNgauNhien() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	for i := range b {
		b[i] = kyTuUID[int(b[i])%len(kyTuUID)]
	}
	return string(b[:])
}
