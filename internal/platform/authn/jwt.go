package authn

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// User là danh tính đã verify, gắn vào context request sau khi Middleware()
// pass. Trường tương ứng { sub, role, sid, exp } của JwtPayload bên NestJS
// (jwt-auth.guard.ts:8-14).
type User struct {
	ID   string
	Role string
	SID  string
	// Exp: claim exp đúng số JSON trong payload (giải payload thô, KHÔNG qua
	// jwt.NumericDate vì nó làm tròn theo TimePrecision); nil khi claim vắng
	// (chỉ dựng được khi có secret). Logout dùng: TTL blocklist = exp −
	// floor(now/1000) (spec SP2 §5.5).
	Exp *float64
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
//
// exp và nbf so với đồng hồ của Verifier (jwt.WithTimeFunc, spec SP2 A34),
// không với đồng hồ máy.
func (v *Verifier) parseAccessToken(raw string) (*User, error) {
	var c claims
	if err := v.kiemToken(raw, &c); err != nil {
		return nil, errBadToken
	}
	if c.TokenType != "access" {
		return nil, errBadToken
	}
	if c.Subject == "" || c.SID == "" {
		return nil, errBadToken
	}
	exp, err := expTrongPayload(raw)
	if err != nil {
		return nil, errBadToken
	}
	return &User{ID: c.Subject, Role: c.Role, SID: c.SID, Exp: exp}, nil
}

// kiemToken kiểm chữ ký, thuật toán, exp và nbf của raw rồi giải payload vào c. Đường
// chung của HTTP (parseAccessToken) và socket (XacThucSocket).
func (v *Verifier) kiemToken(raw string, c jwt.Claims) error {
	now := v.now
	if now == nil {
		now = clock.NowUTC
	}
	tok, err := jwt.ParseWithClaims(raw, c, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("thuật toán ký không mong đợi: %v", t.Header["alg"])
		}
		return []byte(v.secret), nil
	}, jwt.WithTimeFunc(now))
	if err != nil {
		return err
	}
	if !tok.Valid {
		return errBadToken
	}
	return nil
}

// expTrongPayload đọc payload thô của token đã qua chữ ký và kiểm hạn: exp và
// nbf có mặt thì phải là số JSON, như jsonwebtoken của Nest (verify.js:
// "invalid exp value", "invalid nbf value" ⇒ JwtAuthGuard 401 "Token không
// hợp lệ") — golang-jwt v5.3.1 tự nó nhận chuỗi số và null ở hai claim này
// (NumericDate đọc qua json.Number). Trả exp đúng số trong payload, nil khi
// vắng. iat không xét: Nest không kiểm iat.
func expTrongPayload(raw string) (*float64, error) {
	phan := strings.Split(raw, ".")
	if len(phan) != 3 {
		return nil, errBadToken
	}
	// golang-jwt giải đoạn payload bằng chính bảng mã này (Parser.DecodeSegment
	// mặc định), nên ra đúng byte nó đã đọc.
	b, err := base64.RawURLEncoding.DecodeString(phan[1])
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		return nil, err
	}
	for _, ten := range []string{"nbf", "exp"} {
		if x, co := m[ten]; co {
			if _, so := x.(json.Number); !so {
				return nil, fmt.Errorf("claim %s không phải số", ten)
			}
		}
	}
	so, co := m["exp"].(json.Number)
	if !co {
		return nil, nil
	}
	f, err := strconv.ParseFloat(string(so), 64)
	if err != nil {
		return nil, err
	}
	return &f, nil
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
