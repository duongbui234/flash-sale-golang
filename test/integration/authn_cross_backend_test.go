package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// Đây là bằng chứng DUY NHẤT rằng hai backend thực sự chia sẻ được state
// phiên: đăng nhập ở NestJS (:8100, KHÔNG được sửa/đăng nhập bằng Go) → Go
// phải verify được chính token đó bằng JWT_SECRET + Redis chung → session
// key mà NestJS ghi phải đọc được qua redis.Keys.Session của Go — không đi
// qua bất kỳ API nào của chính Go để tự tạo/tự xác nhận session của mình.
//
// Cố ý dùng t.Fatal (không t.Skip) khi thiếu biến môi trường: đây là task
// làm rõ ràng để chạy integration test qua `make test-int`, một skip êm ái
// ở đây không phân biệt được với PASS thật (xem newPool/newConfig).
func TestAuthn_TokenNestJS_GoVerifyDuoc(t *testing.T) {
	cfg := newConfig(t) // t.Fatal nếu -short hoặc thiếu biến môi trường chung

	nest := os.Getenv("NEST_UPSTREAM")
	if nest == "" {
		t.Fatal("NEST_UPSTREAM chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	email := os.Getenv("SMOKE_USER_EMAIL")
	pass := os.Getenv("SMOKE_USER_PASSWORD")
	if email == "" || pass == "" {
		t.Fatal("SMOKE_USER_EMAIL/SMOKE_USER_PASSWORD chưa set — xem .env.example")
	}

	body, _ := json.Marshal(map[string]string{"email": email, "password": pass})
	resp, err := http.Post(nest+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("login ở NestJS (%s): %v — NestJS có đang chạy ở :8100 không?", nest, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		var raw bytes.Buffer
		_, _ = raw.ReadFrom(resp.Body)
		t.Fatalf("login trả %d, muốn 200/201; body: %s", resp.StatusCode, raw.String())
	}

	var env struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("parse login response: %v", err)
	}
	if env.Data.AccessToken == "" {
		t.Fatal("không lấy được accessToken từ NestJS — response envelope khác mong đợi")
	}

	rdb := newRedis(t) // CÙNG Redis, CÙNG DB index mà NestJS vừa ghi session vào

	v := authn.NewVerifier(cfg, rdb)
	user, err := v.VerifyForTest(context.Background(), env.Data.AccessToken)
	if err != nil {
		t.Fatalf("Go KHÔNG verify được token do NestJS phát hành: %v", err)
	}
	if user.ID == "" || user.SID == "" {
		t.Fatalf("claims thiếu sau khi verify: %+v", user)
	}
	if user.Role == "" {
		t.Errorf("claims.Role rỗng — payload NestJS luôn có role (jwt-auth.guard.ts:10)")
	}

	// Session mà NestJS ghi (auth.service.ts, lúc login) phải đọc được bằng
	// CHÍNH key builder của Go — đây là phần chứng minh state được CHIA SẺ,
	// không phải Go tự nói chuyện với chính nó: nếu Go dùng sai DB index hay
	// sai công thức key, bước này (không phải bước verify JWT ở trên) sẽ đỏ.
	sessionKey := appredis.Keys.Session(user.SID)
	if err := rdb.Get(context.Background(), sessionKey).Err(); err != nil {
		t.Fatalf("Go không thấy %s mà NestJS ghi: %v", sessionKey, err)
	}

	fmt.Printf("OK: NestJS login sid=%s user=%s role=%s; Go verify + đọc %s thành công\n",
		user.SID, user.ID, user.Role, sessionKey)
}
