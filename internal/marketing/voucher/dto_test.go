package voucher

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

func instanceQuery(fields ...string) func(jsquery.Values) map[string]any {
	return func(v jsquery.Values) map[string]any {
		b := boLocTu(v)
		m := map[string]any{}
		for _, f := range fields {
			if !v.Has(f) {
				continue
			}
			switch f {
			case "kind":
				m[f] = b.Kind
			case "shopId":
				m[f] = b.ShopID
			case "status":
				m[f] = b.Status
			case "cursor":
				m[f] = b.Cursor
			case "limit":
				m[f] = b.Limit
			}
		}
		return m
	}
}

func TestSchema_KhopCorpusNode(t *testing.T) {
	chung := []string{"campaignName", "code", "type", "discountValue", "minOrderValue", "maxDiscount",
		"usageLimit", "perUserLimit", "startDate", "endDate"}
	dtocorpus.KiemThan(t, fileCorpusDTO, "admin", schemaAdmin, instance(append(chung, "kind", "campaignId")...), 300)
	dtocorpus.KiemThan(t, fileCorpusDTO, "seller", schemaSeller, instance(chung...), 300)
	dtocorpus.KiemThan(t, fileCorpusDTO, "update", schemaSua, instance("endDate", "usageLimit", "isActive"), 80)
	dtocorpus.KiemThan(t, fileCorpusDTO, "claim", schemaClaim, instance("code"), 30)
	dtocorpus.KiemQuery(t, fileCorpusDTO, "list", schemaList, instanceQuery("kind", "shopId", "cursor", "limit"), 60)
	dtocorpus.KiemQuery(t, fileCorpusDTO, "my", schemaMy, instanceQuery("status", "cursor", "limit"), 50)
	dtocorpus.KiemQuery(t, fileCorpusDTO, "shop", schemaShop, instanceQuery("cursor", "limit"), 30)
}
