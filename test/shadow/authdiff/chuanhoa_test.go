package authdiff

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// jwtThu dựng một chuỗi dạng JWT (chữ ký giả — BieuDienJWT không verify).
func jwtThu(header, payload string) string {
	b := base64.RawURLEncoding
	return b.EncodeToString([]byte(header)) + "." + b.EncodeToString([]byte(payload)) + ".c2lnbmF0dXJl"
}

const (
	headerHS256 = `{"alg":"HS256","typ":"JWT"}`
	payloadAcc  = `{"sub":"u1","role":"USER","sid":"s1","tokenType":"access","iat":1791170430,"exp":1791171330}`
	payloadRef  = `{"sub":"u1","sid":"s1","tokenType":"refresh","iat":1791170430,"exp":1791775230}`
)

func TestBieuDienJWT(t *testing.T) {
	acc := jwtThu(headerHS256, payloadAcc)
	vao := map[string]any{
		"success": true,
		"data":    map[string]any{"accessToken": acc, "permissions": []any{"a", "b"}},
		"ds":      []any{acc, "a.b.c", 5.0, nil},
		"msg":     "Làm mới token thành công",
	}
	raw, _ := json.Marshal(vao)
	ra := BieuDienJWT(vao)
	var muonHeader, muonPayload map[string]any
	_ = json.Unmarshal([]byte(headerHS256), &muonHeader)
	_ = json.Unmarshal([]byte(payloadAcc), &muonPayload)
	muonTok := map[string]any{KhoaJWT: map[string]any{"header": muonHeader, "payload": muonPayload, "sha256": bam(acc)}}
	muon := map[string]any{
		"success": true,
		"data":    map[string]any{"accessToken": muonTok, "permissions": []any{"a", "b"}},
		"ds":      []any{muonTok, "a.b.c", 5.0, nil},
		"msg":     "Làm mới token thành công",
	}
	if !reflect.DeepEqual(ra, muon) {
		t.Errorf("BieuDienJWT =\n  %#v\nmuốn\n  %#v", ra, muon)
	}
	if sau, _ := json.Marshal(vao); string(sau) != string(raw) {
		t.Error("BieuDienJWT sửa giá trị vào")
	}
	if s := jsonNgan(ra); strings.Contains(s, "eyJ") {
		t.Errorf("còn chuỗi token sau BieuDienJWT: %s", s)
	}
	for _, khong := range []string{
		"a.b.c",                       // không giải ra JSON
		jwtThu(`{"typ":"JWT"}`, `{}`), // header không có alg
		jwtThu(`[1]`, `{}`),           // header không phải object
		jwtThu(headerHS256, `{`),      // payload không phải JSON
		acc + ".x",                    // bốn đoạn
		"." + strings.SplitN(acc, ".", 2)[1],
		strings.Replace(acc, ".", ".+", 1), // ký tự ngoài base64url
	} {
		if v := BieuDienJWT(khong); v != khong {
			t.Errorf("BieuDienJWT(%q) = %v, muốn giữ nguyên", khong, v)
		}
	}
	// alg none: chữ ký rỗng vẫn là JWT.
	none := jwtThu(`{"alg":"none"}`, `null`)
	none = none[:strings.LastIndexByte(none, '.')+1]
	if m, ok := BieuDienJWT(none).(map[string]any); !ok || m[KhoaJWT] == nil {
		t.Errorf("BieuDienJWT(alg none) = %v, muốn {$jwt}", BieuDienJWT(none))
	}
}

func TestChuanSetCookie(t *testing.T) {
	ref := jwtThu(headerHS256, payloadRef)
	hex := strings.Repeat("ab", 32)
	dong := []string{
		"refreshToken=" + ref + "; Max-Age=604800; Path=/api/v1/auth/refresh; Expires=Mon, 12 Oct 2026 03:20:32 GMT; HttpOnly; Secure; SameSite=Lax",
		"XSRF-TOKEN=" + hex + "; Max-Age=604800; Path=/; Expires=Mon, 12 Oct 2026 03:20:32 GMT; SameSite=Strict",
		"refreshToken=; Path=/api/v1/auth/refresh; Expires=Thu, 01 Jan 1970 00:00:00 GMT; HttpOnly; SameSite=Lax",
		"lap=gia tri;Path=/",
	}
	muon := []CookieChuan{
		{"refreshToken", "jwt:refresh:" + bam(ref), []string{"Max-Age=604800", "Path=/api/v1/auth/refresh",
			"Expires=Mon, 12 Oct 2026 03:20:32 GMT", "HttpOnly", "Secure", "SameSite=Lax"}},
		{"XSRF-TOKEN", "hex64:" + bam(hex), []string{"Max-Age=604800", "Path=/", "Expires=Mon, 12 Oct 2026 03:20:32 GMT", "SameSite=Strict"}},
		{"refreshToken", "", []string{"Path=/api/v1/auth/refresh", "Expires=Thu, 01 Jan 1970 00:00:00 GMT", "HttpOnly", "SameSite=Lax"}},
		{"lap", "khac:" + bam("gia tri"), []string{"Path=/"}},
	}
	if got := ChuanSetCookie(dong); !reflect.DeepEqual(got, muon) {
		t.Errorf("ChuanSetCookie =\n  %#v\nmuốn\n  %#v", got, muon)
	}
	if got := ChuanSetCookie(nil); got != nil {
		t.Errorf("ChuanSetCookie(nil) = %#v, muốn nil", got)
	}
	if s := jsonNgan(ChuanSetCookie(dong)); strings.Contains(s, ref) || strings.Contains(s, hex) {
		t.Error("CookieChuan chứa giá trị thô")
	}
}

func TestSoSetCookie(t *testing.T) {
	date := time.Date(2026, 10, 5, 3, 20, 32, 0, time.UTC)
	c := func(gt string, tt ...string) CookieChuan {
		return CookieChuan{Ten: "refreshToken", GiaTri: gt, ThuocTinh: tt}
	}
	het := "Expires=Mon, 12 Oct 2026 03:20:32 GMT"
	goc := []CookieChuan{c("jwt:refresh:aa", "Max-Age=604800", "Path=/", het, "HttpOnly")}
	for _, tc := range []struct {
		ten   string
		goC   []CookieChuan
		cheDo bool
		date  time.Time
		lech  string // "" ⇒ khớp
	}{
		{"trùng hẳn", goc, false, time.Time{}, ""},
		{"thiếu dòng", nil, false, time.Time{}, "Nest 1 dòng, Go 0 dòng"},
		{"khác sha256", []CookieChuan{c("jwt:refresh:bb", "Max-Age=604800", "Path=/", het, "HttpOnly")}, false, time.Time{}, "giá trị"},
		{"thứ tự thuộc tính", []CookieChuan{c("jwt:refresh:aa", "Path=/", "Max-Age=604800", het, "HttpOnly")}, false, time.Time{}, "thuộc tính"},
		{"thêm Secure", []CookieChuan{c("jwt:refresh:aa", "Max-Age=604800", "Path=/", het, "HttpOnly", "Secure")}, false, time.Time{}, "thuộc tính"},
		{"tên khác", []CookieChuan{{Ten: "XSRF-TOKEN", GiaTri: "jwt:refresh:aa", ThuocTinh: goc[0].ThuocTinh}}, false, time.Time{}, "tên"},
		{"X: khác sha256, Expires khác mà đúng Date+Max-Age", []CookieChuan{c("jwt:refresh:bb", "Max-Age=604800", "Path=/",
			"Expires=Mon, 12 Oct 2026 03:20:33 GMT", "HttpOnly")}, true, date.Add(time.Second), ""},
		{"X: Expires lệch Date+Max-Age quá 1 s", []CookieChuan{c("jwt:refresh:bb", "Max-Age=604800", "Path=/",
			"Expires=Mon, 12 Oct 2026 03:20:35 GMT", "HttpOnly")}, true, date, "Max-Age"},
		{"X: khác loại giá trị", []CookieChuan{c("hex64:aa", "Max-Age=604800", "Path=/", het, "HttpOnly")}, true, date, "giá trị"},
	} {
		lech := SoSetCookie(goc, tc.goC, tc.cheDo, tc.date)
		switch {
		case tc.lech == "" && len(lech) > 0:
			t.Errorf("%s: lệch %q, muốn khớp", tc.ten, lech)
		case tc.lech != "" && !strings.Contains(strings.Join(lech, "\n"), tc.lech):
			t.Errorf("%s: lệch %q, muốn chứa %q", tc.ten, lech, tc.lech)
		}
	}
}

func TestChuanVet(t *testing.T) {
	vao := [][]string{
		{"HELLO", "3"}, {"client", "setinfo", "LIB-NAME", "go-redis"}, {"SELECT", "15"}, {"AUTH", "x"}, {"PING"},
		{"zremrangebyscore", "rate_limit:1.2.3.4:/p", "0", "1.79117037025e+12"},
		{"ZADD", "rate_limit:1.2.3.4:/p", "1791170430250", "1791170430250-k0e8uk"},
		{"ZADD", "user_sessions:u", "1791170430250", "s1"},
		{"set", "session:s1", "{}", "ex", "604800"},
		{"SET", "blocklist:sid:s1", "1", "EX", "299.50"},
		{"MULTI"}, {"DEL", "perms:USER"}, {"SADD", "perms:USER", "a", "b"}, {"EXPIRE", "perms:USER", "3600"}, {"EXEC"},
		{"MULTI"}, {"DEL", "khac"}, {"EXEC"},
		{"SMEMBERS", "perms:USER"},
	}
	goc, _ := json.Marshal(vao)
	muon := [][]string{
		{"ZREMRANGEBYSCORE", "rate_limit:1.2.3.4:/p", "0", "1791170370250"},
		{"ZADD", "rate_limit:1.2.3.4:/p", "1791170430250", "1791170430250-"},
		{"ZADD", "user_sessions:u", "1791170430250", "s1"},
		{"SET", "session:s1", "{}", "EX", "604800"},
		{"SET", "blocklist:sid:s1", "1", "EX", "299.5"},
		{"DEL", "perms:USER"}, {"SADD", "perms:USER", "a", "b"}, {"EXPIRE", "perms:USER", "3600"},
		{"MULTI"}, {"DEL", "khac"}, {"EXEC"},
		{"SMEMBERS", "perms:USER"},
	}
	if got := ChuanVet(vao); !reflect.DeepEqual(got, muon) {
		t.Errorf("ChuanVet =\n  %q\nmuốn\n  %q", got, muon)
	}
	if sau, _ := json.Marshal(vao); string(sau) != string(goc) {
		t.Error("ChuanVet sửa vết vào")
	}
}

func TestSoDump(t *testing.T) {
	phien := `{"userId":"u","role":"USER","createdAt":1,"lastAuthAt":1,"lastSeenAt":2}`
	nest := []KhoaRedis{
		{Key: "perms:USER", Kieu: "set", GiaTri: []any{"a", "b"}, TTLMs: 3599000},
		{Key: "rate_limit:1.2.3.4:/p", Kieu: "zset", GiaTri: []any{[]any{"1791170430250-k0e8uk", 1791170430250.0}}, TTLMs: 61000},
		{Key: "session:s1", Kieu: "string", GiaTri: phien, TTLMs: 604800000},
		{Key: "user_sessions:u", Kieu: "zset", GiaTri: []any{[]any{"s1", 2.0}}, TTLMs: -1},
	}
	goD := []KhoaRedis{
		{Key: "perms:USER", Kieu: "set", GiaTri: []string{"a", "b"}, TTLMs: 3598000},
		{Key: "rate_limit:1.2.3.4:/p", Kieu: "zset", GiaTri: [][]any{{"1791170430250-zzzzzz", 1791170430250.0}}, TTLMs: 60500},
		{Key: "session:s1", Kieu: "string", GiaTri: phien, TTLMs: 604799000},
		{Key: "user_sessions:u", Kieu: "zset", GiaTri: [][]any{{"s1", 2.0}}, TTLMs: -1},
	}
	if lech := SoDump(nest, goD, 3*time.Second); len(lech) > 0 {
		t.Errorf("SoDump trùng (dạng Go và dạng JSON, thành viên rate_limit khác phần ngẫu nhiên) báo lệch: %q", lech)
	}
	sua := func(i int, f func(*KhoaRedis)) []KhoaRedis {
		ds := append([]KhoaRedis(nil), goD...)
		f(&ds[i])
		return ds
	}
	for _, tc := range []struct {
		ten  string
		goD  []KhoaRedis
		lech string
	}{
		{"thứ tự set", sua(0, func(k *KhoaRedis) { k.GiaTri = []string{"b", "a"} }), `key "perms:USER": giá trị`},
		{"TTL lệch quá dung sai", sua(0, func(k *KhoaRedis) { k.TTLMs = 3590000 }), "lệch quá"},
		{"TTL có/không", sua(3, func(k *KhoaRedis) { k.TTLMs = 1000 }), `key "user_sessions:u": TTL`},
		{"phiên khác byte", sua(2, func(k *KhoaRedis) { k.GiaTri = strings.Replace(phien, `"lastSeenAt":2`, `"lastSeenAt":2.0`, 1) }), `key "session:s1": giá trị`},
		{"kiểu khác", sua(2, func(k *KhoaRedis) { k.Kieu = "hash" }), "kiểu Nest string, Go hash"},
		{"rate_limit khác ms", sua(1, func(k *KhoaRedis) { k.GiaTri = [][]any{{"1791170430251-zzzzzz", 1791170430250.0}} }), "rate_limit"},
		{"thiếu key", goD[1:], `key "perms:USER": Nest có`},
		{"thừa key", append(append([]KhoaRedis(nil), goD...), KhoaRedis{Key: "blocklist:sid:s1", Kieu: "string", GiaTri: "1", TTLMs: 900000}),
			`key "blocklist:sid:s1": Go có`},
	} {
		lech := SoDump(nest, tc.goD, 3*time.Second)
		if !strings.Contains(strings.Join(lech, "\n"), tc.lech) {
			t.Errorf("%s: SoDump = %q, muốn chứa %q", tc.ten, lech, tc.lech)
		}
	}
}

func TestLenhNap(t *testing.T) {
	var ds []KhoaRedis
	raw := `[{"key":"s","kieu":"string","giaTri":"v","ttlMs":-1},
	  {"key":"p","kieu":"set","giaTri":["b","a"],"ttlMs":10},
	  {"key":"z","kieu":"zset","giaTri":[["m1",1791170430250],["m2",2.5]],"ttlMs":-1},
	  {"key":"h","kieu":"hash","giaTri":[["tokens","4"],["updated","1791170430250"]],"ttlMs":-1},
	  {"key":"l","kieu":"list","giaTri":["x","y"],"ttlMs":-1}]`
	if err := json.Unmarshal([]byte(raw), &ds); err != nil {
		t.Fatal(err)
	}
	muon := [][]any{
		{"SET", "s", "v"},
		{"SADD", "p", "b", "a"},
		{"ZADD", "z", 1791170430250.0, "m1", 2.5, "m2"},
		{"HSET", "h", "tokens", "4", "updated", "1791170430250"},
		{"RPUSH", "l", "x", "y"},
	}
	for i, k := range ds {
		got, err := lenhNap(k)
		if err != nil || !reflect.DeepEqual(got, muon[i]) {
			t.Errorf("lenhNap(%s) = %v, %v; muốn %v", k.Key, got, err, muon[i])
		}
	}
	for _, sai := range []KhoaRedis{
		{Key: "s", Kieu: "string", GiaTri: 5.0},
		{Key: "p", Kieu: "set", GiaTri: []any{}},
		{Key: "z", Kieu: "zset", GiaTri: []any{"m1"}},
		{Key: "x", Kieu: "stream", GiaTri: []any{"a"}},
	} {
		if _, err := lenhNap(sai); err == nil {
			t.Errorf("lenhNap(%+v) không báo lỗi", sai)
		}
	}
}

func TestSoAudit(t *testing.T) {
	s := func(v string) *string { return &v }
	moc := time.Date(2026, 10, 5, 3, 20, 32, 250e6, time.UTC)
	nest := []DongAudit{{UserID: s("u"), Action: "user.token.refreshed", EntityType: "User", EntityID: "u",
		NewValue: json.RawMessage(`{"sid": "s1"}`), IPAddress: s("10.121.0.1"), UserAgent: s("unknown"),
		CorrelationID: s("c"), CreatedAt: moc}}
	goA := []DongAudit{nest[0]}
	goA[0].NewValue = json.RawMessage(`{"sid":"s1"}`)
	goA[0].CreatedAt = moc.In(time.FixedZone("x", 7*3600))
	if lech := SoAudit(nest, goA); len(lech) > 0 {
		t.Errorf("SoAudit (new_value khác khoảng trắng, created_at khác múi giờ) báo lệch: %q", lech)
	}
	for _, tc := range []struct {
		ten  string
		sua  func(*DongAudit)
		lech string
	}{
		{"user_id NULL", func(d *DongAudit) { d.UserID = nil }, "user_id: Nest \"u\", Go NULL"},
		{"action", func(d *DongAudit) { d.Action = "user.logout" }, "action"},
		{"new_value", func(d *DongAudit) { d.NewValue = json.RawMessage(`{"sid":"s2"}`) }, "new_value"},
		{"new_value NULL", func(d *DongAudit) { d.NewValue = nil }, "new_value"},
		{"user_agent", func(d *DongAudit) { d.UserAgent = s("") }, "user_agent"},
		{"created_at", func(d *DongAudit) { d.CreatedAt = moc.Add(time.Millisecond) }, "created_at"},
	} {
		g := []DongAudit{goA[0]}
		tc.sua(&g[0])
		if lech := SoAudit(nest, g); !strings.Contains(strings.Join(lech, "\n"), tc.lech) {
			t.Errorf("%s: SoAudit = %q, muốn chứa %q", tc.ten, lech, tc.lech)
		}
	}
	if lech := SoAudit(nest, nil); len(lech) != 1 || !strings.Contains(lech[0], "Nest 1 dòng, Go 0 dòng") {
		t.Errorf("SoAudit thiếu dòng = %q", lech)
	}
}

// T10-I1, B2-I1 của review lát 2c: new_value so theo GIÁ TRỊ số thập phân
// chính xác (decode UseNumber, big.Rat.SetString) — không float64 (gộp
// 0.1 với 0.1000000000000000055511151231257827, 12345678901234567000 với
// 12345678901234567890), không byte (golden ghi 1e+21, 5e-324 sau
// JSON.parse/stringify của probe, new_value::text của Postgres ghi dạng thập
// phân thường). Dùng chung cho V3 (SoAudit: Audit, AuditAnDanh) và V2 (replay
// golden offline, cmd/api). Hàm thuần.
func TestJsonBang_SoThapPhanChinhXac(t *testing.T) {
	daiNho := "0." + strings.Repeat("0", 323) + "5" // 5e-324 viết thập phân
	for _, c := range []struct {
		a, b string
		bang bool
	}{
		{`{"r":[0.1]}`, `{"r":[0.1000000000000000055511151231257827]}`, false},
		{`{"r":[12345678901234567000]}`, `{"r":[12345678901234567890]}`, false},
		{`{"r":[9007199254740993]}`, `{"r":[9007199254740992]}`, false},
		{`{"r":1e+21}`, `{"r":1000000000000000000000}`, true},
		{`{"r":1E21}`, `{"r":1000000000000000000000.000}`, true},
		{`{"r":5e-324}`, `{"r":` + daiNho + `}`, true},
		{`{"r":[0.1, 1.0, -0]}`, `{"r":[1e-1, 1, 0]}`, true},
		{`{"r":1}`, `{"r":"1"}`, false},
		{`{"r":1,"a":"x"}`, `{"a":"x","r":1}`, true},
		{`{"r":{"s":[1,{"t":2.50}]}}`, `{"r":{"s":[1,{"t":2.5}]}}`, true},
		{`{"r":{"s":[1,{"t":2.5}]}}`, `{"r":{"s":[1,{"t":2.5000000000000001}]}}`, false},
		{`{"r":[1,2]}`, `{"r":[2,1]}`, false},
		{`{"r":[1]}`, `{"r":[1,1]}`, false},
		{`{"r":null}`, `{"r":null}`, true},
		{`{"r":null}`, `{"r":0}`, false},
		{`{"r":true}`, `{"r":1}`, false},
		{`{"r":{}}`, `{"r":[]}`, false},
		{`{"r":1}`, `{"r":1,"x":null}`, false},
		{``, `null`, true},
		{`null`, `{}`, false},
		{`{"r":1} x`, `{"r":1}`, false},
		{`{"r":1}{}`, `{"r":1}`, false},
		{`{"r":`, `{"r":1}`, false},
	} {
		if got := jsonBang(json.RawMessage(c.a), json.RawMessage(c.b)); got != c.bang {
			t.Errorf("jsonBang(%.60s, %.60s) = %v, muốn %v", c.a, c.b, got, c.bang)
		}
		if got := jsonBang(json.RawMessage(c.b), json.RawMessage(c.a)); got != c.bang {
			t.Errorf("jsonBang đảo (%.60s, %.60s) = %v, muốn %v", c.b, c.a, got, c.bang)
		}
	}
	// Qua SoAudit (V2, V3): lệch số chính xác thành một dòng lệch new_value.
	n := []DongAudit{{Action: "user.anonymized", NewValue: json.RawMessage(`{"reason":[0.1]}`)}}
	g := []DongAudit{{Action: "user.anonymized", NewValue: json.RawMessage(`{"reason":[0.1000000000000000055511151231257827]}`)}}
	if l := SoAudit(n, g); len(l) != 1 || !strings.Contains(l[0], "new_value") {
		t.Errorf("SoAudit = %q, muốn đúng một lệch new_value", l)
	}
}
