package authdiff

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Biến thể authdiff của spec SP2 §11.5 (tên do plan 2a Task 12 chốt), đúng
// thứ tự KichBan2a trả, kèm status Nest của bước đích.
var bienThe2a = map[string][]string{
	"refresh": {"ok-khac-giay 201", "ok-cung-giay 201", "khong-cookie 401", "cookie-rong 401", "cookie-rac 500",
		"access-lam-cookie 500", "het-han 500", "tokentype-sai 401", "dung-lai 401", "sau-logout 401", "user-xoa 401",
		"duoi-phien 201", "perms-vang 201", "seller 201", "admin 201", "than-hong 400", "than-110kb 500",
		"gzip-hop-le 201", "429 429"},
	"logout": {"ok 201", "token-cu 201", "khong-token 401", "bearer-rac 401", "refresh-lam-bearer 401", "lan-hai 401",
		"phien-ma 401", "thieu-csrf 403", "cookie-khac-header 403", "chi-header 403", "cap-phan-tram 403",
		"hai-header-xsrf 201", "cap-tu-sinh 201", "than-hong 400", "429 429", "token-khong-exp 201"},
}

// Biến thể authdiff của spec SP2 §12.5.5 (bảng "authdiff"), đúng thứ tự
// KichBan2b trả, kèm status Nest của bước đích.
var bienThe2b = map[string][]string{
	"login": {"ok 201", "ok-seller 201", "ok-admin 201", "ok-perms-vang 201", "ok-dem-cu 201", "ok-duoi-phien 201",
		"ok-user-khoa 201", "sai-mat-khau 401", "sai-dem-4 401", "khong-co-user 401", "email-khac-hoa 401", "khoa-email 401",
		"khoa-ip 401", "khoa-ca-hai 401", "dem-hex 401", "dem-la-500 500", "dto-400 400", "email-surrogate-500 500",
		"than-ngoac 400", "429 429", "tb-can 429"},
	"register": {"ok 201", "ok-mat-khau-dai 201", "ok-perms-vang 201", "ok-ten-surrogate 201", "ok-ten-khoang-trang 201",
		"ok-email-hoa 201", "ok-email-quoted 201", "trung-email 409", "dto-thieu-ten 400", "dto-email-sai 400",
		"dto-key-la 400", "dto-mang 400", "email-surrogate-500 500", "ten-nul-500 500", "than-ngoac 400", "429 429"},
}

var tenDauHopLe = map[string]bool{"email": true, "matkhau": true, "uid": true, "sid": true, "access": true,
	"refresh": true, "xsrf": true, "refresh-loai-access": true, "access-khong-exp": true,
	"matkhau-dai": true, "email-seed": true, "email-hoa": true, "email-quoted": true, "ip": true, "ms": true, "uid-moi": true,
	"nan-nhan": true, "nan-nhan-hoa": true, "email-nan-nhan": true}

// cacChuoiCua: mọi chuỗi có thể mang dấu thay của một bước.
func cacChuoiCua(b Buoc) []string {
	ra := []string{b.YeuCau.Path}
	for _, vs := range b.YeuCau.Header {
		ra = append(ra, vs...)
	}
	ra = append(ra, string(b.YeuCau.Than), b.RedisDel, b.XoaUser, b.IDUserMoi)
	ra = append(ra, b.RedisLenh...)
	if b.RedisSet != nil {
		ra = append(ra, b.RedisSet.Key, b.RedisSet.Value)
	}
	if b.SuaUser != nil {
		ra = append(ra, b.SuaUser.ID)
	}
	return ra
}

// pathRoute: path của bước đích theo route.
var pathRoute = map[string]string{"refresh": pathRefresh, "logout": pathLogout, "login": pathLogin, "register": pathRegister}

// pathDichDung: path của bước đích đúng route — anonymize (lát 2c): một
// segment userId bất kỳ (có thể mang dấu thay) giữa /api/v1/auth/ và
// /anonymize.
func pathDichDung(route, path string) bool {
	if route == routeAnDanh {
		return mauPathAnDanh.MatchString(path)
	}
	return path == pathRoute[route]
}

// KichBan2a đủ biến thể của §11.5 (19 refresh, 16 logout) đúng thứ tự và
// status, mỗi kịch bản hợp lệ (kiemKichBan).
func TestKichBan2a_DuBienTheVaHopLe(t *testing.T) {
	kiemKichBan(t, KichBan2a(), bienThe2a)
}

// KichBan2b đủ 37 biến thể của §12.5.5 (21 login, 16 register) đúng thứ tự
// và status, mỗi kịch bản hợp lệ (kiemKichBan); thêm: bước đích 201 dùng đúng
// một sid và một XSRF, bước đích khác không dùng hàng đợi; register 201 có
// bước IDUserMoi «uid-moi» trước đích (id user tất định); EmailSeed chỉ ở
// trung-email, ok-email-hoa; thân của mọi bước HTTP là JSON hợp lệ (dấu thay
// bằng chữ) trừ than-ngoac; mã nguồn không chứa escape unicode dạng văn bản.
func TestKichBan2b_DuBienTheVaHopLe(t *testing.T) {
	ds := KichBan2b()
	kiemKichBan(t, ds, bienThe2b)
	if len(ds) != 37 {
		t.Errorf("KichBan2b có %d biến thể, muốn 37", len(ds))
	}
	for _, kb := range ds {
		dich := kb.Buoc[len(kb.Buoc)-1]
		phat := kb.MuonStatus == 201
		if phat && (dich.SoUUID != 1 || dich.SoHex32 != 1) || !phat && (dich.SoUUID != 0 || dich.SoHex32 != 0) {
			t.Errorf("%s/%s: bước đích hàng đợi uuid %d, hex32 %d", kb.Route, kb.BienThe, dich.SoUUID, dich.SoHex32)
		}
		if kb.Route == "register" && phat && !slices.ContainsFunc(kb.Buoc, func(b Buoc) bool { return b.IDUserMoi == "«uid-moi»" }) {
			t.Errorf("register/%s: 201 mà không có bước IDUserMoi «uid-moi»", kb.BienThe)
		}
		if kb.EmailSeed != (kb.Route == "register" && (kb.BienThe == "trung-email" || kb.BienThe == "ok-email-hoa")) {
			t.Errorf("%s/%s: EmailSeed %v", kb.Route, kb.BienThe, kb.EmailSeed)
		}
		for _, b := range kb.Buoc {
			if b.YeuCau.Method == "" || kb.BienThe == "than-ngoac" && b.Dich {
				continue
			}
			than := mauDau.ReplaceAllString(string(b.YeuCau.Than), "x")
			if !json.Valid([]byte(than)) {
				t.Errorf("%s/%s bước %s: thân không phải JSON: %s", kb.Route, kb.BienThe, b.Ten, b.YeuCau.Than)
			}
		}
	}
	nguon, err := os.ReadFile("kichban2b.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`\\u[0-9a-fA-F]{4}`).Match(nguon) {
		t.Error("kichban2b.go chứa escape unicode dạng văn bản (hợp đồng 2b §0)")
	}
}

// kiemKichBan: ds có đúng các biến thể của muon (route ⇒ "biến thể status",
// đúng thứ tự); mỗi kịch bản: ThuTu liên tục từ 1; đúng một bước đích, cuối
// cùng, đúng path của route; tên bước không trùng; bước không HTTP có đúng
// một thao tác; dấu thay đều có tên hợp lệ và "@bước" trỏ bước HTTP đứng
// trước; bước RedisLenh chỉ dùng lệnh của LenhRedisDuoc; hàng đợi chỉ ở
// login, register (uuid) và login/refresh/register (hex32).
func kiemKichBan(t *testing.T, ds []KichBan, muon map[string][]string) {
	t.Helper()
	theoRoute := map[string][]string{}
	for _, kb := range ds {
		theoRoute[kb.Route] = append(theoRoute[kb.Route], fmt.Sprintf("%s %d", kb.BienThe, kb.MuonStatus))
		if kb.ThuTu != len(theoRoute[kb.Route]) {
			t.Errorf("%s/%s: ThuTu %d, muốn %d", kb.Route, kb.BienThe, kb.ThuTu, len(theoRoute[kb.Route]))
		}
		ten := map[string]int{}
		soDich := 0
		for i, b := range kb.Buoc {
			if _, co := ten[b.Ten]; co || b.Ten == "" {
				t.Errorf("%s/%s: tên bước %q trùng hay rỗng", kb.Route, kb.BienThe, b.Ten)
			}
			ten[b.Ten] = i
			if b.Dich {
				soDich++
				if i != len(kb.Buoc)-1 || !pathDichDung(kb.Route, b.YeuCau.Path) || b.Lap > 1 {
					t.Errorf("%s/%s: bước đích %d phải là bước cuối, path của route (có %s), không lặp", kb.Route,
						kb.BienThe, i, b.YeuCau.Path)
				}
			}
			if b.YeuCau.Method == "" {
				n := 0
				for _, co := range []bool{b.RedisSet != nil, b.RedisDel != "", b.XoaUser != "", len(b.RedisLenh) > 0,
					b.SuaUser != nil, b.IDUserMoi != ""} {
					if co {
						n++
					}
				}
				if n != 1 || b.Dich {
					t.Errorf("%s/%s bước %s: bước dựng phải có đúng một thao tác và không là đích", kb.Route, kb.BienThe, b.Ten)
				}
				// Bước RedisLenh chỉ dùng lệnh của LenhRedisDuoc (thaoTac chặn
				// lệnh khác trước khi gửi; ở đây kịch bản không dựa vào chốt đó).
				if len(b.RedisLenh) > 0 && !slices.Contains(LenhRedisDuoc, b.RedisLenh[0]) {
					t.Errorf("%s/%s bước %s: redisLenh %q không thuộc LenhRedisDuoc %q", kb.Route, kb.BienThe, b.Ten,
						b.RedisLenh[0], LenhRedisDuoc)
				}
			}
			phat := b.YeuCau.Path == pathLogin || b.YeuCau.Path == pathRegister
			if (b.SoUUID > 0 && !phat) || (b.SoHex32 > 0 && !phat && b.YeuCau.Path != pathRefresh) {
				t.Errorf("%s/%s bước %s: hàng đợi chỉ cho login, register (uuid) và login/refresh/register (hex32)",
					kb.Route, kb.BienThe, b.Ten)
			}
			for _, s := range cacChuoiCua(b) {
				for _, m := range mauDau.FindAllStringSubmatch(s, -1) {
					if !tenDauHopLe[m[1]] {
						t.Errorf("%s/%s bước %s: dấu lạ %s", kb.Route, kb.BienThe, b.Ten, m[0])
					}
					if j, co := ten[m[2]]; m[2] != "" && (!co || j >= i || kb.Buoc[j].YeuCau.Method == "") {
						t.Errorf("%s/%s bước %s: %s không trỏ bước HTTP đứng trước", kb.Route, kb.BienThe, b.Ten, m[0])
					}
				}
			}
		}
		if soDich != 1 {
			t.Errorf("%s/%s: %d bước đích, muốn 1", kb.Route, kb.BienThe, soDich)
		}
	}
	for r, m := range muon {
		if !slices.Equal(theoRoute[r], m) {
			t.Errorf("biến thể %s:\n  có  %q\n  muốn %q", r, theoRoute[r], m)
		}
	}
	if len(theoRoute) != len(muon) {
		t.Errorf("route của kịch bản: %v", theoRoute)
	}
}

// ThongSoCap: tài khoản xoay vòng trong 049941…049970 (Email đè), XFF
// 10.121.<a ≥ 1>.<b> riêng cho mọi (biến thể, cặp), mốc đầu lệch nhau so với
// ranh giới giây.
func TestThongSoCap(t *testing.T) {
	xff := map[string]string{}
	lech := map[int64]bool{}
	mauEmail := regexp.MustCompile(`^user_0499(4[1-9]|5[0-9]|6[0-9]|70)@flashsale\.com$`)
	mauEmailMoi := regexp.MustCompile(`^sp2-dk-(14[1-9]|15[0-6])-[0-7]@flashsale\.test$`)
	// Dải octet thứ ba của XFF theo route (hợp đồng 2b §0 "XFF"; anonymize:
	// hợp đồng 2c §0 "XFF", 70 + ThuTu).
	dai := map[string][2]int{"refresh": {1, 19}, "logout": {101, 116}, "login": {41, 61}, "register": {141, 156},
		"anonymize": {71, 99}}
	for _, kb := range kichBanThongSo() {
		for c := range 8 {
			email, x, ms := ThongSoCap(kb, c)
			moi := kb.Route == "register" && !kb.EmailSeed && kb.Email == ""
			if kb.Email != "" && email != kb.Email || kb.Email == "" && !moi && !mauEmail.MatchString(email) ||
				moi && !mauEmailMoi.MatchString(email) {
				t.Errorf("%s/%s cặp %d: email %q", kb.Route, kb.BienThe, c, email)
			}
			var a, b int
			if _, err := fmt.Sscanf(x, "10.121.%d.%d", &a, &b); err != nil || a < dai[kb.Route][0] || a > dai[kb.Route][1] ||
				b != c+1 {
				t.Errorf("%s/%s cặp %d: XFF %q ngoài 10.121.<a ∈ %v>.<cặp + 1>", kb.Route, kb.BienThe, c, x, dai[kb.Route])
			}
			if k, co := xff[x]; co {
				t.Errorf("XFF %s dùng hai lần: %s và %s/%s cặp %d", x, k, kb.Route, kb.BienThe, c)
			}
			xff[x] = fmt.Sprintf("%s/%s cặp %d", kb.Route, kb.BienThe, c)
			lech[ms%1000] = true
		}
	}
	if len(lech) < 6 {
		t.Errorf("mốc đầu chỉ có %d vị trí so với ranh giới giây: %v", len(lech), lech)
	}
	if e, _, _ := ThongSoCap(KichBan{Route: "refresh", ThuTu: 1}, 0); e != "user_049948@flashsale.com" {
		t.Errorf("ThongSoCap(refresh 1, cặp 0) email %q", e)
	}
	if e, x, _ := ThongSoCap(KichBan{Route: "register", ThuTu: 3}, 5); e != "sp2-dk-143-5@flashsale.test" || x != "10.121.143.6" {
		t.Errorf("ThongSoCap(register 3, cặp 5) = %q, %q", e, x)
	}
	if e, x, _ := ThongSoCap(KichBan{Route: "register", ThuTu: 3, EmailSeed: true}, 5); e != "user_049967@flashsale.com" ||
		x != "10.121.143.6" {
		t.Errorf("ThongSoCap(register 3 EmailSeed, cặp 5) = %q, %q", e, x)
	}
	if e, x, _ := ThongSoCap(KichBan{Route: "login", ThuTu: 21}, 6); e != "user_049944@flashsale.com" || x != "10.121.61.7" {
		t.Errorf("ThongSoCap(login 21, cặp 6) = %q, %q", e, x)
	}
}

// kichBanThongSo: mọi kịch bản có XFF riêng — 2a, 2b và 2c.
func kichBanThongSo() []KichBan { return slices.Concat(KichBan2a(), KichBan2b(), KichBan2c()) }

// IDUserMoiCap: uuid hợp lệ, tất định, khác nhau theo (route, biến thể, cặp)
// trên mọi kịch bản, không trùng dải id seed 5b2c0000-0000-….
func TestIDUserMoiCap(t *testing.T) {
	mau := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-8[0-9a-f]{3}-[0-9a-f]{12}$`)
	da := map[string]string{}
	for _, kb := range kichBanThongSo() {
		for c := range 8 {
			id := IDUserMoiCap(kb, c)
			if !mau.MatchString(id) || strings.HasPrefix(id, "5b2c0000-0000-") || id != IDUserMoiCap(kb, c) {
				t.Errorf("%s/%s cặp %d: IDUserMoiCap %q", kb.Route, kb.BienThe, c, id)
			}
			if k, co := da[id]; co {
				t.Errorf("IDUserMoiCap %s trùng: %s và %s/%s cặp %d", id, k, kb.Route, kb.BienThe, c)
			}
			da[id] = fmt.Sprintf("%s/%s cặp %d", kb.Route, kb.BienThe, c)
		}
	}
	if got := IDUserMoiCap(KichBan{Route: "register", ThuTu: 1}, 2); got != "5b2c008d-0002-7000-8000-ad1f00000000" {
		t.Errorf("IDUserMoiCap(register 1, cặp 2) = %q", got)
	}
}

// hangDoiBuoc: uuid dạng v4, hex32 là 64 hex thường, tất định, khác nhau
// giữa bước, cặp, biến thể.
func TestHangDoiBuoc(t *testing.T) {
	mauUUID := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-8[0-9a-f]{3}-[0-9a-f]{12}$`)
	da := map[string]bool{}
	for _, kb := range KichBan2a()[:3] {
		for c := range 2 {
			for b := range 3 {
				u, h := hangDoiBuoc(kb, c, b, 2, 2)
				u2, h2 := hangDoiBuoc(kb, c, b, 2, 2)
				if !slices.Equal(u, u2) || !slices.Equal(h, h2) || len(u) != 2 || len(h) != 2 {
					t.Fatalf("hangDoiBuoc không tất định hay sai số lượng: %v %v", u, h)
				}
				for _, s := range slices.Concat(u, h) {
					if da[s] {
						t.Errorf("giá trị hàng đợi trùng: %s", s)
					}
					da[s] = true
				}
				for _, s := range u {
					if !mauUUID.MatchString(s) {
						t.Errorf("uuid %q không dạng v4", s)
					}
				}
				for _, s := range h {
					if !mauHex64.MatchString(s) {
						t.Errorf("hex32 %q không phải 64 hex thường", s)
					}
				}
			}
		}
	}
}

// phatThu: response 201 phát phiên tổng hợp (access ký bằng secret CI).
func phatThu(sub, role, sid, refresh, xsrf string) PhanHoi {
	acc := kyHS256(SecretCIAccess, []byte(headerKyHS256),
		fmt.Appendf(nil, `{"sub":%q,"role":%q,"sid":%q,"tokenType":"access","iat":1791180000,"exp":1791180900}`, sub, role, sid))
	h := http.Header{}
	h.Add("Set-Cookie", "refreshToken="+refresh+"; Max-Age=604800; Path=/api/v1/auth/refresh; HttpOnly; SameSite=Lax")
	h.Add("Set-Cookie", "XSRF-TOKEN="+xsrf+"; Max-Age=604800; Path=/; SameSite=Strict")
	return PhanHoi{Status: 201, Header: h, Than: []byte(`{"success":true,"data":{"accessToken":"` + acc + `","permissions":[]},"msg":"x"}`)}
}

func xacMinhHS256(t *testing.T, tok, secret string) (header, payload string) {
	t.Helper()
	p := strings.Split(tok, ".")
	if len(p) != 3 {
		t.Fatalf("không phải JWT: %q", tok)
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(p[0] + "." + p[1]))
	if base64.RawURLEncoding.EncodeToString(m.Sum(nil)) != p[2] {
		t.Fatalf("chữ ký không khớp secret")
	}
	h, _ := base64.RawURLEncoding.DecodeString(p[0])
	pl, _ := base64.RawURLEncoding.DecodeString(p[1])
	return string(h), string(pl)
}

// Dấu thay: tài khoản, lần phát gần nhất và theo tên bước, hai token ký lại;
// «matkhau» để Ben thay; dấu lạ hay bước chưa phát là lỗi.
func TestThayDau(t *testing.T) {
	nc := &nguCanh{email: "user_049941@flashsale.com"}
	if _, err := nc.thayDau("«access»", 1); err == nil {
		t.Error("«access» trước lần phát nào phải lỗi")
	}
	if err := nc.ghiPhat("login", phatThu("u-1", "USER", "s-1", "R1", "x1")); err != nil {
		t.Fatal(err)
	}
	if err := nc.ghiPhat("refresh", phatThu("u-1", "USER", "s-1", "R2", "x2")); err != nil {
		t.Fatal(err)
	}
	s, err := nc.thayDau("«email»|«uid»|«sid»|«refresh»|«xsrf»|«refresh@login»|«xsrf@login»|«matkhau»", 1791180001999)
	if err != nil || s != "user_049941@flashsale.com|u-1|s-1|R2|x2|R1|x1|«matkhau»" {
		t.Errorf("thayDau = %q, %v", s, err)
	}
	tok, err := nc.thayDau("«refresh-loai-access»", 1791180001999)
	if err != nil {
		t.Fatal(err)
	}
	if h, p := xacMinhHS256(t, tok, SecretCIRefresh); h != headerKyHS256 ||
		p != `{"sub":"u-1","sid":"s-1","tokenType":"access","iat":1791180001,"exp":1791784801}` {
		t.Errorf("«refresh-loai-access» = %s . %s", h, p)
	}
	tok, err = nc.thayDau("«access-khong-exp»", 1791180001999)
	if err != nil {
		t.Fatal(err)
	}
	if _, p := xacMinhHS256(t, tok, SecretCIAccess); p != `{"sub":"u-1","role":"USER","sid":"s-1","tokenType":"access","iat":1791180001}` {
		t.Errorf("«access-khong-exp» payload = %s", p)
	}
	for _, sai := range []string{"«la»", "«refresh@khong-co»"} {
		if _, err := nc.thayDau(sai, 1); err == nil {
			t.Errorf("thayDau(%q) phải lỗi", sai)
		}
	}
	if err := nc.ghiPhat("x", PhanHoi{Status: 201, Than: []byte(`{"data":{}}`)}); err == nil {
		t.Error("ghiPhat không có accessToken phải lỗi")
	}
}

// Dấu của lát 2b: «email-seed», «email-hoa», «email-quoted» (nháy kép escape
// cho chuỗi JSON), «ip», «ms», «uid-moi»; «matkhau-dai» để Ben thay; dấu
// không cần lần phát nào. Thân JSON có «email-quoted» đọc ra đúng email mà
// isEmail nhận (phần user trong nháy kép).
func TestThayDau_DauLat2b(t *testing.T) {
	nc := &nguCanh{email: "sp2-dk-141-0@flashsale.test", emailSeed: "user_049948@flashsale.com", xff: "10.121.141.1",
		idMoi: "5b2c008d-0000-7000-8000-ad1f00000000"}
	s, err := nc.thayDau("«email»|«email-seed»|«email-hoa»|«ip»|«ms»|«uid-moi»|«matkhau-dai»|«matkhau»", 1791180000137)
	if err != nil || s != "sp2-dk-141-0@flashsale.test|user_049948@flashsale.com|Sp2-dk-141-0@flashsale.test|10.121.141.1|"+
		"1791180000137|5b2c008d-0000-7000-8000-ad1f00000000|«matkhau-dai»|«matkhau»" {
		t.Errorf("thayDau = %q, %v", s, err)
	}
	than, err := nc.thayDau(`{"email":"«email-quoted»","password":"«matkhau»","name":"Q"}`, 1)
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Email string }
	if err := json.Unmarshal([]byte(than), &v); err != nil || v.Email != `"a@sp2-dk-141-0"@flashsale.test` {
		t.Errorf("thân %s ⇒ email %q, %v", than, v.Email, err)
	}
}

// emailDump: email của cặp, rồi email (chuỗi) của thân JSON object nếu khác;
// mật khẩu thử = password (chuỗi) của thân, không có ⇒ «matkhau».
func TestEmailDump(t *testing.T) {
	for _, ca := range []struct {
		than string
		muon [][2]string
	}{
		{`{"email":"a@x.co","password":"«matkhau-dai»"}`, [][2]string{{"a@x.co", DauMatKhauDai}}},
		{`{"email":"User_a@x.co","password":"SaiMatKhau1"}`, [][2]string{{"a@x.co", "SaiMatKhau1"}, {"User_a@x.co", "SaiMatKhau1"}}},
		{`{"email":5,"password":["x"]}`, [][2]string{{"a@x.co", DauMatKhau}}},
		{`[1,2]`, [][2]string{{"a@x.co", DauMatKhau}}},
		{`{`, [][2]string{{"a@x.co", DauMatKhau}}},
		{``, [][2]string{{"a@x.co", DauMatKhau}}},
	} {
		if got := emailDump("a@x.co", []byte(ca.than)); !slices.Equal(got, ca.muon) {
			t.Errorf("emailDump(%q) = %q, muốn %q", ca.than, got, ca.muon)
		}
	}
}

// ── Bên giả ─────────────────────────────────────────────────────────────────

// benGia: bên trong bộ nhớ — login và register phát phiên từ hàng đợi,
// refresh 201 khi cookie đúng refresh đang có, còn lại 401; vết, dump, audit,
// dòng iam.users tổng hợp. sua, suaUser cho phép một bên lệch ở một chỗ.
type benGia struct {
	ms          int64
	uuid, hex32 []string
	vet         [][]string
	refresh     string
	sua         func(y YeuCau, ph *PhanHoi, tt *TrangThai, vet *[][]string)
	suaUser     func(d *DongUser)
	loiHa       error
	daXoa       int
	tt          TrangThai
	hoiUser     []string // "email|mật khẩu thử" của mỗi lần UserTheoEmail
	// Lát 2c: lần Gui; "id|mật khẩu thử" của mỗi lần UserTheoID; entity_id của
	// mỗi lần AuditAnDanh; sửa dòng nạn nhân; audit anonymize (nil ⇒ một dòng).
	soGui     int
	hoiUserID []string
	hoiAudit  []string
	suaUserAD func(d *DongUserAD)
	auditAD   func(entityID string) []DongAudit
}

func (b *benGia) DatDongHo(ms int64)              { b.ms = ms }
func (b *benGia) DatHangDoi(uuid, hex32 []string) { b.uuid, b.hex32 = uuid, hex32 }
func (b *benGia) Xoa(context.Context) error       { b.daXoa++; b.refresh = ""; return nil }
func (b *benGia) Vet() [][]string                 { v := b.vet; b.vet = nil; return v }
func (b *benGia) ThaoTac(_ context.Context, bc Buoc) error {
	if bc.XoaUser != "u-1" {
		return fmt.Errorf("xoá user %q", bc.XoaUser)
	}
	return nil
}

func (b *benGia) Gui(_ context.Context, y YeuCau) (PhanHoi, error) {
	b.soGui++
	if b.loiHa != nil {
		return PhanHoi{}, b.loiHa
	}
	ph := PhanHoi{Status: 401, Header: http.Header{"Content-Type": {"application/json"}}, Than: []byte(`{"msg":"x"}`)}
	b.tt = TrangThai{Redis: []KhoaRedis{{Key: "k", Kieu: "string", GiaTri: "v", TTLMs: -1}},
		Audit: []DongAudit{{Action: "a", CreatedAt: time.UnixMilli(b.ms)}}, SoDongAudit: 1}
	b.vet = append(b.vet, []string{"GET", "session:s"})
	switch {
	case (y.Path == pathLogin || y.Path == pathRegister) && len(b.uuid) == 1 && len(b.hex32) == 1:
		b.refresh = "R-" + b.hex32[0][:6]
		ph = phatThu("u-1", "USER", b.uuid[0], b.refresh, b.hex32[0])
		b.uuid, b.hex32 = nil, nil
	case y.Path == pathRefresh && slices.Contains(y.Header["Cookie"], "refreshToken="+b.refresh) && len(b.hex32) == 1:
		ph = phatThu("u-1", "USER", "s", b.refresh, b.hex32[0])
		b.hex32 = nil
	}
	if b.sua != nil {
		b.sua(y, &ph, &b.tt, &b.vet)
	}
	return ph, nil
}

func (b *benGia) TrangThai(context.Context, string) (TrangThai, error) {
	tt := b.tt
	if n := len(b.uuid) + len(b.hex32); n > 0 {
		tt.LoiHang = []string{fmt.Sprintf("thừa %d", n)}
	}
	return tt, nil
}

func (b *benGia) UserTheoEmail(_ context.Context, email, thu string) ([]DongUser, error) {
	b.hoiUser = append(b.hoiUser, email+"|"+thu)
	d := DongUser{ID: "u-1", Email: email, Role: "USER", Status: 1,
		MatKhau: MatKhauChuan{PhienBan: "2b", Cost: 10, KhopMatKhauThu: true, Khop72Dau: true}}
	if b.suaUser != nil {
		b.suaUser(&d)
	}
	return []DongUser{d}, nil
}

func (b *benGia) UserTheoID(_ context.Context, id, thu string) ([]DongUserAD, error) {
	b.hoiUserID = append(b.hoiUserID, id+"|"+thu)
	d := DongUserAD{DongUser: DongUser{ID: id, Email: "sp2-anon-015@flashsale.test", Role: "USER", Status: 1,
		MatKhau: MatKhauChuan{PhienBan: "2b", Cost: 10, KhopMatKhauThu: true, Khop72Dau: true}}}
	if b.suaUserAD != nil {
		b.suaUserAD(&d)
	}
	return []DongUserAD{d}, nil
}

func (b *benGia) AuditAnDanh(_ context.Context, entityID string) ([]DongAudit, error) {
	b.hoiAudit = append(b.hoiAudit, entityID)
	if b.auditAD != nil {
		return b.auditAD(entityID), nil
	}
	return []DongAudit{{Action: "user.anonymized", EntityType: "User", EntityID: entityID, CreatedAt: time.UnixMilli(b.ms)}}, nil
}

func kichBanThu() KichBan {
	return KichBan{Route: "refresh", BienThe: "thu", ThuTu: 1, MuonStatus: 201, Buoc: []Buoc{
		buocLogin("login"),
		{Ten: "xoa-user", XoaUser: "«uid»"},
		{Ten: "dich", Dich: true, TienDongHo: 1000, SoHex32: 1, YeuCau: YeuCau{Method: http.MethodPost, Path: pathRefresh,
			Header: hdr("Cookie", "refreshToken=«refresh»")}},
	}}
}

// ChayCap: hai bên giống nhau ⇒ không lệch, đếm đã so; mỗi loại khác biệt
// (status, thân, header, Set-Cookie, vết, dump, audit, hàng đợi) ra dòng lệch
// của đúng bước; Nest khác MuonStatus ⇒ SaiKyVong; G không dựng được request
// ⇒ lệch chứ không lỗi; hạ tầng hỏng ⇒ lỗi.
func TestChayCap_KhopVaLech(t *testing.T) {
	ctx := context.Background()
	n0, g0 := &benGia{}, &benGia{}
	kq, err := ChayCap(ctx, kichBanThu(), 2, n0, g0)
	if err != nil || len(kq.Lech) != 0 || kq.SaiKyVong != "" || kq.StatusNest != 201 || kq.StatusGo != 201 {
		t.Fatalf("hai bên giống nhau: %+v, %v", kq, err)
	}
	if kq.DaSo != (DaSo{Buoc: 3, Request: 2, LenhRedis: 2, KhoaRedis: 3, DongAudit: 3, DongUser: 1}) {
		t.Errorf("DaSo = %+v", kq.DaSo)
	}
	// Dòng iam.users chỉ đọc sau bước đích: email của cặp, mật khẩu thử «matkhau» (thân không có password).
	email, _, _ := ThongSoCap(kichBanThu(), 2)
	if muon := []string{email + "|" + DauMatKhau}; !slices.Equal(n0.hoiUser, muon) || !slices.Equal(g0.hoiUser, muon) {
		t.Errorf("UserTheoEmail: N %q, G %q, muốn %q", n0.hoiUser, g0.hoiUser, muon)
	}
	for _, ca := range []struct {
		ten  string
		sua  func(y YeuCau, ph *PhanHoi, tt *TrangThai, vet *[][]string)
		muon string
	}{
		{"status", func(y YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) {
			if y.Path == pathRefresh {
				ph.Status = 500
			}
		}, "bước 2 dich: status Nest [201], Go [500]"},
		{"than", func(y YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) {
			if y.Path == pathRefresh {
				ph.Than = []byte(`{"msg":"y"}`)
			}
		}, `bước 2 dich: thân Nest`},
		{"header", func(_ YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) { ph.Header.Set("X-La", "1") },
			`bước 0 login: header X-La: Nest [], Go ["1"]`},
		{"header-volatile", func(_ YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) {
			ph.Header.Set("Etag", "W/x")
			ph.Header.Set("Date", "y")
		}, ""},
		{"set-cookie", func(_ YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) {
			if sc := ph.Header.Values("Set-Cookie"); len(sc) == 2 {
				ph.Header["Set-Cookie"][1] = strings.Replace(sc[1], "; SameSite=Strict", "", 1)
			}
		}, "bước 0 login: Set-Cookie[1] XSRF-TOKEN: thuộc tính"},
		{"vet", func(_ YeuCau, _ *PhanHoi, _ *TrangThai, v *[][]string) { *v = append(*v, []string{"DEL", "x"}) },
			"bước 0 login: vết lệnh Redis lệch"},
		{"dump", func(_ YeuCau, _ *PhanHoi, tt *TrangThai, _ *[][]string) { tt.Redis[0].GiaTri = "khac" },
			`bước 0 login: key "k": giá trị Nest "v", Go "khac"`},
		{"audit", func(_ YeuCau, _ *PhanHoi, tt *TrangThai, _ *[][]string) { tt.Audit[0].Action = "b" },
			`bước 0 login: audit[0] action: Nest "a", Go "b"`},
		// B2-M2 của review lát 2c: số dòng TOÀN platform.audit_logs — dòng thừa
		// ngoài bộ lọc correlation_id hay (action, entity_id) cũng là lệch.
		{"audit-toan-bang", func(_ YeuCau, _ *PhanHoi, tt *TrangThai, _ *[][]string) { tt.SoDongAudit = 2 },
			"bước 0 login: platform.audit_logs toàn bảng: Nest 1 dòng, Go 2 dòng"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			kq, err := ChayCap(ctx, kichBanThu(), 0, &benGia{}, &benGia{sua: ca.sua})
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(kq.Lech, "\n")
			if ca.muon == "" && got != "" || ca.muon != "" && !strings.Contains(got, ca.muon) {
				t.Errorf("lệch =\n%s\nmuốn chứa %q", got, ca.muon)
			}
		})
	}
	t.Run("dong-user", func(t *testing.T) {
		kq, err := ChayCap(ctx, kichBanThu(), 0, &benGia{}, &benGia{suaUser: func(d *DongUser) { d.MatKhau.Cost = 4 }})
		if err != nil || !slices.ContainsFunc(kq.Lech, func(l string) bool {
			return strings.HasPrefix(l, "bước 2 dich: iam.users[0] password: Nest {PhienBan:2b Cost:10")
		}) {
			t.Errorf("lệch = %q, %v", kq.Lech, err)
		}
	})
	// Register 201 phát phiên như login: dấu «uid», «refresh» của bước sau lấy từ nó.
	t.Run("register-phat", func(t *testing.T) {
		kb := kichBanThu()
		kb.Buoc[0].YeuCau.Path = pathRegister
		kq, err := ChayCap(ctx, kb, 0, &benGia{}, &benGia{})
		if err != nil || len(kq.Lech) != 0 || kq.StatusNest != 201 {
			t.Errorf("%+v, %v", kq, err)
		}
	})
	t.Run("hang-doi", func(t *testing.T) {
		g := &benGia{}
		g.sua = func(y YeuCau, _ *PhanHoi, _ *TrangThai, _ *[][]string) {
			if y.Path == pathLogin {
				g.uuid = []string{"thua"}
			}
		}
		kq, _ := ChayCap(ctx, kichBanThu(), 0, &benGia{}, g)
		if !slices.Contains(kq.Lech, "bước 0 login: hàng đợi Go: thừa 1") {
			t.Errorf("lệch = %q", kq.Lech)
		}
	})
	t.Run("sai-ky-vong", func(t *testing.T) {
		kb := kichBanThu()
		kb.MuonStatus = 401
		kq, _ := ChayCap(ctx, kb, 0, &benGia{}, &benGia{})
		if kq.SaiKyVong != "bước đích ở N ra 201, kịch bản khai 401" || len(kq.Lech) != 0 {
			t.Errorf("%+v", kq)
		}
	})
	t.Run("g-khong-dung-duoc", func(t *testing.T) {
		g := &benGia{sua: func(y YeuCau, ph *PhanHoi, _ *TrangThai, _ *[][]string) {
			if y.Path == pathLogin {
				ph.Status, ph.Than = 401, []byte(`{"msg":"x"}`)
			}
		}}
		kq, err := ChayCap(ctx, kichBanThu(), 0, &benGia{}, g)
		got := strings.Join(kq.Lech, "\n")
		if err != nil || !strings.Contains(got, "lượt G dừng: bước 1 xoa-user") || !strings.Contains(got, "bước 2 dich: G không chạy tới") {
			t.Errorf("lệch =\n%s\nlỗi %v", got, err)
		}
	})
	t.Run("ha-tang", func(t *testing.T) {
		_, err := ChayCap(ctx, kichBanThu(), 0, &benGia{loiHa: errors.New("sập")}, &benGia{})
		if err == nil || !strings.Contains(err.Error(), "lượt N") {
			t.Errorf("lỗi = %v", err)
		}
	})
}

// BaoCao: bảng route × biến thể × số cặp × diff, dòng tổng, "Đã so", chi tiết
// cặp lệch; Dat đỏ khi thiếu cặp (route, biến thể), có diff, sai kỳ vọng, hay
// không so được gì.
func TestBaoCao_MarkdownVaDat(t *testing.T) {
	daSo := DaSo{Buoc: 2, Request: 2, LenhRedis: 5, KhoaRedis: 3, DongAudit: 1, DongUser: 2}
	var b BaoCao
	for c := range 5 {
		b.Them(KetQuaCap{Route: "refresh", BienThe: "ok", Cap: c, MuonStatus: 201, StatusNest: 201, StatusGo: 201, DaSo: daSo})
		b.Them(KetQuaCap{Route: "logout", BienThe: "ok", Cap: c, MuonStatus: 201, StatusNest: 201, StatusGo: 201, DaSo: daSo})
	}
	md := b.Markdown()
	for _, muon := range []string{
		"| Route | Biến thể | Status Nest | Số cặp | Diff |\n|---|---|---:|---:|---:|\n",
		"| refresh | ok | 201 | 5 | 0 |\n",
		"| **logout** | **1 biến thể** | | **5** | **0** |\n",
		"Đã so (lượt N, mỗi bước của mọi cặp): 20 bước, 20 request, 50 lệnh Redis (sau ChuanVet), 30 key Redis (dump sau bước), " +
			"10 dòng audit, 20 dòng iam.users (sau bước đích).",
	} {
		if !strings.Contains(md, muon) {
			t.Errorf("Markdown thiếu %q:\n%s", muon, md)
		}
	}
	if err := b.Dat(5, 5); err != nil {
		t.Errorf("Dat(5, 5) = %v", err)
	}
	if err := b.Dat(100, 5); err == nil || !strings.Contains(err.Error(), "refresh: 5 cặp < 100") {
		t.Errorf("Dat(100, 5) = %v", err)
	}
	if err := b.Dat(5, 6); err == nil || !strings.Contains(err.Error(), "logout/ok: 5 cặp < 6") {
		t.Errorf("Dat(5, 6) = %v", err)
	}
	b.Them(KetQuaCap{Route: "logout", BienThe: "ok", Cap: 9, MuonStatus: 201, StatusNest: 403, StatusGo: 201,
		Lech: []string{"bước 1 dich: status"}, SaiKyVong: "bước đích ở N ra 403, kịch bản khai 201", DaSo: daSo})
	md = b.Markdown()
	if !strings.Contains(md, "| logout | ok | 201 (SAI KỲ VỌNG ở 1 cặp) | 6 | 1 |") ||
		!strings.Contains(md, "logout/ok cặp 9 (Nest 403, Go 201):\n  - SAI KỲ VỌNG: bước đích ở N ra 403, kịch bản khai 201\n  - bước 1 dich: status") {
		t.Errorf("Markdown có lệch:\n%s", md)
	}
	err := b.Dat(5, 5)
	if err == nil || !strings.Contains(err.Error(), "logout/ok: 1 cặp có diff") || !strings.Contains(err.Error(), "sai kỳ vọng") {
		t.Errorf("Dat có lệch = %v", err)
	}
	var rong BaoCao
	rong.Them(KetQuaCap{Route: "refresh", BienThe: "ok", MuonStatus: 201, StatusNest: 201})
	if err := rong.Dat(1, 1); err == nil || !strings.Contains(err.Error(), "không so được gì") {
		t.Errorf("Dat khi không so gì = %v", err)
	}
	var khongUser BaoCao
	khongUser.Them(KetQuaCap{Route: "refresh", BienThe: "ok", MuonStatus: 201, StatusNest: 201,
		DaSo: DaSo{Buoc: 1, Request: 1, LenhRedis: 1, KhoaRedis: 1, DongAudit: 1}})
	if err := khongUser.Dat(1, 1); err == nil || !strings.Contains(err.Error(), "dòng iam.users 0") {
		t.Errorf("Dat khi không so dòng iam.users nào = %v", err)
	}
	// login, register: route có dòng iam.users (bước đích ghi hay đọc user) ⇒
	// MỖI route phải so được ≥ 1 dòng, không chỉ tổng của báo cáo.
	coUser := DaSo{Buoc: 1, Request: 1, LenhRedis: 1, KhoaRedis: 1, DongAudit: 1, DongUser: 1}
	khongDong := DaSo{Buoc: 1, Request: 1, LenhRedis: 1, KhoaRedis: 1, DongAudit: 1}
	for _, ca := range []struct {
		ten       string
		login, dk DaSo
		muonLoi   string
	}{
		{"register không dòng", coUser, khongDong, "register: không so được dòng iam.users nào"},
		{"login không dòng", khongDong, coUser, "login: không so được dòng iam.users nào"},
		{"cả hai có dòng", coUser, coUser, ""},
	} {
		var b BaoCao
		b.Them(KetQuaCap{Route: "login", BienThe: "ok", MuonStatus: 201, StatusNest: 201, DaSo: ca.login})
		b.Them(KetQuaCap{Route: "register", BienThe: "ok", MuonStatus: 201, StatusNest: 201, DaSo: ca.dk})
		err := b.Dat(1, 1)
		if ca.muonLoi == "" && err != nil || ca.muonLoi != "" && (err == nil || !strings.Contains(err.Error(), ca.muonLoi)) {
			t.Errorf("%s: Dat = %v, muốn lỗi chứa %q", ca.ten, err, ca.muonLoi)
		}
	}
	// refresh, logout (2a) không đòi theo route: tổng của báo cáo vẫn đòi > 0.
	var b2a BaoCao
	b2a.Them(KetQuaCap{Route: "refresh", BienThe: "ok", MuonStatus: 201, StatusNest: 201, DaSo: coUser})
	b2a.Them(KetQuaCap{Route: "logout", BienThe: "ok", MuonStatus: 201, StatusNest: 201, DaSo: khongDong})
	if err := b2a.Dat(1, 1); err != nil {
		t.Errorf("2a: Dat = %v, muốn nil", err)
	}
}
