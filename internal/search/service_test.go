package search

// Unit test của service /search so với SearchService.search và
// executeWithFallback của Nest (spec SP1 §13.B "Luồng", "Khi nào chạy FTS",
// "Cache v2", "search_log"; search.service.ts:70-162). Redis là redisGia của
// cache_test.go; ES là esGiaThu (service_suggest_test.go) hoặc client es.New
// thật trỏ vào httptest; breaker là breaker es-search THẬT
// (breaker.CauHinhESSearch); FTS và bộ ghi search_log là bản giả ghi lại lời
// gọi. Response ES và `data` kỳ vọng lấy từ corpus map của Task 2
// (testdata/map-es-search.jsonl: SearchService thật chạy offline).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// ftsGia thay store FTS: ghi DTO nhận được, trả items/err cố định.
type ftsGia struct {
	mu    sync.Mutex
	nhan  []timKiemDTO
	items []itemFTS
	err   error
}

func (f *ftsGia) timFTS(_ context.Context, d timKiemDTO) ([]itemFTS, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nhan = append(f.nhan, d)
	return f.items, f.err
}

func (f *ftsGia) soLuot() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.nhan)
}

// ghiLogGia thay bộ ghi search_log: ghi "q soItem" và ctx của từng lần gọi.
type ghiLogGia struct {
	mu   sync.Mutex
	dong []string
	ctx  []context.Context
}

func (g *ghiLogGia) ghi(ctx context.Context, d timKiemDTO, soItem int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dong = append(g.dong, fmt.Sprintf("%s %d", d.Q, soItem))
	g.ctx = append(g.ctx, ctx)
}

func (g *ghiLogGia) layDong() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.dong...)
}

// moiServiceTimKiem: service trên Redis giả (moiServiceThu: log JSON vào bộ
// đệm, sleeper của cache không ngủ thật), breaker es-search THẬT, FTS f và
// bộ ghi search_log giả.
func moiServiceTimKiem(t *testing.T, e timKiemES, f khoFTS) (*service, *redisGia, *ghiLogGia, *bytes.Buffer) {
	t.Helper()
	s, g, buf := moiServiceThu(t, e)
	s.ngat = breaker.New(breaker.CauHinhESSearch(), s.log, nil)
	s.fts = f
	gl := &ghiLogGia{}
	s.ghiLog = gl
	return s, g, gl, buf
}

// dongMapTheoTen: dòng của corpus map (Task 2) theo tên.
func dongMapTheoTen(t *testing.T, ten string) dongMapES {
	t.Helper()
	for _, d := range docCorpusMapES(t) {
		if d.Ten == ten {
			return d
		}
	}
	t.Fatalf("corpus map không có dòng %q", ten)
	return dongMapES{}
}

// haiDongFTS: hai dòng đầu của testdata/fts-dong.json dạng itemFTS, và `data`
// degraded mà duLieuFTS dựng cho chúng.
func haiDongFTS(t *testing.T) ([]itemFTS, string) {
	t.Helper()
	ds := docDongFTS(t)
	items := []itemFTS{itemTuDong(t, ds[0]), itemTuDong(t, ds[1])}
	data, n, err := duLieuFTS(items)
	if err != nil || n != 2 {
		t.Fatalf("duLieuFTS = %d item (%v)", n, err)
	}
	return items, string(data)
}

var reThoiGianLog = regexp.MustCompile(`^\{"time":"[^"]*",`)

// dongLogTK: các dòng log JSON của buf, bỏ "time", giữ thứ tự attr như slog ghi.
// Bỏ dòng log error kèm stack của breaker khi fn panic.
func dongLogTK(t *testing.T, buf *bytes.Buffer) []string {
	t.Helper()
	var out []string
	for _, d := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if d == "" || strings.Contains(d, `"msg":"breaker: hàm được bọc panic"`) {
			continue
		}
		if !reThoiGianLog.MatchString(d) {
			t.Fatalf("dòng log không phải JSON của slog: %s", d)
		}
		out = append(out, reThoiGianLog.ReplaceAllString(d, "{"))
	}
	return out
}

func soLogTK(t *testing.T, buf *bytes.Buffer, muon ...string) {
	t.Helper()
	if got := dongLogTK(t, buf); strings.Join(got, "\n") != strings.Join(muon, "\n") {
		t.Errorf("log:\n  %s\nmuốn:\n  %s", strings.Join(got, "\n  "), strings.Join(muon, "\n  "))
	}
}

// logDaChay: dòng search.executed.
func logDaChay(q string, n int, backend string, degraded, hit bool) string {
	return fmt.Sprintf(`{"level":"INFO","msg":"search.executed","query":%q,"resultCount":%d,"backend":%q,"degraded":%v,"cacheHit":%v}`,
		q, n, backend, degraded, hit)
}

// logFallback: dòng search.fallback_triggered.
func logFallback(q, loi, lyDo string) string {
	b, _ := json.Marshal(loi)
	return fmt.Sprintf(`{"level":"WARN","msg":"search.fallback_triggered","query":%q,"error":%s,"reason":%q}`, q, b, lyDo)
}

func logKhongItem(q string) string {
	return fmt.Sprintf(`{"level":"INFO","msg":"search.zero_result","query":%q}`, q)
}

// Trượt cache (không mirror): đúng chuỗi lệnh getOrFetch với TTL 60 s và key
// search:v2:result:<khoaCacheTimKiem(d)>, MỘT lượt ES với đúng body của Task
// 2; data trùng `data` của Nest (sau Normalize) và trùng byte đã SET; lần sau
// trúng cache trả CÙNG byte, không gọi ES, log backend cache; search_log ghi
// ở CẢ hai lần (kể cả trúng cache — search.service.ts:121-134).
func TestTimKiem_Truot_ChuoiLenhRoiTrung(t *testing.T) {
	dong := dongMapTheoTen(t, "es-dev-11") // q=seed&sort=price_asc&limit=3
	d := dtoThu(t, strings.TrimPrefix(dong.Path, "/api/v1/search?"))
	e := &esGiaThu{tra: dong.EsRaw}
	f := &ftsGia{}
	s, g, gl, buf := moiServiceTimKiem(t, e, f)

	got, err := s.TimKiem(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := jsjson.Normalize(got); err != nil || string(n) != dong.Data {
		t.Errorf("data (Normalize) = %s\nmuốn data của Nest %s", n, dong.Data)
	}
	khoa := appredis.Keys.SearchV2Result(khoaCacheTimKiem(d))
	soNhatKy(t, g,
		"get "+khoa,
		"set lock:"+khoa+" <uuid> ex 5 nx",
		"set "+khoa+" "+string(got)+" ex 60",
		"eval <lua> 1 lock:"+khoa+" <uuid>",
	)
	body, _ := dungBodyTimKiem(d)
	if e.soLuot() != 1 || e.index[0] != aliasSanPham || string(e.body[0]) != string(body) {
		t.Errorf("ES nhận %d lượt, index %q, body %s", e.soLuot(), e.index, e.body)
	}
	if f.soLuot() != 0 {
		t.Errorf("FTS chạy %d lần khi ES trả 200", f.soLuot())
	}

	g.lenh = nil
	lai, err := s.TimKiem(context.Background(), d)
	if err != nil || string(lai) != string(got) || e.soLuot() != 1 {
		t.Errorf("lần 2 = %s (%v), ES %d lượt; muốn cùng byte, không gọi ES", lai, err, e.soLuot())
	}
	soNhatKy(t, g, "get "+khoa)
	soLogTK(t, buf, logDaChay("seed", 3, "elasticsearch", false, false), logDaChay("seed", 3, "cache", false, true))
	if muon := []string{"seed 3", "seed 3"}; strings.Join(gl.layDong(), "|") != strings.Join(muon, "|") {
		t.Errorf("search_log ghi %q, muốn %q", gl.layDong(), muon)
	}
}

// Key cache là vector của spec §13.B: q=bronze&limit=3 ⇒ <h> =
// 9bea9796bbaf0939920ab201a8bb6402, khoá lock:<key>.
func TestTimKiem_KhoaCacheVectorSpec(t *testing.T) {
	s, g, _, _ := moiServiceTimKiem(t, &esGiaThu{tra: dongMapTheoTen(t, "es-dev-16").EsRaw}, &ftsGia{})
	if _, err := s.TimKiem(context.Background(), dtoThu(t, "q=bronze&limit=3")); err != nil {
		t.Fatal(err)
	}
	if l := g.nhatKy(t); len(l) < 2 || l[0] != "get search:v2:result:9bea9796bbaf0939920ab201a8bb6402" ||
		l[1] != "set lock:search:v2:result:9bea9796bbaf0939920ab201a8bb6402 <uuid> ex 5 nx" {
		t.Errorf("lệnh Redis = %q", l)
	}
}

// Mọi lỗi mà breaker.Do trả ⇒ warn search.fallback_triggered {query, error,
// reason: error} rồi FTS (Review Focus (1); spec §13.B "Khi nào chạy FTS"):
// lỗi ES (HTTP ≥ 400, kết nối), lỗi khi map (response không phải JSON, hits
// vắng, hit null… — MỌI dòng Nest ném của corpus map), ES panic. data là
// shape degraded của FTS, KHÔNG được SET (khongCache) nhưng vẫn GET, lấy và
// nhả khoá như Nest; search_log ghi số item của FTS.
func TestTimKiem_LoiBreaker_ChayFTS(t *testing.T) {
	type ca struct {
		ten string
		e   *esGiaThu
		loi string // error của log
	}
	cs := []ca{
		{"ES 400 (limit=10001, cursor [1])", &esGiaThu{err: &es.ResponseError{Status: 400, Body: []byte(`{"error":{"type":"x"}}`)}},
			`elasticsearch: HTTP 400: {"error":{"type":"x"}}`},
		{"ES lỗi kết nối", &esGiaThu{err: errors.New("dial tcp 127.0.0.1:9: connect: connection refused")},
			"dial tcp 127.0.0.1:9: connect: connection refused"},
		{"ES panic", &esGiaThu{truoc: func() error { panic("es nổ") }}, "panic: es nổ"},
	}
	for _, dm := range docCorpusMapES(t) {
		if dm.Loi != "" {
			cs = append(cs, ca{"map lỗi: " + dm.Ten, &esGiaThu{tra: dm.EsRaw}, ""})
		}
	}
	if len(cs) < 3+15 {
		t.Fatalf("corpus map chỉ có %d dòng lỗi, muốn ≥ 15", len(cs)-3)
	}
	items, muon := haiDongFTS(t)
	for _, c := range cs {
		t.Run(c.ten, func(t *testing.T) {
			f := &ftsGia{items: items}
			s, g, gl, buf := moiServiceTimKiem(t, c.e, f)
			d := dtoThu(t, "q=seed&limit=5")
			got, err := s.TimKiem(context.Background(), d)
			if err != nil || string(got) != muon {
				t.Fatalf("= %s (%v)\nmuốn %s", got, err, muon)
			}
			if f.soLuot() != 1 || moTaDTO(f.nhan[0]) != moTaDTO(d) {
				t.Errorf("FTS nhận %d lượt, muốn 1 với đúng DTO", f.soLuot())
			}
			khoa := appredis.Keys.SearchV2Result(khoaCacheTimKiem(d))
			soNhatKy(t, g, "get "+khoa, "set lock:"+khoa+" <uuid> ex 5 nx", "eval <lua> 1 lock:"+khoa+" <uuid>")
			l := dongLogTK(t, buf)
			if len(l) != 2 || l[1] != logDaChay("seed", 2, "postgres-fts", true, false) {
				t.Fatalf("log = %q", l)
			}
			loi := c.loi
			if loi == "" {
				var w struct{ Error string }
				_ = json.Unmarshal([]byte(l[0]), &w)
				if !strings.Contains(w.Error, "search: không map được response ES: ") {
					t.Errorf("error của log = %q, muốn lỗi errMapES", w.Error)
				}
				loi = w.Error
			}
			if l[0] != logFallback("seed", loi, "error") {
				t.Errorf("log[0] = %s\nmuốn %s", l[0], logFallback("seed", loi, "error"))
			}
			if muon := []string{"seed 2"}; strings.Join(gl.layDong(), "|") != strings.Join(muon, "|") {
				t.Errorf("search_log ghi %q, muốn %q", gl.layDong(), muon)
			}
		})
	}
}

// Breaker mở sau đúng 5 lỗi liên tiếp (volume 5, tỉ lệ 100 % > 50 %): lời
// gọi thứ 5 vẫn nhận lỗi gốc (reason error), cb_state CLOSED → OPEN; từ lời
// gọi thứ 6, Do từ chối KHÔNG gọi ES (reason open, error "Breaker is open")
// và vẫn chạy FTS. Một breaker cho mọi lời gọi của service (Review Focus (1)).
func TestTimKiem_BreakerMo_LyDoOpen(t *testing.T) {
	e := &esGiaThu{err: errors.New("es sập")}
	f := &ftsGia{items: []itemFTS{}}
	s, _, gl, buf := moiServiceTimKiem(t, e, f)
	ctx := mirror.With(context.Background()) // không Redis: chỉ xét breaker
	for i := 1; i <= 7; i++ {
		if _, err := s.TimKiem(ctx, dtoThu(t, "q=seed")); err != nil {
			t.Fatalf("lần %d: %v", i, err)
		}
	}
	if e.soLuot() != 5 || f.soLuot() != 7 {
		t.Errorf("ES %d lượt, FTS %d lượt; muốn 5 và 7", e.soLuot(), f.soLuot())
	}
	var muon []string
	for i := 1; i <= 7; i++ {
		switch {
		case i <= 5:
			muon = append(muon, logFallback("seed", "es sập", "error"))
		default:
			muon = append(muon, logFallback("seed", "Breaker is open", "open"))
		}
		if i == 5 {
			// cb_state ghi trong Do (trước khi Do trả), nên đứng trước fallback.
			muon = append(muon[:len(muon)-1], `{"level":"WARN","msg":"cb_state","name":"es-search","from":"CLOSED","to":"OPEN"}`,
				logFallback("seed", "es sập", "error"))
		}
		muon = append(muon, logKhongItem("seed"), logDaChay("seed", 0, "postgres-fts", true, false))
	}
	soLogTK(t, buf, muon...)
	if len(gl.layDong()) != 0 {
		t.Errorf("mirror mà search_log ghi %q", gl.layDong())
	}
}

// Lỗi map (ES trả 200 mà thân không map được — errMapES) là failure của
// breaker như lỗi ES, vì Do bọc cả phần map như Nest bọc cả
// searchViaElasticsearch: 5 lần map lỗi liên tiếp mở breaker (cb_state CLOSED
// → OPEN ở lần thứ 5, lần đó vẫn nhận lỗi gốc, reason error); lần thứ 6 Do từ
// chối KHÔNG gọi ES (reason open). Hai dạng: JSON hỏng `{a}` và dòng lỗi đầu
// tiên của corpus map (Nest ném).
func TestTimKiem_LoiMap_LaFailureCuaBreaker(t *testing.T) {
	var dongLoi dongMapES
	for _, dm := range docCorpusMapES(t) {
		if dm.Loi != "" {
			dongLoi = dm
			break
		}
	}
	if dongLoi.Loi == "" {
		t.Fatal("corpus map không có dòng lỗi")
	}
	for _, c := range []struct{ ten, tra string }{
		{"JSON hỏng {a}", `{a}`},
		{"dòng lỗi corpus " + dongLoi.Ten, dongLoi.EsRaw},
	} {
		t.Run(c.ten, func(t *testing.T) {
			e := &esGiaThu{tra: c.tra}
			f := &ftsGia{items: []itemFTS{}}
			s, _, _, buf := moiServiceTimKiem(t, e, f)
			ctx := mirror.With(context.Background()) // không Redis: chỉ xét breaker
			for i := 1; i <= 6; i++ {
				if _, err := s.TimKiem(ctx, dtoThu(t, "q=seed")); err != nil {
					t.Fatalf("lần %d: %v", i, err)
				}
			}
			if e.soLuot() != 5 || f.soLuot() != 6 {
				t.Errorf("ES %d lượt, FTS %d lượt; muốn 5 và 6", e.soLuot(), f.soLuot())
			}
			var lyDo, cbState []string
			for _, l := range dongLogTK(t, buf) {
				var w struct{ Msg, Error, Reason, From, To string }
				if err := json.Unmarshal([]byte(l), &w); err != nil {
					t.Fatalf("log %s: %v", l, err)
				}
				switch w.Msg {
				case "search.fallback_triggered":
					lyDo = append(lyDo, w.Reason)
					if (w.Reason == "error" && !strings.HasPrefix(w.Error, "search: không map được response ES: ")) ||
						(w.Reason == "open" && w.Error != "Breaker is open") {
						t.Errorf("fallback thứ %d: reason %q, error %q", len(lyDo), w.Reason, w.Error)
					}
				case "cb_state":
					cbState = append(cbState, fmt.Sprintf("%s→%s sau %d fallback", w.From, w.To, len(lyDo)))
				}
			}
			if muon := []string{"error", "error", "error", "error", "error", "open"}; strings.Join(lyDo, ",") != strings.Join(muon, ",") {
				t.Errorf("reason = %q, muốn %q", lyDo, muon)
			}
			// cb_state ghi trong Do, trước fallback của lần thứ 5.
			if muon := []string{"CLOSED→OPEN sau 4 fallback"}; strings.Join(cbState, "|") != strings.Join(muon, "|") {
				t.Errorf("cb_state = %q, muốn %q", cbState, muon)
			}
		})
	}
}

// Hết 1500 ms (đồng hồ giả của synctest, ES giả treo tới khi ctx bị huỷ):
// Do trả lỗi hết giờ ĐÚNG lúc 1500 ms, ctx của lời gọi ES bị huỷ ĐÚNG lúc đó
// (ID-017), reason timeout, error "Timed out after 1500ms", rồi FTS; kết quả
// degraded không SET (Review Focus (1)).
func TestTimKiem_HetGio_LyDoTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		batDau := time.Now()
		esTreo := esTreoThu{huyLuc: make(chan time.Duration, 1), batDau: batDau}
		f := &ftsGia{items: []itemFTS{}}
		s, g, gl, buf := moiServiceTimKiem(t, &esTreo, f)
		d := dtoThu(t, "q=seed")
		got, err := s.TimKiem(context.Background(), d)
		troi := time.Since(batDau)
		if err != nil || !strings.Contains(string(got), `"degraded":true`) {
			t.Fatalf("= %s (%v)", got, err)
		}
		huyLuc := <-esTreo.huyLuc // fn ghi sau khi Do đã trả: chờ nó
		if troi != 1500*time.Millisecond || huyLuc != 1500*time.Millisecond || esTreo.luot.Load() != 1 {
			t.Errorf("trả lúc %v, ctx ES huỷ lúc %v, %d lượt ES; muốn 1500ms, 1500ms, 1", troi, huyLuc, esTreo.luot.Load())
		}
		khoa := appredis.Keys.SearchV2Result(khoaCacheTimKiem(d))
		soNhatKy(t, g, "get "+khoa, "set lock:"+khoa+" <uuid> ex 5 nx", "eval <lua> 1 lock:"+khoa+" <uuid>")
		soLogTK(t, buf, logFallback("seed", "Timed out after 1500ms", "timeout"), logKhongItem("seed"),
			logDaChay("seed", 0, "postgres-fts", true, false))
		if muon := []string{"seed 0"}; strings.Join(gl.layDong(), "|") != strings.Join(muon, "|") {
			t.Errorf("search_log ghi %q, muốn %q", gl.layDong(), muon)
		}
	})
}

// esTreoThu: ES giả treo tới khi ctx của lời gọi bị huỷ, gửi lúc huỷ (tính
// từ batDau) vào huyLuc rồi trả ctx.Err().
type esTreoThu struct {
	huyLuc chan time.Duration
	batDau time.Time
	luot   atomic.Int32
}

func (e *esTreoThu) Search(ctx context.Context, _ string, _ []byte) ([]byte, error) {
	e.luot.Add(1)
	<-ctx.Done()
	e.huyLuc <- time.Since(e.batDau)
	return nil, ctx.Err()
}

// FTS cũng lỗi (22P02, DB sập…) ⇒ lỗi (500): không log search.executed,
// không ghi search_log, không SET; khoá vẫn nhả (finally).
func TestTimKiem_FTSLoi_TraLoi(t *testing.T) {
	loiFTS := errors.New(`FTS: ERROR: invalid input syntax for type uuid: "abc" (SQLSTATE 22P02)`)
	for _, laMirror := range []bool{false, true} {
		t.Run(fmt.Sprintf("mirror=%v", laMirror), func(t *testing.T) {
			s, g, gl, buf := moiServiceTimKiem(t, &esGiaThu{err: errors.New("es sập")}, &ftsGia{err: loiFTS})
			ctx := context.Background()
			if laMirror {
				ctx = mirror.With(ctx)
			}
			d := dtoThu(t, "q=seed&shopId=abc")
			got, err := s.TimKiem(ctx, d)
			if !errors.Is(err, loiFTS) || got != nil {
				t.Fatalf("= %s (%v), muốn lỗi của FTS", got, err)
			}
			soLogTK(t, buf, logFallback("seed", "es sập", "error"))
			if len(gl.layDong()) != 0 {
				t.Errorf("search_log ghi %q khi 500", gl.layDong())
			}
			if laMirror {
				soNhatKy(t, g)
				return
			}
			khoa := appredis.Keys.SearchV2Result(khoaCacheTimKiem(d))
			soNhatKy(t, g, "get "+khoa, "set lock:"+khoa+" <uuid> ex 5 nx", "eval <lua> 1 lock:"+khoa+" <uuid>")
		})
	}
}

// Mirror (S4, S51, S2): KHÔNG lệnh Redis nào (không GET, SET, khoá), KHÔNG
// ghi search_log; vẫn gọi breaker + ES (và FTS khi ES lỗi) ở MỌI request;
// log search.executed với cacheHit false (Review Focus (5)).
func TestTimKiem_Mirror_KhongCacheKhongGhi(t *testing.T) {
	dong := dongMapTheoTen(t, "es-dev-11")
	d := dtoThu(t, strings.TrimPrefix(dong.Path, "/api/v1/search?"))
	items, dataFTS := haiDongFTS(t)
	t.Run("ES trả 200", func(t *testing.T) {
		e := &esGiaThu{tra: dong.EsRaw}
		s, g, gl, buf := moiServiceTimKiem(t, e, &ftsGia{})
		for range 2 {
			got, err := s.TimKiem(mirror.With(context.Background()), d)
			if n, _ := jsjson.Normalize(got); err != nil || string(n) != dong.Data {
				t.Fatalf("= %s (%v)", got, err)
			}
		}
		soNhatKy(t, g)
		if e.soLuot() != 2 || len(gl.layDong()) != 0 {
			t.Errorf("ES %d lượt, search_log %q; muốn 2 lượt, không ghi", e.soLuot(), gl.layDong())
		}
		soLogTK(t, buf, logDaChay("seed", 3, "elasticsearch", false, false), logDaChay("seed", 3, "elasticsearch", false, false))
	})
	t.Run("ES lỗi ⇒ FTS", func(t *testing.T) {
		s, g, gl, buf := moiServiceTimKiem(t, &esGiaThu{err: errors.New("es sập")}, &ftsGia{items: items})
		got, err := s.TimKiem(mirror.With(context.Background()), d)
		if err != nil || string(got) != dataFTS {
			t.Fatalf("= %s (%v)", got, err)
		}
		soNhatKy(t, g)
		if len(gl.layDong()) != 0 {
			t.Errorf("search_log ghi %q", gl.layDong())
		}
		soLogTK(t, buf, logFallback("seed", "es sập", "error"), logDaChay("seed", 2, "postgres-fts", true, false))
	})
}

// 0 item ⇒ log search.zero_result {query} TRƯỚC search.executed; search_log
// vẫn ghi với result_count 0 — cả khi ES trả 0 hit lẫn emptyResult của FTS
// (q chỉ có dấu câu, FTS không chạy SQL).
func TestTimKiem_KhongItem_LogZeroResult(t *testing.T) {
	t.Run("ES 0 hit", func(t *testing.T) {
		s, _, gl, buf := moiServiceTimKiem(t, &esGiaThu{tra: dongMapTheoTen(t, "es-dev-16").EsRaw}, &ftsGia{})
		if _, err := s.TimKiem(context.Background(), dtoThu(t, "q=zzzzqqq")); err != nil {
			t.Fatal(err)
		}
		soLogTK(t, buf, logKhongItem("zzzzqqq"), logDaChay("zzzzqqq", 0, "elasticsearch", false, false))
		if muon := "zzzzqqq 0"; strings.Join(gl.layDong(), "|") != muon {
			t.Errorf("search_log ghi %q, muốn %q", gl.layDong(), muon)
		}
	})
	t.Run("FTS emptyResult", func(t *testing.T) {
		s, _, gl, buf := moiServiceTimKiem(t, &esGiaThu{err: errors.New("es sập")}, &storeFTS{nguon: nguonDem{lan: new(int)}})
		got, err := s.TimKiem(context.Background(), dtoThu(t, "q=..."))
		muon := `{"items":[],"totalEstimate":0,"nextCursor":null,"facets":null,"didYouMean":null,"degraded":true,` +
			`"degradedReason":"search_engine_unavailable","backend":"postgres-fts"}`
		if err != nil || string(got) != muon {
			t.Fatalf("= %s (%v)\nmuốn %s", got, err, muon)
		}
		soLogTK(t, buf, logFallback("...", "es sập", "error"), logKhongItem("..."), logDaChay("...", 0, "postgres-fts", true, false))
		if muon := "... 0"; strings.Join(gl.layDong(), "|") != muon {
			t.Errorf("search_log ghi %q, muốn %q", gl.layDong(), muon)
		}
	})
}

// Giá trị cache không dùng được: JSON hỏng (như Nest) hay sai shape (ID-019)
// ⇒ cảnh báo `Corrupt cache value at <key>, treating as miss` rồi tính lại
// và SET đè; JSON null ⇒ lỗi errKetQuaNull (Nest 500 vì `result.degraded`;
// NB-027), không gọi ES, không log search.executed, không ghi search_log.
func TestTimKiem_GiaTriCache(t *testing.T) {
	dong := dongMapTheoTen(t, "es-dev-16")
	d := dtoThu(t, "q=zzzzqqq")
	khoa := appredis.Keys.SearchV2Result(khoaCacheTimKiem(d))
	for _, ca := range []struct {
		ten, gt string
		tinhLai bool
	}{
		{"JSON hỏng", `{"items":`, true},
		{"object thiếu items (ID-019)", `{}`, true},
		{"items không phải mảng (ID-019)", `{"items":{}}`, true},
		{"mảng (ID-019)", `[]`, true},
		{"chuỗi (ID-019)", `"x"`, true},
		{"null (NB-027)", `null`, false},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			e := &esGiaThu{tra: dong.EsRaw}
			s, g, gl, buf := moiServiceTimKiem(t, e, &ftsGia{})
			g.kho[khoa] = ca.gt
			got, err := s.TimKiem(context.Background(), d)
			if !ca.tinhLai {
				if !errors.Is(err, errKetQuaNull) || got != nil || e.soLuot() != 0 || len(gl.layDong()) != 0 {
					t.Errorf("= %s (%v), ES %d, search_log %q; muốn errKetQuaNull, không ES, không ghi", got, err, e.soLuot(), gl.layDong())
				}
				soLogTK(t, buf)
				return
			}
			if err != nil || e.soLuot() != 1 || g.kho[khoa] != string(got) {
				t.Errorf("= %s (%v), ES %d, cache %q; muốn tính lại và SET đè", got, err, e.soLuot(), g.kho[khoa])
			}
			if w := canhBao(t, buf); len(w) != 1 || w[0] != "Corrupt cache value at "+khoa+", treating as miss" {
				t.Errorf("cảnh báo = %q", w)
			}
		})
	}
	t.Run("trúng cache: số item và degraded đọc từ byte đã lưu", func(t *testing.T) {
		s, _, gl, buf := moiServiceTimKiem(t, &esGiaThu{}, &ftsGia{})
		s.rdb.Set(context.Background(), khoa, `{"items":[{},{}],"degraded":1}`, 0)
		got, err := s.TimKiem(context.Background(), d)
		if err != nil || string(got) != `{"items":[{},{}],"degraded":1}` {
			t.Fatalf("= %s (%v)", got, err)
		}
		soLogTK(t, buf, logDaChay("zzzzqqq", 2, "cache", true, true))
		if muon := "zzzzqqq 2"; strings.Join(gl.layDong(), "|") != muon {
			t.Errorf("search_log ghi %q, muốn %q", gl.layDong(), muon)
		}
	})
}

// Lỗi Redis ở GET, SET khoá hay SET giá trị ⇒ lỗi (500), không ghi
// search_log, không log search.executed; ES chỉ được gọi khi lỗi xảy ra sau
// bước khoá.
func TestTimKiem_LoiRedis(t *testing.T) {
	dong := dongMapTheoTen(t, "es-dev-16")
	loiRedis := errors.New("READONLY You can't write against a read only replica.")
	for _, ca := range []struct {
		ten    string
		lenh   int // lệnh thứ mấy (từ 0) lỗi
		luotES int
	}{
		{"GET", 0, 0},
		{"SET khoá", 1, 0},
		{"SET giá trị", 2, 1},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			e := &esGiaThu{tra: dong.EsRaw}
			s, g, gl, buf := moiServiceTimKiem(t, e, &ftsGia{})
			g.loi = func(i int, _ []string) error {
				if i == ca.lenh {
					return loiRedis
				}
				return nil
			}
			got, err := s.TimKiem(context.Background(), dtoThu(t, "q=zzzzqqq"))
			if !errors.Is(err, loiRedis) || got != nil || e.soLuot() != ca.luotES || len(gl.layDong()) != 0 {
				t.Errorf("= %s (%v), ES %d lượt, search_log %q; muốn lỗi Redis, %d lượt, không ghi",
					got, err, e.soLuot(), gl.layDong(), ca.luotES)
			}
			soLogTK(t, buf)
		})
	}
}

// Client ES THẬT (es.New như binary: MaxRetries 2, timeout mỗi lượt 3000 ms)
// trỏ vào httptest, breaker es-search thật (spec §13.B "Khi nào chạy FTS";
// Review Focus (1)): 4xx và 500 ⇒ 1 lượt, 502/503/504 ⇒ 3 lượt, từ chối kết
// nối ⇒ FTS; ES treo ⇒ breaker hết giờ ở 1500 ms và huỷ lời gọi ES: ES thấy
// kết nối đóng ngay (không đợi timeout 3000 ms mỗi lượt của client) và chỉ
// nhận ĐÚNG 1 lượt (không thử lại — ID-017; Nest để lượt chạy tiếp và client
// thử lại); 200 hợp lệ ⇒ data của ES.
func TestTimKiem_ClientESThat(t *testing.T) {
	dong := dongMapTheoTen(t, "es-dev-11")
	d := dtoThu(t, strings.TrimPrefix(dong.Path, "/api/v1/search?"))
	traStatus := func(code int, body string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = w.Write([]byte(body))
		}
	}
	type ca struct {
		ten     string
		phucVu  func(http.ResponseWriter, *http.Request)
		luot    int32
		lyDo    string // "" ⇒ ES thành công
		minTroi time.Duration
		daHuy   chan struct{} // khác nil: ES báo khi thấy lời gọi bị huỷ
	}
	daHuy := make(chan struct{}, 3)
	var cs []ca
	for _, code := range []int{400, 404, 429, 500} {
		cs = append(cs, ca{ten: fmt.Sprint(code), phucVu: traStatus(code, `{"error":{"type":"x"},"status":`+fmt.Sprint(code)+`}`), luot: 1, lyDo: "error"})
	}
	for _, code := range []int{502, 503, 504} {
		cs = append(cs, ca{ten: fmt.Sprint(code), phucVu: traStatus(code, `{}`), luot: 3, lyDo: "error"})
	}
	cs = append(cs,
		ca{ten: "200 không phải JSON (lỗi map)", phucVu: traStatus(200, `{a}`), luot: 1, lyDo: "error"},
		ca{ten: "ES treo ⇒ hết giờ 1500 ms, huỷ lời gọi, 1 lượt", phucVu: func(w http.ResponseWriter, r *http.Request) {
			// Đọc hết thân để server thấy client đóng kết nối (r.Context()
			// chỉ bị huỷ khi server đọc nền được kết nối).
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
				daHuy <- struct{}{}
			case <-time.After(10 * time.Second):
			}
		}, luot: 1, lyDo: "timeout", minTroi: 1500 * time.Millisecond, daHuy: daHuy},
		ca{ten: "200 hợp lệ", phucVu: traStatus(200, dong.EsRaw), luot: 1},
	)
	items, dataFTS := haiDongFTS(t)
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
			esc, err := es.New(&config.Config{ElasticsearchNode: srv.URL, ElasticsearchMaxRetries: 2, ElasticsearchRequestTimeoutMS: 3000})
			if err != nil {
				t.Fatal(err)
			}
			s, _, _, buf := moiServiceTimKiem(t, esc, &ftsGia{items: items})
			batDau := time.Now()
			got, err := s.TimKiem(context.Background(), d)
			troi := time.Since(batDau)
			if err != nil {
				t.Fatal(err)
			}
			if n := luot.Load(); n != c.luot {
				t.Errorf("ES nhận %d lượt, muốn %d", n, c.luot)
			}
			if c.lyDo == "" {
				if n, _ := jsjson.Normalize(got); string(n) != dong.Data {
					t.Errorf("data = %s\nmuốn %s", n, dong.Data)
				}
				return
			}
			if string(got) != dataFTS {
				t.Errorf("data = %s\nmuốn FTS %s", got, dataFTS)
			}
			var w struct{ Msg, Reason string }
			if l := dongLogTK(t, buf); len(l) == 0 || json.Unmarshal([]byte(l[0]), &w) != nil || w.Msg != "search.fallback_triggered" || w.Reason != c.lyDo {
				t.Errorf("log = %q, muốn fallback reason %s", l, c.lyDo)
			}
			if troi < c.minTroi || (c.minTroi > 0 && troi > c.minTroi+time.Second) {
				t.Errorf("thời gian = %v, muốn khoảng %v", troi, c.minTroi)
			}
			if c.daHuy != nil {
				select {
				case <-c.daHuy:
				case <-time.After(time.Second):
					t.Error("ES chưa thấy lời gọi bị huỷ 1 s sau khi breaker hết giờ (ID-017)")
				}
				if n := luot.Load(); n != 1 {
					t.Errorf("sau khi huỷ, ES nhận %d lượt, muốn 1", n)
				}
			}
		})
	}
	t.Run("từ chối kết nối (127.0.0.1:9) ⇒ FTS", func(t *testing.T) {
		esc, err := es.New(&config.Config{ElasticsearchNode: "http://127.0.0.1:9", ElasticsearchMaxRetries: 2, ElasticsearchRequestTimeoutMS: 3000})
		if err != nil {
			t.Fatal(err)
		}
		s, _, _, _ := moiServiceTimKiem(t, esc, &ftsGia{items: items})
		if got, err := s.TimKiem(context.Background(), d); err != nil || string(got) != dataFTS {
			t.Errorf("= %s (%v), muốn FTS", got, err)
		}
	})
}

// Service ghi search_log bằng ctx của chính nó (handler đã bọc
// context.WithoutCancel, S53) và đúng một lần mỗi response 200.
func TestTimKiem_GhiLogBangCtxCuaService(t *testing.T) {
	type khoaCtx struct{}
	s, _, gl, _ := moiServiceTimKiem(t, &esGiaThu{tra: dongMapTheoTen(t, "es-dev-16").EsRaw}, &ftsGia{})
	ctx := context.WithValue(context.Background(), khoaCtx{}, "correlation")
	if _, err := s.TimKiem(ctx, dtoThu(t, "q=zzzzqqq")); err != nil {
		t.Fatal(err)
	}
	if len(gl.ctx) != 1 || gl.ctx[0].Value(khoaCtx{}) != "correlation" {
		t.Errorf("search_log nhận %d ctx, muốn 1 ctx mang giá trị của request", len(gl.ctx))
	}
}
