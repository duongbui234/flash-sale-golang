// internal/iam/auth/dto.go
package auth

import "github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"

// duLieuPhat là data của 201 refresh, login, register (auth.controller.ts:57,
// :73, :92: `return { accessToken, permissions }`), đúng thứ tự key.
// Permissions không bao giờ nil (rbac.QuyenCuaRole trả []string{} khi rỗng)
// nên JSON luôn là mảng.
type duLieuPhat struct {
	AccessToken string   `json:"accessToken"`
	Permissions []string `json:"permissions"`
}

// Thông điệp của RegisterDto (register.dto.ts:6-21); LoginDto =
// OmitType(RegisterDto, ['name']) (login.dto.ts:4) dùng chung hai field đầu.
const (
	msgEmailTrong   = "Email không được để trống"
	msgEmailSai     = "Email không hợp lệ"
	msgMatKhauYeu   = "Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số"
	msgMatKhauTrong = "Mật khẩu không được để trống"
	msgMatKhauChuoi = "password must be a string"
	msgTenTrong     = "Tên không được để trống"
	msgTenChuoi     = "name must be a string"
)

// truongEmail, truongMatKhau là hai field chung của LoginDto và RegisterDto
// (spec SP2 §12.1 M5, bảng hai DTO): check theo thứ tự BÁO LỖI — decorator
// viết dưới đứng trước (TS áp decorator từ dưới lên).
var (
	truongEmail = jsquery.FieldThan{Name: "email", Checks: []jsquery.CheckThan{
		jsquery.IsNotEmptyThan(msgEmailTrong), jsquery.IsEmailThan(msgEmailSai),
	}}
	truongMatKhau = jsquery.FieldThan{Name: "password", Checks: []jsquery.CheckThan{
		jsquery.MatchesThan(matKhauHopLe, msgMatKhauYeu), jsquery.IsNotEmptyThan(msgMatKhauTrong),
		jsquery.MinLengthThan(8, msgMatKhauYeu), jsquery.IsStringThan(msgMatKhauChuoi),
	}}
)

// schemaDangNhap là LoginDto dưới ValidationPipe toàn cục của Nest (whitelist,
// forbidNonWhitelisted, transform; main.ts:62-68): email rồi password. Corpus
// ../../platform/jsquery/testdata/auth-dto.jsonl (dòng dto "login") khoá từng
// byte msg (TestSchemaDangNhap_KhopCorpusNode).
var schemaDangNhap = jsquery.SchemaThan{Fields: []jsquery.FieldThan{truongEmail, truongMatKhau}}

// truongTen là name của RegisterDto (register.dto.ts:20-22: @IsString() rồi
// @IsNotEmpty — thứ tự báo lỗi IsNotEmpty trước). Không trim, không trần độ
// dài: "   " hợp lệ; 0, false, [] ⇒ "name must be a string"; surrogate lẻ
// qua (spec SP2 §12.1 M5).
var truongTen = jsquery.FieldThan{Name: "name", Checks: []jsquery.CheckThan{
	jsquery.IsNotEmptyThan(msgTenTrong), jsquery.IsStringThan(msgTenChuoi),
}}

// schemaDangKy là RegisterDto dưới ValidationPipe toàn cục: email, password
// (như LoginDto) rồi name — thứ tự field là thứ tự báo lỗi field đầu. Corpus
// ../../platform/jsquery/testdata/auth-dto.jsonl (dòng dto "register") khoá
// từng byte msg (TestSchemaDangKy_KhopCorpusNode).
var schemaDangKy = jsquery.SchemaThan{Fields: []jsquery.FieldThan{truongEmail, truongMatKhau, truongTen}}

// matKhauHopLe thay regex /^(?=.*[a-zA-Z])(?=.*\d)[A-Za-z\d@$!%*?&]{8,}$/ của
// @Matches (register.dto.ts:12; không cờ u, RE2 không có lookahead) trên đơn
// vị UTF-16: ≥ 8 đơn vị, mọi đơn vị thuộc [A-Za-z0-9@$!%*?&], có ít nhất một
// chữ ASCII và một chữ số. Lớp ký tự chỉ có ASCII nên surrogate, ký tự ngoài
// ASCII và xuống dòng đều trượt (spec §12.1 M5).
func matKhauHopLe(u []uint16) bool {
	if len(u) < 8 {
		return false
	}
	coChu, coSo := false, false
	for _, c := range u {
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z':
			coChu = true
		case '0' <= c && c <= '9':
			coSo = true
		case c == '@' || c == '$' || c == '!' || c == '%' || c == '*' || c == '?' || c == '&':
		default:
			return false
		}
	}
	return coChu && coSo
}
