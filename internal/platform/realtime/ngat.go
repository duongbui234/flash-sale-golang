// Package realtime là phần Go của RealtimeSessionRegistry (Nest 475ac71,
// commit 4c6c34b, core/realtime/realtime-session.registry.ts): khi một phiên
// đăng nhập bị thu hồi, ngắt mọi socket Socket.IO của phiên đó ở mọi pod Nest.
//
// Go không phục vụ Socket.IO; socket nằm ở các pod Nest, nối với nhau qua
// @socket.io/redis-adapter 8.3.0. disconnectSockets() của adapter (không cờ
// local) chỉ PUBLISH một request JSON lên kênh request của namespace; mọi pod
// (kể cả pod gửi) nhận ở onrequest và gọi disconnectSockets cục bộ. Go gửi
// đúng request đó nên pod Nest không phân biệt được ai gửi:
//
//	PUBLISH socket.io-request#<nsp># {"uid":<6 ký tự>,"type":4,
//	  "opts":{"rooms":["session:<sid>"],"except":[]},"close":true}
//
// (redis-adapter dist/index.js: requestChannel = key + "-request#" + nsp +
// "#", key mặc định "socket.io" vì RedisIoAdapter gọi createAdapter không
// opts; RequestType.REMOTE_DISCONNECT = 4; thân bắt đầu bằng "{" nên onrequest
// JSON.parse.) Namespace là hai gateway đăng ký với registry: /notifications
// và /flash-sale. Kênh Pub/Sub của Redis không theo DB, nên client nào trên
// cùng server Redis cũng được.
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
