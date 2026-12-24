package authdiff

// Kịch bản authdiff của lát 2b (spec SP2 §12.5.5 bảng "authdiff"; hợp đồng 2b
// §2 Task 11): 21 biến thể của login, 16 của register, tên đúng bảng. Lượt G
// chạy MỌI bước — kể cả login dựng — trên router Go (RouteChuaCat của 2b
// rỗng). Bước dựng cùng ngữ nghĩa với bước dựng golden offline (Task 10):
// RedisLenh, SuaUser, IDUserMoi. Ca có mã sai khác (urlencoded, không XFF,
// COMMIT lỗi) và ca độ sâu không nằm ở đây: golden offline khoá chúng với
// lechCoChuYAuth.

import (
	"net/http"
	"strings"
)

// MatKhauSai: mật khẩu sai cố định (công khai, qua Matches, không thể trùng
// mật khẩu lượt "P<32 hex>1"; hợp đồng 2b §0 "Tài khoản" — cùng giá trị với
// golden.MatKhauSai).
const MatKhauSai = "SaiMatKhau1"

// KichBan2b trả các biến thể authdiff của lát 2b: 21 của login, 16 của
// register.
func KichBan2b() []KichBan {
	var ra []KichBan
	for i, kb := range kichBanLogin() {
		kb.Route, kb.ThuTu = "login", i+1
		ra = append(ra, kb)
	}
	for i, kb := range kichBanRegister() {
		kb.Route, kb.ThuTu = "register", i+1
		ra = append(ra, kb)
	}
	return ra
}

// thanJSON: thân JSON object từ cặp (tên, giá trị chuỗi) — giá trị chèn
// nguyên văn (có thể mang dấu thay hay escape của văn bản JSON).
func thanJSON(kv ...string) []byte {
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i+1 < len(kv); i += 2 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"` + kv[i] + `":"` + kv[i+1] + `"`)
	}
	b.WriteString("}")
	return []byte(b.String())
}

// lenhRedis: bước dựng MỘT lệnh trên Redis DB 15.
func lenhRedis(ten string, lenh ...string) Buoc { return Buoc{Ten: ten, RedisLenh: lenh} }

func soNguyen(n int) *int { return &n }

// escSurrogate, escNUL: escape D800 (surrogate lẻ) và 0000 (NUL) trong văn
// bản JSON, dựng từ byte 0x5c để mã nguồn không chứa escape unicode dạng văn
// bản (hợp đồng 2b §0 "Escape unicode dạng văn bản").
const (
	escSurrogate = "\x5c" + "ud800"
	escNUL       = "\x5c" + "u0000"
)

func kichBanLogin() []KichBan {
	ct := hdr("Content-Type", "application/json")
	// dich: bước đích; phat ⇒ 201 dùng một sid và một XSRF của hàng đợi.
	dich := func(tien int64, than []byte, phat bool) Buoc {
		b := Buoc{Ten: "dich", Dich: true, TienDongHo: tien, YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogin,
			Header: ct, Than: than}}
		if phat {
			b.SoUUID, b.SoHex32 = 1, 1
		}
		return b
	}
	dung := thanJSON("email", DauEmail, "password", DauMatKhau)
	sai := thanJSON("email", DauEmail, "password", MatKhauSai)
	login := buocLogin("login")
	demEmail := func(v string) Buoc {
		return lenhRedis("dem-email", "SET", "login_attempts:email:"+DauEmail, v, "EX", "900")
	}
	demIP := func(v string) Buoc { return lenhRedis("dem-ip", "SET", "login_attempts:ip:«ip»", v, "EX", "3600") }
	saiX5 := Buoc{Ten: "sai-x5", YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogin, Header: ct, Than: sai}, Lap: 5}
	return []KichBan{
		// login dựng sẵn perms:USER (và phiên thứ nhất) cùng XFF ⇒ X-RateLimit-Remaining 3.
		{BienThe: "ok", MuonStatus: 201, Buoc: []Buoc{login, dich(1000, dung, true)}},
		// Redis trống ⇒ dựng lại perms:SELLER (34 quyền), perms:ADMIN (63); role lấy từ DB.
		{BienThe: "ok-seller", MuonStatus: 201, Email: "sp2-seller@flashsale.test", Buoc: []Buoc{dich(0, dung, true)}},
		{BienThe: "ok-admin", MuonStatus: 201, Email: "sp2-admin@flashsale.test", Buoc: []Buoc{dich(0, dung, true)}},
		{BienThe: "ok-perms-vang", MuonStatus: 201, Buoc: []Buoc{login, {Ten: "xoa-perms", RedisDel: "perms:USER"},
			dich(1000, dung, true)}},
		// Bộ đếm cũ email 3, ip 7 (chưa khoá) ⇒ MỘT lệnh DEL hai key.
		{BienThe: "ok-dem-cu", MuonStatus: 201, Buoc: []Buoc{demEmail("3"), demIP("7"), dich(0, dung, true)}},
		// Năm login cùng ms (5 phiên), 60 001 ms sau (RateLimit 5/60 s và
		// TokenBucket hồi) login thứ sáu ⇒ ZCARD 6 ⇒ đuổi phiên đầu ZRANGE 0 0.
		{BienThe: "ok-duoi-phien", MuonStatus: 201, Buoc: []Buoc{
			func() Buoc { b := buocLogin("login-1-5"); b.Lap = 5; return b }(), dich(60001, dung, true)}},
		// status 0, deleted 1 vẫn login được (NB-036).
		{BienThe: "ok-user-khoa", MuonStatus: 201, Buoc: []Buoc{login,
			{Ten: "khoa-user", SuaUser: &SuaUser{ID: "«uid»", Status: soNguyen(0), Deleted: soNguyen(1)}},
			dich(1000, dung, true)}},
		{BienThe: "sai-mat-khau", MuonStatus: 401, Buoc: []Buoc{dich(0, sai, false)}},
		// email = 4 ⇒ INCR = 5 KHÔNG EXPIRE (giữ TTL cũ).
		{BienThe: "sai-dem-4", MuonStatus: 401, Buoc: []Buoc{demEmail("4"), dich(0, sai, false)}},
		{BienThe: "khong-co-user", MuonStatus: 401, Email: "sp2-khong-co-user@flashsale.test", Buoc: []Buoc{dich(0, dung, false)}},
		// Email seed viết hoa chữ đầu ⇒ không user, key bộ đếm riêng (NB-041).
		{BienThe: "email-khac-hoa", MuonStatus: 401, Buoc: []Buoc{
			dich(0, thanJSON("email", "«email-hoa»", "password", DauMatKhau), false)}},
		// Khoá xét SAU bcrypt và thắng mật khẩu đúng (auth.service.ts:91-97):
		// đúng mật khẩu vẫn 401 chữ khoá, không DEL, không audit. Cả hai biến
		// thể dùng mật khẩu ĐÚNG nên 401 chỉ có thể đến từ nhánh khoá (sai mật
		// khẩu thì nhánh "Email hoặc mật khẩu…" cũng 401, không tự chứng minh).
		{BienThe: "khoa-email", MuonStatus: 401, Buoc: []Buoc{demEmail("5"), dich(0, dung, false)}},
		{BienThe: "khoa-ip", MuonStatus: 401, Buoc: []Buoc{demIP("20"), dich(0, dung, false)}},
		{BienThe: "khoa-ca-hai", MuonStatus: 401, Buoc: []Buoc{demEmail("5"), demIP("20"), dich(0, dung, false)}},
		// parseInt không radix: "0x14" = 20 ⇒ khoá IP.
		{BienThe: "dem-hex", MuonStatus: 401, Buoc: []Buoc{demIP("0x14"), dich(0, dung, false)}},
		// email = "abc" (không khoá), sai ⇒ INCR lỗi Redis ⇒ 500, không audit.
		{BienThe: "dem-la-500", MuonStatus: 500, Buoc: []Buoc{demEmail("abc"), dich(0, sai, false)}},
		{BienThe: "dto-400", MuonStatus: 400, Buoc: []Buoc{dich(0, []byte(`{}`), false)}},
		// isEmail ném URIError ⇒ 500, có X-RateLimit-* (NB-046).
		{BienThe: "email-surrogate-500", MuonStatus: 500, Buoc: []Buoc{
			dich(0, thanJSON("email", "a"+escSurrogate+"@x.co", "password", DauMatKhau), false)}},
		// body-parser: 400 trước RateLimit, không X-Correlation-ID.
		{BienThe: "than-ngoac", MuonStatus: 400, Buoc: []Buoc{dich(0, []byte("{"), false)}},
		// Năm login sai trong 60 s cùng IP ⇒ lượt sáu 429 RateLimit, không EVALSHA.
		{BienThe: "429", MuonStatus: 429, Buoc: []Buoc{saiX5, dich(0, dung, false)}},
		// TokenBucket cạn đúng mốc ⇒ 429 TB + Retry-After, có X-RateLimit-*.
		{BienThe: "tb-can", MuonStatus: 429, Buoc: []Buoc{
			lenhRedis("tb-can", "HSET", "tb:login:«ip»", "tokens", "0", "updated", "«ms»"), dich(0, dung, false)}},
	}
}

func kichBanRegister() []KichBan {
	ct := hdr("Content-Type", "application/json")
	dich := func(tien int64, than []byte, phat bool) Buoc {
		b := Buoc{Ten: "dich", Dich: true, TienDongHo: tien, YeuCau: YeuCau{Method: http.MethodPost, Path: pathRegister,
			Header: ct, Than: than}}
		if phat {
			b.SoUUID, b.SoHex32 = 1, 1
		}
		return b
	}
	dk := func(email, matKhau, ten string) []byte {
		return thanJSON("email", email, "password", matKhau, "name", ten)
	}
	idMoi := Buoc{Ten: "id-moi", IDUserMoi: "«uid-moi»"}
	// loginSeed: login tài khoản seed cùng XFF, dựng sẵn perms:USER.
	loginSeed := Buoc{Ten: "login-seed", YeuCau: YeuCau{Method: http.MethodPost, Path: pathLogin, Header: ct,
		Than: thanJSON("email", "«email-seed»", "password", DauMatKhau)}, SoUUID: 1, SoHex32: 1}
	return []KichBan{
		// Email mới, id tất định, perms:USER có sẵn ⇒ 201; audit user.registered sau COMMIT (ID-031).
		{BienThe: "ok", MuonStatus: 201, Buoc: []Buoc{loginSeed, idMoi, dich(1000, dk(DauEmail, DauMatKhau, "Đăng Ký Ok"), true)}},
		// 100 ký tự: hash khớp cả 100 lẫn 72 đầu.
		{BienThe: "ok-mat-khau-dai", MuonStatus: 201, Buoc: []Buoc{idMoi, dich(0, dk(DauEmail, DauMatKhauDai, "Dai"), true)}},
		// Redis trống ⇒ dựng lại perms:USER TRƯỚC COMMIT (ID-029).
		{BienThe: "ok-perms-vang", MuonStatus: 201, Buoc: []Buoc{idMoi, dich(0, dk(DauEmail, DauMatKhau, "Perms"), true)}},
		// name có surrogate lẻ qua DTO ⇒ DB nhận U+FFFD như pg của Nest.
		{BienThe: "ok-ten-surrogate", MuonStatus: 201, Buoc: []Buoc{idMoi,
			dich(0, dk(DauEmail, DauMatKhau, "T"+escSurrogate+"n"), true)}},
		// name chỉ khoảng trắng: không trim, hợp lệ.
		{BienThe: "ok-ten-khoang-trang", MuonStatus: 201, Buoc: []Buoc{idMoi, dich(0, dk(DauEmail, DauMatKhau, "   "), true)}},
		// Email seed viết hoa chữ đầu ⇒ không trùng ⇒ user thứ hai (NB-041).
		{BienThe: "ok-email-hoa", MuonStatus: 201, EmailSeed: true, Buoc: []Buoc{idMoi,
			dich(0, dk("«email-hoa»", DauMatKhau, "Hoa"), true)}},
		// Phần user trong nháy kép ⇒ isEmail qua; audit mask "a***@<user>".
		{BienThe: "ok-email-quoted", MuonStatus: 201, Buoc: []Buoc{idMoi,
			dich(0, dk("«email-quoted»", DauMatKhau, "Quoted"), true)}},
		// Email seed ⇒ 409 trước bcrypt, ROLLBACK, không lệnh Redis nào sau RateLimit.
		{BienThe: "trung-email", MuonStatus: 409, EmailSeed: true, Buoc: []Buoc{dich(0, dk(DauEmail, DauMatKhau, "Trung"), false)}},
		{BienThe: "dto-thieu-ten", MuonStatus: 400, Buoc: []Buoc{
			dich(0, thanJSON("email", DauEmail, "password", DauMatKhau), false)}},
		{BienThe: "dto-email-sai", MuonStatus: 400, Buoc: []Buoc{dich(0, dk("khong-phai-email", DauMatKhau, "x"), false)}},
		{BienThe: "dto-key-la", MuonStatus: 400, Buoc: []Buoc{
			dich(0, thanJSON("email", DauEmail, "password", DauMatKhau, "name", "x", "role", "ADMIN"), false)}},
		// Thân mảng: key "0", "1" ⇒ lỗi whitelist đầu.
		{BienThe: "dto-mang", MuonStatus: 400, Buoc: []Buoc{dich(0, []byte(`[1,2]`), false)}},
		{BienThe: "email-surrogate-500", MuonStatus: 500, Buoc: []Buoc{
			dich(0, dk("a"+escSurrogate+"@x.co", DauMatKhau, "x"), false)}},
		// name có NUL qua DTO ⇒ INSERT lỗi 22021 ⇒ ROLLBACK, 500, không Redis.
		{BienThe: "ten-nul-500", MuonStatus: 500, Buoc: []Buoc{dich(0, dk(DauEmail, DauMatKhau, "T"+escNUL+"n"), false)}},
		{BienThe: "than-ngoac", MuonStatus: 400, Buoc: []Buoc{dich(0, []byte("{"), false)}},
		// Mười register (400 DTO, vẫn ZADD) trong 60 s cùng IP ⇒ lượt 11 ⇒ 429.
		{BienThe: "429", MuonStatus: 429, Buoc: []Buoc{
			{Ten: "register-x10", YeuCau: YeuCau{Method: http.MethodPost, Path: pathRegister, Header: ct, Than: []byte(`{}`)}, Lap: 10},
			dich(0, dk(DauEmail, DauMatKhau, "Rl"), false)}},
	}
}
