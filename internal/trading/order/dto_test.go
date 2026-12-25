package order

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe THẬT của Nest trên DTO
// của dist, cấu hình testdata/dto.cau-hinh.json), không sửa tay.
const fileCorpusDTO = "testdata/dto.jsonl"

// instanceList dựng lại instance OrderListQueryDto từ boLoc mà handler dùng.
func instanceList(v jsquery.Values) map[string]any {
	b := boLocTu(v)
	m := map[string]any{"limit": float64(b.Limit)}
	for ten, gt := range map[string]string{"cursor": b.Cursor, "status": b.Status, "groupId": b.GroupID, "scope": b.Scope} {
		if v.Has(ten) {
			m[ten] = gt
		}
	}
	if v.Has("statuses") {
		ds := make([]any, len(b.Statuses))
		for i, s := range b.Statuses {
			ds[i] = s
		}
		m["statuses"] = ds
	}
	return m
}

func TestSchema_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemQuery(t, fileCorpusDTO, "list", schemaList, instanceList, 141)
}

func instanceThan(fields ...string) func(jsquery.Than) map[string]any {
	return func(t jsquery.Than) map[string]any {
		m := map[string]any{}
		for _, f := range fields {
			if v := t.Lay(f); v.Kieu() != jsbody.KieuUndefined {
				m[f] = dtocorpus.GiaTri(v)
			}
		}
		return m
	}
}

func TestSchemaThaoTac_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemThan(t, fileCorpusDTO, "huy-don", schemaHuy, instanceThan("reason"), 39)
	dtocorpus.KiemThan(t, fileCorpusDTO, "giao-don", schemaGiao, instanceThan("trackingNumber", "provider", "note"), 97)
}

func thanThu(t *testing.T, s jsquery.SchemaThan, body string) jsquery.Than {
	t.Helper()
	v, err := jsbody.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	than, err := s.Validate(v)
	if err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return than
}

func TestLyDoHuy(t *testing.T) {
	for _, c := range [][2]string{{`{}`, `"user-cancel"`}, {`{"reason":null}`, `"user-cancel"`}, {`{"reason":""}`, `""`},
		{`{"reason":"Đổi ý <b>"}`, `"Đổi ý <b>"`}, {`{"reason":"\ud800"}`, `"\ud800"`}} {
		if co := string(lyDoHuy(thanThu(t, schemaHuy, c[0])).JSON()); co != c[1] {
			t.Errorf("%s: %s, muốn %s", c[0], co, c[1])
		}
	}
}

func TestMetadataGiao(t *testing.T) {
	for _, c := range [][2]string{
		{`{"provider":"GHN","trackingNumber":"A"}`, `{"trackingNumber":"A","provider":"GHN"}`},
		{`{"trackingNumber":"A","provider":"GHN","note":null}`, `{"trackingNumber":"A","provider":"GHN","note":null}`},
		{`{"trackingNumber":"A","provider":"GHN","note":""}`, `{"trackingNumber":"A","provider":"GHN","note":""}`},
	} {
		if co := string(metadataGiao(thanThu(t, schemaGiao, c[0]))); co != c[1] {
			t.Errorf("%s: %s, muốn %s", c[0], co, c[1])
		}
	}
}
