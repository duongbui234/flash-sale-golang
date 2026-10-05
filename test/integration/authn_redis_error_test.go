package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// R-35: một lỗi Redis THẬT (vd instance đang chết, hoặc — như ở đây, dùng để
// mô phỏng lỗi mà không cần tắt Redis thật — key bị giữ bởi kiểu dữ liệu sai)
// PHẢI được phân biệt với "không có session". Hai hướng sai không đối xứng:
// coi outage là "không có session" đăng xuất tất cả mọi người (dở nhưng an
// toàn); coi outage là "có session" (fail open) là một lỗ hổng bảo mật thật
// sự — request không xác thực sẽ lọt qua. Test này ép một lỗi Redis THẬT
// (không mock) bằng cách LPUSH lên đúng key mà GET session sẽ đọc, khiến GET
// trả về WRONGTYPE thay vì (nil, ErrNil) — rồi xác nhận Middleware() trả 500,
// không phải 401.
//
// Dùng sid tự đặt, dọn dẹp bằng t.Cleanup, không đụng key nào của NestJS.
func TestAuthnMiddleware_LoiRedisThuc_Tra500KhongPhai401(t *testing.T) {
	cfg := newConfig(t)
	rdb := newRedis(t)
	ctx := context.Background()

	sid := "go-authn-int-test-sid-" + randSuffix(t) + "-wrongtype"
	key := appredis.Keys.Session(sid)

	// LPUSH lên một key CHƯA TỪNG TỒN TẠI biến nó thành kiểu list. GET (mà
	// sessionActive dùng) trên key kiểu list trả lỗi WRONGTYPE — một lỗi
	// Redis THẬT, không phải cache miss (goredis.Nil).
	if err := rdb.LPush(ctx, key, "khong-phai-session-that").Err(); err != nil {
		t.Fatalf("setup key sai kiểu: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })

	// Xác nhận tiền đề: GET trên key này thực sự trả lỗi khác goredis.Nil,
	// không phải test tự dựng giả định sai.
	if err := rdb.Get(ctx, key).Err(); err == nil {
		t.Fatal("tiền đề sai: GET trên key kiểu list phải lỗi, nhưng không lỗi")
	}

	v := authn.NewVerifier(cfg, rdb, nil)
	token := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)

	okCalled := false
	h := v.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	if okCalled {
		t.Fatal("handler PHẢI KHÔNG được gọi khi sessionActive lỗi")
	}
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, muốn 500 (lỗi Redis thật) — 401 ở đây nghĩa là lỗi bị nuốt thành \"không có session\", có thể fail-open nếu logic bị đảo ngược", rec.Code)
	}
}
