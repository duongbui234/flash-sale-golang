package redis

import (
	"fmt"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

type Client = goredis.Client

// New nối tới CÙNG Redis và CÙNG DB index mà NestJS dùng (mặc định 0).
// Khác DB index = không thấy session của nhau = đăng nhập bên này, bên kia 401.
func New(c *config.Config) *Client {
	return goredis.NewClient(&goredis.Options{
		Addr:     fmt.Sprintf("%s:%d", c.RedisHost, c.RedisPort),
		Password: c.RedisPassword,
		DB:       c.RedisDB,
	})
}
