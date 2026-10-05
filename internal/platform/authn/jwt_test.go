package authn

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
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

// kyPayload ký HS256 header chuẩn của Nest + payload JSON THÔ bằng testSecret:
// dựng được payload mà struct hay MapClaims không ghi ra (số dạng mũ, chuỗi ở
// chỗ số, null).
func kyPayload(t *testing.T, payload string) string {
	t.Helper()
	b64 := base64.RawURLEncoding
	kyTren := b64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + b64.EncodeToString([]byte(payload))
	chuKy, err := jwt.SigningMethodHS256.Sign(kyTren, []byte(testSecret))
	if err != nil {
		t.Fatal(err)
	}
	return kyTren + "." + b64.EncodeToString(chuKy)
}

// dongHoCoDinh trả đồng hồ luôn ở mốc ms.
func dongHoCoDinh(ms int64) func() time.Time {
	return func() time.Time { return time.UnixMilli(ms).UTC() }
}

// Spec SP2 A34 (§4.1): Verifier so exp với đồng hồ TIÊM VÀO (jwt.WithTimeFunc),
// không với đồng hồ máy. jsonwebtoken của Nest: hết hạn khi
// floor(now/1000) >= exp; golang-jwt: hết hạn khi now >= exp — với exp nguyên
// giây hai luật trùng nhau ở mọi mốc ms. exp ở đây đã qua so với đồng hồ thật
// (2026-09-29), nên ca "còn hạn" chỉ xanh khi Verifier dùng đồng hồ tiêm.
func TestParseAccessToken_DongHoTiem_BienExp(t *testing.T) {
	const exp = 1790675283
	raw := kyPayload(t, `{"sub":"user-1","role":"USER","sid":"sid-1","tokenType":"access","iat":1790674383,"exp":1790675283}`)
	for _, tc := range []struct {
		ms   int64
		conH bool
	}{
		{exp*1000 - 900_000, true},
		{exp*1000 - 1000, true},
		{exp*1000 - 1, true},
		{exp * 1000, false},
		{exp*1000 + 1, false},
		{exp*1000 + 999, false},
		{exp*1000 + 1000, false},
	} {
		v := NewVerifier(&config.Config{JWTSecret: testSecret}, nil, dongHoCoDinh(tc.ms))
		_, err := v.parseAccessToken(raw)
		if (err == nil) != tc.conH {
			t.Errorf("now = exp*1000%+d ms: err = %v, muốn còn hạn = %v", tc.ms-exp*1000, err, tc.conH)
		}
	}
}

// nbf tương lai cũng đo bằng đồng hồ tiêm: Nest từ chối khi nbf >
// floor(now/1000) (jwt not active).
func TestParseAccessToken_DongHoTiem_Nbf(t *testing.T) {
	raw := kyPayload(t, `{"sub":"user-1","role":"USER","sid":"sid-1","tokenType":"access","nbf":1790675283,"exp":1790676183}`)
	for _, tc := range []struct {
		ms int64
		ok bool
	}{{1790675283000 - 1, false}, {1790675283000, true}, {1790675283500, true}} {
		v := NewVerifier(&config.Config{JWTSecret: testSecret}, nil, dongHoCoDinh(tc.ms))
		if _, err := v.parseAccessToken(raw); (err == nil) != tc.ok {
			t.Errorf("now = %d ms: err = %v, muốn hợp lệ = %v", tc.ms, err, tc.ok)
		}
	}
}

// ID-028 mở rộng (exp/nbf lẻ giây, mọi route Protected — kể cả hai lượt JWT
// của logout): golang-jwt v5.3.1 đọc NumericDate rồi cắt về giây
// (newNumericDateFromSeconds → NewNumericDate: Truncate(TimePrecision = 1 s);
// so ở jwt.go:74-79 qua jwt.WithTimeFunc), còn jsonwebtoken của Nest so số
// thực với floor(now/1000): hết hạn khi floor(now/1000) >= exp, chưa hiệu lực
// khi nbf > floor(now/1000). Khoá hành vi Go với đồng hồ cố định:
//   - exp = E,5: Go từ chối từ E (sớm hơn exp 0,5 s < 1 s), Node từ E + 1;
//   - nbf = N,5: Go nhận từ N (sớm hơn nbf 0,5 s < 1 s), Node từ N + 1.
//
// Lệch đúng ở cửa sổ [E, E + 1) và [N, N + 1). Token Nest phát có exp/nbf
// nguyên giây nên chỉ token tự dựng (có secret) chạm được. Refresh không lệch:
// DocRefresh so số thực (TestDocRefresh_KhopCorpusNode).
func TestParseAccessToken_DongHoTiem_ExpNbfLeGiay_ID028(t *testing.T) {
	const e, n = int64(1790675283), int64(1790675283)
	// nodeNhan: luật jsonwebtoken với exp/nbf (giây, số thực; 0 = vắng).
	nodeNhan := func(ms int64, exp, nbf float64) bool {
		giay := float64(ms / 1000)
		return (exp == 0 || giay < exp) && (nbf == 0 || nbf <= giay)
	}
	for _, tc := range []struct {
		ten      string
		payload  string
		exp, nbf float64
		ms       int64
		goNhan   bool
	}{
		{"exp-le/truoc-E", `"exp":1790675283.5`, 1790675283.5, 0, e*1000 - 1, true},
		{"exp-le/E", `"exp":1790675283.5`, 1790675283.5, 0, e * 1000, false},
		{"exp-le/E+499ms", `"exp":1790675283.5`, 1790675283.5, 0, e*1000 + 499, false},
		{"exp-le/E+500ms", `"exp":1790675283.5`, 1790675283.5, 0, e*1000 + 500, false},
		{"exp-le/E+999ms", `"exp":1790675283.5`, 1790675283.5, 0, e*1000 + 999, false},
		{"exp-le/E+1", `"exp":1790675283.5`, 1790675283.5, 0, (e + 1) * 1000, false},
		{"nbf-le/truoc-N", `"exp":1790679999,"nbf":1790675283.5`, 1790679999, 1790675283.5, n*1000 - 1, false},
		{"nbf-le/N", `"exp":1790679999,"nbf":1790675283.5`, 1790679999, 1790675283.5, n * 1000, true},
		{"nbf-le/N+500ms", `"exp":1790679999,"nbf":1790675283.5`, 1790679999, 1790675283.5, n*1000 + 500, true},
		{"nbf-le/N+999ms", `"exp":1790679999,"nbf":1790675283.5`, 1790679999, 1790675283.5, n*1000 + 999, true},
		{"nbf-le/N+1", `"exp":1790679999,"nbf":1790675283.5`, 1790679999, 1790675283.5, (n + 1) * 1000, true},
	} {
		raw := kyPayload(t, `{"sub":"user-1","role":"USER","sid":"sid-1","tokenType":"access","iat":1790670000,`+tc.payload+`}`)
		v := NewVerifier(&config.Config{JWTSecret: testSecret}, nil, dongHoCoDinh(tc.ms))
		_, err := v.parseAccessToken(raw)
		if (err == nil) != tc.goNhan {
			t.Errorf("%s: Go nhận = %v (err %v), muốn %v", tc.ten, err == nil, err, tc.goNhan)
		}
		// Cửa sổ lệch Node ⇔ mốc trong [E, E+1) hay [N, N+1).
		trongCuaSo := (tc.nbf == 0 && tc.ms >= e*1000 && tc.ms < (e+1)*1000) ||
			(tc.nbf != 0 && tc.ms >= n*1000 && tc.ms < (n+1)*1000)
		if lech := nodeNhan(tc.ms, tc.exp, tc.nbf) != tc.goNhan; lech != trongCuaSo {
			t.Errorf("%s: Go %v, Node %v — lệch = %v, muốn lệch đúng trong cửa sổ một giây (%v)",
				tc.ten, tc.goNhan, nodeNhan(tc.ms, tc.exp, tc.nbf), lech, trongCuaSo)
		}
	}
}

// now nil ⇒ clock.NowUTC (đồng hồ thật): token còn hạn theo giờ thật qua,
// token hết hạn theo giờ thật bị từ chối.
func TestNewVerifier_NowNil_DongHoThat(t *testing.T) {
	v := NewVerifier(&config.Config{JWTSecret: testSecret}, nil, nil)
	c := validClaims() // exp = time.Now() + 1h
	if _, err := v.parseAccessToken(sign(t, c)); err != nil {
		t.Errorf("token còn hạn theo giờ thật bị từ chối: %v", err)
	}
	c.RegisteredClaims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Second))
	if _, err := v.parseAccessToken(sign(t, c)); err == nil {
		t.Error("token hết hạn theo giờ thật phải bị từ chối")
	}
}

// User.Exp là số JSON của claim exp trong payload, nguyên giá trị — logout
// tính TTL blocklist là exp − floor(now/1000) (spec SP2 §5.5) — không qua
// jwt.NumericDate (làm tròn theo TimePrecision = 1 s). Vắng ⇒ nil (golang-jwt
// không đòi exp, như jsonwebtoken).
func TestParseAccessToken_UserExp(t *testing.T) {
	v := NewVerifier(&config.Config{JWTSecret: testSecret}, nil, dongHoCoDinh(1790675283159))
	for _, tc := range []struct {
		exp  string // "" = không có claim exp
		muon float64
	}{
		{"1790676183", 1790676183},
		{"1790676183.75", 1790676183.75},
		{"1.79067618375e9", 1790676183.75},
		{"", 0},
	} {
		p := `{"sub":"user-1","role":"USER","sid":"sid-1","tokenType":"access","iat":1790675283`
		if tc.exp != "" {
			p += `,"exp":` + tc.exp
		}
		u, err := v.parseAccessToken(kyPayload(t, p+`}`))
		if err != nil {
			t.Fatalf("exp %q: %v", tc.exp, err)
		}
		if tc.exp == "" {
			if u.Exp != nil {
				t.Errorf("không có exp: User.Exp = %v, muốn nil", *u.Exp)
			}
			continue
		}
		if u.Exp == nil || *u.Exp != tc.muon {
			t.Errorf("exp %s: User.Exp = %v, muốn %v", tc.exp, u.Exp, tc.muon)
		}
	}
}

// exp hay nbf có mặt mà không phải số JSON ⇒ từ chối như jsonwebtoken của
// Nest ("invalid exp value", "invalid nbf value" ⇒ JwtAuthGuard 401 "Token
// không hợp lệ"). golang-jwt v5.3.1 tự nó nhận chuỗi số và null ở exp/nbf
// (NumericDate đọc qua json.Number), nên Verifier kiểm thêm trên payload thô.
// iat không đổi: Nest không kiểm iat (spec SP2 §4.2).
func TestParseAccessToken_ExpNbfKhongPhaiSo_TuChoi(t *testing.T) {
	v := NewVerifier(&config.Config{JWTSecret: testSecret}, nil, dongHoCoDinh(1790675283159))
	dau := `{"sub":"user-1","role":"USER","sid":"sid-1","tokenType":"access"`
	for _, p := range []string{
		dau + `,"exp":"9999999999"}`,
		dau + `,"exp":null}`,
		dau + `,"exp":"1790676183"}`,
		dau + `,"exp":1790676183,"nbf":"0"}`,
		dau + `,"exp":1790676183,"nbf":null}`,
	} {
		if u, err := v.parseAccessToken(kyPayload(t, p)); err == nil {
			t.Errorf("%s: được chấp nhận (User.Exp = %v), muốn từ chối", p, u.Exp)
		}
	}
	for _, p := range []string{
		dau + `,"exp":1790676183,"nbf":0}`,
		dau + `,"exp":1790676183,"iat":"123"}`,
		dau + `,"exp":1790676183,"iat":null}`,
	} {
		if _, err := v.parseAccessToken(kyPayload(t, p)); err != nil {
			t.Errorf("%s: bị từ chối (%v), muốn nhận", p, err)
		}
	}
}
