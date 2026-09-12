package authn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// User là danh tính đã verify, gắn vào context request sau khi Middleware()
// pass. Trường tương ứng { sub, role, sid } của JwtPayload bên NestJS
// (jwt-auth.guard.ts:8-14) — exp không cần giữ lại, thư viện jwt đã tự
// kiểm hết hạn lúc Parse.
type User struct {
	ID   string
	Role string
	SID  string
}

type ctxKey int

const userKey ctxKey = iota

// UserFrom đọc User đã được Middleware() gắn vào context. ok=false nghĩa là
// request này chưa qua Middleware() (route không gắn, hoặc gọi sai chỗ).
func UserFrom(ctx context.Context) (*User, bool) {
	u, ok := ctx.Value(userKey).(*User)
	return u, ok
}

// claims khớp JwtPayload của jwt-auth.guard.ts:8-14: { sub, role, sid, exp, tokenType }.
type claims struct {
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	jwt.RegisteredClaims
}

var errBadToken = errors.New("token không hợp lệ")

// parseAccessToken verify chữ ký bằng CÙNG JWT_SECRET với NestJS và bắt buộc
// tokenType == "access". Bỏ kiểm tokenType nghĩa là refresh token dùng được
// như access token — lỗ hổng leo thang thời hạn (refresh token sống lâu hơn
// access token rất nhiều).
//
// Thuật toán ký PHẢI được pin về họ HMAC trước khi tin cậy token — chấp nhận
// bất kỳ alg nào token tự khai báo trong header là lỗ hổng JWT kinh điển
// (vd. alg-confusion: đưa RS256 nhưng verify như HMAC dùng public key làm
// secret). jwt.ParseWithClaims gọi lại keyfunc VỚI token CHƯA verify chữ ký,
// nên keyfunc là nơi DUY NHẤT chặn được việc này trước khi bất kỳ byte nào
// của signature được tin.
func (v *Verifier) parseAccessToken(raw string) (*User, error) {
	var c claims
	tok, err := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("thuật toán ký không mong đợi: %v", t.Header["alg"])
		}
		return []byte(v.secret), nil
	})
	if err != nil || !tok.Valid {
		return nil, errBadToken
	}
	if c.TokenType != "access" {
		return nil, errBadToken
	}
	if c.Subject == "" || c.SID == "" {
		return nil, errBadToken
	}
	return &User{ID: c.Subject, Role: c.Role, SID: c.SID}, nil
}

// bearerToken trích token từ header Authorization, khớp
// extractTokenFromHeader (jwt-auth.guard.ts:84-87): chỉ chấp nhận scheme
// "Bearer" chính xác (case-sensitive, giống split(' ') phía NestJS).
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if after, found := strings.CutPrefix(h, "Bearer "); found {
		return after
	}
	return ""
}
