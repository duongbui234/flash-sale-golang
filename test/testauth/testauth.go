// Package testauth dựng danh tính GIẢ cho test đi qua authn.Verifier THẬT: một
// access token ký HS256 đúng dạng NestJS phát, và phiên session:<sid> trong
// Redis đúng dạng NestJS ghi. Dùng ở test/integration (authn) và ở replay
// golden `auth` của cmd/api (spec SP1 §11.6).
//
// Cùng mẫu với test/testdb: file không phải _test.go, nhưng chỉ file test
// import package này — nó không bao giờ đi vào binary production.
//
// Thời điểm `now` do bên gọi truyền vào (clock.NowUTC() hay time.Now() của
// file _test.go): package này không tự đọc đồng hồ.
//
// KHÔNG đăng nhập thật, KHÔNG đụng key nào của NestJS: bên gọi chọn sid không
// thể trùng sid thật (sid của Nest là UUID; test dùng tiền tố "go-…") và tự
// DEL key khi xong.
package testauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"

	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// payloadAccess: payload access token của Nest, ĐÚNG THỨ TỰ key Nest ký
// (KS1b mảng golden JWT §1.2): sub, role, sid, tokenType, iat, exp.
// encoding/json ghi field theo thứ tự khai, nên thứ tự ở đây là thứ tự trên dây.
type payloadAccess struct {
	Sub       string `json:"sub"`
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	Iat       int64  `json:"iat"`
	Exp       int64  `json:"exp"`
}

// headerHS256 là header JWT mà @nestjs/jwt (jsonwebtoken) phát cho HS256.
const headerHS256 = `{"alg":"HS256","typ":"JWT"}`

// MintAccess ký HS256 {sub, role, sid, tokenType:"access", iat, exp} — đúng thứ tự key payload của Nest.
// iat = now, exp = now + ttl (giây Unix); ttl âm cho một token đã hết hạn.
func MintAccess(secret, sub, role, sid string, now time.Time, ttl time.Duration) (string, error) {
	payload, err := json.Marshal(payloadAccess{
		Sub: sub, Role: role, SID: sid, TokenType: "access",
		Iat: now.Unix(), Exp: now.Add(ttl).Unix(),
	})
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding
	kyTren := b64.EncodeToString([]byte(headerHS256)) + "." + b64.EncodeToString(payload)
	chuKy, err := jwt.SigningMethodHS256.Sign(kyTren, []byte(secret))
	if err != nil {
		return "", err
	}
	return kyTren + "." + b64.EncodeToString(chuKy), nil
}

// payloadRefresh: payload refresh token của Nest, ĐÚNG THỨ TỰ key Nest ký
// (auth.service.ts:203; KS2 M2 §1.1): sub, sid, tokenType, iat, exp — không
// có role.
type payloadRefresh struct {
	Sub       string `json:"sub"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	Iat       int64  `json:"iat"`
	Exp       int64  `json:"exp"`
}

// MintRefresh ký HS256 {sub, sid, tokenType:"refresh", iat, exp} — đúng thứ tự key payload của Nest.
// iat = now, exp = now + ttl (giây Unix); ttl âm cho một token đã hết hạn.
// Cài đặt riêng, không gọi bộ ký của internal/platform/authn (spec SP2 A33):
// test so token của authn.KyRefresh với token này, một lỗi ở bộ ký production
// không tự xác nhận chính nó. Như MintAccess, payload qua json.Marshal nên chỉ
// trùng byte Nest khi chuỗi không chứa <, >, &, U+2028, U+2029.
func MintRefresh(secret, sub, sid string, now time.Time, ttl time.Duration) (string, error) {
	payload, err := json.Marshal(payloadRefresh{
		Sub: sub, SID: sid, TokenType: "refresh",
		Iat: now.Unix(), Exp: now.Add(ttl).Unix(),
	})
	if err != nil {
		return "", err
	}
	return KyTho("HS256", secret, []byte(headerHS256), payload)
}

// KyTho ký đúng byte header/payload cho sẵn (thứ tự key do bên gọi định):
// "<base64url(headerJSON)>.<base64url(payloadJSON)>.<chữ ký>", base64url không
// đệm. alg chọn thuật toán của CHỮ KÝ, độc lập với "alg" ghi trong headerJSON:
// "HS256", "HS384", "HS512" ⇒ HMAC tương ứng trên byte của secret; "none" ⇒
// phần chữ ký rỗng (chuỗi kết thúc bằng "."). Dùng dựng lại token của corpus
// testdata/jwt-verify.jsonl (internal/platform/authn) và của golden. Không
// kiểm headerJSON, payloadJSON có phải JSON không: corpus cần cả byte hỏng.
func KyTho(alg, secret string, headerJSON, payloadJSON []byte) (string, error) {
	b64 := base64.RawURLEncoding
	kyTren := b64.EncodeToString(headerJSON) + "." + b64.EncodeToString(payloadJSON)
	var m jwt.SigningMethod
	switch alg {
	case "none":
		return kyTren + ".", nil
	case "HS256":
		m = jwt.SigningMethodHS256
	case "HS384":
		m = jwt.SigningMethodHS384
	case "HS512":
		m = jwt.SigningMethodHS512
	default:
		return "", fmt.Errorf("testauth.KyTho: alg %q không hỗ trợ (HS256, HS384, HS512, none)", alg)
	}
	chuKy, err := m.Sign(kyTren, []byte(secret))
	if err != nil {
		return "", err
	}
	return kyTren + "." + b64.EncodeToString(chuKy), nil
}

// phien: giá trị của session:<sid> như auth.service.ts ghi lúc login (KS1b
// mảng golden JWT §1.3); ba mốc thời gian là mili giây Unix.
type phien struct {
	UserID     string `json:"userId"`
	Role       string `json:"role"`
	CreatedAt  int64  `json:"createdAt"`
	LastAuthAt int64  `json:"lastAuthAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
}

func giaTriPhien(sub, role string, now time.Time) (string, error) {
	ms := now.UnixMilli()
	raw, err := json.Marshal(phien{UserID: sub, Role: role, CreatedAt: ms, LastAuthAt: ms, LastSeenAt: ms})
	return string(raw), err
}

// SeedSession SET session:<sid> = JSON {"userId","role","createdAt","lastAuthAt","lastSeenAt"} (ms) với TTL.
// Key dựng bằng appredis.Keys.Session — đúng key Verifier đọc. Bên gọi tự DEL
// key khi test xong (t.Cleanup); TTL chỉ là lưới đỡ khi test bị giết giữa chừng.
func SeedSession(ctx context.Context, rdb *goredis.Client, sid, sub, role string, now time.Time, ttl time.Duration) error {
	v, err := giaTriPhien(sub, role, now)
	if err != nil {
		return err
	}
	return rdb.Set(ctx, appredis.Keys.Session(sid), v, ttl).Err()
}
