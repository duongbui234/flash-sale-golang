package ratelimit

import (
	"context"
	"os"
	"testing"

	goredis "github.com/redis/go-redis/v9"
)

// redisImLang bỏ mọi dòng log của logger TOÀN CỤC của go-redis.
type redisImLang struct{}

func (redisImLang) Printf(context.Context, string, ...any) {}

// TestMain tắt logger toàn cục của go-redis cho CẢ binary test của package:
// các test cố ý dùng Redis chết (fail-open, Redis lỗi thì 500…) làm go-redis
// in "redis: … connection refused" ra stderr, lẫn vào output test. Chỉ trong
// test — code sản phẩm giữ logger mặc định. SetLogger là biến toàn cục, nên
// đặt MỘT lần trước m.Run, không đặt/khôi phục trong từng test (test chạy
// song song sẽ đua nhau).
func TestMain(m *testing.M) {
	goredis.SetLogger(redisImLang{})
	os.Exit(m.Run())
}
