package authn

import (
	"context"

	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// sessionActive kiểm allowlist rồi blocklist trên CÙNG Redis mà NestJS ghi,
// ĐÚNG THỨ TỰ jwt-auth.guard.ts:56-65: allowlist (session:{sid}) trước,
// blocklist (blocklist:sid:{sid}) sau — nếu allowlist đã vắng mặt thì trả
// về ngay, không cần hỏi blocklist nữa (logout/reuse-detection chỉ DEL
// session, không cần touch blocklist để có cùng hiệu lực "không hoạt động").
//
// Dùng appredis.Keys — KHÔNG ghép chuỗi key tại đây (xem keys.go).
func (v *Verifier) sessionActive(ctx context.Context, sid string) (bool, error) {
	if err := v.rdb.Get(ctx, appredis.Keys.Session(sid)).Err(); err != nil {
		if err == goredis.Nil {
			return false, nil // logout / reuse detection đã DEL session
		}
		return false, err
	}

	if err := v.rdb.Get(ctx, appredis.Keys.BlocklistSID(sid)).Err(); err == nil {
		return false, nil // có trong blocklist → thu hồi (access token cũ trong 15' cuối)
	} else if err != goredis.Nil {
		return false, err
	}

	return true, nil
}
