package sellerapp

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe THẬT của Nest trên DTO
// của dist, cấu hình testdata/dto.cau-hinh.json), không sửa tay.
const fileCorpusDTO = "testdata/dto.jsonl"

// instance dựng lại object DTO sau transform: key có mặt ⇒ giá trị.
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
	dtocorpus.KiemThan(t, fileCorpusDTO, "apply", schemaApply, instance("shopName", "description", "taxCode"), 60)
	dtocorpus.KiemThan(t, fileCorpusDTO, "reject", schemaReject, instance("reason"), 30)
}
