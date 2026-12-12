package shop

import (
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
	dtocorpus.KiemThan(t, fileCorpusDTO, "update", schemaSua, instance("name", "description"), 60)
	dtocorpus.KiemThan(t, fileCorpusDTO, "status", schemaTrangThai, instance("status"), 20)
	dtocorpus.KiemThan(t, fileCorpusDTO, "ban", schemaBan, instance("reason"), 30)
	dtocorpus.KiemThan(t, fileCorpusDTO, "logo", schemaLogo, instance("originalName", "mimeType", "size", "checksum"), 60)
	dtocorpus.KiemThan(t, fileCorpusDTO, "logoConfirm", schemaLogoXacNhan, instance("fileObjectId"), 15)
	dtocorpus.KiemQuery(t, fileCorpusDTO, "list", schemaListAdmin, func(v jsquery.Values) map[string]any {
		b := boLocTu(v)
		m := map[string]any{"page": b.Page, "limit": b.Limit}
		if b.CoStatus {
			m["status"] = float64(b.Status)
		}
		if v.Has("ownerId") {
			m["ownerId"] = b.OwnerID
		}
		return m
	}, 40)
}
