package authn

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-secret-khong-lien-quan-den-thuc-te"

// sign tạo token HS256 với claims tuỳ chỉnh, ký bằng testSecret — mô phỏng
// đúng những gì @nestjs/jwt (JwtService) tạo ra (jwt-config.module.ts).
func sign(t *testing.T, c claims) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("ký token thử: %v", err)
	}
	return tok
}

func validClaims() claims {
	return claims{
		Role:      "USER",
		SID:       "sid-abc-123",
		TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-1",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
}

func TestParseAccessToken_ChapNhanTokenHopLe(t *testing.T) {
	v := &Verifier{secret: testSecret}
	raw := sign(t, validClaims())

	user, err := v.parseAccessToken(raw)
	if err != nil {
		t.Fatalf("token access hợp lệ bị từ chối: %v", err)
	}
	if user.ID != "user-1" || user.Role != "USER" || user.SID != "sid-abc-123" {
		t.Errorf("user = %+v, muốn ID=user-1 Role=USER SID=sid-abc-123", user)
	}
}

// R-tokenType: refresh token KHÔNG được dùng như access token — nếu bỏ kiểm
// tokenType, một refresh token (sống lâu hơn nhiều) sẽ leo thang thành access
// token. Đây là bằng chứng bằng test, không phải suy luận từ đọc code.
func TestParseAccessToken_TuChoiRefreshToken(t *testing.T) {
	v := &Verifier{secret: testSecret}
	c := validClaims()
	c.TokenType = "refresh"
	raw := sign(t, c)

	if _, err := v.parseAccessToken(raw); err == nil {
		t.Fatal("refresh token PHẢI bị từ chối khi dùng làm access token, nhưng được chấp nhận")
	}
}

func TestParseAccessToken_TuChoiTokenTypeRong(t *testing.T) {
	v := &Verifier{secret: testSecret}
	c := validClaims()
	c.TokenType = ""
	raw := sign(t, c)

	if _, err := v.parseAccessToken(raw); err == nil {
		t.Fatal("token thiếu tokenType PHẢI bị từ chối")
	}
}

// R-alg: chữ ký phải được verify bằng CÙNG JWT_SECRET; sai secret phải bị từ chối.
func TestParseAccessToken_TuChoiSaiSecret(t *testing.T) {
	v := &Verifier{secret: testSecret}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims()).SignedString([]byte("secret-khac"))
	if err != nil {
		t.Fatalf("ký token thử: %v", err)
	}
	if _, err := v.parseAccessToken(tok); err == nil {
		t.Fatal("token ký sai secret PHẢI bị từ chối")
	}
}

// R-pin-alg: pin thuật toán ký — classic JWT hole là chấp nhận bất kỳ alg nào
// header khai báo. Ký bằng RS256 (không phải HMAC) rồi thử verify: phải bị
// từ chối NGAY TỪ keyfunc (không phải vì sai key, mà vì sai họ thuật toán),
// mô phỏng tấn công alg-confusion.
func TestParseAccessToken_TuChoiThuatToanKhacHMAC(t *testing.T) {
	v := &Verifier{secret: testSecret}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("sinh khoá RSA thử: %v", err)
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodRS256, validClaims()).SignedString(rsaKey)
	if err != nil {
		t.Fatalf("ký RS256 thử: %v", err)
	}
	if _, err := v.parseAccessToken(raw); err == nil {
		t.Fatal("token ký bằng RS256 (không phải HMAC) PHẢI bị từ chối")
	}
}

func TestParseAccessToken_TuChoiThieuSub(t *testing.T) {
	v := &Verifier{secret: testSecret}
	c := validClaims()
	c.RegisteredClaims.Subject = ""
	raw := sign(t, c)
	if _, err := v.parseAccessToken(raw); err == nil {
		t.Fatal("token thiếu sub PHẢI bị từ chối")
	}
}

func TestParseAccessToken_TuChoiThieuSid(t *testing.T) {
	v := &Verifier{secret: testSecret}
	c := validClaims()
	c.SID = ""
	raw := sign(t, c)
	if _, err := v.parseAccessToken(raw); err == nil {
		t.Fatal("token thiếu sid PHẢI bị từ chối")
	}
}

func TestParseAccessToken_TuChoiHetHan(t *testing.T) {
	v := &Verifier{secret: testSecret}
	c := validClaims()
	c.RegisteredClaims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	raw := sign(t, c)
	if _, err := v.parseAccessToken(raw); err == nil {
		t.Fatal("token đã hết hạn PHẢI bị từ chối")
	}
}

// Bảng ca của extractTokenFromHeader (jwt-auth.guard.ts:84-87):
//
//	const [type, token] = request.headers.authorization?.split(' ') ?? [];
//	return type === 'Bearer' ? token : undefined;
//
// Các ca gửi được qua dây đã probe trên Nest thật (KS1b mảng detail §3.1,
// mảng golden JWT §2.1): "" ở đây là 401 "Token không tồn tại" bên Nest,
// chuỗi khác rỗng là token được đưa đi verify.
//
// NGOẠI LỆ hai ca OWS đầu/cuối — " Bearer x" và "Bearer x " — KHÔNG probe
// được qua dây: parser HTTP của cả Node lẫn Go cắt optional whitespace quanh
// giá trị header, nên Nest không bao giờ thấy dạng đó. Hai dòng ấy chỉ khoá
// HÀM THUẦN bearerToken khớp split(' ') của jwt-auth.guard.ts, không phải một
// hành vi đã quan sát trên Nest (T1(b) của review cuối).
func TestBearerToken(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{"bearer hợp lệ", "Bearer abc.def.ghi", "abc.def.ghi"},
		{"thiếu header", "", ""},
		{"sai scheme", "Basic abc", ""},
		{"scheme chữ thường", "bearer x", ""},
		{"scheme chữ HOA", "BEARER x", ""},
		{"chỉ có scheme", "Bearer", ""},
		{"thiếu token sau Bearer", "Bearer ", ""},
		{"hai dấu cách: phần tử [1] rỗng", "Bearer  x", ""},
		{"tab không phải dấu cách: cả chuỗi là phần tử [0]", "Bearer\tx", ""},
		{"dấu cách đứng đầu: phần tử [0] rỗng", " Bearer x", ""},
		{"phần thừa sau token bị bỏ qua", "Bearer x thua", "x"},
		{"nhiều phần thừa", "Bearer x thua nua", "x"},
		{"dấu cách cuối sau token", "Bearer x ", "x"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				r.Header.Set("Authorization", tc.header)
			}
			if got := bearerToken(r); got != tc.want {
				t.Errorf("bearerToken() = %q, want %q", got, tc.want)
			}
		})
	}
}
