package flashsale

import (
	"errors"
	"slices"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/test/dtocorpus"
)

// Corpus của scripts/probe/p-dto.mjs (ValidationPipe và DTO thật của Nest b3212fc),
// không sửa tay.
func TestSchema_KhopCorpusNode(t *testing.T) {
	dtocorpus.KiemQuery(t, "testdata/dto.jsonl", "list", schemaDanhSach, func(v jsquery.Values) map[string]any {
		m := map[string]any{}
		if s, co := statusCua(v); co {
			m["status"] = s
		}
		if v.Has("limit") {
			m["limit"] = v.Number("limit")
		}
		return m
	}, 49)
}

func TestLocTrangThai(t *testing.T) {
	macDinh := []string{"SCHEDULED", "PRE_WARMING", "ACTIVE"}
	for query, want := range map[string][]string{
		"":                                  macDinh,
		"status=":                           macDinh,
		"status=ENDED&status=DRAFT":         macDinh, // khoá lặp ⇒ @Transform bỏ
		"status=ENDED":                      {"ENDED"},
		"status=%20ended%20,Cancelled":      {"ENDED", "CANCELLED"},
		"status=%C2%A0draft":                {"DRAFT"},
		"status=%C5%BFcheduled":             {"SCHEDULED"}, // ſ.toUpperCase() = S
		"status=ENDED,xyz":                  {"ENDED"},
		"status=pre_warming,active,,DRAFT,": {"PRE_WARMING", "ACTIVE", "DRAFT"},
	} {
		b, err := docBoLoc(jsquery.Parse(query))
		if err != nil || !slices.Equal(b.trangThai, want) || b.gioiHan != 20 {
			t.Errorf("%q ⇒ %+v, %v; muốn %q, 20", query, b, err, want)
		}
	}
	for _, query := range []string{"status=xyz", "status=,", "status=%20", "status=ACTIVE;ENDED"} {
		_, err := docBoLoc(jsquery.Parse(query))
		th := httpx.ThanLoiTu(err)
		if th.Status != 400 || th.Msg != "Status không hợp lệ" || th.Code != "FLASH_SALE_INVALID_STATUS_FILTER" || th.CoErrors {
			t.Errorf("%q ⇒ %+v", query, th)
		}
	}
	// Lỗi DTO đứng trước lỗi status.
	if _, err := docBoLoc(jsquery.Parse("limit=0&status=xyz")); err == nil || !errors.Is(err, httpx.ErrBadRequest) ||
		httpx.ThanLoiTu(err).Msg != "limit must not be less than 1" {
		t.Errorf("limit=0&status=xyz ⇒ %v", err)
	}
}
