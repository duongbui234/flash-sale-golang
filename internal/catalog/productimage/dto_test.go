package productimage

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe THẬT của Nest trên DTO
// của dist, cấu hình testdata/dto.cau-hinh.json), không sửa tay.
func TestSchemaTao_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, "testdata/dto.jsonl", "create", schemaTao, func(th jsquery.Than) map[string]any {
		m := map[string]any{}
		for _, f := range []string{"url", "alt", "position", "isMain"} {
			if v := th.Lay(f); v.Kieu() != 0 {
				m[f] = dtocorpus.GiaTri(v)
			}
		}
		return m
	}, 120)
}
