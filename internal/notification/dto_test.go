package notification

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe và DTO thật của Nest 7919b98),
// không sửa tay.
func TestSchema_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemQuery(t, "testdata/dto.jsonl", "ds", schemaDanhSach, func(v jsquery.Values) map[string]any {
		// Lớp Nest khai mặc định limit = 20, filter = 'all'; khoá vắng thì giữ mặc định.
		l := docLoc(v)
		m := map[string]any{"limit": float64(l.gioiHan), "filter": "all"}
		if l.chuaDoc {
			m["filter"] = "unread"
		}
		if l.conTro != "" {
			m["cursor"] = l.conTro
		}
		return m
	}, 60)
	dtocorpus.KiemThan(t, "testdata/dto.jsonl", "sua", schemaSua, func(th jsquery.Than) map[string]any {
		m := map[string]any{}
		if v := th.Lay("items"); v.Kieu() != jsbody.KieuUndefined {
			m["items"] = dtocorpus.GiaTri(v)
		}
		return m
	}, 100)
}

func TestMacDinhBat(t *testing.T) {
	if len(loaiTatCa) != 17 || len(kenhTatCa) != 3 {
		t.Fatalf("%d loại, %d kênh; muốn 17, 3", len(loaiTatCa), len(kenhTatCa))
	}
	tat := map[string]bool{"FLASH_SALE_REMINDER/EMAIL": true, "REVIEW_REMINDER/EMAIL": true}
	for _, l := range loaiTatCa {
		for _, k := range kenhTatCa {
			if got := macDinhBat(l, k); got == tat[l+"/"+k] {
				t.Errorf("macDinhBat(%s, %s) = %v", l, k, got)
			}
		}
	}
}
