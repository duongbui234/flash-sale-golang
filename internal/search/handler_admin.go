// internal/search/handler_admin.go
//
// Ba route quản trị của SearchAdminController (SP6 lát 1). Chỉ làm việc HTTP.
package search

import (
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// schemaReindex là ReindexBodyDto.
var schemaReindex = jsquery.SchemaThan{Fields: []jsquery.FieldThan{
	{Name: "targetVersion", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.MatchesThan(laPhienBan, "targetVersion must contain only digits and underscores"),
		jsquery.IsStringThan("targetVersion must be a string"),
	}},
	{Name: "fullBackfill", Optional: true, Checks: []jsquery.CheckThan{
		jsquery.IsBooleanThan("fullBackfill must be a boolean value"),
	}},
}}

// laPhienBan là /^[0-9_]+$/.
func laPhienBan(u []uint16) bool {
	for _, c := range u {
		if (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return len(u) > 0
}

type handlerAdmin struct {
	reindex *reindexer
	dlq     *dlq
}

func (h *handlerAdmin) taoLaiChiMuc(w http.ResponseWriter, r *http.Request) {
	than, err := schemaReindex.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var phienBan *string
	if v := than.Lay("targetVersion"); v.Kieu() == jsbody.KieuChuoi {
		s := v.ChuoiUTF8()
		phienBan = &s
	}
	napLai := than.Lay("fullBackfill")
	kq, err := h.reindex.Reindex(r.Context(), phienBan, napLai.Kieu() == jsbody.KieuBool && napLai.Bool())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, kq, "")
}

func (h *handlerAdmin) phatLaiDLQ(w http.ResponseWriter, r *http.Request) {
	replayed, failed, err := h.dlq.PhatLai(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, struct {
		Replayed int `json:"replayed"`
		Failed   int `json:"failed"`
	}{replayed, failed}, "")
}

func (h *handlerAdmin) soTinDLQ(w http.ResponseWriter, r *http.Request) {
	n, err := h.dlq.SoTin(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, struct {
		Size int `json:"size"`
	}{n}, "")
}
