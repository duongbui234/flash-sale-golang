package redis

import (
	"fmt"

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
