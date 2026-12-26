package replaydiff

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// BenSuKien bọc một bên và ghi mọi gói mà bên đó PUBLISH cho Socket.IO trong từng bước.
// Bộ so đòi từng byte trùng nhau, trừ uid của adapter (6 ký tự ở đầu gói).
type BenSuKien struct {
	BenWorker
	Redis *goredis.Client
	// TienTo thay "socket.io" ở cả hai bên: Pub/Sub của Redis không theo DB, dùng tên thật
	// là tới pod Nest đang chạy trên cùng Redis.
	TienTo string
	Sub    *goredis.PubSub
}

// MoSuKien đăng ký kênh của tiền tố; đóng Sub khi xong.
func MoSuKien(ctx context.Context, rdb *goredis.Client, tienTo string) (*goredis.PubSub, error) {
	sub := rdb.PSubscribe(ctx, tienTo+"#*")
	_, err := sub.Receive(ctx)
	return sub, err
}

const mocHet = "HẾT BƯỚC"

func (b BenSuKien) GuiWorker(ctx context.Context, s golden.BuocWorker) (KetQuaWorker, error) {
	kq, err := b.BenWorker.GuiWorker(ctx, s)
	if err != nil {
		return kq, err
	}
	// Bên Nest đã chờ kết nối phát của nó xong (PING) trước khi trả bước, nên mốc này
	// luôn tới sau mọi gói của bước.
	if err := b.Redis.Publish(ctx, b.TienTo+"#"+mocHet, "").Err(); err != nil {
		return kq, err
	}
	ctx, huy := context.WithTimeout(ctx, 10*time.Second)
	defer huy()
	for {
		m, err := b.Sub.ReceiveMessage(ctx)
		if err != nil {
			return kq, fmt.Errorf("replaydiff: chờ gói Socket.IO: %w", err)
		}
		kenh := strings.TrimPrefix(m.Channel, b.TienTo+"#")
		if kenh == mocHet {
			return kq, nil
		}
		goi := m.Payload
		if len(goi) < 8 || goi[:2] != "\x93\xa6" { // mảng 3 phần tử, uid là chuỗi 6 byte
			return kq, fmt.Errorf("replaydiff: gói lạ trên %s: %q", m.Channel, goi)
		}
		kq.SuKien = append(kq.SuKien, kenh+" "+strconv.QuoteToGraphic(goi[8:]))
	}
}
