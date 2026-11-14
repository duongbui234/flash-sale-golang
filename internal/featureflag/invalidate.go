package featureflag

import (
	"bytes"
	"context"
	"log/slog"
	"strconv"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// KhoaL2 là hash L2 của FeatureFlagsCache (core/feature-flags/types.ts:27).
const KhoaL2 = "feature-flags:cache"

// Invalidator làm FeatureFlagsCache.invalidate của Nest
// (feature-flags.cache.ts:95-105) trừ phần L1 (Go không giữ L1, ID-039):
// HDEL L2 (lỗi ⇒ warn, như deleteL2Safe) rồi PUBLISH lên kênh mà mọi instance
// Nest subscribe (lỗi ⇒ trả lỗi: Nest await publish, request ra 500 dù DB đã
// ghi). Spec SP3 §9.4, nguy cơ #5.
type Invalidator struct {
	rdb  *goredis.Client
	kenh string
	log  *slog.Logger
}

// NewInvalidator: kenh rỗng ⇒ panic (cấu hình luôn có mặc định
// feature-flags:invalidate). log nil ⇒ slog.Default().
func NewInvalidator(rdb *goredis.Client, kenh string, log *slog.Logger) *Invalidator {
	if kenh == "" {
		panic("featureflag: kênh Pub/Sub rỗng")
	}
	// DB15 dành riêng cho test; Pub/Sub của Redis không tách theo DB.
	if rdb != nil && rdb.Options().DB == 15 && kenh == "feature-flags:invalidate" {
		panic("featureflag: Redis DB15 không được publish kênh mặc định")
	}
	if log == nil {
		log = slog.Default()
	}
	return &Invalidator{rdb: rdb, kenh: kenh, log: log}
}

// payload: JSON.stringify({ flagName, version, action }) — đúng thứ tự khoá,
// chuỗi theo luật escape của Node.
func payload(name string, version int64, action string) string {
	var b bytes.Buffer
	b.WriteString(`{"flagName":`)
	httpx.ChuoiJSONNode(&b, name)
	b.WriteString(`,"version":`)
	b.WriteString(strconv.FormatInt(version, 10))
	b.WriteString(`,"action":`)
	httpx.ChuoiJSONNode(&b, action)
	b.WriteString(`}`)
	return b.String()
}

// Xoa: action "updated" | "deleted".
func (iv *Invalidator) Xoa(ctx context.Context, name string, version int64, action string) error {
	if err := iv.rdb.HDel(ctx, KhoaL2, name).Err(); err != nil {
		iv.log.WarnContext(ctx, "L2 delete failed", slog.String("flag", name))
	}
	return iv.rdb.Publish(ctx, iv.kenh, payload(name, version, action)).Err()
}
