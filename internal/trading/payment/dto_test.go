package payment

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe THẬT của Nest trên DTO
// của dist, cấu hình testdata/dto.cau-hinh.json), không sửa tay.
const fileCorpusDTO = "testdata/dto.jsonl"

// instanceAdmin dựng lại instance AdminPaymentFilterDto từ boLoc mà handler
// dùng.
func instanceAdmin(v jsquery.Values) map[string]any {
	b := boLocTu(v)
	m := map[string]any{}
	for ten, gt := range map[string]string{"status": b.Status, "provider": b.Provider, "userId": b.UserID,
		"groupId": b.GroupID, "fromDate": b.FromDate, "toDate": b.ToDate} {
		if v.Has(ten) {
			m[ten] = gt
		}
	}
	for ten, gt := range map[string][]string{"minAmount": b.MinAmount, "maxAmount": b.MaxAmount, "cursor": b.Cursor} {
		switch {
		case !v.Has(ten):
		case len(gt) == 1:
			m[ten] = gt[0]
		default:
			ds := make([]any, len(gt))
			for i, s := range gt {
				ds[i] = s
			}
			m[ten] = ds
		}
	}
	if v.Has("limit") {
		m["limit"] = float64(b.Limit)
	}
	return m
}

func TestSchema_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemQuery(t, fileCorpusDTO, "admin", schemaAdmin, instanceAdmin, 205)
}

func TestSchemaTao_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, fileCorpusDTO, "tao", schemaTao, func(t jsquery.Than) map[string]any {
		m := map[string]any{}
		for _, f := range []string{"groupId", "provider", "returnUrl", "locale"} {
			if v := t.Lay(f); v.Kieu() != jsbody.KieuUndefined {
				m[f] = dtocorpus.GiaTri(v)
			}
		}
		return m
	}, 133)
}

func TestSchemaHoan_KhopCorpusNode(t *testing.T) {
	truong := func(ten ...string) func(jsquery.Than) map[string]any {
		return func(t jsquery.Than) map[string]any {
			m := map[string]any{}
			for _, f := range ten {
				m[f] = dtocorpus.GiaTri(t.Lay(f))
			}
			return m
		}
	}
	dtocorpus.KiemThan(t, fileCorpusDTO, "hoan", schemaHoan, truong("reason"), 48)
	dtocorpus.KiemThan(t, fileCorpusDTO, "chot", schemaChot, truong("result", "note"), 74)
}

func TestSchema_LimitVang(t *testing.T) {
	v, err := schemaAdmin.Validate(jsquery.Parse(""))
	if err != nil {
		t.Fatal(err)
	}
	if b := boLocTu(v); b.Limit != 20 {
		t.Errorf("Limit = %d, muốn 20 (`filter.limit ?? 20`)", b.Limit)
	}
}
