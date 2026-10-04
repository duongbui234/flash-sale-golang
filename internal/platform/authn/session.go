package authn

import (
	"context"

	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// sessionState phân biệt kết quả kiểm allowlist rồi blocklist trên CÙNG
// Redis mà NestJS ghi, ĐÚNG THỨ TỰ jwt-auth.guard.ts:56-65: allowlist
// (session:{sid}) trước, blocklist (blocklist:sid:{sid}) sau.
//
// Task 20 (golden capture) tách state này ra khỏi bool đơn giản mà bản cũ
// (sessionActive) dùng, vì NestJS phân biệt 2 message 401 khác nhau ở đây
// (jwt-auth.guard.ts:58 và :64) — xem middleware.go để biết message nào
// dùng cho state nào và bằng chứng sống của từng nhánh.
type sessionState int

const (
	sessionOK sessionState = iota
	sessionMissing
	sessionBlocklisted
)

// checkSession thay sessionActive cũ (đổi tên vì đổi kiểu trả về). Dùng
// appredis.Keys — KHÔNG ghép chuỗi key tại đây (xem keys.go).
func (v *Verifier) checkSession(ctx context.Context, sid string) (sessionState, error) {
	session, err := v.rdb.Get(ctx, appredis.Keys.Session(sid)).Result()
	if err != nil {
		if err == goredis.Nil {
			return sessionMissing, nil // logout / reuse detection đã DEL session
		}
		return sessionOK, err
	}
	if session == "" {
		// `if (!session)` của jwt-auth.guard.ts:57: chuỗi rỗng là falsy, nên
		// Nest coi "" như vắng và không đọc blocklist (spec SP2 A19, KS2 R20;
		// golden authn-401-session-rong).
		return sessionMissing, nil
	}

	// `if (isBlocked)` của jwt-auth.guard.ts:63: chuỗi rỗng là falsy nên Nest
	// cho qua (probe ca blocklist-rong ⇒ 200; spec SP2 A18/A19). Chỉ giá trị
	// khác rỗng mới là thu hồi (access token cũ trong 15' cuối).
	blocked, err := v.rdb.Get(ctx, appredis.Keys.BlocklistSID(sid)).Result()
	if err == nil && blocked != "" {
		return sessionBlocklisted, nil
	}
	if err != nil && err != goredis.Nil {
		return sessionOK, err
	}

	return sessionOK, nil
}
