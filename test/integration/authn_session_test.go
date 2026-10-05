package integration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

// mintAccessToken ký một access token USER còn hạn 1 giờ bằng test/testauth —
// package dùng chung với replay golden `auth` của cmd/api. testauth độc lập với
// package authn (không import struct claims nội bộ của nó), nên test ở đây vẫn
// verify hành vi qua API công khai (VerifyForTest, Middleware) như một client
// bên ngoài.
func mintAccessToken(t *testing.T, secret, sub, sid string) string {
	t.Helper()
	raw, err := testauth.MintAccess(secret, sub, "USER", sid, time.Now(), time.Hour)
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
	v := authn.NewVerifier(cfg, rdb, nil)
	ctx := context.Background()

	sidPrefix := "go-authn-int-test-sid-" + randSuffix(t)

	t.Run("khong co session -> tu choi (logout/reuse detection)", func(t *testing.T) {
		sid := sidPrefix + "-no-session"
		raw := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)

		if _, err := v.VerifyForTest(ctx, raw); err == nil {
			t.Fatal("thiếu session:{sid} PHẢI bị từ chối, nhưng VerifyForTest chấp nhận")
		}
	})

	// SP2 lát 2a.0 (A19, KS2 R20): `if (!session)` của jwt-auth.guard.ts:57 coi
	// chuỗi rỗng là vắng — "" phải bị từ chối như thiếu key, không phải phiên
	// hợp lệ.
	t.Run("session la chuoi rong -> tu choi nhu thieu session", func(t *testing.T) {
		sid := sidPrefix + "-empty"
		key := appredis.Keys.Session(sid)
		if err := rdb.Set(ctx, key, "", time.Minute).Err(); err != nil {
			t.Fatalf("setup session key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })

		raw := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)
		if _, err := v.VerifyForTest(ctx, raw); err == nil {
			t.Fatal(`session:{sid} = "" PHẢI bị từ chối (Nest: if (!session)), nhưng VerifyForTest chấp nhận`)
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

	// Nest viết `if (isBlocked)` (jwt-auth.guard.ts:63): chuỗi rỗng là falsy
	// nên request QUA. Bằng chứng sống của probe: ca `blocklist-rong`
	// (scripts/probe/p-authn-blocklist.mjs; .superpowers/sdd/sp2a0/
	// probe-bang-chung.out) ⇒ 200. Port nguyên hành vi (QĐ3, spec SP2 A18/A19).
	t.Run("co session, blocklist la chuoi rong -> chap nhan nhu Nest", func(t *testing.T) {
		sid := sidPrefix + "-blocklist-rong"
		sessKey := appredis.Keys.Session(sid)
		blockKey := appredis.Keys.BlocklistSID(sid)
		if err := rdb.Set(ctx, sessKey, "1", time.Minute).Err(); err != nil {
			t.Fatalf("setup session key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), sessKey).Err() })
		if err := rdb.Set(ctx, blockKey, "", time.Minute).Err(); err != nil {
			t.Fatalf("setup blocklist key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), blockKey).Err() })

		token := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)
		if _, err := v.VerifyForTest(ctx, token); err != nil {
			t.Fatalf(`blocklist:sid:{sid} = "" PHẢI qua (Nest: if (isBlocked) falsy), nhận lỗi: %v`, err)
		}
	})
}

// TestAuthnMiddleware_SessionMessages_KhopGolden khoá NGUYÊN VĂN msg HTTP mà
// nhánh !active (nay là switch state) của Middleware() trả về — Task 20
// (golden capture) tách sessionActive (bool) thành sessionState (3 giá trị)
// để mang đúng message NestJS theo từng lý do thu hồi (R-34). Cả ba message
// đọc từ golden: phiên vắng (Nest sống), blocklist và phiên rỗng (probe
// authn-blocklist, SP2 lát 2a.0 — R-34 ĐÃ ĐÓNG: nhánh blocklist có bằng chứng
// sống KS2 L5, PT-C4).
//
// Gọi thẳng Middleware() (không qua VerifyForTest, vốn chỉ trả accept/reject
// dạng error) để khoá đúng response HTTP thật — cùng cách
// authn_redis_error_test.go đã làm cho nhánh lỗi Redis.
func TestAuthnMiddleware_SessionMessages_KhopGolden(t *testing.T) {
	cfg := newConfig(t)
	rdb := newRedis(t)
	ctx := context.Background()
	v := authn.NewVerifier(cfg, rdb, nil)

	sidPrefix := "go-authn-int-test-sid-" + randSuffix(t)

	call := func(t *testing.T, token string) *httptest.ResponseRecorder {
		t.Helper()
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
			t.Fatal("handler PHẢI KHÔNG được gọi khi session không active")
		}
		return rec
	}

	t.Run("session missing -> 401 khớp bằng chứng sống (golden authn-401-session-revoked)", func(t *testing.T) {
		sid := sidPrefix + "-missing"
		token := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)

		rec := call(t, token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, muốn 401", rec.Code)
		}
		// Bằng chứng sống thật: login user_000006@flashsale.com → logout thật
		// qua NestJS → replay access token cũ. ĐỌC THẲNG TỪ golden thay vì
		// chép tay chuỗi ra đây — chép tay khiến việc chụp lại golden sau một
		// thay đổi bên NestJS không làm gì đỏ.
		if want := goldenMsg(t, "authn-401-session-revoked"); msgOf(t, rec) != want {
			t.Errorf("msg = %q, muốn %q", msgOf(t, rec), want)
		}
	})

	t.Run("blocklisted dù allowlist còn -> 401 khớp golden authn-401-blocklisted", func(t *testing.T) {
		sid := sidPrefix + "-blocklisted"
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
		rec := call(t, token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, muốn 401", rec.Code)
		}
		// "Phiên ma" của hai refresh đồng thời (KS2 L5, PT-C4): Nest trả
		// jwt-auth.guard.ts:64 nguyên văn. Golden chụp bằng probe
		// authn-blocklist (JwtAuthGuard thật của dist) — đọc từ đó, không chép tay.
		if want := goldenMsg(t, "authn-401-blocklisted"); msgOf(t, rec) != want {
			t.Errorf("msg = %q, muốn %q", msgOf(t, rec), want)
		}
	})

	t.Run(`session = "" -> 401 khớp golden authn-401-session-rong`, func(t *testing.T) {
		sid := sidPrefix + "-empty"
		sessKey := appredis.Keys.Session(sid)
		if err := rdb.Set(ctx, sessKey, "", time.Minute).Err(); err != nil {
			t.Fatalf("setup session key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), sessKey).Err() })

		token := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)
		rec := call(t, token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, muốn 401", rec.Code)
		}
		if want := goldenMsg(t, "authn-401-session-rong"); msgOf(t, rec) != want {
			t.Errorf("msg = %q, muốn %q", msgOf(t, rec), want)
		}
	})

	// Đường HTTP của nhánh falsy: `if (isBlocked)` (jwt-auth.guard.ts:63) để
	// blocklist "" QUA — probe ca `blocklist-rong` ⇒ 200 (QĐ3, A18/A19).
	t.Run(`blocklist = "" -> handler được gọi như Nest`, func(t *testing.T) {
		sid := sidPrefix + "-blocklist-rong"
		sessKey := appredis.Keys.Session(sid)
		blockKey := appredis.Keys.BlocklistSID(sid)
		if err := rdb.Set(ctx, sessKey, "1", time.Minute).Err(); err != nil {
			t.Fatalf("setup session key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), sessKey).Err() })
		if err := rdb.Set(ctx, blockKey, "", time.Minute).Err(); err != nil {
			t.Fatalf("setup blocklist key: %v", err)
		}
		t.Cleanup(func() { _ = rdb.Del(context.Background(), blockKey).Err() })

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
		if !okCalled || rec.Code != http.StatusOK {
			t.Fatalf(`blocklist "" PHẢI qua Middleware (okCalled=%v, status=%d, body=%s)`, okCalled, rec.Code, rec.Body.String())
		}
	})
}

// test/testauth là thứ replay golden `auth` dựa vào (cmd/api, spec SP1 §11.6):
// phiên do SeedSession ghi và token do MintAccess ký phải qua được Verifier
// THẬT trên Redis thật; phiên mang đúng 5 key Nest ghi và có TTL; xoá phiên là
// token bị từ chối ngay.
func TestTestauth_PhienVaTokenQuaVerifierThat(t *testing.T) {
	cfg := newConfig(t)
	rdb := newRedis(t)
	ctx := context.Background()
	v := authn.NewVerifier(cfg, rdb, nil)

	sid := "go-authn-int-test-sid-" + randSuffix(t) + "-testauth"
	sub := "00000000-0000-7000-8000-" + randSuffix(t)[:12]
	key := appredis.Keys.Session(sid)
	now := time.Now()
	if err := testauth.SeedSession(ctx, rdb, sid, sub, "USER", now, 5*time.Minute); err != nil {
		t.Fatalf("SeedSession: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })

	raw, err := rdb.Get(ctx, key).Result()
	if err != nil {
		t.Fatalf("GET %s: %v", key, err)
	}
	var phien map[string]any
	if err := json.Unmarshal([]byte(raw), &phien); err != nil {
		t.Fatalf("giá trị phiên không phải JSON: %v", err)
	}
	if len(phien) != 5 || phien["userId"] != sub || phien["role"] != "USER" ||
		phien["createdAt"] != float64(now.UnixMilli()) {
		t.Errorf("giá trị phiên = %s; muốn 5 key của Nest, userId=%s, createdAt=%d", raw, sub, now.UnixMilli())
	}
	if ttl := rdb.TTL(ctx, key).Val(); ttl <= 0 || ttl > 5*time.Minute {
		t.Errorf("TTL phiên = %v, muốn trong (0, 5 phút]", ttl)
	}

	token, err := testauth.MintAccess(cfg.JWTSecret, sub, "USER", sid, now, 300*time.Second)
	if err != nil {
		t.Fatalf("MintAccess: %v", err)
	}
	user, err := v.VerifyForTest(ctx, token)
	if err != nil {
		t.Fatalf("token + phiên của testauth bị Verifier từ chối: %v", err)
	}
	if user.ID != sub || user.Role != "USER" || user.SID != sid {
		t.Errorf("user = %+v, muốn ID=%s Role=USER SID=%s", user, sub, sid)
	}

	hetHan, err := testauth.MintAccess(cfg.JWTSecret, sub, "USER", sid, now.Add(-time.Hour), time.Minute)
	if err != nil {
		t.Fatalf("MintAccess: %v", err)
	}
	if _, err := v.VerifyForTest(ctx, hetHan); err == nil {
		t.Error("token đã hết hạn mà Verifier vẫn nhận")
	}

	if err := rdb.Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.VerifyForTest(ctx, token); err == nil {
		t.Error("đã xoá phiên mà Verifier vẫn nhận token")
	}
}

// TestAuthnMiddleware_BearerTheoSplitCuaNest khoá cách Middleware() tách
// header Authorization theo đúng extractTokenFromHeader của Nest
// (jwt-auth.guard.ts:84-87: split(' '), phần tử [0] === 'Bearer', token là
// phần tử [1]) — với PHIÊN THẬT trong Redis, nên ca "qua" đi tới tận handler.
// KS1b đã probe Nest (mảng detail §3.1, mảng golden JWT §2.1):
//   - "Bearer <tok> thua": Nest nhận token (bỏ phần tử [2:]);
//   - "Bearer␠␠<tok>", "bearer <tok>", "Bearer\t<tok>": 401 "Token không tồn
//     tại" dù token hợp lệ và phiên còn.
func TestAuthnMiddleware_BearerTheoSplitCuaNest(t *testing.T) {
	cfg := newConfig(t)
	rdb := newRedis(t)
	ctx := context.Background()
	v := authn.NewVerifier(cfg, rdb, nil)

	sid := "go-authn-int-test-sid-" + randSuffix(t) + "-split"
	key := appredis.Keys.Session(sid)
	if err := rdb.Set(ctx, key, "1", time.Minute).Err(); err != nil {
		t.Fatalf("setup session key: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })
	token := mintAccessToken(t, cfg.JWTSecret, "u-test", sid)

	call := func(header string) (*httptest.ResponseRecorder, *authn.User) {
		var user *authn.User
		h := v.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ = authn.UserFrom(r.Context())
			w.WriteHeader(http.StatusOK)
		}))
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.Header.Set("Authorization", header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec, user
	}

	for _, tc := range []struct{ name, header string }{
		{"dạng chuẩn", "Bearer " + token},
		{"phần thừa sau token", "Bearer " + token + " thua"},
	} {
		t.Run(tc.name+" -> tới handler", func(t *testing.T) {
			rec, user := call(tc.header)
			if rec.Code != http.StatusOK || user == nil {
				t.Fatalf("status = %d, user = %+v; muốn 200 và handler thấy user", rec.Code, user)
			}
			if user.ID != "u-test" || user.SID != sid {
				t.Errorf("user = %+v, muốn ID=u-test SID=%s", user, sid)
			}
		})
	}

	for _, tc := range []struct{ name, header string }{
		{"hai dấu cách", "Bearer  " + token},
		{"scheme chữ thường", "bearer " + token},
		{"tab thay dấu cách", "Bearer\t" + token},
	} {
		t.Run(tc.name+" -> 401 Token không tồn tại", func(t *testing.T) {
			rec, user := call(tc.header)
			if rec.Code != http.StatusUnauthorized || user != nil {
				t.Fatalf("status = %d, user = %+v; muốn 401 và không gọi handler", rec.Code, user)
			}
			// Chuỗi đọc từ golden cart-401-no-token (Nest, không Authorization).
			if want := goldenMsg(t, "cart-401-no-token"); msgOf(t, rec) != want {
				t.Errorf("msg = %q, muốn %q", msgOf(t, rec), want)
			}
		})
	}
}

// goldenMsg đọc nguyên văn chuỗi `msg` từ một response NestJS ĐÃ CHỤP, thay
// vì gõ lại bằng tay ở đây.
//
// Vì sao: 10 golden trong test/golden/responses/ được chụp XONG rồi không ai
// đọc, trong khi đúng những chuỗi chúng ghim lại được chép tay vào test. Hệ
// quả là chụp lại golden sau một thay đổi bên NestJS KHÔNG làm gì đỏ cả —
// golden mới và hằng số cũ sống song song, và chỉ frontend mới phát hiện ra.
// Đọc từ file khiến golden trở thành bản sao DUY NHẤT của sự thật.
func goldenMsg(t *testing.T, id string) string {
	t.Helper()
	msg, err := golden.Msg(id)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return msg
}
