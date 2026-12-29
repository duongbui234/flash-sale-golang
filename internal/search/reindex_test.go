package search

// POST /admin/search/reindex (SP6 lát 1). Chuỗi request mẫu chụp từ
// ProductIndexMigrator của Nest 7919b98; Elasticsearch giả là httptest.

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

const (
	aliasMotIndex = `{"products_v1_1":{"aliases":{"products":{}}}}`
	aliasVang     = `{"error":"alias [products] missing","status":404}`
	esOK          = `{"acknowledged":true}`
)

// viewLoGia: docView trả lần lượt từng lô.
type viewLoGia struct {
	lo  [][]productview.ViewChoIndex
	loc []productview.BoLocDanhSach
	loi error
}

func (v *viewLoGia) ChoIndexTheoID(context.Context, string) (productview.ViewChoIndex, bool, error) {
	return productview.ViewChoIndex{}, false, nil
}

func (v *viewLoGia) FindAllCursorChoIndex(_ context.Context, b productview.BoLocDanhSach) ([]productview.ViewChoIndex, error) {
	v.loc = append(v.loc, b)
	if v.loi != nil || len(v.lo) == 0 {
		return nil, v.loi
	}
	ra := v.lo[0]
	v.lo = v.lo[1:]
	return ra, nil
}

// dongHoTang: mỗi lần đọc nhích 5 ms.
func dongHoTang() func() time.Time {
	luc := time.Date(2026, 12, 31, 23, 59, 58, 0, time.FixedZone("ICT", 7*3600))
	return func() time.Time { luc = luc.Add(5 * time.Millisecond); return luc }
}

func moiReindexThu(t *testing.T, g *esGhiGia, views docView) *reindexer {
	t.Helper()
	c := clientES(t, g.srv.URL)
	return &reindexer{es: c, dongBo: func() *DongBo { return dongBoClient(t, c, views, 3000) },
		now: dongHoTang(), env: "development", log: slog.New(slog.DiscardHandler)}
}

func cacLenh(g *esGhiGia) []string {
	var ra []string
	for _, r := range g.lay() {
		ra = append(ra, r.method+" "+r.path)
	}
	return ra
}

func chuoi(s string) *string { return &s }

func maLoi(err error) int { ma, _ := httpx.StatusFor(err); return ma }

func TestReindex_Thuong_ChuoiLenhNhuNest(t *testing.T) {
	g := moiESGhi(t, 200, `{"products_v1_1":{"aliases":{}},"10":{"aliases":{}},"2":{"aliases":{}}}`, 200, esOK, 200, `{"total":1095}`, 200, esOK)
	kq, err := moiReindexThu(t, g, &viewLoGia{}).Reindex(context.Background(), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	muon := KetQuaReindex{NewIndex: "products_v1_202612311659", OldIndices: []string{"2", "10", "products_v1_1"}, DocsCopied: 1095, DurationMS: 10}
	b1, _ := json.Marshal(kq)
	b2, _ := json.Marshal(muon)
	if string(b1) != string(b2) {
		t.Errorf("kết quả = %s\nmuốn      %s", b1, b2)
	}
	if strings.Contains(string(b1), "backfill") {
		t.Errorf("không fullBackfill thì không có khoá backfill: %s", b1)
	}
	req := g.lay()
	lenh := []string{"GET /_alias/products", "PUT /products_v1_202612311659",
		"POST /_reindex?refresh=true&wait_for_completion=true", "POST /_aliases"}
	if got := cacLenh(g); !slices.Equal(got, lenh) {
		t.Fatalf("lệnh = %q, muốn %q", got, lenh)
	}
	if req[2].than != `{"source":{"index":["2","10","products_v1_1"],"size":500},"dest":{"index":"products_v1_202612311659"}}` {
		t.Errorf("thân chép = %s", req[2].than)
	}
	if req[3].than != `{"actions":[{"remove":{"index":"2","alias":"products"}},{"remove":{"index":"10","alias":"products"}},{"remove":{"index":"products_v1_1","alias":"products"}},{"add":{"index":"products_v1_202612311659","alias":"products"}}]}` {
		t.Errorf("thân đổi alias = %s", req[3].than)
	}
}

// Thân tạo index bằng bản JSON.stringify của Nest, từng byte.
func TestCauHinhIndexProducts_KhopNest(t *testing.T) {
	nest, err := os.ReadFile("testdata/chi-muc-products-nest.json")
	if err != nil {
		t.Fatal(err)
	}
	muon := strings.TrimSpace(string(nest))
	if got := string(CauHinhIndexProducts("development")); got != muon {
		t.Errorf("cấu hình index\n%s\nmuốn\n%s", got, muon)
	}
	if got := string(CauHinhIndexProducts("production")); got != strings.Replace(muon, `"number_of_replicas":0`, `"number_of_replicas":1`, 1) {
		t.Errorf("production phải có 1 bản sao: %s", got)
	}
}

func TestReindex_TrungTen_400KhongTaoIndex(t *testing.T) {
	g := moiESGhi(t, 200, aliasMotIndex)
	_, err := moiReindexThu(t, g, &viewLoGia{}).Reindex(context.Background(), chuoi("1_1"), true)
	var um httpx.UserMessager
	if !errors.Is(err, httpx.ErrBadRequest) || !errors.As(err, &um) || um.UserMessage() != "Index products_v1_1 already exists" {
		t.Errorf("lỗi = %v, muốn 400 Index products_v1_1 already exists", err)
	}
	if got := cacLenh(g); len(got) != 1 {
		t.Errorf("lệnh = %q, muốn chỉ đọc alias", got)
	}
}

// Hỏng ở bất kỳ bước nào trước bước cuối: không có lệnh đổi alias.
func TestReindex_HongGiuaChung_AliasGiuNguyen(t *testing.T) {
	const hong = `{"error":{"type":"x"},"status":400}`
	for ten, ca := range map[string]struct {
		tra    []any
		soLenh int
	}{
		"đọc alias":                {[]any{500, hong}, 1},
		"tạo index":                {[]any{200, aliasMotIndex, 400, hong}, 2},
		"chép":                     {[]any{200, aliasMotIndex, 200, esOK, 400, hong}, 3},
		"chép 503 mãi":             {[]any{200, aliasMotIndex, 200, esOK, 503, hong}, 5},
		"thân alias hỏng":          {[]any{200, `{`}, 1},
		"alias chưa có":            {[]any{404, aliasVang, 200, esOK, 404, hong}, 3},
		"thân chép không đọc được": {[]any{200, aliasMotIndex, 200, esOK, 200, `[`}, 3},
	} {
		t.Run(ten, func(t *testing.T) {
			g := moiESGhi(t, ca.tra...)
			views := &viewLoGia{}
			_, err := moiReindexThu(t, g, views).Reindex(context.Background(), nil, true)
			if err == nil || maLoi(err) != 500 {
				t.Errorf("lỗi = %v, muốn lỗi 500", err)
			}
			got := cacLenh(g)
			if len(got) != ca.soLenh || slices.Contains(got, "POST /_aliases") || len(views.loc) != 0 {
				t.Errorf("lệnh = %q, đọc view %d lần; muốn %d lệnh, không đổi alias, không nạp lại", got, len(views.loc), ca.soLenh)
			}
		})
	}
}

// Alias chưa có (NB-187): thân 404 của Elasticsearch bị đọc thành hai index cũ.
func TestReindex_AliasChuaCo_ChepTuErrorVaStatus(t *testing.T) {
	g := moiESGhi(t, 404, aliasVang, 200, esOK, 404, `{}`)
	_, _ = moiReindexThu(t, g, &viewLoGia{}).Reindex(context.Background(), chuoi("7"), false)
	req := g.lay()
	if len(req) != 3 || req[2].than != `{"source":{"index":["error","status"],"size":500},"dest":{"index":"products_v7"}}` {
		t.Errorf("request = %+v, muốn chép từ error và status như Nest", req)
	}
}

// Lượt hai bắt đầu khi lượt đầu đang chép (NB-192): cả hai cùng đọc alias cũ, mỗi lượt chỉ gỡ
// index cũ rồi gắn index của mình, nên cuối cùng alias trỏ hai index. Cả hai đều báo thành công.
func TestReindex_HaiLuotChongNhau_AliasTroHaiIndex(t *testing.T) {
	var (
		g    *httptest.Server
		doi  []string
		long = true
		chay = func(ten string) {
			x := &reindexer{es: clientES(t, g.URL), now: dongHoTang(), env: "development", log: slog.New(slog.DiscardHandler)}
			if _, err := x.Reindex(context.Background(), &ten, false); err != nil {
				t.Errorf("lượt %s: %v", ten, err)
			}
		}
	)
	g = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		than := esOK
		switch {
		case r.Method == http.MethodGet:
			than = aliasMotIndex
		case r.URL.Path == "/_reindex":
			if long {
				long = false
				chay("9")
			}
			than = `{"total":1}`
		case r.URL.Path == "/_aliases":
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			b, _ := io.ReadAll(zr)
			doi = append(doi, string(b))
		}
		_, _ = io.WriteString(w, than)
	}))
	t.Cleanup(g.Close)
	chay("8")
	lenh := func(ten string) string {
		return `{"actions":[{"remove":{"index":"products_v1_1","alias":"products"}},{"add":{"index":"products_v` + ten + `","alias":"products"}}]}`
	}
	if !slices.Equal(doi, []string{lenh("9"), lenh("8")}) {
		t.Errorf("đổi alias = %q", doi)
	}
}

// Alias trỏ vào index rỗng tên: getAlias trả {} ⇒ không chép, chỉ gắn alias.
func TestReindex_KhongIndexCu_BoQuaChep(t *testing.T) {
	g := moiESGhi(t, 200, `{}`, 200, esOK, 200, esOK)
	kq, err := moiReindexThu(t, g, &viewLoGia{}).Reindex(context.Background(), chuoi("7"), false)
	b, _ := json.Marshal(kq)
	if err != nil || string(b) != `{"newIndex":"products_v7","oldIndices":[],"docsCopied":0,"durationMs":5}` {
		t.Errorf("= %s, %v", b, err)
	}
	if got := cacLenh(g); !slices.Equal(got, []string{"GET /_alias/products", "PUT /products_v7", "POST /_aliases"}) {
		t.Errorf("lệnh = %q", got)
	}
}

func TestReindex_FullBackfill_NapTheoLoSauKhiDoiAlias(t *testing.T) {
	dong := func(n int) []productview.ViewChoIndex {
		ds := make([]productview.ViewChoIndex, n)
		for i := range ds {
			ds[i] = productview.ViewChoIndex{ID: tienToDB + "00000000000" + string(rune('a'+i%6)), Name: "x", CategoryPath: []string{}}
		}
		return ds
	}
	views := &viewLoGia{lo: [][]productview.ViewChoIndex{dong(501), dong(2)}}
	g := moiESGhi(t, 200, aliasMotIndex, 200, esOK, 200, `{"total":3}`, 200, esOK,
		200, `{"errors":true,"items":[{"index":{"error":{"type":"x"}}},{"index":{}}]}`, 200, `{"errors":false}`)
	kq, err := moiReindexThu(t, g, views).Reindex(context.Background(), nil, true)
	b, _ := json.Marshal(kq.Backfill)
	if err != nil || string(b) != `{"total":502,"indexed":501,"errors":1}` {
		t.Fatalf("backfill = %s, %v", b, err)
	}
	if got := cacLenh(g); len(got) != 6 || got[3] != "POST /_aliases" || !strings.HasPrefix(got[4], "POST /_bulk") {
		t.Errorf("lệnh = %q, muốn nạp lại sau khi đổi alias", got)
	}
	if len(views.loc) != 2 || views.loc[0].Take != 501 || !views.loc[0].BaoGomAn || views.loc[0].CategoryID != nil ||
		views.loc[0].CursorID != nil || views.loc[1].CursorID == nil || *views.loc[1].CursorID != dong(500)[499].ID {
		t.Errorf("bộ lọc = %+v", views.loc)
	}
}

// Nạp lại hỏng sau khi alias đã đổi: 500, alias ở index mới (như Nest).
func TestReindex_NapLaiHong_500(t *testing.T) {
	g := moiESGhi(t, 200, `{}`, 200, esOK, 200, esOK)
	_, err := moiReindexThu(t, g, &viewLoGia{loi: errors.New("pg")}).Reindex(context.Background(), nil, true)
	if err == nil || maLoi(err) != 500 {
		t.Errorf("lỗi = %v, muốn 500", err)
	}
}

// DTO: ReindexBodyDto. Mốc message đo ở replay (search-quantri).
func TestHandlerReindex_Than(t *testing.T) {
	for _, ca := range []struct {
		than   string
		status int
		index  string
	}{
		{`{}`, 201, "products_v1_202612311659"},
		{``, 201, "products_v1_202612311659"},
		{`{"targetVersion":null,"fullBackfill":null}`, 201, "products_v1_202612311659"},
		{`{"targetVersion":"2_9"}`, 201, "products_v2_9"},
		{`{"targetVersion":""}`, 400, ""},
		{`{"targetVersion":"2_9\n"}`, 400, ""},
		{`{"targetVersion":"٣"}`, 400, ""},
		{`{"targetVersion":29}`, 400, ""},
		{`{"targetVersion":"a"}`, 400, ""},
		{`{"fullBackfill":"true"}`, 400, ""},
		{`{"fullBackfill":1}`, 400, ""},
		{`{"la":1}`, 400, ""},
		{`[]`, 400, ""},
	} {
		g := moiESGhi(t, 200, `{}`, 200, esOK, 200, esOK)
		h := &handlerAdmin{reindex: moiReindexThu(t, g, &viewLoGia{})}
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/admin/search/reindex", strings.NewReader(ca.than))
		r.Header.Set("Content-Type", "application/json")
		jsbody.Middleware(slog.New(slog.DiscardHandler))(http.HandlerFunc(h.taoLaiChiMuc)).ServeHTTP(rec, r)
		if rec.Code != ca.status || ca.index != "" && !strings.Contains(rec.Body.String(), `"newIndex":"`+ca.index+`"`) {
			t.Errorf("thân %q: %d %s, muốn %d %s", ca.than, rec.Code, rec.Body, ca.status, ca.index)
		}
		if ca.status == 400 && len(g.lay()) != 0 {
			t.Errorf("thân %q: 400 mà đã gọi Elasticsearch %q", ca.than, cacLenh(g))
		}
	}
}
