package category

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-category-dto.mjs (ValidationPipe THẬT của Nest
// trên ba DTO category của dist, Node v24.15.0), không sửa tay.
const (
	fileCorpusCategoryDTO = "../../platform/jsquery/testdata/category-dto.jsonl"
	dauCorpusCategoryDTO  = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-category-dto.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`
)

type dongCategoryDTO struct {
	ID      string  `json:"id"`
	Dto     string  `json:"dto"`
	ThanB64 string  `json:"thanB64"`
	KetQua  string  `json:"ketQua"`
	MsgJSON *string `json:"msgJSON"`
	TatCa   *string `json:"tatCaJSON"`
	Nem     string  `json:"nem"`
	dong    int
}

func docCorpusCategoryDTO(t *testing.T, dto string) []dongCategoryDTO {
	t.Helper()
	raw, err := os.ReadFile(fileCorpusCategoryDTO)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var ra []dongCategoryDTO
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			if sc.Text() != dauCorpusCategoryDTO {
				t.Fatalf("dòng đầu = %s", sc.Text())
			}
			continue
		}
		var d dongCategoryDTO
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("dòng %d: %v", n, err)
		}
		if d.Dto == dto {
			d.dong = n
			ra = append(ra, d)
		}
	}
	return ra
}

// kiemCorpusCategory: mỗi dòng của dto qua sc phải ra đúng kết quả của Nest —
// "qua" ⇒ không lỗi; "400" ⇒ lỗi 400, httpx.ChuoiJSONNode(msg) trùng byte
// msgJSON. Corpus category không có dòng 500.
func kiemCorpusCategory(t *testing.T, sc jsquery.SchemaThan, dto string, toiThieu int) {
	t.Helper()
	ds := docCorpusCategoryDTO(t, dto)
	if len(ds) < toiThieu {
		t.Fatalf("corpus %s chỉ có %d dòng, muốn ≥ %d", dto, len(ds), toiThieu)
	}
	for _, d := range ds {
		b, err := base64.StdEncoding.DecodeString(d.ThanB64)
		if err != nil {
			t.Fatal(err)
		}
		v := jsbody.Undefined
		if len(b) > 0 {
			if v, err = jsbody.Parse(b); err != nil {
				t.Fatalf("dòng %d (%s): %v", d.dong, d.ID, err)
			}
		}
		_, err = sc.Validate(v)
		switch d.KetQua {
		case "qua":
			if err != nil {
				t.Errorf("dòng %d (%s): Nest qua, Go %v", d.dong, d.ID, err)
			}
		case "400":
			var um httpx.UserMessager
			if !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) {
				t.Errorf("dòng %d (%s): Nest 400 %s, Go %v", d.dong, d.ID, *d.MsgJSON, err)
				continue
			}
			var buf bytes.Buffer
			httpx.ChuoiJSONNode(&buf, um.UserMessage())
			if buf.String() != *d.MsgJSON {
				t.Errorf("dòng %d (%s): msg Go %s, Nest %s", d.dong, d.ID, buf.String(), *d.MsgJSON)
			}
			dtocorpus.KiemTatCa(t, d.dong, d.ID, err, d.TatCa)
			if st, _ := httpx.StatusFor(err); st != http.StatusBadRequest {
				t.Errorf("dòng %d (%s): status %d", d.dong, d.ID, st)
			}
		default:
			t.Errorf("dòng %d (%s): ketQua %q không mong đợi", d.dong, d.ID, d.KetQua)
		}
	}
}

func TestSchemaTao_KhopCorpusNode(t *testing.T)    { kiemCorpusCategory(t, schemaTao, "create", 60) }
func TestSchemaSua_KhopCorpusNode(t *testing.T)    { kiemCorpusCategory(t, schemaSua, "update", 40) }
func TestSchemaChuyen_KhopCorpusNode(t *testing.T) { kiemCorpusCategory(t, schemaChuyen, "move", 15) }
