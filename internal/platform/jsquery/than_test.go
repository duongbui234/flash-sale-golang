package jsquery

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// dongAuthDTO là một dòng (sau _dau) của testdata/auth-dto.jsonl — in bằng
// `node scripts/probe/p-auth-dto.mjs` từ ValidationPipe THẬT của Nest trên
// LoginDto, RegisterDto của dist, không sửa tay. Theo Nhom:
//   - dto, sau: ThanB64 là byte UTF-8 của văn bản JSON ("" = không thân);
//     KetQua "qua" | "400" | "500"; MsgJSON = JSON.stringify(message[0]) khi
//     400; Nem = tên lỗi JS khi 500; sau thêm Hinh, DoSau (độ sâu theo định
//     nghĩa DoSau); KhongTatDinh: Nest không tất định ở độ sâu đó, Go phải 500;
//   - email: U16 là đơn vị UTF-16 của chuỗi; KetQua true | false | "nem";
//   - dodai: U16 như trên; DoDai là độ dài validator.isLength.
type dongAuthDTO struct {
	ID           string          `json:"id"`
	Nhom         string          `json:"nhom"`
	Dto          string          `json:"dto"`
	ThanB64      *string         `json:"thanB64"`
	KetQua       json.RawMessage `json:"ketQua"`
	MsgJSON      *string         `json:"msgJSON"`
	TatCaJSON    *string         `json:"tatCaJSON"`
	Nem          string          `json:"nem"`
	KhongTatDinh *bool           `json:"khongTatDinh"`
	Hinh         string          `json:"hinh"`
	DoSau        *int            `json:"doSau"`
	U16          []uint16        `json:"u16"`
	DoDai        *int            `json:"doDai"`

	dong int // số dòng trong file, để báo lệch
}

const (
	fileAuthDTO = "testdata/auth-dto.jsonl"
	dauAuthDTO  = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-auth-dto.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
	fileDoSau   = "testdata/do-sau-node.jsonl"
	dauDoSau    = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-auth-offline.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
)

// docDongJSONL đọc file jsonl: dòng đầu nguyên văn, các dòng sau.
func docDongJSONL(t testing.TB, duong string) (string, [][]byte) {
	t.Helper()
	raw, err := os.ReadFile(duong)
	if err != nil {
		t.Fatalf("đọc %s: %v", duong, err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var dau string
	var ds [][]byte
	for n := 0; sc.Scan(); n++ {
		if n == 0 {
			dau = sc.Text()
			continue
		}
		ds = append(ds, bytes.Clone(sc.Bytes()))
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("%s: %v", duong, err)
	}
	return dau, ds
}

func docAuthDTO(t testing.TB) []dongAuthDTO {
	t.Helper()
	dau, ds := docDongJSONL(t, fileAuthDTO)
	if dau != dauAuthDTO {
		t.Fatalf("%s: dòng đầu = %s, muốn %s", fileAuthDTO, dau, dauAuthDTO)
	}
	ra := make([]dongAuthDTO, 0, len(ds))
	for i, b := range ds {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		var d dongAuthDTO
		if err := dec.Decode(&d); err != nil {
			t.Fatalf("%s:%d: %v", fileAuthDTO, i+2, err)
		}
		d.dong = i + 2
		ra = append(ra, d)
	}
	return ra
}

// giaTriThan dựng thân như body-parser đưa cho ValidationPipe: "" ⇒ không
// thân (Undefined), còn lại jsbody.Parse của byte văn bản JSON.
func giaTriThan(t testing.TB, d dongAuthDTO) jsbody.Value {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(*d.ThanB64)
	if err != nil {
		t.Fatalf("dòng %d (%s): thanB64: %v", d.dong, d.ID, err)
	}
	if len(b) == 0 {
		return jsbody.Undefined
	}
	v, err := jsbody.Parse(b)
	if err != nil {
		t.Fatalf("dòng %d (%s): jsbody.Parse: %v", d.dong, d.ID, err)
	}
	return v
}

func ketQuaChuoi(t testing.TB, d dongAuthDTO) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(d.KetQua, &s); err != nil {
		t.Fatalf("dòng %d (%s): ketQua không phải chuỗi: %s", d.dong, d.ID, d.KetQua)
	}
	return s
}

// Thông điệp của RegisterDto (register.dto.ts:6-21), LoginDto = OmitType(…, ['name']).
const (
	msgEmailTrongThu   = "Email không được để trống"
	msgEmailThu        = "Email không hợp lệ"
	msgMatKhauThu      = "Mật khẩu phải có ít nhất 8 ký tự, chứa cả chữ lẫn số"
	msgMatKhauTrongThu = "Mật khẩu không được để trống"
	msgMatKhauChuoiThu = "password must be a string"
	msgTenTrongThu     = "Tên không được để trống"
	msgTenChuoiThu     = "name must be a string"
)

// matKhauHopLe là bản sao (cho test của jsquery) của regex
// /^(?=.*[a-zA-Z])(?=.*\d)[A-Za-z\d@$!%*?&]{8,}$/ (không cờ): ≥ 8 đơn vị
// UTF-16, mọi đơn vị thuộc [A-Za-z0-9@$!%*?&], có chữ, có số. Bản thật ở
// internal/iam/auth/dto.go (Task 7) kiểm lại bằng chính corpus này.
func matKhauHopLe(u []uint16) bool {
	if len(u) < 8 {
		return false
	}
	coChu, coSo := false, false
	for _, c := range u {
		switch {
		case laChuASCII(c):
			coChu = true
		case laChuSoASCII(c):
			coSo = true
		case c == '@' || c == '$' || c == '!' || c == '%' || c == '*' || c == '?' || c == '&':
		default:
			return false
		}
	}
	return coChu && coSo
}

// Hai schema dựng đúng bảng spec §12.1 M5 (thứ tự field như class, check theo
// thứ tự báo lỗi: decorator viết dưới đứng trước).
var (
	fieldEmailThu = FieldThan{Name: "email", Checks: []CheckThan{
		IsNotEmptyThan(msgEmailTrongThu), IsEmailThan(msgEmailThu),
	}}
	fieldMatKhauThu = FieldThan{Name: "password", Checks: []CheckThan{
		MatchesThan(matKhauHopLe, msgMatKhauThu), IsNotEmptyThan(msgMatKhauTrongThu),
		MinLengthThan(8, msgMatKhauThu), IsStringThan(msgMatKhauChuoiThu),
	}}
	fieldTenThu = FieldThan{Name: "name", Checks: []CheckThan{
		IsNotEmptyThan(msgTenTrongThu), IsStringThan(msgTenChuoiThu),
	}}
	schemaDangNhapThu = SchemaThan{Fields: []FieldThan{fieldEmailThu, fieldMatKhauThu}}
	schemaDangKyThu   = SchemaThan{Fields: []FieldThan{fieldEmailThu, fieldMatKhauThu, fieldTenThu}}
)

func schemaThuCua(t testing.TB, d dongAuthDTO) SchemaThan {
	t.Helper()
	switch d.Dto {
	case "login":
		return schemaDangNhapThu
	case "register":
		return schemaDangKyThu
	}
	t.Fatalf("dòng %d (%s): dto lạ %q", d.dong, d.ID, d.Dto)
	return SchemaThan{}
}

// chuoiJSONNode là JSON.stringify(msg) của Go (httpx.ChuoiJSONNode, M4).
func chuoiJSONNode(s string) string {
	var b bytes.Buffer
	httpx.ChuoiJSONNode(&b, s)
	return b.String()
}

// TestCorpusAuthDTO_DauVaPhuLop: dòng _dau đúng nguyên văn; mỗi dòng đúng định
// dạng của nhóm; id không trùng; ≥ 1 000 ca email; có mọi ca bắt buộc của
// hợp đồng 2b §2 Task 3 và §4 dòng 1 (Review Focus "thân request lạ").
func TestCorpusAuthDTO_DauVaPhuLop(t *testing.T) {
	ds := docAuthDTO(t)
	id := map[string]bool{}
	dem := map[string]int{}
	for _, d := range ds {
		if id[d.ID] {
			t.Errorf("dòng %d: id trùng %s", d.dong, d.ID)
		}
		id[d.ID] = true
		dem[d.Nhom]++
		switch d.Nhom {
		case "dto", "sau":
			kq := ketQuaChuoi(t, d)
			if d.ThanB64 == nil || d.KhongTatDinh == nil || (d.Dto != "login" && d.Dto != "register") ||
				!strings.HasPrefix(d.ID, d.Dto+"-") {
				t.Errorf("dòng %d (%s): thiếu thanB64/khongTatDinh hay dto sai", d.dong, d.ID)
				continue // các kiểm sau đọc *d.KhongTatDinh
			}
			if (kq == "400") != (d.MsgJSON != nil) || (kq == "500") != (d.Nem != "") ||
				(kq != "qua" && kq != "400" && kq != "500") {
				t.Errorf("dòng %d (%s): ketQua %q không khớp msgJSON/nem", d.dong, d.ID, kq)
			}
			if (d.Nhom == "sau") != (d.DoSau != nil && d.Hinh != "") {
				t.Errorf("dòng %d (%s): hinh/doSau chỉ có (và luôn có) ở nhóm sau", d.dong, d.ID)
				continue // kiểm sau đọc *d.DoSau
			}
			if *d.KhongTatDinh && (d.Nhom != "sau" || *d.DoSau < DoSauToiDa) {
				t.Errorf("dòng %d (%s): khongTatDinh chỉ ở nhóm sau với doSau ≥ DoSauToiDa", d.dong, d.ID)
			}
		case "email":
			var kq any
			if err := json.Unmarshal(d.KetQua, &kq); err != nil || (kq != true && kq != false && kq != "nem") ||
				d.U16 == nil || d.ThanB64 != nil {
				t.Errorf("dòng %d (%s): dòng email sai định dạng", d.dong, d.ID)
			}
		case "dodai":
			if d.DoDai == nil || d.KetQua != nil {
				t.Errorf("dòng %d (%s): dòng dodai sai định dạng", d.dong, d.ID)
			}
		default:
			t.Errorf("dòng %d (%s): nhóm lạ %q", d.dong, d.ID, d.Nhom)
		}
	}
	if dem["email"] < 1000 {
		t.Errorf("nhóm email có %d ca, cần ≥ 1 000 (spec §12.5.1)", dem["email"])
	}
	batBuoc := []string{
		// Ma trận KS2 M1 §3 (dto-offline.out) và key (keys*-offline.out).
		"login-ks2-rong", "register-ks2-rong", "login-ks2-khong-than", "login-ks2-chuoi-x", "login-ks2-proto-key",
		"register-ks2-thieu-name", "register-ks2-name-so", "register-ks2-hop-le", "login-ks2-key-name",
		"login-khoa-ks2-thu-tu", "login-khoa-ks2-trung", "login-khoa-ks2-so-4294967294",
		"login-khoa-ks2-so-4294967295", "login-khoa-ks2-rong",
		// Thứ tự Object.keys, key số biên 4294967294/5.
		"login-m5-key-so-thu-tu", "login-m5-key-so-bien", "register-m5-key-so-bien", "login-m5-key-so-bien-dao",
		// 13 key miễn (số, object, đứng sau field), constructor truthy/falsy.
		"login-khoa-mien-01-so", "login-khoa-mien-13-so", "register-khoa-mien-07-so", "login-khoa-mien-03-object",
		"login-khoa-mien-10-dau", "login-khoa-constructor-0", "login-khoa-constructor-object",
		"login-khoa-khong-mien-name", "login-khoa-khong-mien-proto-cach",
		// Mảng gốc, vô hướng gốc.
		"login-ks2-mang-rong", "login-m5-mang-1-2", "register-m5-mang-object", "login-m5-null", "register-m5-so",
		// name là 0/false/[]; name surrogate lẻ, NUL.
		"register-m5-name-0", "register-m5-name-false", "register-m5-name-mang", "register-m5-name-sur",
		"register-m5-name-nul", "register-m5-key-role",
		// isEmail ở biên trong DTO.
		"login-bien-email-254", "login-bien-email-255", "login-bien-email-254-sur", "login-bien-email-255-sur",
		"login-bien-user-64-byte", "login-bien-user-65-byte", "login-bien-domain-sur-user-64",
		"login-bien-domain-sur-user-65", "login-bien-khong-a-cong-sur", "login-bien-domain-emoji",
		"login-bien-user-emoji", "login-bien-long-s-tld", "login-bien-long-s-user", "login-bien-fullwidth",
		"login-bien-xn-gach", "login-bien-xn-1", "login-bien-nhay-mot", "login-bien-nhay-hai",
		// Surrogate lẻ ⇒ 500 đè lỗi whitelist và lỗi field khác.
		"login-m5-email-sur-key-la", "register-m5-email-sur-key-la", "login-m5-email-sur-password-sai",
		"register-m5-email-sur-thieu-name", "login-m5-key-sur-email-sur",
		// msg chứa surrogate lẻ (envelope M4), key ký tự HTML và điều khiển.
		"login-m5-key-sur", "register-m5-key-sur", "login-m5-key-sur-thap", "login-m5-key-emoji",
		"login-m5-key-ky-tu-html", "login-m5-key-dieu-khien",
		// Matches với unicode, xuống dòng.
		"login-matches-xuong-dong-cuoi", "login-matches-ls-cuoi", "login-matches-chu-co-dau",
		"login-matches-so-fullwidth", "login-matches-sur-le", "login-matches-dung-8",
		// urlencoded (ID-023): Go không parse ⇒ undefined; Nest parse qs.
		"login-id-023-go-khong-than", "register-id-023-go-khong-than", "login-id-023-nest-qs",
		// Thân của golden sống Task 9.
		"login-golden-email-khoang-trang", "login-golden-proto-ab1", "register-golden-409",
		// Độ sâu: T−1, T, 3000, 4000, 50000 trên hình của Task 2 (xét trước whitelist).
		"login-sau-mang-1271", "login-sau-object-1271", "register-sau-mang-1271", "register-sau-object-1271",
		"login-sau-mang-trong-email-1271", "login-sau-object-trong-key-la-1271", "login-sau-xen-ke-1271",
		"login-sau-mang-1272", "login-sau-object-1272", "login-sau-mang-3000", "login-sau-object-4000",
		"register-sau-xen-ke-4000", "login-sau-mang-50000", "register-sau-mang-50000",
		// Cây con bị stripProtoKeys xoá (hợp đồng §3 mục 9) và cây con dưới toString.
		"login-sau-proto-4000", "register-sau-proto-4000", "login-sau-proto-50000", "login-sau-prototype-4000",
		"login-sau-constructor-mang-4000", "login-sau-constructor-object-4000", "login-sau-proto-trong-mang-4000",
		"login-sau-prototype-trong-object-4000", "login-sau-constructor-trong-email-4000",
		"login-sau-constructor-0-x-1271", "login-sau-constructor-0-x-4000", "login-sau-tostring-mang-1271",
		"login-sau-tostring-mang-4000", "login-sau-tostring-mang-50000",
		// isEmail: 63 ca KS2, ca Node offline của spec, biên.
		"email-ks2-00", "email-ks2-62", "email-m5-nhay-mot", "email-m5-tld-long-s", "email-m5-sur-254",
		"email-m5-sur-255", "email-m5-sur-domain-user-64", "email-m5-sur-domain-user-65", "email-m5-sur-khong-a-cong",
		"email-ks2-28", "email-ks2-29", "email-user-d800", "email-nhan-dc00", "email-tld-ff01",
		"email-tld-xn-212a", "email-nhay-0022", "email-nhay-thoat-000a", "email-dodai-user-64-2byte",
		"email-dodai-user-65-2byte", "email-dodai-nhan-63", "email-dodai-nhan-64", "email-cau-truc-nhay-don",
		"email-cau-truc-nhay-thoat-cuoi", "email-cau-truc-nhay-thoat-nul",
		// Độ dài isLength.
		"dodai-00", "dodai-03", "dodai-16",
	}
	for _, b := range batBuoc {
		if !id[b] {
			t.Errorf("corpus thiếu ca bắt buộc %s", b)
		}
	}
	t.Logf("corpus: dto %d, sau %d, email %d, dodai %d dòng", dem["dto"], dem["sau"], dem["email"], dem["dodai"])
}

// TestSchemaThan_KhopCorpusNode: mọi dòng dto, sau qua hai schema dựng đúng
// bảng spec §12.1 M5 phải ra đúng kết quả của ValidationPipe: qua; 400 với msg
// trùng từng byte JSON.stringify (kể cả surrogate lẻ); 500 đúng loại
// (RangeError ⇒ ErrThanQuaSau, URIError ⇒ ErrEmailURI); dòng khongTatDinh ⇒
// Go 500 ErrThanQuaSau. httpx.StatusFor đưa lỗi về đúng status, msg.
func TestSchemaThan_KhopCorpusNode(t *testing.T) {
	soDong := 0
	for _, d := range docAuthDTO(t) {
		if d.Nhom != "dto" && d.Nhom != "sau" {
			continue
		}
		soDong++
		if d.ThanB64 == nil || d.KhongTatDinh == nil {
			t.Errorf("dòng %d (%s): thiếu thanB64/khongTatDinh", d.dong, d.ID)
			continue
		}
		v := giaTriThan(t, d)
		than, err := schemaThuCua(t, d).Validate(v)
		kq := ketQuaChuoi(t, d)
		if *d.KhongTatDinh {
			if !errors.Is(err, ErrThanQuaSau) {
				t.Errorf("dòng %d (%s, Nest %s, không tất định): Go phải ErrThanQuaSau, được %v", d.dong, d.ID, kq, err)
			}
			continue
		}
		switch kq {
		case "qua":
			if err != nil {
				t.Errorf("dòng %d (%s): Nest qua, Go lỗi %v", d.dong, d.ID, err)
				continue
			}
			for _, f := range schemaThuCua(t, d).Fields {
				goc, _ := v.Lay(f.Name)
				if g := than.Lay(f.Name); g.Kieu() != goc.Kieu() || g.ChuoiWTF8() != goc.ChuoiWTF8() {
					t.Errorf("dòng %d (%s): Than.Lay(%q) khác giá trị trong thân", d.dong, d.ID, f.Name)
				}
			}
		case "400":
			var um httpx.UserMessager
			if !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) {
				t.Errorf("dòng %d (%s): Nest 400 %s, Go %v", d.dong, d.ID, *d.MsgJSON, err)
				continue
			}
			if got := chuoiJSONNode(um.UserMessage()); got != *d.MsgJSON {
				t.Errorf("dòng %d (%s): msg Go %s, Nest %s", d.dong, d.ID, got, *d.MsgJSON)
			}
			var ds httpx.DanhSachLoier
			if d.TatCaJSON == nil || !errors.As(err, &ds) {
				t.Errorf("dòng %d (%s): thiếu errors (Nest %v)", d.dong, d.ID, d.TatCaJSON)
			} else {
				phan := make([]string, len(ds.DanhSachLoi()))
				for i, m := range ds.DanhSachLoi() {
					phan[i] = chuoiJSONNode(m)
				}
				if got := "[" + strings.Join(phan, ",") + "]"; got != *d.TatCaJSON {
					t.Errorf("dòng %d (%s): errors Go %s, Nest %s", d.dong, d.ID, got, *d.TatCaJSON)
				}
			}
			if st, msg := httpx.StatusFor(err); st != http.StatusBadRequest || msg != um.UserMessage() {
				t.Errorf("dòng %d (%s): StatusFor = %d %q", d.dong, d.ID, st, msg)
			}
		case "500":
			muon := map[string]error{"RangeError": ErrThanQuaSau, "URIError": ErrEmailURI}[d.Nem]
			if muon == nil || !errors.Is(err, muon) {
				t.Errorf("dòng %d (%s): Nest 500 %s, Go %v", d.dong, d.ID, d.Nem, err)
				continue
			}
			if st, msg := httpx.StatusFor(err); st != http.StatusInternalServerError || msg != "Internal server error" {
				t.Errorf("dòng %d (%s): StatusFor = %d %q", d.dong, d.ID, st, msg)
			}
		}
	}
	if soDong < 300 {
		t.Fatalf("chỉ %d dòng dto/sau — corpus thiếu", soDong)
	}
}

// TestSchemaThan_LoiWTF8_QuaWriteError: msg 400 có surrogate lẻ (key lạ chứa
// surrogate lẻ) đi qua httpx.WriteError ra đúng envelope Nest:
// buildErrorBody của Nest 475ac71 với msg/message/errors ghi như
// JSON.stringify; 500 ra `Internal server error`.
func TestSchemaThan_LoiWTF8_QuaWriteError(t *testing.T) {
	soWTF8, so500 := 0, 0
	for _, d := range docAuthDTO(t) {
		if d.Nhom != "dto" {
			continue
		}
		kq := ketQuaChuoi(t, d)
		_, err := schemaThuCua(t, d).Validate(giaTriThan(t, d))
		var muon string
		var um httpx.UserMessager
		switch {
		case kq == "400" && errors.As(err, &um) && !utf8.ValidString(um.UserMessage()):
			muon = `{"success":false,"data":null,"msg":` + *d.MsgJSON + `,"message":` + *d.MsgJSON +
				`,"code":"VALIDATION_FAILED","statusCode":400,"errors":` + *d.TatCaJSON + `,"correlationId":"unknown"}`
			soWTF8++
		case kq == "500":
			muon = `{"success":false,"data":null,"msg":"Internal server error","message":"Internal server error","code":"INTERNAL_SERVER_ERROR","statusCode":500,"correlationId":"unknown"}`
			so500++
		default:
			continue
		}
		rec := httptest.NewRecorder()
		httpx.WriteError(rec, nil, err)
		if got := rec.Body.String(); got != muon {
			t.Errorf("dòng %d (%s): envelope %s, muốn %s", d.dong, d.ID, got, muon)
		}
	}
	if soWTF8 < 3 || so500 < 10 {
		t.Fatalf("corpus thiếu ca: msg WTF-8 %d, 500 %d", soWTF8, so500)
	}
}

// thoatU16 ghi một đơn vị UTF-16 dạng escape của JSON (dựng lúc chạy để mã
// nguồn không có escape unicode dạng văn bản).
func thoatU16(c uint16) string { return fmt.Sprintf("%cu%04x", '\\', c) }

func mangSau(n int) string   { return strings.Repeat("[", n) + strings.Repeat("]", n) }
func objectSau(n int) string { return strings.Repeat(`{"a":`, n-1) + "{}" + strings.Repeat("}", n-1) }
func phanTichThu(t testing.TB, than string) jsbody.Value {
	t.Helper()
	v, err := jsbody.Parse([]byte(than))
	if err != nil {
		t.Fatalf("jsbody.Parse(%.60q…): %v", than, err)
	}
	return v
}

// TestDoSauToiDa_KhopDoSauNode: DoSauToiDa = T của dòng tomTat trong
// testdata/do-sau-node.jsonl (Task 2(a), app Nest offline, tiến trình lạnh);
// lượt đo đã kiểm T−1 (5 lần, mọi hình: 400), 4000 và 50000 (500); T không
// lớn hơn ngưỡng nào đã đo.
func TestDoSauToiDa_KhopDoSauNode(t *testing.T) {
	dau, ds := docDongJSONL(t, fileDoSau)
	if dau != dauDoSau {
		t.Fatalf("%s: dòng đầu = %s", fileDoSau, dau)
	}
	type dong struct {
		Loai   string `json:"loai"`
		Nguong int    `json:"nguong"`
		T      int    `json:"T"`
		KiemT1 struct {
			Lan      int  `json:"lan"`
			TatCa400 bool `json:"tatCa400"`
		} `json:"kiemT1"`
		Kiem4000  bool `json:"kiem4000"`
		Kiem50000 bool `json:"kiem50000"`
	}
	soTomTat, soNguong := 0, 0
	for i, b := range ds {
		var d dong
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatalf("%s:%d: %v", fileDoSau, i+2, err)
		}
		switch d.Loai {
		case "tomTat":
			soTomTat++
			if d.T != DoSauToiDa {
				t.Errorf("DoSauToiDa = %d, dòng tomTat T = %d", DoSauToiDa, d.T)
			}
			if d.KiemT1.Lan != 5 || !d.KiemT1.TatCa400 || !d.Kiem4000 || !d.Kiem50000 {
				t.Errorf("dòng tomTat: kiểm T−1/4000/50000 không đạt: %s", b)
			}
		case "nguong":
			soNguong++
			if d.Nguong < DoSauToiDa {
				t.Errorf("ngưỡng %d nhỏ hơn DoSauToiDa %d: %s", d.Nguong, DoSauToiDa, b)
			}
		}
	}
	if soTomTat != 1 || soNguong != 10 {
		t.Fatalf("%s: %d dòng tomTat, %d dòng nguong (muốn 1, 10)", fileDoSau, soTomTat, soNguong)
	}
}

// TestDoSau_BoCayConBiXoa: DoSau tính cả gốc, bỏ cây con dưới __proto__,
// prototype, constructor ở MỌI tầng object (stripProtoKeys xoá trước khi đệ
// quy), vẫn tính cây con dưới key khác (toString, "__proto__ ", Constructor);
// lặp được tới 50 000 tầng. Mọi dòng nhóm sau của corpus: DoSau = doSau mà
// probe ghi theo hình.
func TestDoSau_BoCayConBiXoa(t *testing.T) {
	ca := []struct {
		ten  string
		than string
		muon int
	}{
		{"object-rong", `{}`, 1},
		{"mang-rong", `[]`, 1},
		{"chuoi", `"x"`, 0},
		{"null", `null`, 0},
		{"mang-object", `[[],{}]`, 2},
		{"long-xen", `{"a":[{"b":[]}],"c":1}`, 4},
		{"proto", `{"__proto__":[[[[]]]],"x":1}`, 1},
		{"prototype", `{"prototype":{"a":{"b":{}}}}`, 1},
		{"constructor-mang", `{"constructor":[[]]}`, 1},
		{"constructor-0-x", `{"constructor":0,"x":[[]]}`, 3},
		{"proto-trong-mang", `[{"__proto__":[[[]]]}]`, 2},
		{"prototype-trong-object", `{"x":{"prototype":[[[]]]}}`, 2},
		{"constructor-trong-mang-sau", `[[{"constructor":{"a":{}}}]]`, 3},
		{"proto-va-key-khac", `{"__proto__":[[[]]],"y":[]}`, 2},
		{"tostring-van-tinh", `{"toString":[[]]}`, 3},
		{"valueof-van-tinh", `{"valueOf":{"a":{}}}`, 3},
		{"proto-co-cach-van-tinh", `{"__proto__ ":[[]]}`, 3},
		{"constructor-hoa-van-tinh", `{"Constructor":[[]]}`, 3},
		{"mang-50000", mangSau(50000), 50000},
		{"proto-50000", `{"__proto__":` + mangSau(49999) + `}`, 1},
		{"object-2000", objectSau(2000), 2000},
	}
	for _, c := range ca {
		if got := DoSau(phanTichThu(t, c.than)); got != c.muon {
			t.Errorf("%s: DoSau = %d, muốn %d", c.ten, got, c.muon)
		}
	}
	if got := DoSau(jsbody.Undefined); got != 0 {
		t.Errorf("Undefined: DoSau = %d, muốn 0", got)
	}
	soSau := 0
	for _, d := range docAuthDTO(t) {
		if d.Nhom != "sau" {
			continue
		}
		soSau++
		if d.ThanB64 == nil || d.DoSau == nil || d.KhongTatDinh == nil {
			t.Errorf("dòng %d (%s): nhóm sau thiếu thanB64/doSau/khongTatDinh", d.dong, d.ID)
			continue
		}
		if got := DoSau(giaTriThan(t, d)); got != *d.DoSau {
			t.Errorf("dòng %d (%s): DoSau = %d, probe ghi %d", d.dong, d.ID, got, *d.DoSau)
		}
		// Hình cây con bị xoá: Nest tất định (không RangeError), Go không 500 độ sâu.
		if strings.HasPrefix(d.Hinh, "proto") || strings.HasPrefix(d.Hinh, "prototype") ||
			strings.HasPrefix(d.Hinh, "constructor-mang") || strings.HasPrefix(d.Hinh, "constructor-object") {
			if ketQuaChuoi(t, d) == "500" || *d.KhongTatDinh || *d.DoSau >= DoSauToiDa {
				t.Errorf("dòng %d (%s): cây con bị stripProtoKeys xoá phải tất định và dưới ngưỡng", d.dong, d.ID)
			}
		}
	}
	if soSau < 40 {
		t.Fatalf("nhóm sau chỉ có %d dòng", soSau)
	}
}

// TestSchemaThan_DoSau_TruocWhitelist: độ sâu ≥ DoSauToiDa ⇒ ErrThanQuaSau
// trước lỗi whitelist, trước ErrEmailURI, trước lỗi field, cả khi thân là
// mảng; ở DoSauToiDa−1 thì các lỗi đó trả như thường; cây con dưới __proto__
// không tính, dưới toString có tính.
func TestSchemaThan_DoSau_TruocWhitelist(t *testing.T) {
	T := DoSauToiDa
	sur := thoatU16(0xD800)
	emailSur := `"email":"a` + sur + `@x.co"`
	ca := []struct {
		ten  string
		than string
		muon error  // nil ⇒ 400 với msg
		msg  string // msg 400 (Go, WTF-8)
	}{
		{"key-la-T", `{"foo":1,"x":` + mangSau(T-1) + `}`, ErrThanQuaSau, ""},
		{"key-la-T-1", `{"foo":1,"x":` + mangSau(T-2) + `}`, nil, "property foo should not exist"},
		{"email-sur-key-sur-T", `{"` + sur + `":1,` + emailSur + `,"x":` + mangSau(T-1) + `}`, ErrThanQuaSau, ""},
		{"email-sur-key-sur-T-1", `{"` + sur + `":1,` + emailSur + `,"x":` + mangSau(T-2) + `}`, ErrEmailURI, ""},
		{"thieu-field-T", `{"x":` + objectSau(T-1) + `}`, ErrThanQuaSau, ""},
		{"mang-T", mangSau(T), ErrThanQuaSau, ""},
		{"mang-T-1", mangSau(T - 1), nil, "property 0 should not exist"},
		{"email-mang-T", `{"email":` + mangSau(T-1) + `,"password":"x"}`, ErrThanQuaSau, ""},
		{"email-mang-T-1", `{"email":` + mangSau(T-2) + `,"password":"x"}`, nil, msgEmailThu},
		{"proto-sau-khong-tinh", `{"__proto__":` + mangSau(T+100) + `,"foo":1}`, nil, "property foo should not exist"},
		{"tostring-sau-van-tinh", `{"toString":` + mangSau(T) + `,"foo":1}`, ErrThanQuaSau, ""},
		{"tostring-T-1", `{"toString":` + mangSau(T-2) + `,"foo":1}`, nil, "property foo should not exist"},
	}
	for _, c := range ca {
		_, err := schemaDangNhapThu.Validate(phanTichThu(t, c.than))
		if c.muon != nil {
			if !errors.Is(err, c.muon) {
				t.Errorf("%s: lỗi %v, muốn %v", c.ten, err, c.muon)
			}
			continue
		}
		var um httpx.UserMessager
		if !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) || um.UserMessage() != c.msg {
			t.Errorf("%s: lỗi %v, muốn 400 %q", c.ten, err, c.msg)
		}
	}
}

// TestSchemaThan_SchemaSai_Panic: field không có CheckThan, CheckThan{} rỗng,
// MatchesThan(nil) là lỗi lập trình ⇒ panic, như Schema của query.
func TestSchemaThan_SchemaSai_Panic(t *testing.T) {
	coPanic := func(f func()) (p bool) {
		defer func() { p = recover() != nil }()
		f()
		return false
	}
	if !coPanic(func() { _, _ = SchemaThan{Fields: []FieldThan{{Name: "a"}}}.Validate(jsbody.Undefined) }) {
		t.Error("field không có CheckThan phải panic")
	}
	if !coPanic(func() {
		_, _ = SchemaThan{Fields: []FieldThan{{Name: "a", Checks: []CheckThan{{}}}}}.Validate(jsbody.Undefined)
	}) {
		t.Error("CheckThan{} rỗng phải panic")
	}
	if !coPanic(func() { MatchesThan(nil, "x") }) {
		t.Error("MatchesThan(nil) phải panic")
	}
	if g := (Than{}).Lay("email"); g.Kieu() != jsbody.KieuUndefined {
		t.Errorf("Than{}.Lay = %v, muốn Undefined", g.Kieu())
	}
}

// tranDoSau: trần thời gian cho DoSau + Validate trên thân 100 kB tệ nhất (một
// object ~11 900 key; mảng 51 199 tầng). Đường O(n) mất cỡ 1 ms; đi giá trị
// bằng Keys + Lay (O(n²)) mất ~120 ms. Lấy lần nhanh nhất trong ba lần đo
// (nhanhNhat) để máy bận không làm đỏ giả.
const tranDoSau = 30 * time.Millisecond

func TestDoSau_ThanRongNhieuKey_TranThoiGian(t *testing.T) {
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; b.Len() < jsbody.TranByte-16; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"%x":0`, i)
	}
	b.WriteByte('}')
	rong := phanTichThu(t, b.String())
	if n := len(rong.Keys()); n < 11000 {
		t.Fatalf("object chỉ có %d key", n)
	}
	sau := phanTichThu(t, mangSau(jsbody.TranByte/2-1))
	for _, c := range []struct {
		ten string
		v   jsbody.Value
	}{{"object-nhieu-key", rong}, {"mang-sau", sau}} {
		if d := nhanhNhat(3, func() { _, _ = schemaDangKyThu.Validate(c.v) }); d > tranDoSau {
			t.Errorf("%s: DoSau + Validate mất %v, trần %v", c.ten, d, tranDoSau)
		}
	}
}

// ── SP3 lát 3a, Task 1: IsOptional, MaxLength, IsInt, IsBoolean ─────────────

// kiemThan validate văn bản JSON `than` bằng sc: msg "" ⇒ phải qua; khác ⇒
// phải là lỗi 400 với UserMessage đúng msg.
func kiemThan(t *testing.T, sc SchemaThan, than, msg string) {
	t.Helper()
	v, err := jsbody.Parse([]byte(than))
	if err != nil {
		t.Fatalf("%s: jsbody.Parse: %v", than, err)
	}
	_, err = sc.Validate(v)
	if msg == "" {
		if err != nil {
			t.Errorf("%s: muốn qua, được lỗi %v", than, err)
		}
		return
	}
	var um httpx.UserMessager
	if err == nil || !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) || um.UserMessage() != msg {
		t.Errorf("%s: muốn 400 %q, được %v", than, msg, err)
	}
}

func TestFieldThan_Optional_BoQuaNullVaUndefined(t *testing.T) {
	sc := SchemaThan{Fields: []FieldThan{{Name: "x", Optional: true, Checks: []CheckThan{IsStringThan("x must be a string")}}}}
	kiemThan(t, sc, `{}`, "")
	kiemThan(t, sc, `{"x":null}`, "")
	kiemThan(t, sc, `{"x":"a"}`, "")
	kiemThan(t, sc, `{"x":5}`, "x must be a string")
	kiemThan(t, sc, `{"x":""}`, "")
	// Không Optional: null và vắng phải bị kiểm.
	sc2 := SchemaThan{Fields: []FieldThan{{Name: "x", Checks: []CheckThan{IsStringThan("x must be a string")}}}}
	kiemThan(t, sc2, `{}`, "x must be a string")
	kiemThan(t, sc2, `{"x":null}`, "x must be a string")
}

func TestMaxLengthThan_UTF16(t *testing.T) {
	sc := SchemaThan{Fields: []FieldThan{{Name: "n", Checks: []CheckThan{MaxLengthThan(255, "dai")}}}}
	kiemThan(t, sc, `{"n":"`+strings.Repeat("n", 255)+`"}`, "")
	kiemThan(t, sc, `{"n":"`+strings.Repeat("n", 256)+`"}`, "dai")
	// validator.isLength trừ cặp surrogate: 255 ký tự ngoài BMP (510 đơn vị
	// UTF-16) dài 255 ⇒ qua; 256 ⇒ không.
	kiemThan(t, sc, `{"n":"`+strings.Repeat("😀", 255)+`"}`, "")
	kiemThan(t, sc, `{"n":"`+strings.Repeat("😀", 256)+`"}`, "dai")
	kiemThan(t, sc, `{"n":5}`, "dai")
}

func TestIsIntThan(t *testing.T) {
	sc := SchemaThan{Fields: []FieldThan{{Name: "p", Checks: []CheckThan{IsIntThan("p int")}}}}
	for _, ok := range []string{`1`, `-1`, `0`, `2147483648`, `1e3`, `-0`} {
		kiemThan(t, sc, `{"p":`+ok+`}`, "")
	}
	for _, sai := range []string{`1.5`, `"1"`, `true`, `null`, `[]`, `{}`, `1e400`} {
		kiemThan(t, sc, `{"p":`+sai+`}`, "p int")
	}
	kiemThan(t, sc, `{}`, "p int")
}

func TestIsBooleanThan(t *testing.T) {
	sc := SchemaThan{Fields: []FieldThan{{Name: "b", Checks: []CheckThan{IsBooleanThan("b bool")}}}}
	kiemThan(t, sc, `{"b":true}`, "")
	kiemThan(t, sc, `{"b":false}`, "")
	for _, sai := range []string{`"true"`, `0`, `1`, `null`, `[]`} {
		kiemThan(t, sc, `{"b":`+sai+`}`, "b bool")
	}
}

func TestIsArrayThan(t *testing.T) {
	sc := SchemaThan{Fields: []FieldThan{{Name: "a", Checks: []CheckThan{IsArrayThan("a mang")}}}}
	for _, ok := range []string{`[]`, `["a"]`, `[1,null]`} {
		kiemThan(t, sc, `{"a":`+ok+`}`, "")
	}
	for _, sai := range []string{`"u1"`, `{}`, `null`, `5`} {
		kiemThan(t, sc, `{"a":`+sai+`}`, "a mang")
	}
	kiemThan(t, sc, `{}`, "a mang")
}

// class-validator each: mảng ⇒ mọi phần tử; KHÔNG phải mảng ⇒ kiểm chính giá
// trị (ValidationExecutor.performValidations: Array.isArray || Set || Map).
func TestEachIsStringThan(t *testing.T) {
	sc := SchemaThan{Fields: []FieldThan{{Name: "a", Checks: []CheckThan{EachIsStringThan("moi chuoi")}}}}
	for _, ok := range []string{`[]`, `["x","x"]`, `"u1"`} {
		kiemThan(t, sc, `{"a":`+ok+`}`, "")
	}
	for _, sai := range []string{`[1]`, `[null]`, `["a",2]`, `5`, `{}`, `null`} {
		kiemThan(t, sc, `{"a":`+sai+`}`, "moi chuoi")
	}
}

func TestMinMaxThan(t *testing.T) {
	mn := SchemaThan{Fields: []FieldThan{{Name: "n", Checks: []CheckThan{MinThan(0, "nho")}}}}
	for _, ok := range []string{`0`, `100`, `1.5`, `-0`} {
		kiemThan(t, mn, `{"n":`+ok+`}`, "")
	}
	for _, sai := range []string{`-1`, `"5"`, `null`, `true`, `[]`} {
		kiemThan(t, mn, `{"n":`+sai+`}`, "nho")
	}
	mx := SchemaThan{Fields: []FieldThan{{Name: "n", Checks: []CheckThan{MaxThan(100, "lon")}}}}
	for _, ok := range []string{`100`, `0`, `-5`} {
		kiemThan(t, mx, `{"n":`+ok+`}`, "")
	}
	for _, sai := range []string{`101`, `"5"`, `null`, `1e400`} {
		kiemThan(t, mx, `{"n":`+sai+`}`, "lon")
	}
}

// @nestjs/common 11.2: thân vô hướng hay mảng qua hết check (không field bắt
// buộc) vẫn 400 "Validation failed (object is expected)"; lớp có field bắt
// buộc thì lỗi field thắng.
func TestSchemaThan_KhongPhaiObject400(t *testing.T) {
	tuyChon := SchemaThan{Fields: []FieldThan{{Name: "a", Optional: true, Checks: []CheckThan{IsStringThan("a must be a string")}}}}
	batBuoc := SchemaThan{Fields: []FieldThan{{Name: "a", Checks: []CheckThan{IsStringThan("a must be a string")}}}}
	for _, tc := range []struct {
		ten  string
		sc   SchemaThan
		than string
		muon []string
	}{
		{"mảng rỗng", tuyChon, `[]`, []string{MsgCanObject}},
		{"chuỗi", tuyChon, `"x"`, []string{MsgCanObject}},
		{"số", tuyChon, `5`, []string{MsgCanObject}},
		{"bool", tuyChon, `true`, []string{MsgCanObject}},
		{"mảng có phần tử ⇒ whitelist", tuyChon, `[1]`, []string{"property 0 should not exist"}},
		{"field bắt buộc thắng", batBuoc, `5`, []string{"a must be a string"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			v, err := jsbody.Parse([]byte(tc.than))
			if err != nil {
				t.Fatal(err)
			}
			_, err = tc.sc.Validate(v)
			var ds httpx.DanhSachLoier
			if !errors.As(err, &ds) || !slices.Equal(ds.DanhSachLoi(), tc.muon) {
				t.Errorf("Validate(%s) = %v, muốn %q", tc.than, err, tc.muon)
			}
		})
	}
	for _, than := range []string{`{}`, `null`} {
		v, _ := jsbody.Parse([]byte(than))
		if _, err := tuyChon.Validate(v); err != nil {
			t.Errorf("Validate(%s) = %v, muốn qua", than, err)
		}
	}
}

// Ngân sách maxErrorMessagesLength (mặc định 1 000 000 đơn vị UTF-16): lỗi
// sau khi ngân sách cạn bị bỏ, thêm "Further validation errors were omitted".
func TestPhangTatCa_NganSach(t *testing.T) {
	dai := strings.Repeat("k", 99_990)
	var loi []*nutLoi
	for i := range 12 {
		k := dai + strconv.Itoa(i)
		loi = append(loi, &nutLoi{prop: k, msgs: []string{"property " + k + " should not exist"}})
	}
	ra := phangTatCa(loi)
	// mỗi nút trừ (len(k)+1) + (len(k)+24) = 200 007 ⇒ nút thứ 5 đưa ngân
	// sách xuống dưới 0, nút thứ 6 bị cắt (đo bằng ValidationPipe 11.2.10).
	if len(ra) != 6 || ra[5] != MsgLoiBiBot {
		t.Fatalf("len %d, cuối %.40q", len(ra), ra[len(ra)-1])
	}
}

// Thân là mảng: class-validator đọc field trên chính mảng (entity =
// plainToInstance của mảng là mảng), nên tên trùng thuộc tính của
// Array.prototype/Object.prototype ra hàm (`values`, `sort`…) hay số
// (`length`). Đo trên ValidationPipe thật (@nestjs/common 11.2.10) với
// CreateAttributeDto của Nest 475ac71: `[]` không có "each value in values
// should not be empty" (hàm không rỗng), `{}` và `"x"` có.
func TestSchemaThan_ThanMangDocPrototype(t *testing.T) {
	attr := SchemaThan{Fields: []FieldThan{
		{Name: "name", Checks: []CheckThan{IsNotEmptyThan("name should not be empty"), IsStringThan("name must be a string")}},
		{Name: "position", Optional: true, Checks: []CheckThan{IsIntThan("position must be an integer number")}},
		{Name: "values", Checks: []CheckThan{
			EachIsNotEmptyThan("each value in values should not be empty"),
			EachIsStringThan("each value in values must be a string"),
			IsArrayThan("values must be an array"),
		}},
	}}
	day := []string{"name should not be empty", "name must be a string", "each value in values should not be empty",
		"each value in values must be a string", "values must be an array"}
	doDai := SchemaThan{Fields: []FieldThan{{Name: "length", Checks: []CheckThan{IsStringThan("length must be a string")}},
		{Name: "sort", Checks: []CheckThan{IsNotEmptyThan("sort should not be empty"), IsObjectThan("sort must be an object")}}}}
	for _, tc := range []struct {
		ten  string
		sc   SchemaThan
		than string
		muon []string
	}{
		{"mảng rỗng: values là hàm", attr, `[]`, []string{"name should not be empty", "name must be a string",
			"each value in values must be a string", "values must be an array"}},
		{"mảng có phần tử", attr, `[{}]`, []string{"property 0 should not exist", "name should not be empty",
			"name must be a string", "each value in values must be a string", "values must be an array"}},
		{"object rỗng", attr, `{}`, day},
		{"chuỗi", attr, `"x"`, day},
		// isObject của class-validator nhận cả hàm (typeof 'function').
		{"length là số, sort là hàm", doDai, `[1,2]`, []string{"property 0 should not exist", "property 1 should not exist",
			"length must be a string"}},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			v, err := jsbody.Parse([]byte(tc.than))
			if err != nil {
				t.Fatal(err)
			}
			_, err = tc.sc.Validate(v)
			var ds httpx.DanhSachLoier
			if !errors.As(err, &ds) || !slices.Equal(ds.DanhSachLoi(), tc.muon) {
				t.Errorf("Validate(%s) = %v (%q), muốn %q", tc.than, err, ds, tc.muon)
			}
		})
	}
}
