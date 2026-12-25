package order

import (
	"testing"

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
