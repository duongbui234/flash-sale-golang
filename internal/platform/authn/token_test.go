package authn

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

// Khoá của corpus: secret CI công khai (.github/workflows/ci.yml) và một chuỗi
// thử — không bao giờ secret dev.
var khoaCorpus = map[string]string{
	"ci-access":  "ci-secret",
	"ci-refresh": "ci-refresh-secret",
	"khac":       "khoa-khac-chi-de-thu",
}

const dongDauJWT = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-jwt-verify.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

type phanTokenNode struct {
	Header  string `json:"header"`
	Payload string `json:"payload"`
	Sha256  string `json:"sha256"`
}

// dongJWT là một dòng của testdata/jwt-verify.jsonl (định dạng ở đầu
// scripts/probe/p-jwt-verify.mjs).
type dongJWT struct {
	Loai     string `json:"loai"`
	Ten      string `json:"ten"`
	DongHoMs int64  `json:"dongHoMs"`
	// verify
	Khoa       string          `json:"khoa"`
	Alg        string          `json:"alg"`
	Header     *string         `json:"header"`
	HeaderHex  string          `json:"headerHex"`
	Payload    *string         `json:"payload"`
	PayloadHex string          `json:"payloadHex"`
	LamHong    string          `json:"lamHong"`
	Tho        *string         `json:"tho"`
	Sha256     string          `json:"sha256"`
	KetQua     string          `json:"ketQua"`
	LoiNode    string          `json:"loiNode"`
	KieuSub    string          `json:"kieuSub"`
	Sub        json.RawMessage `json:"sub"`
	KieuSid    string          `json:"kieuSid"`
	Sid        json.RawMessage `json:"sid"`
	KhoaNest   []string        `json:"khoaNest"`
	// ky (sub, sid là chuỗi)
	Role    string        `json:"role"`
	Ascii   bool          `json:"ascii"`
	Access  phanTokenNode `json:"access"`
	Refresh phanTokenNode `json:"refresh"`
}

// docCorpusJWT đọc corpus, kiểm dòng đầu đúng nguyên văn hợp đồng 2a và đọc
// strict mọi dòng sau.
func docCorpusJWT(t *testing.T) []dongJWT {
	t.Helper()
	f, err := os.Open("testdata/jwt-verify.jsonl")
	if err != nil {
		t.Fatalf("mở corpus (sinh bằng node scripts/probe/p-jwt-verify.mjs --ghi): %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var ra []dongJWT
	for i := 0; sc.Scan(); i++ {
		if i == 0 {
			if sc.Text() != dongDauJWT {
				t.Fatalf("dòng đầu corpus = %s\n                muốn %s", sc.Text(), dongDauJWT)
			}
			continue
		}
		d := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		d.DisallowUnknownFields()
		var dong dongJWT
		if err := d.Decode(&dong); err != nil {
			t.Fatalf("dòng %d: %v", i+1, err)
		}
		ra = append(ra, dong)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ra
}

// phanCorpus: byte của header hay payload của một dòng (văn bản, hay hex khi
// không phải UTF-8 hợp lệ).
func phanCorpus(t *testing.T, ten string, vanBan *string, hexa string) []byte {
	t.Helper()
	if vanBan != nil {
		return []byte(*vanBan)
	}
	b, err := hex.DecodeString(hexa)
	if err != nil || hexa == "" {
		t.Fatalf("%s: thiếu cả văn bản lẫn hex (%v)", ten, err)
	}
	return b
}

var hamBam = map[string]func() hash.Hash{"HS256": sha256.New, "HS384": sha512.New384, "HS512": sha512.New}

// kyLaiTest: chữ ký HMAC base64url không đệm, độc lập với chuKyHMAC của
// production (đoạn đã sửa phải ký lại).
func kyLaiTest(t *testing.T, alg, secret, vao string) string {
	t.Helper()
	if alg == "none" {
		return ""
	}
	h, ok := hamBam[alg]
	if !ok {
		t.Fatalf("alg lạ %q", alg)
	}
	m := hmac.New(h, []byte(secret))
	m.Write([]byte(vao))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

const bangB64URL = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// lamHongTest làm đúng phép "lamHong" của probe trên chuỗi token đã ký.
func lamHongTest(t *testing.T, tok, ten, alg, secret string) string {
	t.Helper()
	p := strings.Split(tok, ".")
	if len(p) != 3 {
		t.Fatalf("token dựng lại có %d đoạn", len(p))
	}
	h, pl, s := p[0], p[1], p[2]
	switch ten {
	case "":
		return tok
	case "bo-chu-ky":
		return h + "." + pl + "."
	case "doi-chu-ky":
		dau := "A"
		if s[0] == 'A' {
			dau = "B"
		}
		return h + "." + pl + "." + dau + s[1:]
	case "them-dau-cham":
		return tok + "."
	case "them-dem":
		return tok + "="
	case "them-xuong-dong":
		return tok + "\n"
	case "dau-cach-dau":
		return " " + tok
	case "them-A-header-ky-lai":
		return h + "A." + pl + "." + kyLaiTest(t, alg, secret, h+"A."+pl)
	case "them-A-payload-ky-lai":
		return h + "." + pl + "A." + kyLaiTest(t, alg, secret, h+"."+pl+"A")
	case "bit-thua-payload-ky-lai":
		du := len(pl) % 4
		if du != 2 && du != 3 {
			t.Fatalf("bit-thua: độ dài đoạn payload mod 4 = %d", du)
		}
		thua := 2
		if du == 2 {
			thua = 4
		}
		v := strings.IndexByte(bangB64URL, pl[len(pl)-1]) | (1<<thua - 1)
		pl2 := pl[:len(pl)-1] + string(bangB64URL[v])
		return h + "." + pl2 + "." + kyLaiTest(t, alg, secret, h+"."+pl2)
	}
	t.Fatalf("lamHong lạ %q", ten)
	return ""
}

func sha256Hex(s string) string {
	b := sha256.Sum256([]byte(s))
	return hex.EncodeToString(b[:])
}

// tokenCuaDong dựng lại token của một dòng verify bằng testauth.KyTho (oracle
// độc lập, A33) và phép làm hỏng; đòi sha256 trùng token Node đã verify.
func tokenCuaDong(t *testing.T, d dongJWT) string {
	t.Helper()
	var tok string
	if d.Tho != nil {
		tok = *d.Tho
	} else {
		secret, ok := khoaCorpus[d.Khoa]
		if !ok {
			t.Fatalf("%s: khoá lạ %q", d.Ten, d.Khoa)
		}
		var err error
		tok, err = testauth.KyTho(d.Alg, secret,
			phanCorpus(t, d.Ten+" header", d.Header, d.HeaderHex),
			phanCorpus(t, d.Ten+" payload", d.Payload, d.PayloadHex))
		if err != nil {
			t.Fatalf("%s: KyTho: %v", d.Ten, err)
		}
		tok = lamHongTest(t, tok, d.LamHong, d.Alg, secret)
	}
	if got := sha256Hex(tok); got != d.Sha256 {
		t.Fatalf("%s: token dựng lại có sha256 %s, Node đã verify %s — corpus và cách dựng lệch nhau", d.Ten, got, d.Sha256)
	}
	return tok
}

// claimMongDoi: RefreshClaims mà Go phải trả cho một dòng hop-le — chuỗi khác
// rỗng của claim, "" khi claim vắng hay không phải chuỗi (ID-028).
func claimMongDoi(t *testing.T, ten, kieu string, giaTri json.RawMessage) string {
	t.Helper()
	if kieu != "string" {
		return ""
	}
	var s string
	if err := json.Unmarshal(giaTri, &s); err != nil {
		t.Fatalf("%s: claim kiểu string mà giá trị %s: %v", ten, giaTri, err)
	}
	return s
}

// Spec SP2 §4.1 "Verify refresh", A40, NB-033: DocRefresh xếp mọi token của
// corpus đúng lớp mà AuthService.refreshTokens THẬT xếp (hong ⇒ 500,
// sai-loai ⇒ 401 "Refresh token không hợp lệ", hop-le ⇒ tới Redis), và với
// hop-le trả sub, sid như ID-028 quy định.
func TestDocRefresh_KhopCorpusNode(t *testing.T) {
	dem := map[string]int{}
	for _, d := range docCorpusJWT(t) {
		if d.Loai != "verify" {
			continue
		}
		t.Run(d.Ten, func(t *testing.T) {
			tok := tokenCuaDong(t, d)
			c, err := DocRefresh(khoaCorpus["ci-refresh"], tok, time.UnixMilli(d.DongHoMs))
			switch d.KetQua {
			case "hong":
				if !errors.Is(err, ErrRefreshHong) {
					t.Fatalf("Node: %s (⇒ 500); Go: (%+v, %v)", d.LoiNode, c, err)
				}
			case "sai-loai":
				if !errors.Is(err, ErrRefreshSaiLoai) {
					t.Fatalf("Node: verify qua, tokenType !== 'refresh' (⇒ 401); Go: (%+v, %v)", c, err)
				}
			case "hop-le":
				if err != nil {
					t.Fatalf("Node: hợp lệ (Nest GET %v); Go: %v", d.KhoaNest, err)
				}
				muon := RefreshClaims{
					Sub: claimMongDoi(t, d.Ten, d.KieuSub, d.Sub),
					SID: claimMongDoi(t, d.Ten, d.KieuSid, d.Sid),
				}
				if c != muon {
					t.Fatalf("claims = %+v, muốn %+v (Nest ghép key %v)", c, muon, d.KhoaNest)
				}
			default:
				t.Fatalf("ketQua lạ %q", d.KetQua)
			}
		})
		dem[d.KetQua]++
	}
	// Sàn chống "xanh rỗng": corpus phải có đủ ba lớp.
	if dem["hong"] < 50 || dem["sai-loai"] < 20 || dem["hop-le"] < 40 {
		t.Fatalf("corpus quá mỏng: %v", dem)
	}
}

// Spec SP2 §4.1 "Ký trùng byte", A39: KyAccess, KyRefresh ra đúng byte
// AuthService.generateTokens THẬT ký với cùng claims và đồng hồ — kể cả chuỗi
// có <, >, &, U+2028, U+2029, ký tự điều khiển, non-ASCII (JSON.stringify,
// không phải json.Marshal). Dòng ks2-nest-offline-login trùng sha256 của KS2
// nest-offline.out (probe tự kiểm).
func TestKyAccessKyRefresh_KhopCorpusNode(t *testing.T) {
	so := 0
	for _, d := range docCorpusJWT(t) {
		if d.Loai != "ky" {
			continue
		}
		so++
		t.Run(d.Ten, func(t *testing.T) {
			var sub, sid string
			if err := json.Unmarshal(d.Sub, &sub); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(d.Sid, &sid); err != nil {
				t.Fatal(err)
			}
			now := time.UnixMilli(d.DongHoMs)
			for _, ca := range []struct {
				ten  string
				tok  string
				node phanTokenNode
			}{
				{"access", KyAccess(khoaCorpus["ci-access"], sub, d.Role, sid, now), d.Access},
				{"refresh", KyRefresh(khoaCorpus["ci-refresh"], sub, sid, now), d.Refresh},
			} {
				p := strings.Split(ca.tok, ".")
				h, _ := base64.RawURLEncoding.DecodeString(p[0])
				pl, _ := base64.RawURLEncoding.DecodeString(p[1])
				if string(h) != ca.node.Header || string(pl) != ca.node.Payload {
					t.Errorf("%s: header %s payload %s\n   Node: header %s payload %s", ca.ten, h, pl, ca.node.Header, ca.node.Payload)
				}
				if got := sha256Hex(ca.tok); got != ca.node.Sha256 {
					t.Errorf("%s: sha256 %s, Node %s", ca.ten, got, ca.node.Sha256)
				}
			}
		})
	}
	if so < 7 {
		t.Fatalf("corpus chỉ có %d dòng ky", so)
	}
}

// Spec SP2 A33, §10.1 "ký trùng byte … và với testauth": với đầu vào Nest sinh
// được (UUID, role, sid v4: toàn ASCII không <, >, &) bộ ký production trùng
// byte oracle độc lập testauth.MintAccess, testauth.MintRefresh.
func TestKyAccessKyRefresh_KhopTestauth(t *testing.T) {
	so := 0
	for _, d := range docCorpusJWT(t) {
		if d.Loai != "ky" || !d.Ascii {
			continue
		}
		so++
		var sub, sid string
		if err := json.Unmarshal(d.Sub, &sub); err != nil {
			t.Fatalf("%s: sub: %v", d.Ten, err)
		}
		if err := json.Unmarshal(d.Sid, &sid); err != nil {
			t.Fatalf("%s: sid: %v", d.Ten, err)
		}
		now := time.UnixMilli(d.DongHoMs)
		a, err := testauth.MintAccess(khoaCorpus["ci-access"], sub, d.Role, sid, now, time.Duration(HanAccessGiay)*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		r, err := testauth.MintRefresh(khoaCorpus["ci-refresh"], sub, sid, now, time.Duration(HanRefreshGiay)*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if got := KyAccess(khoaCorpus["ci-access"], sub, d.Role, sid, now); got != a {
			t.Errorf("%s: KyAccess khác testauth.MintAccess", d.Ten)
		}
		if got := KyRefresh(khoaCorpus["ci-refresh"], sub, sid, now); got != r {
			t.Errorf("%s: KyRefresh khác testauth.MintRefresh", d.Ten)
		}
	}
	if so < 5 {
		t.Fatalf("chỉ %d dòng ky ASCII", so)
	}
}

// Mỗi token là MỘT lần đọc đồng hồ của bên gọi (A34): iat theo giây của now
// truyền vào, đổi ở đúng ranh giới giây; access và refresh ký ở hai mốc khác
// giây thì iat khác nhau.
func TestKyAccessKyRefresh_IatTheoNowTruyenVao(t *testing.T) {
	giay := int64(1790812800)
	iat := func(tok string) string {
		pl, _ := base64.RawURLEncoding.DecodeString(strings.Split(tok, ".")[1])
		var p struct {
			Iat, Exp int64
		}
		if err := json.Unmarshal(pl, &p); err != nil {
			t.Fatal(err)
		}
		return time.Unix(p.Iat, 0).UTC().Format(time.RFC3339) + "/" + time.Duration((p.Exp-p.Iat)*int64(time.Second)).String()
	}
	a := KyAccess("k", "u", "USER", "s", time.UnixMilli(giay*1000+999))
	r := KyRefresh("k", "u", "s", time.UnixMilli((giay+1)*1000))
	if got := iat(a); got != "2026-10-01T00:00:00Z/15m0s" {
		t.Errorf("access ký lúc .999: iat/hạn = %s", got)
	}
	if got := iat(r); got != "2026-10-01T00:00:01Z/168h0m0s" {
		t.Errorf("refresh ký lúc giây kế: iat/hạn = %s", got)
	}
}

// JSON.stringify chỉ escape ", \ và ký tự điều khiển; json.Marshal escape thêm
// <, >, &, U+2028, U+2029 (ID-009). Object đã qua JSON.parse (RawMessage) in
// theo Object.keys: key chỉ số mảng lên trước. Kỳ vọng viết bằng escape byte
// (\x), không dùng escape \u dạng văn bản.
func TestJSONJS_NhuJSONStringify(t *testing.T) {
	type ca struct {
		ten  string
		vao  any
		muon string
	}
	bs := "\\"
	for _, c := range []ca{
		{"chuoi-html-va-dong-moi", struct {
			A string `json:"a"`
		}{"<b>&\xe2\x80\xa8\xe2\x80\xa9\"" + bs + "\x01/"}, "{\"a\":\"<b>&\xe2\x80\xa8\xe2\x80\xa9" + bs + "\"" + bs + bs + bs + "u0001/\"}"},
		{"raw-xep-key-chi-so", struct {
			C json.RawMessage `json:"c"`
		}{json.RawMessage(`{"a":1,"10":2,"2":{"x":[1.0,1e21]}}`)}, `{"c":{"2":{"x":[1,1e+21]},"10":2,"a":1}}`},
		{"raw-escape-u-thanh-ky-tu", struct {
			C json.RawMessage `json:"c"`
		}{json.RawMessage(`"` + bs + `u003c` + bs + `u2028"`)}, "{\"c\":\"<\xe2\x80\xa8\"}"},
		{"raw-surrogate-le-giu-escape", struct {
			C json.RawMessage `json:"c"`
		}{json.RawMessage(`"a` + bs + `ud800b"`)}, `{"c":"a` + bs + `ud800b"}`},
		{"so-nguyen-ms", struct {
			N int64 `json:"n"`
		}{1790812800123}, `{"n":1790812800123}`},
		{"thu-tu-field-giu-nguyen", payloadAccess{Sub: "s", Role: "r", SID: "i", TokenType: "access", Iat: 1, Exp: 2},
			`{"sub":"s","role":"r","sid":"i","tokenType":"access","iat":1,"exp":2}`},
	} {
		got, err := jsonJS(c.vao)
		if err != nil {
			t.Fatalf("%s: %v", c.ten, err)
		}
		if string(got) != c.muon {
			t.Errorf("%s: jsonJS = %s\n      muốn %s", c.ten, got, c.muon)
		}
	}
}

// giaiBase64Node và chuoiUTF8Node là bản riêng của authn (không import
// pagination); phải ra đúng như bản đầy đủ đã khoá bằng corpus Node của
// pagination (lát 1c, 1d.2) trên mọi chuỗi mà xacMinhJWS đưa vào.
func TestGiaiBase64Node_KhopPagination(t *testing.T) {
	var vao []string
	for _, a := range bangB64URL {
		for _, b := range "AQgw_-z9" {
			vao = append(vao, string(a), string(a)+string(b))
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		n := r.IntN(48)
		b := make([]byte, n)
		for i := range b {
			b[i] = bangB64URL[r.IntN(64)]
		}
		vao = append(vao, string(b))
	}
	vao = append(vao, "", "e30", "e30x", "e30xY", "e31", "_-_-")
	for _, s := range vao {
		if got, muon := giaiBase64Node(s), pagination.GiaiBase64URLNode(s); !bytes.Equal(got, muon) {
			t.Fatalf("giaiBase64Node(%q) = %x, pagination = %x", s, got, muon)
		}
	}
}

func TestChuoiUTF8Node_KhopPagination(t *testing.T) {
	var vao [][]byte
	for a := range 256 {
		for b := range 256 {
			vao = append(vao, []byte{byte(a), byte(b)})
		}
	}
	bien := []byte{0x00, 0x41, 0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc0, 0xc1, 0xc2, 0xdf, 0xe0, 0xe1, 0xec, 0xed, 0xee, 0xef, 0xf0, 0xf1, 0xf3, 0xf4, 0xf5, 0xff}
	for _, a := range bien {
		for _, b := range bien {
			for _, c := range bien {
				vao = append(vao, []byte{a, b, c}, []byte{a, b, c, 0x80}, []byte{a, b, c, 0x41})
			}
		}
	}
	r := rand.New(rand.NewPCG(3, 4))
	for range 20000 {
		b := make([]byte, r.IntN(12))
		for i := range b {
			b[i] = bien[r.IntN(len(bien))]
		}
		vao = append(vao, b)
	}
	for _, b := range vao {
		if got, muon := chuoiUTF8Node(b), pagination.GiaiUTF8Node(b); got != muon {
			t.Fatalf("chuoiUTF8Node(%x) = %x, pagination = %x", b, got, muon)
		}
	}
}

// DocAccessBestEffort (spec SP3 §9.5): jwtService.verify của bootstrap rồi
// tokenType === "access"; mọi lỗi ⇒ (_, false) — ẩn danh.
func TestDocAccessBestEffort(t *testing.T) {
	const sec = "ci-secret"
	now := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	ok := KyAccess(sec, "5b2c0000-0000-7000-8000-000000000a01", "ADMIN", "sid-1", now)
	d, co := DocAccessBestEffort(sec, ok, now)
	if !co || d.UserID != "5b2c0000-0000-7000-8000-000000000a01" || !d.UserIDTruthy || !d.UserIDLaChuoi ||
		d.Role != "ADMIN" || !d.RoleTruthy || !d.RoleLaChuoi {
		t.Fatalf("hợp lệ: %+v %v", d, co)
	}
	if _, co := DocAccessBestEffort(sec, ok, now.Add(16*time.Minute)); co {
		t.Error("hết hạn phải ẩn danh")
	}
	if _, co := DocAccessBestEffort("sai", ok, now); co {
		t.Error("sai secret phải ẩn danh")
	}
	if _, co := DocAccessBestEffort(sec, KyRefresh(sec, "u", "s", now), now); co {
		t.Error("refresh token phải ẩn danh")
	}
	if _, co := DocAccessBestEffort(sec, kyHS256(sec, []byte(`{"sub":"u","role":"USER","exp":9999999999}`)), now); co {
		t.Error("thiếu tokenType phải ẩn danh")
	}
	d, co = DocAccessBestEffort(sec, kyHS256(sec, []byte(`{"sub":5,"role":"USER","tokenType":"access"}`)), now)
	if !co || d.UserID != "5" || d.UserIDLaChuoi || !d.UserIDTruthy {
		t.Errorf("sub số: %+v %v", d, co)
	}
	d, co = DocAccessBestEffort(sec, kyHS256(sec, []byte(`{"sub":"","tokenType":"access"}`)), now)
	if !co || d.UserIDTruthy || d.RoleTruthy {
		t.Errorf("sub rỗng, role vắng: %+v %v", d, co)
	}
	d, co = DocAccessBestEffort(sec, kyHS256(sec, []byte(`{"sub":{"a":1},"role":0,"tokenType":"access"}`)), now)
	if !co || d.UserID != "[object Object]" || !d.UserIDTruthy || d.RoleTruthy || d.Role != "0" {
		t.Errorf("sub object, role 0: %+v %v", d, co)
	}
	if _, co := DocAccessBestEffort(sec, "", now); co {
		t.Error("rỗng phải ẩn danh")
	}
}

func TestDocAccessBestEffort_StringClaim(t *testing.T) {
	for _, c := range []struct {
		raw, want string
		loi       bool
	}{
		{`{"sub":[1e400],"tokenType":"access"}`, "Infinity", false},
		{`{"sub":[1,[null,true]],"tokenType":"access"}`, "1,,true", false},
		{`{"sub":{"toString":null},"tokenType":"access"}`, "", true},
		{`{"sub":[{"toString":0}],"tokenType":"access"}`, "", true},
	} {
		d, ok := DocAccessBestEffort("ci-secret", kyHS256("ci-secret", []byte(c.raw)), time.Unix(1, 0))
		if !ok || d.UserID != c.want || d.UserIDStringLoi != c.loi {
			t.Errorf("%s: %+v ok=%v", c.raw, d, ok)
		}
	}
}
