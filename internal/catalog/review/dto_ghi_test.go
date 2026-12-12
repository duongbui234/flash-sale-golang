package review

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe THẬT của Nest trên DTO
// của dist, cấu hình testdata/dto.cau-hinh.json), không sửa tay.
const fileCorpusDTOGhi = "testdata/dto.jsonl"

func instanceGhi(fields ...string) func(jsquery.Than) map[string]any {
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

func TestSchemaGhi_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, fileCorpusDTOGhi, "create", schemaTao, instanceGhi("orderItemId", "rating", "comment", "images", "videoUrl"), 150)
	dtocorpus.KiemThan(t, fileCorpusDTOGhi, "update", schemaSua, instanceGhi("rating", "comment", "images", "videoUrl"), 150)
	dtocorpus.KiemThan(t, fileCorpusDTOGhi, "report", schemaBaoCao, instanceGhi("reason", "detail"), 50)
	dtocorpus.KiemThan(t, fileCorpusDTOGhi, "reply", schemaTraLoi, instanceGhi("reply"), 30)
	dtocorpus.KiemThan(t, fileCorpusDTOGhi, "moderate", schemaKiemDuyet, instanceGhi("status"), 20)
}
