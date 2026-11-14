package featureflag

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/audit"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/go-chi/chi/v5"
)

type handler struct {
	s      *Service
	secret string
}

type duLieu struct {
	Data any `json:"data"`
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	flags, err := h.s.List(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, struct {
		Data  []Flag `json:"data"`
		Total int    `json:"total"`
	}{flags, len(flags)}, "")
}
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	flag, err := h.s.Get(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, duLieu{flag}, "")
}
func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	body, err := schemaTao.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	user, _ := authn.UserFrom(r.Context())
	flag, err := h.s.Create(r.Context(), user.ID, taoTuThan(body), audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteCreated(w, duLieu{flag}, "")
}
func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	body, err := schemaSua.Validate(jsbody.From(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	user, _ := authn.UserFrom(r.Context())
	flag, err := h.s.Update(r.Context(), chi.URLParam(r, "name"), user.ID, suaTuThan(body), audit.NguonTu(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, duLieu{flag}, "")
}
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	user, _ := authn.UserFrom(r.Context())
	if err := h.s.Delete(r.Context(), chi.URLParam(r, "name"), user.ID, audit.NguonTu(r)); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (h *handler) bootstrap(w http.ResponseWriter, r *http.Request) {
	var d authn.DanhTinh
	parts := strings.Split(r.Header.Get("Authorization"), " ")
	if len(parts) >= 2 && parts[0] == "Bearer" && parts[1] != "" {
		d, _ = authn.DocAccessBestEffort(h.secret, parts[1], h.s.luc())
	}
	values, names, err := h.s.Bootstrap(r.Context(), d)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// Map Go sắp theo byte UTF-8; names giữ thứ tự ORDER BY name của PG/Nest.
	var flags bytes.Buffer
	flags.WriteByte('{')
	for i, name := range names {
		if i > 0 {
			flags.WriteByte(',')
		}
		key, _ := json.Marshal(name)
		flags.Write(key)
		flags.WriteByte(':')
		if values[name] {
			flags.WriteString("true")
		} else {
			flags.WriteString("false")
		}
	}
	flags.WriteByte('}')
	httpx.WriteOK(w, struct {
		Flags       json.RawMessage `json:"flags"`
		EvaluatedAt httpx.Time      `json:"evaluatedAt"`
	}{flags.Bytes(), httpx.NewTime(h.s.luc())}, "")
}
