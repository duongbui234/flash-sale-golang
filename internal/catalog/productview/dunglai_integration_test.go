package productview

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authz"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

type quyenHet struct{}

func (quyenHet) CoQuyen(context.Context, string, authz.Permission) (bool, error) { return true, nil }

// goiHandler gọi thẳng handler (guard đã có bài kiểm hợp đồng ở cmd/api), id nằm ở tham số đường dẫn.
func goiHandler(m moiTruongGhi, h func(*handler) http.HandlerFunc, id, than string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(than))
	r.Header.Set("Content-Type", "application/json")
	rc := chi.NewRouteContext()
	rc.URLParams.Add("id", id)
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
	w := httptest.NewRecorder()
	log := slog.New(slog.DiscardHandler)
	mod := New(Deps{DB: m.pool, Guards: guard.Set{Quyen: quyenHet{}}, Logger: log})
	jsbody.Middleware(log)(h(mod.h)).ServeHTTP(w, r)
	return w
}

func (m moiTruongGhi) tenView(t *testing.T, id string) string {
	t.Helper()
	var ten string
	if err := m.pool.QueryRow(context.Background(), `SELECT coalesce((SELECT name FROM catalog.product_view WHERE id = $1), '(không có)')`, id).Scan(&ten); err != nil {
		t.Fatal(err)
	}
	return ten
}

func TestDungLaiMot_ThatTrenPostgres(t *testing.T) {
	m := moiGhi(t)
	mot := func(h *handler) http.HandlerFunc { return h.dungLaiMot }

	if ten := m.tenView(t, spFlash); ten != "(không có)" {
		t.Fatalf("seed: view của %s đã có (%q)", spFlash, ten)
	}
	hoa := strings.ToUpper(spFlash)
	if w := goiHandler(m, mot, hoa, ""); w.Code != 201 || !strings.Contains(w.Body.String(), `"data":{"ok":true,"productId":"`+hoa+`"}`) {
		t.Fatalf("dựng lại: %d %s", w.Code, w.Body)
	}
	if ten := m.tenView(t, spFlash); ten == "(không có)" {
		t.Error("201 nhưng view chưa được dựng")
	}
	// Sản phẩm không có hay đã xoá mềm: 0 dòng, vẫn 201 như Nest.
	for _, id := range []string{khongCo, spXoa} {
		if w := goiHandler(m, mot, id, ""); w.Code != 201 {
			t.Errorf("%s: %d %s", id, w.Code, w.Body)
		}
	}
	if w := goiHandler(m, mot, spSlug, ""); w.Code != 500 {
		t.Errorf("slug trùng: %d %s", w.Code, w.Body)
	}
	for _, id := range []string{"abc", "{" + spDu + "}", spDu + "\n"} {
		if w := goiHandler(m, mot, id, ""); w.Code != 400 || !strings.Contains(w.Body.String(), `"msg":"Validation failed (uuid is expected)"`) {
			t.Errorf("id %q: %d %s", id, w.Code, w.Body)
		}
	}
}

// Một sản phẩm hỏng (slug trùng, đứng cuối theo id) không cản các sản phẩm khác, và kết quả
// không phụ thuộc cỡ lô.
func TestDungLaiTatCa_NhieuLo_MotSanPhamHong(t *testing.T) {
	m := moiGhi(t)
	ctx := context.Background()
	tatCa := func(h *handler) http.HandlerFunc { return h.dungLaiTatCa }
	var conSong int
	if err := m.pool.QueryRow(ctx, `SELECT count(*) FROM catalog.products WHERE deleted = 0`).Scan(&conSong); err != nil {
		t.Fatal(err)
	}
	if conSong != 9 {
		t.Fatalf("seed có %d sản phẩm còn sống, bài này cần 9", conSong)
	}
	for _, c := range []struct {
		than string
		ma   int
		muon string
	}{
		{``, 201, `{"rebuilt":8,"failed":1}`},
		{`{"batchSize":3}`, 201, `{"rebuilt":8,"failed":1}`}, // đúng 3 lô đầy rồi một lô rỗng
		{`{"batchSize":"4"}`, 201, `{"rebuilt":8,"failed":1}`},
		{`{"batchSize":"1_0"}`, 201, `{"rebuilt":8,"failed":1}`},
		{`{"batchSize":1e400}`, 201, `{"rebuilt":8,"failed":1}`},
		{`{"batchSize":0}`, 201, `{"rebuilt":0,"failed":0}`},
		{`{"batchSize":-1}`, 500, ``},
		{`{"batchSize":2.5}`, 500, ``},
		{`{"batchSize":"abc"}`, 500, ``},
		{`{"batchSize":[3]}`, 500, ``},
	} {
		if _, err := m.pool.Exec(ctx, `DELETE FROM catalog.product_view WHERE id <> $1`, viewMoCoi); err != nil {
			t.Fatal(err)
		}
		w := goiHandler(m, tatCa, "", c.than)
		if w.Code != c.ma || !strings.Contains(w.Body.String(), c.muon) {
			t.Errorf("%s: %d %s, muốn %d %s", c.than, w.Code, w.Body, c.ma, c.muon)
		}
		var ds []string
		if err := m.pool.QueryRow(ctx, `SELECT coalesce(array_agg(right(id::text, 2) ORDER BY id), '{}') FROM catalog.product_view`).Scan(&ds); err != nil {
			t.Fatal(err)
		}
		muon := []string{"99"}
		if strings.Contains(c.muon, `"rebuilt":8`) {
			muon = []string{"01", "02", "03", "05", "06", "07", "08", "09", "99"}
		}
		if !slices.Equal(ds, muon) {
			t.Errorf("%s: view = %v, muốn %v", c.than, ds, muon)
		}
	}
}
