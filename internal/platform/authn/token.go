// internal/platform/authn/token.go
package authn

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// Hạn của hai token Nest phát (auth.service.ts:204-207): '15m' cứng ở lời ký
// access (đè JWT_ACCESS_EXP của JwtConfigModule) và '7d' cho refresh.
const (
	HanAccessGiay  int64 = 900
	HanRefreshGiay int64 = 604800
)

// headerJWT là header jsonwebtoken 9.0.3 phát cho HS256: alg rồi typ, không
// kid (sign.js: kid undefined bị JSON.stringify bỏ).
const headerJWT = `{"alg":"HS256","typ":"JWT"}`

// payloadAccess, payloadRefresh: đúng thứ tự key của object literal ở
// auth.service.ts:202-203, rồi iat, exp do jsonwebtoken thêm (sign.js). Thứ
// tự field là thứ tự trên dây; KHÔNG nhúng jwt.RegisteredClaims (đổi thứ tự
// thành role, sid, tokenType, sub, exp, iat — KS2 KC-K4).
type payloadAccess struct {
	Sub       string `json:"sub"`
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	Iat       int64  `json:"iat"`
	Exp       int64  `json:"exp"`
}

type payloadRefresh struct {
	Sub       string `json:"sub"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	Iat       int64  `json:"iat"`
	Exp       int64  `json:"exp"`
}

// KyAccess ký access token trùng byte jwtService.sign(accessPayload,
// {expiresIn: '15m'}) của Nest (spec SP2 §4.1): header headerJWT, payload
// {sub, role, sid, tokenType:"access", iat, exp} theo byte JSON.stringify
// (jsonJS), iat = now.Unix() (= floor(Date.now()/1000) của sign.js), exp =
// iat + HanAccessGiay, HMAC-SHA256 trên byte của secret, base64url không đệm.
//
// now là MỘT lần đọc đồng hồ của bên gọi (A34): Nest đọc Date.now riêng cho
// từng lời ký, nên bên gọi truyền now() mới cho mỗi token.
func KyAccess(secret, sub, role, sid string, now time.Time) string {
	iat := now.Unix()
	return kyHS256(secret, phaiJSONJS(payloadAccess{
		Sub: sub, Role: role, SID: sid, TokenType: "access", Iat: iat, Exp: iat + HanAccessGiay,
	}))
}

// KyRefresh ký refresh token như jwtService.sign(refreshPayload, {secret:
// JWT_REFRESH_SECRET, expiresIn: '7d'}): payload {sub, sid,
// tokenType:"refresh", iat, exp} (không role), exp = iat + HanRefreshGiay.
// Luật còn lại như KyAccess.
func KyRefresh(secret, sub, sid string, now time.Time) string {
	iat := now.Unix()
	return kyHS256(secret, phaiJSONJS(payloadRefresh{
		Sub: sub, SID: sid, TokenType: "refresh", Iat: iat, Exp: iat + HanRefreshGiay,
	}))
}

// phaiJSONJS: jsonJS của payload chỉ có chuỗi và số nguyên không lỗi được
// (json.Marshal luôn ra UTF-8 hợp lệ mà Normalize đọc được).
func phaiJSONJS(v any) []byte {
	b, err := jsonJS(v)
	if err != nil {
		panic(fmt.Sprintf("authn: jsonJS của payload JWT: %v", err))
	}
	return b
}

var b64URL = base64.RawURLEncoding

func kyHS256(secret string, payload []byte) string {
	vao := b64URL.EncodeToString([]byte(headerJWT)) + "." + b64URL.EncodeToString(payload)
	return vao + "." + chuKyHMAC(sha256.New, secret, vao)
}

// chuKyHMAC: createHmacSigner của jwa 2.0.1 — HMAC trên byte UTF-8 của chuỗi
// vào, base64url không đệm.
func chuKyHMAC(h func() hash.Hash, secret, vao string) string {
	m := hmac.New(h, []byte(secret))
	m.Write([]byte(vao))
	return b64URL.EncodeToString(m.Sum(nil))
}

// RefreshClaims là phần payload refresh mà luồng refresh dùng. Sub, SID là
// chuỗi khác rỗng của claim; "" khi claim vắng, không phải chuỗi JSON, hay
// là chuỗi rỗng — bên gọi trả 401 "Phiên đăng nhập đã bị thu hồi" và không
// chạm Redis (ID-028; Nest ghép thẳng giá trị vào key: session:undefined…).
type RefreshClaims struct {
	Sub string
	SID string
}

var (
	// ErrRefreshHong: mọi lỗi verifyAsync của jsonwebtoken 9.0.3 (chuỗi
	// không phải JWT, alg ngoài HS256/384/512, sai chữ ký, hết hạn, nbf tương
	// lai, exp/nbf không phải số, payload null…). Nest không map chúng sang
	// HttpException nên trả 500 (NB-033).
	ErrRefreshHong = errors.New("refresh token hỏng")
	// ErrRefreshSaiLoai: chữ ký và hạn đúng nhưng tokenType !== "refresh" ⇒ 401
	// "Refresh token không hợp lệ" (auth.service.ts:164-166).
	ErrRefreshSaiLoai = errors.New("refresh token sai loại")
)

// DocRefresh = jwtService.verifyAsync(raw, {secret}) của @nestjs/jwt 11.0.2
// (jsonwebtoken 9.0.3, jws 4.0.1, jwa 2.0.1) rồi kiểm tokenType của
// auth.service.ts:161-166 (spec SP2 §4.1 "Verify refresh", A40). Không dùng
// golang-jwt: nó khác jsonwebtoken ở alg, kiểu claim, cách đọc header,
// payload. Bảng phân loại khoá bằng corpus testdata/jwt-verify.jsonl
// (scripts/probe/p-jwt-verify.mjs).
//
// Token qua khi, theo thứ tự của verify.js (thứ tự không đổi lớp kết quả: mọi
// lỗi đều là ErrRefreshHong):
//  1. đúng ba đoạn tách bằng "."; khớp JWS_REGEX của jws (hai đoạn đầu khác
//     rỗng, mọi ký tự thuộc bảng base64url, chữ ký có thể rỗng);
//  2. header = JSON.parse của đoạn đầu giải base64 rồi đọc latin1, là object;
//  3. header.typ === "JWT" ⇒ payload = JSON.parse(UTF-8 của đoạn hai), lỗi ⇒
//     hỏng; ngược lại payload là chuỗi đó. Rồi (decode.js) payload là chuỗi thì
//     thử JSON.parse lần nữa, ra object hay mảng thì lấy kết quả;
//  4. có chữ ký; header.alg là đúng chuỗi "HS256", "HS384" hay "HS512"; chữ ký
//     bằng HMAC của alg đó trên hai đoạn đầu (so chuỗi base64url);
//  5. payload không phải null (typeof null.nbf ném TypeError);
//  6. nbf, exp có mặt thì phải là số JSON; nbf > floor(now/1000) hay
//     floor(now/1000) ≥ exp ⇒ hỏng. Không leeway; iat không kiểm.
//
// Rồi tokenType !== "refresh" ⇒ ErrRefreshSaiLoai (payload là mảng, chuỗi,
// số… cũng vậy). Giải base64 và UTF-8 như Buffer của Node (bỏ bit thừa, bỏ ký
// tự lẻ cuối, U+FFFD theo "maximal subpart").
//
// Giới hạn đã biết (chỉ dựng được khi có secret): giá trị lồng sâu quá
// jsjson.DoSauToiDa tầng thì Go coi là hỏng còn V8 parse được (cùng lý do
// ID-013).
func DocRefresh(secret, raw string, now time.Time) (RefreshClaims, error) {
	p, ok := xacMinhJWS(secret, raw)
	if !ok || p.kieu == kieuNull {
		return RefreshClaims{}, ErrRefreshHong
	}
	giay := float64(now.Unix())
	if v, co := p.truong["nbf"]; co {
		if f, la := soJSON(v); !la || f > giay {
			return RefreshClaims{}, ErrRefreshHong
		}
	}
	if v, co := p.truong["exp"]; co {
		if f, la := soJSON(v); !la || giay >= f {
			return RefreshClaims{}, ErrRefreshHong
		}
	}
	if s, la := chuoiJSON(p.truong["tokenType"]); !la || s != "refresh" {
		return RefreshClaims{}, ErrRefreshSaiLoai
	}
	sub, _ := chuoiJSON(p.truong["sub"])
	sid, _ := chuoiJSON(p.truong["sid"])
	return RefreshClaims{Sub: sub, SID: sid}, nil
}

// xacMinhJWS làm bước 1–4 của DocRefresh; trả payload đã đọc.
func xacMinhJWS(secret, raw string) (giaTriJS, bool) {
	phan := strings.Split(raw, ".")
	if len(phan) != 3 || phan[0] == "" || phan[1] == "" ||
		!laBase64URL(phan[0]) || !laBase64URL(phan[1]) || !laBase64URL(phan[2]) {
		return giaTriJS{}, false
	}
	// jws headerFromJWS: Buffer.from(đoạn, 'base64').toString('binary').
	header, ok := docJSONJS([]byte(httpx.ChuoiHeaderNode(string(giaiBase64Node(phan[0])))))
	if !ok || header.kieu != kieuObject {
		return giaTriJS{}, false
	}
	// jws payloadFromJWS: toString('utf8').
	vanBan := chuoiUTF8Node(giaiBase64Node(phan[1]))
	var payload giaTriJS
	if typ, la := chuoiJSON(header.truong["typ"]); la && typ == "JWT" {
		if payload, ok = docJSONJS([]byte(vanBan)); !ok {
			return giaTriJS{}, false
		}
		if payload.kieu == kieuChuoi {
			payload = thuDocLai(payload.chuoi)
		}
	} else {
		payload = thuDocLai(vanBan)
	}
	if phan[2] == "" {
		return giaTriJS{}, false
	}
	var h func() hash.Hash
	switch alg, _ := chuoiJSON(header.truong["alg"]); alg {
	case "HS256":
		h = sha256.New
	case "HS384":
		h = sha512.New384
	case "HS512":
		h = sha512.New
	default:
		return giaTriJS{}, false
	}
	if !hmac.Equal([]byte(chuKyHMAC(h, secret, phan[0]+"."+phan[1])), []byte(phan[2])) {
		return giaTriJS{}, false
	}
	return payload, true
}

// thuDocLai: nhánh "payload là chuỗi" của jsonwebtoken decode.js — JSON.parse
// ra object (kể cả mảng) khác null thì dùng nó, không thì giữ chuỗi.
func thuDocLai(s string) giaTriJS {
	if v, ok := docJSONJS([]byte(s)); ok && (v.kieu == kieuObject || v.kieu == kieuMang) {
		return v
	}
	return giaTriJS{kieu: kieuChuoi, chuoi: s}
}

// laBase64URL: mọi byte thuộc [A-Za-z0-9_-] (lớp ký tự của JWS_REGEX).
func laBase64URL(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// giaiBase64Node = Buffer.from(s, 'base64') của Node cho chuỗi đã qua
// laBase64URL: ký tự lẻ cuối (độ dài mod 4 = 1) bị bỏ, bit thừa của ký tự
// cuối không cần bằng 0 (RawURLEncoding không Strict cũng bỏ qua chúng).
// Bản đầy đủ cho chuỗi bất kỳ là pagination.GiaiBase64URLNode; authn không
// import pagination (kéo theo pgx, squirrel) — test so chéo hai bản.
func giaiBase64Node(s string) []byte {
	if len(s)%4 == 1 {
		s = s[:len(s)-1]
	}
	b, err := b64URL.DecodeString(s)
	if err != nil {
		return nil // không tới được: s chỉ gồm ký tự của bảng, độ dài mod 4 ≠ 1
	}
	return b
}

// chuoiUTF8Node = buf.toString('utf8') của Node: byte hỏng thành U+FFFD theo
// luật "maximal subpart" của WHATWG (E2 82 41 ⇒ U+FFFD 'A'). Cùng thuật toán
// với pagination.GiaiUTF8Node (test so chéo).
func chuoiUTF8Node(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 8)
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || n > 1 {
			sb.Write(b[i : i+n])
			i += n
			continue
		}
		sb.WriteRune(utf8.RuneError)
		i += phanConToiDa(b[i:])
	}
	return sb.String()
}

// phanConToiDa: độ dài (≥ 1) tiền tố hợp lệ dài nhất của một dãy UTF-8 dở
// dang bắt đầu ở b[0] (WHATWG Encoding, "UTF-8 decoder": byte tiếp theo đầu
// tiên có cận riêng sau E0, ED, F0, F4).
func phanConToiDa(b []byte) int {
	can, duoi, tren := 0, byte(0x80), byte(0xBF)
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		can = 1
	case c >= 0xE0 && c <= 0xEF:
		can = 2
		if c == 0xE0 {
			duoi = 0xA0
		} else if c == 0xED {
			tren = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		can = 3
		if c == 0xF0 {
			duoi = 0x90
		} else if c == 0xF4 {
			tren = 0x8F
		}
	default:
		return 1
	}
	n := 1
	for n <= can && n < len(b) && b[n] >= duoi && b[n] <= tren {
		duoi, tren = 0x80, 0xBF
		n++
	}
	return n
}

// kieuJS: kiểu của một giá trị JSON.parse trả.
type kieuJS uint8

const (
	kieuNull kieuJS = iota
	kieuBool
	kieuSo
	kieuChuoi
	kieuMang
	kieuObject
)

// giaTriJS là kết quả JSON.parse đủ cho authn: kiểu; chuỗi đã giải (surrogate
// lẻ thành U+FFFD như encoding/json — ioredis cũng ghi U+FFFD khi gửi chuỗi
// JS có surrogate lẻ); với object, văn bản JSON thô của từng key (key trùng:
// giá trị sau thắng, như JSON.parse).
type giaTriJS struct {
	kieu   kieuJS
	chuoi  string
	truong map[string]json.RawMessage
}

// docJSONJS = JSON.parse của V8 trên văn bản UTF-8 hợp lệ: jsjson.Normalize
// quyết định văn bản có parse được không (cùng văn phạm, không BOM), rồi
// encoding/json đọc giá trị. ok=false khi JSON.parse sẽ ném.
func docJSONJS(b []byte) (giaTriJS, bool) {
	if len(b) == 0 {
		return giaTriJS{}, false
	}
	if _, err := jsjson.Normalize(b); err != nil {
		return giaTriJS{}, false
	}
	switch t := bytes.TrimLeft(b, " \t\n\r"); t[0] {
	case '{':
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil {
			return giaTriJS{}, false
		}
		return giaTriJS{kieu: kieuObject, truong: m}, true
	case '[':
		return giaTriJS{kieu: kieuMang}, true
	case '"':
		var s string
		if json.Unmarshal(b, &s) != nil {
			return giaTriJS{}, false
		}
		return giaTriJS{kieu: kieuChuoi, chuoi: s}, true
	case 'n':
		return giaTriJS{kieu: kieuNull}, true
	case 't', 'f':
		return giaTriJS{kieu: kieuBool}, true
	default:
		return giaTriJS{kieu: kieuSo}, true
	}
}

// soJSON: v là số JSON ⇒ giá trị double như V8 (tràn ⇒ ±Inf, quá nhỏ ⇒ 0).
func soJSON(v json.RawMessage) (float64, bool) {
	if len(v) == 0 || !(v[0] == '-' || v[0] >= '0' && v[0] <= '9') {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(v), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	return f, true
}

// chuoiJSON: v là chuỗi JSON ⇒ chuỗi đã giải. Vắng (nil) ⇒ false.
func chuoiJSON(v json.RawMessage) (string, bool) {
	if len(v) == 0 || v[0] != '"' {
		return "", false
	}
	var s string
	if json.Unmarshal(v, &s) != nil {
		return "", false
	}
	return s, true
}

// DanhTinh giữ cả kiểu và truthiness của claim để includes dùng đúng === JS.
type DanhTinh struct {
	UserID                      string
	UserIDTruthy, UserIDLaChuoi bool
	UserIDStringLoi             bool
	Role                        string
	RoleTruthy, RoleLaChuoi     bool
}

// DocAccessBestEffort dùng cho bootstrap public, không kiểm session/blocklist.
func DocAccessBestEffort(secret, raw string, now time.Time) (DanhTinh, bool) {
	p, ok := xacMinhJWS(secret, raw)
	if !ok || p.kieu == kieuNull {
		return DanhTinh{}, false
	}
	giay := float64(now.Unix())
	for _, field := range []string{"nbf", "exp"} {
		if v, co := p.truong[field]; co {
			f, la := soJSON(v)
			if !la || (field == "nbf" && f > giay) || (field == "exp" && giay >= f) {
				return DanhTinh{}, false
			}
		}
	}
	if s, _ := chuoiJSON(p.truong["tokenType"]); s != "access" {
		return DanhTinh{}, false
	}
	user, ut, us, ul := claimDanhTinh(p.truong["sub"])
	role, rt, rs, _ := claimDanhTinh(p.truong["role"])
	return DanhTinh{UserID: user, UserIDTruthy: ut, UserIDLaChuoi: us, UserIDStringLoi: ul, Role: role, RoleTruthy: rt, RoleLaChuoi: rs}, true
}

func claimDanhTinh(raw json.RawMessage) (string, bool, bool, bool) {
	if len(raw) == 0 {
		return "undefined", false, false, false
	}
	var v any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&v); err != nil {
		return "", false, false, true
	}
	switch x := v.(type) {
	case nil:
		return "null", false, false, false
	case string:
		return x, x != "", true, false
	case bool:
		return strconv.FormatBool(x), x, false, false
	case json.Number:
		f, _ := strconv.ParseFloat(string(x), 64)
		return httpx.SoJSNode(f), f != 0, false, false
	default:
		text, ok := chuoiClaim(v)
		return text, true, false, !ok
	}
}

// JSON không mang hàm: own toString không gọi được, valueOf không trả primitive.
func chuoiClaim(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return x, true
	case json.Number:
		f, _ := strconv.ParseFloat(string(x), 64)
		return httpx.SoJSNode(f), true
	case bool:
		return strconv.FormatBool(x), true
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			text, ok := chuoiClaim(item)
			if !ok {
				return "", false
			}
			parts[i] = text
		}
		return strings.Join(parts, ","), true
	case map[string]any:
		if _, own := x["toString"]; own {
			return "", false
		}
		return "[object Object]", true
	default:
		return "", false
	}
}
