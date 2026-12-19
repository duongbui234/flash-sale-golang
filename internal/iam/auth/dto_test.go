package auth

// Test của dto.go (spec SP2 §12.1 M5; hợp đồng 2b §2 Task 7): schema thân
// THẬT của route chạy lại corpus Node mà Task 3 sinh từ ValidationPipe,
// LoginDto, RegisterDto của dist — -short, không hạ tầng.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus DTO của Task 3 (scripts/probe/p-auth-dto.mjs): dòng _dau rồi mỗi ca
// một dòng. Test này chỉ đọc nhóm dto và sau.
const (
	fileCorpusDTO = "../../platform/jsquery/testdata/auth-dto.jsonl"
	dauCorpusDTO  = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-auth-dto.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
)

// dongCorpusDTO: một dòng nhóm dto/sau — ThanB64 là byte UTF-8 của văn bản
// JSON ("" = không thân); KetQua "qua" | "400" | "500"; MsgJSON =
// JSON.stringify(message[0]) khi 400; Nem = tên lỗi JS khi 500; KhongTatDinh:
// Nest không tất định ở độ sâu đó, Go phải 500 (ID-034).
type dongCorpusDTO struct {
	ID           string          `json:"id"`
	Nhom         string          `json:"nhom"`
	Dto          string          `json:"dto"`
	ThanB64      *string         `json:"thanB64"`
	KetQua       json.RawMessage `json:"ketQua"`
	MsgJSON      *string         `json:"msgJSON"`
	TatCaJSON    *string         `json:"tatCaJSON"`
	Nem          string          `json:"nem"`
	KhongTatDinh *bool           `json:"khongTatDinh"`

	dong int // số dòng trong file, để báo lệch
}

// docCorpusDTO trả các dòng nhóm dto, sau của DTO dto ("login" | "register"),
// sau khi kiểm dòng _dau.
func docCorpusDTO(t *testing.T, dto string) []dongCorpusDTO {
	t.Helper()
	raw, err := os.ReadFile(fileCorpusDTO)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ra []dongCorpusDTO
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			if sc.Text() != dauCorpusDTO {
				t.Fatalf("%s: dòng đầu = %s, muốn %s", fileCorpusDTO, sc.Text(), dauCorpusDTO)
			}
			continue
		}
		var d dongCorpusDTO
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("%s:%d: %v", fileCorpusDTO, n, err)
		}
		if (d.Nhom != "dto" && d.Nhom != "sau") || d.Dto != dto {
			continue
		}
		if d.ThanB64 == nil || d.KhongTatDinh == nil {
			t.Fatalf("%s:%d (%s): thiếu thanB64 hay khongTatDinh", fileCorpusDTO, n, d.ID)
		}
		d.dong = n
		ra = append(ra, d)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return ra
}

// kiemSchemaCorpusDTO chạy mọi dòng dto, sau của DTO dto qua schema sc (bản
// THẬT của route) và so với Nest như TestSchemaThan_KhopCorpusNode của
// jsquery: dòng khongTatDinh ⇒ ErrThanQuaSau; "qua" ⇒ không lỗi và Than giữ
// nguyên giá trị field; "400" ⇒ lỗi 400 với httpx.ChuoiJSONNode(msg) trùng
// byte msgJSON; "500" ⇒ ErrThanQuaSau (RangeError) hay ErrEmailURI (URIError),
// cả hai ra 500 "Internal server error". Ít hơn toiThieu dòng ⇒ đỏ.
func kiemSchemaCorpusDTO(t *testing.T, sc jsquery.SchemaThan, dto string, toiThieu int) {
	t.Helper()
	ds := docCorpusDTO(t, dto)
	if len(ds) < toiThieu {
		t.Fatalf("corpus chỉ có %d dòng dto/sau của %s, muốn ≥ %d", len(ds), dto, toiThieu)
	}
	for _, d := range ds {
		b, err := base64.StdEncoding.DecodeString(*d.ThanB64)
		if err != nil {
			t.Fatalf("dòng %d (%s): thanB64: %v", d.dong, d.ID, err)
		}
		v := jsbody.Undefined
		if len(b) > 0 {
			if v, err = jsbody.Parse(b); err != nil {
				t.Fatalf("dòng %d (%s): jsbody.Parse: %v", d.dong, d.ID, err)
			}
		}
		var kq string
		if err := json.Unmarshal(d.KetQua, &kq); err != nil {
			t.Fatalf("dòng %d (%s): ketQua không phải chuỗi: %s", d.dong, d.ID, d.KetQua)
		}
		than, err := sc.Validate(v)
		if *d.KhongTatDinh {
			if !errors.Is(err, jsquery.ErrThanQuaSau) {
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
			for _, f := range sc.Fields {
				goc, _ := v.Lay(f.Name)
				if g := than.Lay(f.Name); g.Kieu() != goc.Kieu() || g.ChuoiWTF8() != goc.ChuoiWTF8() {
					t.Errorf("dòng %d (%s): Than.Lay(%q) khác giá trị trong thân", d.dong, d.ID, f.Name)
				}
			}
		case "400":
			var um httpx.UserMessager
			if !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) || d.MsgJSON == nil {
				t.Errorf("dòng %d (%s): Nest 400, Go %v", d.dong, d.ID, err)
				continue
			}
			var b bytes.Buffer
			httpx.ChuoiJSONNode(&b, um.UserMessage())
			if b.String() != *d.MsgJSON {
				t.Errorf("dòng %d (%s): msg Go %s, Nest %s", d.dong, d.ID, b.String(), *d.MsgJSON)
			}
			dtocorpus.KiemTatCa(t, d.dong, d.ID, err, d.TatCaJSON)
			if st, _ := httpx.StatusFor(err); st != http.StatusBadRequest {
				t.Errorf("dòng %d (%s): StatusFor = %d, muốn 400", d.dong, d.ID, st)
			}
		case "500":
			muon := map[string]error{"RangeError": jsquery.ErrThanQuaSau, "URIError": jsquery.ErrEmailURI}[d.Nem]
			if muon == nil || !errors.Is(err, muon) {
				t.Errorf("dòng %d (%s): Nest 500 %s, Go %v", d.dong, d.ID, d.Nem, err)
				continue
			}
			if st, msg := httpx.StatusFor(err); st != http.StatusInternalServerError || msg != "Internal server error" {
				t.Errorf("dòng %d (%s): StatusFor = %d %q", d.dong, d.ID, st, msg)
			}
		default:
			t.Errorf("dòng %d (%s): ketQua lạ %q", d.dong, d.ID, kq)
		}
	}
}

// LoginDto THẬT của route (spec §12.1 M5): schemaDangNhap — email
// (IsNotEmpty, IsEmail), password (Matches, IsNotEmpty, MinLength(8),
// IsString), đúng thứ tự báo lỗi — trên mọi dòng "login" của nhóm dto (ma
// trận KS2 M1 §3, key lạ/số/miễn, surrogate ở key và email, mảng gốc…) và
// nhóm sau (T−1, T, 4000, 50000, cây con bị stripProtoKeys xoá).
func TestSchemaDangNhap_KhopCorpusNode(t *testing.T) {
	kiemSchemaCorpusDTO(t, schemaDangNhap, "login", 200)
	if len(schemaDangNhap.Fields) != 2 || schemaDangNhap.Fields[0].Name != "email" || schemaDangNhap.Fields[1].Name != "password" {
		t.Errorf("schemaDangNhap = %+v, muốn đúng hai field email, password", schemaDangNhap.Fields)
	}
}

// RegisterDto THẬT của route (spec §12.1 M5; hợp đồng 2b §2 Task 8):
// schemaDangKy — email, password như LoginDto, rồi name (IsNotEmpty,
// IsString: "Tên không được để trống", "name must be a string") — trên mọi
// dòng "register" của nhóm dto (thiếu name, name 0/false/[]/5/"", key role,
// email sai, surrogate…) và nhóm sau.
func TestSchemaDangKy_KhopCorpusNode(t *testing.T) {
	kiemSchemaCorpusDTO(t, schemaDangKy, "register", 100)
	var ten []string
	for _, f := range schemaDangKy.Fields {
		ten = append(ten, f.Name)
	}
	if strings.Join(ten, ",") != "email,password,name" {
		t.Errorf("schemaDangKy có field %v, muốn đúng email, password, name", ten)
	}
}
