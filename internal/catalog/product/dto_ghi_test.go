package product

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus testdata/dto-ghi.jsonl của scripts/probe/p-dto-product.mjs
// (ValidationPipe THẬT trên DTO của dist, có lồng), không sửa tay. So từng byte
// msg 400 và JSON.stringify của instance cho dòng "qua".
func TestSchemaGhi_KhopCorpusNode(t *testing.T) {
	schemas := map[string]jsquery.SchemaThan{
		"tao": schemaTaoSP, "sua": schemaSuaSP, "sku": schemaSuaSku,
		"thuocTinh": schemaThuocTinh, "themSku": schemaSkuMoi,
	}
	raw, err := os.ReadFile("testdata/dto-ghi.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	dem := map[string]int{}
	for n := 1; sc.Scan(); n++ {
		if n == 1 {
			continue
		}
		var d struct {
			ID, Dto, DauVao, KetQua string
			MsgJSON, GiaTri         *string
			TatCaJSON               *string
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("dòng %d: %v", n, err)
		}
		s, co := schemas[d.Dto]
		if !co {
			t.Fatalf("dòng %d: dto %q lạ", n, d.Dto)
		}
		dem[d.Dto]++
		v := jsbody.Undefined
		if d.DauVao != "" {
			if v, err = jsbody.Parse([]byte(d.DauVao)); err != nil {
				t.Fatalf("dòng %d (%s): %v", n, d.ID, err)
			}
		}
		than, err := s.Validate(v)
		switch d.KetQua {
		case "qua":
			if err != nil {
				t.Errorf("dòng %d (%s): Nest qua, Go %v", n, d.ID, err)
				continue
			}
			var keys []string
			var vals []jsbody.Value
			for _, f := range s.Fields {
				keys, vals = append(keys, f.Name), append(vals, than.Lay(f.Name))
			}
			if got := string(jsbody.TaoObject(keys, vals).JSON()); got != *d.GiaTri {
				t.Errorf("dòng %d (%s): giá trị\n Go   %s\n Nest %s", n, d.ID, got, *d.GiaTri)
			}
		case "400":
			var um httpx.UserMessager
			if err == nil || !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) {
				t.Errorf("dòng %d (%s): Nest 400 %s, Go %v", n, d.ID, *d.MsgJSON, err)
				continue
			}
			var buf bytes.Buffer
			httpx.ChuoiJSONNode(&buf, um.UserMessage())
			if got := buf.String(); got != *d.MsgJSON {
				t.Errorf("dòng %d (%s): msg Go %s, Nest %s", n, d.ID, got, *d.MsgJSON)
			}
			dtocorpus.KiemTatCa(t, n, d.ID, err, d.TatCaJSON)
		default:
			t.Errorf("dòng %d (%s): kết quả %q chưa hỗ trợ", n, d.ID, d.KetQua)
		}
	}
	if dem["tao"] < 500 || dem["sua"] < 100 || dem["sku"] < 100 || dem["thuocTinh"] < 100 || dem["themSku"] < 100 {
		t.Fatalf("corpus thiếu dòng: %v", dem)
	}
}
