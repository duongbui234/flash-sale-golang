package redis

import (
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

type Client = goredis.Client

// NewPubSub là client Pub/Sub riêng như pubClient của RedisIoAdapter bên Nest
// (redis://[:pass@]host:port, không chọn DB — kênh Pub/Sub không theo DB):
// lệnh phiên không đi chung kết nối, vết ioredis của client chính giữ nguyên.
func NewPubSub(c *config.Config) *Client {
	return goredis.NewClient(&goredis.Options{
		Addr:     fmt.Sprintf("%s:%d", c.RedisHost, c.RedisPort),
		Password: c.RedisPassword,
		// Hạn gửi của bên gọi (realtime.HanGui) phải cắt được cả lúc chờ trả lời.
		ContextTimeoutEnabled: true,
	})
}

// NewNgam là client của việc chạy ngầm flash sale, khác New ở hai chỗ:
//   - Mỗi lệnh gửi đúng một lần. Các lệnh ở đó không gửi lại được: cộng suất hai lần là bán
//     quá, gọi một lô hai lần là bỏ rơi lô đầu. Go-redis mặc định gửi lại 3 lần khi mất trả lời.
//   - Hỏng nhanh: Redis treo thì lỗi sau vài giây, vòng lặp nhịp sau thử lại.
func NewNgam(c *config.Config) *Client {
	return goredis.NewClient(&goredis.Options{
		Addr:                  fmt.Sprintf("%s:%d", c.RedisHost, c.RedisPort),
		Password:              c.RedisPassword,
		DB:                    c.RedisDB,
		MaxRetries:            -1,
		DialerRetries:         1,
		DialTimeout:           2 * time.Second,
		ReadTimeout:           3 * time.Second,
		WriteTimeout:          3 * time.Second,
		ContextTimeoutEnabled: true,
	})
}

// New nối tới CÙNG Redis và CÙNG DB index mà NestJS dùng (mặc định 0).
// Khác DB index = không thấy session của nhau = đăng nhập bên này, bên kia 401.
func New(c *config.Config) *Client {
	return goredis.NewClient(&goredis.Options{
		Addr:     fmt.Sprintf("%s:%d", c.RedisHost, c.RedisPort),
		Password: c.RedisPassword,
		DB:       c.RedisDB,
	})
}
