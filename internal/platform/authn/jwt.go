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

// bearerToken trích token từ header Authorization, port NGUYÊN VĂN
// extractTokenFromHeader của Nest (jwt-auth.guard.ts:84-87):
//
//	const [type, token] = request.headers.authorization?.split(' ') ?? [];
//	return type === 'Bearer' ? token : undefined;
//
// Tách bằng ĐÚNG MỘT dấu cách; phần tử [0] phải đúng "Bearer" (phân biệt hoa
// thường); token là phần tử [1], có thể rỗng; phần tử [2:] bị bỏ qua. Trả ""
// nghĩa là "không có token" ⇒ Middleware() trả 401 "Token không tồn tại" (Nest
// kiểm `!token`, nên undefined và "" như nhau). KS1b đã probe Nest thật (mảng
// detail §3.1, mảng golden JWT §2.1):
//
//	"Bearer x thua"                                 ⇒ "x" (Nest nhận token)
//	"Bearer  x" (hai dấu cách), "Bearer", "Bearer " ⇒ ""
//	"bearer x", "Bearer\tx"                         ⇒ ""
//
// Bản SP0 dùng strings.CutPrefix(h, "Bearer ") nên lệch Nest ở hai ca: phần
// thừa và hai dấu cách đều ra "Token không hợp lệ". Hợp đồng HTTP đóng băng
// nên sửa theo Nest (spec SP1 §11.B). Có hiệu lực cho MỌI route Protected().
func bearerToken(r *http.Request) string {
	parts := strings.Split(r.Header.Get("Authorization"), " ")
	if len(parts) < 2 || parts[0] != "Bearer" {
		return ""
	}
	return parts[1]
}
