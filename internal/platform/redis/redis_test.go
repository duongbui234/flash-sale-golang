package redis

import (
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

func TestNewNgam_KhongGuiLai(t *testing.T) {
	c := NewNgam(&config.Config{RedisHost: "127.0.0.1", RedisPort: 1, RedisDB: 3})
	defer func() { _ = c.Close() }()
	o := c.Options()
	if o.MaxRetries != 0 || !o.ContextTimeoutEnabled || o.ReadTimeout > 3*time.Second || o.DB != 3 { // go-redis đổi −1 thành 0
		t.Errorf("%+v", o)
	}
}
