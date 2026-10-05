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
// crossBackendEnv là CÔNG TẮC OPT-IN của test này.
//
// Vì sao cần: test này phụ thuộc một NestJS ĐANG CHẠY ở :8100 — một thứ
// không tồn tại và không thể tồn tại trên CI runner. Bản trước t.Fatal khi
// thiếu NEST_UPSTREAM/SMOKE_USER_*, nên job `integration` của CI (vốn không
// set biến nào trong ba biến đó) chỉ có thể ĐỎ VĨNH VIỄN. Một job bắt buộc
// đỏ vĩnh viễn tệ hơn không có job: nó dạy mọi người phớt lờ CI, và thứ bị
// phớt lờ cùng nó là schema-drift gate.
//
// Ranh giới với R-22 (skip→fatal): R-22 chốt rằng một skip ÊM không được
// phép đọc như một PASS — KHÔNG chốt rằng test phải đỏ ở nơi phụ thuộc của
// nó không thể có mặt. Công tắc này giữ đúng cả hai vế:
//   - BẬT (RUN_CROSS_BACKEND=1) mà thiếu cấu hình / NestJS chết ⇒ t.Fatal,
//     kêu to. Người đã tường minh yêu cầu chạy nó phải thấy nó hỏng.
//   - TẮT ⇒ skip, nhưng skip NÓI RÕ nó đã không kiểm điều gì, chứ không
//     lặng lẽ tính vào cột PASS.
const crossBackendEnv = "RUN_CROSS_BACKEND"

func TestAuthn_TokenNestJS_GoVerifyDuoc(t *testing.T) {
	if os.Getenv(crossBackendEnv) == "" {
		t.Skipf("BỎ QUA: %s chưa bật.\n"+
			"  CHƯA KIỂM: NestJS(:8100) phát hành access token → Go verify được "+
			"bằng JWT_SECRET dùng chung, và session:{sid} NestJS ghi vào Redis "+
			"đọc được bằng key builder của Go. Đây là BẰNG CHỨNG DUY NHẤT hai "+
			"backend chia sẻ được state phiên — chưa có gì thay thế nó.\n"+
			"  Chạy: NestJS sống ở :8100 rồi `set -a && . .env && set +a && make test-int`.",
			crossBackendEnv)
	}

	cfg := newConfig(t) // t.Fatal nếu -short hoặc thiếu biến môi trường chung

	// Từ đây trở xuống dùng t.Fatal chứ không t.Skip: công tắc đã BẬT nghĩa
	// là người gọi tường minh yêu cầu chạy test này, nên mọi thứ thiếu là
	// lỗi setup và phải kêu to (đúng tinh thần newPool/newConfig).
	nest := os.Getenv("NEST_UPSTREAM")
	if nest == "" {
		t.Fatalf("%s đã bật nhưng NEST_UPSTREAM chưa set — chạy: set -a && . .env && set +a && make test-int", crossBackendEnv)
	}
	email := os.Getenv("SMOKE_USER_EMAIL")
	pass := os.Getenv("SMOKE_USER_PASSWORD")
	if email == "" || pass == "" {
		t.Fatalf("%s đã bật nhưng SMOKE_USER_EMAIL/SMOKE_USER_PASSWORD chưa set — "+
			"giá trị thật nằm ở .env (gitignore), KHÔNG ở .env.example", crossBackendEnv)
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

	v := authn.NewVerifier(cfg, rdb, nil)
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
