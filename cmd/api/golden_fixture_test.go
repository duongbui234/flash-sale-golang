// cmd/api/golden_fixture_test.go
//
// Golden kèm fixture (spec SP1 §10.1): route đọc DB chỉ so được với golden
// NestJS khi Go đọc ĐÚNG dữ liệu lúc chụp. capture-golden.sh dump data các
// bảng trong `fixture` của mục requests.yaml CÙNG LƯỢT chụp, vào
// test/golden/fixtures/<sha256 rút gọn>.sql, và ghi id → file vào
// test/golden/fixtures/chi-muc.yaml (spec SP1 §12.5). Test ở đây dựng DB trắng
// từ db/schema.sql + fixture đó — MỘT DB cho mỗi file fixture, dùng chung cho
// mọi golden trỏ tới file đó, ở chế độ chỉ đọc — dựng router THẬT
// (buildRouter) với pool và Redis thật, replay đúng request đã chụp qua một
// server thật (httptest.NewServer — net/http bỏ thân của HEAD như server
// thật), rồi so:
//   - status + body bằng CHÍNH proxy.JSONDiffer mà shadowproxy dùng (có cấu
//     trúc, lá tuyệt đối, số so theo literal) — "khớp" ở đây và "match" trong
//     phiên shadow là một định nghĩa;
//   - header hai chiều trừ volatile (soSanhHeaderGolden, router_test.go).
//
// Chốt máy (chạy cả ở -short): mọi rule mode shadow/go trong routes.yaml phải
// có ít nhất một golden kèm fixture mà request của nó khớp rule đó theo
// proxy.Table.Match (TestGoldenFixture_MoiRuleShadowGoCoGolden) — đưa route
// sang shadow/go mà chưa chụp golden là đỏ.
//
// Golden có `auth` (spec SP1 §11.6): token thật KHÔNG nằm trong golden. Replay
// tự ký một access token bằng JWT_SECRET của môi trường test và SET tạm
// session:<sid> trong Redis (taoPhienGolden, test/testauth), rồi dọn key phiên
// và key rate limit. Chốt mở rộng (chạy cả ở -short): golden kèm fixture trỏ
// vào route ngoài publicRoutes, status ngoài {400, 401}, bắt buộc khai `auth`
// (TestGoldenFixture_RouteCanTokenPhaiKhaiAuth).
//
// Golden probe authn-blocklist (spec SP2 §11.1, test/golden/authnprobe.go):
// `auth` là trạng thái phiên — golden-blocklist (phiên + blocklist:sid),
// golden-phien-rong (session:<sid> = ""). Replay ghi đúng trạng thái đó bằng
// taoPhienGolden, trên DB Redis RIÊNG của replay (dbRedisGoldenSearch, qua
// testredis.DB15: khoá file DB 15, FLUSHDB đầu và cuối golden): router của
// golden đó dùng client DB ấy, nên không key nào lên DB của NestJS.
//
// Golden search (spec SP1 §13.2, S34): golden có `es`, và golden của route
// search không special dù không kèm fixture (golden.Request.ReplayOCmdAPI),
// cũng được replay ở đây — golden không fixture trên DB trắng (chỉ
// db/schema.sql). Client ES và Redis của router dựng theo `es`/`redis` của
// golden (chuanBiGoldenSearch, golden_search_test.go). Chốt -short: thư mục
// test/golden/es khớp các mục `es: vcr` (golden.KiemThuMucES). Golden special
// tb-het (429 TokenBucket, spec SP1 §13.A2) là special DUY NHẤT được replay ở
// đây: bucket của X-Forwarded-For trong golden được làm cạn trước request
// (lamCanBucketTbHet), và cặp 429 được so thân (soCapGolden).
//
// test/contract bỏ qua các golden này TƯỜNG MINH (golden_replay_test.go):
// GO_UPSTREAM đang chạy đọc DB dev, ES dev và Redis dev, không phải fixture,
// VCR hay trạng thái Redis lúc chụp.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/replaydiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// lechCoChuY: golden replay ở đây (goldenReplay: có fixture, có es, hay golden
// search không special) mà Go CỐ Ý trả khác NestJS (sai khác đã đăng ký ở
// docs/intentional-diffs.md). Test không bỏ qua chúng: nó khoá (1) golden
// vẫn đúng status (và msg, khi khai) Nest đã ghi ở đây — Nest đổi hành vi thì
// đỏ để xem lại — và (2) Go trả ĐÚNG như golden `giong` (status, body, header).
var lechCoChuY = map[string]struct {
	ma         string // mã trong docs/intentional-diffs.md
	nestStatus int    // status golden NestJS phải có
	nestMsg    string // msg golden NestJS phải có ("" ⇒ không so)
	giong      string // golden mà response Go phải khớp
}{
	"categories-tree-if-none-match": {ma: "ID-001", nestStatus: http.StatusNotModified, giong: "categories-tree"},
	"search-suggest-if-none-match":  {ma: "ID-001", nestStatus: http.StatusNotModified, giong: "search-suggest-zzqx"},
	"search-popular-if-none-match":  {ma: "ID-001", nestStatus: http.StatusNotModified, giong: "search-popular-rong"},
	"search-tk-if-none-match":       {ma: "ID-001", nestStatus: http.StatusNotModified, giong: "search-tk-zzqx"},
	// ID-023 (hợp đồng 2b §2 Task 9): Nest parse thân urlencoded `email[]=a`
	// thành {email: ['a']} ⇒ 400 "Email không hợp lệ"; Go không parse urlencoded
	// (thân Undefined ⇒ {}) ⇒ 400 "Email không được để trống" như thân {}.
	"auth-login-urlencoded": {ma: "ID-023", nestStatus: http.StatusBadRequest, nestMsg: "Email không hợp lệ",
		giong: "auth-login-than-object-rong"},
	"auth-register-urlencoded": {ma: "ID-023", nestStatus: http.StatusBadRequest, nestMsg: "Email không hợp lệ",
		giong: "auth-register-than-object-rong"},
}

// goldenCoFixture: id các golden có request.fixture, đã sắp xếp.
func goldenCoFixture(t *testing.T) []string {
	t.Helper()
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(rec.Request.Fixture) > 0 {
			out = append(out, id)
		}
	}
	return out
}

// goldenReplay: id các golden replay ở đây (golden.Request.ReplayOCmdAPI: có
// fixture, có es, hoặc golden search không special), đã sắp xếp.
func goldenReplay(t *testing.T) []string {
	t.Helper()
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Request.ReplayOCmdAPI() {
			out = append(out, id)
		}
	}
	return out
}

// headerDoEtagFrom là các header mà capture-golden.sh TỰ sinh từ `etagFrom`
// (ETag của mục chụp trước trong cùng lượt) và ghi vào request của golden.
// requests.yaml không khai chúng, nên phép so hai nguồn phải bỏ qua.
var headerDoEtagFrom = []string{"If-None-Match"}

// Chạy cả ở -short (chỉ đọc file): requests.yaml, golden và fixture phải khớp
// nhau theo cả hai chiều, và lechCoChuY không được mục. Nhờ vậy xoá một golden
// kèm fixture (hay quên chụp một mục mới) là đỏ, thay vì replay bên dưới lặng
// lẽ bớt đi một ca.
//
// M10: mọi mục của requests.yaml có golden còn phải khớp CẢ auth, method,
// path (mục cursorFrom: path đã thay {cursor} bằng nextCursor của golden
// nguồn), cursorFrom và headers (trừ header do etagFrom sinh) — không chỉ
// fixture. Replay đọc request từ golden JSON, nên hai nguồn lệch nhau vẫn
// xanh: lỡ xoá `auth:` khỏi requests.yaml thì lượt chụp sau gửi request KHÔNG
// token, golden 200 bị ghi đè bằng 401, và chốt RouteCanTokenPhaiKhaiAuth (miễn
// 401) lẫn replay (Go cũng 401) đều không thấy gì. Ca 200 mất trong im lặng.
func TestGoldenFixture_KhopRequestsYAMLVaFile(t *testing.T) {
	reqs, err := golden.YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	khai := map[string][]string{}
	for _, r := range reqs {
		if len(r.Fixture) > 0 {
			khai[r.ID] = r.Fixture
		}
	}
	coFixture := goldenCoFixture(t)

	for _, r := range reqs {
		rec, err := golden.Load(r.ID)
		if err != nil {
			if r.ReplayOCmdAPI() {
				t.Errorf("requests.yaml khai %q (fixture %v, es %q) nhưng chưa có golden (%v) — chạy scripts/capture-golden.sh",
					r.ID, r.Fixture, r.ES, err)
			}
			continue
		}
		g := rec.Request
		if !slices.Equal(g.Fixture, r.Fixture) {
			t.Errorf("golden %q ghi fixture %v, requests.yaml khai %v — chụp lại", r.ID, g.Fixture, r.Fixture)
		}
		// Mục có cursorFrom (spec SP1 §12.5): golden ghi path ĐÃ GỬI, tức path
		// của requests.yaml với {cursor} thay bằng nextCursor của golden nguồn.
		pathGui, err := golden.PathDaGui(r)
		if err != nil {
			t.Errorf("golden %q: %v — chụp lại cả mục nguồn", r.ID, err)
			continue
		}
		for _, c := range []struct{ ten, cuaGolden, cuaYAML string }{
			{"auth", g.Auth, r.Auth},
			{"method", g.Method, r.Method},
			{"path", g.Path, pathGui},
			{"cursorFrom", g.CursorFrom, r.CursorFrom},
			{"es", g.ES, r.ES},
			{"probe", g.Probe, r.Probe},
			{"body", g.Body, r.Body},
			{"bodyB64", g.BodyB64, r.BodyB64},
		} {
			if c.cuaGolden != c.cuaYAML {
				t.Errorf("golden %q ghi %s %q, requests.yaml khai %q — chụp lại", r.ID, c.ten, c.cuaGolden, c.cuaYAML)
			}
		}
		// bodyLap (hợp đồng 2a Task 10): replay dựng thân từ golden, nên mẫu và số
		// lần lặp của golden phải là của requests.yaml.
		if (g.BodyLap == nil) != (r.BodyLap == nil) || (g.BodyLap != nil && *g.BodyLap != *r.BodyLap) {
			t.Errorf("golden %q ghi bodyLap %+v, requests.yaml khai %+v — chụp lại", r.ID, g.BodyLap, r.BodyLap)
		}
		hGolden := maps.Clone(g.Headers)
		for _, h := range headerDoEtagFrom {
			delete(hGolden, h)
		}
		// maps.Equal coi nil và map rỗng là bằng nhau — đúng ý ở đây.
		if !maps.Equal(hGolden, r.Headers) {
			t.Errorf("golden %q ghi headers %v (đã bỏ %v), requests.yaml khai %v — chụp lại",
				r.ID, hGolden, headerDoEtagFrom, r.Headers)
		}
		// `redis` (spec SP1 §13.2): mục khai redis, và mọi mục probe, thì golden
		// ghi đúng giá trị khai (capture đòi giá trị thật trùng; app offline nạp
		// đúng giá trị đó). Mục Nest sống không khai thì golden ghi giá trị capture
		// đọc được lúc chụp — luật key ở golden.kiemTruongSearch.
		if (len(r.Redis) > 0 || r.Probe != "") && !maps.Equal(g.Redis, r.Redis) {
			t.Errorf("golden %q ghi redis %v, requests.yaml khai %v — chụp lại", r.ID, g.Redis, r.Redis)
		}
	}
	for _, id := range coFixture {
		if _, co := khai[id]; !co {
			t.Errorf("golden %q kèm fixture nhưng requests.yaml không khai mục đó kèm fixture", id)
		}
		if _, err := golden.FixtureSQL(id); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
	}

	// Thư mục fixture (spec SP1 §12.5): file theo hash nội dung, chỉ mục
	// chi-muc.yaml khớp tập golden kèm fixture, không file mồ côi. Luật nằm ở
	// golden.KiemThuMucFixture (test/golden cũng chạy nó); gọi lại ở đây để
	// test này vẫn nói trọn "requests.yaml, golden và fixture khớp nhau".
	for _, v := range golden.KiemThuMucFixture(golden.FixturesDir(), coFixture) {
		t.Error(v)
	}
	// Thư mục VCR (spec SP1 §13.2): mục `es: vcr` có es/<id>.json với path
	// trùng path đã gửi, không file mồ côi.
	for _, v := range golden.KiemThuMucES(golden.ESDir(), reqs, golden.PathDaGui) {
		t.Error(v)
	}

	// lechCoChuY chỉ có tác dụng với golden replay ở đây: kèm fixture, có es,
	// hoặc golden search (golden.Request.ReplayOCmdAPI) — If-None-Match của
	// suggest không kèm fixture.
	replay := goldenReplay(t)
	for id, l := range lechCoChuY {
		for _, can := range []string{id, l.giong} {
			if !slices.Contains(replay, can) {
				t.Errorf("lechCoChuY[%q] (%s) trỏ tới golden %q không có (hoặc không replay ở đây)", id, l.ma, can)
			}
		}
	}
}

// Chốt máy, chạy cả ở -short (chỉ đọc file): MỌI rule mode shadow/go trong
// routes.yaml phải có ít nhất một golden kèm fixture mà request của nó khớp
// rule đó. Không có thì route đó nhận traffic thật (go) hay bị so trong phiên
// shadow mà CI chưa từng so Go với NestJS trên đúng dữ liệu lúc chụp —
// TestGoldenFixture_ReplayRouterThat chỉ replay những gì có golden. Từ lát 1d
// (spec SP1 §13.2), `es` cũng là nguồn dữ liệu: suggest không đọc bảng PG nào,
// golden `es` của nó replay trên DB trắng, nên "kèm fixture" ở đây là mọi golden
// mà golden.Request.ReplayOCmdAPI nhận. Từ SP3 (lát 3a), golden offline của
// test/golden/offline cũng tính: TestGoldenOffline_ReplayRouterThat replay
// chúng qua router Go trên database seed của module.
func TestGoldenFixture_MoiRuleShadowGoCoGolden(t *testing.T) {
	tbl, err := proxy.LoadRoutes(routesYAML)
	if err != nil {
		t.Fatalf("nạp %s: %v", routesYAML, err)
	}
	var reqs []golden.Request
	for _, id := range goldenReplay(t) {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		reqs = append(reqs, rec.Request)
	}
	// Golden offline của route ghi SP3 (test/golden/offline, replay qua router
	// Go bởi TestGoldenOffline_ReplayRouterThat — spec SP3 §7.1) cũng phủ rule.
	offs, err := golden.DocGoldenOffline(golden.OfflineDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range offs {
		reqs = append(reqs, golden.Request{ID: g.ID, Method: g.Muc.Method, Path: g.Muc.Path})
	}
	// Lát theo quy trình nhanh (3c–3g, spec 2026-12-12-sp3-quy-trinh-nhanh.md
	// dòng 15) không chụp golden JSON từng mục: bằng chứng là corpus
	// replaydiff <module>.muc.jsonl, so trực tiếp với Nest thật mỗi lần chạy
	// TestReplaydiff_<lát> (RUN_REPLAYDIFF=1). Corpus đó cũng phủ rule.
	for _, m := range corpusReplaydiffPhuRule {
		ds, err := replaydiff.DocMuc(filepath.Join(golden.OfflineDir(), m+".muc.jsonl"))
		if err != nil {
			t.Fatalf("corpus replaydiff %s: %v", m, err)
		}
		if len(ds) == 0 {
			t.Fatalf("corpus replaydiff %s rỗng", m)
		}
		for _, d := range ds {
			for _, b := range d.Buoc {
				reqs = append(reqs, golden.Request{ID: d.Ten, Method: b.Method, Path: b.Path})
			}
		}
	}
	for rule := range ruleSoCachKhac {
		method, path, _ := strings.Cut(rule, " ")
		reqs = append(reqs, golden.Request{ID: "so cách khác", Method: method, Path: path})
	}
	n := 0
	for _, r := range tbl.Rules() {
		if r.Mode != proxy.ModeNest {
			n++
		}
	}
	t.Logf("%s: %d rule shadow/go được đối chiếu với %d golden replay (goldenReplay)", routesYAML, n, len(reqs))

	for _, v := range ruleThieuGoldenFixture(tbl, reqs) {
		t.Error(v)
	}
}

// corpusReplaydiffPhuRule là module có corpus test/golden/offline/<m>.muc.jsonl
// được tính là bằng chứng phủ rule thay cho golden JSON (lát 3c–3g):
// shop 3c, product-image 3d.1, upload 3d.2, product 3e, voucher 3f, review 3g,
// cart SP4b lát 1, trading SP4b lát 2, tien SP4b lát 3, don SP4b lát 4, hoan SP4b lát 5,
// flash-doc SP5 lát 1, flash-quantri SP5 lát 3, flash-mua SP5 lát 4,
// pv-quantri và search-quantri SP6 lát 1, thong-bao SP6 lát 2.
var corpusReplaydiffPhuRule = []string{"shop", "product-image", "upload", "product", "voucher", "review", "cart", "trading", "tien", "don", "hoan", "flash-doc", "flash-quantri", "flash-mua", "pv-quantri", "search-quantri", "thong-bao"}

// ruleSoCachKhac là các route không so theo cặp request (spec SP6 §8): thân của
// health tuỳ hạ tầng đang sống, thân của /metrics là số đo của chính process.
// Mỗi route kèm test đang khoá nó; trỏ thẳng vào hàm để xoá hay đổi tên test là
// lỗi biên dịch.
var ruleSoCachKhac = map[string][]func(*testing.T){
	"GET /api/v1/health":       {TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang},
	"GET /api/v1/health/live":  {TestRouter_KhopGoldenNestJS_KhongCanHaTang},
	"GET /api/v1/health/ready": {TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang},
	"GET /api/v1/metrics":      {TestRouter_Metrics_BreakerVaSearchLucDung, TestRouter_MetricCanhBaoFeatureFlagVaTatMay},
}

// ruleThieuGoldenFixture trả vi phạm: rule mode shadow/go của tbl mà không
// request nào trong reqs khớp. "Khớp" là CHÍNH tbl.Match trên (method, path
// dạng escape bỏ query) — đúng lời gọi proxy dùng để chọn rule cho một
// request (proxy.go: p.table.Match(r.Method, r.URL.EscapedPath())): rule đầu
// tiên thắng, HEAD theo rule GET, bỏ một "/" cuối, "%2F" không tách segment.
// Nhờ vậy golden của một path mà rule đứng trước "nuốt" mất không được tính
// cho rule sau. Path golden không parse được là vi phạm, không bị bỏ qua.
func ruleThieuGoldenFixture(tbl *proxy.Table, reqs []golden.Request) []string {
	var bad []string
	phu := map[proxy.Rule]bool{}
	for _, r := range reqs {
		u, err := url.Parse(r.Path)
		if err != nil {
			bad = append(bad, fmt.Sprintf("golden %q: path %q không parse được: %v", r.ID, r.Path, err))
			continue
		}
		phu[tbl.Match(r.Method, u.EscapedPath())] = true
	}
	for _, rule := range tbl.Rules() {
		if rule.Mode == proxy.ModeNest || phu[rule] || slices.Contains(ngoaiChi, rule.Match) {
			continue
		}
		bad = append(bad, fmt.Sprintf(
			"rule %q mode %s: không golden kèm fixture nào có request khớp rule này (theo proxy.Table.Match) — "+
				"thêm mục kèm fixture vào test/golden/requests.yaml rồi chụp bằng scripts/capture-golden.sh",
			rule.Match, rule.Mode))
	}
	return bad
}

// Luật trên phải bắt được rule shadow/go không golden nào khớp — chạy trên
// routes.yaml và golden TỔNG HỢP.
func TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu(t *testing.T) {
	get := func(id, path string) golden.Request {
		return golden.Request{ID: id, Method: http.MethodGet, Path: path}
	}
	tests := []struct {
		name string
		yaml string
		reqs []golden.Request
		want []string // chuỗi con phải có, mỗi vi phạm một chuỗi, đúng thứ tự
	}{
		{
			name: "rule shadow có golden khớp thì không vi phạm; rule nest không cần golden",
			yaml: `
- match: "GET /api/v1/categories/tree"
  mode: shadow
- match: "GET /api/v1/cart"
  mode: nest
- match: "*"
  mode: nest
`,
			reqs: []golden.Request{get("tree", "/api/v1/categories/tree")},
			want: nil,
		},
		{
			name: "HEAD, dấu / cuối và query string khớp rule GET như proxy thật",
			yaml: `
- match: "GET /api/v1/a"
  mode: go
- match: "GET /api/v1/b"
  mode: shadow
- match: "GET /api/v1/c/{id}"
  mode: go
`,
			reqs: []golden.Request{
				{ID: "a-head", Method: http.MethodHead, Path: "/api/v1/a"},
				get("b-gach-cuoi", "/api/v1/b/"),
				get("c-query", "/api/v1/c/42?x=1"),
			},
			want: nil,
		},
		{
			name: "rule go không golden nào khớp",
			yaml: `
- match: "GET /api/v1/categories/tree"
  mode: shadow
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "*"
  mode: nest
`,
			reqs: []golden.Request{get("tree", "/api/v1/categories/tree")},
			want: []string{`rule "GET /api/v1/products/{id}" mode go`},
		},
		{
			name: "golden khớp rule ĐỨNG TRƯỚC không phủ rule sau (rule đầu tiên thắng)",
			yaml: `
- match: "GET /api/v1/x/{id}"
  mode: shadow
- match: "GET /api/v1/x/moi"
  mode: go
`,
			reqs: []golden.Request{get("x-moi", "/api/v1/x/moi")},
			want: []string{`rule "GET /api/v1/x/moi" mode go`},
		},
		{
			// P7: proxy so trên EscapedPath, "%2F" nằm trong MỘT segment.
			// So trên u.Path (đã decode thành /api/v1/x/a/y) sẽ tính nhầm
			// golden này cho rule, trong khi proxy không bao giờ đẩy request
			// đó vào rule ấy.
			name: "path golden so theo EscapedPath như proxy: %2F không tách segment",
			yaml: `
- match: "GET /api/v1/x/{id}/y"
  mode: shadow
`,
			reqs: []golden.Request{get("x-2f", "/api/v1/x/a%2Fy")},
			want: []string{`rule "GET /api/v1/x/{id}/y" mode shadow`},
		},
		{
			name: "sai method không phủ rule",
			yaml: `
- match: "GET /api/v1/a"
  mode: shadow
`,
			reqs: []golden.Request{{ID: "a-post", Method: http.MethodPost, Path: "/api/v1/a"}},
			want: []string{`rule "GET /api/v1/a" mode shadow`},
		},
		{
			name: "không có golden kèm fixture nào thì mọi rule shadow/go đều vi phạm",
			yaml: `
- match: "GET /api/v1/a"
  mode: shadow
- match: "GET /api/v1/b"
  mode: nest
- match: "GET /api/v1/c"
  mode: go
`,
			reqs: nil,
			want: []string{`rule "GET /api/v1/a" mode shadow`, `rule "GET /api/v1/c" mode go`},
		},
		{
			name: "path golden không parse được là vi phạm, không bị bỏ qua",
			yaml: `
- match: "GET /api/v1/a"
  mode: shadow
`,
			reqs: []golden.Request{get("hong", "/api/v1/a%zz")},
			want: []string{`golden "hong": path "/api/v1/a%zz"`, `rule "GET /api/v1/a" mode shadow`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "routes.yaml")
			if err := os.WriteFile(p, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			tbl, err := proxy.LoadRoutes(p)
			if err != nil {
				t.Fatalf("LoadRoutes: %v", err)
			}
			assertViolations(t, ruleThieuGoldenFixture(tbl, tc.reqs), tc.want)
		})
	}
}

// replayQuaServer gửi đúng request đã chụp tới srv và trả response (thân đã đọc).
// Thân là golden.Request.ThanByte (body, bodyB64 hay bodyLap); có thân thì
// Content-Type mặc định application/json, header của golden ghi đè — cùng luật
// với http_request của scripts/capture-golden.sh.
func replayQuaServer(t *testing.T, srv *httptest.Server, r golden.Request) (*http.Response, []byte) {
	t.Helper()
	than, err := r.ThanByte()
	if err != nil {
		t.Fatal(err)
	}
	var body io.Reader
	if than != nil {
		body = bytes.NewReader(than)
	}
	req, err := http.NewRequest(r.Method, srv.URL+r.Path, body)
	if err != nil {
		t.Fatal(err)
	}
	if than != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("gọi router (%s %s): %v", r.Method, r.Path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

// phienGolden: danh tính TẠM mà replay dựng cho một golden có `auth`.
type phienGolden struct {
	Request golden.Request // bản sao request golden, headers thêm Authorization
	Sub     string         // userId giả (UUID mới): subject rate limit của route Protected()
	SID     string         // "go-golden-sid-<hex>": không thể trùng sid thật của Nest (UUID)
}

// taoPhienGolden dựng thứ mà capture có nhờ login thật, nhưng KHÔNG login (spec
// SP1 §11.6): SET session:<sid> (EX 5 phút) đúng dạng Nest ghi, ký HS256 {sub,
// role:"USER", sid, tokenType:"access", iat, exp: now+300} bằng secret của môi
// trường test, rồi gắn header theo r.Auth ("golden" → "Bearer <tok>",
// "golden-thua" → "Bearer <tok> thua"). Hai trạng thái của probe
// authn-blocklist (spec SP2 §11.1): "golden-blocklist" ghi thêm
// blocklist:sid:<sid> = "1" (giá trị revokeSession của Nest), "golden-phien-rong"
// ghi session:<sid> = "" thay cho phiên 5 key; cả hai gửi "Bearer <tok>". Khi
// test xong, xoá key phiên, key blocklist và key rate limit
// rate_limit:<sub>:<path> — route Protected() giới hạn theo userId, nên ipRieng
// (dọn theo IP) không dọn được key này. path là EscapedPath của request, đúng
// chuỗi Limiter dùng làm key. Không sửa r.Headers của bên gọi.
func taoPhienGolden(t *testing.T, secret string, rdb *goredis.Client, r golden.Request, path string) phienGolden {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	p := phienGolden{Request: r, Sub: uuid.NewString(), SID: "go-golden-sid-" + hex.EncodeToString(b)}
	now := clock.NowUTC()
	ctx := context.Background()
	t.Cleanup(func() {
		_ = rdb.Del(context.Background(), appredis.Keys.Session(p.SID), appredis.Keys.BlocklistSID(p.SID),
			appredis.Keys.RateLimit(p.Sub, path)).Err()
	})
	var err error
	if r.Auth == golden.AuthGoldenPhienRong {
		err = rdb.Set(ctx, appredis.Keys.Session(p.SID), "", 5*time.Minute).Err()
	} else {
		err = testauth.SeedSession(ctx, rdb, p.SID, p.Sub, "USER", now, 5*time.Minute)
	}
	if err == nil && r.Auth == golden.AuthGoldenBlocklist {
		err = rdb.Set(ctx, appredis.Keys.BlocklistSID(p.SID), "1", 5*time.Minute).Err()
	}
	if err != nil {
		t.Fatalf("SET phiên tạm (%s) cho golden %q: %v", r.Auth, r.ID, err)
	}
	tok, err := testauth.MintAccess(secret, p.Sub, "USER", p.SID, now, 300*time.Second)
	if err != nil {
		t.Fatalf("ký token cho golden %q: %v", r.ID, err)
	}
	authz, err := r.Authorization(tok)
	if err != nil {
		t.Fatal(err)
	}
	p.Request.Headers = maps.Clone(r.Headers)
	if p.Request.Headers == nil {
		p.Request.Headers = map[string]string{}
	}
	p.Request.Headers["Authorization"] = authz
	return p
}

// routeCuaGolden trả "METHOD pattern" — cùng dạng khoá với publicRoutes — của
// route chi mà request golden rơi vào, "" nếu không route nào khớp. So route
// đúng như buildMux: trên path THÔ (EscapedPath, bỏ query) đã cắt một "/" cuối
// (middleware.RoutePath), và HEAD chạy handler GET (chimw.GetHead).
func routeCuaGolden(routes chi.Routes, r golden.Request) (string, error) {
	u, err := url.Parse(r.Path)
	if err != nil {
		return "", fmt.Errorf("golden %q: path %q không parse được: %v", r.ID, r.Path, err)
	}
	p := u.EscapedPath()
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = p[:len(p)-1]
	}
	method := r.Method
	if method == "" || method == http.MethodHead {
		method = http.MethodGet
	}
	pattern := routes.Find(chi.NewRouteContext(), method, p)
	if pattern == "" {
		return "", nil
	}
	return method + " " + pattern, nil
}

// goldenThieuAuth trả vi phạm của chốt mở rộng (spec SP1 §11.6): golden kèm
// fixture, trỏ vào route KHÔNG thuộc public, có status ngoài {400, 401}, mà
// không khai `auth`.
//   - 401: chính là ca thiếu hay hỏng token, không được gắn token.
//   - 400: S24 / spec §11.6 ghi "status ngoài {400, 401}… Status 400 được miễn
//     (S24)". DoD §11.B đòi golden "%FF → 400 TRƯỚC auth", tức không token;
//     DecodeSegments trả 400 trước mọi guard nên token không đổi được kết quả.
//   - Không route nào khớp: 404 của router, không qua guard nào.
//
// Golden không kèm fixture không bị ràng: chúng không được replay ở đây.
func goldenThieuAuth(routes chi.Routes, public map[string]string, recs []golden.Record) []string {
	var bad []string
	for _, rec := range recs {
		r := rec.Request
		if len(r.Fixture) == 0 || r.Auth != "" ||
			rec.Status == http.StatusBadRequest || rec.Status == http.StatusUnauthorized {
			continue
		}
		key, err := routeCuaGolden(routes, r)
		if err != nil {
			bad = append(bad, err.Error())
			continue
		}
		if key == "" {
			continue
		}
		if _, ok := public[key]; ok {
			continue
		}
		bad = append(bad, fmt.Sprintf(
			"golden %q (%s %s → %d) trỏ vào route %q không thuộc publicRoutes mà không khai `auth` — "+
				"replay sẽ gửi request không token; thêm `auth: golden` vào mục đó trong test/golden/requests.yaml rồi chụp lại",
			r.ID, r.Method, r.Path, rec.Status, key))
	}
	return bad
}

func TestGoldenFixture_ReplayRouterThat(t *testing.T) {
	// depsRedisThat trước: Skip khi -short, Fatal khi thiếu env.
	d, rdb := depsRedisThat(t)
	ids := goldenReplay(t)
	if len(ids) == 0 {
		// Fatal, không Skip: SKIP ở job integration trông như xanh trong khi
		// không golden nào được replay (vd lỡ xoá cả thư mục golden).
		t.Fatal("không có golden replay nào (có fixture, có es, hay golden search không special) — replay không kiểm được gì; chụp bằng " +
			"CHI_MUC=<tiền tố id> NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh")
	}
	// Spec so sánh lấy từ rule routes.yaml khớp request golden, như proxy.
	tbl, err := proxy.LoadRoutes(routesYAML)
	if err != nil {
		t.Fatalf("nạp %s: %v", routesYAML, err)
	}
	// MỘT DB cho mỗi file fixture (spec SP1 §12.5): dựng DB trắng + nạp
	// db/schema.sql chiếm gần hết thời gian của test này, trong khi 106 golden
	// chỉ dùng 5 file fixture. Phiên Redis tạm và key rate limit vẫn riêng từng
	// golden (replayGoldenFixture). Golden không kèm fixture (golden search,
	// spec SP1 §13.2) chung một nhóm "" — DB trắng chỉ có schema; golden sống
	// auth chung nhóm nhomAuthSeed — schema + rbac.sql + auth-seed.sql.
	nhom, err := nhomTheoFixture(ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, fx := range slices.Sorted(maps.Keys(nhom)) {
		ten := strings.TrimSuffix(fx, ".sql")
		if fx == "" {
			ten = "db-trang"
		}
		t.Run(ten, func(t *testing.T) {
			pool := poolFixtureChiDoc(t, fx)
			for _, id := range nhom[fx] {
				t.Run(id, func(t *testing.T) { replayGoldenFixture(t, d, rdb, tbl, pool, id) })
			}
		})
	}
}

// nhomAuthSeed: tên nhóm (không phải file fixture: tên file là <12 hex>.sql)
// của golden sống auth (golden.Request.LaGoldenAuthSong) — database test nạp
// test/testdb/seed/rbac.sql + auth-seed.sql, không dump dev (spec SP2 §12.5.2:
// auth-register-409 cần dòng user_049900 của auth-seed.sql; hợp đồng 2b §2 Task
// 9). Golden sống auth không kèm fixture.
const nhomAuthSeed = "auth-seed"

// nhomTheoFixture: file fixture → id các golden trỏ tới nó theo chỉ mục
// fixtures/chi-muc.yaml, giữ thứ tự của ids. Golden không kèm fixture (golden
// search, spec SP1 §13.2) vào nhóm "" (DB trắng); golden sống auth không kèm
// fixture vào nhóm nhomAuthSeed.
func nhomTheoFixture(ids []string) (map[string][]string, error) {
	chiMuc, err := golden.ChiMucFixture()
	if err != nil {
		return nil, err
	}
	nhom := map[string][]string{}
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			return nil, err
		}
		if len(rec.Request.Fixture) == 0 && rec.Request.LaGoldenAuthSong() {
			nhom[nhomAuthSeed] = append(nhom[nhomAuthSeed], id)
			continue
		}
		if len(rec.Request.Fixture) == 0 {
			nhom[""] = append(nhom[""], id)
			continue
		}
		f, ok := chiMuc[id]
		if !ok {
			return nil, fmt.Errorf("golden %q kèm fixture nhưng fixtures/%s không có mục cho nó", id, golden.TenChiMucFixture)
		}
		nhom[f] = append(nhom[f], id)
	}
	return nhom, nil
}

// poolFixtureChiDoc dựng DB trắng từ db/schema.sql + fixtures/<fx> (fx "" ⇒
// chỉ schema; fx nhomAuthSeed ⇒ seed rbac.sql + auth-seed.sql của test/testdb),
// rồi mở pool bằng pg.New như binary thật. Mọi golden của nhóm dùng CHUNG DB
// này, nên nó ở chế độ CHỈ ĐỌC: golden đều là GET/HEAD hay request không được
// đổi trạng thái (golden sống auth), và route nào lỡ ghi thì Postgres từ chối
// (SQLSTATE 25006) ⇒ Go trả 500 ⇒ golden đó đỏ — thay vì golden sau trong nhóm
// lặng lẽ đọc dữ liệu mà golden trước đã sửa. DB và pool dọn khi t xong.
func poolFixtureChiDoc(t *testing.T, fx string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	if fx == nhomAuthSeed {
		testdb.NapSeed(t, db, "rbac.sql")
		testdb.NapSeed(t, db, "auth-seed.sql")
	} else if fx != "" {
		fixture, err := golden.DocFixture(fx)
		if err != nil {
			t.Fatal(err)
		}
		if err := testdb.NapSchema(ctx, db.Conn, fixture); err != nil {
			t.Fatalf("nạp fixtures/%s: %v", fx, err)
		}
	}
	// ALTER DATABASE … SET chỉ áp cho phiên mở SAU lệnh này: db.Conn (vừa nạp
	// fixture) không bị ảnh hưởng, mọi connection của pool thì có.
	if _, err := db.Conn.Exec(ctx, "ALTER DATABASE "+db.Ten+" SET default_transaction_read_only = on"); err != nil {
		t.Fatal(err)
	}
	pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var chiDoc string
	if err := pool.QueryRow(ctx, "SHOW default_transaction_read_only").Scan(&chiDoc); err != nil || chiDoc != "on" {
		t.Fatalf("pool của fixtures/%s: default_transaction_read_only = %q (%v), muốn on", fx, chiDoc, err)
	}
	return pool
}

// redisChoGolden chọn client Redis cho một golden: probe authn (auth
// golden-blocklist, golden-phien-rong) ghi phiên tạm, và golden sống auth
// (golden.Request.LaGoldenAuthSong, spec SP2 §10.2(a), §12.5.2) ghi key
// RateLimit và TokenBucket login theo X-Forwarded-For cố định của golden cùng
// phiên tạm của `auth: golden` — cả hai
// nhận client DB riêng dbRedisGoldenSearch (redisGoldenSearch: khoá file DB 15
// tới hết t, FLUSHDB đầu và cuối); golden khác dùng client của môi trường.
func redisChoGolden(t *testing.T, cfg *config.Config, moiTruong *goredis.Client, r golden.Request) *goredis.Client {
	t.Helper()
	if golden.PhienProbeAuthn(r.Auth) || r.LaGoldenAuthSong() {
		return redisGoldenSearch(t, cfg)
	}
	return moiTruong
}

func TestGoldenFixture_RedisChoGolden_ChonDB15(t *testing.T) {
	d, rdbMoiTruong := depsRedisThat(t)
	for _, tc := range []struct {
		r      golden.Request
		muonDB bool // true: DB riêng dbRedisGoldenSearch
	}{
		{golden.Request{ID: "a", Auth: golden.AuthGoldenBlocklist}, true},
		{golden.Request{ID: "a", Auth: golden.AuthGoldenPhienRong}, true},
		{golden.Request{ID: "auth-refresh-a"}, true},
		{golden.Request{ID: "auth-logout-a", Auth: golden.AuthGolden}, true},
		{golden.Request{ID: "validation-a", Method: http.MethodPost, Path: "/api/v1/auth/login"}, true},
		{golden.Request{ID: "a"}, false},
		{golden.Request{ID: "a", Auth: golden.AuthGolden}, false},
		{golden.Request{ID: "a", Auth: golden.AuthGoldenThua}, false},
	} {
		got := redisChoGolden(t, d.Cfg, rdbMoiTruong, tc.r)
		if tc.muonDB {
			if db := got.Options().DB; db != dbRedisGoldenSearch {
				t.Errorf("%s auth %q: client DB %d, muốn DB %d", tc.r.ID, tc.r.Auth, db, dbRedisGoldenSearch)
			}
		} else if got != rdbMoiTruong {
			t.Errorf("%s auth %q: phải nhận client của môi trường", tc.r.ID, tc.r.Auth)
		}
	}
}

func replayGoldenFixture(t *testing.T, d routerDeps, rdb *goredis.Client, tbl *proxy.Table, pool *pgxpool.Pool, id string) {
	t.Helper()
	rec, err := golden.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if s := rec.Request.Special; s != "" && s != golden.SpecialTbHet {
		t.Fatalf("golden %q là special %q — không replay được bằng một request", id, s)
	}

	u, err := url.Parse(rec.Request.Path)
	if err != nil {
		t.Fatal(err)
	}
	dd := voiObsMoi(d) // mỗi golden một router, nên một Obs mới (metric đăng ký một lần mỗi Obs)
	dd.Pool = pool
	// Golden search (spec SP1 §13.2): Redis riêng đã dọn + SET `redis`, ES giả
	// phát lại VCR hoặc ES chết — golden_search_test.go.
	if rec.Request.LaGoldenSearch() {
		dd = chuanBiGoldenSearch(t, dd, rec, golden.DocVCR)
		rdb = dd.Redis
	}
	// Golden probe authn-blocklist (spec SP2 §11.1) và golden sống auth (spec
	// SP2 §10.2(a)): phiên tạm và key RateLimit theo X-Forwarded-For của golden
	// ghi trên DB Redis riêng của replay, router đọc cùng DB đó.
	if golden.PhienProbeAuthn(rec.Request.Auth) || rec.Request.LaGoldenAuthSong() {
		rdb = redisChoGolden(t, d.Cfg, rdb, rec.Request)
		dd.Redis = rdb
	}
	// Golden sống auth (lát 2c, spec SP2 §13.4.2; hợp đồng 2c §2 Task 8): PoliciesGuard chạy rbac.Module THẬT
	// của buildMux (Quyen nil ⇒ rbac.New trên pool chỉ đọc rbac.sql + auth-seed.sql và DB Redis riêng của
	// replay), không checkerGia của testDeps.
	if rec.Request.LaGoldenAuthSong() {
		dd.Quyen = nil
	}
	// Golden 429 TokenBucket (special tb-het): bucket của XFF trong golden cạn.
	if rec.Request.Special == golden.SpecialTbHet {
		lamCanBucketTbHet(t, rdb, rec.Request, u.EscapedPath())
	}
	// IP riêng cho subject rate limit: không đụng bucket của NestJS
	// thật hay test song song; key được xoá khi test xong.
	ip := ipRieng(t, rdb, u.EscapedPath())
	h := buildRouter(dd)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = ip + ":40000"
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()

	// Golden `auth`: token thật không nằm trong golden, replay tự ký và
	// SET phiên tạm; key phiên + key rate limit (theo sub) tự dọn.
	guiDi := rec.Request
	if guiDi.Auth != "" {
		guiDi = taoPhienGolden(t, d.Cfg.JWTSecret, rdb, guiDi, u.EscapedPath()).Request
	}
	resp, goBody := replayQuaServer(t, srv, guiDi)

	muon, muonID := rec, id
	if l, co := lechCoChuY[id]; co {
		if rec.Status != l.nestStatus {
			t.Fatalf("golden %q: NestJS trả %d, lechCoChuY (%s) ghi %d — Nest đổi hành vi? xem lại sai khác đã đăng ký",
				id, rec.Status, l.ma, l.nestStatus)
		}
		if msg, _ := rec.Msg(); l.nestMsg != "" && msg != l.nestMsg {
			t.Fatalf("golden %q: NestJS trả msg %q, lechCoChuY (%s) ghi %q — Nest đổi hành vi? xem lại sai khác đã đăng ký",
				id, msg, l.ma, l.nestMsg)
		}
		t.Logf("%s: NestJS %d; Go cố ý trả như golden %q", l.ma, rec.Status, l.giong)
		if muon, err = golden.Load(l.giong); err != nil {
			t.Fatal(err)
		}
		muonID = l.giong
	}
	nestBody, err := golden.BodyNest(muonID)
	if err != nil {
		t.Fatal(err)
	}

	// Golden chỉ áp unordered của rule khớp, KHÔNG áp volatile: dữ
	// liệu fixture đóng băng nên mọi lệch vẫn phải là match (spec
	// §11.5).
	spec := tbl.Match(rec.Request.Method, u.EscapedPath()).Spec.ChiUnordered()
	req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
	kq := soCapGolden(t, proxy.Rule{Match: "golden:" + id, Spec: spec}, req,
		&proxy.Captured{Status: muon.Status, Body: nestBody},
		&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
	if kq.Outcome != proxy.OutcomeMatch {
		t.Errorf("differ: outcome=%s diffs=%q\n  Go body = %s", kq.Outcome, kq.Diffs, goBody)
	}
	soSanhHeaderGolden(t, muon, resp.Header)
	// 403 Policies (lát 2c): rbac thật đã dựng lại perms:USER trên DB Redis của replay (đầu golden FLUSHDB;
	// thiếu quyền ⇒ dựng lại mỗi lần, NB-049) — checkerGia không chạm Redis.
	if msg, _ := muon.Msg(); muon.Status == http.StatusForbidden && strings.HasPrefix(msg, "Permission denied: ") {
		if n, err := rdb.SCard(context.Background(), appredis.Keys.Perms("USER")).Result(); err != nil || n == 0 {
			t.Errorf("golden %q (403 Policies): SCARD perms:USER = %d (%v) trên DB Redis của replay — Policies không "+
				"chạy rbac.Module thật", id, n, err)
		}
	}
}

// soCapGolden so golden (nest) với response Go bằng CHÍNH differ của
// shadowproxy và trả dòng kết quả. Differ xếp mọi cặp có 429 vào skip_429
// (spec §6.2 luật 2): đúng trong phiên shadow — request mirror không qua rate
// limit (S3) — nhưng golden 429 (special tb-het, spec §13.A2) là hợp đồng phải
// so. Vì vậy golden 429 mà Go cũng 429 thì so thân như một cặp thường (status
// đã bằng nên bỏ khỏi phép so); Go trả status khác thì vẫn là skip_429, không
// bao giờ match.
func soCapGolden(t *testing.T, rule proxy.Rule, req *http.Request, nest, goResp *proxy.Captured) proxy.Result {
	t.Helper()
	n, g := *nest, *goResp
	g.Body = golden.ChuanHoaCorrelationID(n.Body, g.Body)
	if n.Status == http.StatusTooManyRequests && g.Status == n.Status {
		n.Status, g.Status = 0, 0
	}
	var out bytes.Buffer
	proxy.NewDiffer(&out, nil).Compare(rule, req, &n, &g)
	var kq proxy.Result
	if err := json.Unmarshal(out.Bytes(), &kq); err != nil {
		t.Fatalf("đọc kết quả differ %q: %v", out.String(), err)
	}
	return kq
}

// Chốt mở rộng (spec SP1 §11.6), chạy cả ở -short (chỉ đọc file + dựng mux):
// golden kèm fixture trỏ vào route KHÔNG thuộc publicRoutes, có status ngoài
// {400, 401}, bắt buộc khai `auth`. Thiếu thì replay gửi request không token
// và nhận 401 — so với một golden 200 chụp bằng token thật là đỏ vì sai lý do;
// tệ hơn, có người "sửa" bằng cách thêm route vào publicRoutes.
func TestGoldenFixture_RouteCanTokenPhaiKhaiAuth(t *testing.T) {
	ids, err := golden.IDs()
	if err != nil {
		t.Fatal(err)
	}
	var recs []golden.Record
	for _, id := range ids {
		rec, err := golden.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, rec)
	}
	for _, v := range goldenThieuAuth(buildMux(testDeps()), publicRoutes, recs) {
		t.Error(v)
	}
}

// Luật trên phải có răng — chạy trên mux và golden TỔNG HỢP. Trên dữ liệu thật
// luật có việc từ lát 1b.2: detail là route Protected() đầu tiên được mount, và
// mọi golden products-detail* kèm fixture có status ngoài {400, 401} đều khai
// `auth`. Hai ca 404 không token của nhóm đó (param rỗng, hai "/" cuối) được
// miễn vì chi không khớp route nào, như Nest trả "Cannot GET" trước guard.
func TestGoldenFixture_RouteCanTokenPhaiKhaiAuth_BatDuocGoldenThieuAuth(t *testing.T) {
	ok := func(http.ResponseWriter, *http.Request) {}
	mux := chi.NewRouter()
	mux.Route("/api/v1", func(r chi.Router) {
		r.Get("/mo/{id}", ok)
		r.Get("/kin/{id}", ok)
	})
	public := map[string]string{"GET /api/v1/mo/{id}": "route @Public() tổng hợp"}
	rec := func(id, method, path string, status int, auth string, fixture ...string) golden.Record {
		return golden.Record{Status: status,
			Request: golden.Request{ID: id, Method: method, Path: path, Auth: auth, Fixture: fixture}}
	}
	const fx = "catalog.shops"

	tests := []struct {
		name string
		rec  golden.Record
		want []string
	}{
		{"route public 200 không auth", rec("a", "GET", "/api/v1/mo/1", 200, "", fx), nil},
		{"route kín 200 có auth", rec("a", "GET", "/api/v1/kin/1", 200, golden.AuthGolden, fx), nil},
		{"route kín 404 có auth thừa", rec("a", "GET", "/api/v1/kin/1", 404, golden.AuthGoldenThua, fx), nil},
		{"route kín 401 không auth: chính là ca thiếu token", rec("a", "GET", "/api/v1/kin/1", 401, "", fx), nil},
		{"route kín 400 không auth: decode hỏng trước auth", rec("a", "GET", "/api/v1/kin/%FF", 400, "", fx), nil},
		{"không route nào khớp: 404 của router, không qua guard", rec("a", "GET", "/api/v1/kin/1/2", 404, "", fx), nil},
		{"golden không kèm fixture không bị ràng", rec("a", "GET", "/api/v1/kin/1", 200, ""), nil},

		{"route kín 200 thiếu auth", rec("kin-200", "GET", "/api/v1/kin/1", 200, "", fx),
			[]string{`golden "kin-200" (GET /api/v1/kin/1 → 200)`}},
		{"route kín 404 thiếu auth", rec("kin-404", "GET", "/api/v1/kin/1", 404, "", fx),
			[]string{`golden "kin-404"`}},
		{"route kín 500 thiếu auth", rec("kin-500", "GET", "/api/v1/kin/%00", 500, "", fx),
			[]string{`golden "kin-500"`}},
		{"HEAD chạy handler GET", rec("kin-head", "HEAD", "/api/v1/kin/1", 200, "", fx),
			[]string{`golden "kin-head"`}},
		{"dấu / cuối và query vẫn là route đó", rec("kin-gach", "GET", "/api/v1/kin/1/?x=1", 200, "", fx),
			[]string{`golden "kin-gach"`}},
		{"path không parse được là vi phạm, không bị bỏ qua", rec("hong", "GET", "/api/v1/kin/%zz", 200, "", fx),
			[]string{`golden "hong": path "/api/v1/kin/%zz"`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertViolations(t, goldenThieuAuth(mux, public, []golden.Record{tc.rec}), tc.want)
		})
	}
}

// taoPhienGolden là thứ replay dựa vào cho golden `auth`: token tự ký + phiên
// tạm phải qua được guards(d).Protected() THẬT (Verifier + Limiter trên Redis
// thật) với cả hai kiểu header, subject rate limit là sub (không phải IP), và
// khi test con kết thúc thì key phiên lẫn key rate limit đều đã bị xoá.
func TestGoldenFixture_AuthGolden_QuaProtectedVaDonKey(t *testing.T) {
	d, rdb := depsRedisThat(t)
	ctx := context.Background()
	const path = "/api/v1/golden-auth-thu/x"

	h := guards(d, d.Quyen).Protected()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := authn.UserFrom(r.Context())
		_ = json.NewEncoder(w).Encode(u)
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()

	for _, auth := range []string{golden.AuthGolden, golden.AuthGoldenThua} {
		var keys []string
		t.Run(auth, func(t *testing.T) {
			goc := golden.Request{ID: "thu", Method: http.MethodGet, Path: path, Auth: auth,
				Headers: map[string]string{"X-Thu": "1"}}
			p := taoPhienGolden(t, d.Cfg.JWTSecret, rdb, goc, path)
			if len(goc.Headers) != 1 {
				t.Fatalf("taoPhienGolden sửa headers của request gốc: %v", goc.Headers)
			}
			if !strings.HasPrefix(p.SID, "go-golden-sid-") {
				t.Errorf("sid = %q, muốn tiền tố go-golden-sid- (không thể trùng sid UUID của Nest)", p.SID)
			}
			resp, body := replayQuaServer(t, srv, p.Request)
			var u authn.User
			if err := json.Unmarshal(body, &u); err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, body = %s (%v); muốn 200 và user", resp.StatusCode, body, err)
			}
			if u.ID != p.Sub || u.SID != p.SID || u.Role != "USER" {
				t.Errorf("handler thấy user %+v, muốn ID=%s SID=%s Role=USER", u, p.Sub, p.SID)
			}
			keys = []string{appredis.Keys.Session(p.SID), appredis.Keys.RateLimit(p.Sub, path)}
			if n := rdb.Exists(ctx, keys...).Val(); n != 2 {
				t.Errorf("đang chạy: %d/2 key tồn tại (%v) — subject rate limit phải là sub của token", n, keys)
			}
		})
		if n := rdb.Exists(ctx, keys...).Val(); len(keys) != 2 || n != 0 {
			t.Errorf("%s: sau test con còn %d key trong %v — t.Cleanup của taoPhienGolden phải xoá cả hai", auth, n, keys)
		}
	}

	// Đối chứng: cùng request mà không qua taoPhienGolden thì 401.
	resp, _ := replayQuaServer(t, srv, golden.Request{ID: "thu", Method: http.MethodGet, Path: path})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("không token: status = %d, muốn 401", resp.StatusCode)
	}
}

// Hai trạng thái phiên của probe authn-blocklist (spec SP2 §11.1): taoPhienGolden
// ghi đúng trạng thái lên DB Redis riêng của replay (không lên DB của môi
// trường), guards(d).Protected() THẬT trên DB đó trả 401 với đúng msg của
// golden Nest, handler không chạy, và mọi key biến mất khi test con kết thúc.
func TestGoldenFixture_AuthProbe_TrangThaiPhien(t *testing.T) {
	d, _ := depsRedisThat(t)
	// Chỉ EXISTS trên DB dev để xác nhận phiên thử không bị ghi nhầm sang đó.
	rdbMoiTruong := appredis.New(d.Cfg)
	t.Cleanup(func() { _ = rdbMoiTruong.Close() })
	ctx := context.Background()
	const path = "/api/v1/golden-auth-thu/y"

	for _, tc := range []struct {
		auth, golden string
		phien        string // giá trị session:<sid> phải thấy trong lúc chạy ("" hay JSON)
		blocklist    bool
	}{
		{golden.AuthGoldenBlocklist, "authn-401-blocklisted", "json", true},
		{golden.AuthGoldenPhienRong, "authn-401-session-rong", "", false},
	} {
		var keys []string
		rdb := redisGoldenSearch(t, d.Cfg)
		t.Run(tc.auth, func(t *testing.T) {
			dd := d
			dd.Redis = rdb
			goi := false
			srv := httptest.NewServer(guards(dd, dd.Quyen).Protected()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { goi = true })))
			defer srv.Close()

			goc := golden.Request{ID: "thu", Method: http.MethodGet, Path: path, Auth: tc.auth}
			p := taoPhienGolden(t, d.Cfg.JWTSecret, rdb, goc, path)
			keys = []string{appredis.Keys.Session(p.SID), appredis.Keys.BlocklistSID(p.SID), appredis.Keys.RateLimit(p.Sub, path)}
			v, err := rdb.Get(ctx, keys[0]).Result()
			if err != nil || (tc.phien == "" && v != "") || (tc.phien == "json" && !strings.HasPrefix(v, "{")) {
				t.Fatalf("session:<sid> = %q (%v), muốn %s", v, err, tc.phien)
			}
			if n := rdb.Exists(ctx, keys[1]).Val(); (n == 1) != tc.blocklist {
				t.Fatalf("blocklist:sid:<sid> tồn tại = %v, muốn %v", n == 1, tc.blocklist)
			}
			if n := rdbMoiTruong.Exists(ctx, keys[:2]...).Val(); n != 0 {
				t.Fatalf("%d key phiên tạm nằm trên DB Redis của môi trường — phải ở DB %d", n, dbRedisGoldenSearch)
			}

			resp, body := replayQuaServer(t, srv, p.Request)
			muon, err := golden.Msg(tc.golden)
			if err != nil {
				t.Fatal(err)
			}
			var env struct{ Msg string }
			_ = json.Unmarshal(body, &env)
			if resp.StatusCode != http.StatusUnauthorized || env.Msg != muon || goi {
				t.Errorf("status = %d, msg = %q, handler chạy = %v; muốn 401, %q (golden %s), handler không chạy",
					resp.StatusCode, env.Msg, goi, muon, tc.golden)
			}
		})
		if n := rdb.Exists(ctx, keys...).Val(); len(keys) != 3 || n != 0 {
			t.Errorf("%s: sau test con còn %d key trong %v — t.Cleanup của taoPhienGolden phải xoá cả ba", tc.auth, n, keys)
		}
	}
}
