package checkout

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

func TestSchemaXemTruoc_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, fileCorpusDTO, "xem-truoc", schemaXemTruoc, instance("couponCodes"), 34)
}

func TestSchemaDatHang_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, fileCorpusDTO, "dat-hang", schemaDatHang, instance("shippingAddress", "couponCode", "couponCodes"), 282)
}

func TestTienTheoShop_GiuThuTu(t *testing.T) {
	for _, c := range []struct {
		ten  string
		vao  TienTheoShop
		muon string
	}{
		{"giữ thứ tự áp mã", TienTheoShop{{"b", "2"}, {"a", "1"}}, `{"b":"2","a":"1"}`},
		{"rỗng là object", nil, `{}`},
	} {
		if b, err := json.Marshal(c.vao); err != nil || string(b) != c.muon {
			t.Errorf("%s: %s, %v; muốn %s", c.ten, b, err, c.muon)
		}
	}
}
