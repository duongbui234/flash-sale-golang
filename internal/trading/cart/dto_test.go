package cart

import (
	"encoding/json"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe THẬT của Nest trên DTO
// của dist, cấu hình testdata/dto.cau-hinh.json), không sửa tay.
const fileCorpusDTO = "testdata/dto.jsonl"

func instance(fields ...string) func(jsquery.Than) map[string]any {
	return func(t jsquery.Than) map[string]any {
		m := map[string]any{}
		for _, f := range fields {
			if v := t.Lay(f); v.Kieu() != 0 {
				m[f] = dtocorpus.GiaTri(v)
			}
		}
		return m
	}
}

func TestSchema_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, fileCorpusDTO, "them", schemaThem, instance("skuId", "quantity"), 74)
	dtocorpus.KiemThan(t, fileCorpusDTO, "sua", schemaSua, instance("quantity", "expectedVersion"), 90)
	dtocorpus.KiemThan(t, fileCorpusDTO, "chon", schemaChon, instance("isSelected", "expectedVersion"), 72)
}

func TestBangGia_GiuThuTu(t *testing.T) {
	for _, c := range []struct {
		ten  string
		vao  BangGia
		muon string
	}{
		{"giữ thứ tự chèn", BangGia{{"b", "2.0000"}, {"a", "1.0000"}}, `{"b":"2.0000","a":"1.0000"}`},
		{"rỗng là object", nil, `{}`},
	} {
		t.Run(c.ten, func(t *testing.T) {
			b, err := json.Marshal(c.vao)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != c.muon {
				t.Errorf("Marshal = %s, muốn %s", b, c.muon)
			}
		})
	}
}
