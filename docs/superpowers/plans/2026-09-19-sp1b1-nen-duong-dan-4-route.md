# SP1 lát 1b.1: nền đường dẫn/differ/golden + 4 route public, Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Đưa 4 route public lên mode `shadow`, kèm golden thật từ NestJS và đủ bằng chứng để cắt route: `GET /api/v1/categories/{id}/breadcrumb`, `/shops/{id}`, `/products/{productId}/images`, `/categories/{id}/descendants`. Trước đó dựng phần nền mà mọi route có param cần: xử lý đường dẫn đúng ngữ nghĩa Express, differ so được mảng không thứ tự, fixture lọc `WHERE`, seed dữ liệu biên.

**Architecture:**
- Proxy so khớp route trên `EscapedPath()`, cắt một `/` cuối, không cho placeholder khớp segment rỗng; rule `nest` so không phân biệt hoa thường.
- Go api decode từng segment dưới `/api/v1` ngay đầu mux (400 như middleware toàn cục của Nest). Route chạy trên path thô (`RoutePath`), và `DecodePathParams` nằm đầu mỗi `guard.Set`, nên lỗi 404/400 xảy ra trước JWT và rate limit, đúng thứ tự Nest.
- Differ có cấu trúc: rule mang `CompareSpec` (`unordered` theo `by`, `volatile`). Report đếm theo status của Nest.
- Mỗi route là một module L2+ (`catalog/category`, `catalog/shop` mới, `catalog/productimage` mới), dùng SQL cùng dạng Prisma, và có golden kèm fixture chạy trong CI.

**Tech Stack:** Go 1.25.0, chi v5.3.2, pgx v5.11.0, go-redis v9.22.0, sqlc v1.31.1, Postgres 16 + Redis 7 dev, NestJS dev ở `:8100` (để chụp golden và chạy phiên shadow).

**Spec:** `docs/superpowers/specs/2026-09-19-sp1-read-path-design.md` §11 (11.0–11.6, 11.A), quyết định S16–S23; nền của lát 1a ở §4–§10. Bằng chứng NestJS: `docs/superpowers/research/2026-09-19-sp1b-khao-sat.md` (KS1b; khẳng định bị bác thì bản sửa ở cuối mảng là đúng) và `docs/superpowers/research/2026-09-18-sp1-khao-sat.md`. Code trong plan đã chạy xanh trên cây thực nghiệm; xem "Kiểm chứng plan" ở cuối.

## Global Constraints

- **Phiên bản:** Go `1.25.0`, chi `v5.3.2`, pgx `v5.11.0`, go-redis `v9.22.0`, sqlc **`v1.31.1`**. **Không thêm dependency mới.**
- **Hợp đồng HTTP với NestJS/frontend đóng băng.** Golden (`test/golden/responses/`) là nguồn chân lý: Go lệch thì **sửa Go**, không sửa golden, không thêm vào ignore list. Sai khác có chủ đích phải đăng ký trong `docs/intentional-diffs.md`.
- **Bố cục L2+** (ADR-004), máy ép `test/arch`:
  - `handler*.go` chỉ làm HTTP (luật 5 có kiểu);
  - module chỉ gọi method sqlc sinh từ file query của chính nó (`db/query/catalog/<module>.sql`); đọc chéo có header `-- cross-read`;
  - chỉ `internal/platform/{middleware,obs,ratelimit}` và `cmd/api` được import `internal/platform/mirror`, kể cả file `_test.go`;
  - `cmd/shadowproxy` không kéo pg/redis/mq/es.
- Trong `internal/` và `cmd/`, chỉ `internal/platform/clock` được gọi `time.Now()`.
- **Id trong path** đi dạng text, ép `::text::uuid` phía server (PG `uuid_in` quyết định). Không dùng `uuid.Parse` cho param.
- **Integration test dùng Postgres và Redis thật, không mock.** `t.Skip` khi `-short`, key/DB có hậu tố ngẫu nhiên, dọn bằng `t.Cleanup`.
- **Biến env:** `set -a && . ./.env && set +a`. Luôn chạy **`env -u RUN_CROSS_BACKEND make test-int`**, để test xuyên backend không login bằng SMOKE_USER và đá phiên.
- **Ghi DB dev:** chỉ Task 11 (seed `scripts/seed-sp1b.sql`, idempotent, chủ dự án đã duyệt, S17). Mọi thao tác khác trên DB dev chỉ đọc.
- **NestJS phải đang chạy ở `:8100`** ở các bước chụp golden (Task 13–16), bước thử trafficgen (Task 12) và phiên shadow (Task 17). Agent **không** tự khởi động NestJS hay container; nếu `:8100` không nghe thì dừng và hỏi chủ dự án.
- **Môi trường:** `curl`/`wget` bị chặn (dùng `python3` hoặc Go); `rm -rf` bị chặn; không `git stash`.
- Mọi task kết thúc bằng `go build ./... && make lint && make test` xanh. Task có integration test chạy thêm `env -u RUN_CROSS_BACKEND make test-int`; task đụng sqlc chạy thêm `make sqlc-drift` sau commit.
- Commit message tiếng Việt, kết thúc bằng trailer `Co-Authored-By` ghi **model thật** đã viết code, và dòng `Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc`.
- Làm trên nhánh **`sp1b1`**, tạo từ `sp1b-spec` bằng `git switch -c sp1b1 sp1b-spec`, trong checkout `/home/ddevtk/code/flash-sale-golang`. PR 1b.1 gồm cả commit spec và plan.

## Cách đọc plan

- Thực thi **tuần tự Task 1 → 17**. Mỗi task tự đủ.
- **Khối "Thay … bằng …" / "Trong `<file>`, thay: … bằng: …"** được sinh bằng máy từ commit đã chạy xanh, rồi kiểm lại bằng máy: áp theo đúng thứ tự in, mỗi khối "Thay" khớp **đúng một lần** tại thời điểm áp, và áp hết thì ra đúng từng byte file đã commit.
  - Áp bằng thay chuỗi chính xác (tool Edit), không gõ lại, không đổi thứ tự.
  - Khối "Thay" không khớp đúng một lần nghĩa là plan và code đã lệch nhau. **Dừng lại và báo.**
- **Golden** (`test/golden/responses/*.json`, `test/golden/fixtures/*.sql`) **không gõ tay**: luôn sinh bằng `scripts/capture-golden.sh` từ NestJS thật. Output kỳ vọng ghi trong plan lấy từ lần chụp thử; dữ liệu dev không đổi thì kết quả trùng.
- **Output kỳ vọng** có số đếm hay thời gian (số package, số PASS) chỉ để tham khảo; không có `FAIL` là đạt.

## Ghi chú xuyên suốt

Các điểm này đã được thực nghiệm khi soạn plan:
- **Nest decode MỌI segment dưới `/api/v1`** ở middleware toàn cục (`forRoutes('*')`), trước guard, kể cả khi không khớp route nào. Vì vậy Go dùng `DecodeSegments("/api/v1")` ở cấp mux (Task 7), và so tiền tố không phân biệt hoa thường như Express.
- **Response 400 do decode không có header `X-Correlation-ID`** (golden Nest). Task 13 sửa `DecodeSegments` để gỡ header này; spec §11.4 đã được sửa theo.
- **`DecodePathParams` bỏ qua key `*`** mà chi để lại trong `URLParams` khi đi qua `r.Route("/api/v1")`. Nếu không bỏ qua, mọi route dưới `/api/v1` sẽ ra 404.
- **`routes.yaml` được đọc strict** (`KnownFields`): mỗi rule chỉ nhận các key `match`, `mode`, `unordered`, `volatile`.
- **Fixture:** `categories` và `category_closures` dùng dạng **nguyên bảng** (bảng nhỏ). Dạng `WHERE` sắp dòng theo khoá chính, làm đổi thứ tự vật lý, nên đổi thứ tự tie mà PG quicksort cho ra ở descendants. `shops`, `products` và `product_images` dùng dạng `WHERE`.
- **Seed thêm ngoài bảng id cố định:**
  - user `…0002–0004`, vì mỗi shop cần một owner riêng (unique);
  - ảnh `…2011` và `…2021`, để 404 của product đã xoá là do cờ `deleted`, không phải do danh sách ảnh rỗng.
- **trafficgen từ chối kịch bản theo id** khi thiếu `-data` hoặc thiếu id seed, để phiên shadow không thể "đạt" mà thiếu ca biên.
- **CI:** bước `make test-int` có thêm env `PG_CONTAINER: ${{ job.services.postgres.id }}` cho `dump-fixture.sh` (Task 10). Điều này sẽ được kiểm lần đầu ở CI của PR 1b.1.
- **Thông điệp differ:** khi thân của cả hai bên không phải JSON, dòng diff giờ ghi `body: cả hai không phải JSON, byte khác nhau` (theo dạng `<path>: <msg>`).

## Bản đồ file theo task

| Task | File chính |
|---|---|
| 1 | `internal/proxy/{routes,proxy}.go`, `internal/proxy/proxy_path_test.go`, `routes_test.go`, `proxy_rewrite_test.go`; `cmd/api/{golden_fixture,router}_test.go` |
| 2 | `internal/proxy/routes{,_test}.go`, `routes.yaml`, `cmd/api/router_test.go` |
| 3 | `internal/proxy/spec{,_test}.go`, `routes.go`, `differ{,_test}.go`, `proxy.go`, `proxy_match_test.go`; `cmd/api/golden_fixture_test.go` |
| 4 | `internal/proxy/differ.go`, `spec.go`, `differ_spec_test.go`; `cmd/api/golden_fixture_test.go` |
| 5 | `test/shadow/report/{main,report,report_test}.go` |
| 6 | `internal/proxy/proxy.go`, `proxy_ketqua_test.go` |
| 7 | `internal/platform/middleware/pathdecode{,_test}.go`, `internal/platform/httpx/envelope{,_test}.go`, `cmd/api/{wire,router_test}.go` |
| 8 | `internal/platform/middleware/routepath{,_test}.go` (xoá `strip.go`), `pathdecode{,_test}.go`, `internal/platform/guard/guard{,_test}.go`, `internal/platform/ratelimit/*`, `internal/health/module.go`, `cmd/api/{wire,router_test}.go` |
| 9 | `internal/platform/httpx/fail{,_test}.go`, `internal/platform/middleware/accesslog{,_test}.go`, `internal/catalog/category/handler{,_test}.go` |
| 10 | `scripts/{dump-fixture,capture-golden}.sh`, `test/golden/{golden,golden_test}.go`, `requests.yaml`, `test/integration/dump_fixture_test.go`, `.github/workflows/ci.yml` |
| 11 | `scripts/seed-sp1b{,-clean}.sql`, `test/integration/seed_sp1b_test.go` (+ chạy seed trên DB dev) |
| 12 | `scripts/trafficgen-data.sh`, `test/shadow/trafficgen/{dulieu,scenarios_catalog,main}.go` + test, `testdata/du-lieu.json` |
| 13 | `db/query/catalog/category.sql`, `internal/catalog/category/*`, `catalogdb` (sinh), `cmd/api/router_test.go`, `internal/platform/middleware/pathdecode.go`, `routes.yaml`, `requests.yaml`, golden/fixture `categories-breadcrumb*` |
| 14 | `db/query/catalog/shop.sql`, `internal/catalog/shop/*`, `cmd/api/{wire_catalog,router_test}.go`, `internal/proxy/routes_test.go`, `routes.yaml`, `requests.yaml`, golden/fixture `shops-by-id*` |
| 15 | `db/query/catalog/productimage.sql`, `internal/catalog/productimage/*`, `cmd/api/{wire_catalog,router_test}.go`, `internal/proxy/routes_test.go`, `routes.yaml`, `requests.yaml`, golden/fixture `products-images*` |
| 16 | `db/query/catalog/category.sql`, `internal/catalog/category/*`, `cmd/api/router_test.go`, `internal/proxy/routes_test.go`, `routes.yaml`, `requests.yaml`, golden/fixture `categories-descendants*` |
| 17 | `docs/intentional-diffs.md` + phiên shadow 4 route |

---

### Task 1: P7 — `Table` so khớp trên `EscapedPath`

Spec §11.3 P7 (KS-R7; KS1b nền Go §1). Proxy tra bảng bằng `r.URL.EscapedPath()`, đúng chuỗi reverse proxy ghi vào request-line gửi xuống upstream: Express và chi đều route trên path thô, nên `x%2Fimages` là **một** segment và `tre%65` không phải `tree`. Path request được tách theo luật riêng: phải bắt đầu bằng `/`, bỏ đúng **một** `/` cuối, có segment rỗng thì không khớp rule nào (kể cả `*`) và trả `Rule{Mode: ModeNest}`. Pattern của rule vẫn `Trim` như `parseRules`. Chốt golden đổi sang cùng định nghĩa. Một test khoá tiền đề "upstream nhận `EscapedPath()+?RawQuery`", căn cứ để đóng ruling key rate limit từ 1a.

**Files:**
- Modify: `internal/proxy/routes.go` (doc `Match`; `Match` gọi `tachPath`; thêm `tachPath`)
- Modify: `internal/proxy/proxy.go` (`ServeHTTP` truyền `r.URL.EscapedPath()`)
- Modify: `cmd/api/golden_fixture_test.go` (`ruleThieuGoldenFixture` dùng `u.EscapedPath()`; thêm một ca test)
- Modify: `cmd/api/router_test.go` (chỉ sửa comment `shapeOf`)
- Test: `internal/proxy/routes_test.go` (import `net/http`, thêm test cuối file), `internal/proxy/proxy_rewrite_test.go` (tách `quaProxyRule`), Create `internal/proxy/proxy_path_test.go`

**Interfaces:**
- Consumes: `(*Table).Match(method, path string) Rule`, `New(table, nestURL, goURL, mirrorSecret, diff, logger)`; helper test sẵn có `quaProxy`, `cacMode`, `upstreamNhan`, `newRecordingUpstream`, `tableWithMode`, `writeTemp`, `testMirrorSecret`, `silentLogger`; `ruleThieuGoldenFixture`, `assertViolations` (cmd/api).
- Produces:
  - `(*Table).Match(method, path string) Rule`: giữ chữ ký; `path` là **dạng escape**.
  - `func tachPath(path string) (segs []string, ok bool)` (không export).
  - Helper test: `func quaProxyRule(t *testing.T, match string, mode Mode, req *http.Request) []upstreamNhan`.

- [ ] **Step 1: Viết test đỏ**

`cmd/api/golden_fixture_test.go` — khối 1/1. Thay:

````go
		},
		{
			name: "sai method không phủ rule",
			yaml: `
````

Bằng:

````go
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
````

Tạo `internal/proxy/proxy_path_test.go`:

````go
package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestProxy_KhopRuleTrenEscapedPath (P7): ServeHTTP tra bảng bằng
// r.URL.EscapedPath(), không phải r.URL.Path đã decode. tre%65 và
// categories%2Ftree decode ra đúng "tree", nhưng Express và chi (sau
// RoutePath) đều so trên path thô nên không coi chúng là route tree: chúng
// phải về Nest, không đi Go.
func TestProxy_KhopRuleTrenEscapedPath(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream("nest-response").handler())
	t.Cleanup(nest.Close)
	goSrv := httptest.NewServer(newRecordingUpstream("go-response").handler())
	t.Cleanup(goSrv.Close)
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`), nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	tests := []struct{ path, want string }{
		{"/api/v1/categories/tree", "go-response"},
		{"/api/v1/categories/tree/", "go-response"},
		{"/api/v1/categories/tre%65", "nest-response"},
		{"/api/v1/categories%2Ftree", "nest-response"},
		{"/api/v1/categories/tree//", "nest-response"},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if got := rec.Body.String(); got != tc.want {
			t.Errorf("GET %s: client nhận %q, muốn %q", tc.path, got, tc.want)
		}
	}
}

// TestProxy_UpstreamNhanEscapedPath (spec §11.3; KS1b nền Go §1.3, §4): khoá
// TIỀN ĐỀ của quyết định "key rate limit giữ EscapedPath()". ReverseProxy ghi
// request-line xuống upstream bằng URL.RequestURI() = EscapedPath() + "?" +
// RawQuery, nên Nest đứng sau proxy thấy req.path ở dạng escape, trùng với
// cái Go dùng làm key. Đúng ở cả ba reverse proxy (nest, go, mirror). Go đổi
// cách ghi request-line thì test này đỏ, và quyết định trên phải xét lại.
func TestProxy_UpstreamNhanEscapedPath(t *testing.T) {
	tests := []struct{ vao, muon string }{
		{"/api/v1/shops/{a}?q=1", "/api/v1/shops/%7Ba%7D?q=1"},
		{"/api/v1/shops/a|b", "/api/v1/shops/a%7Cb"},
		{"/api/v1/shops/é", "/api/v1/shops/%C3%A9"},
		{"/api/v1/shops/a#b?c", "/api/v1/shops/a%23b?c"},
		{"/api/v1/shops/%7e", "/api/v1/shops/%7e"},
		{"/api/v1/shops/a;b?x=1;y=2", "/api/v1/shops/a;b?x=1;y=2"},
	}
	for _, mode := range cacMode {
		for _, tc := range tests {
			t.Run(string(mode)+" "+tc.vao, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, tc.vao, nil)
				tuTinh := req.URL.EscapedPath()
				if req.URL.RawQuery != "" {
					tuTinh += "?" + req.URL.RawQuery
				}
				if tuTinh != tc.muon {
					t.Fatalf("EscapedPath()+?RawQuery của request vào = %q, bảng ghi %q", tuTinh, tc.muon)
				}
				for _, u := range quaProxyRule(t, "GET /api/v1/shops/{id}", mode, req) {
					if u.req.RequestURI != tc.muon {
						t.Errorf("%s nhận request-line %q, muốn %q", u.ten, u.req.RequestURI, tc.muon)
					}
				}
			})
		}
	}
}
````

`internal/proxy/proxy_rewrite_test.go` — khối 1/2. Thay:

````go
func quaProxy(t *testing.T, mode Mode, req *http.Request) []upstreamNhan {
	t.Helper()
	nestUp := newRecordingUpstream("nest-response")
	nest := httptest.NewServer(nestUp.handler())
````

Bằng:

````go
func quaProxy(t *testing.T, mode Mode, req *http.Request) []upstreamNhan {
	t.Helper()
	return quaProxyRule(t, "GET /api/v1/products", mode, req)
}

// quaProxyRule như quaProxy, với mẫu rule cho trước thay cho
// "GET /api/v1/products". req phải khớp rule đó.
func quaProxyRule(t *testing.T, match string, mode Mode, req *http.Request) []upstreamNhan {
	t.Helper()
	nestUp := newRecordingUpstream("nest-response")
	nest := httptest.NewServer(nestUp.handler())
````

`internal/proxy/proxy_rewrite_test.go` — khối 2/2. Thay:

````go
	t.Cleanup(goSrv.Close)

	tbl := tableWithMode(t, fmt.Sprintf(`- match: "GET /api/v1/products"
  mode: %s
- match: "*"
  mode: nest
`, mode))
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
````

Bằng:

````go
	t.Cleanup(goSrv.Close)

	tbl := tableWithMode(t, fmt.Sprintf(`- match: %q
  mode: %s
- match: "*"
  mode: nest
`, match, mode))
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())
	if err != nil {
````

`internal/proxy/routes_test.go` — khối 1/2. Thay:

````go

import (
	"os"
	"path/filepath"
````

Bằng:

````go

import (
	"net/http"
	"os"
	"path/filepath"
````

`internal/proxy/routes_test.go` — khối 2/2. Thay:

````go
		t.Errorf("rule HEAD đặt sau: Match(HEAD) = %+v, muốn rule GET (khớp trước) mode shadow", got)
	}
}
````

Bằng:

````go
		t.Errorf("rule HEAD đặt sau: Match(HEAD) = %+v, muốn rule GET (khớp trước) mode shadow", got)
	}
}

// TestTable_Match_TrenEscapedPath (P7, KS-R7): Match nhận path ở dạng ESCAPE
// (r.URL.EscapedPath()) và so từng segment NGUYÊN VĂN, như Express so route
// trên pathname thô:
//   - "%2F" nằm trong MỘT segment: /products/x%2Fimages là {id}="x%2Fimages"
//     (chi và Express cùng route vào detail), không phải rule images;
//   - segment escape không được decode: tre%65 không phải tree;
//   - chỉ bỏ đúng MỘT "/" cuối;
//   - segment rỗng ("//" ở đầu, giữa hay cuối) và path không bắt đầu bằng "/"
//     không khớp rule nào, kể cả "*": trả Rule{Mode: ModeNest};
//   - vì vậy placeholder không bao giờ khớp segment rỗng.
func TestTable_Match_TrenEscapedPath(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{productId}/images"
  mode: shadow
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	tests := []struct {
		path string
		want string // Rule.Match muốn nhận; "" nghĩa là Rule{Mode: ModeNest}
	}{
		{"/api/v1/products/7c9e6679/images", "GET /api/v1/products/{productId}/images"},
		{"/api/v1/products/x%2Fimages", "GET /api/v1/products/{id}"},
		{"/api/v1/products/%7Ba%7D", "GET /api/v1/products/{id}"},
		{"/api/v1/categories/tree", "GET /api/v1/categories/tree"},
		{"/api/v1/categories/tree/", "GET /api/v1/categories/tree"},
		{"/api/v1/categories/tre%65", "*"},
		{"/api/v1/categories%2Ftree", "*"},
		{"/api/v1/categories/tree//", ""},
		{"//api/v1/categories/tree", ""},
		{"api/v1/categories/tree", ""},
		{"/api/v1/products//images", ""},
		{"/", ""},
		{"", ""},
	}
	for _, tc := range tests {
		got := tbl.Match(http.MethodGet, tc.path)
		if tc.want == "" {
			if got != (Rule{Mode: ModeNest}) {
				t.Errorf("Match(GET %q) = %+v, muốn Rule{Mode: ModeNest}", tc.path, got)
			}
			continue
		}
		if got.Match != tc.want {
			t.Errorf("Match(GET %q) = %+v, muốn rule %q", tc.path, got, tc.want)
		}
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1`

Expected: FAIL. Table còn `Trim` mọi `/` và placeholder khớp segment rỗng; proxy còn tra bằng `r.URL.Path` đã decode; chốt golden còn dùng `u.Path`. `TestProxy_UpstreamNhanEscapedPath` **xanh ngay** (nó khoá hành vi sẵn có của `ReverseProxy`, không đổi ở task này):

```
--- FAIL: TestProxy_KhopRuleTrenEscapedPath (0.00s)
    proxy_path_test.go:38: GET /api/v1/categories/tre%65: client nhận "go-response", muốn "nest-response"
    proxy_path_test.go:38: GET /api/v1/categories%2Ftree: client nhận "go-response", muốn "nest-response"
    proxy_path_test.go:38: GET /api/v1/categories/tree//: client nhận "go-response", muốn "nest-response"
--- FAIL: TestTable_Match_TrenEscapedPath (0.00s)
    routes_test.go:349: Match(GET "/api/v1/categories/tree//") = {Match:GET /api/v1/categories/tree Method:GET Path:/api/v1/categories/tree Mode:go}, muốn Rule{Mode: ModeNest}
    routes_test.go:349: Match(GET "//api/v1/categories/tree") = {Match:GET /api/v1/categories/tree Method:GET Path:/api/v1/categories/tree Mode:go}, muốn Rule{Mode: ModeNest}
    routes_test.go:349: Match(GET "api/v1/categories/tree") = {Match:GET /api/v1/categories/tree Method:GET Path:/api/v1/categories/tree Mode:go}, muốn Rule{Mode: ModeNest}
    routes_test.go:349: Match(GET "/api/v1/products//images") = {Match:GET /api/v1/products/{productId}/images Method:GET Path:/api/v1/products/{productId}/images Mode:shadow}, muốn Rule{Mode: ModeNest}
    routes_test.go:349: Match(GET "/") = {Match:* Method: Path: Mode:nest}, muốn Rule{Mode: ModeNest}
    routes_test.go:349: Match(GET "") = {Match:* Method: Path: Mode:nest}, muốn Rule{Mode: ModeNest}
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.930s
--- FAIL: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu (0.00s)
    --- FAIL: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_so_theo_EscapedPath_như_proxy:_%2F_không_tách_segment (0.00s)
        golden_fixture_test.go:318: số vi phạm = 0, muốn 1
             got: []
            want: ["rule \"GET /api/v1/x/{id}/y\" mode shadow"]
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.810s
FAIL
```

- [ ] **Step 3: Cài đặt**

`cmd/api/golden_fixture_test.go` — khối 1/2. Thay:

````go
// ruleThieuGoldenFixture trả vi phạm: rule mode shadow/go của tbl mà không
// request nào trong reqs khớp. "Khớp" là CHÍNH tbl.Match trên (method, path
// bỏ query) — đúng lời gọi proxy dùng để chọn rule cho một request
// (proxy.go: p.table.Match(r.Method, r.URL.Path)): rule đầu tiên thắng, HEAD
// theo rule GET, bỏ "/" hai đầu. Nhờ vậy golden của một path mà rule đứng
// trước "nuốt" mất không được tính cho rule sau. Path golden không parse
// được là vi phạm, không bị bỏ qua.
func ruleThieuGoldenFixture(tbl *proxy.Table, reqs []golden.Request) []string {
	var bad []string
````

Bằng:

````go
// ruleThieuGoldenFixture trả vi phạm: rule mode shadow/go của tbl mà không
// request nào trong reqs khớp. "Khớp" là CHÍNH tbl.Match trên (method, path
// dạng escape bỏ query) — đúng lời gọi proxy dùng để chọn rule cho một
// request (proxy.go: p.table.Match(r.Method, r.URL.EscapedPath())): rule đầu
// tiên thắng, HEAD theo rule GET, bỏ một "/" cuối, "%2F" không tách segment.
// Nhờ vậy golden của một path mà rule đứng trước "nuốt" mất không được tính
// cho rule sau. Path golden không parse được là vi phạm, không bị bỏ qua.
func ruleThieuGoldenFixture(tbl *proxy.Table, reqs []golden.Request) []string {
	var bad []string
````

`cmd/api/golden_fixture_test.go` — khối 2/2. Thay:

````go
			continue
		}
		phu[tbl.Match(r.Method, u.Path)] = true
	}
	for _, rule := range tbl.Rules() {
````

Bằng:

````go
			continue
		}
		phu[tbl.Match(r.Method, u.EscapedPath())] = true
	}
	for _, rule := range tbl.Rules() {
````

`cmd/api/router_test.go` — khối 1/1. Thay:

````go
}

// shapeOf chuẩn hoá một path về "hình dạng" để so rule routes.yaml với
// pattern chi: bỏ "/" hai đầu rồi tách segment — ĐÚNG như proxy.Table.Mode
// (strings.Trim(path, "/")), vì câu hỏi là "path proxy đẩy sang Go có route
// Go không" — và mọi segment trọn vẹn dạng {…} (proxy: {id}; chi: {id} hay
// {id:regex}) thành "{}", vì tên param hai bên không cần trùng.
//
// Hệ quả CÓ CHỦ Ý: "/x" và "/x/" cùng hình dạng (proxy coi là một). Việc chi
````

Bằng:

````go
}

// shapeOf chuẩn hoá một PATTERN về "hình dạng" để so rule routes.yaml với
// pattern chi: bỏ "/" hai đầu rồi tách segment — pattern của rule được Trim
// như parseRules (strings.Trim(path, "/")); path REQUEST thì proxy tách khác
// (proxy.Table.Match), nhưng ở đây chỉ so pattern với pattern — và mọi
// segment trọn vẹn dạng {…} (proxy: {id}; chi: {id} hay {id:regex}) thành
// "{}", vì tên param hai bên không cần trùng.
//
// Hệ quả CÓ CHỦ Ý: "/x" và "/x/" cùng hình dạng (proxy coi là một). Việc chi
````

`internal/proxy/proxy.go` — khối 1/1. Thay:

````go
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rule := p.table.Match(r.Method, r.URL.Path)
	switch rule.Mode {
	case ModeGo:
````

Bằng:

````go
}

// ServeHTTP tra bảng bằng r.URL.EscapedPath() (spec §11.3 P7): đúng chuỗi
// mà reverse proxy ghi vào request-line gửi xuống upstream, nên rule khớp
// trên cùng path mà Nest và Go sẽ route.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rule := p.table.Match(r.Method, r.URL.EscapedPath())
	switch rule.Mode {
	case ModeGo:
````

`internal/proxy/routes.go` — khối 1/4. Thay:

````go
// Rule{Mode: ModeNest}: mặc định an toàn về NestJS, không phải Go.
//
// Proxy dùng Rule.Match (mẫu, vd "GET /api/v1/products/{id}") làm khoá
// thống kê của differ, để báo cáo đếm theo route chứ không theo URL cụ thể
````

Bằng:

````go
// Rule{Mode: ModeNest}: mặc định an toàn về NestJS, không phải Go.
//
// path phải ở dạng ESCAPE — r.URL.EscapedPath(), không phải r.URL.Path đã
// decode (spec §11.3 P7, KS-R7). Express so route trên pathname thô và chi
// (sau middleware.RoutePath) cũng vậy: "x%2Fimages" là MỘT segment, "tre%65"
// không phải "tree". Tách path theo tachPath: mỗi segment so nguyên văn.
// Path có segment rỗng không khớp rule nào, kể cả "*".
//
// Proxy dùng Rule.Match (mẫu, vd "GET /api/v1/products/{id}") làm khoá
// thống kê của differ, để báo cáo đếm theo route chứ không theo URL cụ thể
````

`internal/proxy/routes.go` — khối 2/4. Thay:

````go
		return Rule{Mode: ModeNest}
	}
	got := strings.Split(strings.Trim(path, "/"), "/")
	for i := range *rules {
		r := &(*rules)[i]
````

Bằng:

````go
		return Rule{Mode: ModeNest}
	}
	got, ok := tachPath(path)
	if !ok {
		return Rule{Mode: ModeNest}
	}
	for i := range *rules {
		r := &(*rules)[i]
````

`internal/proxy/routes.go` — khối 3/4. Thay:

````go
		for i, seg := range r.segs {
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
				continue // placeholder khớp mọi giá trị
			}
			if seg != got[i] {
````

Bằng:

````go
		for i, seg := range r.segs {
			if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
				continue // placeholder khớp mọi segment (tachPath đã loại segment rỗng)
			}
			if seg != got[i] {
````

`internal/proxy/routes.go` — khối 4/4. Thay:

````go
}

// methodKhop: rule khớp đúng method của nó; riêng rule GET khớp cả request
// HEAD (spec §5 P5, S13), vì Express trả HEAD bằng handler GET và Go dùng
````

Bằng:

````go
}

// tachPath tách path request (dạng escape) thành segment như path-to-regexp
// của Express so route (KS1b nền Go §1.1): path phải bắt đầu bằng "/"; bỏ
// đúng MỘT "/" cuối (Express nhận một "/" cuối, không nhận "//"); rồi tách
// theo "/". ok = false khi path không bắt đầu bằng "/" hoặc có segment rỗng
// ("//" ở bất kỳ đâu, hay path chỉ là "/"): Express không khớp segment rỗng
// vào param nào, nên placeholder {x} cũng không được khớp.
//
// Khác pattern của rule: pattern vẫn chuẩn hoá bằng strings.Trim như
// parseRules, để rule cũ kiểu "POST /api/v1/cart/" không đổi nghĩa.
func tachPath(path string) (segs []string, ok bool) {
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return nil, false
	}
	segs = strings.Split(strings.TrimSuffix(rest, "/"), "/")
	for _, s := range segs {
		if s == "" {
			return nil, false
		}
	}
	return segs, true
}

// methodKhop: rule khớp đúng method của nó; riêng rule GET khớp cả request
// HEAD (spec §5 P5, S13), vì Express trả HEAD bằng handler GET và Go dùng
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)' | grep -E 'FAIL|EscapedPath|BatDuocRuleThieu|^ok'`

Expected (không có dòng `FAIL`):

```
--- PASS: TestProxy_KhopRuleTrenEscapedPath (0.00s)
--- PASS: TestProxy_UpstreamNhanEscapedPath (0.01s)
--- PASS: TestTable_Match_TrenEscapedPath (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.934s
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	1.783s
```

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add cmd/api/golden_fixture_test.go cmd/api/router_test.go internal/proxy/proxy.go internal/proxy/proxy_path_test.go internal/proxy/proxy_rewrite_test.go internal/proxy/routes.go internal/proxy/routes_test.go
git commit -F - <<'EOF'
feat(proxy): P7 — Table so khớp trên EscapedPath

- Proxy tra bảng bằng r.URL.EscapedPath(), đúng chuỗi reverse proxy ghi
  vào request-line gửi xuống upstream; Express và chi cũng route trên path
  thô, nên "x%2Fimages" là một segment và "tre%65" không phải "tree".
- tachPath: path phải bắt đầu bằng "/", bỏ đúng một "/" cuối; segment rỗng
  thì không khớp rule nào (kể cả "*"), trả Rule{Mode: ModeNest}. Pattern
  của rule vẫn Trim như parseRules.
- Chốt golden (ruleThieuGoldenFixture) cũng dùng EscapedPath.
- Test khoá tiền đề "upstream nhận EscapedPath()+?RawQuery" ở cả ba
  reverse proxy, với {a}, a|b, é, a#b, %7e, a;b (spec §11.3).

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---

### Task 2: P8 + P9 — rule nest không phân biệt hoa thường, cấm `*` shadow/go, rule `/shops/me`

Spec §11.3 P8, P9 (KS1b nền Go §2, §7d). Probe: `/shops/ME` ở Nest trả 401 vì Express so route không phân biệt hoa thường và khớp `@Get('me')`. Rule mode `nest` vì vậy so literal bằng `strings.EqualFold` (segment ở dạng escape nên chỉ gồm ASCII); rule shadow/go vẫn phân biệt hoa thường (ID-003). `parseRules` từ chối `*` khi mode khác `nest`, nên cả `LoadRoutes` lẫn `Reload` (SIGHUP) đều không nạp được. `routes.yaml` thêm `GET /api/v1/shops/me → nest` trước `*`; khi Task 14 thêm `GET /api/v1/shops/{id}`, rule đó phải đứng **sau** rule này.

**Files:**
- Modify: `internal/proxy/routes.go` (`parseRules` chặn `*` khác nest; `Match` so literal qua `literalKhop`; thêm `literalKhop`)
- Modify: `routes.yaml` (rule `GET /api/v1/shops/me` mode nest, trước `*`)
- Test: `internal/proxy/routes_test.go` (`TestTable_Match_TraVeRule` đổi `*` sang nest; thêm 3 test cuối file), `cmd/api/router_test.go` (ca `* go` của luật (a) tách thành test riêng)

**Interfaces:**
- Consumes: `tachPath`, `(*Table).Match` (Task 1); `uncoveredRules`, `walkRoutes`, `buildMux`, `testDeps`, `assertViolations` (cmd/api, sẵn có).
- Produces:
  - `func literalKhop(mode Mode, ruleSeg, reqSeg string) bool` (không export).
  - `parseRules` trả lỗi `rule "*" mode <mode>: wildcard chỉ được ở mode nest — …` khi `*` ở mode shadow/go.

- [ ] **Step 1: Viết test đỏ**

`cmd/api/router_test.go` — khối 1/2. Thay:

````go
			want: []string{`"GET /api/v1/health/{kind}" mode go`},
		},
		{
			name: "wildcard go không đối chiếu được bằng Walk",
			yaml: `
- match: "*"
  mode: go
`,
			want: []string{`"*" mode go`},
		},
	}
	for _, tc := range tests {
````

Bằng:

````go
			want: []string{`"GET /api/v1/health/{kind}" mode go`},
		},
	}
	for _, tc := range tests {
````

`cmd/api/router_test.go` — khối 2/2. Thay:

````go
			assertViolations(t, uncoveredRules(tbl.Rules(), walked), tc.want)
		})
	}
}

// ---------------------------------------------------------------------------
````

Bằng:

````go
			assertViolations(t, uncoveredRules(tbl.Rules(), walked), tc.want)
		})
	}
}

// "*" ở mode go: proxy.LoadRoutes đã từ chối nạp (P9, spec §11.3), nên
// routes.yaml không bao giờ tới được luật (a) với rule đó. Nhánh wildcard của
// uncoveredRules vẫn giữ làm lớp phòng thủ thứ hai, kiểm bằng Rule dựng tay.
func TestRouter_WalkThayMoiRuleShadowGo_WildcardGo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "routes.yaml")
	if err := os.WriteFile(p, []byte("- match: \"*\"\n  mode: go\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := proxy.LoadRoutes(p); err == nil {
		t.Error(`LoadRoutes nạp được "*" mode go, muốn lỗi (P9)`)
	}
	walked := walkRoutes(t, buildMux(testDeps()))
	assertViolations(t, uncoveredRules([]proxy.Rule{{Match: "*", Mode: proxy.ModeGo}}, walked),
		[]string{`"*" mode go`})
}

// ---------------------------------------------------------------------------
````

`internal/proxy/routes_test.go` — khối 1/3. Thay:

````go
  mode: shadow
- match: "*"
  mode: go
`))
	if err != nil {
````

Bằng:

````go
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
````

`internal/proxy/routes_test.go` — khối 2/3. Thay:

````go
		{"GET", "/api/v1/products/7c9e6679",
			Rule{Match: "GET /api/v1/products/{id}", Method: "GET", Path: "/api/v1/products/{id}", Mode: ModeShadow}},
		{"POST", "/api/v1/products/7c9e6679", Rule{Match: "*", Mode: ModeGo}},
	}
	for _, tc := range tests {
````

Bằng:

````go
		{"GET", "/api/v1/products/7c9e6679",
			Rule{Match: "GET /api/v1/products/{id}", Method: "GET", Path: "/api/v1/products/{id}", Mode: ModeShadow}},
		{"POST", "/api/v1/products/7c9e6679", Rule{Match: "*", Mode: ModeNest}},
	}
	for _, tc := range tests {
````

`internal/proxy/routes_test.go` — khối 3/3. Thay:

````go
			t.Errorf("Match(GET %q) = %+v, muốn rule %q", tc.path, got, tc.want)
		}
	}
}
````

Bằng:

````go
			t.Errorf("Match(GET %q) = %+v, muốn rule %q", tc.path, got, tc.want)
		}
	}
}

// TestTable_RuleNestKhongPhanBietHoaThuong (P8, KS1b nền Go §2): Express so
// route không phân biệt hoa thường, nên Nest trả 401 cho /shops/ME (route
// @Get('me')). Rule mode nest vì vậy so literal không phân biệt hoa thường —
// chiều an toàn, chỉ đẩy thêm traffic về Nest. Rule shadow/go vẫn phân biệt
// (ID-003): biến thể hoa rơi xuống rule sau, cuối cùng về Nest qua "*".
// Literal so trên path escape nên "%6De" không phải "me" (Express cũng vậy).
func TestTable_RuleNestKhongPhanBietHoaThuong(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/shops/me"
  mode: nest
- match: "GET /api/v1/shops/{id}"
  mode: shadow
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	tests := []struct{ method, path, want string }{
		{"GET", "/api/v1/shops/me", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/ME", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/mE", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/me/", "GET /api/v1/shops/me"},
		{"HEAD", "/api/v1/shops/me", "GET /api/v1/shops/me"},
		{"GET", "/API/V1/Shops/Me", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/%6De", "GET /api/v1/shops/{id}"},
		{"GET", "/api/v1/shops/019ea7e7-5a6d-73e0-9dd1-5766fae854b3", "GET /api/v1/shops/{id}"},
		{"GET", "/API/v1/shops/019ea7e7-5a6d-73e0-9dd1-5766fae854b3", "*"},
		{"GET", "/api/v1/categories/TREE", "*"},
	}
	for _, tc := range tests {
		if got := tbl.Match(tc.method, tc.path); got.Match != tc.want {
			t.Errorf("Match(%s %s) = %+v, muốn rule %q", tc.method, tc.path, got, tc.want)
		}
	}

	// Thứ tự quyết định: {id} đứng trước thì nuốt /shops/me.
	nguoc, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/shops/{id}"
  mode: shadow
- match: "GET /api/v1/shops/me"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := nguoc.Match("GET", "/api/v1/shops/me"); got.Match != "GET /api/v1/shops/{id}" || got.Mode != ModeShadow {
		t.Errorf("{id} đứng trước: Match(GET /api/v1/shops/me) = %+v, muốn rule {id} mode shadow", got)
	}
}

// TestTable_WildcardChiDuocModeNest (P9, spec §1.2): "*" ở mode shadow/go
// đẩy MỌI path sang Go. parseRules từ chối, nên cả LoadRoutes lẫn Reload
// (SIGHUP) đều không nạp được; Reload lỗi thì giữ bảng cũ.
func TestTable_WildcardChiDuocModeNest(t *testing.T) {
	for _, mode := range []Mode{ModeShadow, ModeGo} {
		t.Run(string(mode), func(t *testing.T) {
			yaml := `
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: ` + string(mode) + "\n"
			_, err := LoadRoutes(writeTemp(t, yaml))
			if err == nil || !strings.Contains(err.Error(), `"*"`) || !strings.Contains(err.Error(), string(mode)) {
				t.Fatalf("LoadRoutes \"*\" mode %s: err = %v, muốn lỗi nêu \"*\" và mode", mode, err)
			}

			tbl := tableWithMode(t, `- match: "*"
  mode: nest
`)
			if err := tbl.Reload(writeTemp(t, yaml)); err == nil {
				t.Fatalf("Reload \"*\" mode %s: err = nil, muốn lỗi", mode)
			}
			if got := tbl.Match("GET", "/api/v1/cart"); got != (Rule{Match: "*", Mode: ModeNest}) {
				t.Errorf("sau Reload lỗi: Match = %+v, muốn bảng cũ (\"*\" nest)", got)
			}
		})
	}
}

// TestRoutesYAML_ShopsMeVeNest: routes.yaml THẬT phải đưa /shops/me (mọi
// hoa/thường, "/" cuối, HEAD) về Nest bằng rule riêng, để khi
// GET /api/v1/shops/{id} lên shadow/go thì /shops/me không bị nuốt.
func TestRoutesYAML_ShopsMeVeNest(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/shops/me"},
		{"GET", "/api/v1/shops/ME"},
		{"GET", "/api/v1/shops/me/"},
		{"HEAD", "/api/v1/shops/me"},
	} {
		got := tbl.Match(c.method, c.path)
		if got.Match != "GET /api/v1/shops/me" || got.Mode != ModeNest {
			t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule \"GET /api/v1/shops/me\" mode nest", c.method, c.path, got)
		}
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1`

Expected: FAIL. Literal còn phân biệt hoa thường với mọi mode, `*` shadow/go còn nạp được, `routes.yaml` chưa có rule `/shops/me`:

```
--- FAIL: TestTable_RuleNestKhongPhanBietHoaThuong (0.00s)
    routes_test.go:393: Match(GET /api/v1/shops/ME) = {Match:GET /api/v1/shops/{id} Method:GET Path:/api/v1/shops/{id} Mode:shadow}, muốn rule "GET /api/v1/shops/me"
    routes_test.go:393: Match(GET /api/v1/shops/mE) = {Match:GET /api/v1/shops/{id} Method:GET Path:/api/v1/shops/{id} Mode:shadow}, muốn rule "GET /api/v1/shops/me"
    routes_test.go:393: Match(GET /API/V1/Shops/Me) = {Match:* Method: Path: Mode:nest}, muốn rule "GET /api/v1/shops/me"
--- FAIL: TestTable_WildcardChiDuocModeNest (0.00s)
    --- FAIL: TestTable_WildcardChiDuocModeNest/shadow (0.00s)
        routes_test.go:425: LoadRoutes "*" mode shadow: err = <nil>, muốn lỗi nêu "*" và mode
    --- FAIL: TestTable_WildcardChiDuocModeNest/go (0.00s)
        routes_test.go:425: LoadRoutes "*" mode go: err = <nil>, muốn lỗi nêu "*" và mode
--- FAIL: TestRoutesYAML_ShopsMeVeNest (0.00s)
    routes_test.go:457: routes.yaml: Match(GET /api/v1/shops/me) = {Match:* Method: Path: Mode:nest}, muốn rule "GET /api/v1/shops/me" mode nest
    routes_test.go:457: routes.yaml: Match(GET /api/v1/shops/ME) = {Match:* Method: Path: Mode:nest}, muốn rule "GET /api/v1/shops/me" mode nest
    routes_test.go:457: routes.yaml: Match(GET /api/v1/shops/me/) = {Match:* Method: Path: Mode:nest}, muốn rule "GET /api/v1/shops/me" mode nest
    routes_test.go:457: routes.yaml: Match(HEAD /api/v1/shops/me) = {Match:* Method: Path: Mode:nest}, muốn rule "GET /api/v1/shops/me" mode nest
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.922s
--- FAIL: TestRouter_WalkThayMoiRuleShadowGo_WildcardGo (0.00s)
    router_test.go:391: LoadRoutes nạp được "*" mode go, muốn lỗi (P9)
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.741s
FAIL
```

- [ ] **Step 3: Cài đặt**

`internal/proxy/routes.go` — khối 1/3. Thay:

````go
		}
		if r.Match == "*" {
			r.wildAll = true
			// Judgement call (task-19): Match() trả rule ĐẦU TIÊN khớp, nên
````

Bằng:

````go
		}
		if r.Match == "*" {
			// P9 (spec §1.2, §11.3): allowlist TỪNG route — "*" ở mode
			// shadow/go đẩy MỌI path sang Go. Chặn ngay khi parse nên cả
			// LoadRoutes lẫn Reload (SIGHUP) đều từ chối, giữ bảng cũ.
			if r.Mode != ModeNest {
				return nil, fmt.Errorf("rule \"*\" mode %s: wildcard chỉ được ở mode nest — liệt kê từng route shadow/go", r.Mode)
			}
			r.wildAll = true
			// Judgement call (task-19): Match() trả rule ĐẦU TIÊN khớp, nên
````

`internal/proxy/routes.go` — khối 2/3. Thay:

````go
				continue // placeholder khớp mọi segment (tachPath đã loại segment rỗng)
			}
			if seg != got[i] {
				ok = false
				break
````

Bằng:

````go
				continue // placeholder khớp mọi segment (tachPath đã loại segment rỗng)
			}
			if !literalKhop(r.Mode, seg, got[i]) {
				ok = false
				break
````

`internal/proxy/routes.go` — khối 3/3. Thay:

````go
	}
	return Rule{Mode: ModeNest}
}

````

Bằng:

````go
	}
	return Rule{Mode: ModeNest}
}

// literalKhop so một segment literal của rule với segment của request (P8,
// spec §11.3). Rule mode nest so KHÔNG phân biệt hoa thường, như Express
// (sensitive:false): Nest trả 401 cho /shops/ME vì khớp route @Get('me').
// Chiều này an toàn — chỉ đẩy thêm traffic về Nest. Rule shadow/go vẫn phân
// biệt (ID-003): biến thể hoa rơi xuống rule sau, cuối cùng về Nest.
//
// Segment request ở dạng escape (EscapedPath) nên chỉ gồm byte ASCII:
// strings.EqualFold ở đây là so ASCII không phân biệt hoa thường; "%6De"
// không bằng "me", đúng như Express so trên path thô.
func literalKhop(mode Mode, ruleSeg, reqSeg string) bool {
	if mode == ModeNest {
		return strings.EqualFold(ruleSeg, reqSeg)
	}
	return ruleSeg == reqSeg
}

````

`routes.yaml` — khối 1/1. Thay:

````yaml
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
````

Bằng:

````yaml
- match: "GET /api/v1/categories/tree"
  mode: go
# Nest khai @Get('me') TRƯỚC @Get(':id') (shop.controller.ts:24,107), nên
# /shops/me (mọi hoa/thường — rule nest so không phân biệt hoa thường, P8)
# là route "me" cần JWT, không phải shop id. Rule này phải đứng TRƯỚC
# GET /api/v1/shops/{id} khi route đó lên shadow/go (spec §11.3).
- match: "GET /api/v1/shops/me"
  mode: nest
- match: "*"
  mode: nest
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)' | grep -E 'FAIL|HoaThuong|Wildcard|ShopsMe|Match_TraVeRule|^ok'`

Expected (không có dòng `FAIL`):

```
--- PASS: TestTable_KhopCuThePhaiThangWildcard (0.00s)
--- PASS: TestTable_WildcardKhongPhaiCuoiCung (0.00s)
--- PASS: TestTable_Match_TraVeRule (0.00s)
--- PASS: TestTable_RuleNestKhongPhanBietHoaThuong (0.00s)
--- PASS: TestTable_WildcardChiDuocModeNest (0.00s)
--- PASS: TestRoutesYAML_ShopsMeVeNest (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.922s
--- PASS: TestRouter_WalkThayMoiRuleShadowGo_WildcardGo (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	1.780s
```

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add cmd/api/router_test.go internal/proxy/routes.go internal/proxy/routes_test.go routes.yaml
git commit -F - <<'EOF'
feat(proxy): P8 + P9 — rule nest không phân biệt hoa thường, cấm "*" shadow/go, rule /shops/me

- Rule mode nest so literal không phân biệt hoa thường (EqualFold trên
  path escape, tức ASCII), như Express: /shops/ME khớp @Get('me') và Nest
  trả 401. Rule shadow/go vẫn phân biệt hoa thường (ID-003).
- parseRules từ chối "*" ở mode shadow/go, nên LoadRoutes và Reload
  (SIGHUP) đều không nạp được; Reload lỗi giữ bảng cũ.
- routes.yaml thêm GET /api/v1/shops/me → nest, đặt trước "*" (và sẽ đứng
  trước GET /api/v1/shops/{id} khi route đó lên shadow).
- router_test: ca "* go" chuyển thành test riêng (LoadRoutes phải từ chối;
  nhánh wildcard của uncoveredRules kiểm bằng Rule dựng tay).

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---

### Task 3: `CompareSpec` trong rule, `Differ.Compare` nhận `Rule`

Spec §11.5 (KS1b nền Go §3.1–3.2). `routes.yaml` nhận `unordered:` (mỗi phần tử là chuỗi, nghĩa là `by: []`, hoặc `{path, by: [..]}`) và `volatile:` (danh sách đường) cạnh mỗi rule. `parseRules` dựng `*CompareSpec` và validate toàn-hoặc-không: đường sai cú pháp `^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*|\[\*\])*$`, `by` có tên rỗng, khai trùng (kể cả một đường vừa unordered vừa volatile), unordered lồng nhau, hay key lạ — đều làm cả file bị từ chối. File đọc strict (`KnownFields`), để key gõ sai như `volatil:` không bị bỏ qua trong im lặng. `Rule` mang `Spec *CompareSpec` nên vẫn so sánh được bằng `==`. `Differ.Compare` nhận nguyên `Rule` đã khớp: proxy không tra lại bảng trong goroutine mirror, nên Reload chen giữa không làm đọc nhầm Spec. Task này **chưa** đổi cách so của differ (Task 4).

**Files:**
- Create: `internal/proxy/spec.go` (`CompareSpec`, `ChuanHoaDuong`, `unorderedYAML`, `dungSpec`)
- Modify: `internal/proxy/routes.go` (field YAML `unordered`/`volatile`, `rule.spec`, `Rule.Spec`; `parseRules` đọc strict và gọi `dungSpec`; `snapshot` chép `Spec`)
- Modify: `internal/proxy/proxy.go` (interface `Differ`; `serveShadow(w, r, rule Rule)`)
- Modify: `internal/proxy/differ.go` (`Compare(rule Rule, …)` ghi `rule.Match`)
- Test: Create `internal/proxy/spec_test.go`; `internal/proxy/differ_test.go` (4 lời gọi `Compare`), `internal/proxy/proxy_match_test.go` (`fakeDiffer` nhận `Rule`; thêm 1 test), `cmd/api/golden_fixture_test.go` (lời gọi `Compare`)

**Interfaces:**
- Consumes: `parseRules`, `(*rule).snapshot`, `serveShadow`, `JSONDiffer.Compare` (sẵn có); `writeTemp`, `tableWithMode`, `shadowProxy`, `fakeDiffer`, `newRecordingUpstream` (test sẵn có).
- Produces:
  - `type CompareSpec struct { Unordered map[string][]string; Volatile map[string]bool }` — khoá là đường chuẩn hoá; `by` rỗng lưu là `[]string{}`.
  - `type Rule struct { Match, Method, Path string; Mode Mode; Spec *CompareSpec }`.
  - `type Differ interface { Compare(rule Rule, req *http.Request, nest, goResp *Captured) }`; `func (d *JSONDiffer) Compare(rule Rule, req *http.Request, nest, goResp *Captured)`.
  - `func ChuanHoaDuong(p string) string` — `[0-9]+` trong ngoặc vuông thành `[*]`.
  - Helper test: `diffCall.rule` có kiểu `Rule`.

- [ ] **Step 1: Viết test đỏ**

`cmd/api/golden_fixture_test.go` — khối 1/1. Thay:

````go
			var out bytes.Buffer
			req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
			proxy.NewDiffer(&out, nil).Compare("golden:"+id, req,
				&proxy.Captured{Status: muon.Status, Body: nestBody},
				&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
````

Bằng:

````go
			var out bytes.Buffer
			req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
			proxy.NewDiffer(&out, nil).Compare(proxy.Rule{Match: "golden:" + id}, req,
				&proxy.Captured{Status: muon.Status, Body: nestBody},
				&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
````

`internal/proxy/differ_test.go` — khối 1/4. Thay:

````go
	var buf bytes.Buffer
	d := newTestDiffer(&buf, ignore)
	d.Compare("GET /api/v1/x", httptest.NewRequest("GET", "/api/v1/x", nil), nest, goResp)
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
````

Bằng:

````go
	var buf bytes.Buffer
	d := newTestDiffer(&buf, ignore)
	d.Compare(Rule{Match: "GET /api/v1/x"}, httptest.NewRequest("GET", "/api/v1/x", nil), nest, goResp)
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
````

`internal/proxy/differ_test.go` — khối 2/4. Thay:

````go
	req := httptest.NewRequest("GET", "/api/v1/categories/tree?x=1", nil)
	req.Header.Set("X-Correlation-ID", "req-abc")
	d.Compare("GET /api/v1/categories/tree", req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)})
````

Bằng:

````go
	req := httptest.NewRequest("GET", "/api/v1/categories/tree?x=1", nil)
	req.Header.Set("X-Correlation-ID", "req-abc")
	d.Compare(Rule{Match: "GET /api/v1/categories/tree"}, req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)})
````

`internal/proxy/differ_test.go` — khối 3/4. Thay:

````go
	d := newTestDiffer(&buf, nil)
	for _, body := range []string{`{"a":1}`, `{"a":2}`, `{"a":1}`} {
		d.Compare("GET /api/v1/x", httptest.NewRequest("GET", "/api/v1/x", nil),
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(body)})
````

Bằng:

````go
	d := newTestDiffer(&buf, nil)
	for _, body := range []string{`{"a":1}`, `{"a":2}`, `{"a":1}`} {
		d.Compare(Rule{Match: "GET /api/v1/x"}, httptest.NewRequest("GET", "/api/v1/x", nil),
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(body)})
````

`internal/proxy/differ_test.go` — khối 4/4. Thay:

````go
		}
	}()
	d.Compare("GET /x", req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
````

Bằng:

````go
		}
	}()
	d.Compare(Rule{Match: "GET /x"}, req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
````

`internal/proxy/proxy_match_test.go` — khối 1/4. Thay:

````go
// diffCall là một lần proxy gọi Differ.Compare.
type diffCall struct {
	rule         string
	req          *http.Request
	nest, goResp *Captured
````

Bằng:

````go
// diffCall là một lần proxy gọi Differ.Compare.
type diffCall struct {
	rule         Rule
	req          *http.Request
	nest, goResp *Captured
````

`internal/proxy/proxy_match_test.go` — khối 2/4. Thay:

````go
func newFakeDiffer() *fakeDiffer { return &fakeDiffer{calls: make(chan diffCall, 16)} }

func (f *fakeDiffer) Compare(rule string, req *http.Request, nest, goResp *Captured) {
	f.calls <- diffCall{rule: rule, req: req, nest: nest, goResp: goResp}
}
````

Bằng:

````go
func newFakeDiffer() *fakeDiffer { return &fakeDiffer{calls: make(chan diffCall, 16)} }

func (f *fakeDiffer) Compare(rule Rule, req *http.Request, nest, goResp *Captured) {
	f.calls <- diffCall{rule: rule, req: req, nest: nest, goResp: goResp}
}
````

`internal/proxy/proxy_match_test.go` — khối 3/4. Thay:

````go
		t.Fatal("HEAD tới route shadow không được mirror trong 2s")
	}
	if c := d.cho(t); c.rule != "GET /api/v1/products" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products", c.rule)
	}
}
````

Bằng:

````go
		t.Fatal("HEAD tới route shadow không được mirror trong 2s")
	}
	if c := d.cho(t); c.rule.Match != "GET /api/v1/products" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products", c.rule.Match)
	}
}
````

`internal/proxy/proxy_match_test.go` — khối 4/4. Thay:

````go

	c := d.cho(t)
	if c.rule != "GET /api/v1/products/{id}" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products/{id}", c.rule)
	}
	if got := c.req.URL.RequestURI(); got != "/api/v1/products/7c9e6679?x=1" {
		t.Errorf("differ nhận request %q, muốn /api/v1/products/7c9e6679?x=1", got)
	}
}
````

Bằng:

````go

	c := d.cho(t)
	if c.rule.Match != "GET /api/v1/products/{id}" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products/{id}", c.rule.Match)
	}
	if got := c.req.URL.RequestURI(); got != "/api/v1/products/7c9e6679?x=1" {
		t.Errorf("differ nhận request %q, muốn /api/v1/products/7c9e6679?x=1", got)
	}
}

// TestProxy_TruyenRuleDaKhopChoDiffer (spec §11.5): differ nhận NGUYÊN Rule
// đã khớp lúc request tới, kể cả Spec. Proxy không tra lại bảng trong
// goroutine mirror, nên một lần Reload (SIGHUP) chen vào giữa lúc khớp rule
// và lúc so cũng không làm differ đọc nhầm Spec của bảng mới.
func TestProxy_TruyenRuleDaKhopChoDiffer(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream(`{"from":"nest"}`).handler())
	t.Cleanup(nest.Close)
	choReload := make(chan struct{})
	goSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-choReload
		_, _ = w.Write([]byte(`{"from":"go"}`))
	}))
	t.Cleanup(goSrv.Close)
	tbl := tableWithMode(t, `- match: "GET /api/v1/x/{id}"
  mode: shadow
  volatile: [data.cu]
`)
	d := newFakeDiffer()
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	daKhop := tbl.Match(http.MethodGet, "/api/v1/x/7")

	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/x/7", nil))
	if err := tbl.Reload(writeTemp(t, `- match: "GET /api/v1/x/{id}"
  mode: shadow
  volatile: [data.moi]
`)); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	close(choReload)

	c := d.cho(t)
	if c.rule != daKhop {
		t.Errorf("differ nhận rule %+v, muốn đúng rule đã khớp %+v", c.rule, daKhop)
	}
	if c.rule.Spec == nil || !c.rule.Spec.Volatile["data.cu"] || c.rule.Spec.Volatile["data.moi"] {
		t.Errorf("differ nhận Spec %+v, muốn Spec của bảng lúc khớp (volatile data.cu)", c.rule.Spec)
	}
}
````

Tạo `internal/proxy/spec_test.go`:

````go
package proxy

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseRules_CompareSpec (spec §11.5): unordered/volatile khai cạnh rule
// trong routes.yaml. `unordered` nhận chuỗi (viết tắt của by: []) hoặc
// {path, by}; `volatile` là danh sách đường. Rule không khai gì có Spec nil.
func TestParseRules_CompareSpec(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/categories/{id}/descendants"
  mode: shadow
  unordered:
    - path: data
      by: [depth]
- match: "GET /api/v1/products/{productId}/images"
  mode: shadow
  unordered: [{path: data, by: [position, createdAt]}]
  volatile: [data.viewedAt, "data.skus[*].soldCount"]
- match: "GET /api/v1/x"
  mode: shadow
  unordered: [data.a, data.b]
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	want := []*CompareSpec{
		{Unordered: map[string][]string{"data": {"depth"}}},
		{
			Unordered: map[string][]string{"data": {"position", "createdAt"}},
			Volatile:  map[string]bool{"data.viewedAt": true, "data.skus[*].soldCount": true},
		},
		{Unordered: map[string][]string{"data.a": {}, "data.b": {}}},
		nil,
		nil,
	}
	rules := tbl.Rules()
	for i, r := range rules {
		if !reflect.DeepEqual(r.Spec, want[i]) {
			t.Errorf("rule %q: Spec = %+v, muốn %+v", r.Match, r.Spec, want[i])
		}
	}

	// Match trả cùng Rule (cùng con trỏ Spec) với Rules(): Rule vẫn so sánh
	// được bằng == và làm khoá map (golden_fixture_test dùng map[proxy.Rule]bool).
	got := tbl.Match("GET", "/api/v1/products/7c9e6679/images")
	if got != rules[1] {
		t.Errorf("Match = %+v, muốn đúng Rules()[1] = %+v", got, rules[1])
	}
	if phu := map[Rule]bool{got: true}; !phu[rules[1]] {
		t.Error("Rule không dùng được làm khoá map")
	}
}

// TestParseRules_CompareSpecSai: validate toàn-hoặc-không ngay trong
// parseRules. Mỗi ca sai làm cả file bị từ chối, kèm lý do.
func TestParseRules_CompareSpecSai(t *testing.T) {
	tests := []struct{ ten, spec, loi string }{
		{"đường kết thúc bằng chấm", `volatile: [data.]`, `"data." sai cú pháp`},
		{"chỉ số cụ thể thay vì [*]", `volatile: ["data[0].x"]`, `"data[0].x" sai cú pháp`},
		{"bắt đầu bằng số", `unordered: [1data]`, `"1data" sai cú pháp`},
		{"hai chấm liền", `volatile: [data..x]`, `"data..x" sai cú pháp`},
		{"ngoặc không đóng", `unordered: ["data[*"]`, `"data[*" sai cú pháp`},
		{"đường rỗng", `unordered: [{by: [depth]}]`, `"" sai cú pháp`},
		{"by có tên rỗng", `unordered: [{path: data, by: [depth, ""]}]`, `by có tên field rỗng`},
		{"unordered khai trùng", `unordered: [data, {path: data, by: [depth]}]`, `"data" khai trùng`},
		{"volatile khai trùng", `volatile: [data.a, data.a]`, `"data.a" khai trùng`},
		{"một đường vừa unordered vừa volatile", "unordered: [data.a]\n  volatile: [data.a]", `"data.a" khai trùng`},
		{"unordered lồng nhau", `unordered: [data, "data[*].skus"]`, `"data[*].skus" nằm trong unordered "data"`},
		{"unordered lồng nhau, khai con trước", `unordered: [data.a.b, data.a]`, `"data.a.b" nằm trong unordered "data.a"`},
		{"key lạ trong phần tử unordered", `unordered: [{path: data, bye: [depth]}]`, `"bye"`},
		{"phần tử unordered là mảng", `unordered: [[data]]`, `chuỗi hoặc {path, by}`},
		{"key lạ ở rule", `volatil: [data.a]`, `volatil`},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			_, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "GET /api/v1/x"
  mode: shadow
  `+tc.spec+`
- match: "*"
  mode: nest
`))
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("err = %v, muốn lỗi chứa %q", err, tc.loi)
			}
		})
	}
}

// TestTable_ReloadSpecSai_GiuBangCu: routes.yaml sửa spec sai lúc SIGHUP thì
// Reload lỗi và bảng cũ (kể cả Spec cũ) được giữ nguyên.
func TestTable_ReloadSpecSai_GiuBangCu(t *testing.T) {
	tbl := tableWithMode(t, `- match: "GET /api/v1/x"
  mode: shadow
  volatile: [data.a]
`)
	if err := tbl.Reload(writeTemp(t, `- match: "GET /api/v1/x"
  mode: shadow
  volatile: ["data[0]"]
`)); err == nil {
		t.Fatal("Reload với đường sai cú pháp: err = nil, muốn lỗi")
	}
	got := tbl.Match("GET", "/api/v1/x")
	if got.Spec == nil || !got.Spec.Volatile["data.a"] {
		t.Errorf("sau Reload lỗi: Spec = %+v, muốn Spec cũ (volatile data.a)", got.Spec)
	}
}

// TestChuanHoaDuong: đường cụ thể differ sinh ra (chỉ số mảng thật) được đưa
// về dạng khai trong routes.yaml trước khi tra unordered/volatile.
func TestChuanHoaDuong(t *testing.T) {
	tests := []struct{ vao, ra string }{
		{"data", "data"},
		{"data[0]", "data[*]"},
		{"data.skus[12].inventory.updatedAt", "data.skus[*].inventory.updatedAt"},
		{"data[3][10]", "data[*][*]"},
		{"data.skus[*].soldCount", "data.skus[*].soldCount"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := ChuanHoaDuong(tc.vao); got != tc.ra {
			t.Errorf("ChuanHoaDuong(%q) = %q, muốn %q", tc.vao, got, tc.ra)
		}
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1`

Expected: FAIL build — `CompareSpec`, `Rule.Spec`, `ChuanHoaDuong` chưa có; `Differ.Compare` còn nhận `string`:

```
# github.com/ddevtk/flash-sale-golang/internal/proxy [github.com/ddevtk/flash-sale-golang/internal/proxy.test]
internal/proxy/differ_test.go:49:12: cannot use Rule{…} (value of struct type Rule) as string value in argument to d.Compare
internal/proxy/differ_test.go:94:12: cannot use Rule{…} (value of struct type Rule) as string value in argument to d.Compare
internal/proxy/differ_test.go:111:13: cannot use Rule{…} (value of struct type Rule) as string value in argument to d.Compare
internal/proxy/differ_test.go:311:12: cannot use Rule{…} (value of struct type Rule) as string value in argument to d.Compare
internal/proxy/proxy_ketqua_test.go:153:44: cannot use d (variable of type *fakeDiffer) as Differ value in argument to New: *fakeDiffer does not implement Differ (wrong type for method Compare)
		have Compare(Rule, *http.Request, *Captured, *Captured)
		want Compare(string, *http.Request, *Captured, *Captured)
internal/proxy/proxy_match_test.go:48:81: cannot use d (variable of type *fakeDiffer) as Differ value in argument to New: *fakeDiffer does not implement Differ (wrong type for method Compare)
		have Compare(Rule, *http.Request, *Captured, *Captured)
		want Compare(string, *http.Request, *Captured, *Captured)
internal/proxy/proxy_match_test.go:116:60: cannot use d (variable of type *fakeDiffer) as Differ value in argument to New: *fakeDiffer does not implement Differ (wrong type for method Compare)
		have Compare(Rule, *http.Request, *Captured, *Captured)
		want Compare(string, *http.Request, *Captured, *Captured)
internal/proxy/proxy_match_test.go:135:12: c.rule.Spec undefined (type Rule has no field or method Spec)
internal/proxy/proxy_match_test.go:136:102: c.rule.Spec undefined (type Rule has no field or method Spec)
internal/proxy/spec_test.go:34:13: undefined: CompareSpec
internal/proxy/spec_test.go:34:13: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy [build failed]
# github.com/ddevtk/flash-sale-golang/cmd/api [github.com/ddevtk/flash-sale-golang/cmd/api.test]
cmd/api/golden_fixture_test.go:425:39: cannot use proxy.Rule{…} (value of struct type proxy.Rule) as string value in argument to proxy.NewDiffer(&out, nil).Compare
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api [build failed]
FAIL
```

- [ ] **Step 3: Cài đặt**

`internal/proxy/differ.go` — khối 1/3. Thay:

````go
// Compare cài Differ. Ghi ĐÚNG MỘT dòng Result (JSON Lines) ra out cho MỖI
// cặp, kể cả cặp khớp: một file kết quả không có dòng nào nghĩa là "chưa so
// cặp nào", không phải "đã so và khớp". rule là mẫu của rule routes.yaml đã
// khớp (xem Differ). goResp nil khi leg Nest lỗi (nest.Err khác nil): proxy
// không mirror, dòng ghi ra là skip_nest_error với goStatus 0.
func (d *JSONDiffer) Compare(rule string, req *http.Request, nest, goResp *Captured) {
	if goResp == nil {
		goResp = &Captured{}
````

Bằng:

````go
// Compare cài Differ. Ghi ĐÚNG MỘT dòng Result (JSON Lines) ra out cho MỖI
// cặp, kể cả cặp khớp: một file kết quả không có dòng nào nghĩa là "chưa so
// cặp nào", không phải "đã so và khớp". rule là rule routes.yaml đã khớp
// (xem Differ); dòng kết quả ghi mẫu rule.Match. goResp nil khi leg Nest lỗi
// (nest.Err khác nil): proxy không mirror, dòng ghi ra là skip_nest_error
// với goStatus 0.
func (d *JSONDiffer) Compare(rule Rule, req *http.Request, nest, goResp *Captured) {
	if goResp == nil {
		goResp = &Captured{}
````

`internal/proxy/differ.go` — khối 2/3. Thay:

````go
	res := Result{
		TS:            d.now().UTC().Format(tsLayout),
		Rule:          rule,
		Method:        req.Method,
		URI:           req.URL.RequestURI(),
````

Bằng:

````go
	res := Result{
		TS:            d.now().UTC().Format(tsLayout),
		Rule:          rule.Match,
		Method:        req.Method,
		URI:           req.URL.RequestURI(),
````

`internal/proxy/differ.go` — khối 3/3. Thay:

````go
		// dòng này (không có outcome hợp lệ) và báo to.
		line = []byte(fmt.Sprintf(`{"rule":%q,"method":%q,"uri":%q,"error":"marshal result: %s"}`,
			rule, req.Method, req.URL.RequestURI(), err))
	}

````

Bằng:

````go
		// dòng này (không có outcome hợp lệ) và báo to.
		line = []byte(fmt.Sprintf(`{"rule":%q,"method":%q,"uri":%q,"error":"marshal result: %s"}`,
			rule.Match, req.Method, req.URL.RequestURI(), err))
	}

````

`internal/proxy/proxy.go` — khối 1/5. Thay:

````go

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. rule là
// mẫu của rule routes.yaml đã khớp (Rule.Match, vd "GET /api/v1/products/{id}")
// để thống kê theo route, không theo URL cụ thể (spec §5 P6). diff của Proxy
// có thể là nil, nên mọi lời gọi p.diff.Compare phải qua nil-check trước.
//
// goResp là nil khi và chỉ khi nest.Err khác nil: leg Nest lỗi thì proxy
````

Bằng:

````go

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. rule là
// NGUYÊN rule routes.yaml đã khớp lúc request tới: Rule.Match (mẫu, vd
// "GET /api/v1/products/{id}") để thống kê theo route, không theo URL cụ thể
// (spec §5 P6), và Rule.Spec để biết so thế nào (spec §11.5). Proxy không tra
// lại bảng, nên Reload chen giữa cũng không làm đọc nhầm Spec của bảng mới.
// diff của Proxy có thể là nil, nên mọi lời gọi p.diff.Compare phải qua
// nil-check trước.
//
// goResp là nil khi và chỉ khi nest.Err khác nil: leg Nest lỗi thì proxy
````

`internal/proxy/proxy.go` — khối 2/5. Thay:

````go
// skip_nest_error.
type Differ interface {
	Compare(rule string, req *http.Request, nest, goResp *Captured)
}

````

Bằng:

````go
// skip_nest_error.
type Differ interface {
	Compare(rule Rule, req *http.Request, nest, goResp *Captured)
}

````

`internal/proxy/proxy.go` — khối 3/5. Thay:

````go

	case ModeShadow:
		p.serveShadow(w, r, rule.Match)

	default: // ModeNest và bất kỳ giá trị lạ nào khác — an toàn về phía Nest
````

Bằng:

````go

	case ModeShadow:
		p.serveShadow(w, r, rule)

	default: // ModeNest và bất kỳ giá trị lạ nào khác — an toàn về phía Nest
````

`internal/proxy/proxy.go` — khối 4/5. Thay:

````go
}

// serveShadow phục vụ request từ Nest và mirror sang Go; rule là mẫu của
// rule đã khớp, chuyển nguyên cho Differ.
func (p *Proxy) serveShadow(w http.ResponseWriter, r *http.Request, rule string) {
	// CHỐT AN TOÀN CỨNG: chỉ mirror phương thức idempotent. Mirror một
	// mutation nghĩa là chạy nó hai lần — hai order, hai lần trừ kho, hai
````

Bằng:

````go
}

// serveShadow phục vụ request từ Nest và mirror sang Go; rule là rule đã
// khớp (kể cả Spec), chuyển nguyên cho Differ.
func (p *Proxy) serveShadow(w http.ResponseWriter, r *http.Request, rule Rule) {
	// CHỐT AN TOÀN CỨNG: chỉ mirror phương thức idempotent. Mirror một
	// mutation nghĩa là chạy nó hai lần — hai order, hai lần trừ kho, hai
````

`internal/proxy/proxy.go` — khối 5/5. Thay:

````go
		if goResp.Err != nil {
			p.logger.Warn("mirror sang Go lỗi",
				slog.String("rule", rule), slog.String("path", mirror.URL.Path),
				slog.String("error", goResp.Err.Error()))
		}
````

Bằng:

````go
		if goResp.Err != nil {
			p.logger.Warn("mirror sang Go lỗi",
				slog.String("rule", rule.Match), slog.String("path", mirror.URL.Path),
				slog.String("error", goResp.Err.Error()))
		}
````

`internal/proxy/routes.go` — khối 1/8. Thay:

````go

import (
	"fmt"
	"net/http"
	"os"
````

Bằng:

````go

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
````

`internal/proxy/routes.go` — khối 2/8. Thay:

````go

type rule struct {
	Match string `yaml:"match"`
	Mode  Mode   `yaml:"mode"`

	method  string
````

Bằng:

````go

type rule struct {
	Match     string          `yaml:"match"`
	Mode      Mode            `yaml:"mode"`
	Unordered []unorderedYAML `yaml:"unordered"`
	Volatile  []string        `yaml:"volatile"`

	method  string
````

`internal/proxy/routes.go` — khối 3/8. Thay:

````go
	segs    []string
	wildAll bool
}

````

Bằng:

````go
	segs    []string
	wildAll bool
	spec    *CompareSpec
}

````

`internal/proxy/routes.go` — khối 4/8. Thay:

````go
// đối chiếu với router chi (ADR-004 §3 ý 5) — mà không phải viết parser
// routes.yaml thứ hai, thứ có thể lệch ngữ nghĩa với parseRules mà không
// ai hay.
type Rule struct {
	Match  string // nguyên văn trong routes.yaml, vd "GET /api/v1/products/{id}" hoặc "*"
````

Bằng:

````go
// đối chiếu với router chi (ADR-004 §3 ý 5) — mà không phải viết parser
// routes.yaml thứ hai, thứ có thể lệch ngữ nghĩa với parseRules mà không
// ai hay. Proxy cũng truyền nguyên Rule đã khớp cho Differ.
//
// Rule so sánh được bằng == (Spec là con trỏ): cmd/api dùng nó làm khoá map.
type Rule struct {
	Match  string // nguyên văn trong routes.yaml, vd "GET /api/v1/products/{id}" hoặc "*"
````

`internal/proxy/routes.go` — khối 5/8. Thay:

````go
	Path   string // rỗng khi Match == "*"
	Mode   Mode
}

````

Bằng:

````go
	Path   string // rỗng khi Match == "*"
	Mode   Mode
	Spec   *CompareSpec // nil khi rule không khai unordered/volatile; chỉ đọc
}

````

`internal/proxy/routes.go` — khối 6/8. Thay:

````go
// snapshot chụp rule nội bộ thành Rule công khai (bản sao, chỉ-đọc).
func (r *rule) snapshot() Rule {
	return Rule{Match: r.Match, Method: r.method, Path: r.path, Mode: r.Mode}
}

````

Bằng:

````go
// snapshot chụp rule nội bộ thành Rule công khai (bản sao, chỉ-đọc).
func (r *rule) snapshot() Rule {
	return Rule{Match: r.Match, Method: r.method, Path: r.path, Mode: r.Mode, Spec: r.spec}
}

````

`internal/proxy/routes.go` — khối 7/8. Thay:

````go
// file sai — routes.yaml được nạp toàn-hoặc-không (fail-fast trên cấu hình
// tồi thay vì cho một phần bảng sai lọt vào production).
func parseRules(raw []byte) ([]rule, error) {
	var rules []rule
	if err := yaml.Unmarshal(raw, &rules); err != nil {
		return nil, err
	}
````

Bằng:

````go
// file sai — routes.yaml được nạp toàn-hoặc-không (fail-fast trên cấu hình
// tồi thay vì cho một phần bảng sai lọt vào production).
//
// Đọc strict (KnownFields): key gõ sai như "volatil:" là lỗi, không bị bỏ
// qua trong im lặng — một spec so sánh bị bỏ qua sẽ đổi kết quả phiên shadow
// mà không ai hay. File rỗng là bảng rỗng, như yaml.Unmarshal trước đây.
func parseRules(raw []byte) ([]rule, error) {
	var rules []rule
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&rules); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
````

`internal/proxy/routes.go` — khối 8/8. Thay:

````go
			return nil, fmt.Errorf("rule %q: mode %q không hợp lệ", r.Match, r.Mode)
		}
		if r.Match == "*" {
			// P9 (spec §1.2, §11.3): allowlist TỪNG route — "*" ở mode
````

Bằng:

````go
			return nil, fmt.Errorf("rule %q: mode %q không hợp lệ", r.Match, r.Mode)
		}
		spec, err := dungSpec(r.Unordered, r.Volatile)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.Match, err)
		}
		r.spec = spec
		if r.Match == "*" {
			// P9 (spec §1.2, §11.3): allowlist TỪNG route — "*" ở mode
````

Tạo `internal/proxy/spec.go`:

````go
package proxy

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// CompareSpec là cách differ so một rule, khai cạnh rule trong routes.yaml
// (spec §11.5). Rule mang con trỏ tới nó nên Rule vẫn so sánh được bằng ==.
// Chỉ đọc sau khi parse: bảng mới khi Reload có CompareSpec mới, không sửa
// cái cũ.
//
// Khoá của cả hai map là đường JSON ĐÃ CHUẨN HOÁ (chỉ số mảng viết [*], xem
// ChuanHoaDuong), đúng như khai trong routes.yaml.
type CompareSpec struct {
	// Unordered: đường của mảng → danh sách field "by". Dãy khoá by của hai
	// bên phải bằng nhau theo vị trí; trong mỗi đoạn khoá bằng nhau thì so
	// như multiset. by rỗng: cả mảng là một multiset.
	Unordered map[string][]string
	// Volatile: đường của lá mà lệch GIÁ TRỊ (cùng kiểu JSON) ở đó chỉ ra
	// diff_volatile, không phải diff.
	Volatile map[string]bool
}

// duongHopLe là cú pháp đường JSON được khai trong routes.yaml: tên field
// nối bằng ".", chỉ số mảng chỉ được viết [*].
var duongHopLe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*|\[\*\])*$`)

// chiSoMang là chỉ số mảng cụ thể trong đường differ sinh ra, vd "[12]".
var chiSoMang = regexp.MustCompile(`\[[0-9]+\]`)

// ChuanHoaDuong đưa đường cụ thể differ sinh ra (vd
// "data.skus[0].inventory.updatedAt") về dạng khai trong routes.yaml
// ("data.skus[*].inventory.updatedAt"): mọi chỉ số [n] thành [*]. Dùng chung
// cho differ (tra Unordered/Volatile) và report (gom đường volatile).
func ChuanHoaDuong(p string) string {
	return chiSoMang.ReplaceAllLiteralString(p, "[*]")
}

// unorderedYAML là một phần tử của `unordered:` trong routes.yaml: chuỗi
// (viết tắt, nghĩa là by: []) hoặc {path, by: [..]}.
type unorderedYAML struct {
	Path string
	By   []string
}

// UnmarshalYAML nhận cả hai dạng. Dạng object chỉ nhận key path và by: key
// gõ sai (vd "bye") làm lệch cách so mà không ai hay, nên là lỗi.
func (u *unorderedYAML) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		u.Path = n.Value
		return nil
	case yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			if k := n.Content[i].Value; k != "path" && k != "by" {
				return fmt.Errorf("dòng %d: phần tử unordered chỉ nhận key path và by, gặp %q", n.Content[i].Line, k)
			}
		}
		var m struct {
			Path string   `yaml:"path"`
			By   []string `yaml:"by"`
		}
		if err := n.Decode(&m); err != nil {
			return err
		}
		u.Path, u.By = m.Path, m.By
		return nil
	}
	return fmt.Errorf("dòng %d: phần tử unordered phải là chuỗi hoặc {path, by}", n.Line)
}

// dungSpec validate và dựng CompareSpec từ phần khai của một rule. Không khai
// gì thì trả nil. Lỗi khi: đường sai cú pháp, by có tên field rỗng, một đường
// khai hai lần (kể cả vừa unordered vừa volatile), hay một đường unordered
// nằm trong một đường unordered khác (lát 1b không cần, thuật toán giữ đơn
// giản). parseRules gọi hàm này trước khi Store bảng, nên lỗi ở bất kỳ rule
// nào làm cả file bị từ chối.
func dungSpec(unordered []unorderedYAML, volatile []string) (*CompareSpec, error) {
	if len(unordered) == 0 && len(volatile) == 0 {
		return nil, nil
	}
	s := &CompareSpec{}
	daKhai := map[string]string{} // đường → danh sách đã khai nó
	kiem := func(ds, p string) error {
		if !duongHopLe.MatchString(p) {
			return fmt.Errorf("%s: đường %q sai cú pháp (dạng data.items[*].field)", ds, p)
		}
		if truoc, co := daKhai[p]; co {
			return fmt.Errorf("%s: đường %q khai trùng (đã có ở %s)", ds, p, truoc)
		}
		daKhai[p] = ds
		return nil
	}
	for _, u := range unordered {
		if err := kiem("unordered", u.Path); err != nil {
			return nil, err
		}
		for _, b := range u.By {
			if b == "" {
				return nil, fmt.Errorf("unordered %q: by có tên field rỗng", u.Path)
			}
		}
		if s.Unordered == nil {
			s.Unordered = map[string][]string{}
		}
		s.Unordered[u.Path] = append([]string{}, u.By...)
	}
	for _, v := range volatile {
		if err := kiem("volatile", v); err != nil {
			return nil, err
		}
		if s.Volatile == nil {
			s.Volatile = map[string]bool{}
		}
		s.Volatile[v] = true
	}
	for _, cha := range unordered {
		for _, con := range unordered {
			if strings.HasPrefix(con.Path, cha.Path+".") || strings.HasPrefix(con.Path, cha.Path+"[") {
				return nil, fmt.Errorf("unordered %q nằm trong unordered %q: không hỗ trợ unordered lồng nhau", con.Path, cha.Path)
			}
		}
	}
	return s, nil
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)' | grep -E 'FAIL|Spec|ChuanHoa|TruyenRule|MauRule|^ok'`

Expected (không có dòng `FAIL`):

```
--- PASS: TestProxy_TruyenMauRuleChoDiffer (0.00s)
--- PASS: TestProxy_TruyenRuleDaKhopChoDiffer (0.00s)
--- PASS: TestParseRules_CompareSpec (0.00s)
--- PASS: TestParseRules_CompareSpecSai (0.00s)
--- PASS: TestTable_ReloadSpecSai_GiuBangCu (0.00s)
--- PASS: TestChuanHoaDuong (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.924s
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	1.661s
```

`go build ./...` xanh: `cmd/shadowproxy` chỉ dùng `proxy.NewDiffer`, `proxy.LoadRoutes`, `proxy.New`, không đổi.

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add cmd/api/golden_fixture_test.go internal/proxy/differ.go internal/proxy/differ_test.go internal/proxy/proxy.go internal/proxy/proxy_match_test.go internal/proxy/routes.go internal/proxy/spec.go internal/proxy/spec_test.go
git commit -F - <<'EOF'
feat(proxy): CompareSpec trong rule, Differ.Compare nhận Rule

- routes.yaml nhận `unordered:` (chuỗi = by: [], hoặc {path, by}) và
  `volatile:` cạnh mỗi rule; parseRules dựng *CompareSpec và validate
  toàn-hoặc-không: đường sai cú pháp, by có tên rỗng, khai trùng,
  unordered lồng nhau đều làm cả file bị từ chối (Reload giữ bảng cũ).
- routes.yaml đọc strict (KnownFields): key gõ sai là lỗi.
- Rule có thêm Spec *CompareSpec, vẫn so sánh được bằng ==.
- Differ.Compare(rule Rule, …): proxy truyền nguyên Rule đã khớp, không
  tra lại bảng trong goroutine mirror.
- ChuanHoaDuong đổi chỉ số [n] thành [*], dùng chung cho differ và report.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---

### Task 4: Differ có cấu trúc — lệch có `Kind`, `unordered` theo `by`, `diff_volatile`

Spec §11.5, S21 (KS1b nền Go §3.3). `walk` trả danh sách lệch `{Path, Kind, Msg}` với `Kind` thuộc `gia-tri`, `kieu`, `thieu-key`, `thua-key`, `do-dai`, `phan-tu`, `status`; `Diffs` vẫn ghi dạng `"<path>: <msg>"`. Mảng ở đường `unordered`: dãy khoá `by` so theo vị trí; trong mỗi đoạn khoá bằng nhau thì so multiset theo JSON chuẩn hoá; phần tử lệch ghép cặp theo `id` rồi walk tiếp (đường dùng chỉ số phía Nest). `diff_volatile` khi và chỉ khi mọi lệch là `gia-tri` ở đường volatile. Golden replay chỉ áp `Unordered` của rule khớp (`ChiUnordered`), không nới volatile vì fixture đóng băng.

Thay đổi thông điệp duy nhất: thân hai bên đều không phải JSON và khác nhau, trước ghi `body (không phải JSON) khác nhau` (không theo dạng `<path>: <msg>`), nay ghi `body: cả hai không phải JSON, byte khác nhau`. Thân không phải JSON có `Kind` `kieu`, nên không bao giờ volatile.

**Files:**
- Modify: `internal/proxy/differ.go` (`phanLoai(spec, …)`; `lech` và hằng `Kind`; `soSanh` trả `[]lech`; `walk(spec, …)`; thêm `walkKhongThuTu`, `soDoan`, `khoaBy`, `chuanHoaJSON`, `coIDChuoi`, `idCua`, `rutGon`; import `strings`)
- Modify: `internal/proxy/spec.go` (`ChiUnordered`, `byCua`, `laVolatile`)
- Modify: `cmd/api/golden_fixture_test.go` (`TestGoldenFixture_ReplayRouterThat` nạp `routes.yaml`, truyền `Spec` của rule khớp qua `ChiUnordered`)
- Test: Create `internal/proxy/differ_spec_test.go`

**Interfaces:**
- Consumes: `CompareSpec`, `Rule.Spec`, `ChuanHoaDuong`, `Compare(rule Rule, …)` (Task 3); `(*Table).Match` trên `EscapedPath` (Task 1); `newTestDiffer`, `docKetQua` (test sẵn có).
- Produces:
  - `func (s *CompareSpec) ChiUnordered() *CompareSpec` — nil khi `s` nil hoặc không có `Unordered`; không sửa `s`.
  - Không export: `type lech struct{ Path, Kind, Msg string }` + `String()`; hằng `lechGiaTri`, `lechKieu`, `lechThieuKey`, `lechThuaKey`, `lechDoDai`, `lechPhanTu`, `lechStatus`; `func (d *JSONDiffer) soSanh(spec *CompareSpec, nest, goResp *Captured) []lech`; `(*CompareSpec).byCua(path) ([]string, bool)`, `(*CompareSpec).laVolatile(path) bool` (an toàn với nil).

- [ ] **Step 1: Viết test đỏ**

`cmd/api/golden_fixture_test.go` — khối 1/2. Thay:

````go
			"CHI_MUC=<tiền tố id> NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh")
	}
	ctx := context.Background()

````

Bằng:

````go
			"CHI_MUC=<tiền tố id> NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh")
	}
	// Spec so sánh lấy từ rule routes.yaml khớp request golden, như proxy.
	tbl, err := proxy.LoadRoutes(routesYAML)
	if err != nil {
		t.Fatalf("nạp %s: %v", routesYAML, err)
	}
	ctx := context.Background()

````

`cmd/api/golden_fixture_test.go` — khối 2/2. Thay:

````go
			}

			var out bytes.Buffer
			req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
			proxy.NewDiffer(&out, nil).Compare(proxy.Rule{Match: "golden:" + id}, req,
				&proxy.Captured{Status: muon.Status, Body: nestBody},
				&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
````

Bằng:

````go
			}

			// Golden chỉ áp unordered của rule khớp, KHÔNG áp volatile: dữ
			// liệu fixture đóng băng nên mọi lệch vẫn phải là match (spec
			// §11.5).
			spec := tbl.Match(rec.Request.Method, u.EscapedPath()).Spec.ChiUnordered()
			var out bytes.Buffer
			req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
			proxy.NewDiffer(&out, nil).Compare(proxy.Rule{Match: "golden:" + id, Spec: spec}, req,
				&proxy.Captured{Status: muon.Status, Body: nestBody},
				&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
````

Tạo `internal/proxy/differ_spec_test.go`:

````go
package proxy

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// soSpec so một cặp (cùng status 200) theo rule mang spec, trả dòng kết quả.
func soSpec(t *testing.T, spec *CompareSpec, nestBody, goBody string) Result {
	t.Helper()
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	d.Compare(Rule{Match: "GET /api/v1/x", Spec: spec}, httptest.NewRequest("GET", "/api/v1/x", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(nestBody)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(goBody)})
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	return kq[0]
}

// muonOutcome: outcome và diffs phải đúng y như muốn (diffs đã sắp xếp).
func muonOutcome(t *testing.T, r Result, outcome string, diffs ...string) {
	t.Helper()
	if diffs == nil {
		diffs = []string{}
	}
	if r.Outcome != outcome || !reflect.DeepEqual(r.Diffs, diffs) {
		t.Errorf("nhận outcome %q diffs %q\n muốn outcome %q diffs %q", r.Outcome, r.Diffs, outcome, diffs)
	}
}

// TestDiffer_LechCoKind (spec §11.5): walk trả danh sách lệch có Kind; chỉ
// Kind gia-tri (lá cùng kiểu JSON, khác giá trị) mới có thể là volatile.
// Chuỗi trong Diffs giữ dạng "<path>: <msg>".
func TestDiffer_LechCoKind(t *testing.T) {
	type pk struct{ path, kind string }
	c := func(status int, body string) *Captured {
		return &Captured{Status: status, Header: http.Header{}, Body: []byte(body)}
	}
	tests := []struct {
		ten          string
		nest, goResp *Captured
		want         []pk
	}{
		{"lá cùng kiểu khác giá trị", c(200, `{"a":1}`), c(200, `{"a":2}`), []pk{{"a", lechGiaTri}}},
		{"chuỗi vs số", c(200, `{"a":"5"}`), c(200, `{"a":5}`), []pk{{"a", lechKieu}}},
		{"null vs chuỗi", c(200, `{"a":null}`), c(200, `{"a":"x"}`), []pk{{"a", lechKieu}}},
		{"object vs mảng", c(200, `{"a":{"b":1}}`), c(200, `{"a":[1]}`), []pk{{"a", lechKieu}}},
		{"go thiếu key", c(200, `{"a":1}`), c(200, `{}`), []pk{{"a", lechThieuKey}}},
		{"go thừa key", c(200, `{}`), c(200, `{"a":1}`), []pk{{"a", lechThuaKey}}},
		{"độ dài mảng", c(200, `{"a":[1]}`), c(200, `{"a":[1,2]}`), []pk{{"a", lechDoDai}}},
		{"lá trong mảng", c(200, `{"a":[1,2]}`), c(200, `{"a":[1,3]}`), []pk{{"a[1]", lechGiaTri}}},
		{"status", c(200, `{}`), c(404, `{}`), []pk{{"status", lechStatus}}},
		{"thân nest không phải JSON", c(200, `nope`), c(200, `{}`), []pk{{"body", lechKieu}}},
		{"thân hai bên không phải JSON, khác nhau", c(200, `a`), c(200, `b`), []pk{{"body", lechKieu}}},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			var got []pk
			for _, l := range newTestDiffer(&bytes.Buffer{}, nil).soSanh(nil, tc.nest, tc.goResp) {
				got = append(got, pk{l.Path, l.Kind})
				if !strings.HasPrefix(l.String(), at(l.Path)+": ") {
					t.Errorf("chuỗi lệch %q không có dạng \"<path>: <msg>\"", l.String())
				}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("lệch = %v, muốn %v", got, tc.want)
			}
		})
	}
}

// specDescendants: descendants khai unordered data theo by [depth].
var specDescendants = &CompareSpec{Unordered: map[string][]string{"data": {"depth"}}}

// TestDiffer_Unordered_HoanViTrongDoanLaMatch (S21): trong một đoạn liên
// tiếp có khoá by bằng nhau (cùng depth), thứ tự không quan trọng.
func TestDiffer_Unordered_HoanViTrongDoanLaMatch(t *testing.T) {
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"b","depth":1},{"id":"c","depth":2},{"id":"d","depth":2}]}`,
		`{"data":[{"id":"b","depth":1},{"id":"a","depth":1},{"id":"d","depth":2},{"id":"c","depth":2}]}`),
		OutcomeMatch)
}

// TestDiffer_Unordered_SaiThuTuNhomLaDiff (S21): dãy khoá by phải bằng nhau
// theo vị trí — depth bị xếp sai là diff, dù cùng multiset phần tử.
func TestDiffer_Unordered_SaiThuTuNhomLaDiff(t *testing.T) {
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"c","depth":2}]}`,
		`{"data":[{"id":"c","depth":2},{"id":"a","depth":1}]}`),
		OutcomeDiff, "data: thứ tự nhóm theo [depth] lệch tại [0]: nest=[1] go=[2]")
}

// TestDiffer_SpecNil_GiuHanhVi1a: rule không khai spec thì mảng so theo vị
// trí như lát 1a — hoán vị là diff.
func TestDiffer_SpecNil_GiuHanhVi1a(t *testing.T) {
	muonOutcome(t, soSpec(t, nil, `{"data":[1,2]}`, `{"data":[2,1]}`),
		OutcomeDiff, "data[0]: nest=\"1\" go=\"2\"", "data[1]: nest=\"2\" go=\"1\"")
}

// TestDiffer_Unordered_ByRongLaMultisetCaMang: viết tắt `unordered: [data]`
// (by rỗng) so cả mảng như một multiset.
func TestDiffer_Unordered_ByRongLaMultisetCaMang(t *testing.T) {
	spec := &CompareSpec{Unordered: map[string][]string{"data": {}}}
	muonOutcome(t, soSpec(t, spec, `{"data":[3,1,2,{"a":1}]}`, `{"data":[{"a":1},1,2,3]}`), OutcomeMatch)
	muonOutcome(t, soSpec(t, spec, `{"data":[1,1,2]}`, `{"data":[1,2,2]}`),
		OutcomeDiff, `data: go thừa phần tử [2]: 2`, `data: nest [1] không có ở go: 1`)
}

// TestDiffer_Unordered_DoDaiLech: độ dài lệch là diff (không bao giờ volatile).
func TestDiffer_Unordered_DoDaiLech(t *testing.T) {
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"id":"a","depth":1},{"id":"b","depth":1}]}`,
		`{"data":[{"id":"a","depth":1}]}`),
		OutcomeDiff, "data: độ dài mảng nest=2 go=1")
}

// specImages: images khai unordered data theo [position, createdAt], và
// updatedAt của từng ảnh là volatile (để thử ghép cặp theo id).
var specImages = &CompareSpec{
	Unordered: map[string][]string{"data": {"position", "createdAt"}},
	Volatile:  map[string]bool{"data[*].updatedAt": true},
}

// TestDiffer_Unordered_GhepCapTheoID_Volatile: phần tử lệch trong mảng
// unordered được ghép cặp theo id rồi walk tiếp, nên lệch lá ở đường
// volatile vẫn ra diff_volatile. Đường dùng chỉ số phía NEST.
func TestDiffer_Unordered_GhepCapTheoID_Volatile(t *testing.T) {
	muonOutcome(t, soSpec(t, specImages,
		`{"data":[{"id":"x","position":0,"createdAt":"t","updatedAt":"u1"},{"id":"y","position":0,"createdAt":"t","updatedAt":"u2"}]}`,
		`{"data":[{"id":"y","position":0,"createdAt":"t","updatedAt":"u2"},{"id":"x","position":0,"createdAt":"t","updatedAt":"u9"}]}`),
		OutcomeDiffVolatile, `data[0].updatedAt: nest="u1" go="u9"`)
}

// TestDiffer_Unordered_KhongCoCap: phần tử không ghép được thành "phan-tu".
// Có id thì nêu id; không có id thì nêu dạng chuẩn hoá của phần tử.
func TestDiffer_Unordered_KhongCoCap(t *testing.T) {
	muonOutcome(t, soSpec(t, specImages,
		`{"data":[{"id":"x","position":0,"createdAt":"t"},{"id":"y","position":0,"createdAt":"t"}]}`,
		`{"data":[{"id":"y","position":0,"createdAt":"t"},{"id":"z","position":0,"createdAt":"t"}]}`),
		OutcomeDiff, `data: go thừa phần tử [1] (id=z)`, `data: nest [0] (id=x) không có ở go`)
	muonOutcome(t, soSpec(t, specDescendants,
		`{"data":[{"depth":1,"n":"a"},{"depth":1,"n":"b"}]}`,
		`{"data":[{"depth":1,"n":"a"},{"depth":1,"n":"c"}]}`),
		OutcomeDiff, `data: go thừa phần tử [1]: {"depth":1,"n":"c"}`, `data: nest [1] không có ở go: {"depth":1,"n":"b"}`)
}

// specVolatile: detail khai các lá hay đổi.
var specVolatile = &CompareSpec{Volatile: map[string]bool{
	"data.viewedAt": true, "data.skus[*].soldCount": true,
}}

// TestDiffer_Volatile (spec §6.2 luật 5, §11.5): diff_volatile khi và chỉ
// khi MỌI lệch là giá trị lá cùng kiểu ở đường volatile. Mất key, lệch kiểu,
// lệch status, hay trộn với một lệch không volatile vẫn là diff.
func TestDiffer_Volatile(t *testing.T) {
	muonOutcome(t, soSpec(t, specVolatile,
		`{"data":{"viewedAt":"a","skus":[{"soldCount":1},{"soldCount":2}]}}`,
		`{"data":{"viewedAt":"b","skus":[{"soldCount":1},{"soldCount":5}]}}`),
		OutcomeDiffVolatile, `data.skus[1].soldCount: nest="2" go="5"`, `data.viewedAt: nest="a" go="b"`)
	muonOutcome(t, soSpec(t, specVolatile, `{"data":{"viewedAt":"a"}}`, `{"data":{}}`),
		OutcomeDiff, `data.viewedAt: go thiếu key`)
	muonOutcome(t, soSpec(t, specVolatile, `{"data":{"viewedAt":5}}`, `{"data":{"viewedAt":"5"}}`),
		OutcomeDiff, `data.viewedAt: nest="5" go="5"`)
	muonOutcome(t, soSpec(t, specVolatile, `{"data":{"viewedAt":"a","name":"x"}}`, `{"data":{"viewedAt":"b","name":"y"}}`),
		OutcomeDiff, `data.name: nest="x" go="y"`, `data.viewedAt: nest="a" go="b"`)

	var buf bytes.Buffer
	newTestDiffer(&buf, nil).Compare(Rule{Match: "GET /api/v1/x", Spec: specVolatile}, httptest.NewRequest("GET", "/api/v1/x", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"viewedAt":"a"}}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{"data":{"viewedAt":"b"}}`)})
	muonOutcome(t, docKetQua(t, &buf)[0], OutcomeDiff, `data.viewedAt: nest="a" go="b"`, `status: nest=200 go=404`)
}

// TestCompareSpec_ChiUnordered: golden replay chỉ áp unordered, không nới
// volatile (dữ liệu fixture đóng băng). An toàn với spec nil.
func TestCompareSpec_ChiUnordered(t *testing.T) {
	var khong *CompareSpec
	if got := khong.ChiUnordered(); got != nil {
		t.Errorf("nil.ChiUnordered() = %+v, muốn nil", got)
	}
	if got := specVolatile.ChiUnordered(); got != nil {
		t.Errorf("spec chỉ có volatile: ChiUnordered() = %+v, muốn nil", got)
	}
	got := specImages.ChiUnordered()
	if got == nil || !reflect.DeepEqual(got.Unordered, specImages.Unordered) || got.Volatile != nil {
		t.Errorf("ChiUnordered() = %+v, muốn chỉ Unordered %v", got, specImages.Unordered)
	}
	if !specImages.Volatile["data[*].updatedAt"] {
		t.Error("ChiUnordered sửa spec gốc")
	}
	// Áp vào differ: lệch volatile thành diff thường.
	muonOutcome(t, soSpec(t, specImages.ChiUnordered(),
		`{"data":[{"id":"x","position":0,"createdAt":"t","updatedAt":"u1"}]}`,
		`{"data":[{"id":"x","position":0,"createdAt":"t","updatedAt":"u9"}]}`),
		OutcomeDiff, `data[0].updatedAt: nest="u1" go="u9"`)
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1`

Expected: FAIL build — hằng `Kind`, `soSanh(spec, …)` và `ChiUnordered` chưa có:

```
# github.com/ddevtk/flash-sale-golang/internal/proxy [github.com/ddevtk/flash-sale-golang/internal/proxy.test]
internal/proxy/differ_spec_test.go:51:90: undefined: lechGiaTri
internal/proxy/differ_spec_test.go:52:74: undefined: lechKieu
internal/proxy/differ_spec_test.go:53:77: undefined: lechKieu
internal/proxy/differ_spec_test.go:54:81: undefined: lechKieu
internal/proxy/differ_spec_test.go:55:66: undefined: lechThieuKey
internal/proxy/differ_spec_test.go:56:65: undefined: lechThuaKey
internal/proxy/differ_spec_test.go:57:80: undefined: lechDoDai
internal/proxy/differ_spec_test.go:58:84: undefined: lechGiaTri
internal/proxy/differ_spec_test.go:59:58: undefined: lechStatus
internal/proxy/differ_spec_test.go:60:81: undefined: lechKieu
internal/proxy/differ_spec_test.go:60:81: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy [build failed]
# github.com/ddevtk/flash-sale-golang/cmd/api [github.com/ddevtk/flash-sale-golang/cmd/api.test]
cmd/api/golden_fixture_test.go:431:64: tbl.Match(rec.Request.Method, u.EscapedPath()).Spec.ChiUnordered undefined (type *proxy.CompareSpec has no field or method ChiUnordered)
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api [build failed]
FAIL
```

- [ ] **Step 3: Cài đặt**

`internal/proxy/differ.go` — khối 1/12. Thay:

````go
	"net/http"
	"sort"
	"sync"
	"time"
````

Bằng:

````go
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
````

`internal/proxy/differ.go` — khối 2/12. Thay:

````go
	OutcomeMatch        = "match"
	OutcomeDiff         = "diff"
	OutcomeDiffVolatile = "diff_volatile" // 1b mới dùng; khai sẵn cho report
	OutcomeSkip429      = "skip_429"
	OutcomeSkip304      = "skip_304"
````

Bằng:

````go
	OutcomeMatch        = "match"
	OutcomeDiff         = "diff"
	OutcomeDiffVolatile = "diff_volatile" // mọi lệch là giá trị lá ở đường volatile của rule (spec §11.5)
	OutcomeSkip429      = "skip_429"
	OutcomeSkip304      = "skip_304"
````

`internal/proxy/differ.go` — khối 3/12. Thay:

````go
		GoStatus:      goResp.Status,
	}
	res.Outcome, res.Diffs = d.phanLoai(nest, goResp)

	line, err := json.Marshal(res)
````

Bằng:

````go
		GoStatus:      goResp.Status,
	}
	res.Outcome, res.Diffs = d.phanLoai(rule.Spec, nest, goResp)

	line, err := json.Marshal(res)
````

`internal/proxy/differ.go` — khối 4/12. Thay:

````go
//     (P4).
//  4. Không có diff → match.
//  5. (từ lát 1b) mọi đường diff thuộc danh sách volatile của rule →
//     diff_volatile. Lát 1a chưa có danh sách này nên không bao giờ ra.
//  6. Còn lại → diff.
func (d *JSONDiffer) phanLoai(nest, goResp *Captured) (string, []string) {
	switch {
	case nest.Err != nil:
````

Bằng:

````go
//     (P4).
//  4. Không có diff → match.
//  5. Mọi lệch là giá trị lá cùng kiểu JSON (Kind gia-tri) tại đường thuộc
//     spec.Volatile → diff_volatile. Mất key, lệch kiểu, lệch độ dài, phần
//     tử không có cặp hay lệch status KHÔNG BAO GIỜ volatile (spec §11.5).
//  6. Còn lại → diff.
func (d *JSONDiffer) phanLoai(spec *CompareSpec, nest, goResp *Captured) (string, []string) {
	switch {
	case nest.Err != nil:
````

`internal/proxy/differ.go` — khối 5/12. Thay:

````go
		return OutcomeSkip304, []string{}
	}
	diffs := d.soSanh(nest, goResp)
	if len(diffs) == 0 {
		return OutcomeMatch, []string{}
	}
	return OutcomeDiff, diffs
}

// soSanh so status và thân của một cặp, trả các đường lệch đã sắp xếp (nil
// khi khớp).
func (d *JSONDiffer) soSanh(nest, goResp *Captured) []string {
	var diffs []string

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
	// comment JSONDiffer.
	if nest.Status != goResp.Status {
		diffs = append(diffs, fmt.Sprintf("status: nest=%d go=%d", nest.Status, goResp.Status))
	}

````

Bằng:

````go
		return OutcomeSkip304, []string{}
	}
	ds := d.soSanh(spec, nest, goResp)
	if len(ds) == 0 {
		return OutcomeMatch, []string{}
	}
	diffs := make([]string, len(ds))
	volatile := true
	for i, l := range ds {
		diffs[i] = l.String()
		volatile = volatile && l.Kind == lechGiaTri && spec.laVolatile(l.Path)
	}
	if volatile {
		return OutcomeDiffVolatile, diffs
	}
	return OutcomeDiff, diffs
}

// Kind của một lệch (spec §11.5). Chỉ lechGiaTri mới có thể là volatile.
const (
	lechGiaTri   = "gia-tri"   // lá cùng kiểu JSON, khác giá trị
	lechKieu     = "kieu"      // khác kiểu JSON; cả thân không phải JSON
	lechThieuKey = "thieu-key" // Go thiếu key
	lechThuaKey  = "thua-key"  // Go thừa key
	lechDoDai    = "do-dai"    // độ dài mảng lệch
	lechPhanTu   = "phan-tu"   // mảng unordered: phần tử không có cặp, hoặc thứ tự nhóm by lệch
	lechStatus   = "status"    // status lệch
)

// lech là một chỗ lệch giữa hai response. Path là đường CỤ THỂ (chỉ số mảng
// thật, "" là gốc); lệch status có Path "status", thân không phải JSON có
// Path "body".
type lech struct {
	Path string
	Kind string
	Msg  string
}

// String là dạng ghi vào Result.Diffs: "<path>: <msg>", như lát 1a.
func (l lech) String() string {
	return at(l.Path) + ": " + l.Msg
}

// soSanh so status và thân của một cặp theo spec (nil: so như lát 1a), trả
// các lệch đã sắp xếp theo String() (nil khi khớp).
func (d *JSONDiffer) soSanh(spec *CompareSpec, nest, goResp *Captured) []lech {
	var ds []lech

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
	// comment JSONDiffer.
	if nest.Status != goResp.Status {
		ds = append(ds, lech{"status", lechStatus, fmt.Sprintf("nest=%d go=%d", nest.Status, goResp.Status)})
	}

````

`internal/proxy/differ.go` — khối 6/12. Thay:

````go
	case nErr != nil && gErr != nil:
		// Judgement call 3a: cả hai đều không phải JSON — không có gì để so
		// có cấu trúc, lùi về so byte thô.
		if string(nest.Body) != string(goResp.Body) {
			diffs = append(diffs, "body (không phải JSON) khác nhau")
		}
	case nErr != nil:
		// Judgement call 3b: nest hỏng, go không — nêu rõ bên nào để người
		// đọc log biết nhìn vào backend nào.
		diffs = append(diffs, fmt.Sprintf("body: nest không phải JSON hợp lệ (%v), go thì có", nErr))
	case gErr != nil:
		diffs = append(diffs, fmt.Sprintf("body: go không phải JSON hợp lệ (%v), nest thì có", gErr))
	default:
		diffs = append(diffs, d.walk("", nv, gv)...)
	}

	sort.Strings(diffs)
	return diffs
}

````

Bằng:

````go
	case nErr != nil && gErr != nil:
		// Judgement call 3a: cả hai đều không phải JSON — không có gì để so
		// có cấu trúc, lùi về so byte thô. Kind kieu: không phải lệch lá
		// JSON nên không bao giờ volatile.
		if string(nest.Body) != string(goResp.Body) {
			ds = append(ds, lech{"body", lechKieu, "cả hai không phải JSON, byte khác nhau"})
		}
	case nErr != nil:
		// Judgement call 3b: nest hỏng, go không — nêu rõ bên nào để người
		// đọc log biết nhìn vào backend nào.
		ds = append(ds, lech{"body", lechKieu, fmt.Sprintf("nest không phải JSON hợp lệ (%v), go thì có", nErr)})
	case gErr != nil:
		ds = append(ds, lech{"body", lechKieu, fmt.Sprintf("go không phải JSON hợp lệ (%v), nest thì có", gErr)})
	default:
		ds = append(ds, d.walk(spec, "", nv, gv)...)
	}

	sort.Slice(ds, func(i, j int) bool { return ds[i].String() < ds[j].String() })
	return ds
}

````

`internal/proxy/differ.go` — khối 7/12. Thay:

````go
// walk so đệ quy theo cấu trúc object/array, tuyệt đối ở lá. Quy tắc: khuyết
// key KHÁC null (presence trap), số KHÁC chuỗi (type trap), literal số
// KHÁC literal số dù cùng giá trị toán học (R-41).
func (d *JSONDiffer) walk(path string, nest, goResp any) []string {
	if d.ignore[path] {
		return nil
````

Bằng:

````go
// walk so đệ quy theo cấu trúc object/array, tuyệt đối ở lá. Quy tắc: khuyết
// key KHÁC null (presence trap), số KHÁC chuỗi (type trap), literal số
// KHÁC literal số dù cùng giá trị toán học (R-41). Mảng tại đường thuộc
// spec.Unordered so bằng walkKhongThuTu; mảng khác so theo vị trí.
func (d *JSONDiffer) walk(spec *CompareSpec, path string, nest, goResp any) []lech {
	if d.ignore[path] {
		return nil
````

`internal/proxy/differ.go` — khối 8/12. Thay:

````go
		g, ok := goResp.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: nest là object %#v, go là %T %#v", at(path), nest, goResp, goResp)}
		}
		var out []string
		for k, nvv := range n {
			child := join(path, k)
````

Bằng:

````go
		g, ok := goResp.(map[string]any)
		if !ok {
			return []lech{{path, lechKieu, fmt.Sprintf("nest là object %#v, go là %T %#v", nest, goResp, goResp)}}
		}
		var out []lech
		for k, nvv := range n {
			child := join(path, k)
````

`internal/proxy/differ.go` — khối 9/12. Thay:

````go
			if !has {
				if !d.ignore[child] {
					out = append(out, fmt.Sprintf("%s: go thiếu key", child))
				}
				continue
			}
			out = append(out, d.walk(child, nvv, gvv)...)
		}
		for k := range g {
````

Bằng:

````go
			if !has {
				if !d.ignore[child] {
					out = append(out, lech{child, lechThieuKey, "go thiếu key"})
				}
				continue
			}
			out = append(out, d.walk(spec, child, nvv, gvv)...)
		}
		for k := range g {
````

`internal/proxy/differ.go` — khối 10/12. Thay:

````go
				child := join(path, k)
				if !d.ignore[child] {
					out = append(out, fmt.Sprintf("%s: go thừa key", child))
				}
			}
````

Bằng:

````go
				child := join(path, k)
				if !d.ignore[child] {
					out = append(out, lech{child, lechThuaKey, "go thừa key"})
				}
			}
````

`internal/proxy/differ.go` — khối 11/12. Thay:

````go
		g, ok := goResp.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: nest là mảng %#v, go là %T %#v", at(path), nest, goResp, goResp)}
		}
		if len(n) != len(g) {
			return []string{fmt.Sprintf("%s: độ dài mảng nest=%d go=%d", at(path), len(n), len(g))}
		}
		var out []string
		for i := range n {
			out = append(out, d.walk(fmt.Sprintf("%s[%d]", path, i), n[i], g[i])...)
		}
		return out
````

Bằng:

````go
		g, ok := goResp.([]any)
		if !ok {
			return []lech{{path, lechKieu, fmt.Sprintf("nest là mảng %#v, go là %T %#v", nest, goResp, goResp)}}
		}
		if by, co := spec.byCua(path); co {
			return d.walkKhongThuTu(spec, path, n, g, by)
		}
		if len(n) != len(g) {
			return []lech{{path, lechDoDai, fmt.Sprintf("độ dài mảng nest=%d go=%d", len(n), len(g))}}
		}
		var out []lech
		for i := range n {
			out = append(out, d.walk(spec, fmt.Sprintf("%s[%d]", path, i), n[i], g[i])...)
		}
		return out
````

`internal/proxy/differ.go` — khối 12/12. Thay:

````go
		// GIÁ TRỊ literal → bị bắt (R-41 — trước đây cả hai quy về float64
		// 1.0 nên lọt lưới).
		if fmt.Sprintf("%T|%v", nest, nest) != fmt.Sprintf("%T|%v", goResp, goResp) {
			return []string{fmt.Sprintf("%s: nest=%#v go=%#v", at(path), nest, goResp)}
		}
		return nil
	}
}

````

Bằng:

````go
		// GIÁ TRỊ literal → bị bắt (R-41 — trước đây cả hai quy về float64
		// 1.0 nên lọt lưới).
		if fmt.Sprintf("%T|%v", nest, nest) == fmt.Sprintf("%T|%v", goResp, goResp) {
			return nil
		}
		kind := lechKieu
		if fmt.Sprintf("%T", nest) == fmt.Sprintf("%T", goResp) {
			kind = lechGiaTri
		}
		return []lech{{path, kind, fmt.Sprintf("nest=%#v go=%#v", nest, goResp)}}
	}
}

// walkKhongThuTu so hai mảng tại đường unordered path (spec §11.5, S21):
//  1. độ dài lệch → do-dai;
//  2. dãy khoá by (khoaBy) của hai bên so theo vị trí; lệch đầu tiên →
//     phan-tu và dừng (sau chỗ lệch, các đoạn không còn thẳng hàng);
//  3. trong mỗi đoạn liên tiếp có khoá bằng nhau (hai bên cùng ranh giới vì
//     dãy khoá đã bằng nhau), loại các cặp trùng dạng chuẩn hoá JSON —
//     tức so như multiset;
//  4. phần tử còn lại được ghép cặp theo "id" (khi mọi phần tử còn lại là
//     object có id kiểu chuỗi) rồi walk tiếp, để lệch lá vẫn phân loại được
//     và một updatedAt volatile không thành "phần tử không có cặp". Đường
//     của cặp ghép dùng CHỈ SỐ PHÍA NEST;
//  5. phần tử không ghép được → phan-tu.
func (d *JSONDiffer) walkKhongThuTu(spec *CompareSpec, path string, n, g []any, by []string) []lech {
	if len(n) != len(g) {
		return []lech{{path, lechDoDai, fmt.Sprintf("độ dài mảng nest=%d go=%d", len(n), len(g))}}
	}
	kn := make([]string, len(n))
	for i := range n {
		kn[i] = khoaBy(n[i], by)
		if kg := khoaBy(g[i], by); kg != kn[i] {
			return []lech{{path, lechPhanTu, fmt.Sprintf("thứ tự nhóm theo %v lệch tại [%d]: nest=%s go=%s", by, i, kn[i], kg)}}
		}
	}
	var out []lech
	for dau := 0; dau < len(n); {
		cuoi := dau + 1
		for cuoi < len(n) && kn[cuoi] == kn[dau] {
			cuoi++
		}
		out = append(out, d.soDoan(spec, path, n, g, dau, cuoi)...)
		dau = cuoi
	}
	return out
}

// soDoan so đoạn [dau, cuoi) của hai mảng như multiset (bước 3–5 của
// walkKhongThuTu).
func (d *JSONDiffer) soDoan(spec *CompareSpec, path string, n, g []any, dau, cuoi int) []lech {
	choCap := map[string][]int{} // dạng chuẩn hoá → chỉ số nest chưa có cặp, theo thứ tự
	for i := dau; i < cuoi; i++ {
		c := chuanHoaJSON(n[i])
		choCap[c] = append(choCap[c], i)
	}
	coCap := make([]bool, len(n))
	var goLe []int
	for j := dau; j < cuoi; j++ {
		c := chuanHoaJSON(g[j])
		if is := choCap[c]; len(is) > 0 {
			coCap[is[0]] = true
			choCap[c] = is[1:]
			continue
		}
		goLe = append(goLe, j)
	}
	var nestLe []int
	for i := dau; i < cuoi; i++ {
		if !coCap[i] {
			nestLe = append(nestLe, i)
		}
	}
	if len(nestLe) == 0 && len(goLe) == 0 {
		return nil
	}

	var out []lech
	if !coIDChuoi(n, nestLe) || !coIDChuoi(g, goLe) {
		for _, i := range nestLe {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("nest [%d] không có ở go: %s", i, rutGon(chuanHoaJSON(n[i])))})
		}
		for _, j := range goLe {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("go thừa phần tử [%d]: %s", j, rutGon(chuanHoaJSON(g[j])))})
		}
		return out
	}
	goTheoID := map[string][]int{}
	for _, j := range goLe {
		id := idCua(g[j])
		goTheoID[id] = append(goTheoID[id], j)
	}
	daGhep := map[int]bool{}
	for _, i := range nestLe {
		id := idCua(n[i])
		js := goTheoID[id]
		if len(js) == 0 {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("nest [%d] (id=%s) không có ở go", i, id)})
			continue
		}
		goTheoID[id] = js[1:]
		daGhep[js[0]] = true
		out = append(out, d.walk(spec, fmt.Sprintf("%s[%d]", path, i), n[i], g[js[0]])...)
	}
	for _, j := range goLe {
		if !daGhep[j] {
			out = append(out, lech{path, lechPhanTu, fmt.Sprintf("go thừa phần tử [%d] (id=%s)", j, idCua(g[j]))})
		}
	}
	return out
}

// khoaBy là khoá nhóm của một phần tử mảng unordered: JSON của mảng giá trị
// các field by (field vắng là null). by rỗng, hoặc phần tử không phải
// object, cho khoá rỗng.
func khoaBy(e any, by []string) string {
	m, ok := e.(map[string]any)
	if len(by) == 0 || !ok {
		return ""
	}
	vals := make([]any, len(by))
	for i, b := range by {
		vals[i] = m[b]
	}
	return chuanHoaJSON(vals)
}

// chuanHoaJSON là dạng chuẩn hoá của một giá trị đã decode bằng decodeJSON:
// json.Marshal sắp key của map và giữ nguyên literal json.Number (R-41), nên
// hai giá trị bằng nhau theo walk cho cùng một chuỗi. Giá trị decode từ JSON
// luôn marshal được, nên bỏ qua lỗi.
func chuanHoaJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// coIDChuoi: mọi arr[i] (i thuộc idx) là object có "id" kiểu chuỗi.
func coIDChuoi(arr []any, idx []int) bool {
	for _, i := range idx {
		m, ok := arr[i].(map[string]any)
		if !ok {
			return false
		}
		if _, ok := m["id"].(string); !ok {
			return false
		}
	}
	return true
}

// idCua trả "id" kiểu chuỗi của một phần tử (đã qua coIDChuoi).
func idCua(e any) string {
	id, _ := e.(map[string]any)["id"].(string)
	return id
}

// rutGon cắt chuỗi dài quá 200 byte (giữ UTF-8 hợp lệ) để dòng diff không
// phình theo kích thước phần tử.
func rutGon(s string) string {
	const tran = 200
	if len(s) <= tran {
		return s
	}
	return strings.ToValidUTF8(s[:tran], "") + "…"
}

````

`internal/proxy/spec.go` — khối 1/1. Thay:

````go
	// diff_volatile, không phải diff.
	Volatile map[string]bool
}

````

Bằng:

````go
	// diff_volatile, không phải diff.
	Volatile map[string]bool
}

// ChiUnordered trả bản chỉ giữ Unordered (nil khi s nil hoặc không khai
// unordered). Golden replay dùng nó: dữ liệu fixture đóng băng nên không nới
// volatile, mọi lệch vẫn phải là match (spec §11.5). Không sửa s.
func (s *CompareSpec) ChiUnordered() *CompareSpec {
	if s == nil || len(s.Unordered) == 0 {
		return nil
	}
	return &CompareSpec{Unordered: s.Unordered}
}

// byCua trả danh sách by của mảng tại đường cụ thể path, nếu path (đã chuẩn
// hoá) được khai unordered. An toàn với s nil.
func (s *CompareSpec) byCua(path string) ([]string, bool) {
	if s == nil {
		return nil, false
	}
	by, ok := s.Unordered[ChuanHoaDuong(path)]
	return by, ok
}

// laVolatile: đường cụ thể path (đã chuẩn hoá) được khai volatile. An toàn
// với s nil.
func (s *CompareSpec) laVolatile(path string) bool {
	return s != nil && s.Volatile[ChuanHoaDuong(path)]
}

````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ ./cmd/api/ -short -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)' | grep -E 'FAIL|LechCoKind|Unordered|SpecNil|Volatile|ChiUnordered|^ok'`

Expected (không có dòng `FAIL`):

```
--- PASS: TestDiffer_LechCoKind (0.00s)
--- PASS: TestDiffer_Unordered_HoanViTrongDoanLaMatch (0.00s)
--- PASS: TestDiffer_Unordered_SaiThuTuNhomLaDiff (0.00s)
--- PASS: TestDiffer_SpecNil_GiuHanhVi1a (0.00s)
--- PASS: TestDiffer_Unordered_ByRongLaMultisetCaMang (0.00s)
--- PASS: TestDiffer_Unordered_DoDaiLech (0.00s)
--- PASS: TestDiffer_Unordered_GhepCapTheoID_Volatile (0.00s)
--- PASS: TestDiffer_Unordered_KhongCoCap (0.00s)
--- PASS: TestDiffer_Volatile (0.00s)
--- PASS: TestCompareSpec_ChiUnordered (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.923s
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	1.753s
```

Các test differ sẵn có (`TestDiffer_*` ở `differ_test.go`) vẫn xanh: `Spec` nil giữ nguyên hành vi lát 1a.

- [ ] **Step 5: Cổng + integration + commit**

Golden replay đổi, nên chạy thêm `make test-int`:

```bash
go build ./... && make lint && make test
set -a && . /home/ddevtk/code/flash-sale-golang/.env && set +a && env -u RUN_CROSS_BACKEND make test-int 2>&1 | grep -E "^(--- FAIL|FAIL|ok|--- SKIP)|^--- PASS: TestGoldenFixture_ReplayRouterThat|^    --- PASS: TestGoldenFixture_ReplayRouterThat" | grep -v "no test files"
```

Expected `make test-int` (lọc; thời gian khác):

```
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	1.610s
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb	0.003s
ok  	github.com/ddevtk/flash-sale-golang/internal/health	1.671s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/authn	0.079s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/config	0.003s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/guard	0.012s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/httpx	0.008s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle	2.422s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/log	0.006s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/middleware	0.108s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/mirror	0.005s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/mq	0.027s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/obs	0.014s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/pg	0.006s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit	0.017s
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/redis	0.004s
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.914s
--- PASS: TestGoldenFixture_ReplayRouterThat (4.40s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree (0.98s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-bearer-rac (0.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-gach-cuoi (0.69s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-head (0.67s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-if-none-match (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-query-la (0.68s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	6.210s
ok  	github.com/ddevtk/flash-sale-golang/cmd/shadowproxy	0.008s
--- SKIP: TestAuthn_TokenNestJS_GoVerifyDuoc (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	1.483s
```

Cổng: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, `make test` không có dòng `FAIL`. `make test-int`: không có dòng `FAIL`; SKIP duy nhất là test xuyên backend (đã bỏ `RUN_CROSS_BACKEND`); cả 6 golden tree vẫn replay khớp (rule tree không khai spec, `ChiUnordered` của nil là nil).

```bash
git add cmd/api/golden_fixture_test.go internal/proxy/differ.go internal/proxy/differ_spec_test.go internal/proxy/spec.go
git commit -F - <<'EOF'
feat(proxy): differ có cấu trúc — lệch có Kind, unordered theo by, diff_volatile

- walk trả danh sách lệch {Path, Kind, Msg}; Kind thuộc gia-tri, kieu,
  thieu-key, thua-key, do-dai, phan-tu, status. Diffs vẫn là
  "<path>: <msg>" (riêng thân hai bên không phải JSON đổi thành
  "body: cả hai không phải JSON, byte khác nhau").
- Mảng tại đường unordered: dãy khoá by so theo vị trí; trong mỗi đoạn
  khoá bằng nhau so multiset theo JSON chuẩn hoá; phần tử lệch ghép cặp
  theo id rồi walk tiếp (đường dùng chỉ số phía nest).
- diff_volatile khi và chỉ khi mọi lệch là gia-tri ở đường volatile.
- CompareSpec.ChiUnordered: golden replay chỉ áp unordered của rule khớp
  (tbl.Match trên EscapedPath), không nới volatile.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

---

### Task 5: Report — cột nhóm status Nest, cổng `-min-2xx`, mẫu `-mau-volatile`

Spec §11.5 (Report) và DoD §11.A (≥150 match có status Nest 2xx); S12 cho mẫu volatile. Bảng thêm `match_2xx` (số match mà Nest trả 2xx) và `nest_2xx`/`nest_3xx`/`nest_4xx`/`nest_5xx` (đếm mọi dòng của rule theo `Result.NestStatus`). `-min-2xx N` làm exit 1 khi một rule trong `-require` có `match_2xx < N` (0 = tắt), để một phiên toàn 404 không "đạt" được. `-mau-volatile N` in N dòng `diff_volatile` đầu tiên (rule, uri, correlationId, diffs) và các đường volatile (đã chuẩn hoá bằng `proxy.ChuanHoaDuong`) theo số lần gặp trên mọi dòng `diff_volatile`.

**Files:**
- Modify: `test/shadow/report/report.go` (`dem` thêm 5 field; `mauVolatile`; `tally` gọi `tallyDayDu`; `render` thêm 5 cột; thêm `renderMau`; `check` nhận `min2xx`; import `strings`)
- Modify: `test/shadow/report/main.go` (doc; cờ `-min-2xx`, `-mau-volatile`, kiểm không âm; dùng `tallyDayDu`, `renderMau`)
- Test: `test/shadow/report/report_test.go` (helper `dongDayDu`, `dongStatus`; sửa số kỳ vọng của test sẵn có; thêm 3 test; thêm ca cho `TestReport_Run`)

**Interfaces:**
- Consumes: `proxy.Result`, hằng `proxy.Outcome*`, `proxy.ChuanHoaDuong` (Task 3).
- Produces:
  - `type dem struct { Tong, Match, Diff, DiffVolatile, Skip429, Skip304, SkipNestError, GoError int; Match2xx, Nest2xx, Nest3xx, Nest4xx, Nest5xx int }`.
  - `type mauVolatile struct { Dong []proxy.Result; Tong int; Duong map[string]int }`.
  - `func tallyDayDu(r io.Reader, since time.Time, soMau int) (map[string]*dem, *mauVolatile, error)`; `tally(r, since)` giữ chữ ký.
  - `func renderMau(w io.Writer, m *mauVolatile)`; `func check(d map[string]*dem, require []string, min, min2xx int) []string`.
  - Cờ: `-min-2xx N` (mặc định 0), `-mau-volatile N` (mặc định 0); âm thì exit 2.

- [ ] **Step 1: Viết test đỏ**

`test/shadow/report/report_test.go` — khối 1/6. Thay:

````go
)

// dong dựng một dòng results.jsonl đúng dạng differ ghi.
func dong(t *testing.T, ts, rule, outcome string) string {
	t.Helper()
	b, err := json.Marshal(proxy.Result{
		TS: ts, Rule: rule, Method: "GET", URI: "/x", CorrelationID: "req-1",
		NestStatus: 200, GoStatus: 200, Outcome: outcome, Diffs: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

````

Bằng:

````go
)

// dong dựng một dòng results.jsonl đúng dạng differ ghi (Nest trả 200).
func dong(t *testing.T, ts, rule, outcome string) string {
	t.Helper()
	return dongDayDu(t, proxy.Result{
		TS: ts, Rule: rule, Method: "GET", URI: "/x", CorrelationID: "req-1",
		NestStatus: 200, GoStatus: 200, Outcome: outcome, Diffs: []string{},
	})
}

// dongDayDu marshal một Result thành một dòng results.jsonl.
func dongDayDu(t *testing.T, r proxy.Result) string {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// dongStatus: như dong, với status Nest cho trước.
func dongStatus(t *testing.T, rule, outcome string, nestStatus int) string {
	t.Helper()
	return dongDayDu(t, proxy.Result{
		TS: "2026-09-20T03:04:05.123Z", Rule: rule, Method: "GET", URI: "/x", CorrelationID: "req-1",
		NestStatus: nestStatus, GoStatus: nestStatus, Outcome: outcome, Diffs: []string{},
	})
}

````

`test/shadow/report/report_test.go` — khối 2/6. Thay:

````go
	}
	want := map[string]*dem{
		ruleTree: {Tong: 11, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, SkipNestError: 2, GoError: 1},
		ruleShop: {Tong: 2, Match: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tally:\n nhận %s\n muốn %s", inDem(got), inDem(want))
	}
}
````

Bằng:

````go
	}
	want := map[string]*dem{
		ruleTree: {Tong: 11, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, SkipNestError: 2, GoError: 1,
			Match2xx: 3, Nest2xx: 11},
		ruleShop: {Tong: 2, Match: 2, Match2xx: 2, Nest2xx: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tally:\n nhận %s\n muốn %s", inDem(got), inDem(want))
	}
}

// TestReport_Tally_NhomStatusNest (spec §11.5): đếm theo nhóm status của
// Nest (2xx, 3xx, 4xx, 5xx) trên MỌI dòng của rule, và riêng số match có
// status Nest 2xx — cổng -min-2xx dùng số này để một phiên toàn 404 không
// "đạt" được.
func TestReport_Tally_NhomStatusNest(t *testing.T) {
	in := noiDong([]string{
		dongStatus(t, ruleShop, proxy.OutcomeMatch, 200),
		dongStatus(t, ruleShop, proxy.OutcomeDiff, 201),
		dongStatus(t, ruleShop, proxy.OutcomeSkip304, 304),
		dongStatus(t, ruleShop, proxy.OutcomeMatch, 404),
		dongStatus(t, ruleShop, proxy.OutcomeSkip429, 429),
		dongStatus(t, ruleShop, proxy.OutcomeMatch, 500),
		dongStatus(t, ruleShop, proxy.OutcomeSkipNestError, 502),
	})
	got, err := tally(strings.NewReader(in), time.Time{})
	if err != nil {
		t.Fatalf("tally: %v", err)
	}
	want := dem{Tong: 7, Match: 3, Diff: 1, Skip304: 1, Skip429: 1, SkipNestError: 1,
		Match2xx: 1, Nest2xx: 2, Nest3xx: 1, Nest4xx: 2, Nest5xx: 2}
	if got[ruleShop] == nil || *got[ruleShop] != want {
		t.Errorf("tally: nhận %+v, muốn %+v", got[ruleShop], want)
	}
}
````

`test/shadow/report/report_test.go` — khối 3/6. Thay:

````go
		t.Fatalf("tally: %v", err)
	}
	if want := (dem{Tong: 2, Match: 2}); got[ruleTree] == nil || *got[ruleTree] != want {
		t.Errorf("tally -since: nhận %+v, muốn %+v", got[ruleTree], want)
	}
````

Bằng:

````go
		t.Fatalf("tally: %v", err)
	}
	if want := (dem{Tong: 2, Match: 2, Match2xx: 2, Nest2xx: 2}); got[ruleTree] == nil || *got[ruleTree] != want {
		t.Errorf("tally -since: nhận %+v, muốn %+v", got[ruleTree], want)
	}
````

`test/shadow/report/report_test.go` — khối 4/6. Thay:

````go

// TestReport_Render_BangMarkdown: bảng Markdown theo rule (sắp theo chữ),
// đúng tám cột số của spec §6.3 (skip_nest_error đứng cạnh các cột skip).
func TestReport_Render_BangMarkdown(t *testing.T) {
	var buf bytes.Buffer
	render(&buf, map[string]*dem{
		ruleTree: {Tong: 11, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, SkipNestError: 2, GoError: 1},
		ruleShop: {Tong: 2, Match: 2},
	})
	want := "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | go_error |\n" +
		"|---|---:|---:|---:|---:|---:|---:|---:|---:|\n" +
		"| GET /api/v1/categories/tree | 11 | 3 | 1 | 1 | 2 | 1 | 2 | 1 |\n" +
		"| GET /api/v1/shops/{id} | 2 | 2 | 0 | 0 | 0 | 0 | 0 | 0 |\n"
	if buf.String() != want {
		t.Errorf("render:\n nhận\n%s muốn\n%s", buf.String(), want)
````

Bằng:

````go

// TestReport_Render_BangMarkdown: bảng Markdown theo rule (sắp theo chữ),
// tám cột outcome của spec §6.3 (skip_nest_error đứng cạnh các cột skip),
// rồi match_2xx và bốn cột nhóm status Nest (spec §11.5).
func TestReport_Render_BangMarkdown(t *testing.T) {
	var buf bytes.Buffer
	render(&buf, map[string]*dem{
		ruleTree: {Tong: 11, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, SkipNestError: 2, GoError: 1,
			Match2xx: 2, Nest2xx: 6, Nest3xx: 1, Nest4xx: 2, Nest5xx: 2},
		ruleShop: {Tong: 2, Match: 2, Match2xx: 2, Nest2xx: 2},
	})
	want := "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | go_error | match_2xx | nest_2xx | nest_3xx | nest_4xx | nest_5xx |\n" +
		"|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n" +
		"| GET /api/v1/categories/tree | 11 | 3 | 1 | 1 | 2 | 1 | 2 | 1 | 2 | 6 | 1 | 2 | 2 |\n" +
		"| GET /api/v1/shops/{id} | 2 | 2 | 0 | 0 | 0 | 0 | 0 | 0 | 2 | 2 | 0 | 0 | 0 |\n"
	if buf.String() != want {
		t.Errorf("render:\n nhận\n%s muốn\n%s", buf.String(), want)
````

`test/shadow/report/report_test.go` — khối 5/6. Thay:

````go
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			if got := check(tc.d, tc.require, 200); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("check = %q, muốn %q", got, tc.want)
			}
		})
	}
}
````

Bằng:

````go
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			if got := check(tc.d, tc.require, 200, 0); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("check = %q, muốn %q", got, tc.want)
			}
		})
	}
}

// TestReport_Check_Min2xx (spec §11.A DoD): -min-2xx N đòi mỗi rule trong
// -require có ít nhất N cặp match mà Nest trả 2xx. 0 là tắt.
func TestReport_Check_Min2xx(t *testing.T) {
	d := map[string]*dem{ruleShop: {Tong: 250, Match: 250, Match2xx: 149, Nest2xx: 149, Nest4xx: 101}}
	if got := check(d, []string{ruleShop}, 200, 0); got != nil {
		t.Errorf("min2xx = 0 (tắt): check = %q, muốn nil", got)
	}
	if got := check(d, []string{ruleShop}, 200, 149); got != nil {
		t.Errorf("min2xx = 149: check = %q, muốn nil", got)
	}
	want := []string{`rule "GET /api/v1/shops/{id}": match có nest 2xx = 149 < 150`}
	if got := check(d, []string{ruleShop}, 200, 150); !reflect.DeepEqual(got, want) {
		t.Errorf("min2xx = 150: check = %q, muốn %q", got, want)
	}
}

// TestReport_MauVolatile (S12): -mau-volatile N in N dòng diff_volatile đầu
// tiên (rule, uri, correlationId, diffs) và các đường volatile (đã chuẩn hoá
// chỉ số mảng) xếp theo số lần gặp trên MỌI dòng diff_volatile — bằng chứng
// soát tay dán vào PR cắt route.
func TestReport_MauVolatile(t *testing.T) {
	vol := func(uri, cid string, diffs ...string) string {
		return dongDayDu(t, proxy.Result{
			TS: "2026-09-20T03:04:05.123Z", Rule: ruleShop, Method: "GET", URI: uri, CorrelationID: cid,
			NestStatus: 200, GoStatus: 200, Outcome: proxy.OutcomeDiffVolatile, Diffs: diffs,
		})
	}
	in := noiDong([]string{
		vol("/api/v1/shops/a", "req-1", `data.viewedAt: nest="a" go="b"`),
		dong(t, "2026-09-20T03:04:05.123Z", ruleShop, proxy.OutcomeMatch),
		vol("/api/v1/shops/b", "req-2", `data.skus[0].soldCount: nest="1" go="2"`, `data.viewedAt: nest="c" go="d"`),
		vol("/api/v1/shops/c", "req-3", `data.skus[3].soldCount: nest="1" go="2"`),
	})
	_, mau, err := tallyDayDu(strings.NewReader(in), time.Time{}, 2)
	if err != nil {
		t.Fatalf("tallyDayDu: %v", err)
	}
	var buf bytes.Buffer
	renderMau(&buf, mau)
	want := "\n### diff_volatile mẫu (2/3 dòng)\n\n" +
		"- `GET /api/v1/shops/{id}` `/api/v1/shops/a` `req-1`: `data.viewedAt: nest=\"a\" go=\"b\"`\n" +
		"- `GET /api/v1/shops/{id}` `/api/v1/shops/b` `req-2`: `data.skus[0].soldCount: nest=\"1\" go=\"2\"`; `data.viewedAt: nest=\"c\" go=\"d\"`\n" +
		"\n| đường volatile | số lần |\n|---|---:|\n" +
		"| data.skus[*].soldCount | 2 |\n" +
		"| data.viewedAt | 2 |\n"
	if buf.String() != want {
		t.Errorf("renderMau:\n nhận\n%s\n muốn\n%s", buf.String(), want)
	}

	buf.Reset()
	_, rong, err := tallyDayDu(strings.NewReader(dong(t, "2026-09-20T03:04:05.123Z", ruleShop, proxy.OutcomeMatch)+"\n"), time.Time{}, 5)
	if err != nil {
		t.Fatalf("tallyDayDu: %v", err)
	}
	renderMau(&buf, rong)
	if want := "\n### diff_volatile mẫu (0/0 dòng)\n\n(không có dòng diff_volatile nào)\n"; buf.String() != want {
		t.Errorf("renderMau khi không có dòng nào:\n nhận %q\n muốn %q", buf.String(), want)
	}
}
````

`test/shadow/report/report_test.go` — khối 6/6. Thay:

````go
		{"-require lặp, rule vắng mặt", []string{"-in", in, "-require", ruleTree, "-require", ruleShop, "-min", "1"},
			1, "| GET /api/v1/shops/{id} | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |", `rule "GET /api/v1/shops/{id}": match 0 < 1`},
		{"file không có", []string{"-in", in + ".khong"}, 2, "", "no such file"},
		{"-since hỏng", []string{"-in", in, "-since", "hôm qua"}, 2, "", "-since"},
````

Bằng:

````go
		{"-require lặp, rule vắng mặt", []string{"-in", in, "-require", ruleTree, "-require", ruleShop, "-min", "1"},
			1, "| GET /api/v1/shops/{id} | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |", `rule "GET /api/v1/shops/{id}": match 0 < 1`},
		{"-min-2xx đạt", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree, "-min", "3", "-min-2xx", "3"},
			0, "| GET /api/v1/categories/tree | 3 | 3 | 0 | 0 | 0 | 0 | 0 | 0 | 3 | 3 | 0 | 0 | 0 |", ""},
		{"-min-2xx không đạt", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree, "-min", "3", "-min-2xx", "4"},
			1, "", "match có nest 2xx = 3 < 4"},
		{"-mau-volatile", []string{"-in", in, "-mau-volatile", "5"}, 0, "(không có dòng diff_volatile nào)", ""},
		{"-min-2xx âm", []string{"-in", in, "-min-2xx", "-1"}, 2, "", "-min-2xx"},
		{"-mau-volatile âm", []string{"-in", in, "-mau-volatile", "-1"}, 2, "", "-mau-volatile"},
		{"file không có", []string{"-in", in + ".khong"}, 2, "", "no such file"},
		{"-since hỏng", []string{"-in", in, "-since", "hôm qua"}, 2, "", "-since"},
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/shadow/report/ -count=1`

Expected: FAIL build — `dem` chưa có các field mới, `tallyDayDu`/`renderMau` chưa có, `check` còn 3 tham số:

```
# github.com/ddevtk/flash-sale-golang/test/shadow/report [github.com/ddevtk/flash-sale-golang/test/shadow/report.test]
test/shadow/report/report_test.go:88:4: unknown field Match2xx in struct literal of type dem
test/shadow/report/report_test.go:88:17: unknown field Nest2xx in struct literal of type dem
test/shadow/report/report_test.go:89:33: unknown field Match2xx in struct literal of type dem
test/shadow/report/report_test.go:89:46: unknown field Nest2xx in struct literal of type dem
test/shadow/report/report_test.go:115:3: unknown field Match2xx in struct literal of type dem
test/shadow/report/report_test.go:115:16: unknown field Nest2xx in struct literal of type dem
test/shadow/report/report_test.go:115:28: unknown field Nest3xx in struct literal of type dem
test/shadow/report/report_test.go:115:40: unknown field Nest4xx in struct literal of type dem
test/shadow/report/report_test.go:115:52: unknown field Nest5xx in struct literal of type dem
test/shadow/report/report_test.go:143:37: unknown field Match2xx in struct literal of type dem
test/shadow/report/report_test.go:143:37: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/test/shadow/report [build failed]
FAIL
```

- [ ] **Step 3: Cài đặt**

`test/shadow/report/main.go` — khối 1/5. Thay:

````go
// Command report đọc test/shadow/results.jsonl (shadowproxy ghi, mỗi cặp
// Nest/Go một dòng) và in bảng Markdown theo rule: tổng, match, diff,
// diff_volatile, skip_429, skip_304, skip_nest_error, go_error — spec §6.3.
// skip_nest_error (leg Nest lỗi, không mirror) hiện riêng, không tính vào ngưỡng.
//
//	go run ./test/shadow/report -since 2026-09-20T03:00:00Z \
//	    -require "GET /api/v1/categories/tree" -min 200
//
// Exit 0: đạt (hoặc không có -require). Exit 1: một rule trong -require có
// match < -min, hoặc diff + go_error > 0. Exit 2: dùng sai cờ hoặc không đọc
// được đầu vào.
package main

````

Bằng:

````go
// Command report đọc test/shadow/results.jsonl (shadowproxy ghi, mỗi cặp
// Nest/Go một dòng) và in bảng Markdown theo rule: tổng, match, diff,
// diff_volatile, skip_429, skip_304, skip_nest_error, go_error — spec §6.3 —
// rồi match_2xx và số dòng theo nhóm status Nest (spec §11.5).
// skip_nest_error (leg Nest lỗi, không mirror) hiện riêng, không tính vào ngưỡng.
//
//	go run ./test/shadow/report -since 2026-09-20T03:00:00Z \
//	    -require "GET /api/v1/shops/{id}" -min 200 -min-2xx 150 -mau-volatile 10
//
// -mau-volatile N in thêm N dòng diff_volatile mẫu và các đường volatile gặp
// nhiều nhất, để soát tay và dán vào PR cắt route (S12).
//
// Exit 0: đạt (hoặc không có -require). Exit 1: một rule trong -require có
// match < -min, match có status Nest 2xx < -min-2xx, hoặc diff + go_error > 0.
// Exit 2: dùng sai cờ hoặc không đọc được đầu vào.
package main

````

`test/shadow/report/main.go` — khối 2/5. Thay:

````go
	fs.Var(&require, "require", `rule bắt buộc đạt ngưỡng, đúng mẫu trong routes.yaml (lặp được), vd "GET /api/v1/categories/tree"`)
	min := fs.Int("min", 200, "số match tối thiểu cho mỗi rule trong -require")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
````

Bằng:

````go
	fs.Var(&require, "require", `rule bắt buộc đạt ngưỡng, đúng mẫu trong routes.yaml (lặp được), vd "GET /api/v1/categories/tree"`)
	min := fs.Int("min", 200, "số match tối thiểu cho mỗi rule trong -require")
	min2xx := fs.Int("min-2xx", 0, "số match tối thiểu có status Nest 2xx cho mỗi rule trong -require (0 = tắt)")
	soMau := fs.Int("mau-volatile", 0, "in N dòng diff_volatile mẫu và các đường volatile gặp nhiều nhất (0 = không in)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
````

`test/shadow/report/main.go` — khối 3/5. Thay:

````go
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "đối số thừa: %q\n", fs.Args())
		return 2
	}
````

Bằng:

````go
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "đối số thừa: %q\n", fs.Args())
		return 2
	}
	if *min2xx < 0 || *soMau < 0 {
		fmt.Fprintf(stderr, "-min-2xx và -mau-volatile không được âm (nhận %d, %d)\n", *min2xx, *soMau)
		return 2
	}
````

`test/shadow/report/main.go` — khối 4/5. Thay:

````go
	}
	defer f.Close()
	d, err := tally(f, since)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *in, err)
````

Bằng:

````go
	}
	defer f.Close()
	d, mau, err := tallyDayDu(f, since, *soMau)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *in, err)
````

`test/shadow/report/main.go` — khối 5/5. Thay:

````go
	}
	render(stdout, d)

	lyDo := check(d, require, *min)
	for _, l := range lyDo {
		fmt.Fprintln(stderr, "KHÔNG ĐẠT: "+l)
````

Bằng:

````go
	}
	render(stdout, d)
	if *soMau > 0 {
		renderMau(stdout, mau)
	}

	lyDo := check(d, require, *min, *min2xx)
	for _, l := range lyDo {
		fmt.Fprintln(stderr, "KHÔNG ĐẠT: "+l)
````

`test/shadow/report/report.go` — khối 1/9. Thay:

````go
	"io"
	"sort"
	"time"

````

Bằng:

````go
	"io"
	"sort"
	"strings"
	"time"

````

`test/shadow/report/report.go` — khối 2/9. Thay:

````go

// dem là số cặp của MỘT rule, theo từng outcome (spec §6.2). Tong là số dòng
// của rule, bằng tổng bảy cột còn lại.
type dem struct {
	Tong, Match, Diff, DiffVolatile, Skip429, Skip304, SkipNestError, GoError int
}

````

Bằng:

````go

// dem là số cặp của MỘT rule, theo từng outcome (spec §6.2). Tong là số dòng
// của rule, bằng tổng tám cột outcome.
//
// Nest2xx..Nest5xx đếm MỌI dòng của rule theo nhóm status Nest (spec §11.5);
// Match2xx là số match mà Nest trả 2xx — một phiên toàn 404 cũng "match" được,
// nên cổng -min-2xx đòi riêng số này.
type dem struct {
	Tong, Match, Diff, DiffVolatile, Skip429, Skip304, SkipNestError, GoError int

	Match2xx, Nest2xx, Nest3xx, Nest4xx, Nest5xx int
}

// mauVolatile là bằng chứng soát tay cho diff_volatile (S12): Dong là tối đa
// N dòng diff_volatile đầu tiên (thứ tự file), Tong là số dòng diff_volatile,
// Duong đếm số lần gặp mỗi đường volatile (đã chuẩn hoá [n] → [*]) trên MỌI
// dòng diff_volatile.
type mauVolatile struct {
	Dong  []proxy.Result
	Tong  int
	Duong map[string]int
}

````

`test/shadow/report/report.go` — khối 3/9. Thay:

````go
// im lặng thì dòng bị bỏ có thể chính là dòng diff.
func tally(r io.Reader, since time.Time) (map[string]*dem, error) {
	out := map[string]*dem{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, min(64*1024, tranDong)), tranDong)
````

Bằng:

````go
// im lặng thì dòng bị bỏ có thể chính là dòng diff.
func tally(r io.Reader, since time.Time) (map[string]*dem, error) {
	out, _, err := tallyDayDu(r, since, 0)
	return out, err
}

// tallyDayDu như tally, và gom thêm mẫu diff_volatile: giữ soMau dòng đầu
// tiên, đếm đường volatile trên mọi dòng diff_volatile (xem mauVolatile).
func tallyDayDu(r io.Reader, since time.Time, soMau int) (map[string]*dem, *mauVolatile, error) {
	out := map[string]*dem{}
	mau := &mauVolatile{Duong: map[string]int{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, min(64*1024, tranDong)), tranDong)
````

`test/shadow/report/report.go` — khối 4/9. Thay:

````go
		}
		if err := json.Unmarshal(line, &res); err != nil {
			return nil, fmt.Errorf("dòng %d: %w", n, err)
		}
		if res.Error != "" && res.TS == "" && res.Outcome == "" {
			return nil, fmt.Errorf("dòng %d: differ ghi dòng lỗi thay cho kết quả (rule %q): %s", n, res.Rule, res.Error)
		}
		ts, err := time.Parse(time.RFC3339, res.TS)
		if err != nil {
			return nil, fmt.Errorf("dòng %d: ts %q: %w", n, res.TS, err)
		}
		if ts.Before(since) {
````

Bằng:

````go
		}
		if err := json.Unmarshal(line, &res); err != nil {
			return nil, nil, fmt.Errorf("dòng %d: %w", n, err)
		}
		if res.Error != "" && res.TS == "" && res.Outcome == "" {
			return nil, nil, fmt.Errorf("dòng %d: differ ghi dòng lỗi thay cho kết quả (rule %q): %s", n, res.Rule, res.Error)
		}
		ts, err := time.Parse(time.RFC3339, res.TS)
		if err != nil {
			return nil, nil, fmt.Errorf("dòng %d: ts %q: %w", n, res.TS, err)
		}
		if ts.Before(since) {
````

`test/shadow/report/report.go` — khối 5/9. Thay:

````go
		case proxy.OutcomeDiffVolatile:
			d.DiffVolatile++
		case proxy.OutcomeSkip429:
			d.Skip429++
````

Bằng:

````go
		case proxy.OutcomeDiffVolatile:
			d.DiffVolatile++
			mau.Tong++
			if len(mau.Dong) < soMau {
				mau.Dong = append(mau.Dong, res.Result)
			}
			for _, s := range res.Diffs {
				if duong, _, ok := strings.Cut(s, ": "); ok {
					mau.Duong[proxy.ChuanHoaDuong(duong)]++
				}
			}
		case proxy.OutcomeSkip429:
			d.Skip429++
````

`test/shadow/report/report.go` — khối 6/9. Thay:

````go
			d.GoError++
		default:
			return nil, fmt.Errorf("dòng %d: outcome lạ %q", n, res.Outcome)
		}
		d.Tong++
		out[res.Rule] = d
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("dòng %d: %w", n, err)
	}
	return out, nil
}

````

Bằng:

````go
			d.GoError++
		default:
			return nil, nil, fmt.Errorf("dòng %d: outcome lạ %q", n, res.Outcome)
		}
		d.Tong++
		switch res.NestStatus / 100 {
		case 2:
			d.Nest2xx++
			if res.Outcome == proxy.OutcomeMatch {
				d.Match2xx++
			}
		case 3:
			d.Nest3xx++
		case 4:
			d.Nest4xx++
		case 5:
			d.Nest5xx++
		}
		out[res.Rule] = d
	}
	if err := sc.Err(); err != nil {
		return nil, nil, fmt.Errorf("dòng %d: %w", n, err)
	}
	return out, mau, nil
}

````

`test/shadow/report/report.go` — khối 7/9. Thay:

````go
// Bảng này là bằng chứng dán vào PR cắt route (spec §10.4). skip_nest_error
// (leg Nest lỗi, không có mirror) hiện riêng để người đọc thấy phiên có bao
// nhiêu request Nest lỗi, nhưng KHÔNG tính vào ngưỡng (xem check).
func render(w io.Writer, d map[string]*dem) {
	rules := make([]string, 0, len(d))
````

Bằng:

````go
// Bảng này là bằng chứng dán vào PR cắt route (spec §10.4). skip_nest_error
// (leg Nest lỗi, không có mirror) hiện riêng để người đọc thấy phiên có bao
// nhiêu request Nest lỗi, nhưng KHÔNG tính vào ngưỡng (xem check). Sau tám
// cột outcome là match_2xx và số dòng theo nhóm status Nest (spec §11.5).
func render(w io.Writer, d map[string]*dem) {
	rules := make([]string, 0, len(d))
````

`test/shadow/report/report.go` — khối 8/9. Thay:

````go
	}
	sort.Strings(rules)
	fmt.Fprintln(w, "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | go_error |")
	fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|---:|")
	for _, r := range rules {
		c := d[r]
		fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d | %d | %d |\n",
			r, c.Tong, c.Match, c.Diff, c.DiffVolatile, c.Skip429, c.Skip304, c.SkipNestError, c.GoError)
	}
}

// check trả lý do KHÔNG ĐẠT của từng rule trong require, theo thứ tự đã cho
// (nil khi mọi rule đều đạt). Một rule không đạt khi match < min, hoặc
// diff + go_error > 0 (go_error tính như một diff, spec §6.2). diff_volatile
// và skip_* (kể cả skip_nest_error: lỗi phía Nest thì không có mirror, không
// có gì để đổ cho Go) không làm trượt. Rule vắng mặt trong d coi như toàn số 0.
func check(d map[string]*dem, require []string, min int) []string {
	var out []string
	for _, r := range require {
````

Bằng:

````go
	}
	sort.Strings(rules)
	fmt.Fprintln(w, "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | skip_nest_error | go_error | match_2xx | nest_2xx | nest_3xx | nest_4xx | nest_5xx |")
	fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
	for _, r := range rules {
		c := d[r]
		fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n",
			r, c.Tong, c.Match, c.Diff, c.DiffVolatile, c.Skip429, c.Skip304, c.SkipNestError, c.GoError,
			c.Match2xx, c.Nest2xx, c.Nest3xx, c.Nest4xx, c.Nest5xx)
	}
}

// renderMau in phần mẫu diff_volatile (S12) sau bảng: các dòng mẫu (rule,
// uri, correlationId, diffs), rồi bảng đường volatile theo số lần gặp giảm
// dần (bằng nhau thì theo chữ).
func renderMau(w io.Writer, m *mauVolatile) {
	fmt.Fprintf(w, "\n### diff_volatile mẫu (%d/%d dòng)\n\n", len(m.Dong), m.Tong)
	if m.Tong == 0 {
		fmt.Fprintln(w, "(không có dòng diff_volatile nào)")
		return
	}
	for _, r := range m.Dong {
		diffs := make([]string, len(r.Diffs))
		for i, s := range r.Diffs {
			diffs[i] = "`" + s + "`"
		}
		fmt.Fprintf(w, "- `%s` `%s` `%s`: %s\n", r.Rule, r.URI, r.CorrelationID, strings.Join(diffs, "; "))
	}
	duong := make([]string, 0, len(m.Duong))
	for p := range m.Duong {
		duong = append(duong, p)
	}
	sort.Slice(duong, func(i, j int) bool {
		if m.Duong[duong[i]] != m.Duong[duong[j]] {
			return m.Duong[duong[i]] > m.Duong[duong[j]]
		}
		return duong[i] < duong[j]
	})
	fmt.Fprint(w, "\n| đường volatile | số lần |\n|---|---:|\n")
	for _, p := range duong {
		fmt.Fprintf(w, "| %s | %d |\n", p, m.Duong[p])
	}
}

// check trả lý do KHÔNG ĐẠT của từng rule trong require, theo thứ tự đã cho
// (nil khi mọi rule đều đạt). Một rule không đạt khi match < min, khi
// min2xx > 0 mà số match có status Nest 2xx < min2xx (spec §11.A DoD), hoặc
// diff + go_error > 0 (go_error tính như một diff, spec §6.2). diff_volatile
// và skip_* (kể cả skip_nest_error: lỗi phía Nest thì không có mirror, không
// có gì để đổ cho Go) không làm trượt. Rule vắng mặt trong d coi như toàn số 0.
func check(d map[string]*dem, require []string, min, min2xx int) []string {
	var out []string
	for _, r := range require {
````

`test/shadow/report/report.go` — khối 9/9. Thay:

````go
			out = append(out, fmt.Sprintf("rule %q: match %d < %d", r, c.Match, min))
		}
		if bad := c.Diff + c.GoError; bad > 0 {
			out = append(out, fmt.Sprintf("rule %q: diff + go_error = %d > 0", r, bad))
````

Bằng:

````go
			out = append(out, fmt.Sprintf("rule %q: match %d < %d", r, c.Match, min))
		}
		if min2xx > 0 && c.Match2xx < min2xx {
			out = append(out, fmt.Sprintf("rule %q: match có nest 2xx = %d < %d", r, c.Match2xx, min2xx))
		}
		if bad := c.Diff + c.GoError; bad > 0 {
			out = append(out, fmt.Sprintf("rule %q: diff + go_error = %d > 0", r, bad))
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/shadow/report/ -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL|\s+report)'`

Expected (không có dòng `FAIL`):

```
--- PASS: TestReport_Tally_DemTheoRuleVaOutcome (0.00s)
--- PASS: TestReport_Tally_NhomStatusNest (0.00s)
--- PASS: TestReport_Tally_Since (0.00s)
--- PASS: TestReport_Tally_DongHong (0.00s)
--- PASS: TestReport_Tally_DongQuaDai (0.00s)
--- PASS: TestReport_Render_BangMarkdown (0.00s)
--- PASS: TestReport_Check (0.00s)
--- PASS: TestReport_Check_Min2xx (0.00s)
--- PASS: TestReport_MauVolatile (0.00s)
--- PASS: TestReport_Run (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/report	0.004s
```

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add test/shadow/report/main.go test/shadow/report/report.go test/shadow/report/report_test.go
git commit -F - <<'EOF'
feat(report): cột nhóm status Nest, cổng -min-2xx, mẫu -mau-volatile

- Bảng thêm match_2xx và nest_2xx/3xx/4xx/5xx (đếm theo Result.NestStatus
  trên mọi dòng của rule).
- -min-2xx N: exit 1 khi một rule trong -require có số match với status
  Nest 2xx nhỏ hơn N (0 = tắt) — DoD spec §11.A đòi ≥150.
- -mau-volatile N: in N dòng diff_volatile mẫu (rule, uri, correlationId,
  diffs) và các đường volatile (đã chuẩn hoá [n] → [*]) theo số lần gặp,
  để soát tay và dán vào PR cắt route (S12).

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---

### Task 6: Độ bền của mirror — Go/Nest đứt giữa thân

Spec §11.5 (Độ bền), KS1b nền Go §7b–7c.
- **Go đứt giữa thân.** Ctx của bản mirror không có `http.ServerContextKey`, nên `ReverseProxy` nuốt lỗi chép thân: recorder giữ 200 cùng thân cụt, cặp ra `diff` đổ cho Go. `mirrorRP.Transport` bọc `resp.Body`: lỗi `Read` đầu tiên khác `io.EOF` ghi vào `loiMirror` của lần gọi, nên cặp ra `go_error` kèm `go: đọc thân response của Go: …`.
- **Nest đứt giữa thân.** Leg Nest chạy trong ctx của server, nên `ReverseProxy` `panic(http.ErrAbortHandler)` và trước đây không có dòng differ nào. Leg Nest được bọc `recover`: gặp `http.ErrAbortHandler` thì ghi `skip_nest_error` (`nest: nest đứt giữa thân`), không mirror, chép phần đã nhận rồi `panic(http.ErrAbortHandler)` lại để client bị cắt kết nối như ở mode nest. Panic khác thì panic lại nguyên, không ghi gì.

Test dùng upstream hijack cắt giữa thân (Content-Length 100, chỉ gửi vài byte rồi đóng). Test phía Nest chạy proxy sau `httptest.NewServer` để có ctx server thật.

**Files:**
- Modify: `internal/proxy/proxy.go` (doc `Captured`; `New` đặt `mirrorRP.Transport`; thêm `transportGhiLoiThan`, `thanGhiLoi`, `loiNestDutGiuaThan`, `goiNestShadow`; `serveShadow` gọi `goiNestShadow`; doc `goiMirror`; import `errors`)
- Test: `internal/proxy/proxy_ketqua_test.go` (import `io`; helper `catGiuaThan`; thêm một dòng vào `TestProxy_KetQua_TungDongBangOutcome`; thêm 3 test cuối file)

**Interfaces:**
- Consumes: `loiMirror`, `loiMirrorKey`, `ghiLoiMirror`, `goiMirror`, `copyTo`, `serveShadow` (sẵn có); `Rule` (Task 3); `quaDiffer`, `goServer`, `traVe`, `shadowProxy`, `newTestDiffer`, `docKetQua` (test sẵn có).
- Produces (không export):
  - `type transportGhiLoiThan struct{ base http.RoundTripper }` (RoundTripper của `mirrorRP`), `type thanGhiLoi struct{ io.ReadCloser; loi *loiMirror }`.
  - `var loiNestDutGiuaThan = errors.New("nest đứt giữa thân")`.
  - `func (p *Proxy) goiNestShadow(w http.ResponseWriter, nestRec *httptest.ResponseRecorder, r *http.Request, rule Rule)`.
  - Helper test: `func catGiuaThan(dauThan string) http.Handler`, `type panicTransport struct{ v any }`.

- [ ] **Step 1: Viết test đỏ**

`internal/proxy/proxy_ketqua_test.go` — khối 1/5. Thay:

````go
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
````

Bằng:

````go
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
````

`internal/proxy/proxy_ketqua_test.go` — khối 2/5. Thay:

````go
		case <-time.After(5 * time.Second):
		}
	})
}
````

Bằng:

````go
		case <-time.After(5 * time.Second):
		}
	})
}

// catGiuaThan là upstream trả 200 với Content-Length 100 nhưng chỉ gửi
// dauThan rồi đóng kết nối (hijack): bên đọc gặp io.ErrUnexpectedEOF giữa
// thân — "đứt giữa thân".
func catGiuaThan(dauThan string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			panic(err)
		}
		defer conn.Close()
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n" + dauThan)
		_ = buf.Flush()
	})
}
````

`internal/proxy/proxy_ketqua_test.go` — khối 3/5. Thay:

````go
// TestProxy_KetQua_TungDongBangOutcome (spec §6.1, §6.2): đi trọn đường
// proxy → hai upstream → JSONDiffer, mỗi dòng của bảng phân loại một ca.
// go_error gồm ba nguồn: Go chết (từ chối kết nối), Go không trả header
// trong mirrorTimeout, và Go trả header rồi treo giữa thân. Ở mọi ca client
// vẫn nhận nguyên response của Nest, và dòng kết quả mang rule mẫu cùng
// correlation id proxy sinh.
func TestProxy_KetQua_TungDongBangOutcome(t *testing.T) {
	goChet := httptest.NewServer(http.NotFoundHandler())
````

Bằng:

````go
// TestProxy_KetQua_TungDongBangOutcome (spec §6.1, §6.2): đi trọn đường
// proxy → hai upstream → JSONDiffer, mỗi dòng của bảng phân loại một ca.
// go_error gồm bốn nguồn: Go chết (từ chối kết nối), Go không trả header
// trong mirrorTimeout, Go trả header rồi treo giữa thân, và Go đứt kết nối
// giữa thân (spec §11.5). Ở mọi ca client vẫn nhận nguyên response của Nest,
// và dòng kết quả mang rule mẫu cùng correlation id proxy sinh.
func TestProxy_KetQua_TungDongBangOutcome(t *testing.T) {
	goChet := httptest.NewServer(http.NotFoundHandler())
````

`internal/proxy/proxy_ketqua_test.go` — khối 4/5. Thay:

````go
		{"go_error Go treo giữa thân", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, treoToiKhiHuy(true)) }, OutcomeGoError, 0},
		{"skip_429 Nest", traVe(429, `{"msg":"chậm lại"}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeSkip429, 200},
````

Bằng:

````go
		{"go_error Go treo giữa thân", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, treoToiKhiHuy(true)) }, OutcomeGoError, 0},
		{"go_error Go đứt giữa thân", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, catGiuaThan(`{"data":[`)) }, OutcomeGoError, 0},
		{"skip_429 Nest", traVe(429, `{"msg":"chậm lại"}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeSkip429, 200},
````

`internal/proxy/proxy_ketqua_test.go` — khối 5/5. Thay:

````go
				t.Errorf("rule=%q correlationId=%q", r.Rule, r.CorrelationID)
			}
		})
	}
}
````

Bằng:

````go
				t.Errorf("rule=%q correlationId=%q", r.Rule, r.CorrelationID)
			}
		})
	}
}

// TestProxy_GoDutGiuaThan_LoiDocThan (spec §11.5): Go gửi header rồi đứt
// kết nối giữa thân. ReverseProxy không gọi ErrorHandler cho lỗi chép thân,
// và ctx của mirror không có http.ServerContextKey nên nó cũng không panic —
// Transport của mirror phải tự ghi lỗi đọc thân, để cặp ra go_error kèm lỗi
// thay vì "diff" (JSON hỏng) đổ cho Go.
func TestProxy_GoDutGiuaThan_LoiDocThan(t *testing.T) {
	r, rec := quaDiffer(t, traVe(200, `{"a":1}`), goServer(t, catGiuaThan(`{"data":[`)))
	if r.Outcome != OutcomeGoError || len(r.Diffs) != 1 || !strings.HasPrefix(r.Diffs[0], "go: đọc thân response của Go: ") {
		t.Errorf("outcome=%q diffs=%q, muốn go_error với diffs [\"go: đọc thân response của Go: …\"]", r.Outcome, r.Diffs)
	}
	if rec.Code != 200 || rec.Body.String() != `{"a":1}` {
		t.Errorf("client nhận %d %q, muốn nguyên response Nest", rec.Code, rec.Body.String())
	}
}

// TestProxy_NestDutGiuaThan_SkipNestErrorVaCatClient (spec §11.5): ở mode
// shadow, leg Nest chạy trong ctx của server nên Nest đứt giữa thân làm
// ReverseProxy panic(http.ErrAbortHandler). Proxy phải: ghi đúng một dòng
// skip_nest_error ("nest đứt giữa thân"), KHÔNG mirror, rồi panic lại để
// client bị cắt kết nối y như ở mode nest — không nhận một 200 trọn vẹn.
// Proxy chạy sau httptest.NewServer để có ctx server thật.
func TestProxy_NestDutGiuaThan_SkipNestErrorVaCatClient(t *testing.T) {
	nest := httptest.NewServer(catGiuaThan(`{"data":[`))
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream(`{"a":1}`)
	var buf bytes.Buffer
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
`), nest.URL, goServer(t, goUp.handler()), testMirrorSecret, newTestDiffer(&buf, nil), silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	front := httptest.NewServer(p)

	resp, err := front.Client().Get(front.URL + "/api/v1/products")
	if err == nil {
		_, err = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	if err == nil {
		t.Error("client đọc trọn response, muốn bị cắt kết nối như mode nest")
	}
	// Close chờ handler của proxy chạy xong: dòng kết quả được ghi trong
	// goroutine của server, trước khi nó panic lại.
	front.Close()
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer scancel()
	p.Shutdown(sctx)

	if n := goUp.hitCount(); n != 0 {
		t.Errorf("Go nhận %d request, muốn 0 — Nest đứt thì không mirror", n)
	}
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	if r := kq[0]; r.Outcome != OutcomeSkipNestError || r.GoStatus != 0 ||
		len(r.Diffs) != 1 || r.Diffs[0] != "nest: nest đứt giữa thân" {
		t.Errorf("outcome=%q goStatus=%d diffs=%q, muốn skip_nest_error, 0, [\"nest: nest đứt giữa thân\"]",
			r.Outcome, r.GoStatus, r.Diffs)
	}
}

// panicTransport là Transport panic với giá trị cho trước.
type panicTransport struct{ v any }

func (p panicTransport) RoundTrip(*http.Request) (*http.Response, error) { panic(p.v) }

// TestProxy_NestPanicKhac_PanicLaiNguyen: recover ở leg Nest chỉ xử lý
// http.ErrAbortHandler. Panic khác đi tiếp nguyên giá trị, differ không nhận
// gì (net/http của server sẽ log và cắt kết nối như trước).
func TestProxy_NestPanicKhac_PanicLaiNguyen(t *testing.T) {
	p, d, _ := shadowProxy(t, `- match: "GET /api/v1/products"
  mode: shadow
`)
	p.nest.Transport = panicTransport{v: "boom"}

	func() {
		defer func() {
			if rec := recover(); rec != "boom" {
				t.Errorf("recover() = %v, muốn panic nguyên giá trị \"boom\"", rec)
			}
		}()
		p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))
	}()
	select {
	case c := <-d.calls:
		t.Errorf("differ nhận %+v, muốn không có lời gọi nào", c)
	default:
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ -count=1`

Expected: FAIL. Go đứt giữa thân còn ra `diff`; Nest đứt giữa thân không ghi dòng nào. `TestProxy_NestPanicKhac_PanicLaiNguyen` **xanh ngay** (chưa có `recover` thì panic vốn đi tiếp nguyên); nó giữ cho `recover` ở Step 3 không nuốt panic lạ. Dòng `httputil: … read error during body copy` là log của reverse proxy phía Nest, có cả ở mode nest:

```
--- FAIL: TestProxy_KetQua_TungDongBangOutcome (0.43s)
    --- FAIL: TestProxy_KetQua_TungDongBangOutcome/go_error_Go_đứt_giữa_thân (0.00s)
        proxy_ketqua_test.go:135: outcome "diff", muốn "go_error" (diffs ["body: go không phải JSON hợp lệ (unexpected EOF), nest thì có"])
        proxy_ketqua_test.go:138: goStatus 200, muốn 0
--- FAIL: TestProxy_GoDutGiuaThan_LoiDocThan (0.00s)
    proxy_ketqua_test.go:266: outcome="diff" diffs=["body: go không phải JSON hợp lệ (unexpected EOF), nest thì có"], muốn go_error với diffs ["go: đọc thân response của Go: …"]
2026/09/19 17:49:53 httputil: ReverseProxy read error during body copy: unexpected EOF
--- FAIL: TestProxy_NestDutGiuaThan_SkipNestErrorVaCatClient (0.00s)
    proxy_ketqua_test.go:312: muốn đúng 1 dòng kết quả, nhận 0:
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.989s
FAIL
```

- [ ] **Step 3: Cài đặt**

`internal/proxy/proxy.go` — khối 1/6. Thay:

````go
	"bytes"
	"context"
	"fmt"
	"io"
````

Bằng:

````go
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
````

`internal/proxy/proxy.go` — khối 2/6. Thay:

````go
//
// Phía Nest: Err khác nil khi ErrorHandler của reverse proxy phía Nest chạy
// (client huỷ, Nest sập, từ chối kết nối). Status khi đó là 502 mà client
// nhận, thân rỗng. Không có bản mirror nào đi kèm (goResp nil).
type Captured struct {
	Status int
````

Bằng:

````go
//
// Phía Nest: Err khác nil khi ErrorHandler của reverse proxy phía Nest chạy
// (client huỷ, Nest sập, từ chối kết nối) — Status khi đó là 502 mà client
// nhận, thân rỗng — hoặc khi Nest đứt giữa thân (Status là status Nest đã
// gửi, Body là phần đã nhận). Không có bản mirror nào đi kèm (goResp nil).
type Captured struct {
	Status int
````

`internal/proxy/proxy.go` — khối 3/6. Thay:

````go
	}
	mirrorRP := newReverseProxy(g, mirrorSecret)
	mirrorRP.ErrorHandler = ghiLoiMirror
	// httputil tự log (qua ErrorLog, mặc định là log chuẩn ra stderr) các lỗi
````

Bằng:

````go
	}
	mirrorRP := newReverseProxy(g, mirrorSecret)
	mirrorRP.Transport = transportGhiLoiThan{base: http.DefaultTransport}
	mirrorRP.ErrorHandler = ghiLoiMirror
	// httputil tự log (qua ErrorLog, mặc định là log chuẩn ra stderr) các lỗi
````

`internal/proxy/proxy.go` — khối 4/6. Thay:

````go
	}
	w.WriteHeader(http.StatusBadGateway)
}

````

Bằng:

````go
	}
	w.WriteHeader(http.StatusBadGateway)
}

// transportGhiLoiThan là Transport của mirrorRP (spec §11.5): bọc resp.Body
// để lỗi đọc thân (Go đứt giữa thân) được ghi vào loiMirror của lần gọi.
// ReverseProxy không gọi ErrorHandler cho lỗi lúc chép thân, và ctx của bản
// mirror không có http.ServerContextKey nên nó cũng không panic — chỉ dừng
// chép, để lại recorder với status 200 và thân cụt. Không bắt ở đây thì cặp
// đó ra "diff" (JSON hỏng) đổ cho Go thay vì go_error.
type transportGhiLoiThan struct{ base http.RoundTripper }

func (t transportGhiLoiThan) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if l, ok := req.Context().Value(loiMirrorKey{}).(*loiMirror); ok {
		resp.Body = &thanGhiLoi{ReadCloser: resp.Body, loi: l}
	}
	return resp, nil
}

// thanGhiLoi ghi lỗi Read ĐẦU TIÊN khác io.EOF vào loi, nếu lần gọi chưa có
// lỗi nào. Chỉ goroutine đang chạy mirrorRP.ServeHTTP đọc thân, nên không cần
// khoá (xem loiMirror).
type thanGhiLoi struct {
	io.ReadCloser
	loi *loiMirror
}

func (b *thanGhiLoi) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF && b.loi.err == nil {
		b.loi.err = fmt.Errorf("đọc thân response của Go: %w", err)
	}
	return n, err
}

````

`internal/proxy/proxy.go` — khối 5/6. Thay:

````go
	var loiN loiMirror
	nestRec := httptest.NewRecorder()
	p.nest.ServeHTTP(nestRec, r.WithContext(context.WithValue(r.Context(), loiNestKey{}, &loiN)))

	copyTo(w, nestRec)
````

Bằng:

````go
	var loiN loiMirror
	nestRec := httptest.NewRecorder()
	p.goiNestShadow(w, nestRec, r.WithContext(context.WithValue(r.Context(), loiNestKey{}, &loiN)), rule)

	copyTo(w, nestRec)
````

`internal/proxy/proxy.go` — khối 6/6. Thay:

````go
}

// goiMirror gửi bản mirror sang Go, trần thời gian p.mirrorTimeout, và chụp
// response. Captured.Err khác nil (không status, không thân) khi:
//   - ErrorHandler của mirrorRP chạy: Go chết, từ chối kết nối, hoặc hết giờ
//     trước khi Go trả header;
//   - hết giờ khi đang nhận thân: ReverseProxy KHÔNG gọi ErrorHandler cho
//     lỗi lúc chép thân, chỉ dừng chép, nên recorder giữ status 200 và một
//     thân cụt. Không bắt ca này thì cặp đó thành "diff" (JSON hỏng) thay
````

Bằng:

````go
}

// loiNestDutGiuaThan là lý do của dòng skip_nest_error khi leg Nest đứt giữa
// thân (spec §11.5).
var loiNestDutGiuaThan = errors.New("nest đứt giữa thân")

// goiNestShadow chạy leg Nest của nhánh shadow vào nestRec. Request mang ctx
// của server (http.ServerContextKey), nên khi Nest đứt giữa thân,
// ReverseProxy panic(http.ErrAbortHandler). Khi đó: ghi một dòng
// skip_nest_error, chép phần đã nhận ra w, rồi panic(http.ErrAbortHandler)
// lại để client bị cắt kết nối y như ở mode nest — nuốt panic sẽ trả client
// một response cụt như thể thành công. Không mirror: không có response Nest
// trọn vẹn để so. Panic khác thì panic lại nguyên, không ghi gì.
func (p *Proxy) goiNestShadow(w http.ResponseWriter, nestRec *httptest.ResponseRecorder, r *http.Request, rule Rule) {
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if rec == http.ErrAbortHandler {
			p.logger.Warn("nest đứt giữa thân — không mirror",
				slog.String("rule", rule.Match), slog.String("path", r.URL.Path))
			if p.diff != nil {
				p.diff.Compare(rule, r,
					&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes(), Err: loiNestDutGiuaThan},
					nil)
			}
			copyTo(w, nestRec)
		}
		panic(rec)
	}()
	p.nest.ServeHTTP(nestRec, r)
}

// goiMirror gửi bản mirror sang Go, trần thời gian p.mirrorTimeout, và chụp
// response. Captured.Err khác nil (không status, không thân) khi:
//   - ErrorHandler của mirrorRP chạy: Go chết, từ chối kết nối, hoặc hết giờ
//     trước khi Go trả header;
//   - đọc thân lỗi: Go đứt giữa thân (transportGhiLoiThan ghi lỗi), hoặc
//     hết giờ khi đang nhận thân. ReverseProxy KHÔNG gọi ErrorHandler cho
//     lỗi lúc chép thân, chỉ dừng chép, nên recorder giữ status 200 và một
//     thân cụt. Không bắt ca này thì cặp đó thành "diff" (JSON hỏng) thay
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)' | grep -E 'FAIL|KetQua_TungDong|DutGiuaThan|PanicKhac|^ok'`

Expected (không có dòng `FAIL`):

```
--- PASS: TestProxy_KetQua_TungDongBangOutcome (0.42s)
--- PASS: TestProxy_GoDutGiuaThan_LoiDocThan (0.00s)
--- PASS: TestProxy_NestDutGiuaThan_SkipNestErrorVaCatClient (0.00s)
--- PASS: TestProxy_NestPanicKhac_PanicLaiNguyen (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.980s
```

Thêm: `go test ./internal/proxy/ -count=3 -race` phải `ok`. Dòng kết quả phía Nest được ghi trong goroutine của server, nên test gọi `front.Close()` (chờ handler xong) trước khi đọc buffer.

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add internal/proxy/proxy.go internal/proxy/proxy_ketqua_test.go
git commit -F - <<'EOF'
feat(proxy): độ bền mirror — Go/Nest đứt giữa thân

- mirrorRP dùng Transport bọc resp.Body: lỗi Read đầu tiên khác io.EOF
  ghi vào loiMirror của lần gọi, nên Go đứt giữa thân ra go_error (kèm
  "đọc thân response của Go: …") thay vì "diff" JSON hỏng.
- Leg Nest ở serveShadow bọc recover: http.ErrAbortHandler (Nest đứt giữa
  thân) → ghi skip_nest_error "nest đứt giữa thân", không mirror, chép
  phần đã nhận rồi panic lại để client bị cắt như mode nest. Panic khác
  panic lại nguyên.
- Test dùng upstream hijack cắt giữa thân cho cả hai phía; proxy chạy sau
  httptest.NewServer để có ctx server thật.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---

### Task 7: Decode segment toàn cục — `middleware.DecodeSegments`, `httpx.WriteRouteNotFound`

Spec §11.4, KS1b mảng nền Go (bản sửa C1). Middleware toàn cục `forRoutes('*')` của Nest được đăng ký thành `'/api/v1/{*path}'`, nên mọi segment sau `/api/v1` bị `decodeURIComponent`. Segment hỏng thì Nest trả 400 `Failed to decode param '<segment thô>'` **trước khi so route**: trước mọi guard (không 401, không ZADD), và kể cả khi không route nào khớp. Task này thêm bước đó ở cấp mux của Go, và tách `notFoundEnvelope` của `wire.go` thành `httpx.WriteRouteNotFound` để Task 8 dùng lại.

Mọi ca trong test đã probe trên Nest `:8100` lúc soạn plan (GET, XFF `10.77.9.7`):

| Request | Nest |
|---|---|
| `/api/v1/health/%FF` | 400 `Failed to decode param '%FF'` |
| `/api/v1/nope/%C0%80` | 400 `… '%C0%80'` |
| `/api/v1/categories/tree%FF` | 400 `… 'tree%FF'` (cả segment thô) |
| `/api/v1/x/%ff` | 400 `… '%ff'` (giữ hoa/thường) |
| `/api/v1/x/{a}%FF` | 400 `… '{a}%FF'` (chuỗi thô, không escape lại) |
| `/api/v1/x/%ED%A0%80`, `/api/v1/x/%F4%90%80%80`, `/api/v1/a/%E0%A4`, `/api/v1/x/%E1%BB%87%FF` | 400, msg là segment thô |
| `/api/v1/x%2F%FF` | 400 `… 'x%2F%FF'` (`%2F` không tách segment) |
| `/api/v1//%FF`, `/api/v1/%FF/`, `/api/v1/%2e%2e/%FF`, `/api/v1/x/%F0%9F%98%80/%FF`, `/api/v1/%FF?q=%FF` | 400 `… '%FF'` |
| `/API/V1/zzz/%FF`, `/Api/v1/%FF` | **400**: Express so tiền tố không phân biệt hoa thường |
| `/zzz/%FF`, `/api/v1%FF`, `/api/v12/%FF` | 404 `Cannot GET <originalUrl>` |
| `/api/v1/%E1%BB%87`, `/api/v1/x/%2541`, `/api/v1/x/a%2Fb`, `/api/v1/` | 404 `Cannot GET …` (qua được bước decode) |

Response 400 của Nest không có `X-Correlation-ID`; của Go thì có, vì `CorrelationID` ở `Base` chạy trước. Đây là giới hạn đã ghi ở spec §11.4 (header volatile, differ và golden không so).

**Files:**
- Create: `internal/platform/middleware/pathdecode.go`
- Test: `internal/platform/middleware/pathdecode_test.go` (mới)
- Modify: `internal/platform/httpx/envelope.go` (thêm `WriteRouteNotFound`)
- Test: `internal/platform/httpx/envelope_test.go` (import, test mới)
- Modify: `cmd/api/wire.go` (import, comment và `r.Use` của `buildMux`, `NotFound`/`MethodNotAllowed`)
- Test: `cmd/api/router_test.go` (test mới trước `redisDaDong`)

**Interfaces:**
- Consumes: `httpx.WriteErr` (SP0); `buildMux`, `middleware.StripSlashes` (lát 1a).
- Produces:
  ````go
  // package middleware (internal/platform/middleware)
  func DecodeSegments(prefix string) func(http.Handler) http.Handler
  // không export, Task 8 (RoutePath) dùng lại: RawPath nếu khác rỗng, không thì EscapedPath()
  func duongTho(r *http.Request) string

  // package httpx (internal/platform/httpx)
  func WriteRouteNotFound(w http.ResponseWriter, r *http.Request) // 404 "Cannot <METHOD> <RequestURI()>"

  // cmd/api/wire.go, buildMux — đúng thứ tự này (Task 8 thay StripSlashes bằng RoutePath)
  r.Use(d.Obs.Middleware(), middleware.DecodeSegments("/api/v1"), middleware.StripSlashes, chimw.GetHead)
  r.NotFound(httpx.WriteRouteNotFound)
  r.MethodNotAllowed(httpx.WriteRouteNotFound)
  ````
- Quy tắc của `DecodeSegments`:
  - path thô = `duongTho(r)`;
  - chỉ xét path bằng `prefix` hoặc bắt đầu bằng `prefix + "/"`, so tiền tố bằng `strings.EqualFold` (Express không phân biệt hoa thường);
  - mỗi segment (tách theo `/`) phải qua `url.PathUnescape` **và** ra UTF-8 hợp lệ; segment hỏng đầu tiên → `httpx.WriteErr(w, 400, "Failed to decode param '"+seg+"'")`, không gọi `next`.

- [ ] **Step 1: Viết test đỏ**

(a) Tạo `internal/platform/middleware/pathdecode_test.go`:

````go
package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// DecodeSegments phải trả 400 cho ĐÚNG những path mà NestJS trả 400. Mọi ca
// dưới đây đã probe trên Nest thật ở :8100 (KS1b mảng nền Go, bản sửa C1, và
// probe lúc soạn plan 1b.1): lỗi đến từ middleware toàn cục forRoutes('*')
// (đăng ký thành '/api/v1/{*path}'), path-to-regexp decode TỪNG segment của
// phần sau /api/v1 bằng decodeURIComponent — kể cả khi không route nào khớp.
func TestDecodeSegments_400KhiSegmentKhongDecodeDuoc(t *testing.T) {
	vao := false
	h := DecodeSegments("/api/v1")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		vao = true
		w.WriteHeader(http.StatusOK)
	}))

	for _, tc := range []struct {
		path string
		seg  string // "" ⇒ phải đi tiếp (next)
	}{
		{"/api/v1/health/%FF", "%FF"},
		{"/api/v1/nope/%C0%80", "%C0%80"},          // overlong
		{"/api/v1/categories/tree%FF", "tree%FF"},  // cả segment thô, không riêng phần hỏng
		{"/api/v1/x/%ff", "%ff"},                   // giữ hoa/thường của segment thô
		{"/api/v1/x/%E0%A4", "%E0%A4"},             // chuỗi UTF-8 cụt
		{"/api/v1/x/%ED%A0%80", "%ED%A0%80"},       // surrogate
		{"/api/v1/x/%F4%90%80%80", "%F4%90%80%80"}, // > U+10FFFF
		{"/api/v1/x/%E1%BB%87%FF", "%E1%BB%87%FF"}, // phần đầu hợp lệ, phần sau hỏng
		{"/api/v1/x%2F%FF", "x%2F%FF"},             // %2F không tách segment
		{"/api/v1//%FF", "%FF"},                    // segment rỗng đi qua, segment sau vẫn bị kiểm
		{"/api/v1/%FF/", "%FF"},                    // "/" cuối
		{"/api/v1/x/%F0%9F%98%80/%FF", "%FF"},      // segment hợp lệ trước, hỏng sau
		{"/api/v1/x/{a}%FF", "{a}%FF"},             // RawPath giữ "{": msg in đúng chuỗi thô như Nest
		{"/API/V1/zzz/%FF", "%FF"},                 // Express so tiền tố không phân biệt hoa thường
		{"/Api/v1/%FF", "%FF"},
		{"/api/v1/%2e%2e/%FF", "%FF"},
		{"/api/v1/%E1%BB%87", ""}, // UTF-8 hợp lệ ⇒ đi tiếp (Nest: 404 của router)
		{"/api/v1/x/a%2Fb", ""},
		{"/api/v1/x/%2541", ""}, // "%41" hợp lệ
		{"/api/v1", ""},
		{"/api/v1/", ""},
		{"/zzz/%FF", ""},   // ngoài tiền tố: Nest 404 "Cannot GET /zzz/%FF"
		{"/api/v1%FF", ""}, // không phải "/api/v1/…": Nest 404
		{"/api/v12/%FF", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			vao = false
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if tc.seg == "" {
				if !vao || rec.Code != http.StatusOK {
					t.Fatalf("GET %s = %d %s, muốn đi tiếp tới next", tc.path, rec.Code, rec.Body.String())
				}
				return
			}
			want := `{"success":false,"data":null,"msg":"Failed to decode param '` + tc.seg + `'"}`
			if vao || rec.Code != http.StatusBadRequest || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s (next chạy: %v)\nmuốn 400 %s", tc.path, rec.Code, rec.Body.String(), vao, want)
			}
		})
	}
}
````

(b) `envelope_test.go`: thêm import `encoding/json` và test `WriteRouteNotFound`. Test so `msg` sau khi parse JSON, vì `writeJSON` (encoding/json) escape `&` trong `?x=1&y=2`: khác byte nhưng cùng giá trị JSON với Nest.

Trong `internal/platform/httpx/envelope_test.go`, thay:

````go
package httpx

import (
	"errors"
	"fmt"
````

bằng:

````go
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
````

Trong `internal/platform/httpx/envelope_test.go`, thay:

````go
	want := `{"success":false,"data":null,"msg":"Hết hàng"}`
	if got := w.Body.String(); got != want {
		t.Errorf("body:\n got %s\nwant %s", got, want)
	}
}
````

bằng:

````go
	want := `{"success":false,"data":null,"msg":"Hết hàng"}`
	if got := w.Body.String(); got != want {
		t.Errorf("body:\n got %s\nwant %s", got, want)
	}
}

// NotFoundException của Nest cho route không khớp: "Cannot <METHOD>
// <originalUrl>", originalUrl gồm cả query và KHÔNG decode (golden
// route-404-unmatched, route-404-wrong-method; probe KS1b
// "/api/v1/categories//breadcrumb"). So msg sau khi parse JSON: writeJSON
// (encoding/json) escape "&" thành chuỗi thoát unicode, khác byte nhưng cùng
// giá trị JSON với Nest.
func TestWriteRouteNotFound_CannotMethodOriginalUrl(t *testing.T) {
	for _, tc := range []struct{ method, target, msg string }{
		{http.MethodGet, "/api/v1/nope", "Cannot GET /api/v1/nope"},
		{http.MethodPost, "/api/v1/health/live", "Cannot POST /api/v1/health/live"},
		{http.MethodGet, "/api/v1/nope?x=1&y=2", "Cannot GET /api/v1/nope?x=1&y=2"},
		{http.MethodGet, "/api/v1/nope/%3Cscript%3E", "Cannot GET /api/v1/nope/%3Cscript%3E"},
		{http.MethodGet, "/api/v1/categories//breadcrumb", "Cannot GET /api/v1/categories//breadcrumb"},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			w := httptest.NewRecorder()
			WriteRouteNotFound(w, httptest.NewRequest(tc.method, tc.target, nil))
			var env envelope
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
				t.Fatalf("body không phải JSON: %v; %s", err, w.Body.String())
			}
			if w.Code != http.StatusNotFound || env.Success || env.Data != nil || env.Msg != tc.msg {
				t.Errorf("= %d %s\nmuốn 404 msg %q", w.Code, w.Body.String(), tc.msg)
			}
		})
	}
}
````

(c) `router_test.go`: test trên router thật, chèn ngay trước `redisDaDong`.

Trong `cmd/api/router_test.go`, thay:

````go

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

bằng:

````go

// ---------------------------------------------------------------------------
// (e) Decode segment toàn cục (spec SP1 §11.4; KS1b mảng nền Go, bản sửa C1).
// Middleware toàn cục forRoutes('*') của Nest được đăng ký thành
// '/api/v1/{*path}', nên MỌI segment sau /api/v1 bị decodeURIComponent: hỏng
// thì 400 "Failed to decode param '<segment thô>'" TRƯỚC khi so route — kể cả
// khi không route nào khớp (400, không phải 404). Ngoài /api/v1 thì không có
// bước này: 404 của router. Mọi status + msg dưới đây đã probe trên Nest :8100.
func TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute(t *testing.T) {
	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/health/%FF", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/nope/%C0%80", http.StatusBadRequest, "Failed to decode param '%C0%80'"},
		{"/api/v1/categories/tree%FF", http.StatusBadRequest, "Failed to decode param 'tree%FF'"},
		{"/API/V1/zzz/%FF", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/zzz/%FF", http.StatusNotFound, "Cannot GET /zzz/%FF"},
		{"/api/v1%FF", http.StatusNotFound, "Cannot GET /api/v1%FF"},
		{"/api/v1/%E1%BB%87", http.StatusNotFound, "Cannot GET /api/v1/%E1%BB%87"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/middleware/ ./internal/platform/httpx/`
Expected: FAIL (build failed; thứ tự hai package có thể đảo):
````
# github.com/ddevtk/flash-sale-golang/internal/platform/httpx [github.com/ddevtk/flash-sale-golang/internal/platform/httpx.test]
internal/platform/httpx/envelope_test.go:54:4: undefined: WriteRouteNotFound
# github.com/ddevtk/flash-sale-golang/internal/platform/middleware [github.com/ddevtk/flash-sale-golang/internal/platform/middleware.test]
internal/platform/middleware/pathdecode_test.go:16:7: undefined: DecodeSegments
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/middleware [build failed]
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/httpx [build failed]
FAIL
````

Run: `go test ./cmd/api/ -short -run 'TestRouter_SegmentKhongDecodeDuoc'`
Expected: FAIL. Bốn ca phải 400 đang ra 404 của router; ba ca 404 đã xanh sẵn:
````
--- FAIL: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute (0.00s)
    --- FAIL: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/health/%FF (0.00s)
        router_test.go:793: GET /api/v1/health/%FF = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/health/%FF"}
            muốn 400 {"success":false,"data":null,"msg":"Failed to decode param '%FF'"}
    --- FAIL: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/nope/%C0%80 (0.00s)
        router_test.go:793: GET /api/v1/nope/%C0%80 = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/nope/%C0%80"}
            muốn 400 {"success":false,"data":null,"msg":"Failed to decode param '%C0%80'"}
    --- FAIL: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/categories/tree%FF (0.00s)
        router_test.go:793: GET /api/v1/categories/tree%FF = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/categories/tree%FF"}
            muốn 400 {"success":false,"data":null,"msg":"Failed to decode param 'tree%FF'"}
    --- FAIL: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//API/V1/zzz/%FF (0.00s)
        router_test.go:793: GET /API/V1/zzz/%FF = 404 {"success":false,"data":null,"msg":"Cannot GET /API/V1/zzz/%FF"}
            muốn 400 {"success":false,"data":null,"msg":"Failed to decode param '%FF'"}
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.004s
FAIL
````

- [ ] **Step 3: Cài đặt**

(a) Tạo `internal/platform/middleware/pathdecode.go`:

````go
package middleware

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// DecodeSegments port bước decode path của middleware toàn cục NestJS (spec
// SP1 §11.4; KS1b mảng nền Go, bản sửa C1).
//
// AppModule.configure áp CorrelationId/DrainTracker/HttpMetrics với
// forRoutes('*') (app.module.ts:139). Với setGlobalPrefix('api/v1'), Nest
// đăng ký lớp đó thành '/api/v1/{*path}'; path-to-regexp tách giá trị wildcard
// theo "/" và decodeURIComponent TỪNG segment (router@2.2.0 layer.js:219-233).
// Segment nào hỏng thì Express trả 400 "Failed to decode param '<segment thô>'"
// — trước mọi guard (không 401, không ZADD) và kể cả khi không route nào khớp.
//
// Vì vậy middleware này phải đứng ở cấp mux (buildMux), TRƯỚC bước so route:
//   - path THÔ = r.URL.RawPath nếu khác rỗng, không thì r.URL.EscapedPath()
//     (duongTho) — khi RawPath rỗng thì EscapedPath() chính là path gốc;
//   - chỉ xét path bằng prefix hoặc bắt đầu bằng prefix + "/", so tiền tố
//     KHÔNG phân biệt hoa thường như Express (probe: "/API/V1/zzz/%FF" → 400).
//     Ngoài tiền tố thì đi tiếp (Nest: "/zzz/%FF" → 404 của router);
//   - segment hợp lệ khi url.PathUnescape không lỗi VÀ kết quả là UTF-8 hợp lệ
//     (decodeURIComponent ném URIError cho overlong, surrogate, chuỗi cụt);
//   - msg in NGUYÊN segment thô, giữ hoa/thường ('%ff' khác '%FF').
//
// Giới hạn đã biết (spec §11.4): "%zz" bị net/http chặn trước router (ID-002);
// response 400 ở Go vẫn có X-Correlation-ID (CorrelationID ở Base chạy trước),
// Nest thì không — header này thuộc nhóm volatile mà differ và golden không so.
func DecodeSegments(prefix string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if seg, hong := segmentHong(duongTho(r), prefix); hong {
				httpx.WriteErr(w, http.StatusBadRequest, "Failed to decode param '"+seg+"'")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// duongTho trả path THÔ của request, đúng chuỗi Express so route: RawPath nếu
// net/url giữ nó (path gốc khác escape(Path)), không thì EscapedPath() — lúc
// đó escape(Path) trùng path gốc. KHÔNG dùng thẳng EscapedPath(): nó bỏ
// RawPath có ký tự như "{", "|" và escape lại, nên "{a}%FF" thành
// "%7Ba%7D%FF" (KS1b, bản sửa C7).
func duongTho(r *http.Request) string {
	if r.URL.RawPath != "" {
		return r.URL.RawPath
	}
	return r.URL.EscapedPath()
}

// segmentHong trả segment đầu tiên (thô) dưới prefix không decode được.
func segmentHong(p, prefix string) (string, bool) {
	if len(p) < len(prefix) || !strings.EqualFold(p[:len(prefix)], prefix) {
		return "", false
	}
	rest := p[len(prefix):]
	if rest != "" && rest[0] != '/' {
		return "", false // "/api/v1%FF", "/api/v12/…": không thuộc '/api/v1/{*path}'
	}
	for _, seg := range strings.Split(rest, "/") {
		if v, err := url.PathUnescape(seg); err != nil || !utf8.ValidString(v) {
			return seg, true
		}
	}
	return "", false
}
````

(b) `httpx.WriteRouteNotFound`, chèn sau `WriteErr`. Doc comment mang phần giải thích `originalUrl` từ `wire.go` sang.

Trong `internal/platform/httpx/envelope.go`, thay:

````go

// WriteRaw bỏ qua envelope — dùng cho webhook (tương đương @SkipResponseTransform)
````

bằng:

````go

// WriteRouteNotFound ghi 404 của NestJS cho request không khớp route nào:
// NotFoundException với message "Cannot <METHOD> <originalUrl>" (chuỗi đã
// chụp: test/golden/responses/route-404-*.json). Nest trả 404 cả khi SAI
// METHOD, nên router dùng hàm này cho cả NotFound lẫn MethodNotAllowed.
//
// originalUrl gồm CẢ query string và KHÔNG decode:
// `GET /api/v1/nope?x=1&y=2` → "Cannot GET /api/v1/nope?x=1&y=2";
// `GET /api/v1/nope/%3Cscript%3E` giữ nguyên "%3Cscript%3E". r.URL.RequestURI()
// cho đúng chuỗi đó (EscapedPath + RawQuery), khác r.URL.Path (đã decode).
func WriteRouteNotFound(w http.ResponseWriter, r *http.Request) {
	WriteErr(w, http.StatusNotFound, "Cannot "+r.Method+" "+r.URL.RequestURI())
}

// WriteRaw bỏ qua envelope — dùng cho webhook (tương đương @SkipResponseTransform)
````

(c) `wire.go`. Theo thứ tự: bỏ import `fmt` (hết dùng); comment của `buildMux`; dòng `r.Use`; thay `notFoundEnvelope` bằng `httpx.WriteRouteNotFound`.

Trong `cmd/api/wire.go`, thay:

````go
package main

import (
	"fmt"
	"log/slog"
	"net/http"
````

bằng:

````go
package main

import (
	"log/slog"
	"net/http"
````

Trong `cmd/api/wire.go`, thay:

````go
// middleware.StripSlashes (tự viết) và chimw.GetHead (spec SP1 §7.5) đứng
// SAU obs. Middleware cấp mux chạy TRƯỚC bước so route, nên cả hai đều có
// tác dụng:
````

bằng:

````go
// middleware.DecodeSegments, middleware.StripSlashes (tự viết) và
// chimw.GetHead (spec SP1 §7.5, §11.4) đứng SAU obs. Middleware cấp mux chạy
// TRƯỚC bước so route, nên cả ba đều có tác dụng:
//   - DecodeSegments("/api/v1"): mọi segment dưới /api/v1 phải decode được
//     thành UTF-8 hợp lệ, không thì 400 "Failed to decode param '<segment
//     thô>'" — trước khi so route, nên trước mọi guard và kể cả khi không
//     route nào khớp, như middleware toàn cục forRoutes('*') của Nest.
//     TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute khoá điều này.
````

Trong `cmd/api/wire.go`, thay:

````go
	r.Use(d.Obs.Middleware(), middleware.StripSlashes, chimw.GetHead)
````

bằng:

````go
	r.Use(d.Obs.Middleware(), middleware.DecodeSegments("/api/v1"), middleware.StripSlashes, chimw.GetHead)
````

Trong `cmd/api/wire.go`, thay:

````go
	// originalUrl gồm CẢ query string và KHÔNG được decode:
	// `GET /api/v1/nope?x=1&y=2` -> "Cannot GET /api/v1/nope?x=1&y=2";
	// `GET /api/v1/nope/%3Cscript%3E` -> giữ nguyên "%3Cscript%3E".
	// r.URL.RequestURI() cho đúng chuỗi đó (RawPath/EscapedPath + RawQuery),
	// khác r.URL.Path (đã decode).
	notFoundEnvelope := func(w http.ResponseWriter, req *http.Request) {
		httpx.WriteErr(w, http.StatusNotFound,
			fmt.Sprintf("Cannot %s %s", req.Method, req.URL.RequestURI()))
	}
	r.NotFound(notFoundEnvelope)
	r.MethodNotAllowed(notFoundEnvelope)
````

bằng:

````go
	// Chuỗi "Cannot <METHOD> <originalUrl>" (gồm query, không decode) do
	// httpx.WriteRouteNotFound dựng.
	r.NotFound(httpx.WriteRouteNotFound)
	r.MethodNotAllowed(httpx.WriteRouteNotFound)
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal && go test ./internal/platform/middleware/ ./internal/platform/httpx/ -count=1 -run 'TestDecodeSegments|TestWriteRouteNotFound' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected (`gofmt -l` không in gì):
````
--- PASS: TestDecodeSegments_400KhiSegmentKhongDecodeDuoc (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/middleware	0.004s
--- PASS: TestWriteRouteNotFound_CannotMethodOriginalUrl (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/httpx	0.003s
````

Run: `go test ./cmd/api/ -short -count=1 -run 'TestRouter_SegmentKhongDecodeDuoc' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/health/%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/nope/%C0%80 (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/categories/tree%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//API/V1/zzz/%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//zzz/%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/%E1%BB%87 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.005s
````
`TestRouter_KhopGoldenNestJS_KhongCanHaTang`, `TestRouter_GachCheoCuoi_*` và `TestRouter_HaiGachCheo_404` vẫn xanh: `WriteRouteNotFound` ra đúng byte của `notFoundEnvelope` cũ.

- [ ] **Step 5: Cổng + commit**

````bash
go build ./... && make lint && make test
git add internal/platform/middleware/pathdecode.go internal/platform/middleware/pathdecode_test.go \
  internal/platform/httpx/envelope.go internal/platform/httpx/envelope_test.go \
  cmd/api/wire.go cmd/api/router_test.go
git commit -F - <<'EOF'
feat(api): decode segment toàn cục dưới /api/v1 — 400 trước khi so route

Spec SP1 §11.4; KS1b mảng nền Go, bản sửa C1. Middleware toàn cục
forRoutes('*') của Nest được đăng ký thành '/api/v1/{*path}', nên mọi
segment sau /api/v1 bị decodeURIComponent: hỏng thì 400 "Failed to decode
param '<segment thô>'" trước mọi guard, kể cả khi không route nào khớp.

- middleware.DecodeSegments(prefix): path thô = RawPath nếu có, không thì
  EscapedPath(); tiền tố so không phân biệt hoa thường như Express;
  segment phải qua url.PathUnescape và ra UTF-8 hợp lệ.
- buildMux: r.Use(obs, DecodeSegments("/api/v1"), StripSlashes, GetHead).
- httpx.WriteRouteNotFound tách từ notFoundEnvelope của wire.go.

Test (mọi ca đã probe trên Nest :8100): %FF, %C0%80, tree%FF, %ff giữ hoa
thường, {a}%FF in chuỗi thô, surrogate, /API/V1 → 400; /zzz/%FF,
/api/v1%FF, /api/v1/%E1%BB%87 → 404.

RED: DecodeSegments/WriteRouteNotFound chưa có (build failed); router trả
404 "Cannot GET …" cho 4 ca phải 400.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make test` có 25 package `ok`, 0 FAIL.

---

### Task 8: `middleware.RoutePath` thay `StripSlashes`, `DecodePathParams` đầu mỗi `guard.Set`

Spec §11.4, KS1b mảng nền Go (bản sửa C7). Thứ tự của Nest: decode segment (400, Task 7) → khớp route (404) → JwtAuthGuard (401) → RateLimit → handler. Task này làm hai việc:
- `RoutePath` cho chi so route trên path thô, nên param của chi luôn thô. Nhờ vậy `DecodePathParams` decode **đúng một lần** như Express, không còn bẫy `%2541` bị decode hai lần thành `A`.
- `DecodePathParams` chặn param rỗng (chi khớp `/categories//breadcrumb` với `id=""`, Express thì không) bằng 404 trước authn và RateLimit.

Lát này chưa có route Go nào có param, nên test cấp router gắn **route tổng hợp** vào đúng sub-router `/api/v1` của `buildMux` thật.

Hành vi chi v5.3.2 đã đo khi soạn plan, cần biết để đọc code:
- `r.Route("/api/v1", …)` là một `Mount`. Nó để lại key `"*"` trong `rctx.URLParams`, và chi đặt giá trị key này về `""` trước khi vào sub-router. `DecodePathParams` phải **bỏ qua key `"*"`**. Không bỏ qua thì mọi route dưới `/api/v1` ra 404, kể cả health: đột biến `if false {` ở dòng kiểm `"*"` làm 6 test của `cmd/api` và 2 test của `middleware` đỏ.
- Khi `RawPath` rỗng (`%2541`, `%FF`: `escape(Path)` trùng path gốc), chi mặc định route trên `r.URL.Path` **đã decode**. `RoutePath` luôn gán `rctx.RoutePath`, kể cả khi không có `/` cuối, nên chi không bao giờ đi nhánh đó.

**Files:**
- Rename + rewrite: `internal/platform/middleware/strip_test.go` → `routepath_test.go`
- Rename + rewrite: `internal/platform/middleware/strip.go` → `routepath.go` (`StripSlashes` bị xoá, thay bằng `RoutePath`)
- Modify: `internal/platform/middleware/pathdecode.go` (thêm `DecodePathParams`), test ở `pathdecode_test.go`
- Modify: `internal/platform/guard/guard.go` (`Public`, `Protected`), test ở `guard_test.go`
- Modify: `cmd/api/wire.go` (comment, `r.Use`), test ở `cmd/api/router_test.go` (comment nhắc `StripSlashes`, test mới)
- Modify: `internal/platform/ratelimit/ratelimit_integration_test.go` (`StripSlashes` → `RoutePath`), `internal/platform/ratelimit/ratelimit.go` và `internal/health/module.go` (chỉ comment)

**Interfaces:**
- Consumes: `duongTho`, `httpx.WriteRouteNotFound`, `DecodeSegments` (Task 7); `authn.Verifier.Middleware`, `ratelimit.Limiter.Middleware` (lát 1a).
- Produces:
  ````go
  // package middleware — StripSlashes KHÔNG còn tồn tại
  func RoutePath(next http.Handler) http.Handler        // rctx.RoutePath = duongTho(r), cắt một "/" cuối khi len>1; không đổi r.URL
  func DecodePathParams(next http.Handler) http.Handler // bỏ key "*"; "" → httpx.WriteRouteNotFound;
                                                         // PathUnescape lỗi hoặc UTF-8 hỏng → 400 "Failed to decode param '<thô>'";
                                                         // còn lại ghi đè rctx.URLParams.Values[i]

  // package guard
  func (s Set) Public() func(http.Handler) http.Handler    // DecodePathParams → Limiter
  func (s Set) Protected() func(http.Handler) http.Handler // DecodePathParams → authn → Limiter

  // cmd/api/wire.go, buildMux
  r.Use(d.Obs.Middleware(), middleware.DecodeSegments("/api/v1"), middleware.RoutePath, chimw.GetHead)

  // cmd/api/router_test.go (helper test, Track C dùng lại được)
  func subrouterAPI(t *testing.T, mux *chi.Mux) chi.Router // sub-router "/api/v1/*" của buildMux
  ````
- Hệ quả cho các task route (13–16): handler đọc `chi.URLParam(r, "id")` là đã decode đúng một lần. **Không** gọi `url.PathUnescape` lần nữa. Nhánh 400 của `DecodePathParams` chỉ là lưới an toàn, vì `DecodeSegments` đã chặn trước với mọi path dưới `/api/v1`.

- [ ] **Step 1: Viết test đỏ**

(a) Đổi tên file test của `StripSlashes`:

````bash
git mv internal/platform/middleware/strip_test.go internal/platform/middleware/routepath_test.go
````

Thay toàn bộ nội dung `internal/platform/middleware/routepath_test.go` bằng:

````go
package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

// RoutePath phải cho chi so route trên path THÔ như router@2.2.0 của NestJS,
// chỉ cắt MỘT dấu "/" cuối, và để param của chi LUÔN ở dạng thô — kể cả khi
// net/url bỏ RawPath (RawPath rỗng khi escape(Path) trùng path gốc, như
// "%2541", "%FF"). Router tổng hợp: /a/b là route literal duy nhất, /p/{id}
// trả param thô chi thấy; mọi request khác ra 404 của chi.
func TestRoutePath_SoTrenPathThoCatMotGachCheo(t *testing.T) {
	mux := chi.NewRouter()
	mux.Use(RoutePath)
	mux.Get("/a/b", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.Get("/p/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chi.URLParam(r, "id")))
	})

	for _, tc := range []struct {
		path string
		code int
		body string // chỉ kiểm khi khác rỗng
	}{
		{"/a/b", http.StatusOK, ""},
		{"/a/b/", http.StatusOK, ""},
		{"/a/b//", http.StatusNotFound, ""},
		{"//", http.StatusNotFound, ""},
		{"/", http.StatusNotFound, ""},
		// %62 = "b", %2F = "/": Express so thô ⇒ không khớp /a/b.
		{"/a/%62", http.StatusNotFound, ""},
		{"/a/%62/", http.StatusNotFound, ""},
		{"/a%2Fb", http.StatusNotFound, ""},
		{"/a%2Fb/", http.StatusNotFound, ""},
		// Param giữ dạng THÔ như khi không có "/" cuối — không lúc raw lúc decode.
		{"/p/x%2Fy", http.StatusOK, "x%2Fy"},
		{"/p/x%2Fy/", http.StatusOK, "x%2Fy"},
		// RawPath rỗng (escape(Path) trùng path gốc): chi mặc định so trên
		// Path ĐÃ decode, nên "%2541" từng ra "%41" và DecodePathParams sẽ
		// decode lần hai thành "A" (KS1b, bản sửa C7). RoutePath giữ thô.
		{"/p/%2541", http.StatusOK, "%2541"},
		{"/p/%2541/", http.StatusOK, "%2541"},
		{"/p/%FF", http.StatusOK, "%FF"},
		// RawPath khác rỗng: dùng NGUYÊN RawPath, không EscapedPath() (bản
		// này escape lại "{a}" thành "%7Ba%7D"); giữ hoa/thường "%ff".
		{"/p/{a}", http.StatusOK, "{a}"},
		{"/p/%ff", http.StatusOK, "%ff"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rawTruoc, pathTruoc := req.URL.RawPath, req.URL.Path
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.code {
				t.Errorf("GET %s = %d, muốn %d", tc.path, rec.Code, tc.code)
			}
			if tc.body != "" && rec.Body.String() != tc.body {
				t.Errorf("GET %s: URLParam = %q, muốn %q", tc.path, rec.Body.String(), tc.body)
			}
			if req.URL.RawPath != rawTruoc || req.URL.Path != pathTruoc {
				t.Errorf("r.URL bị đổi: RawPath %q→%q, Path %q→%q", rawTruoc, req.URL.RawPath, pathTruoc, req.URL.Path)
			}
		})
	}
}

// Ngoài chi (không có route context) thì không làm gì — không đổi r.URL như
// nhánh rctx == nil của chimw.StripSlashes.
func TestRoutePath_KhongCoRouteContext_DiThang(t *testing.T) {
	var got string
	h := RoutePath(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.Path }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/a/b/", nil))
	if got != "/a/b/" {
		t.Errorf("r.URL.Path = %q, muốn giữ nguyên %q", got, "/a/b/")
	}
}
````

(b) `pathdecode_test.go`: import, router tổng hợp `muxThamSo` và ba test của `DecodePathParams`, chèn sau test của Task 7.

Trong `internal/platform/middleware/pathdecode_test.go`, thay:

````go
	"testing"
````

bằng:

````go
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
````

Trong `internal/platform/middleware/pathdecode_test.go`, thay:

````go
				t.Errorf("GET %s = %d %s (next chạy: %v)\nmuốn 400 %s", tc.path, rec.Code, rec.Body.String(), vao, want)
			}
		})
	}
}
````

bằng:

````go
				t.Errorf("GET %s = %d %s (next chạy: %v)\nmuốn 400 %s", tc.path, rec.Code, rec.Body.String(), vao, want)
			}
		})
	}
}

// muxThamSo dựng router tổng hợp như buildMux: RoutePath ở cấp mux, route
// mount dưới r.Route("/api/v1") (chi Mount để lại key "*" rỗng trong
// URLParams), mỗi route bọc DecodePathParams. Handler trả các param đã decode
// nối bằng "|".
func muxThamSo() *chi.Mux {
	mux := chi.NewRouter()
	mux.Use(RoutePath)
	mux.NotFound(httpx.WriteRouteNotFound)
	tra := func(ten ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var gt []string
			for _, k := range ten {
				gt = append(gt, chi.URLParam(r, k))
			}
			_, _ = w.Write([]byte(strings.Join(gt, "|")))
		}
	}
	mux.Route("/api/v1", func(r chi.Router) {
		r.With(DecodePathParams).Get("/p/{id}", tra("id"))
		r.With(DecodePathParams).Get("/p/{id}/x", tra("id"))
		r.With(DecodePathParams).Get("/q/{a}/{b}", tra("a", "b"))
		r.With(DecodePathParams).Get("/tinh", tra())
	})
	return mux
}

// Express decode mỗi param ĐÚNG MỘT LẦN bằng decodeURIComponent
// (router@2.2.0 layer.js:72); RoutePath giữ param chi ở dạng thô nên
// DecodePathParams decode một lần là khớp (KS1b bản sửa C7; probe Nest:
// "%30<uuid>" → 200 như id thường).
func TestDecodePathParams_DecodeDungMotLan(t *testing.T) {
	mux := muxThamSo()
	for _, tc := range []struct{ path, want string }{
		{"/api/v1/p/%2541", "%41"}, // decode hai lần sẽ ra "A"
		{"/api/v1/p/%2541/x", "%41"},
		{"/api/v1/p/%3019ea7e7-0000-7000-8000-000000000001", "019ea7e7-0000-7000-8000-000000000001"},
		{"/api/v1/p/{a}", "{a}"},
		{"/api/v1/p/%7Ba%7D", "{a}"},
		{"/api/v1/p/a%2Fb", "a/b"},
		{"/api/v1/p/a%2Fb/", "a/b"},
		{"/api/v1/p/%C3%A9", "é"},
		{"/api/v1/p/a+b", "a+b"}, // decodeURIComponent không đổi "+"
		{"/api/v1/q/%41/%42", "A|B"},
		{"/api/v1/tinh", ""}, // không param: key "*" của Mount không bị coi là param rỗng
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != http.StatusOK || rec.Body.String() != tc.want {
				t.Errorf("GET %s = %d %q, muốn 200 %q", tc.path, rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

// chi khớp param RỖNG khi param nằm giữa path ("/p//x" → id=""), Express thì
// không khớp route nào: 404 "Cannot GET <originalUrl>" (probe KS1b:
// "/api/v1/categories//breadcrumb"). Handler không được chạy.
func TestDecodePathParams_ParamRong404(t *testing.T) {
	mux := muxThamSo()
	for _, p := range []string{"/api/v1/p//x", "/api/v1/q//b", "/api/v1/q/a//"} {
		t.Run(p, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			want := `{"success":false,"data":null,"msg":"Cannot GET ` + p + `"}`
			if rec.Code != http.StatusNotFound || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn 404 %s", p, rec.Code, rec.Body.String(), want)
			}
		})
	}
}

// Lưới an toàn: route nằm ngoài DecodeSegments (hoặc router quên nó) vẫn
// không đưa byte UTF-8 hỏng tới handler — cùng 400 như Nest.
func TestDecodePathParams_UTF8Hong400(t *testing.T) {
	rec := httptest.NewRecorder()
	muxThamSo().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/p/%C0%80/x", nil))
	want := `{"success":false,"data":null,"msg":"Failed to decode param '%C0%80'"}`
	if rec.Code != http.StatusBadRequest || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 400 %s", rec.Code, rec.Body.String(), want)
	}
}
````

(c) `guard_test.go`: import chi và `middleware`, rồi hai test thứ tự `DecodePathParams` → authn → Limiter. Test dùng lại `setVaLog`: Limiter trỏ vào Redis đã đóng, nên Limiter chạy thì có log warn, không log nghĩa là không ZADD.

Trong `internal/platform/guard/guard_test.go`, thay:

````go

	goredis "github.com/redis/go-redis/v9"
````

bằng:

````go

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"
````

Trong `internal/platform/guard/guard_test.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
````

Trong `internal/platform/guard/guard_test.go`, thay:

````go
		t.Errorf("Public() không chạy Limiter (không có warn Redis lỗi):\n%s", log.String())
	}
}
````

bằng:

````go
		t.Errorf("Public() không chạy Limiter (không có warn Redis lỗi):\n%s", log.String())
	}
}

// muxGuard: router tổng hợp như buildMux (RoutePath ở cấp mux, Mount
// "/api/v1"), một route public và một route protected có param giữa path.
// Handler trả param đã decode.
func muxGuard(s Set) *chi.Mux {
	mux := chi.NewRouter()
	mux.Use(middleware.RoutePath)
	tra := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(chi.URLParam(r, "id"))) }
	mux.Route("/api/v1", func(r chi.Router) {
		r.With(s.Public()).Get("/pub/{id}/x", tra)
		r.With(s.Protected()).Get("/bv/{id}/x", tra)
	})
	return mux
}

// Thứ tự Nest (spec SP1 §11.4): decode/khớp route (400/404) → JwtAuthGuard
// (401) → RateLimit. Param rỗng giữa path là "không khớp route" ở Express:
// 404, không 401, không ZADD (probe KS1b "/api/v1/categories//breadcrumb").
func TestSet_ParamRong404TruocAuthnVaRateLimit(t *testing.T) {
	for _, p := range []string{"/api/v1/pub//x", "/api/v1/bv//x"} {
		t.Run(p, func(t *testing.T) {
			s, log := setVaLog(t)
			rec := httptest.NewRecorder()
			muxGuard(s).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s = %d %s, muốn 404", p, rec.Code, rec.Body.String())
			}
			if got, want := msg(t, rec), "Cannot GET "+p; got != want {
				t.Errorf("msg = %q, muốn %q", got, want)
			}
			if log.Len() != 0 {
				t.Errorf("Limiter đã chạy (chạm Redis) dù param rỗng:\n%s", log.String())
			}
		})
	}
}

// Public()/Protected() decode param đúng một lần trước handler; route
// protected vẫn 401 khi thiếu token (param hợp lệ).
func TestSet_DecodeParamTruocHandler(t *testing.T) {
	s, log := setVaLog(t)
	mux := muxGuard(s)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pub/%2541/x", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "%41" {
		t.Errorf("public %%2541 = %d %q, muốn 200 %q", rec.Code, rec.Body.String(), "%41")
	}
	if !strings.Contains(log.String(), `"level":"WARN"`) {
		t.Errorf("Public() không chạy Limiter sau DecodePathParams:\n%s", log.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bv/%2541/x", nil))
	if rec.Code != http.StatusUnauthorized || msg(t, rec) != "Token không tồn tại" {
		t.Errorf("protected không token = %d %s, muốn 401", rec.Code, rec.Body.String())
	}
}
````

(d) `router_test.go`: bốn comment nhắc `StripSlashes`, rồi `subrouterAPI` và test route tổng hợp, chèn trước `redisDaDong`.

Trong `cmd/api/router_test.go`, thay:

````go
// (d) StripSlashes + GetHead (spec SP1 §7.5). Golden NestJS cho HEAD và
````

bằng:

````go
// (d) RoutePath + GetHead (spec SP1 §7.5, §11.4). Golden NestJS cho HEAD và
````

Trong `cmd/api/router_test.go`, thay:

````go
// path-to-regexp trailing: true). StripSlashes ở buildMux phải cho mọi route
````

bằng:

````go
// path-to-regexp trailing: true). RoutePath ở buildMux phải cho mọi route
````

Trong `cmd/api/router_test.go`, thay:

````go
// ở middleware.StripSlashes giữ path thô. "/api/v1/health/live/" vẫn 200,
````

bằng:

````go
// ở middleware.RoutePath giữ path thô. "/api/v1/health/live/" vẫn 200,
````

Trong `cmd/api/router_test.go`, thay:

````go
// Hành vi chi đo được: StripSlashes chỉ cắt đúng MỘT dấu, nên cả ba đều 404
````

bằng:

````go
// Hành vi chi đo được: RoutePath chỉ cắt đúng MỘT dấu, nên cả ba đều 404
````

Trong `cmd/api/router_test.go`, thay:

````go

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

bằng:

````go

// subrouterAPI trả sub-router "/api/v1" của mux THẬT (buildMux). Lát này chưa
// có route Go nào có param, nên test gắn route TỔNG HỢP vào đúng sub-router
// đó: request đi qua đúng chuỗi middleware cấp mux (DecodeSegments,
// RoutePath, GetHead) và đúng Mount "/api/v1" như route thật.
func subrouterAPI(t *testing.T, mux *chi.Mux) chi.Router {
	t.Helper()
	for _, rt := range mux.Routes() {
		if rt.Pattern == "/api/v1/*" && rt.SubRoutes != nil {
			if r, ok := rt.SubRoutes.(chi.Router); ok {
				return r
			}
		}
	}
	t.Fatal("buildMux không có sub-router /api/v1/*")
	return nil
}

// Spec SP1 §11.4, thứ tự Nest: decode segment (400) → khớp route (404) →
// JWT (401) → RateLimit → handler. Route tổng hợp dùng guards(d) THẬT với
// Redis đã đóng: Limiter chạm Redis thì log warn, không log nghĩa là không
// ZADD. Param tới handler đã decode ĐÚNG MỘT LẦN (KS1b bản sửa C7).
func TestRouter_ParamTongHop_DecodeMotLanTruocGuard(t *testing.T) {
	var log bytes.Buffer
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Redis = redisDaDong(t)
	d.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	mux := buildMux(d)
	g := guards(d)
	tra := func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(chi.URLParam(r, "id"))) }
	api := subrouterAPI(t, mux)
	api.With(g.Public()).Get("/__tong-hop/{id}/x", tra)
	api.With(g.Protected()).Get("/__tong-hop-bv/{id}", tra)

	for _, tc := range []struct {
		path    string
		code    int
		body    string
		coZADD  bool
		thanErr bool // body là msg của envelope lỗi
	}{
		{"/api/v1/__tong-hop/%2541/x", http.StatusOK, "%41", true, false},
		{"/api/v1/__tong-hop/%3019ea7e7-0000-7000-8000-000000000001/x", http.StatusOK, "019ea7e7-0000-7000-8000-000000000001", true, false},
		{"/api/v1/__tong-hop/{a}/x", http.StatusOK, "{a}", true, false},
		{"/api/v1/__tong-hop/a%2Fb/x/", http.StatusOK, "a/b", true, false},
		{"/api/v1/__tong-hop//x", http.StatusNotFound, "Cannot GET /api/v1/__tong-hop//x", false, true},
		{"/api/v1/__tong-hop-bv/%FF", http.StatusBadRequest, "Failed to decode param '%FF'", false, true},
		{"/api/v1/__tong-hop-bv/1", http.StatusUnauthorized, "Token không tồn tại", false, true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			log.Reset()
			rec := goiRouter(mux, http.MethodGet, tc.path)
			body := rec.Body.String()
			if tc.thanErr {
				body = ""
				var env nestEnvelope
				if err := json.Unmarshal(rec.Body.Bytes(), &env); err == nil && !env.Success && env.Data == nil {
					body = env.Msg
				}
			}
			if rec.Code != tc.code || body != tc.body {
				t.Errorf("GET %s = %d %s\nmuốn %d %q", tc.path, rec.Code, rec.Body.String(), tc.code, tc.body)
			}
			if zadd := strings.Contains(log.String(), "rate limit"); zadd != tc.coZADD {
				t.Errorf("GET %s: Limiter chạy = %v, muốn %v\n%s", tc.path, zadd, tc.coZADD, log.String())
			}
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

(e) `ratelimit_integration_test.go`: test key `/x/` riêng dùng `RoutePath`.

Trong `internal/platform/ratelimit/ratelimit_integration_test.go`, thay:

````go
// Key dùng r.URL.EscapedPath() (req.path thô của Express). StripSlashes
// (internal/platform/middleware, đúng bản cmd/api dùng) chỉ đổi RoutePath,
// không đổi r.URL, nên /tree/ có key RIÊNG dù cùng route với /tree — giống Nest.
````

bằng:

````go
// Key dùng r.URL.EscapedPath() (req.path thô của Express). RoutePath
// (internal/platform/middleware, đúng bản cmd/api dùng) chỉ đổi RoutePath của
// chi, không đổi r.URL, nên /tree/ có key RIÊNG dù cùng route với /tree —
// giống Nest.
````

Trong `internal/platform/ratelimit/ratelimit_integration_test.go`, thay:

````go
	r.Use(middleware.StripSlashes)
````

bằng:

````go
	r.Use(middleware.RoutePath)
````

Trong `internal/platform/ratelimit/ratelimit_integration_test.go`, thay:

````go
			t.Fatalf("GET %s: status=%d, muốn 200 (StripSlashes phải route được)", p, rec.Code)
````

bằng:

````go
			t.Fatalf("GET %s: status=%d, muốn 200 (RoutePath phải route được)", p, rec.Code)
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/middleware/ ./internal/platform/guard/ ./internal/platform/ratelimit/`
Expected: FAIL (build failed; thứ tự package có thể khác):
````
# github.com/ddevtk/flash-sale-golang/internal/platform/middleware [github.com/ddevtk/flash-sale-golang/internal/platform/middleware.test]
internal/platform/middleware/pathdecode_test.go:79:10: undefined: RoutePath
internal/platform/middleware/pathdecode_test.go:91:10: undefined: DecodePathParams
internal/platform/middleware/pathdecode_test.go:92:10: undefined: DecodePathParams
internal/platform/middleware/pathdecode_test.go:93:10: undefined: DecodePathParams
internal/platform/middleware/pathdecode_test.go:94:10: undefined: DecodePathParams
internal/platform/middleware/routepath_test.go:18:10: undefined: RoutePath
internal/platform/middleware/routepath_test.go:75:7: undefined: RoutePath
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/middleware [build failed]
# github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit [github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit.test]
internal/platform/ratelimit/ratelimit_integration_test.go:316:19: undefined: middleware.RoutePath
# github.com/ddevtk/flash-sale-golang/internal/platform/guard [github.com/ddevtk/flash-sale-golang/internal/platform/guard.test]
internal/platform/guard/guard_test.go:117:21: undefined: middleware.RoutePath
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/guard [build failed]
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit [build failed]
FAIL
````

Run: `go test ./cmd/api/ -short -run 'TestRouter_ParamTongHop'`
Expected: FAIL. Ba ca đỏ đúng lý do: param `%30…` và `a%2Fb` chưa được decode, và param rỗng lọt tới handler (200) sau khi đã ZADD. Các ca `%2541`, `{a}` và route protected xanh sẵn: chi đang route trên `Path` đã decode, và 400 là của Task 7.
````
--- FAIL: TestRouter_ParamTongHop_DecodeMotLanTruocGuard (0.00s)
    --- FAIL: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop/%3019ea7e7-0000-7000-8000-000000000001/x (0.00s)
        router_test.go:860: GET /api/v1/__tong-hop/%3019ea7e7-0000-7000-8000-000000000001/x = 200 %3019ea7e7-0000-7000-8000-000000000001
            muốn 200 "019ea7e7-0000-7000-8000-000000000001"
    --- FAIL: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop/a%2Fb/x/ (0.00s)
        router_test.go:860: GET /api/v1/__tong-hop/a%2Fb/x/ = 200 a%2Fb
            muốn 200 "a/b"
    --- FAIL: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop//x (0.00s)
        router_test.go:860: GET /api/v1/__tong-hop//x = 200 
            muốn 404 "Cannot GET /api/v1/__tong-hop//x"
        router_test.go:863: GET /api/v1/__tong-hop//x: Limiter chạy = true, muốn false
            {"time":"2026-09-19T17:42:53.902929218+07:00","level":"WARN","msg":"rate limit: Redis lỗi, cho qua (fail-open)","path":"/api/v1/__tong-hop//x","error":"dial tcp 127.0.0.1:36917: connect: connection refused"}
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.005s
FAIL
````

- [ ] **Step 3: Cài đặt**

(a) Đổi tên `strip.go`:

````bash
git mv internal/platform/middleware/strip.go internal/platform/middleware/routepath.go
````

Thay toàn bộ nội dung `internal/platform/middleware/routepath.go` bằng:

````go
package middleware

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// RoutePath cho chi so route trên path THÔ, với ĐÚNG MỘT dấu "/" cuối đã cắt
// (spec SP1 §7.5, §11.4) — thay StripSlashes của lát 1a và chimw.StripSlashes.
//
// Path thô là duongTho(r): r.URL.RawPath nếu khác rỗng, không thì
// r.URL.EscapedPath() (khi RawPath rỗng, EscapedPath() chính là path gốc).
// Gán LUÔN vào rctx.RoutePath, kể cả khi không có "/" cuối. Hai lý do:
//   - Express (router@2.2.0, strict:false) so route trên pathname thô và nhận
//     một "/" cuối: "/api/v1/health/%6Cive/" và "/api/v1/health%2Flive/" phải
//     404 như Nest, không khớp /health/live.
//   - Khi RawPath rỗng (vd "%2541", "%FF": escape(Path) trùng path gốc), chi
//     mặc định so trên r.URL.Path ĐÃ decode, nên param đã bị decode một lần;
//     DecodePathParams decode thêm lần nữa thì "%2541" thành "A", trong khi
//     Nest ra "%41" (KS1b, bản sửa C7). Gán path thô thì param chi LUÔN thô
//     và chỉ được decode đúng một lần ở DecodePathParams.
//
// KHÔNG dùng thẳng EscapedPath() khi RawPath khác rỗng: nó bỏ RawPath có ký tự
// như "{", "|" và escape lại, nên param thô "{a}%FF" thành "%7Ba%7D%FF".
//
// KHÔNG bao giờ đổi r.URL: 404 vẫn in originalUrl (RequestURI), key rate limit
// (EscapedPath) của "/x/" vẫn khác "/x" — đều giống Nest. Hai dấu "/" cuối
// vẫn còn một dấu sau khi cắt nên vẫn 404, cũng giống Nest.
//
// Chỉ có tác dụng bên trong chi (đăng ký bằng r.Use của một chi.Mux): không có
// route context thì đi thẳng, không sửa gì.
func RoutePath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rctx := chi.RouteContext(r.Context())
		if rctx == nil {
			next.ServeHTTP(w, r)
			return
		}
		path := duongTho(r)
		if len(path) > 1 && path[len(path)-1] == '/' {
			path = path[:len(path)-1]
		}
		rctx.RoutePath = path
		next.ServeHTTP(w, r)
	})
}
````

(b) `pathdecode.go`: import chi, và `DecodePathParams` chèn trước `duongTho`.

Trong `internal/platform/middleware/pathdecode.go`, thay:

````go
	"unicode/utf8"
````

bằng:

````go
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
````

Trong `internal/platform/middleware/pathdecode.go`, thay:

````go

// duongTho trả path THÔ của request, đúng chuỗi Express so route: RawPath nếu
````

bằng:

````go

// DecodePathParams decode param của route đã khớp theo kiểu Express (spec SP1
// §11.4): decodeParam = decodeURIComponent ĐÚNG MỘT LẦN cho mỗi param
// (router@2.2.0 layer.js:72, 219-233). Là middleware inline (guard.Set gắn nó
// đầu Public()/Protected()), nên chạy SAU khi chi khớp route và TRƯỚC authn,
// RateLimit — đúng thứ tự Nest: khớp route (404) → JwtAuthGuard (401) →
// RateLimit → handler.
//
// Cần RoutePath ở cấp mux: nhờ nó rctx.URLParams luôn ở dạng thô. Với mỗi
// param (theo thứ tự khai trong pattern):
//   - rỗng → 404 "Cannot <METHOD> <originalUrl>" (httpx.WriteRouteNotFound):
//     chi khớp "/categories//breadcrumb" với id="", còn path-to-regexp của
//     Express không cho param rỗng nên không route nào khớp;
//   - url.PathUnescape rồi ghi đè Values[i], để handler dùng chi.URLParam như
//     bình thường. Lỗi hoặc UTF-8 hỏng → 400 như DecodeSegments. Với route
//     dưới /api/v1 thì DecodeSegments đã chặn trước; nhánh này là lưới an
//     toàn, không để byte hỏng tới handler.
//
// Bỏ qua key "*": đó là wildcard mà chi Mount (r.Route("/api/v1")) dùng để
// nối sub-router, bị chi đặt về rỗng trước khi vào sub-router — không phải
// param của route.
func DecodePathParams(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rctx := chi.RouteContext(r.Context()); rctx != nil {
			p := &rctx.URLParams
			for i := range p.Values {
				if i < len(p.Keys) && p.Keys[i] == "*" {
					continue
				}
				raw := p.Values[i]
				if raw == "" {
					httpx.WriteRouteNotFound(w, r)
					return
				}
				v, err := url.PathUnescape(raw)
				if err != nil || !utf8.ValidString(v) {
					httpx.WriteErr(w, http.StatusBadRequest, "Failed to decode param '"+raw+"'")
					return
				}
				p.Values[i] = v
			}
		}
		next.ServeHTTP(w, r)
	})
}

// duongTho trả path THÔ của request, đúng chuỗi Express so route: RawPath nếu
````

(c) `guard.go`:

Trong `internal/platform/guard/guard.go`, thay:

````go
// ADR-001: JWT → RateLimit → (TokenBucket, FeatureFlag, CSRF: thêm ở lát hoặc
// SP sau).
//
````

bằng:

````go
// ADR-001: JWT → RateLimit → (TokenBucket, FeatureFlag, CSRF: thêm ở lát hoặc
// SP sau).
//
// Trước mọi guard là middleware.DecodePathParams (spec SP1 §11.4): Express
// decode param và loại param rỗng ngay lúc khớp route, trước APP_GUARD — nên
// param rỗng ra 404, không 401, không ZADD. Mỗi route đã buộc bọc đúng một
// trong Public()/Protected(), nên không route có param nào quên được bước này.
//
````

Trong `internal/platform/guard/guard.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
````

Trong `internal/platform/guard/guard.go`, thay:

````go
// Public cho route @Public() của Nest: chỉ RateLimit. JwtAuthGuard của Nest
// return true trước khi gán req.user (jwt-auth.guard.ts:35), nên subject rate
// limit của route public luôn là IP — Go không chạy authn ở đây là đúng điều đó.
func (s Set) Public() func(http.Handler) http.Handler {
	return s.Limiter.Middleware()
}

// Protected: authn NGOÀI, RateLimit trong. Request bị 401 không bao giờ tới
// Limiter nên không ZADD; request qua authn thì Limiter thấy user và dùng
// user.ID làm subject.
````

bằng:

````go
// Public cho route @Public() của Nest: DecodePathParams rồi chỉ RateLimit.
// JwtAuthGuard của Nest return true trước khi gán req.user
// (jwt-auth.guard.ts:35), nên subject rate limit của route public luôn là IP —
// Go không chạy authn ở đây là đúng điều đó.
func (s Set) Public() func(http.Handler) http.Handler {
	rl := s.Limiter.Middleware()
	return func(next http.Handler) http.Handler {
		return middleware.DecodePathParams(rl(next))
	}
}

// Protected: DecodePathParams ngoài cùng, rồi authn, RateLimit trong cùng.
// Request bị 401 không bao giờ tới Limiter nên không ZADD; request qua authn
// thì Limiter thấy user và dùng user.ID làm subject.
````

Trong `internal/platform/guard/guard.go`, thay:

````go
		return jwt(rl(next))
````

bằng:

````go
		return middleware.DecodePathParams(jwt(rl(next)))
````

(d) `wire.go`: comment của `buildMux`, dòng `r.Use`, và comment trong `r.Route("/api/v1")`.

Trong `cmd/api/wire.go`, thay:

````go
// middleware.DecodeSegments, middleware.StripSlashes (tự viết) và
// chimw.GetHead (spec SP1 §7.5, §11.4) đứng SAU obs. Middleware cấp mux chạy
// TRƯỚC bước so route, nên cả ba đều có tác dụng:
````

bằng:

````go
// middleware.DecodeSegments, middleware.RoutePath và chimw.GetHead (spec SP1
// §7.5, §11.4) đứng SAU obs. Middleware cấp mux chạy TRƯỚC bước so route,
// nên cả ba đều có tác dụng:
````

Trong `cmd/api/wire.go`, thay:

````go
//   - StripSlashes (P5 của spec gốc): Express strict:false nhận MỘT dấu "/"
//     cuối, và so route trên pathname THÔ. KHÔNG dùng chimw.StripSlashes:
//     bản đó lấy r.URL.Path (ĐÃ decode) khi có "/" cuối, trong khi chi so
//     trên r.URL.RawPath khi không có — nên "/api/v1/health/%6Cive/" và
//     "/api/v1/health%2Flive/" từng khớp /health/live (200, Nest 404). Bản
//     tự viết lấy path theo đúng thứ tự của chi (RoutePath → RawPath →
//     Path), cắt MỘT dấu "/" rồi gán RoutePath; KHÔNG đổi r.URL — nên 404
//     vẫn in originalUrl, và key rate limit (r.URL.EscapedPath) của "/x/"
//     vẫn khác "/x", đều giống Nest. Hai dấu "/" cuối vẫn 404, cũng giống
//     Nest. TestRouter_GachCheoCuoi_SoTrenPathTho khoá điều này.
````

bằng:

````go
//   - RoutePath (P5 của spec gốc, thay StripSlashes của lát 1a): Express
//     strict:false nhận MỘT dấu "/" cuối, và so route trên pathname THÔ.
//     RoutePath LUÔN gán rctx.RoutePath = path thô (RawPath nếu có, không thì
//     EscapedPath()) đã cắt một "/" cuối. KHÔNG dùng chimw.StripSlashes: bản
//     đó lấy r.URL.Path (ĐÃ decode) khi có "/" cuối — nên
//     "/api/v1/health/%6Cive/" từng khớp /health/live (200, Nest 404). Nhờ
//     path thô, param chi luôn ở dạng thô và middleware.DecodePathParams (đầu
//     mỗi guard.Set) decode ĐÚNG MỘT LẦN như Express ("%2541" → "%41").
//     KHÔNG đổi r.URL — nên 404 vẫn in originalUrl, và key rate limit
//     (r.URL.EscapedPath) của "/x/" vẫn khác "/x", đều giống Nest. Hai dấu
//     "/" cuối vẫn 404, cũng giống Nest. TestRouter_GachCheoCuoi_SoTrenPathTho
//     và TestRouter_ParamTongHop_DecodeMotLanTruocGuard khoá điều này.
````

Trong `cmd/api/wire.go`, thay:

````go
	r.Use(d.Obs.Middleware(), middleware.DecodeSegments("/api/v1"), middleware.StripSlashes, chimw.GetHead)
````

bằng:

````go
	r.Use(d.Obs.Middleware(), middleware.DecodeSegments("/api/v1"), middleware.RoutePath, chimw.GetHead)
````

Trong `cmd/api/wire.go`, thay:

````go
		// health từ khi P5 (StripSlashes ở trên) xong.
````

bằng:

````go
		// health từ khi P5 (RoutePath ở trên) xong.
````

(e) Comment còn nhắc `StripSlashes`:

Trong `internal/platform/ratelimit/ratelimit.go`, thay:

````go
//     của Express. middleware.StripSlashes không đổi r.URL nên "/x/" có key riêng.
````

bằng:

````go
//     của Express. middleware.RoutePath không đổi r.URL nên "/x/" có key riêng.
````

Trong `internal/health/module.go`, thay:

````go
// (/health/, /health/live/) do StripSlashes ở cmd/api/wire.go lo.
````

bằng:

````go
// (/health/, /health/live/) do middleware.RoutePath ở cmd/api/wire.go lo.
````

Kiểm không còn chỗ nào dùng `StripSlashes` tự viết. Chỉ còn comment nhắc `chimw.StripSlashes` hoặc nhắc lịch sử lát 1a:

Run: `grep -rn "StripSlashes" --include='*.go' cmd internal`
Expected:
````
cmd/api/wire.go:101://   - RoutePath (P5 của spec gốc, thay StripSlashes của lát 1a): Express
cmd/api/wire.go:104://     EscapedPath()) đã cắt một "/" cuối. KHÔNG dùng chimw.StripSlashes: bản
cmd/api/router_test.go:674:// chimw.StripSlashes lại lấy r.URL.Path (ĐÃ decode) khi có "/" cuối — nên
cmd/api/router_test.go:712:// với đúng envelope đó. Test này xanh cả TRƯỚC khi thêm StripSlashes — nó
internal/platform/middleware/routepath.go:10:// (spec SP1 §7.5, §11.4) — thay StripSlashes của lát 1a và chimw.StripSlashes.
internal/platform/middleware/routepath_test.go:72:// nhánh rctx == nil của chimw.StripSlashes.
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal && go test ./internal/platform/middleware/ ./internal/platform/guard/ -short -count=1 -run 'TestRoutePath|TestDecodePathParams|TestSet_' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:
````
--- PASS: TestDecodePathParams_DecodeDungMotLan (0.00s)
--- PASS: TestDecodePathParams_ParamRong404 (0.00s)
--- PASS: TestDecodePathParams_UTF8Hong400 (0.00s)
--- PASS: TestRoutePath_SoTrenPathThoCatMotGachCheo (0.00s)
--- PASS: TestRoutePath_KhongCoRouteContext_DiThang (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/middleware	0.004s
--- PASS: TestSet_ParamRong404TruocAuthnVaRateLimit (0.00s)
--- PASS: TestSet_DecodeParamTruocHandler (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/guard	0.004s
````

Run: `go test ./cmd/api/ -short -count=1 -run 'TestRouter_ParamTongHop|TestRouter_GachCheoCuoi|TestRouter_HaiGachCheo|TestRouter_SegmentKhongDecodeDuoc' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health/live (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health/ready (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health (0.00s)
--- PASS: TestRouter_GachCheoCuoi_SoTrenPathTho (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_SoTrenPathTho//api/v1/health/%6Cive/ (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_SoTrenPathTho//api/v1/health%2Flive/ (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_SoTrenPathTho//api/v1/health/%6Cive (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_SoTrenPathTho//api/v1/health%2Flive (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_SoTrenPathTho/// (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_SoTrenPathTho//api/v1/health/live/ (0.00s)
--- PASS: TestRouter_HaiGachCheo_404 (0.00s)
    --- PASS: TestRouter_HaiGachCheo_404//api/v1/health/live// (0.00s)
    --- PASS: TestRouter_HaiGachCheo_404//api/v1//health/live (0.00s)
    --- PASS: TestRouter_HaiGachCheo_404///api/v1/health/live (0.00s)
--- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/health/%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/nope/%C0%80 (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/categories/tree%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//API/V1/zzz/%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//zzz/%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1%FF (0.00s)
    --- PASS: TestRouter_SegmentKhongDecodeDuoc_400TruocKhiSoRoute//api/v1/%E1%BB%87 (0.00s)
--- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard (0.00s)
    --- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop/%2541/x (0.00s)
    --- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop/%3019ea7e7-0000-7000-8000-000000000001/x (0.00s)
    --- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop/{a}/x (0.00s)
    --- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop/a%2Fb/x/ (0.00s)
    --- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop//x (0.00s)
    --- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop-bv/%FF (0.00s)
    --- PASS: TestRouter_ParamTongHop_DecodeMotLanTruocGuard//api/v1/__tong-hop-bv/1 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.007s
````

- [ ] **Step 5: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . /home/ddevtk/code/flash-sale-golang/.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add internal/platform/middleware/routepath.go internal/platform/middleware/routepath_test.go \
  internal/platform/middleware/pathdecode.go internal/platform/middleware/pathdecode_test.go \
  internal/platform/guard/guard.go internal/platform/guard/guard_test.go \
  cmd/api/wire.go cmd/api/router_test.go \
  internal/platform/ratelimit/ratelimit.go internal/platform/ratelimit/ratelimit_integration_test.go \
  internal/health/module.go
git status --short   # strip.go và strip_test.go đã được git mv ghi nhận là đổi tên/xoá
git commit -F - <<'EOF'
feat(api): RoutePath thay StripSlashes, DecodePathParams đầu mỗi guard.Set

Spec SP1 §11.4; KS1b mảng nền Go, bản sửa C7.
- middleware.RoutePath (strip.go → routepath.go): LUÔN gán rctx.RoutePath =
  RawPath nếu có, không thì EscapedPath(), cắt một "/" cuối; không đổi
  r.URL. Param chi nhờ vậy luôn thô — "%2541" không còn bị decode hai lần
  thành "A".
- middleware.DecodePathParams: param rỗng → 404 "Cannot <METHOD>
  <originalUrl>" (chi khớp "/x//y" với id=""); còn lại PathUnescape đúng
  một lần rồi ghi đè URLParams. Bỏ qua key "*" mà chi Mount để lại.
- guard.Set: Public() = DecodePathParams → Limiter; Protected() =
  DecodePathParams → authn → Limiter. Thứ tự khớp Nest: 400/404 → 401 →
  RateLimit → handler.

Test: RoutePath giữ param thô (%2541, %FF, {a}, %ff); DecodePathParams
decode một lần, param rỗng 404, key "*" không bị coi là param; guard: param
rỗng 404 không 401 không chạm Limiter; router thật với route tổng hợp gắn
vào sub-router /api/v1: %2541 → %41, %30<uuid> → uuid, a%2Fb/ → a/b, param
rỗng 404 không ZADD, route protected %FF không token → 400.

RED: RoutePath/DecodePathParams chưa có (build failed); router thật ra 200
cho param rỗng và còn ZADD, param %30… và a%2Fb không được decode.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make test` có 25 package `ok`. `make test-int` có mọi package `ok`, trong đó `--- PASS: TestLimiter_PathCoGachCheoCuoi_KeyRieng` và `TestGoldenFixture_ReplayRouterThat` (6 golden tree). Lúc viết plan: 466 dòng `--- PASS`, 1 `--- SKIP` (`TestAuthn_TokenNestJS_GoVerifyDuoc`, vì đã bỏ `RUN_CROSS_BACKEND`).

---

### Task 9: `httpx.Fail` + AccessLog ghi lỗi 5xx

Spec §11.4 (việc hoãn từ 1a; KS1b mảng nền Go §7a). 1b là lát đầu tiên có 500 trong traffic thường: id rác ra 22P02, và DB sập cũng ra 500. Hiện handler gọi `httpx.WriteError(w, err)` nên log không có nguyên nhân. Task này thêm slot lỗi trong context: `httpx.Fail` cất lỗi khi status ≥ 500, và `AccessLog` ghi attr `error`. Client vẫn chỉ thấy `Internal server error` như Nest. Thông điệp pgx có thể chứa input của người dùng; việc che thuộc P6.

**Files:**
- Create: `internal/platform/httpx/fail.go`
- Test: `internal/platform/httpx/fail_test.go` (mới; dùng lại `localValidationErr` của `envelope_test.go`)
- Modify: `internal/platform/middleware/accesslog.go`, test ở `accesslog_test.go`
- Modify: `internal/catalog/category/handler.go` (`tree` gọi `httpx.Fail`), test ở `handler_test.go`

**Interfaces:**
- Consumes: `httpx.StatusFor`, `httpx.WriteErr` (SP0); `middleware.AccessLog` (lát 1a).
- Produces:
  ````go
  // package httpx
  func WithErrSlot(ctx context.Context) context.Context       // ctx có slot rỗng
  func ErrFrom(ctx context.Context) error                     // nil khi không có slot hoặc chưa có lỗi 5xx
  func Fail(w http.ResponseWriter, r *http.Request, err error) // = WriteError; status ≥ 500 thì cất err vào slot của r.Context()
  // WriteError giữ nguyên chữ ký (health còn dùng).

  // middleware.AccessLog: r = r.WithContext(httpx.WithErrSlot(r.Context())) trước next;
  // status ≥ 500 và ErrFrom != nil ⇒ thêm slog.String("error", err.Error())
  ````
- Hệ quả cho các task route (13–16): handler trả lỗi bằng `httpx.Fail(w, r, err)`, không dùng `httpx.WriteError`.

- [ ] **Step 1: Viết test đỏ**

(a) Tạo `internal/platform/httpx/fail_test.go`:

````go
package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func goiFail(ctxCoSlot bool, err error) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	if ctxCoSlot {
		req = req.WithContext(WithErrSlot(req.Context()))
	}
	rec := httptest.NewRecorder()
	Fail(rec, req, err)
	return rec, req
}

// Fail ghi envelope y như WriteError, và cất lỗi vào slot khi status ≥ 500 để
// AccessLog ghi nguyên nhân (spec SP1 §11.4). Client vẫn chỉ thấy
// "Internal server error".
func TestFail_500CatLoiVaoSlot(t *testing.T) {
	goc := errors.New("pg sập")
	err := fmt.Errorf("category tree: %w", goc)
	rec, req := goiFail(true, err)

	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := ErrFrom(req.Context()); got != err {
		t.Errorf("ErrFrom = %v, muốn đúng lỗi đã truyền cho Fail (%v)", got, err)
	}
}

// Lỗi dưới 500 là hợp đồng HTTP bình thường (404, 400...), không phải sự cố:
// không cất vào slot, envelope giống hệt WriteError.
func TestFail_Duoi500KhongCatLoi(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		msg    string
	}{
		{fmt.Errorf("category x: %w", ErrNotFound), http.StatusNotFound, "Không tìm thấy tài nguyên"},
		{&localValidationErr{msg: "property hacker should not exist"}, http.StatusBadRequest, "property hacker should not exist"},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			rec, req := goiFail(true, tc.err)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.status || rec.Body.String() != want {
				t.Errorf("= %d %s\nmuốn %d %s", rec.Code, rec.Body.String(), tc.status, want)
			}
			if got := ErrFrom(req.Context()); got != nil {
				t.Errorf("ErrFrom = %v, muốn nil cho status %d", got, tc.status)
			}
		})
	}
}

// Không có slot (handler gọi ngoài AccessLog, vd test đơn vị): Fail vẫn ghi
// envelope, không panic; ErrFrom trả nil.
func TestFail_KhongCoSlot(t *testing.T) {
	rec, req := goiFail(false, errors.New("bùm"))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, muốn 500", rec.Code)
	}
	if got := ErrFrom(req.Context()); got != nil {
		t.Errorf("ErrFrom = %v, muốn nil khi ctx không có slot", got)
	}
}
````

(b) `accesslog_test.go`: import và test attr `error`. Chuỗi mong đợi là dạng đã escape JSON của lỗi pgx mẫu.

Trong `internal/platform/middleware/accesslog_test.go`, thay:

````go
package middleware

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
````

bằng:

````go
package middleware

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
````

Trong `internal/platform/middleware/accesslog_test.go`, thay:

````go

	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
````

bằng:

````go

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
````

Trong `internal/platform/middleware/accesslog_test.go`, thay:

````go
				t.Errorf("access log thiếu %s:\n%s", tc.want, buf.String())
			}
		})
	}
}
````

bằng:

````go
				t.Errorf("access log thiếu %s:\n%s", tc.want, buf.String())
			}
		})
	}
}

// Spec SP1 §11.4 (hoãn từ 1a): handler trả 5xx qua httpx.Fail thì access log
// ghi thêm attr error = nguyên nhân — client chỉ thấy "Internal server error".
// Dưới 500, hoặc 5xx không qua Fail, thì không có attr error.
func TestAccessLog_GhiLoiKhi5xxQuaFail(t *testing.T) {
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		level   string
		coLoi   bool
	}{
		"Fail 500": {func(w http.ResponseWriter, r *http.Request) {
			httpx.Fail(w, r, errors.New(`pg: invalid input syntax for type uuid: "abc"`))
		}, `"level":"ERROR"`, true},
		"Fail 404": {func(w http.ResponseWriter, r *http.Request) {
			httpx.Fail(w, r, fmt.Errorf("x: %w", httpx.ErrNotFound))
		}, `"level":"WARN"`, false},
		"500 không qua Fail": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}, `"level":"ERROR"`, false},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			h := AccessLog(slog.New(slog.NewJSONHandler(&buf, nil)))(tc.handler)
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
			log := buf.String()
			if !strings.Contains(log, tc.level) {
				t.Errorf("access log thiếu %s:\n%s", tc.level, log)
			}
			want := `"error":"pg: invalid input syntax for type uuid: \"abc\""`
			if got := strings.Contains(log, `"error":`); got != tc.coLoi {
				t.Errorf("có attr error = %v, muốn %v:\n%s", got, tc.coLoi, log)
			}
			if tc.coLoi && !strings.Contains(log, want) {
				t.Errorf("access log thiếu %s:\n%s", want, log)
			}
		})
	}
}
````

(c) `handler_test.go`: handler tree phải cất lỗi service qua `httpx.Fail`. Chèn trước test "Lưới an toàn".

Trong `internal/catalog/category/handler_test.go`, thay:

````go

// Lưới an toàn (spec §9.4 "không tràn stack"): thuật toán 2 lượt không bao giờ
````

bằng:

````go

// Lỗi 500 đi qua httpx.Fail (spec SP1 §11.4): nguyên nhân được cất vào slot
// của context để AccessLog ghi attr error; client vẫn chỉ thấy envelope 500.
func TestHandlerTree_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("pg sập")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	req = req.WithContext(httpx.WithErrSlot(req.Context()))
	rec := httptest.NewRecorder()
	newHandler(treeGia{err: loi}).tree(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, muốn 500", rec.Code)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v — handler phải trả lỗi bằng httpx.Fail", got, loi)
	}
}

// Lưới an toàn (spec §9.4 "không tràn stack"): thuật toán 2 lượt không bao giờ
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/httpx/ ./internal/platform/middleware/ ./internal/catalog/category/`
Expected: FAIL (build failed; thứ tự package có thể khác):
````
# github.com/ddevtk/flash-sale-golang/internal/platform/httpx [github.com/ddevtk/flash-sale-golang/internal/platform/httpx.test]
internal/platform/httpx/fail_test.go:14:25: undefined: WithErrSlot
internal/platform/httpx/fail_test.go:17:2: undefined: Fail
internal/platform/httpx/fail_test.go:33:12: undefined: ErrFrom
internal/platform/httpx/fail_test.go:55:14: undefined: ErrFrom
internal/platform/httpx/fail_test.go:69:12: undefined: ErrFrom
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/httpx [build failed]
# github.com/ddevtk/flash-sale-golang/internal/platform/middleware [github.com/ddevtk/flash-sale-golang/internal/platform/middleware.test]
internal/platform/middleware/accesslog_test.go:98:10: undefined: httpx.Fail
internal/platform/middleware/accesslog_test.go:101:10: undefined: httpx.Fail
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/middleware [build failed]
# github.com/ddevtk/flash-sale-golang/internal/catalog/category [github.com/ddevtk/flash-sale-golang/internal/catalog/category.test]
internal/catalog/category/handler_test.go:78:30: undefined: httpx.WithErrSlot
internal/catalog/category/handler_test.go:85:18: undefined: httpx.ErrFrom
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/category [build failed]
FAIL
````

- [ ] **Step 3: Cài đặt**

(a) Tạo `internal/platform/httpx/fail.go`:

````go
package httpx

import (
	"context"
	"net/http"
)

// errSlotKey là khoá context của slot lỗi; kiểu không export nên chỉ package
// này đặt/đọc được.
type errSlotKey struct{}

// errSlot giữ lỗi 5xx mà handler trả qua Fail, để AccessLog (bọc ngoài
// handler) ghi nguyên nhân sau khi handler xong. Một request một slot, handler
// và AccessLog chạy trên cùng goroutine nên không cần khoá.
type errSlot struct{ err error }

// WithErrSlot trả ctx có slot lỗi rỗng. AccessLog gọi nó trước next.
func WithErrSlot(ctx context.Context) context.Context {
	return context.WithValue(ctx, errSlotKey{}, &errSlot{})
}

// ErrFrom trả lỗi Fail đã cất trong slot của ctx; nil khi ctx không có slot
// hoặc chưa có lỗi 5xx nào.
func ErrFrom(ctx context.Context) error {
	if s, ok := ctx.Value(errSlotKey{}).(*errSlot); ok {
		return s.err
	}
	return nil
}

// Fail là WriteError có ghi nhận nguyên nhân (spec SP1 §11.4, việc hoãn từ
// 1a): dịch err bằng StatusFor rồi ghi envelope y như WriteError. Khi status ≥
// 500, err được cất vào slot của r.Context() (nếu có) để AccessLog ghi attr
// error — client vẫn chỉ thấy "Internal server error" như Nest. Dưới 500 là
// hợp đồng HTTP bình thường (404, 400...), không cất.
//
// Handler dùng Fail thay WriteError. Thông điệp lỗi pgx có thể chứa input của
// người dùng (`invalid input syntax for type uuid: "abc"`); che thông tin
// nhạy cảm thuộc P6.
//
// PRECONDITION: err không được là nil, cùng lý do như StatusFor.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	status, msg := StatusFor(err)
	if status >= http.StatusInternalServerError {
		if s, ok := r.Context().Value(errSlotKey{}).(*errSlot); ok {
			s.err = err
		}
	}
	WriteErr(w, status, msg)
}
````

(b) `accesslog.go`: import `httpx`, doc comment, cài slot trước `next`, thêm attr `error`.

Trong `internal/platform/middleware/accesslog.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
````

Trong `internal/platform/middleware/accesslog.go`, thay:

````go
// KHÔNG bị tắt cho request mirror (spec §4.4).
````

bằng:

````go
// KHÔNG bị tắt cho request mirror (spec §4.4).
//
// Cài httpx.WithErrSlot vào ctx trước next: handler trả 5xx qua httpx.Fail
// thì lỗi gốc nằm trong slot, và log có thêm attr error (spec SP1 §11.4) —
// response vẫn chỉ có "Internal server error".
````

Trong `internal/platform/middleware/accesslog.go`, thay:

````go
			sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
````

bằng:

````go
			sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			r = r.WithContext(httpx.WithErrSlot(r.Context()))
````

Trong `internal/platform/middleware/accesslog.go`, thay:

````go
				slog.Bool("mirror", mirror.Is(r.Context())),
````

bằng:

````go
				slog.Bool("mirror", mirror.Is(r.Context())),
			}
			if err := httpx.ErrFrom(r.Context()); sr.status >= 500 && err != nil {
				attrs = append(attrs, slog.String("error", err.Error()))
````

(c) `handler.go`:

Trong `internal/catalog/category/handler.go`, thay:

````go
		httpx.WriteError(w, err)
````

bằng:

````go
		httpx.Fail(w, r, err)
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal && go test ./internal/platform/httpx/ ./internal/platform/middleware/ ./internal/catalog/category/ -short -count=1 -run 'TestFail|TestAccessLog|TestHandlerTree' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected (thứ tự subtest của map có thể khác):
````
--- PASS: TestFail_500CatLoiVaoSlot (0.00s)
--- PASS: TestFail_Duoi500KhongCatLoi (0.00s)
    --- PASS: TestFail_Duoi500KhongCatLoi/Không_tìm_thấy_tài_nguyên (0.00s)
    --- PASS: TestFail_Duoi500KhongCatLoi/property_hacker_should_not_exist (0.00s)
--- PASS: TestFail_KhongCoSlot (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/httpx	0.004s
--- PASS: TestAccessLog_FlushHijackXuyenQuaWrapper (0.00s)
--- PASS: TestAccessLog_GhiAttrMirror (0.00s)
    --- PASS: TestAccessLog_GhiAttrMirror/request_thường (0.00s)
    --- PASS: TestAccessLog_GhiAttrMirror/request_mirror (0.00s)
--- PASS: TestAccessLog_GhiLoiKhi5xxQuaFail (0.00s)
    --- PASS: TestAccessLog_GhiLoiKhi5xxQuaFail/Fail_500 (0.00s)
    --- PASS: TestAccessLog_GhiLoiKhi5xxQuaFail/Fail_404 (0.00s)
    --- PASS: TestAccessLog_GhiLoiKhi5xxQuaFail/500_không_qua_Fail (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/middleware	0.004s
--- PASS: TestHandlerTree_200Envelope (0.00s)
--- PASS: TestHandlerTree_BangRong (0.00s)
--- PASS: TestHandlerTree_LoiService500 (0.00s)
--- PASS: TestHandlerTree_LoiService500_CatLoiChoAccessLog (0.00s)
--- PASS: TestHandlerTree_ChuTrinhToiEncoder_500KhongTranStack (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	0.007s
````

- [ ] **Step 5: Cổng + commit**

````bash
go build ./... && make lint && make test
git add internal/platform/httpx/fail.go internal/platform/httpx/fail_test.go \
  internal/platform/middleware/accesslog.go internal/platform/middleware/accesslog_test.go \
  internal/catalog/category/handler.go internal/catalog/category/handler_test.go
git commit -F - <<'EOF'
feat(httpx): Fail cất lỗi 5xx vào slot, AccessLog ghi attr error

Spec SP1 §11.4 (việc hoãn từ 1a, KS1b mảng nền Go §7a): 1b là lát đầu có
500 trong traffic thường (id rác → 22P02), nên log phải có nguyên nhân.
- httpx.WithErrSlot/ErrFrom: slot lỗi trong context.
- httpx.Fail(w, r, err): ghi envelope như WriteError; status ≥ 500 thì cất
  err vào slot. Client vẫn chỉ thấy "Internal server error".
- AccessLog cài slot trước next; status ≥ 500 và slot có lỗi thì thêm
  slog.String("error", err.Error()).
- Handler tree đổi sang httpx.Fail. WriteError giữ nguyên chữ ký.

Test: Fail 500 cất đúng lỗi, 404/400 không cất, không slot không panic;
AccessLog có attr error chỉ khi 5xx qua Fail; handler tree cất lỗi service.

RED: WithErrSlot/ErrFrom/Fail chưa có (build failed ở httpx, middleware,
category).

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make test` có 25 package `ok`, 0 FAIL. Task này không có integration test mới. Lúc viết plan, `make test-int` chạy thêm vẫn xanh: 476 dòng `--- PASS`, 1 `--- SKIP`.

---

### Task 10: Fixture lọc `WHERE` (spec §11.6)

Golden của các route 1b đọc bảng lớn (products 46 MB, product_images 33 MB, product_skus 95 MB…), nên fixture nguyên bảng của lát 1a không commit được. Task này cho phần tử `fixture` trong `requests.yaml` thêm dạng `"<schema.bảng> WHERE <điều kiện>"`. `scripts/dump-fixture.sh` sinh `INSERT … SELECT <cột> FROM json_populate_record(NULL::<bảng>, '<row_to_json>');` từ một SELECT **chỉ đọc**, rồi bọc bằng `ALTER TABLE … DISABLE/ENABLE TRIGGER ALL`. Dạng nguyên bảng vẫn đi `pg_dump` như cũ, nên fixture tree giữ đúng từng byte.

**Files:**
- Modify: `test/golden/golden_test.go` (2 test mới)
- Create: `test/integration/dump_fixture_test.go`
- Modify: `test/golden/golden.go` (`kiemFixture`, `mauFixture`, gọi trong `docYeuCauChup`; comment `Fixture`, `FixtureSQL`)
- Modify: `scripts/dump-fixture.sh` (viết lại toàn bộ: thêm dạng WHERE)
- Modify: `scripts/capture-golden.sh` (comment), `test/golden/requests.yaml` (tài liệu trường `fixture`), `.github/workflows/ci.yml` (env `PG_CONTAINER`)

**Interfaces:**
- Consumes: `testdb.TaoDatabaseCoSchema(t) *testdb.DB` (`Ten`, `URL`, `Conn`), `testdb.NapSchema(ctx, conn, sql) error` (lát 1a); `golden.YeuCauChup()` và `docYeuCauChup` (lát 1a). Không phụ thuộc Task 1–9.
- Produces:
  - `scripts/dump-fixture.sh <file-ra> <mục>...`, mỗi `<mục>` là `"<schema.bảng>"` hoặc `"<schema.bảng> WHERE <điều kiện>"`. Env: `PG_CONTAINER` (mặc định `flashsale_postgres`), `PG_USER` (`root`), `PG_DB` (`flashsale`). Mục sai dạng: exit 2, không chạm Postgres. Postgres báo lỗi (bảng không có, không có khoá chính, hàm ghi trong điều kiện): exit 1. Lỗi thì không ghi file ra.
  - Luật một phần tử (cùng ở `golden.kiemFixture` và script): khớp `^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$`, một dòng; điều kiện không rỗng, không có `;`; mỗi bảng khai **một lần** trong một mục. `golden.YeuCauChup()` trả lỗi `mục "<id>": fixture …` khi vi phạm, nên `make test` đỏ ngay.
  - Định dạng file fixture: phần `pg_dump` (nếu có mục nguyên bảng), rồi `SET search_path = public;`, rồi mỗi mục WHERE một khối `-- Lọc: <mục>` / `ALTER … DISABLE TRIGGER ALL;` / các `INSERT` theo khoá chính / `ALTER … ENABLE TRIGGER ALL;`.
  - Task 13–16 dùng: fixture phải có **đủ bảng phụ** route đọc tới (images: `catalog.products WHERE id = …` **và** `catalog.product_images WHERE product_id = …`). Trong YAML, viết phần tử WHERE trong nháy kép: dấu phẩy trong điều kiện sẽ cắt đôi phần tử của flow sequence.

- [ ] **Step 1: Viết test đỏ**

Hai test mới ở `test/golden` khoá luật một phần tử `fixture`, chạy ở `-short`. Test thứ nhất đọc đúng nguyên văn dạng WHERE. Test thứ hai đòi lỗi cho 8 dạng sai.

Trong `test/golden/golden_test.go`, thay:

````go
}

// File rỗng không phải "không có mục nào để chụp" hợp lệ: capture-golden.sh
````

bằng:

````go
}

// Phần tử `fixture` dạng WHERE (spec SP1 §11.6) được đọc nguyên văn, và dạng
// nguyên bảng vẫn dùng được trong cùng danh sách.
func TestDocYeuCauChup_FixtureWhereHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000204/images
  fixture:
    - catalog.categories
    - "catalog.products WHERE id = '5b1b0000-0000-7000-8000-000000000204'"
    - "catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products WHERE deleted = 0 LIMIT 1)"
`))
	if err != nil {
		t.Fatal(err)
	}
	muon := []string{
		"catalog.categories",
		"catalog.products WHERE id = '5b1b0000-0000-7000-8000-000000000204'",
		"catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products WHERE deleted = 0 LIMIT 1)",
	}
	if !slices.Equal(reqs[0].Fixture, muon) {
		t.Errorf("fixture = %q, muốn %q", reqs[0].Fixture, muon)
	}
}

// Phần tử `fixture` sai dạng là lỗi ngay ở `make test`, theo cùng luật với
// scripts/dump-fixture.sh — không đợi tới lượt chụp golden mới biết.
func TestDocYeuCauChup_FixtureSaiDangBaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fixture string // dòng YAML sau "fixture: "
		loi     string // chuỗi con phải có trong lỗi
	}{
		{"thiếu schema", `["categories"]`, "sai dạng"},
		{"chữ hoa trong tên bảng", `["catalog.Shops"]`, "sai dạng"},
		{"where viết thường", `["catalog.shops where id = 1"]`, "sai dạng"},
		{"hai dấu cách trước WHERE", `["catalog.shops  WHERE id = 1"]`, "sai dạng"},
		{"xuống dòng trong điều kiện", `["catalog.shops WHERE id = 1\nOR true"]`, "sai dạng"},
		{"điều kiện rỗng", `["catalog.shops WHERE   "]`, "điều kiện WHERE rỗng"},
		{"có dấu chấm phẩy", `["catalog.shops WHERE id = 1; DELETE FROM catalog.shops"]`, "không được chứa ';'"},
		{"bảng khai hai lần", `["catalog.shops", "catalog.shops WHERE id = 1"]`, "khai hơn một lần"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "- id: muc-thu\n  method: GET\n  path: /api/v1/x\n  fixture: " + tc.fixture + "\n"
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), "muc-thu") {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
}

// File rỗng không phải "không có mục nào để chụp" hợp lệ: capture-golden.sh
````

Test tích hợp chạy **chính** `scripts/dump-fixture.sh`. Script `docker exec` vào container Postgres của `DIRECT_URL`, là `flashsale_postgres` ở dev; CI đặt `PG_CONTAINER` ở Step 5.
- `TestDumpFixture_TuChoiMucSaiDang` chạy cả ở `-short`. Nó đặt `PG_CONTAINER` trỏ vào một container không tồn tại, nên script nào gọi docker trước khi kiểm dạng sẽ ra exit 1 thay vì 2.
- `TestDumpFixture_LocWhere_NapLaiDungDuLieu` dựng DB nguồn tổng hợp với đủ ca khó, dump, nạp vào DB trắng, rồi so từng dòng bằng `row_to_json`. Test kiểm luôn thứ tự theo khoá chính, việc bỏ cột GENERATED, và việc không còn trigger nào bị tắt.
- `TestDumpFixture_LoiTuPostgres` kiểm ba lỗi phía Postgres: hàm ghi trong điều kiện (`nextval`) bị giao dịch chỉ đọc chặn, sequence không nhích; bảng không có; bảng không có khoá chính.
- `TestDumpFixture_DBDev_DieuKienNho` dump **thật** trên database của `DIRECT_URL` (chỉ đọc) với điều kiện nhỏ `ORDER BY id LIMIT`, rồi nạp và so. Ở local đó là DB dev; trên CI đó là DB chỉ có schema, 0 dòng.

Tạo `test/integration/dump_fixture_test.go`:

````go
package integration

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// scripts/dump-fixture.sh (spec SP1 §10.1, §11.6): phần tử `fixture` dạng
// "<schema.bảng> WHERE <điều kiện>" sinh INSERT từ một SELECT chỉ đọc. Test ở
// đây chạy CHÍNH script đó (docker exec vào container Postgres của
// DIRECT_URL: PG_CONTAINER, mặc định flashsale_postgres; CI đặt biến này là
// id service postgres), nạp fixture vào DB trắng, rồi so từng dòng với nguồn.

const dumpFixtureSh = "../../scripts/dump-fixture.sh"

// chayDumpFixture chạy script với env thêm vào môi trường hiện tại; trả output
// gộp (stdout + stderr) và exit code.
func chayDumpFixture(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(dumpFixtureSh, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	default:
		t.Fatalf("không chạy được %s: %v", dumpFixtureSh, err)
		return "", -1
	}
}

// envDB: PG_USER và PG_DB để script đọc database ten, trên cùng server với
// DIRECT_URL. PG_CONTAINER lấy từ môi trường (script có mặc định).
func envDB(t *testing.T, ten string) []string {
	t.Helper()
	u, err := url.Parse(os.Getenv("DIRECT_URL"))
	if err != nil {
		t.Fatalf("parse DIRECT_URL: %v", err)
	}
	return []string{"PG_USER=" + u.User.Username(), "PG_DB=" + ten}
}

// dongJSON: mọi dòng của bang thoả dieuKien, dạng JSON sắp theo khoá chính —
// cùng biểu diễn với row_to_json mà script dùng, nên so được hai database.
func dongJSON(t *testing.T, conn *pgx.Conn, bang, dieuKien, khoa string) string {
	t.Helper()
	var s string
	q := "SELECT coalesce(json_agg(row_to_json(_d) ORDER BY " + khoa + ")::text, '[]') FROM " +
		bang + " AS _d WHERE " + dieuKien
	if err := conn.QueryRow(context.Background(), q).Scan(&s); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return s
}

func execSQL(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Mục sai dạng bị từ chối TRƯỚC khi chạm Postgres (exit 2): PG_CONTAINER trỏ
// vào container không tồn tại, nên script mà gọi docker thì ra exit 1. Chạy
// cả ở -short (không cần DB). Cùng luật với docYeuCauChup của test/golden.
func TestDumpFixture_TuChoiMucSaiDang(t *testing.T) {
	env := []string{"PG_CONTAINER=khong-co-container-nay"}
	out := filepath.Join(t.TempDir(), "f.sql")
	for _, tc := range []struct {
		name string
		muc  []string
		loi  string
	}{
		{"thiếu schema", []string{"categories"}, "sai dạng"},
		{"chữ hoa trong tên bảng", []string{"catalog.Shops"}, "sai dạng"},
		{"where viết thường", []string{"catalog.shops where id = 1"}, "sai dạng"},
		{"hai dấu cách trước WHERE", []string{"catalog.shops  WHERE id = 1"}, "sai dạng"},
		{"xuống dòng trong điều kiện", []string{"catalog.shops WHERE id = 1\nOR true"}, "sai dạng"},
		{"điều kiện rỗng", []string{"catalog.shops WHERE   "}, "điều kiện WHERE rỗng"},
		{"có dấu chấm phẩy", []string{"catalog.shops WHERE id = 1; DELETE FROM catalog.shops"}, "không được chứa ';'"},
		{"bảng khai hai lần", []string{"catalog.shops", "catalog.shops WHERE id = 1"}, "khai hơn một lần"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ra, code := chayDumpFixture(t, env, append([]string{out}, tc.muc...)...)
			if code != 2 || !strings.Contains(ra, tc.loi) {
				t.Errorf("exit=%d output=%q; muốn exit 2 và chứa %q", code, ra, tc.loi)
			}
		})
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("mục sai dạng mà vẫn ghi file ra (%v)", err)
	}
}

// Dữ liệu tổng hợp đủ ca khó, trên một database nguồn riêng:
//   - con có id NHỎ hơn cha nhưng chèn SAU cha: ORDER BY khoá chính (không
//     phải thứ tự vật lý) xếp con trước ⇒ nạp chỉ qua được nhờ DISABLE
//     TRIGGER; chuỗi có nháy đơn và gạch ngược, mili giây;
//   - numeric(19,4) giữ literal, jsonb tiếng Việt có số 1.0 và ký tự escape,
//     dòng mồ côi (product_skus không có product cha);
//   - product_view có cột GENERATED (search_vector) và mảng uuid[];
//   - category_closures ở dạng nguyên bảng (pg_dump) đi chung lượt với WHERE.
//
// Dòng ngoài điều kiện KHÔNG được vào fixture.
func TestDumpFixture_LocWhere_NapLaiDungDuLieu(t *testing.T) {
	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, "SET session_replication_role = replica")
	execSQL(t, src.Conn, `INSERT INTO catalog.categories
  (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES
  ('00000000-0000-7000-8000-00000000000c', 'Cha ''nháy'' và \ gạch', 'cha', 'https://x.test/a.png', 0, 1, NULL, false, '2026-01-02 03:04:05.001', '2026-01-02 03:04:05.999'),
  ('00000000-0000-7000-8000-00000000000b', 'Con', 'con', NULL, 1, 0, '00000000-0000-7000-8000-00000000000c', true, '2026-01-02 03:04:05.678', '2026-01-02 03:04:05.678'),
  ('00000000-0000-7000-8000-00000000000d', 'Ngoài điều kiện', 'ngoai', NULL, 0, 2, NULL, true, '2026-01-02 03:04:05.000', '2026-01-02 03:04:05.000')`)
	execSQL(t, src.Conn, `INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES
  ('00000000-0000-7000-8000-00000000000c', '00000000-0000-7000-8000-00000000000c', 0),
  ('00000000-0000-7000-8000-00000000000c', '00000000-0000-7000-8000-00000000000b', 1)`)
	execSQL(t, src.Conn, `INSERT INTO catalog.product_skus
  (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('00000000-0000-7000-8000-000000000101', '00000000-0000-7000-8000-0000000000ff', 'SKU-1', 2376120.0000, 2500000.5000, 'VND',
   '{"màu": "Đỏ", "size": 42, "tỉ lệ": 1.0, "ghi chú": "a\"b\nc"}', 0, 7),
  ('00000000-0000-7000-8000-000000000102', '00000000-0000-7000-8000-0000000000ff', 'SKU-0', 0, 0, 'VND', '{}', 1, 0)`)
	execSQL(t, src.Conn, `INSERT INTO catalog.product_view
  (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price, avg_rating,
   created_at, updated_at, viewed_at, slug, sku_attributes, category_path) VALUES
  ('00000000-0000-7000-8000-000000000201', 'Áo thun', 1, 0, '00000000-0000-7000-8000-000000000301', 'Shop Ánh', NULL, NULL, 99.5000, 4.50,
   '2026-01-02 03:04:05.123', '2026-01-02 03:04:05.456', '2026-01-02 03:04:05.789', 'ao-thun', '{"k": [1, 2.50]}',
   ARRAY['00000000-0000-7000-8000-00000000000c', '00000000-0000-7000-8000-00000000000b']::uuid[])`)

	type bangThu struct{ bang, dieuKien, khoa string }
	cacBang := []bangThu{
		{"catalog.category_closures", "true", "ancestor_id, descendant_id"},
		{"catalog.categories", "slug IN ('con', 'cha')", "id"},
		{"catalog.product_skus", "price > 0", "id"},
		{"catalog.product_view", "id = '00000000-0000-7000-8000-000000000201'", "id"},
	}
	muc := []string{"catalog.category_closures"}
	for _, b := range cacBang[1:] {
		muc = append(muc, b.bang+" WHERE "+b.dieuKien)
	}
	f := filepath.Join(t.TempDir(), "fixture.sql")
	ra, code := chayDumpFixture(t, envDB(t, src.Ten), append([]string{f}, muc...)...)
	if code != 0 {
		t.Fatalf("dump-fixture exit=%d:\n%s", code, ra)
	}
	t.Log(strings.TrimSpace(ra))
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	fixture := string(raw)

	con := strings.Index(fixture, "00000000-0000-7000-8000-00000000000b\",\"name\":\"Con\"")
	cha := strings.Index(fixture, "00000000-0000-7000-8000-00000000000c\",\"name\":\"Cha")
	if con < 0 || cha < 0 || con > cha {
		t.Errorf("categories phải theo khoá chính (con …0b trước cha …0c): con=%d cha=%d", con, cha)
	}
	// search_vector vẫn có trong JSON của row_to_json, nhưng không được nằm
	// trong danh sách cột INSERT.
	if strings.Contains(fixture, ", search_vector") || strings.Contains(fixture, "Ngoài điều kiện") {
		t.Error("fixture INSERT cột GENERATED, hoặc chứa dòng ngoài điều kiện")
	}

	dst := testdb.TaoDatabaseCoSchema(t)
	if err := testdb.NapSchema(context.Background(), dst.Conn, fixture); err != nil {
		t.Fatalf("nạp fixture vào DB trắng: %v\n%s", err, fixture)
	}
	for _, b := range cacBang {
		nguon := dongJSON(t, src.Conn, b.bang, b.dieuKien, b.khoa)
		dich := dongJSON(t, dst.Conn, b.bang, "true", b.khoa)
		if nguon == "[]" {
			t.Fatalf("%s WHERE %s: nguồn không có dòng nào — test không kiểm được gì", b.bang, b.dieuKien)
		}
		if nguon != dich {
			t.Errorf("%s: nạp lại khác nguồn\n nguồn: %s\n  đích: %s", b.bang, nguon, dich)
		}
	}
	var tatTrigger int
	if err := dst.Conn.QueryRow(context.Background(),
		"SELECT count(*) FROM pg_trigger WHERE tgenabled = 'D'").Scan(&tatTrigger); err != nil {
		t.Fatal(err)
	}
	if tatTrigger != 0 {
		t.Errorf("sau khi nạp còn %d trigger bị tắt — thiếu ENABLE TRIGGER ALL", tatTrigger)
	}
}

// Script chỉ đọc (default_transaction_read_only): điều kiện gọi hàm ghi bị
// Postgres từ chối, sequence không nhích. Bảng không tồn tại và bảng không có
// khoá chính là lỗi, không phải fixture rỗng.
func TestDumpFixture_LoiTuPostgres(t *testing.T) {
	src := testdb.TaoDatabaseCoSchema(t)
	execSQL(t, src.Conn, "CREATE SEQUENCE public.thu_chi_doc")
	execSQL(t, src.Conn, "CREATE TABLE public.khong_khoa (x int)")
	execSQL(t, src.Conn, "INSERT INTO public.khong_khoa VALUES (1)")
	execSQL(t, src.Conn, `INSERT INTO catalog.categories (id, name, slug, updated_at)
  VALUES ('00000000-0000-7000-8000-00000000000a', 'A', 'a', '2026-01-01')`)
	env := envDB(t, src.Ten)
	f := filepath.Join(t.TempDir(), "f.sql")

	for _, tc := range []struct {
		name string
		muc  string
		loi  string
	}{
		{"hàm ghi trong điều kiện", "catalog.categories WHERE nextval('public.thu_chi_doc') > 0", "read-only transaction"},
		{"bảng không tồn tại", "catalog.khong_co WHERE true", `relation "catalog.khong_co" does not exist`},
		{"bảng không có khoá chính", "public.khong_khoa WHERE true", "không có khoá chính"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ra, code := chayDumpFixture(t, env, f, tc.muc)
			if code != 1 || !strings.Contains(ra, tc.loi) {
				t.Errorf("exit=%d output=%q; muốn exit 1 và chứa %q", code, ra, tc.loi)
			}
		})
	}
	var daGoi bool
	if err := src.Conn.QueryRow(context.Background(), "SELECT is_called FROM public.thu_chi_doc").Scan(&daGoi); err != nil {
		t.Fatal(err)
	}
	if daGoi {
		t.Error("sequence đã nhích: script không chạy trong giao dịch chỉ đọc")
	}
	if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lỗi mà vẫn ghi file ra (%v)", err)
	}
}

// Dump THẬT trên database của DIRECT_URL (DB dev ở local; trên CI là DB chỉ có
// schema), chỉ đọc, với điều kiện nhỏ, rồi nạp vào DB trắng và so. Điều kiện
// chọn các id NHỎ nhất (ORDER BY id LIMIT), nên dòng seed 5b1b… (Task 11) và
// dòng mới không làm đổi tập được chọn.
func TestDumpFixture_DBDev_DieuKienNho(t *testing.T) {
	dst := testdb.TaoDatabaseCoSchema(t)
	ctx := context.Background()
	src, err := pgx.Connect(ctx, os.Getenv("DIRECT_URL"))
	if err != nil {
		t.Fatalf("nối DIRECT_URL: %v", err)
	}
	t.Cleanup(func() { _ = src.Close(ctx) })
	u, err := url.Parse(os.Getenv("DIRECT_URL"))
	if err != nil {
		t.Fatal(err)
	}

	cacBang := []struct{ bang, dieuKien string }{
		{"catalog.categories", "id IN (SELECT id FROM catalog.categories ORDER BY id LIMIT 3)"},
		{"catalog.shops", "id IN (SELECT id FROM catalog.shops ORDER BY id LIMIT 3)"},
		{"catalog.product_images", "product_id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1)"},
	}
	var muc []string
	for _, b := range cacBang {
		muc = append(muc, b.bang+" WHERE "+b.dieuKien)
	}
	f := filepath.Join(t.TempDir(), "fixture.sql")
	ra, code := chayDumpFixture(t, envDB(t, strings.TrimPrefix(u.Path, "/")), append([]string{f}, muc...)...)
	if code != 0 {
		t.Fatalf("dump-fixture exit=%d:\n%s", code, ra)
	}
	t.Log(strings.TrimSpace(ra))
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := testdb.NapSchema(ctx, dst.Conn, string(raw)); err != nil {
		t.Fatalf("nạp fixture vào DB trắng: %v", err)
	}
	for _, b := range cacBang {
		nguon := dongJSON(t, src, b.bang, b.dieuKien, "id")
		dich := dongJSON(t, dst.Conn, b.bang, "true", "id")
		if nguon != dich {
			t.Errorf("%s: nạp lại khác nguồn\n nguồn: %s\n  đích: %s", b.bang, nguon, dich)
		}
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/golden/ -short -count=1`
Expected: FAIL. `docYeuCauChup` chưa kiểm phần tử `fixture`:

````
--- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi (0.00s)
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/thiếu_schema (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[categories] EtagFrom:}]
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/chữ_hoa_trong_tên_bảng (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[catalog.Shops] EtagFrom:}]
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/where_viết_thường (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[catalog.shops where id = 1] EtagFrom:}]
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/hai_dấu_cách_trước_WHERE (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[catalog.shops  WHERE id = 1] EtagFrom:}]
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/xuống_dòng_trong_điều_kiện (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[catalog.shops WHERE id = 1
            OR true] EtagFrom:}]
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/điều_kiện_rỗng (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[catalog.shops WHERE   ] EtagFrom:}]
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/có_dấu_chấm_phẩy (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[catalog.shops WHERE id = 1; DELETE FROM catalog.shops] EtagFrom:}]
    --- FAIL: TestDocYeuCauChup_FixtureSaiDangBaoLoi/bảng_khai_hai_lần (0.00s)
        golden_test.go:125: không báo lỗi; đọc được [{ID:muc-thu Method:GET Path:/api/v1/x Body: Headers:map[] Special: Note: Fixture:[catalog.shops catalog.shops WHERE id = 1] EtagFrom:}]
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/golden	0.002s
FAIL
````

Run: `go test ./test/integration/ -short -count=1 -run DumpFixture`
Expected: FAIL. Script cũ đưa mọi mục thẳng cho `pg_dump`, nên gọi docker rồi mới hỏng (exit 1, không phải 2):

````
--- FAIL: TestDumpFixture_TuChoiMucSaiDang (0.18s)
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/thiếu_schema (0.03s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (categories)\n"; muốn exit 2 và chứa "sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/chữ_hoa_trong_tên_bảng (0.03s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (catalog.Shops)\n"; muốn exit 2 và chứa "sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/where_viết_thường (0.02s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (catalog.shops where id = 1)\n"; muốn exit 2 và chứa "sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/hai_dấu_cách_trước_WHERE (0.02s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (catalog.shops  WHERE id = 1)\n"; muốn exit 2 và chứa "sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/xuống_dòng_trong_điều_kiện (0.02s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (catalog.shops WHERE id = 1\nOR true)\n"; muốn exit 2 và chứa "sai dạng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/điều_kiện_rỗng (0.02s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (catalog.shops WHERE   )\n"; muốn exit 2 và chứa "điều kiện WHERE rỗng"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/có_dấu_chấm_phẩy (0.02s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (catalog.shops WHERE id = 1; DELETE FROM catalog.shops)\n"; muốn exit 2 và chứa "không được chứa ';'"
    --- FAIL: TestDumpFixture_TuChoiMucSaiDang/bảng_khai_hai_lần (0.02s)
        dump_fixture_test.go:99: exit=1 output="Error response from daemon: No such container: khong-co-container-nay\nLỖI: pg_dump fixture thất bại (catalog.shops catalog.shops WHERE id = 1)\n"; muốn exit 2 và chứa "khai hơn một lần"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/integration	0.182s
FAIL
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./test/integration/ -count=1 -run 'DumpFixture_(LocWhere|LoiTuPostgres|DBDev)'`
Expected: FAIL. `pg_dump` coi cả chuỗi `… WHERE …` là tên bảng:

````
--- FAIL: TestDumpFixture_LocWhere_NapLaiDungDuLieu (0.70s)
    dump_fixture_test.go:155: dump-fixture exit=1:
        pg_dump: error: no matching tables were found for pattern "catalog.categories WHERE slug IN ('con', 'cha')"
        LỖI: pg_dump fixture thất bại (catalog.category_closures catalog.categories WHERE slug IN ('con', 'cha') catalog.product_skus WHERE price > 0 catalog.product_view WHERE id = '00000000-0000-7000-8000-000000000201')
--- FAIL: TestDumpFixture_LoiTuPostgres (0.80s)
    --- FAIL: TestDumpFixture_LoiTuPostgres/hàm_ghi_trong_điều_kiện (0.06s)
        dump_fixture_test.go:224: exit=1 output="pg_dump: error: cross-database references are not implemented: catalog.categories WHERE nextval('public.thu_chi_doc') > 0\nLỖI: pg_dump fixture thất bại (catalog.categories WHERE nextval('public.thu_chi_doc') > 0)\n"; muốn exit 1 và chứa "read-only transaction"
    --- FAIL: TestDumpFixture_LoiTuPostgres/bảng_không_tồn_tại (0.06s)
        dump_fixture_test.go:224: exit=1 output="pg_dump: error: no matching tables were found for pattern \"catalog.khong_co WHERE true\"\nLỖI: pg_dump fixture thất bại (catalog.khong_co WHERE true)\n"; muốn exit 1 và chứa "relation \"catalog.khong_co\" does not exist"
    --- FAIL: TestDumpFixture_LoiTuPostgres/bảng_không_có_khoá_chính (0.06s)
        dump_fixture_test.go:224: exit=1 output="pg_dump: error: no matching tables were found for pattern \"public.khong_khoa WHERE true\"\nLỖI: pg_dump fixture thất bại (public.khong_khoa WHERE true)\n"; muốn exit 1 và chứa "không có khoá chính"
--- FAIL: TestDumpFixture_DBDev_DieuKienNho (0.68s)
    dump_fixture_test.go:269: dump-fixture exit=1:
        pg_dump: error: cross-database references are not implemented: catalog.categories WHERE id IN (SELECT id FROM catalog.categories ORDER BY id LIMIT 3)
        LỖI: pg_dump fixture thất bại (catalog.categories WHERE id IN (SELECT id FROM catalog.categories ORDER BY id LIMIT 3) catalog.shops WHERE id IN (SELECT id FROM catalog.shops ORDER BY id LIMIT 3) catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1))
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/integration	2.177s
FAIL
````

- [ ] **Step 3: Cài đặt**

`test/golden/golden.go` có năm khối:
- khối 1: import `regexp`;
- khối 2: comment trường `Fixture`;
- khối 3: comment `FixtureSQL`;
- khối 4: comment `docYeuCauChup`;
- khối 5: gọi `kiemFixture` cho từng mục, rồi thêm `mauFixture` và `kiemFixture`.

Trong `test/golden/golden.go`, thay:

````go
	"path/filepath"
````

bằng:

````go
	"path/filepath"
	"regexp"
````

Trong `test/golden/golden.go`, thay:

````go
	Note    string `json:"note" yaml:"note"`
	// Fixture: các bảng route đọc (spec SP1 §10.1). Khác rỗng ⇒
	// capture-golden.sh đã dump data của đúng các bảng này CÙNG LƯỢT chụp,
	// vào fixtures/<id>.sql; golden chỉ so được trên DB trắng + fixture đó
````

bằng:

````go
	Note    string `json:"note" yaml:"note"`
	// Fixture: dữ liệu route đọc (spec SP1 §10.1, §11.6). Mỗi phần tử là
	// "<schema.bảng>" (nguyên bảng) hoặc "<schema.bảng> WHERE <điều kiện>"
	// (chỉ các dòng thoả điều kiện) — luật ở kiemFixture. Khác rỗng ⇒
	// capture-golden.sh đã dump đúng dữ liệu này CÙNG LƯỢT chụp, vào
	// fixtures/<id>.sql; golden chỉ so được trên DB trắng + fixture đó
````

Trong `test/golden/golden.go`, thay:

````go
}

// FixtureSQL đọc fixtures/<id>.sql: data do pg_dump --data-only
// --column-inserts sinh CÙNG LƯỢT chụp golden <id>, nạp được bằng pgx Exec
// (simple protocol, nhiều câu lệnh).
````

bằng:

````go
}

// FixtureSQL đọc fixtures/<id>.sql: data do scripts/dump-fixture.sh sinh
// CÙNG LƯỢT chụp golden <id> (pg_dump --data-only --column-inserts cho bảng
// nguyên, INSERT … json_populate_record cho phần tử WHERE), nạp được bằng pgx
// Exec (simple protocol, nhiều câu lệnh).
````

Trong `test/golden/golden.go`, thay:

````go
// một trường bị bỏ qua im lặng làm mục đó thành "không kèm fixture". File
// không có mục nào cũng là lỗi.
````

bằng:

````go
// một trường bị bỏ qua im lặng làm mục đó thành "không kèm fixture". File
// không có mục nào cũng là lỗi, và phần tử `fixture` sai dạng (kiemFixture)
// cũng vậy.
````

Trong `test/golden/golden.go`, thay:

````go
		return nil, errors.New("không có mục nào")
	}
	return reqs, nil
}
````

bằng:

````go
		return nil, errors.New("không có mục nào")
	}
	for _, r := range reqs {
		if err := kiemFixture(r.Fixture); err != nil {
			return nil, fmt.Errorf("mục %q: %w", r.ID, err)
		}
	}
	return reqs, nil
}

// mauFixture: một phần tử của Request.Fixture — "<schema.bảng>" hoặc
// "<schema.bảng> WHERE <điều kiện>". CÙNG biểu thức với MAU trong
// scripts/dump-fixture.sh.
var mauFixture = regexp.MustCompile(`^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$`)

// kiemFixture kiểm các phần tử fixture của một mục theo đúng luật mà
// scripts/dump-fixture.sh áp khi chụp, để lỗi hiện ngay ở `make test` thay vì
// giữa một lượt chụp golden:
//   - đúng dạng mauFixture, trên một dòng;
//   - điều kiện WHERE không rỗng và không có ";" (mỗi phần tử một SELECT);
//   - mỗi bảng khai một lần (hai lần là trùng dòng, nạp vỡ khoá chính).
func kiemFixture(ds []string) error {
	daKhai := map[string]bool{}
	for _, f := range ds {
		m := mauFixture.FindStringSubmatch(f)
		if m == nil || strings.ContainsAny(f, "\r\n") {
			return fmt.Errorf(`fixture %q sai dạng: muốn "<schema.bảng>" hoặc "<schema.bảng> WHERE <điều kiện>", một dòng`, f)
		}
		bang := m[1] + "." + m[2]
		if daKhai[bang] {
			return fmt.Errorf("fixture: bảng %s khai hơn một lần — gộp điều kiện bằng OR", bang)
		}
		daKhai[bang] = true
		if m[3] == "" {
			continue
		}
		if strings.TrimSpace(m[4]) == "" {
			return fmt.Errorf("fixture %q: điều kiện WHERE rỗng", f)
		}
		if strings.Contains(m[4], ";") {
			return fmt.Errorf("fixture %q: điều kiện không được chứa ';'", f)
		}
	}
	return nil
}
````

`scripts/dump-fixture.sh` được viết lại gần hết, nên thay cả file. Script vẫn là file thực thi (mode `100755` đã có sẵn trong git). Những điểm cần giữ đúng:
- **Kiểm dạng trước khi chạm Postgres**, và không ghi file ra khi có lỗi: kết quả dựng trong file tạm, chỉ chép sang `<file-ra>` khi xong hết.
- **Mục nguyên bảng gom vào đúng MỘT lần `pg_dump`** với các cờ cũ, nên fixture tree chụp lại vẫn giữ đúng từng byte.
- **Mục WHERE** cần hai lần `psql`, cả hai qua `docker exec -e PGOPTIONS='-c default_transaction_read_only=on'`:
  - lần 1 lấy cột khoá chính theo thứ tự trong khoá. `::regclass` báo lỗi khi bảng không có; kết quả rỗng nghĩa là bảng không có khoá chính.
  - lần 2 sinh `ALTER … DISABLE`, các `INSERT` (`ORDER BY` khoá chính) và `ALTER … ENABLE`.

  Tham số đi bằng `psql -v`, SQL đọc từ stdin. `:'sch'` là literal, `:"sch"` là định danh, còn `:dk` và `:pk` chèn nguyên văn.
- `SET search_path = public;` đứng trước khối WHERE đầu tiên. Lý do: phần `pg_dump` đặt `search_path` rỗng cho cả phiên nạp, trong khi cột GENERATED `product_view.search_vector` gọi `catalog.immutable_unaccent`, mà hàm này gọi `unaccent()` không kèm schema.

Thay toàn bộ nội dung `scripts/dump-fixture.sh` bằng:

````bash
#!/usr/bin/env bash
# scripts/dump-fixture.sh <file-ra> <mục>...
#
# Dump DATA (không schema) cho golden kèm fixture (spec SP1 §10.1, §11.6).
# scripts/capture-golden.sh gọi script này ngay TRƯỚC khi chụp mục có
# `fixture`, trong cùng một lượt, để dữ liệu trong fixture là dữ liệu NestJS
# vừa đọc. Chạy riêng được để thử (chỉ đọc):
#   ./scripts/dump-fixture.sh /tmp/thu.sql catalog.categories
#   ./scripts/dump-fixture.sh /tmp/thu.sql "catalog.shops WHERE id = '…'"
#
# Mỗi <mục> có một trong hai dạng:
#   "<schema.bảng>"                    : nguyên bảng, bằng pg_dump (bảng nhỏ).
#   "<schema.bảng> WHERE <điều kiện>"  : chỉ các dòng thoả <điều kiện> (bảng
#     lớn: products 46 MB, product_images 33 MB... không commit nguyên bảng
#     được). <điều kiện> là SQL của mệnh đề WHERE, trên một dòng, không có
#     ";" (mỗi mục đúng một câu SELECT).
# Mỗi bảng chỉ khai một lần trong một lượt: khai hai lần là trùng dòng, nạp
# fixture sẽ vỡ khoá chính. test/golden (docYeuCauChup) kiểm cùng các luật
# này trên requests.yaml, ngay ở `make test`.
#
# CHỈ ĐỌC, trên container ĐANG CHẠY (docker exec). Không khởi động hay dừng
# container nào. Biến môi trường: PG_CONTAINER (mặc định flashsale_postgres),
# PG_USER (root), PG_DB (flashsale).
#
# Dạng nguyên bảng — cờ pg_dump và lý do:
#   --data-only --column-inserts : SQL thuần (INSERT kèm tên cột), pgx Exec
#     được (không cần COPY FROM stdin), và không lệ thuộc thứ tự cột.
#   --disable-triggers : catalog.categories có FK tự tham chiếu (parent_id);
#     dump data-only xếp hàng theo thứ tự vật lý, con có thể đứng trước cha
#     ⇒ nạp lỗi FK. Cờ này bọc INSERT bằng ALTER TABLE ... DISABLE/ENABLE
#     TRIGGER ALL (cần superuser khi nạp — root ở dev và CI đều là superuser).
#     pg_dump vẫn in cảnh báo "circular foreign-key constraints" ra stderr:
#     đó là cảnh báo đã xử lý, script chỉ in stderr khi pg_dump lỗi.
#   --strict-names : mỗi -t phải khớp ít nhất một bảng — gõ sai tên bảng là
#     lỗi, không phải một fixture rỗng.
# Mọi mục nguyên bảng đi chung MỘT lần pg_dump, nên fixture chỉ gồm bảng nhỏ
# giữ đúng từng byte như trước khi có dạng WHERE.
#
# Dạng WHERE — một câu SELECT chỉ đọc sinh ra, cho mỗi dòng:
#   INSERT INTO s.t (<cột>) SELECT <cột> FROM json_populate_record(NULL::s.t, '<row_to_json>');
#   - row_to_json giữ nguyên mili giây của timestamp(3), literal của numeric
#     (2376120.0000) và jsonb; json_populate_record đọc ngược lại đúng kiểu.
#   - <cột> chỉ gồm cột is_generated='NEVER': cột GENERATED ALWAYS (vd
#     product_view.search_vector) không INSERT được, DB trắng tự tính lại.
#   - ORDER BY theo khoá chính: fixture ổn định giữa hai lần chụp. Bảng không
#     có khoá chính là lỗi.
#   - Bọc bằng ALTER TABLE ... DISABLE/ENABLE TRIGGER ALL như --disable-triggers:
#     tập con thường thiếu dòng cha (FK tới shops, categories...).
#   - Mọi phiên psql chạy với default_transaction_read_only=on: <điều kiện> có
#     gọi hàm ghi (nextval...) cũng bị Postgres từ chối.
# Các khối WHERE nối SAU phần pg_dump, theo đúng thứ tự khai, mở đầu bằng
# `SET search_path = public;`: phần pg_dump đặt search_path rỗng cho cả phiên
# nạp, trong khi cột GENERATED của product_view gọi
# catalog.immutable_unaccent → unaccent() không kèm schema (nằm ở public).
#
# Lọc output pg_dump (cùng lý do với awk của scripts/schema-snapshot.sh):
#   \restrict / \unrestrict : meta-command của psql (pg_dump 16.10+), token
#     ngẫu nhiên mỗi lần — pgx không chạy được, và làm fixture đổi byte giữa
#     hai lần chụp dù data không đổi.
#   -- Dumped from/by ... version : bản minor của Postgres, không phải data.
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "dùng: $0 <file-ra> <schema.bảng>|\"<schema.bảng> WHERE <điều kiện>\"..." >&2
  exit 2
fi
OUT=$1
shift

PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}

# Cùng biểu thức với mauFixture trong test/golden/golden.go.
MAU='^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$'

NGUYEN=() # mục nguyên bảng → một lần pg_dump
LOC=()    # mục WHERE, giữ thứ tự khai
declare -A DA_KHAI=()
for muc in "$@"; do
  if [[ $muc == *$'\n'* || $muc == *$'\r'* ]] || ! [[ $muc =~ $MAU ]]; then
    echo "LỖI: mục fixture sai dạng: \"$muc\" (muốn \"<schema.bảng>\" hoặc \"<schema.bảng> WHERE <điều kiện>\", một dòng)" >&2
    exit 2
  fi
  bang="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}"
  dk="${BASH_REMATCH[4]}"
  if [[ -n ${DA_KHAI[$bang]:-} ]]; then
    echo "LỖI: bảng $bang khai hơn một lần — gộp điều kiện bằng OR" >&2
    exit 2
  fi
  DA_KHAI[$bang]=1
  if [[ -z ${BASH_REMATCH[3]} ]]; then
    NGUYEN+=("$bang")
    continue
  fi
  if [[ -z ${dk//[[:space:]]/} ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện WHERE rỗng" >&2
    exit 2
  fi
  if [[ $dk == *';'* ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện không được chứa ';'" >&2
    exit 2
  fi
  LOC+=("$muc")
done

loi=$(mktemp)
tho=$(mktemp)
ra=$(mktemp)
trap 'rm -f "$loi" "$tho" "$ra"' EXIT

if [ "${#NGUYEN[@]}" -gt 0 ]; then
  TFLAGS=()
  for t in "${NGUYEN[@]}"; do TFLAGS+=(-t "$t"); done
  if ! docker exec "$PG_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DB" \
    --data-only --column-inserts --disable-triggers --strict-names "${TFLAGS[@]}" \
    > "$tho" 2> "$loi"; then
    cat "$loi" >&2
    echo "LỖI: pg_dump fixture thất bại (${NGUYEN[*]})" >&2
    exit 1
  fi
  awk '
    /^\\restrict /                    {next}
    /^\\unrestrict /                  {next}
    /^-- Dumped (from database|by pg_dump) version / {next}
    {print}
  ' "$tho" > "$ra"
fi

# psql_doc: psql trong container, không đọc psqlrc, dừng ở lỗi đầu tiên, mọi
# giao dịch chỉ đọc. SQL đọc từ stdin; -v truyền tham số (psql tự quote).
psql_doc() {
  docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' "$PG_CONTAINER" \
    psql -X -q -At -v ON_ERROR_STOP=1 -U "$PG_USER" -d "$PG_DB" "$@"
}

if [ "${#LOC[@]}" -gt 0 ]; then
  printf 'SET search_path = public;\n\n' >> "$ra"
fi
for muc in "${LOC[@]}"; do
  [[ $muc =~ $MAU ]]
  sch=${BASH_REMATCH[1]}
  bang=${BASH_REMATCH[2]}
  dk=${BASH_REMATCH[4]}

  # Cột khoá chính, theo thứ tự trong khoá. ::regclass báo lỗi khi bảng
  # không tồn tại (tương đương --strict-names).
  if ! pk=$(psql_doc -v sch="$sch" -v bang="$bang" <<'SQL'
SELECT coalesce(string_agg(format('_dong.%I', a.attname), ', ' ORDER BY k.ord), '')
FROM pg_catalog.pg_index i
CROSS JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord)
JOIN pg_catalog.pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum
WHERE i.indrelid = format('%I.%I', :'sch', :'bang')::regclass AND i.indisprimary;
SQL
  ); then
    echo "LỖI: fixture \"$muc\": không đọc được khoá chính" >&2
    exit 1
  fi
  if [ -z "$pk" ]; then
    echo "LỖI: fixture \"$muc\": bảng $sch.$bang không có khoá chính — không sắp được dòng" >&2
    exit 1
  fi

  printf -- '--\n-- Lọc: %s\n--\n\n' "$muc" >> "$ra"
  if ! psql_doc -v sch="$sch" -v bang="$bang" -v dk="$dk" -v pk="$pk" >> "$ra" <<'SQL'
SELECT format('ALTER TABLE %I.%I DISABLE TRIGGER ALL;', :'sch', :'bang');
WITH cot AS (
  SELECT string_agg(quote_ident(column_name), ', ' ORDER BY ordinal_position) AS ds
  FROM information_schema.columns
  WHERE table_schema = :'sch' AND table_name = :'bang' AND is_generated = 'NEVER'
)
SELECT format('INSERT INTO %I.%I (%s) SELECT %s FROM json_populate_record(NULL::%I.%I, %L);',
              :'sch', :'bang', cot.ds, cot.ds, :'sch', :'bang', row_to_json(_dong)::text)
FROM :"sch".:"bang" AS _dong, cot
WHERE :dk
ORDER BY :pk;
SELECT format('ALTER TABLE %I.%I ENABLE TRIGGER ALL;', :'sch', :'bang');
SQL
  then
    echo "LỖI: fixture \"$muc\": SELECT sinh INSERT thất bại" >&2
    exit 1
  fi
  printf '\n' >> "$ra"
done

mkdir -p "$(dirname "$OUT")"
cat "$ra" > "$OUT"
echo "fixture $OUT ($(grep -c '^INSERT ' "$OUT") dòng INSERT: $*)"
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/golden/ -short -count=1 -v -run DocYeuCauChup 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- PASS: TestDocYeuCauChup_TruongLaBaoLoi (0.00s)
--- PASS: TestDocYeuCauChup_DocDuTruong (0.00s)
--- PASS: TestDocYeuCauChup_FixtureWhereHopLe (0.00s)
--- PASS: TestDocYeuCauChup_FixtureSaiDangBaoLoi (0.00s)
--- PASS: TestDocYeuCauChup_RongBaoLoi (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/golden	0.003s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./test/integration/ -count=1 -v -run DumpFixture 2>&1 | grep -E '^(--- |    --- |ok|FAIL)|dòng INSERT'`
Expected (thư mục tạm và thời gian khác):

````
--- PASS: TestDumpFixture_TuChoiMucSaiDang (0.02s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/thiếu_schema (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/chữ_hoa_trong_tên_bảng (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/where_viết_thường (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/hai_dấu_cách_trước_WHERE (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/xuống_dòng_trong_điều_kiện (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/điều_kiện_rỗng (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/có_dấu_chấm_phẩy (0.00s)
    --- PASS: TestDumpFixture_TuChoiMucSaiDang/bảng_khai_hai_lần (0.00s)
    dump_fixture_test.go:157: fixture /tmp/TestDumpFixture_LocWhere_NapLaiDungDuLieu4058598799/001/fixture.sql (6 dòng INSERT: catalog.category_closures catalog.categories WHERE slug IN ('con', 'cha') catalog.product_skus WHERE price > 0 catalog.product_view WHERE id = '00000000-0000-7000-8000-000000000201')
--- PASS: TestDumpFixture_LocWhere_NapLaiDungDuLieu (1.68s)
--- PASS: TestDumpFixture_LoiTuPostgres (0.77s)
    --- PASS: TestDumpFixture_LoiTuPostgres/hàm_ghi_trong_điều_kiện (0.11s)
    --- PASS: TestDumpFixture_LoiTuPostgres/bảng_không_tồn_tại (0.05s)
    --- PASS: TestDumpFixture_LoiTuPostgres/bảng_không_có_khoá_chính (0.06s)
    dump_fixture_test.go:271: fixture /tmp/TestDumpFixture_DBDev_DieuKienNho3492965052/001/fixture.sql (9 dòng INSERT: catalog.categories WHERE id IN (SELECT id FROM catalog.categories ORDER BY id LIMIT 3) catalog.shops WHERE id IN (SELECT id FROM catalog.shops ORDER BY id LIMIT 3) catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1))
--- PASS: TestDumpFixture_DBDev_DieuKienNho (0.93s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	3.402s
````

Bộ test này đã được thử đột biến trên script: bỏ `default_transaction_read_only`, bỏ `is_generated = 'NEVER'`, bỏ dòng `ENABLE`, bỏ dòng `DISABLE`, bỏ `SET search_path`, bỏ `ORDER BY :pk`, bỏ kiểm `;`, bỏ kiểm bảng trùng. Cả 8 đột biến đều làm test đỏ.

- [ ] **Step 5: Tài liệu `capture-golden.sh`, `requests.yaml`; CI**

`capture-golden.sh` không đổi hành vi. `subprocess.run([... , *r['fixture']])` vốn đã đưa mỗi phần tử thành một tham số, kể cả khi phần tử có dấu cách. Chỉ comment đổi.

Trong `scripts/capture-golden.sh`, thay:

````bash
#
# Golden kèm fixture (spec SP1 §10.1): mục có `fixture: [<bảng>...]` được
# dump data bằng scripts/dump-fixture.sh (docker exec pg_dump, CHỈ ĐỌC, trên
````

bằng:

````bash
#
# Golden kèm fixture (spec SP1 §10.1, §11.6): mục có `fixture: [...]` (mỗi
# phần tử "<schema.bảng>" hoặc "<schema.bảng> WHERE <điều kiện>") được dump
# data bằng scripts/dump-fixture.sh (docker exec pg_dump / psql, CHỈ ĐỌC, trên
````

Trong `scripts/capture-golden.sh`, thay:

````bash
def dump_fixture(r):
    """Mục có `fixture`: dump data các bảng đó NGAY TRƯỚC khi chụp, cùng
    lượt (spec SP1 §10.1). Lỗi dump thì dừng — golden mà không có fixture
    khớp là golden không replay được."""
````

bằng:

````bash
def dump_fixture(r):
    """Mục có `fixture`: dump data NGAY TRƯỚC khi chụp, cùng lượt (spec SP1
    §10.1, §11.6). Mỗi phần tử (kể cả dạng "<schema.bảng> WHERE <điều kiện>",
    có dấu cách) đi thành MỘT tham số của dump-fixture.sh. Lỗi dump thì dừng —
    golden mà không có fixture khớp là golden không replay được."""
````

Trong `test/golden/requests.yaml`, thay:

````yaml
#   note:    ghi chú giải thích tại sao mục này tồn tại / kỳ vọng gì.
#   fixture: danh sách bảng (schema.bảng) mà route đọc (spec SP1 §10.1).
#            capture-golden.sh dump data các bảng đó CÙNG LƯỢT chụp vào
#            test/golden/fixtures/<id>.sql (scripts/dump-fixture.sh);
#            cmd/api/golden_fixture_test.go replay golden trên DB trắng +
#            fixture đó, và đỏ nếu mục khai fixture mà chưa có golden.
````

bằng:

````yaml
#   note:    ghi chú giải thích tại sao mục này tồn tại / kỳ vọng gì.
#   fixture: dữ liệu mà route đọc (spec SP1 §10.1, §11.6). Mỗi phần tử là
#            "<schema.bảng>" (nguyên bảng, cho bảng nhỏ) hoặc
#            "<schema.bảng> WHERE <điều kiện>" (chỉ các dòng thoả điều kiện,
#            cho bảng lớn; một dòng, không có ";", nên viết trong nháy kép).
#            Mỗi bảng một lần; kèm đủ bảng phụ route đọc tới (vd images cần
#            cả dòng catalog.products). capture-golden.sh dump dữ liệu đó
#            CÙNG LƯỢT chụp vào test/golden/fixtures/<id>.sql
#            (scripts/dump-fixture.sh); cmd/api/golden_fixture_test.go replay
#            golden trên DB trắng + fixture đó, và đỏ nếu mục khai fixture mà
#            chưa có golden. Phần tử sai dạng làm `make test` đỏ.
````

Job `integration` của CI chạy `test/integration/dump_fixture_test.go`, mà script cần tên container Postgres. Trên CI đó là service `postgres`, nên lấy id của service này. Chính job đó đã `docker exec` vào service ở bước nạp `db/schema.sql`.

Trong `.github/workflows/ci.yml`, thay:

````yaml
          SHADOW_MIRROR_SECRET: ci-shadow-mirror-secret-not-a-real-one-0123456789
````

bằng:

````yaml
          SHADOW_MIRROR_SECRET: ci-shadow-mirror-secret-not-a-real-one-0123456789
          # test/integration/dump_fixture_test.go chạy scripts/dump-fixture.sh
          # thật: script `docker exec` vào container Postgres (mặc định
          # flashsale_postgres, tên ở dev). Trên CI đó là service `postgres`.
          PG_CONTAINER: ${{ job.services.postgres.id }}
````

- [ ] **Step 6: Thử trên DB dev (chỉ đọc)**

Seed của Task 11 đã chạy trên DB dev, nên shop `…104` có sẵn. Mọi lệnh dưới đây chỉ đọc.

Run: `./scripts/dump-fixture.sh /tmp/thu-where.sql "catalog.shops WHERE id = '5b1b0000-0000-7000-8000-000000000104'" "catalog.products WHERE id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1)"; grep 'INSERT INTO catalog.shops' /tmp/thu-where.sql`
Expected:

````
fixture /tmp/thu-where.sql (2 dòng INSERT: catalog.shops WHERE id = '5b1b0000-0000-7000-8000-000000000104' catalog.products WHERE id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1))
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) SELECT id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at FROM json_populate_record(NULL::catalog.shops, '{"id":"5b1b0000-0000-7000-8000-000000000104","owner_id":"5b1b0000-0000-7000-8000-000000000001","name":"Seed 1b Có Logo Store","description":null,"logo_url":"https://picsum.photos/seed/5b1b-shop-104/200/200","status":1,"deleted":0,"created_at":"2026-09-19T09:00:00.104","updated_at":"2026-09-19T09:00:00.104"}');
````

File mở đầu bằng `SET search_path = public;`, rồi hai khối `-- Lọc: …`, mỗi khối có `ALTER TABLE … DISABLE TRIGGER ALL;`, `INSERT` và `ALTER TABLE … ENABLE TRIGGER ALL;`. Dòng `INSERT` của shop ở trên đến từ seed Task 11; nếu seed dùng tên hay URL khác thì giá trị khác theo.

Dạng nguyên bảng không đổi định dạng. Run: `./scripts/dump-fixture.sh /tmp/thu-tree.sql catalog.categories && diff test/golden/fixtures/categories-tree.sql /tmp/thu-tree.sql | cut -c1-60`
Expected: diff chỉ có 6 dòng `> INSERT INTO catalog.categories …`. Đó là 6 category seed `5b1b…0401`–`0406` do Task 11 thêm vào DB dev sau khi golden tree được chụp:

````
fixture /tmp/thu-tree.sql (24 dòng INSERT: catalog.categories)
43a44,49
> INSERT INTO catalog.categories (id, name, slug, icon_url, l
> INSERT INTO catalog.categories (id, name, slug, icon_url, l
> INSERT INTO catalog.categories (id, name, slug, icon_url, l
> INSERT INTO catalog.categories (id, name, slug, icon_url, l
> INSERT INTO catalog.categories (id, name, slug, icon_url, l
> INSERT INTO catalog.categories (id, name, slug, icon_url, l
````

Run: `./scripts/dump-fixture.sh /tmp/x.sql "catalog.khong_co WHERE true"; echo "exit=$?"`
Expected:

````
ERROR:  relation "catalog.khong_co" does not exist
LỖI: fixture "catalog.khong_co WHERE true": không đọc được khoá chính
exit=1
````

- [ ] **Step 7: Cổng + commit**

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add test/golden/golden.go test/golden/golden_test.go test/golden/requests.yaml \
  test/integration/dump_fixture_test.go scripts/dump-fixture.sh scripts/capture-golden.sh .github/workflows/ci.yml
git commit -F - <<'EOF'
feat(golden): fixture lọc WHERE — dump-fixture.sh sinh INSERT từ SELECT chỉ đọc

Task 10 (spec SP1 §11.6):
- Phần tử fixture "<schema.bảng> WHERE <điều kiện>": dump-fixture.sh sinh
  INSERT … SELECT <cột> FROM json_populate_record(NULL::<bảng>, '<row_to_json>')
  từ một SELECT chỉ đọc (psql default_transaction_read_only=on), bỏ cột
  GENERATED (is_generated='NEVER'), ORDER BY khoá chính, bọc
  ALTER TABLE … DISABLE/ENABLE TRIGGER ALL. Dạng nguyên bảng vẫn đi một lần
  pg_dump như cũ, giữ đúng byte; khối WHERE nối sau, mở đầu bằng
  SET search_path = public (cột GENERATED của product_view cần unaccent).
- Mục sai dạng (tên bảng, where thường, xuống dòng, điều kiện rỗng, ";", bảng
  khai hai lần) bị từ chối trước khi chạm Postgres (exit 2); test/golden
  (docYeuCauChup → kiemFixture) kiểm cùng luật trên requests.yaml ở make test.
- test/integration/dump_fixture_test.go chạy script thật: DB tổng hợp đủ ca
  khó (con trước cha theo khoá chính, nháy/gạch ngược, numeric, jsonb, mảng
  uuid, cột GENERATED, trộn nguyên bảng + WHERE), DB dev với điều kiện nhỏ
  (chỉ đọc), nạp vào DB trắng rồi so từng dòng; hàm ghi trong điều kiện, bảng
  không có, bảng không khoá chính đều là lỗi.
- CI đặt PG_CONTAINER = id service postgres cho make test-int.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` không có `FAIL`, và có dòng `ok  	github.com/ddevtk/flash-sale-golang/test/golden` cùng `ok  	github.com/ddevtk/flash-sale-golang/test/integration`. `make test-int` exit 0; các `TestDumpFixture_*` đều PASS; `--- SKIP` chỉ còn `TestAuthn_TokenNestJS_GoVerifyDuoc`. `TestGoldenFixture_ReplayRouterThat` vẫn xanh trên 6 golden tree, vì fixture tree đã commit không đổi.

---

### Task 11: Seed dữ liệu biên — `scripts/seed-sp1b.sql` + `scripts/seed-sp1b-clean.sql`

DB dev hiện không có ca biên nào mà 4 route của 1b.1 phân nhánh theo, nên nếu không seed thì phiên shadow ra "0 diff" mà không đi qua nhánh biên nào (spec §11.1, S17; KS1b mảng shops, images, đăng nhập/seed §3.3–3.4). Task này viết một script SQL **chỉ thêm dòng, idempotent**, với id cố định, cùng script dọn theo tiền tố. Script được khoá bằng integration test trên DB trắng, rồi **chạy trên DB dev** (chủ dự án đã duyệt, S17).

**Files:**
- Create: `scripts/seed-sp1b.sql`
- Create: `scripts/seed-sp1b-clean.sql`
- Create: `test/integration/seed_sp1b_test.go`
- Ghi DB dev (không commit): chạy `scripts/seed-sp1b.sql` hai lần. **Không** chạy clean trên dev.

**Interfaces:**
- Consumes: `testdb.TaoDatabaseCoSchema(t testing.TB) *testdb.DB` (`test/testdb`, có `.Conn *pgx.Conn`); `db/schema.sql`; container `flashsale_postgres` đang chạy; NestJS `:8100` đang chạy (chỉ cho bước probe GET chỉ đọc).
- Produces (Task 12–16 dùng đúng các id này; tiền tố `5b1b0000-0000-7000-8000-`, cột trái là 12 hex cuối):

  | Id | Đối tượng | Hệ quả ở route (probe Nest thật, Step 8) |
  |---|---|---|
  | `000000000001` | user `seed-sp1b-seller@flashsale.test`, role `SELLER`, owner shop 104 | password không phải hash bcrypt nên không đăng nhập được |
  | `000000000002`…`000000000004` | user `seed-sp1b-seller-101/102/103@flashsale.test`, owner shop 101/102/103 | như trên |
  | `000000000101` | shop `status=0` | `/shops/{id}` 404 `Shop không tồn tại hoặc đã ngừng hoạt động` |
  | `000000000102` | shop `status=-1` | 404, cùng thông điệp |
  | `000000000103` | shop `status=1`, `deleted=1` | 200 kèm `"deleted":1` |
  | `000000000104` | shop `status=1`, `description` NULL, `logo_url` khác NULL | 200 kèm `"description":null` |
  | `000000000201` | product `deleted=1` (`deleted_at` khác NULL), có ảnh `000000002011` | `/images` 404 `Không tìm thấy sản phẩm` |
  | `000000000202` | product `status=0`, có ảnh `000000002021` | `/images` 200, một phần tử |
  | `000000000203` | product không ảnh; có SKU 301, 302 | `/images` 200 `[]` |
  | `000000000204` | product có 2 ảnh trùng `(position=0, created_at)`: `000000002041` (main), `000000002042` (`alt` NULL); không SKU | `/images` 200, hai phần tử |
  | `000000000301` | SKU `status=0` của 203, có inventory `000000003011` | (1b.2) |
  | `000000000302` | SKU `status=1` của 203, **không** có inventory | (1b.2) |
  | `000000000401` | category gốc có `icon_url`, `position=3` | |
  | `000000000402` | category `is_active=false`, con của 401 | breadcrumb 2 phần tử |
  | `000000000403`→`000000000406` | chuỗi sâu 4 tầng (level 0→3), gốc 403 `position=4` | breadcrumb 406: 4 phần tử; descendants 403: depth 1, 2, 3 |

  Mọi product thuộc shop 104 và category 401. Mỗi category có đủ dòng `category_closures` (13 dòng). Thời gian cố định: `created_at` có mili giây bằng mã đối tượng (shop 101 → `09:00:00.101`), ảnh 2041/2042 cùng `2026-09-19 09:00:00.204`.
- Lệnh:
  - seed: `docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b.sql`
  - dọn (chỉ khi chủ dự án yêu cầu): cùng lệnh với `scripts/seed-sp1b-clean.sql`.

**Quyết định trong task (đã chạy thật):**
- **Bốn user owner, không phải một.** `catalog.shops` có unique `shops_owner_id_key`, nên một user không sở hữu được 4 shop. User `…0001` của hợp đồng sở hữu shop 104 (shop có sản phẩm); thêm `…0002`–`…0004` cho shop 101–103.
- **Password vô hiệu** là chuỗi `!seed-sp1b-khong-dang-nhap`, không có dạng bcrypt. Đã thử `bcrypt.compare('<mật khẩu seed>', '!seed-sp1b-khong-dang-nhap')` bằng `bcrypt@6.0.0` trong repo Nest: kết quả `false`, không ném lỗi. Seed **không** gọi login để kiểm, vì login thất bại cũng ghi `platform.audit_logs`.
- **Ảnh thêm cho 201 và 202** (`…2011`, `…2021`). Nhờ vậy images của 201 ra 404 vì `deleted` chứ không vì danh sách rỗng, còn 202 (status=0) ra 200 có phần tử. `…2042` có `alt` NULL để phủ `alt|null`.
- **SKU đặt ở 203**, để 204 là sản phẩm không SKU. Ở 1b.2, detail của 203 và 204 sẽ đi qua hai nhánh khác nhau của `product_view`.
- **Clean xoá kèm `catalog.product_view`** theo tiền tố, vì `_rebuild-all` ở 1b.2 sẽ dựng dòng cho sản phẩm seed, và bảng này không có khoá ngoại nên không bị cascade. Clean chỉ xoá dòng mà **chính id** mang tiền tố (với closure là `descendant_id`). Nếu dòng ngoài seed trỏ vào dòng seed bằng FK RESTRICT, DELETE lỗi và cả transaction huỷ, không âm thầm xoá.
- Script là SQL thuần (không `\set`, không meta-command) bọc trong `BEGIN … COMMIT`, nên pgx `Exec` không tham số (simple protocol) chạy được nguyên file, giống `psql -v ON_ERROR_STOP=1`.
- `DELETE` một lần cả cha lẫn con của `catalog.categories` (FK tự tham chiếu `ON DELETE RESTRICT`) chạy được, đã kiểm trong test clean.

- [ ] **Step 1: Viết test đỏ**

Test chạy trên database trắng riêng (hậu tố ngẫu nhiên, tự DROP khi xong) nên không đụng DB dev. Nó so **từng dòng** theo bảng id, vì các task route trỏ thẳng vào id. Tạo `test/integration/seed_sp1b_test.go`:

````go
package integration

// Seed dữ liệu biên của lát 1b (spec SP1 §11.1, S17): scripts/seed-sp1b.sql
// và scripts/seed-sp1b-clean.sql chạy trên database TRẮNG dựng từ
// db/schema.sql (test/testdb). Script là SQL thuần (không meta-command của
// psql), nên pgx Exec không tham số chạy được nguyên file bằng simple
// protocol, dừng ở lỗi đầu tiên như `psql -v ON_ERROR_STOP=1`.
//
// Bảng id là HỢP ĐỒNG của các task route (breadcrumb, shops/:id, images,
// descendants): golden, fixture WHERE và trafficgen trỏ thẳng vào các id
// này, nên test so từng dòng thay vì chỉ đếm.

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const (
	seedSP1BPath      = "../../scripts/seed-sp1b.sql"
	seedSP1BCleanPath = "../../scripts/seed-sp1b-clean.sql"
	// Mọi id seed có dạng 5b1b0000-0000-7000-8000-<12 hex>: version 7 và
	// variant 8 nên qua cả IsUUID('all') của lát 1c.
	tienToSeedSP1B = "5b1b0000-0000-7000-8000-"
)

func docScriptSeed(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("đọc %s: %v", path, err)
	}
	return string(raw)
}

func chayScriptSeed(t *testing.T, conn *pgx.Conn, path string) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), docScriptSeed(t, path)); err != nil {
		t.Fatalf("chạy %s: %v", path, err)
	}
}

// cacDong chạy một SELECT trả MỘT cột text và gom các dòng theo thứ tự PG trả.
func cacDong(t *testing.T, conn *pgx.Conn, q string, args ...any) []string {
	t.Helper()
	rows, err := conn.Query(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("đọc %q: %v", q, err)
	}
	return out
}

func soDong(t *testing.T, ten string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", ten, got, want)
	}
}

// bangSeed: bảng mà seed ghi, kèm cột mang tiền tố id. category_closures
// không có cột id: mọi dòng của nó thuộc một category seed qua descendant_id.
var bangSeed = []struct{ bang, cot string }{
	{"iam.users", "id"},
	{"catalog.shops", "id"},
	{"catalog.categories", "id"},
	{"catalog.category_closures", "descendant_id"},
	{"catalog.products", "id"},
	{"catalog.product_images", "id"},
	{"catalog.product_skus", "id"},
	{"catalog.inventories", "id"},
}

// demSeed trả "<bảng>=<số dòng seed>/<tổng số dòng>" cho mọi bảng seed.
func demSeed(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	var out []string
	for _, b := range bangSeed {
		out = append(out, cacDong(t, conn,
			`SELECT $1 || '=' || count(*) FILTER (WHERE `+b.cot+`::text LIKE $2 || '%') || '/' || count(*) FROM `+b.bang,
			b.bang, tienToSeedSP1B)...)
	}
	return out
}

var demSauSeed = []string{
	"iam.users=4/4",
	"catalog.shops=4/4",
	"catalog.categories=6/6",
	"catalog.category_closures=13/13",
	"catalog.products=4/4",
	"catalog.product_images=4/4",
	"catalog.product_skus=2/2",
	"catalog.inventories=1/1",
}

// Chạy seed HAI lần trên DB trắng: lần 2 không lỗi, không thêm dòng, và không
// sửa dòng đã có (ON CONFLICT DO NOTHING, spec §11.1 "chỉ thêm dòng"). Rồi
// kiểm từng ca biên trong bảng id của hợp đồng 1b.1.
func TestSeedSP1B_ChayHaiLan_DuCaBien(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()

	chayScriptSeed(t, conn, seedSP1BPath)
	// Tổng = số dòng seed: DB trắng, nên seed không ghi dòng nào ngoài tiền tố.
	soDong(t, "đếm sau lần 1", demSeed(t, conn), demSauSeed)

	// Dòng seed bị ai đó sửa (vd qua API Nest) thì lần chạy sau KHÔNG ghi đè.
	if _, err := conn.Exec(ctx, `UPDATE catalog.shops SET name = 'sửa tay' WHERE id = $1::uuid`,
		tienToSeedSP1B+"000000000104"); err != nil {
		t.Fatalf("sửa tay shop 104: %v", err)
	}
	chayScriptSeed(t, conn, seedSP1BPath)
	soDong(t, "đếm sau lần 2", demSeed(t, conn), demSauSeed)
	soDong(t, "tên shop 104 sau lần 2",
		cacDong(t, conn, `SELECT name FROM catalog.shops WHERE id = $1::uuid`, tienToSeedSP1B+"000000000104"),
		[]string{"sửa tay"})

	// Mỗi shop một owner riêng (unique shops_owner_id_key). Không user nào
	// đăng nhập được: password không phải hash bcrypt, nên bcrypt.compare của
	// Nest luôn trả false.
	soDong(t, "users", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || email || '|' || role || '|' || status || '|' || deleted
		       || '|' || (password LIKE '$2%')
		FROM iam.users WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000001|seed-sp1b-seller@flashsale.test|SELLER|1|0|false",
			"000000000002|seed-sp1b-seller-101@flashsale.test|SELLER|1|0|false",
			"000000000003|seed-sp1b-seller-102@flashsale.test|SELLER|1|0|false",
			"000000000004|seed-sp1b-seller-103@flashsale.test|SELLER|1|0|false",
		})

	// id|owner|status|deleted|description NULL?|logo_url NULL?
	soDong(t, "shops", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(owner_id::text, 12) || '|' || status || '|' || deleted
		       || '|' || (description IS NULL) || '|' || (logo_url IS NULL)
		FROM catalog.shops WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000101|000000000002|0|0|false|true",
			"000000000102|000000000003|-1|0|false|true",
			"000000000103|000000000004|1|1|false|true",
			"000000000104|000000000001|1|0|true|false",
		})

	// id|parent|level|position|is_active|icon_url NULL?
	soDong(t, "categories", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || coalesce(right(parent_id::text, 12), '-') || '|' || level
		       || '|' || "position" || '|' || is_active || '|' || (icon_url IS NULL)
		FROM catalog.categories WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000401|-|0|3|true|false",
			"000000000402|000000000401|1|0|false|true",
			"000000000403|-|0|4|true|true",
			"000000000404|000000000403|1|0|true|true",
			"000000000405|000000000404|2|0|true|true",
			"000000000406|000000000405|3|0|true|true",
		})

	// Đủ closure: self depth 0 và mọi tổ tiên (nhánh 403→406 sâu 4 tầng).
	soDong(t, "category_closures", cacDong(t, conn, `
		SELECT right(ancestor_id::text, 12) || '>' || right(descendant_id::text, 12) || '=' || depth
		FROM catalog.category_closures WHERE descendant_id::text LIKE $1 || '%'
		ORDER BY descendant_id, depth`, tienToSeedSP1B),
		[]string{
			"000000000401>000000000401=0",
			"000000000402>000000000402=0",
			"000000000401>000000000402=1",
			"000000000403>000000000403=0",
			"000000000404>000000000404=0",
			"000000000403>000000000404=1",
			"000000000405>000000000405=0",
			"000000000404>000000000405=1",
			"000000000403>000000000405=2",
			"000000000406>000000000406=0",
			"000000000405>000000000406=1",
			"000000000404>000000000406=2",
			"000000000403>000000000406=3",
		})

	// id|shop|category|status|deleted|deleted_at NULL?|slug theo generateProductSlug
	// (đuôi = 12 hex cuối của id).
	soDong(t, "products", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(shop_id::text, 12) || '|' || right(category_id::text, 12)
		       || '|' || status || '|' || deleted || '|' || (deleted_at IS NULL)
		       || '|' || (slug LIKE '%-' || right(id::text, 12))
		FROM catalog.products WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000000201|000000000104|000000000401|1|1|false|true",
			"000000000202|000000000104|000000000401|0|0|true|true",
			"000000000203|000000000104|000000000401|1|0|true|true",
			"000000000204|000000000104|000000000401|1|0|true|true",
		})

	// id|product|position|is_main|alt NULL?. 203 không ảnh. 201 (đã xoá) và
	// 202 (status=0) CÓ ảnh: images của 201 ra 404 vì deleted chứ không vì
	// rỗng, của 202 ra 200 có phần tử.
	soDong(t, "product_images", cacDong(t, conn, `
		SELECT right(id::text, 12) || '|' || right(product_id::text, 12) || '|' || "position"
		       || '|' || is_main || '|' || (alt IS NULL)
		FROM catalog.product_images WHERE id::text LIKE $1 || '%' ORDER BY id`, tienToSeedSP1B),
		[]string{
			"000000002011|000000000201|0|true|false",
			"000000002021|000000000202|0|true|false",
			"000000002041|000000000204|0|true|false",
			"000000002042|000000000204|0|false|true",
		})
	// Hai ảnh của 204 trùng đúng (position, created_at): số ảnh|số cặp khác nhau.
	soDong(t, "ảnh 204 trùng (position, created_at)", cacDong(t, conn, `
		SELECT count(*) || '|' || count(DISTINCT ("position", created_at))
		FROM catalog.product_images WHERE product_id = $1::uuid`, tienToSeedSP1B+"000000000204"),
		[]string{"2|1"})

	// id|product|status|có inventory?
	soDong(t, "product_skus", cacDong(t, conn, `
		SELECT right(s.id::text, 12) || '|' || right(s.product_id::text, 12) || '|' || s.status
		       || '|' || EXISTS (SELECT 1 FROM catalog.inventories i WHERE i.sku_id = s.id)
		FROM catalog.product_skus s WHERE s.id::text LIKE $1 || '%' ORDER BY s.id`, tienToSeedSP1B),
		[]string{
			"000000000301|000000000203|0|true",
			"000000000302|000000000203|1|false",
		})
}

// Clean xoá hết dòng seed (kể cả product_view mà rebuild-all của Nest ở lát
// 1b.2 sẽ dựng cho sản phẩm seed), KHÔNG đụng dòng ngoài tiền tố, chạy lại
// được, và seed lại được sau khi clean.
func TestSeedSP1B_Clean_XoaDungTienTo(t *testing.T) {
	conn := testdb.TaoDatabaseCoSchema(t).Conn
	ctx := context.Background()

	chayScriptSeed(t, conn, seedSP1BPath)
	// Dữ liệu "thật" ngoài tiền tố: một category gốc kèm closure, và một dòng
	// product_view cho sản phẩm seed như rebuild-all sẽ tạo.
	if _, err := conn.Exec(ctx, `
		INSERT INTO catalog.categories (id, name, slug, level, "position", updated_at)
		VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', 'Điện tử', 'dien-tu', 0, 0, '2026-06-08 15:43:43.445');
		INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
		VALUES ('019ea7e7-70d7-77b2-9815-aee09d13ccde', '019ea7e7-70d7-77b2-9815-aee09d13ccde', 0);
		INSERT INTO catalog.product_view (id, name, status, shop_id, shop_name, created_at, updated_at)
		VALUES ('5b1b0000-0000-7000-8000-000000000204', 'x', 1, '5b1b0000-0000-7000-8000-000000000104', 'x',
		        '2026-09-19 09:00:00', '2026-09-19 09:00:00')`); err != nil {
		t.Fatalf("thêm dữ liệu ngoài seed: %v", err)
	}

	chayScriptSeed(t, conn, seedSP1BCleanPath)
	sach := []string{
		"iam.users=0/0",
		"catalog.shops=0/0",
		"catalog.categories=0/1",
		"catalog.category_closures=0/1",
		"catalog.products=0/0",
		"catalog.product_images=0/0",
		"catalog.product_skus=0/0",
		"catalog.inventories=0/0",
	}
	soDong(t, "đếm sau clean", demSeed(t, conn), sach)
	soDong(t, "product_view sau clean",
		cacDong(t, conn, `SELECT count(*)::text FROM catalog.product_view`), []string{"0"})

	// Clean lần 2 trên DB đã sạch: không lỗi, không đổi gì.
	chayScriptSeed(t, conn, seedSP1BCleanPath)
	soDong(t, "đếm sau clean lần 2", demSeed(t, conn), sach)

	// Seed lại sau clean: đủ dòng như lần đầu (cộng category ngoài seed).
	chayScriptSeed(t, conn, seedSP1BPath)
	soDong(t, "đếm khi seed lại", demSeed(t, conn), []string{
		"iam.users=4/4",
		"catalog.shops=4/4",
		"catalog.categories=6/7",
		"catalog.category_closures=13/14",
		"catalog.products=4/4",
		"catalog.product_images=4/4",
		"catalog.product_skus=2/2",
		"catalog.inventories=1/1",
	})
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

```bash
set -a && . /home/ddevtk/code/flash-sale-golang/.env && set +a
env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestSeedSP1B -count=1 -v
```

Expected: FAIL, vì chưa có script:

````
=== RUN   TestSeedSP1B_ChayHaiLan_DuCaBien
    seed_sp1b_test.go:112: đọc ../../scripts/seed-sp1b.sql: open ../../scripts/seed-sp1b.sql: no such file or directory
--- FAIL: TestSeedSP1B_ChayHaiLan_DuCaBien (0.66s)
=== RUN   TestSeedSP1B_Clean_XoaDungTienTo
    seed_sp1b_test.go:239: đọc ../../scripts/seed-sp1b.sql: open ../../scripts/seed-sp1b.sql: no such file or directory
--- FAIL: TestSeedSP1B_Clean_XoaDungTienTo (0.58s)
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/integration	1.244s
FAIL
````

- [ ] **Step 3: Cài đặt**

(a) Tạo `scripts/seed-sp1b.sql`:

````sql
-- scripts/seed-sp1b.sql — dữ liệu biên cho lát 1b (spec SP1 §11.1, S17).
--
-- DB dev (chủ dự án đã duyệt, S17):
--   docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b.sql
-- Dọn: scripts/seed-sp1b-clean.sql.
--
-- Luật:
--   - CHỈ THÊM dòng, idempotent: mọi INSERT có ON CONFLICT DO NOTHING (không
--     target, nên cả trùng khoá chính lẫn trùng unique như email, slug, sku).
--     Chạy lại không thêm và không sửa dòng nào, kể cả dòng seed đã bị sửa tay.
--   - Mọi id có dạng 5b1b0000-0000-7000-8000-<12 hex> (version 7, variant 8,
--     qua cả IsUUID('all') của lát 1c). Bảng id là hợp đồng của các task route:
--     golden, fixture WHERE và trafficgen trỏ thẳng vào các id này.
--   - SQL thuần, không meta-command của psql: test nạp nguyên file bằng pgx
--     (test/integration/seed_sp1b_test.go).
--   - Thời gian cố định, mili giây = mã đối tượng (shop 101 → .101), để
--     golden chụp lại vẫn ra cùng byte và thấy rõ định dạng mili giây.
--
-- Không dựng product_view: lát 1b.2 rebuild qua Nest (`_rebuild-all`).

BEGIN;

-- ── iam.users ─────────────────────────────────────────────────────────────
-- Mỗi shop một owner (unique shops_owner_id_key). Role SELLER như luồng
-- duyệt seller-application của Nest. Password KHÔNG phải hash bcrypt:
-- bcrypt.compare của Nest trả false, nên không ai đăng nhập được.
INSERT INTO iam.users (id, email, password, name, role, status, deleted, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000001', 'seed-sp1b-seller@flashsale.test',     '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller',     'SELLER', 1, 0, '2026-09-19 09:00:00.001', '2026-09-19 09:00:00.001'),
  ('5b1b0000-0000-7000-8000-000000000002', 'seed-sp1b-seller-101@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller 101', 'SELLER', 1, 0, '2026-09-19 09:00:00.002', '2026-09-19 09:00:00.002'),
  ('5b1b0000-0000-7000-8000-000000000003', 'seed-sp1b-seller-102@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller 102', 'SELLER', 1, 0, '2026-09-19 09:00:00.003', '2026-09-19 09:00:00.003'),
  ('5b1b0000-0000-7000-8000-000000000004', 'seed-sp1b-seller-103@flashsale.test', '!seed-sp1b-khong-dang-nhap', 'Seed 1b Seller 103', 'SELLER', 1, 0, '2026-09-19 09:00:00.004', '2026-09-19 09:00:00.004')
ON CONFLICT DO NOTHING;

-- ── catalog.shops ─────────────────────────────────────────────────────────
-- GET /shops/{id} lọc status=1 và KHÔNG lọc deleted: 101, 102 → 404;
-- 103 → 200 kèm deleted=1; 104 → 200 kèm description null, logoUrl khác null.
INSERT INTO catalog.shops (id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000101', '5b1b0000-0000-7000-8000-000000000002', 'Seed 1b Tạm Ngưng Store', 'Shop seed lát 1b: status=0.',  NULL, 0,  0, '2026-09-19 09:00:00.101', '2026-09-19 09:00:00.101'),
  ('5b1b0000-0000-7000-8000-000000000102', '5b1b0000-0000-7000-8000-000000000003', 'Seed 1b Bị Khoá Store',   'Shop seed lát 1b: status=-1.', NULL, -1, 0, '2026-09-19 09:00:00.102', '2026-09-19 09:00:00.102'),
  ('5b1b0000-0000-7000-8000-000000000103', '5b1b0000-0000-7000-8000-000000000004', 'Seed 1b Đã Xoá Store',    'Shop seed lát 1b: deleted=1.', NULL, 1,  1, '2026-09-19 09:00:00.103', '2026-09-19 09:00:00.103'),
  ('5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000001', 'Seed 1b Có Logo Store',   NULL, 'https://picsum.photos/seed/5b1b-shop-104/200/200', 1, 0, '2026-09-19 09:00:00.104', '2026-09-19 09:00:00.104')
ON CONFLICT DO NOTHING;

-- ── catalog.categories ────────────────────────────────────────────────────
-- Cha trước con (FK parent_id). Gốc lấy position 3, 4: cây seed Nest dùng
-- 0..2 ở level 0, nên thứ tự cây không có tie mới.
--   401 gốc có icon_url; 402 con của 401, is_active=false;
--   403 → 404 → 405 → 406: nhánh sâu 4 tầng (dev hiện sâu tối đa 3).
INSERT INTO catalog.categories (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000401', 'Seed 1b Có icon',    'seed-1b-co-icon',    'https://picsum.photos/seed/5b1b-cat-401/64/64', 0, 3, NULL,                                   true,  '2026-09-19 09:00:00.401', '2026-09-19 09:00:00.401'),
  ('5b1b0000-0000-7000-8000-000000000402', 'Seed 1b Đã tắt',     'seed-1b-da-tat',     NULL,                                            1, 0, '5b1b0000-0000-7000-8000-000000000401', false, '2026-09-19 09:00:00.402', '2026-09-19 09:00:00.402'),
  ('5b1b0000-0000-7000-8000-000000000403', 'Seed 1b Sâu tầng 1', 'seed-1b-sau-tang-1', NULL,                                            0, 4, NULL,                                   true,  '2026-09-19 09:00:00.403', '2026-09-19 09:00:00.403'),
  ('5b1b0000-0000-7000-8000-000000000404', 'Seed 1b Sâu tầng 2', 'seed-1b-sau-tang-2', NULL,                                            1, 0, '5b1b0000-0000-7000-8000-000000000403', true,  '2026-09-19 09:00:00.404', '2026-09-19 09:00:00.404'),
  ('5b1b0000-0000-7000-8000-000000000405', 'Seed 1b Sâu tầng 3', 'seed-1b-sau-tang-3', NULL,                                            2, 0, '5b1b0000-0000-7000-8000-000000000404', true,  '2026-09-19 09:00:00.405', '2026-09-19 09:00:00.405'),
  ('5b1b0000-0000-7000-8000-000000000406', 'Seed 1b Sâu tầng 4', 'seed-1b-sau-tang-4', NULL,                                            3, 0, '5b1b0000-0000-7000-8000-000000000405', true,  '2026-09-19 09:00:00.406', '2026-09-19 09:00:00.406')
ON CONFLICT DO NOTHING;

-- ── catalog.category_closures ─────────────────────────────────────────────
-- Đủ dòng như insertNode của seed Nest: self depth 0, rồi mọi tổ tiên depth+1.
INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth) VALUES
  ('5b1b0000-0000-7000-8000-000000000401', '5b1b0000-0000-7000-8000-000000000401', 0),
  ('5b1b0000-0000-7000-8000-000000000402', '5b1b0000-0000-7000-8000-000000000402', 0),
  ('5b1b0000-0000-7000-8000-000000000401', '5b1b0000-0000-7000-8000-000000000402', 1),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000403', 0),
  ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000404', 0),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000404', 1),
  ('5b1b0000-0000-7000-8000-000000000405', '5b1b0000-0000-7000-8000-000000000405', 0),
  ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000405', 1),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000405', 2),
  ('5b1b0000-0000-7000-8000-000000000406', '5b1b0000-0000-7000-8000-000000000406', 0),
  ('5b1b0000-0000-7000-8000-000000000405', '5b1b0000-0000-7000-8000-000000000406', 1),
  ('5b1b0000-0000-7000-8000-000000000404', '5b1b0000-0000-7000-8000-000000000406', 2),
  ('5b1b0000-0000-7000-8000-000000000403', '5b1b0000-0000-7000-8000-000000000406', 3)
ON CONFLICT DO NOTHING;

-- ── catalog.products ──────────────────────────────────────────────────────
-- Thuộc shop 104, category 401. Slug theo generateProductSlug của Nest:
-- slug(name, rfc3986) + '-' + 12 hex cuối của id.
--   201 deleted=1 (xoá mềm như product.repository.ts:216: deleted_at khác null);
--   202 status=0; 203 không ảnh; 204 hai ảnh trùng (position, created_at).
INSERT INTO catalog.products (id, shop_id, category_id, name, slug, description, status, deleted, deleted_at, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000000201', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm đã xoá',           'seed-1b-san-pham-da-xoa-000000000201',           'Sản phẩm seed lát 1b: deleted=1.',                 1, 1, '2026-09-19 09:30:00.201', '2026-09-19 09:00:00.201', '2026-09-19 09:30:00.201'),
  ('5b1b0000-0000-7000-8000-000000000202', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm ngừng bán',        'seed-1b-san-pham-ngung-ban-000000000202',        'Sản phẩm seed lát 1b: status=0.',                  0, 0, NULL,                      '2026-09-19 09:00:00.202', '2026-09-19 09:00:00.202'),
  ('5b1b0000-0000-7000-8000-000000000203', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm không ảnh',        'seed-1b-san-pham-khong-anh-000000000203',        'Sản phẩm seed lát 1b: không ảnh.',                 1, 0, NULL,                      '2026-09-19 09:00:00.203', '2026-09-19 09:00:00.203'),
  ('5b1b0000-0000-7000-8000-000000000204', '5b1b0000-0000-7000-8000-000000000104', '5b1b0000-0000-7000-8000-000000000401', 'Seed 1b sản phẩm ảnh trùng thứ tự', 'seed-1b-san-pham-anh-trung-thu-tu-000000000204', 'Sản phẩm seed lát 1b: hai ảnh trùng thứ tự sort.', 1, 0, NULL,                      '2026-09-19 09:00:00.204', '2026-09-19 09:00:00.204')
ON CONFLICT DO NOTHING;

-- ── catalog.product_images ────────────────────────────────────────────────
-- Mã ảnh = mã sản phẩm + số thứ tự. Mỗi sản phẩm tối đa một ảnh is_main
-- (unique ux_product_images_main). 201 và 202 CÓ ảnh: images của 201 ra 404
-- vì deleted chứ không vì rỗng, của 202 ra 200 có phần tử. 2041 và 2042 trùng
-- cả position lẫn created_at; 2042 có alt NULL.
INSERT INTO catalog.product_images (id, product_id, url, alt, "position", is_main, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000002011', '5b1b0000-0000-7000-8000-000000000201', 'https://picsum.photos/seed/5b1b-2011/600/600', 'Product image 1', 0, true,  '2026-09-19 09:00:00.201', '2026-09-19 09:00:00.201'),
  ('5b1b0000-0000-7000-8000-000000002021', '5b1b0000-0000-7000-8000-000000000202', 'https://picsum.photos/seed/5b1b-2021/600/600', 'Product image 1', 0, true,  '2026-09-19 09:00:00.202', '2026-09-19 09:00:00.202'),
  ('5b1b0000-0000-7000-8000-000000002041', '5b1b0000-0000-7000-8000-000000000204', 'https://picsum.photos/seed/5b1b-2041/600/600', 'Product image 1', 0, true,  '2026-09-19 09:00:00.204', '2026-09-19 09:00:00.204'),
  ('5b1b0000-0000-7000-8000-000000002042', '5b1b0000-0000-7000-8000-000000000204', 'https://picsum.photos/seed/5b1b-2042/600/600', NULL,              0, false, '2026-09-19 09:00:00.204', '2026-09-19 09:00:00.204')
ON CONFLICT DO NOTHING;

-- ── catalog.product_skus ──────────────────────────────────────────────────
-- Cả hai thuộc sản phẩm 203 (status 1, deleted 0), để detail ở lát 1b.2 thấy
-- SKU status=0 lẫn SKU status=1 không có inventory; 204 không SKU nào.
INSERT INTO catalog.product_skus (id, product_id, sku, price, original_price, currency_code, attributes, status, sold_count) VALUES
  ('5b1b0000-0000-7000-8000-000000000301', '5b1b0000-0000-7000-8000-000000000203', 'SKU-5B1B-000000000301', 90000,  120000, 'VND', '{"Size": "M", "Màu sắc": "Đỏ"}',   0, 0),
  ('5b1b0000-0000-7000-8000-000000000302', '5b1b0000-0000-7000-8000-000000000203', 'SKU-5B1B-000000000302', 150000, 150000, 'VND', '{"Size": "L", "Màu sắc": "Xanh"}', 1, 0)
ON CONFLICT DO NOTHING;

-- ── catalog.inventories ───────────────────────────────────────────────────
-- Chỉ SKU 301 có dòng tồn kho; SKU 302 cố ý không có.
INSERT INTO catalog.inventories (id, sku_id, total_stock, reserved_stock, is_flash_sale, flash_sale_stock, flash_sale_reserved, flash_sale_sold, created_at, updated_at) VALUES
  ('5b1b0000-0000-7000-8000-000000003011', '5b1b0000-0000-7000-8000-000000000301', 100, 0, false, 0, 0, 0, '2026-09-19 09:00:00.301', '2026-09-19 09:00:00.301')
ON CONFLICT DO NOTHING;

COMMIT;
````

(b) Tạo `scripts/seed-sp1b-clean.sql`:

````sql
-- scripts/seed-sp1b-clean.sql — dọn dữ liệu của scripts/seed-sp1b.sql (spec
-- SP1 §11.1).
--
--   docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b-clean.sql
--
-- Xoá THEO TIỀN TỐ id 5b1b0000-0000-7000-8000-, con trước cha theo khoá
-- ngoại. Chỉ xoá dòng mà CHÍNH id (hoặc descendant_id với closure) mang tiền
-- tố: nếu dòng ngoài seed trỏ vào dòng seed bằng khoá ngoại RESTRICT (vd đơn
-- hàng ở shop seed, category thật gắn dưới category seed), DELETE lỗi và cả
-- transaction huỷ, thay vì âm thầm xoá dữ liệu không phải của seed.
--
-- product_view: lát 1b.2 rebuild toàn bộ qua Nest, nên sẽ có dòng cho sản
-- phẩm seed (không có khoá ngoại, không bị cascade). Xoá kèm để không sót.
-- Chạy lại được: DB đã sạch thì mọi DELETE xoá 0 dòng.

BEGIN;

DELETE FROM catalog.product_view      WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.inventories       WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_skus      WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.product_images    WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.products          WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.shops             WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM iam.users                 WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.category_closures WHERE descendant_id::text LIKE '5b1b0000-0000-7000-8000-%';
DELETE FROM catalog.categories        WHERE id::text            LIKE '5b1b0000-0000-7000-8000-%';

COMMIT;
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestSeedSP1B -count=1 -v`
Expected:

````
=== RUN   TestSeedSP1B_ChayHaiLan_DuCaBien
--- PASS: TestSeedSP1B_ChayHaiLan_DuCaBien (0.67s)
=== RUN   TestSeedSP1B_Clean_XoaDungTienTo
--- PASS: TestSeedSP1B_Clean_XoaDungTienTo (0.65s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/integration	1.323s
````

Kiểm test có răng. Sao lưu trước (file chưa commit): `cp scripts/seed-sp1b.sql /tmp/seed-sp1b.sql.task11 && cp scripts/seed-sp1b-clean.sql /tmp/seed-sp1b-clean.sql.task11`.

1. Trong `scripts/seed-sp1b.sql`, ở khối `INSERT INTO catalog.shops`, đổi `ON CONFLICT DO NOTHING` thành `ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name`, rồi chạy `env -u RUN_CROSS_BACKEND go test ./test/integration/ -run TestSeedSP1B -count=1`. Expected:

   ````
   --- FAIL: TestSeedSP1B_ChayHaiLan_DuCaBien (0.70s)
       seed_sp1b_test.go:123: tên shop 104 sau lần 2:
            got  ["Seed 1b Có Logo Store"]
            want ["sửa tay"]
   FAIL
   ````

   Khôi phục: `cp /tmp/seed-sp1b.sql.task11 scripts/seed-sp1b.sql`.
2. Trong `scripts/seed-sp1b-clean.sql`, xoá dòng `DELETE FROM catalog.product_view …`, chạy lại lệnh trên. Expected:

   ````
   --- FAIL: TestSeedSP1B_Clean_XoaDungTienTo (0.64s)
       seed_sp1b_test.go:265: product_view sau clean:
            got  ["1"]
            want ["0"]
   FAIL
   ````

   Khôi phục: `cp /tmp/seed-sp1b-clean.sql.task11 scripts/seed-sp1b-clean.sql && rm -f /tmp/seed-sp1b.sql.task11 /tmp/seed-sp1b-clean.sql.task11`.

Khi soạn plan còn thử hai mutant nữa, cả hai đều đỏ: bỏ `ON CONFLICT DO NOTHING` ở closures (lần 2 lỗi `duplicate key value violates unique constraint "category_closures_pkey"`), và clean xoá cả bảng categories/closures (đếm sau clean lệch vì mất category ngoài seed).

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
env -u RUN_CROSS_BACKEND make test-int
git add scripts/seed-sp1b.sql scripts/seed-sp1b-clean.sql test/integration/seed_sp1b_test.go
git commit -F - <<'EOF'
seed(sp1b): dữ liệu biên lát 1b — seed-sp1b.sql + seed-sp1b-clean.sql

Spec SP1 §11.1 (S17). Seed chỉ thêm dòng, idempotent (ON CONFLICT DO
NOTHING), id cố định 5b1b0000-0000-7000-8000-<12 hex> theo bảng hợp đồng
1b.1: 4 shop biên, 4 sản phẩm biên (xoá, status=0, không ảnh, ảnh tie),
SKU status=0 và SKU không inventory, category có icon, category tắt,
nhánh sâu 4 tầng kèm đủ closure. Clean xoá theo tiền tố, con trước cha,
kèm product_view mà rebuild ở 1b.2 sẽ dựng.

Integration test trên DB trắng từ db/schema.sql: chạy seed 2 lần (không
thêm, không ghi đè dòng đã sửa tay), kiểm từng ca, clean 2 lần, seed lại.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make lint` in `OK: không có time.Now() lạc chỗ`; `make test` không có `FAIL`; `make test-int` exit 0, trong đó:

````
--- SKIP: TestAuthn_TokenNestJS_GoVerifyDuoc (0.00s)
=== RUN   TestSeedSP1B_ChayHaiLan_DuCaBien
--- PASS: TestSeedSP1B_ChayHaiLan_DuCaBien (0.71s)
=== RUN   TestSeedSP1B_Clean_XoaDungTienTo
--- PASS: TestSeedSP1B_Clean_XoaDungTienTo (0.74s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	2.821s
````

Task không đụng sqlc nên không cần `make sqlc-drift`.

- [ ] **Step 6: Chạy seed trên DB dev, hai lần**

Chủ dự án đã duyệt ghi DB dev bằng script này (spec S17). Chạy từ gốc repo, **sau** khi Step 5 xanh:

```bash
docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b.sql
docker exec -i flashsale_postgres psql -U root -d flashsale -v ON_ERROR_STOP=1 < scripts/seed-sp1b.sql
```

Expected: lần 1 trên DB dev chưa có seed:

````
BEGIN
INSERT 0 4
INSERT 0 4
INSERT 0 6
INSERT 0 13
INSERT 0 4
INSERT 0 4
INSERT 0 2
INSERT 0 1
COMMIT
````

Lần 2 (idempotent):

````
BEGIN
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
INSERT 0 0
COMMIT
````

**Lưu ý:** DB dev đã được seed bằng đúng script này khi soạn plan (2026-09-19). Nếu chưa ai chạy clean, cả hai lần đều ra `INSERT 0 0`, và đó là kết quả đúng. **Không** chạy `scripts/seed-sp1b-clean.sql` trên dev.

- [ ] **Step 7: Kiểm từng ca trên DB dev (chỉ đọc)**

```bash
docker exec -i flashsale_postgres psql -U root -d flashsale -At -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'users|'    || count(*) FROM iam.users                 WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'shops|'    || count(*) FROM catalog.shops             WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'cats|'     || count(*) FROM catalog.categories        WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'closures|' || count(*) FROM catalog.category_closures WHERE descendant_id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'products|' || count(*) FROM catalog.products          WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'images|'   || count(*) FROM catalog.product_images    WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'skus|'     || count(*) FROM catalog.product_skus      WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'inv|'      || count(*) FROM catalog.inventories       WHERE id::text LIKE '5b1b0000-0000-7000-8000-%';
SELECT 'shop|' || right(id::text, 12) || '|' || right(owner_id::text, 12) || '|' || status || '|' || deleted
       || '|' || (description IS NULL) || '|' || (logo_url IS NULL)
FROM catalog.shops WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id;
SELECT 'product|' || right(id::text, 12) || '|' || status || '|' || deleted || '|' || slug
       || '|' || (SELECT count(*) FROM catalog.product_images i WHERE i.product_id = p.id)
FROM catalog.products p WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id;
SELECT 'image|' || right(id::text, 12) || '|' || "position" || '|' || is_main || '|' || coalesce(alt, 'NULL')
       || '|' || created_at
FROM catalog.product_images WHERE product_id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id;
SELECT 'sku|' || right(s.id::text, 12) || '|' || s.status || '|' || coalesce(i.total_stock::text, 'NULL')
FROM catalog.product_skus s LEFT JOIN catalog.inventories i ON i.sku_id = s.id
WHERE s.id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY s.id;
SELECT 'cat|' || right(id::text, 12) || '|' || coalesce(right(parent_id::text, 12), '-') || '|' || level
       || '|' || "position" || '|' || is_active || '|' || coalesce(icon_url, 'NULL')
FROM catalog.categories WHERE id::text LIKE '5b1b0000-0000-7000-8000-%' ORDER BY id;
SELECT 'closure|' || right(descendant_id::text, 12) || '|' || string_agg(right(ancestor_id::text, 12) || '=' || depth, ',' ORDER BY depth)
FROM catalog.category_closures WHERE descendant_id::text LIKE '5b1b0000-0000-7000-8000-%'
GROUP BY descendant_id ORDER BY descendant_id;
SELECT 'maxdepth|' || max(depth) FROM catalog.category_closures;
SELECT 'roots|' || string_agg("position" || ':' || slug, ',' ORDER BY "position") FROM catalog.categories WHERE level = 0;
SQL
```

Expected (chạy thật sau Step 6):

````
users|4
shops|4
cats|6
closures|13
products|4
images|4
skus|2
inv|1
shop|000000000101|000000000002|0|0|false|true
shop|000000000102|000000000003|-1|0|false|true
shop|000000000103|000000000004|1|1|false|true
shop|000000000104|000000000001|1|0|true|false
product|000000000201|1|1|seed-1b-san-pham-da-xoa-000000000201|1
product|000000000202|0|0|seed-1b-san-pham-ngung-ban-000000000202|1
product|000000000203|1|0|seed-1b-san-pham-khong-anh-000000000203|0
product|000000000204|1|0|seed-1b-san-pham-anh-trung-thu-tu-000000000204|2
image|000000002011|0|true|Product image 1|2026-09-19 09:00:00.201
image|000000002021|0|true|Product image 1|2026-09-19 09:00:00.202
image|000000002041|0|true|Product image 1|2026-09-19 09:00:00.204
image|000000002042|0|false|NULL|2026-09-19 09:00:00.204
sku|000000000301|0|100
sku|000000000302|1|NULL
cat|000000000401|-|0|3|true|https://picsum.photos/seed/5b1b-cat-401/64/64
cat|000000000402|000000000401|1|0|false|NULL
cat|000000000403|-|0|4|true|NULL
cat|000000000404|000000000403|1|0|true|NULL
cat|000000000405|000000000404|2|0|true|NULL
cat|000000000406|000000000405|3|0|true|NULL
closure|000000000401|000000000401=0
closure|000000000402|000000000402=0,000000000401=1
closure|000000000403|000000000403=0
closure|000000000404|000000000404=0,000000000403=1
closure|000000000405|000000000405=0,000000000404=1,000000000403=2
closure|000000000406|000000000406=0,000000000405=1,000000000404=2,000000000403=3
maxdepth|3
roots|0:dien-tu,1:thoi-trang,2:gia-dung,3:seed-1b-co-icon,4:seed-1b-sau-tang-1
````

Dòng `roots` cho thấy hai gốc seed đứng sau ba gốc của seed Nest (position 3, 4), nên cây không có tie mới. Tree đã ở mode `go` và đọc chung DB, nên output tree trên dev có thêm 2 nhánh; golden tree có fixture riêng nên CI không đổi.

- [ ] **Step 8: Probe NestJS trên id seed (GET chỉ đọc)**

Bước này xác nhận seed đi đúng vào nhánh biên mà Task 13–16 chụp golden. Không POST, không token. Mỗi GET chỉ để lại key rate limit trong Redis. Ghi file sau ra thư mục tạm (vd `/tmp/probe-seed-sp1b.py`) rồi chạy `python3 /tmp/probe-seed-sp1b.py`:

````python
"""GET chỉ đọc tới NestJS :8100 cho các id seed biên (không POST, không token)."""
import http.client
import json

P = "5b1b0000-0000-7000-8000-"
PATHS = [
    f"/api/v1/shops/{P}000000000101",
    f"/api/v1/shops/{P}000000000102",
    f"/api/v1/shops/{P}000000000103",
    f"/api/v1/shops/{P}000000000104",
    f"/api/v1/products/{P}000000000201/images",
    f"/api/v1/products/{P}000000000202/images",
    f"/api/v1/products/{P}000000000203/images",
    f"/api/v1/products/{P}000000000204/images",
    f"/api/v1/categories/{P}000000000406/breadcrumb",
    f"/api/v1/categories/{P}000000000403/descendants",
    f"/api/v1/categories/{P}000000000402/breadcrumb",
]

for path in PATHS:
    c = http.client.HTTPConnection("127.0.0.1", 8100, timeout=10)
    c.request("GET", path)
    r = c.getresponse()
    body = json.loads(r.read())
    data = body.get("data")
    if isinstance(data, list):
        tom = [
            {k: v for k, v in (d or {}).items() if k in ("id", "position", "isMain", "alt", "depth", "isActive", "iconUrl")}
            for d in data
        ]
        for d in tom:
            if "id" in d:
                d["id"] = d["id"][-12:]
    elif isinstance(data, dict):
        tom = {k: data[k] for k in ("status", "deleted", "description", "logoUrl") if k in data}
    else:
        tom = data
    print(r.status, path.replace(P, "…"), body.get("msg"), json.dumps(tom, ensure_ascii=False))
````

Expected (chạy thật sau Step 6):

````
404 /api/v1/shops/…000000000101 Shop không tồn tại hoặc đã ngừng hoạt động null
404 /api/v1/shops/…000000000102 Shop không tồn tại hoặc đã ngừng hoạt động null
200 /api/v1/shops/…000000000103 Lấy thông tin shop thành công {"status": 1, "deleted": 1, "description": "Shop seed lát 1b: deleted=1.", "logoUrl": null}
200 /api/v1/shops/…000000000104 Lấy thông tin shop thành công {"status": 1, "deleted": 0, "description": null, "logoUrl": "https://picsum.photos/seed/5b1b-shop-104/200/200"}
404 /api/v1/products/…000000000201/images Không tìm thấy sản phẩm null
200 /api/v1/products/…000000000202/images Lấy danh sách ảnh sản phẩm thành công [{"id": "000000002021", "alt": "Product image 1", "position": 0, "isMain": true}]
200 /api/v1/products/…000000000203/images Lấy danh sách ảnh sản phẩm thành công []
200 /api/v1/products/…000000000204/images Lấy danh sách ảnh sản phẩm thành công [{"id": "000000002041", "alt": "Product image 1", "position": 0, "isMain": true}, {"id": "000000002042", "alt": null, "position": 0, "isMain": false}]
200 /api/v1/categories/…000000000406/breadcrumb Lấy breadcrumb thành công [{"id": "000000000403", "iconUrl": null, "position": 4, "isActive": true}, {"id": "000000000404", "iconUrl": null, "position": 0, "isActive": true}, {"id": "000000000405", "iconUrl": null, "position": 0, "isActive": true}, {"id": "000000000406", "iconUrl": null, "position": 0, "isActive": true}]
200 /api/v1/categories/…000000000403/descendants Lấy descendants thành công [{"id": "000000000404", "iconUrl": null, "position": 0, "isActive": true, "depth": 1}, {"id": "000000000405", "iconUrl": null, "position": 0, "isActive": true, "depth": 2}, {"id": "000000000406", "iconUrl": null, "position": 0, "isActive": true, "depth": 3}]
200 /api/v1/categories/…000000000402/breadcrumb Lấy breadcrumb thành công [{"id": "000000000401", "iconUrl": "https://picsum.photos/seed/5b1b-cat-401/64/64", "position": 3, "isActive": true}, {"id": "000000000402", "iconUrl": null, "position": 0, "isActive": false}]
````

Thứ tự hai ảnh của 204 là tie của `ORDER BY position, created_at`, nên PG có thể trả `…2042` trước `…2041`. Đây chính là ca mà rule images khai `unordered: [{path: data, by: [position, createdAt]}]` (spec §11.5). Các dòng khác phải khớp đúng.

Nếu `:8100` chưa nghe thì dừng và hỏi chủ dự án; không lặng lẽ bỏ qua bước này.

---

### Task 12: trafficgen `-data` + 4 kịch bản (spec §11.1, §11.A)

trafficgen không đọc DB. Runbook dùng `scripts/trafficgen-data.sh` (psql chỉ đọc) để xuất một file JSON gồm id thật theo nhóm và id seed biên của Task 11. trafficgen đọc file đó qua cờ `-data`, rồi dựng bốn kịch bản `categories-breadcrumb`, `categories-descendants`, `shops-id`, `products-images`. Mỗi kịch bản là một chu kỳ 20 biến thể: GET, HEAD, `/` cuối, UUID viết hoa, `{uuid}`, id seed, id rác (đúng 5%) và `%FF`. Bộ lập lịch **không đổi**. Mọi test là test unit, không đọc DB.

**Files:**
- Create: `test/shadow/trafficgen/testdata/du-lieu.json`, `test/shadow/trafficgen/dulieu_test.go`
- Modify: `test/shadow/trafficgen/scenarios_catalog_test.go`, `test/shadow/trafficgen/scheduler_test.go`, `test/shadow/trafficgen/e2e_test.go`
- Create: `test/shadow/trafficgen/dulieu.go`
- Modify: `test/shadow/trafficgen/scenarios_catalog.go` (`kichBanTheoIDs`, `chuKyBienThe`, `timKichBan`), `test/shadow/trafficgen/main.go` (cờ `-data`; `Run` nhận `*DuLieu`)
- Create: `scripts/trafficgen-data.sh`

**Interfaces:**
- Consumes: bảng id seed CỐ ĐỊNH của Task 11. `testdata/du-lieu.json` chép đúng các id: category `…0401`–`…0406`, shop `…0101`–`…0104`, product `…0201`–`…0204`. Script đọc seed theo tiền tố `5b1b0000-0000-7000-8000-`. Không phụ thuộc Task 1–10.
- Produces:
  - `scripts/trafficgen-data.sh > <file>`. Stdout là JSON `{"categories":[…],"shops":[…],"products":[…],"seed":{"categories":[…],"shops":[…],"products":[…]}}`. Nhóm ngoài `seed` là id thật: mọi category, 200 shop và 300 product, chọn theo `md5(id)`. Stderr in tóm tắt số id, và cảnh báo khi nhóm seed nào rỗng. Env giống `dump-fixture.sh` (`PG_CONTAINER`, `PG_USER`, `PG_DB`).
  - `type NhomID struct{ Categories, Shops, Products []string }`, `type DuLieu struct{ NhomID; Seed NhomID }`, `func DocDuLieu(r io.Reader) (*DuLieu, error)`, `func DocFileDuLieu(path string) (*DuLieu, error)`.
  - `func timKichBan(ten string, d *DuLieu) (Scenario, error)`. Kịch bản tĩnh (`categories-tree`) không cần `d`. Kịch bản theo id báo lỗi khi `d == nil`, khi thiếu id thật, hoặc khi thiếu id seed.
  - `func Run(proxyURL, routeName string, n, rps, ips int, d *DuLieu, client *http.Client, out io.Writer) (map[int]int, error)`: **đổi chữ ký**, thêm `d`.
  - Runbook Task 13–17: `./scripts/trafficgen-data.sh > /tmp/du-lieu.json`, rồi `go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data /tmp/du-lieu.json -route <kịch bản> -n 300 -rps 2 -ips 20`.

- [ ] **Step 1: Viết test đỏ**

Dữ liệu mẫu có cùng cấu trúc với output của script. Id thật lấy từ DB dev; id seed là bảng cố định của Task 11.

Tạo `test/shadow/trafficgen/testdata/du-lieu.json`:

````json
{
  "categories": [
    "019ea7e7-70d7-77b2-9815-aee09d13ccde",
    "019ea7e7-716e-72ed-80cd-9e3ab35a97c1",
    "019ea7e7-7176-728b-b5a1-b1c3f825bf7a"
  ],
  "shops": [
    "019ea7e7-6e9f-700e-a06f-5d19ad2ae137",
    "019ea7e7-6eac-711d-bb76-5b529d9590fc",
    "019ea7e7-6eab-738c-8d1f-efb6100d4a25"
  ],
  "products": [
    "019ea7e7-739f-752a-a731-eac04d3d484b",
    "019ea7e7-76ce-77dc-89bb-5395e9f675bd",
    "019ea7e7-76cb-76d2-8738-2e71e8027b9c"
  ],
  "seed": {
    "categories": [
      "5b1b0000-0000-7000-8000-000000000401",
      "5b1b0000-0000-7000-8000-000000000402",
      "5b1b0000-0000-7000-8000-000000000403",
      "5b1b0000-0000-7000-8000-000000000404",
      "5b1b0000-0000-7000-8000-000000000405",
      "5b1b0000-0000-7000-8000-000000000406"
    ],
    "shops": [
      "5b1b0000-0000-7000-8000-000000000101",
      "5b1b0000-0000-7000-8000-000000000102",
      "5b1b0000-0000-7000-8000-000000000103",
      "5b1b0000-0000-7000-8000-000000000104"
    ],
    "products": [
      "5b1b0000-0000-7000-8000-000000000201",
      "5b1b0000-0000-7000-8000-000000000202",
      "5b1b0000-0000-7000-8000-000000000203",
      "5b1b0000-0000-7000-8000-000000000204"
    ]
  }
}
````

`dulieu_test.go` khoá hai điều: đọc đủ 6 nhóm, và 7 dạng file hỏng phải bị từ chối. Các dạng hỏng gồm trường lạ, id viết hoa, id không phải UUID, id seed nằm trong nhóm thật (và ngược lại), dữ liệu thừa sau object, và file không phải JSON.

Tạo `test/shadow/trafficgen/dulieu_test.go`:

````go
package main

import (
	"strings"
	"testing"
)

// docDuLieuMau đọc testdata/du-lieu.json: cùng cấu trúc với output của
// scripts/trafficgen-data.sh, id seed đúng bảng CỐ ĐỊNH của seed 1b.1.
func docDuLieuMau(t *testing.T) *DuLieu {
	t.Helper()
	d, err := DocFileDuLieu("testdata/du-lieu.json")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDocDuLieu_DocDuNhom(t *testing.T) {
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		nhom string
		ids  []string
		muon int
	}{
		{"categories", d.Categories, 3},
		{"shops", d.Shops, 3},
		{"products", d.Products, 3},
		{"seed.categories", d.Seed.Categories, 6},
		{"seed.shops", d.Seed.Shops, 4},
		{"seed.products", d.Seed.Products, 4},
	} {
		if len(tc.ids) != tc.muon {
			t.Errorf("%s: %d id, muốn %d", tc.nhom, len(tc.ids), tc.muon)
		}
	}
	if d.Seed.Shops[0] != "5b1b0000-0000-7000-8000-000000000101" {
		t.Errorf("seed.shops[0] = %q", d.Seed.Shops[0])
	}
}

// File -data sai phải dừng trafficgen trước khi bắn: id sai dạng sẽ thành
// biến thể lạ (UUID hoa của một chuỗi đã hoa...), nhóm lẫn seed làm tỉ lệ
// ca biên sai, trường lạ là dấu hiệu script và trafficgen đã lệch nhau.
func TestDocDuLieu_BaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		loi  string
	}{
		{"trường lạ", `{"categories":[],"shop":[]}`, "shop"},
		{"id viết hoa", `{"shops":["019EA7E7-6E9F-700E-A06F-5D19AD2AE137"]}`, "không phải UUID chữ thường"},
		{"id không phải uuid", `{"products":["abc"]}`, "không phải UUID chữ thường"},
		{"id seed trong nhóm thật", `{"shops":["5b1b0000-0000-7000-8000-000000000101"]}`, "nhóm id thật"},
		{"id thật trong nhóm seed", `{"seed":{"shops":["019ea7e7-6e9f-700e-a06f-5d19ad2ae137"]}}`, "thiếu tiền tố seed"},
		{"thừa dữ liệu sau object", `{"shops":[]} {}`, "sau object JSON"},
		{"không phải JSON", `nope`, "invalid character"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := DocDuLieu(strings.NewReader(tc.json))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", d)
			}
			if !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("lỗi = %v; muốn chứa %q", err, tc.loi)
			}
		})
	}
}
````

Test kịch bản kiểm từng route:
- 20 biến thể đầu (một chu kỳ) phủ đủ 8 kiểu;
- mọi path đúng một trong các dạng hợp lệ, viết sẵn ở dạng escape (`%7B…%7D`, `%FF`);
- id rác đúng 5%;
- mọi id thật và mọi id seed đều được dùng;
- thiếu `-data`, thiếu seed hoặc thiếu id thật là lỗi.

Trong `test/shadow/trafficgen/scenarios_catalog_test.go`, thay:

````go
	"net/http"
````

bằng:

````go
	"net/http"
	"strings"
````

Trong `test/shadow/trafficgen/scenarios_catalog_test.go`, thay:

````go
		t.Fatal("dấu '/' cuối phải tạo PathKey khác")
	}
}
````

bằng:

````go
		t.Fatal("dấu '/' cuối phải tạo PathKey khác")
	}
}

// kieuBienThe: tên các kiểu biến thể của kịch bản theo id (spec SP1 §11.A,
// HOP-DONG Task 12): GET, HEAD, "/" cuối, UUID viết hoa, {uuid}, id seed
// biên, id rác, %FF.
var kieuBienThe = []string{"get", "head", "gach-cuoi", "hoa", "ngoac", "seed", "rac", "ff"}

// Mỗi kịch bản theo id: 20 biến thể đầu tiên (một chu kỳ) đã phủ đủ 8 kiểu,
// nên -n bất kỳ ≥ 20 cũng phủ đủ; path từng kiểu đúng dạng (đã escape, trùng
// EscapedPath phía server); id rác đúng 5%; mọi id thật và mọi id seed đều
// được dùng.
func TestKichBanTheoID_PhuDuBienThe(t *testing.T) {
	d := docDuLieuMau(t)
	for _, tc := range []struct {
		ten       string
		mau       string
		thuc      []string
		seed      []string
		soBienThe int
	}{
		{"categories-breadcrumb", "/api/v1/categories/%s/breadcrumb", d.Categories, d.Seed.Categories, 60},
		{"categories-descendants", "/api/v1/categories/%s/descendants", d.Categories, d.Seed.Categories, 60},
		{"shops-id", "/api/v1/shops/%s", d.Shops, d.Seed.Shops, 40},
		{"products-images", "/api/v1/products/%s/images", d.Products, d.Seed.Products, 40},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			sc, err := timKichBan(tc.ten, d)
			if err != nil {
				t.Fatal(err)
			}
			if sc.Name != tc.ten || len(sc.Variants) != tc.soBienThe {
				t.Fatalf("Name=%q, %d biến thể; muốn %q, %d", sc.Name, len(sc.Variants), tc.ten, tc.soBienThe)
			}
			thay := map[string]bool{}
			for _, v := range sc.Variants[:20] {
				thay[v.Name] = true
			}
			for _, k := range kieuBienThe {
				if !thay[k] {
					t.Errorf("chu kỳ đầu (20 biến thể) thiếu kiểu %q", k)
				}
			}

			path := func(seg string) string { return strings.Replace(tc.mau, "%s", seg, 1) }
			tatCa := append(append([]string{}, tc.thuc...), tc.seed...)
			hopLe := map[string]bool{path("khong-phai-uuid"): true, path("%FF"): true}
			for _, id := range tatCa {
				hopLe[path(id)] = true
				hopLe[path(id)+"/"] = true
				hopLe[path(strings.ToUpper(id))] = true
				hopLe[path("%7B"+id+"%7D")] = true
			}
			dem := map[string]int{}
			dung := map[string]bool{}
			for _, v := range sc.Variants {
				dem[v.Name]++
				if !hopLe[v.Path] {
					t.Errorf("%s: path lạ %q", v.Name, v.Path)
				}
				if v.Query != "" || len(v.Header) != 0 {
					t.Errorf("%s: không được có query/header: %+v", v.Name, v)
				}
				muonMethod := http.MethodGet
				if v.Name == "head" {
					muonMethod = http.MethodHead
				}
				if v.Method != muonMethod {
					t.Errorf("%s: method %s, muốn %s", v.Name, v.Method, muonMethod)
				}
				switch v.Name {
				case "get", "seed":
					dung[v.Path] = true
				case "rac":
					if v.Path != path("khong-phai-uuid") {
						t.Errorf("rac: path %q", v.Path)
					}
				case "ff":
					if v.Path != path("%FF") {
						t.Errorf("ff: path %q", v.Path)
					}
				}
			}
			if dem["rac"]*20 != len(sc.Variants) {
				t.Errorf("id rác %d/%d biến thể, muốn đúng 5%%", dem["rac"], len(sc.Variants))
			}
			for _, id := range tatCa {
				if !dung[path(id)] {
					t.Errorf("id %s không được dùng ở biến thể get/seed nào", id)
				}
			}
		})
	}
}

// Kịch bản theo id cần -data, và cần đủ cả id thật lẫn id seed (seed 1b.1,
// spec §11.1): thiếu seed thì phiên shadow ra "0 diff" mà không đi qua nhánh
// biên nào — dừng ngay, không bắn.
func TestKichBanTheoID_ThieuDuLieuBaoLoi(t *testing.T) {
	if _, err := timKichBan("shops-id", nil); err == nil || !strings.Contains(err.Error(), "-data") {
		t.Errorf("thiếu -data: err = %v, muốn nêu cờ -data", err)
	}
	d := docDuLieuMau(t)
	khongSeed := *d
	khongSeed.Seed.Shops = nil
	if _, err := timKichBan("shops-id", &khongSeed); err == nil || !strings.Contains(err.Error(), "seed-sp1b.sql") {
		t.Errorf("thiếu seed: err = %v, muốn chỉ tới scripts/seed-sp1b.sql", err)
	}
	khongThuc := *d
	khongThuc.Products = nil
	if _, err := timKichBan("products-images", &khongThuc); err == nil || !strings.Contains(err.Error(), "id thật") {
		t.Errorf("thiếu id thật: err = %v", err)
	}
	// Kịch bản tĩnh không cần -data.
	if sc, err := timKichBan("categories-tree", nil); err != nil || sc.Name != "categories-tree" {
		t.Errorf("categories-tree: %q %v", sc.Name, err)
	}
	if _, err := timKichBan("khong-ton-tai", d); err == nil {
		t.Error("tên kịch bản lạ phải là lỗi")
	}
}
````

Test nhịp của bộ lập lịch phủ thêm bốn kịch bản mới, với cả tham số khắc nghiệt lẫn tham số của runbook:

Trong `test/shadow/trafficgen/scheduler_test.go`, thay:

````go
		t.Fatal("hai chỉ số khác nhau phải ra IP khác nhau")
	}
}
````

bằng:

````go
		t.Fatal("hai chỉ số khác nhau phải ra IP khác nhau")
	}
}

// Bộ lập lịch không đổi (HOP-DONG Task 12): kịch bản theo id cũng không vượt
// nhịp (IP, path), cả với tham số khắc nghiệt lẫn tham số runbook.
func TestSchedule_KichBanTheoID_KhongVuotNhip(t *testing.T) {
	d := docDuLieuMau(t)
	for _, ten := range []string{"categories-breadcrumb", "categories-descendants", "shops-id", "products-images"} {
		sc, err := timKichBan(ten, d)
		if err != nil {
			t.Fatal(err)
		}
		kiemKhongVuotNhipTheoIPvaPath(t, Schedule(sc, 1000, 200, 1))
		kiemKhongVuotNhipTheoIPvaPath(t, Schedule(sc, 300, 2, 20))
	}
}
````

Ở `e2e_test.go`, ba lời gọi `Run` cũ thêm đối số `nil` (kịch bản tĩnh, không cần dữ liệu). Hai test mới kiểm hai điều. Thứ nhất, request-line mà server nhận (`r.RequestURI`) đúng dạng từng biến thể, kèm HEAD thật. Thứ hai, thiếu `-data` thì báo lỗi trước khi bắn.

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	var out strings.Builder
	counts, err := Run(srv.URL, "categories-tree", n, 1000, ips, srv.Client(), &out)
````

bằng:

````go
	var out strings.Builder
	counts, err := Run(srv.URL, "categories-tree", n, 1000, ips, nil, srv.Client(), &out)
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
}

// TestRun_KhongCoKichBan khoá thông điệp lỗi khi -route trỏ tới kịch bản
````

bằng:

````go
}

// Kịch bản theo id bắn thật: request-line mà server nhận (RequestURI) đúng
// dạng từng biến thể — UUID hoa giữ nguyên, {uuid} đi dạng %7B…%7D, %FF giữ
// nguyên, "/" cuối giữ nguyên — và có HEAD thật. Đây là dạng proxy chuyển
// tiếp nguyên văn (EscapedPath) cho cả Nest lẫn Go.
func TestRun_KichBanTheoID_RequestLineDungDang(t *testing.T) {
	d := docDuLieuMau(t)
	var mu sync.Mutex
	thay := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		thay[r.Method+" "+r.RequestURI] = true
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var out strings.Builder
	if _, err := Run(srv.URL, "shops-id", 40, 1000, 5, d, srv.Client(), &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	id := d.Shops[0]
	for _, muon := range []string{
		"GET /api/v1/shops/" + id,
		"HEAD /api/v1/shops/" + d.Shops[1],
		"GET /api/v1/shops/" + strings.ToUpper(d.Shops[0]),
		"GET /api/v1/shops/%7B" + d.Shops[1] + "%7D",
		"GET /api/v1/shops/%FF",
		"GET /api/v1/shops/khong-phai-uuid",
		"GET /api/v1/shops/" + d.Seed.Shops[0],
		"GET /api/v1/shops/" + d.Seed.Shops[3],
	} {
		if !thay[muon] {
			t.Errorf("server không nhận %q", muon)
		}
	}
	gachCuoi := false
	for k := range thay {
		if strings.HasPrefix(k, "GET /api/v1/shops/") && strings.HasSuffix(k, "/") {
			gachCuoi = true
		}
	}
	if !gachCuoi {
		t.Errorf("không có request nào giữ dấu / cuối; nhận: %v", thay)
	}
}

// Kịch bản theo id mà thiếu -data thì Run báo lỗi trước khi bắn.
func TestRun_KichBanTheoID_ThieuData(t *testing.T) {
	var out strings.Builder
	if _, err := Run("http://localhost:0", "products-images", 1, 1, 1, nil, http.DefaultClient, &out); err == nil ||
		!strings.Contains(err.Error(), "-data") {
		t.Fatalf("err = %v, muốn lỗi nêu -data", err)
	}
}

// TestRun_KhongCoKichBan khoá thông điệp lỗi khi -route trỏ tới kịch bản
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	var out strings.Builder
	_, err := Run("http://localhost:0", "khong-ton-tai", 1, 1, 1, http.DefaultClient, &out)
````

bằng:

````go
	var out strings.Builder
	_, err := Run("http://localhost:0", "khong-ton-tai", 1, 1, 1, nil, http.DefaultClient, &out)
````

Trong `test/shadow/trafficgen/e2e_test.go`, thay:

````go
	var out strings.Builder
	counts, err := Run(url, "categories-tree", n, 1000, 2, http.DefaultClient, &out)
````

bằng:

````go
	var out strings.Builder
	counts, err := Run(url, "categories-tree", n, 1000, 2, nil, http.DefaultClient, &out)
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/shadow/trafficgen/ -short -count=1`
Expected: FAIL (build):

````
# github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen.test]
test/shadow/trafficgen/dulieu_test.go:10:34: undefined: DuLieu
test/shadow/trafficgen/dulieu_test.go:12:12: undefined: DocFileDuLieu
test/shadow/trafficgen/dulieu_test.go:60:14: undefined: DocDuLieu
test/shadow/trafficgen/e2e_test.go:38:82: too many arguments in call to Run
	have (string, string, number, number, number, nil, *http.Client, *strings.Builder)
	want (string, string, int, int, int, *http.Client, io.Writer)
test/shadow/trafficgen/e2e_test.go:88:70: too many arguments in call to Run
	have (string, string, number, number, number, unknown type, *http.Client, *strings.Builder)
	want (string, string, int, int, int, *http.Client, io.Writer)
test/shadow/trafficgen/e2e_test.go:120:94: too many arguments in call to Run
	have (string, string, number, number, number, nil, *http.Client, *strings.Builder)
	want (string, string, int, int, int, *http.Client, io.Writer)
test/shadow/trafficgen/e2e_test.go:131:89: too many arguments in call to Run
	have (string, string, number, number, number, nil, *http.Client, *strings.Builder)
	want (string, string, int, int, int, *http.Client, io.Writer)
test/shadow/trafficgen/e2e_test.go:149:82: too many arguments in call to Run
	have (string, string, number, number, number, nil, *http.Client, *strings.Builder)
	want (string, string, int, int, int, *http.Client, io.Writer)
test/shadow/trafficgen/scenarios_catalog_test.go:114:15: undefined: timKichBan
test/shadow/trafficgen/scenarios_catalog_test.go:186:15: undefined: timKichBan
test/shadow/trafficgen/scenarios_catalog_test.go:186:15: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [build failed]
FAIL
````

- [ ] **Step 3: Cài đặt**

`dulieu.go` đọc file `-data` ở chế độ chặt: `DisallowUnknownFields`, không cho dữ liệu thừa sau object, id phải khớp `mauUUID` (UUID chữ thường) và đúng nhóm theo tiền tố seed. Package vẫn **chỉ dùng thư viện chuẩn**.

Tạo `test/shadow/trafficgen/dulieu.go`:

````go
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// tienToSeed: mọi id của seed lát 1b.1 (scripts/seed-sp1b.sql, spec SP1
// §11.1) có dạng 5b1b0000-0000-7000-8000-<12 hex>.
const tienToSeed = "5b1b0000-0000-7000-8000-"

// mauUUID: id trong file -data phải là UUID chữ thường dạng chuẩn — dạng mà
// Postgres in ra. Biến thể "hoa" và "{uuid}" được trafficgen dựng TỪ dạng này.
var mauUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// NhomID: id theo nhóm đối tượng, mỗi nhóm phục vụ các route đọc nó.
type NhomID struct {
	Categories []string `json:"categories"` // breadcrumb, descendants
	Shops      []string `json:"shops"`      // shops/{id}
	Products   []string `json:"products"`   // products/{id}/images
}

// DuLieu là nội dung file -data do scripts/trafficgen-data.sh sinh (spec SP1
// §11.1 "Dữ liệu cho trafficgen"): trafficgen không đọc DB. Nhóm ở cấp ngoài
// là id THẬT (không thuộc seed); Seed là id seed biên (tiền tố tienToSeed).
type DuLieu struct {
	NhomID
	Seed NhomID `json:"seed"`
}

// DocFileDuLieu đọc file -data (xem DocDuLieu).
func DocFileDuLieu(path string) (*DuLieu, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("mở file -data: %w", err)
	}
	defer f.Close()
	d, err := DocDuLieu(f)
	if err != nil {
		return nil, fmt.Errorf("file -data %s: %w", path, err)
	}
	return d, nil
}

// DocDuLieu đọc JSON của file -data ở chế độ chặt: trường lạ là lỗi (script
// và trafficgen đã lệch nhau), mỗi id phải là UUID chữ thường, id thật không
// được mang tiền tố seed và id seed phải mang nó. Nhóm rỗng thì hợp lệ ở đây;
// kịch bản cần nhóm nào sẽ tự kiểm lúc dựng (timKichBan).
func DocDuLieu(r io.Reader) (*DuLieu, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var d DuLieu
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("còn dữ liệu sau object JSON")
	}
	for _, n := range []struct {
		ten  string
		ids  []string
		seed bool
	}{
		{"categories", d.Categories, false},
		{"shops", d.Shops, false},
		{"products", d.Products, false},
		{"seed.categories", d.Seed.Categories, true},
		{"seed.shops", d.Seed.Shops, true},
		{"seed.products", d.Seed.Products, true},
	} {
		for _, id := range n.ids {
			switch {
			case !mauUUID.MatchString(id):
				return nil, fmt.Errorf("%s: %q không phải UUID chữ thường", n.ten, id)
			case n.seed && !strings.HasPrefix(id, tienToSeed):
				return nil, fmt.Errorf("%s: %q thiếu tiền tố seed %s", n.ten, id, tienToSeed)
			case !n.seed && strings.HasPrefix(id, tienToSeed):
				return nil, fmt.Errorf("%s: %q là id seed, không thuộc nhóm id thật", n.ten, id)
			}
		}
	}
	return &d, nil
}
````

`scenarios_catalog.go` có ba khối:
- khối 1: import;
- khối 2: comment `PathKey`, vì path giờ viết sẵn ở dạng escape;
- khối 3: `kichBanTheoIDs`, `chuKyBienThe`, `timKichBan` và `dungKichBanTheoID`.

Số chu kỳ được chọn vừa đủ để mọi id thật và mọi id seed đều được dùng ít nhất một lần: `max(⌈thật/16⌉, ⌈seed/2⌉)`.

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
package main

import "net/http"
````

bằng:

````go
package main

import (
	"fmt"
	"net/http"
	"strings"
)
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
// `req.path` thô của Express, không đổi khi có query hay khi StripSlashes
// đổi RoutePath).
````

bằng:

````go
// `req.path` thô của Express, không đổi khi có query hay khi StripSlashes
// đổi RoutePath). Path của kịch bản theo id viết sẵn ở dạng escape (`%7B`,
// `%FF`), nên trùng đúng EscapedPath mà server thấy.
````

Trong `test/shadow/trafficgen/scenarios_catalog.go`, thay:

````go
}

// catalog liệt kê mọi kịch bản có thể truyền qua -route. Lát 1a chỉ có
// categories-tree; lát sau thêm kịch bản khác (context khác, hoặc biến thể
// có login) bằng cách thêm một mục Scenario mới vào đây.
var catalog = map[string]Scenario{
	"categories-tree": categoriesTreeScenario,
}
````

bằng:

````go
}

// catalog liệt kê các kịch bản TĨNH (không cần -data) có thể truyền qua
// -route. Kịch bản đọc id nằm ở kichBanTheoIDs; timKichBan tra cả hai.
var catalog = map[string]Scenario{
	"categories-tree": categoriesTreeScenario,
}

// kichBanTheoID: kịch bản của một route có đúng một tham số id (spec SP1
// §11.A), dựng từ file -data (DuLieu) lúc chạy.
type kichBanTheoID struct {
	mau  string                // path; "{id}" là chỗ đặt segment id
	nhom func(NhomID) []string // nhóm id route này đọc
}

// kichBanTheoIDs: bốn route của lát 1b.1.
var kichBanTheoIDs = map[string]kichBanTheoID{
	"categories-breadcrumb":  {"/api/v1/categories/{id}/breadcrumb", func(n NhomID) []string { return n.Categories }},
	"categories-descendants": {"/api/v1/categories/{id}/descendants", func(n NhomID) []string { return n.Categories }},
	"shops-id":               {"/api/v1/shops/{id}", func(n NhomID) []string { return n.Shops }},
	"products-images":        {"/api/v1/products/{id}/images", func(n NhomID) []string { return n.Products }},
}

// chuKyBienThe: một chu kỳ 20 biến thể của kịch bản theo id. Mỗi chu kỳ phủ
// đủ 8 kiểu, nên -n ≥ 20 là phủ đủ. Id rác đúng 1/20 = 5% (spec §11.A: mỗi
// lần Nest trả 500 lại ghi một stack trace vào log); 16/20 slot dùng id thật,
// phần lớn trả 2xx, đủ cho ngưỡng "≥150 match có status Nest 2xx".
//   - get, head   : id thật; HEAD theo rule GET (P5).
//   - gach-cuoi   : id thật + "/" cuối.
//   - hoa         : UUID thật viết hoa (PG uuid_in nhận).
//   - ngoac       : "{uuid}" (PG uuid_in nhận), viết sẵn dạng escape %7B…%7D.
//   - seed        : id seed biên (seed-sp1b.sql), lần lượt từng id.
//   - rac         : "khong-phai-uuid" — 500 ở cả hai phía.
//   - ff          : segment "%FF" — 400 "Failed to decode param" (§11.4).
var chuKyBienThe = []string{
	"get", "head", "get", "gach-cuoi", "get", "hoa", "get", "ngoac", "get", "seed",
	"get", "head", "get", "rac", "get", "seed", "get", "hoa", "get", "ff",
}

// idRac là segment id không phải UUID của biến thể "rac".
const idRac = "khong-phai-uuid"

// timKichBan trả kịch bản theo tên -route: kịch bản tĩnh (catalog) không cần
// dữ liệu; kịch bản theo id (kichBanTheoIDs) dựng từ d.
func timKichBan(ten string, d *DuLieu) (Scenario, error) {
	if sc, ok := catalog[ten]; ok {
		return sc, nil
	}
	kb, ok := kichBanTheoIDs[ten]
	if !ok {
		return Scenario{}, fmt.Errorf("không có kịch bản %q trong catalog (xem scenarios_catalog.go)", ten)
	}
	if d == nil {
		return Scenario{}, fmt.Errorf("kịch bản %q đọc id từ file -data: sinh bằng scripts/trafficgen-data.sh rồi truyền -data <file>", ten)
	}
	return dungKichBanTheoID(ten, kb, d)
}

// dungKichBanTheoID dựng đủ số chu kỳ để mọi id thật và mọi id seed đều được
// dùng ít nhất một lần; id thật xoay vòng qua mọi slot dùng id thật, id seed
// xoay vòng qua các slot "seed".
func dungKichBanTheoID(ten string, kb kichBanTheoID, d *DuLieu) (Scenario, error) {
	thuc, seed := kb.nhom(d.NhomID), kb.nhom(d.Seed)
	if len(thuc) == 0 {
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có id thật cho route này", ten)
	}
	if len(seed) == 0 {
		return Scenario{}, fmt.Errorf("kịch bản %q: file -data không có id seed %s… — chạy scripts/seed-sp1b.sql "+
			"(spec §11.1) rồi sinh lại file bằng scripts/trafficgen-data.sh", ten, tienToSeed)
	}
	slotThuc, slotSeed := 0, 0
	for _, k := range chuKyBienThe {
		switch k {
		case "seed":
			slotSeed++
		case "rac", "ff":
		default:
			slotThuc++
		}
	}
	soChuKy := max((len(thuc)+slotThuc-1)/slotThuc, (len(seed)+slotSeed-1)/slotSeed)

	path := func(seg string) string { return strings.Replace(kb.mau, "{id}", seg, 1) }
	var vs []Variant
	iThuc, iSeed := 0, 0
	for range soChuKy {
		for _, k := range chuKyBienThe {
			v := Variant{Name: k, Method: http.MethodGet}
			switch k {
			case "seed":
				v.Path = path(seed[iSeed%len(seed)])
				iSeed++
			case "rac":
				v.Path = path(idRac)
			case "ff":
				v.Path = path("%FF")
			default:
				id := thuc[iThuc%len(thuc)]
				iThuc++
				switch k {
				case "head":
					v.Method = http.MethodHead
					v.Path = path(id)
				case "gach-cuoi":
					v.Path = path(id) + "/"
				case "hoa":
					v.Path = path(strings.ToUpper(id))
				case "ngoac":
					v.Path = path("%7B" + id + "%7D")
				default: // get
					v.Path = path(id)
				}
			}
			vs = append(vs, v)
		}
	}
	return Scenario{Name: ten, Variants: vs}, nil
}
````

`main.go` có ba khối: cờ `-data` (đọc file bằng `DocFileDuLieu`, lỗi thì exit 1), comment của `Run`, và chữ ký `Run` gọi `timKichBan`.

Trong `test/shadow/trafficgen/main.go`, thay:

````go
	ips := flag.Int("ips", 20, "số người dùng ảo — mỗi người một X-Forwarded-For cố định")
	flag.Parse()

	client := &http.Client{Timeout: 30 * time.Second}
	if _, err := Run(*proxy, *route, *n, *rps, *ips, client, os.Stdout); err != nil {
````

bằng:

````go
	ips := flag.Int("ips", 20, "số người dùng ảo — mỗi người một X-Forwarded-For cố định")
	data := flag.String("data", "", "file JSON do scripts/trafficgen-data.sh sinh; bắt buộc với kịch bản đọc id "+
		"(categories-breadcrumb, categories-descendants, shops-id, products-images)")
	flag.Parse()

	var d *DuLieu
	if *data != "" {
		var err error
		if d, err = DocFileDuLieu(*data); err != nil {
			fmt.Fprintln(os.Stderr, "trafficgen:", err)
			os.Exit(1)
		}
	}
	client := &http.Client{Timeout: 30 * time.Second}
	if _, err := Run(*proxy, *route, *n, *rps, *ips, d, client, os.Stdout); err != nil {
````

Trong `test/shadow/trafficgen/main.go`, thay:

````go
}

// Run tra catalog theo routeName, dựng lịch bắn bằng Schedule (hàm thuần,
````

bằng:

````go
}

// Run tra kịch bản theo routeName (timKichBan; kịch bản theo id dựng từ d,
// kịch bản tĩnh bỏ qua d), dựng lịch bắn bằng Schedule (hàm thuần,
````

Trong `test/shadow/trafficgen/main.go`, thay:

````go
// phiên shadow không được "thành công" khi proxy chết (spec §10.3 bước 4).
func Run(proxyURL, routeName string, n, rps, ips int, client *http.Client, out io.Writer) (map[int]int, error) {
	sc, ok := catalog[routeName]
	if !ok {
		return nil, fmt.Errorf("không có kịch bản %q trong catalog (xem scenarios_catalog.go)", routeName)
````

bằng:

````go
// phiên shadow không được "thành công" khi proxy chết (spec §10.3 bước 4).
func Run(proxyURL, routeName string, n, rps, ips int, d *DuLieu, client *http.Client, out io.Writer) (map[int]int, error) {
	sc, err := timKichBan(routeName, d)
	if err != nil {
		return nil, err
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/shadow/trafficgen/ -count=1 -race -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:

````
--- PASS: TestDocDuLieu_DocDuNhom (0.00s)
--- PASS: TestDocDuLieu_BaoLoi (0.00s)
--- PASS: TestRun_BanThatQuaHttptestServer (0.06s)
--- PASS: TestRun_KichBanTheoID_RequestLineDungDang (0.04s)
--- PASS: TestRun_KichBanTheoID_ThieuData (0.00s)
--- PASS: TestRun_KhongCoKichBan (0.00s)
--- PASS: TestRun_LoiTransport_TraLoi (0.01s)
--- PASS: TestCatalog_CategoriesTreeCoDuBienThe (0.00s)
--- PASS: TestVariant_PathKeyBoQuaQueryVaGiuDauCham (0.00s)
--- PASS: TestKichBanTheoID_PhuDuBienThe (0.00s)
--- PASS: TestKichBanTheoID_ThieuDuLieuBaoLoi (0.00s)
--- PASS: TestSchedule_TongSoRequestDungN (0.00s)
--- PASS: TestSchedule_PhuDuBienThe (0.00s)
--- PASS: TestSchedule_KhongVuotNhipThamSoKhacNghiet (0.00s)
--- PASS: TestSchedule_KhongVuotNhipThamSoRunbook (0.00s)
--- PASS: TestSchedule_RpsDuocTonTrongKhiKhongTacNghen (0.00s)
--- PASS: TestSchedule_TatDinh (0.00s)
--- PASS: TestIPForIndex_TatDinhVaKhacNhau (0.00s)
--- PASS: TestSchedule_KichBanTheoID_KhongVuotNhip (0.02s)
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	1.150s
````

- [ ] **Step 5: Script `trafficgen-data.sh`, chạy trên DB dev (chỉ đọc)**

Tạo script rồi chạy `chmod +x scripts/trafficgen-data.sh`. Script chạy một câu SELECT duy nhất qua `docker exec … psql`, với `default_transaction_read_only=on`. Tóm tắt và cảnh báo đi ra stderr bằng `python3`, vốn đã có sẵn vì `capture-golden.sh` cũng dùng; stdout chỉ có JSON.

Tạo `scripts/trafficgen-data.sh`:

````bash
#!/usr/bin/env bash
# scripts/trafficgen-data.sh > du-lieu.json
#
# In ra stdout file JSON cho cờ -data của test/shadow/trafficgen (spec SP1
# §11.1 "Dữ liệu cho trafficgen"). trafficgen không đọc DB: runbook chạy
# script này trước phiên shadow của các route lát 1b.1:
#   ./scripts/trafficgen-data.sh > /tmp/du-lieu.json
#   go run ./test/shadow/trafficgen -data /tmp/du-lieu.json -route shops-id ...
#
# CHỈ ĐỌC: một câu SELECT qua docker exec vào container ĐANG CHẠY, phiên psql
# đặt default_transaction_read_only=on. Không khởi động hay dừng container.
# Biến môi trường: PG_CONTAINER (mặc định flashsale_postgres), PG_USER (root),
# PG_DB (flashsale).
#
# Cấu trúc (test/shadow/trafficgen/dulieu.go đọc chặt, trường lạ là lỗi):
#   {"categories": [...], "shops": [...], "products": [...],
#    "seed": {"categories": [...], "shops": [...], "products": [...]}}
#   - Nhóm ngoài "seed": id THẬT, không mang tiền tố seed. categories: mọi
#     category (dev có 18). shops: 200 shop, products: 300 sản phẩm, chọn theo
#     md5(id) — trải đều trên bảng, và cùng DB thì cùng file.
#   - "seed": id seed biên của scripts/seed-sp1b.sql (tiền tố
#     5b1b0000-0000-7000-8000-). Seed chưa chạy thì các nhóm này rỗng: script
#     vẫn in JSON nhưng cảnh báo ra stderr, và trafficgen từ chối kịch bản
#     thiếu seed.
# Tóm tắt số id theo nhóm in ra stderr, để stdout chỉ có JSON.
set -euo pipefail

PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}

json=$(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' "$PG_CONTAINER" \
  psql -X -q -At -v ON_ERROR_STOP=1 -U "$PG_USER" -d "$PG_DB" -v seed='5b1b0000-0000-7000-8000-%' <<'SQL'
SELECT json_build_object(
  'categories', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                 FROM catalog.categories WHERE id::text NOT LIKE :'seed'),
  'shops', (SELECT coalesce(json_agg(id ORDER BY k), '[]')
            FROM (SELECT id, md5(id::text) AS k FROM catalog.shops
                  WHERE id::text NOT LIKE :'seed' ORDER BY k LIMIT 200) s),
  'products', (SELECT coalesce(json_agg(id ORDER BY k), '[]')
               FROM (SELECT id, md5(id::text) AS k FROM catalog.products
                     WHERE id::text NOT LIKE :'seed' ORDER BY k LIMIT 300) p),
  'seed', json_build_object(
    'categories', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                   FROM catalog.categories WHERE id::text LIKE :'seed'),
    'shops', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
              FROM catalog.shops WHERE id::text LIKE :'seed'),
    'products', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                 FROM catalog.products WHERE id::text LIKE :'seed')));
SQL
)
printf '%s\n' "$json"

python3 - "$json" <<'PY' >&2
import json
import sys

d = json.loads(sys.argv[1])
nhom = ('categories', 'shops', 'products')
print('trafficgen-data: ' + ' '.join(f'{k}={len(d[k])}' for k in nhom)
      + ' | seed: ' + ' '.join(f'{k}={len(d["seed"][k])}' for k in nhom))
thieu = [k for k in nhom if not d['seed'][k]]
if thieu:
    print(f'CẢNH BÁO: chưa có id seed cho {", ".join(thieu)} — chạy scripts/seed-sp1b.sql '
          '(spec §11.1); trafficgen từ chối kịch bản thiếu seed.')
PY
````

Run: `./scripts/trafficgen-data.sh > /tmp/du-lieu.json; echo "exit=$?"`
Expected. Seed Task 11 đã chạy; số id thật là của DB dev lúc viết plan:

````
trafficgen-data: categories=18 shops=200 products=300 | seed: categories=6 shops=4 products=4
exit=0
````

Nếu seed chưa chạy, dòng thứ hai của stderr là `CẢNH BÁO: chưa có id seed cho categories, shops, products — …`, và trafficgen sẽ từ chối các kịch bản theo id. Khi đó: dừng, chạy Task 11 Step chạy seed, rồi sinh lại file.

Kiểm nhanh file thật với Nest. Bước này **cần NestJS ở :8100**; nếu `:8100` không nghe thì dừng và hỏi chủ dự án. Lệnh bắn thẳng vào Nest, không qua proxy, 20 request GET/HEAD, trong đó có một id rác, nên Nest ghi một stack trace.

Run: `go run ./test/shadow/trafficgen -proxy http://localhost:8100 -data /tmp/du-lieu.json -route shops-id -n 20 -rps 20 -ips 5`
Expected. Một chu kỳ gồm 16 slot id thật (200), 2 slot seed (shop `…0101` status 0 và `…0102` status -1, cùng 404), 1 slot id rác (500) và 1 slot `%FF` (400):

````
trafficgen: kịch bản "shops-id", 20 request, 0 lỗi transport
  200: 16
  400: 1
  404: 2
  500: 1
````

Run: `go run ./test/shadow/trafficgen -route shops-id -n 20; echo "exit=$?"`
Expected: thiếu `-data` thì dừng trước khi bắn:

````
trafficgen: kịch bản "shops-id" đọc id từ file -data: sinh bằng scripts/trafficgen-data.sh rồi truyền -data <file>
exit status 1
exit=1
````

- [ ] **Step 6: Cổng + commit**

```bash
gofmt -l test/shadow/trafficgen/   # phải rỗng
go build ./... && make lint && make test
git add scripts/trafficgen-data.sh test/shadow/trafficgen/
git commit -F - <<'EOF'
feat(shadow): trafficgen -data và 4 kịch bản theo id của lát 1b.1

Task 12 (spec SP1 §11.1, §11.A):
- scripts/trafficgen-data.sh (psql chỉ đọc) in JSON: id thật theo nhóm
  categories/shops/products và id seed biên 5b1b… (seed-sp1b.sql); seed chưa
  có thì cảnh báo ra stderr.
- trafficgen: cờ -data, DocDuLieu đọc chặt (trường lạ, id không phải UUID chữ
  thường, lẫn nhóm seed/thật là lỗi). Kịch bản categories-breadcrumb,
  categories-descendants, shops-id, products-images dựng theo chu kỳ 20 biến
  thể: GET, HEAD, "/" cuối, UUID hoa, {uuid} (%7B…%7D), id seed, id rác (5%),
  %FF. Thiếu -data hoặc thiếu seed thì dừng trước khi bắn.
- Run nhận thêm *DuLieu; bộ lập lịch giữ nguyên, test nhịp (IP, path) phủ cả
  kịch bản mới. Test unit, không đọc DB.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make lint` in `OK: không có time.Now() lạc chỗ`. `make test` không có `FAIL`, và có dòng `ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen`. Task này không có integration test.

---

### Task 13: Route `GET /api/v1/categories/{id}/breadcrumb` (module `catalog/category`)

Route đầu tiên của lát 1b.1 theo thứ tự cắt (spec §11.0, §11.A; KS1b mảng Category, bản sửa C1 và C8). Service port `CategoryService.getBreadcrumb` (`category.service.ts:112-120`) bằng **đúng hai query như Prisma `include`**: Q1 closure theo `descendant_id`, `depth DESC`; Q2 category theo các ancestor id. Thứ tự cuối lấy từ Q1. Id đi dạng text rồi `::text::uuid` để PG `uuid_in` quyết định hợp lệ. Route lên `shadow` sau khi golden chụp thật từ Nest (kèm fixture) replay xanh trên router thật.

Hợp đồng Nest (KS1b mảng Category §3, và probe lại trên `:8100` lúc soạn plan, sau khi seed Task 11 đã nạp):

| Request (segment id) | Nest |
|---|---|
| lá iPhone `019ea7e7-7176-728b-b5a1-b1c3f825bf7a` | 200, 3 node root → lá, msg `Lấy breadcrumb thành công` |
| cùng id viết HOA, `{…}` thô, `%30…` (chữ `0` đầu bị encode), `/` cuối, HEAD | 200 như trên (HEAD thân rỗng) |
| uuid hợp lệ không có closure | 404 `Category không tồn tại` |
| `abc`, `tree` (`/categories/tree/breadcrumb`) | 500 `Internal server error` (22P02) |
| `%FF` | 400 `Failed to decode param '%FF'`, **không** có `X-Correlation-ID` |
| segment rỗng `//breadcrumb`, `//breadcrumb/` | 404 `Cannot GET <originalUrl>` |
| seed `…0401` (root có `icon_url`) / `…0402` (tắt, con 401) / `…0406` (sâu 4 tầng) | 200 với 1 / 2 / 4 node; `…0402` có `"isActive":false` |

Mỗi node có đúng 10 key `id, name, slug, iconUrl|null, level, position, parentId|null, isActive, createdAt, updatedAt` (không có `children`).

Quyết định khi soạn (đã chạy thật):
- **DTO `Category` riêng** (10 field như `Node`, không `Children`). `Node` của tree giữ nguyên để không đụng code và test của tree. Task 16 nhúng `*Category` vào `Descendant`.
- **Q1 rỗng thì không chạy Q2.** Nest vẫn chạy Q2 `IN (NULL)` rồi mới ném 404; khác biệt này không quan sát được qua HTTP.
- **Lỗi 404 kèm nguyên văn message**: kiểu `loiKhongTimThay` (string) có `Is(httpx.ErrNotFound)` và `UserMessage()`, theo mẫu `validationErr` của `httpx/decode.go`. Task 14–15 cần lỗi cùng dạng thì khai kiểu tương tự trong package của mình.
- **Fixture golden nguyên bảng** `[catalog.categories, catalog.category_closures]` (spec §11.6 cho phép với bảng nhỏ; 77 dòng INSERT, gồm cả seed `5b1b…`), không dùng dạng `WHERE`: ca 404 chỉ chứng minh Go lọc đúng khi bảng còn dòng khác. Mọi mục kèm fixture, kể cả ca không chạm DB (400, param rỗng), để `TestGoldenFixture_ReplayRouterThat` replay chúng trên router thật.
- **Replay golden lộ một lệch ở nền Task 7**: Nest trả 400 decode **không** có `X-Correlation-ID`, vì lỗi nằm ở chính lớp `forRoutes('*')` chứa `CorrelationIdMiddleware`. Spec §11.4 ghi đây là "giới hạn đã biết, header volatile mà golden không so", nhưng `soSanhHeaderGolden` so header hai chiều trừ `volatileHeaders` **của từng golden**, và golden `%FF` không có header đó. Golden là nguồn chân lý nên sửa Go: `DecodeSegments` gỡ header khi trả 400 (Step 10–11). Task 17 sửa câu tương ứng ở spec §11.4.
- `cmd/api/wire_catalog.go` **không đổi**: module `category` đã được mount từ lát 1a.

**Files:**
- Modify: `db/query/catalog/category.sql` (2 query mới)
- Sinh lại: `internal/catalog/internal/catalogdb/{category.sql.go,models.go}` (`make sqlc`, không sửa tay)
- Modify: `internal/catalog/category/{dto,service,handler,module}.go`
- Test: `internal/catalog/category/{service_test,handler_test,store_integration_test}.go`
- Test: `cmd/api/router_test.go` (`publicRoutes` + `TestRouter_Breadcrumb_KhopRouteVaParam`)
- Modify: `routes.yaml` (rule `shadow`), `test/golden/requests.yaml` (14 mục)
- Sinh bằng chụp thật: `test/golden/responses/categories-breadcrumb*.json`, `test/golden/fixtures/categories-breadcrumb*.sql` (14 + 14 file)
- Modify: `internal/platform/middleware/pathdecode.go`, test `pathdecode_test.go`

**Interfaces:**
- Consumes: `guard.Set.Public()` (có `middleware.DecodePathParams` ở đầu, Task 8); `middleware.DecodeSegments`, `httpx.WriteRouteNotFound` (Task 7); `httpx.Fail`, `httpx.WithErrSlot`, `httpx.ErrFrom` (Task 9); `proxy.Rule.Spec.ChiUnordered()` trong replay (Task 3–4); fixture và `scripts/capture-golden.sh` với `CHI_MUC` (Task 10); seed `5b1b0000-0000-7000-8000-00000000040{1..6}` trên DB dev (Task 11); `catalogdb.CatalogCategory`, `httpx.NewTime`, `testdb.TaoDatabaseCoSchema`, `poolTrang`, `jsonNest` (lát 1a).
- Produces:
  ````go
  // package catalogdb (sinh bởi sqlc)
  type CatalogCategoryClosure struct {
  	AncestorID   uuid.UUID
  	DescendantID uuid.UUID
  	Depth        int32
  }
  func (q *Queries) ListBreadcrumbClosures(ctx context.Context, id string) ([]CatalogCategoryClosure, error)
  func (q *Queries) ListCategoriesByIDs(ctx context.Context, ids []uuid.UUID) ([]CatalogCategory, error) // Q2 chung, Task 16 dùng lại

  // package category
  type Category struct { /* 10 field như Node, không Children */ }
  func taoCategory(r catalogdb.CatalogCategory) *Category // Task 16 dùng lại
  func (s *service) Breadcrumb(ctx context.Context, id string) ([]*Category, error)
  type loiKhongTimThay string // Is(httpx.ErrNotFound), UserMessage()
  const errCategoryKhongTonTai = loiKhongTimThay("Category không tồn tại")
  type categoryService interface { // handler.go; Task 16 thêm Descendants
  	Tree(ctx context.Context) ([]*Node, error)
  	Breadcrumb(ctx context.Context, id string) ([]*Category, error)
  }
  // store (service.go) thêm ListBreadcrumbClosures, ListCategoriesByIDs.
  // Test giả (Task 16 mở rộng): storeGia{rows, err, closures, errQ1, goi *nhatKyGoi},
  // nhatKyGoi{q1 []string; q2 [][]uuid.UUID}, serviceGia{nodes, bc, err, idNhan},
  // dongCat(n byte, ten string, cha *uuid.UUID), chenNhanh(t, pool, id, cha, ten, level), ptr[T].
  ````
  Route: `r.With(m.guards.Public()).Get("/categories/{id}/breadcrumb", m.h.breadcrumb)`. `routes.yaml`: `GET /api/v1/categories/{id}/breadcrumb → shadow`, đứng ngay sau rule tree.
  `DecodeSegments`: response 400 không còn header `X-Correlation-ID`.

#### Phần A — sqlc, service, handler, route (commit 1)

- [ ] **Step 1: Thêm query sqlc rồi sinh code**

Hai query cùng dạng SQL mà Prisma phát ra (KS1b mảng Category §2, §6.1). Bỏ `OFFSET 0`: không đổi plan (KS1b đã EXPLAIN). Q2 dùng `ANY(uuid[])` thay `IN ($1..$n)`: cùng tập dòng, và thứ tự Q2 không ảnh hưởng output.

Trong `db/query/catalog/category.sql`, thay:

````sql
ORDER BY level ASC, "position" ASC, name ASC;
````

bằng:

````sql
ORDER BY level ASC, "position" ASC, name ASC;

-- name: ListBreadcrumbClosures :many
-- GET /api/v1/categories/{id}/breadcrumb (spec SP1 §11.A) — Q1 của
-- getBreadcrumb (category.service.ts:113-117), cùng dạng SQL Prisma phát ra
-- (KS1b mảng Category §2): 3 cột của closure, lọc descendant_id, depth DESC
-- (root trước, chính node cuối). Mỗi (descendant_id, depth) chỉ một dòng nên
-- thứ tự tất định. id đi dạng TEXT rồi ép phía server: PG uuid_in quyết định
-- hợp lệ như Prisma (HOA, {…}, 32 hex liền → hợp lệ; "abc", "tree" → 22P02 →
-- 500). Bỏ OFFSET 0 của Prisma: không đổi plan (KS1b đã EXPLAIN).
SELECT ancestor_id, descendant_id, depth
FROM catalog.category_closures
WHERE descendant_id = sqlc.arg(id)::text::uuid
ORDER BY depth DESC;

-- name: ListCategoriesByIDs :many
-- Q2 chung của breadcrumb và descendants (category.service.ts:115 `include`):
-- Prisma phát `id IN ($1,…,$n)` không ORDER BY; ANY cho cùng tập dòng, và
-- thứ tự Q2 không ảnh hưởng output (service ghép theo thứ tự Q1).
SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
WHERE id = ANY(sqlc.arg(ids)::uuid[]);
````

Run: `make sqlc && git status --short && grep -n '^func (q \*Queries)' internal/catalog/internal/catalogdb/category.sql.go && sed -n '/type CatalogCategoryClosure/,/^}/p' internal/catalog/internal/catalogdb/models.go`
Expected:
````
find internal -type f -name '*.go' \
	-exec awk 'FNR == 1 && $0 == "// Code generated by sqlc. DO NOT EDIT." { print FILENAME } { nextfile }' {} + \
	| xargs rm -f --
sqlc generate
 M db/query/catalog/category.sql
 M internal/catalog/internal/catalogdb/category.sql.go
 M internal/catalog/internal/catalogdb/models.go
28:func (q *Queries) ListBreadcrumbClosures(ctx context.Context, id string) ([]CatalogCategoryClosure, error) {
57:func (q *Queries) ListCategoriesByIDs(ctx context.Context, ids []uuid.UUID) ([]CatalogCategory, error) {
101:func (q *Queries) ListCategoriesForTree(ctx context.Context) ([]CatalogCategory, error) {
type CatalogCategoryClosure struct {
	AncestorID   uuid.UUID
	DescendantID uuid.UUID
	Depth        int32
}
````

- [ ] **Step 2: Viết test đỏ**

(a) Service: store giả trả được Q1/Q2 và ghi tham số; 4 test khoá thứ tự theo Q1, 404 khi Q1 rỗng (không gọi Q2), phần tử `null` khi ancestor mất ở Q2, lỗi store ra 500.

Trong `internal/catalog/category/service_test.go`, thay:

````go
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
````

bằng:

````go
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
````

Trong `internal/catalog/category/service_test.go`, thay:

````go
type storeGia struct {
	rows []catalogdb.CatalogCategory
	err  error
}

func (s storeGia) ListCategoriesForTree(context.Context) ([]catalogdb.CatalogCategory, error) {
````

bằng:

````go
//   - ListCategoriesForTree và ListCategoriesByIDs (Q2) trả rows/err;
//   - ListBreadcrumbClosures (Q1) trả closures/errQ1;
//   - goi (nếu khác nil) ghi lại tham số của Q1, Q2 theo thứ tự gọi.
type storeGia struct {
	rows []catalogdb.CatalogCategory
	err  error

	closures []catalogdb.CatalogCategoryClosure
	errQ1    error
	goi      *nhatKyGoi
}

type nhatKyGoi struct {
	q1 []string
	q2 [][]uuid.UUID
}

func (s storeGia) ListCategoriesForTree(context.Context) ([]catalogdb.CatalogCategory, error) {
	return s.rows, s.err
}

func (s storeGia) ListBreadcrumbClosures(_ context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error) {
	if s.goi != nil {
		s.goi.q1 = append(s.goi.q1, id)
	}
	return s.closures, s.errQ1
}

func (s storeGia) ListCategoriesByIDs(_ context.Context, ids []uuid.UUID) ([]catalogdb.CatalogCategory, error) {
	if s.goi != nil {
		s.goi.q2 = append(s.goi.q2, ids)
	}
````

Trong `internal/catalog/category/service_test.go`, thay:

````go
		t.Fatalf("cây = %s, muốn gốc → con → cháu", jsonNest(t, nodes))
	}
}
````

bằng:

````go
		t.Fatalf("cây = %s, muốn gốc → con → cháu", jsonNest(t, nodes))
	}
}

// ---------------------------------------------------------------------------
// Breadcrumb (spec SP1 §11.A; KS1b mảng Category §2, §6.2, bản sửa C1).

// dongCat dựng một dòng catalog.categories cho store giả: id theo byte cuối,
// thời gian có mili giây để khoá định dạng httpx.Time.
func dongCat(n byte, ten string, cha *uuid.UUID) catalogdb.CatalogCategory {
	return catalogdb.CatalogCategory{
		ID: uuid.UUID{0: 0x5b, 15: n}, Name: ten, Slug: "slug-" + ten, Level: int32(n),
		ParentID: cha, IsActive: true,
		CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, int(n)*1_000_000, time.UTC),
		UpdatedAt: time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
	}
}

// Thứ tự output là thứ tự Q1 (depth DESC: root → chính node), KHÔNG phải thứ
// tự Q2: getBreadcrumb map theo closures (category.service.ts:119), còn Q2
// của Prisma không ORDER BY. Q1 nhận NGUYÊN chuỗi id (PG quyết định hợp lệ),
// Q2 nhận ancestor id theo đúng thứ tự Q1.
func TestBreadcrumb_ThuTuTheoQ1KhongTheoQ2(t *testing.T) {
	a := dongCat(1, "a", nil)
	b := dongCat(2, "b", &a.ID)
	c := dongCat(3, "c", &b.ID)
	goi := &nhatKyGoi{}
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{
			{AncestorID: a.ID, DescendantID: c.ID, Depth: 2},
			{AncestorID: b.ID, DescendantID: c.ID, Depth: 1},
			{AncestorID: c.ID, DescendantID: c.ID, Depth: 0},
		},
		rows: []catalogdb.CatalogCategory{c, a, b}, // Q2 trả lộn thứ tự
		goi:  goi,
	}
	const id = "{5B000000-0000-0000-0000-000000000003}"
	out, err := newService(st).Breadcrumb(context.Background(), id)
	if err != nil {
		t.Fatalf("Breadcrumb: %v", err)
	}
	var ten []string
	for _, n := range out {
		ten = append(ten, n.Name)
	}
	if strings.Join(ten, ",") != "a,b,c" {
		t.Errorf("thứ tự = %v, muốn [a b c] theo Q1", ten)
	}
	if len(goi.q1) != 1 || goi.q1[0] != id {
		t.Errorf("Q1 nhận %q, muốn đúng một lần %q", goi.q1, id)
	}
	if len(goi.q2) != 1 || !slices.Equal(goi.q2[0], []uuid.UUID{a.ID, b.ID, c.ID}) {
		t.Errorf("Q2 nhận %v, muốn một lần [a b c] theo thứ tự Q1", goi.q2)
	}
	want := `{"id":"5b000000-0000-0000-0000-000000000002","name":"b","slug":"slug-b","iconUrl":null,"level":2,` +
		`"position":0,"parentId":"5b000000-0000-0000-0000-000000000001","isActive":true,` +
		`"createdAt":"2026-09-19T09:00:00.002Z","updatedAt":"2026-09-19T09:00:01.000Z"}`
	if got := jsonNest(t, out[1]); got != want {
		t.Errorf("node b:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Q1 rỗng (uuid hợp lệ nhưng không có closure) ⇒ NotFoundException('Category
// không tồn tại') của category.service.ts:118 ⇒ 404 đúng msg. Nest vẫn chạy Q2
// `IN (NULL)` rồi mới ném; Go bỏ Q2 vì không quan sát được qua HTTP.
func TestBreadcrumb_Q1Rong_404CategoryKhongTonTai(t *testing.T) {
	goi := &nhatKyGoi{}
	out, err := newService(storeGia{goi: goi}).Breadcrumb(context.Background(), "00000000-0000-0000-0000-000000000000")
	if err == nil {
		t.Fatalf("Breadcrumb = %v, muốn lỗi 404", out)
	}
	if status, msg := httpx.StatusFor(err); status != 404 || msg != "Category không tồn tại" {
		t.Errorf("StatusFor = %d %q, muốn 404 \"Category không tồn tại\"", status, msg)
	}
	if len(goi.q2) != 0 {
		t.Errorf("Q2 được gọi %d lần khi Q1 rỗng", len(goi.q2))
	}
}

// Ancestor có trong Q1 mà mất ở Q2 (category bị xoá giữa hai query — Nest
// không chạy chung transaction) ⇒ phần tử null, như `closures.map(c =>
// c.ancestor)` với ancestor undefined (KS1b bản sửa C1, C2).
func TestBreadcrumb_AncestorMatOQ2_PhanTuNull(t *testing.T) {
	a := dongCat(1, "a", nil)
	b := dongCat(2, "b", &a.ID)
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{
			{AncestorID: a.ID, DescendantID: b.ID, Depth: 1},
			{AncestorID: b.ID, DescendantID: b.ID, Depth: 0},
		},
		rows: []catalogdb.CatalogCategory{b},
	}
	out, err := newService(st).Breadcrumb(context.Background(), b.ID.String())
	if err != nil {
		t.Fatalf("Breadcrumb: %v", err)
	}
	if got := jsonNest(t, out); !strings.HasPrefix(got, `[null,{"id":"5b000000-0000-0000-0000-000000000002",`) {
		t.Errorf("JSON = %s, muốn [null,{b}]", got)
	}
}

// Lỗi của Q1 (vd 22P02 khi id không phải uuid) hay Q2 đi thẳng lên (bọc %w):
// không phải sentinel nào ⇒ 500 "Internal server error" như Prisma ném lỗi thô.
func TestBreadcrumb_LoiStoreDiLen500(t *testing.T) {
	goc := errors.New("pg sập")
	a := dongCat(1, "a", nil)
	q1 := []catalogdb.CatalogCategoryClosure{{AncestorID: a.ID, DescendantID: a.ID}}
	for ten, st := range map[string]storeGia{
		"Q1": {errQ1: goc},
		"Q2": {closures: q1, err: goc},
	} {
		t.Run(ten, func(t *testing.T) {
			_, err := newService(st).Breadcrumb(context.Background(), "abc")
			if !errors.Is(err, goc) {
				t.Fatalf("err = %v, muốn bọc lỗi gốc", err)
			}
			if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
				t.Errorf("StatusFor = %d %q, muốn 500", status, msg)
			}
		})
	}
}
````

(b) Handler: `treeGia` đổi tên thành `serviceGia` (handler giờ cần `Tree` và `Breadcrumb`); 3 test envelope 200 / 404 / 500 kèm slot lỗi.

Trong `internal/catalog/category/handler_test.go`, thay:

````go
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

type treeGia struct {
	nodes []*Node
	err   error
}

func (s treeGia) Tree(context.Context) ([]*Node, error) { return s.nodes, s.err }

func goiTree(svc treeService) *httptest.ResponseRecorder {
````

bằng:

````go
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// serviceGia thay service thật cho handler: Tree trả nodes/err, Breadcrumb
// trả bc/err và ghi id nhận được vào *idNhan (nếu khác nil).
type serviceGia struct {
	nodes  []*Node
	bc     []*Category
	err    error
	idNhan *string
}

func (s serviceGia) Tree(context.Context) ([]*Node, error) { return s.nodes, s.err }

func (s serviceGia) Breadcrumb(_ context.Context, id string) ([]*Category, error) {
	if s.idNhan != nil {
		*s.idNhan = id
	}
	return s.bc, s.err
}

func goiTree(svc categoryService) *httptest.ResponseRecorder {
````

Trong `internal/catalog/category/handler_test.go`, thay:

````go
	rec := goiTree(treeGia{nodes: []*Node{n}})
````

bằng:

````go
	rec := goiTree(serviceGia{nodes: []*Node{n}})
````

Trong `internal/catalog/category/handler_test.go`, thay:

````go
	rec := goiTree(treeGia{nodes: []*Node{}})
````

bằng:

````go
	rec := goiTree(serviceGia{nodes: []*Node{}})
````

Trong `internal/catalog/category/handler_test.go`, thay:

````go
	rec := goiTree(treeGia{err: errors.New("pg sập")})
````

bằng:

````go
	rec := goiTree(serviceGia{err: errors.New("pg sập")})
````

Trong `internal/catalog/category/handler_test.go`, thay:

````go
	newHandler(treeGia{err: loi}).tree(rec, req)
````

bằng:

````go
	newHandler(serviceGia{err: loi}).tree(rec, req)
````

Trong `internal/catalog/category/handler_test.go`, thay:

````go
	rec := goiTree(treeGia{nodes: []*Node{a}})
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
}
````

bằng:

````go
	rec := goiTree(serviceGia{nodes: []*Node{a}})
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
}

// goiBreadcrumb gọi handler với param id đặt sẵn trong route context của chi,
// như sau DecodePathParams (id đã decode đúng một lần, không rỗng).
func goiBreadcrumb(svc categoryService, id string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/x/breadcrumb", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).breadcrumb(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (category.controller.ts:38);
// mỗi phần tử 10 key như tree nhưng KHÔNG có children; phần tử nil ra null.
// id đi NGUYÊN tới service (không uuid.Parse — spec §11.A).
func TestHandlerBreadcrumb_200Envelope(t *testing.T) {
	c := &Category{
		ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000401"), Name: "Có icon", Slug: "co-icon",
		IconURL: ptr("https://cdn.example/a.png"), Level: 0, Position: 3, IsActive: false,
		CreatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 401_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)),
	}
	var id string
	rec, _ := goiBreadcrumb(serviceGia{bc: []*Category{nil, c}, idNhan: &id}, "{5B1B0000-0000-7000-8000-000000000401}")

	want := `{"success":true,"data":[null,{"id":"5b1b0000-0000-7000-8000-000000000401","name":"Có icon","slug":"co-icon",` +
		`"iconUrl":"https://cdn.example/a.png","level":0,"position":3,"parentId":null,"isActive":false,` +
		`"createdAt":"2026-09-19T09:00:00.401Z","updatedAt":"2026-09-19T09:00:00.000Z"}],"msg":"Lấy breadcrumb thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "{5B1B0000-0000-7000-8000-000000000401}" {
		t.Errorf("service nhận id %q, muốn nguyên chuỗi param", id)
	}
}

// Q1 rỗng ⇒ 404 "Category không tồn tại" (category.service.ts:118). Lỗi dưới
// 500 là hợp đồng HTTP bình thường: không cất vào slot của AccessLog.
func TestHandlerBreadcrumb_404CategoryKhongTonTai(t *testing.T) {
	rec, req := goiBreadcrumb(serviceGia{err: errCategoryKhongTonTai}, "00000000-0000-0000-0000-000000000000")
	want := `{"success":false,"data":null,"msg":"Category không tồn tại"}`
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22P02 với id "abc") ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerBreadcrumb_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiBreadcrumb(serviceGia{err: loi}, "abc")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}

func ptr[T any](v T) *T { return &v }
````

(c) Store trên PG thật: chuỗi 4 tầng với 4 dạng id PG nhận, 404 và 22P02.

Trong `internal/catalog/category/store_integration_test.go`, thay:

````go
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
````

bằng:

````go
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
````

Trong `internal/catalog/category/store_integration_test.go`, thay:

````go
		t.Errorf("node gốc:\n  Go   = %s\n  muốn = %s", b, want)
	}
}
````

bằng:

````go
		t.Errorf("node gốc:\n  Go   = %s\n  muốn = %s", b, want)
	}
}

// chenNhanh chèn một category con của cha (uuid.Nil ⇒ root) kèm đủ dòng
// catalog.category_closures như CategoryService.create (category.service.ts:
// 51-58): self depth 0 và mỗi tổ tiên của cha với depth + 1.
func chenNhanh(t *testing.T, pool *pgxpool.Pool, id, cha uuid.UUID, ten string, level int32) {
	t.Helper()
	ctx := context.Background()
	var chaID *uuid.UUID
	if cha != uuid.Nil {
		chaID = &cha
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.categories
		(id, name, slug, level, "position", parent_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 0, $5, '2026-09-19 09:00:00.12', '2026-09-19 09:00:01')`,
		id, ten, "slug-"+id.String()[:8]+"-"+string(rune('a'+level)), level, chaID); err != nil {
		t.Fatalf("chèn %q: %v", ten, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.category_closures (ancestor_id, descendant_id, depth)
		SELECT $1::uuid, $1::uuid, 0
		UNION ALL
		SELECT ancestor_id, $1::uuid, depth + 1 FROM catalog.category_closures WHERE descendant_id = $2::uuid`,
		id, chaID); err != nil {
		t.Fatalf("closure của %q: %v", ten, err)
	}
}

// Breadcrumb trên PG thật (spec SP1 §11.A): chuỗi 4 tầng ra root → chính node
// (Q1 depth DESC), []uuid.UUID của Q2 mã hoá được sang uuid[] (pgxuuid của
// pg.New), và id đi dạng text để PG uuid_in quyết định: HOA, {…}, 32 hex liền
// đều hợp lệ như Nest (KS1b bản sửa C5).
func TestStore_Breadcrumb_ChuoiBonTangVaDangID(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	cha := uuid.Nil
	for i, id := range ids {
		chenNhanh(t, pool, id, cha, "Tầng "+string(rune('1'+i)), int32(i))
		cha = id
	}
	// Nhánh khác cùng gốc: không được lọt vào breadcrumb của lá.
	chenNhanh(t, pool, uuid.New(), ids[0], "Nhánh khác", 1)

	la := ids[3].String()
	for _, tc := range []struct{ ten, id string }{
		{"thuong", la},
		{"HOA", strings.ToUpper(la)},
		{"ngoac-nhon", "{" + la + "}"},
		{"hex32-lien", strings.ReplaceAll(la, "-", "")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			out, err := svc.Breadcrumb(context.Background(), tc.id)
			if err != nil {
				t.Fatalf("Breadcrumb(%q): %v", tc.id, err)
			}
			var got []uuid.UUID
			for _, n := range out {
				if n == nil {
					t.Fatalf("phần tử nil trong %s", jsonNest(t, out))
				}
				got = append(got, n.ID)
			}
			if !slices.Equal(got, ids) {
				t.Errorf("breadcrumb = %v, muốn %v (root → lá)", got, ids)
			}
		})
	}

	out, err := svc.Breadcrumb(context.Background(), la)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"` + ids[1].String() + `","name":"Tầng 2","slug":"slug-` + ids[1].String()[:8] + `-b","iconUrl":null,` +
		`"level":1,"position":0,"parentId":"` + ids[0].String() + `","isActive":true,` +
		`"createdAt":"2026-09-19T09:00:00.120Z","updatedAt":"2026-09-19T09:00:01.000Z"}`
	if got := jsonNest(t, out[1]); got != want {
		t.Errorf("node tầng 2:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// uuid hợp lệ nhưng không có closure (kể cả nil uuid) ⇒ 404 "Category không
// tồn tại"; id PG không nhận ("abc", "tree", "urn:uuid:…", khoảng trắng) ⇒
// lỗi 22P02 của Q1 đi lên thành 500 (KS1b bản sửa C1, C5).
func TestStore_Breadcrumb_404Va22P02(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	for _, id := range []string{uuid.New().String(), "00000000-0000-0000-0000-000000000000"} {
		_, err := svc.Breadcrumb(context.Background(), id)
		if status, msg := httpx.StatusFor(err); status != 404 || msg != "Category không tồn tại" {
			t.Errorf("Breadcrumb(%q): err=%v ⇒ %d %q, muốn 404 \"Category không tồn tại\"", id, err, status, msg)
		}
	}
	for _, id := range []string{"abc", "tree", "urn:uuid:" + uuid.New().String(), " " + uuid.New().String()} {
		_, err := svc.Breadcrumb(context.Background(), id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
			t.Errorf("Breadcrumb(%q): err=%v, muốn PgError 22P02", id, err)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("Breadcrumb(%q): %d %q, muốn 500", id, status, msg)
		}
	}
}
````

(d) Router thật: `publicRoutes` thêm pattern kèm bằng chứng `@Public()`, và test khoá chi backtrack `tree` sang `{id}`, param rỗng 404, `%FF` 400.

Trong `cmd/api/router_test.go`, thay:

````go
	"GET /api/v1/categories/tree": "modules/category/category.controller.ts:19-25 @Get('tree') @Public() getTree()",
````

bằng:

````go
	"GET /api/v1/categories/tree":            "modules/category/category.controller.ts:19-25 @Get('tree') @Public() getTree()",
	"GET /api/v1/categories/{id}/breadcrumb": "modules/category/category.controller.ts:35-41 @Get(':id/breadcrumb') @Public() getBreadcrumb()",
````

Trong `cmd/api/router_test.go`, thay:

````go
// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

bằng:

````go
// Route breadcrumb trên router THẬT, không hạ tầng (spec SP1 §11.A; KS1b mảng
// Category §5, bản sửa C6, C7). Mọi status + msg đã probe trên Nest :8100.
//   - chi backtrack từ static "tree" sang {id}, như Nest coi "tree" là :id:
//     /categories/tree/breadcrumb vào route breadcrumb (golden: 500 do 22P02),
//     còn /categories/tree vẫn là route tree.
//   - param rỗng ⇒ 404 "Cannot GET <originalUrl>" của DecodePathParams, TRƯỚC
//     Limiter: testDeps có Redis nil, chạm Limiter là panic ⇒ 500.
//   - "%FF" ⇒ 400 của DecodeSegments, trước khi so route.
func TestRouter_Breadcrumb_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/categories/tree/breadcrumb": "/api/v1/categories/{id}/breadcrumb",
		"/api/v1/categories/tree":            "/api/v1/categories/tree",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/categories//breadcrumb", http.StatusNotFound, "Cannot GET /api/v1/categories//breadcrumb"},
		{"/api/v1/categories//breadcrumb/", http.StatusNotFound, "Cannot GET /api/v1/categories//breadcrumb/"},
		{"/api/v1/categories/%FF/breadcrumb", http.StatusBadRequest, "Failed to decode param '%FF'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

- [ ] **Step 3: Chạy test, thấy đỏ**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/category/ ./cmd/api/ -count=1`
Expected (`gofmt -l` không in gì; thứ tự các dòng log `không token → …` đổi theo lần chạy):
````
# github.com/ddevtk/flash-sale-golang/internal/catalog/category [github.com/ddevtk/flash-sale-golang/internal/catalog/category.test]
internal/catalog/category/handler_test.go:21:12: undefined: Category
internal/catalog/category/handler_test.go:28:66: undefined: Category
internal/catalog/category/handler_test.go:35:18: undefined: categoryService
internal/catalog/category/handler_test.go:119:24: undefined: categoryService
internal/catalog/category/handler_test.go:125:18: newHandler(svc).breadcrumb undefined (type *handler has no field or method breadcrumb)
internal/catalog/category/handler_test.go:133:8: undefined: Category
internal/catalog/category/handler_test.go:140:44: undefined: Category
internal/catalog/category/handler_test.go:156:44: undefined: errCategoryKhongTonTai
internal/catalog/category/service_test.go:221:29: newService(st).Breadcrumb undefined (type *service has no field or method Breadcrumb)
internal/catalog/category/service_test.go:251:45: newService(storeGia{…}).Breadcrumb undefined (type *service has no field or method Breadcrumb)
internal/catalog/category/service_test.go:251:45: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/category [build failed]
--- FAIL: TestRouter_RouteKhongPublicTra401 (0.00s)
    router_test.go:413: 5 route chi, 5 public, 0 route không public được gọi không token
    router_test.go:421: publicRoutes có "GET /api/v1/categories/{id}/breadcrumb" nhưng router không có route này — xoá mục thừa
--- FAIL: TestRouter_RoutePublicKhongTra401 (0.00s)
    router_test.go:445: GET /api/v1/metrics không token → 200
    router_test.go:445: GET /api/v1/categories/tree không token → 500
    router_test.go:442: publicRoutes có "GET /api/v1/categories/{id}/breadcrumb" nhưng test không gọi được route này
    router_test.go:445: GET /api/v1/health/live không token → 200
    router_test.go:445: GET /api/v1/health/ready không token → 500
    router_test.go:445: GET /api/v1/health không token → 500
--- FAIL: TestRouter_Breadcrumb_KhopRouteVaParam (0.00s)
    router_test.go:894: GET /api/v1/categories/tree/breadcrumb khớp pattern "", muốn "/api/v1/categories/{id}/breadcrumb"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.764s
FAIL
````
Ba subtest của `TestRouter_Breadcrumb_KhopRouteVaParam` (param rỗng, `%FF`) đã xanh ngay từ giờ: chúng khoá hành vi của nền Task 7–8, để route mới không làm hỏng nó.

- [ ] **Step 4: Cài đặt**

(a) DTO:

Trong `internal/catalog/category/dto.go`, thay:

````go
}
````

bằng:

````go
}

// Category là một phần tử của GET /api/v1/categories/{id}/breadcrumb (spec
// SP1 §11.A): getBreadcrumb trả NGUYÊN dòng Prisma `c.ancestor`
// (category.service.ts:119), nên đúng 10 field của Node — cùng thứ tự, cùng
// tag, cùng quy ước null/httpx.Time — và KHÔNG có children. Breadcrumb là
// []*Category: phần tử nil ra null như ancestor undefined của Nest.
type Category struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
	IconURL   *string    `json:"iconUrl"`
	Level     int32      `json:"level"`
	Position  int32      `json:"position"`
	ParentID  *uuid.UUID `json:"parentId"`
	IsActive  bool       `json:"isActive"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
}
````

(b) Service:

Trong `internal/catalog/category/service.go`, thay:

````go
	ListCategoriesForTree(ctx context.Context) ([]catalogdb.CatalogCategory, error)
````

bằng:

````go
	ListCategoriesForTree(ctx context.Context) ([]catalogdb.CatalogCategory, error)
	ListBreadcrumbClosures(ctx context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error)
	ListCategoriesByIDs(ctx context.Context, ids []uuid.UUID) ([]catalogdb.CatalogCategory, error)
````

Trong `internal/catalog/category/service.go`, thay:

````go
	return roots
}
````

bằng:

````go
	return roots
}

// loiKhongTimThay là NotFoundException của Nest kèm nguyên văn message: Is
// cho StatusFor ra 404, UserMessage thay câu chung (mẫu validationErr của
// httpx/decode.go).
type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errCategoryKhongTonTai: NotFoundException('Category không tồn tại') của
// category.service.ts:118 (KS1b bản sửa C4, đã probe).
const errCategoryKhongTonTai = loiKhongTimThay("Category không tồn tại")

// Breadcrumb port CategoryService.getBreadcrumb (category.service.ts:112-120),
// đúng hai query như Prisma `include` (KS1b mảng Category §2, bản sửa C1):
//   - Q1 closure theo descendant_id, depth DESC. id là chuỗi NGUYÊN (đã decode
//     một lần bởi DecodePathParams): PG uuid_in quyết định hợp lệ, id rác ra
//     22P02 ⇒ 500 như Nest (spec §11.A — không uuid.Parse).
//   - Q1 rỗng ⇒ 404 "Category không tồn tại". Nest vẫn chạy Q2 `IN (NULL)`
//     trước khi ném; Go bỏ Q2 vì không quan sát được qua HTTP.
//   - Q2 lấy category theo các ancestor id; thứ tự output lấy từ Q1 (Nest map
//     theo closures), KHÔNG sort trong Go. Ancestor có ở Q1 mà mất ở Q2 (bị
//     xoá giữa hai query — Nest không chạy chung transaction) ⇒ phần tử nil,
//     JSON null như Nest.
func (s *service) Breadcrumb(ctx context.Context, id string) ([]*Category, error) {
	closures, err := s.q.ListBreadcrumbClosures(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("closure của breadcrumb: %w", err)
	}
	if len(closures) == 0 {
		return nil, errCategoryKhongTonTai
	}
	ids := make([]uuid.UUID, len(closures))
	for i, c := range closures {
		ids[i] = c.AncestorID
	}
	rows, err := s.q.ListCategoriesByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("category của breadcrumb: %w", err)
	}
	theoID := make(map[uuid.UUID]*Category, len(rows))
	for _, r := range rows {
		theoID[r.ID] = taoCategory(r)
	}
	out := make([]*Category, len(closures))
	for i, c := range closures {
		out[i] = theoID[c.AncestorID]
	}
	return out, nil
}

// taoCategory đổi một dòng sqlc sang DTO 10 field.
func taoCategory(r catalogdb.CatalogCategory) *Category {
	return &Category{
		ID: r.ID, Name: r.Name, Slug: r.Slug, IconURL: r.IconUrl,
		Level: r.Level, Position: r.Position, ParentID: r.ParentID, IsActive: r.IsActive,
		CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
	}
}
````

(c) Handler:

Trong `internal/catalog/category/handler.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgTree khớp @ResponseMessage của category.controller.ts:22.
const msgTree = "Lấy cây category thành công"

// treeService là phần service mà handler cần.
type treeService interface {
	Tree(ctx context.Context) ([]*Node, error)
}

type handler struct{ svc treeService }

func newHandler(svc treeService) *handler { return &handler{svc: svc} }
````

bằng:

````go
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msg khớp @ResponseMessage của category.controller.ts:22 (tree) và :38
// (breadcrumb).
const (
	msgTree       = "Lấy cây category thành công"
	msgBreadcrumb = "Lấy breadcrumb thành công"
)

// categoryService là phần service mà handler cần.
type categoryService interface {
	Tree(ctx context.Context) ([]*Node, error)
	Breadcrumb(ctx context.Context, id string) ([]*Category, error)
}

type handler struct{ svc categoryService }

func newHandler(svc categoryService) *handler { return &handler{svc: svc} }
````

Trong `internal/catalog/category/handler.go`, thay:

````go
	httpx.WriteOK(w, nodes, msgTree)
}
````

bằng:

````go
	httpx.WriteOK(w, nodes, msgTree)
}

// breadcrumb: GET /api/v1/categories/{id}/breadcrumb (category.controller.ts:
// 35-41, @Public(), không pipe). id đã được DecodePathParams (đầu
// guard.Set.Public) decode đúng một lần và không rỗng; handler chuyển NGUYÊN
// cho service — PG quyết định hợp lệ (spec §11.A).
func (h *handler) breadcrumb(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.svc.Breadcrumb(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, nodes, msgBreadcrumb)
}
````

(d) Mount:

Trong `internal/catalog/category/module.go`, thay:

````go
// Mỗi route bọc đúng một guard (spec §7.4): tree là @Public() bên Nest ⇒
// Public() (chỉ RateLimit theo IP).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/categories/tree", m.h.tree)
````

bằng:

````go
// Mỗi route bọc đúng một guard (spec §7.4): tree và breadcrumb là @Public()
// bên Nest ⇒ Public() (DecodePathParams rồi chỉ RateLimit theo IP).
//
// "tree" khai trước "{id}/breadcrumb" như Nest (category.controller.ts:19,
// 35); chi vẫn backtrack /categories/tree/breadcrumb sang {id}="tree" — khớp
// Nest, cả hai trả 500 (spec §11.A).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/categories/tree", m.h.tree)
	r.With(m.guards.Public()).Get("/categories/{id}/breadcrumb", m.h.breadcrumb)
````

- [ ] **Step 5: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/category/ ./cmd/api/ -count=1 -run 'Breadcrumb|TestRouter_Route' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected (`gofmt -l` không in gì):
````
--- PASS: TestHandlerBreadcrumb_200Envelope (0.00s)
--- PASS: TestHandlerBreadcrumb_404CategoryKhongTonTai (0.00s)
--- PASS: TestHandlerBreadcrumb_LoiService500_CatLoiChoAccessLog (0.00s)
--- PASS: TestBreadcrumb_ThuTuTheoQ1KhongTheoQ2 (0.00s)
--- PASS: TestBreadcrumb_Q1Rong_404CategoryKhongTonTai (0.00s)
--- PASS: TestBreadcrumb_AncestorMatOQ2_PhanTuNull (0.00s)
--- PASS: TestBreadcrumb_LoiStoreDiLen500 (0.00s)
    --- PASS: TestBreadcrumb_LoiStoreDiLen500/Q1 (0.00s)
    --- PASS: TestBreadcrumb_LoiStoreDiLen500/Q2 (0.00s)
--- SKIP: TestStore_Breadcrumb_ChuoiBonTangVaDangID (0.00s)
--- SKIP: TestStore_Breadcrumb_404Va22P02 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	0.004s
--- PASS: TestRouter_RouteKhongPublicTra401 (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401 (0.00s)
--- PASS: TestRouter_RouteKhongPublicTra401_BatDuocRouteThieuAuthn (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401_BatDuocRoutePublicGanAuthn (0.00s)
--- PASS: TestRouter_Breadcrumb_KhopRouteVaParam (0.00s)
    --- PASS: TestRouter_Breadcrumb_KhopRouteVaParam//api/v1/categories//breadcrumb (0.00s)
    --- PASS: TestRouter_Breadcrumb_KhopRouteVaParam//api/v1/categories//breadcrumb/ (0.00s)
    --- PASS: TestRouter_Breadcrumb_KhopRouteVaParam//api/v1/categories/%FF/breadcrumb (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.008s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./internal/catalog/category/ -count=1 -run 'TestStore' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestStore_BangRong_CayRong (0.48s)
--- PASS: TestStore_TenTiengViet_ThuTuTheoCollationPG (0.50s)
--- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID (0.50s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/thuong (0.00s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/HOA (0.00s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/ngoac-nhon (0.00s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/hex32-lien (0.00s)
--- PASS: TestStore_Breadcrumb_404Va22P02 (0.47s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	1.953s
````

- [ ] **Step 6: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add db/query/catalog/category.sql internal/catalog/internal/catalogdb/ internal/catalog/category/ cmd/api/router_test.go
git commit -F - <<'EOF'
feat(catalog): route GET /categories/{id}/breadcrumb — hai query như Prisma, thứ tự theo Q1

- sqlc: ListBreadcrumbClosures (Q1, id dạng text rồi ::uuid, depth DESC) và
  ListCategoriesByIDs (Q2 chung với descendants, ANY uuid[]).
- service.Breadcrumb: Q1 rỗng ⇒ 404 "Category không tồn tại"; ghép theo thứ
  tự Q1, ancestor mất ở Q2 ⇒ null; không uuid.Parse, không sort trong Go.
- DTO Category 10 field (không children); handler dùng httpx.Fail.
- Mount với guard.Public(); publicRoutes kèm bằng chứng @Public()
  (category.controller.ts:35-41); router test khoá chi backtrack "tree" sang
  {id}, param rỗng 404 và %FF 400.
- store_integration_test: chuỗi 4 tầng, id HOA/{…}/hex32, 404 và 22P02.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected: `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`; `make test` có 25 package `ok`, 0 FAIL; `make test-int` có 20 package `ok`, 0 FAIL (259 dòng `--- PASS` ở mức top-level, 1 `--- SKIP` là `TestAuthn_TokenNestJS_GoVerifyDuoc` do `env -u RUN_CROSS_BACKEND`); `make sqlc-drift` exit 0, không in dòng `drift:`.

#### Phần B — golden thật, rule shadow (commit 2)

- [ ] **Step 7: Rule shadow và mục golden, thấy đỏ**

Rule đứng ngay sau tree. Breadcrumb tất định (mỗi `(descendant_id, depth)` đúng một dòng closure) nên không khai `unordered`.

Trong `routes.yaml`, thay:

````yaml
  mode: go
````

bằng:

````yaml
  mode: go
# SP1 lát 1b.1 (spec §11.A), thứ tự cắt: breadcrumb → shops/{id} → images →
# descendants; mỗi route qua shadow rồi mới go. Breadcrumb tất định (mỗi
# (descendant_id, depth) một dòng closure) nên không khai unordered.
- match: "GET /api/v1/categories/{id}/breadcrumb"
  mode: shadow
````

14 mục, id cùng tiền tố `categories-breadcrumb` để `CHI_MUC` chụp đúng nhóm này. Path `{…}` phải đặt trong nháy đơn.

Trong `test/golden/requests.yaml`, thay:

````yaml
    trả như categories-tree.
````

bằng:

````yaml
    trả như categories-tree.

# ── SP1 lát 1b.1: GET /api/v1/categories/{id}/breadcrumb (spec SP1 §11.A) ──
# Fixture NGUYÊN BẢNG categories + category_closures (bảng nhỏ, spec §11.6):
# Go phải đọc đúng hai bảng lúc chụp, gồm cả dữ liệu seed biên 5b1b…
# (scripts/seed-sp1b.sql). Nguyên bảng chứ không WHERE: ca 404/[] chỉ chứng
# minh được Go lọc đúng khi bảng còn dòng khác. Mọi mục kèm fixture, kể cả ca
# không chạm DB (400, param rỗng), để cmd/api/golden_fixture_test.go replay
# chúng trên router thật.
# Mọi hành vi dưới đây đã probe trên Nest :8100 (KS1b mảng Category §3).

- id: categories-breadcrumb
  method: GET
  path: /api/v1/categories/019ea7e7-7176-728b-b5a1-b1c3f825bf7a/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Lá iPhone (depth 2): Điện tử → Điện thoại → iPhone, root trước, chính node
    cuối (Q1 depth DESC). Mỗi node 10 key như tree, không có children.

- id: categories-breadcrumb-head
  method: HEAD
  path: /api/v1/categories/019ea7e7-7176-728b-b5a1-b1c3f825bf7a/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: Express chạy handler GET cho HEAD và bỏ thân; Go dùng middleware.GetHead.

- id: categories-breadcrumb-gach-cuoi
  method: GET
  path: /api/v1/categories/019ea7e7-7176-728b-b5a1-b1c3f825bf7a/breadcrumb/
  fixture: [catalog.categories, catalog.category_closures]
  note: Express strict:false nhận MỘT "/" cuối; Go dùng middleware.RoutePath.

- id: categories-breadcrumb-uuid-hoa
  method: GET
  path: /api/v1/categories/019EA7E7-7176-728B-B5A1-B1C3F825BF7A/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    id đi dạng text rồi ::uuid phía server: PG uuid_in nhận chữ HOA, data vẫn
    in id chữ thường lấy từ DB. Không uuid.Parse ở Go (spec §11.A).

- id: categories-breadcrumb-ngoac-nhon
  method: GET
  path: '/api/v1/categories/{019ea7e7-7176-728b-b5a1-b1c3f825bf7a}/breadcrumb'
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    PG uuid_in nhận {…}. Chụp gửi "{" thô tới Nest; replay qua net/http gửi
    %7B…%7D (EscapedPath) — cùng id sau khi decode, như proxy chuyển tiếp.

- id: categories-breadcrumb-pct30
  method: GET
  path: /api/v1/categories/%3019ea7e7-7176-728b-b5a1-b1c3f825bf7a/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    "%30" là "0": Express decode param đúng một lần ⇒ 200. Có RawPath nên chi
    trả param THÔ; thiếu DecodePathParams thì Go ra 500 (KS1b bản sửa C7).

- id: categories-breadcrumb-khong-ton-tai
  method: GET
  path: /api/v1/categories/019ea7e7-0000-7000-8000-000000000000/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    uuid hợp lệ, không có closure ⇒ 404 "Category không tồn tại"
    (category.service.ts:118 — chỉ xét closures.length === 0).

- id: categories-breadcrumb-id-rac
  method: GET
  path: /api/v1/categories/abc/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Không pipe, Prisma gửi nguyên chuỗi: PG từ chối (22P02) ⇒ 500 "Internal
    server error". trafficgen giữ id rác ở mức ~5% vì mỗi 500 Nest ghi stack.

- id: categories-breadcrumb-tree
  method: GET
  path: /api/v1/categories/tree/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Nest coi "tree" là :id (khác số segment với @Get('tree')) ⇒ 500 do 22P02;
    chi backtrack từ static "tree" sang {id} nên Go cũng 500 (spec §11.A).

- id: categories-breadcrumb-pct-ff
  method: GET
  path: /api/v1/categories/%FF/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Escape hợp lệ nhưng UTF-8 hỏng ⇒ 400 "Failed to decode param '%FF'" trước
    mọi guard (DecodeSegments, spec §11.4).

- id: categories-breadcrumb-param-rong
  method: GET
  path: /api/v1/categories//breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Segment rỗng: path-to-regexp không cho :id rỗng ⇒ 404 "Cannot GET
    <originalUrl>". chi khớp {id}="" nên DecodePathParams trả 404 đó.

- id: categories-breadcrumb-seed-co-icon
  method: GET
  path: /api/v1/categories/5b1b0000-0000-7000-8000-000000000401/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: Seed root có icon_url (chuỗi, không null) ⇒ breadcrumb 1 node.

- id: categories-breadcrumb-seed-da-tat
  method: GET
  path: /api/v1/categories/5b1b0000-0000-7000-8000-000000000402/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Seed is_active=false, con của 401: getBreadcrumb không lọc is_active ⇒
    2 node, node cuối "isActive":false.

- id: categories-breadcrumb-seed-sau-4-tang
  method: GET
  path: /api/v1/categories/5b1b0000-0000-7000-8000-000000000406/breadcrumb
  fixture: [catalog.categories, catalog.category_closures]
  note: Seed nhánh sâu 4 tầng (403 → 404 → 405 → 406) ⇒ 4 node, root trước.
````

Run: `go test -short ./cmd/api/ -count=1 -run 'TestGoldenFixture'`
Expected (14 dòng `chưa có golden`, thứ tự đổi theo lần chạy; `<repo>` là thư mục cây):
````
--- FAIL: TestGoldenFixture_KhopRequestsYAMLVaFile (0.00s)
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-param-rong" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-param-rong": open <repo>/test/golden/responses/categories-breadcrumb-param-rong.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-seed-co-icon" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-seed-co-icon": open <repo>/test/golden/responses/categories-breadcrumb-seed-co-icon.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-seed-da-tat" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-seed-da-tat": open <repo>/test/golden/responses/categories-breadcrumb-seed-da-tat.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-pct30" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-pct30": open <repo>/test/golden/responses/categories-breadcrumb-pct30.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-pct-ff" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-pct-ff": open <repo>/test/golden/responses/categories-breadcrumb-pct-ff.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb": open <repo>/test/golden/responses/categories-breadcrumb.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-ngoac-nhon" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-ngoac-nhon": open <repo>/test/golden/responses/categories-breadcrumb-ngoac-nhon.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-khong-ton-tai" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-khong-ton-tai": open <repo>/test/golden/responses/categories-breadcrumb-khong-ton-tai.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-id-rac" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-id-rac": open <repo>/test/golden/responses/categories-breadcrumb-id-rac.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-seed-sau-4-tang" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-seed-sau-4-tang": open <repo>/test/golden/responses/categories-breadcrumb-seed-sau-4-tang.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-head" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-head": open <repo>/test/golden/responses/categories-breadcrumb-head.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-gach-cuoi" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-gach-cuoi": open <repo>/test/golden/responses/categories-breadcrumb-gach-cuoi.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-uuid-hoa" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-uuid-hoa": open <repo>/test/golden/responses/categories-breadcrumb-uuid-hoa.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-breadcrumb-tree" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-breadcrumb-tree": open <repo>/test/golden/responses/categories-breadcrumb-tree.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
--- FAIL: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.00s)
    golden_fixture_test.go:160: ../../routes.yaml: 2 rule shadow/go được đối chiếu với 6 golden kèm fixture
    golden_fixture_test.go:163: rule "GET /api/v1/categories/{id}/breadcrumb" mode shadow: không golden kèm fixture nào có request khớp rule này (theo proxy.Table.Match) — thêm mục kèm fixture vào test/golden/requests.yaml rồi chụp bằng scripts/capture-golden.sh
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.011s
FAIL
````

- [ ] **Step 8: Chụp golden thật từ NestJS**

Điều kiện (chỉ đọc): Nest nghe ở `:8100`; seed Task 11 đã có trên DB dev.

Run: `docker exec flashsale_postgres psql -U root -d flashsale -Atc "SELECT count(*) FROM catalog.categories WHERE id::text LIKE '5b1b%'" && python3 -c "import http.client; c=http.client.HTTPConnection('localhost',8100,timeout=5); c.request('GET','/api/v1/health/live'); print(c.getresponse().status)"`
Expected: `6`, rồi `200`. Khác thì **dừng và hỏi chủ dự án**, không tự khởi động gì.

Run: `CHI_MUC=categories-breadcrumb NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh`
Expected:
````
fixture test/golden/fixtures/categories-breadcrumb.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-head.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-gach-cuoi.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-uuid-hoa.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-ngoac-nhon.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-pct30.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-khong-ton-tai.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-id-rac.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-tree.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-pct-ff.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-param-rong.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-seed-co-icon.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-seed-da-tat.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-breadcrumb-seed-sau-4-tang.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
categories-breadcrumb        -> 200
categories-breadcrumb-head   -> 200
categories-breadcrumb-gach-cuoi -> 200
categories-breadcrumb-uuid-hoa -> 200
categories-breadcrumb-ngoac-nhon -> 200
categories-breadcrumb-pct30  -> 200
categories-breadcrumb-khong-ton-tai -> 404
categories-breadcrumb-id-rac -> 500
categories-breadcrumb-tree   -> 500
categories-breadcrumb-pct-ff -> 400
categories-breadcrumb-param-rong -> 404
categories-breadcrumb-seed-co-icon -> 200
categories-breadcrumb-seed-da-tat -> 200
categories-breadcrumb-seed-sau-4-tang -> 200

Đã chụp 14/14 request vào test/golden/responses/
````
Kết quả là 14 file `test/golden/responses/categories-breadcrumb*.json` và 14 file `test/golden/fixtures/categories-breadcrumb*.sql`. Không sửa tay file nào. Lúc soạn plan, chạy lại lệnh này trên một bản sao của cây cho ra đúng từng byte 28 file đã commit, vì dữ liệu dev không đổi giữa hai lần chụp.

- [ ] **Step 9: Replay trên router thật, thấy lệch ở `%FF`**

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -run 'TestGoldenFixture' -v 2>&1 | grep -E '^(--- |    --- FAIL|ok|FAIL)|golden_fixture_test.go:4'`
Expected (id correlation ngẫu nhiên):
````
=== RUN   TestGoldenFixture_KhopRequestsYAMLVaFile
--- PASS: TestGoldenFixture_KhopRequestsYAMLVaFile (0.00s)
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden
    golden_fixture_test.go:160: ../../routes.yaml: 2 rule shadow/go được đối chiếu với 20 golden kèm fixture
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.00s)
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_shadow_có_golden_khớp_thì_không_vi_phạm;_rule_nest_không_cần_golden
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/HEAD,_dấu_/_cuối_và_query_string_khớp_rule_GET_như_proxy_thật
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_go_không_golden_nào_khớp
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/golden_khớp_rule_ĐỨNG_TRƯỚC_không_phủ_rule_sau_(rule_đầu_tiên_thắng)
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_so_theo_EscapedPath_như_proxy:_%2F_không_tách_segment
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/sai_method_không_phủ_rule
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/không_có_golden_kèm_fixture_nào_thì_mọi_rule_shadow/go_đều_vi_phạm
=== RUN   TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_không_parse_được_là_vi_phạm,_không_bị_bỏ_qua
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_shadow_có_golden_khớp_thì_không_vi_phạm;_rule_nest_không_cần_golden (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/HEAD,_dấu_/_cuối_và_query_string_khớp_rule_GET_như_proxy_thật (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_go_không_golden_nào_khớp (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/golden_khớp_rule_ĐỨNG_TRƯỚC_không_phủ_rule_sau_(rule_đầu_tiên_thắng) (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_so_theo_EscapedPath_như_proxy:_%2F_không_tách_segment (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/sai_method_không_phủ_rule (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/không_có_golden_kèm_fixture_nào_thì_mọi_rule_shadow/go_đều_vi_phạm (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_không_parse_được_là_vi_phạm,_không_bị_bỏ_qua (0.00s)
=== RUN   TestGoldenFixture_ReplayRouterThat
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-gach-cuoi
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-head
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-id-rac
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-khong-ton-tai
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-ngoac-nhon
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-param-rong
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct-ff
    golden_fixture_test.go:444: Go phát 1 header mà NestJS không có: x-correlation-id: "req-a3de0041-8f00-4b0a-92d4-0958f05701e7"
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct30
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-co-icon
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-da-tat
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-sau-4-tang
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-tree
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-uuid-hoa
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-tree
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-tree-bearer-rac
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-tree-gach-cuoi
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-tree-head
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-tree-if-none-match
    golden_fixture_test.go:417: ID-001: NestJS 304; Go cố ý trả như golden "categories-tree"
=== RUN   TestGoldenFixture_ReplayRouterThat/categories-tree-query-la
--- FAIL: TestGoldenFixture_ReplayRouterThat (9.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb (0.43s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-gach-cuoi (0.43s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-head (0.46s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-id-rac (0.53s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-khong-ton-tai (0.44s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-ngoac-nhon (0.50s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-param-rong (0.48s)
    --- FAIL: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct-ff (0.58s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct30 (0.48s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-co-icon (0.49s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-da-tat (0.43s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-sau-4-tang (0.50s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-tree (0.47s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-uuid-hoa (0.41s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree (0.57s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-bearer-rac (0.52s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-gach-cuoi (0.46s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-head (0.54s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-if-none-match (0.45s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-query-la (0.49s)
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	9.671s
FAIL
````
13 golden còn lại của breadcrumb khớp ngay. Golden `categories-breadcrumb-pct-ff` không có `x-correlation-id` trong cả `headers` lẫn `volatileHeaders`: Nest không phát header này cho lỗi decode. Golden là nguồn chân lý, nên sửa Go (Step 10–11), không sửa golden.

- [ ] **Step 10: Test đỏ cho `DecodeSegments`**

Trong `internal/platform/middleware/pathdecode_test.go`, thay:

````go
				t.Errorf("GET %s = %d %s (next chạy: %v)\nmuốn 400 %s", tc.path, rec.Code, rec.Body.String(), vao, want)
			}
		})
````

bằng:

````go
				t.Errorf("GET %s = %d %s (next chạy: %v)\nmuốn 400 %s", tc.path, rec.Code, rec.Body.String(), vao, want)
			}
		})
	}
}

// Lỗi decode của Nest nằm ở CHÍNH lớp forRoutes('*') chứa
// CorrelationIdMiddleware, nên response 400 không có X-Correlation-ID (golden
// categories-breadcrumb-pct-ff: header không có, cũng không nằm trong
// volatileHeaders). Ở Go, CorrelationID (Base) chạy trước và đã đặt header:
// DecodeSegments phải gỡ nó khi trả 400, còn request đi tiếp thì giữ.
func TestDecodeSegments_400KhongCoCorrelationID(t *testing.T) {
	h := CorrelationID(DecodeSegments("/api/v1")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	for path, muon := range map[string]bool{
		"/api/v1/categories/%FF/breadcrumb": false,
		"/api/v1/categories/x/breadcrumb":   true,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if co := rec.Header().Get("X-Correlation-ID") != ""; co != muon {
			t.Errorf("GET %s = %d, có X-Correlation-ID = %v, muốn %v", path, rec.Code, co, muon)
		}
````

Run: `go test -short ./internal/platform/middleware/ -count=1 -run 'TestDecodeSegments'`
Expected:
````
--- FAIL: TestDecodeSegments_400KhongCoCorrelationID (0.00s)
    pathdecode_test.go:89: GET /api/v1/categories/%FF/breadcrumb = 400, có X-Correlation-ID = true, muốn false
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/middleware	0.003s
FAIL
````

- [ ] **Step 11: Sửa `DecodeSegments`, thấy xanh**

Trong `internal/platform/middleware/pathdecode.go`, thay:

````go
//   - msg in NGUYÊN segment thô, giữ hoa/thường ('%ff' khác '%FF').
//
// Giới hạn đã biết (spec §11.4): "%zz" bị net/http chặn trước router (ID-002);
// response 400 ở Go vẫn có X-Correlation-ID (CorrelationID ở Base chạy trước),
// Nest thì không — header này thuộc nhóm volatile mà differ và golden không so.
func DecodeSegments(prefix string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if seg, hong := segmentHong(duongTho(r), prefix); hong {
````

bằng:

````go
//   - msg in NGUYÊN segment thô, giữ hoa/thường ('%ff' khác '%FF');
//   - response 400 KHÔNG có X-Correlation-ID: lỗi decode của Nest xảy ra ở
//     chính lớp forRoutes('*') chứa CorrelationIdMiddleware, nên header đó
//     không bao giờ được đặt (golden categories-breadcrumb-pct-ff). Ở Go,
//     CorrelationID (Base) đã chạy trước nên phải gỡ header; id vẫn nằm trong
//     context cho log.
//
// Giới hạn đã biết (spec §11.4): "%zz" bị net/http chặn trước router (ID-002).
func DecodeSegments(prefix string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if seg, hong := segmentHong(duongTho(r), prefix); hong {
				w.Header().Del("X-Correlation-ID")
````

Run: `gofmt -l cmd internal; go test -short ./internal/platform/middleware/ -count=1 -run 'TestDecodeSegments' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected (`gofmt -l` không in gì):
````
--- PASS: TestDecodeSegments_400KhiSegmentKhongDecodeDuoc (0.00s)
--- PASS: TestDecodeSegments_400KhongCoCorrelationID (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/middleware	0.004s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -run 'TestGoldenFixture_ReplayRouterThat' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestGoldenFixture_ReplayRouterThat (12.52s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb (0.46s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-gach-cuoi (0.48s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-head (0.43s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-id-rac (0.52s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-khong-ton-tai (0.60s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-ngoac-nhon (0.60s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-param-rong (0.61s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct-ff (0.72s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct30 (0.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-co-icon (0.69s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-da-tat (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-sau-4-tang (0.72s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-tree (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-uuid-hoa (0.71s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree (0.67s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-bearer-rac (0.71s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-gach-cuoi (0.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-head (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-if-none-match (0.60s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-query-la (0.62s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	12.531s
````

- [ ] **Step 12: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add routes.yaml test/golden/requests.yaml test/golden/responses/categories-breadcrumb*.json \
  test/golden/fixtures/categories-breadcrumb*.sql \
  internal/platform/middleware/pathdecode.go internal/platform/middleware/pathdecode_test.go
git commit -F - <<'EOF'
test(golden): chụp golden breadcrumb từ NestJS, rule shadow; DecodeSegments gỡ X-Correlation-ID khi 400

- requests.yaml: 14 mục categories-breadcrumb* kèm fixture nguyên bảng
  catalog.categories + catalog.category_closures (có seed 5b1b…): lá, HEAD,
  "/" cuối, UUID HOA, {uuid}, %30…, không tồn tại (404), abc và tree (500),
  %FF (400), param rỗng (404), seed có icon, đã tắt, sâu 4 tầng.
- Golden + fixture chụp thật từ Nest :8100 (CHI_MUC=categories-breadcrumb).
- routes.yaml: GET /api/v1/categories/{id}/breadcrumb → shadow.
- Replay lộ một lệch: Nest trả 400 decode KHÔNG có X-Correlation-ID (lỗi
  nằm ở chính lớp forRoutes('*') chứa CorrelationIdMiddleware). Sửa Go:
  DecodeSegments gỡ header đó khi trả 400.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected: `make test` có 25 package `ok`, 0 FAIL; `make test-int` có 20 package `ok`, 0 FAIL (260 dòng `--- PASS` top-level, 1 `--- SKIP` như Step 6); `make sqlc-drift` exit 0. `git status --short` sạch.

---

### Task 14: Route `GET /api/v1/shops/{id}` (module mới `catalog/shop`)

Route thứ hai của lát 1b.1 theo thứ tự cắt (spec §11.0, §11.A; KS1b mảng `GET /shops/:id`, bản sửa C2). Service port `ShopService.getPublicShop` (`shop.service.ts:125-129`) trên `findPublicById` (`shop.repository.ts:30-34`) bằng **một query cùng dạng Prisma `findFirst`**: 9 cột, `id` + `status = 1`, **không** lọc `deleted`, `LIMIT 1`. Id đi dạng text rồi `::text::uuid` để PG `uuid_in` quyết định hợp lệ. Module `catalog/shop` là module mới (đã có trong `moduleADR004`, và `db/ownership.yaml` đã ghi `catalog.shops` thuộc `catalog/shop`, nên không sửa hai chỗ đó). Route lên `shadow` sau khi golden chụp thật từ Nest (kèm fixture `WHERE`) replay xanh trên router thật.

Hợp đồng Nest (KS1b mảng shops §3, và probe lại trên `:8100` lúc soạn plan, sau khi seed Task 11 đã nạp):

| Request (segment id) | Nest |
|---|---|
| shop dev `019ea7e7-6e96-719b-8d0f-c4849ec277db` | 200, 9 key, msg `Lấy thông tin shop thành công` |
| cùng id viết HOA, `{…}` thô, 32 hex liền, `%30…` (chữ `0` đầu bị encode), `/` cuối, HEAD | 200 như trên (HEAD thân rỗng) |
| uuid hợp lệ không có dòng | 404 `Shop không tồn tại hoặc đã ngừng hoạt động` |
| `abc`, `admin`, `%00` | 500 `Internal server error` (22P02; `%00` là 22021) |
| `%FF`, `%ff` | 400 `Failed to decode param '%FF'` / `'%ff'` (giữ nguyên chuỗi thô), không có `X-Correlation-ID` |
| `/shops//`, `/shops/<uuid>//` | 404 `Cannot GET <originalUrl>` |
| seed `…0101` (`status=0`) / `…0102` (`status=-1`) | 404 như uuid không tồn tại |
| seed `…0103` (`status=1`, `deleted=1`) | 200, `"deleted":1` |
| seed `…0104` (`description` NULL, `logo_url` khác NULL) | 200, `"description":null`, `"logoUrl":"https://…"` |

`data` có đúng 9 key `id, ownerId, name, description|null, logoUrl|null, status, deleted, createdAt, updatedAt`; `status`/`deleted` là số.

Quyết định khi soạn (đã chạy thật):
- **Query `:one`**, service dịch `pgx.ErrNoRows` sang 404. `service.go` được import `pgx` (luật 5 chỉ cấm `handler*.go`). Lỗi 404 kèm nguyên văn message dùng kiểu `loiKhongTimThay` riêng của package `shop`, theo mẫu Task 13 (`Is(httpx.ErrNotFound)` + `UserMessage()`).
- **Fixture `WHERE`, không nguyên bảng**: `catalog.shops` nguyên bảng nặng khoảng 817 KB mỗi fixture (KS1b §5). Mọi mục dùng chung một điều kiện: shop dev ở trên cộng 4 shop seed `5b1b…` (5 dòng). Ca 404 của seed `status` 0/-1 vì thế chứng minh Go **lọc** đúng khi bảng có dòng bị lọc (đã thử: bỏ `AND status = 1` khỏi query thì replay `shops-by-id-seed-status-0` và `-am` ra `diff`, `status: nest=404 go=200`). Fixture không kèm `iam.users`: route không đọc bảng này, và fixture được nạp với `DISABLE TRIGGER ALL` nên FK `owner_id` không chặn.
- **Không có golden `/shops/me`**: đó là route JWT của Nest mà Go chưa có (SP3); rule nest (Task 2) giữ nó ở Nest. Router Go cho `{id}` nhận cả `me`, nên golden `me` sẽ không replay được trên Go.
- **Không có golden `If-None-Match`**: nếu thêm, phải đăng ký lệch ID-001 vào `lechCoChuY` như tree. Việc này không thuộc hợp đồng của task.
- `/shops//` và `/shops/<uuid>//` không khớp rule nào ở proxy (segment rỗng ⇒ nest, P7). Hai mục này vẫn có golden để khoá router Go khi nhận trực tiếp.
- `sqlc.yaml`, `db/ownership.yaml` và `test/arch` **không đổi**.

**Files:**
- Create: `db/query/catalog/shop.sql`
- Sinh lại: `internal/catalog/internal/catalogdb/{shop.sql.go,models.go}` (`make sqlc`, không sửa tay)
- Create: `internal/catalog/shop/{dto,service,handler,module}.go`
- Test (create): `internal/catalog/shop/{service_test,handler_test,store_integration_test}.go`
- Modify: `cmd/api/wire_catalog.go`; test `cmd/api/router_test.go` (`publicRoutes` + `TestRouter_Shop_KhopRouteVaParam`)
- Modify: `routes.yaml` (rule `shadow`), `test/golden/requests.yaml` (19 mục); test `internal/proxy/routes_test.go` (`TestRoutesYAML_ShopsIDShadow`)
- Sinh bằng chụp thật: `test/golden/responses/shops-by-id*.json`, `test/golden/fixtures/shops-by-id*.sql` (19 + 19 file)

**Interfaces:**
- Consumes: `guard.Set.Public()` (có `middleware.DecodePathParams` ở đầu, Task 8); `middleware.DecodeSegments` (Task 7; response 400 không có `X-Correlation-ID` từ Task 13); `httpx.Fail`, `httpx.WithErrSlot`, `httpx.ErrFrom` (Task 9); `proxy.Table.Match`, `ModeShadow`, `ModeNest`, rule nest `GET /api/v1/shops/me` (Task 2); fixture `WHERE` và `scripts/capture-golden.sh` với `CHI_MUC` (Task 10); seed `5b1b0000-0000-7000-8000-00000000010{1..4}` trên DB dev (Task 11); `httpx.NewTime`, `httpx.StatusFor`, `testdb.TaoDatabaseCoSchema`, `pg.New`, `goiRouter`, `buildMux`, `buildRouter`, `testDeps` (lát 1a).
- Produces:
  ````go
  // package catalogdb (sinh bởi sqlc)
  type CatalogShop struct {
  	ID          uuid.UUID
  	OwnerID     uuid.UUID
  	Name        string
  	Description *string
  	LogoUrl     *string
  	Status      int32
  	Deleted     int32
  	CreatedAt   time.Time
  	UpdatedAt   time.Time
  }
  func (q *Queries) GetPublicShop(ctx context.Context, id string) (CatalogShop, error)

  // package shop
  type Deps struct{ DB *pgxpool.Pool; Guards guard.Set }
  func New(d Deps) *Module
  func (m *Module) Mount(r chi.Router) // r.With(m.guards.Public()).Get("/shops/{id}", m.h.getPublic)
  type Shop struct { /* 9 field, thứ tự model Prisma */ }
  func (s *service) GetPublic(ctx context.Context, id string) (*Shop, error)
  type loiKhongTimThay string // Is(httpx.ErrNotFound), UserMessage()
  const errShopKhongTonTai = loiKhongTimThay("Shop không tồn tại hoặc đã ngừng hoạt động")
  type shopService interface{ GetPublic(ctx context.Context, id string) (*Shop, error) } // handler.go
  type store interface{ GetPublicShop(ctx context.Context, id string) (catalogdb.CatalogShop, error) } // service.go
  // Test: storeGia{row, err, idNhan}, serviceGia{s, err, idNhan}, jsonNest, ptr[T], poolTrang, chenShop.
  ````
  `routes.yaml`: `GET /api/v1/shops/{id} → shadow`, đứng ngay sau rule nest `GET /api/v1/shops/me`.

#### Phần A — sqlc, module, route (commit 1)

- [ ] **Step 1: Tạo query sqlc rồi sinh code**

Cùng dạng SQL mà Prisma phát ra (KS1b mảng shops §2, §6.2). File phải tên `shop.sql` để method sinh thuộc module `catalog/shop` (ADR-004 §8.2, luật (c)).

Tạo `db/query/catalog/shop.sql`:

````sql
-- db/query/catalog/shop.sql
-- Module catalog/shop (chủ bảng catalog.shops, db/ownership.yaml).

-- name: GetPublicShop :one
-- GET /api/v1/shops/{id} (spec SP1 §11.A). Khớp findFirst của
-- shop.repository.ts:30-34, cùng dạng SQL Prisma phát ra (KS1b mảng shops
-- §2): 9 cột theo thứ tự model Prisma, lọc id + status = 1, KHÔNG lọc deleted
-- (hợp đồng đóng băng: shop status=1 mà deleted=1 vẫn 200). id đi dạng TEXT
-- rồi ép phía server: PG uuid_in quyết định hợp lệ như Prisma (HOA, {…}, 32
-- hex liền → hợp lệ; "abc", "admin" → 22P02 → 500). id là khoá chính nên
-- LIMIT 1 cho cùng kết quả với LIMIT 1 OFFSET 0 của Prisma.
SELECT id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at
FROM catalog.shops
WHERE id = sqlc.arg(id)::text::uuid AND status = 1
LIMIT 1;
````

Run: `make sqlc && git status --short && grep -n '^func (q \*Queries)' internal/catalog/internal/catalogdb/shop.sql.go && sed -n '/type CatalogShop /,/^}/p' internal/catalog/internal/catalogdb/models.go`
Expected:
````
find internal -type f -name '*.go' \
	-exec awk 'FNR == 1 && $0 == "// Code generated by sqlc. DO NOT EDIT." { print FILENAME } { nextfile }' {} + \
	| xargs rm -f --
sqlc generate
 M internal/catalog/internal/catalogdb/models.go
?? db/query/catalog/shop.sql
?? internal/catalog/internal/catalogdb/shop.sql.go
29:func (q *Queries) GetPublicShop(ctx context.Context, id string) (CatalogShop, error) {
type CatalogShop struct {
	ID          uuid.UUID
	OwnerID     uuid.UUID
	Name        string
	Description *string
	LogoUrl     *string
	Status      int32
	Deleted     int32
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
````
Không có `pgtype.*`, không có `**`: luật 10 xanh mà không cần đổi override.

- [ ] **Step 2: Viết test đỏ**

(a) Service: store giả ghi id nhận được. Có 3 test: đổi dòng sang DTO đủ 9 key (null, `deleted` 1, mili giây `.000`, `<>&` không escape khi mã hoá như `JSON.stringify`); `pgx.ErrNoRows` ra 404 nguyên văn; lỗi khác đi lên 500.

Tạo `internal/catalog/shop/service_test.go`:

````go
package shop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// storeGia thay catalogdb.Queries: trả row/err, ghi id nhận được vào *idNhan
// (nếu khác nil).
type storeGia struct {
	row    catalogdb.CatalogShop
	err    error
	idNhan *string
}

func (s storeGia) GetPublicShop(_ context.Context, id string) (catalogdb.CatalogShop, error) {
	if s.idNhan != nil {
		*s.idNhan = id
	}
	return s.row, s.err
}

// jsonNest mã hoá như JSON.stringify: không escape <, >, & (encoding/json mặc
// định escape — envelope của httpx cũng vậy; so có cấu trúc thì hai dạng bằng
// nhau, nên ở đây tắt để so được BYTE với Nest: thứ tự key, null, định dạng
// thời gian).
func jsonNest(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("mã hoá: %v", err)
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

func ptr[T any](v T) *T { return &v }

// Dòng sqlc → DTO: đủ 9 key theo thứ tự model Prisma (KS1b mảng shops §3.1),
// description/logoUrl null vẫn có key, status/deleted là số (không boolean),
// thời gian .SSSZ kể cả mili giây .000. id đi NGUYÊN tới store (không
// uuid.Parse — spec §11.A).
func TestGetPublic_DongSangDTO9Key(t *testing.T) {
	var id string
	svc := newService(storeGia{idNhan: &id, row: catalogdb.CatalogShop{
		ID:      uuid.MustParse("5b1b0000-0000-7000-8000-000000000103"),
		OwnerID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000004"),
		Name:    "Seed <b>&</b> Store", Description: nil, LogoUrl: ptr("https://cdn.example/l.png"),
		Status: 1, Deleted: 1,
		CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, 103_000_000, time.UTC),
		UpdatedAt: time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
	}})
	s, err := svc.GetPublic(context.Background(), "{5B1B0000-0000-7000-8000-000000000103}")
	if err != nil {
		t.Fatalf("GetPublic: %v", err)
	}
	if id != "{5B1B0000-0000-7000-8000-000000000103}" {
		t.Errorf("store nhận id %q, muốn nguyên chuỗi param", id)
	}
	want := `{"id":"5b1b0000-0000-7000-8000-000000000103","ownerId":"5b1b0000-0000-7000-8000-000000000004",` +
		`"name":"Seed <b>&</b> Store","description":null,"logoUrl":"https://cdn.example/l.png","status":1,"deleted":1,` +
		`"createdAt":"2026-09-19T09:00:00.103Z","updatedAt":"2026-09-19T09:00:00.000Z"}`
	if got := jsonNest(t, s); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Không có dòng id + status=1 (không tồn tại, status 0/-1) ⇒ :one trả
// pgx.ErrNoRows ⇒ 404 nguyên văn NotFoundException của shop.service.ts:127
// (KS1b mảng shops, bản sửa C2).
func TestGetPublic_KhongCoDong_404(t *testing.T) {
	_, err := newService(storeGia{err: pgx.ErrNoRows}).GetPublic(context.Background(), uuid.NewString())
	if status, msg := httpx.StatusFor(err); status != 404 || msg != "Shop không tồn tại hoặc đã ngừng hoạt động" {
		t.Errorf("err=%v ⇒ %d %q, muốn 404 \"Shop không tồn tại hoặc đã ngừng hoạt động\"", err, status, msg)
	}
}

// Lỗi khác (22P02 với id rác, pool sập) đi lên nguyên, bọc %w ⇒ 500 như
// Prisma ném lỗi thô qua HttpExceptionFilter.
func TestGetPublic_LoiStoreDiLen500(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	_, err := newService(storeGia{err: loi}).GetPublic(context.Background(), "abc")
	if !errors.Is(err, loi) {
		t.Errorf("err = %v, muốn bọc %v", err, loi)
	}
	if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
		t.Errorf("%d %q, muốn 500", status, msg)
	}
}
````

(b) Handler: có 3 test cho envelope 200 (đúng thân Nest đã probe), 404 (không cất slot) và 500 (cất slot).

Tạo `internal/catalog/shop/handler_test.go`:

````go
package shop

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// serviceGia thay service thật cho handler: trả s/err và ghi id nhận được
// vào *idNhan (nếu khác nil).
type serviceGia struct {
	s      *Shop
	err    error
	idNhan *string
}

func (g serviceGia) GetPublic(_ context.Context, id string) (*Shop, error) {
	if g.idNhan != nil {
		*g.idNhan = id
	}
	return g.s, g.err
}

// goiGetPublic gọi handler với param id đặt sẵn trong route context của chi,
// như sau DecodePathParams (id đã decode đúng một lần, không rỗng).
func goiGetPublic(svc shopService, id string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/shops/x", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).getPublic(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (shop.controller.ts:110),
// data 9 key theo thứ tự model Prisma. id đi NGUYÊN tới service.
func TestHandlerGetPublic_200Envelope(t *testing.T) {
	s := &Shop{
		ID:      uuid.MustParse("019ea7e7-6e96-719b-8d0f-c4849ec277db"),
		OwnerID: uuid.MustParse("019ea7e7-59e9-75c4-bf78-42b546c055f6"),
		Name:    "Trung tâm Đỗ Store", Description: ptr("Diverse user-facing local area network"),
		Status: 1, Deleted: 0,
		CreatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 42, 957_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 42, 957_000_000, time.UTC)),
	}
	var id string
	rec, _ := goiGetPublic(serviceGia{s: s, idNhan: &id}, "019EA7E7-6E96-719B-8D0F-C4849EC277DB")

	// Đúng thân Nest đã probe (KS1b mảng shops §3.1).
	want := `{"success":true,"data":{"id":"019ea7e7-6e96-719b-8d0f-c4849ec277db","ownerId":"019ea7e7-59e9-75c4-bf78-42b546c055f6",` +
		`"name":"Trung tâm Đỗ Store","description":"Diverse user-facing local area network","logoUrl":null,"status":1,"deleted":0,` +
		`"createdAt":"2026-06-08T15:43:42.957Z","updatedAt":"2026-06-08T15:43:42.957Z"},"msg":"Lấy thông tin shop thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "019EA7E7-6E96-719B-8D0F-C4849EC277DB" {
		t.Errorf("service nhận id %q, muốn nguyên chuỗi param", id)
	}
}

// Không có shop status=1 ⇒ 404 nguyên văn. Lỗi dưới 500 là hợp đồng HTTP
// bình thường: không cất vào slot của AccessLog.
func TestHandlerGetPublic_404ShopKhongTonTai(t *testing.T) {
	rec, req := goiGetPublic(serviceGia{err: errShopKhongTonTai}, "5b1b0000-0000-7000-8000-000000000101")
	want := `{"success":false,"data":null,"msg":"Shop không tồn tại hoặc đã ngừng hoạt động"}`
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22P02 với id "abc") ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerGetPublic_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiGetPublic(serviceGia{err: loi}, "abc")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}
````

(c) Store trên PG thật: `status` 0/-1/2 ra 404, `deleted=1` vẫn 200, năm dạng id mà PG nhận, 22P02 và 22021 ra 500.

Tạo `internal/catalog/shop/store_integration_test.go`:

````go
package shop

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

// chenShop chèn một shop kèm user chủ (FK owner_id → iam.users, UNIQUE).
// desc/logo nil ⇒ NULL.
func chenShop(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status, deleted int32, desc, logo *string) {
	t.Helper()
	ctx := context.Background()
	chu := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO iam.users (id, email, password, updated_at)
		VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`, chu, chu.String()+"@shop.test"); err != nil {
		t.Fatalf("chèn user chủ: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.shops
		(id, owner_id, name, description, logo_url, status, deleted, created_at, updated_at)
		VALUES ($1, $2, 'Shop <b>&</b> Việt', $3, $4, $5, $6, '2026-09-19 09:00:00', '2026-09-19 09:00:01.23')`,
		id, chu, desc, logo, status, deleted); err != nil {
		t.Fatalf("chèn shop: %v", err)
	}
}

// Nhánh 200 trên PG thật (spec SP1 §11.A; KS1b mảng shops, bản sửa C2): lọc
// status = 1 và KHÔNG lọc deleted; id đi dạng text để PG uuid_in quyết định —
// HOA, {…}, 32 hex liền, nhóm 4 đều hợp lệ như Nest (C3). description NULL,
// logo_url có giá trị, mili giây .000 ra đúng DTO.
func TestStore_GetPublic_200VaDangID(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	id := uuid.MustParse("019ea7e7-6e96-719b-8d0f-c4849ec277db")
	chenShop(t, pool, id, 1, 1, nil, ptr("https://cdn.example/logo.png"))

	s := id.String()
	hex := strings.ReplaceAll(s, "-", "")
	for _, tc := range []struct{ ten, id string }{
		{"thuong", s},
		{"HOA", strings.ToUpper(s)},
		{"ngoac-nhon", "{" + s + "}"},
		{"hex32-lien", hex},
		{"nhom-4", hex[0:4] + "-" + hex[4:8] + "-" + hex[8:12] + "-" + hex[12:16] + "-" + hex[16:20] + "-" + hex[20:24] + "-" + hex[24:28] + "-" + hex[28:32]},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			got, err := svc.GetPublic(context.Background(), tc.id)
			if err != nil {
				t.Fatalf("GetPublic(%q): %v", tc.id, err)
			}
			if got.ID != id || got.Deleted != 1 {
				t.Errorf("GetPublic(%q) = id %s deleted %d, muốn %s deleted 1", tc.id, got.ID, got.Deleted, id)
			}
		})
	}

	got, err := svc.GetPublic(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"019ea7e7-6e96-719b-8d0f-c4849ec277db","ownerId":"` + got.OwnerID.String() + `","name":"Shop <b>&</b> Việt",` +
		`"description":null,"logoUrl":"https://cdn.example/logo.png","status":1,"deleted":1,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:01.230Z"}`
	if b := jsonNest(t, got); b != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", b, want)
	}
}

// Không có dòng id + status = 1 ⇒ 404 nguyên văn: status 0, -1, 2 (có dòng
// nhưng bị lọc), uuid không tồn tại, nil uuid. id PG không nhận ("abc",
// "admin", "urn:uuid:…", khoảng trắng đầu/cuối) ⇒ 22P02 ⇒ 500; NUL (%00 sau
// decode) ⇒ 22021 ⇒ 500 — Nest cũng 500 (KS1b mảng shops §3.2, §7).
func TestStore_GetPublic_404Va500(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	var locMat []string
	for _, st := range []int32{0, -1, 2} {
		id := uuid.New()
		chenShop(t, pool, id, st, 0, ptr("mô tả"), nil)
		locMat = append(locMat, id.String())
	}
	for _, id := range append(locMat, uuid.NewString(), "00000000-0000-0000-0000-000000000000") {
		_, err := svc.GetPublic(context.Background(), id)
		if status, msg := httpx.StatusFor(err); status != 404 || msg != "Shop không tồn tại hoặc đã ngừng hoạt động" {
			t.Errorf("GetPublic(%q): err=%v ⇒ %d %q, muốn 404", id, err, status, msg)
		}
	}
	for _, tc := range []struct{ id, ma string }{
		{"abc", "22P02"},
		{"admin", "22P02"},
		{"urn:uuid:" + uuid.NewString(), "22P02"},
		{" " + uuid.NewString(), "22P02"},
		{uuid.NewString() + " ", "22P02"},
		{"\x00", "22021"},
	} {
		_, err := svc.GetPublic(context.Background(), tc.id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != tc.ma {
			t.Errorf("GetPublic(%q): err=%v, muốn PgError %s", tc.id, err, tc.ma)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("GetPublic(%q): %d %q, muốn 500", tc.id, status, msg)
		}
	}
}
````

(d) Router thật: `publicRoutes` thêm pattern kèm bằng chứng `@Public()`, cùng một test khoá `{id}` nhận `abc`/`admin`, param rỗng và `/` thừa ra 404, `%FF`/`%ff`/`%E0%A4` ra 400. gofmt căn lại map theo khoá dài nhất (breadcrumb), nên các dòng cũ không đổi.

Trong `cmd/api/router_test.go`, thay:

````go
	"GET /api/v1/categories/{id}/breadcrumb": "modules/category/category.controller.ts:35-41 @Get(':id/breadcrumb') @Public() getBreadcrumb()",
````

bằng:

````go
	"GET /api/v1/categories/{id}/breadcrumb": "modules/category/category.controller.ts:35-41 @Get(':id/breadcrumb') @Public() getBreadcrumb()",
	"GET /api/v1/shops/{id}":                 "modules/shop/shop.controller.ts:107-113 @Get(':id') @Public() getPublicShop()",
````

Trong `cmd/api/router_test.go`, thay:

````go
// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

bằng:

````go
// Route shops/{id} trên router THẬT, không hạ tầng (spec SP1 §11.A; KS1b mảng
// shops §3.2). Mọi status + msg đã probe trên Nest :8100.
//   - {id} nhận mọi segment đơn, kể cả "me" và "admin": /shops/me là route JWT
//     của Nest mà Go chưa có — rule nest của routes.yaml (so không phân biệt
//     hoa thường, P8) giữ nó ở Nest, không phải router Go.
//   - param rỗng ("/shops//") và "/" thừa ⇒ 404 "Cannot GET <originalUrl>",
//     TRƯỚC Limiter: testDeps có Redis nil, chạm Limiter là panic ⇒ 500.
//   - escape đúng cú pháp mà UTF-8 hỏng ⇒ 400 giữ NGUYÊN hoa/thường của hex.
func TestRouter_Shop_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for _, path := range []string{"/api/v1/shops/abc", "/api/v1/shops/admin", "/api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db"} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != "/api/v1/shops/{id}" {
			t.Errorf("GET %s khớp pattern %q, muốn \"/api/v1/shops/{id}\"", path, got)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/shops/", http.StatusNotFound, "Cannot GET /api/v1/shops/"},
		{"/api/v1/shops//", http.StatusNotFound, "Cannot GET /api/v1/shops//"},
		{"/api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db//", http.StatusNotFound, "Cannot GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db//"},
		{"/api/v1/shops/%FF", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/shops/%ff", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{"/api/v1/shops/%E0%A4", http.StatusBadRequest, "Failed to decode param '%E0%A4'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

- [ ] **Step 3: Chạy test, thấy đỏ**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/shop/ ./cmd/api/ -count=1`
Expected (`gofmt -l` không in gì; thứ tự các dòng log `không token → …` đổi theo lần chạy):
````
# github.com/ddevtk/flash-sale-golang/internal/catalog/shop [github.com/ddevtk/flash-sale-golang/internal/catalog/shop.test]
internal/catalog/shop/handler_test.go:20:10: undefined: Shop
internal/catalog/shop/handler_test.go:25:63: undefined: Shop
internal/catalog/shop/handler_test.go:34:23: undefined: shopService
internal/catalog/shop/handler_test.go:40:2: undefined: newHandler
internal/catalog/shop/handler_test.go:47:8: undefined: Shop
internal/catalog/shop/handler_test.go:73:43: undefined: errShopKhongTonTai
internal/catalog/shop/service_test.go:56:9: undefined: newService
internal/catalog/shop/service_test.go:83:12: undefined: newService
internal/catalog/shop/service_test.go:93:12: undefined: newService
internal/catalog/shop/store_integration_test.go:61:9: undefined: newService
internal/catalog/shop/store_integration_test.go:61:9: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/shop [build failed]
--- FAIL: TestRouter_RouteKhongPublicTra401 (0.00s)
    router_test.go:414: 6 route chi, 6 public, 0 route không public được gọi không token
    router_test.go:422: publicRoutes có "GET /api/v1/shops/{id}" nhưng router không có route này — xoá mục thừa
--- FAIL: TestRouter_RoutePublicKhongTra401 (0.00s)
    router_test.go:446: GET /api/v1/health/ready không token → 500
    router_test.go:446: GET /api/v1/health không token → 500
    router_test.go:446: GET /api/v1/metrics không token → 200
    router_test.go:446: GET /api/v1/categories/tree không token → 500
    router_test.go:446: GET /api/v1/categories/{id}/breadcrumb không token → 500
    router_test.go:443: publicRoutes có "GET /api/v1/shops/{id}" nhưng test không gọi được route này
    router_test.go:446: GET /api/v1/health/live không token → 200
--- FAIL: TestRouter_Shop_KhopRouteVaParam (0.00s)
    router_test.go:931: GET /api/v1/shops/abc khớp pattern "", muốn "/api/v1/shops/{id}"
    router_test.go:931: GET /api/v1/shops/admin khớp pattern "", muốn "/api/v1/shops/{id}"
    router_test.go:931: GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db khớp pattern "", muốn "/api/v1/shops/{id}"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.767s
FAIL
````
Sáu subtest 404/400 của `TestRouter_Shop_KhopRouteVaParam` đã xanh ngay từ giờ. Chúng khoá hành vi của nền Task 7–8, để route mới không làm hỏng nó.

- [ ] **Step 4: Cài đặt**

(a) DTO:

Tạo `internal/catalog/shop/dto.go`:

````go
// internal/catalog/shop/dto.go
package shop

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Shop là data của GET /api/v1/shops/{id} (spec SP1 §11.A): getPublicShop trả
// NGUYÊN dòng Prisma (shop.service.ts:125-129), nên 9 field theo ĐÚNG thứ tự
// model Prisma (prisma/models/catalog/shop.prisma).
//
//   - OwnerID lộ ra ngoài: hợp đồng đóng băng, không tự ẩn.
//   - Description, LogoURL: KHÔNG omitempty — Prisma trả null, key vẫn có mặt.
//   - Status, Deleted: số nguyên (Prisma Int), không phải boolean.
//   - CreatedAt, UpdatedAt: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Shop struct {
	ID          uuid.UUID  `json:"id"`
	OwnerID     uuid.UUID  `json:"ownerId"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	LogoURL     *string    `json:"logoUrl"`
	Status      int32      `json:"status"`
	Deleted     int32      `json:"deleted"`
	CreatedAt   httpx.Time `json:"createdAt"`
	UpdatedAt   httpx.Time `json:"updatedAt"`
}
````

(b) Service:

Tạo `internal/catalog/shop/service.go`:

````go
// internal/catalog/shop/service.go
package shop

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// store là phần của catalogdb.Queries mà service dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng store giả không cần Postgres.
type store interface {
	GetPublicShop(ctx context.Context, id string) (catalogdb.CatalogShop, error)
}

type service struct{ q store }

func newService(q store) *service { return &service{q: q} }

// loiKhongTimThay là NotFoundException của Nest kèm nguyên văn message: Is
// cho StatusFor ra 404, UserMessage thay câu chung (mẫu validationErr của
// httpx/decode.go).
type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errShopKhongTonTai: NotFoundException của shop.service.ts:127 (KS1b mảng
// shops §3.2, đã probe).
const errShopKhongTonTai = loiKhongTimThay("Shop không tồn tại hoặc đã ngừng hoạt động")

// GetPublic port ShopService.getPublicShop (shop.service.ts:125-129) trên
// findPublicById (shop.repository.ts:30-34):
//   - id là chuỗi NGUYÊN (đã decode một lần bởi DecodePathParams): PG uuid_in
//     quyết định hợp lệ, id rác ra 22P02 ⇒ 500 như Nest (spec §11.A — không
//     uuid.Parse).
//   - Không có dòng id + status = 1 (không tồn tại, status 0/-1/khác) ⇒ 404
//     nguyên văn. Shop status = 1 mà deleted = 1 vẫn 200: Nest không lọc
//     deleted (KS1b mảng shops, bản sửa C2).
func (s *service) GetPublic(ctx context.Context, id string) (*Shop, error) {
	r, err := s.q.GetPublicShop(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errShopKhongTonTai
	}
	if err != nil {
		return nil, fmt.Errorf("shop public: %w", err)
	}
	return &Shop{
		ID: r.ID, OwnerID: r.OwnerID, Name: r.Name, Description: r.Description, LogoURL: r.LogoUrl,
		Status: r.Status, Deleted: r.Deleted,
		CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
	}, nil
}
````

(c) Handler:

Tạo `internal/catalog/shop/handler.go`:

````go
// internal/catalog/shop/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package shop

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgGetPublic khớp @ResponseMessage của shop.controller.ts:110.
const msgGetPublic = "Lấy thông tin shop thành công"

// shopService là phần service mà handler cần.
type shopService interface {
	GetPublic(ctx context.Context, id string) (*Shop, error)
}

type handler struct{ svc shopService }

func newHandler(svc shopService) *handler { return &handler{svc: svc} }

// getPublic: GET /api/v1/shops/{id} (shop.controller.ts:107-113, @Public(),
// không pipe, không DTO query nên query lạ bị bỏ qua). id đã được
// DecodePathParams (đầu guard.Set.Public) decode đúng một lần và không rỗng;
// handler chuyển NGUYÊN cho service — PG quyết định hợp lệ (spec §11.A).
func (h *handler) getPublic(w http.ResponseWriter, r *http.Request) {
	s, err := h.svc.GetPublic(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, s, msgGetPublic)
}
````

(d) Module:

Tạo `internal/catalog/shop/module.go`:

````go
// internal/catalog/shop/module.go
package shop

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres. Module tự dựng catalogdb.Queries từ nó, vì cmd/api
	// KHÔNG import được internal/catalog/internal/catalogdb (luật internal/
	// của compiler, spec SP1 §9.2).
	DB     *pgxpool.Pool
	Guards guard.Set
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	return &Module{h: newHandler(newService(catalogdb.New(d.DB))), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): shops/{id} là @Public() bên Nest
// ⇒ Public() (DecodePathParams rồi chỉ RateLimit theo IP).
//
// Nest khai @Get('me') trước @Get(':id') (shop.controller.ts:24,107); Go chưa
// có route "me" (SP3), nên ở đây {id} nhận cả "me" — proxy giữ GET
// /api/v1/shops/me (mọi hoa/thường) ở Nest bằng rule nest (spec §11.3).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/shops/{id}", m.h.getPublic)
}
````

(e) Wiring:

Trong `cmd/api/wire_catalog.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/catalog/category"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/catalog/category"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/shop"
````

Trong `cmd/api/wire_catalog.go`, thay:

````go
	category.New(category.Deps{DB: d.Pool, Guards: g}).Mount(r)
````

bằng:

````go
	category.New(category.Deps{DB: d.Pool, Guards: g}).Mount(r)
	shop.New(shop.Deps{DB: d.Pool, Guards: g}).Mount(r)
````

- [ ] **Step 5: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/shop/ ./cmd/api/ -count=1 -run 'GetPublic|TestRouter_Shop|TestRouter_Route' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected (`gofmt -l` không in gì):
````
--- PASS: TestHandlerGetPublic_200Envelope (0.00s)
--- PASS: TestHandlerGetPublic_404ShopKhongTonTai (0.00s)
--- PASS: TestHandlerGetPublic_LoiService500_CatLoiChoAccessLog (0.00s)
--- PASS: TestGetPublic_DongSangDTO9Key (0.00s)
--- PASS: TestGetPublic_KhongCoDong_404 (0.00s)
--- PASS: TestGetPublic_LoiStoreDiLen500 (0.00s)
--- SKIP: TestStore_GetPublic_200VaDangID (0.00s)
--- SKIP: TestStore_GetPublic_404Va500 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/shop	0.004s
--- PASS: TestRouter_RouteKhongPublicTra401 (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401 (0.00s)
--- PASS: TestRouter_RouteKhongPublicTra401_BatDuocRouteThieuAuthn (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401_BatDuocRoutePublicGanAuthn (0.00s)
--- PASS: TestRouter_Shop_KhopRouteVaParam (0.00s)
    --- PASS: TestRouter_Shop_KhopRouteVaParam//api/v1/shops/ (0.00s)
    --- PASS: TestRouter_Shop_KhopRouteVaParam//api/v1/shops// (0.00s)
    --- PASS: TestRouter_Shop_KhopRouteVaParam//api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db// (0.00s)
    --- PASS: TestRouter_Shop_KhopRouteVaParam//api/v1/shops/%FF (0.00s)
    --- PASS: TestRouter_Shop_KhopRouteVaParam//api/v1/shops/%ff (0.00s)
    --- PASS: TestRouter_Shop_KhopRouteVaParam//api/v1/shops/%E0%A4 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.010s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./internal/catalog/shop/ -count=1 -run 'TestStore' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestStore_GetPublic_200VaDangID (0.67s)
    --- PASS: TestStore_GetPublic_200VaDangID/thuong (0.00s)
    --- PASS: TestStore_GetPublic_200VaDangID/HOA (0.00s)
    --- PASS: TestStore_GetPublic_200VaDangID/ngoac-nhon (0.00s)
    --- PASS: TestStore_GetPublic_200VaDangID/hex32-lien (0.00s)
    --- PASS: TestStore_GetPublic_200VaDangID/nhom-4 (0.00s)
--- PASS: TestStore_GetPublic_404Va500 (0.64s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/shop	1.314s
````

- [ ] **Step 6: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add db/query/catalog/shop.sql internal/catalog/internal/catalogdb/ internal/catalog/shop/ cmd/api/wire_catalog.go cmd/api/router_test.go
git commit -F - <<'EOF'
feat(catalog): route GET /shops/{id} — module catalog/shop, query như Prisma findFirst

- sqlc: GetPublicShop (db/query/catalog/shop.sql) — 9 cột, id dạng text rồi
  ::uuid, status = 1, KHÔNG lọc deleted, LIMIT 1.
- service.GetPublic: pgx.ErrNoRows ⇒ 404 "Shop không tồn tại hoặc đã ngừng
  hoạt động" (loiKhongTimThay của package); lỗi khác bọc %w ⇒ 500; không
  uuid.Parse.
- DTO Shop 9 field theo thứ tự model Prisma, description/logoUrl null có key;
  handler dùng httpx.Fail.
- Module mới catalog/shop, Mount với guard.Public(); wire_catalog.go gắn nó;
  publicRoutes kèm bằng chứng @Public() (shop.controller.ts:107-113); router
  test khoá {id} nhận "admin"/"abc", param rỗng và "/" thừa 404, %FF/%ff/%E0%A4
  400 giữ nguyên chuỗi thô.
- store_integration_test: status 0/-1/2 ⇒ 404, deleted=1 vẫn 200, dạng id
  HOA/{…}/hex32/nhóm 4, 22P02 và 22021 (NUL) ⇒ 500.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected: `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`. `make test` có 26 package `ok`, 0 FAIL; package mới `internal/catalog/shop` nâng số này từ 25 lên 26. `make test-int` có 21 package `ok`, 0 FAIL: 269 dòng `--- PASS` ở mức top-level và 1 `--- SKIP` là `TestAuthn_TokenNestJS_GoVerifyDuoc` (do `env -u RUN_CROSS_BACKEND`). `make sqlc-drift` exit 0, không in dòng `drift:`.

#### Phần B — golden thật, rule shadow (commit 2)

- [ ] **Step 7: Test rule trên `routes.yaml` thật, thấy đỏ**

Trong `internal/proxy/routes_test.go`, thay:

````go
			t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule \"GET /api/v1/shops/me\" mode nest", c.method, c.path, got)
		}
	}
}
````

bằng:

````go
			t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule \"GET /api/v1/shops/me\" mode nest", c.method, c.path, got)
		}
	}
}

// TestRoutesYAML_ShopsIDShadow: routes.yaml THẬT đưa GET /api/v1/shops/{id}
// lên shadow (spec §11.A) mà KHÔNG nuốt /shops/me: mọi segment đơn khác "me"
// (không phân biệt hoa thường) vào rule {id}, kể cả "m%65" — Express so trên
// path thô nên Nest cũng coi đó là :id (KS1b mảng shops, C6). Rule shadow so
// literal phân biệt hoa thường: /API/... về "*" (ID-003).
func TestRoutesYAML_ShopsIDShadow(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const uuid = "019ea7e7-6e96-719b-8d0f-c4849ec277db"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/shops/" + uuid, "GET /api/v1/shops/{id}"},
		{"GET", "/api/v1/shops/" + uuid + "/", "GET /api/v1/shops/{id}"},
		{"HEAD", "/api/v1/shops/" + uuid, "GET /api/v1/shops/{id}"},
		{"GET", "/api/v1/shops/abc", "GET /api/v1/shops/{id}"},
		{"GET", "/api/v1/shops/admin", "GET /api/v1/shops/{id}"},
		{"GET", "/api/v1/shops/m%65", "GET /api/v1/shops/{id}"},
		{"GET", "/api/v1/shops/Me", "GET /api/v1/shops/me"},
		// Segment rỗng không khớp rule nào, kể cả "*" (P7): Rule rỗng, mode nest.
		{"GET", "/api/v1/shops//", ""},
		{"GET", "/api/v1/shops/" + uuid + "//", ""},
		{"GET", "/API/v1/shops/" + uuid, "*"},
	} {
		got := tbl.Match(c.method, c.path)
		if got.Match != c.rule {
			t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule %q", c.method, c.path, got, c.rule)
		}
		muonMode := ModeNest
		if c.rule == "GET /api/v1/shops/{id}" {
			muonMode = ModeShadow
		}
		if got.Mode != muonMode {
			t.Errorf("routes.yaml: Match(%s %s).Mode = %s, muốn %s", c.method, c.path, got.Mode, muonMode)
		}
	}
}
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML'`
Expected:
````
--- FAIL: TestRoutesYAML_ShopsIDShadow (0.00s)
    routes_test.go:488: routes.yaml: Match(GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/shops/{id}"
    routes_test.go:495: routes.yaml: Match(GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db).Mode = nest, muốn shadow
    routes_test.go:488: routes.yaml: Match(GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db/) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/shops/{id}"
    routes_test.go:495: routes.yaml: Match(GET /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db/).Mode = nest, muốn shadow
    routes_test.go:488: routes.yaml: Match(HEAD /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/shops/{id}"
    routes_test.go:495: routes.yaml: Match(HEAD /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db).Mode = nest, muốn shadow
    routes_test.go:488: routes.yaml: Match(GET /api/v1/shops/abc) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/shops/{id}"
    routes_test.go:495: routes.yaml: Match(GET /api/v1/shops/abc).Mode = nest, muốn shadow
    routes_test.go:488: routes.yaml: Match(GET /api/v1/shops/admin) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/shops/{id}"
    routes_test.go:495: routes.yaml: Match(GET /api/v1/shops/admin).Mode = nest, muốn shadow
    routes_test.go:488: routes.yaml: Match(GET /api/v1/shops/m%65) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/shops/{id}"
    routes_test.go:495: routes.yaml: Match(GET /api/v1/shops/m%65).Mode = nest, muốn shadow
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.005s
FAIL
````

- [ ] **Step 8: Rule shadow và mục golden**

Rule đứng ngay sau rule nest `/shops/me`, vì rule đầu tiên khớp sẽ thắng. Kết quả là một dòng theo khoá chính, tất định, nên không khai `unordered`.

Trong `routes.yaml`, thay:

````yaml
- match: "*"
````

bằng:

````yaml
# shops/{id}: một dòng theo khoá chính, tất định — không khai unordered.
- match: "GET /api/v1/shops/{id}"
  mode: shadow
- match: "*"
````

19 mục đều có id bắt đầu bằng `shops-by-id`, để `CHI_MUC` chụp đúng nhóm này. Mọi mục dùng chung một điều kiện fixture. Path `{…}` phải đặt trong nháy đơn.

Trong `test/golden/requests.yaml`, thay:

````yaml
  note: Seed nhánh sâu 4 tầng (403 → 404 → 405 → 406) ⇒ 4 node, root trước.
````

bằng:

````yaml
  note: Seed nhánh sâu 4 tầng (403 → 404 → 405 → 406) ⇒ 4 node, root trước.

- id: shops-by-id
  method: GET
  path: /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Shop dev (status=1, deleted=0, logo_url NULL): 9 key theo thứ tự model
    Prisma, msg "Lấy thông tin shop thành công". Fixture WHERE: shop này + 4
    shop seed 5b1b… (status 0/-1, deleted=1, description NULL) — ca 404 chỉ
    chứng minh Go lọc đúng khi bảng còn dòng bị lọc.

- id: shops-by-id-head
  method: HEAD
  path: /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: Express chạy handler GET cho HEAD và bỏ thân; Go dùng middleware.GetHead.

- id: shops-by-id-gach-cuoi
  method: GET
  path: /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db/
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: Express strict:false nhận MỘT "/" cuối; Go dùng middleware.RoutePath.

- id: shops-by-id-uuid-hoa
  method: GET
  path: /api/v1/shops/019EA7E7-6E96-719B-8D0F-C4849EC277DB
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    id đi dạng text rồi ::uuid phía server: PG uuid_in nhận chữ HOA, data vẫn
    in id chữ thường lấy từ DB. Không uuid.Parse ở Go (spec §11.A).

- id: shops-by-id-ngoac-nhon
  method: GET
  path: '/api/v1/shops/{019ea7e7-6e96-719b-8d0f-c4849ec277db}'
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    PG uuid_in nhận {…}. Chụp gửi "{" thô tới Nest; replay qua net/http gửi
    %7B…%7D (EscapedPath) — cùng id sau khi decode, như proxy chuyển tiếp.

- id: shops-by-id-hex32
  method: GET
  path: /api/v1/shops/019ea7e76e96719b8d0fc4849ec277db
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: PG uuid_in nhận 32 hex liền, không gạch.

- id: shops-by-id-pct30
  method: GET
  path: /api/v1/shops/%3019ea7e7-6e96-719b-8d0f-c4849ec277db
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    "%30" là "0": Express decode param đúng một lần ⇒ 200. Có RawPath nên chi
    trả param THÔ; thiếu DecodePathParams thì Go ra 500 (KS1b bản sửa C7).

- id: shops-by-id-khong-ton-tai
  method: GET
  path: /api/v1/shops/019ea7e7-0000-7000-8000-000000000000
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    uuid hợp lệ, không có dòng ⇒ 404 "Shop không tồn tại hoặc đã ngừng hoạt
    động" (shop.service.ts:127).

- id: shops-by-id-id-rac
  method: GET
  path: /api/v1/shops/abc
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Không pipe, Prisma gửi nguyên chuỗi: PG từ chối (22P02) ⇒ 500 "Internal
    server error". trafficgen giữ id rác ở mức ~5% vì mỗi 500 Nest ghi stack.

- id: shops-by-id-admin
  method: GET
  path: /api/v1/shops/admin
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Một segment "admin" không phải route admin (GET admin/list có 2 segment):
    Nest coi là :id ⇒ 500 do 22P02 (KS1b mảng shops, C8).

- id: shops-by-id-pct00
  method: GET
  path: /api/v1/shops/%00
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    "%00" decode ra NUL (UTF-8 hợp lệ, qua được DecodeSegments): PG từ chối
    byte 0x00 trong text (22021) ⇒ 500 ở cả hai phía.

- id: shops-by-id-pct-ff
  method: GET
  path: /api/v1/shops/%FF
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Escape hợp lệ nhưng UTF-8 hỏng ⇒ 400 "Failed to decode param '%FF'" trước
    mọi guard (DecodeSegments, spec §11.4).

- id: shops-by-id-pct-ff-thuong
  method: GET
  path: /api/v1/shops/%ff
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Như pct-ff nhưng hex chữ thường: message giữ NGUYÊN chuỗi thô '%ff' (Go
    đọc RawPath, không phải EscapedPath chuẩn hoá thành %FF).

- id: shops-by-id-param-rong
  method: GET
  path: /api/v1/shops//
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Segment rỗng: path-to-regexp không cho :id rỗng ⇒ 404 "Cannot GET
    <originalUrl>". Proxy không khớp rule nào (segment rỗng ⇒ nest), nhưng
    router Go vẫn phải trả đúng: chi khớp {id}="" nên DecodePathParams trả 404.

- id: shops-by-id-hai-gach-cuoi
  method: GET
  path: /api/v1/shops/019ea7e7-6e96-719b-8d0f-c4849ec277db//
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Hai "/" cuối: Express chỉ bỏ qua MỘT ⇒ 404 "Cannot GET <originalUrl>";
    RoutePath chỉ cắt một "/" nên Go cũng 404.

- id: shops-by-id-seed-status-0
  method: GET
  path: /api/v1/shops/5b1b0000-0000-7000-8000-000000000101
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: Seed status=0 (tạm ngưng) ⇒ 404 vì findFirst lọc status = 1.

- id: shops-by-id-seed-status-am
  method: GET
  path: /api/v1/shops/5b1b0000-0000-7000-8000-000000000102
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: Seed status=-1 (admin ban) ⇒ 404 như status=0.

- id: shops-by-id-seed-da-xoa
  method: GET
  path: /api/v1/shops/5b1b0000-0000-7000-8000-000000000103
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Seed status=1, deleted=1: findFirst KHÔNG lọc deleted ⇒ 200 kèm
    "deleted":1 (KS1b mảng shops, bản sửa C2).

- id: shops-by-id-seed-co-logo
  method: GET
  path: /api/v1/shops/5b1b0000-0000-7000-8000-000000000104
  fixture: ["catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'"]
  note: >
    Seed description NULL, logo_url khác NULL ⇒ "description":null,
    "logoUrl":"https://…" — key null vẫn có mặt.
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:
````
--- PASS: TestRoutesYAML_ShopsMeVeNest (0.00s)
--- PASS: TestRoutesYAML_ShopsIDShadow (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.003s
````

Run: `go test -short ./cmd/api/ -count=1 -run 'TestGoldenFixture'`
Expected: có 19 dòng `chưa có golden`, thứ tự đổi theo lần chạy; `<repo>` là thư mục cây.
````
--- FAIL: TestGoldenFixture_KhopRequestsYAMLVaFile (0.01s)
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-gach-cuoi" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-gach-cuoi": open <repo>/test/golden/responses/shops-by-id-gach-cuoi.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-pct-ff" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-pct-ff": open <repo>/test/golden/responses/shops-by-id-pct-ff.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-param-rong" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-param-rong": open <repo>/test/golden/responses/shops-by-id-param-rong.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-uuid-hoa" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-uuid-hoa": open <repo>/test/golden/responses/shops-by-id-uuid-hoa.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-ngoac-nhon" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-ngoac-nhon": open <repo>/test/golden/responses/shops-by-id-ngoac-nhon.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-hex32" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-hex32": open <repo>/test/golden/responses/shops-by-id-hex32.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-pct00" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-pct00": open <repo>/test/golden/responses/shops-by-id-pct00.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-pct30" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-pct30": open <repo>/test/golden/responses/shops-by-id-pct30.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-id-rac" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-id-rac": open <repo>/test/golden/responses/shops-by-id-id-rac.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-hai-gach-cuoi" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-hai-gach-cuoi": open <repo>/test/golden/responses/shops-by-id-hai-gach-cuoi.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-seed-status-am" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-seed-status-am": open <repo>/test/golden/responses/shops-by-id-seed-status-am.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-khong-ton-tai" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-khong-ton-tai": open <repo>/test/golden/responses/shops-by-id-khong-ton-tai.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-admin" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-admin": open <repo>/test/golden/responses/shops-by-id-admin.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-pct-ff-thuong" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-pct-ff-thuong": open <repo>/test/golden/responses/shops-by-id-pct-ff-thuong.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-seed-da-xoa" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-seed-da-xoa": open <repo>/test/golden/responses/shops-by-id-seed-da-xoa.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-head" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-head": open <repo>/test/golden/responses/shops-by-id-head.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-seed-status-0" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-seed-status-0": open <repo>/test/golden/responses/shops-by-id-seed-status-0.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id": open <repo>/test/golden/responses/shops-by-id.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "shops-by-id-seed-co-logo" kèm fixture [catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "shops-by-id-seed-co-logo": open <repo>/test/golden/responses/shops-by-id-seed-co-logo.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
--- FAIL: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.00s)
    golden_fixture_test.go:160: ../../routes.yaml: 3 rule shadow/go được đối chiếu với 20 golden kèm fixture
    golden_fixture_test.go:163: rule "GET /api/v1/shops/{id}" mode shadow: không golden kèm fixture nào có request khớp rule này (theo proxy.Table.Match) — thêm mục kèm fixture vào test/golden/requests.yaml rồi chụp bằng scripts/capture-golden.sh
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.013s
FAIL
````

- [ ] **Step 9: Chụp golden thật từ NestJS**

Điều kiện (chỉ đọc): Nest nghe ở `:8100`, và seed Task 11 đã có trên DB dev.

Run: `docker exec flashsale_postgres psql -U root -d flashsale -Atc "SELECT count(*) FROM catalog.shops WHERE id::text LIKE '5b1b%'" && python3 -c "import http.client; c=http.client.HTTPConnection('localhost',8100,timeout=5); c.request('GET','/api/v1/health/live'); print(c.getresponse().status)"`
Expected: `4`, rồi `200`. Nếu khác thì **dừng lại và hỏi chủ dự án**, không tự khởi động gì.

Run: `CHI_MUC=shops-by-id NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh`
Expected:
````
fixture test/golden/fixtures/shops-by-id.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-head.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-gach-cuoi.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-uuid-hoa.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-ngoac-nhon.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-hex32.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-pct30.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-khong-ton-tai.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-id-rac.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-admin.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-pct00.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-pct-ff.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-pct-ff-thuong.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-param-rong.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-hai-gach-cuoi.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-seed-status-0.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-seed-status-am.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-seed-da-xoa.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
fixture test/golden/fixtures/shops-by-id-seed-co-logo.sql (5 dòng INSERT: catalog.shops WHERE id = '019ea7e7-6e96-719b-8d0f-c4849ec277db' OR id::text LIKE '5b1b%')
shops-by-id                  -> 200
shops-by-id-head             -> 200
shops-by-id-gach-cuoi        -> 200
shops-by-id-uuid-hoa         -> 200
shops-by-id-ngoac-nhon       -> 200
shops-by-id-hex32            -> 200
shops-by-id-pct30            -> 200
shops-by-id-khong-ton-tai    -> 404
shops-by-id-id-rac           -> 500
shops-by-id-admin            -> 500
shops-by-id-pct00            -> 500
shops-by-id-pct-ff           -> 400
shops-by-id-pct-ff-thuong    -> 400
shops-by-id-param-rong       -> 404
shops-by-id-hai-gach-cuoi    -> 404
shops-by-id-seed-status-0    -> 404
shops-by-id-seed-status-am   -> 404
shops-by-id-seed-da-xoa      -> 200
shops-by-id-seed-co-logo     -> 200

Đã chụp 19/19 request vào test/golden/responses/
````
Lệnh sinh ra 19 file `test/golden/responses/shops-by-id*.json` và 19 file `test/golden/fixtures/shops-by-id*.sql`, mỗi fixture 5 dòng `INSERT`. Không sửa tay file nào. Lúc soạn plan, chạy lại lệnh này trên chính cây đã commit thì `git status --short` vẫn sạch: 38 file ra đúng từng byte.

- [ ] **Step 10: Replay trên router thật, thấy xanh**

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -run 'TestGoldenFixture' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)|golden_fixture_test.go:4'`
Expected:
````
--- PASS: TestGoldenFixture_KhopRequestsYAMLVaFile (0.01s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.00s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_shadow_có_golden_khớp_thì_không_vi_phạm;_rule_nest_không_cần_golden (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/HEAD,_dấu_/_cuối_và_query_string_khớp_rule_GET_như_proxy_thật (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_go_không_golden_nào_khớp (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/golden_khớp_rule_ĐỨNG_TRƯỚC_không_phủ_rule_sau_(rule_đầu_tiên_thắng) (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_so_theo_EscapedPath_như_proxy:_%2F_không_tách_segment (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/sai_method_không_phủ_rule (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/không_có_golden_kèm_fixture_nào_thì_mọi_rule_shadow/go_đều_vi_phạm (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_không_parse_được_là_vi_phạm,_không_bị_bỏ_qua (0.00s)
    golden_fixture_test.go:417: ID-001: NestJS 304; Go cố ý trả như golden "categories-tree"
--- PASS: TestGoldenFixture_ReplayRouterThat (28.35s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb (0.69s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-gach-cuoi (0.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-head (0.63s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-id-rac (0.62s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-khong-ton-tai (0.61s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-ngoac-nhon (0.63s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-param-rong (0.60s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct-ff (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct30 (0.63s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-co-icon (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-da-tat (0.67s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-sau-4-tang (0.69s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-tree (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-uuid-hoa (0.71s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-bearer-rac (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-gach-cuoi (0.59s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-head (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-if-none-match (0.61s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-query-la (0.60s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-admin (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-gach-cuoi (0.72s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-hai-gach-cuoi (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-head (0.67s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-hex32 (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-id-rac (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-khong-ton-tai (0.78s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-ngoac-nhon (0.79s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-param-rong (0.84s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct-ff (0.87s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct-ff-thuong (0.94s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct00 (0.86s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct30 (0.91s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-co-logo (0.86s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-da-xoa (0.98s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-status-0 (0.95s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-status-am (0.99s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-uuid-hoa (0.84s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	28.368s
````
Cả 19 golden của shops khớp ngay, không phải sửa Go. Nếu có golden lệch thì sửa Go, không sửa golden (Global Constraints).

- [ ] **Step 11: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add routes.yaml internal/proxy/routes_test.go test/golden/requests.yaml \
  test/golden/responses/shops-by-id*.json test/golden/fixtures/shops-by-id*.sql
git commit -F - <<'EOF'
test(golden): chụp golden shops/{id} từ NestJS, rule shadow

- requests.yaml: 19 mục shops-by-id* kèm fixture WHERE (shop dev
  019ea7e7-6e96… + 4 shop seed 5b1b…, 5 dòng): 200, HEAD, "/" cuối, UUID HOA,
  {uuid}, 32 hex, %30…, không tồn tại (404), abc/admin/%00 (500), %FF và %ff
  (400, giữ nguyên chuỗi thô), param rỗng và hai "/" cuối (404), seed status
  0/-1 (404), deleted=1 (200), description NULL + logo (200).
- Golden + fixture chụp thật từ Nest :8100 (CHI_MUC=shops-by-id); replay trên
  router thật khớp cả 19, không cần sửa Go.
- routes.yaml: GET /api/v1/shops/{id} → shadow, ngay sau rule nest /shops/me.
  routes_test khoá trên routes.yaml thật: uuid, abc, admin, m%65, HEAD, "/"
  cuối vào {id}; /shops/Me về rule nest; segment rỗng không khớp rule nào.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected: `make test` có 26 package `ok`, 0 FAIL. `make test-int` có 21 package `ok`, 0 FAIL: 270 dòng `--- PASS` ở mức top-level và 1 `--- SKIP` như Step 6. `make sqlc-drift` exit 0, và `git status --short` sạch.

---

### Task 15: Route `GET /api/v1/products/{productId}/images` (module mới `catalog/productimage`, đọc chéo `catalog.products`)

Route thứ ba của lát 1b.1 theo thứ tự cắt (spec §11.0, §11.A; KS1b mảng `GET /products/:productId/images`, bản sửa C1). Service port `ProductImageService.list` (`product-image.service.ts:35-41`) bằng **hai query riêng lẻ cùng dạng Prisma**, không bọc transaction:
- Q1 là `ensureProductExists` (`:115-121`): `products WHERE id = $1 AND deleted = 0 LIMIT 1`, **không** xét `status`;
- Q2 là `findMany`: `product_images WHERE product_id = $1 ORDER BY position ASC, created_at ASC`, **không** tie-break.

Id đi dạng text rồi `::text::uuid` để PG `uuid_in` quyết định hợp lệ. `catalog/productimage` là module mới, đã có trong `moduleADR004`. `db/ownership.yaml` đã ghi `catalog.product_images.owner: catalog/productimage` và có `catalog/productimage` trong `catalog.products.readers`, nên không sửa hai chỗ đó. Route lên `shadow` với `unordered: [{path: data, by: [position, createdAt]}]` (spec §11.5), sau khi golden chụp thật từ Nest (kèm fixture `WHERE`) replay xanh trên router thật.

Hợp đồng Nest (KS1b mảng images §2, và probe lại trên `:8100` lúc soạn plan, sau khi seed Task 11 đã nạp). `D` = sản phẩm dev `019ea7e7-736c-753f-a134-600cdf4d7387`:

| Request (segment productId) | Nest |
|---|---|
| `D` | 200, mảng 3 ảnh (position 0/1/2), mỗi phần tử 8 key; msg `Lấy danh sách ảnh sản phẩm thành công` |
| `D` viết HOA, `{D}` thô, 32 hex liền, `%30…` (chữ `0` đầu bị encode), `/images/`, HEAD | 200 như trên (HEAD thân rỗng) |
| uuid hợp lệ không có dòng | 404 `Không tìm thấy sản phẩm` |
| `abc`, `skus`, `a%2Fb`, `%00` | 500 `Internal server error` (22P02; `%00` là 22021) |
| `%FF`, `%ff`, `%C0%AF`; `abc/images/%ED%A0%80` | 400 `Failed to decode param '<segment thô>'`, không có `X-Correlation-ID` |
| `/products//images`, `/products//images/`, `/products/D/images//` | 404 `Cannot GET <originalUrl>` |
| seed `…0201` (`deleted=1`, có 1 ảnh) | 404 như uuid không tồn tại |
| seed `…0202` (`status=0`, `deleted=0`) | 200 kèm 1 ảnh (route **không** xét status) |
| seed `…0203` (không ảnh) | 200, `"data":[]` |
| seed `…0204` (ảnh `…2041`, `…2042` trùng `(position, created_at)`; `…2042` có `alt` NULL) | 200, 2 ảnh, `"alt":null` có key |

Mỗi phần tử `data` có đúng 8 key `id, productId, url, alt|null, position, isMain, createdAt, updatedAt`. `position` là số, `isMain` là bool, `productId` là chữ thường lấy từ DB.

Quyết định khi soạn (đã chạy thật):
- **File query tên `productimage.sql`** (không `product_image.sql`): `moduleCuaFileQuery` đọc `product_image` thành module `product`, chủ đề `image`, và luật (c) (`kiemGoiMethodSinh`) sẽ đỏ. Q1 đọc chéo `catalog.products` nằm **trong** file này, khai bằng header `-- cross-read: catalog.products (chủ: catalog/product)` (ADR-004 §6; test/arch không ép phía đọc).
- **Q1 `:one` trả `uuid.UUID`**, service dịch `pgx.ErrNoRows` sang 404 và **không chạy Q2**. Q2 nhận uuid lấy từ Q1: Prisma truyền lại chuỗi thô, nhưng PG so bằng giá trị uuid nên ra cùng tập dòng. Lỗi 404 kèm nguyên văn message dùng kiểu `loiKhongTimThay` riêng của package `productimage`, theo mẫu Task 13–14.
- **Mảng rỗng ra `[]`**: sqlc `:many` trả nil slice khi không có dòng. Service luôn `make([]Image, 0, len(rows))`.
- **`unordered` by `[position, createdAt]`**: thứ tự hai ảnh tie do PG quyết định. Đã thử: đổi ORDER BY trong code sinh thành `…, id DESC` (Go ra `…2042` trước `…2041`) thì `products-images-seed-anh-trung` vẫn xanh khi có `unordered`, và ra `diff` (`data[0].id: nest=…2041 go=…2042`) khi bỏ khối `unordered` khỏi `routes.yaml`. Dãy khoá `by` vẫn so theo vị trí, nên quên `ORDER BY` vẫn bị bắt.
- **Fixture `WHERE`, không nguyên bảng**: `product_images` nguyên bảng khoảng 49 MB, `products` khoảng 30 MB (KS1b mảng images §3). Mọi mục dùng chung hai điều kiện: sản phẩm `D` cùng 4 sản phẩm seed `5b1b…`, và ảnh của 5 sản phẩm đó (5 + 7 dòng). Nhờ vậy ca 404 của seed `deleted=1` chứng minh Go **lọc** đúng khi bảng có dòng bị lọc. Đã thử: bỏ `AND deleted = 0` khỏi code sinh thì replay `products-images-seed-da-xoa` ra `diff` (`status: nest=404 go=200`). Fixture không kèm `catalog.shops`: route không đọc bảng này, và fixture được nạp với `DISABLE TRIGGER ALL` nên FK `shop_id` không chặn.
- **Không có golden `If-None-Match`, `?x=1`, `Bearer rac`, `/Products/…/Images`**. `If-None-Match` phải đăng ký lệch ID-001 như tree. Hai ca query và Bearer không đi qua nhánh code mới nào. `/Products/…/Images` là ID-003: rule shadow phân biệt hoa thường nên proxy chuyển nó về Nest, và `TestRoutesYAML_ProductImagesShadow` khoá điều đó.
- `/products//images` và `/products/D/images//` không khớp rule nào ở proxy (segment rỗng ⇒ nest, P7). Hai mục này vẫn có golden để khoá router Go khi nhận trực tiếp.
- `sqlc.yaml`, `db/ownership.yaml` và `test/arch` **không đổi**.

**Files:**
- Create: `db/query/catalog/productimage.sql`
- Sinh lại: `internal/catalog/internal/catalogdb/{productimage.sql.go,models.go}` (`make sqlc`, không sửa tay)
- Create: `internal/catalog/productimage/{dto,service,handler,module}.go`
- Test (create): `internal/catalog/productimage/{service_test,handler_test,store_integration_test}.go`
- Modify: `cmd/api/wire_catalog.go`; test `cmd/api/router_test.go` (`publicRoutes` + `TestRouter_ProductImages_KhopRouteVaParam`)
- Modify: `routes.yaml` (rule `shadow` + `unordered`), `test/golden/requests.yaml` (19 mục); test `internal/proxy/routes_test.go` (`TestRoutesYAML_ProductImagesShadow`)
- Sinh bằng chụp thật: `test/golden/responses/products-images*.json`, `test/golden/fixtures/products-images*.sql` (19 + 19 file)

**Interfaces:**
- Consumes: `guard.Set.Public()` (có `middleware.DecodePathParams` ở đầu, Task 8); `middleware.DecodeSegments` (Task 7; response 400 không có `X-Correlation-ID` từ Task 13); `httpx.Fail`, `httpx.WithErrSlot`, `httpx.ErrFrom` (Task 9); `proxy.Table.Match`, `Rule.Spec`, `CompareSpec.Unordered`, `ModeShadow`, `ModeNest` (Task 1–3); differ `unordered` theo `by` và `ChiUnordered` trong golden replay (Task 4); fixture `WHERE` và `scripts/capture-golden.sh` với `CHI_MUC` (Task 10); seed `5b1b0000-0000-7000-8000-00000000020{1..4}` và ảnh `…2011`, `…2021`, `…2041`, `…2042` trên DB dev (Task 11); `httpx.NewTime`, `httpx.StatusFor`, `testdb.TaoDatabaseCoSchema`, `pg.New`, `goiRouter`, `buildMux`, `buildRouter`, `testDeps` (lát 1a).
- Produces:
  ````go
  // package catalogdb (sinh bởi sqlc)
  type CatalogProductImage struct {
  	ID        uuid.UUID
  	ProductID uuid.UUID
  	Url       string
  	Alt       *string
  	Position  int32
  	IsMain    bool
  	CreatedAt time.Time
  	UpdatedAt time.Time
  }
  func (q *Queries) GetProductIDForImages(ctx context.Context, productID string) (uuid.UUID, error)
  func (q *Queries) ListProductImages(ctx context.Context, productID uuid.UUID) ([]CatalogProductImage, error)

  // package productimage
  type Deps struct{ DB *pgxpool.Pool; Guards guard.Set }
  func New(d Deps) *Module
  func (m *Module) Mount(r chi.Router) // r.With(m.guards.Public()).Get("/products/{productId}/images", m.h.list)
  type Image struct { /* 8 field, thứ tự model Prisma */ }
  func (s *service) List(ctx context.Context, productID string) ([]Image, error) // không bao giờ trả nil slice khi err == nil
  type loiKhongTimThay string // Is(httpx.ErrNotFound), UserMessage()
  const errKhongTimThaySanPham = loiKhongTimThay("Không tìm thấy sản phẩm")
  type imageService interface{ List(ctx context.Context, productID string) ([]Image, error) } // handler.go
  type store interface { // service.go
  	GetProductIDForImages(ctx context.Context, productID string) (uuid.UUID, error)
  	ListProductImages(ctx context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductImage, error)
  }
  // Test: nhatKyGoi{idQ1, idQ2}, storeGia{id, errQ1, rows, errQ2, nk}, serviceGia{imgs, err, idNhan},
  // jsonNest, ptr[T], poolTrang, chenSanPham, chenAnh.
  ````
  `routes.yaml`: `GET /api/v1/products/{productId}/images → shadow`, `unordered: [{path: data, by: [position, createdAt]}]`, đứng ngay sau rule `GET /api/v1/shops/{id}` và trước `*`.

#### Phần A — sqlc, module, route (commit 1)

- [ ] **Step 1: Tạo query sqlc rồi sinh code**

Cùng dạng SQL mà Prisma phát ra (KS1b mảng images §1). File phải tên `productimage.sql` để method sinh thuộc module `catalog/productimage` (ADR-004 §8.2, luật (c)).

Tạo `db/query/catalog/productimage.sql`:

````sql
-- db/query/catalog/productimage.sql
-- Module catalog/productimage (chủ bảng catalog.product_images, db/ownership.yaml).
-- cross-read: catalog.products (chủ: catalog/product)
--
-- Tên file PHẢI là productimage (không product_image): moduleCuaFileQuery
-- đọc "product_image" thành module product, chủ đề image — method sinh sẽ
-- thuộc catalog/product và luật (c) (kiemGoiMethodSinh) đỏ khi productimage
-- gọi nó (KS1b mảng images §6).

-- name: GetProductIDForImages :one
-- cross-read: catalog.products (chủ: catalog/product)
-- GET /api/v1/products/{productId}/images (spec SP1 §11.A) — Q1 của list(),
-- ensureProductExists (product-image.service.ts:115-121), cùng dạng SQL
-- Prisma phát ra (KS1b mảng images §1): lọc id + deleted = 0, KHÔNG xét
-- status (sản phẩm status=0 vẫn 200). deleted = 0 là so BẰNG: mọi giá trị
-- khác 0 đều 404 — khác route detail, không dùng chung helper "sản phẩm còn
-- sống". id đi dạng TEXT rồi ép phía server: PG uuid_in quyết định hợp lệ như
-- Prisma (HOA, {…}, 32 hex liền → hợp lệ; "abc", "a/b" → 22P02 → 500). id là
-- khoá chính nên LIMIT 1 cho cùng kết quả với LIMIT 1 OFFSET 0 của Prisma.
SELECT id FROM catalog.products
WHERE id = sqlc.arg(product_id)::text::uuid AND deleted = 0
LIMIT 1;

-- name: ListProductImages :many
-- Q2 của list() (product-image.service.ts:37-40): 8 cột theo thứ tự model
-- Prisma, ORDER BY position, created_at, KHÔNG tie-break theo id — giữ nguyên
-- Prisma (S6); hai ảnh trùng (position, created_at) có thứ tự không xác định,
-- differ so đoạn đó như multiset (routes.yaml unordered by
-- [position, createdAt]). Prisma truyền lại chuỗi thô productId; ở đây nhận
-- uuid lấy từ Q1 — cùng giá trị nên cùng tập dòng. Bỏ OFFSET 0 của Prisma.
SELECT id, product_id, url, alt, "position", is_main, created_at, updated_at
FROM catalog.product_images
WHERE product_id = sqlc.arg(product_id)
ORDER BY "position" ASC, created_at ASC;
````

Run: `make sqlc && git status --short && grep -n '^func (q \*Queries)' internal/catalog/internal/catalogdb/productimage.sql.go && sed -n '/type CatalogProductImage /,/^}/p' internal/catalog/internal/catalogdb/models.go`
Expected:
````
find internal -type f -name '*.go' \
	-exec awk 'FNR == 1 && $0 == "// Code generated by sqlc. DO NOT EDIT." { print FILENAME } { nextfile }' {} + \
	| xargs rm -f --
sqlc generate
 M internal/catalog/internal/catalogdb/models.go
?? db/query/catalog/productimage.sql
?? internal/catalog/internal/catalogdb/productimage.sql.go
38:func (q *Queries) GetProductIDForImages(ctx context.Context, productID string) (uuid.UUID, error) {
58:func (q *Queries) ListProductImages(ctx context.Context, productID uuid.UUID) ([]CatalogProductImage, error) {
type CatalogProductImage struct {
	ID        uuid.UUID
	ProductID uuid.UUID
	Url       string
	Alt       *string
	Position  int32
	IsMain    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}
````
Không có `pgtype.*`, không có `**`: luật 10 xanh mà không cần đổi override.

- [ ] **Step 2: Viết test đỏ**

(a) Service: store giả ghi tham số từng query. Có 4 test:
- đổi dòng sang DTO đủ 8 key (`alt` null, mili giây `.000`, `<>&` không escape khi mã hoá như `JSON.stringify`, thứ tự giữ nguyên thứ tự Q2), Q1 nhận nguyên chuỗi và Q2 nhận uuid từ Q1;
- không ảnh ra `[]`;
- `pgx.ErrNoRows` ra 404 nguyên văn và không gọi Q2;
- lỗi ở Q1 hoặc Q2 đi lên 500.

Tạo `internal/catalog/productimage/service_test.go`:

````go
package productimage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// nhatKyGoi ghi tham số mỗi query nhận được, để test khoá cả luồng gọi (Q2
// chỉ chạy khi Q1 có dòng).
type nhatKyGoi struct {
	idQ1 []string
	idQ2 []uuid.UUID
}

// storeGia thay catalogdb.Queries: Q1 trả id/errQ1, Q2 trả rows/errQ2, ghi
// tham số vào *nk (nếu khác nil).
type storeGia struct {
	id    uuid.UUID
	errQ1 error
	rows  []catalogdb.CatalogProductImage
	errQ2 error
	nk    *nhatKyGoi
}

func (s storeGia) GetProductIDForImages(_ context.Context, productID string) (uuid.UUID, error) {
	if s.nk != nil {
		s.nk.idQ1 = append(s.nk.idQ1, productID)
	}
	return s.id, s.errQ1
}

func (s storeGia) ListProductImages(_ context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductImage, error) {
	if s.nk != nil {
		s.nk.idQ2 = append(s.nk.idQ2, productID)
	}
	return s.rows, s.errQ2
}

// jsonNest mã hoá như JSON.stringify: không escape <, >, & (encoding/json mặc
// định escape — envelope của httpx cũng vậy; so có cấu trúc thì hai dạng bằng
// nhau, nên ở đây tắt để so được BYTE với Nest: thứ tự key, null, định dạng
// thời gian).
func jsonNest(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatalf("mã hoá: %v", err)
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

func ptr[T any](v T) *T { return &v }

// Dòng sqlc → DTO: 8 key theo thứ tự model Prisma (KS1b mảng images §2), alt
// null vẫn có key, position là số, isMain là bool, thời gian .SSSZ kể cả mili
// giây .000; thứ tự phần tử giữ nguyên thứ tự Q2 (service không sort). Q1
// nhận NGUYÊN chuỗi param (không uuid.Parse — spec §11.A); Q2 nhận uuid lấy
// từ Q1.
func TestList_DongSangDTO8Key(t *testing.T) {
	pid := uuid.MustParse("5b1b0000-0000-7000-8000-000000000204")
	nk := &nhatKyGoi{}
	svc := newService(storeGia{id: pid, nk: nk, rows: []catalogdb.CatalogProductImage{
		{
			ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000002042"), ProductID: pid,
			Url: "https://cdn.example/a.png?x=<b>&y=1", Alt: nil, Position: 0, IsMain: false,
			CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 9, 19, 9, 0, 0, 204_000_000, time.UTC),
		},
		{
			ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000002041"), ProductID: pid,
			Url: "https://cdn.example/b.png", Alt: ptr("Ảnh chính"), Position: 3, IsMain: true,
			CreatedAt: time.Date(2026, 9, 19, 9, 0, 0, 204_000_000, time.UTC),
			UpdatedAt: time.Date(2026, 9, 19, 9, 0, 1, 0, time.UTC),
		},
	}})
	imgs, err := svc.List(context.Background(), "{5B1B0000-0000-7000-8000-000000000204}")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(nk.idQ1) != 1 || nk.idQ1[0] != "{5B1B0000-0000-7000-8000-000000000204}" {
		t.Errorf("Q1 nhận %q, muốn đúng một lần nguyên chuỗi param", nk.idQ1)
	}
	if len(nk.idQ2) != 1 || nk.idQ2[0] != pid {
		t.Errorf("Q2 nhận %v, muốn đúng một lần uuid %s từ Q1", nk.idQ2, pid)
	}
	want := `[{"id":"5b1b0000-0000-7000-8000-000000002042","productId":"5b1b0000-0000-7000-8000-000000000204",` +
		`"url":"https://cdn.example/a.png?x=<b>&y=1","alt":null,"position":0,"isMain":false,` +
		`"createdAt":"2026-09-19T09:00:00.000Z","updatedAt":"2026-09-19T09:00:00.204Z"},` +
		`{"id":"5b1b0000-0000-7000-8000-000000002041","productId":"5b1b0000-0000-7000-8000-000000000204",` +
		`"url":"https://cdn.example/b.png","alt":"Ảnh chính","position":3,"isMain":true,` +
		`"createdAt":"2026-09-19T09:00:00.204Z","updatedAt":"2026-09-19T09:00:01.000Z"}]`
	if got := jsonNest(t, imgs); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Sản phẩm không ảnh: Q2 trả nil slice (sqlc :many không có dòng) nhưng data
// phải là [] như findMany của Prisma, không phải null.
func TestList_KhongAnh_MangRong(t *testing.T) {
	imgs, err := newService(storeGia{id: uuid.New()}).List(context.Background(), uuid.NewString())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := jsonNest(t, imgs); got != "[]" {
		t.Errorf("List không ảnh = %s, muốn []", got)
	}
}

// Không có dòng id + deleted = 0 (không tồn tại, đã xoá) ⇒ :one trả
// pgx.ErrNoRows ⇒ 404 nguyên văn NotFoundException của
// product-image.service.ts:120, và KHÔNG chạy Q2.
func TestList_KhongCoSanPham_404(t *testing.T) {
	nk := &nhatKyGoi{}
	_, err := newService(storeGia{errQ1: pgx.ErrNoRows, nk: nk}).List(context.Background(), uuid.NewString())
	if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
		t.Errorf("err=%v ⇒ %d %q, muốn 404 \"Không tìm thấy sản phẩm\"", err, status, msg)
	}
	if len(nk.idQ2) != 0 {
		t.Errorf("Q2 bị gọi %d lần sau 404, muốn 0", len(nk.idQ2))
	}
}

// Lỗi khác ở Q1 (22P02 với id rác, pool sập) hay ở Q2 đi lên nguyên, bọc %w
// ⇒ 500 như Prisma ném lỗi thô qua HttpExceptionFilter.
func TestList_LoiStoreDiLen500(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	for ten, st := range map[string]storeGia{
		"Q1": {errQ1: loi},
		"Q2": {id: uuid.New(), errQ2: loi},
	} {
		t.Run(ten, func(t *testing.T) {
			_, err := newService(st).List(context.Background(), "abc")
			if !errors.Is(err, loi) {
				t.Errorf("err = %v, muốn bọc %v", err, loi)
			}
			if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
				t.Errorf("%d %q, muốn 500", status, msg)
			}
		})
	}
}
````

(b) Handler: có 4 test cho envelope 200 (đúng thân Nest đã probe cho seed `…0202`), 200 `[]`, 404 (không cất slot) và 500 (cất slot).

Tạo `internal/catalog/productimage/handler_test.go`:

````go
package productimage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// serviceGia thay service thật cho handler: trả imgs/err và ghi productId
// nhận được vào *idNhan (nếu khác nil).
type serviceGia struct {
	imgs   []Image
	err    error
	idNhan *string
}

func (g serviceGia) List(_ context.Context, productID string) ([]Image, error) {
	if g.idNhan != nil {
		*g.idNhan = productID
	}
	return g.imgs, g.err
}

// goiList gọi handler với param productId đặt sẵn trong route context của
// chi, như sau DecodePathParams (đã decode đúng một lần, không rỗng).
func goiList(svc imageService, productID string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("productId", productID)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products/x/images", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).list(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (product-image.controller.ts:32),
// data là mảng 8 key theo thứ tự model Prisma. productId đi NGUYÊN tới service.
func TestHandlerList_200Envelope(t *testing.T) {
	pid := uuid.MustParse("5b1b0000-0000-7000-8000-000000000202")
	imgs := []Image{{
		ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000002021"), ProductID: pid,
		URL: "https://picsum.photos/seed/5b1b-2021/600/600", Alt: ptr("Product image 1"), Position: 0, IsMain: true,
		CreatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 202_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 202_000_000, time.UTC)),
	}}
	var id string
	rec, _ := goiList(serviceGia{imgs: imgs, idNhan: &id}, "5B1B0000-0000-7000-8000-000000000202")

	// Đúng thân Nest đã probe trên :8100 cho seed …0202 (status=0 vẫn 200).
	want := `{"success":true,"data":[{"id":"5b1b0000-0000-7000-8000-000000002021","productId":"5b1b0000-0000-7000-8000-000000000202",` +
		`"url":"https://picsum.photos/seed/5b1b-2021/600/600","alt":"Product image 1","position":0,"isMain":true,` +
		`"createdAt":"2026-09-19T09:00:00.202Z","updatedAt":"2026-09-19T09:00:00.202Z"}],"msg":"Lấy danh sách ảnh sản phẩm thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "5B1B0000-0000-7000-8000-000000000202" {
		t.Errorf("service nhận productId %q, muốn nguyên chuỗi param", id)
	}
}

// Sản phẩm không ảnh ⇒ 200 với data [] (thân Nest đã probe cho seed …0203).
func TestHandlerList_200MangRong(t *testing.T) {
	rec, _ := goiList(serviceGia{imgs: []Image{}}, "5b1b0000-0000-7000-8000-000000000203")
	want := `{"success":true,"data":[],"msg":"Lấy danh sách ảnh sản phẩm thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
}

// Không có sản phẩm deleted = 0 ⇒ 404 nguyên văn. Lỗi dưới 500 là hợp đồng
// HTTP bình thường: không cất vào slot của AccessLog.
func TestHandlerList_404KhongTimThaySanPham(t *testing.T) {
	rec, req := goiList(serviceGia{err: errKhongTimThaySanPham}, "5b1b0000-0000-7000-8000-000000000201")
	want := `{"success":false,"data":null,"msg":"Không tìm thấy sản phẩm"}`
	if rec.Code != http.StatusNotFound || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 404 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != nil {
		t.Errorf("httpx.ErrFrom = %v, muốn nil cho 404", got)
	}
}

// Lỗi DB (vd 22P02 với productId "abc") ⇒ 500 như Nest; nguyên nhân vào slot
// qua httpx.Fail để AccessLog ghi attr error.
func TestHandlerList_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiList(serviceGia{err: loi}, "abc")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}
````

(c) Store trên PG thật:
- ảnh chèn lệch thứ tự vật lý vẫn ra đúng `position ASC, created_at ASC`;
- `status=0` vẫn 200; không ảnh ra `[]`; `deleted` 1 và 2 ra 404;
- năm dạng id mà PG nhận;
- 22P02 và 22021 ra 500.

Tạo `internal/catalog/productimage/store_integration_test.go`:

````go
package productimage

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func poolTrang(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool
}

// chenSanPham chèn một sản phẩm kèm shop và user chủ (FK products.shop_id →
// catalog.shops, shops.owner_id → iam.users; slug và email UNIQUE).
func chenSanPham(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, status, deleted int32) {
	t.Helper()
	ctx := context.Background()
	chu, shop := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO iam.users (id, email, password, updated_at)
		VALUES ($1, $2, '!khong-dang-nhap', '2026-09-19 09:00:00')`, chu, chu.String()+"@anh.test"); err != nil {
		t.Fatalf("chèn user chủ: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.shops (id, owner_id, name, updated_at)
		VALUES ($1, $2, 'Shop ảnh', '2026-09-19 09:00:00')`, shop, chu); err != nil {
		t.Fatalf("chèn shop: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.products (id, shop_id, name, slug, status, deleted, updated_at)
		VALUES ($1, $2, 'Sản phẩm ảnh', $3, $4, $5, '2026-09-19 09:00:00')`, id, shop, "sp-"+id.String(), status, deleted); err != nil {
		t.Fatalf("chèn sản phẩm: %v", err)
	}
}

// chenAnh chèn một ảnh; alt nil ⇒ NULL. created_at là literal TIMESTAMP(3).
func chenAnh(t *testing.T, pool *pgxpool.Pool, id, sp uuid.UUID, url string, alt *string, pos int32, main bool, taoLuc string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO catalog.product_images
		(id, product_id, url, alt, "position", is_main, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::timestamp, '2026-09-19 10:00:00.5')`,
		id, sp, url, alt, pos, main, taoLuc); err != nil {
		t.Fatalf("chèn ảnh: %v", err)
	}
}

// Nhánh 200 trên PG thật (spec SP1 §11.A; KS1b mảng images, bản sửa C1):
//   - Q1 lọc deleted = 0 và KHÔNG xét status: sản phẩm status=0 vẫn 200;
//   - Q2 ORDER BY position ASC, created_at ASC: ảnh chèn lệch thứ tự vật lý
//     (position 1 trước, hai ảnh position 0 chèn ngược created_at) vẫn ra
//     đúng thứ tự; ảnh của sản phẩm khác không lọt vào;
//   - id đi dạng text để PG uuid_in quyết định — HOA, {…}, 32 hex liền,
//     nhóm 4 đều hợp lệ như Nest (C5).
func TestStore_List_200ThuTuVaDangID(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	sp := uuid.MustParse("019ea7e7-736c-753f-a134-600cdf4d7387")
	chenSanPham(t, pool, sp, 0, 0)
	khac := uuid.New()
	chenSanPham(t, pool, khac, 1, 0)

	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	chenAnh(t, pool, a, sp, "https://cdn.example/a.png", ptr("A"), 1, false, "2026-09-19 09:00:00.100")
	chenAnh(t, pool, b, sp, "https://cdn.example/b.png?x=<b>&y=1", nil, 0, false, "2026-09-19 09:00:00.300")
	chenAnh(t, pool, d, sp, "https://cdn.example/d.png", ptr("D"), 2, false, "2026-09-19 09:00:00")
	chenAnh(t, pool, c, sp, "https://cdn.example/c.png", ptr("C"), 0, true, "2026-09-19 09:00:00.200")
	chenAnh(t, pool, uuid.New(), khac, "https://cdn.example/khac.png", nil, 0, true, "2026-09-19 08:00:00")

	s := sp.String()
	hex := strings.ReplaceAll(s, "-", "")
	for _, tc := range []struct{ ten, id string }{
		{"thuong", s},
		{"HOA", strings.ToUpper(s)},
		{"ngoac-nhon", "{" + s + "}"},
		{"hex32-lien", hex},
		{"nhom-4", hex[0:4] + "-" + hex[4:8] + "-" + hex[8:12] + "-" + hex[12:16] + "-" + hex[16:20] + "-" + hex[20:24] + "-" + hex[24:28] + "-" + hex[28:32]},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			imgs, err := svc.List(context.Background(), tc.id)
			if err != nil {
				t.Fatalf("List(%q): %v", tc.id, err)
			}
			var got []uuid.UUID
			for _, im := range imgs {
				got = append(got, im.ID)
			}
			if want := []uuid.UUID{c, b, a, d}; !slices.Equal(got, want) {
				t.Errorf("List(%q) = %v, muốn %v (position ASC, created_at ASC)", tc.id, got, want)
			}
		})
	}

	imgs, err := svc.List(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"` + b.String() + `","productId":"019ea7e7-736c-753f-a134-600cdf4d7387",` +
		`"url":"https://cdn.example/b.png?x=<b>&y=1","alt":null,"position":0,"isMain":false,` +
		`"createdAt":"2026-09-19T09:00:00.300Z","updatedAt":"2026-09-19T10:00:00.500Z"}`
	if got := jsonNest(t, imgs[1]); got != want {
		t.Errorf("DTO:\n  Go   = %s\n  muốn = %s", got, want)
	}
	if got := jsonNest(t, imgs[3]); !strings.Contains(got, `"createdAt":"2026-09-19T09:00:00.000Z"`) {
		t.Errorf("DTO mili giây .000: %s", got)
	}
}

// Sản phẩm còn sống mà không ảnh ⇒ 200 với data [] (không phải null).
func TestStore_List_KhongAnh_MangRong(t *testing.T) {
	pool := poolTrang(t)
	sp := uuid.New()
	chenSanPham(t, pool, sp, 1, 0)
	imgs, err := newService(catalogdb.New(pool)).List(context.Background(), sp.String())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := jsonNest(t, imgs); got != "[]" {
		t.Errorf("List không ảnh = %s, muốn []", got)
	}
}

// Không có dòng id + deleted = 0 ⇒ 404 nguyên văn: deleted 1 và 2 (so BẰNG 0,
// có ảnh vẫn 404), uuid không tồn tại, nil uuid. id PG không nhận ("abc", "a/b"
// sau decode, "urn:uuid:…", khoảng trắng đầu/cuối) ⇒ 22P02 ⇒ 500; NUL (%00
// sau decode) ⇒ 22021 ⇒ 500 — Nest cũng 500 (KS1b mảng images §2, C5).
func TestStore_List_404Va500(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	var daXoa []string
	for _, del := range []int32{1, 2} {
		id := uuid.New()
		chenSanPham(t, pool, id, 1, del)
		chenAnh(t, pool, uuid.New(), id, "https://cdn.example/x.png", nil, 0, true, "2026-09-19 09:00:00")
		daXoa = append(daXoa, id.String())
	}
	for _, id := range append(daXoa, uuid.NewString(), "00000000-0000-0000-0000-000000000000") {
		_, err := svc.List(context.Background(), id)
		if status, msg := httpx.StatusFor(err); status != 404 || msg != "Không tìm thấy sản phẩm" {
			t.Errorf("List(%q): err=%v ⇒ %d %q, muốn 404", id, err, status, msg)
		}
	}
	for _, tc := range []struct{ id, ma string }{
		{"abc", "22P02"},
		{"a/b", "22P02"},
		{"urn:uuid:" + uuid.NewString(), "22P02"},
		{" " + uuid.NewString(), "22P02"},
		{uuid.NewString() + " ", "22P02"},
		{"\x00", "22021"},
	} {
		_, err := svc.List(context.Background(), tc.id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != tc.ma {
			t.Errorf("List(%q): err=%v, muốn PgError %s", tc.id, err, tc.ma)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("List(%q): %d %q, muốn 500", tc.id, status, msg)
		}
	}
}
````

(d) Router thật: `publicRoutes` thêm pattern kèm bằng chứng `@Public()`, cùng một test khoá các ca sau:
- `{productId}` nhận `abc` và `skus`;
- param rỗng và `/` thừa ra 404;
- `%FF`, `%ff`, `%C0%AF` và segment hỏng đứng sau `images` ra 400.

Khoá mới dài 39 ký tự, dài hơn khoá breadcrumb (38 ký tự), nên gofmt căn lại cả ba dòng tree, breadcrumb, shops. Khối dưới đây đã chứa kết quả căn lại đó.

Trong `cmd/api/router_test.go`, thay:

````go
	"GET /api/v1/categories/tree":            "modules/category/category.controller.ts:19-25 @Get('tree') @Public() getTree()",
	"GET /api/v1/categories/{id}/breadcrumb": "modules/category/category.controller.ts:35-41 @Get(':id/breadcrumb') @Public() getBreadcrumb()",
	"GET /api/v1/shops/{id}":                 "modules/shop/shop.controller.ts:107-113 @Get(':id') @Public() getPublicShop()",
````

bằng:

````go
	"GET /api/v1/categories/tree":             "modules/category/category.controller.ts:19-25 @Get('tree') @Public() getTree()",
	"GET /api/v1/categories/{id}/breadcrumb":  "modules/category/category.controller.ts:35-41 @Get(':id/breadcrumb') @Public() getBreadcrumb()",
	"GET /api/v1/shops/{id}":                  "modules/shop/shop.controller.ts:107-113 @Get(':id') @Public() getPublicShop()",
	"GET /api/v1/products/{productId}/images": "modules/product-image/product-image.controller.ts:25-37 @Controller('products/:productId/images') @Get() @Public() list()",
````

Trong `cmd/api/router_test.go`, thay:

````go
// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

bằng:

````go
// Route products/{productId}/images trên router THẬT, không hạ tầng (spec
// SP1 §11.A; KS1b mảng images §2, §5). Mọi status + msg đã probe trên Nest
// :8100.
//   - {productId} nhận mọi segment đơn, kể cả "skus" và "abc" (Nest cũng coi
//     là :productId rồi 500 do 22P02); segment cuối phải đúng "images".
//   - param rỗng ("/products//images") và "/" thừa ⇒ 404 "Cannot GET
//     <originalUrl>", TRƯỚC Limiter: testDeps có Redis nil, chạm Limiter là
//     panic ⇒ 500.
//   - escape đúng cú pháp mà UTF-8 hỏng ⇒ 400 giữ NGUYÊN hoa/thường của hex,
//     kể cả khi segment hỏng đứng sau segment "images".
func TestRouter_ProductImages_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for _, path := range []string{
		"/api/v1/products/abc/images", "/api/v1/products/skus/images",
		"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != "/api/v1/products/{productId}/images" {
			t.Errorf("GET %s khớp pattern %q, muốn \"/api/v1/products/{productId}/images\"", path, got)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/products//images", http.StatusNotFound, "Cannot GET /api/v1/products//images"},
		{"/api/v1/products//images/", http.StatusNotFound, "Cannot GET /api/v1/products//images/"},
		{"/api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images//", http.StatusNotFound, "Cannot GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images//"},
		{"/api/v1/products/%FF/images", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/products/%ff/images", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{"/api/v1/products/%C0%AF/images", http.StatusBadRequest, "Failed to decode param '%C0%AF'"},
		{"/api/v1/products/abc/images/%ED%A0%80", http.StatusBadRequest, "Failed to decode param '%ED%A0%80'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

- [ ] **Step 3: Chạy test, thấy đỏ**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/productimage/ ./cmd/api/ -count=1`
Expected (`gofmt -l` không in gì; thứ tự các dòng log `không token → …` đổi theo lần chạy):
````
# github.com/ddevtk/flash-sale-golang/internal/catalog/productimage [github.com/ddevtk/flash-sale-golang/internal/catalog/productimage.test]
internal/catalog/productimage/handler_test.go:20:11: undefined: Image
internal/catalog/productimage/handler_test.go:25:66: undefined: Image
internal/catalog/productimage/handler_test.go:34:18: undefined: imageService
internal/catalog/productimage/handler_test.go:40:2: undefined: newHandler
internal/catalog/productimage/handler_test.go:48:12: undefined: Image
internal/catalog/productimage/handler_test.go:71:39: undefined: Image
internal/catalog/productimage/handler_test.go:81:38: undefined: errKhongTimThaySanPham
internal/catalog/productimage/service_test.go:74:9: undefined: newService
internal/catalog/productimage/service_test.go:112:15: undefined: newService
internal/catalog/productimage/service_test.go:126:12: undefined: newService
internal/catalog/productimage/service_test.go:126:12: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/productimage [build failed]
--- FAIL: TestRouter_RouteKhongPublicTra401 (0.00s)
    router_test.go:415: 7 route chi, 7 public, 0 route không public được gọi không token
    router_test.go:423: publicRoutes có "GET /api/v1/products/{productId}/images" nhưng router không có route này — xoá mục thừa
--- FAIL: TestRouter_RoutePublicKhongTra401 (0.01s)
    router_test.go:447: GET /api/v1/shops/{id} không token → 500
    router_test.go:444: publicRoutes có "GET /api/v1/products/{productId}/images" nhưng test không gọi được route này
    router_test.go:447: GET /api/v1/health/live không token → 200
    router_test.go:447: GET /api/v1/health/ready không token → 500
    router_test.go:447: GET /api/v1/health không token → 500
    router_test.go:447: GET /api/v1/metrics không token → 200
    router_test.go:447: GET /api/v1/categories/tree không token → 500
    router_test.go:447: GET /api/v1/categories/{id}/breadcrumb không token → 500
--- FAIL: TestRouter_ProductImages_KhopRouteVaParam (0.00s)
    router_test.go:976: GET /api/v1/products/abc/images khớp pattern "", muốn "/api/v1/products/{productId}/images"
    router_test.go:976: GET /api/v1/products/skus/images khớp pattern "", muốn "/api/v1/products/{productId}/images"
    router_test.go:976: GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images khớp pattern "", muốn "/api/v1/products/{productId}/images"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.762s
FAIL
````
Bảy subtest 404/400 của `TestRouter_ProductImages_KhopRouteVaParam` đã xanh ngay từ giờ. Chúng khoá hành vi của nền Task 7–8, để route mới không làm hỏng nó.

- [ ] **Step 4: Cài đặt**

(a) DTO:

Tạo `internal/catalog/productimage/dto.go`:

````go
// internal/catalog/productimage/dto.go
package productimage

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Image là một phần tử data của GET /api/v1/products/{productId}/images (spec
// SP1 §11.A): list() trả NGUYÊN dòng Prisma (product-image.service.ts:35-41),
// nên 8 field theo ĐÚNG thứ tự model Prisma (KS1b mảng images §2).
//
//   - Alt: KHÔNG omitempty — Prisma String? trả null, key vẫn có mặt.
//   - Position: số nguyên (Prisma Int); IsMain: boolean.
//   - CreatedAt, UpdatedAt: httpx.Time — TIMESTAMP(3) hiểu là UTC, in
//     "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
type Image struct {
	ID        uuid.UUID  `json:"id"`
	ProductID uuid.UUID  `json:"productId"`
	URL       string     `json:"url"`
	Alt       *string    `json:"alt"`
	Position  int32      `json:"position"`
	IsMain    bool       `json:"isMain"`
	CreatedAt httpx.Time `json:"createdAt"`
	UpdatedAt httpx.Time `json:"updatedAt"`
}
````

(b) Service:

Tạo `internal/catalog/productimage/service.go`:

````go
// internal/catalog/productimage/service.go
package productimage

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// store là phần của catalogdb.Queries mà service dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng store giả không cần Postgres.
// Cả hai method sinh từ db/query/catalog/productimage.sql (luật (c)); Q1 đọc
// chéo catalog.products qua header `-- cross-read` của file đó.
type store interface {
	GetProductIDForImages(ctx context.Context, productID string) (uuid.UUID, error)
	ListProductImages(ctx context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductImage, error)
}

type service struct{ q store }

func newService(q store) *service { return &service{q: q} }

// loiKhongTimThay là NotFoundException của Nest kèm nguyên văn message: Is
// cho StatusFor ra 404, UserMessage thay câu chung (mẫu validationErr của
// httpx/decode.go).
type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errKhongTimThaySanPham: NotFoundException của ensureProductExists
// (product-image.service.ts:120; KS1b mảng images §2, đã probe).
const errKhongTimThaySanPham = loiKhongTimThay("Không tìm thấy sản phẩm")

// List port ProductImageService.list (product-image.service.ts:35-41): hai
// query riêng lẻ, KHÔNG bọc transaction (Nest cũng không).
//   - Q1 (ensureProductExists, :115-121): productID là chuỗi NGUYÊN (đã decode
//     một lần bởi DecodePathParams) — PG uuid_in quyết định hợp lệ, id rác ra
//     22P02 ⇒ 500 như Nest (spec §11.A — không uuid.Parse). Không có dòng
//     id + deleted = 0 ⇒ 404 nguyên văn; KHÔNG xét status (KS1b bản sửa C1).
//   - Q2: ảnh theo position, created_at, giữ nguyên thứ tự PG trả (không sort
//     ở Go, không tie-break). Không có ảnh ⇒ [] (không phải null).
func (s *service) List(ctx context.Context, productID string) ([]Image, error) {
	id, err := s.q.GetProductIDForImages(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errKhongTimThaySanPham
	}
	if err != nil {
		return nil, fmt.Errorf("product images: kiểm sản phẩm: %w", err)
	}
	rows, err := s.q.ListProductImages(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("product images: danh sách ảnh: %w", err)
	}
	imgs := make([]Image, 0, len(rows))
	for _, r := range rows {
		imgs = append(imgs, Image{
			ID: r.ID, ProductID: r.ProductID, URL: r.Url, Alt: r.Alt, Position: r.Position, IsMain: r.IsMain,
			CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
		})
	}
	return imgs, nil
}
````

(c) Handler:

Tạo `internal/catalog/productimage/handler.go`:

````go
// internal/catalog/productimage/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package productimage

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// msgList khớp @ResponseMessage của product-image.controller.ts:32.
const msgList = "Lấy danh sách ảnh sản phẩm thành công"

// imageService là phần service mà handler cần.
type imageService interface {
	List(ctx context.Context, productID string) ([]Image, error)
}

type handler struct{ svc imageService }

func newHandler(svc imageService) *handler { return &handler{svc: svc} }

// list: GET /api/v1/products/{productId}/images
// (product-image.controller.ts:29-37, @Public(), không pipe, không DTO query
// nên query lạ bị bỏ qua). productId đã được DecodePathParams (đầu
// guard.Set.Public) decode đúng một lần và không rỗng; handler chuyển NGUYÊN
// cho service — PG quyết định hợp lệ (spec §11.A).
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	imgs, err := h.svc.List(r.Context(), chi.URLParam(r, "productId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, imgs, msgList)
}
````

(d) Module:

Tạo `internal/catalog/productimage/module.go`:

````go
// internal/catalog/productimage/module.go
package productimage

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// Deps nằm ở module.go (không ở handler.go) vì nó mang kiểu pgx: ADR-004 §5
// luật 5 cấm file handler*.go chạm kiểu DB.
type Deps struct {
	// DB là pool Postgres. Module tự dựng catalogdb.Queries từ nó, vì cmd/api
	// KHÔNG import được internal/catalog/internal/catalogdb (luật internal/
	// của compiler, spec SP1 §9.2).
	DB     *pgxpool.Pool
	Guards guard.Set
}

type Module struct {
	h      *handler
	guards guard.Set
}

func New(d Deps) *Module {
	return &Module{h: newHandler(newService(catalogdb.New(d.DB))), guards: d.Guards}
}

// Mount gắn route bằng ĐƯỜNG DẪN ĐẦY ĐỦ bên dưới /api/v1 (ADR-004 §3 ý 4).
// Mỗi route bọc đúng một guard (spec §7.4): GET images là @Public() bên Nest
// (product-image.controller.ts:29-30) ⇒ Public() (DecodePathParams rồi chỉ
// RateLimit theo IP). POST/PATCH/DELETE của controller này cần JWT và thuộc
// SP3, chưa có ở Go.
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/products/{productId}/images", m.h.list)
}
````

(e) Wiring:

Trong `cmd/api/wire_catalog.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/catalog/category"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/catalog/category"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/productimage"
````

Trong `cmd/api/wire_catalog.go`, thay:

````go
	shop.New(shop.Deps{DB: d.Pool, Guards: g}).Mount(r)
````

bằng:

````go
	shop.New(shop.Deps{DB: d.Pool, Guards: g}).Mount(r)
	productimage.New(productimage.Deps{DB: d.Pool, Guards: g}).Mount(r)
````

- [ ] **Step 5: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/productimage/ ./cmd/api/ -count=1 -run 'List|TestRouter_ProductImages|TestRouter_Route' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected (`gofmt -l` không in gì; ba `TestStore_*` SKIP vì `-short`):
````
--- PASS: TestHandlerList_200Envelope (0.00s)
--- PASS: TestHandlerList_200MangRong (0.00s)
--- PASS: TestHandlerList_404KhongTimThaySanPham (0.00s)
--- PASS: TestHandlerList_LoiService500_CatLoiChoAccessLog (0.00s)
--- PASS: TestList_DongSangDTO8Key (0.00s)
--- PASS: TestList_KhongAnh_MangRong (0.00s)
--- PASS: TestList_KhongCoSanPham_404 (0.00s)
--- PASS: TestList_LoiStoreDiLen500 (0.00s)
    --- PASS: TestList_LoiStoreDiLen500/Q1 (0.00s)
    --- PASS: TestList_LoiStoreDiLen500/Q2 (0.00s)
--- SKIP: TestStore_List_200ThuTuVaDangID (0.00s)
--- SKIP: TestStore_List_KhongAnh_MangRong (0.00s)
--- SKIP: TestStore_List_404Va500 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/productimage	0.005s
--- PASS: TestRouter_RouteKhongPublicTra401 (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401 (0.00s)
--- PASS: TestRouter_RouteKhongPublicTra401_BatDuocRouteThieuAuthn (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401_BatDuocRoutePublicGanAuthn (0.00s)
--- PASS: TestRouter_ProductImages_KhopRouteVaParam (0.00s)
    --- PASS: TestRouter_ProductImages_KhopRouteVaParam//api/v1/products//images (0.00s)
    --- PASS: TestRouter_ProductImages_KhopRouteVaParam//api/v1/products//images/ (0.00s)
    --- PASS: TestRouter_ProductImages_KhopRouteVaParam//api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images// (0.00s)
    --- PASS: TestRouter_ProductImages_KhopRouteVaParam//api/v1/products/%FF/images (0.00s)
    --- PASS: TestRouter_ProductImages_KhopRouteVaParam//api/v1/products/%ff/images (0.00s)
    --- PASS: TestRouter_ProductImages_KhopRouteVaParam//api/v1/products/%C0%AF/images (0.00s)
    --- PASS: TestRouter_ProductImages_KhopRouteVaParam//api/v1/products/abc/images/%ED%A0%80 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.009s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./internal/catalog/productimage/ -count=1 -run 'TestStore' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestStore_List_200ThuTuVaDangID (0.71s)
    --- PASS: TestStore_List_200ThuTuVaDangID/thuong (0.00s)
    --- PASS: TestStore_List_200ThuTuVaDangID/HOA (0.00s)
    --- PASS: TestStore_List_200ThuTuVaDangID/ngoac-nhon (0.00s)
    --- PASS: TestStore_List_200ThuTuVaDangID/hex32-lien (0.00s)
    --- PASS: TestStore_List_200ThuTuVaDangID/nhom-4 (0.00s)
--- PASS: TestStore_List_KhongAnh_MangRong (0.63s)
--- PASS: TestStore_List_404Va500 (0.66s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/productimage	2.014s
````

- [ ] **Step 6: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add db/query/catalog/productimage.sql internal/catalog/internal/catalogdb/ internal/catalog/productimage/ cmd/api/wire_catalog.go cmd/api/router_test.go
git commit -F - <<'EOF'
feat(catalog): route GET /products/{productId}/images — module catalog/productimage, hai query như Prisma

- sqlc (db/query/catalog/productimage.sql, header cross-read catalog.products):
  GetProductIDForImages — id dạng text rồi ::uuid, deleted = 0, KHÔNG xét
  status, LIMIT 1; ListProductImages — 8 cột, ORDER BY position, created_at,
  không tie-break.
- service.List: Q1 pgx.ErrNoRows ⇒ 404 "Không tìm thấy sản phẩm"
  (loiKhongTimThay của package), không chạy Q2; lỗi khác bọc %w ⇒ 500; Q2 nhận
  uuid từ Q1; không ảnh ⇒ [] (không null); không uuid.Parse, không transaction.
- DTO Image 8 field theo thứ tự model Prisma, alt null có key; handler dùng
  httpx.Fail.
- Module mới catalog/productimage, Mount với guard.Public(); wire_catalog.go
  gắn nó; publicRoutes kèm bằng chứng @Public()
  (product-image.controller.ts:25-37); router test khoá {productId} nhận
  abc/skus, param rỗng và "/" thừa 404, %FF/%ff/%C0%AF (kể cả sau "images")
  400 giữ nguyên chuỗi thô.
- store_integration_test: thứ tự position/created_at trên thứ tự vật lý lệch,
  status=0 vẫn 200, không ảnh ⇒ [], deleted 1/2 ⇒ 404, dạng id
  HOA/{…}/hex32/nhóm 4, 22P02 và 22021 (NUL) ⇒ 500.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected:
- `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`.
- `make test` có 27 package `ok`, 0 FAIL. Package mới `internal/catalog/productimage` nâng số này từ 26 lên 27.
- `make test-int` có 22 package `ok`, 0 FAIL: 282 dòng `--- PASS` ở mức top-level và 1 `--- SKIP` là `TestAuthn_TokenNestJS_GoVerifyDuoc` (do `env -u RUN_CROSS_BACKEND`).
- `make sqlc-drift` exit 0, không in dòng `drift:`.

#### Phần B — golden thật, rule shadow (commit 2)

- [ ] **Step 7: Test rule trên `routes.yaml` thật, thấy đỏ**

Trong `internal/proxy/routes_test.go`, thay:

````go
			t.Errorf("routes.yaml: Match(%s %s).Mode = %s, muốn %s", c.method, c.path, got.Mode, muonMode)
		}
	}
}
````

bằng:

````go
			t.Errorf("routes.yaml: Match(%s %s).Mode = %s, muốn %s", c.method, c.path, got.Mode, muonMode)
		}
	}
}

// TestRoutesYAML_ProductImagesShadow: routes.yaml THẬT đưa
// GET /api/v1/products/{productId}/images lên shadow (spec §11.A) kèm
// unordered by [position, createdAt] (spec §11.5): Q2 không tie-break, hai ảnh
// trùng (position, created_at) có thứ tự không xác định. Rule 5 segment không
// nuốt /products/{idOrSlug} (4 segment) hay /products/{id}/reviews (segment
// cuối khác) — KS1b mảng images §5. Rule shadow so literal phân biệt hoa
// thường: /Products/…/Images về "*" (ID-003).
func TestRoutesYAML_ProductImagesShadow(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/products/{productId}/images", "019ea7e7-736c-753f-a134-600cdf4d7387"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/products/" + uuid + "/images", rule},
		{"GET", "/api/v1/products/" + uuid + "/images/", rule},
		{"HEAD", "/api/v1/products/" + uuid + "/images", rule},
		{"GET", "/api/v1/products/abc/images", rule},
		{"GET", "/api/v1/products/skus/images", rule},
		{"GET", "/api/v1/products/%FF/images", rule},
		// Segment rỗng không khớp rule nào, kể cả "*" (P7): Rule rỗng, mode nest.
		{"GET", "/api/v1/products//images", ""},
		{"GET", "/api/v1/products/" + uuid + "/images//", ""},
		{"GET", "/api/v1/Products/" + uuid + "/Images", "*"},
		{"GET", "/api/v1/products/" + uuid, "*"},
		{"GET", "/api/v1/products/" + uuid + "/reviews", "*"},
		{"GET", "/api/v1/products/" + uuid + "/images/x", "*"},
	} {
		got := tbl.Match(c.method, c.path)
		if got.Match != c.rule {
			t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule %q", c.method, c.path, got, c.rule)
		}
		muonMode := ModeNest
		if c.rule == rule {
			muonMode = ModeShadow
		}
		if got.Mode != muonMode {
			t.Errorf("routes.yaml: Match(%s %s).Mode = %s, muốn %s", c.method, c.path, got.Mode, muonMode)
		}
	}

	got := tbl.Match("GET", "/api/v1/products/"+uuid+"/images")
	if got.Spec == nil || !reflect.DeepEqual(got.Spec.Unordered, map[string][]string{"data": {"position", "createdAt"}}) || len(got.Spec.Volatile) != 0 {
		t.Errorf("routes.yaml: Spec của rule images = %+v, muốn Unordered {data: [position createdAt]}, không volatile", got.Spec)
	}
}
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML'`
Expected:
````
--- FAIL: TestRoutesYAML_ProductImagesShadow (0.00s)
    routes_test.go:530: routes.yaml: Match(GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{productId}/images"
    routes_test.go:537: routes.yaml: Match(GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images).Mode = nest, muốn shadow
    routes_test.go:530: routes.yaml: Match(GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images/) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{productId}/images"
    routes_test.go:537: routes.yaml: Match(GET /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images/).Mode = nest, muốn shadow
    routes_test.go:530: routes.yaml: Match(HEAD /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{productId}/images"
    routes_test.go:537: routes.yaml: Match(HEAD /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images).Mode = nest, muốn shadow
    routes_test.go:530: routes.yaml: Match(GET /api/v1/products/abc/images) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{productId}/images"
    routes_test.go:537: routes.yaml: Match(GET /api/v1/products/abc/images).Mode = nest, muốn shadow
    routes_test.go:530: routes.yaml: Match(GET /api/v1/products/skus/images) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{productId}/images"
    routes_test.go:537: routes.yaml: Match(GET /api/v1/products/skus/images).Mode = nest, muốn shadow
    routes_test.go:530: routes.yaml: Match(GET /api/v1/products/%FF/images) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/products/{productId}/images"
    routes_test.go:537: routes.yaml: Match(GET /api/v1/products/%FF/images).Mode = nest, muốn shadow
    routes_test.go:543: routes.yaml: Spec của rule images = <nil>, muốn Unordered {data: [position createdAt]}, không volatile
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.003s
FAIL
````

- [ ] **Step 8: Rule shadow và mục golden**

Rule đứng ngay sau rule `shops/{id}` và trước `*`, vì rule đầu tiên khớp sẽ thắng. Rule có 5 segment nên không va với `/products/{idOrSlug}` (4 segment) hay `/products/{id}/reviews` (segment cuối khác).

Trong `routes.yaml`, thay:

````yaml
- match: "*"
````

bằng:

````yaml
# images: Q2 ORDER BY position, created_at KHÔNG tie-break (giữ nguyên Prisma,
# S6) ⇒ hai ảnh trùng (position, createdAt) ra thứ tự tuỳ PG. Dãy khoá
# (position, createdAt) vẫn phải bằng nhau theo vị trí — chỉ đoạn khoá trùng
# mới so như multiset (spec §11.5, S21).
- match: "GET /api/v1/products/{productId}/images"
  mode: shadow
  unordered:
    - path: data
      by: [position, createdAt]
- match: "*"
````

19 mục đều có id bắt đầu bằng `products-images`, để `CHI_MUC` chụp đúng nhóm này; không mục cũ nào có tiền tố đó. Mọi mục dùng chung hai phần tử fixture. Path `{…}` phải đặt trong nháy đơn.

Trong `test/golden/requests.yaml`, thay:

````yaml
    "logoUrl":"https://…" — key null vẫn có mặt.
````

bằng:

````yaml
    "logoUrl":"https://…" — key null vẫn có mặt.

- id: products-images
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Sản phẩm dev (status=1, deleted=0, 3 ảnh position 0/1/2): 8 key theo thứ
    tự model Prisma, msg "Lấy danh sách ảnh sản phẩm thành công". Fixture
    WHERE: sản phẩm này + 4 sản phẩm seed 5b1b… cùng ảnh của chúng (5 + 7
    dòng) — ca 404 deleted chỉ chứng minh Go lọc đúng khi bảng còn dòng bị lọc.
    Không kèm catalog.shops: route không đọc bảng đó, fixture nạp với DISABLE
    TRIGGER ALL nên FK shop_id không chặn.

- id: products-images-head
  method: HEAD
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: Express chạy handler GET cho HEAD và bỏ thân; Go dùng middleware.GetHead.

- id: products-images-gach-cuoi
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images/
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: Express strict:false nhận MỘT "/" cuối; Go dùng middleware.RoutePath.

- id: products-images-uuid-hoa
  method: GET
  path: /api/v1/products/019EA7E7-736C-753F-A134-600CDF4D7387/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    productId đi dạng text rồi ::uuid phía server: PG uuid_in nhận chữ HOA,
    productId trong data vẫn chữ thường lấy từ DB. Không uuid.Parse ở Go.

- id: products-images-ngoac-nhon
  method: GET
  path: '/api/v1/products/{019ea7e7-736c-753f-a134-600cdf4d7387}/images'
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    PG uuid_in nhận {…}. Chụp gửi "{" thô tới Nest; replay qua net/http gửi
    %7B…%7D (EscapedPath) — cùng id sau khi decode, như proxy chuyển tiếp.

- id: products-images-hex32
  method: GET
  path: /api/v1/products/019ea7e7736c753fa134600cdf4d7387/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: PG uuid_in nhận 32 hex liền, không gạch.

- id: products-images-pct30
  method: GET
  path: /api/v1/products/%3019ea7e7-736c-753f-a134-600cdf4d7387/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    "%30" là "0": Express decode param đúng một lần ⇒ 200. Có RawPath nên chi
    trả param THÔ; thiếu DecodePathParams thì Go ra 500 (KS1b mảng images C7).

- id: products-images-khong-ton-tai
  method: GET
  path: /api/v1/products/019ea7e7-0000-7000-8000-000000000000/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    uuid hợp lệ, không có dòng ⇒ 404 "Không tìm thấy sản phẩm"
    (product-image.service.ts:120).

- id: products-images-id-rac
  method: GET
  path: /api/v1/products/abc/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Không pipe, Prisma gửi nguyên chuỗi: PG từ chối (22P02) ⇒ 500 "Internal
    server error". trafficgen giữ id rác ở mức ~5% vì mỗi 500 Nest ghi stack.

- id: products-images-pct2f
  method: GET
  path: /api/v1/products/a%2Fb/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    "%2F" không tách segment: Express và chi (route trên RawPath) đều khớp
    :productId = "a%2Fb", decode một lần thành "a/b" ⇒ 22P02 ⇒ 500.

- id: products-images-pct00
  method: GET
  path: /api/v1/products/%00/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    "%00" decode ra NUL (UTF-8 hợp lệ, qua được DecodeSegments): PG từ chối
    byte 0x00 trong text (22021) ⇒ 500 ở cả hai phía.

- id: products-images-pct-ff
  method: GET
  path: /api/v1/products/%FF/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Escape hợp lệ nhưng UTF-8 hỏng ⇒ 400 "Failed to decode param '%FF'" trước
    mọi guard (DecodeSegments, spec §11.4).

- id: products-images-pct-ff-thuong
  method: GET
  path: /api/v1/products/%ff/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Như pct-ff nhưng hex chữ thường: message giữ NGUYÊN chuỗi thô '%ff' (Go
    đọc RawPath, không phải EscapedPath chuẩn hoá thành %FF).

- id: products-images-param-rong
  method: GET
  path: /api/v1/products//images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Segment rỗng: path-to-regexp không cho :productId rỗng ⇒ 404 "Cannot GET
    <originalUrl>". Proxy không khớp rule nào (segment rỗng ⇒ nest), nhưng
    router Go vẫn phải trả đúng: chi khớp {productId}="" nên DecodePathParams
    trả 404.

- id: products-images-hai-gach-cuoi
  method: GET
  path: /api/v1/products/019ea7e7-736c-753f-a134-600cdf4d7387/images//
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Hai "/" cuối: Express chỉ bỏ qua MỘT ⇒ 404 "Cannot GET <originalUrl>";
    RoutePath chỉ cắt một "/" nên Go cũng 404.

- id: products-images-seed-da-xoa
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000201/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Seed deleted=1 (vẫn có 1 ảnh) ⇒ 404 vì ensureProductExists lọc
    deleted = 0.

- id: products-images-seed-status-0
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000202/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Seed status=0, deleted=0 ⇒ 200 kèm ảnh: route này KHÔNG xét status (khác
    route detail; KS1b mảng images, bản sửa C1).

- id: products-images-seed-khong-anh
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000203/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: Seed không ảnh ⇒ 200 với data [] (không phải null).

- id: products-images-seed-anh-trung
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000204/images
  fixture: ["catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%'", "catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'"]
  note: >
    Seed 2 ảnh trùng (position, created_at), một ảnh alt NULL: thứ tự giữa hai
    ảnh do PG quyết định (không tie-break) — replay so đoạn đó như multiset
    theo unordered by [position, createdAt] của routes.yaml.
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:
````
--- PASS: TestRoutesYAML_ShopsMeVeNest (0.00s)
--- PASS: TestRoutesYAML_ShopsIDShadow (0.00s)
--- PASS: TestRoutesYAML_ProductImagesShadow (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.003s
````

Run: `go test -short ./cmd/api/ -count=1 -run 'TestGoldenFixture'`
Expected: có 19 dòng `chưa có golden`, thứ tự đổi theo lần chạy; `<repo>` là thư mục cây.
````
--- FAIL: TestGoldenFixture_KhopRequestsYAMLVaFile (0.01s)
    golden_fixture_test.go:100: requests.yaml khai "products-images-seed-anh-trung" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-seed-anh-trung": open <repo>/test/golden/responses/products-images-seed-anh-trung.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-pct2f" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-pct2f": open <repo>/test/golden/responses/products-images-pct2f.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-khong-ton-tai" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-khong-ton-tai": open <repo>/test/golden/responses/products-images-khong-ton-tai.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-hex32" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-hex32": open <repo>/test/golden/responses/products-images-hex32.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-pct30" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-pct30": open <repo>/test/golden/responses/products-images-pct30.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-head" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-head": open <repo>/test/golden/responses/products-images-head.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-pct00" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-pct00": open <repo>/test/golden/responses/products-images-pct00.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-uuid-hoa" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-uuid-hoa": open <repo>/test/golden/responses/products-images-uuid-hoa.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-hai-gach-cuoi" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-hai-gach-cuoi": open <repo>/test/golden/responses/products-images-hai-gach-cuoi.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-seed-khong-anh" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-seed-khong-anh": open <repo>/test/golden/responses/products-images-seed-khong-anh.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-seed-status-0" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-seed-status-0": open <repo>/test/golden/responses/products-images-seed-status-0.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-param-rong" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-param-rong": open <repo>/test/golden/responses/products-images-param-rong.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-pct-ff-thuong" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-pct-ff-thuong": open <repo>/test/golden/responses/products-images-pct-ff-thuong.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-ngoac-nhon" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-ngoac-nhon": open <repo>/test/golden/responses/products-images-ngoac-nhon.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images": open <repo>/test/golden/responses/products-images.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-gach-cuoi" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-gach-cuoi": open <repo>/test/golden/responses/products-images-gach-cuoi.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-id-rac" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-id-rac": open <repo>/test/golden/responses/products-images-id-rac.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-seed-da-xoa" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-seed-da-xoa": open <repo>/test/golden/responses/products-images-seed-da-xoa.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "products-images-pct-ff" kèm fixture [catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%'] nhưng chưa có golden (đọc golden "products-images-pct-ff": open <repo>/test/golden/responses/products-images-pct-ff.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
--- FAIL: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.00s)
    golden_fixture_test.go:160: ../../routes.yaml: 4 rule shadow/go được đối chiếu với 39 golden kèm fixture
    golden_fixture_test.go:163: rule "GET /api/v1/products/{productId}/images" mode shadow: không golden kèm fixture nào có request khớp rule này (theo proxy.Table.Match) — thêm mục kèm fixture vào test/golden/requests.yaml rồi chụp bằng scripts/capture-golden.sh
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.020s
FAIL
````

- [ ] **Step 9: Chụp golden thật từ NestJS**

Điều kiện (chỉ đọc): Nest nghe ở `:8100`, và seed Task 11 đã có trên DB dev.

Run: `docker exec flashsale_postgres psql -U root -d flashsale -Atc "SELECT count(*) FROM catalog.products WHERE id::text LIKE '5b1b%'" -c "SELECT count(*) FROM catalog.product_images WHERE product_id::text LIKE '5b1b%'" && python3 -c "import http.client; c=http.client.HTTPConnection('localhost',8100,timeout=5); c.request('GET','/api/v1/health/live'); print(c.getresponse().status)"`
Expected: `4`, `4`, rồi `200`. Nếu khác thì **dừng lại và hỏi chủ dự án**, không tự khởi động gì.

Run: `CHI_MUC=products-images NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh`
Expected:
````
fixture test/golden/fixtures/products-images.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-head.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-gach-cuoi.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-uuid-hoa.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-ngoac-nhon.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-hex32.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-pct30.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-khong-ton-tai.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-id-rac.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-pct2f.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-pct00.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-pct-ff.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-pct-ff-thuong.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-param-rong.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-hai-gach-cuoi.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-seed-da-xoa.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-seed-status-0.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-seed-khong-anh.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
fixture test/golden/fixtures/products-images-seed-anh-trung.sql (12 dòng INSERT: catalog.products WHERE id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR id::text LIKE '5b1b%' catalog.product_images WHERE product_id = '019ea7e7-736c-753f-a134-600cdf4d7387' OR product_id::text LIKE '5b1b%')
products-images              -> 200
products-images-head         -> 200
products-images-gach-cuoi    -> 200
products-images-uuid-hoa     -> 200
products-images-ngoac-nhon   -> 200
products-images-hex32        -> 200
products-images-pct30        -> 200
products-images-khong-ton-tai -> 404
products-images-id-rac       -> 500
products-images-pct2f        -> 500
products-images-pct00        -> 500
products-images-pct-ff       -> 400
products-images-pct-ff-thuong -> 400
products-images-param-rong   -> 404
products-images-hai-gach-cuoi -> 404
products-images-seed-da-xoa  -> 404
products-images-seed-status-0 -> 200
products-images-seed-khong-anh -> 200
products-images-seed-anh-trung -> 200

Đã chụp 19/19 request vào test/golden/responses/
````
Lệnh sinh ra 19 file `test/golden/responses/products-images*.json` và 19 file `test/golden/fixtures/products-images*.sql`, mỗi fixture 12 dòng `INSERT` (5 `catalog.products` + 7 `catalog.product_images`). Không sửa tay file nào. Lúc soạn plan, chạy lại lệnh này trên chính cây đã commit thì `git status --short` vẫn sạch: 38 file ra đúng từng byte.

- [ ] **Step 10: Replay trên router thật, thấy xanh**

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -run 'TestGoldenFixture' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)|golden_fixture_test.go:4'`
Expected:
````
--- PASS: TestGoldenFixture_KhopRequestsYAMLVaFile (0.01s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.01s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_shadow_có_golden_khớp_thì_không_vi_phạm;_rule_nest_không_cần_golden (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/HEAD,_dấu_/_cuối_và_query_string_khớp_rule_GET_như_proxy_thật (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/rule_go_không_golden_nào_khớp (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/golden_khớp_rule_ĐỨNG_TRƯỚC_không_phủ_rule_sau_(rule_đầu_tiên_thắng) (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_so_theo_EscapedPath_như_proxy:_%2F_không_tách_segment (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/sai_method_không_phủ_rule (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/không_có_golden_kèm_fixture_nào_thì_mọi_rule_shadow/go_đều_vi_phạm (0.00s)
    --- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu/path_golden_không_parse_được_là_vi_phạm,_không_bị_bỏ_qua (0.00s)
    golden_fixture_test.go:417: ID-001: NestJS 304; Go cố ý trả như golden "categories-tree"
--- PASS: TestGoldenFixture_ReplayRouterThat (37.31s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb (0.75s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-gach-cuoi (0.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-head (0.73s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-id-rac (0.71s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-khong-ton-tai (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-ngoac-nhon (0.72s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-param-rong (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct-ff (0.56s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-pct30 (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-co-icon (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-da-tat (0.63s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-seed-sau-4-tang (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-tree (0.73s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-breadcrumb-uuid-hoa (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-bearer-rac (0.71s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-gach-cuoi (0.62s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-head (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-if-none-match (0.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-query-la (0.72s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images (0.71s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-gach-cuoi (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-hai-gach-cuoi (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-head (0.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-hex32 (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-id-rac (0.63s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-khong-ton-tai (0.72s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-ngoac-nhon (0.69s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-param-rong (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-pct-ff (0.69s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-pct-ff-thuong (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-pct00 (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-pct2f (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-pct30 (0.78s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-seed-anh-trung (0.68s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-seed-da-xoa (0.61s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-seed-khong-anh (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-seed-status-0 (0.58s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/products-images-uuid-hoa (0.79s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id (0.73s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-admin (0.62s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-gach-cuoi (0.61s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-hai-gach-cuoi (0.74s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-head (0.66s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-hex32 (0.61s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-id-rac (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-khong-ton-tai (0.65s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-ngoac-nhon (0.64s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-param-rong (0.60s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct-ff (0.44s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct-ff-thuong (0.47s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct00 (0.46s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-pct30 (0.48s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-co-logo (0.52s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-da-xoa (0.45s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-status-0 (0.51s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-seed-status-am (0.53s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/shops-by-id-uuid-hoa (0.55s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	37.337s
````
Cả 19 golden của images khớp ngay, không phải sửa Go. `products-images-seed-anh-trung` khớp nhờ `unordered` của rule. Nếu có golden lệch thì sửa Go, không sửa golden (Global Constraints).

- [ ] **Step 11: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add routes.yaml internal/proxy/routes_test.go test/golden/requests.yaml \
  test/golden/responses/products-images*.json test/golden/fixtures/products-images*.sql
git commit -F - <<'EOF'
test(golden): chụp golden products/{productId}/images từ NestJS, rule shadow unordered

- requests.yaml: 19 mục products-images* kèm fixture WHERE (sản phẩm dev
  019ea7e7-736c… + 4 sản phẩm seed 5b1b… và ảnh của chúng, 5 + 7 dòng): 200,
  HEAD, "/" cuối, UUID HOA, {uuid}, 32 hex, %30…, không tồn tại (404),
  abc/a%2Fb/%00 (500), %FF và %ff (400, giữ nguyên chuỗi thô), param rỗng và
  hai "/" cuối (404), seed deleted=1 (404), status=0 (200), không ảnh ([]),
  hai ảnh trùng (position, created_at) có alt NULL (200).
- Golden + fixture chụp thật từ Nest :8100 (CHI_MUC=products-images); replay
  trên router thật khớp cả 19, không cần sửa Go.
- routes.yaml: GET /api/v1/products/{productId}/images → shadow, unordered
  [{path: data, by: [position, createdAt]}], ngay sau rule shops/{id}.
  routes_test khoá trên routes.yaml thật: uuid, abc, skus, %FF, HEAD, "/" cuối
  vào rule; segment rỗng không khớp rule nào; /Products/…/Images,
  /products/{id}, …/reviews, …/images/x về "*"; Spec đúng unordered, không
  volatile.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected:
- `make test` có 27 package `ok`, 0 FAIL.
- `make test-int` có 22 package `ok`, 0 FAIL: 283 dòng `--- PASS` ở mức top-level và 1 `--- SKIP` như Step 6.
- `make sqlc-drift` exit 0, và `git status --short` sạch.

---

### Task 16: Route `GET /api/v1/categories/{id}/descendants` (module `catalog/category`, `unordered` theo `depth`)

Đây là route cuối của lát 1b.1 theo thứ tự cắt (spec §11.0, §11.A; KS1b mảng Category, các bản sửa C1–C5). Service port `CategoryService.getDescendants` (`category.service.ts:93-100`). Controller không truyền `includeSelf`, nên điều kiện luôn là `depth > 0`. Port dùng **đúng hai query như Prisma `include`**, giống breadcrumb của Task 13:
- Q1 lấy closure theo `ancestor_id`, `depth > 0`, `ORDER BY depth ASC`, **không** tie-break và **không** JOIN;
- Q2 dùng lại `ListCategoriesByIDs`.

Thứ tự cuối lấy từ Q1. Thứ tự của các node cùng depth là quicksort của PG trên thứ tự vật lý của closure. Giữ đúng dạng SQL thì Go ra y hệt Nest trên cùng DB (KS1b C3). Id đi dạng text rồi `::text::uuid`. Route lên `shadow` với `unordered: [{path: data, by: [depth]}]` (spec §11.5), sau khi golden chụp thật từ Nest (kèm fixture) đã replay xanh trên router thật.

Hợp đồng Nest (KS1b mảng Category §3, cộng lần probe lại trên `:8100` lúc soạn plan, sau khi seed Task 11 đã nạp). `ĐT` là Điện tử `019ea7e7-70d7-77b2-9815-aee09d13ccde`.

| Request (segment id) | Nest |
|---|---|
| `ĐT` (root) | 200, 8 phần tử theo thứ tự `Phụ kiện, Laptop, Điện thoại` (depth 1) rồi `Xiaomi, Dell, MacBook, iPhone, Samsung` (depth 2); msg `Lấy descendants thành công` |
| `ĐT` viết HOA, `{ĐT}` thô, 32 hex liền, `%30…` (chữ `0` đầu bị encode), `/descendants/`, HEAD | 200 như trên (HEAD thân rỗng) |
| Điện thoại `019ea7e7-716e-…` (giữa) / Thời trang `019ea7e7-7195-…` (root) | 200: 3 node tie ở depth 1 / tie ở cả depth 1 (3) lẫn depth 2 (2) |
| lá iPhone; uuid hợp lệ không có closure | 200 `"data":[]` (**không** 404 như breadcrumb) |
| `abc`, `tree` (`/categories/tree/descendants`) | 500 `Internal server error` (22P02) |
| `%FF`, `%ff`, `%C3%28`; `abc/descendants/%ED%A0%80` | 400 `Failed to decode param '<segment thô>'`, không có `X-Correlation-ID` |
| `/categories//descendants`, `//descendants/`, `/ĐT/descendants//` | 404 `Cannot GET <originalUrl>` |
| seed `…0401` (root có `icon_url`) | 200, 1 node là `…0402`, có `"isActive":false` (không lọc `is_active`) |
| seed `…0402` (tắt, không con) | 200 `[]` |
| seed `…0403` (root nhánh sâu 4 tầng) | 200, 3 node với depth 1, 2, 3 |

Mỗi phần tử `data` có đúng 11 key: 10 key như breadcrumb (`id, name, slug, iconUrl|null, level, position, parentId|null, isActive, createdAt, updatedAt`), rồi `depth` ở **cuối**.

Quyết định khi soạn (đã chạy thật):
- **DTO `Descendant` nhúng `*Category`** kèm ``Depth int32 `json:"depth"` ``. Nhúng con trỏ nên descendant có ở Q1 mà mất ở Q2 (bị xoá giữa hai query) cho ra đúng `{"depth":n}`, như spread `undefined` của Nest (KS1b §6.3). `Category` và `taoCategory` của Task 13 được dùng lại nguyên.
- **Q1 rỗng thì trả `[]Descendant{}` và không chạy Q2.** Nest vẫn chạy Q2 `IN (NULL)`, nhưng khác biệt này không quan sát được qua HTTP. Slice khác nil nên JSON ra `[]`, không ra `null`.
- **Store giả dùng chung `closures`/`errQ1` cho cả hai Q1.** `nhatKyGoi` có thêm `q1Con`, ghi riêng tham số của Q1 descendants, nhờ vậy unit test bắt được service gọi nhầm Q1 của breadcrumb.
- **Fixture nguyên bảng `[catalog.categories, catalog.category_closures]`, không dùng dạng `WHERE`** (spec §11.6 cho phép với bảng nhỏ). `pg_dump` xuất theo thứ tự vật lý, nên nạp vào DB trắng vẫn giữ thứ tự tương đối của closure. Dạng `WHERE` lại `ORDER BY` khoá chính, làm đổi thứ tự vật lý và do đó đổi thứ tự tie. Fixture ra đúng từng byte như fixture breadcrumb của Task 13: 77 dòng `INSERT`, gồm cả seed `5b1b…`.
- **`unordered` by `[depth]` là lưới an toàn cho shadow, không phải chỗ che lệch.** Bốn thử nghiệm đã chạy trên golden replay, dùng khối `unordered` và/hoặc ORDER BY trong code sinh:
  - (M1) bỏ khối `unordered` khỏi `routes.yaml`: 18 golden vẫn xanh, tức Go tái tạo đúng từng vị trí tie trên fixture;
  - (M2) đổi ORDER BY thành `depth ASC, descendant_id DESC`, giữ `unordered`: vẫn xanh;
  - (M3) như M2 nhưng bỏ `unordered`: ra `diff` (`data[3].name: nest="Xiaomi" go="Dell"` …);
  - (M4) đổi ORDER BY thành `depth DESC`, giữ `unordered`: ra `diff` (`data: thứ tự nhóm theo [depth] lệch tại [0]: nest=[1] go=[2]`).

  Như vậy dãy depth vẫn được so theo vị trí.
- `Mount` khai descendants ngay sau tree, theo đúng thứ tự khai ở controller Nest (`:19, :27, :35`). chi backtrack `/categories/tree/descendants` sang `{id}="tree"`, khớp Nest (cả hai cùng trả 500).
- **Không có golden cho `If-None-Match`, `?x=1`, `Bearer rac` và `/CATEGORIES/…`.** Lý do giống Task 13–15: ca đầu thuộc ID-001, hai ca giữa không đi qua nhánh code mới nào, ca cuối thuộc ID-003 và đã khoá bằng `TestRoutesYAML_CategoriesDescendantsShadow`.
- `/categories//descendants` và `/ĐT/descendants//` không khớp rule nào ở proxy (segment rỗng thì về nest, P7). Hai mục này vẫn có golden để khoá hành vi của router Go khi nhận request trực tiếp.
- `cmd/api/wire_catalog.go`, `sqlc.yaml`, `db/ownership.yaml` và `test/arch` **không đổi**.

**Files:**
- Modify: `db/query/catalog/category.sql` (thêm query `ListDescendantClosures`)
- Sinh lại: `internal/catalog/internal/catalogdb/category.sql.go` (`make sqlc`, không sửa tay)
- Modify: `internal/catalog/category/{dto,service,handler,module}.go`
- Test: `internal/catalog/category/{service_test,handler_test,store_integration_test}.go`
- Test: `cmd/api/router_test.go` (`publicRoutes` + `TestRouter_Descendants_KhopRouteVaParam`)
- Modify: `routes.yaml` (rule `shadow` + `unordered`), `test/golden/requests.yaml` (18 mục); test `internal/proxy/routes_test.go` (`TestRoutesYAML_CategoriesDescendantsShadow`)
- Sinh bằng chụp thật: `test/golden/responses/categories-descendants*.json`, `test/golden/fixtures/categories-descendants*.sql` (18 + 18 file)

**Interfaces:**
- Consumes:
  - Task 7–9: `guard.Set.Public()` (có `middleware.DecodePathParams` ở đầu, Task 8); `middleware.DecodeSegments` (Task 7; response 400 không có `X-Correlation-ID` từ Task 13); `httpx.Fail`, `httpx.WithErrSlot`, `httpx.ErrFrom` (Task 9).
  - Task 1–4: `proxy.Table.Match`, `Rule.Spec`, `CompareSpec.Unordered`, `ModeShadow`; differ `unordered` theo `by`, và `ChiUnordered` trong golden replay.
  - Task 10–11: `scripts/capture-golden.sh` với `CHI_MUC`; seed `5b1b0000-0000-7000-8000-00000000040{1..6}` trên DB dev.
  - Task 13: `catalogdb.CatalogCategoryClosure`, `catalogdb.ListCategoriesByIDs`, `Category`, `taoCategory`, `storeGia`, `nhatKyGoi`, `serviceGia`, `dongCat`, `chenNhanh`, `jsonNest`, `poolTrang`, `ptr`.
  - Lát 1a: `httpx.NewTime`, `httpx.StatusFor`, `goiRouter`, `buildMux`, `buildRouter`, `testDeps`.
- Produces:
  ````go
  // package catalogdb (sinh bởi sqlc)
  func (q *Queries) ListDescendantClosures(ctx context.Context, id string) ([]CatalogCategoryClosure, error)

  // package category
  type Descendant struct {
  	*Category
  	Depth int32 `json:"depth"`
  }
  func (s *service) Descendants(ctx context.Context, id string) ([]Descendant, error) // không bao giờ trả nil slice khi err == nil
  type categoryService interface { // handler.go
  	Tree(ctx context.Context) ([]*Node, error)
  	Breadcrumb(ctx context.Context, id string) ([]*Category, error)
  	Descendants(ctx context.Context, id string) ([]Descendant, error)
  }
  // store (service.go) thêm ListDescendantClosures.
  // Test: nhatKyGoi{q1, q1Con []string; q2 [][]uuid.UUID}; storeGia.ListDescendantClosures trả
  // closures/errQ1 và ghi q1Con; serviceGia{nodes, bc, ds, err, idNhan}; goiDescendants.
  ````
  Route: `r.With(m.guards.Public()).Get("/categories/{id}/descendants", m.h.descendants)`. `routes.yaml`: `GET /api/v1/categories/{id}/descendants → shadow`, `unordered: [{path: data, by: [depth]}]`, đứng ngay sau rule images và trước `*`.

#### Phần A — sqlc, service, handler, route (commit 1)

- [ ] **Step 1: Thêm query sqlc rồi sinh code**

Dạng SQL giống hệt Q1 mà Prisma phát ra (KS1b mảng Category §2, §6.1). Bỏ `OFFSET 0` và viết `depth > 0` bằng literal, vì cả hai không đổi plan (KS1b đã EXPLAIN). Q2 dùng lại `ListCategoriesByIDs` của Task 13.

Trong `db/query/catalog/category.sql`, thay:

````sql
-- name: ListCategoriesByIDs :many
````

bằng:

````sql
-- name: ListDescendantClosures :many
-- GET /api/v1/categories/{id}/descendants (spec SP1 §11.A) — Q1 của
-- getDescendants (category.service.ts:93-100, includeSelf=false nên depth > 0),
-- cùng dạng SQL Prisma phát ra (KS1b mảng Category §2): 3 cột của closure, lọc
-- ancestor_id, depth ASC. KHÔNG thêm tie-break, KHÔNG JOIN: thứ tự các dòng
-- cùng depth là quicksort của PG trên thứ tự seq scan — cùng dạng SQL thì Go
-- ra y hệt Nest trên cùng DB (KS1b C3). id đi dạng TEXT như breadcrumb. Bỏ
-- OFFSET 0 và viết literal 0 thay tham số: không đổi plan (KS1b §6.1).
SELECT ancestor_id, descendant_id, depth
FROM catalog.category_closures
WHERE ancestor_id = sqlc.arg(id)::text::uuid AND depth > 0
ORDER BY depth ASC;

-- name: ListCategoriesByIDs :many
````

Run: ``make sqlc && git status --short && grep -n '^func (q \*Queries)' internal/catalog/internal/catalogdb/category.sql.go && sed -n '/^const listDescendantClosures/,/^`$/p' internal/catalog/internal/catalogdb/category.sql.go``
Expected:
````
find internal -type f -name '*.go' \
	-exec awk 'FNR == 1 && $0 == "// Code generated by sqlc. DO NOT EDIT." { print FILENAME } { nextfile }' {} + \
	| xargs rm -f --
sqlc generate
 M db/query/catalog/category.sql
 M internal/catalog/internal/catalogdb/category.sql.go
28:func (q *Queries) ListBreadcrumbClosures(ctx context.Context, id string) ([]CatalogCategoryClosure, error) {
57:func (q *Queries) ListCategoriesByIDs(ctx context.Context, ids []uuid.UUID) ([]CatalogCategory, error) {
101:func (q *Queries) ListCategoriesForTree(ctx context.Context) ([]CatalogCategory, error) {
146:func (q *Queries) ListDescendantClosures(ctx context.Context, id string) ([]CatalogCategoryClosure, error) {
const listDescendantClosures = `-- name: ListDescendantClosures :many
SELECT ancestor_id, descendant_id, depth
FROM catalog.category_closures
WHERE ancestor_id = $1::text::uuid AND depth > 0
ORDER BY depth ASC
`
````
`models.go` không đổi, vì `CatalogCategoryClosure` đã có từ Task 13.

- [ ] **Step 2: Viết test đỏ**

(a) Service: store giả có thêm `ListDescendantClosures`, và `nhatKyGoi` có thêm `q1Con`. Bốn test mới:
- thứ tự lấy theo Q1, kể cả tie; Q2 trả lộn thứ tự cũng không ảnh hưởng. Q1 descendants nhận nguyên chuỗi, còn Q1 breadcrumb không được gọi. Q2 nhận id theo thứ tự Q1. Phần tử có 10 key rồi `depth` ở cuối;
- Q1 rỗng ra `[]` khác nil và không gọi Q2;
- descendant mất ở Q2 ra `{"depth":1}`;
- lỗi ở Q1 hoặc Q2 đi lên thành 500.

Trong `internal/catalog/category/service_test.go`, thay:

````go
//   - ListBreadcrumbClosures (Q1) trả closures/errQ1;
//   - goi (nếu khác nil) ghi lại tham số của Q1, Q2 theo thứ tự gọi.
````

bằng:

````go
//   - ListBreadcrumbClosures và ListDescendantClosures (Q1) trả closures/errQ1;
//   - goi (nếu khác nil) ghi lại tham số của từng query theo thứ tự gọi — Q1
//     của breadcrumb vào q1, Q1 của descendants vào q1Con, để test bắt được
//     service gọi nhầm Q1.
````

Trong `internal/catalog/category/service_test.go`, thay:

````go
	q1 []string
	q2 [][]uuid.UUID
````

bằng:

````go
	q1    []string
	q1Con []string
	q2    [][]uuid.UUID
````

Trong `internal/catalog/category/service_test.go`, thay:

````go
		s.goi.q1 = append(s.goi.q1, id)
````

bằng:

````go
		s.goi.q1 = append(s.goi.q1, id)
	}
	return s.closures, s.errQ1
}

func (s storeGia) ListDescendantClosures(_ context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error) {
	if s.goi != nil {
		s.goi.q1Con = append(s.goi.q1Con, id)
````

Trong `internal/catalog/category/service_test.go`, thay:

````go
				t.Errorf("StatusFor = %d %q, muốn 500", status, msg)
			}
		})
	}
}
````

bằng:

````go
				t.Errorf("StatusFor = %d %q, muốn 500", status, msg)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Descendants (spec SP1 §11.A; KS1b mảng Category §2, §6.2, bản sửa C1–C3).

// Thứ tự output là thứ tự Q1 (depth ASC; tie giữ đúng thứ tự dòng PG trả),
// KHÔNG phải thứ tự Q2 và KHÔNG sort lại trong Go: getDescendants map theo
// closures (category.service.ts:99). Q1 nhận NGUYÊN chuỗi id, Q2 nhận
// descendant id theo đúng thứ tự Q1. Mỗi phần tử là 10 key như breadcrumb rồi
// depth ở CUỐI (`{ ...c.descendant, depth: c.depth }`).
func TestDescendants_ThuTuTheoQ1KhongTheoQ2(t *testing.T) {
	goc := dongCat(1, "gốc", nil)
	x := dongCat(4, "x", &goc.ID)
	y := dongCat(2, "y", &goc.ID)
	z := dongCat(3, "z", &y.ID)
	goi := &nhatKyGoi{}
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{ // tie depth 1: x trước y dù id x lớn hơn
			{AncestorID: goc.ID, DescendantID: x.ID, Depth: 1},
			{AncestorID: goc.ID, DescendantID: y.ID, Depth: 1},
			{AncestorID: goc.ID, DescendantID: z.ID, Depth: 2},
		},
		rows: []catalogdb.CatalogCategory{z, y, x}, // Q2 trả lộn thứ tự
		goi:  goi,
	}
	const id = "{5B000000-0000-0000-0000-000000000001}"
	out, err := newService(st).Descendants(context.Background(), id)
	if err != nil {
		t.Fatalf("Descendants: %v", err)
	}
	var ten []string
	for _, d := range out {
		ten = append(ten, d.Name)
	}
	if strings.Join(ten, ",") != "x,y,z" {
		t.Errorf("thứ tự = %v, muốn [x y z] theo Q1", ten)
	}
	if len(goi.q1Con) != 1 || goi.q1Con[0] != id || len(goi.q1) != 0 {
		t.Errorf("Q1 descendants nhận %q, Q1 breadcrumb nhận %q; muốn đúng một lần %q ở Q1 descendants", goi.q1Con, goi.q1, id)
	}
	if len(goi.q2) != 1 || !slices.Equal(goi.q2[0], []uuid.UUID{x.ID, y.ID, z.ID}) {
		t.Errorf("Q2 nhận %v, muốn một lần [x y z] theo thứ tự Q1", goi.q2)
	}
	want := `{"id":"5b000000-0000-0000-0000-000000000003","name":"z","slug":"slug-z","iconUrl":null,"level":3,` +
		`"position":0,"parentId":"5b000000-0000-0000-0000-000000000002","isActive":true,` +
		`"createdAt":"2026-09-19T09:00:00.003Z","updatedAt":"2026-09-19T09:00:01.000Z","depth":2}`
	if got := jsonNest(t, out[2]); got != want {
		t.Errorf("phần tử z:\n  Go   = %s\n  muốn = %s", got, want)
	}
}

// Q1 rỗng (lá, hoặc uuid hợp lệ không có closure) ⇒ 200 với data [] — KHÔNG
// phải 404 như breadcrumb, và không phải null (sqlc trả slice nil). Nest vẫn
// chạy Q2 `IN (NULL)`; Go bỏ Q2 vì không quan sát được qua HTTP.
func TestDescendants_Q1Rong_MangRongKhongNil(t *testing.T) {
	goi := &nhatKyGoi{}
	out, err := newService(storeGia{goi: goi}).Descendants(context.Background(), "00000000-0000-0000-0000-000000000000")
	if err != nil {
		t.Fatalf("Descendants: %v", err)
	}
	if out == nil || len(out) != 0 {
		t.Fatalf("Descendants = %#v, muốn slice rỗng khác nil", out)
	}
	if got := jsonNest(t, out); got != "[]" {
		t.Errorf("JSON = %s, muốn []", got)
	}
	if len(goi.q2) != 0 {
		t.Errorf("Q2 được gọi %d lần khi Q1 rỗng", len(goi.q2))
	}
}

// Descendant có trong Q1 mà mất ở Q2 (bị xoá giữa hai query — Nest không chạy
// chung transaction) ⇒ phần tử chỉ còn key depth: `{ ...undefined, depth }`
// của Nest (KS1b bản sửa C1, C2). Embed *Category nil cho đúng dạng đó.
func TestDescendants_DescendantMatOQ2_ChiConDepth(t *testing.T) {
	goc := dongCat(1, "gốc", nil)
	a := dongCat(2, "a", &goc.ID)
	b := dongCat(3, "b", &a.ID)
	st := storeGia{
		closures: []catalogdb.CatalogCategoryClosure{
			{AncestorID: goc.ID, DescendantID: a.ID, Depth: 1},
			{AncestorID: goc.ID, DescendantID: b.ID, Depth: 2},
		},
		rows: []catalogdb.CatalogCategory{b},
	}
	out, err := newService(st).Descendants(context.Background(), goc.ID.String())
	if err != nil {
		t.Fatalf("Descendants: %v", err)
	}
	if got := jsonNest(t, out); !strings.HasPrefix(got, `[{"depth":1},{"id":"5b000000-0000-0000-0000-000000000003",`) ||
		!strings.HasSuffix(got, `,"depth":2}]`) {
		t.Errorf("JSON = %s, muốn [{\"depth\":1},{b…,\"depth\":2}]", got)
	}
}

// Lỗi của Q1 (vd 22P02 khi id không phải uuid) hay Q2 đi thẳng lên (bọc %w)
// ⇒ 500 "Internal server error" như Prisma ném lỗi thô.
func TestDescendants_LoiStoreDiLen500(t *testing.T) {
	goc := errors.New("pg sập")
	a := dongCat(1, "a", nil)
	q1 := []catalogdb.CatalogCategoryClosure{{AncestorID: a.ID, DescendantID: a.ID, Depth: 1}}
	for ten, st := range map[string]storeGia{
		"Q1": {errQ1: goc},
		"Q2": {closures: q1, err: goc},
	} {
		t.Run(ten, func(t *testing.T) {
			_, err := newService(st).Descendants(context.Background(), "abc")
			if !errors.Is(err, goc) {
				t.Fatalf("err = %v, muốn bọc lỗi gốc", err)
			}
			if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
				t.Errorf("StatusFor = %d %q, muốn 500", status, msg)
			}
		})
	}
}
````

(b) Handler: `serviceGia` có thêm `Descendants`, bắt buộc để test biên dịch khi interface có thêm method. Ba test: envelope 200 (có một phần tử chỉ còn `depth`, id đi nguyên chuỗi), 200 `[]`, và 500 (cất lỗi vào slot).

Trong `internal/catalog/category/handler_test.go`, thay:

````go
// trả bc/err và ghi id nhận được vào *idNhan (nếu khác nil).
type serviceGia struct {
	nodes  []*Node
	bc     []*Category
````

bằng:

````go
// trả bc/err, Descendants trả ds/err; hai route có id ghi id nhận được vào
// *idNhan (nếu khác nil).
type serviceGia struct {
	nodes  []*Node
	bc     []*Category
	ds     []Descendant
````

Trong `internal/catalog/category/handler_test.go`, thay:

````go
	return s.bc, s.err
````

bằng:

````go
	return s.bc, s.err
}

func (s serviceGia) Descendants(_ context.Context, id string) ([]Descendant, error) {
	if s.idNhan != nil {
		*s.idNhan = id
	}
	return s.ds, s.err
````

Trong `internal/catalog/category/handler_test.go`, thay:

````go
func ptr[T any](v T) *T { return &v }
````

bằng:

````go
// goiDescendants gọi handler với param id đặt sẵn trong route context của
// chi, như sau DecodePathParams (id đã decode đúng một lần, không rỗng).
func goiDescendants(svc categoryService, id string) (*httptest.ResponseRecorder, *http.Request) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/x/descendants", nil)
	req = req.WithContext(httpx.WithErrSlot(context.WithValue(req.Context(), chi.RouteCtxKey, rctx)))
	rec := httptest.NewRecorder()
	newHandler(svc).descendants(rec, req)
	return rec, req
}

// Envelope thành công: msg của @ResponseMessage (category.controller.ts:30);
// mỗi phần tử 10 key như breadcrumb rồi depth ở CUỐI; phần tử mất Category
// chỉ còn {"depth":n}. id đi NGUYÊN tới service (không uuid.Parse — spec
// §11.A).
func TestHandlerDescendants_200Envelope(t *testing.T) {
	cha := uuid.MustParse("5b1b0000-0000-7000-8000-000000000401")
	c := &Category{
		ID: uuid.MustParse("5b1b0000-0000-7000-8000-000000000402"), Name: "Đã tắt", Slug: "da-tat",
		Level: 1, Position: 0, ParentID: &cha, IsActive: false,
		CreatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 402_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)),
	}
	var id string
	rec, _ := goiDescendants(serviceGia{ds: []Descendant{{Category: c, Depth: 1}, {Depth: 2}}, idNhan: &id},
		"{5B1B0000-0000-7000-8000-000000000401}")

	want := `{"success":true,"data":[{"id":"5b1b0000-0000-7000-8000-000000000402","name":"Đã tắt","slug":"da-tat",` +
		`"iconUrl":null,"level":1,"position":0,"parentId":"5b1b0000-0000-7000-8000-000000000401","isActive":false,` +
		`"createdAt":"2026-09-19T09:00:00.402Z","updatedAt":"2026-09-19T09:00:00.000Z","depth":1},{"depth":2}],` +
		`"msg":"Lấy descendants thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if id != "{5B1B0000-0000-7000-8000-000000000401}" {
		t.Errorf("service nhận id %q, muốn nguyên chuỗi param", id)
	}
}

// Q1 rỗng ⇒ 200 với data [] (KS1b bản sửa C4) — không phải 404 như
// breadcrumb.
func TestHandlerDescendants_MangRong(t *testing.T) {
	rec, _ := goiDescendants(serviceGia{ds: []Descendant{}}, "019ea7e7-0000-7000-8000-000000000000")
	want := `{"success":true,"data":[],"msg":"Lấy descendants thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
}

// Lỗi DB (vd 22P02 với id "abc") ⇒ 500 như Nest; nguyên nhân vào slot qua
// httpx.Fail để AccessLog ghi attr error.
func TestHandlerDescendants_LoiService500_CatLoiChoAccessLog(t *testing.T) {
	loi := errors.New("invalid input syntax for type uuid")
	rec, req := goiDescendants(serviceGia{err: loi}, "abc")
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
	if got := httpx.ErrFrom(req.Context()); got != loi {
		t.Errorf("httpx.ErrFrom = %v, muốn %v", got, loi)
	}
}

func ptr[T any](v T) *T { return &v }
````

(c) Store trên PG thật:
- cây gồm 3 con (tie), 2 cháu và 1 chắt, chèn xen kẽ. Thứ tự kỳ vọng lấy từ **chính PG** (cùng Q1, tham số kiểu uuid), không ghim cứng;
- bốn dạng id: thường, HOA, `{}`, 32 hex liền;
- node tắt, có icon vẫn có mặt, JSON đúng từng byte;
- lá, uuid không tồn tại và nil uuid ra `[]`;
- `abc`, `tree`, `urn:uuid:…` và khoảng trắng ra 22P02, thành 500.

Trong `internal/catalog/category/store_integration_test.go`, thay:

````go
		}
	}
}
````

bằng:

````go
		}
	}
}

// Descendants trên PG thật (spec SP1 §11.A; KS1b C3): thứ tự là thứ tự dòng
// của CHÍNH Q1 trên PG (depth ASC, tie trong cùng depth do quicksort của PG
// quyết định) — kỳ vọng lấy từ PG, không ghim cứng, vì Go không được sort
// lại. Không lọc is_active; id đi dạng text để PG uuid_in quyết định: HOA,
// {…}, 32 hex liền đều hợp lệ như Nest (KS1b bản sửa C5).
func TestStore_Descendants_ThuTuTheoPGVaDangID(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()
	svc := newService(catalogdb.New(pool))
	goc := uuid.New()
	chenNhanh(t, pool, goc, uuid.Nil, "Gốc", 0)
	// Ba con cùng depth 1 (tie), hai cháu depth 2, một chắt depth 3; chèn xen
	// kẽ để thứ tự vật lý khác thứ tự depth.
	con := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	chau := []uuid.UUID{uuid.New(), uuid.New()}
	chat := uuid.New()
	chenNhanh(t, pool, con[0], goc, "Con 1", 1)
	chenNhanh(t, pool, chau[0], con[0], "Cháu 1", 2)
	chenNhanh(t, pool, con[1], goc, "Con 2", 1)
	chenNhanh(t, pool, chat, chau[0], "Chắt", 3)
	chenNhanh(t, pool, chau[1], con[1], "Cháu 2", 2)
	chenNhanh(t, pool, con[2], goc, "Con 3", 1)
	// Nhánh khác: không được lọt vào descendants của gốc.
	chenNhanh(t, pool, uuid.New(), uuid.Nil, "Gốc khác", 0)
	if _, err := pool.Exec(ctx, `UPDATE catalog.categories SET is_active = false,
		icon_url = 'https://cdn.example/tat.png' WHERE id = $1`, con[1]); err != nil {
		t.Fatal(err)
	}

	type dong struct {
		id    uuid.UUID
		depth int32
	}
	var muon []dong
	rows, err := pool.Query(ctx, `SELECT descendant_id, depth FROM catalog.category_closures
		WHERE ancestor_id = $1 AND depth > 0 ORDER BY depth ASC`, goc)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d dong
		if err := rows.Scan(&d.id, &d.depth); err != nil {
			t.Fatal(err)
		}
		muon = append(muon, d)
	}
	if rows.Err() != nil || len(muon) != 6 {
		t.Fatalf("PG trả %d dòng (err %v), muốn 6", len(muon), rows.Err())
	}

	s := goc.String()
	for _, tc := range []struct{ ten, id string }{
		{"thuong", s},
		{"HOA", strings.ToUpper(s)},
		{"ngoac-nhon", "{" + s + "}"},
		{"hex32-lien", strings.ReplaceAll(s, "-", "")},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			out, err := svc.Descendants(ctx, tc.id)
			if err != nil {
				t.Fatalf("Descendants(%q): %v", tc.id, err)
			}
			var got []dong
			for _, d := range out {
				if d.Category == nil {
					t.Fatalf("phần tử thiếu Category trong %s", jsonNest(t, out))
				}
				got = append(got, dong{d.ID, d.Depth})
			}
			if !slices.Equal(got, muon) {
				t.Errorf("descendants = %v, muốn đúng thứ tự PG %v", got, muon)
			}
		})
	}

	out, err := svc.Descendants(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(out, func(d Descendant) bool { return d.ID == con[1] })
	want := `{"id":"` + con[1].String() + `","name":"Con 2","slug":"slug-` + con[1].String()[:8] + `-b",` +
		`"iconUrl":"https://cdn.example/tat.png","level":1,"position":0,"parentId":"` + s + `","isActive":false,` +
		`"createdAt":"2026-09-19T09:00:00.120Z","updatedAt":"2026-09-19T09:00:01.000Z","depth":1}`
	if i < 0 || jsonNest(t, out[i]) != want {
		t.Errorf("phần tử Con 2 (tắt, có icon):\n  Go   = %s\n  muốn = %s", jsonNest(t, out), want)
	}
}

// Lá, uuid hợp lệ không có closure (kể cả nil uuid) ⇒ [] (không 404 như
// breadcrumb); id PG không nhận ("abc", "tree", "urn:uuid:…", khoảng trắng)
// ⇒ lỗi 22P02 của Q1 đi lên thành 500 (KS1b bản sửa C1, C4, C5).
func TestStore_Descendants_RongVa22P02(t *testing.T) {
	pool := poolTrang(t)
	svc := newService(catalogdb.New(pool))
	goc, la := uuid.New(), uuid.New()
	chenNhanh(t, pool, goc, uuid.Nil, "Gốc", 0)
	chenNhanh(t, pool, la, goc, "Lá", 1)
	for _, id := range []string{la.String(), uuid.New().String(), "00000000-0000-0000-0000-000000000000"} {
		out, err := svc.Descendants(context.Background(), id)
		if err != nil || out == nil || len(out) != 0 {
			t.Errorf("Descendants(%q) = %#v, %v; muốn slice rỗng khác nil", id, out, err)
		}
	}
	for _, id := range []string{"abc", "tree", "urn:uuid:" + uuid.New().String(), " " + uuid.New().String()} {
		_, err := svc.Descendants(context.Background(), id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22P02" {
			t.Errorf("Descendants(%q): err=%v, muốn PgError 22P02", id, err)
		}
		if status, msg := httpx.StatusFor(err); status != 500 || msg != "Internal server error" {
			t.Errorf("Descendants(%q): %d %q, muốn 500", id, status, msg)
		}
	}
}
````

(d) Router thật: `publicRoutes` thêm pattern kèm bằng chứng `@Public()`. Thêm một test khoá các ca sau:
- `{id}` nhận `tree` và `abc`, còn `/categories/tree` vẫn là route tree;
- param rỗng và `/` thừa ra 404;
- `%FF`, `%ff`, `%C3%28` ra 400.

Khoá mới dài 39 ký tự, bằng khoá images, nên gofmt **không** căn lại các dòng cũ.

Trong `cmd/api/router_test.go`, thay:

````go
	"GET /api/v1/products/{productId}/images": "modules/product-image/product-image.controller.ts:25-37 @Controller('products/:productId/images') @Get() @Public() list()",
````

bằng:

````go
	"GET /api/v1/products/{productId}/images": "modules/product-image/product-image.controller.ts:25-37 @Controller('products/:productId/images') @Get() @Public() list()",
	"GET /api/v1/categories/{id}/descendants": "modules/category/category.controller.ts:27-33 @Get(':id/descendants') @Public() getDescendants()",
````

Trong `cmd/api/router_test.go`, thay:

````go
// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

bằng:

````go
// Route descendants trên router THẬT, không hạ tầng (spec SP1 §11.A; KS1b
// mảng Category §3, §5). Mọi status + msg đã probe trên Nest :8100.
//   - chi backtrack từ static "tree" sang {id}, như Nest coi "tree" là :id:
//     /categories/tree/descendants vào route descendants (golden: 500 do
//     22P02), còn /categories/tree vẫn là route tree.
//   - param rỗng và "/" thừa ⇒ 404 "Cannot GET <originalUrl>" của
//     DecodePathParams/RoutePath, TRƯỚC Limiter: testDeps có Redis nil, chạm
//     Limiter là panic ⇒ 500.
//   - escape đúng cú pháp mà UTF-8 hỏng ⇒ 400 của DecodeSegments, giữ NGUYÊN
//     hoa/thường của hex.
func TestRouter_Descendants_KhopRouteVaParam(t *testing.T) {
	mux := buildMux(testDeps())
	for path, want := range map[string]string{
		"/api/v1/categories/tree/descendants": "/api/v1/categories/{id}/descendants",
		"/api/v1/categories/abc/descendants":  "/api/v1/categories/{id}/descendants",
		"/api/v1/categories/tree":             "/api/v1/categories/tree",
	} {
		if got := mux.Find(chi.NewRouteContext(), http.MethodGet, path); got != want {
			t.Errorf("GET %s khớp pattern %q, muốn %q", path, got, want)
		}
	}

	h := buildRouter(testDeps())
	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/api/v1/categories//descendants", http.StatusNotFound, "Cannot GET /api/v1/categories//descendants"},
		{"/api/v1/categories//descendants/", http.StatusNotFound, "Cannot GET /api/v1/categories//descendants/"},
		{"/api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants//", http.StatusNotFound, "Cannot GET /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants//"},
		{"/api/v1/categories/%FF/descendants", http.StatusBadRequest, "Failed to decode param '%FF'"},
		{"/api/v1/categories/%ff/descendants", http.StatusBadRequest, "Failed to decode param '%ff'"},
		{"/api/v1/categories/%C3%28/descendants", http.StatusBadRequest, "Failed to decode param '%C3%28'"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, tc.path)
			want := `{"success":false,"data":null,"msg":"` + tc.msg + `"}`
			if rec.Code != tc.code || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn %d %s", tc.path, rec.Code, rec.Body.String(), tc.code, want)
			}
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
````

- [ ] **Step 3: Chạy test, thấy đỏ**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/category/ ./cmd/api/ -count=1`
Expected: `gofmt -l` không in gì. Thứ tự các dòng log `không token → …` thay đổi giữa các lần chạy.
````
# github.com/ddevtk/flash-sale-golang/internal/catalog/category [github.com/ddevtk/flash-sale-golang/internal/catalog/category.test]
internal/catalog/category/handler_test.go:23:11: undefined: Descendant
internal/catalog/category/handler_test.go:37:66: undefined: Descendant
internal/catalog/category/handler_test.go:197:18: newHandler(svc).descendants undefined (type *handler has no field or method descendants)
internal/catalog/category/handler_test.go:214:44: undefined: Descendant
internal/catalog/category/handler_test.go:232:44: undefined: Descendant
internal/catalog/category/service_test.go:341:29: newService(st).Descendants undefined (type *service has no field or method Descendants)
internal/catalog/category/service_test.go:371:45: newService(storeGia{…}).Descendants undefined (type *service has no field or method Descendants)
internal/catalog/category/service_test.go:400:29: newService(st).Descendants undefined (type *service has no field or method Descendants)
internal/catalog/category/service_test.go:421:29: newService(st).Descendants undefined (type *service has no field or method Descendants)
internal/catalog/category/store_integration_test.go:281:20: svc.Descendants undefined (type *service has no field or method Descendants)
internal/catalog/category/store_integration_test.go:281:20: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/category [build failed]
--- FAIL: TestRouter_RouteKhongPublicTra401 (0.00s)
    router_test.go:416: 8 route chi, 8 public, 0 route không public được gọi không token
    router_test.go:424: publicRoutes có "GET /api/v1/categories/{id}/descendants" nhưng router không có route này — xoá mục thừa
--- FAIL: TestRouter_RoutePublicKhongTra401 (0.01s)
    router_test.go:448: GET /api/v1/health không token → 500
    router_test.go:448: GET /api/v1/metrics không token → 200
    router_test.go:448: GET /api/v1/categories/{id}/breadcrumb không token → 500
    router_test.go:448: GET /api/v1/shops/{id} không token → 500
    router_test.go:448: GET /api/v1/products/{productId}/images không token → 500
    router_test.go:448: GET /api/v1/categories/tree không token → 500
    router_test.go:445: publicRoutes có "GET /api/v1/categories/{id}/descendants" nhưng test không gọi được route này
    router_test.go:448: GET /api/v1/health/live không token → 200
    router_test.go:448: GET /api/v1/health/ready không token → 500
--- FAIL: TestRouter_Descendants_KhopRouteVaParam (0.00s)
    router_test.go:1023: GET /api/v1/categories/abc/descendants khớp pattern "", muốn "/api/v1/categories/{id}/descendants"
    router_test.go:1023: GET /api/v1/categories/tree/descendants khớp pattern "", muốn "/api/v1/categories/{id}/descendants"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.782s
FAIL
````
Sáu subtest 404/400 của `TestRouter_Descendants_KhopRouteVaParam` xanh ngay từ bước này. Chúng khoá hành vi của nền Task 7–8, để route mới không làm hỏng nó.

- [ ] **Step 4: Cài đặt**

(a) DTO:

Trong `internal/catalog/category/dto.go`, thay:

````go
	UpdatedAt httpx.Time `json:"updatedAt"`
}
````

bằng:

````go
	UpdatedAt httpx.Time `json:"updatedAt"`
}

// Descendant là một phần tử của GET /api/v1/categories/{id}/descendants (spec
// SP1 §11.A): `{ ...c.descendant, depth: c.depth }` của category.service.ts:99
// — 10 field của Category rồi depth ở CUỐI. Embed CON TRỎ: descendant mất ở
// Q2 (bị xoá giữa hai query) thì Category nil và encoding/json bỏ qua mọi
// field nhúng, ra đúng {"depth":n} như spread undefined của Nest (KS1b §6.3,
// đã probe).
type Descendant struct {
	*Category
	Depth int32 `json:"depth"`
}
````

(b) Service:

Trong `internal/catalog/category/service.go`, thay:

````go
	ListBreadcrumbClosures(ctx context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error)
````

bằng:

````go
	ListBreadcrumbClosures(ctx context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error)
	ListDescendantClosures(ctx context.Context, id string) ([]catalogdb.CatalogCategoryClosure, error)
````

Trong `internal/catalog/category/service.go`, thay:

````go
// taoCategory đổi một dòng sqlc sang DTO 10 field.
````

bằng:

````go
// Descendants port CategoryService.getDescendants (category.service.ts:93-100;
// controller không truyền includeSelf nên depth > 0), đúng hai query như
// Prisma `include` (KS1b mảng Category §2, bản sửa C1):
//   - Q1 closure theo ancestor_id, depth ASC, id là chuỗi NGUYÊN như
//     Breadcrumb. Thứ tự các dòng cùng depth do PG quyết định (quicksort trên
//     seq scan) và output giữ NGUYÊN thứ tự đó: KHÔNG sort, KHÔNG tie-break
//     trong Go (KS1b C3 — cùng dạng SQL thì ra y hệt Nest trên cùng DB).
//   - Q1 rỗng (lá, hoặc id không có closure) ⇒ 200 với [] — không 404. Nest
//     vẫn chạy Q2 `IN (NULL)`; Go bỏ Q2 vì không quan sát được qua HTTP. Luôn
//     trả slice khác nil để JSON ra [] chứ không phải null.
//   - Q2 lấy category theo các descendant id; descendant có ở Q1 mà mất ở Q2
//     ⇒ Category nil, JSON chỉ còn {"depth":n} như Nest.
func (s *service) Descendants(ctx context.Context, id string) ([]Descendant, error) {
	closures, err := s.q.ListDescendantClosures(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("closure của descendants: %w", err)
	}
	if len(closures) == 0 {
		return []Descendant{}, nil
	}
	ids := make([]uuid.UUID, len(closures))
	for i, c := range closures {
		ids[i] = c.DescendantID
	}
	rows, err := s.q.ListCategoriesByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("category của descendants: %w", err)
	}
	theoID := make(map[uuid.UUID]*Category, len(rows))
	for _, r := range rows {
		theoID[r.ID] = taoCategory(r)
	}
	out := make([]Descendant, len(closures))
	for i, c := range closures {
		out[i] = Descendant{Category: theoID[c.DescendantID], Depth: c.Depth}
	}
	return out, nil
}

// taoCategory đổi một dòng sqlc sang DTO 10 field.
````

(c) Handler:

Trong `internal/catalog/category/handler.go`, thay:

````go
// msg khớp @ResponseMessage của category.controller.ts:22 (tree) và :38
// (breadcrumb).
const (
	msgTree       = "Lấy cây category thành công"
	msgBreadcrumb = "Lấy breadcrumb thành công"
)

// categoryService là phần service mà handler cần.
type categoryService interface {
	Tree(ctx context.Context) ([]*Node, error)
	Breadcrumb(ctx context.Context, id string) ([]*Category, error)
````

bằng:

````go
// msg khớp @ResponseMessage của category.controller.ts:22 (tree), :30
// (descendants) và :38 (breadcrumb).
const (
	msgTree        = "Lấy cây category thành công"
	msgDescendants = "Lấy descendants thành công"
	msgBreadcrumb  = "Lấy breadcrumb thành công"
)

// categoryService là phần service mà handler cần.
type categoryService interface {
	Tree(ctx context.Context) ([]*Node, error)
	Breadcrumb(ctx context.Context, id string) ([]*Category, error)
	Descendants(ctx context.Context, id string) ([]Descendant, error)
````

Trong `internal/catalog/category/handler.go`, thay:

````go
	httpx.WriteOK(w, nodes, msgBreadcrumb)
}
````

bằng:

````go
	httpx.WriteOK(w, nodes, msgBreadcrumb)
}

// descendants: GET /api/v1/categories/{id}/descendants (category.controller.
// ts:27-33, @Public(), không pipe). Như breadcrumb: id đã decode đúng một lần
// và không rỗng, chuyển NGUYÊN cho service.
func (h *handler) descendants(w http.ResponseWriter, r *http.Request) {
	ds, err := h.svc.Descendants(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.WriteOK(w, ds, msgDescendants)
}
````

(d) Module:

Trong `internal/catalog/category/module.go`, thay:

````go
// Mỗi route bọc đúng một guard (spec §7.4): tree và breadcrumb là @Public()
// bên Nest ⇒ Public() (DecodePathParams rồi chỉ RateLimit theo IP).
//
// "tree" khai trước "{id}/breadcrumb" như Nest (category.controller.ts:19,
// 35); chi vẫn backtrack /categories/tree/breadcrumb sang {id}="tree" — khớp
// Nest, cả hai trả 500 (spec §11.A).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/categories/tree", m.h.tree)
````

bằng:

````go
// Mỗi route bọc đúng một guard (spec §7.4): tree, descendants và breadcrumb
// là @Public() bên Nest ⇒ Public() (DecodePathParams rồi chỉ RateLimit theo
// IP).
//
// "tree" khai trước "{id}/descendants" và "{id}/breadcrumb" như Nest
// (category.controller.ts:19, 27, 35); chi vẫn backtrack /categories/tree/
// breadcrumb (và …/descendants) sang {id}="tree" — khớp Nest, cả hai trả 500
// (spec §11.A).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/categories/tree", m.h.tree)
	r.With(m.guards.Public()).Get("/categories/{id}/descendants", m.h.descendants)
````

- [ ] **Step 5: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal; go test -short ./internal/catalog/category/ ./cmd/api/ -count=1 -run 'Descendants|TestRouter_Route' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected: `gofmt -l` không in gì. Hai `TestStore_*` SKIP vì chạy với `-short`.
````
--- PASS: TestHandlerDescendants_200Envelope (0.00s)
--- PASS: TestHandlerDescendants_MangRong (0.00s)
--- PASS: TestHandlerDescendants_LoiService500_CatLoiChoAccessLog (0.00s)
--- PASS: TestDescendants_ThuTuTheoQ1KhongTheoQ2 (0.00s)
--- PASS: TestDescendants_Q1Rong_MangRongKhongNil (0.00s)
--- PASS: TestDescendants_DescendantMatOQ2_ChiConDepth (0.00s)
--- PASS: TestDescendants_LoiStoreDiLen500 (0.00s)
    --- PASS: TestDescendants_LoiStoreDiLen500/Q1 (0.00s)
    --- PASS: TestDescendants_LoiStoreDiLen500/Q2 (0.00s)
--- SKIP: TestStore_Descendants_ThuTuTheoPGVaDangID (0.00s)
--- SKIP: TestStore_Descendants_RongVa22P02 (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	0.004s
--- PASS: TestRouter_RouteKhongPublicTra401 (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401 (0.00s)
--- PASS: TestRouter_RouteKhongPublicTra401_BatDuocRouteThieuAuthn (0.00s)
--- PASS: TestRouter_RoutePublicKhongTra401_BatDuocRoutePublicGanAuthn (0.00s)
--- PASS: TestRouter_Descendants_KhopRouteVaParam (0.00s)
    --- PASS: TestRouter_Descendants_KhopRouteVaParam//api/v1/categories//descendants (0.00s)
    --- PASS: TestRouter_Descendants_KhopRouteVaParam//api/v1/categories//descendants/ (0.00s)
    --- PASS: TestRouter_Descendants_KhopRouteVaParam//api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants// (0.00s)
    --- PASS: TestRouter_Descendants_KhopRouteVaParam//api/v1/categories/%FF/descendants (0.00s)
    --- PASS: TestRouter_Descendants_KhopRouteVaParam//api/v1/categories/%ff/descendants (0.00s)
    --- PASS: TestRouter_Descendants_KhopRouteVaParam//api/v1/categories/%C3%28/descendants (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.010s
````

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./internal/catalog/category/ -count=1 -run 'TestStore' -v 2>&1 | grep -E '^(--- |    --- |ok|FAIL)'`
Expected:
````
--- PASS: TestStore_BangRong_CayRong (0.46s)
--- PASS: TestStore_TenTiengViet_ThuTuTheoCollationPG (0.46s)
--- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID (0.43s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/thuong (0.00s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/HOA (0.00s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/ngoac-nhon (0.00s)
    --- PASS: TestStore_Breadcrumb_ChuoiBonTangVaDangID/hex32-lien (0.00s)
--- PASS: TestStore_Breadcrumb_404Va22P02 (0.50s)
--- PASS: TestStore_Descendants_ThuTuTheoPGVaDangID (0.45s)
    --- PASS: TestStore_Descendants_ThuTuTheoPGVaDangID/thuong (0.00s)
    --- PASS: TestStore_Descendants_ThuTuTheoPGVaDangID/HOA (0.00s)
    --- PASS: TestStore_Descendants_ThuTuTheoPGVaDangID/ngoac-nhon (0.00s)
    --- PASS: TestStore_Descendants_ThuTuTheoPGVaDangID/hex32-lien (0.00s)
--- PASS: TestStore_Descendants_RongVa22P02 (0.48s)
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	2.785s
````

- [ ] **Step 6: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add db/query/catalog/category.sql internal/catalog/internal/catalogdb/ internal/catalog/category/ cmd/api/router_test.go
git commit -F - <<'EOF'
feat(catalog): route GET /categories/{id}/descendants — hai query như Prisma, thứ tự theo Q1

- sqlc ListDescendantClosures: closure theo ancestor_id, depth > 0, ORDER BY
  depth ASC, không tie-break, không JOIN (KS1b C3); Q2 dùng lại
  ListCategoriesByIDs của breadcrumb.
- service.Descendants: Q1 rỗng ⇒ [] (không 404); thứ tự lấy từ Q1, không sort
  trong Go; descendant mất ở Q2 ⇒ {"depth":n} nhờ DTO Descendant nhúng
  *Category.
- handler descendants qua httpx.Fail, msg "Lấy descendants thành công";
  Mount sau tree, bọc guards.Public().
- publicRoutes thêm pattern kèm bằng chứng @Public() (category.controller.ts:
  27-33); TestRouter_Descendants_KhopRouteVaParam khoá backtrack "tree",
  param rỗng, "/" thừa và 400 decode.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected:
- `make lint` kết thúc bằng dòng `OK: không có time.Now() lạc chỗ`.
- `make test`: 27 package `ok`, 0 FAIL. Task này không thêm package.
- `make test-int`: 22 package `ok`, 0 FAIL, gồm 293 dòng `--- PASS` ở mức top-level (283 + 10 test mới) và 1 dòng `--- SKIP` là `TestAuthn_TokenNestJS_GoVerifyDuoc` (do `env -u RUN_CROSS_BACKEND`).
- `make sqlc-drift` exit 0 và không in dòng `drift:`.

#### Phần B — golden thật, rule shadow (commit 2)

- [ ] **Step 7: Test rule trên `routes.yaml` thật, thấy đỏ**

Trong `internal/proxy/routes_test.go`, thay:

````go
		t.Errorf("routes.yaml: Spec của rule images = %+v, muốn Unordered {data: [position createdAt]}, không volatile", got.Spec)
	}
}
````

bằng:

````go
		t.Errorf("routes.yaml: Spec của rule images = %+v, muốn Unordered {data: [position createdAt]}, không volatile", got.Spec)
	}
}

// Rule descendants trên routes.yaml THẬT (spec §11.A, §11.5): mode shadow,
// unordered data theo by [depth] — dãy depth phải bằng nhau theo vị trí, chỉ
// đoạn cùng depth mới so như multiset. Không va rule tree (khác số segment)
// hay breadcrumb (segment cuối khác). "tree" vào rule này như Nest coi
// "tree" là :id.
func TestRoutesYAML_CategoriesDescendantsShadow(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/categories/{id}/descendants", "019ea7e7-70d7-77b2-9815-aee09d13ccde"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/categories/" + uuid + "/descendants", rule},
		{"GET", "/api/v1/categories/" + uuid + "/descendants/", rule},
		{"HEAD", "/api/v1/categories/" + uuid + "/descendants", rule},
		{"GET", "/api/v1/categories/tree/descendants", rule},
		{"GET", "/api/v1/categories/abc/descendants", rule},
		{"GET", "/api/v1/categories/%FF/descendants", rule},
		// Segment rỗng không khớp rule nào, kể cả "*" (P7): Rule rỗng, mode nest.
		{"GET", "/api/v1/categories//descendants", ""},
		{"GET", "/api/v1/categories/" + uuid + "/descendants//", ""},
		{"GET", "/api/v1/Categories/" + uuid + "/Descendants", "*"},
		{"GET", "/api/v1/categories/" + uuid + "/descendants/x", "*"},
		{"GET", "/api/v1/categories/" + uuid + "/breadcrumb", "GET /api/v1/categories/{id}/breadcrumb"},
		{"GET", "/api/v1/categories/tree", "GET /api/v1/categories/tree"},
	} {
		got := tbl.Match(c.method, c.path)
		if got.Match != c.rule {
			t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule %q", c.method, c.path, got, c.rule)
		}
		if c.rule == rule && got.Mode != ModeShadow {
			t.Errorf("routes.yaml: Match(%s %s).Mode = %s, muốn %s", c.method, c.path, got.Mode, ModeShadow)
		}
	}

	got := tbl.Match("GET", "/api/v1/categories/"+uuid+"/descendants")
	if got.Spec == nil || !reflect.DeepEqual(got.Spec.Unordered, map[string][]string{"data": {"depth"}}) || len(got.Spec.Volatile) != 0 {
		t.Errorf("routes.yaml: Spec của rule descendants = %+v, muốn Unordered {data: [depth]}, không volatile", got.Spec)
	}
}
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML'`
Expected:
````
--- FAIL: TestRoutesYAML_CategoriesDescendantsShadow (0.00s)
    routes_test.go:575: routes.yaml: Match(GET /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/categories/{id}/descendants"
    routes_test.go:578: routes.yaml: Match(GET /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants).Mode = nest, muốn shadow
    routes_test.go:575: routes.yaml: Match(GET /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants/) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/categories/{id}/descendants"
    routes_test.go:578: routes.yaml: Match(GET /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants/).Mode = nest, muốn shadow
    routes_test.go:575: routes.yaml: Match(HEAD /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/categories/{id}/descendants"
    routes_test.go:578: routes.yaml: Match(HEAD /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants).Mode = nest, muốn shadow
    routes_test.go:575: routes.yaml: Match(GET /api/v1/categories/tree/descendants) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/categories/{id}/descendants"
    routes_test.go:578: routes.yaml: Match(GET /api/v1/categories/tree/descendants).Mode = nest, muốn shadow
    routes_test.go:575: routes.yaml: Match(GET /api/v1/categories/abc/descendants) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/categories/{id}/descendants"
    routes_test.go:578: routes.yaml: Match(GET /api/v1/categories/abc/descendants).Mode = nest, muốn shadow
    routes_test.go:575: routes.yaml: Match(GET /api/v1/categories/%FF/descendants) = {Match:* Method: Path: Mode:nest Spec:<nil>}, muốn rule "GET /api/v1/categories/{id}/descendants"
    routes_test.go:578: routes.yaml: Match(GET /api/v1/categories/%FF/descendants).Mode = nest, muốn shadow
    routes_test.go:584: routes.yaml: Spec của rule descendants = <nil>, muốn Unordered {data: [depth]}, không volatile
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.003s
FAIL
````

- [ ] **Step 8: Rule shadow và mục golden**

Rule đứng ngay sau rule images (theo thứ tự cắt) và trước `*`. Nó có 5 segment nên không va rule tree (4 segment). Nó cũng không va breadcrumb, vì segment cuối khác.

Trong `routes.yaml`, thay:

````yaml
      by: [position, createdAt]
````

bằng:

````yaml
      by: [position, createdAt]
# descendants: Q1 ORDER BY depth KHÔNG tie-break (giữ nguyên Prisma) ⇒ thứ tự
# các node cùng depth là quicksort của PG trên thứ tự vật lý của closure. Cùng
# SQL trên cùng DB thì Go ra y hệt Nest (KS1b C3); unordered là lưới an toàn
# khi closure bị ghi giữa lượt đọc của Nest và của Go. Dãy depth vẫn phải bằng
# nhau theo vị trí (spec §11.5, S21).
- match: "GET /api/v1/categories/{id}/descendants"
  mode: shadow
  unordered:
    - path: data
      by: [depth]
````

Cả 18 mục có id bắt đầu bằng `categories-descendants`, để `CHI_MUC` chụp đúng nhóm này; chưa mục cũ nào dùng tiền tố đó. Mọi mục dùng fixture nguyên bảng như breadcrumb. Path chứa `{…}` phải đặt trong nháy đơn.

Trong `test/golden/requests.yaml`, thay:

````yaml
    theo unordered by [position, createdAt] của routes.yaml.
````

bằng:

````yaml
    theo unordered by [position, createdAt] của routes.yaml.

- id: categories-descendants
  method: GET
  path: /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Root Điện tử: 3 node depth 1 rồi 5 node depth 2, mỗi phần tử 10 key như
    breadcrumb rồi "depth" cuối. Thứ tự trong cùng depth là quicksort của PG
    trên thứ tự vật lý của closure (KS1b C3) — fixture NGUYÊN BẢNG (pg_dump
    theo thứ tự vật lý) nên replay tái tạo đúng thứ tự đó.

- id: categories-descendants-head
  method: HEAD
  path: /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: Express chạy handler GET cho HEAD và bỏ thân; Go dùng middleware.GetHead.

- id: categories-descendants-gach-cuoi
  method: GET
  path: /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants/
  fixture: [catalog.categories, catalog.category_closures]
  note: Express strict:false nhận MỘT "/" cuối; Go dùng middleware.RoutePath.

- id: categories-descendants-uuid-hoa
  method: GET
  path: /api/v1/categories/019EA7E7-70D7-77B2-9815-AEE09D13CCDE/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    id đi dạng text rồi ::uuid phía server: PG uuid_in nhận chữ HOA, data in
    id chữ thường lấy từ DB. Không uuid.Parse ở Go (spec §11.A).

- id: categories-descendants-ngoac-nhon
  method: GET
  path: '/api/v1/categories/{019ea7e7-70d7-77b2-9815-aee09d13ccde}/descendants'
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    PG uuid_in nhận {…}. Chụp gửi "{" thô tới Nest; replay qua net/http gửi
    %7B…%7D (EscapedPath) — cùng id sau khi decode, như proxy chuyển tiếp.

- id: categories-descendants-pct30
  method: GET
  path: /api/v1/categories/%3019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    "%30" là "0": Express decode param đúng một lần ⇒ 200. Có RawPath nên chi
    trả param THÔ; thiếu DecodePathParams thì Go ra 500 (KS1b bản sửa C7).

- id: categories-descendants-giua
  method: GET
  path: /api/v1/categories/019ea7e7-716e-72ed-80cd-9e3ab35a97c1/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: Node giữa Điện thoại ⇒ 3 lá cùng depth 1 (tie).

- id: categories-descendants-root-thoi-trang
  method: GET
  path: /api/v1/categories/019ea7e7-7195-75cc-9bc3-60c3c52da896/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: Root Thời trang ⇒ tie ở cả depth 1 (3 node) lẫn depth 2 (2 node).

- id: categories-descendants-la
  method: GET
  path: /api/v1/categories/019ea7e7-7176-728b-b5a1-b1c3f825bf7a/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: Lá iPhone ⇒ Q1 rỗng ⇒ 200 với data [] (không 404 như breadcrumb).

- id: categories-descendants-khong-ton-tai
  method: GET
  path: /api/v1/categories/019ea7e7-0000-7000-8000-000000000000/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    uuid hợp lệ, không có closure ⇒ 200 data [] (getDescendants không kiểm
    category có tồn tại hay không; KS1b bản sửa C4).

- id: categories-descendants-id-rac
  method: GET
  path: /api/v1/categories/abc/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Không pipe, Prisma gửi nguyên chuỗi: PG từ chối (22P02) ⇒ 500 "Internal
    server error". trafficgen giữ id rác ở mức ~5% vì mỗi 500 Nest ghi stack.

- id: categories-descendants-tree
  method: GET
  path: /api/v1/categories/tree/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Nest coi "tree" là :id (khác số segment với @Get('tree')) ⇒ 500 do 22P02;
    chi backtrack từ static "tree" sang {id} nên Go cũng 500 (spec §11.A).

- id: categories-descendants-pct-ff
  method: GET
  path: /api/v1/categories/%FF/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Escape hợp lệ nhưng UTF-8 hỏng ⇒ 400 "Failed to decode param '%FF'" trước
    mọi guard, không có X-Correlation-ID (DecodeSegments, spec §11.4).

- id: categories-descendants-param-rong
  method: GET
  path: /api/v1/categories//descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Segment rỗng: path-to-regexp không cho :id rỗng ⇒ 404 "Cannot GET
    <originalUrl>". chi khớp {id}="" nên DecodePathParams trả 404 đó.

- id: categories-descendants-hai-gach-cuoi
  method: GET
  path: /api/v1/categories/019ea7e7-70d7-77b2-9815-aee09d13ccde/descendants//
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Hai "/" cuối: Express chỉ bỏ qua MỘT ⇒ 404 "Cannot GET <originalUrl>";
    RoutePath chỉ cắt một "/" nên Go cũng 404.

- id: categories-descendants-seed-goc-co-icon
  method: GET
  path: /api/v1/categories/5b1b0000-0000-7000-8000-000000000401/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Seed root có icon_url ⇒ 1 node là seed 402 is_active=false: getDescendants
    không lọc is_active ⇒ "isActive":false vẫn có mặt.

- id: categories-descendants-seed-da-tat
  method: GET
  path: /api/v1/categories/5b1b0000-0000-7000-8000-000000000402/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: Seed is_active=false, không có con ⇒ 200 data [].

- id: categories-descendants-seed-sau-4-tang
  method: GET
  path: /api/v1/categories/5b1b0000-0000-7000-8000-000000000403/descendants
  fixture: [catalog.categories, catalog.category_closures]
  note: >
    Seed root của nhánh sâu 4 tầng (403 → 404 → 405 → 406) ⇒ 3 node depth
    1, 2, 3 — depth 3 không có trên dữ liệu dev gốc.
````

Run: `go test -short ./internal/proxy/ -count=1 -run 'TestRoutesYAML' -v 2>&1 | grep -E '^(--- |ok|FAIL)'`
Expected:
````
--- PASS: TestRoutesYAML_ShopsMeVeNest (0.00s)
--- PASS: TestRoutesYAML_ShopsIDShadow (0.00s)
--- PASS: TestRoutesYAML_ProductImagesShadow (0.00s)
--- PASS: TestRoutesYAML_CategoriesDescendantsShadow (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.005s
````

Run: `go test -short ./cmd/api/ -count=1 -run 'TestGoldenFixture'`
Expected: 18 dòng `chưa có golden`, thứ tự thay đổi giữa các lần chạy; `<repo>` là thư mục cây.
````
--- FAIL: TestGoldenFixture_KhopRequestsYAMLVaFile (0.01s)
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-la" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-la": open <repo>/test/golden/responses/categories-descendants-la.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-uuid-hoa" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-uuid-hoa": open <repo>/test/golden/responses/categories-descendants-uuid-hoa.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-hai-gach-cuoi" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-hai-gach-cuoi": open <repo>/test/golden/responses/categories-descendants-hai-gach-cuoi.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-seed-goc-co-icon" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-seed-goc-co-icon": open <repo>/test/golden/responses/categories-descendants-seed-goc-co-icon.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-ngoac-nhon" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-ngoac-nhon": open <repo>/test/golden/responses/categories-descendants-ngoac-nhon.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-gach-cuoi" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-gach-cuoi": open <repo>/test/golden/responses/categories-descendants-gach-cuoi.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-pct30" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-pct30": open <repo>/test/golden/responses/categories-descendants-pct30.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-giua" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-giua": open <repo>/test/golden/responses/categories-descendants-giua.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-root-thoi-trang" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-root-thoi-trang": open <repo>/test/golden/responses/categories-descendants-root-thoi-trang.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-id-rac" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-id-rac": open <repo>/test/golden/responses/categories-descendants-id-rac.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-seed-da-tat" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-seed-da-tat": open <repo>/test/golden/responses/categories-descendants-seed-da-tat.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-khong-ton-tai" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-khong-ton-tai": open <repo>/test/golden/responses/categories-descendants-khong-ton-tai.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-param-rong" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-param-rong": open <repo>/test/golden/responses/categories-descendants-param-rong.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-head" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-head": open <repo>/test/golden/responses/categories-descendants-head.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-pct-ff" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-pct-ff": open <repo>/test/golden/responses/categories-descendants-pct-ff.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants": open <repo>/test/golden/responses/categories-descendants.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-tree" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-tree": open <repo>/test/golden/responses/categories-descendants-tree.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
    golden_fixture_test.go:100: requests.yaml khai "categories-descendants-seed-sau-4-tang" kèm fixture [catalog.categories catalog.category_closures] nhưng chưa có golden (đọc golden "categories-descendants-seed-sau-4-tang": open <repo>/test/golden/responses/categories-descendants-seed-sau-4-tang.json: no such file or directory (chạy ./scripts/capture-golden.sh?)) — chạy scripts/capture-golden.sh
--- FAIL: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.01s)
    golden_fixture_test.go:160: ../../routes.yaml: 5 rule shadow/go được đối chiếu với 58 golden kèm fixture
    golden_fixture_test.go:163: rule "GET /api/v1/categories/{id}/descendants" mode shadow: không golden kèm fixture nào có request khớp rule này (theo proxy.Table.Match) — thêm mục kèm fixture vào test/golden/requests.yaml rồi chụp bằng scripts/capture-golden.sh
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.023s
FAIL
````

- [ ] **Step 9: Chụp golden thật từ NestJS**

Điều kiện (chỉ đọc): Nest đang nghe ở `:8100`, và seed Task 11 đã có trên DB dev.

Run: `docker exec flashsale_postgres psql -U root -d flashsale -Atc "SELECT count(*) FROM catalog.categories WHERE id::text LIKE '5b1b%'" -c "SELECT count(*) FROM catalog.category_closures WHERE descendant_id::text LIKE '5b1b%'" && python3 -c "import http.client; c=http.client.HTTPConnection('localhost',8100,timeout=5); c.request('GET','/api/v1/health/live'); print(c.getresponse().status)"`
Expected: in ra `6`, `13`, rồi `200`. Nếu khác, **dừng lại và hỏi chủ dự án**; không tự khởi động gì.

Run: `CHI_MUC=categories-descendants NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh`
Expected:
````
fixture test/golden/fixtures/categories-descendants.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-head.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-gach-cuoi.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-uuid-hoa.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-ngoac-nhon.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-pct30.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-giua.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-root-thoi-trang.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-la.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-khong-ton-tai.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-id-rac.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-tree.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-pct-ff.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-param-rong.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-hai-gach-cuoi.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-seed-goc-co-icon.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-seed-da-tat.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
fixture test/golden/fixtures/categories-descendants-seed-sau-4-tang.sql (77 dòng INSERT: catalog.categories catalog.category_closures)
categories-descendants       -> 200
categories-descendants-head  -> 200
categories-descendants-gach-cuoi -> 200
categories-descendants-uuid-hoa -> 200
categories-descendants-ngoac-nhon -> 200
categories-descendants-pct30 -> 200
categories-descendants-giua  -> 200
categories-descendants-root-thoi-trang -> 200
categories-descendants-la    -> 200
categories-descendants-khong-ton-tai -> 200
categories-descendants-id-rac -> 500
categories-descendants-tree  -> 500
categories-descendants-pct-ff -> 400
categories-descendants-param-rong -> 404
categories-descendants-hai-gach-cuoi -> 404
categories-descendants-seed-goc-co-icon -> 200
categories-descendants-seed-da-tat -> 200
categories-descendants-seed-sau-4-tang -> 200

Đã chụp 18/18 request vào test/golden/responses/
````
Lệnh sinh 18 file `test/golden/responses/categories-descendants*.json` và 18 file `test/golden/fixtures/categories-descendants*.sql`. Mỗi fixture đúng từng byte như `test/golden/fixtures/categories-breadcrumb.sql` (`cmp` không in gì). Không sửa tay file nào. Lúc soạn plan, chạy lại lệnh này trên chính cây đã commit thì `git status --short` vẫn sạch: 36 file ra đúng từng byte.

- [ ] **Step 10: Replay trên router thật, thấy xanh**

Run: `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND go test ./cmd/api/ -count=1 -run 'TestGoldenFixture' -v 2>&1 | grep -E '^(--- |ok|FAIL)|--- .*categories-descendants'`
Expected:
````
--- PASS: TestGoldenFixture_KhopRequestsYAMLVaFile (0.02s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden (0.01s)
--- PASS: TestGoldenFixture_MoiRuleShadowGoCoGolden_BatDuocRuleThieu (0.00s)
--- PASS: TestGoldenFixture_ReplayRouterThat (63.70s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants (0.87s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-gach-cuoi (0.89s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-giua (0.91s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-hai-gach-cuoi (0.84s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-head (0.90s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-id-rac (0.89s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-khong-ton-tai (0.87s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-la (0.88s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-ngoac-nhon (0.89s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-param-rong (0.86s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-pct-ff (0.83s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-pct30 (0.90s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-root-thoi-trang (0.87s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-seed-da-tat (0.89s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-seed-goc-co-icon (0.87s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-seed-sau-4-tang (0.87s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-tree (0.92s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-descendants-uuid-hoa (0.89s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	63.748s
````
Cả 18 golden của descendants khớp ngay, không phải sửa Go. Nếu có golden lệch thì sửa Go, không sửa golden (Global Constraints).

- [ ] **Step 11: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add routes.yaml internal/proxy/routes_test.go test/golden/requests.yaml \
  test/golden/responses/categories-descendants*.json test/golden/fixtures/categories-descendants*.sql
git commit -F - <<'EOF'
test(golden): chụp golden categories/{id}/descendants từ NestJS, rule shadow unordered by depth

- 18 mục categories-descendants* trong requests.yaml, fixture NGUYÊN BẢNG
  [catalog.categories, catalog.category_closures] (pg_dump giữ thứ tự vật lý
  nên replay tái tạo đúng thứ tự tie của PG): root/giữa/lá, HEAD, "/" cuối,
  UUID HOA, {uuid}, %30…, uuid không có closure ([]), abc và tree (500),
  %FF (400), param rỗng và "//" cuối (404), seed 401/402/403.
- Chụp thật từ Nest :8100 bằng CHI_MUC=categories-descendants; replay trên
  router thật xanh ngay, không sửa Go.
- routes.yaml: GET /api/v1/categories/{id}/descendants → shadow, unordered
  data by [depth], đứng sau rule images và trước "*";
  TestRoutesYAML_CategoriesDescendantsShadow khoá rule, spec và các path
  không được khớp.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
make sqlc-drift
````
Expected:
- `make test`: 27 package `ok`, 0 FAIL.
- `make test-int`: 22 package `ok`, 0 FAIL, gồm 294 dòng `--- PASS` ở mức top-level và 1 dòng `--- SKIP` như Step 6.
- `make sqlc-drift` exit 0, và `git status --short` sạch.

---

### Task 17: Sổ sai khác và phiên shadow cho 4 route

Task cuối của 1b.1 gồm hai việc:
- Cập nhật `docs/intentional-diffs.md` theo những điều KS1b và lát này vừa chứng minh:
  - **ID-002 sai sự thật.** Nest decode **mọi** segment dưới `/api/v1` ngay ở middleware toàn cục. Go nay khớp Nest ở mọi ca escape đúng cú pháp; chỉ còn lệch ở escape sai cú pháp như `%zz`.
  - **ID-010 mới:** byte non-ASCII thô khi gọi thẳng Go, bỏ qua proxy.
- Chạy **phiên shadow** lấy bằng chứng DoD §11.A cho 4 route. Cả bốn đang ở mode `shadow` từ Task 13–16.

**Files:**
- Modify: `docs/intentional-diffs.md` (thay dòng ID-002, thêm ID-010 sau ID-009)

**Interfaces:**
- Consumes:
  - `scripts/trafficgen-data.sh > <file>` (Task 12);
  - `go run ./test/shadow/trafficgen -proxy … -data <file> -route <kịch bản> -n … -rps … -ips …` (Task 12). Tên kịch bản là `categories-breadcrumb`, `shops-id`, `products-images`, `categories-descendants`;
  - `go run ./test/shadow/report -since <RFC3339> -require "<rule>" … -min 200 -min-2xx 150 -mau-volatile 10` (Task 5). Exit 0 = đạt, 1 = chưa đạt, 2 = dùng sai;
  - `routes.yaml` có 4 rule mode `shadow` (Task 13–16).
- Produces: bảng report dán vào PR 1b.1.

- [ ] **Step 1: Cập nhật `docs/intentional-diffs.md` bằng script có kiểm khớp**

```bash
python3 - <<'PY'
from pathlib import Path
p = Path('docs/intentional-diffs.md')
dong = p.read_text(encoding='utf-8').split('\n')
id002 = [i for i, l in enumerate(dong) if l.startswith('| ID-002 |')]
id009 = [i for i, l in enumerate(dong) if l.startswith('| ID-009 |')]
if len(id002) != 1 or len(id009) != 1 or any(l.startswith('| ID-010 |') for l in dong):
    raise SystemExit(f"bảng không đúng trạng thái mong đợi: ID-002×{len(id002)}, ID-009×{len(id009)}, hoặc ID-010 đã có")
dong[id002[0]] = ("| ID-002 | path dưới `/api/v1` có escape **sai cú pháp** (`%zz`, `%E0%A4%A`, `50%`) "
    "| 400 `Failed to decode param '<segment thô>'` (envelope JSON), trước mọi guard, vì middleware toàn cục "
    "`forRoutes('*')` decode từng segment dưới `/api/v1`, kể cả khi không khớp route nào (KS1b, mảng nền Go, bản sửa C1) "
    "| net/http từ chối ngay lúc parse request: 400 `text/plain` `400 Bad Request`, ở **mọi mode** của proxy "
    "| request không tới được proxy hay Go. Escape **đúng cú pháp** nhưng ra UTF-8 hỏng (`%FF`, `%C0%80`, `%ED%A0%80`) "
    "thì Go **khớp** Nest: `middleware.DecodeSegments` trả đúng envelope, trước guard, không `X-Correlation-ID` (golden lát 1b.1) "
    "| có yêu cầu giữ envelope cho ca này |")
dong.insert(id009[0] + 1, "| ID-010 | gọi **thẳng** Go, bỏ qua proxy, với byte non-ASCII thô trong request-line (ví dụ `é` không escape) "
    "| 400 thân rỗng | Go escape lại (`EscapedPath`), rồi xử lý như `%C3%A9` "
    "| chỉ xảy ra khi bỏ qua proxy: proxy luôn chuyển tiếp request-line ở dạng `EscapedPath()`, nên Nest và Go phía sau nhận cùng một chuỗi (KS1b, mảng nền Go §1.3; test `TestProxy_UpstreamNhanEscapedPath`) "
    "| trước khi tắt proxy/Nest |")
p.write_text('\n'.join(dong), encoding='utf-8')
print("ID-002 đã thay, ID-010 đã thêm")
PY
grep -c '^| ID-0' docs/intentional-diffs.md
```

Expected: `ID-002 đã thay, ID-010 đã thêm`, rồi `10`.

- [ ] **Step 2: Cổng và commit**

```bash
go build ./... && make lint && make test
git add docs/intentional-diffs.md
git commit -m "docs(sp1): ID-002 theo decode segment toàn cục của Nest, thêm ID-010" \
  -m "ID-002: Nest decode mọi segment dưới /api/v1 ở middleware forRoutes('*') (KS1b, bản sửa C1); Go khớp mọi escape đúng cú pháp (DecodeSegments), chỉ còn lệch ở escape sai cú pháp do net/http chặn. ID-010: byte non-ASCII thô khi gọi thẳng Go, bỏ qua proxy." \
  -m "Co-Authored-By: <model thật của bạn> <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc"
```

Expected: cổng xanh, có 1 commit.

- [ ] **Step 3: Phiên shadow (CẦN NESTJS ĐANG CHẠY Ở `:8100`)**

Agent **không** tự khởi động NestJS. Nếu `:8100` không nghe thì dừng lại và hỏi chủ dự án.

```bash
ss -ltn | grep -E ':8100\b' && echo "Nest đang chạy"
```

Chạy Go api và shadowproxy dưới dạng tiến trình nền. Nếu thực thi bằng agent thì dùng chế độ nền của công cụ, **không** dùng `&`; dừng hai tiến trình sau khi xong.

```bash
# 1) Go api — :8180
set -a && . ./.env && set +a && go run ./cmd/api

# 2) shadowproxy — :8000, cùng bí mật với api
set -a && . ./.env && set +a && ROUTES_FILE=routes.yaml NEST_UPSTREAM=http://localhost:8100 GO_UPSTREAM=http://localhost:8180 PROXY_PORT=8000 go run ./cmd/shadowproxy
```

Sau đó xuất dữ liệu id, chạy traffic tuần tự cho 4 kịch bản (khoảng 150 giây mỗi kịch bản), rồi chạy report:

```bash
./scripts/trafficgen-data.sh > .superpowers/sdd/trafficgen-1b1.json
MOC=$(date -u +%Y-%m-%dT%H:%M:%SZ); echo "$MOC"
for kb in categories-breadcrumb shops-id products-images categories-descendants; do
  go run ./test/shadow/trafficgen -proxy http://localhost:8000 -data .superpowers/sdd/trafficgen-1b1.json -route "$kb" -n 300 -rps 2 -ips 20 || echo "trafficgen $kb exit=$?"
done
go run ./test/shadow/report -since "$MOC" \
  -require "GET /api/v1/categories/{id}/breadcrumb" \
  -require "GET /api/v1/shops/{id}" \
  -require "GET /api/v1/products/{productId}/images" \
  -require "GET /api/v1/categories/{id}/descendants" \
  -min 200 -min-2xx 150 -mau-volatile 10 > .superpowers/sdd/shadow-report-1b1.md
echo "report exit=$?"; cat .superpowers/sdd/shadow-report-1b1.md
```

Expected:
- Mỗi lượt trafficgen in `0 lỗi transport`.
- `report exit=0`.
- Mỗi rule trong 4 rule có `match ≥ 200`, `diff = 0`, `go_error = 0`, `match_2xx ≥ 150`.
- Có vài `skip_*` là bình thường (ví dụ 429), vì chúng không được tính vào ngưỡng.
- Report có các dòng Nest 4xx và 5xx, do trafficgen cố ý gửi id rác, `%FF`, và id seed đã xoá hoặc `status≠1`. Các cặp đó vẫn là `match`, vì Go trả cùng lỗi với Nest.

Nếu có `diff` hay `go_error`:
1. Đọc `test/shadow/results.jsonl`, lọc `outcome` khác `match`.
2. Tìm dòng log tương ứng ở hai phía theo `correlationId`.
3. **Sửa Go** (không sửa golden, không thêm vào ignore list), thêm test đỏ cho ca đó, commit.
4. Chạy lại từ bước xuất dữ liệu với một mốc `MOC` mới.

`.superpowers/sdd/` có `.gitignore` riêng nên báo cáo không bị commit. Nội dung `shadow-report-1b1.md` được dán vào PR 1b.1.

- [ ] **Step 4: Không commit gì ở phiên shadow**

`routes.yaml` giữ 4 route ở mode `shadow`. Việc cắt từng route sang `go` là **PR riêng một dòng cho mỗi route**, theo thứ tự breadcrumb → `shops/{id}` → images → descendants, và mỗi PR thêm một dòng vào `docs/cutover-log.md` (spec §10.4, §11.0).

---

## Kiểm chứng plan

Plan được soạn theo cách của lát 1a: code chạy xanh trước, rồi mới chép vào plan.

| Nhóm | Task | Nhánh thực nghiệm | Commit |
|---|---|---|---|
| Proxy/differ | 1–6 | `worktree-wf_52d36a9a-693-1` | `584e8e0` `566759b` `399c768` `be510b8` `48c74ae` `16f9f01` |
| Router Go | 7–9 | `worktree-wf_52d36a9a-693-2` | `2bf1d7c` `2c98de4` `05dc8b2` |
| Golden/trafficgen | 10, 12 | `worktree-wf_52d36a9a-693-3` | `fdd28bf` `4deb0a9` |
| Seed | 11 | `worktree-wf_52d36a9a-693-4` | `336ca06` (seed đã nạp vào DB dev) |
| Gộp + 4 route | 13–16 | `sp1b1-exp` (worktree `.claude/worktrees/sp1b1-exp`) | gộp P, R, G, S không xung đột; rồi `c86222e` `d696156` `14ec47e` `f5c1501` `e4fabf5` `5e9b63c` `3973a58` `27d5055` |

Kết quả trên cây gộp:
- `go build ./...`, `make lint`: xanh.
- `make test`: 27 package ok.
- `env -u RUN_CROSS_BACKEND make test-int`: 726 PASS, 1 SKIP (test xuyên backend). `TestGoldenFixture_ReplayRouterThat` chạy 76 golden (6 tree + 70 golden mới của 4 route), tất cả khớp.
- `make sqlc-drift`: exit 0.

Mỗi nhóm kiểm bằng máy rằng các khối Thay/Bằng của mình, áp tuần tự lên trạng thái trước task, ra đúng từng byte file đã commit. Test mới đều đã thử đột biến để chắc chúng đỏ đúng chỗ. Golden của 4 route được chụp thật từ NestJS `:8100` sau khi seed.

## Sau khi xong

1. PR lát 1b.1 (nhánh `sp1b1` → `master`), body gồm bảng report phiên shadow (Task 17).
2. Sau khi merge: bốn PR một dòng cắt từng route sang `go`, theo thứ tự breadcrumb → `shops/{id}` → images → descendants. Mỗi PR thêm một dòng vào `docs/cutover-log.md`.
3. Lát 1b.2 (detail): plan riêng theo spec §11.B.
