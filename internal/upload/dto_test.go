package upload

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
	dtocorpus.KiemThan(t, fileCorpusDTO, "presigned", schemaPresigned,
		instance("type", "originalName", "mimeType", "size", "checksum"), 60)
	dtocorpus.KiemThan(t, fileCorpusDTO, "media", schemaMedia,
		instance("originalName", "mimeType", "size", "checksum"), 60)
	dtocorpus.KiemThan(t, fileCorpusDTO, "confirm", schemaConfirm,
		instance("fileObjectId", "entityType", "entityId"), 40)
}
