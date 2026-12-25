package refund

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe THẬT của Nest trên DTO
// của dist, cấu hình testdata/dto.cau-hinh.json), không sửa tay.
const fileCorpusDTO = "testdata/dto.jsonl"

func TestSchema_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemQuery(t, fileCorpusDTO, "list", schemaList, func(v jsquery.Values) map[string]any {
		b := boLocTu(v)
		m := map[string]any{"limit": float64(b.Limit)}
		if v.Has("status") {
			m["status"] = b.Status
		}
		if v.Has("cursor") {
			m["cursor"] = b.Cursor
		}
		return m
	}, 66)
}

func TestSchemaGhi_KhopCorpusNode(t *testing.T) {
	truong := func(ten ...string) func(jsquery.Than) map[string]any {
		return func(t jsquery.Than) map[string]any {
			m := map[string]any{}
			for _, f := range ten {
				if v := t.Lay(f); v.Kieu() != jsbody.KieuUndefined {
					m[f] = dtocorpus.GiaTri(v)
				}
			}
			return m
		}
	}
	dtocorpus.KiemThan(t, fileCorpusDTO, "taoyc", schemaTao, truong("reasonCode", "reasonText", "evidenceUrls"), 159)
	dtocorpus.KiemThan(t, fileCorpusDTO, "duyet", schemaDuyet, truong("adminNote"), 37)
	dtocorpus.KiemThan(t, fileCorpusDTO, "tuchoi", schemaTuChoi, truong("adminNote"), 56)
}
