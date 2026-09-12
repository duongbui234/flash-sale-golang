package integration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// testClaims khớp JwtPayload của jwt-auth.guard.ts:8-14 ({sub, role, sid,
// exp, tokenType}) — độc lập với package authn (không import struct nội bộ
// claims của nó), để test này verify hành vi qua API công khai (VerifyForTest)
// giống hệt một client bên ngoài, không phải bằng cách gọi thẳng hàm nội bộ.
type testClaims struct {
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	jwt.RegisteredClaims
}

func mintAccessToken(t *testing.T, secret, sub, sid string) string {
	t.Helper()
	c := testClaims{
		Role:      "USER",
		SID:       sid,
		TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sub,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("ký access token thử: %v", err)
	}
	return raw
}

func randSuffix(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return hex.EncodeToString(b)
}

// Chứng minh sessionActive (qua VerifyForTest) hỏi ĐÚNG 2 key, ĐÚNG THỨ TỰ
// jwt-auth.guard.ts:56-65: allowlist session:{sid} trước, blocklist
// blocklist:sid:{sid} sau. Dùng sid tự đặt (KHÔNG phải UUID — không thể
// trùng sid thật NestJS phát hành), tự dọn dẹp bằng t.Cleanup, KHÔNG đụng
// tới bất kỳ key nào NestJS đang dùng.
func TestAuthnSession_AllowlistVaBlocklist(t *testing.T) {
	cfg := newConfig(t)
	rdb := newRedis(t)
	v := authn.NewVerifier(cfg, rdb)
	ctx := context.Background()

	sidPrefix := "go-authn-int-test-sid-" + randSuffix(t)

	t.Run("khong co session -> tu choi (logout/reuse detection)", func(t *testing.T) {
		sid := sidPrefix + "-no-session"
		raw := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)

		if _, err := v.VerifyForTest(ctx, raw); err == nil {
			t.Fatal("thiếu session:{sid} PHẢI bị từ chối, nhưng VerifyForTest chấp nhận")
		}
	})

	t.Run("co session, khong blocklist -> chap nhan", func(t *testing.T) {
		sid := sidPrefix + "-active"
		key := appredis.Keys.Session(sid)
		if err := rdb.Set(ctx, key, "1", time.Minute).Err(); err != nil {
			t.Fatalf("setup session key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })

		raw := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)
		user, err := v.VerifyForTest(ctx, raw)
		if err != nil {
			t.Fatalf("có session hợp lệ, không blocklist -> PHẢI được chấp nhận, nhận lỗi: %v", err)
		}
		if user.SID != sid || user.ID != "u-test" {
			t.Errorf("user = %+v, muốn SID=%s ID=u-test", user, sid)
		}
	})

	t.Run("co session VA blocklist -> tu choi (thu hoi)", func(t *testing.T) {
		sid := sidPrefix + "-revoked"
		sessKey := appredis.Keys.Session(sid)
		blockKey := appredis.Keys.BlocklistSID(sid)
		if err := rdb.Set(ctx, sessKey, "1", time.Minute).Err(); err != nil {
			t.Fatalf("setup session key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), sessKey).Err() })
		if err := rdb.Set(ctx, blockKey, "1", time.Minute).Err(); err != nil {
			t.Fatalf("setup blocklist key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), blockKey).Err() })

		token := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)
		if _, err := v.VerifyForTest(ctx, token); err == nil {
			t.Fatal("session bị blocklist PHẢI bị từ chối dù allowlist vẫn còn, nhưng VerifyForTest chấp nhận")
		}
	})
}
