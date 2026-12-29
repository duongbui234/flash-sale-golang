package flashsale

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

func TestSchemaMua_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, "testdata/dto.jsonl", "mua", schemaMua, func(th jsquery.Than) map[string]any {
		m := map[string]any{}
		for _, k := range []string{"skuId", "quantity"} {
			if v := th.Lay(k); v.Kieu() != jsbody.KieuUndefined {
				m[k] = dtocorpus.GiaTri(v)
			}
		}
		return m
	}, 84)
}
