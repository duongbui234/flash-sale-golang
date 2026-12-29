package search

// Unit test của service suggest so với SearchSuggestService và
// getCachedPopular của Nest (spec SP1 §13.A "Service"; KS1d Sg §1, §5, §6).
// Redis là redisGia của cache_test.go (hook trên *goredis.Client thật, không
// chạm mạng); ES là esGiaThu, hoặc client es.New thật trỏ vào httptest.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// esGiaThu thay client ES: ghi index và body nhận được, trả tra/err. truoc
// (nếu có) chạy trước khi trả — test đồng bộ hoá hai nhánh song song.
type esGiaThu struct {
	mu    sync.Mutex
	index []string
	body  [][]byte
	tra   string
	err   error
	truoc func() error
}

func (e *esGiaThu) Search(_ context.Context, index string, body []byte) ([]byte, error) {
	e.mu.Lock()
	e.index = append(e.index, index)
	e.body = append(e.body, append([]byte(nil), body...))
	e.mu.Unlock()
	if e.truoc != nil {
		if err := e.truoc(); err != nil {
			return nil, err
		}
	}
	if e.err != nil {
		return nil, e.err
	}
	return []byte(e.tra), nil
}

func (e *esGiaThu) soLuot() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.body)
}

// moiServiceThu: service trên Redis giả, log JSON vào bộ đệm, sleeper của
// cache không ngủ thật.
func moiServiceThu(t *testing.T, e timKiemES) (*service, *redisGia, *bytes.Buffer) {
	t.Helper()
	rdb, g := moiRedisGia(t)
	var buf bytes.Buffer
	s := newService(rdb, e, nil, slog.New(slog.NewJSONHandler(&buf, nil)))
	s.cache.ngu = func(context.Context, time.Duration) error { return nil }
	return s, g, &buf
}

const (
	khoaV1 = "search:popular:v1:top20"
	// esHaiHit: hai hit, hit sau thiếu slug và thumbnailUrl.
	esHaiHit = `{"took":2,"hits":{"total":{"value":2,"relation":"eq"},"hits":[` +
		`{"_id":"1","_score":3.1,"_source":{"productId":"p1","name":"Soft Bronze Chair","slug":"soft-bronze-chair","thumbnailUrl":"","minPrice":120000.5}},` +
		`{"_id":"2","_score":3.1,"_source":{"productId":"p2","name":"Soft Towel","minPrice":0}}]}}`
	spHaiHit = `[{"productId":"p1","name":"Soft Bronze Chair","slug":"soft-bronze-chair","thumbnailUrl":"","minPrice":120000.5},` +
		`{"productId":"p2","name":"Soft Towel","slug":"p2","thumbnailUrl":"","minPrice":0}]`
	esRong = `{"took":1,"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`
	// v1Ba: danh sách popular của golden offline (spec §13.A "Golden").
	v1Ba = `[{"query":"Soft Bronze","searchCount":5},{"query":"ΣΑΣ","searchCount":3},{"query":"ʰΣΑ","searchCount":2}]`
)

func duLieu(sp, gy string) string { return `{"products":` + sp + `,"suggestions":` + gy + `}` }

// Trượt cache (không mirror): đúng chuỗi lệnh của getOrFetch + suggestQueries,
// một lượt ES với đúng body; lần sau trúng cache trả CÙNG byte, không gọi ES.
func TestSuggest_Truot_ChuoiLenhRoiTrung(t *testing.T) {
	e := &esGiaThu{tra: esHaiHit}
	s, g, buf := moiServiceThu(t, e)
	g.kho[khoaV1] = v1Ba
	got, err := s.Suggest(context.Background(), "so")
	muon := duLieu(spHaiHit, `["Soft Bronze"]`)
	if err != nil || string(got) != muon {
		t.Fatalf("Suggest = %s (%v)\nmuốn %s", got, err, muon)
	}
	soNhatKy(t, g,
		"get search:v2:suggest:result:so",
		"set lock:search:v2:suggest:result:so <uuid> ex 5 nx",
		"get search:v2:suggest:queries:so",
		"get "+khoaV1,
		`set search:v2:suggest:queries:so ["Soft Bronze"] ex 300`,
		"set search:v2:suggest:result:so "+muon+" ex 300",
		"eval <lua> 1 lock:search:v2:suggest:result:so <uuid>",
	)
	body, _ := dungBodyGoiY("so")
	if e.soLuot() != 1 || e.index[0] != aliasSanPham || string(e.body[0]) != string(body) {
		t.Errorf("ES nhận %d lượt, index %q, body %s", e.soLuot(), e.index, e.body)
	}
	if w := canhBao(t, buf); len(w) != 0 {
		t.Errorf("cảnh báo = %q", w)
	}

	g.lenh = nil
	lai, err := s.Suggest(context.Background(), "SO")
	if err != nil || string(lai) != muon || e.soLuot() != 1 {
		t.Errorf("lần 2 (q=SO cùng lc) = %s (%v), ES %d lượt; muốn cùng byte, không gọi ES", lai, err, e.soLuot())
	}
	soNhatKy(t, g, "get search:v2:suggest:result:so")
}

// Danh sách popular v1 ở MỌI dạng, cả hai mode (spec §13.A bước goiY 2–5;
// Review Focus (4)): vắng, "", "[]" ⇒ [] không SET; JSON hỏng hay sai shape
// (ID-019) ⇒ cảnh báo rồi [] không SET; JSON null ⇒ lỗi (NB-027); có dữ liệu
// ⇒ lọc, và chỉ không mirror mới SET key queries. Mirror không bao giờ ghi.
func TestSuggest_DanhSachV1(t *testing.T) {
	const canhBaoV1 = "Corrupt popular cache at search:popular:v1:top20, treating as empty"
	for _, ca := range []struct {
		ten     string
		v1      *string
		gy      string // suggestions muốn; "" ⇒ muốn lỗi errV1Null
		datLai  bool   // không mirror: SET key queries
		canhBao bool
	}{
		{ten: "vắng", v1: nil, gy: `[]`},
		{ten: "chuỗi rỗng", v1: ptr(""), gy: `[]`},
		{ten: "[]", v1: ptr("[]"), gy: `[]`},
		{ten: "JSON hỏng", v1: ptr(`[{"query":`), gy: `[]`, canhBao: true},
		{ten: "null (NB-027)", v1: ptr("null"), gy: ""},
		{ten: "object (ID-019)", v1: ptr(`{"query":"Soft Bronze","searchCount":5}`), gy: `[]`, canhBao: true},
		{ten: "chuỗi JSON (ID-019)", v1: ptr(`"Soft"`), gy: `[]`, canhBao: true},
		{ten: "phần tử null (ID-019)", v1: ptr(`[null]`), gy: `[]`, canhBao: true},
		{ten: "query không phải chuỗi (ID-019)", v1: ptr(`[{"query":5,"searchCount":1}]`), gy: `[]`, canhBao: true},
		{ten: "thiếu searchCount (ID-019)", v1: ptr(`[{"query":"Soft Bronze"}]`), gy: `[]`, canhBao: true},
		{ten: "searchCount là chuỗi (ID-019)", v1: ptr(`[{"query":"Soft Bronze","searchCount":"5"}]`), gy: `[]`, canhBao: true},
		{ten: "BOM trước JSON (JSON.parse cũng từ chối)", v1: ptr("\xef\xbb\xbf[]"), gy: `[]`, canhBao: true},
		{ten: "ba dòng", v1: ptr(v1Ba), gy: `["Soft Bronze"]`, datLai: true},
		{ten: "key thừa vẫn đúng shape", v1: ptr(`[{"query":"Soft Bronze","searchCount":5,"x":[1]}]`), gy: `["Soft Bronze"]`, datLai: true},
		{ten: "có dữ liệu mà không khớp tiền tố", v1: ptr(`[{"query":"Bronze","searchCount":5}]`), gy: `[]`, datLai: true},
	} {
		for _, laMirror := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/mirror=%v", ca.ten, laMirror), func(t *testing.T) {
				e := &esGiaThu{tra: esRong}
				s, g, buf := moiServiceThu(t, e)
				if ca.v1 != nil {
					g.kho[khoaV1] = *ca.v1
				}
				ctx := context.Background()
				if laMirror {
					ctx = mirror.With(ctx)
				}
				got, err := s.Suggest(ctx, "so")
				if ca.gy == "" {
					if !errors.Is(err, errV1Null) || got != nil {
						t.Errorf("= %s (%v), muốn lỗi errV1Null", got, err)
					}
				} else if muon := duLieu(`[]`, ca.gy); err != nil || string(got) != muon {
					t.Errorf("= %s (%v), muốn %s", got, err, muon)
				}
				_, coQueries := g.kho["search:v2:suggest:queries:so"]
				if coQueries != (ca.datLai && !laMirror) {
					t.Errorf("key queries có = %v, muốn %v", coQueries, ca.datLai && !laMirror)
				}
				if w := canhBao(t, buf); (len(w) == 1 && w[0] == canhBaoV1) != ca.canhBao || len(w) > 1 {
					t.Errorf("cảnh báo = %q, muốn cảnh báo v1: %v", w, ca.canhBao)
				}
				if ca.v1 != nil && g.kho[khoaV1] != *ca.v1 {
					t.Errorf("v1 bị ghi: %q", g.kho[khoaV1])
				}
				if laMirror {
					soNhatKy(t, g, "get "+khoaV1)
				}
				if e.soLuot() != 1 {
					t.Errorf("ES nhận %d lượt, muốn 1 (nhánh sản phẩm chạy dù nhánh gợi ý lỗi)", e.soLuot())
				}
			})
		}
	}
}

func ptr(s string) *string { return &s }

// Lọc gợi ý: ToLowerJS(query) bắt đầu bằng lc = ToLowerJS(q) (sigma cuối, ʰΣ),
// giữ chữ gốc, 5 phần tử đầu theo thứ tự danh sách; không khớp vẫn SET `[]`.
func TestSuggest_LocTienTo(t *testing.T) {
	const v1IPhone = `[{"query":"iphone 15","searchCount":9},{"query":"Samsung","searchCount":8},` +
		`{"query":"IPHONE case","searchCount":7},{"query":"Iphone 14","searchCount":6},{"query":"iphone sạc","searchCount":5},` +
		`{"query":"iphone 13","searchCount":4},{"query":"iphone 12","searchCount":3}]`
	for _, ca := range []struct{ v1, q, gy, lc string }{
		{v1IPhone, "IPh", `["iphone 15","IPHONE case","Iphone 14","iphone sạc","iphone 13"]`, "iph"},
		{v1Ba, "ΣΑΣ", `["ΣΑΣ"]`, "σας"},
		{v1Ba, "σας", `["ΣΑΣ"]`, "σας"},
		{v1Ba, "ΣΑ", `["ΣΑΣ"]`, "σα"},
		{v1Ba, "ʰΣ", `["ʰΣΑ"]`, "ʰσ"},
		{v1Ba, "Bronze", `[]`, "bronze"},
		{v1Ba, "soft bronze x", `[]`, "soft bronze x"},
	} {
		s, g, _ := moiServiceThu(t, &esGiaThu{tra: esRong})
		g.kho[khoaV1] = ca.v1
		got, err := s.Suggest(context.Background(), ca.q)
		if muon := duLieu(`[]`, ca.gy); err != nil || string(got) != muon {
			t.Errorf("q=%q: %s (%v), muốn %s", ca.q, got, err, muon)
		}
		if v := g.kho["search:v2:suggest:queries:"+ca.lc]; v != ca.gy {
			t.Errorf("q=%q: key queries:%s = %q, muốn %q", ca.q, ca.lc, v, ca.gy)
		}
	}
}

// Key queries (không mirror): dùng được thì trả luôn, không đọc v1; JSON null
// ⇒ suggestions null và cache tiếp trong key result (NB-027); hỏng hay sai
// shape (ID-019) ⇒ cảnh báo đúng chữ Nest rồi tính lại; rỗng ⇒ trượt, không
// cảnh báo.
func TestSuggest_KeyQueries(t *testing.T) {
	const canhBaoQ = "Corrupt suggest cache at search:v2:suggest:queries:so, recompute"
	for _, ca := range []struct {
		ten, coSan, gy string
		docV1          bool
		canhBao        bool
	}{
		{"mảng chuỗi", `["Soft Bronze","x"]`, `["Soft Bronze","x"]`, false, false},
		{"mảng rỗng", `[]`, `[]`, false, false},
		{"null (NB-027)", `null`, `null`, false, false},
		{"chuỗi rỗng là trượt", ``, `["Soft Bronze"]`, true, false},
		{"JSON hỏng", `["Soft`, `["Soft Bronze"]`, true, true},
		{"mảng số (ID-019)", `[1]`, `["Soft Bronze"]`, true, true},
		{"phần tử null (ID-019)", `["a",null]`, `["Soft Bronze"]`, true, true},
		{"object (ID-019)", `{"a":1}`, `["Soft Bronze"]`, true, true},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			s, g, buf := moiServiceThu(t, &esGiaThu{tra: esRong})
			g.kho[khoaV1] = v1Ba
			g.kho["search:v2:suggest:queries:so"] = ca.coSan
			got, err := s.Suggest(context.Background(), "so")
			muon := duLieu(`[]`, ca.gy)
			if err != nil || string(got) != muon {
				t.Fatalf("= %s (%v), muốn %s", got, err, muon)
			}
			if g.kho["search:v2:suggest:result:so"] != muon {
				t.Errorf("key result = %q, muốn %q", g.kho["search:v2:suggest:result:so"], muon)
			}
			daDocV1 := strings.Contains(strings.Join(g.nhatKy(t), "\n"), "get "+khoaV1)
			if daDocV1 != ca.docV1 {
				t.Errorf("đọc v1 = %v, muốn %v", daDocV1, ca.docV1)
			}
			if w := canhBao(t, buf); (len(w) == 1 && w[0] == canhBaoQ) != ca.canhBao || len(w) > 1 {
				t.Errorf("cảnh báo = %q, muốn %v", w, ca.canhBao)
			}
		})
	}
}

// Key result (không mirror): JSON null ⇒ data null (NB-027, không gọi ES);
// đúng dạng Go ghi ⇒ trả nguyên byte; sai shape (ID-019) hay hỏng ⇒ cảnh báo
// của getOrFetch rồi tính lại và ghi đè.
func TestSuggest_KeyResult(t *testing.T) {
	const khoa = "search:v2:suggest:result:so"
	for _, ca := range []struct {
		coSan string
		dung  bool
	}{
		{`null`, true},
		{`{"products":[],"suggestions":["cũ"]}`, true},
		{`{"products":[{"productId":"p"}],"suggestions":null}`, true},
		{` {"suggestions":[] , "products":[]} `, true},
		{`"abc"`, false},
		{`[]`, false},
		{`{}`, false},
		{`{"suggestions":[]}`, false},
		{`{"products":null,"suggestions":[]}`, false},
		{`{"products":[1],"suggestions":[]}`, false},
		{`{"products":[null],"suggestions":[]}`, false},
		{`{"products":[],"suggestions":[1]}`, false},
		{`{"products":[],"suggestions":"x"}`, false},
		{`{"products":[`, false},
	} {
		e := &esGiaThu{tra: esRong}
		s, g, buf := moiServiceThu(t, e)
		g.kho[khoa] = ca.coSan
		got, err := s.Suggest(context.Background(), "so")
		if err != nil {
			t.Errorf("%q: lỗi %v", ca.coSan, err)
			continue
		}
		muon, soLuotMuon, canhBaoMuon := ca.coSan, 0, 0
		if !ca.dung {
			muon, soLuotMuon, canhBaoMuon = duLieu(`[]`, `[]`), 1, 1
		}
		if string(got) != muon || e.soLuot() != soLuotMuon || len(canhBao(t, buf)) != canhBaoMuon {
			t.Errorf("%q: = %s, ES %d lượt, cảnh báo %q; muốn %s, %d lượt, %d cảnh báo",
				ca.coSan, got, e.soLuot(), canhBao(t, buf), muon, soLuotMuon, canhBaoMuon)
		}
		if g.kho[khoa] != muon {
			t.Errorf("%q: Redis sau = %q", ca.coSan, g.kho[khoa])
		}
	}
}

// Mirror (S4, S33): không đọc/ghi cache, không khoá — chỉ đúng một lệnh GET
// key v1; kết quả tính mới dù key result và queries đang có giá trị.
func TestSuggest_Mirror_ChiGetV1(t *testing.T) {
	e := &esGiaThu{tra: esHaiHit}
	s, g, _ := moiServiceThu(t, e)
	g.kho[khoaV1] = v1Ba
	g.kho["search:v2:suggest:result:so"] = `{"products":[],"suggestions":["cũ"]}`
	g.kho["search:v2:suggest:queries:so"] = `["cũ"]`
	truoc := fmt.Sprint(g.kho)
	got, err := s.Suggest(mirror.With(context.Background()), "so")
	if muon := duLieu(spHaiHit, `["Soft Bronze"]`); err != nil || string(got) != muon {
		t.Errorf("= %s (%v), muốn %s", got, err, muon)
	}
	soNhatKy(t, g, "get "+khoaV1)
	if sau := fmt.Sprint(g.kho); sau != truoc {
		t.Errorf("Redis đổi khi mirror:\n  trước %s\n  sau   %s", truoc, sau)
	}
}

// Lỗi Redis ở mọi lệnh của luồng (kể cả READONLY — chuỗi mà TokenBucket
// fail-open, cache thì không) ⇒ lỗi (500), trừ nhả khoá (cảnh báo rồi nuốt).
// Mirror: lỗi ở GET v1 ⇒ lỗi.
func TestSuggest_LoiRedis(t *testing.T) {
	loiGia := errors.New("READONLY You can't write against a read only replica.")
	lenh := []string{
		"get search:v2:suggest:result:so",
		"set lock:search:v2:suggest:result:so <uuid> ex 5 nx",
		"get search:v2:suggest:queries:so",
		"get " + khoaV1,
		`set search:v2:suggest:queries:so ["Soft Bronze"] ex 300`,
		"set search:v2:suggest:result:so ",
		"eval <lua> 1 lock:search:v2:suggest:result:so <uuid>",
	}
	for i := range lenh {
		for _, laMirror := range []bool{false, true} {
			if laMirror && i != 0 {
				continue
			}
			t.Run(fmt.Sprintf("lệnh %d mirror=%v", i, laMirror), func(t *testing.T) {
				s, g, buf := moiServiceThu(t, &esGiaThu{tra: esRong})
				g.kho[khoaV1] = v1Ba
				g.loi = func(j int, _ []string) error {
					if j == i {
						return loiGia
					}
					return nil
				}
				ctx := context.Background()
				if laMirror {
					ctx = mirror.With(ctx)
				}
				got, err := s.Suggest(ctx, "so")
				if i == len(lenh)-1 {
					if err != nil || len(canhBao(t, buf)) != 1 {
						t.Errorf("nhả khoá lỗi: = %s (%v), cảnh báo %q; muốn thành công, 1 cảnh báo", got, err, canhBao(t, buf))
					}
					return
				}
				if !errors.Is(err, loiGia) || got != nil {
					t.Errorf("= %s (%v), muốn lỗi READONLY", got, err)
				}
				nk := g.nhatKy(t)
				if i < len(nk) && !strings.HasPrefix(nk[i], strings.TrimSuffix(lenh[i], " ")) && !laMirror {
					t.Errorf("lệnh %d = %q, muốn %q", i, nk[i], lenh[i])
				}
			})
		}
	}
}

// ES lỗi hay hit thiếu _source ⇒ lỗi (500, không fallback: NB-022), không SET
// key result, vẫn nhả khoá. Nhánh gợi ý vẫn chạy hết và SET key queries như
// Nest (Promise.all không huỷ nhánh kia).
func TestSuggest_LoiES(t *testing.T) {
	for _, e := range []*esGiaThu{
		{err: &es.ResponseError{Status: 503, Body: []byte(`{"error":"x"}`)}},
		{tra: `{"hits":{"hits":[{"_id":"a"}]}}`},
		{tra: `{"took":1}`},
	} {
		s, g, _ := moiServiceThu(t, e)
		g.kho[khoaV1] = v1Ba
		got, err := s.Suggest(context.Background(), "so")
		if err == nil || got != nil {
			t.Errorf("ES %v %s: = %s, lỗi nil", e.err, e.tra, got)
		}
		if _, co := g.kho["search:v2:suggest:result:so"]; co {
			t.Error("key result bị ghi khi ES lỗi")
		}
		if _, co := g.kho["lock:search:v2:suggest:result:so"]; co {
			t.Error("khoá không được nhả")
		}
		if g.kho["search:v2:suggest:queries:so"] != `["Soft Bronze"]` {
			t.Errorf("key queries = %q, muốn nhánh gợi ý vẫn SET", g.kho["search:v2:suggest:queries:so"])
		}
	}
}

// Hai nhánh chạy SONG SONG (Promise.all): nhánh ES chờ lệnh GET v1, lệnh GET
// v1 chờ nhánh ES đã bắt đầu. Cài tuần tự theo thứ tự nào cũng hết giờ.
func TestSuggest_HaiNhanhSongSong(t *testing.T) {
	esDen, v1Den := make(chan struct{}), make(chan struct{})
	cho := func(c chan struct{}, ten string) error {
		select {
		case <-c:
			return nil
		case <-time.After(2 * time.Second):
			return errors.New("chờ " + ten + " quá 2 s — hai nhánh không chạy song song")
		}
	}
	e := &esGiaThu{tra: esRong, truoc: func() error { close(esDen); return cho(v1Den, "GET v1") }}
	s, g, _ := moiServiceThu(t, e)
	g.kho[khoaV1] = v1Ba
	g.loi = func(_ int, l []string) error {
		if l[0] == "get" && l[1] == khoaV1 {
			close(v1Den)
			return cho(esDen, "lượt ES")
		}
		return nil
	}
	if got, err := s.Suggest(context.Background(), "so"); err != nil {
		t.Errorf("= %s (%v)", got, err)
	}
}

// Panic trong nhánh ES (goroutine riêng) được ném lại trên goroutine gọi — để
// Recover của router trả 500 — sau khi nhánh gợi ý đã chạy xong.
func TestSuggest_PanicNhanhES_NemLaiTrenGoroutineGoi(t *testing.T) {
	for _, laMirror := range []bool{false, true} {
		e := &esGiaThu{truoc: func() error { panic("es nổ") }}
		s, g, _ := moiServiceThu(t, e)
		g.kho[khoaV1] = v1Ba
		ctx := context.Background()
		if laMirror {
			ctx = mirror.With(ctx)
		}
		func() {
			defer func() {
				p, _ := recover().(*panicNhanh)
				if p == nil || p.giaTri != "es nổ" || !strings.Contains(string(p.stack), "(*esGiaThu).Search") {
					t.Errorf("mirror=%v: recover = %#v, muốn *panicNhanh giá trị \"es nổ\", stack có esGiaThu.Search", laMirror, p)
				}
			}()
			_, _ = s.Suggest(ctx, "so")
		}()
		if !strings.Contains(strings.Join(g.nhatKy(t), "\n"), "get "+khoaV1) {
			t.Errorf("mirror=%v: nhánh gợi ý chưa chạy xong khi panic được ném lại", laMirror)
		}
	}
}

// nhanhNoThu panic với v: hàm có tên, để stack chụp trong nhánh chỉ ra nó.
func nhanhNoThu(v any) { panic(v) }

// batPanic chạy f và trả giá trị recover được (nil nếu f không panic).
func batPanic(f func()) (p any) {
	defer func() { p = recover() }()
	f()
	return nil
}

// songSong ném lại panic của nhánh dưới dạng *panicNhanh (M-2 review cuối lát
// 1d.1): giá trị gốc giữ nguyên, stack chụp NGAY trong nhánh (khung gây panic
// còn đó), chờ nhánh kia xong trước khi ném lại, cả hai nhánh cùng panic thì
// không mất nhánh nào, giá trị gốc là error thì errors.As tới được, và Recover
// của router log được giá trị lẫn stack gốc.
func TestSongSong_PanicGiuGiaTriVaStack(t *testing.T) {
	kiem := func(t *testing.T, p *panicNhanh, nhanh string, giaTri any) {
		t.Helper()
		if p == nil || p.nhanh != nhanh || p.giaTri != giaTri || !strings.Contains(string(p.stack), "search.nhanhNoThu") {
			t.Fatalf("panic = %#v, muốn nhánh %s, giá trị %v, stack có search.nhanhNoThu", p, nhanh, giaTri)
		}
	}
	t.Run("nhánh a (goroutine riêng) panic", func(t *testing.T) {
		bXong := false
		p, _ := batPanic(func() { songSong(func() { nhanhNoThu("a nổ") }, func() { bXong = true }) }).(*panicNhanh)
		kiem(t, p, "a", "a nổ")
		if p.kemTheo != nil || !bXong {
			t.Errorf("kemTheo = %#v, b xong = %v; muốn nil, true", p.kemTheo, bXong)
		}
	})
	t.Run("nhánh b panic: chờ a xong rồi mới ném lại", func(t *testing.T) {
		var aXong atomic.Bool
		p, _ := batPanic(func() {
			songSong(func() { time.Sleep(20 * time.Millisecond); aXong.Store(true) }, func() { nhanhNoThu("b nổ") })
		}).(*panicNhanh)
		kiem(t, p, "b", "b nổ")
		if p.kemTheo != nil || !aXong.Load() {
			t.Errorf("kemTheo = %#v, a xong = %v; muốn nil, true", p.kemTheo, aXong.Load())
		}
	})
	t.Run("cả hai panic: không mất nhánh nào", func(t *testing.T) {
		p, _ := batPanic(func() { songSong(func() { nhanhNoThu("a nổ") }, func() { nhanhNoThu("b nổ") }) }).(*panicNhanh)
		kiem(t, p, "a", "a nổ")
		kiem(t, p.kemTheo, "b", "b nổ")
		if e := p.Error(); !strings.Contains(e, "a nổ") || !strings.Contains(e, "b nổ") || strings.Count(e, "search.nhanhNoThu") < 2 {
			t.Errorf("Error() thiếu giá trị hay stack của một nhánh:\n%s", e)
		}
	})
	t.Run("giá trị gốc là error: errors.As tới được", func(t *testing.T) {
		var m map[string]int
		p, _ := batPanic(func() { songSong(func() { m["x"] = 1 }, func() {}) }).(*panicNhanh)
		var re runtime.Error
		if p == nil || !errors.As(p, &re) {
			t.Errorf("panic = %#v, muốn *panicNhanh mà errors.As ra runtime.Error", p)
		}
	})
	t.Run("Recover của router log được giá trị và stack gốc", func(t *testing.T) {
		var buf bytes.Buffer
		h := middleware.Recover(slog.New(slog.NewJSONHandler(&buf, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			songSong(func() { nhanhNoThu("a nổ") }, func() {})
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search/suggest?q=ab", nil))
		var dong struct{ Error string }
		if err := json.Unmarshal(buf.Bytes(), &dong); err != nil {
			t.Fatalf("log không phải một dòng JSON: %v\n%s", err, buf.String())
		}
		if rec.Code != http.StatusInternalServerError || !strings.Contains(dong.Error, "a nổ") || !strings.Contains(dong.Error, "search.nhanhNoThu") {
			t.Errorf("status %d, error của log = %q; muốn 500 và error có giá trị lẫn stack gốc", rec.Code, dong.Error)
		}
	})
}

// Suggest với client ES THẬT (es.New như binary, MaxRetries 2, timeout mỗi
// lượt 500 ms) trỏ vào httptest (Review Focus (5)): 400, 404, 429, 500 ⇒ 1
// lượt; 502, 503, 504 ⇒ 3 lượt; đứt kết nối ⇒ 3 lượt; chậm quá timeout ⇒ 1
// lượt (ID-018); mọi ca đều là lỗi của Suggest (500), không fallback.
func TestSuggest_ClientESThat_LuotThuVaLoi(t *testing.T) {
	type ca struct {
		ten    string
		phucVu func(w http.ResponseWriter, r *http.Request)
		luot   int32
		status int // *es.ResponseError muốn; 0 = không phải ResponseError
	}
	traStatus := func(code int) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"error":{"type":"x"},"status":` + fmt.Sprint(code) + `}`))
		}
	}
	var cs []ca
	for _, code := range []int{400, 404, 429, 500} {
		cs = append(cs, ca{fmt.Sprint(code), traStatus(code), 1, code})
	}
	for _, code := range []int{502, 503, 504} {
		cs = append(cs, ca{fmt.Sprint(code), traStatus(code), 3, code})
	}
	cs = append(cs,
		ca{"đứt kết nối", func(w http.ResponseWriter, _ *http.Request) {
			c, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = c.Close()
			}
		}, 3, 0},
		ca{"chậm quá timeout", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(700 * time.Millisecond):
			case <-r.Context().Done():
			}
			traStatus(200)(w, r)
		}, 1, 0},
		ca{"200 mà hit thiếu _source", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			_, _ = w.Write([]byte(`{"hits":{"hits":[{"_id":"a"}]}}`))
		}, 1, 0},
	)
	for _, c := range cs {
		t.Run(c.ten, func(t *testing.T) {
			// Chỉ đếm lượt search của client: package khác chạy song song có
			// thể nối nhầm vào cổng tạm này (client "cổng vừa đóng").
			var luot atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/products/_search" {
					luot.Add(1)
				}
				c.phucVu(w, r)
			}))
			defer srv.Close()
			esc, err := es.New(&config.Config{ElasticsearchNode: srv.URL, ElasticsearchMaxRetries: 2, ElasticsearchRequestTimeoutMS: 500})
			if err != nil {
				t.Fatal(err)
			}
			s, g, _ := moiServiceThu(t, esc)
			g.kho[khoaV1] = v1Ba
			got, err := s.Suggest(context.Background(), "so")
			if err == nil || got != nil {
				t.Fatalf("= %s, lỗi nil; muốn lỗi", got)
			}
			if n := luot.Load(); n != c.luot {
				t.Errorf("ES nhận %d lượt, muốn %d", n, c.luot)
			}
			var re *es.ResponseError
			if errors.As(err, &re) != (c.status != 0) || (re != nil && re.Status != c.status) {
				t.Errorf("lỗi = %v, muốn ResponseError %d", err, c.status)
			}
		})
	}
	t.Run("200 hợp lệ", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			_, _ = w.Write([]byte(esHaiHit))
		}))
		defer srv.Close()
		esc, err := es.New(&config.Config{ElasticsearchNode: srv.URL, ElasticsearchMaxRetries: 2, ElasticsearchRequestTimeoutMS: 500})
		if err != nil {
			t.Fatal(err)
		}
		s, _, _ := moiServiceThu(t, esc)
		got, err := s.Suggest(context.Background(), "so")
		var d struct{ Products json.RawMessage }
		if err != nil || json.Unmarshal(got, &d) != nil || string(d.Products) != spHaiHit {
			t.Errorf("= %s (%v)", got, err)
		}
	})
}
