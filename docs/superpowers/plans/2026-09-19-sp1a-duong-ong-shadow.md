# SP1 lát 1a: đường ống shadow + `GET /categories/tree`, Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Dựng đường ống shadow an toàn gồm ba phần: dấu mirror có bí mật, proxy trong suốt với XFF, và differ đếm được "≥200 cặp, 0 diff". Trên đường ống đó, đưa route đầu tiên `GET /api/v1/categories/tree` của Go lên mode `shadow`, kèm đủ bằng chứng để cắt route.

**Architecture:**
- Proxy (`internal/proxy`) đổi sang `Rewrite`: giữ nguyên XFF, Host và query. Proxy đánh dấu bản mirror bằng `X-Shadow-Mirror: <bí mật>`, dùng chung correlation id, và gỡ header điều kiện khi shadow.
- Go có middleware `mirror` đặt cờ vào context. Rate limit (`platform/ratelimit`, port nguyên từ NestJS) bỏ qua bản mirror.
- Route dùng chồng guard `platform/guard` theo ADR-001.
- Route tree nằm trong module `internal/catalog/category` (bố cục L2+, sqlc `catalogdb`).
- Trước handler đầu tiên phải có các luật kiến trúc mới của ADR-004 §8.
- Bằng chứng gồm ba nguồn:
  - golden chụp từ NestJS cùng fixture DB, replay trong CI;
  - `test/shadow/trafficgen` sinh traffic;
  - `test/shadow/report` đếm kết quả.

**Tech Stack:** Go 1.25.0, chi v5.3.2 (`middleware.StripSlashes`, `middleware.GetHead`), pgx v5.11.0, go-redis v9.22.0, sqlc v1.31.1, `go/types` (stdlib), Node 24 (chỉ cho probe), Postgres 16 + Redis 7 dev đang chạy.

**Spec:** `docs/superpowers/specs/2026-09-19-sp1-read-path-design.md`, các mục §4–§10 thuộc lát 1a; quyết định S1–S15 ở §2. Bằng chứng NestJS nằm ở `docs/superpowers/research/2026-09-18-sp1-khao-sat.md` (mã `KS-R<n>`). Code trong plan này đã chạy xanh trên các cây thí nghiệm, rồi được gộp lại và chạy xanh trên một cây chung; xem "Kiểm chứng plan" ở cuối.

## Global Constraints

- **Phiên bản:** Go `1.25.0`, chi `v5.3.2`, pgx `v5.11.0`, go-redis `v9.22.0`, sqlc **`v1.31.1`**. **Không thêm dependency mới** vào `go.mod`.
- **Hợp đồng HTTP với NestJS/frontend đóng băng.** Golden (`test/golden/responses/`) là nguồn chân lý.
  - Go lệch golden thì **sửa Go**. **Không bao giờ** sửa golden hay thêm vào ignore list (`docs/ignore-list.md`) cho khớp.
  - Sai khác có chủ đích phải đăng ký trong `docs/intentional-diffs.md`.
- **Dấu mirror** (spec §4.2):
  - Header là `X-Shadow-Mirror`.
  - Bí mật lấy từ `SHADOW_MIRROR_SECRET`, **bắt buộc**, ≥ **32** byte, ở cả `cmd/api` lẫn `cmd/shadowproxy`.
  - So sánh bằng `subtle.ConstantTimeCompare`, và luôn xoá header sau khi đọc.
  - Không bao giờ log giá trị header.
- Chỉ các package sau được import `internal/platform/mirror`: `internal/platform/middleware`, `internal/platform/obs`, `internal/platform/ratelimit`, `cmd/api` (spec §4.3).
- **IP khách** = phần tử **phải nhất** của `X-Forwarded-For`. Cấm `middleware.RealIP` của chi.
- Trong `internal/` và `cmd/`, chỉ `internal/platform/clock` được gọi `time.Now()`. Đây là phạm vi quét của `scripts/lint-no-time-now.sh`, chạy trong `make lint`. Công cụ dưới `test/shadow/` nằm ngoài phạm vi quét.
- **Bố cục L2+** (ADR-004 §4, §5), do `test/arch` ép:
  - `handler*.go` chỉ làm việc HTTP;
  - wiring nằm ở `cmd/api/wire*.go`;
  - `Mount` dùng đường dẫn đầy đủ;
  - sqlc của context nằm ở `internal/<ctx>/internal/<ctx>db`.
- **Integration test dùng Postgres và Redis thật, không mock.**
  - `t.Skip` khi `-short`, `t.Fatal` khi thiếu env.
  - Key hoặc DB có hậu tố ngẫu nhiên; tự dọn bằng `t.Cleanup`.
- Comment, tên test (`TestChuDe_MoTa`) và commit message viết **tiếng Việt**.
- **Môi trường:**
  - `curl`/`wget` bị chặn: dùng Go hoặc `node -e 'fetch(…)'`.
  - `rm -rf` bị chặn: dùng `rm -f <file>` hoặc `git rm`.
  - Không `git stash`.
  - **Không khởi động hay dừng container.**
  - **Không sửa repo NestJS** (`/home/ddevtk/code/flash-sale`), chỉ đọc.
- **Biến env cho integration test:**
  `set -a && . ./.env && set +a`. `.env` là file gitignore; từ Task 1 nó phải có `SHADOW_MIRROR_SECRET`.
  `.env` đặt `RUN_CROSS_BACKEND=1`, nên khi NestJS **không** chạy phải dùng `env -u RUN_CROSS_BACKEND make test-int`. Nếu không, `TestAuthn_TokenNestJS_GoVerifyDuoc` đỏ, và đỏ đó không do task gây ra.
- Mọi task kết thúc bằng `go build ./... && make lint && make test` xanh. Task có integration test chạy thêm `make test-int`.
- Commit message kết thúc bằng hai dòng trailer:
  `Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>` và `Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc`.
- Làm trên nhánh **`sp1a`**, tạo từ `sp1-spec` (đã có commit spec `3def210`) bằng `git switch -c sp1a sp1-spec`, trong checkout `/home/ddevtk/code/flash-sale-golang`. PR của lát 1a gồm cả commit spec.

## Cách đọc plan

- Thực thi **tuần tự Task 1 → 19**. Mỗi task tự đủ: đọc một task, làm đúng các bước, chạy cổng, commit.
- **Khối "Thay … bằng …" / "Trong `<file>`, thay: … bằng: …"** được sinh bằng máy từ commit đã chạy xanh, rồi kiểm lại bằng máy: áp theo đúng thứ tự in, mỗi khối "Thay" khớp **đúng một lần** trong file tại thời điểm áp, và áp hết thì ra đúng từng byte file đã commit.
  - Áp bằng thay chuỗi chính xác (tool Edit), không gõ lại.
  - Không đổi thứ tự các khối trong cùng một file.
  - Khối "bằng" giữ nguyên khối "Thay" rồi thêm dòng là một lần **chèn**: khối "Thay" chỉ là ngữ cảnh neo.
  - Khối "Thay" không khớp đúng một lần nghĩa là plan và code đã lệch nhau. **Dừng lại và báo**, không đoán.
- **"Thay toàn bộ nội dung `<file>` bằng"**: ghi đè cả file.
- **Output kỳ vọng** là output thật của lần chạy thử; thời gian, đường dẫn thư mục tạm và SHA sẽ khác.
- **Bước cần NestJS đang chạy**: Task 17 Phần B (chụp golden thật của tree) và Task 19 Step 6 (phiên shadow). Agent không tự khởi động NestJS hay container. Nếu `:8100` chưa nghe thì dừng và hỏi chủ dự án; **không** lặng lẽ bỏ qua.
- Cổng đỏ vì code của một task trước: sửa code đó cho đúng luật. **Không** nới luật `test/arch`, không sửa golden, không thêm vào ignore list.

## Ghi chú xuyên suốt

Các điểm dưới đây đã được thực nghiệm khi soạn plan. Spec đã được sửa theo (commit `d9f1fc0` và commit chứa plan này):
- **Proxy dùng ba reverse proxy**: `nest`, `go`, `mirror`. Chỉ `mirror` gắn dấu, nên traffic thật ở mode go không bao giờ mang dấu (Task 6–7).
- **Luật 5 có kiểu dùng importer `"gc"`** trên export data của `go list -deps -export`. Importer `"source"` mất 2 phút 59 giây cho riêng `internal/health` (Task 11).
- **Override timestamp nullable phải viết dạng object** `{import: "time", type: "Time", pointer: true}`. Dạng chuỗi `"*time.Time"` sinh ra `**time.Time` với sqlc v1.31.1 (Task 13).
- **`cmd/api` không import được `internal/catalog/internal/catalogdb`**, nên `category.New` tự gọi `catalogdb.New(d.DB)` (Task 16).
- **Chu trình cha–con trong cây category: Nest trả 200** và các node trong chu trình biến mất, không phải 500 như spec đoán ban đầu. Probe chạy `getTree()` thật (Task 16).
- **Collation khác môi trường**: Postgres dev (Alpine/musl) xếp `en_US.utf8` theo byte, CI (Debian/glibc) thì không. Test thứ tự so với thứ tự do PG trả về (Task 16).
- **RateLimitGuard của Nest áp cả `/health/*` và `/metrics`**, vì `@Public()` chỉ bỏ JWT. Go bọc chúng bằng `guard.Public()` (Task 16).
- **Probe health** (Task 14): DB hoặc Redis sập thì 500 `Internal server error`; RabbitMQ sập, ES sập hoặc đang shutdown thì 503.
- **Allowlist cờ mirror xét cả file `_test.go`**: test "mirror không tạo key" nằm trong `internal/platform/ratelimit/`, không nằm ở `test/integration/`.
- **Rate limit 100 request/60 giây cho mỗi cặp (IP, path)** áp cho cả Nest lẫn Go. Trafficgen giữ nhịp dưới ngưỡng; cặp nào có 429 thì ra `skip_429` và không được tính.

## Bản đồ file theo task

| Task | File chính |
|---|---|
| 1 | `internal/platform/config/{config,config_test}.go`, `.env.example`, `.github/workflows/ci.yml`, `.env` (local, không commit) |
| 2 | `internal/platform/mirror/{mirror,mirror_test}.go`, `internal/platform/middleware/{chain,accesslog}{,_test}.go`, `internal/platform/obs/{obs,obs_test}.go` |
| 3 | `internal/platform/httpx/{clientip,clientip_test}.go`, `internal/platform/ratelimit/{ratelimit,ratelimit_test,ratelimit_integration_test}.go` |
| 4 | `internal/platform/guard/{guard,guard_test,guard_integration_test}.go` |
| 5 | `cmd/api/{wire,router_test}.go`, `internal/health/module.go` |
| 6 | `internal/proxy/proxy.go`, `internal/proxy/proxy_rewrite_test.go` |
| 7 | `internal/proxy/{proxy,proxy_test,proxy_rewrite_test,proxy_mirror_test}.go`, `cmd/shadowproxy/{main,main_test}.go` |
| 8 | `internal/proxy/{routes,routes_test,proxy,differ,differ_test,proxy_match_test}.go` |
| 9 | `internal/proxy/{differ,differ_test,proxy,proxy_ketqua_test}.go`, `cmd/shadowproxy/main.go` |
| 10 | `test/shadow/report/{main,report,report_test}.go` |
| 11 | `test/arch/{rules,rules_unit,deps,policy}_test.go` |
| 12 | `test/arch/{ownership,policy}_test.go`, `db/ownership.yaml` (comment) |
| 13 | `sqlc.yaml`, `test/arch/codegen_test.go` |
| 14 | `scripts/probe/p-health-down.mjs`, `test/golden/responses/health-ready-*-down.json` và `health-ready-shutting-down.json`, `internal/health/{checks,handler}{,_test}.go`, `cmd/api/health_golden_test.go`, `test/contract/golden_replay_test.go` |
| 15 | `sqlc.yaml`, `db/query/catalog/category.sql`, `internal/catalog/internal/catalogdb/*` (sinh), `internal/catalog/internal/catalogdb/kieu_test.go` |
| 16 | `internal/catalog/category/{module,handler,service,dto}.go` và test, `internal/catalog/category/testdata/nest-gettree.json`, `scripts/probe/p-category-tree.mjs`, `test/testdb/testdb.go`, `cmd/api/{wire,wire_catalog,router_test,ratelimit_integration_test}.go`, `routes.yaml`, `.github/workflows/ci.yml`, `scripts/schema-snapshot.sh`, `test/integration/schema_snapshot_test.go` |
| 17 | `test/golden/{golden.go,requests.yaml}`, `scripts/{capture-golden,dump-fixture}.sh`, `cmd/api/golden_fixture_test.go`, `test/contract/golden_replay_test.go`, `Makefile`, `.github/workflows/ci.yml`; Phần B: `test/golden/{responses,fixtures}/categories-tree-*` |
| 18 | `test/shadow/trafficgen/*` |
| 19 | `docs/intentional-diffs.md`, `docs/cutover-log.md`, `docs/adr/004-bo-cuc-thu-muc.md` |

---

### Task 1: Config — `SHADOW_MIRROR_SECRET`, `RATE_LIMIT_MAX`, `RATE_LIMIT_WINDOW_MS`

Spec §4.2 ý 4 và §7.6: `cmd/api` không boot khi thiếu bí mật mirror hoặc khi bí mật ngắn hơn 32 byte, giống `JWT_SECRET`. Hai biến rate limit cùng tên và cùng mặc định với NestJS (`config/env.validation.ts:39-40`). Task 2 (mirror) và Task 5 (`guards()`) đọc ba field này.

**Files:**
- Modify: `internal/platform/config/config.go` (struct `Config`, hằng `MinShadowMirrorSecretLen`, `loadFrom`)
- Modify: `internal/platform/config/config_test.go` (thay toàn bộ nội dung)
- Modify: `.env.example` (sau dòng `ELASTICSEARCH_NODE`)
- Modify: `.github/workflows/ci.yml` (job `integration`, `env` của bước `make test-int`)
- Local, không commit: `.env` ở gốc checkout
- Test: `internal/platform/config/config_test.go`

**Interfaces:**
- Consumes: không.
- Produces:
  ````go
  // package config
  type Config struct {
  	// ... các field SP0 giữ nguyên ...
  	ShadowMirrorSecret string // SHADOW_MIRROR_SECRET — bắt buộc, len >= MinShadowMirrorSecretLen
  	RateLimitMax       int    // RATE_LIMIT_MAX — mặc định 100
  	RateLimitWindowMS  int    // RATE_LIMIT_WINDOW_MS — mặc định 60000
  }
  const MinShadowMirrorSecretLen = 32
  ````
  `config.Load()` trả lỗi `thiếu biến môi trường bắt buộc: SHADOW_MIRROR_SECRET` khi thiếu biến, và `thiếu biến môi trường bắt buộc: SHADOW_MIRROR_SECRET (ngắn hơn 32 byte)` khi ngắn. Lỗi không bao giờ chứa giá trị bí mật.

- [ ] **Step 1: Viết test đỏ**

Thay **toàn bộ** nội dung `internal/platform/config/config_test.go` bằng:

````go
package config

import (
	"strings"
	"testing"
)

// secretHopLe dài đúng 64 byte (như `openssl rand -hex 32`), không phải bí mật thật.
const secretHopLe = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// envDayDu trả bộ env tối thiểu để loadFrom thành công. Mỗi lần gọi trả một
// map MỚI, test tự sửa map của mình mà không ảnh hưởng test khác.
func envDayDu() map[string]string {
	return map[string]string{
		"NODE_ENV": "development", "PORT": "8180",
		"FRONTEND_URL": "http://localhost:3000",
		"DATABASE_URL": "postgresql://root:password@localhost:6432/flashsale",
		"DIRECT_URL":   "postgresql://root:password@localhost:5432/flashsale",
		"JWT_SECRET":   "s", "JWT_REFRESH_SECRET": "r",
		"REDIS_HOST": "localhost", "REDIS_PORT": "6379",
		"RABBITMQ_HOST": "localhost", "RABBITMQ_PORT": "5672",
		"RABBITMQ_USER": "admin", "RABBITMQ_PASS": "password",
		"ELASTICSEARCH_NODE":   "http://localhost:9200",
		"SHADOW_MIRROR_SECRET": secretHopLe,
	}
}

func TestLoad_ThieuBienBatBuoc_TraLoi(t *testing.T) {
	env := map[string]string{"PORT": "8180"} // thiếu DATABASE_URL, JWT_SECRET...
	_, err := loadFrom(env)
	if err == nil {
		t.Fatal("mong đợi lỗi khi thiếu biến bắt buộc, nhận nil")
	}
	for _, want := range []string{"DATABASE_URL", "JWT_SECRET", "SHADOW_MIRROR_SECRET"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("thông báo lỗi phải nêu tên biến thiếu %q; nhận: %v", want, err)
		}
	}
}

func TestLoad_DayDu_ThanhCong(t *testing.T) {
	cfg, err := loadFrom(envDayDu())
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.Port != 8180 {
		t.Errorf("Port = %d, muốn 8180", cfg.Port)
	}
	if cfg.RedisDB != 0 {
		t.Errorf("RedisDB mặc định = %d, muốn 0 (dùng chung DB với NestJS)", cfg.RedisDB)
	}
	if cfg.ShadowMirrorSecret != secretHopLe {
		t.Errorf("ShadowMirrorSecret = %q, muốn giá trị trong env", cfg.ShadowMirrorSecret)
	}
	// Mặc định khớp NestJS: config/env.validation.ts:39-40.
	if cfg.RateLimitMax != 100 {
		t.Errorf("RateLimitMax mặc định = %d, muốn 100", cfg.RateLimitMax)
	}
	if cfg.RateLimitWindowMS != 60000 {
		t.Errorf("RateLimitWindowMS mặc định = %d, muốn 60000", cfg.RateLimitWindowMS)
	}
}

// Spec SP1 §4.2 ý 4: thiếu SHADOW_MIRROR_SECRET thì KHÔNG boot, giống JWT_SECRET.
// Không có chế độ "env rỗng thì tắt mirror": Go thiếu bí mật mà proxy vẫn
// mirror thì Go âm thầm ZADD gấp đôi.
func TestLoad_ThieuShadowMirrorSecret_TraLoi(t *testing.T) {
	env := envDayDu()
	delete(env, "SHADOW_MIRROR_SECRET")
	_, err := loadFrom(env)
	if err == nil {
		t.Fatal("thiếu SHADOW_MIRROR_SECRET phải trả lỗi, nhận nil")
	}
	if !strings.Contains(err.Error(), "SHADOW_MIRROR_SECRET") {
		t.Errorf("lỗi phải nêu SHADOW_MIRROR_SECRET; nhận: %v", err)
	}
}

// Ngắn hơn MinShadowMirrorSecretLen byte cũng không boot. Thông báo lỗi nêu
// tên biến và độ dài tối thiểu, KHÔNG in giá trị (spec §4.2 ý 6: không tầng
// nào được log giá trị này).
func TestLoad_ShadowMirrorSecretNgan_TraLoi(t *testing.T) {
	ngan := strings.Repeat("x", MinShadowMirrorSecretLen-1)
	env := envDayDu()
	env["SHADOW_MIRROR_SECRET"] = ngan
	_, err := loadFrom(env)
	if err == nil {
		t.Fatalf("SHADOW_MIRROR_SECRET dài %d byte phải trả lỗi, nhận nil", len(ngan))
	}
	for _, want := range []string{"SHADOW_MIRROR_SECRET", "32 byte"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("lỗi phải chứa %q; nhận: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), ngan) {
		t.Errorf("lỗi KHÔNG được chứa giá trị bí mật; nhận: %v", err)
	}
}

// Biên: đúng MinShadowMirrorSecretLen byte là hợp lệ.
func TestLoad_ShadowMirrorSecretDung32Byte_ThanhCong(t *testing.T) {
	env := envDayDu()
	env["SHADOW_MIRROR_SECRET"] = strings.Repeat("x", MinShadowMirrorSecretLen)
	if _, err := loadFrom(env); err != nil {
		t.Fatalf("bí mật đúng %d byte phải hợp lệ, nhận lỗi: %v", MinShadowMirrorSecretLen, err)
	}
	if MinShadowMirrorSecretLen != 32 {
		t.Errorf("MinShadowMirrorSecretLen = %d, spec §4.2 ý 4 chốt 32", MinShadowMirrorSecretLen)
	}
}

// RATE_LIMIT_MAX và RATE_LIMIT_WINDOW_MS cùng tên env với NestJS
// (config/env.validation.ts:39-40), có thì đọc, không phải số thì lỗi.
func TestLoad_RateLimitTuEnv(t *testing.T) {
	env := envDayDu()
	env["RATE_LIMIT_MAX"] = "5"
	env["RATE_LIMIT_WINDOW_MS"] = "1500"
	cfg, err := loadFrom(env)
	if err != nil {
		t.Fatalf("không mong đợi lỗi: %v", err)
	}
	if cfg.RateLimitMax != 5 || cfg.RateLimitWindowMS != 1500 {
		t.Errorf("RateLimitMax/WindowMS = %d/%d, muốn 5/1500", cfg.RateLimitMax, cfg.RateLimitWindowMS)
	}

	env["RATE_LIMIT_MAX"] = "abc"
	if _, err := loadFrom(env); err == nil || !strings.Contains(err.Error(), "RATE_LIMIT_MAX (không phải số)") {
		t.Errorf("RATE_LIMIT_MAX=abc phải lỗi \"RATE_LIMIT_MAX (không phải số)\"; nhận: %v", err)
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/config/`
Expected: FAIL (build failed) vì `Config` chưa có field mới:
````
internal/platform/config/config_test.go:52:9: cfg.ShadowMirrorSecret undefined (type *Config has no field or method ShadowMirrorSecret)
internal/platform/config/config_test.go:53:72: cfg.ShadowMirrorSecret undefined (type *Config has no field or method ShadowMirrorSecret)
internal/platform/config/config_test.go:56:9: cfg.RateLimitMax undefined (type *Config has no field or method RateLimitMax)
internal/platform/config/config_test.go:57:63: cfg.RateLimitMax undefined (type *Config has no field or method RateLimitMax)
internal/platform/config/config_test.go:59:9: cfg.RateLimitWindowMS undefined (type *Config has no field or method RateLimitWindowMS)
internal/platform/config/config_test.go:60:70: cfg.RateLimitWindowMS undefined (type *Config has no field or method RateLimitWindowMS)
internal/platform/config/config_test.go:83:30: undefined: MinShadowMirrorSecretLen
...
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/config [build failed]
````

- [ ] **Step 3: Cài đặt**

(a) Struct và hằng số. Trong `internal/platform/config/config.go`, thay:

````go
	ElasticsearchNode string
}
````

bằng:

````go
	ElasticsearchNode string

	// ShadowMirrorSecret là giá trị header X-Shadow-Mirror mà shadowproxy gắn
	// lên bản mirror (spec SP1 §4.2). BẮT BUỘC, dài >= MinShadowMirrorSecretLen
	// byte: thiếu thì Go không nhận ra request mirror và âm thầm ZADD gấp đôi.
	// Không bao giờ log giá trị này.
	ShadowMirrorSecret string

	// RateLimitMax / RateLimitWindowMS: cùng tên env và cùng mặc định với
	// NestJS (config/env.validation.ts:39-40).
	RateLimitMax      int
	RateLimitWindowMS int
}

// MinShadowMirrorSecretLen là độ dài tối thiểu (byte) của SHADOW_MIRROR_SECRET,
// spec SP1 §4.2 ý 4. Giá trị dev sinh bằng `openssl rand -hex 32` (64 byte).
const MinShadowMirrorSecretLen = 32
````

(b) Đọc env và kiểm độ dài. Lỗi "ngắn" đi chung danh sách `missing`, cùng kiểu với `"<KEY> (không phải số)"` đã có. Trong `internal/platform/config/config.go`, thay:

````go
		ElasticsearchNode: str("ELASTICSEARCH_NODE", true),
	}
````

bằng:

````go
		ElasticsearchNode: str("ELASTICSEARCH_NODE", true),

		ShadowMirrorSecret: str("SHADOW_MIRROR_SECRET", true),
		RateLimitMax:       num("RATE_LIMIT_MAX", 100, false),
		RateLimitWindowMS:  num("RATE_LIMIT_WINDOW_MS", 60000, false),
	}

	// Có mà ngắn quá cũng không boot. Chỉ nêu độ dài tối thiểu, KHÔNG in giá
	// trị hay độ dài thật của bí mật (spec §4.2 ý 6).
	if c.ShadowMirrorSecret != "" && len(c.ShadowMirrorSecret) < MinShadowMirrorSecretLen {
		missing = append(missing, fmt.Sprintf("SHADOW_MIRROR_SECRET (ngắn hơn %d byte)", MinShadowMirrorSecretLen))
	}
````

(c) `.env.example`. Placeholder **cố ý ngắn hơn 32 byte** (28 byte): chép file sang `.env` mà quên thay thì api từ chối boot, thay vì chạy với một bí mật ai cũng biết. Trong `.env.example`, thay:

````bash
ELASTICSEARCH_NODE=http://localhost:9200
````

bằng:

````bash
ELASTICSEARCH_NODE=http://localhost:9200
# SP1 §4.2 — bí mật của header X-Shadow-Mirror. BẮT BUỘC ở CẢ cmd/api lẫn
# cmd/shadowproxy, CÙNG một giá trị, dài >= 32 byte; thiếu hoặc ngắn hơn thì
# không boot. Sinh bằng: openssl rand -hex 32
# Placeholder dưới đây CỐ Ý ngắn hơn 32 byte: chép file này sang .env mà quên
# thay thì api từ chối boot, thay vì chạy với một bí mật ai cũng biết. Phải
# thay trước lần deploy thật đầu tiên, cùng danh sách với JWT_SECRET.
SHADOW_MIRROR_SECRET=doi-bang-openssl-rand-hex-32
# Rate limit — cùng tên env và mặc định với NestJS (env.validation.ts:39-40).
RATE_LIMIT_MAX=100
RATE_LIMIT_WINDOW_MS=60000
````

(d) CI job `integration` nạp config thật qua `config.Load()`, nên phải có giá trị test (không bí mật, ≥ 32 byte). Trong `.github/workflows/ci.yml`, thay:

````yaml
          ELASTICSEARCH_NODE: http://localhost:9200
````

bằng:

````yaml
          ELASTICSEARCH_NODE: http://localhost:9200
          # Giá trị test KHÔNG bí mật, chỉ cần >= 32 byte để config.Load qua
          # (spec SP1 §4.2 ý 4). Không dùng ở môi trường thật nào.
          SHADOW_MIRROR_SECRET: ci-shadow-mirror-secret-not-a-real-one-0123456789
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/platform/config/ -v`
Expected:
````
--- PASS: TestLoad_ThieuBienBatBuoc_TraLoi (0.00s)
--- PASS: TestLoad_DayDu_ThanhCong (0.00s)
--- PASS: TestLoad_ThieuShadowMirrorSecret_TraLoi (0.00s)
--- PASS: TestLoad_ShadowMirrorSecretNgan_TraLoi (0.00s)
--- PASS: TestLoad_ShadowMirrorSecretDung32Byte_ThanhCong (0.00s)
--- PASS: TestLoad_RateLimitTuEnv (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/config
````
Và: `python3 -c "import yaml; yaml.safe_load(open('.github/workflows/ci.yml'))" && echo yaml-ok` in `yaml-ok`.

- [ ] **Step 5: Thêm bí mật vào `.env` local (không commit)**

`.env` là file gitignore ở gốc checkout. Lệnh dưới đây idempotent (chạy lại không thêm dòng thứ hai). `cmd/shadowproxy` (Task 7) đọc **cùng** biến này từ cùng file, nên api và proxy tự dùng chung một giá trị.

````bash
grep -q '^SHADOW_MIRROR_SECRET=' .env || printf 'SHADOW_MIRROR_SECRET=%s\n' "$(openssl rand -hex 32)" >> .env
grep -c '^SHADOW_MIRROR_SECRET=' .env
awk -F= '/^SHADOW_MIRROR_SECRET=/{print length($2)}' .env
git status --short .env
````
Expected: `1`, rồi `64`, rồi **không** in gì (`.env` bị ignore; `git check-ignore -v .env` in `.gitignore:8:.env	.env`).

- [ ] **Step 6: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && make test-int
````
Expected: `make lint` kết thúc bằng `OK: không có time.Now() lạc chỗ`; `make test` mọi package `ok`; `make test-int` mọi package `ok`. Lúc viết plan, chạy với `env -u RUN_CROSS_BACKEND` (xem gạch đầu dòng thứ hai bên dưới): 161 dòng `--- PASS`, 1 `--- SKIP`.

- Nếu shell chưa có `SHADOW_MIRROR_SECRET`, mọi test dùng `config.Load()` đỏ, ví dụ: `authn_session_test.go:65: config: thiếu biến môi trường bắt buộc: SHADOW_MIRROR_SECRET`. Đó là hành vi đúng của Task này: làm lại Step 5.
- `.env` dev đặt `RUN_CROSS_BACKEND=1`, nên khi NestJS không chạy ở `:8100`, `TestAuthn_TokenNestJS_GoVerifyDuoc` đỏ với `dial tcp 127.0.0.1:8100: connect: connection refused`. Lỗi này có từ trước Task 1, không phải do Task 1. Khi NestJS tắt, chạy `set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int`: test đó chuyển thành `--- SKIP` và tự in rằng nó đã không kiểm gì.

````bash
git add internal/platform/config/config.go internal/platform/config/config_test.go .env.example .github/workflows/ci.yml
git commit -F - <<'EOF'
feat(config): SHADOW_MIRROR_SECRET bắt buộc (>= 32 byte), RATE_LIMIT_MAX/WINDOW_MS

Spec SP1 §4.2 ý 4, §7.6: api không boot khi thiếu bí mật mirror hoặc bí mật
ngắn hơn MinShadowMirrorSecretLen (32) byte. Lỗi chỉ nêu tên biến và độ dài
tối thiểu, không in giá trị. RATE_LIMIT_MAX (100) và RATE_LIMIT_WINDOW_MS
(60000) cùng tên env và cùng mặc định với NestJS (env.validation.ts:39-40).

- .env.example: placeholder CỐ Ý ngắn hơn 32 byte để chép mà quên thay thì
  api từ chối boot.
- CI job integration: giá trị test không bí mật.

RED: config_test không build (thiếu field); test/integration đỏ
"thiếu biến môi trường bắt buộc: SHADOW_MIRROR_SECRET" khi env thiếu biến.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````

---

### Task 2: `internal/platform/mirror` + nhãn mirror ở `Base`, `AccessLog`, `obs`

Spec §4.2, §4.3, §7.1. Proxy gắn `X-Shadow-Mirror: <bí mật>` lên bản mirror. Go so bí mật bằng `subtle.ConstantTimeCompare`, đặt cờ vào context, và **luôn** xoá header. Cờ này là cách duy nhất để Go chạy khác đi giữa shadow và thật (Task 3 dùng nó để bỏ rate limit). Log và metric không bị tắt cho request mirror, mà được gắn nhãn `mirror`.

**Files:**
- Create: `internal/platform/mirror/mirror.go`
- Test: `internal/platform/mirror/mirror_test.go`
- Modify: `internal/platform/middleware/chain.go` (import, doc comment của `Base`, phần tử thứ 5 của slice `Base`)
- Modify: `internal/platform/middleware/accesslog.go` (import, doc comment, attr `mirror`)
- Modify: `internal/platform/obs/obs.go` (import, label `mirror` trong `New`, `Middleware`)
- Test: `internal/platform/middleware/chain_test.go`, `internal/platform/middleware/accesslog_test.go`, `internal/platform/obs/obs_test.go`

**Interfaces:**
- Consumes: `config.Config.ShadowMirrorSecret` (Task 1).
- Produces:
  ````go
  // package mirror (internal/platform/mirror)
  const Header = "X-Shadow-Mirror"
  func Middleware(secret string) func(http.Handler) http.Handler // khớp ĐÚNG MỘT dòng header ⇒ đặt cờ; LUÔN xoá header; secret rỗng ⇒ không bao giờ đặt cờ
  func Is(ctx context.Context) bool
  func With(ctx context.Context) context.Context                 // ngoài Middleware chỉ test dùng
  ````
  - `middleware.Base(cfg, logger, drain)` giữ chữ ký; slice giờ có 7 phần tử: `Drain, CORS, SecurityHeaders, CorrelationID, mirror.Middleware(cfg.ShadowMirrorSecret), Recover, AccessLog`.
  - Access log có attr `mirror` (bool).
  - `http_requests_total` và `http_request_duration_seconds` có label `mirror="true"|"false"`. Thứ tự label trong output Prometheus: `method, mirror, route, status`.
  - Chỉ `platform/middleware`, `platform/obs`, `platform/ratelimit`, `cmd/api` được import package này (Task 11 ép). Vì thế test của package khác (`guard`, `test/integration`, …) **không** import `mirror`.

#### Bước 1 — package `mirror`

- [ ] **Step 1: Viết test đỏ**

Tạo `internal/platform/mirror/mirror_test.go`:

````go
package mirror

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// biMat dài đúng 32 byte — chỉ dùng trong test, không phải bí mật thật.
const biMat = "0123456789abcdef0123456789abcdef"

// quaMiddleware gửi req qua Middleware(secret) và trả về điều handler phía
// trong thấy: cờ mirror, và header X-Shadow-Mirror còn sót hay không.
func quaMiddleware(t *testing.T, secret string, req *http.Request) (co bool, conHeader bool) {
	t.Helper()
	goi := false
	h := Middleware(secret)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goi = true
		co = Is(r.Context())
		_, conHeader = r.Header[http.CanonicalHeaderKey(Header)]
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !goi {
		t.Fatal("Middleware không gọi handler phía trong — mirror không bao giờ được chặn request")
	}
	return co, conHeader
}

// Spec SP1 §4.2 ý 5: khớp bí mật ⇒ đặt cờ; header luôn bị xoá trước khi đi
// tiếp vào trong (không tầng nào phía trong đọc hay log được giá trị).
func TestMiddleware_KhopBiMat_DatCoVaXoaHeader(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	req.Header.Set(Header, biMat)

	co, conHeader := quaMiddleware(t, biMat, req)
	if !co {
		t.Error("header khớp bí mật nhưng mirror.Is = false")
	}
	if conHeader {
		t.Error("header X-Shadow-Mirror còn tới handler phía trong — phải bị xoá")
	}
}

// Có header nhưng sai giá trị (kể cả là tiền tố của bí mật): request thường,
// và header vẫn bị xoá. Đây là lý do cần bí mật: gọi thẳng Go với một header
// tự đặt không được né rate limit.
func TestMiddleware_SaiBiMat_KhongDatCoVanXoaHeader(t *testing.T) {
	for name, v := range map[string]string{
		"giá trị bất kỳ":             "1",
		"tiền tố 31 byte của bí mật": biMat[:len(biMat)-1],
		"bí mật thêm 1 byte":         biMat + "x",
		"rỗng":                       "",
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(Header, v)

			co, conHeader := quaMiddleware(t, biMat, req)
			if co {
				t.Errorf("header %q KHÔNG khớp bí mật nhưng mirror.Is = true", v)
			}
			if conHeader {
				t.Error("header sai vẫn phải bị xoá trước khi đi vào trong")
			}
		})
	}
}

// Header lặp nhiều dòng không bao giờ đến từ proxy (proxy xoá mọi dòng client
// gửi rồi mới gắn ĐÚNG MỘT dòng) ⇒ coi là request thường, kể cả khi một dòng
// khớp. Mọi dòng đều bị xoá.
func TestMiddleware_HeaderNhieuDong_KhongDatCoXoaHet(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add(Header, biMat)
	req.Header.Add(Header, biMat)

	co, conHeader := quaMiddleware(t, biMat, req)
	if co {
		t.Error("hai dòng X-Shadow-Mirror nhưng mirror.Is = true")
	}
	if conHeader {
		t.Error("còn sót dòng X-Shadow-Mirror tới handler phía trong")
	}
}

func TestMiddleware_KhongCoHeader_KhongDatCo(t *testing.T) {
	co, _ := quaMiddleware(t, biMat, httptest.NewRequest(http.MethodGet, "/", nil))
	if co {
		t.Error("không có header nhưng mirror.Is = true")
	}
}

// Secret rỗng (chỉ xảy ra khi test dựng config tay, config.Load không cho
// boot) ⇒ KHÔNG BAO GIỜ đặt cờ. Ca nguy hiểm: subtle.ConstantTimeCompare của
// hai chuỗi rỗng trả 1, nên header rỗng sẽ "khớp" secret rỗng nếu không chặn
// riêng.
func TestMiddleware_SecretRong_KhongBaoGioDatCo(t *testing.T) {
	for name, v := range map[string]string{"header rỗng": "", "header bất kỳ": "x"} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(Header, v)

			co, conHeader := quaMiddleware(t, "", req)
			if co {
				t.Errorf("secret rỗng, header %q: mirror.Is = true", v)
			}
			if conHeader {
				t.Error("secret rỗng vẫn phải xoá header")
			}
		})
	}
}

func TestWithIs(t *testing.T) {
	if Is(context.Background()) {
		t.Error("context trống: Is = true")
	}
	if !Is(With(context.Background())) {
		t.Error("Is(With(ctx)) = false")
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/mirror/`
Expected: FAIL (build failed):
````
internal/platform/mirror/mirror_test.go:18:7: undefined: Middleware
internal/platform/mirror/mirror_test.go:20:8: undefined: Is
internal/platform/mirror/mirror_test.go:21:51: undefined: Header
...
````

- [ ] **Step 3: Cài đặt**

Tạo `internal/platform/mirror/mirror.go`:

````go
// Package mirror nhận diện request mirror mà shadowproxy gửi sang Go ở mode
// shadow (spec SP1 §4.2, §4.3).
//
// Cờ mirror là cách DUY NHẤT để Go chạy khác đi giữa shadow và thật (bỏ rate
// limit, gắn nhãn log/metric). Nếu cờ này được đọc ở chỗ không ai ngờ, "0
// diff" không còn chứng minh được gì — nên test/arch khoá danh sách package
// được import package này (spec §4.3).
package mirror

import (
	"context"
	"crypto/subtle"
	"net/http"
)

// Header là header shadowproxy gắn lên bản mirror, giá trị là
// SHADOW_MIRROR_SECRET. PHẢI trùng proxy.MirrorHeader.
const Header = "X-Shadow-Mirror"

type ctxKey struct{}

// Middleware đặt cờ mirror vào context khi request mang ĐÚNG MỘT dòng Header
// có giá trị khớp secret (so bằng subtle.ConstantTimeCompare). Mọi trường hợp
// khác là request thường.
//
// Header LUÔN bị xoá trước khi đi tiếp vào trong, khớp hay không: không tầng
// nào phía trong đọc hay log được giá trị bí mật (spec §4.2 ý 6).
//
// secret rỗng ⇒ không bao giờ đặt cờ. config.Load không cho boot với secret
// rỗng; nhánh này chặn cho config dựng tay trong test, vì
// ConstantTimeCompare("", "") trả 1.
func Middleware(secret string) func(http.Handler) http.Handler {
	want := []byte(secret)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			vals := r.Header.Values(Header)
			khop := len(want) > 0 && len(vals) == 1 &&
				subtle.ConstantTimeCompare([]byte(vals[0]), want) == 1
			r.Header.Del(Header)
			if khop {
				r = r.WithContext(With(r.Context()))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Is báo request mang ctx có phải bản mirror đã xác thực hay không.
func Is(ctx context.Context) bool {
	v, _ := ctx.Value(ctxKey{}).(bool)
	return v
}

// With trả ctx đã đặt cờ mirror. Ngoài Middleware, chỉ test được gọi hàm này.
func With(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxKey{}, true)
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/platform/mirror/ -v`
Expected: PASS cả 6 test (`TestMiddleware_KhopBiMat_DatCoVaXoaHeader`, `TestMiddleware_SaiBiMat_KhongDatCoVanXoaHeader` với 4 subtest, `TestMiddleware_HeaderNhieuDong_KhongDatCoXoaHet`, `TestMiddleware_KhongCoHeader_KhongDatCo`, `TestMiddleware_SecretRong_KhongBaoGioDatCo` với 2 subtest, `TestWithIs`), rồi `ok  	github.com/ddevtk/flash-sale-golang/internal/platform/mirror`.

Kiểm răng (tuỳ chọn, rồi hoàn tác): bỏ `len(want) > 0 &&` khỏi `khop := …` thì `TestMiddleware_SecretRong_KhongBaoGioDatCo/header_rỗng` đỏ với `secret rỗng, header "": mirror.Is = true`.

#### Bước 2 — gắn vào `Base`, `AccessLog`, `obs`

- [ ] **Step 1: Viết test đỏ**

(a) `chain_test.go`: Trong `internal/platform/middleware/chain_test.go`, thay:

````go
import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
)
````

bằng:

````go
import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)
````

Thêm vào **cuối** `internal/platform/middleware/chain_test.go` (sau một dòng trống):

````go
// biMatMirror dài đúng 32 byte — chỉ dùng trong test, không phải bí mật thật.
const biMatMirror = "0123456789abcdef0123456789abcdef"

// Spec SP1 §7.1: Base() chèn mirror.Middleware NGAY SAU CorrelationID, trước
// Recover/AccessLog. Khoá VỊ TRÍ bằng hành vi của từng phần tử: [3] phải là
// CorrelationID (tự sinh X-Correlation-ID), [4] phải là mirror (đặt cờ khi
// header khớp bí mật, xoá header). Chèn sai chỗ thì một trong hai đỏ.
func TestBase_MirrorNgaySauCorrelationID(t *testing.T) {
	cfg := &config.Config{FrontendURL: "http://localhost:3000", ShadowMirrorSecret: biMatMirror}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mws := Base(cfg, logger, lifecycle.NewDrainTracker())
	if len(mws) != 7 {
		t.Fatalf("Base() có %d middleware, muốn 7 (Drain, CORS, SecurityHeaders, CorrelationID, mirror, Recover, AccessLog)", len(mws))
	}

	rec := httptest.NewRecorder()
	mws[3](http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rec.Header().Get("X-Correlation-ID"); !strings.HasPrefix(got, "req-") {
		t.Errorf("Base()[3] không phải CorrelationID: X-Correlation-ID = %q", got)
	}

	var co, conHeader bool
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(mirror.Header, biMatMirror)
	mws[4](http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		co = mirror.Is(r.Context())
		_, conHeader = r.Header[http.CanonicalHeaderKey(mirror.Header)]
	})).ServeHTTP(httptest.NewRecorder(), req)
	if !co {
		t.Error("Base()[4] không phải mirror.Middleware: header khớp bí mật mà cờ không được đặt")
	}
	if conHeader {
		t.Error("Base()[4]: header X-Shadow-Mirror còn tới phía trong")
	}
}

// Qua CẢ chuỗi Base(): access log của request mirror mang mirror=true (mirror
// đứng NGOÀI AccessLog), và giá trị bí mật không xuất hiện trong log (spec
// §4.2 ý 6).
func TestBase_AccessLogCoNhanMirror(t *testing.T) {
	cfg := &config.Config{FrontendURL: "http://localhost:3000", ShadowMirrorSecret: biMatMirror}
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	h := Apply(Base(cfg, logger, lifecycle.NewDrainTracker()),
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	req.Header.Set(mirror.Header, biMatMirror)
	h.ServeHTTP(httptest.NewRecorder(), req)

	if !strings.Contains(buf.String(), `"mirror":true`) {
		t.Errorf("access log của request mirror thiếu \"mirror\":true:\n%s", buf.String())
	}
	if strings.Contains(buf.String(), biMatMirror) {
		t.Errorf("log chứa giá trị bí mật mirror:\n%s", buf.String())
	}
}
````

(b) `accesslog_test.go`: Trong `internal/platform/middleware/accesslog_test.go`, thay:

````go
import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)
````

bằng:

````go
import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)
````

Thêm vào **cuối** `internal/platform/middleware/accesslog_test.go` (sau một dòng trống):

````go
// Spec SP1 §7.1: access log gắn attr mirror=true|false. Log KHÔNG bị tắt cho
// request mirror, chỉ được gắn nhãn (spec §4.4).
func TestAccessLog_GhiAttrMirror(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx  func(*http.Request) *http.Request
		want string
	}{
		"request thường": {func(r *http.Request) *http.Request { return r }, `"mirror":false`},
		"request mirror": {func(r *http.Request) *http.Request { return r.WithContext(mirror.With(r.Context())) }, `"mirror":true`},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			h := AccessLog(slog.New(slog.NewJSONHandler(&buf, nil)))(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
			h.ServeHTTP(httptest.NewRecorder(), tc.ctx(httptest.NewRequest(http.MethodGet, "/x", nil)))
			if !strings.Contains(buf.String(), tc.want) {
				t.Errorf("access log thiếu %s:\n%s", tc.want, buf.String())
			}
		})
	}
}
````

(c) `obs_test.go`. Import: Trong `internal/platform/obs/obs_test.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
)
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)
````

Dòng mong đợi của test sentinel có thêm label `mirror`: Trong `internal/platform/obs/obs_test.go`, thay:

````go
	wantLines := []string{
		`http_requests_total{method="GET",route="` + noRouteLabel + `",status="404"} 1`,
		`http_requests_total{method="POST",route="` + noRouteLabel + `",status="405"} 1`,
	}
````

bằng:

````go
	wantLines := []string{
		`http_requests_total{method="GET",mirror="false",route="` + noRouteLabel + `",status="404"} 1`,
		`http_requests_total{method="POST",mirror="false",route="` + noRouteLabel + `",status="405"} 1`,
	}
````

Test mới, chèn ngay trước `flushHijackRecorder`: Trong `internal/platform/obs/obs_test.go`, thay:

````go
// flushHijackRecorder tái sử dụng httptest.ResponseRecorder (đã implement
````

bằng:

````go
// Spec SP1 §7.1, §4.4: metric HTTP KHÔNG bị tắt cho request mirror, mà có
// thêm label mirror="true"|"false" ở CẢ counter lẫn histogram — để tách được
// traffic shadow khỏi traffic thật trên dashboard.
func TestMiddleware_NhanMirror(t *testing.T) {
	o := New()
	r := chi.NewRouter()
	r.Use(o.Middleware())
	r.Get("/api/v1/categories/tree", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	thuong := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	r.ServeHTTP(httptest.NewRecorder(), thuong)
	ban := httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil)
	r.ServeHTTP(httptest.NewRecorder(), ban.WithContext(mirror.With(ban.Context())))
	r.ServeHTTP(httptest.NewRecorder(), ban.WithContext(mirror.With(ban.Context())))

	rec := httptest.NewRecorder()
	o.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()

	for _, want := range []string{
		`http_requests_total{method="GET",mirror="false",route="/api/v1/categories/tree",status="200"} 1`,
		`http_requests_total{method="GET",mirror="true",route="/api/v1/categories/tree",status="200"} 2`,
		`http_request_duration_seconds_count{method="GET",mirror="false",route="/api/v1/categories/tree",status="200"} 1`,
		`http_request_duration_seconds_count{method="GET",mirror="true",route="/api/v1/categories/tree",status="200"} 2`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("thiếu dòng %q trong:\n%s", want, body)
		}
	}
}

// flushHijackRecorder tái sử dụng httptest.ResponseRecorder (đã implement
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/middleware/ ./internal/platform/obs/`
Expected: FAIL, trích các dòng chính:
````
--- FAIL: TestAccessLog_GhiAttrMirror (0.00s)
    --- FAIL: TestAccessLog_GhiAttrMirror/request_thường (0.00s)
        accesslog_test.go:79: access log thiếu "mirror":false:
    --- FAIL: TestAccessLog_GhiAttrMirror/request_mirror (0.00s)
        accesslog_test.go:79: access log thiếu "mirror":true:
--- FAIL: TestBase_MirrorNgaySauCorrelationID (0.00s)
    chain_test.go:148: Base() có 6 middleware, muốn 7 (Drain, CORS, SecurityHeaders, CorrelationID, mirror, Recover, AccessLog)
--- FAIL: TestBase_AccessLogCoNhanMirror (0.00s)
    chain_test.go:188: access log của request mirror thiếu "mirror":true:
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/middleware
--- FAIL: TestMiddleware_KhongMatchDungSentinelKhongPhaiURL (0.00s)
    obs_test.go:129: thiếu dòng "http_requests_total{method=\"GET\",mirror=\"false\",route=\"-unmatched-\",status=\"404\"} 1" trong:
--- FAIL: TestMiddleware_NhanMirror (0.00s)
    obs_test.go:162: thiếu dòng "http_requests_total{method=\"GET\",mirror=\"false\",route=\"/api/v1/categories/tree\",status=\"200\"} 1" trong:
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/obs
````

- [ ] **Step 3: Cài đặt**

(a) `chain.go`: Trong `internal/platform/middleware/chain.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)
````

Trong `internal/platform/middleware/chain.go`, thay:

````go
//     TestBase_Preflight_KhongCoSecurityHeaders vẫn khoá hệ quả đó.
func Base(cfg *config.Config, logger *slog.Logger, drain Drainer) []func(http.Handler) http.Handler {
````

bằng:

````go
//     TestBase_Preflight_KhongCoSecurityHeaders vẫn khoá hệ quả đó.
//
// mirror.Middleware (spec SP1 §7.1) đứng NGAY SAU CorrelationID, trước
// Recover/AccessLog: access log và log panic của request mirror phải mang
// nhãn mirror, và header X-Shadow-Mirror bị xoá trước khi bất kỳ tầng nào
// có thể log nó. Nó không đọc/ghi header response và không short-circuit,
// nên không đụng tới hệ quả R-19 hay thứ tự ADR-001.
// TestBase_MirrorNgaySauCorrelationID khoá vị trí này.
func Base(cfg *config.Config, logger *slog.Logger, drain Drainer) []func(http.Handler) http.Handler {
````

Trong `internal/platform/middleware/chain.go`, thay:

````go
		func(next http.Handler) http.Handler { return CorrelationID(next) },
		Recover(logger),
````

bằng:

````go
		func(next http.Handler) http.Handler { return CorrelationID(next) },
		mirror.Middleware(cfg.ShadowMirrorSecret),
		Recover(logger),
````

(b) `accesslog.go`: Trong `internal/platform/middleware/accesslog.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)
````

Trong `internal/platform/middleware/accesslog.go`, thay:

````go
// AccessLog thay LoggingInterceptor: 4xx → warn, 5xx → error, còn lại → info.
````

bằng:

````go
// AccessLog thay LoggingInterceptor: 4xx → warn, 5xx → error, còn lại → info.
// Attr mirror (spec SP1 §7.1) tách log của bản mirror khỏi traffic thật; log
// KHÔNG bị tắt cho request mirror (spec §4.4).
````

Trong `internal/platform/middleware/accesslog.go`, thay:

````go
				slog.Int64("durationMs", time.Since(start).Milliseconds()),
			}
````

bằng:

````go
				slog.Int64("durationMs", time.Since(start).Milliseconds()),
				slog.Bool("mirror", mirror.Is(r.Context())),
			}
````

(c) `obs.go`: Trong `internal/platform/obs/obs.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)
````

Trong `internal/platform/obs/obs.go`, thay:

````go
	o := &Obs{
		reg: reg,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Tổng số HTTP request theo method/route/status",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Thời gian xử lý HTTP request",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route", "status"}),
	}
````

bằng:

````go
	// Label mirror ("true"|"false", spec SP1 §7.1): metric của bản mirror
	// shadowproxy gửi sang KHÔNG bị tắt, chỉ tách khỏi traffic thật.
	labels := []string{"method", "route", "status", "mirror"}
	o := &Obs{
		reg: reg,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Tổng số HTTP request theo method/route/status/mirror",
		}, labels),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Thời gian xử lý HTTP request",
			Buckets: prometheus.DefBuckets,
		}, labels),
	}
````

Trong `internal/platform/obs/obs.go`, thay:

````go
			status := strconv.Itoa(sw.status)
			o.requests.WithLabelValues(r.Method, route, status).Inc()
			o.duration.WithLabelValues(r.Method, route, status).
				Observe(time.Since(start).Seconds())
````

bằng:

````go
			status := strconv.Itoa(sw.status)
			isMirror := strconv.FormatBool(mirror.Is(r.Context()))
			o.requests.WithLabelValues(r.Method, route, status, isMirror).Inc()
			o.duration.WithLabelValues(r.Method, route, status, isMirror).
				Observe(time.Since(start).Seconds())
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `gofmt -l internal/ && go test ./internal/platform/middleware/ ./internal/platform/obs/ ./internal/platform/mirror/ -count=1`
Expected: `gofmt` không in gì, rồi:
````
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/middleware
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/obs
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/mirror
````

- [ ] **Step 5: Cổng + commit**

````bash
go build ./... && make lint && make test
git add internal/platform/mirror/mirror.go internal/platform/mirror/mirror_test.go \
  internal/platform/middleware/chain.go internal/platform/middleware/chain_test.go \
  internal/platform/middleware/accesslog.go internal/platform/middleware/accesslog_test.go \
  internal/platform/obs/obs.go internal/platform/obs/obs_test.go
git commit -F - <<'EOF'
feat(mirror): dấu X-Shadow-Mirror có bí mật; Base, AccessLog và obs gắn nhãn mirror

Spec SP1 §4.2, §4.3, §7.1.
- internal/platform/mirror: Middleware(secret) đặt cờ khi ĐÚNG MỘT dòng
  header khớp bí mật (subtle.ConstantTimeCompare); LUÔN xoá header; secret
  rỗng thì không bao giờ đặt cờ (ConstantTimeCompare("", "") trả 1). Is/With.
- middleware.Base chèn mirror.Middleware ngay sau CorrelationID, trước
  Recover/AccessLog; TestBase_MirrorNgaySauCorrelationID khoá vị trí.
- AccessLog thêm attr mirror; obs thêm label mirror cho counter và histogram.

RED: Base() có 6 middleware; access log thiếu "mirror"; /metrics thiếu
label mirror.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make test` có thêm `ok  	github.com/ddevtk/flash-sale-golang/internal/platform/mirror`; `test/arch` vẫn `ok`.

---

### Task 3: `httpx.ClientIP` + `internal/platform/ratelimit`

Spec §7.2, §7.3 và khảo sát KS-R1, KS-R4. Đây là port nguyên `common/guards/rate-limit.guard.ts`. Hai backend ghi **chung** key `rate_limit:<subject>:<path>` trên **chung** Redis, nên subject (IP phải nhất của XFF, hoặc `user.ID`), path thô, bốn lệnh pipeline và việc quyết định theo ZCARD **trước** ZADD phải khớp từng chi tiết.

- Request mirror return ngay, không chạm Redis.
- `rdb == nil` thì cho qua, không log.
- Redis lỗi thì log warn, rồi quyết định với ZCARD = 0, giống `results[1][1] ?? 0` của ioredis (fail-open).

**Files:**
- Create: `internal/platform/httpx/clientip.go`
- Test: `internal/platform/httpx/clientip_test.go`
- Create: `internal/platform/ratelimit/ratelimit.go`
- Test: `internal/platform/ratelimit/ratelimit_test.go` (unit, chạy trong `-short`)
- Test: `internal/platform/ratelimit/ratelimit_integration_test.go` (Redis thật, `make test-int`)

**Interfaces:**
- Consumes: `mirror.Is` (Task 2); `authn.UserFrom(ctx) (*authn.User, bool)` (SP0); `appredis.Keys.RateLimit(subject, path string) string` (SP0); `clock.NowUTC` (SP0); `httpx.WriteErr` (SP0).
- Produces:
  ````go
  // internal/platform/httpx/clientip.go
  func ClientIP(r *http.Request) string

  // package ratelimit (internal/platform/ratelimit)
  type Limiter struct{ /* rdb, max, window, logger, now func() time.Time (mặc định clock.NowUTC) */ }
  func New(rdb *goredis.Client, max int, window time.Duration, logger *slog.Logger) *Limiter
  func (l *Limiter) Middleware() func(http.Handler) http.Handler
  func Message(window time.Duration) string // "Quá nhiều request. Vui lòng thử lại sau <ceil(window/1s)> giây."
  ````
  - 429 viết bằng `httpx.WriteErr(w, http.StatusTooManyRequests, Message(window))`. Body: `{"success":false,"data":null,"msg":"Quá nhiều request. Vui lòng thử lại sau 60 giây."}`.
  - Chỗ đặt integration test: **cạnh package**, không ở `test/integration`. Có hai lý do:
    - test gán field chưa export `l.now` để cố định thời điểm;
    - test import `platform/mirror`, mà luật Task 11 chỉ cho `platform/ratelimit` (không cho `test/integration`) import package đó.

    `make test-int` phủ `./internal/...` nên test vẫn chạy.

#### Bước 1 — test đỏ cho `ClientIP` và phần unit của `ratelimit`

- [ ] **Step 1: Viết test đỏ**

Tạo `internal/platform/httpx/clientip_test.go`. Mọi ca đã được đối chiếu với `proxy-addr@2.0.7` + `forwarded@0.2.0` chạy thật trên Node, `trust = (a, i) => i < 1`. Node cũng đã được kiểm là gộp hai dòng XFF bằng `", "`.

````go
package httpx

import (
	"net/http/httptest"
	"testing"
)

// ClientIP phải trả ĐÚNG req.ip của Express với `trust proxy = 1`
// (BE/main.ts:52): proxy-addr@2.0.7 lấy phần tử PHẢI NHẤT của XFF do
// forwarded@0.2.0 tách, không có XFF thì lấy địa chỉ socket. Spec SP1 §7.2,
// khảo sát KS-R4. Rate limit dùng giá trị này làm subject của key Redis dùng
// chung với NestJS, nên lệch một ký tự là hai backend đếm hai bucket khác nhau.
func TestClientIP_KhopReqIpExpressTrustProxy1(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		xff        []string // mỗi phần tử là MỘT dòng header X-Forwarded-For
		khac       map[string]string
		want       string
	}{
		{"không XFF: host của RemoteAddr IPv4", "192.0.2.10:54321", nil, nil, "192.0.2.10"},
		{"không XFF: host của RemoteAddr IPv6", "[2001:db8::7]:443", nil, nil, "2001:db8::7"},
		{"RemoteAddr không có cổng: trả nguyên văn", "192.0.2.10", nil, nil, "192.0.2.10"},
		{"XFF một phần tử", "10.0.0.1:1", []string{"203.0.113.5"}, nil, "203.0.113.5"},
		{"XFF nhiều phần tử: lấy PHẢI NHẤT", "10.0.0.1:1", []string{"198.51.100.1, 198.51.100.2, 203.0.113.5"}, nil, "203.0.113.5"},
		// Node gộp các dòng x-forwarded-for lặp bằng ", " trước khi forwarded tách.
		{"XFF nhiều dòng: nối rồi lấy phải nhất", "10.0.0.1:1", []string{"198.51.100.1, 198.51.100.2", "203.0.113.5"}, nil, "203.0.113.5"},
		{"phần tử rỗng bị bỏ", "10.0.0.1:1", []string{"198.51.100.1,,203.0.113.5,"}, nil, "203.0.113.5"},
		{"XFF không có phần tử nào: về RemoteAddr", "192.0.2.10:1", []string{" , ,"}, nil, "192.0.2.10"},
		// forwarded@0.2.0 chỉ cắt dấu cách 0x20, không cắt tab.
		{"chỉ cắt dấu cách, giữ tab", "10.0.0.1:1", []string{"198.51.100.1,\t203.0.113.5"}, nil, "\t203.0.113.5"},
		// Khác middleware.RealIP của chi: không đọc True-Client-IP/X-Real-IP (giả
		// mạo được), và không lấy phần tử TRÁI nhất.
		{"bỏ qua True-Client-IP và X-Real-IP", "10.0.0.1:1", []string{"203.0.113.5"},
			map[string]string{"True-Client-IP": "1.1.1.1", "X-Real-IP": "2.2.2.2"}, "203.0.113.5"},
		{"không XFF thì cũng bỏ qua X-Real-IP", "192.0.2.10:1", nil,
			map[string]string{"X-Real-IP": "2.2.2.2"}, "192.0.2.10"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tc.remoteAddr
			for _, v := range tc.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			for k, v := range tc.khac {
				r.Header.Set(k, v)
			}
			if got := ClientIP(r); got != tc.want {
				t.Errorf("ClientIP = %q, muốn %q", got, tc.want)
			}
		})
	}
}
````

Tạo `internal/platform/ratelimit/ratelimit_test.go`:

````go
package ratelimit

import (
	"bytes"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// Message khớp nguyên văn rate-limit.guard.ts:57, số giây là
// Math.ceil(windowMs / 1000).
func TestMessage_KhopNest(t *testing.T) {
	for _, tc := range []struct {
		window time.Duration
		want   string
	}{
		{60 * time.Second, "Quá nhiều request. Vui lòng thử lại sau 60 giây."},
		{1500 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 2 giây."},
		{1000 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 1 giây."},
		{999 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 1 giây."},
		{1001 * time.Millisecond, "Quá nhiều request. Vui lòng thử lại sau 2 giây."},
	} {
		if got := Message(tc.window); got != tc.want {
			t.Errorf("Message(%v) = %q, muốn %q", tc.window, got, tc.want)
		}
	}
}

// redisDaDong trả client trỏ vào một cổng vừa đóng: mọi lệnh lỗi
// "connection refused" ngay. Đây là Redis lỗi THẬT (không mock) mà không cần
// hạ tầng, nên chạy được trong -short.
func redisDaDong(t *testing.T) *goredis.Client {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: addr, MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// goiQua gửi req qua l.Middleware() và trả status + handler phía trong có
// được gọi hay không.
func goiQua(l *Limiter, req *http.Request) (int, bool) {
	goi := false
	h := l.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		goi = true
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, goi
}

// rdb nil chỉ xảy ra khi test dựng router không có hạ tầng: cho qua, không log.
func TestMiddleware_RdbNil_ChoQuaKhongLog(t *testing.T) {
	var buf bytes.Buffer
	l := New(nil, 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)))
	for i := 0; i < 3; i++ {
		if code, goi := goiQua(l, httptest.NewRequest(http.MethodGet, "/x", nil)); code != http.StatusOK || !goi {
			t.Fatalf("lần %d: status=%d goi=%v, muốn 200 và gọi handler", i+1, code, goi)
		}
	}
	if buf.Len() != 0 {
		t.Errorf("rdb nil không được log gì, nhận:\n%s", buf.String())
	}
}

// Redis lỗi ⇒ fail-open, log warn (spec §7.3). Khớp ioredis: pipeline vẫn
// resolve, `results[1][1] ?? 0` ra 0 nên không bao giờ 429 vì Redis chết.
func TestMiddleware_RedisLoi_FailOpenVaLogWarn(t *testing.T) {
	var buf bytes.Buffer
	l := New(redisDaDong(t), 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)))
	for i := 0; i < 2; i++ {
		if code, goi := goiQua(l, httptest.NewRequest(http.MethodGet, "/x", nil)); code != http.StatusOK || !goi {
			t.Fatalf("lần %d: status=%d goi=%v, muốn 200 và gọi handler (fail-open)", i+1, code, goi)
		}
	}
	if !strings.Contains(buf.String(), `"level":"WARN"`) {
		t.Errorf("Redis lỗi phải log warn, nhận:\n%s", buf.String())
	}
}

// Request mirror return NGAY, không chạm Redis: với Redis đã đóng, không có
// log warn nào nghĩa là không lệnh nào được gửi.
func TestMiddleware_Mirror_KhongChamRedis(t *testing.T) {
	var buf bytes.Buffer
	l := New(redisDaDong(t), 1, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil)))
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req = req.WithContext(mirror.With(req.Context()))
	if code, goi := goiQua(l, req); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}
	if buf.Len() != 0 {
		t.Errorf("request mirror không được chạm Redis, nhưng có log:\n%s", buf.String())
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/httpx/ -run TestClientIP`
Expected: FAIL (build failed): `internal/platform/httpx/clientip_test.go:49:14: undefined: ClientIP`

Run: `go test ./internal/platform/ratelimit/`
Expected: FAIL (build failed):
````
internal/platform/ratelimit/ratelimit_test.go:31:13: undefined: Message
internal/platform/ratelimit/ratelimit_test.go:55:16: undefined: Limiter
internal/platform/ratelimit/ratelimit_test.go:69:7: undefined: New
internal/platform/ratelimit/ratelimit_test.go:84:7: undefined: New
internal/platform/ratelimit/ratelimit_test.go:99:7: undefined: New
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit [build failed]
````

#### Bước 2 — integration test trên Redis thật, rồi cài đặt

- [ ] **Step 3: Viết integration test và cài đặt**

Tạo `internal/platform/ratelimit/ratelimit_integration_test.go`. Mọi key nằm dưới một path có hậu tố ngẫu nhiên, vì nhiều agent chạy song song trên cùng Redis. Test tự dọn bằng `t.Cleanup`.

````go
package ratelimit

// Integration test trên Redis THẬT — cùng instance, cùng DB index với NestJS
// (không mock). Đặt cạnh package (không ở test/integration) vì hai lẽ:
//   - test cần field chưa export (l.now) để cố định thời điểm và kiểm score
//     chính xác từng mili giây;
//   - test import internal/platform/mirror, mà test/arch (spec §4.3) chỉ cho
//     platform/middleware, platform/obs, platform/ratelimit và cmd/api import.
// `make test-int` phủ ./internal/... nên test này chạy cùng test/integration.
//
// Mọi key đều nằm dưới một path có hậu tố ngẫu nhiên: nhiều agent/test chạy
// song song trên cùng Redis, và key rate_limit:* của NestJS thật không bao giờ
// bị đụng tới.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// redisThat nối Redis THẬT theo config thật. Skip khi -short, Fatal khi thiếu
// env (cùng quy ước test/integration/helper_test.go).
func redisThat(t *testing.T) (*goredis.Client, *config.Config) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("REDIS_HOST") == "" {
		t.Fatal("REDIS_HOST chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	rdb := appredis.New(cfg)
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("nối Redis: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, cfg
}

func hauTo(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return hex.EncodeToString(b)
}

// pathRieng trả một path không route nào của NestJS dùng, có hậu tố ngẫu nhiên.
func pathRieng(t *testing.T) string {
	return "/api/v1/__go-ratelimit-test-" + hauTo(t) + "/tree"
}

// donKey xoá keys khi test xong.
func donKey(t *testing.T, rdb *goredis.Client, keys ...string) {
	t.Helper()
	t.Cleanup(func() { _ = rdb.Del(context.Background(), keys...).Err() })
}

func loggerBo() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func yeuCau(path, remoteAddr string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = remoteAddr
	return r
}

// Pipeline khớp rate-limit.guard.ts:41-54: ZREMRANGEBYSCORE key 0 now-window
// (bao gồm cả mép) → ZCARD → ZADD key now "<now>-<6 ký tự base36>" → EXPIRE
// key ceil(window/1000)+1.
func TestLimiter_PipelineZSETVaTTL(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	path := pathRieng(t)
	key := appredis.Keys.RateLimit("192.0.2.10", path)
	donKey(t, rdb, key)

	now := clock.NowUTC().Truncate(time.Millisecond)
	ms := now.UnixMilli()
	l := New(rdb, 100, 60*time.Second, loggerBo())
	l.now = func() time.Time { return now }

	if err := rdb.ZAdd(ctx, key,
		goredis.Z{Score: float64(ms - 60000 - 1), Member: "ngoai-cua-so"},
		goredis.Z{Score: float64(ms - 60000), Member: "dung-mep-cua-so"},
		goredis.Z{Score: float64(ms - 59999), Member: "trong-cua-so"},
	).Err(); err != nil {
		t.Fatalf("điền sẵn ZSET: %v", err)
	}

	if code, goi := goiQua(l, yeuCau(path, "192.0.2.10:5555")); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}

	zs, err := rdb.ZRangeWithScores(ctx, key, 0, -1).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(zs) != 2 {
		t.Fatalf("ZSET = %v, muốn đúng 2 phần tử (trong-cua-so + request vừa rồi)", zs)
	}
	if zs[0].Member != "trong-cua-so" || int64(zs[0].Score) != ms-59999 {
		t.Errorf("phần tử cũ còn lại = %v, muốn trong-cua-so @ %d", zs[0], ms-59999)
	}
	memberMoi := regexp.MustCompile(fmt.Sprintf(`^%d-[0-9a-z]{6}$`, ms))
	if m, _ := zs[1].Member.(string); !memberMoi.MatchString(m) || int64(zs[1].Score) != ms {
		t.Errorf("phần tử mới = %v, muốn member khớp %s và score %d", zs[1], memberMoi, ms)
	}

	pttl, err := rdb.PTTL(ctx, key).Result()
	if err != nil {
		t.Fatal(err)
	}
	if pttl <= 60*time.Second || pttl > 61*time.Second {
		t.Errorf("PTTL = %v, muốn trong (60s, 61s] (EXPIRE ceil(60000/1000)+1 = 61)", pttl)
	}
}

// Quyết định theo ZCARD đọc TRƯỚC ZADD: count >= max ⇒ 429 đúng message, và
// request bị 429 VẪN được ZADD (giống Nest, khảo sát KS-R1).
func TestLimiter_DuNguong_Tra429VanZADD(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	path := pathRieng(t)
	key := appredis.Keys.RateLimit("192.0.2.11", path)
	donKey(t, rdb, key)

	ms := clock.NowUTC().UnixMilli()
	if err := rdb.ZAdd(ctx, key,
		goredis.Z{Score: float64(ms - 2000), Member: "a"},
		goredis.Z{Score: float64(ms - 1000), Member: "b"},
	).Err(); err != nil {
		t.Fatalf("điền sẵn ZSET: %v", err)
	}
	l := New(rdb, 3, 60*time.Second, loggerBo())

	// ZCARD = 2 < 3 ⇒ qua; ZSET lên 3.
	if code, goi := goiQua(l, yeuCau(path, "192.0.2.11:1")); code != http.StatusOK || !goi {
		t.Fatalf("request thứ 3: status=%d goi=%v, muốn 200", code, goi)
	}

	// ZCARD = 3 >= 3 ⇒ 429, handler không chạy.
	goi := false
	h := l.Middleware()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { goi = true }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, yeuCau(path, "192.0.2.11:1"))
	if rec.Code != http.StatusTooManyRequests || goi {
		t.Fatalf("request thứ 4: status=%d goi=%v, muốn 429 và không gọi handler", rec.Code, goi)
	}
	want := `{"success":false,"data":null,"msg":"Quá nhiều request. Vui lòng thử lại sau 60 giây."}`
	if got := rec.Body.String(); got != want {
		t.Errorf("body 429:\n got %s\nwant %s", got, want)
	}
	var env map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Errorf("body 429 không phải JSON: %v", err)
	}

	if n, err := rdb.ZCard(ctx, key).Result(); err != nil || n != 4 {
		t.Errorf("ZCARD sau 429 = %d (err %v), muốn 4 — request bị 429 vẫn phải ZADD", n, err)
	}
}

// Spec §4.4, §9.4: request mirror không tạo key rate_limit:* nào.
func TestLimiter_Mirror_KhongTaoKey(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	hau := hauTo(t)
	path := "/api/v1/__go-ratelimit-test-" + hau + "/tree"
	l := New(rdb, 100, 60*time.Second, loggerBo())

	req := yeuCau(path, "192.0.2.12:1")
	req.Header.Set("X-Forwarded-For", "203.0.113.12")
	req = req.WithContext(mirror.With(req.Context()))
	if code, goi := goiQua(l, req); code != http.StatusOK || !goi {
		t.Fatalf("status=%d goi=%v, muốn 200 và gọi handler", code, goi)
	}

	var thay []string
	iter := rdb.Scan(ctx, 0, "rate_limit:*"+hau+"*", 1000).Iterator()
	for iter.Next(ctx) {
		thay = append(thay, iter.Val())
	}
	if err := iter.Err(); err != nil {
		t.Fatal(err)
	}
	if len(thay) > 0 {
		donKey(t, rdb, thay...)
		t.Errorf("request mirror tạo key: %v", thay)
	}
}

// testClaims khớp JwtPayload của jwt-auth.guard.ts:8-14.
type testClaims struct {
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	jwt.RegisteredClaims
}

// dangNhapGia tạo session:{sid} thật trong Redis và ký access token bằng
// JWT_SECRET thật, để authn.Verifier THẬT gắn user vào context.
func dangNhapGia(t *testing.T, rdb *goredis.Client, cfg *config.Config, sub string) string {
	t.Helper()
	sid := "go-ratelimit-test-sid-" + hauTo(t)
	key := appredis.Keys.Session(sid)
	if err := rdb.Set(context.Background(), key, "1", time.Minute).Err(); err != nil {
		t.Fatalf("tạo session: %v", err)
	}
	donKey(t, rdb, key)
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, testClaims{
		Role: "USER", SID: sid, TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sub,
			ExpiresAt: jwt.NewNumericDate(clock.NowUTC().Add(time.Hour)),
		},
	}).SignedString([]byte(cfg.JWTSecret))
	if err != nil {
		t.Fatalf("ký token: %v", err)
	}
	return raw
}

// Subject: có user (đã qua authn) thì user.ID, không thì httpx.ClientIP — phần
// tử PHẢI NHẤT của XFF (rate-limit.guard.ts:25-27,41).
func TestLimiter_Subject_UserIDHoacIP(t *testing.T) {
	rdb, cfg := redisThat(t)
	ctx := context.Background()
	l := New(rdb, 100, 60*time.Second, loggerBo())

	t.Run("không user: IP phải nhất của XFF", func(t *testing.T) {
		path := pathRieng(t)
		keyIP := appredis.Keys.RateLimit("203.0.113.77", path)
		keyTrai := appredis.Keys.RateLimit("198.51.100.1", path)
		keySocket := appredis.Keys.RateLimit("10.0.0.1", path)
		donKey(t, rdb, keyIP, keyTrai, keySocket)

		req := yeuCau(path, "10.0.0.1:1")
		req.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.77")
		if code, _ := goiQua(l, req); code != http.StatusOK {
			t.Fatalf("status=%d, muốn 200", code)
		}
		if n, _ := rdb.Exists(ctx, keyIP).Result(); n != 1 {
			t.Errorf("thiếu key %s", keyIP)
		}
		if n, _ := rdb.Exists(ctx, keyTrai, keySocket).Result(); n != 0 {
			t.Errorf("có key theo IP trái nhất/socket — subject sai")
		}
	})

	t.Run("có user: user.ID", func(t *testing.T) {
		path := pathRieng(t)
		userID := "go-ratelimit-test-user-" + hauTo(t)
		keyUser := appredis.Keys.RateLimit(userID, path)
		keyIP := appredis.Keys.RateLimit("203.0.113.78", path)
		donKey(t, rdb, keyUser, keyIP)

		token := dangNhapGia(t, rdb, cfg, userID)
		h := authn.NewVerifier(cfg, rdb).Middleware()(l.Middleware()(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })))
		req := yeuCau(path, "10.0.0.1:1")
		req.Header.Set("X-Forwarded-For", "203.0.113.78")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s, muốn 200", rec.Code, rec.Body.String())
		}
		if n, _ := rdb.Exists(ctx, keyUser).Result(); n != 1 {
			t.Errorf("thiếu key %s", keyUser)
		}
		if n, _ := rdb.Exists(ctx, keyIP).Result(); n != 0 {
			t.Errorf("có key theo IP %s dù request đã có user", keyIP)
		}
	})
}

// Key dùng r.URL.EscapedPath() (req.path thô của Express). StripSlashes của
// chi chỉ đổi RoutePath, không đổi r.URL, nên /tree/ có key RIÊNG dù cùng
// route với /tree — giống Nest.
func TestLimiter_PathCoGachCheoCuoi_KeyRieng(t *testing.T) {
	rdb, _ := redisThat(t)
	ctx := context.Background()
	path := pathRieng(t)
	keyKhong := appredis.Keys.RateLimit("192.0.2.13", path)
	keyCo := appredis.Keys.RateLimit("192.0.2.13", path+"/")
	donKey(t, rdb, keyKhong, keyCo)

	l := New(rdb, 100, 60*time.Second, loggerBo())
	r := chi.NewRouter()
	r.Use(chimw.StripSlashes)
	r.With(l.Middleware()).Get(path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	for _, p := range []string{path, path + "/"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, yeuCau(p, "192.0.2.13:1"))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status=%d, muốn 200 (StripSlashes phải route được)", p, rec.Code)
		}
	}
	for _, k := range []string{keyKhong, keyCo} {
		if n, err := rdb.ZCard(ctx, k).Result(); err != nil || n != 1 {
			t.Errorf("ZCARD %s = %d (err %v), muốn 1", k, n, err)
		}
	}
}
````

Tạo `internal/platform/httpx/clientip.go`:

````go
package httpx

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP mô phỏng req.ip của Express với `trust proxy = 1` (BE/main.ts:52),
// spec SP1 §7.2. Đã đọc nguồn proxy-addr@2.0.7 và forwarded@0.2.0:
//  1. Node gộp các dòng X-Forwarded-For lặp bằng ", ".
//  2. forwarded tách theo ",", chỉ cắt dấu cách 0x20 (KHÔNG cắt tab) và bỏ
//     phần tử rỗng.
//  3. trust = 1 nghĩa là chỉ tin một hop (socket), nên kết quả là phần tử PHẢI
//     NHẤT của XFF.
//  4. Không còn phần tử nào thì trả địa chỉ socket, ở đây là host của
//     r.RemoteAddr.
//
// Tuyệt đối không dùng middleware.RealIP của chi: nó ưu tiên True-Client-IP
// và X-Real-IP rồi mới tới phần tử TRÁI nhất của XFF, vừa khác Nest vừa bị giả
// mạo được (khảo sát KS-R4).
//
// Ca đã biết (chỉ gặp ở dev, vì ingress luôn ghi XFF): không có XFF thì Node
// trả dạng IPv4-mapped "::ffff:1.2.3.4", Go trả "1.2.3.4".
func ClientIP(r *http.Request) string {
	if vals := r.Header.Values("X-Forwarded-For"); len(vals) > 0 {
		parts := strings.Split(strings.Join(vals, ", "), ",")
		for i := len(parts) - 1; i >= 0; i-- {
			if p := strings.Trim(parts[i], " "); p != "" {
				return p
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
````

Tạo `internal/platform/ratelimit/ratelimit.go`:

````go
// Package ratelimit port nguyên RateLimitGuard của NestJS
// (common/guards/rate-limit.guard.ts), spec SP1 §7.3.
//
// Hai backend dùng CHUNG key trên CHUNG Redis trong cửa sổ strangler, nên key,
// lệnh và quyết định phải khớp từng chi tiết: lệch một ký tự trong key là hai
// bên đếm hai bucket khác nhau; lệch thứ tự ZCARD/ZADD là lệch ngưỡng 429.
package ratelimit

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// Limiter là sliding window trên Redis sorted set, một ZSET cho mỗi
// (subject, path).
type Limiter struct {
	rdb    *goredis.Client
	max    int
	window time.Duration
	logger *slog.Logger
	now    func() time.Time // mặc định clock.NowUTC; test cố định được
}

// New dựng Limiter. max/window lấy từ RATE_LIMIT_MAX/RATE_LIMIT_WINDOW_MS
// (config). SP1 chưa có route nào dùng @RateLimit override nên chưa có tham số
// override theo route.
func New(rdb *goredis.Client, max int, window time.Duration, logger *slog.Logger) *Limiter {
	if logger == nil {
		logger = slog.Default()
	}
	return &Limiter{rdb: rdb, max: max, window: window, logger: logger, now: clock.NowUTC}
}

// windowSec = Math.ceil(windowMs / 1000) (rate-limit.guard.ts:37).
func windowSec(window time.Duration) int64 {
	ms := window.Milliseconds()
	sec := ms / 1000
	if ms%1000 > 0 {
		sec++
	}
	return sec
}

// Message khớp nguyên văn thông báo 429 của rate-limit.guard.ts:57.
func Message(window time.Duration) string {
	return fmt.Sprintf("Quá nhiều request. Vui lòng thử lại sau %d giây.", windowSec(window))
}

const base36 = "0123456789abcdefghijklmnopqrstuvwxyz"

// hauToNgauNhien thay `Math.random().toString(36).slice(2, 8)`: 6 ký tự
// base36 để member ZSET không trùng khi hai request cùng mili giây. (Bản JS
// hiếm khi ra ít hơn 6 ký tự; member chỉ cần duy nhất, không ai đọc nó.)
func hauToNgauNhien() string {
	var b [6]byte
	for i := range b {
		b[i] = base36[rand.IntN(len(base36))]
	}
	return string(b[:])
}

// Middleware port canActivate của RateLimitGuard:
//   - Subject: authn.UserFrom có user thì user.ID, không thì httpx.ClientIP.
//     Route public không qua authn nên luôn dùng IP, giống jwt-auth.guard.ts:35
//     return trước khi gán req.user.
//   - Key: redis.Keys.RateLimit(subject, r.URL.EscapedPath()) — req.path thô
//     của Express. StripSlashes của chi không đổi r.URL nên "/x/" có key riêng.
//   - MỘT pipeline (không MULTI, như ioredis pipeline()): ZREMRANGEBYSCORE key
//     0 now-window → ZCARD → ZADD now "<now>-<6 ký tự>" → EXPIRE
//     ceil(window/1000)+1. Quyết định theo ZCARD đọc TRƯỚC ZADD, nên request
//     bị 429 vẫn được ghi.
//
// Các nhánh cho qua:
//   - mirror.Is: return ngay, không chạm Redis (spec §4.4);
//   - rdb nil: chỉ khi test dựng router không hạ tầng; không log;
//   - Redis lỗi: log warn rồi quyết định với ZCARD = 0, khớp ioredis
//     `results[1][1] ?? 0` (khảo sát KS-R1) — tức fail-open.
func (l *Limiter) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if l.rdb == nil || mirror.Is(ctx) {
				next.ServeHTTP(w, r)
				return
			}

			subject := httpx.ClientIP(r)
			if u, ok := authn.UserFrom(ctx); ok {
				subject = u.ID
			}
			path := r.URL.EscapedPath()
			key := appredis.Keys.RateLimit(subject, path)

			nowMs := l.now().UnixMilli()
			windowStart := nowMs - l.window.Milliseconds()
			member := strconv.FormatInt(nowMs, 10) + "-" + hauToNgauNhien()

			pipe := l.rdb.Pipeline()
			pipe.ZRemRangeByScore(ctx, key, "0", strconv.FormatInt(windowStart, 10))
			card := pipe.ZCard(ctx, key)
			pipe.ZAdd(ctx, key, goredis.Z{Score: float64(nowMs), Member: member})
			pipe.Expire(ctx, key, time.Duration(windowSec(l.window)+1)*time.Second)
			if _, err := pipe.Exec(ctx); err != nil {
				l.logger.WarnContext(ctx, "rate limit: Redis lỗi, cho qua (fail-open)",
					slog.String("path", path), slog.Any("error", err))
			}

			count := card.Val()
			if card.Err() != nil {
				count = 0 // results[1][1] ?? 0
			}
			if count >= int64(l.max) {
				httpx.WriteErr(w, http.StatusTooManyRequests, Message(l.window))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `gofmt -l internal/ && go vet ./internal/platform/ratelimit/ && go test ./internal/platform/httpx/ ./internal/platform/ratelimit/ -short -count=1`
Expected: không có output từ gofmt/vet, rồi:
````
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/httpx
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit
````
(5 test integration `--- SKIP` với `bỏ qua integration test ở chế độ -short`.)

Run: `set -a && . ./.env && set +a && go test ./internal/platform/ratelimit/ -count=1 -v`
Expected:
````
--- PASS: TestLimiter_PipelineZSETVaTTL (0.01s)
--- PASS: TestLimiter_DuNguong_Tra429VanZADD (0.00s)
--- PASS: TestLimiter_Mirror_KhongTaoKey (0.00s)
--- PASS: TestLimiter_Subject_UserIDHoacIP (0.00s)
    --- PASS: TestLimiter_Subject_UserIDHoacIP/không_user:_IP_phải_nhất_của_XFF (0.00s)
    --- PASS: TestLimiter_Subject_UserIDHoacIP/có_user:_user.ID (0.00s)
--- PASS: TestLimiter_PathCoGachCheoCuoi_KeyRieng (0.00s)
--- PASS: TestMessage_KhopNest (0.00s)
--- PASS: TestMiddleware_RdbNil_ChoQuaKhongLog (0.00s)
--- PASS: TestMiddleware_RedisLoi_FailOpenVaLogWarn (0.00s)
--- PASS: TestMiddleware_Mirror_KhongChamRedis (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit
````
(`TestMiddleware_RedisLoi_FailOpenVaLogWarn` có in dòng `redis: … connection refused` của go-redis. Đó là log của thư viện, không phải lỗi.)

Kiểm răng (đã chạy khi soạn plan, không bắt buộc). Hai đợt đột biến, mỗi đợt áp cùng lúc rồi hoàn tác:
- Đợt 1: bỏ nhánh `mirror.Is`, và ZREMRANGEBYSCORE dùng cận mở `"(" + windowStart`. Kết quả 3 test đỏ:
  - `TestLimiter_Mirror_KhongTaoKey` (`request mirror tạo key: [rate_limit:203.0.113.12:…]`);
  - `TestMiddleware_Mirror_KhongChamRedis`;
  - `TestLimiter_PipelineZSETVaTTL` (còn phần tử `dung-mep-cua-so`).
- Đợt 2: ZADD trước ZCARD, EXPIRE bỏ `+1`, subject = `r.RemoteAddr`. Kết quả 5 test đỏ.

- [ ] **Step 5: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && make test-int
git add internal/platform/httpx/clientip.go internal/platform/httpx/clientip_test.go \
  internal/platform/ratelimit/ratelimit.go internal/platform/ratelimit/ratelimit_test.go \
  internal/platform/ratelimit/ratelimit_integration_test.go
git commit -F - <<'EOF'
feat(ratelimit): httpx.ClientIP theo trust proxy = 1 và port RateLimitGuard

Spec SP1 §7.2, §7.3.
- httpx.ClientIP: nối mọi dòng XFF bằng ", ", tách theo ",", chỉ cắt dấu
  cách, bỏ phần tử rỗng, lấy phần tử PHẢI NHẤT; không có thì host của
  RemoteAddr. Đã đối chiếu với proxy-addr@2.0.7 + forwarded@0.2.0 chạy thật
  trên Node. Không dùng middleware.RealIP của chi.
- internal/platform/ratelimit: subject user.ID hoặc ClientIP, key
  rate_limit:<subject>:<EscapedPath>, một pipeline ZREMRANGEBYSCORE → ZCARD →
  ZADD → EXPIRE ceil(window/1000)+1, quyết định theo ZCARD trước ZADD.
  Mirror return ngay; rdb nil cho qua; Redis lỗi log warn rồi coi ZCARD = 0.
- Integration trên Redis thật (key có hậu tố ngẫu nhiên): ZSET/TTL và mép
  cửa sổ, 429 đúng message và vẫn ZADD, mirror không tạo key, subject userId
  và IP, /tree/ có key riêng sau StripSlashes.

RED: package chưa có (build failed). Đột biến (bỏ nhánh mirror, ZREMRANGE
không gồm mép, ZADD trước ZCARD, subject = RemoteAddr) đều làm test đỏ.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make test-int` có `ok  	github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit` (lúc viết plan: 202 dòng `--- PASS`, 1 `--- SKIP`). Nếu NestJS tắt, xem ghi chú `RUN_CROSS_BACKEND` ở Task 1 Step 6.

---

### Task 4: `internal/platform/guard`

Spec §7.4, thứ tự ADR-001: JWT → RateLimit. `Protected()` đặt authn **ngoài** Limiter. Vì vậy request 401 không bao giờ tới Limiter và không ZADD (KS-R1: "Request 401 thì không ghi"). Request qua được authn thì Limiter thấy user và dùng `user.ID` làm subject. `Public()` chỉ có Limiter: route `@Public()` của Nest không gán `req.user` (`jwt-auth.guard.ts:35`), nên subject luôn là IP.

**Files:**
- Create: `internal/platform/guard/guard.go`
- Test: `internal/platform/guard/guard_test.go` (unit, không hạ tầng)
- Test: `internal/platform/guard/guard_integration_test.go` (Redis thật)

**Interfaces:**
- Consumes: `authn.NewVerifier(cfg, rdb) *authn.Verifier`, `(*authn.Verifier).Middleware()` (SP0); `ratelimit.New`, `(*ratelimit.Limiter).Middleware()` (Task 3).
- Produces:
  ````go
  // package guard (internal/platform/guard)
  type Set struct {
  	Verifier *authn.Verifier
  	Limiter  *ratelimit.Limiter
  }
  func (s Set) Public() func(http.Handler) http.Handler    // Limiter.Middleware()
  func (s Set) Protected() func(http.Handler) http.Handler // Verifier.Middleware() rồi Limiter.Middleware() (authn NGOÀI)
  ````
  Mỗi route trong `Mount` bọc bằng **đúng một** trong hai. Package `guard` không có trong allowlist import `mirror`, và test của nó không cần `mirror`.

- [ ] **Step 1: Viết test đỏ**

Tạo `internal/platform/guard/guard_test.go`. Thứ tự guard được đo mà không cần hạ tầng: Limiter trỏ vào một Redis đã đóng, nên nếu Limiter chạy thì nó log warn, còn không có log nghĩa là Limiter không chạy.

````go
package guard

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

// redisDaDong trả client trỏ vào một cổng vừa đóng: mọi lệnh lỗi ngay. Limiter
// chạm Redis ⇒ log warn (fail-open); không log ⇒ Limiter không chạy. Nhờ vậy
// thứ tự guard được đo mà không cần hạ tầng.
func redisDaDong(t *testing.T) *goredis.Client {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: addr, MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// setVaLog dựng Set với Verifier thật (Redis nil: request thiếu/hỏng token bị
// từ chối trước khi Verifier chạm Redis) và Limiter trên Redis đã đóng.
func setVaLog(t *testing.T) (Set, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	return Set{
		Verifier: authn.NewVerifier(&config.Config{JWTSecret: "test-secret"}, nil),
		Limiter:  ratelimit.New(redisDaDong(t), 100, time.Minute, slog.New(slog.NewJSONHandler(&buf, nil))),
	}, &buf
}

func goi(mw func(http.Handler) http.Handler, auth string) (*httptest.ResponseRecorder, bool) {
	vao := false
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		vao = true
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/x", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, vao
}

func msg(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("body không phải envelope: %v; body=%s", err, rec.Body.String())
	}
	return env.Msg
}

// ADR-001: JWT chạy TRƯỚC RateLimit. Request bị 401 không bao giờ tới
// Limiter, nên không ZADD (khảo sát KS-R1: "Request 401 thì không ghi").
func TestProtected_401TruocRateLimit(t *testing.T) {
	for name, tc := range map[string]struct{ auth, msg string }{
		"thiếu token": {"", "Token không tồn tại"},
		"token rác":   {"Bearer rac", "Token không hợp lệ"},
	} {
		t.Run(name, func(t *testing.T) {
			s, log := setVaLog(t)
			rec, vao := goi(s.Protected(), tc.auth)
			if rec.Code != http.StatusUnauthorized || vao {
				t.Fatalf("status=%d vao=%v, muốn 401 và không gọi handler", rec.Code, vao)
			}
			if got := msg(t, rec); got != tc.msg {
				t.Errorf("msg = %q, muốn %q", got, tc.msg)
			}
			if log.Len() != 0 {
				t.Errorf("Limiter đã chạy (chạm Redis) dù authn trả 401:\n%s", log.String())
			}
		})
	}
}

// Public() = đúng Limiter: không chạy authn (token rác không bị 401), và
// Limiter thật sự chạy (chạm Redis đã đóng ⇒ warn, fail-open ⇒ 200).
func TestPublic_ChiRateLimit(t *testing.T) {
	s, log := setVaLog(t)
	rec, vao := goi(s.Public(), "Bearer rac")
	if rec.Code != http.StatusOK || !vao {
		t.Fatalf("status=%d vao=%v, muốn 200 — route public không qua authn", rec.Code, vao)
	}
	if !strings.Contains(log.String(), `"level":"WARN"`) {
		t.Errorf("Public() không chạy Limiter (không có warn Redis lỗi):\n%s", log.String())
	}
}
````

Tạo `internal/platform/guard/guard_integration_test.go`:

````go
package guard

// Integration test trên Redis THẬT (không mock): thứ tự guard đo bằng chính
// key Limiter ghi. Đặt cạnh package, cùng lẽ với
// internal/platform/ratelimit/ratelimit_integration_test.go. Mọi key nằm dưới
// path có hậu tố ngẫu nhiên vì nhiều agent chạy song song trên cùng Redis.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

func redisThat(t *testing.T) (*goredis.Client, *config.Config) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("REDIS_HOST") == "" {
		t.Fatal("REDIS_HOST chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	rdb := appredis.New(cfg)
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("nối Redis: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, cfg
}

func hauTo(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return hex.EncodeToString(b)
}

// keysCuaPath trả mọi key rate_limit:* có chứa hậu tố hau, và dọn chúng khi
// test xong.
func keysCuaPath(t *testing.T, rdb *goredis.Client, hau string) []string {
	t.Helper()
	ctx := context.Background()
	var keys []string
	iter := rdb.Scan(ctx, 0, "rate_limit:*"+hau+"*", 1000).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		t.Fatal(err)
	}
	if len(keys) > 0 {
		t.Cleanup(func() { _ = rdb.Del(context.Background(), keys...).Err() })
	}
	return keys
}

type testClaims struct {
	Role      string `json:"role"`
	SID       string `json:"sid"`
	TokenType string `json:"tokenType"`
	jwt.RegisteredClaims
}

// dangNhapGia tạo session:{sid} thật và ký access token bằng JWT_SECRET thật.
func dangNhapGia(t *testing.T, rdb *goredis.Client, cfg *config.Config, sub string) string {
	t.Helper()
	sid := "go-guard-test-sid-" + hauTo(t)
	key := appredis.Keys.Session(sid)
	if err := rdb.Set(context.Background(), key, "1", time.Minute).Err(); err != nil {
		t.Fatalf("tạo session: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, testClaims{
		Role: "USER", SID: sid, TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sub,
			ExpiresAt: jwt.NewNumericDate(clock.NowUTC().Add(time.Hour)),
		},
	}).SignedString([]byte(cfg.JWTSecret))
	if err != nil {
		t.Fatalf("ký token: %v", err)
	}
	return raw
}

func setThat(rdb *goredis.Client, cfg *config.Config) Set {
	return Set{
		Verifier: authn.NewVerifier(cfg, rdb),
		Limiter:  ratelimit.New(rdb, 100, 60*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))),
	}
}

func goiThat(mw func(http.Handler) http.Handler, path, auth string) *httptest.ResponseRecorder {
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = "10.0.0.1:1"
	req.Header.Set("X-Forwarded-For", "203.0.113.90")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// 401 xảy ra trước rate limit: không có key rate_limit:* nào được tạo.
func TestProtected_401KhongZADD(t *testing.T) {
	rdb, cfg := redisThat(t)
	s := setThat(rdb, cfg)
	for name, auth := range map[string]string{"thiếu token": "", "token rác": "Bearer rac"} {
		t.Run(name, func(t *testing.T) {
			hau := hauTo(t)
			rec := goiThat(s.Protected(), "/api/v1/__go-guard-test-"+hau, auth)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d, muốn 401", rec.Code)
			}
			if keys := keysCuaPath(t, rdb, hau); len(keys) > 0 {
				t.Errorf("request 401 vẫn ZADD: %v", keys)
			}
		})
	}
}

// Protected() chạy authn NGOÀI RateLimit: Limiter thấy user nên key theo
// user.ID, không theo IP. Đảo thứ tự thì Limiter chạy trước khi có user và
// key sẽ theo IP.
func TestProtected_AuthnTruocRateLimit(t *testing.T) {
	rdb, cfg := redisThat(t)
	s := setThat(rdb, cfg)
	hau := hauTo(t)
	path := "/api/v1/__go-guard-test-" + hau
	userID := "go-guard-test-user-" + hau

	rec := goiThat(s.Protected(), path, "Bearer "+dangNhapGia(t, rdb, cfg, userID))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s, muốn 200", rec.Code, rec.Body.String())
	}
	keys := keysCuaPath(t, rdb, hau)
	if want := appredis.Keys.RateLimit(userID, path); len(keys) != 1 || keys[0] != want {
		t.Errorf("key = %v, muốn đúng [%s]", keys, want)
	}
}

// Public() không chạy authn: kể cả gửi token hợp lệ, subject vẫn là IP — giống
// jwt-auth.guard.ts:35 return trước khi gán req.user cho route @Public.
func TestPublic_LuonDungIP(t *testing.T) {
	rdb, cfg := redisThat(t)
	s := setThat(rdb, cfg)
	hau := hauTo(t)
	path := "/api/v1/__go-guard-test-" + hau

	rec := goiThat(s.Public(), path, "Bearer "+dangNhapGia(t, rdb, cfg, "go-guard-test-user-"+hau))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, muốn 200", rec.Code)
	}
	keys := keysCuaPath(t, rdb, hau)
	if want := appredis.Keys.RateLimit("203.0.113.90", path); len(keys) != 1 || keys[0] != want {
		t.Errorf("key = %v, muốn đúng [%s]", keys, want)
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/platform/guard/`
Expected: FAIL (build failed):
````
internal/platform/guard/guard_integration_test.go:107:55: undefined: Set
internal/platform/guard/guard_integration_test.go:108:9: undefined: Set
internal/platform/guard/guard_test.go:39:30: undefined: Set
internal/platform/guard/guard_test.go:42:9: undefined: Set
FAIL	github.com/ddevtk/flash-sale-golang/internal/platform/guard [build failed]
````

- [ ] **Step 3: Cài đặt**

Tạo `internal/platform/guard/guard.go`:

````go
// Package guard gom chồng guard theo route (spec SP1 §7.4), đúng thứ tự
// ADR-001: JWT → RateLimit → (TokenBucket, FeatureFlag, CSRF: thêm ở lát hoặc
// SP sau).
//
// Mỗi route trong Mount phải bọc bằng ĐÚNG MỘT trong hai: Public() hoặc
// Protected(). NestJS áp JwtAuthGuard và RateLimitGuard làm APP_GUARD toàn cục
// (app.module.ts:133-134); Go gắn theo route, nên 404 do không khớp route
// không đi qua guard và không ZADD — giống Nest (routes-resolver.js:72-82).
package guard

import (
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)

type Set struct {
	Verifier *authn.Verifier
	Limiter  *ratelimit.Limiter
}

// Public cho route @Public() của Nest: chỉ RateLimit. JwtAuthGuard của Nest
// return true trước khi gán req.user (jwt-auth.guard.ts:35), nên subject rate
// limit của route public luôn là IP — Go không chạy authn ở đây là đúng điều đó.
func (s Set) Public() func(http.Handler) http.Handler {
	return s.Limiter.Middleware()
}

// Protected: authn NGOÀI, RateLimit trong. Request bị 401 không bao giờ tới
// Limiter nên không ZADD; request qua authn thì Limiter thấy user và dùng
// user.ID làm subject.
func (s Set) Protected() func(http.Handler) http.Handler {
	jwt := s.Verifier.Middleware()
	rl := s.Limiter.Middleware()
	return func(next http.Handler) http.Handler {
		return jwt(rl(next))
	}
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/platform/guard/ -short -v`
Expected: `TestProtected_401TruocRateLimit` (2 subtest) và `TestPublic_ChiRateLimit` PASS; 3 test integration SKIP; `ok  	github.com/ddevtk/flash-sale-golang/internal/platform/guard`.

Run: `set -a && . ./.env && set +a && go test ./internal/platform/guard/ -count=1 -v`
Expected:
````
--- PASS: TestProtected_401KhongZADD (0.00s)
    --- PASS: TestProtected_401KhongZADD/thiếu_token (0.00s)
    --- PASS: TestProtected_401KhongZADD/token_rác (0.00s)
--- PASS: TestProtected_AuthnTruocRateLimit (0.00s)
--- PASS: TestPublic_LuonDungIP (0.00s)
--- PASS: TestProtected_401TruocRateLimit (0.00s)
    --- PASS: TestProtected_401TruocRateLimit/thiếu_token (0.00s)
    --- PASS: TestProtected_401TruocRateLimit/token_rác (0.00s)
--- PASS: TestPublic_ChiRateLimit (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/platform/guard
````

Kiểm răng (khuyến nghị, rồi hoàn tác): đổi `return jwt(rl(next))` thành `return rl(jwt(next))` thì 7 test đỏ, trong đó có:
````
guard_integration_test.go:139: request 401 vẫn ZADD: [rate_limit:203.0.113.90:/api/v1/__go-guard-test-…]
guard_integration_test.go:161: key = [rate_limit:203.0.113.90:/api/v1/__go-guard-test-…], muốn đúng [rate_limit:go-guard-test-user-…:/api/v1/__go-guard-test-…]
guard_test.go:91: Limiter đã chạy (chạm Redis) dù authn trả 401:
````

- [ ] **Step 5: Cổng + commit**

````bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && make test-int
git add internal/platform/guard/guard.go internal/platform/guard/guard_test.go internal/platform/guard/guard_integration_test.go
git commit -F - <<'EOF'
feat(guard): guard.Set — Public() = RateLimit, Protected() = authn rồi RateLimit

Spec SP1 §7.4, thứ tự ADR-001 (JWT → RateLimit). authn đứng NGOÀI: request
401 không tới Limiter nên không ZADD; request qua authn thì Limiter dùng
user.ID. Public() không chạy authn nên subject luôn là IP, giống
jwt-auth.guard.ts:35.

Test:
- unit (không hạ tầng): Limiter trên Redis đã đóng — 401 không để lại log
  warn nào (Limiter không chạy); Public() với token rác vẫn 200 và có warn.
- integration trên Redis thật: 401 không tạo key rate_limit:*; token hợp lệ
  qua Protected() tạo key theo user.ID; qua Public() tạo key theo IP.

RED: package chưa có (build failed). Đột biến đảo thứ tự rl(jwt(next)) làm
7 test đỏ.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make test-int` có `ok  	github.com/ddevtk/flash-sale-golang/internal/platform/guard` (lúc viết plan: 211 dòng `--- PASS`, 1 `--- SKIP`).

---

### Task 5: Router — `StripSlashes`, `GetHead`, health đường dẫn đầy đủ, `guards()`

Spec §7.5 (P5 của spec gốc, và KS-R6) và §7.4.
- `buildMux` đăng ký `middleware.StripSlashes` và `middleware.GetHead` của chi **sau** `obs.Middleware()`. Middleware cấp mux chạy trước bước so route.
- Express `strict:false` nhận **một** dấu `/` cuối. Hai dấu, hoặc `//` giữa path, vẫn 404.
- Express chạy handler GET cho HEAD.
- `health.Mount` bỏ `r.Route("/health")` (ADR-004 §6 chỉ giữ nó tới khi xong P5).
- `guards(d)` dựng `guard.Set` cho các module domain dùng từ Task 16.

Golden NestJS cho HEAD và cho path có `/` cuối **chưa có**, vì NestJS không chạy. Test ở đây khoá **hành vi Go**; Task 17 chụp golden từng route.

**Files:**
- Modify: `cmd/api/wire.go` (import, thêm `guards`, `buildMux`: `r.Use` và comment trong `r.Route("/api/v1")`)
- Modify: `internal/health/module.go` (`Mount`)
- Modify: `cmd/api/router_test.go` (`publicRoutes`, import, test mới trước `assertViolations`)

**Interfaces:**
- Consumes: `guard.Set` (Task 4), `ratelimit.New` (Task 3), `authn.NewVerifier` (SP0), `config.Config.RateLimitMax/RateLimitWindowMS` (Task 1).
- Produces:
  ````go
  // cmd/api/wire.go
  func guards(d routerDeps) guard.Set // Verifier: authn.NewVerifier(d.Cfg, d.Redis); Limiter: ratelimit.New(d.Redis, d.Cfg.RateLimitMax, time.Duration(d.Cfg.RateLimitWindowMS)*time.Millisecond, d.Logger)
  // buildMux: r.Use(d.Obs.Middleware(), chimw.StripSlashes, chimw.GetHead) — đúng thứ tự này
  ````
  `chi.Walk` giờ in `GET /api/v1/health` (không còn `GET /api/v1/health/`). Task 16 gọi `mountCatalog(r, d, guards(d))` bên trong `r.Route("/api/v1", …)`.

#### Bước 1 — test

- [ ] **Step 1: Viết test đỏ**

(a) `publicRoutes`: key của `legacy()` đổi thành `GET /api/v1/health`. Ở bản cũ, comment chen giữa map chia nó thành hai nhóm căn cột. Bỏ comment đó thì gofmt căn lại cả dòng `metrics`, nên khối thay gồm luôn dòng đó. Trong `cmd/api/router_test.go`, thay:

````go
	"GET /api/v1/health/ready": "health/health.controller.ts:48 @Public() ready()",
	// NestJS: GET /api/v1/health. chi.Walk in "/health/" vì health mount
	// bằng r.Route("/health") + Get("/") — giữ nguyên tới P5 (ADR-004 §6).
	"GET /api/v1/health/": "health/health.controller.ts:81 @Public() legacy()",
	"GET /api/v1/metrics": "observability/metrics.controller.ts:22 @Public() — Prometheus scraper không có JWT",
````

bằng:

````go
	"GET /api/v1/health/ready": "health/health.controller.ts:48 @Public() ready()",
	"GET /api/v1/health":       "health/health.controller.ts:81 @Public() legacy()",
	"GET /api/v1/metrics":      "observability/metrics.controller.ts:22 @Public() — Prometheus scraper không có JWT",
````

(b) Import: Trong `cmd/api/router_test.go`, thay:

````go
import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)
````

bằng:

````go
import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)
````

(c) Test mới, chèn ngay trước `assertViolations`: Trong `cmd/api/router_test.go`, thay:

````go
// assertViolations: got phải có đúng len(want) phần tử, phần tử i chứa
````

bằng:

````go
// ---------------------------------------------------------------------------
// (d) StripSlashes + GetHead (spec SP1 §7.5). Golden NestJS cho HEAD và cho
// path có "/" cuối CHƯA có (NestJS không chạy lúc viết test này) — các test
// dưới đây khoá HÀNH VI GO; Task 17 chụp golden từng route và so thật.

// depsKhongSanSang: Readiness đã lật ⇒ Ready() trả 503 ngay ở nhánh
// short-circuit, không chạm Pool/Redis/MQ/ES (nil). Nhờ vậy /health và
// /health/ready gọi được mà không cần hạ tầng.
func depsKhongSanSang() routerDeps {
	d := testDeps()
	d.Readiness.MarkNotReady()
	return d
}

func goiRouter(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

// Express strict:false nhận MỘT dấu "/" cuối (router@2.2.0 layer.js:86-90,
// path-to-regexp trailing: true). StripSlashes ở buildMux phải cho mọi route
// health trả y hệt khi có "/" cuối: cùng status, cùng body, cùng Cache-Control.
func TestRouter_GachCheoCuoi_GiongKhongGachCheo(t *testing.T) {
	h := buildRouter(depsKhongSanSang())
	for _, p := range []string{"/api/v1/health/live", "/api/v1/health/ready", "/api/v1/health"} {
		t.Run(p, func(t *testing.T) {
			goc := goiRouter(h, http.MethodGet, p)
			if goc.Code == http.StatusNotFound {
				t.Fatalf("GET %s = 404 — route phải tồn tại: %s", p, goc.Body.String())
			}
			coGach := goiRouter(h, http.MethodGet, p+"/")
			if coGach.Code != goc.Code || coGach.Body.String() != goc.Body.String() {
				t.Errorf("GET %s/ = %d %s\nGET %s  = %d %s", p, coGach.Code, coGach.Body.String(), p, goc.Code, goc.Body.String())
			}
			if a, b := coGach.Header().Get("Cache-Control"), goc.Header().Get("Cache-Control"); a != b {
				t.Errorf("Cache-Control khác nhau: có / = %q, không / = %q", a, b)
			}
		})
	}
}

// Hai dấu "/" cuối, hoặc "//" giữa path, KHÔNG khớp route ở Express
// (đã chạy path-to-regexp của router@2.2.0 với sensitive:false, end:true,
// trailing:true: "/api/v1/health/live//", "/api/v1//health/live",
// "//api/v1/health/live" đều không khớp) ⇒ 404 "Cannot GET <originalUrl>".
// Hành vi chi đo được: StripSlashes chỉ cắt đúng MỘT dấu, nên cả ba đều 404
// với đúng envelope đó. Test này xanh cả TRƯỚC khi thêm StripSlashes — nó
// chặn việc "chuẩn hoá quá tay" (RedirectSlashes, CleanPath) sau này.
func TestRouter_HaiGachCheo_404(t *testing.T) {
	h := buildRouter(testDeps())
	for _, p := range []string{"/api/v1/health/live//", "/api/v1//health/live", "//api/v1/health/live"} {
		t.Run(p, func(t *testing.T) {
			rec := goiRouter(h, http.MethodGet, p)
			want := `{"success":false,"data":null,"msg":"Cannot GET ` + p + `"}`
			if rec.Code != http.StatusNotFound || rec.Body.String() != want {
				t.Errorf("GET %s = %d %s\nmuốn 404 %s", p, rec.Code, rec.Body.String(), want)
			}
		})
	}
}

// Express chạy handler GET cho HEAD (router@2.2.0 route.js:64-66,111-113);
// chi thì không, và 405 bị ép thành 404 — lỗi SP0 "HEAD /health/* trả 404"
// (khảo sát KS-R6). GetHead ở buildMux sửa điều đó. Đo qua server THẬT
// (httptest.NewServer) vì chính net/http mới là thứ bỏ thân response của HEAD;
// ResponseRecorder vẫn ghi thân.
func TestRouter_HeadHealthLive_200ThanRong(t *testing.T) {
	srv := httptest.NewServer(buildRouter(testDeps()))
	defer srv.Close()
	for _, p := range []string{"/api/v1/health/live", "/api/v1/health/live/"} {
		t.Run(p, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodHead, srv.URL+p, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Errorf("HEAD %s = %d, muốn 200", p, resp.StatusCode)
			}
			if len(body) != 0 {
				t.Errorf("HEAD %s có thân %q, muốn rỗng", p, body)
			}
			// Chạy ĐÚNG handler GET: có Cache-Control của @HealthCheck() và
			// Content-Type JSON của envelope.
			if got := resp.Header.Get("Cache-Control"); got != "no-cache, no-store, must-revalidate" {
				t.Errorf("Cache-Control = %q — HEAD không chạy handler GET", got)
			}
			if got := resp.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			t.Logf("HEAD %s: Content-Length=%q", p, resp.Header.Get("Content-Length"))
		})
	}
}

// redisDaDong: client trỏ vào cổng vừa đóng — Redis lỗi thật, không cần hạ
// tầng. Limiter fail-open với ZCARD = 0.
func redisDaDong(t *testing.T) *goredis.Client {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: addr, MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// guards() dựng Verifier và Limiter từ config + Redis của routerDeps. Nối dây
// max/window kiểm KHÔNG cần hạ tầng: Redis đã đóng ⇒ fail-open với ZCARD = 0,
// và RATE_LIMIT_MAX = 0 ⇒ 0 >= 0 ⇒ 429 (Nest cũng vậy với limit 0). Message
// mang số giây từ RATE_LIMIT_WINDOW_MS = 1500 ⇒ "2 giây"; quên
// *time.Millisecond thì ra "0 giây".
func TestGuards_DungTuConfigVaRedisCuaDeps(t *testing.T) {
	d := testDeps()
	d.Cfg.JWTSecret = "test-secret"
	d.Cfg.RateLimitMax = 0
	d.Cfg.RateLimitWindowMS = 1500
	d.Redis = redisDaDong(t)
	g := guards(d)

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	rec := goiRouter(g.Protected()(ok), http.MethodGet, "/x")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("Protected() không token = %d, muốn 401", rec.Code)
	}
	rec = goiRouter(g.Public()(ok), http.MethodGet, "/x")
	want := `{"success":false,"data":null,"msg":"Quá nhiều request. Vui lòng thử lại sau 2 giây."}`
	if rec.Code != http.StatusTooManyRequests || rec.Body.String() != want {
		t.Errorf("Public() = %d %s\nmuốn 429 %s", rec.Code, rec.Body.String(), want)
	}
}

// assertViolations: got phải có đúng len(want) phần tử, phần tử i chứa
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `gofmt -l cmd/ && go test ./cmd/api/`
Expected: gofmt không in gì; FAIL (build failed): `cmd/api/router_test.go:655:7: undefined: guards`

#### Bước 2 — `guards()`

- [ ] **Step 3a: Thêm `guards()`**

Import (chưa có `chimw`: thêm nó bây giờ thì Go báo "imported and not used"): Trong `cmd/api/wire.go`, thay:

````go
import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/health"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
)
````

bằng:

````go
import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/health"
	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
)
````

Trong `cmd/api/wire.go`, thay:

````go
// buildRouter trả handler hoàn chỉnh cho http.Server: middleware.Base bọc
````

bằng:

````go
// guards dựng bộ guard dùng chung cho mọi module (spec SP1 §7.4): Verifier
// và Limiter dùng CÙNG Redis client (cùng DB index với NestJS) và config của
// routerDeps. Module domain nhận guard.Set qua wire_<ctx>.go và bọc MỖI route
// trong Mount bằng đúng một trong Public()/Protected().
//
// Dựng không dial gì: d.Redis nil (router_test) thì Limiter cho qua.
func guards(d routerDeps) guard.Set {
	return guard.Set{
		Verifier: authn.NewVerifier(d.Cfg, d.Redis),
		Limiter: ratelimit.New(d.Redis, d.Cfg.RateLimitMax,
			time.Duration(d.Cfg.RateLimitWindowMS)*time.Millisecond, d.Logger),
	}
}

// buildRouter trả handler hoàn chỉnh cho http.Server: middleware.Base bọc
````

- [ ] **Step 3b: Chạy test, thấy đỏ đúng lý do của phần route**

Run: `go test ./cmd/api/`
Expected: `TestGuards_DungTuConfigVaRedisCuaDeps` và `TestRouter_HaiGachCheo_404` đã xanh. `TestRouter_HaiGachCheo_404` xanh từ trước: nó chặn việc chuẩn hoá quá tay, không phải hành vi mới. Còn lại FAIL:
````
--- FAIL: TestRouter_RouteKhongPublicTra401 (0.00s)
    router_test.go:355: 4 route chi, 3 public, 1 route không public được gọi không token
    router_test.go:360: GET /api/v1/health/ (gọi GET /api/v1/health/ không token): status 500, muốn 401 — route không public phải gắn authn.Verifier.Middleware(), hoặc thêm vào publicRoutes kèm bằng chứng @Public() bên NestJS
    router_test.go:363: publicRoutes có "GET /api/v1/health" nhưng router không có route này — xoá mục thừa
--- FAIL: TestRouter_GachCheoCuoi_GiongKhongGachCheo (0.00s)
    --- FAIL: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health/live (0.00s)
        router_test.go:560: GET /api/v1/health/live/ = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/health/live/"}
        router_test.go:563: Cache-Control khác nhau: có / = "", không / = "no-cache, no-store, must-revalidate"
    --- FAIL: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health/ready (0.00s)
        router_test.go:560: GET /api/v1/health/ready/ = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/health/ready/"}
        router_test.go:563: Cache-Control khác nhau: có / = "", không / = "no-cache, no-store, must-revalidate"
--- FAIL: TestRouter_HeadHealthLive_200ThanRong (0.00s)
    --- FAIL: TestRouter_HeadHealthLive_200ThanRong//api/v1/health/live (0.00s)
        router_test.go:611: HEAD /api/v1/health/live = 404, muốn 200
        router_test.go:619: Cache-Control = "" — HEAD không chạy handler GET
    --- FAIL: TestRouter_HeadHealthLive_200ThanRong//api/v1/health/live/ (0.00s)
        router_test.go:611: HEAD /api/v1/health/live/ = 404, muốn 200
        router_test.go:619: Cache-Control = "" — HEAD không chạy handler GET
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api
````
(`status 500` ở dòng 360: `/api/v1/health/` gọi `Ready` với `Pool` nil, handler panic và `Recover` trả 500. Test chỉ cần thấy route đó không nằm trong `publicRoutes`.)

#### Bước 3 — `StripSlashes`, `GetHead`, health

- [ ] **Step 3c: Cài đặt**

(a) `wire.go`, import `chimw`: Trong `cmd/api/wire.go`, thay:

````go
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
````

bằng:

````go
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
````

(b) `wire.go`, `buildMux`: Trong `cmd/api/wire.go`, thay:

````go
// observability.
func buildMux(d routerDeps) *chi.Mux {
	r := chi.NewRouter()
	r.Use(d.Obs.Middleware())
````

bằng:

````go
// observability.
//
// StripSlashes và GetHead của chi (spec SP1 §7.5) đứng SAU obs. Middleware
// cấp mux chạy TRƯỚC bước so route, nên cả hai đều có tác dụng:
//   - StripSlashes (P5 của spec gốc): Express strict:false nhận MỘT dấu "/"
//     cuối. Nó chỉ đổi RoutePath, KHÔNG đổi r.URL — nên 404 vẫn in
//     originalUrl, và key rate limit (r.URL.EscapedPath) của "/x/" vẫn khác
//     "/x", đều giống Nest. Hai dấu "/" cuối vẫn 404, cũng giống Nest.
//   - GetHead: Express chạy handler GET cho HEAD; chi thì không (và 405 bị ép
//     thành 404) — sửa lỗi SP0 "HEAD /health/* trả 404".
func buildMux(d routerDeps) *chi.Mux {
	r := chi.NewRouter()
	r.Use(d.Obs.Middleware(), chimw.StripSlashes, chimw.GetHead)
````

(c) `wire.go`, comment trong `r.Route("/api/v1")`: Trong `cmd/api/wire.go`, thay:

````go
	r.Route("/api/v1", func(r chi.Router) {
		// health GIỮ r.Route("/health") tới khi xong P5 (trailing slash) —
		// ADR-004 §6. Module mới mount bằng ĐƯỜNG DẪN ĐẦY ĐỦ (ADR-004 §3 ý 4).
		health.New(health.Deps{
````

bằng:

````go
	r.Route("/api/v1", func(r chi.Router) {
		// Mọi module mount bằng ĐƯỜNG DẪN ĐẦY ĐỦ (ADR-004 §3 ý 4), kể cả
		// health từ khi P5 (StripSlashes ở trên) xong.
		health.New(health.Deps{
````

(d) `internal/health/module.go`: Trong `internal/health/module.go`, thay:

````go
// Mount gắn 3 route health vào r: /health/live, /health/ready, và alias
// /health (tương thích ngược, khớp legacy() của NestJS — trỏ cùng handler
// với /health/ready).
func (m *Module) Mount(r chi.Router) {
	r.Route("/health", func(r chi.Router) {
		r.Get("/live", m.h.Live)
		r.Get("/ready", m.h.Ready)
		r.Get("/", m.h.Ready) // alias tương thích ngược, khớp legacy() của NestJS
	})
}
````

bằng:

````go
// Mount gắn 3 route health vào r bằng ĐƯỜNG DẪN ĐẦY ĐỦ (ADR-004 §3 ý 4):
// /health/live, /health/ready, và alias /health (tương thích ngược, khớp
// legacy() của NestJS — trỏ cùng handler với /health/ready). Dấu "/" cuối
// (/health/, /health/live/) do StripSlashes ở cmd/api/wire.go lo.
func (m *Module) Mount(r chi.Router) {
	r.Get("/health/live", m.h.Live)
	r.Get("/health/ready", m.h.Ready)
	r.Get("/health", m.h.Ready) // alias tương thích ngược, khớp legacy() của NestJS
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `gofmt -l cmd internal && go test ./cmd/api/ -count=1 -v`
Expected: mọi test PASS, trong đó:
````
--- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health/live (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health/ready (0.00s)
    --- PASS: TestRouter_GachCheoCuoi_GiongKhongGachCheo//api/v1/health (0.00s)
--- PASS: TestRouter_HaiGachCheo_404 (0.00s)
    --- PASS: TestRouter_HaiGachCheo_404//api/v1/health/live// (0.00s)
    --- PASS: TestRouter_HaiGachCheo_404//api/v1//health/live (0.00s)
    --- PASS: TestRouter_HaiGachCheo_404///api/v1/health/live (0.00s)
    router_test.go:624: HEAD /api/v1/health/live: Content-Length="162"
    router_test.go:624: HEAD /api/v1/health/live/: Content-Length="162"
--- PASS: TestRouter_HeadHealthLive_200ThanRong (0.00s)
--- PASS: TestGuards_DungTuConfigVaRedisCuaDeps (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api
````
`TestRouter_KhopGoldenNestJS_KhongCanHaTang` (3 golden) và `TestRouter_WalkThayMoiRuleShadowGo*` vẫn xanh.

Hành vi chi đã đo, cần ghi lại:
- `StripSlashes` cắt **đúng một** dấu `/`, và chỉ đổi `rctx.RoutePath`, **không** đổi `r.URL`. Vì vậy 404 vẫn in `originalUrl` (`Cannot GET /api/v1/health/live//`). Key rate limit của `/x/` cũng vẫn khác `/x` (Task 3 `TestLimiter_PathCoGachCheoCuoi_KeyRieng`).
- HEAD qua `GetHead` chạy handler GET. `net/http` bỏ thân và tự đặt `Content-Length` bằng độ dài thân GET (162).

- [ ] **Step 5: Cổng + commit**

````bash
go build ./... && make lint && make test
git add cmd/api/wire.go cmd/api/router_test.go internal/health/module.go
git commit -F - <<'EOF'
feat(api): StripSlashes + GetHead ở buildMux, health mount đường dẫn đầy đủ, guards()

Spec SP1 §7.4, §7.5.
- buildMux: r.Use(obs, chimw.StripSlashes, chimw.GetHead). StripSlashes chỉ
  đổi RoutePath, không đổi r.URL (404 vẫn in originalUrl, key rate limit của
  "/x/" vẫn riêng). GetHead chạy handler GET cho HEAD, sửa lỗi SP0
  "HEAD /health/* trả 404".
- health.Mount dùng /health/live, /health/ready, /health (ADR-004 §3 ý 4);
  publicRoutes đổi "GET /api/v1/health/" thành "GET /api/v1/health".
- guards(d) dựng guard.Set từ config + Redis của routerDeps; module domain
  nhận nó ở Task 16.

Test (khoá hành vi Go; golden NestJS cho HEAD và "/" cuối chụp ở Task 17):
- "/" cuối cho live/ready/health trả y hệt không "/".
- "/api/v1/health/live//", "/api/v1//health/live", "//api/v1/health/live"
  → 404 "Cannot GET <path>" (đối chiếu path-to-regexp của router@2.2.0:
  cả ba không khớp).
- HEAD /api/v1/health/live(/) qua server thật: 200, thân rỗng, có
  Cache-Control của handler GET.
- guards(): RATE_LIMIT_MAX/WINDOW_MS nối đúng (429 "sau 2 giây").

RED: HEAD 404, "/" cuối 404, publicRoutes "GET /api/v1/health" thừa.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
````
Expected: `make test` mọi package `ok` (18 package có test, 0 FAIL).

---

### Task 6: P1 — `Rewrite` thay `Director`, proxy trong suốt với XFF

Proxy đứng sau ingress và phải **trong suốt** với `X-Forwarded-For` (S8): Go lấy IP client là phần tử phải nhất của XFF, nên proxy không được nối IP của chính nó như `Director` mặc định của `NewSingleHostReverseProxy` vẫn làm. Đổi cả hai reverse proxy (Nest, Go) sang `Rewrite` dựng bằng một hàm chung; vì trước khi gọi `Rewrite` net/http xoá `Forwarded`/`X-Forwarded-*` và các tham số query không parse được, còn `SetURL` đổi `Host`, nên `Rewrite` chép lại ba thứ đó từ `pr.In` (spec §5 P1).

**Files:**
- Modify: `internal/proxy/proxy.go` (import `slices`; `New` dùng `newReverseProxy`; thêm `forwardedHeaders`, `newReverseProxy`)
- Create/Test: `internal/proxy/proxy_rewrite_test.go`

**Interfaces:**
- Consumes: `func New(table *Table, nestURL, goURL string, diff Differ, logger *slog.Logger) (*Proxy, error)` (chưa đổi ở task này); helper test sẵn có trong `internal/proxy/proxy_test.go`: `silentLogger()`, `tableWithMode(t, yaml)`, `newRecordingUpstream(body)` (`seen chan *http.Request`).
- Produces: `func newReverseProxy(target *url.URL) *httputil.ReverseProxy` (nội bộ; Task 7 thêm tham số `mirrorSecret`); helper test `var cacMode []Mode`, `type upstreamNhan struct{ ten string; req *http.Request }`, `func quaProxy(t *testing.T, mode Mode, req *http.Request) []upstreamNhan` (Task 7 dùng lại).

- [ ] **Step 1: Viết test đỏ**

Tạo `internal/proxy/proxy_rewrite_test.go`, mỗi gạch đầu dòng của spec §5 P1 một test, mỗi test chạy ở cả ba mode (ở mode shadow kiểm cả request của Nest lẫn bản mirror):

```go
package proxy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

// upstreamNhan là request một upstream đã nhận, kèm tên để báo lỗi: "nest",
// "go", hoặc "mirror" (bản sao Go nhận ở mode shadow).
type upstreamNhan struct {
	ten string
	req *http.Request
}

// cacMode là ba mode mà mọi luật P1 phải đúng: Nest và Go đều nhận request
// qua reverse proxy của proxy, bản mirror cũng vậy (spec §5 P1: "Áp dụng
// cho cả hai reverse proxy").
var cacMode = []Mode{ModeNest, ModeGo, ModeShadow}

// quaProxy dựng proxy với một rule "GET /api/v1/products" ở mode cho trước,
// gửi req qua đó và trả về các request upstream thật sự nhận được:
//   - mode nest: request của Nest;
//   - mode go: request của Go;
//   - mode shadow: request của Nest VÀ bản mirror của Go.
func quaProxy(t *testing.T, mode Mode, req *http.Request) []upstreamNhan {
	t.Helper()
	nestUp := newRecordingUpstream("nest-response")
	nest := httptest.NewServer(nestUp.handler())
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream("go-response")
	goSrv := httptest.NewServer(goUp.handler())
	t.Cleanup(goSrv.Close)

	tbl := tableWithMode(t, fmt.Sprintf(`- match: "GET /api/v1/products"
  mode: %s
- match: "*"
  mode: nest
`, mode))
	p, err := New(tbl, nest.URL, goSrv.URL, nil, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.ServeHTTP(httptest.NewRecorder(), req)

	var out []upstreamNhan
	cho := func(ten string, u *recordingUpstream) {
		t.Helper()
		select {
		case r := <-u.seen:
			out = append(out, upstreamNhan{ten: ten, req: r})
		case <-time.After(2 * time.Second):
			t.Fatalf("%s không nhận được request trong 2s", ten)
		}
	}
	switch mode {
	case ModeNest:
		cho("nest", nestUp)
	case ModeGo:
		cho("go", goUp)
	case ModeShadow:
		cho("nest", nestUp)
		cho("mirror", goUp)
	}
	return out
}

// TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte: proxy đứng sau ingress và
// phải TRONG SUỐT với X-Forwarded-For (S8, spec §5 P1). Go lấy IP client là
// phần tử phải nhất của XFF; nếu proxy nối IP của ingress vào cuối (hành vi
// mặc định của Director), mọi người dùng sau cùng một ingress sẽ chung một
// bucket rate limit. Kể cả khi request vào có NHIỀU dòng XFF, upstream phải
// nhận đúng các dòng đó, đúng thứ tự, không gộp, không nối thêm.
func TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte(t *testing.T) {
	want := []string{"203.0.113.7, 10.0.0.1", "198.51.100.9"}
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			req.Header["X-Forwarded-For"] = append([]string(nil), want...)
			for _, u := range quaProxy(t, mode, req) {
				if got := u.req.Header["X-Forwarded-For"]; !reflect.DeepEqual(got, want) {
					t.Errorf("%s nhận X-Forwarded-For = %q, muốn %q", u.ten, got, want)
				}
			}
		})
	}
}

// TestProxy_KhongCoXFF_UpstreamKhongCoXFF: request vào không có XFF thì
// upstream cũng không có. Director mặc định sẽ tự thêm IP của kết nối vào
// proxy (ở đây là 192.0.2.1 của httptest), tức là Go sẽ thấy IP của proxy
// thay vì "không biết".
func TestProxy_KhongCoXFF_UpstreamKhongCoXFF(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for _, u := range quaProxy(t, mode, req) {
				if got, co := u.req.Header["X-Forwarded-For"]; co {
					t.Errorf("%s nhận X-Forwarded-For = %q, muốn không có header này", u.ten, got)
				}
			}
		})
	}
}

// TestProxy_HostGiuNguyen: SetURL đổi Host sang host của target; proxy phải
// đặt lại Host gốc như NewSingleHostReverseProxy vẫn làm, vì upstream có
// thể dựa vào Host (URL tuyệt đối, cookie domain).
func TestProxy_HostGiuNguyen(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			req.Host = "shop.example.vn"
			for _, u := range quaProxy(t, mode, req) {
				if u.req.Host != "shop.example.vn" {
					t.Errorf("%s nhận Host = %q, muốn shop.example.vn", u.ten, u.req.Host)
				}
			}
		})
	}
}

// TestProxy_QueryKhongParseDuoc_ToiNguyenVan: trước khi gọi Rewrite,
// ReverseProxy xoá các tham số query Go không parse được (vd chứa ";").
// Express parse được chuỗi đó theo cách của nó, nên proxy phải chuyển
// nguyên văn chuỗi query cho upstream.
func TestProxy_QueryKhongParseDuoc_ToiNguyenVan(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products?a=1;b=2", nil)
			for _, u := range quaProxy(t, mode, req) {
				if u.req.URL.RawQuery != "a=1;b=2" {
					t.Errorf("%s nhận query = %q, muốn a=1;b=2", u.ten, u.req.URL.RawQuery)
				}
			}
		})
	}
}

// TestProxy_ForwardedProtoHost_GiuNguyen: Rewrite xoá cả Forwarded,
// X-Forwarded-Host và X-Forwarded-Proto. -Proto quyết định cookie `secure`
// ở luồng login (vẫn đi Nest), nên cả ba phải tới upstream nguyên văn.
func TestProxy_ForwardedProtoHost_GiuNguyen(t *testing.T) {
	want := map[string][]string{
		"Forwarded":         {"for=203.0.113.7;proto=https"},
		"X-Forwarded-Host":  {"shop.example.vn"},
		"X-Forwarded-Proto": {"https"},
	}
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for h, v := range want {
				req.Header[h] = append([]string(nil), v...)
			}
			for _, u := range quaProxy(t, mode, req) {
				for h, v := range want {
					if got := u.req.Header[h]; !reflect.DeepEqual(got, v) {
						t.Errorf("%s nhận %s = %q, muốn %q", u.ten, h, got, v)
					}
				}
			}
		})
	}
}
```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ -count=1 -run 'TestProxy_(XFFNhieuDong|KhongCoXFF|HostGiuNguyen|QueryKhongParseDuoc|ForwardedProtoHost)'`

Expected: FAIL ở hai test XFF — `Director` gộp các dòng XFF thành một và nối IP kết nối (`192.0.2.1` của httptest):

```
--- FAIL: TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte (0.01s)
    --- FAIL: TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte/nest (0.00s)
        proxy_rewrite_test.go:85: nest nhận X-Forwarded-For = ["203.0.113.7, 10.0.0.1, 198.51.100.9, 192.0.2.1"], muốn ["203.0.113.7, 10.0.0.1" "198.51.100.9"]
    --- FAIL: TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte/go (0.00s)
        proxy_rewrite_test.go:85: go nhận X-Forwarded-For = ["203.0.113.7, 10.0.0.1, 198.51.100.9, 192.0.2.1"], muốn ["203.0.113.7, 10.0.0.1" "198.51.100.9"]
    --- FAIL: TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte/shadow (0.00s)
        proxy_rewrite_test.go:85: nest nhận X-Forwarded-For = ["203.0.113.7, 10.0.0.1, 198.51.100.9, 192.0.2.1"], muốn ["203.0.113.7, 10.0.0.1" "198.51.100.9"]
        proxy_rewrite_test.go:85: mirror nhận X-Forwarded-For = ["203.0.113.7, 10.0.0.1, 198.51.100.9, 192.0.2.1"], muốn ["203.0.113.7, 10.0.0.1" "198.51.100.9"]
--- FAIL: TestProxy_KhongCoXFF_UpstreamKhongCoXFF (0.01s)
    --- FAIL: TestProxy_KhongCoXFF_UpstreamKhongCoXFF/nest (0.00s)
        proxy_rewrite_test.go:102: nest nhận X-Forwarded-For = ["192.0.2.1"], muốn không có header này
    --- FAIL: TestProxy_KhongCoXFF_UpstreamKhongCoXFF/go (0.00s)
        proxy_rewrite_test.go:102: go nhận X-Forwarded-For = ["192.0.2.1"], muốn không có header này
    --- FAIL: TestProxy_KhongCoXFF_UpstreamKhongCoXFF/shadow (0.00s)
        proxy_rewrite_test.go:102: nest nhận X-Forwarded-For = ["192.0.2.1"], muốn không có header này
        proxy_rewrite_test.go:102: mirror nhận X-Forwarded-For = ["192.0.2.1"], muốn không có header này
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy	0.035s
FAIL
```

`TestProxy_HostGiuNguyen`, `TestProxy_QueryKhongParseDuoc_ToiNguyenVan`, `TestProxy_ForwardedProtoHost_GiuNguyen` **xanh** với code cũ (`Director` giữ nguyên Host, query và các header này). Chúng khoá hồi quy của bước chuyển sang `Rewrite`: đã thử một `Rewrite` chỉ gọi `pr.SetURL(target)` thì cả ba cùng `TestProxy_XFFNhieuDong…` đều đỏ.

- [ ] **Step 3: Cài đặt**

`internal/proxy/proxy.go` — khối 1/2. Thay:

```go
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)
```

Bằng:

```go
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"sync"
	"time"
)
```

`internal/proxy/proxy.go` — khối 2/2. Thay:

```go
	}
	return &Proxy{
		table:  table,
		nest:   httputil.NewSingleHostReverseProxy(n),
		goRP:   httputil.NewSingleHostReverseProxy(g),
		diff:   diff,
		logger: logger,
	}, nil
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
```

Bằng:

```go
	}
	return &Proxy{
		table:  table,
		nest:   newReverseProxy(n),
		goRP:   newReverseProxy(g),
		diff:   diff,
		logger: logger,
	}, nil
}

// forwardedHeaders là bốn header chuyển tiếp mà ReverseProxy (chế độ
// Rewrite) xoá khỏi request đi ra TRƯỚC khi gọi Rewrite (go doc
// httputil.ReverseProxy, Go 1.25).
var forwardedHeaders = []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"}

// newReverseProxy là hàm dựng CHUNG cho mọi reverse proxy của Proxy: Nest,
// Go, và bản mirror (bản mirror đi qua reverse proxy phía Go) — spec §5 P1.
//
// Proxy đứng sau ingress và phải TRONG SUỐT (S8): Go lấy IP client là phần
// tử PHẢI NHẤT của X-Forwarded-For, nên proxy không được nối IP của chính
// nó vào như Director mặc định vẫn làm. Rewrite không nối gì, nhưng trước
// khi gọi Rewrite, net/http xoá forwardedHeaders và xoá các tham số query
// không parse được (vd chứa ";"), còn SetURL đổi Host sang host của target.
// Vì vậy phải chép lại cả ba thứ từ pr.In, nguyên văn:
//   - Host gốc (như NewSingleHostReverseProxy);
//   - chuỗi query gốc, kể cả phần Go không parse được mà Express thì có;
//   - từng dòng của mỗi header chuyển tiếp, đúng thứ tự, không gộp.
//
// slices.Clone: Rewrite không được sửa pr.In, nên Out không dùng chung mảng
// giá trị với In.
func newReverseProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = pr.In.Host
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			for _, h := range forwardedHeaders {
				if v, ok := pr.In.Header[h]; ok {
					pr.Out.Header[h] = slices.Clone(v)
				}
			}
		},
	}
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
```

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ -count=1 -v -run 'TestProxy_(XFFNhieuDong|KhongCoXFF|HostGiuNguyen|QueryKhongParseDuoc|ForwardedProtoHost)' 2>&1 | grep -E '^(--- |PASS|ok|FAIL)'`

Expected:

```
--- PASS: TestProxy_XFFNhieuDong_ToiUpstreamGiongTungByte (0.01s)
--- PASS: TestProxy_KhongCoXFF_UpstreamKhongCoXFF (0.00s)
--- PASS: TestProxy_HostGiuNguyen (0.00s)
--- PASS: TestProxy_QueryKhongParseDuoc_ToiNguyenVan (0.00s)
--- PASS: TestProxy_ForwardedProtoHost_GiuNguyen (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.030s
```

Run: `go test ./internal/proxy/ -count=1` → Expected: `ok  	github.com/ddevtk/flash-sale-golang/internal/proxy` (các test cũ vẫn xanh).

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add internal/proxy/proxy.go internal/proxy/proxy_rewrite_test.go
git commit -F - <<'EOF'
feat(proxy): P1 — Rewrite thay Director, trong suốt với XFF

Proxy đứng sau ingress; Go lấy IP client là phần tử phải nhất của
X-Forwarded-For (S8), nên proxy không được nối IP của chính nó như
Director mặc định. Nest, Go và bản mirror dùng chung newReverseProxy:
SetURL rồi chép lại từ request vào những gì net/http xoá trước Rewrite —
Host gốc, chuỗi query nguyên văn (kể cả `a=1;b=2`), và từng dòng của
Forwarded / X-Forwarded-For / -Host / -Proto.

Test theo từng gạch đầu dòng spec §5 P1, ở cả ba mode (nest, go, shadow
gồm cả bản mirror). RED với Director: XFF bị gộp một dòng và nối
192.0.2.1; không có XFF vào thì upstream vẫn nhận 192.0.2.1.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```
Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---
### Task 7: P2 + P3 + P4 — dấu mirror có bí mật, correlation dùng chung, gỡ header điều kiện

Spec §4.2 và §5 P2–P4. (P2) `X-Shadow-Mirror` client tự gửi bị xoá ở **mọi** mode; chỉ bản mirror ở mode shadow mang header, giá trị là bí mật `SHADOW_MIRROR_SECRET` (≥ 32 byte, thiếu thì proxy không dựng, `cmd/shadowproxy` exit 1). (P3) Ở mode shadow, request chưa có `X-Correlation-ID` được gắn `req-<uuid>` **trước khi** clone, nên Nest và bản mirror nhận cùng id. (P4) Ở mode shadow, gỡ `If-None-Match`/`If-Modified-Since` trước khi clone, để Nest không trả 304. P3 và P4 chỉ áp dụng khi request **thật sự được mirror** (sau chốt GET/HEAD và chốt kích thước body); nhánh rơi về Nest giữ nguyên request như mode nest.

**Files:**
- Modify: `internal/proxy/proxy.go` (import `fmt`, `github.com/google/uuid`; hằng `MirrorHeader`, `MinMirrorSecretLen`, `correlationHeader`, biến `conditionalHeaders`; field `Proxy.mirrorRP`; `New` nhận `mirrorSecret`; `newReverseProxy(target, mirrorSecret)`; `serveShadow` chuẩn bị request trước khi clone và gọi `mirrorRP`)
- Modify: `cmd/shadowproxy/main.go` (kiểm `SHADOW_MIRROR_SECRET` đầu `main`, truyền vào `proxy.New`)
- Modify: `internal/proxy/proxy_test.go`, `internal/proxy/proxy_rewrite_test.go` (lời gọi `New`)
- Create/Test: `internal/proxy/proxy_mirror_test.go`, `cmd/shadowproxy/main_test.go`

**Interfaces:**
- Consumes: `newReverseProxy(target *url.URL)` và helper `quaProxy`, `cacMode`, `upstreamNhan` (Task 6).
- Produces:
  - `const MirrorHeader = "X-Shadow-Mirror"` và `const MinMirrorSecretLen = 32` (package `proxy`; Task 16 thêm test `proxy.MirrorHeader == mirror.Header`).
  - `func New(table *Table, nestURL, goURL, mirrorSecret string, diff Differ, logger *slog.Logger) (*Proxy, error)` — trả lỗi khi `len(mirrorSecret) < MinMirrorSecretLen`, thông báo chỉ nêu độ dài.
  - Nội bộ: `const correlationHeader = "X-Correlation-ID"`, `func newReverseProxy(target *url.URL, mirrorSecret string) *httputil.ReverseProxy` (`""` = không phải bản mirror).
  - Helper test: `const testMirrorSecret`, `var reqUUID *regexp.Regexp` (Task 8, 9 dùng lại).
  - `cmd/shadowproxy`: `SHADOW_MIRROR_SECRET` thiếu hoặc < 32 byte ⇒ exit 1 trước cả khi nạp `routes.yaml`.

- [ ] **Step 1: Viết test đỏ**

(a) Tạo `internal/proxy/proxy_mirror_test.go`:

```go
package proxy

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// testMirrorSecret là bí mật dấu mirror cho test (≥ MinMirrorSecretLen byte).
const testMirrorSecret = "bi-mat-mirror-cho-test-0123456789abcdef"

// TestNew_BiMatMirrorNgan_BaoLoi: proxy không được dựng khi bí mật dấu
// mirror thiếu hoặc ngắn hơn MinMirrorSecretLen (spec §4.2 mục 4). Nếu
// proxy vẫn mirror với bí mật rỗng, Go (cũng bắt buộc có bí mật) sẽ không
// nhận ra bản mirror và âm thầm chạy mọi tác dụng phụ lần thứ hai.
func TestNew_BiMatMirrorNgan_BaoLoi(t *testing.T) {
	tbl := tableWithMode(t, `- match: "*"
  mode: nest
`)
	for _, secret := range []string{"", strings.Repeat("k", MinMirrorSecretLen-1)} {
		_, err := New(tbl, "http://nest.invalid", "http://go.invalid", secret, nil, silentLogger())
		if err == nil {
			t.Errorf("New với bí mật %d byte: err = nil, muốn lỗi", len(secret))
			continue
		}
		if secret != "" && strings.Contains(err.Error(), secret) {
			t.Errorf("thông báo lỗi lộ giá trị bí mật: %v", err)
		}
	}
	if _, err := New(tbl, "http://nest.invalid", "http://go.invalid",
		strings.Repeat("k", MinMirrorSecretLen), nil, silentLogger()); err != nil {
		t.Errorf("New với bí mật đúng %d byte: %v, muốn nil", MinMirrorSecretLen, err)
	}
}

// TestProxy_DauMirrorCuaClient_BiXoaOCaBaMode (P2): client gửi
// X-Shadow-Mirror, kể cả khi đoán trúng bí mật, thì header đó không tới
// upstream nào ở cả ba mode. Chỉ bản mirror mang header, và giá trị là bí
// mật của proxy, không phải giá trị client gửi.
func TestProxy_DauMirrorCuaClient_BiXoaOCaBaMode(t *testing.T) {
	for _, ca := range []struct{ ten, clientVal string }{
		{"gia-tri-la", "client-tu-dat"},
		{"doan-trung-bi-mat", testMirrorSecret},
	} {
		for _, mode := range cacMode {
			t.Run(ca.ten+"/"+string(mode), func(t *testing.T) {
				clientVal := ca.clientVal
				req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
				req.Header.Set(MirrorHeader, clientVal)
				for _, u := range quaProxy(t, mode, req) {
					got := u.req.Header[MirrorHeader]
					if u.ten == "mirror" {
						if !reflect.DeepEqual(got, []string{testMirrorSecret}) {
							t.Errorf("mirror nhận %s = %q, muốn đúng một giá trị là bí mật của proxy", MirrorHeader, got)
						}
						continue
					}
					if got != nil {
						t.Errorf("%s nhận %s = %q (client gửi %q), muốn không có header này",
							u.ten, MirrorHeader, got, clientVal)
					}
				}
			})
		}
	}
}

// TestProxy_ChiBanMirrorMangBiMat (P2): client không gửi dấu mirror. Chỉ bản
// mirror ở mode shadow mang bí mật. Nest (mọi mode) và Go ở mode go KHÔNG
// được mang: traffic thật ở mode go mà mang dấu thì Go sẽ bỏ rate limit cho
// người dùng thật.
func TestProxy_ChiBanMirrorMangBiMat(t *testing.T) {
	for _, mode := range cacMode {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for _, u := range quaProxy(t, mode, req) {
				got := u.req.Header[MirrorHeader]
				switch {
				case u.ten == "mirror" && !reflect.DeepEqual(got, []string{testMirrorSecret}):
					t.Errorf("mirror nhận %s = %q, muốn đúng bí mật", MirrorHeader, got)
				case u.ten != "mirror" && got != nil:
					t.Errorf("%s nhận %s = %q, muốn không có header này", u.ten, MirrorHeader, got)
				}
			}
		})
	}
}

var reqUUID = regexp.MustCompile(`^req-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// TestProxy_Shadow_SinhCorrelationDungChung (P3): request chưa có
// X-Correlation-ID thì proxy sinh "req-<uuid>" (cùng định dạng hai backend
// đang sinh) TRƯỚC khi clone, nên Nest và bản mirror nhận CÙNG một id. Nhờ
// vậy dòng kết quả của differ nối được với log của cả hai phía.
func TestProxy_Shadow_SinhCorrelationDungChung(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	seen := quaProxy(t, ModeShadow, req)
	nestID := seen[0].req.Header.Get(correlationHeader)
	mirrorID := seen[1].req.Header.Get(correlationHeader)
	if !reqUUID.MatchString(nestID) {
		t.Errorf("nest nhận %s = %q, muốn dạng req-<uuid>", correlationHeader, nestID)
	}
	if mirrorID != nestID {
		t.Errorf("mirror nhận %s = %q, nest nhận %q: muốn cùng một id", correlationHeader, mirrorID, nestID)
	}
}

// TestProxy_Shadow_GiuCorrelationCuaClient (P3): request đã có id thì cả hai
// bản đều nhận nguyên id đó, proxy không sinh id mới.
func TestProxy_Shadow_GiuCorrelationCuaClient(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	req.Header.Set(correlationHeader, "client-abc-123")
	for _, u := range quaProxy(t, ModeShadow, req) {
		if got := u.req.Header.Get(correlationHeader); got != "client-abc-123" {
			t.Errorf("%s nhận %s = %q, muốn client-abc-123", u.ten, correlationHeader, got)
		}
	}
}

// TestProxy_NestVaGo_KhongSinhCorrelation (P3): ngoài mode shadow proxy
// không đụng tới X-Correlation-ID; backend tự sinh như trước khi có proxy.
func TestProxy_NestVaGo_KhongSinhCorrelation(t *testing.T) {
	for _, mode := range []Mode{ModeNest, ModeGo} {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for _, u := range quaProxy(t, mode, req) {
				if got, co := u.req.Header[http.CanonicalHeaderKey(correlationHeader)]; co {
					t.Errorf("%s nhận %s = %q, muốn không có (proxy chỉ sinh ở mode shadow)",
						u.ten, correlationHeader, got)
				}
			}
		})
	}
}

// dieuKien là hai header quyết định req.fresh của Express (spec §5 P4).
var dieuKien = map[string]string{
	"If-None-Match":     `W/"5a-abc"`,
	"If-Modified-Since": "Sat, 19 Sep 2026 03:04:05 GMT",
}

// TestProxy_Shadow_GoHeaderDieuKien (P4): ở mode shadow cả Nest lẫn bản
// mirror đều KHÔNG nhận If-None-Match / If-Modified-Since. Nest mà trả 304
// thì không còn thân để so với Go (Go không phát ETag, S5).
func TestProxy_Shadow_GoHeaderDieuKien(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	for h, v := range dieuKien {
		req.Header.Set(h, v)
	}
	for _, u := range quaProxy(t, ModeShadow, req) {
		for h := range dieuKien {
			if got, co := u.req.Header[h]; co {
				t.Errorf("%s nhận %s = %q, muốn bị gỡ ở mode shadow", u.ten, h, got)
			}
		}
	}
}

// TestProxy_NestVaGo_GiuHeaderDieuKien (P4): ngoài mode shadow proxy giữ
// nguyên header điều kiện; trình duyệt vẫn được 304 như trước.
func TestProxy_NestVaGo_GiuHeaderDieuKien(t *testing.T) {
	for _, mode := range []Mode{ModeNest, ModeGo} {
		t.Run(string(mode), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			for h, v := range dieuKien {
				req.Header.Set(h, v)
			}
			for _, u := range quaProxy(t, mode, req) {
				for h, v := range dieuKien {
					if got := u.req.Header.Get(h); got != v {
						t.Errorf("%s nhận %s = %q, muốn %q", u.ten, h, got, v)
					}
				}
			}
		})
	}
}
```

(b) Tạo `cmd/shadowproxy/main_test.go`. Test chạy `main()` thật trong tiến trình con (cách duy nhất để quan sát `os.Exit`):

```go
package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// bienChayMain: khi biến này bằng "1", TestShadowproxy_BiMatMirror chạy
// main() thật trong tiến trình con — cách duy nhất để quan sát os.Exit.
const bienChayMain = "SHADOWPROXY_TEST_CHAY_MAIN"

// TestShadowproxy_BiMatMirror: SHADOW_MIRROR_SECRET bắt buộc, tối thiểu 32
// byte (spec §4.2 mục 4). Thiếu hay ngắn hơn thì tiến trình exit 1 NGAY, trước
// cả khi nạp routes.yaml, và log không bao giờ chứa giá trị bí mật. Ca đủ 32
// byte chứng minh bước kiểm cho qua: tiến trình đi tiếp tới routes.yaml (trỏ
// vào file không tồn tại nên dừng ở đó, không mở cổng nào).
func TestShadowproxy_BiMatMirror(t *testing.T) {
	if os.Getenv(bienChayMain) == "1" {
		main()
		return
	}
	cases := []struct {
		ten, secret, muonLog, khongMuonLog string
	}{
		{"thieu", "", "SHADOW_MIRROR_SECRET", "nạp routes.yaml"},
		{"31 byte", strings.Repeat("k", 31), "SHADOW_MIRROR_SECRET", "nạp routes.yaml"},
		{"du 32 byte", strings.Repeat("k", 32), "nạp routes.yaml", "SHADOW_MIRROR_SECRET"},
	}
	for _, tc := range cases {
		t.Run(tc.ten, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestShadowproxy_BiMatMirror$")
			// Biến trùng khoá: exec dùng giá trị CUỐI, nên các dòng dưới đè
			// SHADOW_MIRROR_SECRET có sẵn trong môi trường của người chạy.
			cmd.Env = append(os.Environ(),
				bienChayMain+"=1",
				"SHADOW_MIRROR_SECRET="+tc.secret,
				"ROUTES_FILE="+filepath.Join(t.TempDir(), "khong-ton-tai.yaml"),
			)
			out, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("err = %v, muốn exit 1; output:\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.muonLog) {
				t.Errorf("log thiếu %q; output:\n%s", tc.muonLog, out)
			}
			if strings.Contains(string(out), tc.khongMuonLog) {
				t.Errorf("log không được chứa %q; output:\n%s", tc.khongMuonLog, out)
			}
			if tc.secret != "" && strings.Contains(string(out), tc.secret) {
				t.Errorf("log lộ giá trị bí mật; output:\n%s", out)
			}
		})
	}
}
```

(c) Các lời gọi `New` sẵn có truyền thêm bí mật:

```bash
sed -i 's/New(tbl, nest.URL, goSrv.URL, nil, silentLogger())/New(tbl, nest.URL, goSrv.URL, testMirrorSecret, nil, silentLogger())/' internal/proxy/proxy_test.go internal/proxy/proxy_rewrite_test.go
grep -c 'testMirrorSecret, nil, silentLogger()' internal/proxy/proxy_test.go internal/proxy/proxy_rewrite_test.go
```

Expected:

```
internal/proxy/proxy_test.go:8
internal/proxy/proxy_rewrite_test.go:1
```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ -count=1`

Expected: FAIL build — hằng và chữ ký mới chưa có (trích 10 lỗi đầu):

```
# github.com/ddevtk/flash-sale-golang/internal/proxy [github.com/ddevtk/flash-sale-golang/internal/proxy.test]
internal/proxy/proxy_mirror_test.go:23:58: undefined: MinMirrorSecretLen
internal/proxy/proxy_mirror_test.go:24:79: too many arguments in call to New
	have (*Table, string, string, string, nil, *slog.Logger)
	want (*Table, string, string, Differ, *slog.Logger)
internal/proxy/proxy_mirror_test.go:34:23: undefined: MinMirrorSecretLen
internal/proxy/proxy_mirror_test.go:34:49: too many arguments in call to New
	have (*Table, string, string, string, nil, *slog.Logger)
	want (*Table, string, string, Differ, *slog.Logger)
internal/proxy/proxy_mirror_test.go:35:66: undefined: MinMirrorSecretLen
internal/proxy/proxy_mirror_test.go:52:20: undefined: MirrorHeader
internal/proxy/proxy_mirror_test.go:54:26: undefined: MirrorHeader
internal/proxy/proxy_mirror_test.go:57:100: undefined: MirrorHeader
internal/proxy/proxy_mirror_test.go:63:15: undefined: MirrorHeader
internal/proxy/proxy_mirror_test.go:80:25: undefined: MirrorHeader
internal/proxy/proxy_mirror_test.go:80:25: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy [build failed]
FAIL
```

Run: `go test ./cmd/shadowproxy/ -count=1`

Expected: FAIL đúng hành vi — `main` chưa kiểm bí mật nên đi thẳng tới `routes.yaml`:

```
--- FAIL: TestShadowproxy_BiMatMirror (0.01s)
    --- FAIL: TestShadowproxy_BiMatMirror/thieu (0.01s)
        main_test.go:49: log thiếu "SHADOW_MIRROR_SECRET"; output:
            {"time":"…","level":"ERROR","msg":"nạp routes.yaml","error":"open /tmp/TestShadowproxy_BiMatMirrorthieu…/001/khong-ton-tai.yaml: no such file or directory"}
        main_test.go:52: log không được chứa "nạp routes.yaml"; output:
            {"time":"…","level":"ERROR","msg":"nạp routes.yaml","error":"open /tmp/TestShadowproxy_BiMatMirrorthieu…/001/khong-ton-tai.yaml: no such file or directory"}
    --- FAIL: TestShadowproxy_BiMatMirror/31_byte (0.00s)
        main_test.go:49: log thiếu "SHADOW_MIRROR_SECRET"; output:
            {"time":"…","level":"ERROR","msg":"nạp routes.yaml","error":"open /tmp/TestShadowproxy_BiMatMirror31_byte…/001/khong-ton-tai.yaml: no such file or directory"}
        main_test.go:52: log không được chứa "nạp routes.yaml"; output:
            {"time":"…","level":"ERROR","msg":"nạp routes.yaml","error":"open /tmp/TestShadowproxy_BiMatMirror31_byte…/001/khong-ton-tai.yaml: no such file or directory"}
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/shadowproxy	0.020s
FAIL
```

- [ ] **Step 3: Cài đặt**

`internal/proxy/proxy.go` — khối 1/9. Thay:

```go
import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
```

Bằng:

```go
import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
```

`internal/proxy/proxy.go` — khối 2/9. Thay:

```go
	"slices"
	"sync"
	"time"
)

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. Cài đặt
// thật ở Task 21 — ở task này diff luôn là nil (xem cmd/shadowproxy), nên
```

Bằng:

```go
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MirrorHeader là header đánh dấu bản mirror, giá trị là bí mật dùng chung
// với Go (SHADOW_MIRROR_SECRET) — spec §4.2. Trùng tên với mirror.Header của
// Go nhưng package proxy KHÔNG import internal/platform/mirror (luật 9: proxy
// không kéo gì của Go vào); cmd/api/router_test.go khoá hai hằng này bằng
// nhau.
const MirrorHeader = "X-Shadow-Mirror"

// MinMirrorSecretLen là độ dài tối thiểu (byte) của bí mật dấu mirror —
// spec §4.2 mục 4, cùng ngưỡng với config của cmd/api.
const MinMirrorSecretLen = 32

// correlationHeader là header correlation mà cả hai backend đọc nếu có
// (Nest: correlation-id.middleware.ts:10; Go: middleware.CorrelationID).
const correlationHeader = "X-Correlation-ID"

// conditionalHeaders là hai header quyết định req.fresh của Express, tức là
// quyết định Nest trả 304 thay cho thân đầy đủ — spec §5 P4.
var conditionalHeaders = []string{"If-None-Match", "If-Modified-Since"}

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. Cài đặt
// thật ở Task 21 — ở task này diff luôn là nil (xem cmd/shadowproxy), nên
```

`internal/proxy/proxy.go` — khối 3/9. Thay:

```go
const mirrorTimeout = 10 * time.Second

type Proxy struct {
	table  *Table
	nest   *httputil.ReverseProxy
	goRP   *httputil.ReverseProxy
	diff   Differ
	logger *slog.Logger

	// wg đếm các goroutine mirror còn đang chạy nền. Shutdown dùng nó để
	// cho mirror một cơ hội chạy xong thay vì bị giết ngang khi tiến trình
```

Bằng:

```go
const mirrorTimeout = 10 * time.Second

type Proxy struct {
	table *Table
	nest  *httputil.ReverseProxy
	goRP  *httputil.ReverseProxy
	// mirrorRP chỉ phục vụ bản mirror ở mode shadow: cùng đích với goRP
	// nhưng Rewrite gắn MirrorHeader = bí mật (spec §4.2 mục 3).
	mirrorRP *httputil.ReverseProxy
	diff     Differ
	logger   *slog.Logger

	// wg đếm các goroutine mirror còn đang chạy nền. Shutdown dùng nó để
	// cho mirror một cơ hội chạy xong thay vì bị giết ngang khi tiến trình
```

`internal/proxy/proxy.go` — khối 4/9. Thay:

```go
	wg sync.WaitGroup
}

// New dựng Proxy. diff có thể là nil (chưa cài Differ — Task 21); mọi
// đường gọi p.diff.Compare bên dưới đều nil-check trước.
func New(table *Table, nestURL, goURL string, diff Differ, logger *slog.Logger) (*Proxy, error) {
	n, err := url.Parse(nestURL)
	if err != nil {
		return nil, err
```

Bằng:

```go
	wg sync.WaitGroup
}

// New dựng Proxy. mirrorSecret là bí mật dấu mirror (SHADOW_MIRROR_SECRET),
// bắt buộc dài tối thiểu MinMirrorSecretLen byte: thiếu thì không dựng,
// giống cmd/api không boot khi thiếu (spec §4.2 mục 4). Thông báo lỗi chỉ
// nêu độ dài, không bao giờ nêu giá trị.
//
// diff có thể là nil (chưa cài Differ); mọi đường gọi p.diff.Compare bên
// dưới đều nil-check trước.
func New(table *Table, nestURL, goURL, mirrorSecret string, diff Differ, logger *slog.Logger) (*Proxy, error) {
	if len(mirrorSecret) < MinMirrorSecretLen {
		return nil, fmt.Errorf("bí mật dấu mirror dài %d byte, cần tối thiểu %d", len(mirrorSecret), MinMirrorSecretLen)
	}
	n, err := url.Parse(nestURL)
	if err != nil {
		return nil, err
```

`internal/proxy/proxy.go` — khối 5/9. Thay:

```go
		return nil, err
	}
	return &Proxy{
		table:  table,
		nest:   newReverseProxy(n),
		goRP:   newReverseProxy(g),
		diff:   diff,
		logger: logger,
	}, nil
}

```

Bằng:

```go
		return nil, err
	}
	return &Proxy{
		table:    table,
		nest:     newReverseProxy(n, ""),
		goRP:     newReverseProxy(g, ""),
		mirrorRP: newReverseProxy(g, mirrorSecret),
		diff:     diff,
		logger:   logger,
	}, nil
}

```

`internal/proxy/proxy.go` — khối 6/9. Thay:

```go
//
// slices.Clone: Rewrite không được sửa pr.In, nên Out không dùng chung mảng
// giá trị với In.
func newReverseProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
```

Bằng:

```go
//
// slices.Clone: Rewrite không được sửa pr.In, nên Out không dùng chung mảng
// giá trị với In.
//
// Dấu mirror (spec §4.2 mục 2–3, §5 P2) cũng xử lý ở đây, tại bước CUỐI
// trước khi request rời proxy, nên không đường đi nào (kể cả nhánh shadow rơi
// về Nest) quên được: MirrorHeader client tự gửi LUÔN bị xoá, ở mọi reverse
// proxy; chỉ reverse proxy của bản mirror (mirrorSecret khác rỗng) gắn lại
// header với giá trị là bí mật.
func newReverseProxy(target *url.URL, mirrorSecret string) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
```

`internal/proxy/proxy.go` — khối 7/9. Thay:

```go
				if v, ok := pr.In.Header[h]; ok {
					pr.Out.Header[h] = slices.Clone(v)
				}
			}
		},
	}
```

Bằng:

```go
				if v, ok := pr.In.Header[h]; ok {
					pr.Out.Header[h] = slices.Clone(v)
				}
			}
			pr.Out.Header.Del(MirrorHeader)
			if mirrorSecret != "" {
				pr.Out.Header.Set(MirrorHeader, mirrorSecret)
			}
		},
	}
```

`internal/proxy/proxy.go` — khối 8/9. Thay:

```go
		return
	}

	// Bản sao cho Go chạy nền; client KHÔNG BAO GIỜ thấy response này —
	// nó chỉ tồn tại để Differ so sánh (Task 21).
	mirror := r.Clone(context.WithoutCancel(r.Context()))
	mirror.Body = io.NopCloser(bytes.NewReader(body))
	mirror.RequestURI = ""

	r.Body = io.NopCloser(bytes.NewReader(body))
	// GIỚI HẠN ĐÃ BIẾT, CHƯA SỬA (sẽ cắn ở SP6 — realtime/Engine.IO):
	// httptest.ResponseRecorder KHÔNG triển khai http.Hijacker (và cũng
	// không Flusher theo nghĩa streaming tới client). Chế độ shadow vì thế
```

Bằng:

```go
		return
	}

	// Từ đây request CHẮC CHẮN được mirror. Làm việc trên bản sao của r
	// (handler không sửa request nhận vào), và chuẩn bị nó TRƯỚC khi clone
	// bản mirror, để Nest và Go nhận cùng một request:
	//   - P3: chưa có X-Correlation-ID thì sinh "req-<uuid>" (cùng định dạng
	//     hai backend tự sinh), để dòng kết quả của differ nối được với log
	//     của cả hai phía;
	//   - P4: gỡ If-None-Match / If-Modified-Since, để Nest không trả 304
	//     (Go không phát ETag — S5). Cái giá: trong lúc route đang shadow,
	//     trình duyệt nhận 200 đủ thân thay cho 304 (ID-007).
	// Cả hai chỉ áp dụng khi mirror: nhánh rơi về Nest ở trên giữ nguyên
	// request như mode nest.
	r = r.Clone(r.Context())
	r.Body = io.NopCloser(bytes.NewReader(body))
	if r.Header.Get(correlationHeader) == "" {
		r.Header.Set(correlationHeader, "req-"+uuid.NewString())
	}
	for _, h := range conditionalHeaders {
		r.Header.Del(h)
	}

	// Bản sao cho Go chạy nền; client KHÔNG BAO GIỜ thấy response này —
	// nó chỉ tồn tại để Differ so sánh.
	mirror := r.Clone(context.WithoutCancel(r.Context()))
	mirror.Body = io.NopCloser(bytes.NewReader(body))
	mirror.RequestURI = ""

	// GIỚI HẠN ĐÃ BIẾT, CHƯA SỬA (sẽ cắn ở SP6 — realtime/Engine.IO):
	// httptest.ResponseRecorder KHÔNG triển khai http.Hijacker (và cũng
	// không Flusher theo nghĩa streaming tới client). Chế độ shadow vì thế
```

`internal/proxy/proxy.go` — khối 9/9. Thay:

```go
		ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
		defer cancel()
		goRec := httptest.NewRecorder()
		p.goRP.ServeHTTP(goRec, mirror.WithContext(ctx))
		if p.diff != nil {
			p.diff.Compare(mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
```

Bằng:

```go
		ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
		defer cancel()
		goRec := httptest.NewRecorder()
		p.mirrorRP.ServeHTTP(goRec, mirror.WithContext(ctx))
		if p.diff != nil {
			p.diff.Compare(mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
```

`cmd/shadowproxy/main.go` — khối 1/2. Thay:

```go
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	routesPath := env("ROUTES_FILE", "routes.yaml")
	table, err := proxy.LoadRoutes(routesPath)
	if err != nil {
```

Bằng:

```go
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// Bí mật dấu mirror (spec §4.2 mục 4): bắt buộc, tối thiểu
	// proxy.MinMirrorSecretLen byte, kiểm TRƯỚC mọi việc khác. Không cho
	// "env rỗng thì tắt mirror": Go cũng bắt buộc có bí mật, và nếu hai bên
	// lệch nhau thì Go âm thầm chạy tác dụng phụ lần hai cho mỗi bản mirror.
	// Chỉ log độ dài, KHÔNG BAO GIỜ log giá trị (§4.2 mục 6).
	mirrorSecret := os.Getenv("SHADOW_MIRROR_SECRET")
	if len(mirrorSecret) < proxy.MinMirrorSecretLen {
		logger.Error("SHADOW_MIRROR_SECRET thiếu hoặc quá ngắn — không boot",
			slog.Int("len", len(mirrorSecret)), slog.Int("min", proxy.MinMirrorSecretLen))
		os.Exit(1)
	}

	routesPath := env("ROUTES_FILE", "routes.yaml")
	table, err := proxy.LoadRoutes(routesPath)
	if err != nil {
```

`cmd/shadowproxy/main.go` — khối 2/2. Thay:

```go
	p, err := proxy.New(table,
		env("NEST_UPSTREAM", "http://localhost:8100"),
		env("GO_UPSTREAM", "http://localhost:8180"),
		differ,
		logger)
	if err != nil {
```

Bằng:

```go
	p, err := proxy.New(table,
		env("NEST_UPSTREAM", "http://localhost:8100"),
		env("GO_UPSTREAM", "http://localhost:8180"),
		mirrorSecret,
		differ,
		logger)
	if err != nil {
```

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ ./cmd/shadowproxy/ -count=1 -v -run 'TestNew_|TestProxy_(DauMirror|ChiBanMirror|Shadow_|NestVaGo_)|TestShadowproxy_' 2>&1 | grep -E '^(--- |ok|FAIL)'`

Expected:

```
--- PASS: TestNew_BiMatMirrorNgan_BaoLoi (0.00s)
--- PASS: TestProxy_DauMirrorCuaClient_BiXoaOCaBaMode (0.01s)
--- PASS: TestProxy_ChiBanMirrorMangBiMat (0.01s)
--- PASS: TestProxy_Shadow_SinhCorrelationDungChung (0.00s)
--- PASS: TestProxy_Shadow_GiuCorrelationCuaClient (0.00s)
--- PASS: TestProxy_NestVaGo_KhongSinhCorrelation (0.00s)
--- PASS: TestProxy_Shadow_GoHeaderDieuKien (0.00s)
--- PASS: TestProxy_NestVaGo_GiuHeaderDieuKien (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.042s
--- PASS: TestShadowproxy_BiMatMirror (0.02s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/shadowproxy	0.022s
```

Run: `go test ./internal/proxy/ -count=1` → Expected: `ok` (test của Task 6 và test cũ vẫn xanh). Kiểm độ nhạy (tuỳ chọn): xoá dòng `pr.Out.Header.Del(MirrorHeader)` thì `TestProxy_DauMirrorCuaClient_BiXoaOCaBaMode` đỏ; trả lại dòng đó.

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add internal/proxy/proxy.go internal/proxy/proxy_test.go internal/proxy/proxy_rewrite_test.go internal/proxy/proxy_mirror_test.go cmd/shadowproxy/main.go cmd/shadowproxy/main_test.go
git commit -F - <<'EOF'
feat(proxy): P2–P4 — dấu mirror có bí mật, correlation chung, gỡ header điều kiện

- P2: proxy.New nhận bí mật dấu mirror (tối thiểu MinMirrorSecretLen = 32
  byte, thiếu thì không dựng). Rewrite của MỌI reverse proxy xoá
  X-Shadow-Mirror client tự gửi; chỉ reverse proxy của bản mirror gắn lại
  header với giá trị là bí mật. Mode go (traffic thật) không mang dấu.
- P3: ở mode shadow, request chưa có X-Correlation-ID thì proxy sinh
  "req-<uuid>" trước khi clone, Nest và bản mirror nhận cùng id.
- P4: ở mode shadow, gỡ If-None-Match / If-Modified-Since trước khi clone.
- cmd/shadowproxy: SHADOW_MIRROR_SECRET thiếu hoặc < 32 byte thì exit 1
  trước cả khi nạp routes.yaml; log chỉ nêu độ dài.

Package proxy không import internal/platform/mirror (luật 9); hằng
MirrorHeader khai riêng.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```
Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào; có dòng `ok  github.com/ddevtk/flash-sale-golang/cmd/shadowproxy`.

---
### Task 8: P5 + P6 — HEAD dùng rule GET, `Table.Match` trả cả rule

Spec §5 P5–P6 và S13. `(*Table).Match(method, path) Rule` trả rule đầu tiên khớp (không khớp hoặc bảng chưa nạp: `Rule{Mode: ModeNest}`); `Mode()` gọi qua `Match`. Rule `GET` khớp cả request `HEAD`, trừ khi một rule `HEAD` riêng khớp **trước** (thứ tự "rule đầu tiên thắng" giữ nguyên). Proxy tra bảng bằng `Match` và truyền `Rule.Match` (mẫu route) cho differ để thống kê theo route.

Vì proxy phải truyền `Rule.Match` cho differ ngay ở task này, chữ ký `Differ.Compare(rule string, req *http.Request, nest, goResp *Captured)` được đưa vào **ở Task 8** (Task 9 giữ nguyên chữ ký đó và đổi hành vi của `JSONDiffer`). Ở task này `JSONDiffer` chỉ ghi thêm key `"rule"` vào dòng diff.

**Files:**
- Modify: `internal/proxy/routes.go` (import `net/http`; `Rules` dùng `snapshot`; thêm `(*rule).snapshot`, `(*Table).Match`, `methodKhop`; `Mode` gọi `Match`)
- Modify: `internal/proxy/proxy.go` (interface `Differ`; `ServeHTTP` dùng `Match`; `serveShadow(w, r, rule string)`)
- Modify: `internal/proxy/differ.go` (`Compare` nhận `rule`, ghi `"rule"`)
- Test: `internal/proxy/routes_test.go` (thêm cuối file), `internal/proxy/differ_test.go` (lời gọi `Compare` + 1 test), Create `internal/proxy/proxy_match_test.go`

**Interfaces:**
- Consumes: `New(table, nestURL, goURL, mirrorSecret, diff, logger)`, `testMirrorSecret` (Task 7); `writeTemp`, `tableWithMode`, `newRecordingUpstream`, `silentLogger` (sẵn có).
- Produces:
  - `func (t *Table) Match(method, path string) Rule` — không khớp ⇒ `Rule{Mode: ModeNest}`.
  - `type Differ interface { Compare(rule string, req *http.Request, nest, goResp *Captured) }` và `func (d *JSONDiffer) Compare(rule string, req *http.Request, nest, goResp *Captured)`.
  - Helper test (Task 9 dùng lại): `type diffCall struct{ rule string; req *http.Request; nest, goResp *Captured }`, `type fakeDiffer`, `func newFakeDiffer() *fakeDiffer`, `func (f *fakeDiffer) cho(t *testing.T) diffCall`, `func shadowProxy(t *testing.T, routes string) (*Proxy, *fakeDiffer, *recordingUpstream)`.

- [ ] **Step 1: Viết test đỏ**

(a) Thêm vào **cuối** `internal/proxy/routes_test.go`:

```go

// TestTable_Match_TraVeRule (P6): Match trả CẢ rule khớp, để proxy thống kê
// được theo mẫu route (vd "GET /api/v1/products/{id}") chứ không theo URL
// cụ thể. Không rule nào khớp thì trả Rule{Mode: ModeNest}: Match rỗng,
// mode an toàn về phía Nest.
func TestTable_Match_TraVeRule(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{id}"
  mode: shadow
- match: "*"
  mode: go
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	tests := []struct {
		method, path string
		want         Rule
	}{
		{"GET", "/api/v1/products/7c9e6679",
			Rule{Match: "GET /api/v1/products/{id}", Method: "GET", Path: "/api/v1/products/{id}", Mode: ModeShadow}},
		{"POST", "/api/v1/products/7c9e6679", Rule{Match: "*", Mode: ModeGo}},
	}
	for _, tc := range tests {
		if got := tbl.Match(tc.method, tc.path); got != tc.want {
			t.Errorf("Match(%s %s) = %+v, muốn %+v", tc.method, tc.path, got, tc.want)
		}
	}

	khongWildcard, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{id}"
  mode: shadow
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := khongWildcard.Match("GET", "/api/v1/cart"); got != (Rule{Mode: ModeNest}) {
		t.Errorf("không rule nào khớp: Match = %+v, muốn Rule{Mode: ModeNest}", got)
	}
	if got := (&Table{}).Match("GET", "/api/v1/cart"); got != (Rule{Mode: ModeNest}) {
		t.Errorf("bảng chưa nạp: Match = %+v, muốn Rule{Mode: ModeNest}", got)
	}
}

// TestTable_HEADDungRuleGET (P5, S13): Express trả HEAD bằng handler GET,
// nên HEAD của một route đang shadow cũng phải được mirror. Rule GET khớp
// request HEAD; rule của method khác (POST) thì không. Mode() đi qua Match
// nên cho cùng kết quả.
func TestTable_HEADDungRuleGET(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "POST /api/v1/cart"
  mode: go
- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := tbl.Match("HEAD", "/api/v1/products"); got.Match != "GET /api/v1/products" || got.Mode != ModeShadow {
		t.Errorf("Match(HEAD /api/v1/products) = %+v, muốn rule GET mode shadow", got)
	}
	if got := tbl.Mode("HEAD", "/api/v1/products"); got != ModeShadow {
		t.Errorf("Mode(HEAD /api/v1/products) = %v, muốn ModeShadow", got)
	}
	if got := tbl.Mode("HEAD", "/api/v1/cart"); got != ModeNest {
		t.Errorf("Mode(HEAD /api/v1/cart) = %v, muốn ModeNest (HEAD không khớp rule POST)", got)
	}
}

// TestTable_RuleHEADRiengDatTruocThang (P5): muốn HEAD đi khác GET thì đặt
// một rule HEAD riêng TRƯỚC rule GET. Thứ tự "rule đầu tiên thắng" giữ
// nguyên: rule HEAD đặt SAU rule GET thì rule GET khớp trước và thắng.
func TestTable_RuleHEADRiengDatTruocThang(t *testing.T) {
	truoc, err := LoadRoutes(writeTemp(t, `
- match: "HEAD /api/v1/products"
  mode: nest
- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := truoc.Match("HEAD", "/api/v1/products"); got.Match != "HEAD /api/v1/products" || got.Mode != ModeNest {
		t.Errorf("rule HEAD đặt trước: Match(HEAD) = %+v, muốn rule HEAD mode nest", got)
	}
	if got := truoc.Mode("GET", "/api/v1/products"); got != ModeShadow {
		t.Errorf("rule HEAD đặt trước: Mode(GET) = %v, muốn ModeShadow", got)
	}

	sau, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products"
  mode: shadow
- match: "HEAD /api/v1/products"
  mode: nest
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := sau.Match("HEAD", "/api/v1/products"); got.Match != "GET /api/v1/products" || got.Mode != ModeShadow {
		t.Errorf("rule HEAD đặt sau: Match(HEAD) = %+v, muốn rule GET (khớp trước) mode shadow", got)
	}
}
```

(b) Tạo `internal/proxy/proxy_match_test.go`:

```go
package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// diffCall là một lần proxy gọi Differ.Compare.
type diffCall struct {
	rule         string
	req          *http.Request
	nest, goResp *Captured
}

// fakeDiffer ghi lại mọi lời gọi Compare vào channel để test đọc ra.
type fakeDiffer struct{ calls chan diffCall }

func newFakeDiffer() *fakeDiffer { return &fakeDiffer{calls: make(chan diffCall, 16)} }

func (f *fakeDiffer) Compare(rule string, req *http.Request, nest, goResp *Captured) {
	f.calls <- diffCall{rule: rule, req: req, nest: nest, goResp: goResp}
}

// cho đợi một lời gọi Compare, tối đa 2s.
func (f *fakeDiffer) cho(t *testing.T) diffCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("Differ.Compare không được gọi trong 2s")
		return diffCall{}
	}
}

// shadowProxy dựng proxy trỏ tới hai upstream thật với bảng routes cho
// trước và differ giả; trả proxy, differ và upstream Go.
func shadowProxy(t *testing.T, routes string) (*Proxy, *fakeDiffer, *recordingUpstream) {
	t.Helper()
	nest := httptest.NewServer(newRecordingUpstream(`{"from":"nest"}`).handler())
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream(`{"from":"go"}`)
	goSrv := httptest.NewServer(goUp.handler())
	t.Cleanup(goSrv.Close)
	d := newFakeDiffer()
	p, err := New(tableWithMode(t, routes), nest.URL, goSrv.URL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p, d, goUp
}

// TestProxy_HEADToiRouteShadow_DuocMirror (P5): HEAD tới route có rule GET
// mode shadow thì được mirror, bản mirror giữ method HEAD, và differ nhận
// mẫu của rule GET.
func TestProxy_HEADToiRouteShadow_DuocMirror(t *testing.T) {
	p, d, goUp := shadowProxy(t, `- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`)
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodHead, "/api/v1/products", nil))

	select {
	case r := <-goUp.seen:
		if r.Method != http.MethodHead {
			t.Errorf("mirror có method %s, muốn HEAD", r.Method)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("HEAD tới route shadow không được mirror trong 2s")
	}
	if c := d.cho(t); c.rule != "GET /api/v1/products" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products", c.rule)
	}
}

// TestProxy_TruyenMauRuleChoDiffer (P6): differ nhận MẪU của rule khớp
// (Rule.Match), không phải URL cụ thể, để báo cáo đếm được theo route.
func TestProxy_TruyenMauRuleChoDiffer(t *testing.T) {
	p, d, _ := shadowProxy(t, `- match: "GET /api/v1/products/{id}"
  mode: shadow
- match: "*"
  mode: nest
`)
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/products/7c9e6679?x=1", nil))

	c := d.cho(t)
	if c.rule != "GET /api/v1/products/{id}" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products/{id}", c.rule)
	}
	if got := c.req.URL.RequestURI(); got != "/api/v1/products/7c9e6679?x=1" {
		t.Errorf("differ nhận request %q, muốn /api/v1/products/7c9e6679?x=1", got)
	}
}
```

(c) `internal/proxy/differ_test.go`: truyền mẫu rule vào mọi lời gọi `Compare` sẵn có, rồi thêm một test:

```bash
sed -i 's/d\.Compare(req,/d.Compare("GET \/x", req,/; s/d\.Compare(httptest\.NewRequest(/d.Compare("GET \/x", httptest.NewRequest(/' internal/proxy/differ_test.go
grep -c 'd.Compare("GET /x", ' internal/proxy/differ_test.go
```

Expected: `5`.

`internal/proxy/differ_test.go` — khối 1/1. Thay:

```go
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{}`)})
	if !strings.Contains(buf.String(), "status") {
		t.Errorf("phải báo lệch status, nhận: %s", buf.String())
	}
}

```

Bằng:

```go
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{}`)})
	if !strings.Contains(buf.String(), "status") {
		t.Errorf("phải báo lệch status, nhận: %s", buf.String())
	}
}

// TestDiffer_GhiMauRule (P6): dòng diff mang mẫu rule proxy truyền vào, để
// gom được theo route.
func TestDiffer_GhiMauRule(t *testing.T) {
	var buf bytes.Buffer
	d := NewDiffer(&buf, nil)
	d.Compare("GET /api/v1/products/{id}", httptest.NewRequest("GET", "/api/v1/products/7", nil),
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":2}`)})
	if !strings.Contains(buf.String(), `"rule":"GET /api/v1/products/{id}"`) {
		t.Errorf("dòng diff phải có rule, nhận: %s", buf.String())
	}
}

```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ -count=1`

Expected: FAIL build — `Match` chưa có, `Differ`/`JSONDiffer.Compare` còn chữ ký cũ (trích):

```
internal/proxy/differ_test.go:81:3: too many arguments in call to d.Compare
	have (string, *http.Request, *Captured, *Captured)
	want (*http.Request, *Captured, *Captured)
…
internal/proxy/proxy_match_test.go:48:81: cannot use d (variable of type *fakeDiffer) as Differ value in argument to New: *fakeDiffer does not implement Differ (wrong type for method Compare)
		have Compare(string, *http.Request, *Captured, *Captured)
		want Compare(*http.Request, *Captured, *Captured)
internal/proxy/routes_test.go:217:17: tbl.Match undefined (type *Table has no field or method Match)
internal/proxy/routes_test.go:229:26: khongWildcard.Match undefined (type *Table has no field or method Match)
internal/proxy/routes_test.go:232:23: (&Table{}).Match undefined (type *Table has no field or method Match)
internal/proxy/routes_test.go:232:23: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy [build failed]
FAIL
```

- [ ] **Step 3: Cài đặt**

`internal/proxy/routes.go` — khối 1/4. Thay:

```go

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
```

Bằng:

```go

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
```

`internal/proxy/routes.go` — khối 2/4. Thay:

```go
	}
	out := make([]Rule, 0, len(*rules))
	for _, r := range *rules {
		out = append(out, Rule{Match: r.Match, Method: r.method, Path: r.path, Mode: r.Mode})
	}
	return out
}

// Table nắm giữ bảng route hiện hành. Reload thay toàn bộ bảng bằng một
```

Bằng:

```go
	}
	out := make([]Rule, 0, len(*rules))
	for _, r := range *rules {
		out = append(out, r.snapshot())
	}
	return out
}

// snapshot chụp rule nội bộ thành Rule công khai (bản sao, chỉ-đọc).
func (r *rule) snapshot() Rule {
	return Rule{Match: r.Match, Method: r.method, Path: r.path, Mode: r.Mode}
}

// Table nắm giữ bảng route hiện hành. Reload thay toàn bộ bảng bằng một
```

`internal/proxy/routes.go` — khối 3/4. Thay:

```go
	return rules, nil
}

// Mode trả chế độ của rule ĐẦU TIÊN khớp — rule cụ thể phải xếp trước
// wildcard trong routes.yaml (và LoadRoutes/Reload từ chối nạp nếu "*"
// không phải rule cuối, xem parseRules).
func (t *Table) Mode(method, path string) Mode {
	rules := t.rules.Load()
	if rules == nil {
		return ModeNest
	}
	got := strings.Split(strings.Trim(path, "/"), "/")
	for _, r := range *rules {
		if r.wildAll {
			return r.Mode
		}
		if r.method != method || len(r.segs) != len(got) {
			continue
		}
		ok := true
```

Bằng:

```go
	return rules, nil
}

// Mode trả chế độ của rule ĐẦU TIÊN khớp (xem Match).
func (t *Table) Mode(method, path string) Mode {
	return t.Match(method, path).Mode
}

// Match trả rule ĐẦU TIÊN khớp — rule cụ thể phải xếp trước wildcard trong
// routes.yaml (và LoadRoutes/Reload từ chối nạp nếu "*" không phải rule
// cuối, xem parseRules). Không rule nào khớp, hoặc bảng chưa nạp, thì trả
// Rule{Mode: ModeNest}: mặc định an toàn về NestJS, không phải Go.
//
// Proxy dùng Rule.Match (mẫu, vd "GET /api/v1/products/{id}") làm khoá
// thống kê của differ, để báo cáo đếm theo route chứ không theo URL cụ thể
// (spec §5 P6).
func (t *Table) Match(method, path string) Rule {
	rules := t.rules.Load()
	if rules == nil {
		return Rule{Mode: ModeNest}
	}
	got := strings.Split(strings.Trim(path, "/"), "/")
	for i := range *rules {
		r := &(*rules)[i]
		if r.wildAll {
			return r.snapshot()
		}
		if !methodKhop(r.method, method) || len(r.segs) != len(got) {
			continue
		}
		ok := true
```

`internal/proxy/routes.go` — khối 4/4. Thay:

```go
			}
		}
		if ok {
			return r.Mode
		}
	}
	return ModeNest // mặc định an toàn: thiếu cấu hình → về NestJS, không phải Go
}
```

Bằng:

```go
			}
		}
		if ok {
			return r.snapshot()
		}
	}
	return Rule{Mode: ModeNest}
}

// methodKhop: rule khớp đúng method của nó; riêng rule GET khớp cả request
// HEAD (spec §5 P5, S13), vì Express trả HEAD bằng handler GET và Go dùng
// middleware.GetHead. Muốn HEAD đi khác GET thì đặt một rule HEAD riêng
// TRƯỚC rule GET: thứ tự "rule đầu tiên thắng" không đổi.
func methodKhop(ruleMethod, method string) bool {
	return ruleMethod == method || (method == http.MethodHead && ruleMethod == http.MethodGet)
}
```

`internal/proxy/proxy.go` — khối 1/3. Thay:

```go
// quyết định Nest trả 304 thay cho thân đầy đủ — spec §5 P4.
var conditionalHeaders = []string{"If-None-Match", "If-Modified-Since"}

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. Cài đặt
// thật ở Task 21 — ở task này diff luôn là nil (xem cmd/shadowproxy), nên
// mọi lời gọi p.diff.Compare phải qua nil-check trước.
type Differ interface {
	Compare(req *http.Request, nest, goResp *Captured)
}

// Captured là bản chụp một response upstream (status/header/body) để đưa
```

Bằng:

```go
// quyết định Nest trả 304 thay cho thân đầy đủ — spec §5 P4.
var conditionalHeaders = []string{"If-None-Match", "If-Modified-Since"}

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. rule là
// mẫu của rule routes.yaml đã khớp (Rule.Match, vd "GET /api/v1/products/{id}")
// để thống kê theo route, không theo URL cụ thể (spec §5 P6). diff của Proxy
// có thể là nil, nên mọi lời gọi p.diff.Compare phải qua nil-check trước.
type Differ interface {
	Compare(rule string, req *http.Request, nest, goResp *Captured)
}

// Captured là bản chụp một response upstream (status/header/body) để đưa
```

`internal/proxy/proxy.go` — khối 2/3. Thay:

```go
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch p.table.Mode(r.Method, r.URL.Path) {
	case ModeGo:
		p.goRP.ServeHTTP(w, r)

	case ModeShadow:
		p.serveShadow(w, r)

	default: // ModeNest và bất kỳ giá trị lạ nào khác — an toàn về phía Nest
		p.nest.ServeHTTP(w, r)
	}
}

func (p *Proxy) serveShadow(w http.ResponseWriter, r *http.Request) {
	// CHỐT AN TOÀN CỨNG: chỉ mirror phương thức idempotent. Mirror một
	// mutation nghĩa là chạy nó hai lần — hai order, hai lần trừ kho, hai
	// outbox row (spec §6.2). Đây là kiểm tra bằng CODE, không phải bằng
```

Bằng:

```go
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rule := p.table.Match(r.Method, r.URL.Path)
	switch rule.Mode {
	case ModeGo:
		p.goRP.ServeHTTP(w, r)

	case ModeShadow:
		p.serveShadow(w, r, rule.Match)

	default: // ModeNest và bất kỳ giá trị lạ nào khác — an toàn về phía Nest
		p.nest.ServeHTTP(w, r)
	}
}

// serveShadow phục vụ request từ Nest và mirror sang Go; rule là mẫu của
// rule đã khớp, chuyển nguyên cho Differ.
func (p *Proxy) serveShadow(w http.ResponseWriter, r *http.Request, rule string) {
	// CHỐT AN TOÀN CỨNG: chỉ mirror phương thức idempotent. Mirror một
	// mutation nghĩa là chạy nó hai lần — hai order, hai lần trừ kho, hai
	// outbox row (spec §6.2). Đây là kiểm tra bằng CODE, không phải bằng
```

`internal/proxy/proxy.go` — khối 3/3. Thay:

```go
		goRec := httptest.NewRecorder()
		p.mirrorRP.ServeHTTP(goRec, mirror.WithContext(ctx))
		if p.diff != nil {
			p.diff.Compare(mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
				&Captured{Status: goRec.Code, Header: goRec.Header().Clone(), Body: goRec.Body.Bytes()})
		}
```

Bằng:

```go
		goRec := httptest.NewRecorder()
		p.mirrorRP.ServeHTTP(goRec, mirror.WithContext(ctx))
		if p.diff != nil {
			p.diff.Compare(rule, mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
				&Captured{Status: goRec.Code, Header: goRec.Header().Clone(), Body: goRec.Body.Bytes()})
		}
```

`internal/proxy/differ.go` — khối 1/2. Thay:

```go
// Compare cài Differ. Ghi một dòng JSON (JSON Lines) ra out cho mỗi request
// có ít nhất một diff; im lặng hoàn toàn (không ghi gì) khi hai bên khớp —
// một diff log rỗng có nghĩa là "đã kiểm và khớp", không phải "chưa kiểm".
func (d *JSONDiffer) Compare(req *http.Request, nest, goResp *Captured) {
	var diffs []string

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
```

Bằng:

```go
// Compare cài Differ. Ghi một dòng JSON (JSON Lines) ra out cho mỗi request
// có ít nhất một diff; im lặng hoàn toàn (không ghi gì) khi hai bên khớp —
// một diff log rỗng có nghĩa là "đã kiểm và khớp", không phải "chưa kiểm".
// rule là mẫu của rule routes.yaml đã khớp (xem Differ).
func (d *JSONDiffer) Compare(rule string, req *http.Request, nest, goResp *Captured) {
	var diffs []string

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
```

`internal/proxy/differ.go` — khối 2/2. Thay:

```go
	sort.Strings(diffs)

	rec := map[string]any{
		"method": req.Method,
		"path":   req.URL.RequestURI(),
		"diffs":  diffs,
```

Bằng:

```go
	sort.Strings(diffs)

	rec := map[string]any{
		"rule":   rule,
		"method": req.Method,
		"path":   req.URL.RequestURI(),
		"diffs":  diffs,
```

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)' | grep -E 'FAIL|Match|HEAD|MauRule|^ok'`

Expected:

```
--- PASS: TestDiffer_GhiMauRule (0.00s)
--- PASS: TestProxy_HEADToiRouteShadow_DuocMirror (0.00s)
--- PASS: TestProxy_TruyenMauRuleChoDiffer (0.00s)
--- PASS: TestTable_Match_TraVeRule (0.00s)
--- PASS: TestTable_HEADDungRuleGET (0.00s)
--- PASS: TestTable_RuleHEADRiengDatTruocThang (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.496s
```

(không có dòng `FAIL`). `go test ./cmd/api/ -count=1` vẫn `ok`: `router_test.go` chỉ dùng `Rules()`, `LoadRoutes`, `ModeNest`, không đổi.

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add internal/proxy/proxy.go internal/proxy/routes.go internal/proxy/differ.go internal/proxy/routes_test.go internal/proxy/differ_test.go internal/proxy/proxy_match_test.go
git commit -F - <<'EOF'
feat(proxy): P5 + P6 — HEAD dùng rule GET, Table.Match trả cả rule

- Table.Match(method, path) Rule trả rule đầu tiên khớp; không khớp (hoặc
  bảng chưa nạp) thì Rule{Mode: ModeNest}. Mode() gọi qua Match.
- Rule GET khớp cả request HEAD (S13), trừ khi một rule HEAD riêng khớp
  trước; thứ tự "rule đầu tiên thắng" giữ nguyên.
- Proxy tra bảng bằng Match và truyền Rule.Match (mẫu route) cho Differ:
  Differ.Compare(rule string, req, nest, goResp). JSONDiffer ghi thêm
  "rule" vào dòng diff; Task 9 đổi sang ghi mọi cặp.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```
Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---
### Task 9: Differ ghi mọi cặp vào `results.jsonl`, phân loại `outcome`

Spec §6.1–6.2. `JSONDiffer.Compare` hiện im lặng khi khớp nên không đếm được số cặp đã so. Đổi sang ghi **mỗi cặp một dòng** `proxy.Result` vào `test/shadow/results.jsonl`, kể cả cặp khớp, với `outcome` theo bảng §6.2 (luật đầu tiên đúng thì thắng): `go_error` → `skip_429` → `skip_304` → `match` → (`diff_volatile`, từ 1b) → `diff`. `Captured.Err` khác nil khi bản mirror không có response dùng được:
- `ErrorHandler` của reverse proxy bản mirror chạy (Go chết, từ chối kết nối, hết `mirrorTimeout` trước khi có header);
- **hoặc** hết `mirrorTimeout` khi đang nhận thân — `ReverseProxy` không gọi `ErrorHandler` cho lỗi lúc chép thân, chỉ để lại thân cụt (không bắt thì cặp đó thành `diff` "JSON hỏng" thay cho `go_error`).

`ts` lấy từ `clock.NowUTC()` (luật 7), dạng `2006-01-02T15:04:05.000Z`; `goStatus` = 0 khi `go_error`; `diffs` luôn là mảng.

**Files:**
- Modify: `internal/proxy/proxy.go` (`Captured.Err`; `defaultMirrorTimeout` thay `mirrorTimeout`; field `Proxy.mirrorTimeout`; `ErrorHandler` của `mirrorRP` = `ghiLoiMirror`; `loiMirror`, `loiMirrorKey`; `goiMirror`; doc `Shutdown`)
- Modify: `internal/proxy/differ.go` (import `time`, `platform/clock`; `Result`, `Outcome*`, `tsLayout`; field `JSONDiffer.now`; `Compare` ghi mọi cặp; `phanLoai`, `soSanh`)
- Modify: `cmd/shadowproxy/main.go` (`test/shadow/results.jsonl` thay `diffs.jsonl`)
- Test: `internal/proxy/differ_test.go` (thay toàn bộ), Create `internal/proxy/proxy_ketqua_test.go`
- `docs/ignore-list.md`: **không sửa** — file không nhắc `diffs.jsonl` (Step 4 kiểm).

**Interfaces:**
- Consumes: `Differ.Compare(rule string, req *http.Request, nest, goResp *Captured)` (Task 8); helper test `fakeDiffer`, `newFakeDiffer`, `(*fakeDiffer).cho` (Task 8), `reqUUID`, `testMirrorSecret` (Task 7), `tableWithMode`, `silentLogger`.
- Produces (Task 10 dùng):

  ```go
  type Result struct {
  	TS            string   `json:"ts"`
  	Rule          string   `json:"rule"`
  	Method        string   `json:"method"`
  	URI           string   `json:"uri"`
  	CorrelationID string   `json:"correlationId"`
  	NestStatus    int      `json:"nestStatus"`
  	GoStatus      int      `json:"goStatus"`
  	Outcome       string   `json:"outcome"`
  	Diffs         []string `json:"diffs"`
  }
  const (
  	OutcomeMatch        = "match"
  	OutcomeDiff         = "diff"
  	OutcomeDiffVolatile = "diff_volatile"
  	OutcomeSkip429      = "skip_429"
  	OutcomeSkip304      = "skip_304"
  	OutcomeGoError      = "go_error"
  )
  ```

  `Captured.Err error`; file `test/shadow/results.jsonl` (JSON Lines, append); với `go_error`, `diffs` = `["go: <lỗi>"]`.

- [ ] **Step 1: Viết test đỏ**

(a) Thay **toàn bộ** nội dung `internal/proxy/differ_test.go` bằng (mọi test cũ giữ ý, nay đọc `Result`; thêm test §6.1/§6.2; `TestDiffer_GhiMauRule` của Task 8 được thay bằng `TestDiffer_GhiMoiCap_DongDayDu` khoá nguyên dòng):

```go
package proxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// gioCoDinh là "bây giờ" của differ trong test: luật 7 cấm time.Now() ngoài
// platform/clock, và ts phải tất định để so nguyên dòng.
func gioCoDinh() time.Time {
	return time.Date(2026, 9, 20, 10, 4, 5, 123456789, time.FixedZone("ICT", 7*3600))
}

// newTestDiffer dựng JSONDiffer ghi vào buf với đồng hồ cố định.
func newTestDiffer(buf *bytes.Buffer, ignore []string) *JSONDiffer {
	d := NewDiffer(buf, ignore)
	d.now = gioCoDinh
	return d
}

// docKetQua parse từng dòng JSON Lines trong buf thành Result.
func docKetQua(t *testing.T, buf *bytes.Buffer) []Result {
	t.Helper()
	var out []Result
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if line == "" {
			continue
		}
		var r Result
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("dòng kết quả không phải JSON hợp lệ: %v\n%s", err, line)
		}
		out = append(out, r)
	}
	return out
}

// soCap so một cặp (status cho trước) và trả dòng kết quả duy nhất.
func soCap(t *testing.T, ignore []string, nest, goResp *Captured) Result {
	t.Helper()
	var buf bytes.Buffer
	d := newTestDiffer(&buf, ignore)
	d.Compare("GET /api/v1/x", httptest.NewRequest("GET", "/api/v1/x", nil), nest, goResp)
	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	return kq[0]
}

// soBody so hai body JSON, cùng status 200.
func soBody(t *testing.T, nestBody, goBody string) Result {
	t.Helper()
	return soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(nestBody)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(goBody)})
}

// muonKhop: cặp phải là match, diffs rỗng.
func muonKhop(t *testing.T, r Result) {
	t.Helper()
	if r.Outcome != OutcomeMatch || len(r.Diffs) != 0 {
		t.Errorf("muốn outcome match và diffs rỗng, nhận %q %q", r.Outcome, r.Diffs)
	}
}

// muonDiffChua: cặp phải là diff, và diffs nhắc tới want.
func muonDiffChua(t *testing.T, r Result, want string) {
	t.Helper()
	if r.Outcome != OutcomeDiff {
		t.Errorf("muốn outcome diff, nhận %q (diffs %q)", r.Outcome, r.Diffs)
	}
	if !strings.Contains(strings.Join(r.Diffs, "\n"), want) {
		t.Errorf("diffs phải nhắc tới %q, nhận %q", want, r.Diffs)
	}
}

// TestDiffer_GhiMoiCap_DongDayDu (spec §6.1): cặp KHỚP cũng được ghi, để
// báo cáo đếm được số cặp đã so. Khoá nguyên dòng: tên key, thứ tự field,
// ts theo UTC dạng mili giây + "Z" (cùng dạng Date.toISOString() của JS, dù
// đồng hồ ở múi +07), rule là mẫu, uri gồm query, và diffs là [] chứ không
// phải null.
func TestDiffer_GhiMoiCap_DongDayDu(t *testing.T) {
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	req := httptest.NewRequest("GET", "/api/v1/categories/tree?x=1", nil)
	req.Header.Set("X-Correlation-ID", "req-abc")
	d.Compare("GET /api/v1/categories/tree", req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)})

	want := `{"ts":"2026-09-20T03:04:05.123Z","rule":"GET /api/v1/categories/tree","method":"GET",` +
		`"uri":"/api/v1/categories/tree?x=1","correlationId":"req-abc","nestStatus":200,"goStatus":200,` +
		`"outcome":"match","diffs":[]}` + "\n"
	if buf.String() != want {
		t.Errorf("dòng kết quả:\n nhận %s muốn %s", buf.String(), want)
	}
}

// TestDiffer_MoiCapMotDong: N lần Compare thì N dòng, mỗi dòng một cặp.
func TestDiffer_MoiCapMotDong(t *testing.T) {
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	for _, body := range []string{`{"a":1}`, `{"a":2}`, `{"a":1}`} {
		d.Compare("GET /api/v1/x", httptest.NewRequest("GET", "/api/v1/x", nil),
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"a":1}`)},
			&Captured{Status: 200, Header: http.Header{}, Body: []byte(body)})
	}
	kq := docKetQua(t, &buf)
	if len(kq) != 3 {
		t.Fatalf("muốn 3 dòng, nhận %d:\n%s", len(kq), buf.String())
	}
	for i, want := range []string{OutcomeMatch, OutcomeDiff, OutcomeMatch} {
		if kq[i].Outcome != want {
			t.Errorf("dòng %d: outcome %q, muốn %q", i, kq[i].Outcome, want)
		}
	}
}

// TestDiffer_PhanLoaiOutcome (spec §6.2): mỗi dòng của bảng phân loại, xét
// theo thứ tự, luật đầu tiên đúng thì thắng. Các ca "thắng" kiểm thứ tự:
// go_error thắng 429, 429 thắng 304, 304 thắng diff.
func TestDiffer_PhanLoaiOutcome(t *testing.T) {
	c := func(status int, body string) *Captured {
		return &Captured{Status: status, Header: http.Header{}, Body: []byte(body)}
	}
	goLoi := &Captured{Err: errors.New("dial tcp 127.0.0.1:8180: connect: connection refused")}
	tests := []struct {
		ten          string
		nest, goResp *Captured
		want         string
		coDiffs      bool
		diffChua     string
	}{
		{"1 go_error", c(200, `{"a":1}`), goLoi, OutcomeGoError, true, "connection refused"},
		{"1 go_error thắng 429", c(429, `{}`), goLoi, OutcomeGoError, true, "connection refused"},
		{"2 skip_429 phía nest", c(429, `{"a":1}`), c(200, `{"a":2}`), OutcomeSkip429, false, ""},
		{"2 skip_429 phía go", c(200, `{"a":1}`), c(429, `{"a":2}`), OutcomeSkip429, false, ""},
		{"2 skip_429 thắng 304", c(304, ``), c(429, `{}`), OutcomeSkip429, false, ""},
		{"3 skip_304 thắng diff", c(304, ``), c(200, `{"a":2}`), OutcomeSkip304, false, ""},
		{"4 match", c(200, `{"a":1}`), c(200, `{"a":1}`), OutcomeMatch, false, ""},
		{"6 diff", c(200, `{"a":1}`), c(200, `{"a":2}`), OutcomeDiff, true, "a"},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			r := soCap(t, nil, tc.nest, tc.goResp)
			if r.Outcome != tc.want {
				t.Errorf("outcome %q, muốn %q (diffs %q)", r.Outcome, tc.want, r.Diffs)
			}
			if r.Diffs == nil {
				t.Errorf("diffs là null, muốn mảng (rỗng hoặc không)")
			}
			if tc.coDiffs != (len(r.Diffs) > 0) {
				t.Errorf("diffs = %q, muốn có diffs = %v", r.Diffs, tc.coDiffs)
			}
			if !strings.Contains(strings.Join(r.Diffs, "\n"), tc.diffChua) {
				t.Errorf("diffs phải nhắc tới %q, nhận %q", tc.diffChua, r.Diffs)
			}
		})
	}
}

// TestDiffer_GoError_GoStatusBang0: khi mirror lỗi thì không có response
// Go, goStatus là 0 (không phải 502 giả của ErrorHandler).
func TestDiffer_GoError_GoStatusBang0(t *testing.T) {
	r := soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{}`)},
		&Captured{Err: errors.New("context deadline exceeded")})
	if r.NestStatus != 200 || r.GoStatus != 0 {
		t.Errorf("nestStatus=%d goStatus=%d, muốn 200 và 0", r.NestStatus, r.GoStatus)
	}
}

// Thứ tự key khác nhau là BÌNH THƯỜNG — Go xuất theo thứ tự field struct,
// JS theo thứ tự gán. So byte thô sẽ đỏ ở mọi response (spec §6.3).
func TestDiffer_ThuTuKeyKhacNhauKhongPhaiDiff(t *testing.T) {
	muonKhop(t, soBody(t, `{"success":true,"data":{"a":1,"b":2},"msg":"ok"}`,
		`{"msg":"ok","data":{"b":2,"a":1},"success":true}`))
}

// Nhưng GIÁ TRỊ LÁ thì phải tuyệt đối — đây là 3 bẫy ở spec §5.2.
func TestDiffer_BatBaBayGiaTriLa(t *testing.T) {
	tests := []struct{ name, nest, goResp, wantIn string }{
		{"tiền mất số 0 cuối", `{"total":"100.0000"}`, `{"total":"100"}`, "total"},
		{"thời gian mất .000", `{"at":"2026-01-01T10:20:30.000Z"}`, `{"at":"2026-01-01T10:20:30Z"}`, "at"},
		{"số vs chuỗi", `{"qty":"5"}`, `{"qty":5}`, "qty"},
		{"null vs khuyết key", `{"note":null}`, `{}`, "note"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			muonDiffChua(t, soBody(t, tc.nest, tc.goResp), tc.wantIn)
		})
	}
}

func TestDiffer_StatusLechLaDiff(t *testing.T) {
	muonDiffChua(t, soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{}`)}), "status")
}

func TestDiffer_IgnoreList(t *testing.T) {
	muonKhop(t, soCap(t, []string{"data.serverTime"},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"serverTime":"a"}}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"data":{"serverTime":"b"}}`)}))
}

// Judgement call 1: status lệch KHÔNG short-circuit — thân vẫn được so
// tiếp, nên khi cả status VÀ một giá trị lá đều lệch, cả hai phải xuất
// hiện trong cùng một dòng kết quả.
func TestDiffer_StatusLechVanBaoCaBody(t *testing.T) {
	r := soCap(t, nil,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 404, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
	muonDiffChua(t, r, "status")
	muonDiffChua(t, r, "qty")
}

// Judgement call 3a: cả hai bên đều KHÔNG phải JSON hợp lệ nhưng nội dung
// giống hệt nhau (byte-for-byte) — không phải diff.
func TestDiffer_CaHaiKhongPhaiJSONGiongNhauKhongDiff(t *testing.T) {
	muonKhop(t, soBody(t, "plain text ok", "plain text ok"))
}

// Judgement call 3a: cả hai bên đều KHÔNG phải JSON và nội dung khác nhau —
// lùi về so byte thô, phải là diff.
func TestDiffer_CaHaiKhongPhaiJSONKhacNhauLaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, "plain text A", "plain text B"), "body")
}

// Judgement call 3b: một bên là JSON hợp lệ, bên kia hỏng (không parse
// được) — luôn phải là diff, bất kể nội dung. Thông báo phải NÊU RÕ bên nào
// hỏng (R-41) — ở đây go hỏng, nest thì không.
func TestDiffer_MotBenJSONHongLaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"qty":5}`, `{not valid json`), "go không phải JSON hợp lệ")
}

// R-41: JSON số được decode thẳng về float64 sẽ làm "1.0" và "1" — hai
// literal khác nhau trên wire — trở thành CÙNG một giá trị float64, nên
// differ (dùng float64) sẽ không thấy khác biệt. Đây là một điểm mù thật:
// differ phải thấy khác biệt ở literal, không được coi 1.0 và 1 là "cùng
// một số nên bỏ qua".
func TestDiffer_SoThoi1Cham0VaSo1LaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"qty":1.0}`, `{"qty":1}`), "qty")
}

// R-41: số nguyên vượt phạm vi biểu diễn chính xác của float64 (2^53).
// 9007199254740993 và 9007199254740992 là hai số NGUYÊN KHÁC NHAU, nhưng
// nếu decode qua float64 cả hai làm tròn về cùng một giá trị — một differ
// dùng float64 sẽ mù trước một khác biệt có thật ở tầng dữ liệu
// (outbox_events.id, inventory_ledger dùng BigInt).
func TestDiffer_SoNguyenVuotPhamViAnToanFloat64LaDiff(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"id":9007199254740993}`, `{"id":9007199254740992}`), "id")
}

// Số ở các độ sâu/kiểu khác nhau (nguyên trong mảng, phân số ở object lồng)
// vẫn phải so đúng bằng literal — không có tình cờ nào làm hai số THỰC SỰ
// bằng nhau (cùng literal) bị báo nhầm thành diff.
func TestDiffer_SoGiongHetLiteralKhongPhaiDiff(t *testing.T) {
	muonKhop(t, soBody(t, `{"a":[1,2,3],"b":{"c":0.5}}`, `{"a":[1,2,3],"b":{"c":0.5}}`))
}

// R-41 (nhân tiện): thông báo lệch kiểu object/mảng phải cho thấy GIÁ TRỊ,
// không chỉ %T của bên bất ngờ — nếu không, người đọc log không biết
// "object" đó chứa gì hay "không phải object" đó thực ra là gì.
func TestDiffer_LechKieuObjectBaoGomGiaTri(t *testing.T) {
	muonDiffChua(t, soBody(t, `{"data":{"a":1}}`, `{"data":"oops"}`), "oops")
}

// alwaysFailWriter mô phỏng một file kết quả hỏng lúc ghi (đĩa đầy, file bị
// xoá giữa chừng...) — mọi Write đều lỗi.
type alwaysFailWriter struct{}

func (alwaysFailWriter) Write(p []byte) (int, error) {
	return 0, errors.New("disk full giả lập")
}

// Một lỗi ghi file kết quả KHÔNG được phép panic — Compare chạy trong
// goroutine mirror nền (xem proxy.go), và mirror không có client thật nào
// đang chờ nó; bài test này khẳng định differ tự nó, độc lập, không bao giờ
// cần tới lớp recover của goroutine mirror.
func TestDiffer_GhiFileLoiKhongPanic(t *testing.T) {
	d := NewDiffer(alwaysFailWriter{}, nil)
	req := httptest.NewRequest("GET", "/x", nil)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Compare panic khi writer lỗi: %v", r)
		}
	}()
	d.Compare("GET /x", req,
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":5}`)},
		&Captured{Status: 200, Header: http.Header{}, Body: []byte(`{"qty":6}`)})
}
```

(b) Tạo `internal/proxy/proxy_ketqua_test.go` — mỗi dòng bảng outcome một ca, đi trọn proxy → hai upstream → `JSONDiffer`:

```go
package proxy

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// traVe là handler upstream trả status và body cố định.
func traVe(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

// treoToiKhiHuy là upstream Go treo cho tới khi proxy huỷ request (hết
// mirrorTimeout). coThanDo = true: gửi header và một phần thân rồi mới treo.
func treoToiKhiHuy(coThanDo bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if coThanDo {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[`))
			w.(http.Flusher).Flush()
		}
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
}

// quaDiffer đẩy một GET /api/v1/products (rule mode shadow) qua proxy có
// JSONDiffer thật, chờ mirror xong bằng Shutdown, rồi trả dòng kết quả duy
// nhất cùng response client nhận. mirrorTimeout rút xuống 200ms để ca timeout
// chạy nhanh.
func quaDiffer(t *testing.T, nestH http.Handler, goURL string) (Result, *httptest.ResponseRecorder) {
	t.Helper()
	nest := httptest.NewServer(nestH)
	t.Cleanup(nest.Close)
	var buf bytes.Buffer
	d := newTestDiffer(&buf, nil)
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`), nest.URL, goURL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.mirrorTimeout = 200 * time.Millisecond

	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.Shutdown(ctx)

	kq := docKetQua(t, &buf)
	if len(kq) != 1 {
		t.Fatalf("muốn đúng 1 dòng kết quả, nhận %d:\n%s", len(kq), buf.String())
	}
	return kq[0], rec
}

// goServer dựng upstream Go từ handler, trả URL.
func goServer(t *testing.T, h http.Handler) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

// TestProxy_KetQua_TungDongBangOutcome (spec §6.1, §6.2): đi trọn đường
// proxy → hai upstream → JSONDiffer, mỗi dòng của bảng phân loại một ca.
// go_error gồm ba nguồn: Go chết (từ chối kết nối), Go không trả header
// trong mirrorTimeout, và Go trả header rồi treo giữa thân. Ở mọi ca client
// vẫn nhận nguyên response của Nest, và dòng kết quả mang rule mẫu cùng
// correlation id proxy sinh.
func TestProxy_KetQua_TungDongBangOutcome(t *testing.T) {
	goChet := httptest.NewServer(http.NotFoundHandler())
	goChetURL := goChet.URL
	goChet.Close()

	tests := []struct {
		ten      string
		nest     http.Handler
		goURL    func(t *testing.T) string
		want     string
		goStatus int
	}{
		{"go_error Go chết", traVe(200, `{"a":1}`),
			func(*testing.T) string { return goChetURL }, OutcomeGoError, 0},
		{"go_error Go không trả header", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, treoToiKhiHuy(false)) }, OutcomeGoError, 0},
		{"go_error Go treo giữa thân", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, treoToiKhiHuy(true)) }, OutcomeGoError, 0},
		{"skip_429 Nest", traVe(429, `{"msg":"chậm lại"}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeSkip429, 200},
		{"skip_429 Go", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, traVe(429, `{}`)) }, OutcomeSkip429, 429},
		{"skip_304 Nest", traVe(304, ``),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeSkip304, 200},
		{"match", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":1}`)) }, OutcomeMatch, 200},
		{"diff", traVe(200, `{"a":1}`),
			func(t *testing.T) string { return goServer(t, traVe(200, `{"a":2}`)) }, OutcomeDiff, 200},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			r, rec := quaDiffer(t, tc.nest, tc.goURL(t))
			if r.Outcome != tc.want {
				t.Errorf("outcome %q, muốn %q (diffs %q)", r.Outcome, tc.want, r.Diffs)
			}
			if r.GoStatus != tc.goStatus {
				t.Errorf("goStatus %d, muốn %d", r.GoStatus, tc.goStatus)
			}
			if tc.want == OutcomeGoError && len(r.Diffs) == 0 {
				t.Error("go_error phải mang thông điệp lỗi trong diffs")
			}
			if r.Rule != "GET /api/v1/products" || r.Method != "GET" || r.URI != "/api/v1/products" {
				t.Errorf("rule/method/uri = %q %q %q", r.Rule, r.Method, r.URI)
			}
			if !reqUUID.MatchString(r.CorrelationID) {
				t.Errorf("correlationId = %q, muốn dạng req-<uuid> do proxy sinh", r.CorrelationID)
			}
			if r.NestStatus != rec.Code {
				t.Errorf("nestStatus %d khác status client nhận %d", r.NestStatus, rec.Code)
			}
			if strings.Contains(rec.Body.String(), `"a":2`) {
				t.Errorf("client nhận thân của Go: %s", rec.Body.String())
			}
		})
	}
}

// TestProxy_MirrorLoi_CapturedErr: Differ nhận Captured.Err khác nil (và
// không có status/thân giả) khi ErrorHandler của reverse proxy phía Go chạy.
func TestProxy_MirrorLoi_CapturedErr(t *testing.T) {
	nest := httptest.NewServer(traVe(200, `{"a":1}`))
	t.Cleanup(nest.Close)
	goChet := httptest.NewServer(http.NotFoundHandler())
	goChetURL := goChet.URL
	goChet.Close()

	d := newFakeDiffer()
	p, err := New(tableWithMode(t, `- match: "GET /api/v1/products"
  mode: shadow
`), nest.URL, goChetURL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))

	c := d.cho(t)
	if c.goResp.Err == nil {
		t.Fatal("goResp.Err = nil, muốn lỗi kết nối")
	}
	if c.goResp.Status != 0 || c.goResp.Body != nil {
		t.Errorf("goResp có status %d, thân %q; muốn rỗng khi Err khác nil", c.goResp.Status, c.goResp.Body)
	}
	if c.nest.Err != nil || c.nest.Status != 200 {
		t.Errorf("nest = %+v, muốn 200 không lỗi", c.nest)
	}
}
```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/proxy/ -count=1`

Expected: FAIL build — `Result`, `Outcome*`, `JSONDiffer.now`, `Proxy.mirrorTimeout`, `Captured.Err` chưa có (trích):

```
# github.com/ddevtk/flash-sale-golang/internal/proxy [github.com/ddevtk/flash-sale-golang/internal/proxy.test]
internal/proxy/differ_test.go:23:4: d.now undefined (type *JSONDiffer has no field or method now)
internal/proxy/differ_test.go:28:51: undefined: Result
internal/proxy/differ_test.go:30:12: undefined: Result
internal/proxy/differ_test.go:35:9: undefined: Result
internal/proxy/differ_test.go:45:67: undefined: Result
internal/proxy/differ_test.go:58:52: undefined: Result
internal/proxy/differ_test.go:66:31: undefined: Result
internal/proxy/differ_test.go:68:18: undefined: OutcomeMatch
internal/proxy/differ_test.go:74:35: undefined: Result
internal/proxy/proxy_ketqua_test.go:41:65: undefined: Result
internal/proxy/differ_test.go:68:18: too many errors
FAIL	github.com/ddevtk/flash-sale-golang/internal/proxy [build failed]
FAIL
```

- [ ] **Step 3: Cài đặt**

`internal/proxy/differ.go` — khối 1/4. Thay:

```go
// Compare cài Differ. Ghi một dòng JSON (JSON Lines) ra out cho mỗi request
// có ít nhất một diff; im lặng hoàn toàn (không ghi gì) khi hai bên khớp —
// một diff log rỗng có nghĩa là "đã kiểm và khớp", không phải "chưa kiểm".
// rule là mẫu của rule routes.yaml đã khớp (xem Differ).
func (d *JSONDiffer) Compare(rule string, req *http.Request, nest, goResp *Captured) {
	var diffs []string

	// Judgement call 1: báo CHUNG với body, không short-circuit — xem doc
	// comment JSONDiffer.
	if nest.Status != goResp.Status {
		diffs = append(diffs, fmt.Sprintf("status: nest=%d go=%d", nest.Status, goResp.Status))
	}

	nv, nErr := decodeJSON(nest.Body)
	gv, gErr := decodeJSON(goResp.Body)
	switch {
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

	if len(diffs) == 0 {
		return
	}
	sort.Strings(diffs)

	rec := map[string]any{
		"rule":   rule,
		"method": req.Method,
		"path":   req.URL.RequestURI(),
		"diffs":  diffs,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		// Không thể xảy ra với các kiểu dữ liệu ở trên (string/[]string),
		// nhưng nếu có, đừng để một lỗi marshal làm mất luôn dòng log —
		// ghi một dòng lỗi thay vì im lặng nuốt.
		line = []byte(fmt.Sprintf(`{"method":%q,"path":%q,"error":"marshal diff record: %s"}`,
			req.Method, req.URL.RequestURI(), err))
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	_, _ = d.out.Write(append(line, '\n'))
}

```

Bằng:

```go
// Compare cài Differ. Ghi ĐÚNG MỘT dòng Result (JSON Lines) ra out cho MỖI
// cặp, kể cả cặp khớp: một file kết quả không có dòng nào nghĩa là "chưa so
// cặp nào", không phải "đã so và khớp". rule là mẫu của rule routes.yaml đã
// khớp (xem Differ).
func (d *JSONDiffer) Compare(rule string, req *http.Request, nest, goResp *Captured) {
	res := Result{
		TS:            d.now().UTC().Format(tsLayout),
		Rule:          rule,
		Method:        req.Method,
		URI:           req.URL.RequestURI(),
		CorrelationID: req.Header.Get(correlationHeader),
		NestStatus:    nest.Status,
		GoStatus:      goResp.Status,
	}
	res.Outcome, res.Diffs = d.phanLoai(nest, goResp)

	line, err := json.Marshal(res)
	if err != nil {
		// Không thể xảy ra với Result (chỉ string/int/[]string), nhưng nếu
		// có thì ghi một dòng lỗi thay vì im lặng nuốt: báo cáo sẽ từ chối
		// dòng này (không có outcome hợp lệ) và báo to.
		line = []byte(fmt.Sprintf(`{"rule":%q,"method":%q,"uri":%q,"error":"marshal result: %s"}`,
			rule, req.Method, req.URL.RequestURI(), err))
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	_, _ = d.out.Write(append(line, '\n'))
}

// phanLoai áp luật phân loại của spec §6.2, xét theo thứ tự, luật đầu tiên
// đúng thì thắng. Diffs trả về luôn khác nil (JSON "[]" chứ không "null").
//
//  1. Mirror lỗi (Captured.Err: ErrorHandler của reverse proxy phía Go chạy,
//     hoặc hết mirrorTimeout) → go_error; diffs mang thông điệp lỗi.
//  2. Nest hoặc Go trả 429 → skip_429: request mirror không qua rate limit
//     (S3), nên cặp này không so được.
//  3. Nest trả 304 → skip_304: lưới an toàn, vì proxy đã gỡ header điều kiện
//     (P4).
//  4. Không có diff → match.
//  5. (từ lát 1b) mọi đường diff thuộc danh sách volatile của rule →
//     diff_volatile. Lát 1a chưa có danh sách này nên không bao giờ ra.
//  6. Còn lại → diff.
func (d *JSONDiffer) phanLoai(nest, goResp *Captured) (string, []string) {
	switch {
	case goResp.Err != nil:
		return OutcomeGoError, []string{"go: " + goResp.Err.Error()}
	case nest.Status == http.StatusTooManyRequests || goResp.Status == http.StatusTooManyRequests:
		return OutcomeSkip429, []string{}
	case nest.Status == http.StatusNotModified:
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

	nv, nErr := decodeJSON(nest.Body)
	gv, gErr := decodeJSON(goResp.Body)
	switch {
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

```

`internal/proxy/differ.go` — khối 2/4. Thay:

```go
	"net/http"
	"sort"
	"sync"
)

// JSONDiffer so response NestJS với response Go: CÓ CẤU TRÚC ở tầng object,
// TUYỆT ĐỐI ở giá trị lá (spec §6.3). Không so byte — thứ tự key hai bên khác
```

Bằng:

```go
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
)

// Result là MỘT dòng của test/shadow/results.jsonl: kết quả so một cặp
// response Nest/Go (spec §6.1). Differ ghi mọi cặp, kể cả cặp khớp, để báo
// cáo (test/shadow/report) đếm được số cặp đã so theo từng rule.
type Result struct {
	TS            string   `json:"ts"`            // UTC, dạng 2006-01-02T15:04:05.000Z (lấy từ platform/clock)
	Rule          string   `json:"rule"`          // mẫu rule routes.yaml đã khớp (Rule.Match)
	Method        string   `json:"method"`        // method của request
	URI           string   `json:"uri"`           // path + query như request gửi tới
	CorrelationID string   `json:"correlationId"` // X-Correlation-ID dùng chung cho Nest và bản mirror (P3)
	NestStatus    int      `json:"nestStatus"`    // status Nest trả (cũng là status client nhận)
	GoStatus      int      `json:"goStatus"`      // status Go trả; 0 khi outcome là go_error (không có response)
	Outcome       string   `json:"outcome"`       // một trong các hằng Outcome* (spec §6.2)
	Diffs         []string `json:"diffs"`         // các đường lệch; với go_error là thông điệp lỗi; luôn là mảng, không null
}

// Giá trị của Result.Outcome — spec §6.2.
const (
	OutcomeMatch        = "match"
	OutcomeDiff         = "diff"
	OutcomeDiffVolatile = "diff_volatile" // 1b mới dùng; khai sẵn cho report
	OutcomeSkip429      = "skip_429"
	OutcomeSkip304      = "skip_304"
	OutcomeGoError      = "go_error"
)

// tsLayout: mili giây và hậu tố "Z", cùng dạng Date.prototype.toISOString()
// của JS. Chỉ đúng khi thời điểm đã ở UTC (Compare gọi .UTC() trước).
const tsLayout = "2006-01-02T15:04:05.000Z"

// JSONDiffer so response NestJS với response Go: CÓ CẤU TRÚC ở tầng object,
// TUYỆT ĐỐI ở giá trị lá (spec §6.3). Không so byte — thứ tự key hai bên khác
```

`internal/proxy/differ.go` — khối 3/4. Thay:

```go
	mu     sync.Mutex
	out    io.Writer
	ignore map[string]bool
}

// NewDiffer nhận danh sách đường JSON bỏ qua, dạng "data.serverTime".
```

Bằng:

```go
	mu     sync.Mutex
	out    io.Writer
	ignore map[string]bool
	now    func() time.Time // clock.NowUTC; test thay bằng đồng hồ cố định
}

// NewDiffer nhận danh sách đường JSON bỏ qua, dạng "data.serverTime".
```

`internal/proxy/differ.go` — khối 4/4. Thay:

```go
	for _, p := range ignore {
		m[p] = true
	}
	return &JSONDiffer{out: out, ignore: m}
}

// Compare cài Differ. Ghi ĐÚNG MỘT dòng Result (JSON Lines) ra out cho MỖI
```

Bằng:

```go
	for _, p := range ignore {
		m[p] = true
	}
	return &JSONDiffer{out: out, ignore: m, now: clock.NowUTC}
}

// Compare cài Differ. Ghi ĐÚNG MỘT dòng Result (JSON Lines) ra out cho MỖI
```

`internal/proxy/proxy.go` — khối 1/6. Thay:

```go
// Captured là bản chụp một response upstream (status/header/body) để đưa
// cho Differ so sánh — không phải *http.Response thật, vì response thật đã
// bị httptest.ResponseRecorder tiêu thụ vào bộ nhớ.
type Captured struct {
	Status int
	Header http.Header
	Body   []byte
}

// maxMirrorBodyBytes chặn trên kích thước body được buffer vào RAM để bắn
```

Bằng:

```go
// Captured là bản chụp một response upstream (status/header/body) để đưa
// cho Differ so sánh — không phải *http.Response thật, vì response thật đã
// bị httptest.ResponseRecorder tiêu thụ vào bộ nhớ.
//
// Err khác nil (và Status/Header/Body rỗng) khi bản mirror sang Go không có
// response dùng được: ErrorHandler của reverse proxy phía Go chạy (Go chết,
// từ chối kết nối, hết mirrorTimeout trước khi có header), hoặc hết
// mirrorTimeout khi đang nhận thân. Phía Nest luôn có Err == nil.
type Captured struct {
	Status int
	Header http.Header
	Body   []byte
	Err    error
}

// maxMirrorBodyBytes chặn trên kích thước body được buffer vào RAM để bắn
```

`internal/proxy/proxy.go` — khối 2/6. Thay:

```go
// mà hỏng.
const maxMirrorBodyBytes = 1 << 20 // 1MiB

// mirrorTimeout giới hạn thời gian goroutine mirror chờ Go trả lời — mirror
// không có client thật đang chờ, nhưng vẫn cần một trần để một Go service
// treo không làm rò rỉ goroutine vô thời hạn.
const mirrorTimeout = 10 * time.Second

type Proxy struct {
	table *Table
```

Bằng:

```go
// mà hỏng.
const maxMirrorBodyBytes = 1 << 20 // 1MiB

// defaultMirrorTimeout giới hạn thời gian goroutine mirror chờ Go trả lời —
// mirror không có client thật đang chờ, nhưng vẫn cần một trần để một Go
// service treo không làm rò rỉ goroutine vô thời hạn. Hết trần thì cặp đó
// là go_error (spec §6.2). New đặt Proxy.mirrorTimeout bằng giá trị này;
// test trong package rút ngắn nó.
const defaultMirrorTimeout = 10 * time.Second

type Proxy struct {
	table *Table
```

`internal/proxy/proxy.go` — khối 3/6. Thay:

```go
	mirrorRP *httputil.ReverseProxy
	diff     Differ
	logger   *slog.Logger

	// wg đếm các goroutine mirror còn đang chạy nền. Shutdown dùng nó để
	// cho mirror một cơ hội chạy xong thay vì bị giết ngang khi tiến trình
```

Bằng:

```go
	mirrorRP *httputil.ReverseProxy
	diff     Differ
	logger   *slog.Logger

	mirrorTimeout time.Duration

	// wg đếm các goroutine mirror còn đang chạy nền. Shutdown dùng nó để
	// cho mirror một cơ hội chạy xong thay vì bị giết ngang khi tiến trình
```

`internal/proxy/proxy.go` — khối 4/6. Thay:

```go
	if err != nil {
		return nil, err
	}
	return &Proxy{
		table:    table,
		nest:     newReverseProxy(n, ""),
		goRP:     newReverseProxy(g, ""),
		mirrorRP: newReverseProxy(g, mirrorSecret),
		diff:     diff,
		logger:   logger,
	}, nil
}

// forwardedHeaders là bốn header chuyển tiếp mà ReverseProxy (chế độ
```

Bằng:

```go
	if err != nil {
		return nil, err
	}
	mirrorRP := newReverseProxy(g, mirrorSecret)
	mirrorRP.ErrorHandler = ghiLoiMirror
	return &Proxy{
		table:         table,
		nest:          newReverseProxy(n, ""),
		goRP:          newReverseProxy(g, ""),
		mirrorRP:      mirrorRP,
		diff:          diff,
		logger:        logger,
		mirrorTimeout: defaultMirrorTimeout,
	}, nil
}

// loiMirror giữ lỗi của MỘT lần gọi mirror. mirrorRP dùng chung cho mọi
// request, nên lỗi đi theo context của chính lần gọi đó (khoá loiMirrorKey)
// chứ không qua field của Proxy. Chỉ goroutine đang gọi mirrorRP.ServeHTTP
// đọc và ghi nó, nên không cần khoá.
type loiMirror struct{ err error }

type loiMirrorKey struct{}

// ghiLoiMirror là ErrorHandler của mirrorRP: ghi lỗi vào loiMirror của lần
// gọi để goiMirror đưa vào Captured.Err. Không log ở đây: goiMirror log một
// lần, và dòng go_error của differ đã mang thông điệp lỗi.
func ghiLoiMirror(w http.ResponseWriter, r *http.Request, err error) {
	if l, ok := r.Context().Value(loiMirrorKey{}).(*loiMirror); ok {
		l.err = err
	}
	w.WriteHeader(http.StatusBadGateway)
}

// forwardedHeaders là bốn header chuyển tiếp mà ReverseProxy (chế độ
```

`internal/proxy/proxy.go` — khối 5/6. Thay:

```go
				p.logger.Error("mirror panic", slog.Any("error", rec))
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
		defer cancel()
		goRec := httptest.NewRecorder()
		p.mirrorRP.ServeHTTP(goRec, mirror.WithContext(ctx))
		if p.diff != nil {
			p.diff.Compare(rule, mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
				&Captured{Status: goRec.Code, Header: goRec.Header().Clone(), Body: goRec.Body.Bytes()})
		}
	}()
}

// Shutdown chờ (bounded bởi ctx) các goroutine mirror đang bay dở kết thúc.
```

Bằng:

```go
				p.logger.Error("mirror panic", slog.Any("error", rec))
			}
		}()
		goResp := p.goiMirror(mirror)
		if goResp.Err != nil {
			p.logger.Warn("mirror sang Go lỗi",
				slog.String("rule", rule), slog.String("path", mirror.URL.Path),
				slog.String("error", goResp.Err.Error()))
		}
		if p.diff != nil {
			p.diff.Compare(rule, mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
				goResp)
		}
	}()
}

// goiMirror gửi bản mirror sang Go, trần thời gian p.mirrorTimeout, và chụp
// response. Captured.Err khác nil (không status, không thân) khi:
//   - ErrorHandler của mirrorRP chạy: Go chết, từ chối kết nối, hoặc hết giờ
//     trước khi Go trả header;
//   - hết giờ khi đang nhận thân: ReverseProxy KHÔNG gọi ErrorHandler cho
//     lỗi lúc chép thân, chỉ dừng chép, nên recorder giữ status 200 và một
//     thân cụt. Không bắt ca này thì cặp đó thành "diff" (JSON hỏng) thay
//     cho go_error.
func (p *Proxy) goiMirror(mirror *http.Request) *Captured {
	var loi loiMirror
	ctx, cancel := context.WithTimeout(
		context.WithValue(context.Background(), loiMirrorKey{}, &loi), p.mirrorTimeout)
	defer cancel()
	rec := httptest.NewRecorder()
	p.mirrorRP.ServeHTTP(rec, mirror.WithContext(ctx))
	if loi.err == nil && ctx.Err() != nil {
		loi.err = fmt.Errorf("hết %s khi đang nhận thân response của Go: %w", p.mirrorTimeout, ctx.Err())
	}
	if loi.err != nil {
		return &Captured{Err: loi.err}
	}
	return &Captured{Status: rec.Code, Header: rec.Header().Clone(), Body: rec.Body.Bytes()}
}

// Shutdown chờ (bounded bởi ctx) các goroutine mirror đang bay dở kết thúc.
```

`internal/proxy/proxy.go` — khối 6/6. Thay:

```go
// xong trước khi goroutine mirror được spawn — nên bị giết ngang lúc tiến
// trình thoát không làm hỏng bất kỳ request nào đang phục vụ. Lý do vẫn nên
// gọi Shutdown: (1) một Go service treo trong mirrorTimeout không nên kéo
// dài quá trình tắt máy vô thời hạn — ctx ở đây chặn trên; (2) từ Task 21
// trở đi, Differ nhiều khả năng ghi kết quả so sánh xuống đĩa/log — cho
// mirror một cơ hội chạy xong thay vì bị cắt ngang giữa chừng giúp không
// mất/không làm hỏng dữ liệu so sánh đó, dù ở Task 19 này (diff == nil)
// chưa có gì để mất.
func (p *Proxy) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() {
```

Bằng:

```go
// xong trước khi goroutine mirror được spawn — nên bị giết ngang lúc tiến
// trình thoát không làm hỏng bất kỳ request nào đang phục vụ. Lý do vẫn nên
// gọi Shutdown: (1) một Go service treo trong mirrorTimeout không nên kéo
// dài quá trình tắt máy vô thời hạn — ctx ở đây chặn trên; (2) Differ ghi
// mỗi cặp một dòng vào test/shadow/results.jsonl — cho mirror một cơ hội
// chạy xong thay vì bị cắt ngang giữa chừng giúp không mất dòng kết quả của
// những cặp đang bay.
func (p *Proxy) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() {
```

`cmd/shadowproxy/main.go` — khối 1/1. Thay:

```go
		os.Exit(1)
	}

	// test/shadow/ chứa diff log — không track trong git (xem .gitignore),
	// nên phải tự tạo thư mục; MkdirAll không lỗi nếu đã tồn tại.
	if err := os.MkdirAll("test/shadow", 0o755); err != nil {
		logger.Error("tạo test/shadow", slog.String("error", err.Error()))
		os.Exit(1)
	}
	diffFile, err := os.OpenFile("test/shadow/diffs.jsonl",
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		logger.Error("mở file diff", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer diffFile.Close()

	// Ignore list: mỗi mục PHẢI có lý do ở docs/ignore-list.md. Rỗng lúc
	// khởi đầu (xem docs/ignore-list.md) — không có gì bị che khỏi differ.
	differ := proxy.NewDiffer(diffFile, nil)

	p, err := proxy.New(table,
		env("NEST_UPSTREAM", "http://localhost:8100"),
```

Bằng:

```go
		os.Exit(1)
	}

	// test/shadow/results.jsonl: MỖI cặp Nest/Go đã so là một dòng
	// proxy.Result (spec §6.1), kể cả cặp khớp; test/shadow/report đọc file
	// này. Không track trong git (/test/shadow/*.jsonl trong .gitignore), nên
	// phải tự tạo thư mục; MkdirAll không lỗi nếu đã tồn tại. Mở APPEND: các
	// phiên nối tiếp nhau, report lọc phiên bằng -since.
	if err := os.MkdirAll("test/shadow", 0o755); err != nil {
		logger.Error("tạo test/shadow", slog.String("error", err.Error()))
		os.Exit(1)
	}
	resultsFile, err := os.OpenFile("test/shadow/results.jsonl",
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		logger.Error("mở file kết quả", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer resultsFile.Close()

	// Ignore list: mỗi mục PHẢI có lý do ở docs/ignore-list.md. Rỗng lúc
	// khởi đầu (xem docs/ignore-list.md) — không có gì bị che khỏi differ.
	differ := proxy.NewDiffer(resultsFile, nil)

	p, err := proxy.New(table,
		env("NEST_UPSTREAM", "http://localhost:8100"),
```

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/proxy/ -count=1 -v -run 'TestDiffer_|TestProxy_(KetQua|MirrorLoi)' 2>&1 | grep -E '^(--- |ok|FAIL)'`

Expected:

```
--- PASS: TestDiffer_GhiMoiCap_DongDayDu (0.00s)
--- PASS: TestDiffer_MoiCapMotDong (0.00s)
--- PASS: TestDiffer_PhanLoaiOutcome (0.00s)
--- PASS: TestDiffer_GoError_GoStatusBang0 (0.00s)
--- PASS: TestDiffer_ThuTuKeyKhacNhauKhongPhaiDiff (0.00s)
--- PASS: TestDiffer_BatBaBayGiaTriLa (0.00s)
--- PASS: TestDiffer_StatusLechLaDiff (0.00s)
--- PASS: TestDiffer_IgnoreList (0.00s)
--- PASS: TestDiffer_StatusLechVanBaoCaBody (0.00s)
--- PASS: TestDiffer_CaHaiKhongPhaiJSONGiongNhauKhongDiff (0.00s)
--- PASS: TestDiffer_CaHaiKhongPhaiJSONKhacNhauLaDiff (0.00s)
--- PASS: TestDiffer_MotBenJSONHongLaDiff (0.00s)
--- PASS: TestDiffer_SoThoi1Cham0VaSo1LaDiff (0.00s)
--- PASS: TestDiffer_SoNguyenVuotPhamViAnToanFloat64LaDiff (0.00s)
--- PASS: TestDiffer_SoGiongHetLiteralKhongPhaiDiff (0.00s)
--- PASS: TestDiffer_LechKieuObjectBaoGomGiaTri (0.00s)
--- PASS: TestDiffer_GhiFileLoiKhongPanic (0.00s)
--- PASS: TestProxy_KetQua_TungDongBangOutcome (0.42s)
--- PASS: TestProxy_MirrorLoi_CapturedErr (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	0.435s
```

Kiểm độ nhạy (tuỳ chọn): trong `goiMirror` đổi `if loi.err == nil && ctx.Err() != nil {` thành `if false && loi.err == nil && ctx.Err() != nil {` thì đỏ đúng một ca, rồi trả lại:

```
--- FAIL: TestProxy_KetQua_TungDongBangOutcome (0.43s)
    --- FAIL: TestProxy_KetQua_TungDongBangOutcome/go_error_Go_treo_giữa_thân (0.20s)
        proxy_ketqua_test.go:117: outcome "diff", muốn "go_error" (diffs ["body: go không phải JSON hợp lệ (unexpected EOF), nest thì có"])
        proxy_ketqua_test.go:120: goStatus 200, muốn 0
```

Run: `go test -race -count=3 ./internal/proxy/ ./cmd/shadowproxy/` → Expected: hai dòng `ok`.

Run: `grep -rn 'diffs.jsonl' cmd internal test docs/ignore-list.md; echo "grep exit=$?"` → Expected: chỉ `grep exit=1` (không còn chỗ nào nhắc `diffs.jsonl`, nên `docs/ignore-list.md` không cần sửa).

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add internal/proxy/proxy.go internal/proxy/differ.go internal/proxy/differ_test.go internal/proxy/proxy_ketqua_test.go cmd/shadowproxy/main.go
git commit -F - <<'EOF'
feat(proxy): differ ghi mọi cặp vào results.jsonl, phân loại outcome

- JSONDiffer.Compare ghi MỖI cặp một dòng proxy.Result (spec §6.1), kể cả
  cặp khớp; ts lấy từ platform/clock, dạng 2006-01-02T15:04:05.000Z;
  diffs luôn là mảng.
- Phân loại theo spec §6.2, luật đầu tiên đúng thì thắng: go_error →
  skip_429 → skip_304 → match → diff (diff_volatile khai sẵn cho 1b).
- Captured.Err: khác nil khi ErrorHandler của reverse proxy bản mirror
  chạy (Go chết, hết mirrorTimeout trước header), hoặc hết mirrorTimeout
  khi đang nhận thân (ReverseProxy không gọi ErrorHandler cho lỗi chép
  thân, chỉ để lại thân cụt). goStatus = 0 khi go_error.
- cmd/shadowproxy ghi test/shadow/results.jsonl thay cho diffs.jsonl.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```
Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào.

---
### Task 10: `test/shadow/report` — bảng Markdown theo rule, cổng `-require`/`-min`

Spec §6.3. Package `main` đọc `test/shadow/results.jsonl` (mỗi dòng một `proxy.Result`) và in bảng Markdown theo rule: tổng, match, diff, diff_volatile, skip_429, skip_304, go_error. Bảng là bằng chứng dán vào PR cắt route (§10.4). Logic nằm trong ba hàm thuần `tally`/`render`/`check`; `main` chỉ gọi `run`, nơi parse cờ.

- `-in` (mặc định `test/shadow/results.jsonl`), `-since <RFC3339>` (đếm dòng có `ts >=` mốc), `-require "<rule>"` (lặp được), `-min` (mặc định 200).
- Exit 0: đạt, hoặc không có `-require`. Exit 1: một rule trong `-require` có `match < min`, hoặc `diff + go_error > 0` (tính riêng cho rule đó). Exit 2: dùng sai cờ, đối số thừa, không đọc được file, hoặc dòng hỏng (JSON/ts/outcome lạ; báo kèm số dòng — bỏ qua im lặng thì dòng bị bỏ có thể chính là dòng diff).
- Rule bắt buộc chưa có dòng nào vẫn có hàng toàn số 0 trong bảng.

**Files:**
- Create: `test/shadow/report/main.go`, `test/shadow/report/report.go`
- Test: `test/shadow/report/report_test.go`

**Interfaces:**
- Consumes: `proxy.Result`, `proxy.OutcomeMatch`, `proxy.OutcomeDiff`, `proxy.OutcomeDiffVolatile`, `proxy.OutcomeSkip429`, `proxy.OutcomeSkip304`, `proxy.OutcomeGoError` (Task 9).
- Produces: lệnh `go run ./test/shadow/report [-in <file>] [-since <RFC3339>] [-require "<rule>"]… [-min <n>]` (Task 19 dùng trong runbook phiên shadow); hàm nội bộ `tally(r io.Reader, since time.Time) (map[string]*dem, error)`, `render(w io.Writer, d map[string]*dem)`, `check(d map[string]*dem, require []string, min int) []string`, `run(args []string, stdout, stderr io.Writer) int`.

- [ ] **Step 1: Viết test đỏ**

Tạo `test/shadow/report/report_test.go`:

```go
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

const (
	ruleTree = "GET /api/v1/categories/tree"
	ruleShop = "GET /api/v1/shops/{id}"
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

// lap trả n bản sao của một dòng.
func lap(n int, line string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = line
	}
	return out
}

func noiDong(lines ...[]string) string {
	var all []string
	for _, l := range lines {
		all = append(all, l...)
	}
	return strings.Join(all, "\n") + "\n"
}

// TestReport_Tally_DemTheoRuleVaOutcome: mỗi dòng cộng vào đúng rule và
// đúng cột outcome; tổng là số dòng của rule; dòng trống bị bỏ qua.
func TestReport_Tally_DemTheoRuleVaOutcome(t *testing.T) {
	ts := "2026-09-20T03:04:05.123Z"
	in := noiDong(
		lap(3, dong(t, ts, ruleTree, proxy.OutcomeMatch)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeDiff)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeDiffVolatile)),
		lap(2, dong(t, ts, ruleTree, proxy.OutcomeSkip429)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeSkip304)),
		lap(1, dong(t, ts, ruleTree, proxy.OutcomeGoError)),
		[]string{""},
		lap(2, dong(t, ts, ruleShop, proxy.OutcomeMatch)),
	)
	got, err := tally(strings.NewReader(in), time.Time{})
	if err != nil {
		t.Fatalf("tally: %v", err)
	}
	want := map[string]*dem{
		ruleTree: {Tong: 9, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, GoError: 1},
		ruleShop: {Tong: 2, Match: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tally:\n nhận %s\n muốn %s", inDem(got), inDem(want))
	}
}

// inDem in bảng đếm để báo lỗi dễ đọc (map giữ con trỏ, %v chỉ in địa chỉ).
func inDem(m map[string]*dem) string {
	var b strings.Builder
	for k, v := range m {
		fmt.Fprintf(&b, "%s: %+v; ", k, *v)
	}
	return b.String()
}

// TestReport_Tally_Since: -since chỉ đếm một phiên: dòng có ts TRƯỚC mốc bị
// bỏ, dòng đúng mốc và sau mốc được đếm.
func TestReport_Tally_Since(t *testing.T) {
	in := noiDong([]string{
		dong(t, "2026-09-20T02:59:59.999Z", ruleTree, proxy.OutcomeDiff),
		dong(t, "2026-09-20T03:00:00.000Z", ruleTree, proxy.OutcomeMatch),
		dong(t, "2026-09-20T04:00:00.000Z", ruleTree, proxy.OutcomeMatch),
	})
	since := time.Date(2026, 9, 20, 10, 0, 0, 0, time.FixedZone("ICT", 7*3600)) // = 03:00:00Z
	got, err := tally(strings.NewReader(in), since)
	if err != nil {
		t.Fatalf("tally: %v", err)
	}
	if want := (dem{Tong: 2, Match: 2}); got[ruleTree] == nil || *got[ruleTree] != want {
		t.Errorf("tally -since: nhận %+v, muốn %+v", got[ruleTree], want)
	}
}

// TestReport_Tally_DongHong: dòng không đọc được là LỖI kèm số dòng, không
// lặng lẽ bỏ qua: một dòng bị bỏ có thể chính là dòng diff.
func TestReport_Tally_DongHong(t *testing.T) {
	ok := dong(t, "2026-09-20T03:04:05.123Z", ruleTree, proxy.OutcomeMatch)
	tests := []struct{ ten, line, want string }{
		{"JSON hỏng", `{"ts":`, "dòng 2"},
		{"outcome lạ", dong(t, "2026-09-20T03:04:05.123Z", ruleTree, "banana"), `outcome lạ "banana"`},
		{"thiếu outcome", `{"ts":"2026-09-20T03:04:05.123Z","rule":"x","error":"marshal result"}`, `outcome lạ ""`},
		{"ts hỏng", dong(t, "hôm qua", ruleTree, proxy.OutcomeMatch), `ts "hôm qua"`},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			_, err := tally(strings.NewReader(ok+"\n"+tc.line+"\n"), time.Time{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, muốn lỗi chứa %q", err, tc.want)
			}
		})
	}
}

// TestReport_Render_BangMarkdown: bảng Markdown theo rule (sắp theo chữ),
// đúng bảy cột số của spec §6.3.
func TestReport_Render_BangMarkdown(t *testing.T) {
	var buf bytes.Buffer
	render(&buf, map[string]*dem{
		ruleTree: {Tong: 9, Match: 3, Diff: 1, DiffVolatile: 1, Skip429: 2, Skip304: 1, GoError: 1},
		ruleShop: {Tong: 2, Match: 2},
	})
	want := "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | go_error |\n" +
		"|---|---:|---:|---:|---:|---:|---:|---:|\n" +
		"| GET /api/v1/categories/tree | 9 | 3 | 1 | 1 | 2 | 1 | 1 |\n" +
		"| GET /api/v1/shops/{id} | 2 | 2 | 0 | 0 | 0 | 0 | 0 |\n"
	if buf.String() != want {
		t.Errorf("render:\n nhận\n%s muốn\n%s", buf.String(), want)
	}
}

// TestReport_Check: rule trong -require không đạt khi match < min, hoặc
// diff + go_error > 0. diff_volatile và skip không làm trượt; rule không bắt
// buộc có diff cũng không; rule bắt buộc vắng mặt là match 0.
func TestReport_Check(t *testing.T) {
	tests := []struct {
		ten     string
		d       map[string]*dem
		require []string
		want    []string
	}{
		{"đạt", map[string]*dem{ruleTree: {Tong: 210, Match: 200, DiffVolatile: 4, Skip429: 3, Skip304: 3}},
			[]string{ruleTree}, nil},
		{"thiếu match", map[string]*dem{ruleTree: {Tong: 199, Match: 199}},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": match 199 < 200`}},
		{"có diff", map[string]*dem{ruleTree: {Tong: 201, Match: 200, Diff: 1}},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": diff + go_error = 1 > 0`}},
		{"có go_error", map[string]*dem{ruleTree: {Tong: 202, Match: 200, GoError: 2}},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": diff + go_error = 2 > 0`}},
		{"vắng mặt", map[string]*dem{},
			[]string{ruleTree}, []string{`rule "GET /api/v1/categories/tree": match 0 < 200`}},
		{"rule không bắt buộc có diff", map[string]*dem{ruleTree: {Tong: 200, Match: 200}, ruleShop: {Tong: 1, Diff: 1}},
			[]string{ruleTree}, nil},
		{"không -require", map[string]*dem{ruleShop: {Tong: 1, Diff: 1}}, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			if got := check(tc.d, tc.require, 200); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("check = %q, muốn %q", got, tc.want)
			}
		})
	}
}

// TestReport_Run: đường dòng lệnh đầy đủ. Exit 0 khi đạt (hoặc không có
// -require), 1 khi không đạt, 2 khi dùng sai hay không đọc được đầu vào.
// Rule bắt buộc vắng mặt vẫn có hàng (toàn số 0) trong bảng.
func TestReport_Run(t *testing.T) {
	in := filepath.Join(t.TempDir(), "results.jsonl")
	body := noiDong(
		lap(1, dong(t, "2026-09-19T23:00:00.000Z", ruleTree, proxy.OutcomeDiff)), // phiên trước
		lap(3, dong(t, "2026-09-20T03:04:05.123Z", ruleTree, proxy.OutcomeMatch)),
	)
	if err := os.WriteFile(in, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		ten        string
		args       []string
		wantExit   int
		stdoutChua string
		stderrChua string
	}{
		{"không -require", []string{"-in", in}, 0, "| GET /api/v1/categories/tree | 4 | 3 | 1 |", ""},
		{"-require đạt", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree, "-min", "3"},
			0, "| GET /api/v1/categories/tree | 3 | 3 | 0 |", ""},
		{"-require thiếu match", []string{"-in", in, "-since", "2026-09-20T00:00:00Z", "-require", ruleTree},
			1, "| GET /api/v1/categories/tree | 3 | 3 |", "match 3 < 200"},
		{"-require dính diff phiên trước", []string{"-in", in, "-require", ruleTree, "-min", "3"},
			1, "", "diff + go_error = 1 > 0"},
		{"-require lặp, rule vắng mặt", []string{"-in", in, "-require", ruleTree, "-require", ruleShop, "-min", "1"},
			1, "| GET /api/v1/shops/{id} | 0 | 0 | 0 | 0 | 0 | 0 | 0 |", `rule "GET /api/v1/shops/{id}": match 0 < 1`},
		{"file không có", []string{"-in", in + ".khong"}, 2, "", "no such file"},
		{"-since hỏng", []string{"-in", in, "-since", "hôm qua"}, 2, "", "-since"},
		{"đối số thừa", []string{"-in", in, "thua"}, 2, "", "thua"},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(tc.args, &stdout, &stderr); got != tc.wantExit {
				t.Errorf("exit %d, muốn %d\nstdout:\n%s\nstderr:\n%s", got, tc.wantExit, stdout.String(), stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.stdoutChua) {
				t.Errorf("stdout thiếu %q:\n%s", tc.stdoutChua, stdout.String())
			}
			if !strings.Contains(stderr.String(), tc.stderrChua) {
				t.Errorf("stderr thiếu %q:\n%s", tc.stderrChua, stderr.String())
			}
		})
	}
}
```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/shadow/report/ -count=1 2>&1 | head -5`

Expected: FAIL build — chưa có code:

```
# github.com/ddevtk/flash-sale-golang/test/shadow/report [github.com/ddevtk/flash-sale-golang/test/shadow/report.test]
test/shadow/report/report_test.go:66:14: undefined: tally
test/shadow/report/report_test.go:70:22: undefined: dem
test/shadow/report/report_test.go:80:26: undefined: dem
test/shadow/report/report_test.go:97:14: undefined: tally
```

- [ ] **Step 3: Cài đặt**

Tạo `test/shadow/report/report.go`:

```go
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

// dem là số cặp của MỘT rule, theo từng outcome (spec §6.2). Tong là số dòng
// của rule, bằng tổng sáu cột còn lại.
type dem struct {
	Tong, Match, Diff, DiffVolatile, Skip429, Skip304, GoError int
}

// tally đọc results.jsonl (mỗi dòng một proxy.Result) và đếm theo rule. Chỉ
// đếm dòng có ts >= since; since rỗng (zero) thì đếm hết. Dòng trống bị bỏ
// qua. Dòng không đọc được (JSON hỏng, ts hỏng, outcome lạ) là LỖI kèm số
// dòng: bỏ qua trong im lặng thì dòng bị bỏ có thể chính là dòng diff.
func tally(r io.Reader, since time.Time) (map[string]*dem, error) {
	out := map[string]*dem{}
	sc := bufio.NewScanner(r)
	// Dòng diff có thể dài (một đường lệch cho mỗi phần tử mảng): nới trần
	// 64KiB mặc định của Scanner lên 16MiB.
	sc.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var res proxy.Result
		if err := json.Unmarshal(line, &res); err != nil {
			return nil, fmt.Errorf("dòng %d: %w", n, err)
		}
		ts, err := time.Parse(time.RFC3339, res.TS)
		if err != nil {
			return nil, fmt.Errorf("dòng %d: ts %q: %w", n, res.TS, err)
		}
		if ts.Before(since) {
			continue
		}
		d := out[res.Rule]
		if d == nil {
			d = &dem{}
		}
		switch res.Outcome {
		case proxy.OutcomeMatch:
			d.Match++
		case proxy.OutcomeDiff:
			d.Diff++
		case proxy.OutcomeDiffVolatile:
			d.DiffVolatile++
		case proxy.OutcomeSkip429:
			d.Skip429++
		case proxy.OutcomeSkip304:
			d.Skip304++
		case proxy.OutcomeGoError:
			d.GoError++
		default:
			return nil, fmt.Errorf("dòng %d: outcome lạ %q", n, res.Outcome)
		}
		d.Tong++
		out[res.Rule] = d
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// render in bảng Markdown, mỗi rule một hàng, sắp theo thứ tự chữ của rule.
// Bảng này là bằng chứng dán vào PR cắt route (spec §10.4).
func render(w io.Writer, d map[string]*dem) {
	rules := make([]string, 0, len(d))
	for r := range d {
		rules = append(rules, r)
	}
	sort.Strings(rules)
	fmt.Fprintln(w, "| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | go_error |")
	fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|")
	for _, r := range rules {
		c := d[r]
		fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d | %d |\n",
			r, c.Tong, c.Match, c.Diff, c.DiffVolatile, c.Skip429, c.Skip304, c.GoError)
	}
}

// check trả lý do KHÔNG ĐẠT của từng rule trong require, theo thứ tự đã cho
// (nil khi mọi rule đều đạt). Một rule không đạt khi match < min, hoặc
// diff + go_error > 0 (go_error tính như một diff, spec §6.2). diff_volatile
// và skip_* không làm trượt. Rule vắng mặt trong d coi như toàn số 0.
func check(d map[string]*dem, require []string, min int) []string {
	var out []string
	for _, r := range require {
		c := d[r]
		if c == nil {
			c = &dem{}
		}
		if c.Match < min {
			out = append(out, fmt.Sprintf("rule %q: match %d < %d", r, c.Match, min))
		}
		if bad := c.Diff + c.GoError; bad > 0 {
			out = append(out, fmt.Sprintf("rule %q: diff + go_error = %d > 0", r, bad))
		}
	}
	return out
}
```

Tạo `test/shadow/report/main.go`:

```go
// Command report đọc test/shadow/results.jsonl (shadowproxy ghi, mỗi cặp
// Nest/Go một dòng) và in bảng Markdown theo rule: tổng, match, diff,
// diff_volatile, skip_429, skip_304, go_error — spec §6.3.
//
//	go run ./test/shadow/report -since 2026-09-20T03:00:00Z \
//	    -require "GET /api/v1/categories/tree" -min 200
//
// Exit 0: đạt (hoặc không có -require). Exit 1: một rule trong -require có
// match < -min, hoặc diff + go_error > 0. Exit 2: dùng sai cờ hoặc không đọc
// được đầu vào.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// danhSach là cờ lặp được: mỗi lần -require thêm một rule.
type danhSach []string

func (d *danhSach) String() string     { return strings.Join(*d, ", ") }
func (d *danhSach) Set(v string) error { *d = append(*d, v); return nil }

// run parse cờ, mở file rồi giao cho tally/render/check; trả exit code.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("in", "test/shadow/results.jsonl", "file kết quả của shadowproxy")
	sinceStr := fs.String("since", "", "chỉ đếm dòng có ts >= mốc này (RFC3339), để đếm riêng một phiên")
	var require danhSach
	fs.Var(&require, "require", `rule bắt buộc đạt ngưỡng, đúng mẫu trong routes.yaml (lặp được), vd "GET /api/v1/categories/tree"`)
	min := fs.Int("min", 200, "số match tối thiểu cho mỗi rule trong -require")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "đối số thừa: %q\n", fs.Args())
		return 2
	}

	var since time.Time
	if *sinceStr != "" {
		t, err := time.Parse(time.RFC3339, *sinceStr)
		if err != nil {
			fmt.Fprintf(stderr, "-since: %v\n", err)
			return 2
		}
		since = t
	}

	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	defer f.Close()
	d, err := tally(f, since)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *in, err)
		return 2
	}

	// Rule bắt buộc chưa có dòng nào vẫn hiện trong bảng (toàn số 0), để
	// bảng dán vào PR cho thấy rõ route đó chưa được so.
	for _, r := range require {
		if d[r] == nil {
			d[r] = &dem{}
		}
	}
	render(stdout, d)

	lyDo := check(d, require, *min)
	for _, l := range lyDo {
		fmt.Fprintln(stderr, "KHÔNG ĐẠT: "+l)
	}
	if len(lyDo) > 0 {
		return 1
	}
	return 0
}
```

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/shadow/report/ -count=1 -v 2>&1 | grep -E '^(--- |ok|FAIL)'`

Expected:

```
--- PASS: TestReport_Tally_DemTheoRuleVaOutcome (0.00s)
--- PASS: TestReport_Tally_Since (0.00s)
--- PASS: TestReport_Tally_DongHong (0.00s)
--- PASS: TestReport_Render_BangMarkdown (0.00s)
--- PASS: TestReport_Check (0.00s)
--- PASS: TestReport_Run (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/report	0.009s
```

Chạy thử bằng dòng lệnh trên một file mẫu (một dòng diff của phiên trước, hai match và một skip_429 trong phiên):

````bash
M=$(mktemp -d)/results.jsonl
cat > "$M" <<'EOF'
{"ts":"2026-09-20T02:00:00.000Z","rule":"GET /api/v1/categories/tree","method":"GET","uri":"/api/v1/categories/tree","correlationId":"req-0","nestStatus":200,"goStatus":200,"outcome":"diff","diffs":["data[0].name: nest=\"A\" go=\"B\""]}
{"ts":"2026-09-20T03:04:05.123Z","rule":"GET /api/v1/categories/tree","method":"GET","uri":"/api/v1/categories/tree","correlationId":"req-1","nestStatus":200,"goStatus":200,"outcome":"match","diffs":[]}
{"ts":"2026-09-20T03:04:06.000Z","rule":"GET /api/v1/categories/tree","method":"HEAD","uri":"/api/v1/categories/tree","correlationId":"req-2","nestStatus":200,"goStatus":200,"outcome":"match","diffs":[]}
{"ts":"2026-09-20T03:04:07.000Z","rule":"GET /api/v1/categories/tree","method":"GET","uri":"/api/v1/categories/tree","correlationId":"req-3","nestStatus":429,"goStatus":200,"outcome":"skip_429","diffs":[]}
EOF
go run ./test/shadow/report -in "$M" -since 2026-09-20T03:00:00Z -require "GET /api/v1/categories/tree" -min 2; echo "exit=$?"
go run ./test/shadow/report -in "$M" -require "GET /api/v1/categories/tree" -min 2; echo "exit=$?"
````

Expected:

```
| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | go_error |
|---|---:|---:|---:|---:|---:|---:|---:|
| GET /api/v1/categories/tree | 3 | 2 | 0 | 0 | 1 | 0 | 0 |
exit=0
| rule | tổng | match | diff | diff_volatile | skip_429 | skip_304 | go_error |
|---|---:|---:|---:|---:|---:|---:|---:|
| GET /api/v1/categories/tree | 4 | 2 | 1 | 0 | 1 | 0 | 0 |
KHÔNG ĐẠT: rule "GET /api/v1/categories/tree": diff + go_error = 1 > 0
exit status 1
exit=1
```

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add test/shadow/report/main.go test/shadow/report/report.go test/shadow/report/report_test.go
git commit -F - <<'EOF'
feat(shadow): test/shadow/report — bảng Markdown theo rule, cổng -require/-min

Đọc test/shadow/results.jsonl (mỗi dòng một proxy.Result), đếm theo rule
các cột tổng, match, diff, diff_volatile, skip_429, skip_304, go_error, in
bảng Markdown để dán vào PR cắt route (spec §6.3).

- -since <RFC3339>: chỉ đếm dòng có ts >= mốc (một phiên).
- -require "<rule>" (lặp được) + -min (mặc định 200): exit 1 khi rule bắt
  buộc có match < min, hoặc diff + go_error > 0. Rule vắng mặt vẫn có hàng
  toàn số 0.
- Dòng hỏng (JSON, ts, outcome lạ) là lỗi kèm số dòng, exit 2.
- Logic trong hàm thuần tally/render/check; main chỉ parse cờ qua run.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```
Expected: `go vet` không báo gì, `OK: không có time.Now() lạc chỗ`, và `make test` không có dòng `FAIL` nào; có dòng `ok  github.com/ddevtk/flash-sale-golang/test/shadow/report`.

---

### Task 11: Luật 5 có kiểu (`go/types`), allowlist cờ mirror, R-12 trên `go list -deps`

Làm ba mục của spec SP1 §8.
- **§8.1, L5 có kiểu.** Luật L5 hiện chỉ xét import của `handler*.go`. `h.d.Pool.Exec(ctx, "DELETE …")` trong `handler.go`, với `Deps` (có `*pgxpool.Pool`) khai ở `module.go`, vẫn xanh (đã thử trên `3def210`). Luật mới `L5-kieu` type-check các package trong `internal/` có `handler*.go`, rồi đỏ khi handler dùng object hay kiểu của `github.com/jackc/pgx*`, `internal/platform/pg`, package sqlc `*db` (hay `database/sql`) qua **bất kỳ** đường nào.
- **§4.3, allowlist mirror.** Luật `mirror` khoá danh sách package được import `internal/platform/mirror`. Luật xanh cả khi package này chưa tồn tại.
- **R-12.** Luật `shadowproxy` duyệt cả các package **ngoài** module theo `go list -deps ./cmd/shadowproxy`. Trước đây, một thư viện ngoài kéo pgx vào (ví dụ `github.com/vgarvardt/pgx-google-uuid/v5` → `pgx/v5/pgtype`) vẫn xanh (đã thử trên `3def210`).

**Vì sao không dùng importer `"source"`.** Hợp đồng ghi `importer.ForCompiler(fset, "source", nil)`, nhưng đo ngày 2026-09-19 trên máy dev, importer này quá chậm:

| Package | Importer `"source"` | Cách dùng ở đây |
|---|---|---|
| `internal/health` | **2 phút 59 giây** (go-elasticsearch kéo ~1.100 package; importer gọi một tiến trình `go list` cho mỗi package ngoài stdlib và type-check lại cả stdlib từ mã nguồn) | ~0,35 s |
| `internal/platform/pg` | 5,2 s | |
| `internal/platform/httpx` | 3,6 s | |

Vì vậy Task này lấy export data từ `go list -deps -export` (nằm trong build cache), rồi dùng `importer.ForCompiler(fset, "gc", lookup)`. Cách này vẫn là `go/types` và vẫn chỉ dùng stdlib. `go test ./test/arch/ -short` tăng từ 0,29 s lên ~0,83 s: ba test gọi `go list` chạy song song bằng `t.Parallel()`. Không cần build tag, không cần tách job.

**Files:**
- Modify: `test/arch/rules_test.go`
  - `File` thêm `DungKieu`; thêm type `DungKieu`; `Repo` thêm `DepsNgoai`.
  - Thêm hằng `LuatHandlerKieu`, `LuatMirror`.
  - `KiemTra` gọi thêm hai luật mới.
  - Thêm `luatHandlerKieu`, `luatMirror`; viết lại `luatShadowProxy`.
- Modify: `test/arch/policy_test.go`: thêm `relMirror`, `mirrorDuocImport`; sửa comment của `ngoaiLeADR004`.
- Modify: `test/arch/deps_test.go`
  - Header và import.
  - `kiemKhongRong` chặn xanh rỗng cho hai phần nạp mới.
  - `napRepo` nạp `DepsNgoai` và `DungKieu`.
  - Thêm `goListDep`, `goListDeps`, `napDungKieu`, `dungKieuCuaPkg`, `pkgCuaKieu`.
  - `t.Parallel()` cho ba test gọi `go list`.
- Test: `test/arch/rules_unit_test.go` (`coBan`, hai helper đột biến, 17 ca mới trong `cacCaLuat`: 8 L5-kieu, 6 mirror, 3 R-12); `test/arch/deps_test.go` (`TestNapRepo_KieuVaDepsNgoaiTrenDia`)

**Interfaces:**
- Consumes:
  - Đã có: `KiemTra(r Repo, p Policy) []ViPham`, `(*chiMuc).laImportDB(imp string) bool`, `laFileHandler(rel string) bool`, `napRepo(goc string) (Repo, []string, error)`, `relTrongModule`, `duoi`, `duoiMot`, `hop`, `chuoi`, `trongTest`.
  - Từ Task 2 (chỉ đường dẫn): package `internal/platform/mirror`. Luật chạy được cả khi package vắng mặt.
- Produces (package `arch`; Task 12/13 KHÔNG được khai lại các tên này):

  ```go
  type DungKieu struct{ Dong int; Ma, Pkg string }        // File.DungKieu []DungKieu
  // Repo.DepsNgoai map[string][]string
  const LuatHandlerKieu = "L5-kieu"
  const LuatMirror = "mirror"
  const relMirror = "internal/platform/mirror"
  var mirrorDuocImport []string
  type goListDep struct{ ImportPath, Dir string; GoFiles, Imports []string; Export string; DepOnly bool; Error *struct{ Err string } }
  func goListDeps(goc string, export bool, dich ...string) ([]goListDep, error)
  func napDungKieu(goc, module string, files []File) ([]string, error)
  func dungKieuCuaPkg(fset *token.FileSet, duongPkg string, files map[string]*ast.File, imp types.Importer) (map[string][]DungKieu, error)
  func pkgCuaKieu(t types.Type, gap func(pkg string))
  ```

- [ ] **Step 1: Viết test đỏ, kèm khung dữ liệu cho biên dịch được**

Khung dữ liệu gồm: trường, type, hằng của `rules_test.go`, và dữ liệu policy. Chưa có luật nào đọc chúng, nên các ca đỏ tổng hợp sẽ đỏ vì "luật = []".

Trong `test/arch/rules_test.go`, thay:

````go
}

// File là một file .go, cho luật mức file (L5, L6, bo-cuc).
type File struct {
	Rel     string // "internal/catalog/shop/handler.go"
	Imports []string
}

````

bằng:

````go
}

// File là một file .go, cho luật mức file (L5, L5-kieu, L6, bo-cuc).
type File struct {
	Rel     string // "internal/catalog/shop/handler.go"
	Imports []string
	// DungKieu: chỉ có ở handler*.go (không _test) thuộc package trong
	// internal/ — mọi chỗ file dùng object hay kiểu của package KHÁC, theo
	// go/types (deps_test.go, napDungKieu). Luật L5-kieu đọc trường này.
	DungKieu []DungKieu
}

// DungKieu: dòng Dong của file dùng object hoặc kiểu thuộc package Pkg,
// qua biểu thức Ma. Kiểu con trỏ/slice/array/map/chan/tuple/chữ ký hàm và
// đối số kiểu được mở ra; kiểu có tên thì KHÔNG mở phần bên trong (struct
// Deps của chính package không kéo pgx vào chỉ vì có field *pgxpool.Pool —
// chỉ khi field đó được chọn tới).
type DungKieu struct {
	Dong int    // dòng trong file
	Ma   string // biểu thức, vd "h.d.Pool"
	Pkg  string // import path của package chứa object/kiểu, vd "github.com/jackc/pgx/v5/pgxpool"
}

````

Trong `test/arch/rules_test.go`, thay:

````go
	Pkgs   []Pkg
	Files  []File
}

````

bằng:

````go
	Pkgs   []Pkg
	Files  []File
	// DepsNgoai: import trực tiếp (không test) của từng package NGOÀI module
	// (thư viện ngoài và stdlib) trong bao đóng `go list -deps
	// ./cmd/shadowproxy`. Luật shadowproxy đi xuyên qua chúng để bắt driver
	// bị kéo vào gián tiếp qua thư viện ngoài (R-12). nil: package ngoài
	// module là lá (dữ liệu tổng hợp không khai).
	DepsNgoai map[string][]string
}

````

Trong `test/arch/rules_test.go`, thay:

````go

const (
	LuatBoCuc      = "bo-cuc"
	LuatPlatform   = "L1-platform"
	LuatAllowlist  = "L3-allowlist"
	LuatDAG        = "L3-dag"
	LuatEvents     = "L4-events"
	LuatHandler    = "L5-handler"
	LuatSquirrel   = "L6-squirrel"
	LuatPlatformDB = "platformdb"
	LuatShadow     = "shadowproxy"
	LuatPolicy     = "policy"
)

var luatBiet = map[string]bool{
	LuatBoCuc: true, LuatPlatform: true, LuatAllowlist: true, LuatDAG: true, LuatEvents: true,
	LuatHandler: true, LuatSquirrel: true, LuatPlatformDB: true, LuatShadow: true, LuatPolicy: true,
}

````

bằng:

````go

const (
	LuatBoCuc       = "bo-cuc"
	LuatPlatform    = "L1-platform"
	LuatAllowlist   = "L3-allowlist"
	LuatDAG         = "L3-dag"
	LuatEvents      = "L4-events"
	LuatHandler     = "L5-handler"
	LuatHandlerKieu = "L5-kieu"
	LuatSquirrel    = "L6-squirrel"
	LuatPlatformDB  = "platformdb"
	LuatMirror      = "mirror"
	LuatShadow      = "shadowproxy"
	LuatPolicy      = "policy"
)

var luatBiet = map[string]bool{
	LuatBoCuc: true, LuatPlatform: true, LuatAllowlist: true, LuatDAG: true, LuatEvents: true,
	LuatHandler: true, LuatHandlerKieu: true, LuatSquirrel: true, LuatPlatformDB: true, LuatMirror: true,
	LuatShadow: true, LuatPolicy: true,
}

````

Trong `test/arch/policy_test.go`, thay:

````go
// ngoaiLeADR004: chỗ vi phạm một luật mà có chủ đích. Khoá là cặp (Luat,
// ChoNao) so bằng chuỗi — KHÔNG phải từng vi phạm. ChoNao là THƯ MỤC package
// với L1-platform, L3-allowlist, L3-dag, L4-events, platformdb (shadowproxy
// luôn là cmd/shadowproxy); là FILE với L5-handler, L6-squirrel và bo-cuc
// (trừ lỗi "thư mục chưa khai": internal/<ctx>). Vì vậy một ngoại lệ miễn
// MỌI vi phạm của luật đó ở package/file ấy, kể cả vi phạm thêm vào sau.
// Luật policy không miễn được. Ngoại lệ không còn khớp vi phạm nào ⇒ đỏ.
//
// Rỗng có chủ đích: internal/health (code SP0 duy nhất từng vi phạm luật
````

bằng:

````go
// ngoaiLeADR004: chỗ vi phạm một luật mà có chủ đích. Khoá là cặp (Luat,
// ChoNao) so bằng chuỗi — KHÔNG phải từng vi phạm. ChoNao là THƯ MỤC package
// với L1-platform, L3-allowlist, L3-dag, L4-events, platformdb, mirror
// (shadowproxy luôn là cmd/shadowproxy); là FILE với L5-handler, L5-kieu,
// L6-squirrel và bo-cuc (trừ lỗi "thư mục chưa khai": internal/<ctx>). Vì
// vậy một ngoại lệ miễn MỌI vi phạm của luật đó ở package/file ấy, kể cả vi
// phạm thêm vào sau. Luật policy không miễn được. Ngoại lệ không còn khớp vi
// phạm nào ⇒ đỏ.
//
// Rỗng có chủ đích: internal/health (code SP0 duy nhất từng vi phạm luật
````

Trong `test/arch/policy_test.go`, thay:

````go
var platformDBDuocImport = []string{relPlatform, relHealth}

// shadowProxyCam: cmd/shadowproxy không được phụ thuộc (kể cả gián tiếp) các
// package này (và gói con), cũng như bất kỳ context nào — ADR-004 §5 luật 9.
````

bằng:

````go
var platformDBDuocImport = []string{relPlatform, relHealth}

// relMirror: cờ "request này là bản mirror của shadowproxy" (spec SP1 §4).
const relMirror = "internal/platform/mirror"

// mirrorDuocImport: ĐÚNG các package được import relMirror (spec SP1 §4.3),
// so khớp chính xác (gói con của các package này KHÔNG được). File _test.go
// của chính mirror được miễn. Lý do khoá: cờ mirror là cách DUY NHẤT để Go
// chạy khác đi giữa shadow và thật; nếu nó được đọc ở chỗ không ai ngờ thì
// "0 diff" không còn chứng minh được gì. Từ lát 1d thêm "internal/search"
// (bỏ INSERT search_log, bỏ cache khi mirror — spec §4.4).
var mirrorDuocImport = []string{
	"internal/platform/middleware", // AccessLog gắn attr mirror
	"internal/platform/obs",        // label mirror của metric
	"internal/platform/ratelimit",  // bỏ ZADD khi mirror
	"cmd/api",                      // wiring + router_test khoá proxy.MirrorHeader == mirror.Header
}

// shadowProxyCam: cmd/shadowproxy không được phụ thuộc (kể cả gián tiếp) các
// package này (và gói con), cũng như bất kỳ context nào — ADR-004 §5 luật 9.
````

Trong `test/arch/rules_unit_test.go`, thay:

````go
// Cách dựng: coBan() là một cây ADR-004 thu nhỏ nhưng đủ mọi loại cạnh hợp lệ
// (DAG, allowlist, sqlc riêng vùng, x_test tự import, helper test/**, health
// sau khi tách: handler.go chỉ còn HTTP, phần chạm DB ở checks.go/module.go).
// Ca "hop le" chạy nó nguyên vẹn và phải ra 0 vi phạm, nên mọi
// ca khác chỉ cần thêm MỘT đột biến và so ĐÚNG tập luật bị vi phạm — vừa bắt
````

bằng:

````go
// Cách dựng: coBan() là một cây ADR-004 thu nhỏ nhưng đủ mọi loại cạnh hợp lệ
// (DAG, allowlist, sqlc riêng vùng, x_test tự import, helper test/**, health
// sau khi tách: handler.go chỉ còn HTTP, phần chạm DB ở checks.go/module.go;
// cờ mirror và đúng bốn package được đọc nó; bao đóng ngoài module của
// shadowproxy).
// Ca "hop le" chạy nó nguyên vẹn và phải ra 0 vi phạm, nên mọi
// ca khác chỉ cần thêm MỘT đột biến và so ĐÚNG tập luật bị vi phạm — vừa bắt
````

Trong `test/arch/rules_unit_test.go`, thay:

````go
	r.Pkgs = []Pkg{
		pk("cmd/api", m("internal/health"), m("internal/platform/pg"), m("internal/catalog/shop"),
			m("internal/search"), m("internal/flashsale"), m("internal/iam/sellerapp")),
		pk("cmd/shadowproxy", "net/http", m("internal/proxy"), m("internal/platform/clock")),
		pk("internal/proxy", "net/http", "gopkg.in/yaml.v3"),
````

bằng:

````go
	r.Pkgs = []Pkg{
		pk("cmd/api", m("internal/health"), m("internal/platform/pg"), m("internal/catalog/shop"),
			m("internal/search"), m("internal/flashsale"), m("internal/iam/sellerapp"), m("internal/platform/mirror")),
		pk("cmd/shadowproxy", "net/http", m("internal/proxy"), m("internal/platform/clock")),
		pk("internal/proxy", "net/http", "gopkg.in/yaml.v3"),
````

Trong `test/arch/rules_unit_test.go`, thay:

````go
		pk("internal/platform/platformdb", "github.com/jackc/pgx/v5"),
		pk("internal/platform/httpx", "net/http"),

		pk("internal/events", "encoding/json", "github.com/google/uuid", "github.com/shopspring/decimal"),
````

bằng:

````go
		pk("internal/platform/platformdb", "github.com/jackc/pgx/v5"),
		pk("internal/platform/httpx", "net/http"),
		// Cờ mirror và đúng các package được đọc nó (spec SP1 §4.3).
		pk("internal/platform/mirror", "context", "crypto/subtle", "net/http"),
		pk("internal/platform/middleware", m("internal/platform/mirror"), m("internal/platform/httpx")),
		pk("internal/platform/obs", m("internal/platform/mirror")),
		pk("internal/platform/ratelimit", m("internal/platform/mirror"), "github.com/redis/go-redis/v9"),

		pk("internal/events", "encoding/json", "github.com/google/uuid", "github.com/shopspring/decimal"),
````

Trong `test/arch/rules_unit_test.go`, thay:

````go
	themTest(&r, "internal/events", "testing", m("internal/events"), m("test/golden")) // events_test tự import events
	themTest(&r, "internal/catalog/shop", m("internal/catalog/shop"), "github.com/jackc/pgx/v5")

	r.Files = []File{
		// internal/health sau khi tách (ADR-004 §3): handler.go chỉ còn HTTP;
		// phần chạm DB ở checks.go/module.go — L5 chỉ xét file handler*.go.
		{Rel: "internal/health/handler.go", Imports: []string{"net/http", m("internal/platform/httpx")}},
		{Rel: "internal/health/checks.go", Imports: []string{"context", m("internal/platform/platformdb")}},
		{Rel: "internal/health/module.go", Imports: []string{"github.com/go-chi/chi/v5",
````

bằng:

````go
	themTest(&r, "internal/events", "testing", m("internal/events"), m("test/golden")) // events_test tự import events
	themTest(&r, "internal/catalog/shop", m("internal/catalog/shop"), "github.com/jackc/pgx/v5")
	themTest(&r, "internal/platform/mirror", "testing", m("internal/platform/mirror")) // mirror_test tự import

	// Package ngoài module trong bao đóng của cmd/shadowproxy (go list -deps).
	r.DepsNgoai = map[string][]string{
		"net/http":         {"context", "crypto/tls"},
		"gopkg.in/yaml.v3": {"bytes", "errors"},
	}

	r.Files = []File{
		// internal/health sau khi tách (ADR-004 §3): handler.go chỉ còn HTTP;
		// phần chạm DB ở checks.go/module.go — L5 chỉ xét file handler*.go.
		// DungKieu: go/types thấy handler dùng http, httpx, lifecycle (qua
		// h.d.Readiness) — Deps có *pgxpool.Pool nhưng Pool không được chọn tới.
		{Rel: "internal/health/handler.go", Imports: []string{"net/http", m("internal/platform/httpx")},
			DungKieu: []DungKieu{
				{Dong: 60, Ma: "w", Pkg: "net/http"},
				{Dong: 61, Ma: "h.d.Readiness", Pkg: m("internal/platform/lifecycle")},
				{Dong: 62, Ma: "httpx.WriteErr", Pkg: m("internal/platform/httpx")},
			}},
		{Rel: "internal/health/checks.go", Imports: []string{"context", m("internal/platform/platformdb")}},
		{Rel: "internal/health/module.go", Imports: []string{"github.com/go-chi/chi/v5",
````

Trong `test/arch/rules_unit_test.go`, thay:

````go
		r.Files = append(r.Files, File{Rel: rel, Imports: imps})
	}
}

````

bằng:

````go
		r.Files = append(r.Files, File{Rel: rel, Imports: imps})
	}
}

// themDungKieu thêm chỗ dùng kiểu (kết quả go/types) vào file rel.
func themDungKieu(rel string, ds ...DungKieu) dotBien {
	return func(r *Repo, _ *Policy) {
		for i := range r.Files {
			if r.Files[i].Rel == rel {
				r.Files[i].DungKieu = append(r.Files[i].DungKieu, ds...)
				return
			}
		}
		r.Files = append(r.Files, File{Rel: rel, DungKieu: ds})
	}
}

// themDepNgoai thêm import cho một package ngoài module trong DepsNgoai.
func themDepNgoai(pkg string, imps ...string) dotBien {
	return func(r *Repo, _ *Policy) { r.DepsNgoai[pkg] = append(r.DepsNgoai[pkg], imps...) }
}

````

Trong `test/arch/rules_unit_test.go`, thay:

````go
		muon: []string{LuatHandler}},

	// L6 — squirrel chỉ trong store_dynamic.go.
	{ten: "L6 squirrel trong store.go",
````

bằng:

````go
		muon: []string{LuatHandler}},

	// L5-kieu — handler không chạm DB kể cả khi KHÔNG import gì: pool, Queries
	// hay kiểu pgx tới tay qua field/biến khai ở file khác (go/types, ADR-004
	// §8.1). Ca đỏ bắt buộc h.d.Pool.Exec(...) chạy thật trên mã nguồn ở
	// deps_test.go (TestNapRepo_KieuVaDepsNgoaiTrenDia).
	{ten: "L5-kieu handler dung pool qua field cua Deps o file khac",
		sua: themDungKieu("internal/catalog/shop/handler.go",
			DungKieu{Dong: 20, Ma: "h.d.Pool", Pkg: "github.com/jackc/pgx/v5/pgxpool"},
			DungKieu{Dong: 20, Ma: "h.d.Pool.Exec", Pkg: "github.com/jackc/pgx/v5/pgconn"}),
		muon: []string{LuatHandlerKieu}, chua: "internal/catalog/shop/handler.go: dòng 20: h.d.Pool dùng"},
	{ten: "L5-kieu hai dong la hai vi pham",
		sua: themDungKieu("internal/catalog/shop/handler.go",
			DungKieu{Dong: 20, Ma: "h.d.Pool", Pkg: "github.com/jackc/pgx/v5/pgxpool"},
			DungKieu{Dong: 21, Ma: "rows", Pkg: "github.com/jackc/pgx/v5"}),
		muon: []string{LuatHandlerKieu, LuatHandlerKieu}},
	{ten: "L5-kieu handler phu goi Queries cua ctxdb",
		sua: themDungKieu("internal/catalog/shop/handler_admin.go",
			DungKieu{Dong: 9, Ma: "h.q.ListShops", Pkg: m("internal/catalog/internal/catalogdb")}),
		muon: []string{LuatHandlerKieu}},
	{ten: "L5-kieu handler dung kieu cua platform/pg",
		sua:  themDungKieu("internal/search/handler.go", DungKieu{Dong: 7, Ma: "h.pool", Pkg: m("internal/platform/pg")}),
		muon: []string{LuatHandlerKieu}},
	{ten: "L5-kieu handler dung platformdb",
		sua: themDungKieu("internal/health/handler.go",
			DungKieu{Dong: 70, Ma: "platformdb.New", Pkg: m("internal/platform/platformdb")}),
		muon: []string{LuatHandlerKieu}},
	{ten: "L5-kieu handler dung database/sql",
		sua:  themDungKieu("internal/search/handler.go", DungKieu{Dong: 8, Ma: "sql.ErrNoRows", Pkg: "database/sql"}),
		muon: []string{LuatHandlerKieu}},
	{ten: "hop le: L5-kieu bo qua handler_test.go",
		sua: themDungKieu("internal/catalog/shop/handler_test.go",
			DungKieu{Dong: 5, Ma: "pool", Pkg: "github.com/jackc/pgx/v5/pgxpool"})},
	{ten: "hop le: L5-kieu chi xet handler*.go",
		sua: themDungKieu("internal/catalog/shop/module.go",
			DungKieu{Dong: 5, Ma: "Pool", Pkg: "github.com/jackc/pgx/v5/pgxpool"})},

	// L6 — squirrel chỉ trong store_dynamic.go.
	{ten: "L6 squirrel trong store.go",
````

Trong `test/arch/rules_unit_test.go`, thay:

````go
		sua:  themTrongTest("test/integration", m("internal/platform/platformdb")),
		muon: []string{LuatPlatformDB}},

	// shadowproxy — không pg/redis/mq/context, kể cả gián tiếp.
````

bằng:

````go
		sua:  themTrongTest("test/integration", m("internal/platform/platformdb")),
		muon: []string{LuatPlatformDB}},

	// mirror — chỉ middleware, obs, ratelimit, cmd/api import platform/mirror
	// (spec SP1 §4.3); coBan đã có đủ bốn package đó import nó.
	{ten: "mirror bi context import",
		sua:  them("internal/catalog/shop", m("internal/platform/mirror")),
		muon: []string{LuatMirror}, chua: `internal/catalog/shop: import "internal/platform/mirror"`},
	{ten: "mirror bi platform ngoai allowlist import",
		sua:  them("internal/platform/guard", m("internal/platform/mirror")),
		muon: []string{LuatMirror}},
	{ten: "mirror bi goi con cua package duoc phep import",
		sua:  them("internal/platform/middleware/x", m("internal/platform/mirror")),
		muon: []string{LuatMirror}},
	{ten: "mirror bi health import",
		sua:  them("internal/health", m("internal/platform/mirror")),
		muon: []string{LuatMirror}},
	{ten: "mirror bi file test ngoai allowlist import",
		sua:  themTrongTest("test/integration", m("internal/platform/mirror")),
		muon: []string{LuatMirror}, chua: "_test.go"},
	{ten: "hop le: file test cua package duoc phep import mirror",
		sua: themTrongTest("internal/platform/ratelimit", m("internal/platform/mirror"))},

	// shadowproxy — không pg/redis/mq/context, kể cả gián tiếp.
````

Trong `test/arch/rules_unit_test.go`, thay:

````go
		sua:  them("internal/proxy", "github.com/jackc/pgx-shopspring-decimal"),
		muon: []string{LuatShadow}, chua: "github.com/jackc/pgx-shopspring-decimal"},

	// bo-cuc — thư mục internal/ đã khai; thư mục gom nhóm không có .go.
````

bằng:

````go
		sua:  them("internal/proxy", "github.com/jackc/pgx-shopspring-decimal"),
		muon: []string{LuatShadow}, chua: "github.com/jackc/pgx-shopspring-decimal"},
	// R-12: driver kéo vào GIÁN TIẾP qua package NGOÀI module — chỉ thấy được
	// trên bao đóng go list -deps (DepsNgoai), không thấy trên riêng module.
	{ten: "shadowproxy keo driver qua thu vien ngoai",
		sua: ghep(them("internal/proxy", "github.com/vidu/cache"),
			themDepNgoai("github.com/vidu/cache", "sync", "github.com/redis/go-redis/v9")),
		muon: []string{LuatShadow},
		chua: "cmd/shadowproxy → internal/proxy → github.com/vidu/cache → github.com/redis/go-redis/v9"},
	{ten: "shadowproxy keo driver qua hai tang thu vien ngoai",
		sua: ghep(themDepNgoai("gopkg.in/yaml.v3", "github.com/vidu/a"),
			themDepNgoai("github.com/vidu/a", "github.com/jackc/pgx/v5/pgconn")),
		muon: []string{LuatShadow},
		chua: "internal/proxy → gopkg.in/yaml.v3 → github.com/vidu/a → github.com/jackc/pgx/v5/pgconn"},
	{ten: "hop le: thu vien ngoai khong keo driver",
		sua: ghep(them("internal/proxy", "github.com/google/uuid"),
			themDepNgoai("github.com/google/uuid", "crypto/rand", "encoding/hex"))},

	// bo-cuc — thư mục internal/ đã khai; thư mục gom nhóm không có .go.
````

Trong `test/arch/deps_test.go`, thay:

````go
		}
	}
}

````

bằng:

````go
		}
	}
	// L5-kieu: go/types phải thật sự chạy trên handler (handler.go của health
	// dùng net/http ở mọi hàm). Rỗng = loader kiểu hỏng, luật xanh vì mù.
	for _, f := range r.Files {
		if f.Rel == "internal/health/handler.go" &&
			!slices.ContainsFunc(f.DungKieu, func(d DungKieu) bool { return d.Pkg == "net/http" }) {
			t.Errorf("go/types không ghi được chỗ dùng net/http nào trong %s — luật L5-kieu đang mù", f.Rel)
		}
	}
	// R-12: bao đóng go list -deps của cmd/shadowproxy phải có package ngoài
	// module (proxy HTTP chắc chắn kéo net/http).
	if _, co := r.DepsNgoai["net/http"]; !co {
		t.Errorf("DepsNgoai không có net/http — go list -deps ./%s không nạp, luật shadowproxy mù với thư viện ngoài (R-12)", relShadowProxy)
	}
}

````

Trong `test/arch/deps_test.go`, thay:

````go
	if !strings.Contains(lietKe(vs), "internal/catalog/inttest") {
		t.Errorf("không vi phạm nào chỉ ra internal/catalog/inttest\n%s", lietKe(vs))
	}
}
````

bằng:

````go
	if !strings.Contains(lietKe(vs), "internal/catalog/inttest") {
		t.Errorf("không vi phạm nào chỉ ra internal/catalog/inttest\n%s", lietKe(vs))
	}
}

// TestNapRepo_KieuVaDepsNgoaiTrenDia chứng minh hai phần nạp mới trên một
// module thật trên đĩa, dùng pgx và go-redis THẬT (go.mod/go.sum chép từ repo
// này, module cache đã có sẵn — không cần mạng):
//
//   - L5-kieu (ADR-004 §8.1): handler.go KHÔNG import pgx nào nhưng gọi
//     h.d.Pool.Exec(ctx, "..."), với Deps (có *pgxpool.Pool) khai ở module.go.
//     Luật L5 mức import không thấy; go/types thấy.
//   - R-12: cmd/shadowproxy import một thư viện NGOÀI module (thay bằng thư
//     mục cục bộ qua replace), thư viện đó import go-redis. Bao đóng tính
//     trên riêng package trong module không thấy; go list -deps thấy.
func TestNapRepo_KieuVaDepsNgoaiTrenDia(t *testing.T) {
	t.Parallel()
	that, err := timGocModule()
	if err != nil {
		t.Fatal(err)
	}
	goMod, err := os.ReadFile(filepath.Join(that, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	goSum, err := os.ReadFile(filepath.Join(that, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	_, requireThat, ok := strings.Cut(string(goMod), "\n")
	if !ok {
		t.Fatal("go.mod không có dòng nào sau dòng module")
	}

	goc := t.TempDir()
	viet := func(rel, noiDung string) {
		t.Helper()
		p := filepath.Join(goc, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(noiDung), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	viet("go.mod", "module example.com/tmp\n"+requireThat+
		"\nrequire example.com/ngoai v0.0.0\n\nreplace example.com/ngoai => ./ngoai\n")
	viet("go.sum", string(goSum))
	// Thư viện ngoài module (module lồng: lượt quét và go list ./... bỏ qua).
	viet("ngoai/go.mod", "module example.com/ngoai\n\ngo 1.25.0\n")
	viet("ngoai/ngoai.go", "package ngoai\n\nimport _ \"github.com/redis/go-redis/v9\"\n")
	viet("cmd/shadowproxy/main.go", "package main\n\nimport _ \"example.com/ngoai\"\n\nfunc main() {}\n")
	viet("internal/catalog/shop/module.go", `package shop

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type service interface {
	Tree(ctx context.Context) ([]string, error)
}

// Deps khai ở module.go và mang *pgxpool.Pool: handler.go không cần import
// pgx vẫn cầm được pool qua h.d.Pool.
type Deps struct {
	Pool *pgxpool.Pool
	Svc  service
}

type Handler struct{ d Deps }
`)
	viet("internal/catalog/shop/handler.go", `package shop

import "net/http"

func (h *Handler) Xoa(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, _ = h.d.Pool.Exec(ctx, "DELETE FROM catalog.products")
	w.WriteHeader(http.StatusNoContent)
}
`)

	p := Policy{Contexts: contextADR004, DAG: dagADR004}
	nap := func() []ViPham {
		t.Helper()
		r, loi, err := napRepo(goc)
		if err != nil {
			t.Fatal(err)
		}
		if len(loi) > 0 {
			t.Fatalf("fixture phải là Go hợp lệ, loader báo: %v", loi)
		}
		return KiemTra(r, p)
	}

	vs := nap()
	if got, want := luatCua(vs), []string{LuatHandlerKieu, LuatShadow}; !slices.Equal(got, want) {
		t.Fatalf("có vi phạm: luật = %v, muốn %v\n%s", got, want, lietKe(vs))
	}
	for _, can := range []string{
		"[L5-kieu] internal/catalog/shop/handler.go: dòng 7: h.d.Pool dùng github.com/jackc/pgx/v5/pgconn, github.com/jackc/pgx/v5/pgxpool",
		"cmd/shadowproxy → example.com/ngoai → github.com/redis/go-redis/v9",
	} {
		if !strings.Contains(lietKe(vs), can) {
			t.Errorf("không vi phạm nào chứa %q\n%s", can, lietKe(vs))
		}
	}

	// Sửa đúng cách: handler chỉ gọi service (Deps vẫn giữ Pool — không sao,
	// miễn handler không chọn tới nó); proxy bỏ thư viện kéo driver.
	viet("internal/catalog/shop/handler.go", `package shop

import "net/http"

func (h *Handler) Tree(w http.ResponseWriter, r *http.Request) {
	if _, err := h.d.Svc.Tree(r.Context()); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
	}
}
`)
	viet("cmd/shadowproxy/main.go", "package main\n\nfunc main() {}\n")
	if vs := nap(); len(vs) != 0 {
		t.Errorf("đã gỡ vi phạm mà vẫn đỏ:\n%s", lietKe(vs))
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go vet ./test/arch/ && go test ./test/arch/ -short -count=1`
Expected: FAIL. Đúng các test và ca sau đỏ (lần chạy thật, đã bỏ thời gian), không ca nào khác:

````text
--- FAIL: TestKienTruc_RepoThat
    deps_test.go:62: go/types không ghi được chỗ dùng net/http nào trong internal/health/handler.go — luật L5-kieu đang mù
    deps_test.go:62: DepsNgoai không có net/http — go list -deps ./cmd/shadowproxy không nạp, luật shadowproxy mù với thư viện ngoài (R-12)
--- FAIL: TestLuat_DuLieuTongHop
    --- FAIL: TestLuat_DuLieuTongHop/L5-kieu_handler_dung_pool_qua_field_cua_Deps_o_file_khac
    --- FAIL: TestLuat_DuLieuTongHop/L5-kieu_hai_dong_la_hai_vi_pham
    --- FAIL: TestLuat_DuLieuTongHop/L5-kieu_handler_phu_goi_Queries_cua_ctxdb
    --- FAIL: TestLuat_DuLieuTongHop/L5-kieu_handler_dung_kieu_cua_platform/pg
    --- FAIL: TestLuat_DuLieuTongHop/L5-kieu_handler_dung_platformdb
    --- FAIL: TestLuat_DuLieuTongHop/L5-kieu_handler_dung_database/sql
    --- FAIL: TestLuat_DuLieuTongHop/mirror_bi_context_import
    --- FAIL: TestLuat_DuLieuTongHop/mirror_bi_platform_ngoai_allowlist_import
    --- FAIL: TestLuat_DuLieuTongHop/mirror_bi_goi_con_cua_package_duoc_phep_import
    --- FAIL: TestLuat_DuLieuTongHop/mirror_bi_health_import
    --- FAIL: TestLuat_DuLieuTongHop/mirror_bi_file_test_ngoai_allowlist_import
    --- FAIL: TestLuat_DuLieuTongHop/shadowproxy_keo_driver_qua_thu_vien_ngoai
    --- FAIL: TestLuat_DuLieuTongHop/shadowproxy_keo_driver_qua_hai_tang_thu_vien_ngoai
--- FAIL: TestNapRepo_KieuVaDepsNgoaiTrenDia
    deps_test.go:283: có vi phạm: luật = [], muốn [L5-kieu shadowproxy]
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/test/arch	0.339s
FAIL
````

- `TestNapRepo_KieuVaDepsNgoaiTrenDia` đỏ nghĩa là fixture đĩa đã hợp lệ (loader không báo lỗi) nhưng chưa luật nào thấy hai vi phạm.
- `kiemKhongRong` đỏ nghĩa là loader chưa nạp `DungKieu` và `DepsNgoai`.

- [ ] **Step 3: Cài đặt**

Trong `test/arch/rules_test.go`, thay:

````go
//	              của jackc, internal/platform/pg hay package *db của module.
//	              Chỉ xét IMPORT (xem laImportDB).
//	L6-squirrel   squirrel chỉ được import trong store_dynamic.go.
//	platformdb    chỉ platform/** và health import internal/platform/platformdb.
//	shadowproxy   cmd/shadowproxy không phụ thuộc (kể cả gián tiếp)
//	              platform/pg|redis|mq|es hay context nào; bao đóng phụ thuộc
//	              của nó không import driver (tiền tố shadowProxyCanImport).
//	bo-cuc        thư mục internal/<x> phải được ADR khai; thư mục gom nhóm
//	              (internal, internal/platform, context nhiều module) không có .go;
````

bằng:

````go
//	              của jackc, internal/platform/pg hay package *db của module.
//	              Chỉ xét IMPORT (xem laImportDB).
//	L5-kieu       handler*.go (trừ _test.go) trong internal/ không dùng object
//	              hay kiểu của các package đó qua BẤT KỲ đường nào — theo
//	              go/types (File.DungKieu), ADR-004 §8.1.
//	L6-squirrel   squirrel chỉ được import trong store_dynamic.go.
//	platformdb    chỉ platform/** và health import internal/platform/platformdb.
//	mirror        chỉ mirrorDuocImport import internal/platform/mirror (spec
//	              SP1 §4.3).
//	shadowproxy   cmd/shadowproxy không phụ thuộc (kể cả gián tiếp)
//	              platform/pg|redis|mq|es hay context nào; bao đóng phụ thuộc
//	              của nó — kể cả phần NGOÀI module theo go list -deps (R-12) —
//	              không kéo driver (tiền tố shadowProxyCanImport).
//	bo-cuc        thư mục internal/<x> phải được ADR khai; thư mục gom nhóm
//	              (internal, internal/platform, context nhiều module) không có .go;
````

Trong `test/arch/rules_test.go`, thay:

````go
	for _, luat := range []func() []ViPham{
		c.kiemPolicy, c.luatBoCuc, c.luatPlatform, c.luatCheoModule, c.luatEvents,
		c.luatHandler, c.luatSquirrel, c.luatPlatformDB, c.luatShadowProxy,
	} {
		vs = append(vs, luat()...)
````

bằng:

````go
	for _, luat := range []func() []ViPham{
		c.kiemPolicy, c.luatBoCuc, c.luatPlatform, c.luatCheoModule, c.luatEvents,
		c.luatHandler, c.luatHandlerKieu, c.luatSquirrel, c.luatPlatformDB, c.luatMirror, c.luatShadowProxy,
	} {
		vs = append(vs, luat()...)
````

Trong `test/arch/rules_test.go`, thay:

````go
//     (quy ước sqlc: internal/platform/platformdb, internal/<ctx>/internal/<ctx>db).
//
// Chỉ xét IMPORT của chính file handler: handler vẫn gọi được pool qua field
// của một struct khai ở file khác (vd Deps ở module.go) mà không import gì —
// khoảng trống đã ghi ở ADR-004 §5, cần kiểm có kiểu trước handler đầu tiên
// của SP1.
func (c *chiMuc) laImportDB(imp string) bool {
	if duoi(imp, "database/sql") || strings.HasPrefix(imp, "github.com/jackc/pgx") {
````

bằng:

````go
//     (quy ước sqlc: internal/platform/platformdb, internal/<ctx>/internal/<ctx>db).
//
// L5-handler chỉ xét IMPORT của chính file handler. Handler vẫn cầm được pool
// qua field của một struct khai ở file khác (vd Deps ở module.go) mà không
// import gì — phần đó do L5-kieu bắt, dùng CÙNG hàm này cho package của
// object/kiểu mà go/types thấy.
func (c *chiMuc) laImportDB(imp string) bool {
	if duoi(imp, "database/sql") || strings.HasPrefix(imp, "github.com/jackc/pgx") {
````

Trong `test/arch/rules_test.go`, thay:

````go
					"import %q — handler không chạm DB, đi qua service (ADR-004 §5 luật 5)", imp)})
			}
		}
	}
````

bằng:

````go
					"import %q — handler không chạm DB, đi qua service (ADR-004 §5 luật 5)", imp)})
			}
		}
	}
	return vs
}

// luatHandlerKieu (ADR-004 §8.1): handler*.go không dùng object hay kiểu
// thuộc package DB (laImportDB) qua BẤT KỲ đường nào — kể cả h.d.Pool.Exec(…)
// với Deps khai ở module.go, thứ L5-handler không thấy vì handler.go không
// import gì. Một vi phạm cho mỗi DÒNG (một lệnh gọi chạm cả pgxpool lẫn
// pgconn vẫn là một chỗ phải sửa).
//
// Giới hạn: wrapper viết tay che hết kiểu DB (interface ở module.go với
// Exec(ctx, sql string) error) thì handler vẫn chạy SQL được mà không chạm
// kiểu nào ở đây — ép bằng review, như nửa Sprintf của luật 6.
func (c *chiMuc) luatHandlerKieu() []ViPham {
	var vs []ViPham
	for _, f := range c.r.Files {
		if !laFileHandler(f.Rel) {
			continue
		}
		theoDong := map[int][]DungKieu{}
		var dongs []int
		for _, d := range f.DungKieu {
			if !c.laImportDB(d.Pkg) {
				continue
			}
			if _, co := theoDong[d.Dong]; !co {
				dongs = append(dongs, d.Dong)
			}
			theoDong[d.Dong] = append(theoDong[d.Dong], d)
		}
		slices.Sort(dongs)
		for _, n := range dongs {
			ds := theoDong[n]
			var pkgs []string
			for _, d := range ds {
				pkgs = append(pkgs, d.Pkg)
			}
			vs = append(vs, ViPham{LuatHandlerKieu, f.Rel, fmt.Sprintf(
				"dòng %d: %s dùng %s — handler không chạm DB, kể cả qua field/biến khai ở file khác; "+
					"giữ interface service, không giữ pool/Queries (ADR-004 §5 luật 5, §8.1)",
				n, ds[0].Ma, strings.Join(hop(pkgs), ", "))})
		}
	}
````

Trong `test/arch/rules_test.go`, thay:

````go
}

// ---- shadowproxy ----

func (c *chiMuc) luatShadowProxy() []ViPham {
	goc, co := c.pkg[relShadowProxy]
	if !co {
		return nil // repo thật: kiemKhongRong bảo đảm package này có mặt
	}
	cam := func(rel string) bool { return duoiMot(rel, shadowProxyCam) || c.viTri(rel).loai == loaiContext }
	thuTu, cha := c.duongDi(goc, false, func(rel string) bool { return !cam(rel) })
	var vs []ViPham
	for _, n := range thuTu {
		if cam(n) {
			vs = append(vs, ViPham{LuatShadow, relShadowProxy, "phụ thuộc " + chuoi(cha, relShadowProxy, n) +
				" — proxy là đường cutover/rollback, không được kéo Postgres/Redis/RabbitMQ/Elasticsearch hay nghiệp vụ vào"})
		}
	}
	// Kiểm import ngoài module (driver trực tiếp) của cmd/shadowproxy và các
	// package nó phụ thuộc (trừ những package bị cấm ngay).
	for _, n := range append([]string{relShadowProxy}, thuTu...) {
		if cam(n) {
			continue // bỏ qua package đã bị báo cấm trong bước trên
		}
		pk, ok := c.pkg[n]
		if !ok {
			continue
		}
		for _, imp := range pk.Imports {
			for _, tienTo := range shadowProxyCanImport {
				// HasPrefix thuần (không duoi): bắt cả wrapper cùng tiền tố,
				// vd github.com/jackc/pgx-shopspring-decimal.
				if strings.HasPrefix(imp, tienTo) {
					vs = append(vs, ViPham{LuatShadow, relShadowProxy, "phụ thuộc " + chuoi(cha, relShadowProxy, n) +
						" import " + imp + " — proxy không được import driver " + tienTo})
				}
			}
		}
	}
````

bằng:

````go
}

// ---- mirror ----

// luatMirror (spec SP1 §4.3): chỉ đúng các package trong mirrorDuocImport
// được import relMirror (hoặc gói con của nó), cả trong file test; riêng
// relMirror được tự import trong file test (package mirror_test). Chỉ xét
// import TRỰC TIẾP: context gọi ratelimit — thứ bên trong đọc cờ — là đúng
// thiết kế.
func (c *chiMuc) luatMirror() []ViPham {
	var vs []ViPham
	for _, pk := range c.r.Pkgs {
		if pk.Rel == relMirror || slices.Contains(mirrorDuocImport, pk.Rel) {
			continue
		}
		for _, nhom := range []struct {
			imps []string
			test bool
		}{{pk.Imports, false}, {pk.TestImports, true}} {
			for _, imp := range nhom.imps {
				if rel, ok := c.relCua(imp); ok && duoi(rel, relMirror) {
					vs = append(vs, ViPham{LuatMirror, pk.Rel, fmt.Sprintf(
						"import %q%s — chỉ %s được đọc cờ mirror: nó là cách DUY NHẤT để Go chạy khác đi giữa "+
							"shadow và thật (spec SP1 §4.3, mirrorDuocImport ở policy_test.go)",
						rel, trongTest(nhom.test), strings.Join(mirrorDuocImport, ", "))})
				}
			}
		}
	}
	return vs
}

// ---- shadowproxy ----

// luatShadowProxy duyệt theo chiều rộng bao đóng phụ thuộc (không test) của
// cmd/shadowproxy. Nút trong module mang tên rel và đi theo Pkg.Imports (gồm
// cả file bị build tag loại trừ); nút NGOÀI module mang import path và đi theo
// DepsNgoai (go list -deps, R-12) — nhờ vậy driver bị một thư viện ngoài kéo
// vào cũng bị bắt. Dừng ở nút bị cấm đầu tiên trên mỗi đường; mỗi nút báo
// một lần, theo đường ngắn nhất.
func (c *chiMuc) luatShadowProxy() []ViPham {
	if _, co := c.pkg[relShadowProxy]; !co {
		return nil // repo thật: kiemKhongRong bảo đảm package này có mặt
	}
	cha := map[string]string{relShadowProxy: relShadowProxy}
	hang := []string{relShadowProxy}
	var vs []ViPham
	bao := func(n, ly string) {
		vs = append(vs, ViPham{LuatShadow, relShadowProxy, "phụ thuộc " + chuoi(cha, relShadowProxy, n) + " — " + ly})
	}
	for len(hang) > 0 {
		n := hang[0]
		hang = hang[1:]
		imps := c.r.DepsNgoai[n]
		if pk, ok := c.pkg[n]; ok {
			imps = pk.Imports
		}
		for _, imp := range imps {
			ten, trong := c.relCua(imp)
			if !trong {
				ten = imp
			}
			if _, da := cha[ten]; da {
				continue
			}
			cha[ten] = n
			if trong && (duoiMot(ten, shadowProxyCam) || c.viTri(ten).loai == loaiContext) {
				bao(ten, "proxy là đường cutover/rollback, không được kéo Postgres/Redis/RabbitMQ/Elasticsearch hay nghiệp vụ vào")
				continue
			}
			// HasPrefix thuần (không duoi): bắt cả wrapper cùng tiền tố, vd
			// github.com/jackc/pgx-shopspring-decimal.
			if i := slices.IndexFunc(shadowProxyCanImport, func(p string) bool { return strings.HasPrefix(imp, p) }); !trong && i >= 0 {
				bao(ten, "proxy không được kéo driver "+shadowProxyCanImport[i]+" vào, kể cả gián tiếp qua thư viện ngoài")
				continue
			}
			hang = append(hang, ten)
		}
	}
````

Trong `test/arch/deps_test.go`, thay:

````go
import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
````

bằng:

````go
import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
````

Trong `test/arch/deps_test.go`, thay:

````go
// không cần hạ tầng, chỉ cần binary `go` trong PATH.
//
// Hai nguồn dữ liệu, mỗi nguồn làm một việc mà nguồn kia không làm được:
//
//  1. `go list -e -json=<trường> ./...` — danh sách package CHÍNH THỨC của
//     module (import path, tên package, import của file thường và file test).
//     KHÔNG dùng -deps: -deps kéo cả ~1.200 package stdlib/thư viện, 16 MB
//     JSON, 0,29 s — so với 20 KB, 0,07 s khi bỏ nó (đo 2026-09-18). Mọi đích
//     mà luật quan tâm (context, platform/pg|redis|mq, platformdb) đều nằm
//     dưới internal/ của module, và code ngoài module không import được
//     internal/ của ta, nên bao đóng bắc cầu tính trên riêng package trong
//     module (rules_test.go, duongDi) là ĐỦ.
//
//  2. Lượt quét file (filepath.WalkDir + go/parser, chế độ ImportsOnly) — cho
````

bằng:

````go
// không cần hạ tầng, chỉ cần binary `go` trong PATH.
//
// Ba nguồn dữ liệu, mỗi nguồn làm một việc mà nguồn kia không làm được:
//
//  1. `go list -e -json=<trường> ./...` — danh sách package CHÍNH THỨC của
//     module (import path, tên package, import của file thường và file test).
//     KHÔNG dùng -deps ở đây: -deps kéo cả ~1.200 package stdlib/thư viện, 16
//     MB JSON, 0,29 s — so với 20 KB, 0,07 s khi bỏ nó (đo 2026-09-18). Mọi
//     đích mà luật mức package quan tâm (context, platform/pg|redis|mq,
//     platformdb, mirror) đều nằm dưới internal/ của module, và code ngoài
//     module không import được internal/ của ta, nên bao đóng bắc cầu tính
//     trên riêng package trong module (rules_test.go, duongDi) là ĐỦ.
//
//  2. Lượt quét file (filepath.WalkDir + go/parser, chế độ ImportsOnly) — cho
````

Trong `test/arch/deps_test.go`, thay:

````go
//     mở mọi thư mục và mọi file .go của module, nên mọi thay đổi đều làm
//     hỏng cache.

// TestKienTruc_RepoThat chạy mọi luật trên chính repo này.
func TestKienTruc_RepoThat(t *testing.T) {
	goc, err := timGocModule()
	if err != nil {
````

bằng:

````go
//     mở mọi thư mục và mọi file .go của module, nên mọi thay đổi đều làm
//     hỏng cache.
//
//  3. `go list -deps` có đích hẹp, cho hai việc mà (1) không làm được:
//     - `./cmd/shadowproxy`: bao đóng ĐẦY ĐỦ của proxy, gồm package NGOÀI
//     module (Repo.DepsNgoai) — driver có thể bị một thư viện ngoài kéo vào
//     (R-12). ~190 package, ~0,05 s.
//     - `-export` trên đúng các package trong internal/ có handler*.go:
//     export data cho go/types kiểm có kiểu handler (L5-kieu, ADR-004 §8.1;
//     vì sao không dùng importer "source": xem napDungKieu).

// TestKienTruc_RepoThat chạy mọi luật trên chính repo này.
func TestKienTruc_RepoThat(t *testing.T) {
	t.Parallel() // ba test gọi go list chạy song song: tổng thời gian ≈ test chậm nhất
	goc, err := timGocModule()
	if err != nil {
````

Trong `test/arch/deps_test.go`, thay:

````go
// minh phần nạp dữ liệu không làm luật mù.
func TestNapRepo_BatViPhamThatTrenDia(t *testing.T) {
	goc := t.TempDir()
	viet := func(rel, noiDung string) {
````

bằng:

````go
// minh phần nạp dữ liệu không làm luật mù.
func TestNapRepo_BatViPhamThatTrenDia(t *testing.T) {
	t.Parallel()
	goc := t.TempDir()
	viet := func(rel, noiDung string) {
````

Trong `test/arch/deps_test.go`, thay:

````go
		}
	}
	return r, loi, nil
}

````

bằng:

````go
		}
	}

	// R-12: bao đóng ĐẦY ĐỦ của cmd/shadowproxy, kể cả package ngoài module.
	if vaNhan[relShadowProxy] {
		ds, err := goListDeps(goc, false, "./"+relShadowProxy)
		if err != nil {
			return Repo{}, nil, err
		}
		r.DepsNgoai = map[string][]string{}
		for _, d := range ds {
			if _, trong := relTrongModule(module, d.ImportPath); trong {
				continue // package trong module: luật đi theo Pkgs (gồm cả file bị build tag loại)
			}
			if d.Error != nil {
				loi = append(loi, d.ImportPath+": "+d.Error.Err)
			}
			r.DepsNgoai[d.ImportPath] = d.Imports
		}
	}

	// L5-kieu: go/types trên các package có handler*.go.
	loiKieu, err := napDungKieu(goc, module, r.Files)
	if err != nil {
		return Repo{}, nil, err
	}
	return r, append(loi, loiKieu...), nil
}

// goListDep: một package trong output `go list -deps` (thiếu trường ⇒ rỗng).
type goListDep struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	Imports    []string
	Export     string
	DepOnly    bool
	Error      *struct{ Err string }
}

// goListDeps chạy `go list -e -deps [-export] <dich...>` ở goc. -export build
// (hoặc lấy từ build cache) export data của mọi package trong bao đóng.
func goListDeps(goc string, export bool, dich ...string) ([]goListDep, error) {
	args := []string{"list", "-e", "-deps", "-json=ImportPath,Dir,GoFiles,Imports,Export,DepOnly,Error"}
	if export {
		args = append(args, "-export")
	}
	cmd := exec.Command("go", append(args, dich...)...)
	cmd.Dir = goc
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go %s %s ở %s: %v\n%s", strings.Join(args, " "), strings.Join(dich, " "), goc, err, stderr.String())
	}
	var ds []goListDep
	dec := json.NewDecoder(&out)
	for {
		var d goListDep
		err := dec.Decode(&d)
		if errors.Is(err, io.EOF) {
			return ds, nil
		}
		if err != nil {
			return nil, fmt.Errorf("giải mã output go list -deps: %w", err)
		}
		ds = append(ds, d)
	}
}

// napDungKieu type-check (go/types) mọi package trong internal/ có
// handler*.go (không _test, không bị build tag loại) và ghi File.DungKieu cho
// các file handler đó (files sửa tại chỗ).
//
// Import của package lấy từ EXPORT DATA mà `go list -export` để trong build
// cache (importer "gc"), không từ mã nguồn. Importer "source" type-check lại
// mọi phụ thuộc từ mã nguồn và gọi một tiến trình go list cho MỖI package
// ngoài stdlib — đo 2026-09-19: 2 phút 59 giây cho internal/health
// (go-elasticsearch kéo theo ~1.100 package), 5,2 s cho internal/platform/pg,
// 3,6 s cho internal/platform/httpx; cách này: ~0,35 s go list + ~0,1 s
// type-check cho internal/health. Vẫn chỉ stdlib.
func napDungKieu(goc, module string, files []File) ([]string, error) {
	thuMuc := map[string]bool{}
	for _, f := range files {
		if !laFileHandler(f.Rel) || !duoi(f.Rel, "internal") {
			continue
		}
		d := path.Dir(f.Rel)
		khop, err := build.Default.MatchFile(filepath.Join(goc, filepath.FromSlash(d)), path.Base(f.Rel))
		if err != nil {
			return nil, err
		}
		if khop {
			thuMuc[d] = true
		}
	}
	if len(thuMuc) == 0 {
		return nil, nil
	}
	var dich []string
	for _, d := range slices.Sorted(maps.Keys(thuMuc)) {
		dich = append(dich, "./"+d)
	}
	ds, err := goListDeps(goc, true, dich...)
	if err != nil {
		return nil, err
	}
	exp := map[string]string{}
	for _, d := range ds {
		if d.Export != "" {
			exp[d.ImportPath] = d.Export
		}
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(p string) (io.ReadCloser, error) {
		f, ok := exp[p]
		if !ok {
			return nil, fmt.Errorf("go list -export không có export data cho %s", p)
		}
		return os.Open(f)
	})
	chiSo := map[string]int{}
	for i, f := range files {
		chiSo[f.Rel] = i
	}
	var loi []string
	for _, d := range ds {
		if d.DepOnly {
			continue
		}
		if d.Error != nil {
			loi = append(loi, d.ImportPath+": "+d.Error.Err)
			continue
		}
		rel, _ := relTrongModule(module, d.ImportPath)
		asts := map[string]*ast.File{}
		for _, ten := range d.GoFiles {
			af, err := parser.ParseFile(fset, filepath.Join(d.Dir, ten), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			asts[path.Join(rel, ten)] = af
		}
		dung, err := dungKieuCuaPkg(fset, d.ImportPath, asts, imp)
		if err != nil {
			loi = append(loi, "go/types "+d.ImportPath+": "+err.Error())
			continue
		}
		for f, du := range dung {
			files[chiSo[f]].DungKieu = du
		}
	}
	return loi, nil
}

// dungKieuCuaPkg type-check một package (files: rel → AST của MỌI file không
// test của package) và trả DungKieu của từng file handler*.go: mọi object
// (Info.Uses, Info.Selections) và mọi kiểu (Info.Types, kiểu của object,
// kiểu receiver của selection) thuộc package KHÁC. Mỗi (dòng, package) giữ
// một biểu thức: cột nhỏ nhất, rồi ngắn nhất — vd h.d.Pool thay vì
// h.d.Pool.Exec(ctx, "...").
func dungKieuCuaPkg(fset *token.FileSet, duongPkg string, files map[string]*ast.File, imp types.Importer) (map[string][]DungKieu, error) {
	var asts []*ast.File
	relCuaTen := map[string]string{}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		asts = append(asts, files[rel])
		relCuaTen[fset.File(files[rel].Pos()).Name()] = rel
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	if _, err := (&types.Config{Importer: imp}).Check(duongPkg, fset, asts, info); err != nil {
		return nil, err
	}

	type khoa struct {
		rel  string
		dong int
		pkg  string
	}
	type ung struct {
		cot, dai int
		ma       string
	}
	tot := map[khoa]ung{}
	ghi := func(n ast.Node, ma, pkg string) {
		if pkg == duongPkg {
			return
		}
		p := fset.Position(n.Pos())
		rel := relCuaTen[p.Filename]
		if !laFileHandler(rel) {
			return
		}
		k, u := khoa{rel, p.Line, pkg}, ung{p.Column, int(n.End() - n.Pos()), ma}
		if cu, co := tot[k]; !co || u.cot < cu.cot || (u.cot == cu.cot && u.dai < cu.dai) {
			tot[k] = u
		}
	}
	ghiKieu := func(n ast.Node, ma string, t types.Type) {
		pkgCuaKieu(t, func(pkg string) { ghi(n, ma, pkg) })
	}
	ghiObj := func(n ast.Node, ma string, o types.Object) {
		if o.Pkg() != nil {
			ghi(n, ma, o.Pkg().Path())
		}
		ghiKieu(n, ma, o.Type())
	}
	for id, o := range info.Uses {
		ghiObj(id, id.Name, o)
	}
	for sel, s := range info.Selections {
		ma := types.ExprString(sel)
		ghiObj(sel, ma, s.Obj())
		ghiKieu(sel, ma, s.Recv())
	}
	for e, tv := range info.Types {
		if id, ok := e.(*ast.Ident); ok {
			if _, laBuiltin := info.Uses[id].(*types.Builtin); laBuiltin {
				continue // len/cap/append…: chữ ký đã thế kiểu theo đối số — đối số tự được ghi, tên rõ hơn
			}
		}
		ghiKieu(e, types.ExprString(e), tv.Type)
	}

	type dong struct {
		k khoa
		u ung
	}
	var ds []dong
	for k, u := range tot {
		ds = append(ds, dong{k, u})
	}
	slices.SortFunc(ds, func(a, b dong) int {
		return cmp.Or(cmp.Compare(a.k.rel, b.k.rel), cmp.Compare(a.k.dong, b.k.dong),
			cmp.Compare(a.u.cot, b.u.cot), cmp.Compare(a.u.dai, b.u.dai), cmp.Compare(a.k.pkg, b.k.pkg))
	})
	out := map[string][]DungKieu{}
	for _, d := range ds {
		out[d.k.rel] = append(out[d.k.rel], DungKieu{Dong: d.k.dong, Ma: d.u.ma, Pkg: d.k.pkg})
	}
	return out, nil
}

// pkgCuaKieu gọi gap với package của mọi kiểu có tên xuất hiện trong t, mở
// con trỏ, slice, array, map, chan, tuple, chữ ký hàm (receiver, tham số, kết
// quả) và đối số kiểu. KHÔNG mở phần bên trong của kiểu có tên (struct Deps
// của package không kéo theo field *pgxpool.Pool — chỉ khi field được chọn).
func pkgCuaKieu(t types.Type, gap func(pkg string)) {
	if t == nil {
		return
	}
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		if p := t.Obj().Pkg(); p != nil {
			gap(p.Path())
		}
		for i := range t.TypeArgs().Len() {
			pkgCuaKieu(t.TypeArgs().At(i), gap)
		}
	case *types.Pointer:
		pkgCuaKieu(t.Elem(), gap)
	case *types.Slice:
		pkgCuaKieu(t.Elem(), gap)
	case *types.Array:
		pkgCuaKieu(t.Elem(), gap)
	case *types.Chan:
		pkgCuaKieu(t.Elem(), gap)
	case *types.Map:
		pkgCuaKieu(t.Key(), gap)
		pkgCuaKieu(t.Elem(), gap)
	case *types.Tuple:
		for i := range t.Len() {
			pkgCuaKieu(t.At(i).Type(), gap)
		}
	case *types.Signature:
		if r := t.Recv(); r != nil {
			pkgCuaKieu(r.Type(), gap)
		}
		pkgCuaKieu(t.Params(), gap)
		pkgCuaKieu(t.Results(), gap)
	}
}

````

- [ ] **Step 4: Chạy test, thấy xanh; chứng minh luật có răng trên repo thật**

Run: `go vet ./test/arch/ && go test ./test/arch/ -short -count=1`
Expected: `ok  	github.com/ddevtk/flash-sale-golang/test/arch	0.8…s`

Ba lần gài vi phạm lên repo thật. Mỗi lần đỏ đúng một vi phạm, và **gỡ ngay** sau đó. Trên `3def210`, trước task này, lần (a) và lần (b) đều **xanh**.

(a) L5-kieu: handler chạm pool qua `h.d`, không import gì.

```bash
printf '\nfunc (h *Handler) xoaThu(r *http.Request) {\n\t_, _ = h.d.Pool.Exec(r.Context(), "DELETE FROM catalog.products")\n}\n' >> internal/health/handler.go
go build ./... && go test ./test/arch/ -short -count=1 -run TestKienTruc_RepoThat
git checkout -- internal/health/handler.go
```

Expected: FAIL với đúng một dòng. Số dòng là dòng vừa thêm (169 trên `3def210`).

```text
[L5-kieu] internal/health/handler.go: dòng 169: h.d.Pool dùng github.com/jackc/pgx/v5/pgconn, github.com/jackc/pgx/v5/pgxpool — handler không chạm DB, kể cả qua field/biến khai ở file khác; giữ interface service, không giữ pool/Queries (ADR-004 §5 luật 5, §8.1)
```

(b) R-12: driver bị thư viện ngoài kéo vào. `pgx-google-uuid` đã có trong `go.mod`.

```bash
printf 'package main\n\nimport _ "github.com/vgarvardt/pgx-google-uuid/v5"\n' > cmd/shadowproxy/zz_r12.go
go test ./test/arch/ -short -count=1 -run TestKienTruc_RepoThat
rm -f cmd/shadowproxy/zz_r12.go
```

Expected: FAIL với:

```text
[shadowproxy] cmd/shadowproxy: phụ thuộc cmd/shadowproxy → github.com/vgarvardt/pgx-google-uuid/v5 → github.com/jackc/pgx/v5/pgtype — proxy không được kéo driver github.com/jackc/pgx vào, kể cả gián tiếp qua thư viện ngoài
```

(c) mirror: package ngoài allowlist đọc cờ. Task 2 đã tạo `internal/platform/mirror`, có `func Is(ctx context.Context) bool`.

```bash
printf 'package health\n\nimport "github.com/ddevtk/flash-sale-golang/internal/platform/mirror"\n\nvar _ = mirror.Is\n' > internal/health/zz_mirror.go
go test ./test/arch/ -short -count=1 -run TestKienTruc_RepoThat
rm -f internal/health/zz_mirror.go
```

Expected: FAIL với:

```text
[mirror] internal/health: import "internal/platform/mirror" — chỉ internal/platform/middleware, internal/platform/obs, internal/platform/ratelimit, cmd/api được đọc cờ mirror: nó là cách DUY NHẤT để Go chạy khác đi giữa shadow và thật (spec SP1 §4.3, mirrorDuocImport ở policy_test.go)
```

Sau ba lần gài: `git status --short` chỉ còn bốn file `test/arch/*_test.go` của task này.

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add test/arch/deps_test.go test/arch/policy_test.go test/arch/rules_test.go test/arch/rules_unit_test.go
git commit -F - <<'EOF'
test(arch): luật 5 có kiểu (go/types), allowlist cờ mirror, R-12 trên go list -deps

- L5-kieu (ADR-004 §8.1): type-check các package trong internal/ có
  handler*.go; handler dùng object/kiểu của pgx, platform/pg hay package
  sqlc qua BẤT KỲ đường nào đều đỏ — bắt được h.d.Pool.Exec(ctx, "...")
  với Deps (có *pgxpool.Pool) khai ở module.go, handler.go không import pgx.
  Import lấy từ export data của `go list -export` (importer "gc"):
  importer "source" mất 2 phút 59 giây cho internal/health.
- mirror (spec SP1 §4.3): chỉ platform/middleware, platform/obs,
  platform/ratelimit, cmd/api được import internal/platform/mirror (test của
  chính mirror được miễn). Xanh khi package chưa tồn tại.
- shadowproxy (R-12): duyệt cả package NGOÀI module theo
  `go list -deps ./cmd/shadowproxy` — driver bị thư viện ngoài kéo vào
  (vd pgx-google-uuid → pgx/v5/pgtype) nay đỏ.
- test/arch -short: 0,29 s → ~0,82 s (ba test gọi go list chạy song song).

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` có dòng `ok  	github.com/ddevtk/flash-sale-golang/test/arch	0.8…s`, và không có dòng `FAIL` nào.

---

### Task 12: Luật ownership (c) theo method sinh + danh sách module đóng

Làm hai mục của ADR-004 §8 (spec SP1 §8).
- **§8.2.** Luật (c) cũ suy module của câu ghi từ **tên file** `.sql`. Nhưng mọi module trong một context đều import được `<ctx>db` chung, nên `catalog/product` vẫn gọi được `ListCategoriesForTree` sinh từ `category.sql`. Luật mới lập map method → file query nguồn từ code sqlc sinh (`<nguồn>.sql.go`). Mọi file `.go`, kể cả `_test.go`, import được package sqlc đó mà có selector trùng tên một method sinh của module khác thì đỏ. Kiểm bằng AST theo tên, **không** dùng `go/types`, vì service gọi query qua interface nhỏ không export (ADR-004 §5): go/types sẽ không thấy kiểu `*Queries` ở đường chính đó.
- **§8.4.** Danh sách module đóng `moduleADR004`. `owner`/`writers`/`readers` trong `db/ownership.yaml` phải có trong danh sách này, nên `catalog/prodcut` đỏ ngay. Trước task này, id đó xanh vì chỉ bị kiểm dạng.

`internal/health` gọi `HealthPing`, method sinh từ `db/query/platform/health.sql`, tức module `platform/health` theo tên file. Nó được khai tường minh trong `moduleGoiNgoaiCay`.

**Files:**
- Modify: `test/arch/policy_test.go`: thêm `moduleADR004` và `moduleGoiNgoaiCay`.
- Modify: `test/arch/ownership_test.go`
  - Header, import, hằng `thuMucInternal`.
  - `loiModuleID` tách thành kiểm dạng (`loiDangModuleID`) + kiểm danh sách đóng.
  - Thêm `moduleDong`, `tapChuoi`, `kiemDanhSachModule`.
  - Thêm `methodSinh`, `kiemGoiMethodSinh`, `ctxCuaThuMucSqlc`, `coTheImportSqlc`, `moduleCuaPkgGo`, `laQueries`.
  - Comment GIỚI HẠN.
- Modify: `db/ownership.yaml`: chỉ comment GIỚI HẠN.
- Test: `test/arch/ownership_test.go`
  - `TestOwnership_TongHop_B_ThamChieuModuleHopLe`: thêm 4 ca.
  - Test mới: `TestOwnership_TongHop_DanhSachModule`, `TestOwnership_DanhSachModuleHopLe`, `TestOwnership_TongHop_C_GoiMethodSinh`, `TestOwnership_GoiMethodSinhDungModule`.

**Interfaces:**
- Consumes:
  - Từ Task 11: không dùng gì mới.
  - Đã có: `contextADR004`, `platformDBDuocImport`, `relPlatformDB`, `relHealth`, `ctxCua`, `duoi`, `duoiMot` (`rules_test.go`/`policy_test.go`); `headerSqlc` (`codegen_test.go`); `moduleCuaFileQuery`, `contextNhieuModule`, `contextMotModule`, `khopLoi`, `baoLoi` (`ownership_test.go`).
- Produces:

  ```go
  var moduleADR004 []string                 // policy_test.go — danh sách module đóng
  var moduleGoiNgoaiCay map[string]string   // policy_test.go — {relHealth: "platform/health"}
  const thuMucInternal = "../../internal"
  func loiDangModuleID(id string) string
  func kiemDanhSachModule(ds []string) []string
  func kiemGoiMethodSinh(files map[string]string) (loi []string, soMethod, soGoi int)
  func moduleCuaPkgGo(d string) string
  ```

- [ ] **Step 1: Viết test đỏ, kèm dữ liệu policy và hai hàm khung**

Hai hàm khung `kiemDanhSachModule` và `kiemGoiMethodSinh` chỉ để biên dịch được. Step 3 thay chúng bằng cài đặt thật.

Trong `test/arch/policy_test.go`, thay:

````go
// ghi LyDo và được duyệt như sửa ADR.
var ngoaiLeADR004 = []NgoaiLe{}

// policyADR004 gom dữ liệu trên thành Policy cho test chạy trên repo thật.
````

bằng:

````go
// ghi LyDo và được duyệt như sửa ADR.
var ngoaiLeADR004 = []NgoaiLe{}

// moduleADR004: danh sách ĐÓNG mọi module hợp lệ (ADR-004 §4, §8.4) — module
// đã có thư mục và module tương lai khai tường minh. owner/writers/readers
// trong db/ownership.yaml phải nằm ở đây: gõ nhầm (catalog/prodcut) đỏ ngay,
// không phải chờ query đầu tiên của module đó bị luật (c) từ chối. Context một
// module ghi đúng tên context; platform/<x> là cơ chế dùng chung ở
// internal/platform/<x>/. Thêm module = sửa ADR-004 §4 + danh sách này trong
// cùng PR.
var moduleADR004 = []string{
	// Bảng ánh xạ 27 module NestJS → Go (ADR-004 §4).
	"catalog/category", "catalog/shop", "catalog/product", "catalog/productview", "catalog/review",
	"catalog/productimage", "catalog/stock",
	"iam/auth", "iam/rbac", "iam/sellerapp",
	"marketing/voucher",
	"trading/cart", "trading/checkout", "trading/order", "trading/payment", "trading/refund", "trading/saga",
	"flashsale", "search", "notification", "featureflag", "upload",

	// platform: SP0 đã có thư mục.
	"platform/authn", "platform/clock", "platform/config", "platform/es", "platform/httpx", "platform/lifecycle",
	"platform/log", "platform/middleware", "platform/mq", "platform/obs", "platform/pg", "platform/platformdb",
	"platform/redis",
	// platform: SP1 lát 1a (spec SP1 §4.3, §7.3, §7.4).
	"platform/mirror", "platform/ratelimit", "platform/guard",
	// platform: tương lai (ADR-004 §4 cây thư mục và bảng ánh xạ).
	"platform/pagination", "platform/storage", "platform/audit", "platform/inbox", "platform/authz",
	"platform/idempotency", "platform/outbox", "platform/jobs",
}

// moduleGoiNgoaiCay: module (cùng dạng id với tên file query) của package Go
// gọi method sqlc mà KHÔNG nằm dưới internal/<ctx>/<module>/,
// internal/<ctx một module>/ hay internal/platform/<x>/. Luật ownership (c)
// theo method sinh cần biết module của bên gọi. Chỉ internal/health: nó gọi
// HealthPing, sinh từ db/query/platform/health.sql (health được import
// platformdb, ADR-004 §5 luật 8), nên module của nó là platform/health.
var moduleGoiNgoaiCay = map[string]string{relHealth: "platform/health"}

// policyADR004 gom dữ liệu trên thành Policy cho test chạy trên repo thật.
````

Trong `test/arch/ownership_test.go`, thay:

````go
	duongOwnership = "../../db/ownership.yaml"
	thuMucQuery    = "../../db/query"
)

````

bằng:

````go
	duongOwnership = "../../db/ownership.yaml"
	thuMucQuery    = "../../db/query"
	thuMucInternal = "../../internal"
)

````

Trong `test/arch/ownership_test.go`, thay:

````go
}

// loiModuleID trả "" nếu id hợp lệ, ngược lại trả mô tả lỗi.
func loiModuleID(id string) string {
````

bằng:

````go
}

// KHUNG — Step 3 thay bằng cài đặt thật.
func kiemDanhSachModule(ds []string) []string { return nil }

// loiModuleID trả "" nếu id hợp lệ, ngược lại trả mô tả lỗi.
func loiModuleID(id string) string {
````

Trong `test/arch/ownership_test.go`, thay:

````go
	return fmt.Sprintf("module %s %s %s: writers của %s không cấp thao tác %s (chủ là %s)", mod, OP, tenHien, mod, g.op, m.Owner)
}

// ─── Test trên file thật của repo ───────────────────────────────────────────
````

bằng:

````go
	return fmt.Sprintf("module %s %s %s: writers của %s không cấp thao tác %s (chủ là %s)", mod, OP, tenHien, mod, g.op, m.Owner)
}

// KHUNG — Step 3 thay bằng cài đặt thật.
func kiemGoiMethodSinh(files map[string]string) (loi []string, soMethod, soGoi int) { return nil, 0, 0 }

// ─── Test trên file thật của repo ───────────────────────────────────────────
````

Trong `test/arch/ownership_test.go`, thay:

````go
			{"readers[gio/cart]", "ADR-004 §4"},
		}},
	}
	for _, c := range cases {
````

bằng:

````go
			{"readers[gio/cart]", "ADR-004 §4"},
		}},
		// Danh sách module đóng (ADR-004 §8.4): đúng dạng, context có thật,
		// nhưng module không có trong moduleADR004 — gõ nhầm.
		{"DO/owner-module-khong-co-trong-danh-sach", datOwner("catalog.products", "catalog/prodcut"),
			[][]string{{"catalog.products: owner", `"catalog/prodcut"`, "moduleADR004"}}},
		{"DO/writer-module-khong-co-trong-danh-sach", suaWriter(func(w *ngoaiLeGhi) { w.Module = "catalog/stok" }),
			[][]string{{"writers[catalog/stok]", "moduleADR004"}}},
		{"DO/reader-module-khong-co-trong-danh-sach", func(f *fileSoHuu) {
			m := f.Tables["catalog.products"]
			m.Readers = []string{"trading/kart", "platform/storage"}
			f.Tables["catalog.products"] = m
		}, [][]string{{"readers[trading/kart]", "moduleADR004"}}},
		{"XANH/module-platform-trong-danh-sach", datOwner("search.search_log", "platform/audit"), nil},
	}
	for _, c := range cases {
````

Trong `test/arch/ownership_test.go`, thay:

````go
			khopLoi(t, kiemQueryGhi(s, f, c.files), c.muon)
		})
	}
}

func TestOwnership_NapYAML_TuChoiSaiDang(t *testing.T) {
````

bằng:

````go
			khopLoi(t, kiemQueryGhi(s, f, c.files), c.muon)
		})
	}
}

// Chính danh sách module đóng cũng là dữ liệu policy: mỗi mục đúng dạng,
// context có thật, không lặp, và mọi context đều có ít nhất một module.
func TestOwnership_TongHop_DanhSachModule(t *testing.T) {
	bo := func(ctx string) []string {
		return slices.DeleteFunc(slices.Clone(moduleADR004), func(id string) bool { return ctxCua(id) == ctx })
	}
	cases := []struct {
		ten  string
		ds   []string
		muon [][]string
	}{
		{"XANH/danh-sach-that", slices.Clone(moduleADR004), nil},
		{"DO/khai-lap", append(slices.Clone(moduleADR004), "catalog/shop"),
			[][]string{{`"catalog/shop"`, "khai lặp"}}},
		{"DO/context-khong-co", append(slices.Clone(moduleADR004), "kho/stock"),
			[][]string{{`"kho/stock"`, "ADR-004 §4"}}},
		{"DO/context-nhieu-module-thieu-module", append(slices.Clone(moduleADR004), "catalog"),
			[][]string{{`"catalog"`, "nhiều module"}}},
		{"DO/context-mot-module-co-module-con", append(slices.Clone(moduleADR004), "search/log"),
			[][]string{{`"search/log"`, "một module"}}},
		{"DO/context-khong-con-module-nao", bo("trading"),
			[][]string{{"context trading", "không có module nào"}}},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			khopLoi(t, kiemDanhSachModule(c.ds), c.muon)
		})
	}
}

func TestOwnership_DanhSachModuleHopLe(t *testing.T) {
	baoLoi(t, "danh sách module đóng moduleADR004", kiemDanhSachModule(moduleADR004))
}

// ─── Luật (c) theo method sinh (ADR-004 §8.2, spec SP1 §8) ──────────────────

// Mã nguồn tổng hợp: một file sqlc sinh (dòng đầu là headerSqlc) chứa các
// method trên *Queries, sinh từ db/query/<ctx>/<nguon>.
func fileSinhTongHop(nguon string, methods ...string) string {
	s := headerSqlc + "\n// versions:\n//   sqlc v1.31.1\n// source: " + nguon + "\n\npackage db\n\nimport \"context\"\n"
	for _, m := range methods {
		s += "\nfunc (q *Queries) " + m + "(ctx context.Context) error { return nil }\n"
	}
	return s
}

func TestOwnership_TongHop_C_GoiMethodSinh(t *testing.T) {
	coBan := map[string]string{
		// WithTx ở db.go (không phải *.sql.go): không phải method sinh từ query.
		"internal/catalog/internal/catalogdb/db.go": headerSqlc + "\n\npackage catalogdb\n\ntype Queries struct{}\n\n" +
			"func (q *Queries) WithTx() *Queries { return q }\n",
		"internal/catalog/internal/catalogdb/category.sql.go":   fileSinhTongHop("category.sql", "ListCategoriesForTree"),
		"internal/catalog/internal/catalogdb/shop_admin.sql.go": fileSinhTongHop("shop_admin.sql", "ListShopsForAdmin"),
		"internal/platform/platformdb/health.sql.go":            fileSinhTongHop("health.sql", "HealthPing"),
		// Gọi qua interface nhỏ không export (ADR-004 §5) vẫn là selector cùng tên.
		"internal/catalog/category/service.go": "package category\n\nfunc (s *Service) Tree(ctx context.Context) {\n" +
			"\ts.q.ListCategoriesForTree(ctx)\n}\n",
		"internal/catalog/shop/module.go": "package shop\n\nfunc New(q *catalogdb.Queries) {\n\tq.WithTx().ListShopsForAdmin(nil)\n}\n",
		"internal/health/checks.go":       "package health\n\nfunc ping() {\n\tplatformdb.New(nil).HealthPing(nil)\n}\n",
	}
	cases := []struct {
		ten  string
		them map[string]string
		muon [][]string
	}{
		{"XANH/moi-module-goi-method-cua-file-minh", nil, nil},
		{"XANH/cung-ten-o-context-khac-khong-lien-quan", map[string]string{
			// search không import được catalogdb (compiler): trùng tên là chuyện khác.
			"internal/search/service.go": "package search\n\nfunc f(x t) { x.ListCategoriesForTree(nil) }\n",
		}, nil},
		{"XANH/file-khong-header-sqlc-khong-phai-file-sinh", map[string]string{
			"internal/catalog/internal/catalogdb/tay.sql.go": "package catalogdb\n\nfunc (q *Queries) Tay() {}\n",
			"internal/catalog/product/service.go":            "package product\n\nfunc f(q *catalogdb.Queries) { q.Tay() }\n",
		}, nil},
		{"DO/module-khac-cung-context-goi-qua-interface", map[string]string{
			"internal/catalog/product/service.go": "package product\n\nfunc f(q querier) {\n\tq.ListCategoriesForTree(nil)\n}\n",
		}, [][]string{{"internal/catalog/product/service.go:4", "module catalog/product gọi ListCategoriesForTree",
			"db/query/catalog/category.sql (module catalog/category)"}}},
		{"DO/method-value-khong-goi-van-tinh", map[string]string{
			"internal/catalog/review/service.go": "package review\n\nvar f = (*catalogdb.Queries).ListShopsForAdmin\n",
		}, [][]string{{"internal/catalog/review/service.go:3", "module catalog/review", "shop_admin.sql (module catalog/shop)"}}},
		{"DO/goi-trong-file-test", map[string]string{
			"internal/catalog/shop/store_integration_test.go": "package shop\n\nfunc T() {\n\tq.ListCategoriesForTree(nil)\n}\n",
		}, [][]string{{"internal/catalog/shop/store_integration_test.go:4", "module catalog/shop"}}},
		{"DO/platform-module-khac-goi-method-cua-health", map[string]string{
			"internal/platform/audit/audit.go": "package audit\n\nfunc f() {\n\tplatformdb.New(nil).HealthPing(nil)\n}\n",
		}, [][]string{{"internal/platform/audit/audit.go:4", "module platform/audit gọi HealthPing",
			"db/query/platform/health.sql (module platform/health)"}}},
		{"DO/khong-suy-duoc-module-ben-goi", map[string]string{
			"internal/catalog/x.go": "package catalog\n\nfunc f() {\n\tq.ListShopsForAdmin(nil)\n}\n",
		}, [][]string{{"internal/catalog/x.go:4", "không suy được module"}}},
		{"DO/file-sinh-sai-quy-uoc-ten", map[string]string{
			"internal/catalog/internal/catalogdb/Category.sql.go": fileSinhTongHop("Category.sql", "ListX"),
		}, [][]string{{"internal/catalog/internal/catalogdb/Category.sql.go", "db/query/catalog/Category.sql", "tên package Go"}}},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			files := maps.Clone(coBan)
			maps.Copy(files, c.them)
			loi, _, _ := kiemGoiMethodSinh(files)
			khopLoi(t, loi, c.muon)
		})
	}
}

func TestOwnership_GoiMethodSinhDungModule(t *testing.T) {
	files := map[string]string{}
	err := filepath.WalkDir(thuMucInternal, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		rel, err := filepath.Rel(thuMucInternal, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		files["internal/"+filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatalf("duyệt %s: %v", thuMucInternal, err)
	}
	loi, soMethod, soGoi := kiemGoiMethodSinh(files)
	// Chặn xanh rỗng: repo luôn có HealthPing (platformdb) và lời gọi của nó ở
	// internal/health/checks.go.
	if soMethod == 0 || soGoi == 0 {
		t.Fatalf("thấy %d method sinh, %d lời gọi — header sqlc, đường dẫn hay cây đã đổi? Luật đang xanh vì không kiểm gì",
			soMethod, soGoi)
	}
	baoLoi(t, "(c) module chỉ gọi method sinh từ file query của mình", loi)
	t.Logf("đã kiểm %d method sinh, %d lời gọi", soMethod, soGoi)
}

func TestOwnership_NapYAML_TuChoiSaiDang(t *testing.T) {
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go vet ./test/arch/ && go test ./test/arch/ -short -count=1 -run TestOwnership`
Expected: FAIL. Đúng các ca sau đỏ (lần chạy thật). Các ca `XANH/…` và các test ownership cũ đều xanh.

````text
--- FAIL: TestOwnership_TongHop_B_ThamChieuModuleHopLe
    --- FAIL: TestOwnership_TongHop_B_ThamChieuModuleHopLe/DO/owner-module-khong-co-trong-danh-sach
        ownership_test.go:805: mong 1 lỗi, có 0:
    --- FAIL: TestOwnership_TongHop_B_ThamChieuModuleHopLe/DO/writer-module-khong-co-trong-danh-sach
    --- FAIL: TestOwnership_TongHop_B_ThamChieuModuleHopLe/DO/reader-module-khong-co-trong-danh-sach
--- FAIL: TestOwnership_TongHop_DanhSachModule
    --- FAIL: TestOwnership_TongHop_DanhSachModule/DO/khai-lap
    --- FAIL: TestOwnership_TongHop_DanhSachModule/DO/context-khong-co
    --- FAIL: TestOwnership_TongHop_DanhSachModule/DO/context-nhieu-module-thieu-module
    --- FAIL: TestOwnership_TongHop_DanhSachModule/DO/context-mot-module-co-module-con
    --- FAIL: TestOwnership_TongHop_DanhSachModule/DO/context-khong-con-module-nao
--- FAIL: TestOwnership_TongHop_C_GoiMethodSinh
    --- FAIL: TestOwnership_TongHop_C_GoiMethodSinh/DO/module-khac-cung-context-goi-qua-interface
    --- FAIL: TestOwnership_TongHop_C_GoiMethodSinh/DO/method-value-khong-goi-van-tinh
    --- FAIL: TestOwnership_TongHop_C_GoiMethodSinh/DO/goi-trong-file-test
    --- FAIL: TestOwnership_TongHop_C_GoiMethodSinh/DO/platform-module-khac-goi-method-cua-health
    --- FAIL: TestOwnership_TongHop_C_GoiMethodSinh/DO/khong-suy-duoc-module-ben-goi
    --- FAIL: TestOwnership_TongHop_C_GoiMethodSinh/DO/file-sinh-sai-quy-uoc-ten
--- FAIL: TestOwnership_GoiMethodSinhDungModule
    ownership_test.go:1036: thấy 0 method sinh, 0 lời gọi — header sqlc, đường dẫn hay cây đã đổi? Luật đang xanh vì không kiểm gì
````

Mỗi ca `DO/…` báo `mong N lỗi, có 0`.

- [ ] **Step 3: Cài đặt**

Trong `test/arch/ownership_test.go`, thay:

````go
//	(b) Mọi tham chiếu module (owner, writers, readers) trỏ tới context hợp lệ
//	    ở ADR-004 §4, đúng dạng <ctx>/<module>, hoặc <ctx> nếu là context một
//	    module. Mỗi ngoại lệ ghi phải có lý do, và các cột trong update phải có
//	    thật.
//	(c) Mọi INSERT/UPDATE/DELETE/TRUNCATE/MERGE trong
//	    db/query/<ctx>/<module>[_<chủ đề>].sql chỉ được nhắm bảng do module đó
//	    sở hữu, hoặc bảng có module đó trong writers: đúng thao tác, và nếu là
//	    UPDATE thì đúng cột.
//
// Phía ĐỌC không ép ở đây. ADR-004 §6: đọc chéo giữ trật tự bằng header
````

bằng:

````go
//	(b) Mọi tham chiếu module (owner, writers, readers) trỏ tới context hợp lệ
//	    ở ADR-004 §4, đúng dạng <ctx>/<module>, hoặc <ctx> nếu là context một
//	    module, VÀ có trong danh sách module đóng moduleADR004 (ADR-004 §8.4).
//	    Mỗi ngoại lệ ghi phải có lý do, và các cột trong update phải có thật.
//	(c) Mọi INSERT/UPDATE/DELETE/TRUNCATE/MERGE trong
//	    db/query/<ctx>/<module>[_<chủ đề>].sql chỉ được nhắm bảng do module đó
//	    sở hữu, hoặc bảng có module đó trong writers: đúng thao tác, và nếu là
//	    UPDATE thì đúng cột. Và module chỉ được gọi method sqlc sinh từ file
//	    query của chính nó (kiemGoiMethodSinh, ADR-004 §8.2).
//
// Phía ĐỌC không ép ở đây. ADR-004 §6: đọc chéo giữ trật tự bằng header
````

Trong `test/arch/ownership_test.go`, thay:

````go
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
````

bằng:

````go
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
````

Trong `test/arch/ownership_test.go`, thay:

````go
}

// KHUNG — Step 3 thay bằng cài đặt thật.
func kiemDanhSachModule(ds []string) []string { return nil }

// loiModuleID trả "" nếu id hợp lệ, ngược lại trả mô tả lỗi.
func loiModuleID(id string) string {
	p := strings.Split(id, "/")
	switch {
````

bằng:

````go
}

// moduleDong: tập của moduleADR004 (policy_test.go), danh sách module đóng.
var moduleDong = tapChuoi(moduleADR004)

func tapChuoi(ds []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range ds {
		m[s] = true
	}
	return m
}

// loiModuleID trả "" nếu id hợp lệ — đúng dạng VÀ có trong danh sách module
// đóng (ADR-004 §8.4) — ngược lại trả mô tả lỗi.
func loiModuleID(id string) string {
	if e := loiDangModuleID(id); e != "" {
		return e
	}
	if !moduleDong[id] {
		return fmt.Sprintf("%q: không có trong danh sách module đóng moduleADR004 (policy_test.go) — gõ nhầm? "+
			"Module mới phải khai ở ADR-004 §4 và moduleADR004 trước (ADR-004 §8.4)", id)
	}
	return ""
}

// kiemDanhSachModule: chính danh sách module đóng phải đúng dạng, không lặp,
// và mọi context (kể cả platform) có ít nhất một module — bỏ một context
// khỏi policy thì các mục của nó đỏ ở đây.
func kiemDanhSachModule(ds []string) []string {
	var loi []string
	daThay, coModule := map[string]bool{}, map[string]bool{}
	for _, id := range ds {
		if e := loiDangModuleID(id); e != "" {
			loi = append(loi, "moduleADR004: "+e)
			continue
		}
		if daThay[id] {
			loi = append(loi, fmt.Sprintf("moduleADR004: %q khai lặp", id))
		}
		daThay[id] = true
		coModule[ctxCua(id)] = true
	}
	for _, ctx := range slices.Sorted(maps.Keys(contextNhieuModule)) {
		if !coModule[ctx] {
			loi = append(loi, "moduleADR004: context "+ctx+" không có module nào — khai module của nó (ADR-004 §4)")
		}
	}
	for _, ctx := range slices.Sorted(maps.Keys(contextMotModule)) {
		if !coModule[ctx] {
			loi = append(loi, "moduleADR004: context "+ctx+" không có module nào — context một module ghi đúng tên context")
		}
	}
	return loi
}

// loiDangModuleID trả "" nếu id đúng dạng <ctx>/<module> hoặc <ctx> với
// context có thật (chưa xét danh sách đóng), ngược lại trả mô tả lỗi.
func loiDangModuleID(id string) string {
	p := strings.Split(id, "/")
	switch {
````

Trong `test/arch/ownership_test.go`, thay:

````go
//
// GIỚI HẠN:
//   - TRONG MỘT CONTEXT: module chỉ được suy ra từ TÊN FILE. Mọi module trong
//     context đều import được package `<ctx>db` chung, nên một module CÓ THỂ
//     đặt SQL vào file mang tên module khác mà vẫn lọt. Ép "module X chỉ gọi
//     method sinh từ file query tên X" là việc bắt buộc khi SP1 thêm query thật.
//   - CHỈ ĐỌC db/query/**/*.sql: SQL viết tay hay dựng động trong MỌI file .go
//     (không riêng store.go/store_dynamic.go) KHÔNG bị quét (ADR-004 §5).
````

bằng:

````go
//
// GIỚI HẠN:
//   - TRONG MỘT CONTEXT: module của câu ghi được suy ra từ TÊN FILE. Mọi
//     module trong context đều import được package `<ctx>db` chung; việc
//     module X chỉ gọi method sinh từ file query tên X do kiemGoiMethodSinh
//     ép (bên dưới), theo tên method trên AST.
//   - CHỈ ĐỌC db/query/**/*.sql: SQL viết tay hay dựng động trong MỌI file .go
//     (không riêng store.go/store_dynamic.go) KHÔNG bị quét (ADR-004 §5).
````

Trong `test/arch/ownership_test.go`, thay:

````go
}

// KHUNG — Step 3 thay bằng cài đặt thật.
func kiemGoiMethodSinh(files map[string]string) (loi []string, soMethod, soGoi int) { return nil, 0, 0 }

// ─── Test trên file thật của repo ───────────────────────────────────────────
````

bằng:

````go
}

// ─── Luật (c) theo method sinh ──────────────────────────────────────────────
//
// Luật (c) ở trên suy module từ TÊN FILE .sql, trong khi mọi module của một
// context đều import được <ctx>db chung — module A vẫn gọi được method sinh
// từ file query của module B. Luật này đóng lỗ đó (ADR-004 §8.2, spec SP1 §8):
//
//  1. Lập map method → file query nguồn từ code sqlc sinh (file có dòng đầu
//     headerSqlc): package sqlc ở internal/<ctx>/internal/<ctx>db/ (query ở
//     db/query/<ctx>/) và internal/platform/platformdb/ (query ở
//     db/query/platform/). sqlc sinh <nguồn>.sql thành <nguồn>.sql.go, nên
//     mỗi method trên *Queries trong file đó sinh từ đúng file query ấy.
//  2. Mọi file .go (cả _test.go) import được package sqlc đó — cây
//     internal/<ctx>/ với <ctx>db, platformDBDuocImport với platformdb — có
//     selector x.M (gọi, method value, gọi qua interface nhỏ của bên dùng)
//     trùng tên một method sinh M: module của file phải là module của file
//     query sinh ra M.
//
// Chỉ AST, không go/types: tên method sqlc là duy nhất trong một package, và
// service gọi query qua interface nhỏ không export (ADR-004 §5) nên lời gọi
// không lộ kiểu *Queries nào — go/types sẽ bỏ sót đúng đường chính. Giá phải
// trả: method viết tay trùng tên một method sinh của module khác cùng context
// cũng bị tính; đặt tên query khác đi.

type methodSinh struct {
	fileQuery string // tính từ db/query, vd "catalog/category.sql"
	module    string
}

// kiemGoiMethodSinh nhận nội dung file .go (khoá: đường dẫn từ gốc repo, dạng
// "internal/..."), trả vi phạm, số method sinh đã lập map và số selector đã
// khớp một method sinh (để test trên repo thật chặn xanh rỗng).
func kiemGoiMethodSinh(files map[string]string) (loi []string, soMethod, soGoi int) {
	fset := token.NewFileSet()
	sinh := map[string]map[string]methodSinh{} // thư mục package sqlc → method → nguồn
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		d := path.Dir(rel)
		ctx, laSqlc := ctxCuaThuMucSqlc(d)
		dongDau, _, _ := strings.Cut(files[rel], "\n")
		if !laSqlc || dongDau != headerSqlc || !strings.HasSuffix(rel, ".sql.go") {
			continue
		}
		fileQuery := ctx + "/" + strings.TrimSuffix(path.Base(rel), ".go")
		mod, e := moduleCuaFileQuery(fileQuery)
		if e != "" {
			loi = append(loi, fmt.Sprintf("%s: sinh từ db/query/%s: %s", rel, fileQuery, e))
			continue
		}
		f, err := parser.ParseFile(fset, rel, files[rel], parser.SkipObjectResolution)
		if err != nil {
			loi = append(loi, err.Error())
			continue
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || len(fd.Recv.List) != 1 || !laQueries(fd.Recv.List[0].Type) {
				continue
			}
			if sinh[d] == nil {
				sinh[d] = map[string]methodSinh{}
			}
			sinh[d][fd.Name.Name] = methodSinh{fileQuery, mod}
			soMethod++
		}
	}

	for _, rel := range slices.Sorted(maps.Keys(files)) {
		d := path.Dir(rel)
		if _, laSqlc := ctxCuaThuMucSqlc(d); laSqlc {
			continue // chính package sqlc
		}
		var toi []map[string]methodSinh
		for _, dSinh := range slices.Sorted(maps.Keys(sinh)) {
			if coTheImportSqlc(d, dSinh) {
				toi = append(toi, sinh[dSinh])
			}
		}
		if len(toi) == 0 {
			continue
		}
		f, err := parser.ParseFile(fset, rel, files[rel], parser.SkipObjectResolution)
		if err != nil {
			loi = append(loi, err.Error())
			continue
		}
		modGoi := moduleCuaPkgGo(d)
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			for _, ms := range toi {
				m, co := ms[sel.Sel.Name]
				if !co {
					continue
				}
				soGoi++
				dong := fset.Position(sel.Sel.Pos()).Line
				switch {
				case modGoi == "":
					loi = append(loi, fmt.Sprintf("%s:%d: gọi %s (sinh từ db/query/%s) nhưng không suy được module "+
						"của bên gọi — code gọi query phải nằm trong một module (ADR-004 §5)", rel, dong, sel.Sel.Name, m.fileQuery))
				case modGoi != m.module:
					loi = append(loi, fmt.Sprintf("%s:%d: module %s gọi %s — method sinh từ db/query/%s (module %s); "+
						"module chỉ được gọi method sinh từ file query của chính nó (ADR-004 §8.2)",
						rel, dong, modGoi, sel.Sel.Name, m.fileQuery, m.module))
				}
			}
			return true
		})
	}
	return loi, soMethod, soGoi
}

// ctxCuaThuMucSqlc: d là package sqlc — internal/platform/platformdb (query ở
// db/query/platform) hoặc internal/<ctx đã khai>/internal/<ctx>db (query ở
// db/query/<ctx>). Trả tên thư mục query.
func ctxCuaThuMucSqlc(d string) (string, bool) {
	if d == relPlatformDB {
		return "platform", true
	}
	p := strings.Split(d, "/")
	if len(p) == 4 && p[0] == "internal" && p[2] == "internal" && p[3] == p[1]+"db" {
		_, co := contextADR004[p[1]]
		return p[1], co
	}
	return "", false
}

// coTheImportSqlc: package ở dGoi import được package sqlc ở dSinh — <ctx>db
// chỉ trong cây internal/<ctx>/ (luật internal/ của compiler), platformdb chỉ
// trong platformDBDuocImport (ADR-004 §5 luật 8).
func coTheImportSqlc(dGoi, dSinh string) bool {
	if dSinh == relPlatformDB {
		return duoiMot(dGoi, platformDBDuocImport)
	}
	ctx, _ := ctxCuaThuMucSqlc(dSinh)
	return duoi(dGoi, "internal/"+ctx)
}

// moduleCuaPkgGo: module của package Go ở thư mục d, cùng dạng id với
// moduleCuaFileQuery — "<ctx>/<module>", "<ctx một module>", "platform/<x>",
// hoặc theo moduleGoiNgoaiCay. "" nếu không suy được (vd file đặt thẳng ở
// thư mục gom nhóm internal/<ctx>/).
func moduleCuaPkgGo(d string) string {
	for goc, m := range moduleGoiNgoaiCay {
		if duoi(d, goc) {
			return m
		}
	}
	p := strings.Split(d, "/")
	switch {
	case len(p) < 2 || p[0] != "internal":
		return ""
	case contextMotModule[p[1]]:
		return p[1]
	case contextNhieuModule[p[1]] && len(p) >= 3 && p[2] != "internal":
		return p[1] + "/" + p[2] // cả platform/<x>: contextSoHuu coi platform là nhiều module
	}
	return ""
}

// laQueries: kiểu receiver là Queries hoặc *Queries.
func laQueries(e ast.Expr) bool {
	if s, ok := e.(*ast.StarExpr); ok {
		e = s.X
	}
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "Queries"
}

// ─── Test trên file thật của repo ───────────────────────────────────────────
````

Trong `db/ownership.yaml`, thay:

````yaml
#
# GIỚI HẠN:
#   - TRONG MỘT CONTEXT: module chỉ được suy ra từ TÊN FILE. Mọi module trong
#     context đều import được `<ctx>db` chung, nên một module CÓ THỂ đặt SQL vào
#     file mang tên module khác mà vẫn lọt. Ép "module X chỉ gọi method sinh từ
#     file query tên X" là việc bắt buộc khi SP1 thêm query thật.
#   - CHỈ ĐỌC db/query/**/*.sql: SQL viết tay hay dựng động trong mọi file .go
#     không bị quét. `DO $$…$$` và bảng bị `TRUNCATE … CASCADE` xoá theo cũng
````

bằng:

````yaml
#
# GIỚI HẠN:
#   - TRONG MỘT CONTEXT: module của câu ghi được suy ra từ TÊN FILE. Mọi module
#     trong context đều import được `<ctx>db` chung; việc module X chỉ gọi
#     method sinh từ file query tên X do luật (c) theo method sinh ép
#     (ownership_test.go, kiemGoiMethodSinh).
#   - owner/writers/readers phải có trong danh sách module đóng moduleADR004
#     (test/arch/policy_test.go, ADR-004 §8.4): module mới khai ở đó trước.
#   - CHỈ ĐỌC db/query/**/*.sql: SQL viết tay hay dựng động trong mọi file .go
#     không bị quét. `DO $$…$$` và bảng bị `TRUNCATE … CASCADE` xoá theo cũng
````

- [ ] **Step 4: Chạy test, thấy xanh; chứng minh luật có răng trên repo thật**

Run: `go vet ./test/arch/ && go test ./test/arch/ -short -count=1 -v -run 'TestOwnership_GoiMethodSinhDungModule|TestOwnership_DanhSachModuleHopLe' | grep -E 'đã kiểm|^(--- |ok|FAIL)'`
Expected:

```text
--- PASS: TestOwnership_DanhSachModuleHopLe (0.00s)
    ownership_test.go:1264: đã kiểm 1 method sinh, 1 lời gọi
--- PASS: TestOwnership_GoiMethodSinhDungModule (0.01s)
ok  	github.com/ddevtk/flash-sale-golang/test/arch	0.018s
```

Dòng log có thể lệch số dòng. Cái phải khớp là `1 method sinh, 1 lời gọi`: đó là `HealthPing`, được gọi ở `internal/health/checks.go`.

Hai lần gài trên repo thật. Mỗi lần đỏ đúng một vi phạm, và gỡ ngay sau đó.

```bash
sed -i 's|^    owner: catalog/category           # category/category.service.ts:38|    owner: catalog/categori           # category/category.service.ts:38|' db/ownership.yaml
printf 'package pg\n\nimport (\n\t"context"\n\n\t"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"\n)\n\nfunc ping(ctx context.Context, db platformdb.DBTX) {\n\t_, _ = platformdb.New(db).HealthPing(ctx)\n}\n' > internal/platform/pg/zz_ping.go
go test ./test/arch/ -short -count=1 -run 'TestOwnership_ThamChieuModuleHopLe|TestOwnership_GoiMethodSinhDungModule'
rm -f internal/platform/pg/zz_ping.go
sed -i 's|^    owner: catalog/categori           # category/category.service.ts:38|    owner: catalog/category           # category/category.service.ts:38|' db/ownership.yaml
git diff --stat -- db/ownership.yaml   # vẫn còn thay đổi comment GIỚI HẠN của Step 3 (chưa commit)
```

Expected: FAIL với đúng hai vi phạm:

```text
catalog.categories: owner "catalog/categori": không có trong danh sách module đóng moduleADR004 (policy_test.go) — gõ nhầm? Module mới phải khai ở ADR-004 §4 và moduleADR004 trước (ADR-004 §8.4)
internal/platform/pg/zz_ping.go:10: module platform/pg gọi HealthPing — method sinh từ db/query/platform/health.sql (module platform/health); module chỉ được gọi method sinh từ file query của chính nó (ADR-004 §8.2)
```

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add test/arch/ownership_test.go test/arch/policy_test.go db/ownership.yaml
git commit -F - <<'EOF'
test(arch): luật ownership (c) theo method sinh + danh sách module đóng

- (c) theo method sinh (ADR-004 §8.2): lập map method → file query nguồn từ
  code sqlc sinh (<nguồn>.sql.go trong <ctx>db / platformdb); file nào của
  module X có selector trùng tên method sinh từ file query của module khác
  (kể cả gọi qua interface nhỏ, method value, file test) thì đỏ.
  internal/health khai tường minh là module platform/health
  (moduleGoiNgoaiCay) vì HealthPing sinh từ db/query/platform/health.sql.
- Danh sách module đóng moduleADR004 (ADR-004 §8.4): owner/writers/readers
  trong db/ownership.yaml phải có trong danh sách — gõ nhầm catalog/prodcut
  đỏ ngay. Chính danh sách cũng bị kiểm: đúng dạng, không lặp, mọi context
  có module.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` không có dòng `FAIL`.

---

### Task 13: Override `timestamp` của sqlc; luật 10 "đúng 6 override"

Spec SP1 §9.3 (S11): cột `TIMESTAMP(3)`/`(6)` phải sinh ra `time.Time` (nullable thành `*time.Time`), thay cho `pgtype.Timestamp`. Luật 10 nâng lên 6 override. Code sinh bị cấm chứa thêm `pgtype.Timestamp`.

**Lệch spec (đã probe, bắt buộc).** Spec in override nullable ở dạng chuỗi `go_type: "*time.Time"`. Với sqlc v1.31.1, dạng này sinh ra **`**time.Time`**, bật hay tắt `emit_pointers_for_null_types` đều vậy. Dạng chuỗi `"time.Time"` thì mất con trỏ. Chỉ dạng object `{import: "time", type: "Time", pointer: true}` cho ra `*time.Time`. Dạng chuỗi `"*github.com/google/uuid.UUID"` của uuid thì không bị lỗi này (probe ra `*uuid.UUID`). Lát 1a chưa có query nào chạm cột timestamp nullable (tree chỉ đọc `created_at`/`updated_at` NOT NULL), nên nếu làm theo spec thì lỗi sẽ nằm im tới lát 1b. Vì vậy:
- `sqlc.yaml` dùng dạng object.
- Luật 10 nhận `go_type` dạng object (chỉ gồm `import`/`type`/`pointer`), và **từ chối** dạng chuỗi `"*time.Time"` kèm gợi ý.
- Code sinh bị cấm thêm con trỏ kép `**`.
- `pgtype.Timestamp` được so **nguyên từ**, để không bắt nhầm `pgtype.Timestamptz` (kiểu timestamp có múi giờ; schema hiện không có cột nào như vậy).

**Files:**
- Modify: `sqlc.yaml`: comment khối override, thêm 2 override `pg_catalog.timestamp`.
- Modify: `test/arch/codegen_test.go`
  - Header, import `regexp`.
  - `kieuPgtypeCam` thêm `pgtype.Timestamp`; thêm `reConTroKep`.
  - `timKieuPgtypeCam` so nguyên từ và bắt `**`.
  - Thêm `goTypeObject`; `overrideGocBatBuoc` thành 6 mục.
  - `kiemOverrideSqlc` nhận `go_type` dạng object; thêm `docGoType`.
- Test: `test/arch/codegen_test.go`
  - `TestCodegen_TongHop_PgtypeCam`: thêm 3 file.
  - `TestCodegen_TongHop_OverrideSqlc`: `overrideGocDu` thành 6 mục; thêm `overrideTimestampNullable`; thêm 6 ca đỏ.
  - `TestCodegen_RepoThat_SqlcYAMLGiu4OverrideGoc` đổi thành `…Giu6OverrideGoc`.

**Interfaces:**
- Consumes:
  - Đã có: `headerSqlc`, `sqlcYAMLTongHop`, `overrideSqlc`, `kiemOverrideSqlc` (`codegen_test.go`); `khopLoi` (`ownership_test.go`).
  - Từ Task 12: `kiemGoiMethodSinh` dùng `headerSqlc`. Task này không đổi hằng đó.
- Produces:

  ```go
  var overrideGocBatBuoc []overrideSqlc   // 6 mục; mục 6 = {"pg_catalog.timestamp", true, goTypeObject("time", "Time", true)}
  func goTypeObject(imp, typ string, pointer bool) string   // `{import: "time", type: "Time", pointer: true}`
  func docGoType(v any) (string, string)
  var reConTroKep *regexp.Regexp
  ```

  Task 15 thêm mục `catalogdb` vào `sql:` bằng `<<: *go_chung` và **không** được khai `overrides` cục bộ, vì luật 10 cấm.

- [ ] **Step 1: Viết test đỏ, kèm dữ liệu luật 10**

Dữ liệu gồm `kieuPgtypeCam`, `overrideGocBatBuoc` 6 mục, và hàm thuần `goTypeObject` mà dữ liệu đó cần.

Trong `test/arch/codegen_test.go`, thay:

````go
// Luật pgtype chỉ xét file có DÒNG ĐẦU là header sqlc (cùng nhận diện với
// `make sqlc`): code viết tay được dùng pgtype khi thật sự cần.
var kieuPgtypeCam = []string{"pgtype.UUID", "pgtype.Numeric"}

const headerSqlc = "// Code generated by sqlc. DO NOT EDIT."
````

bằng:

````go
// Luật pgtype chỉ xét file có DÒNG ĐẦU là header sqlc (cùng nhận diện với
// `make sqlc`): code viết tay được dùng pgtype khi thật sự cần.
var kieuPgtypeCam = []string{"pgtype.UUID", "pgtype.Numeric", "pgtype.Timestamp"}

const headerSqlc = "// Code generated by sqlc. DO NOT EDIT."
````

Trong `test/arch/codegen_test.go`, thay:

````go
		"internal/platform/platformdb/health.sql.go":    sinh + "func HealthPing() int32",
		"internal/catalog/product/store.go":             "package product\n// viết tay: pgtype.UUID được phép",
	})
	muon := []string{
		"internal/catalog/internal/catalogdb/models.go: chứa pgtype.Numeric",
		"internal/catalog/internal/catalogdb/models.go: chứa pgtype.UUID",
	}
	if !reflect.DeepEqual(got, muon) {
````

bằng:

````go
		"internal/platform/platformdb/health.sql.go":    sinh + "func HealthPing() int32",
		"internal/catalog/product/store.go":             "package product\n// viết tay: pgtype.UUID được phép",
		// timestamp: override thiếu/hỏng ⇒ pgtype.Timestamp; override nullable
		// dạng chuỗi "*time.Time" ⇒ **time.Time. So nguyên từ: Timestamptz
		// (timestamp CÓ múi giờ, schema hiện không có cột nào) là kiểu khác.
		"internal/catalog/internal/catalogdb/category.sql.go": sinh + "type R struct{ CreatedAt pgtype.Timestamp }",
		"internal/catalog/internal/catalogdb/review.sql.go":   sinh + "type R struct{ DeletedAt **time.Time }",
		"internal/catalog/internal/catalogdb/shop.sql.go":     sinh + "type R struct{ At pgtype.Timestamptz; B *time.Time }",
	})
	muon := []string{
		"internal/catalog/internal/catalogdb/category.sql.go: chứa pgtype.Timestamp",
		"internal/catalog/internal/catalogdb/models.go: chứa pgtype.Numeric",
		"internal/catalog/internal/catalogdb/models.go: chứa pgtype.UUID",
		"internal/catalog/internal/catalogdb/review.sql.go: chứa con trỏ kép (**)",
	}
	if !reflect.DeepEqual(got, muon) {
````

Trong `test/arch/codegen_test.go`, thay:

````go
}

func (o overrideSqlc) String() string {
	s := "db_type " + o.DBType
````

bằng:

````go
}

// goTypeObject viết go_type dạng object của sqlc ({import, type, pointer})
// thành chuỗi, để so cùng chỗ với go_type dạng chuỗi.
func goTypeObject(imp, typ string, pointer bool) string {
	return fmt.Sprintf("{import: %q, type: %q, pointer: %t}", imp, typ, pointer)
}

func (o overrideSqlc) String() string {
	s := "db_type " + o.DBType
````

Trong `test/arch/codegen_test.go`, thay:

````go
}

// overrideGocBatBuoc: ĐÚNG 4 override ở cấp gốc sqlc.yaml (overrides.go
// .overrides), ADR-004 §5 luật 10. Đổi danh sách này = quyết định về kiểu
// tiền/uuid của cả repo, phải sửa ADR cùng lúc.
var overrideGocBatBuoc = []overrideSqlc{
	{"pg_catalog.numeric", false, "github.com/shopspring/decimal.Decimal"},
````

bằng:

````go
}

// overrideGocBatBuoc: ĐÚNG 6 override ở cấp gốc sqlc.yaml (overrides.go
// .overrides), ADR-004 §5 luật 10 + spec SP1 §9.3 (S11). Đổi danh sách này =
// quyết định về kiểu tiền/uuid/thời gian của cả repo, phải sửa ADR cùng lúc.
//
// Timestamp nullable PHẢI là go_type dạng object (pointer: true): dạng chuỗi
// "*time.Time" — dạng in trong spec — thì sqlc v1.31.1 sinh ra **time.Time
// (đã probe 2026-09-19, bật hay tắt emit_pointers_for_null_types đều vậy);
// dạng chuỗi "time.Time" thì mất con trỏ. Dạng chuỗi "*github.com/google/
// uuid.UUID" của uuid KHÔNG bị lỗi này (probe: *uuid.UUID).
var overrideGocBatBuoc = []overrideSqlc{
	{"pg_catalog.numeric", false, "github.com/shopspring/decimal.Decimal"},
````

Trong `test/arch/codegen_test.go`, thay:

````go
	{"uuid", false, "github.com/google/uuid.UUID"},
	{"uuid", true, "*github.com/google/uuid.UUID"},
}

// kiemOverrideSqlc đọc nội dung sqlc.yaml và trả vi phạm (đã sắp xếp):
//   - cấp gốc phải có ĐÚNG 4 override của overrideGocBatBuoc — không thiếu,
//     không thừa, mỗi mục chỉ gồm db_type/nullable/go_type (override theo
//     `column:` hay go_type dạng object là thứ khác, không phải 4 mục đã chốt);
//   - KHÔNG mục sql[i].gen.go nào tự khai `overrides` (kể cả qua merge key
//     `<<: *go_chung`). Đã kiểm với sqlc v1.31.1: nó ghép override gốc TRƯỚC
````

bằng:

````go
	{"uuid", false, "github.com/google/uuid.UUID"},
	{"uuid", true, "*github.com/google/uuid.UUID"},
	{"pg_catalog.timestamp", false, "time.Time"},
	{"pg_catalog.timestamp", true, goTypeObject("time", "Time", true)},
}

// kiemOverrideSqlc đọc nội dung sqlc.yaml và trả vi phạm (đã sắp xếp):
//   - cấp gốc phải có ĐÚNG 6 override của overrideGocBatBuoc — không thiếu,
//     không thừa, mỗi mục chỉ gồm db_type/nullable/go_type (override theo
//     `column:` là thứ khác, không phải 6 mục đã chốt); go_type là chuỗi,
//     hoặc object chỉ gồm import/type/pointer (goTypeObject);
//   - KHÔNG mục sql[i].gen.go nào tự khai `overrides` (kể cả qua merge key
//     `<<: *go_chung`). Đã kiểm với sqlc v1.31.1: nó ghép override gốc TRƯỚC
````

Trong `test/arch/codegen_test.go`, thay:

````go
        nullable: true
        go_type: "*github.com/google/uuid.UUID"
`

````

bằng:

````go
        nullable: true
        go_type: "*github.com/google/uuid.UUID"
      - db_type: "pg_catalog.timestamp"
        go_type: "time.Time"
      - db_type: "pg_catalog.timestamp"
        nullable: true
        go_type:
          import: "time"
          type: "Time"
          pointer: true
`

// overrideTimestampNullable là đúng khối override timestamp nullable trong
// overrideGocDu — các ca đỏ thay nó bằng dạng sai.
const overrideTimestampNullable = `      - db_type: "pg_catalog.timestamp"
        nullable: true
        go_type:
          import: "time"
          type: "Time"
          pointer: true
`

````

Trong `test/arch/codegen_test.go`, thay:

````go
		muon [][]string // mỗi phần tử: các chuỗi con cùng khớp MỘT vi phạm
	}{
		{"XANH/du-4-override-goc", sqlcYAMLTongHop(overrideGocDu, ""), nil},
		{"XANH/muc-thu-hai-dung-merge-key-khong-overrides",
			sqlcYAMLTongHop(overrideGocDu, `  - engine: postgresql
````

bằng:

````go
		muon [][]string // mỗi phần tử: các chuỗi con cùng khớp MỘT vi phạm
	}{
		{"XANH/du-6-override-goc", sqlcYAMLTongHop(overrideGocDu, ""), nil},
		{"XANH/muc-thu-hai-dung-merge-key-khong-overrides",
			sqlcYAMLTongHop(overrideGocDu, `  - engine: postgresql
````

Trong `test/arch/codegen_test.go`, thay:

````go
			{"thiếu", "uuid", "google/uuid.UUID"},
			{"thiếu", "uuid", "nullable", "*github.com/google/uuid.UUID"},
		}},
		{"DO/thieu-override-uuid-nullable",
			sqlcYAMLTongHop(strings.TrimSuffix(overrideGocDu, `      - db_type: "uuid"
        nullable: true
        go_type: "*github.com/google/uuid.UUID"
`), ""),
			[][]string{{"thiếu", "uuid", "nullable", "*github.com/google/uuid.UUID"}}},
		{"DO/go-type-go-lech", sqlcYAMLTongHop(strings.Replace(overrideGocDu,
````

bằng:

````go
			{"thiếu", "uuid", "google/uuid.UUID"},
			{"thiếu", "uuid", "nullable", "*github.com/google/uuid.UUID"},
			{"thiếu", "pg_catalog.timestamp → time.Time"},
			{"thiếu", "pg_catalog.timestamp nullable", `pointer: true`},
		}},
		{"DO/thieu-override-uuid-nullable",
			sqlcYAMLTongHop(strings.Replace(overrideGocDu, `      - db_type: "uuid"
        nullable: true
        go_type: "*github.com/google/uuid.UUID"
`, "", 1), ""),
			[][]string{{"thiếu", "uuid", "nullable", "*github.com/google/uuid.UUID"}}},
		{"DO/go-type-go-lech", sqlcYAMLTongHop(strings.Replace(overrideGocDu,
````

Trong `test/arch/codegen_test.go`, thay:

````go
				{"lạ", "gofrs/uuid.UUID"},
			}},
		{"DO/them-override-goc-thu-5", sqlcYAMLTongHop(overrideGocDu+`      - db_type: "jsonb"
        go_type: "encoding/json.RawMessage"
`, ""), [][]string{{"lạ", "jsonb"}}},
````

bằng:

````go
				{"lạ", "gofrs/uuid.UUID"},
			}},
		// S11 (spec SP1 §9.3): timestamp → time.Time / *time.Time.
		{"DO/thieu-override-timestamp",
			sqlcYAMLTongHop(strings.Replace(overrideGocDu, `      - db_type: "pg_catalog.timestamp"
        go_type: "time.Time"
`, "", 1), ""),
			[][]string{{"thiếu", "pg_catalog.timestamp → time.Time"}}},
		{"DO/thieu-override-timestamp-nullable",
			sqlcYAMLTongHop(strings.Replace(overrideGocDu, overrideTimestampNullable, "", 1), ""),
			[][]string{{"thiếu", "pg_catalog.timestamp nullable"}}},
		// Dạng chuỗi "*time.Time" (dạng in trong spec) — sqlc v1.31.1 sinh ra
		// **time.Time. Phải là dạng object pointer: true.
		{"DO/timestamp-nullable-dang-chuoi-sinh-con-tro-kep",
			sqlcYAMLTongHop(strings.Replace(overrideGocDu, overrideTimestampNullable, `      - db_type: "pg_catalog.timestamp"
        nullable: true
        go_type: "*time.Time"
`, 1), ""),
			[][]string{
				{"thiếu", "pg_catalog.timestamp nullable", "pointer: true"},
				{"lạ", `"*time.Time"`, "**time.Time"},
			}},
		{"DO/timestamp-nullable-dang-chuoi-khong-con-tro",
			sqlcYAMLTongHop(strings.Replace(overrideGocDu, overrideTimestampNullable, `      - db_type: "pg_catalog.timestamp"
        nullable: true
        go_type: "time.Time"
`, 1), ""),
			[][]string{
				{"thiếu", "pg_catalog.timestamp nullable", "pointer: true"},
				{"lạ", "pg_catalog.timestamp nullable → time.Time"},
			}},
		{"DO/go-type-object-khoa-la",
			sqlcYAMLTongHop(strings.Replace(overrideGocDu, `          pointer: true
`, `          pointer: true
          slice: true
`, 1), ""),
			[][]string{
				{"overrides.go.overrides[5]", "go_type", `"slice"`},
				{"thiếu", "pg_catalog.timestamp nullable"},
			}},
		{"DO/them-override-goc-thu-7", sqlcYAMLTongHop(overrideGocDu+`      - db_type: "jsonb"
        go_type: "encoding/json.RawMessage"
`, ""), [][]string{{"lạ", "jsonb"}}},
````

Trong `test/arch/codegen_test.go`, thay:

````go
}

func TestCodegen_RepoThat_SqlcYAMLGiu4OverrideGoc(t *testing.T) {
	goc, err := timGocModule()
	if err != nil {
````

bằng:

````go
}

func TestCodegen_RepoThat_SqlcYAMLGiu6OverrideGoc(t *testing.T) {
	goc, err := timGocModule()
	if err != nil {
````

Trong `test/arch/codegen_test.go`, thay:

````go
	}
	if vp := kiemOverrideSqlc(b); len(vp) > 0 {
		t.Errorf("sqlc.yaml không còn giữ đúng 4 override cấp gốc (ADR-004 §5 luật 10):\n  %s", strings.Join(vp, "\n  "))
	}
}
````

bằng:

````go
	}
	if vp := kiemOverrideSqlc(b); len(vp) > 0 {
		t.Errorf("sqlc.yaml không giữ đúng 6 override cấp gốc (ADR-004 §5 luật 10, spec SP1 §9.3):\n  %s", strings.Join(vp, "\n  "))
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go vet ./test/arch/ && go test ./test/arch/ -short -count=1 -run TestCodegen`
Expected: FAIL (lần chạy thật, trích):

````text
--- FAIL: TestCodegen_TongHop_PgtypeCam
    codegen_test.go:78: timKieuPgtypeCam = [... "internal/catalog/internal/catalogdb/shop.sql.go: chứa pgtype.Timestamp"], muốn [... "internal/catalog/internal/catalogdb/review.sql.go: chứa con trỏ kép (**)"]
--- FAIL: TestCodegen_TongHop_OverrideSqlc
    --- FAIL: TestCodegen_TongHop_OverrideSqlc/XANH/du-6-override-goc
        codegen_test.go:387: mong 0 lỗi, có 2:
              overrides.go.overrides: thiếu override cấp gốc db_type pg_catalog.timestamp nullable → {import: "time", type: "Time", pointer: true} — thiếu nó thì cột kiểu đó sinh ra pgtype.* (ADR-004 §5 luật 10)
              overrides.go.overrides[5]: chỉ được gồm db_type (chuỗi), nullable (bool), go_type (chuỗi); khoá lạ [] hoặc sai kiểu — override theo column hay go_type dạng object không thuộc 4 override đã chốt (ADR-004 §5 luật 10)
    ... (mọi ca dùng overrideGocDu cùng đỏ vì go_type dạng object chưa được nhận)
    --- FAIL: TestCodegen_TongHop_OverrideSqlc/DO/timestamp-nullable-dang-chuoi-sinh-con-tro-kep
        codegen_test.go:387: không có lỗi nào chứa đủ ["lạ" "\"*time.Time\"" "**time.Time"]; ...
--- FAIL: TestCodegen_RepoThat_SqlcYAMLGiu6OverrideGoc
    codegen_test.go:402: sqlc.yaml không giữ đúng 6 override cấp gốc (ADR-004 §5 luật 10, spec SP1 §9.3):
          overrides.go.overrides: thiếu override cấp gốc db_type pg_catalog.timestamp nullable → {import: "time", type: "Time", pointer: true} — ...
          overrides.go.overrides: thiếu override cấp gốc db_type pg_catalog.timestamp → time.Time — ...
````

Đọc output như sau:
- `shop.sql.go` bị bắt nhầm, vì `strings.Contains` khớp cả `pgtype.Timestamptz`.
- `**` chưa bị bắt.
- `go_type` dạng object bị từ chối.
- `sqlc.yaml` chưa có 2 override.

- [ ] **Step 3: Cài đặt**

Trong `test/arch/codegen_test.go`, thay:

````go
	"path/filepath"
	"reflect"
	"sort"
	"strings"
````

bằng:

````go
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
````

Trong `test/arch/codegen_test.go`, thay:

````go
)

// ADR-004 §5 luật 10: code sqlc sinh ra dùng google/uuid và shopspring/decimal,
// không dùng pgtype.UUID / pgtype.Numeric. 4 override ở cấp gốc của sqlc.yaml
// ép uuid → google/uuid.UUID (nullable → *uuid.UUID) và numeric →
// shopspring/decimal (nullable → NullDecimal). Hai test, hai việc:
//
//  1. kiemOverrideSqlc (cuối file) đọc sqlc.yaml và ép 4 override đó CÒN ĐÓ,
//     đúng dạng, và không mục sql[] nào tự khai overrides cục bộ. Đây là
//     phần có răng NGAY HÔM NAY: sqlc chạy với omit_unused_structs và query
//     duy nhất là `SELECT 1` (HealthPing) — platformdb/models.go rỗng, không
//     cột uuid/numeric nào được sinh — nên xoá cả khối override gốc thì
//     `make sqlc` ra y hệt, cổng drift và luật pgtype bên dưới đều vẫn xanh
//     (đã thử). Chỉ đọc cấu hình mới bắt được.
//  2. timKieuPgtypeCam cấm pgtype.UUID/pgtype.Numeric trong code sqlc sinh.
//     Luật này chỉ bắt được override hỏng khi đã có query chạm cột
//     uuid/numeric (query thật đầu tiên của SP1); từ đó nó bắt cả những
//     cách hỏng mà đọc cấu hình không thấy (vd sqlc đổi cách khớp override
//     khi nâng version).
//
// Luật pgtype chỉ xét file có DÒNG ĐẦU là header sqlc (cùng nhận diện với
// `make sqlc`): code viết tay được dùng pgtype khi thật sự cần.
var kieuPgtypeCam = []string{"pgtype.UUID", "pgtype.Numeric", "pgtype.Timestamp"}

const headerSqlc = "// Code generated by sqlc. DO NOT EDIT."
````

bằng:

````go
)

// ADR-004 §5 luật 10: code sqlc sinh ra dùng google/uuid, shopspring/decimal
// và time.Time, không dùng pgtype.UUID / pgtype.Numeric / pgtype.Timestamp. 6
// override ở cấp gốc của sqlc.yaml ép uuid → google/uuid.UUID (nullable →
// *uuid.UUID), numeric → shopspring/decimal (nullable → NullDecimal) và
// timestamp → time.Time (nullable → *time.Time, spec SP1 §9.3). Hai test, hai
// việc:
//
//  1. kiemOverrideSqlc (cuối file) đọc sqlc.yaml và ép 6 override đó CÒN ĐÓ,
//     đúng dạng, và không mục sql[] nào tự khai overrides cục bộ. Đây là
//     phần có răng NGAY HÔM NAY: sqlc chạy với omit_unused_structs và query
//     duy nhất là `SELECT 1` (HealthPing) — platformdb/models.go rỗng, không
//     cột uuid/numeric/timestamp nào được sinh — nên xoá cả khối override gốc
//     thì `make sqlc` ra y hệt, cổng drift và luật pgtype bên dưới đều vẫn
//     xanh (đã thử). Chỉ đọc cấu hình mới bắt được.
//  2. timKieuPgtypeCam cấm pgtype.UUID/Numeric/Timestamp và con trỏ kép (**)
//     trong code sqlc sinh. Luật này chỉ bắt được override hỏng khi đã có
//     query chạm cột kiểu đó; từ đó nó bắt cả những cách hỏng mà đọc cấu
//     hình không thấy (vd sqlc đổi cách khớp override khi nâng version).
//
// Luật pgtype chỉ xét file có DÒNG ĐẦU là header sqlc (cùng nhận diện với
// `make sqlc`): code viết tay được dùng pgtype khi thật sự cần. So NGUYÊN TỪ:
// pgtype.Timestamp không khớp pgtype.Timestamptz (timestamp có múi giờ — kiểu
// khác, schema hiện không có cột nào).
var kieuPgtypeCam = []string{"pgtype.UUID", "pgtype.Numeric", "pgtype.Timestamp"}

// reConTroKep: kiểu con trỏ kép trong code sinh — dấu hiệu override nullable
// dạng chuỗi "*T" bị sqlc thêm một * nữa (đã gặp với "*time.Time").
var reConTroKep = regexp.MustCompile(`\*\*[A-Za-z_]`)

const headerSqlc = "// Code generated by sqlc. DO NOT EDIT."
````

Trong `test/arch/codegen_test.go`, thay:

````go
		}
		for _, kieu := range kieuPgtypeCam {
			if strings.Contains(nd, kieu) {
				vp = append(vp, duong+": chứa "+kieu)
			}
		}
	}
````

bằng:

````go
		}
		for _, kieu := range kieuPgtypeCam {
			if regexp.MustCompile(`\b` + regexp.QuoteMeta(kieu) + `\b`).MatchString(nd) {
				vp = append(vp, duong+": chứa "+kieu)
			}
		}
		if reConTroKep.MatchString(nd) {
			vp = append(vp, duong+": chứa con trỏ kép (**)")
		}
	}
````

Trong `test/arch/codegen_test.go`, thay:

````go
	}
	if vp := timKieuPgtypeCam(files); len(vp) > 0 {
		t.Errorf("code sqlc sinh chứa kiểu pgtype bị cấm (override ở sqlc.yaml không áp?):\n  %s", strings.Join(vp, "\n  "))
	}
}
````

bằng:

````go
	}
	if vp := timKieuPgtypeCam(files); len(vp) > 0 {
		t.Errorf("code sqlc sinh chứa kiểu pgtype bị cấm hay con trỏ kép (override ở sqlc.yaml không áp, hay override "+
			"nullable dạng chuỗi \"*T\" bị sqlc thêm một * nữa?):\n  %s", strings.Join(vp, "\n  "))
	}
}
````

Trong `test/arch/codegen_test.go`, thay:

````go
		sort.Strings(khoaLa)
		dbType, okDB := m["db_type"].(string)
		goType, okGo := m["go_type"].(string)
		nullable, okNull := m["nullable"].(bool)
		if _, coNull := m["nullable"]; !coNull {
			okNull = true
		}
		if len(khoaLa) > 0 || !okDB || !okGo || !okNull {
			vp = append(vp, fmt.Sprintf("overrides.go.overrides[%d]: chỉ được gồm db_type (chuỗi), nullable (bool), "+
				"go_type (chuỗi); khoá lạ %q hoặc sai kiểu — override theo column hay go_type dạng object không thuộc "+
				"4 override đã chốt (ADR-004 §5 luật 10)", i, khoaLa))
			continue
		}
````

bằng:

````go
		sort.Strings(khoaLa)
		dbType, okDB := m["db_type"].(string)
		goType, loiGo := docGoType(m["go_type"])
		nullable, okNull := m["nullable"].(bool)
		if _, coNull := m["nullable"]; !coNull {
			okNull = true
		}
		if len(khoaLa) > 0 || !okDB || loiGo != "" || !okNull {
			vp = append(vp, fmt.Sprintf("overrides.go.overrides[%d]: chỉ được gồm db_type (chuỗi), nullable (bool), "+
				"go_type (chuỗi, hoặc object chỉ gồm import/type/pointer); khoá lạ %q hoặc sai kiểu%s — override "+
				"theo column không thuộc 6 override đã chốt (ADR-004 §5 luật 10)", i, khoaLa, loiGo))
			continue
		}
````

Trong `test/arch/codegen_test.go`, thay:

````go
		if co[o] == 0 {
			vp = append(vp, "overrides.go.overrides: thiếu override cấp gốc "+o.String()+
				" — thiếu nó thì cột kiểu đó sinh ra pgtype.* (ADR-004 §5 luật 10)")
			continue
		}
````

bằng:

````go
		if co[o] == 0 {
			vp = append(vp, "overrides.go.overrides: thiếu override cấp gốc "+o.String()+
				" — thiếu nó thì cột kiểu đó sinh ra pgtype.* (ADR-004 §5 luật 10, spec SP1 §9.3)")
			continue
		}
````

Trong `test/arch/codegen_test.go`, thay:

````go
	}
	for o, n := range co {
		for ; n > 0; n-- {
			vp = append(vp, "overrides.go.overrides: override cấp gốc lạ "+o.String()+
				" — cấp gốc chỉ giữ đúng 4 override đã chốt; đổi kiểu tiền/uuid thì sửa ADR-004 và overrideGocBatBuoc")
		}
	}
````

bằng:

````go
	}
	for o, n := range co {
		goiY := ""
		if o.DBType == "pg_catalog.timestamp" && o.Nullable && strings.HasPrefix(o.GoType, "*") {
			goiY = fmt.Sprintf(" (dạng chuỗi %q sinh ra *%s với sqlc v1.31.1 — dùng go_type dạng object, pointer: true)",
				o.GoType, o.GoType)
		}
		for ; n > 0; n-- {
			vp = append(vp, "overrides.go.overrides: override cấp gốc lạ "+o.String()+goiY+
				" — cấp gốc chỉ giữ đúng 6 override đã chốt; đổi kiểu tiền/uuid/thời gian thì sửa ADR-004 và overrideGocBatBuoc")
		}
	}
````

Trong `test/arch/codegen_test.go`, thay:

````go
	}
	sort.Strings(vp)
	return vp
}

// sqlcYAMLTongHop dựng một sqlc.yaml tổng hợp: goc là thân khối overrides.go
````

bằng:

````go
	}
	sort.Strings(vp)
	return vp
}

// docGoType đọc go_type của một override: chuỗi giữ nguyên; object chỉ gồm
// import (chuỗi), type (chuỗi), pointer (bool, tuỳ chọn) được viết lại bằng
// goTypeObject. Trả (go_type, "") hoặc ("", mô tả lỗi).
func docGoType(v any) (string, string) {
	switch g := v.(type) {
	case string:
		return g, ""
	case map[string]any:
		var la []string
		for k := range g {
			if k != "import" && k != "type" && k != "pointer" {
				la = append(la, k)
			}
		}
		sort.Strings(la)
		imp, okImp := g["import"].(string)
		typ, okTyp := g["type"].(string)
		ptr, okPtr := g["pointer"].(bool)
		if _, co := g["pointer"]; !co {
			okPtr = true
		}
		if len(la) > 0 || !okImp || !okTyp || !okPtr {
			return "", fmt.Sprintf("; go_type dạng object có khoá lạ %q hoặc sai kiểu", la)
		}
		return goTypeObject(imp, typ, ptr), ""
	}
	return "", "; go_type thiếu hoặc không phải chuỗi/object"
}

// sqlcYAMLTongHop dựng một sqlc.yaml tổng hợp: goc là thân khối overrides.go
````

Trong `sqlc.yaml`, thay:

````yaml
# Nay có omit_unused_structs và chỉ `SELECT 1`: bỏ khối này đi thì code sinh
# KHÔNG đổi. Vì vậy test/arch/codegen_test.go (kiemOverrideSqlc) đọc chính
# file này và ép: đúng 4 override dưới đây, và không mục `sql:` nào tự khai
# `overrides` (override theo column ở đó che được override gốc).
overrides:
````

bằng:

````yaml
# Nay có omit_unused_structs và chỉ `SELECT 1`: bỏ khối này đi thì code sinh
# KHÔNG đổi. Vì vậy test/arch/codegen_test.go (kiemOverrideSqlc) đọc chính
# file này và ép: đúng 6 override dưới đây, và không mục `sql:` nào tự khai
# `overrides` (override theo column ở đó che được override gốc).
overrides:
````

Trong `sqlc.yaml`, thay:

````yaml
        nullable: true
        go_type: "*github.com/google/uuid.UUID"

# Mỗi context một mục (ADR-004 §5): query ở db/query/<ctx>/, code sinh ở
````

bằng:

````yaml
        nullable: true
        go_type: "*github.com/google/uuid.UUID"
      # Thời gian (spec SP1 §9.3, S11): TIMESTAMP(3)/(6) không múi giờ →
      # time.Time, KHÔNG pgtype.Timestamp. Với pgtype.Timestamp phải tự kiểm
      # Valid; quên một lần là NULL thành "0001-01-01T00:00:00.000Z" mà không
      # lỗi nào báo — cùng lý do override uuid ở trên. DTO vẫn bắt buộc dùng
      # httpx.Time.
      - db_type: "pg_catalog.timestamp"
        go_type: "time.Time"
      # Cột timestamp NULLABLE → *time.Time (NULL là nil). PHẢI là go_type
      # dạng object: đã probe với sqlc v1.31.1 (2026-09-19, query chạm
      # catalog.products.deleted_at), dạng chuỗi "*time.Time" sinh ra
      # **time.Time — bật hay tắt emit_pointers_for_null_types đều vậy — còn
      # dạng chuỗi "time.Time" thì mất con trỏ. Dạng chuỗi "*…uuid.UUID" ở
      # trên KHÔNG bị lỗi này (probe: *uuid.UUID).
      - db_type: "pg_catalog.timestamp"
        nullable: true
        go_type:
          import: "time"
          type: "Time"
          pointer: true

# Mỗi context một mục (ADR-004 §5): query ở db/query/<ctx>/, code sinh ở
````

- [ ] **Step 4: Chạy test, thấy xanh; `make sqlc` không sinh khác; probe override**

Run: `go vet ./test/arch/ && go test ./test/arch/ -short -count=1 && make sqlc-drift; echo "exit=$?"`
Expected: `ok  	github.com/ddevtk/flash-sale-golang/test/arch	…`, `sqlc generate` chạy không lỗi (sqlc đọc config ở chế độ strict, nên dạng object được nhận), và `exit=0`. Code sinh không đổi, vì chưa query nào chạm cột timestamp.

Probe (không commit, chạy trong thư mục tạm) để thấy override thật sự áp:

```bash
D=$(mktemp -d)
cp db/schema.sql "$D/schema.sql"
mkdir -p "$D/query"
cat > "$D/query/probe.sql" <<'EOF'
-- name: ProbeTS :one
SELECT created_at, deleted_at, rating_updated_at, category_id, avg_rating FROM catalog.products WHERE id = $1;
EOF
sed -e 's|schema: db/schema.sql|schema: schema.sql|' -e 's|queries: db/query/platform|queries: query|' \
    -e 's|out: internal/platform/platformdb|out: out|' sqlc.yaml > "$D/sqlc.yaml"
sqlc generate -f "$D/sqlc.yaml" && grep -A6 'type ProbeTSRow' "$D/out/probe.sql.go"
```

Expected:

```text
type ProbeTSRow struct {
	CreatedAt       time.Time
	DeletedAt       *time.Time
	RatingUpdatedAt *time.Time
	CategoryID      *uuid.UUID
	AvgRating       decimal.NullDecimal
}
```

Đổi khối override nullable sang dạng chuỗi `go_type: "*time.Time"` rồi chạy lại probe: sqlc ra `DeletedAt **time.Time`. Đây là lý do của dạng object.

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test && make sqlc-drift
git add sqlc.yaml test/arch/codegen_test.go
git commit -F - <<'EOF'
build(sqlc): override timestamp → time.Time / *time.Time; luật 10 đúng 6 override

Spec SP1 §9.3 (S11): cột TIMESTAMP(3)/(6) sinh time.Time thay vì
pgtype.Timestamp — quên kiểm Valid một lần là NULL thành 0001-01-01 mà
không lỗi nào báo.

- Override nullable PHẢI là go_type dạng object (import time, type Time,
  pointer: true). Probe với sqlc v1.31.1: dạng chuỗi "*time.Time" in trong
  spec sinh ra **time.Time (kể cả khi tắt emit_pointers_for_null_types),
  dạng chuỗi "time.Time" mất con trỏ.
- kiemOverrideSqlc: đúng 6 override; go_type nhận chuỗi hoặc object chỉ gồm
  import/type/pointer; dạng chuỗi "*time.Time" đỏ kèm gợi ý.
- Code sinh cấm thêm pgtype.Timestamp (so nguyên từ, không dính
  Timestamptz) và con trỏ kép (**).
- make sqlc không sinh khác (chưa query nào chạm cột timestamp).

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` không có `FAIL`; `make sqlc-drift` exit 0.

---

### Task 14: Probe `/health/ready` khi DB/Redis sập, chụp golden, Go trả 500 cho khớp

Spec §7.7: khảo sát kết luận (bằng đọc code) rằng NestJS trả **500** `Internal server error` khi DB hoặc Redis sập, còn Go trả **503** cho mọi nhánh lỗi. Task này chạy code NestJS thật trong một app Nest tối giản để chụp kết luận thành golden, rồi sửa `internal/health` cho khớp. Probe xác nhận **hai** hành vi phải phân biệt: indicator ném lỗi thô (database, redis) ⇒ 500; indicator ném `HealthCheckError` (rabbitmq, elasticsearch) hoặc đang shutdown ⇒ 503 `Service Unavailable Exception`. Task khoá cả hai.

**Files:**
- Create: `scripts/probe/p-health-down.mjs`
- Create (probe sinh ra, không gõ tay): `test/golden/responses/health-ready-db-down.json`, `health-ready-redis-down.json`, `health-ready-rabbitmq-down.json`, `health-ready-elasticsearch-down.json`, `health-ready-shutting-down.json`
- Modify: `test/contract/golden_replay_test.go` (đầu map `notServedYet`)
- Modify: `internal/health/checks.go` (viết lại toàn bộ: `check.fn` trả thêm `error`)
- Modify: `internal/health/handler.go` (struct `Handler` + `NewHandler`, vòng lặp trong `Ready`, 3 đoạn comment)
- Test: `internal/health/handler_test.go`, `internal/health/checks_test.go`, `cmd/api/health_golden_test.go`

**KHÔNG sửa** `internal/health/module.go`: sau Task 5, `Mount` đã dùng đường dẫn đầy đủ (`r.Get("/health/ready", m.h.Ready)`…), task này chỉ đổi `Handler` bên trong. Mọi test gọi `GET /api/v1/health/ready`, đúng như nhau trước và sau Task 5.

**Interfaces:**
- Consumes:
  - `health.Deps{Pool *pgxpool.Pool; Redis *goredis.Client; MQ *mq.Conn; ES *es.Client; Readiness *lifecycle.Readiness}`, `func readyChecks(d Deps) []check`, `httpx.WriteError(w http.ResponseWriter, err error)`, `httpx.WriteErr`, `lifecycle.NewReadiness()`, `(*lifecycle.Readiness).MarkNotReady()`, `es.New(*config.Config) (*es.Client, error)`, `golden.Load(id string) (golden.Record, error)`.
  - Từ `cmd/api/router_test.go` (cùng package `main`): `func testDeps() routerDeps`, `func byteNestJS(t *testing.T, rec golden.Record) []byte`, `func soSanhHeaderGolden(t *testing.T, rec golden.Record, got http.Header)`, và `func buildRouter(d routerDeps) http.Handler` (`cmd/api/wire.go`).
- Produces:
  - `type check struct{ name string; fn func(ctx context.Context) (map[string]any, error) }`: `err != nil` nghĩa là "indicator NestJS ném lỗi thô" ⇒ `Ready` trả 500.
  - `type Handler struct{ d Deps; checks []check }`; `NewHandler(d)` gán `checks: readyChecks(d)`. Chữ ký `NewHandler`, `New`, `Mount` giữ nguyên.
  - Golden id `health-ready-{db,redis,rabbitmq,elasticsearch}-down`, `health-ready-shutting-down`, `request.special = "probe-health-down"`.

**Vì sao `notServedYet` cho 5 golden mới.** `TestGolden_ReplaySangGo` replay sang một server Go ĐANG CHẠY (`GO_UPSTREAM`); muốn replay "DB sập" thì phải làm sập Postgres/Redis/RabbitMQ/ES dùng chung với NestJS và các agent khác, hoặc đưa chính server đó vào shutdown. Không làm được. Đã cân nhắc:
- Lọc tự động theo `special == "probe-health-down"` trong test replay: bị loại, vì đầu file đã ghi rõ không dùng "bộ lọc âm thầm".
- `notServedYet` kèm lý do (chọn): có tiền lệ `authn-401-session-revoked` (golden không replay được bằng một lệnh gọi đơn). `TestGoldenSkipList_KhongCoMucThua` giữ danh sách không mục. Nếu ai xoá mục mà quên cơ chế thì `TestGolden_ReplaySangGo` `t.Fatal` vì golden có `special`. Các mục đặt thành một khối riêng ở đầu map, có dòng trống ngăn cách: gofmt căn cột theo khối, nên các dòng cũ giữ nguyên byte.
- Thay cho replay: `cmd/api/health_golden_test.go` chạy router THẬT không cần hạ tầng cho hai kịch bản dựng được (đang shutdown; mọi phụ thuộc sập bằng driver thật trỏ cổng chết). Các kịch bản còn lại được khoá ở `internal/health/handler_test.go` bằng check giả.

- [ ] **Step 1: Tạo probe**

Probe CHỈ ĐỌC repo NestJS (`/home/ddevtk/code/flash-sale/backend/dist` + `node_modules`). Nó không cần NestJS đang chạy (`:8100` trống vẫn chạy được), không nối vào Postgres/Redis/RabbitMQ/ES thật, và không chạy cron hay consumer. Đã chạy trên Node v24.15.0 (cần `fetch` có sẵn).

**`scripts/probe/p-health-down.mjs`** (nội dung đầy đủ):

````js
#!/usr/bin/env node
// scripts/probe/p-health-down.mjs
//
// SP1 lát 1a, Task 14 (spec §7.7): GET /api/v1/health/ready của NestJS trả
// gì khi DB hoặc Redis sập? Khảo sát (2026-09-18 §7) kết luận "500 Internal
// server error" bằng ĐỌC CODE: indicator database/redis ném lỗi thô, không
// phải HealthCheckError, nên HealthCheckExecutor ném tiếp và
// HttpExceptionFilter biến nó thành 500. Probe này CHẠY code thật để kiểm
// kết luận đó, rồi (với --ghi) ghi kết quả thành golden.
//
// Cách dựng: một app Nest TỐI GIẢN, mọi class nạp từ backend/dist (bản build)
// và node_modules của repo NestJS. KHÔNG sửa repo đó.
//   - HealthController THẬT (dist/health/health.controller.js).
//   - Như AppModule: APP_FILTER HttpExceptionFilter, APP_INTERCEPTOR
//     TransformInterceptor + LoggingInterceptor, APP_GUARD JwtAuthGuard +
//     RateLimitGuard, middleware CorrelationId/DrainTracker/HttpMetrics
//     forRoutes('*').
//   - Như main.ts: enableCors, setGlobalPrefix('api/v1'), trust proxy,
//     apiHelmet, cookieParser, ValidationPipe toàn cục.
//   - TerminusModule thật; RabbitMqHealthIndicator và
//     ElasticsearchHealthIndicator thật; ReadinessState thật.
//   - Giả (provider thay thế): PrismaService, RedisService, AmqpConnection,
//     ELASTICSEARCH_CLIENT, ConfigService, JwtService, logger winston.
//
// Không app Nest đầy đủ nào được khởi động: bản đầy đủ chạy cron, consumer
// RabbitMQ và outbox trên hạ tầng dùng chung (spec §7.7). Probe KHÔNG nối vào
// Postgres/Redis/RabbitMQ/ES thật. "Sập" được mô phỏng theo hai cách:
//   (a) client THẬT của thư viện (Prisma + adapter pg, ioredis,
//       @elastic/elasticsearch) trỏ vào một cổng 127.0.0.1 KHÔNG AI NGHE;
//       lỗi và thời gian chờ là của thư viện thật;
//   (b) provider giả ném Error thường (ca *-fake), để chứng minh kết quả
//       không phụ thuộc loại lỗi.
//
// Bỏ qua so với main.ts, và vì sao không ảnh hưởng response của route này:
//   - observability/tracing, dotenv: không đặt header response.
//   - Swagger (/api/docs), swaggerHelmet: chỉ gắn vào /api/docs.
//   - RedisIoAdapter (Socket.IO): nối Redis thật; không đụng route HTTP.
//   - ShutdownService và handler SIGTERM: ca shutting-down gọi thẳng
//     ReadinessState.markNotReady(), đúng việc pha 1 làm
//     (main.ts: registerPhase1('readiness-flip', ...)).
//   - Logger Winston của Nest: tắt (logger: false). Log của
//     HttpExceptionFilter được bắt lại và in ra để thấy lỗi thô.
//
// Kiểm độ trung thực trước khi tin kết quả:
//   - Ca all-up phải KHỚP golden health-ready.json (chụp từ app thật đang
//     chạy): status, mọi header không volatile, body.
//   - Mỗi ca có giongCa (*-fake, db-down+rabbitmq-down, all-down) phải cho
//     đúng response (cả byte body) như ca nó trỏ tới.
//   - Bộ ghi golden phải tái tạo ĐÚNG BYTE health-ready.json (cùng định
//     dạng json.dumps(indent=2, sort_keys=True, ensure_ascii=False) của
//     scripts/capture-golden.sh).
// Một kiểm tra hỏng thì exit 1 và KHÔNG ghi golden.
//
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-health-down.mjs          # chỉ in kết quả
//   node scripts/probe/p-health-down.mjs --ghi    # in + ghi 5 golden
// Mất khoảng 45 giây: ca redis-down chờ ioredis thật hết lượt thử lại
// (maxRetriesPerRequest=20), ở cả RateLimitGuard lẫn indicator redis.
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend),
// PROBE_NEST_LOG=1 để bật log của Nest khi cần gỡ lỗi.
'use strict';

import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { isDeepStrictEqual } from 'node:util';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const GOLDEN_DIR = path.join(REPO_GO, 'test', 'golden', 'responses');

// require dùng CHUNG node_modules với dist: '@nestjs/common' mà probe nạp phải
// là cùng một instance mà dist/*.js nạp, nếu không token DI và instanceof
// HttpException sẽ lệch nhau.
const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const dist = (p) => req(path.join(NEST_BACKEND, 'dist', p));

req('reflect-metadata');
const { NestFactory, APP_FILTER, APP_INTERCEPTOR, APP_GUARD } = req('@nestjs/core');
const { Module, ValidationPipe } = req('@nestjs/common');
const { TerminusModule } = req('@nestjs/terminus');
const { ConfigService } = req('@nestjs/config');
const { JwtService } = req('@nestjs/jwt');
const { AmqpConnection } = req('@golevelup/nestjs-rabbitmq');
const { WINSTON_MODULE_PROVIDER } = req('nest-winston');
const cookieParser = req('cookie-parser');
const Redis = req('ioredis').default;
const { Client: EsClient } = req('@elastic/elasticsearch');

const { HealthController } = dist('health/health.controller.js');
const { RabbitMqHealthIndicator } = dist('health/rabbitmq.health.js');
const { ElasticsearchHealthIndicator } = dist('modules/search/infrastructure/elasticsearch.health.js');
const { ELASTICSEARCH_CLIENT } = dist('modules/search/infrastructure/elasticsearch-client.provider.js');
const { ReadinessState } = dist('lifecycle/readiness-state.service.js');
const { PrismaService } = dist('core/database/prisma.service.js');
const { RedisService } = dist('core/cache/redis.service.js');
const { HttpExceptionFilter } = dist('common/filters/http-exception.filter.js');
const { TransformInterceptor } = dist('common/interceptors/transform.interceptor.js');
const { LoggingInterceptor } = dist('common/interceptors/logging.interceptor.js');
const { JwtAuthGuard } = dist('common/guards/jwt-auth.guard.js');
const { RateLimitGuard } = dist('common/guards/rate-limit.guard.js');
const { CorrelationIdMiddleware } = dist('common/middleware/correlation-id.middleware.js');
const { apiHelmet } = dist('common/middleware/security-headers.js');
const { DrainTrackerMiddleware } = dist('lifecycle/drain-tracker.middleware.js');
const { DrainTracker } = dist('lifecycle/drain-tracker.service.js');
const { LifecycleMetrics } = dist('lifecycle/lifecycle.metrics.js');
const { HttpMetricsMiddleware } = dist('observability/http-metrics.middleware.js');

// FRONTEND_URL của môi trường đã chụp golden: health-ready.json ghi
// access-control-allow-origin = http://localhost:3000.
const FRONTEND_URL = 'http://localhost:3000';
const PATH_READY = '/api/v1/health/ready';

// Đúng tập VOLATILE của scripts/capture-golden.sh (xem lý do từng header ở đó).
const VOLATILE = new Set([
  'date',
  'content-length',
  'etag',
  'x-correlation-id',
  'set-cookie',
  'connection',
  'keep-alive',
  'x-ratelimit-remaining',
  'x-ratelimit-reset',
  'retry-after',
]);

// ---------------------------------------------------------------------------
// Trạng thái từng phụ thuộc — provider giả đọc biến này ở MỖI lần gọi, nên
// một app phục vụ được mọi ca.

const tinhTrang = { db: 'up', redis: 'up', rabbitmq: 'up', es: 'up' };

async function congKhongAiNghe() {
  const srv = net.createServer();
  await new Promise((resolve) => srv.listen(0, '127.0.0.1', resolve));
  const { port } = srv.address();
  await new Promise((resolve) => srv.close(resolve));
  return port;
}

// Client thật trỏ vào cổng chết, dựng lười (chỉ khi ca cần) và đóng ở cuối.
const clientChet = {};

function prismaChet() {
  clientChet.prisma ??= new PrismaService({
    // PrismaService đọc đúng hai khoá này (prisma.service.ts). production
    // để Prisma chỉ log 'error', không log từng query.
    getOrThrow: (k) =>
      ({
        DATABASE_URL: `postgresql://probe:probe@127.0.0.1:${clientChet.cong}/probe`,
        NODE_ENV: 'production',
      })[k],
  });
  return clientChet.prisma;
}

function ioredisChet() {
  if (!clientChet.redis) {
    // Cùng option như RedisService.onModuleInit: chỉ host/port/password/db,
    // còn lại là mặc định của ioredis (maxRetriesPerRequest=20,
    // enableOfflineQueue=true).
    clientChet.redis = new Redis({ host: '127.0.0.1', port: clientChet.cong, password: undefined, db: 0 });
    clientChet.redisLoi = 0;
    clientChet.redis.on('error', () => {
      clientChet.redisLoi++;
    });
  }
  return clientChet.redis;
}

function esChet() {
  clientChet.es ??= new EsClient({ node: `http://127.0.0.1:${clientChet.cong}` });
  return clientChet.es;
}

const prismaGia = {
  $queryRaw: (...args) => {
    switch (tinhTrang.db) {
      case 'up':
        return Promise.resolve([{ '?column?': 1 }]);
      case 'client-that':
        return prismaChet().$queryRaw(...args);
      case 'nem-loi':
        return Promise.reject(new Error('probe: PrismaService giả ném lỗi'));
    }
    throw new Error(`tinhTrang.db lạ: ${tinhTrang.db}`);
  },
};

// Redis "up" giả: đủ cho HealthController (ping) và RateLimitGuard (pipeline
// zremrangebyscore/zcard/zadd/expire rồi exec) — trả như Redis rỗng.
function pipelineUp() {
  const p = {
    zremrangebyscore: () => p,
    zcard: () => p,
    zadd: () => p,
    expire: () => p,
    exec: async () => [
      [null, 0],
      [null, 0],
      [null, 1],
      [null, 1],
    ],
  };
  return p;
}
const redisUp = { ping: async () => 'PONG', pipeline: pipelineUp };

// Redis giả ném lỗi: ping reject; pipeline.exec resolve với lỗi TỪNG lệnh,
// đúng hình dạng ioredis thật trả khi mất kết nối (ca redis-down in ra).
function pipelineLoi() {
  const loi = new Error('probe: RedisService giả ném lỗi');
  const p = {
    zremrangebyscore: () => p,
    zcard: () => p,
    zadd: () => p,
    expire: () => p,
    exec: async () => [[loi], [loi], [loi], [loi]],
  };
  return p;
}
const redisNemLoi = {
  ping: async () => {
    throw new Error('probe: RedisService giả ném lỗi');
  },
  pipeline: pipelineLoi,
};

function redisTheoTinhTrang() {
  switch (tinhTrang.redis) {
    case 'up':
      return redisUp;
    case 'client-that':
      return ioredisChet();
    case 'nem-loi':
      return redisNemLoi;
  }
  throw new Error(`tinhTrang.redis lạ: ${tinhTrang.redis}`);
}

// Đếm lời gọi để thấy AI đã chạy: pipeline() chỉ RateLimitGuard gọi, ping()
// chỉ HealthController gọi. Có ping() nghĩa là guard đã cho qua.
const demRedis = { pipeline: 0, ping: 0 };
const redisGia = {
  getClient: () => {
    const c = redisTheoTinhTrang();
    return {
      pipeline: (...a) => {
        demRedis.pipeline++;
        return c.pipeline(...a);
      },
      ping: (...a) => {
        demRedis.ping++;
        return c.ping(...a);
      },
    };
  },
};

// RabbitMqHealthIndicator chỉ đọc amqp.connected (rabbitmq.health.ts:18).
const amqpGia = {
  get connected() {
    return tinhTrang.rabbitmq === 'up';
  },
};

const esGia = {
  cluster: {
    health: (...args) => {
      switch (tinhTrang.es) {
        case 'up':
          // green: khớp golden health-ready.json (elasticsearch.cluster).
          return Promise.resolve({ status: 'green' });
        case 'client-that':
          return esChet().cluster.health(...args);
      }
      throw new Error(`tinhTrang.es lạ: ${tinhTrang.es}`);
    },
  },
};

const configGia = {
  get: () => undefined, // RateLimitGuard/LoggingInterceptor rơi về mặc định
  getOrThrow: (k) => {
    throw new Error(`probe: ConfigService giả không có ${k}`);
  },
};

// Logger winston giả: giữ lại log của HttpExceptionFilter/LoggingInterceptor
// để in lỗi thô mà filter đã nuốt.
const nhatKy = [];
const winstonGia = {
  error: (message, meta) => nhatKy.push({ level: 'error', message, meta }),
  warn: (message, meta) => nhatKy.push({ level: 'warn', message, meta }),
  info: (message, meta) => nhatKy.push({ level: 'info', message, meta }),
  log: (level, message, meta) => nhatKy.push({ level, message, meta }),
};

// ---------------------------------------------------------------------------
// App tối giản

class ProbeHealthModule {
  configure(consumer) {
    // Như AppModule.configure (app.module.ts:138-140).
    consumer.apply(CorrelationIdMiddleware, DrainTrackerMiddleware, HttpMetricsMiddleware).forRoutes('*');
  }
}
Module({
  imports: [TerminusModule],
  controllers: [HealthController],
  providers: [
    { provide: PrismaService, useValue: prismaGia },
    { provide: RedisService, useValue: redisGia },
    { provide: AmqpConnection, useValue: amqpGia },
    { provide: ELASTICSEARCH_CLIENT, useValue: esGia },
    { provide: ConfigService, useValue: configGia },
    { provide: JwtService, useValue: {} }, // route @Public(): JwtAuthGuard trả true trước khi dùng
    { provide: WINSTON_MODULE_PROVIDER, useValue: winstonGia },
    RabbitMqHealthIndicator,
    ElasticsearchHealthIndicator,
    ReadinessState,
    LifecycleMetrics,
    DrainTracker,
    // Như AppModule.providers (app.module.ts:128-135), cùng thứ tự.
    { provide: APP_FILTER, useClass: HttpExceptionFilter },
    { provide: APP_INTERCEPTOR, useClass: TransformInterceptor },
    { provide: APP_INTERCEPTOR, useClass: LoggingInterceptor },
    { provide: APP_GUARD, useClass: JwtAuthGuard },
    { provide: APP_GUARD, useClass: RateLimitGuard },
  ],
})(ProbeHealthModule);

async function dungApp() {
  const app = await NestFactory.create(ProbeHealthModule, {
    logger: process.env.PROBE_NEST_LOG ? undefined : false,
    abortOnError: false,
  });
  // Như main.ts, cùng thứ tự.
  app.enableCors({ origin: FRONTEND_URL, credentials: true });
  app.setGlobalPrefix('api/v1');
  app.set('trust proxy', 1);
  app.use(apiHelmet);
  app.use(cookieParser());
  app.useGlobalPipes(new ValidationPipe({ whitelist: true, forbidNonWhitelisted: true, transform: true }));
  await app.listen(0, '127.0.0.1');
  return app;
}

// ---------------------------------------------------------------------------
// Các ca

const NGUON =
  'NGUỒN: scripts/probe/p-health-down.mjs (Task 14, spec §7.7), KHÔNG phải ' +
  'scripts/capture-golden.sh và KHÔNG phải app NestJS đầy đủ. App Nest tối giản ' +
  'dựng từ backend/dist: HealthController thật, APP_FILTER/APP_INTERCEPTOR/' +
  'APP_GUARD và middleware như AppModule, helmet/CORS/prefix như main.ts. Ca ' +
  'all-up của cùng app khớp golden health-ready (chụp từ app thật) ở status, ' +
  'header và body. special=probe-health-down: capture-golden.sh không chụp lại ' +
  'được (cần làm sập phụ thuộc), chạy lại probe với --ghi.';

const CASES = [
  {
    id: 'all-up',
    moTa: 'mọi phụ thuộc giả ở trạng thái up (kiểm độ trung thực của app tối giản)',
    tinhTrang: {},
    soVoiGolden: 'health-ready',
  },
  {
    id: 'db-down',
    moTa: 'PrismaService thật (dist, adapter pg) trỏ vào cổng không ai nghe; Redis/RabbitMQ/ES giả up',
    tinhTrang: { db: 'client-that' },
    golden: 'health-ready-db-down',
    note:
      'DB sập: PrismaService thật trỏ DATABASE_URL vào một cổng 127.0.0.1 không ai ' +
      'nghe, $queryRaw ném PrismaClientKnownRequestError (lỗi thô, không phải ' +
      'HealthCheckError) nên HealthCheckExecutor ném tiếp và HttpExceptionFilter trả ' +
      '500. Redis/RabbitMQ/ES giả ở trạng thái up. ',
  },
  {
    id: 'db-down-fake',
    moTa: 'PrismaService giả: $queryRaw reject new Error(...)',
    tinhTrang: { db: 'nem-loi' },
    giongCa: 'db-down',
  },
  {
    id: 'redis-down',
    moTa: 'ioredis thật (option như RedisService) trỏ vào cổng không ai nghe; DB/RabbitMQ/ES giả up',
    tinhTrang: { redis: 'client-that' },
    golden: 'health-ready-redis-down',
    note:
      'Redis sập: ioredis thật (option như RedisService) trỏ vào một cổng 127.0.0.1 ' +
      'không ai nghe. RateLimitGuard cho qua (pipeline.exec resolve với lỗi từng ' +
      'lệnh), rồi ping của indicator redis reject MaxRetriesPerRequestError (lỗi ' +
      'thô, không phải HealthCheckError) nên trả 500. Cả request mất khoảng 43 ' +
      'giây vì ioredis thử lại 20 lần cho từng lệnh. DB/RabbitMQ/ES giả ở trạng ' +
      'thái up. ',
  },
  {
    id: 'redis-down-fake',
    moTa: 'RedisService giả: ping reject new Error(...), pipeline.exec trả lỗi từng lệnh',
    tinhTrang: { redis: 'nem-loi' },
    giongCa: 'redis-down',
  },
  {
    id: 'rabbitmq-down',
    moTa: 'AmqpConnection giả connected=false (indicator ném HealthCheckError)',
    tinhTrang: { rabbitmq: 'down' },
    golden: 'health-ready-rabbitmq-down',
    note:
      'RabbitMQ mất kết nối: AmqpConnection.connected=false, RabbitMqHealthIndicator ' +
      'thật ném HealthCheckError nên HealthCheckService ném ServiceUnavailableException ' +
      '(503). Đối chứng cho nhánh 500 của DB/Redis. ',
  },
  {
    id: 'elasticsearch-down',
    moTa: '@elastic/elasticsearch Client thật trỏ vào cổng không ai nghe (indicator ném HealthCheckError)',
    tinhTrang: { es: 'client-that' },
    golden: 'health-ready-elasticsearch-down',
    note:
      'Elasticsearch không tới được: Client thật trỏ vào một cổng 127.0.0.1 không ai ' +
      'nghe, ElasticsearchHealthIndicator thật bọc mọi lỗi thành HealthCheckError nên ' +
      'trả 503. Đối chứng cho nhánh 500 của DB/Redis. ',
  },
  {
    id: 'shutting-down',
    moTa: 'ReadinessState.markNotReady() (pha 1 của shutdown); mọi phụ thuộc up',
    tinhTrang: {},
    notReady: true,
    golden: 'health-ready-shutting-down',
    note:
      'Đang shutdown pha 1: ReadinessState thật sau markNotReady(), controller ném ' +
      'ServiceUnavailableException trước mọi indicator (health.controller.ts:52-60), ' +
      'nên trả 503. Mọi phụ thuộc giả ở trạng thái up. ',
  },
  {
    id: 'db-down+rabbitmq-down',
    moTa: 'DB như ca db-down VÀ RabbitMQ connected=false: lỗi thô có thắng HealthCheckError không?',
    tinhTrang: { db: 'client-that', rabbitmq: 'down' },
    giongCa: 'db-down',
  },
  {
    // cmd/api/health_golden_test.go dựng router Go với MỌI driver trỏ vào
    // cổng chết (không cần hạ tầng) và so với golden db-down; ca này là
    // bằng chứng NestJS trả đúng response đó cho kịch bản ấy. Redis dùng
    // bản giả ném lỗi cho nhanh (redis-down-fake đã chứng minh cùng kết quả
    // với ioredis thật).
    id: 'all-down',
    moTa: 'DB (Prisma thật) + Redis (giả ném lỗi) + ES (Client thật) cùng sập, RabbitMQ connected=false',
    tinhTrang: { db: 'client-that', redis: 'nem-loi', rabbitmq: 'down', es: 'client-that' },
    giongCa: 'db-down',
  },
];

async function goi(port) {
  const t0 = performance.now();
  const res = await fetch(`http://127.0.0.1:${port}${PATH_READY}`);
  const raw = await res.text();
  const ms = Math.round(performance.now() - t0);
  const headers = {};
  for (const [k, v] of res.headers) headers[k] = v; // tên đã lower-case
  let body = null;
  try {
    body = JSON.parse(raw);
  } catch {
    body = null;
  }
  return { status: res.status, headers, raw, body, ms };
}

function headerOnDinh(headers) {
  return Object.fromEntries(
    Object.keys(headers)
      .filter((k) => !VOLATILE.has(k))
      .sort()
      .map((k) => [k, headers[k]]),
  );
}

// So response với một bản chụp {status, headers (đã loại volatile), body}.
function khac(got, want) {
  const diffs = [];
  if (got.status !== want.status) diffs.push(`status ${got.status} ≠ ${want.status}`);
  const h = headerOnDinh(got.headers);
  for (const k of new Set([...Object.keys(h), ...Object.keys(want.headers)])) {
    if (h[k] !== want.headers[k]) diffs.push(`header ${k}: ${JSON.stringify(h[k])} ≠ ${JSON.stringify(want.headers[k])}`);
  }
  if (!isDeepStrictEqual(got.body, want.body)) {
    diffs.push(`body ${JSON.stringify(got.body)} ≠ ${JSON.stringify(want.body)}`);
  }
  return diffs;
}

// Tương đương json.dumps(rec, indent=2, ensure_ascii=False, sort_keys=True)
// + '\n' của capture-golden.sh.
function sapKhoa(v) {
  if (Array.isArray(v)) return v.map(sapKhoa);
  if (v !== null && typeof v === 'object') {
    return Object.fromEntries(
      Object.keys(v)
        .sort()
        .map((k) => [k, sapKhoa(v[k])]),
    );
  }
  return v;
}
const tuanTuHoa = (rec) => JSON.stringify(sapKhoa(rec), null, 2) + '\n';

function banGhiGolden(ca, r) {
  return {
    request: {
      id: ca.golden,
      method: 'GET',
      path: PATH_READY,
      special: 'probe-health-down',
      note: ca.note + NGUON,
    },
    status: r.status,
    headers: headerOnDinh(r.headers),
    volatileHeaders: Object.keys(r.headers)
      .filter((k) => VOLATILE.has(k))
      .sort(),
    body: r.body,
    bodyRaw: r.body !== null ? null : r.raw,
  };
}

// "<TênLớp>: <message trên một dòng>" — message của Prisma có nhiều dòng và
// dòng đầu rỗng.
function motDongLoi(meta) {
  const ten = String(meta?.stack ?? '').split(':')[0];
  const msg = String(meta?.error ?? '')
    .split('\n')
    .map((s) => s.trim())
    .filter(Boolean)
    .join(' ');
  return `${ten}: ${msg}`;
}

async function main() {
  clientChet.cong = await congKhongAiNghe();
  console.log(`backend: ${NEST_BACKEND}`);
  console.log(`cổng không ai nghe (DB/Redis/ES "sập"): 127.0.0.1:${clientChet.cong}\n`);

  const app = await dungApp();
  const port = app.getHttpServer().address().port;
  const readiness = app.get(ReadinessState);

  const ketQua = {};
  for (const ca of CASES) {
    Object.assign(tinhTrang, { db: 'up', redis: 'up', rabbitmq: 'up', es: 'up' }, ca.tinhTrang);
    if (ca.notReady) readiness.markNotReady();
    nhatKy.length = 0;
    demRedis.pipeline = 0;
    demRedis.ping = 0;

    const r = await goi(port);
    readiness.markReady();
    ketQua[ca.id] = r;

    console.log(`=== ${ca.id}: ${ca.moTa}`);
    console.log(`GET ${PATH_READY} -> ${r.status} (${r.ms} ms)`);
    for (const k of ['cache-control', 'content-type', 'x-correlation-id']) {
      console.log(`  ${k}: ${r.headers[k] ?? '(không có)'}`);
    }
    console.log(`  body: ${r.raw}`);
    console.log(
      `  Redis: pipeline() x${demRedis.pipeline} (RateLimitGuard), ping() x${demRedis.ping} (HealthController)`,
    );
    for (const l of nhatKy.filter((x) => x.level === 'error')) {
      console.log(`  log ${l.level} "${l.message}": ${motDongLoi(l.meta)}`);
    }
    if (ca.id === 'redis-down') {
      console.log(`  ioredis phát ${clientChet.redisLoi} sự kiện 'error' trong lúc chờ`);
    }
    console.log('');
  }

  await app.close();
  await clientChet.prisma?.$disconnect().catch(() => {});
  clientChet.redis?.disconnect();
  await clientChet.es?.close().catch(() => {});

  // ---- kiểm độ trung thực
  let hong = 0;
  const kiem = (ten, diffs) => {
    console.log(`${diffs.length === 0 ? 'KHỚP' : 'LỆCH'}  ${ten}`);
    for (const d of diffs) console.log(`      ${d}`);
    if (diffs.length > 0) hong++;
  };

  for (const ca of CASES.filter((c) => c.soVoiGolden)) {
    const g = JSON.parse(fs.readFileSync(path.join(GOLDEN_DIR, `${ca.soVoiGolden}.json`), 'utf8'));
    kiem(`${ca.id} so với golden ${ca.soVoiGolden}.json (chụp từ app thật)`, khac(ketQua[ca.id], g));
  }
  for (const ca of CASES.filter((c) => c.giongCa)) {
    const a = ketQua[ca.id];
    const b = ketQua[ca.giongCa];
    const diffs = khac(a, { status: b.status, headers: headerOnDinh(b.headers), body: b.body });
    if (a.raw !== b.raw) diffs.push(`body khác byte: ${a.raw} ≠ ${b.raw}`);
    kiem(`${ca.id} cho đúng response như ${ca.giongCa}`, diffs);
  }
  const mau = fs.readFileSync(path.join(GOLDEN_DIR, 'health-ready.json'), 'utf8');
  kiem(
    'bộ ghi golden tái tạo đúng byte health-ready.json',
    tuanTuHoa(JSON.parse(mau)) === mau ? [] : ['tuần tự hoá lại health-ready.json ra byte khác'],
  );

  if (hong > 0) {
    console.log(`\n${hong} kiểm tra LỆCH: không tin kết quả, không ghi golden.`);
    process.exit(1);
  }

  if (!GHI) {
    console.log('\nChạy lại với --ghi để ghi golden.');
    return;
  }
  console.log('');
  for (const ca of CASES.filter((c) => c.golden)) {
    const out = path.join(GOLDEN_DIR, `${ca.golden}.json`);
    fs.writeFileSync(out, tuanTuHoa(banGhiGolden(ca, ketQua[ca.id])));
    console.log(`đã ghi ${path.relative(REPO_GO, out)} (${ketQua[ca.id].status})`);
  }
}

main().catch((e) => {
  console.error('FATAL', e);
  process.exit(1);
});
````

- [ ] **Step 2: Chạy probe, ghi golden**

Run: `node scripts/probe/p-health-down.mjs --ghi`

Mất khoảng 45 giây (ca `redis-down` chờ ioredis thật thử lại). Nếu có dòng `LỆCH` thì probe exit 1 và KHÔNG ghi golden. Khi đó DỪNG và báo lại: app tối giản không còn trung thực, có thể `backend/dist` đã được build lại. Không được sửa golden bằng tay cho khớp.

Expected (lần chạy thật 2026-09-19; cổng, `x-correlation-id` và số ms đổi mỗi lần, mọi thứ khác phải y hệt; dòng `prisma:error` là log của chính Prisma):

````text
backend: /home/ddevtk/code/flash-sale/backend
cổng không ai nghe (DB/Redis/ES "sập"): 127.0.0.1:45187

=== all-up: mọi phụ thuộc giả ở trạng thái up (kiểm độ trung thực của app tối giản)
GET /api/v1/health/ready -> 200 (66 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-24915d2c-f2c8-40b6-96cc-d0282c98fb74
  body: {"success":true,"data":{"status":"ok","info":{"database":{"status":"up"},"redis":{"status":"up"},"rabbitmq":{"status":"up","connected":true},"elasticsearch":{"status":"up","cluster":"green"}},"error":{},"details":{"database":{"status":"up"},"redis":{"status":"up"},"rabbitmq":{"status":"up","connected":true},"elasticsearch":{"status":"up","cluster":"green"}}},"msg":"Thao tác thành công"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)

prisma:error 
Invalid `prisma.$queryRaw()` invocation:


Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`
=== db-down: PrismaService thật (dist, adapter pg) trỏ vào cổng không ai nghe; Redis/RabbitMQ/ES giả up
GET /api/v1/health/ready -> 500 (179 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-0af0f062-a62d-4c8e-8998-df0dba109cbd
  body: {"success":false,"data":null,"msg":"Internal server error"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": PrismaClientKnownRequestError: Invalid `prisma.$queryRaw()` invocation: Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`
  log error "Unhandled exception": PrismaClientKnownRequestError: Invalid `prisma.$queryRaw()` invocation: Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`

=== db-down-fake: PrismaService giả: $queryRaw reject new Error(...)
GET /api/v1/health/ready -> 500 (5 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-90f3c72b-4b5f-486b-8e19-ece40ae23af9
  body: {"success":false,"data":null,"msg":"Internal server error"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": Error: probe: PrismaService giả ném lỗi
  log error "Unhandled exception": Error: probe: PrismaService giả ném lỗi

=== redis-down: ioredis thật (option như RedisService) trỏ vào cổng không ai nghe; DB/RabbitMQ/ES giả up
GET /api/v1/health/ready -> 500 (43086 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-3a0856a5-6026-4a5e-894b-d6861ed14187
  body: {"success":false,"data":null,"msg":"Internal server error"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": MaxRetriesPerRequestError: Reached the max retries per request limit (which is 20). Refer to "maxRetriesPerRequest" option for details.
  log error "Unhandled exception": MaxRetriesPerRequestError: Reached the max retries per request limit (which is 20). Refer to "maxRetriesPerRequest" option for details.
  ioredis phát 42 sự kiện 'error' trong lúc chờ

=== redis-down-fake: RedisService giả: ping reject new Error(...), pipeline.exec trả lỗi từng lệnh
GET /api/v1/health/ready -> 500 (6 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-5aa2f055-9819-4a99-a335-d3b32d6be17a
  body: {"success":false,"data":null,"msg":"Internal server error"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": Error: probe: RedisService giả ném lỗi
  log error "Unhandled exception": Error: probe: RedisService giả ném lỗi

=== rabbitmq-down: AmqpConnection giả connected=false (indicator ném HealthCheckError)
GET /api/v1/health/ready -> 503 (4 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-174c1c54-6eee-43ff-ad96-84a5dec75621
  body: {"success":false,"data":null,"msg":"Service Unavailable Exception"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": ServiceUnavailableException: Service Unavailable Exception

=== elasticsearch-down: @elastic/elasticsearch Client thật trỏ vào cổng không ai nghe (indicator ném HealthCheckError)
GET /api/v1/health/ready -> 503 (13 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-5d4b89ba-7d94-44dc-abdd-2e4b016b2b98
  body: {"success":false,"data":null,"msg":"Service Unavailable Exception"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": ServiceUnavailableException: Service Unavailable Exception

=== shutting-down: ReadinessState.markNotReady() (pha 1 của shutdown); mọi phụ thuộc up
GET /api/v1/health/ready -> 503 (3 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-17742282-2f99-43b4-b0a3-32262c19c835
  body: {"success":false,"data":null,"msg":"Service Unavailable Exception"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x0 (HealthController)
  log error "HTTP Server Error": ServiceUnavailableException: Service Unavailable Exception

prisma:error 
Invalid `prisma.$queryRaw()` invocation:


Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`
=== db-down+rabbitmq-down: DB như ca db-down VÀ RabbitMQ connected=false: lỗi thô có thắng HealthCheckError không?
GET /api/v1/health/ready -> 500 (9 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-1f1de628-dee3-4ed5-a89e-2c5cc0989e89
  body: {"success":false,"data":null,"msg":"Internal server error"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": PrismaClientKnownRequestError: Invalid `prisma.$queryRaw()` invocation: Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`
  log error "Unhandled exception": PrismaClientKnownRequestError: Invalid `prisma.$queryRaw()` invocation: Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`

prisma:error 
Invalid `prisma.$queryRaw()` invocation:


Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`
=== all-down: DB (Prisma thật) + Redis (giả ném lỗi) + ES (Client thật) cùng sập, RabbitMQ connected=false
GET /api/v1/health/ready -> 500 (9 ms)
  cache-control: no-cache, no-store, must-revalidate
  content-type: application/json; charset=utf-8
  x-correlation-id: req-32ffb576-e0d0-4504-bb0c-efc8cb192cea
  body: {"success":false,"data":null,"msg":"Internal server error"}
  Redis: pipeline() x1 (RateLimitGuard), ping() x1 (HealthController)
  log error "HTTP Server Error": PrismaClientKnownRequestError: Invalid `prisma.$queryRaw()` invocation: Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`
  log error "Unhandled exception": PrismaClientKnownRequestError: Invalid `prisma.$queryRaw()` invocation: Raw query failed. Code: `N/A`. Message: `Can't reach database server at 127.0.0.1:45187`

KHỚP  all-up so với golden health-ready.json (chụp từ app thật)
KHỚP  db-down-fake cho đúng response như db-down
KHỚP  redis-down-fake cho đúng response như redis-down
KHỚP  db-down+rabbitmq-down cho đúng response như db-down
KHỚP  all-down cho đúng response như db-down
KHỚP  bộ ghi golden tái tạo đúng byte health-ready.json

đã ghi test/golden/responses/health-ready-db-down.json (500)
đã ghi test/golden/responses/health-ready-redis-down.json (500)
đã ghi test/golden/responses/health-ready-rabbitmq-down.json (503)
đã ghi test/golden/responses/health-ready-elasticsearch-down.json (503)
đã ghi test/golden/responses/health-ready-shutting-down.json (503)
````

Kiểm golden đã ghi đúng byte:

Run: `sha256sum test/golden/responses/health-ready-*-down.json`
Expected:

````text
ee70ab2483c281280f7af853009a2b480f925a296b908c8f8a7378a34a49a012  test/golden/responses/health-ready-db-down.json
09b3e358a0e88738260a4d49f1f3c057488140f54f80b84bd4f7f4e611869640  test/golden/responses/health-ready-elasticsearch-down.json
8b8f84c5f9cd74f0d462d81a41412df44e423c1363fe819f848a4d861b03aa4a  test/golden/responses/health-ready-rabbitmq-down.json
597b778458eb58543a39c9245a82c43ccbad3c2566895894fc28386f43d3afff  test/golden/responses/health-ready-redis-down.json
38d98197ebf668505cb473630b1ff9f69e0e6e5411ac952da02e4f5e6b9ec980  test/golden/responses/health-ready-shutting-down.json
````

Nội dung kỳ vọng của 5 file (probe ghi; dùng để đối chiếu, không gõ tay):

**`test/golden/responses/health-ready-db-down.json`**

````json
{
  "body": {
    "data": null,
    "msg": "Internal server error",
    "success": false
  },
  "bodyRaw": null,
  "headers": {
    "access-control-allow-credentials": "true",
    "access-control-allow-origin": "http://localhost:3000",
    "cache-control": "no-cache, no-store, must-revalidate",
    "content-security-policy": "default-src 'none';frame-ancestors 'none';base-uri 'none';form-action 'none';font-src 'self' https: data:;img-src 'self' data:;object-src 'none';script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests",
    "content-type": "application/json; charset=utf-8",
    "cross-origin-opener-policy": "same-origin",
    "cross-origin-resource-policy": "same-site",
    "origin-agent-cluster": "?1",
    "referrer-policy": "strict-origin-when-cross-origin",
    "strict-transport-security": "max-age=31536000; includeSubDomains",
    "vary": "Origin",
    "x-content-type-options": "nosniff",
    "x-dns-prefetch-control": "off",
    "x-download-options": "noopen",
    "x-frame-options": "DENY",
    "x-permitted-cross-domain-policies": "none",
    "x-xss-protection": "0"
  },
  "request": {
    "id": "health-ready-db-down",
    "method": "GET",
    "note": "DB sập: PrismaService thật trỏ DATABASE_URL vào một cổng 127.0.0.1 không ai nghe, $queryRaw ném PrismaClientKnownRequestError (lỗi thô, không phải HealthCheckError) nên HealthCheckExecutor ném tiếp và HttpExceptionFilter trả 500. Redis/RabbitMQ/ES giả ở trạng thái up. NGUỒN: scripts/probe/p-health-down.mjs (Task 14, spec §7.7), KHÔNG phải scripts/capture-golden.sh và KHÔNG phải app NestJS đầy đủ. App Nest tối giản dựng từ backend/dist: HealthController thật, APP_FILTER/APP_INTERCEPTOR/APP_GUARD và middleware như AppModule, helmet/CORS/prefix như main.ts. Ca all-up của cùng app khớp golden health-ready (chụp từ app thật) ở status, header và body. special=probe-health-down: capture-golden.sh không chụp lại được (cần làm sập phụ thuộc), chạy lại probe với --ghi.",
    "path": "/api/v1/health/ready",
    "special": "probe-health-down"
  },
  "status": 500,
  "volatileHeaders": [
    "connection",
    "content-length",
    "date",
    "etag",
    "keep-alive",
    "x-correlation-id"
  ]
}
````

**`test/golden/responses/health-ready-redis-down.json`**

````json
{
  "body": {
    "data": null,
    "msg": "Internal server error",
    "success": false
  },
  "bodyRaw": null,
  "headers": {
    "access-control-allow-credentials": "true",
    "access-control-allow-origin": "http://localhost:3000",
    "cache-control": "no-cache, no-store, must-revalidate",
    "content-security-policy": "default-src 'none';frame-ancestors 'none';base-uri 'none';form-action 'none';font-src 'self' https: data:;img-src 'self' data:;object-src 'none';script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests",
    "content-type": "application/json; charset=utf-8",
    "cross-origin-opener-policy": "same-origin",
    "cross-origin-resource-policy": "same-site",
    "origin-agent-cluster": "?1",
    "referrer-policy": "strict-origin-when-cross-origin",
    "strict-transport-security": "max-age=31536000; includeSubDomains",
    "vary": "Origin",
    "x-content-type-options": "nosniff",
    "x-dns-prefetch-control": "off",
    "x-download-options": "noopen",
    "x-frame-options": "DENY",
    "x-permitted-cross-domain-policies": "none",
    "x-xss-protection": "0"
  },
  "request": {
    "id": "health-ready-redis-down",
    "method": "GET",
    "note": "Redis sập: ioredis thật (option như RedisService) trỏ vào một cổng 127.0.0.1 không ai nghe. RateLimitGuard cho qua (pipeline.exec resolve với lỗi từng lệnh), rồi ping của indicator redis reject MaxRetriesPerRequestError (lỗi thô, không phải HealthCheckError) nên trả 500. Cả request mất khoảng 43 giây vì ioredis thử lại 20 lần cho từng lệnh. DB/RabbitMQ/ES giả ở trạng thái up. NGUỒN: scripts/probe/p-health-down.mjs (Task 14, spec §7.7), KHÔNG phải scripts/capture-golden.sh và KHÔNG phải app NestJS đầy đủ. App Nest tối giản dựng từ backend/dist: HealthController thật, APP_FILTER/APP_INTERCEPTOR/APP_GUARD và middleware như AppModule, helmet/CORS/prefix như main.ts. Ca all-up của cùng app khớp golden health-ready (chụp từ app thật) ở status, header và body. special=probe-health-down: capture-golden.sh không chụp lại được (cần làm sập phụ thuộc), chạy lại probe với --ghi.",
    "path": "/api/v1/health/ready",
    "special": "probe-health-down"
  },
  "status": 500,
  "volatileHeaders": [
    "connection",
    "content-length",
    "date",
    "etag",
    "keep-alive",
    "x-correlation-id"
  ]
}
````

**`test/golden/responses/health-ready-rabbitmq-down.json`**

````json
{
  "body": {
    "data": null,
    "msg": "Service Unavailable Exception",
    "success": false
  },
  "bodyRaw": null,
  "headers": {
    "access-control-allow-credentials": "true",
    "access-control-allow-origin": "http://localhost:3000",
    "cache-control": "no-cache, no-store, must-revalidate",
    "content-security-policy": "default-src 'none';frame-ancestors 'none';base-uri 'none';form-action 'none';font-src 'self' https: data:;img-src 'self' data:;object-src 'none';script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests",
    "content-type": "application/json; charset=utf-8",
    "cross-origin-opener-policy": "same-origin",
    "cross-origin-resource-policy": "same-site",
    "origin-agent-cluster": "?1",
    "referrer-policy": "strict-origin-when-cross-origin",
    "strict-transport-security": "max-age=31536000; includeSubDomains",
    "vary": "Origin",
    "x-content-type-options": "nosniff",
    "x-dns-prefetch-control": "off",
    "x-download-options": "noopen",
    "x-frame-options": "DENY",
    "x-permitted-cross-domain-policies": "none",
    "x-xss-protection": "0"
  },
  "request": {
    "id": "health-ready-rabbitmq-down",
    "method": "GET",
    "note": "RabbitMQ mất kết nối: AmqpConnection.connected=false, RabbitMqHealthIndicator thật ném HealthCheckError nên HealthCheckService ném ServiceUnavailableException (503). Đối chứng cho nhánh 500 của DB/Redis. NGUỒN: scripts/probe/p-health-down.mjs (Task 14, spec §7.7), KHÔNG phải scripts/capture-golden.sh và KHÔNG phải app NestJS đầy đủ. App Nest tối giản dựng từ backend/dist: HealthController thật, APP_FILTER/APP_INTERCEPTOR/APP_GUARD và middleware như AppModule, helmet/CORS/prefix như main.ts. Ca all-up của cùng app khớp golden health-ready (chụp từ app thật) ở status, header và body. special=probe-health-down: capture-golden.sh không chụp lại được (cần làm sập phụ thuộc), chạy lại probe với --ghi.",
    "path": "/api/v1/health/ready",
    "special": "probe-health-down"
  },
  "status": 503,
  "volatileHeaders": [
    "connection",
    "content-length",
    "date",
    "etag",
    "keep-alive",
    "x-correlation-id"
  ]
}
````

**`test/golden/responses/health-ready-elasticsearch-down.json`**

````json
{
  "body": {
    "data": null,
    "msg": "Service Unavailable Exception",
    "success": false
  },
  "bodyRaw": null,
  "headers": {
    "access-control-allow-credentials": "true",
    "access-control-allow-origin": "http://localhost:3000",
    "cache-control": "no-cache, no-store, must-revalidate",
    "content-security-policy": "default-src 'none';frame-ancestors 'none';base-uri 'none';form-action 'none';font-src 'self' https: data:;img-src 'self' data:;object-src 'none';script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests",
    "content-type": "application/json; charset=utf-8",
    "cross-origin-opener-policy": "same-origin",
    "cross-origin-resource-policy": "same-site",
    "origin-agent-cluster": "?1",
    "referrer-policy": "strict-origin-when-cross-origin",
    "strict-transport-security": "max-age=31536000; includeSubDomains",
    "vary": "Origin",
    "x-content-type-options": "nosniff",
    "x-dns-prefetch-control": "off",
    "x-download-options": "noopen",
    "x-frame-options": "DENY",
    "x-permitted-cross-domain-policies": "none",
    "x-xss-protection": "0"
  },
  "request": {
    "id": "health-ready-elasticsearch-down",
    "method": "GET",
    "note": "Elasticsearch không tới được: Client thật trỏ vào một cổng 127.0.0.1 không ai nghe, ElasticsearchHealthIndicator thật bọc mọi lỗi thành HealthCheckError nên trả 503. Đối chứng cho nhánh 500 của DB/Redis. NGUỒN: scripts/probe/p-health-down.mjs (Task 14, spec §7.7), KHÔNG phải scripts/capture-golden.sh và KHÔNG phải app NestJS đầy đủ. App Nest tối giản dựng từ backend/dist: HealthController thật, APP_FILTER/APP_INTERCEPTOR/APP_GUARD và middleware như AppModule, helmet/CORS/prefix như main.ts. Ca all-up của cùng app khớp golden health-ready (chụp từ app thật) ở status, header và body. special=probe-health-down: capture-golden.sh không chụp lại được (cần làm sập phụ thuộc), chạy lại probe với --ghi.",
    "path": "/api/v1/health/ready",
    "special": "probe-health-down"
  },
  "status": 503,
  "volatileHeaders": [
    "connection",
    "content-length",
    "date",
    "etag",
    "keep-alive",
    "x-correlation-id"
  ]
}
````

**`test/golden/responses/health-ready-shutting-down.json`**

````json
{
  "body": {
    "data": null,
    "msg": "Service Unavailable Exception",
    "success": false
  },
  "bodyRaw": null,
  "headers": {
    "access-control-allow-credentials": "true",
    "access-control-allow-origin": "http://localhost:3000",
    "cache-control": "no-cache, no-store, must-revalidate",
    "content-security-policy": "default-src 'none';frame-ancestors 'none';base-uri 'none';form-action 'none';font-src 'self' https: data:;img-src 'self' data:;object-src 'none';script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';upgrade-insecure-requests",
    "content-type": "application/json; charset=utf-8",
    "cross-origin-opener-policy": "same-origin",
    "cross-origin-resource-policy": "same-site",
    "origin-agent-cluster": "?1",
    "referrer-policy": "strict-origin-when-cross-origin",
    "strict-transport-security": "max-age=31536000; includeSubDomains",
    "vary": "Origin",
    "x-content-type-options": "nosniff",
    "x-dns-prefetch-control": "off",
    "x-download-options": "noopen",
    "x-frame-options": "DENY",
    "x-permitted-cross-domain-policies": "none",
    "x-xss-protection": "0"
  },
  "request": {
    "id": "health-ready-shutting-down",
    "method": "GET",
    "note": "Đang shutdown pha 1: ReadinessState thật sau markNotReady(), controller ném ServiceUnavailableException trước mọi indicator (health.controller.ts:52-60), nên trả 503. Mọi phụ thuộc giả ở trạng thái up. NGUỒN: scripts/probe/p-health-down.mjs (Task 14, spec §7.7), KHÔNG phải scripts/capture-golden.sh và KHÔNG phải app NestJS đầy đủ. App Nest tối giản dựng từ backend/dist: HealthController thật, APP_FILTER/APP_INTERCEPTOR/APP_GUARD và middleware như AppModule, helmet/CORS/prefix như main.ts. Ca all-up của cùng app khớp golden health-ready (chụp từ app thật) ở status, header và body. special=probe-health-down: capture-golden.sh không chụp lại được (cần làm sập phụ thuộc), chạy lại probe với --ghi.",
    "path": "/api/v1/health/ready",
    "special": "probe-health-down"
  },
  "status": 503,
  "volatileHeaders": [
    "connection",
    "content-length",
    "date",
    "etag",
    "keep-alive",
    "x-correlation-id"
  ]
}
````

- [ ] **Step 3: Đăng ký 5 golden probe trong `notServedYet`**

Trong `test/contract/golden_replay_test.go`:

Thay:

````go
var notServedYet = map[string]string{
````

Bằng:

````go
var notServedYet = map[string]string{
	// Go CÓ phục vụ /health/ready, nhưng 5 golden này chụp bằng
	// scripts/probe/p-health-down.mjs (special probe-health-down) ở kịch bản
	// một phụ thuộc sập. Replay cần làm sập Postgres/Redis/RabbitMQ/ES đang
	// dùng chung, hoặc cho GO_UPSTREAM đang chạy vào shutdown: test này không
	// làm được. Hợp đồng của chúng được khoá ở
	// internal/health/handler_test.go (TestReady_KhopGoldenNestJS) và
	// checks_test.go. KHÔNG xoá khi cắt route: lý do là kịch bản, không phải
	// route.
	"health-ready-db-down":            "probe DB sập (500) — replay cần làm sập Postgres dùng chung; khoá ở internal/health",
	"health-ready-redis-down":         "probe Redis sập (500) — replay cần làm sập Redis dùng chung; khoá ở internal/health",
	"health-ready-rabbitmq-down":      "probe RabbitMQ mất kết nối (503) — replay cần làm sập RabbitMQ dùng chung; khoá ở internal/health",
	"health-ready-elasticsearch-down": "probe Elasticsearch không tới được (503) — replay cần ES sập; khoá ở internal/health",
	"health-ready-shutting-down":      "probe đang shutdown (503) — replay cần cho server Go đang chạy vào shutdown; khoá ở internal/health",

````

(Dòng trống cuối khối là cố ý: nó tách khối mới khỏi các mục cũ để gofmt không căn lại cột của chúng.)

Run: `go test ./test/contract/ -short -count=1 -run TestGoldenSkipList_KhongCoMucThua -v`
Expected:

````text
=== RUN   TestGoldenSkipList_KhongCoMucThua
--- PASS: TestGoldenSkipList_KhongCoMucThua (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/contract	0.006s
````

- [ ] **Step 4: Viết test đỏ**

Ba file test, mọi giá trị kỳ vọng (status, body, header) đọc từ golden qua `test/golden`, không gõ tay.
- `handler_test.go` dùng check giả. Nó khoá cách `Ready` gom kết quả: lỗi thô ⇒ 500, indicator down ⇒ 503, readiness=false ⇒ 503 trước mọi indicator, và lỗi thô thắng bất kể thứ tự.
- `checks_test.go` dùng driver thật (pgx, go-redis, go-elasticsearch) trỏ vào cổng không ai nghe. Nó khoá phân loại: database/redis ⇒ lỗi thô, rabbitmq/elasticsearch ⇒ entry down.
- `cmd/api/health_golden_test.go` chạy router thật (`middleware.Base` + chi), so status, byte body và header hai chiều.

Cả ba chạy trong `make test` (`-short`) vì không cần hạ tầng.

**`internal/health/handler_test.go`** (nội dung đầy đủ):

````go
// internal/health/handler_test.go
package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// ketQuaGia là kết quả một check giả trả về: entry, hoặc lỗi thô.
type ketQuaGia struct {
	entry map[string]any
	err   error
}

// entryUpTuGolden lấy entry "up" của từng indicator từ CHÍNH golden
// health-ready (chụp từ NestJS thật), không gõ tay: check giả trả đúng thứ
// NestJS trả khi mọi thứ up.
func entryUpTuGolden(t *testing.T) map[string]map[string]any {
	t.Helper()
	rec, err := golden.Load("health-ready")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := rec.Body.(map[string]any)
	data, _ := body["data"].(map[string]any)
	details, _ := data["details"].(map[string]any)
	out := make(map[string]map[string]any, len(details))
	for ten, v := range details {
		entry, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("golden health-ready: data.details.%s không phải object: %#v", ten, v)
		}
		out[ten] = entry
	}
	if len(out) == 0 {
		t.Fatal("golden health-ready: data.details rỗng")
	}
	return out
}

// Ready phải cho đúng response NestJS ở từng kịch bản, lấy từ golden:
//   - health-ready: chụp từ app NestJS thật (scripts/capture-golden.sh);
//   - health-ready-{db,redis,rabbitmq,elasticsearch}-down,
//     health-ready-shutting-down: chụp bằng scripts/probe/p-health-down.mjs
//     từ app Nest tối giản (spec §7.7).
//
// Hai nhánh lỗi của NestJS KHÁC status (health-check-executor.service.js):
// indicator ném HealthCheckError ⇒ 503 "Service Unavailable Exception";
// indicator ném lỗi thô (Prisma, ioredis) ⇒ executor ném tiếp ⇒
// HttpExceptionFilter ⇒ 500 "Internal server error". Readiness=false ⇒ 503
// TRƯỚC mọi indicator (health.controller.ts:52-60).
//
// Indicator được thay bằng check giả: bài này khoá cách Ready GOM kết quả.
// Indicator thật nào ném lỗi thô thì checks_test.go khoá bằng driver thật.
// Header của middleware.Base (helmet, CORS) không do handler đặt;
// cmd/api/router_test.go khoá chúng qua golden health-live.
func TestReady_KhopGoldenNestJS(t *testing.T) {
	up := entryUpTuGolden(t)
	loiTho := errors.New("dial tcp 127.0.0.1:1: connect: connection refused")

	var tenThat []string
	for _, c := range readyChecks(Deps{}) {
		tenThat = append(tenThat, c.name)
	}

	tests := []struct {
		ten      string
		golden   string
		notReady bool
		// daoThuTu: chạy indicator theo thứ tự ngược, để indicator down đứng
		// TRƯỚC indicator lỗi thô.
		daoThuTu bool
		ghiDe    map[string]ketQuaGia
	}{
		{ten: "mọi indicator up", golden: "health-ready"},
		{
			ten: "DB sập: lỗi thô ⇒ 500", golden: "health-ready-db-down",
			ghiDe: map[string]ketQuaGia{"database": {err: loiTho}},
		},
		{
			ten: "Redis sập: lỗi thô ⇒ 500", golden: "health-ready-redis-down",
			ghiDe: map[string]ketQuaGia{"redis": {err: loiTho}},
		},
		{
			ten: "RabbitMQ down ⇒ 503", golden: "health-ready-rabbitmq-down",
			ghiDe: map[string]ketQuaGia{"rabbitmq": {entry: map[string]any{"status": "down", "connected": false}}},
		},
		{
			ten: "Elasticsearch down ⇒ 503", golden: "health-ready-elasticsearch-down",
			ghiDe: map[string]ketQuaGia{"elasticsearch": {entry: map[string]any{"status": "down", "message": "connection refused"}}},
		},
		{
			// Probe ca db-down+rabbitmq-down: NestJS trả ĐÚNG response của
			// db-down (so cả byte body) — lỗi thô thắng HealthCheckError bất
			// kể thứ tự, vì executor ném ngay ở lỗi thô đầu tiên nó gặp.
			ten: "RabbitMQ down đứng trước DB sập: vẫn 500", golden: "health-ready-db-down",
			daoThuTu: true,
			ghiDe: map[string]ketQuaGia{
				"database": {err: loiTho},
				"rabbitmq": {entry: map[string]any{"status": "down", "connected": false}},
			},
		},
		{ten: "đang shutdown ⇒ 503, không gọi indicator nào", golden: "health-ready-shutting-down", notReady: true},
	}

	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			rec, err := golden.Load(tc.golden)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Request.Method != http.MethodGet || rec.Request.Path != "/api/v1/health/ready" {
				t.Fatalf("golden %q ghi %s %s, không phải GET /api/v1/health/ready",
					tc.golden, rec.Request.Method, rec.Request.Path)
			}

			daGoi := map[string]bool{}
			var checks []check
			for _, ten := range tenThat {
				kq, co := tc.ghiDe[ten]
				if !co {
					e, ok := up[ten]
					if !ok {
						t.Fatalf("golden health-ready không có indicator %q mà readyChecks có", ten)
					}
					kq = ketQuaGia{entry: e}
				}
				checks = append(checks, check{name: ten, fn: func(context.Context) (map[string]any, error) {
					daGoi[ten] = true
					return kq.entry, kq.err
				}})
			}
			if tc.daoThuTu {
				slices.Reverse(checks)
			}

			rd := lifecycle.NewReadiness()
			if tc.notReady {
				rd.MarkNotReady()
			}
			h := &Handler{d: Deps{Readiness: rd}, checks: checks}

			w := httptest.NewRecorder()
			h.Ready(w, httptest.NewRequest(http.MethodGet, rec.Request.Path, nil))

			if w.Code != rec.Status {
				t.Errorf("status = %d, golden NestJS = %d; body Go: %s", w.Code, rec.Status, w.Body.Bytes())
			}
			var got any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("body Go không phải JSON (%v): %q", err, w.Body.Bytes())
			}
			if !reflect.DeepEqual(got, rec.Body) {
				t.Errorf("body khác golden:\n  Go     = %#v\n  golden = %#v", got, rec.Body)
			}
			for _, k := range []string{"cache-control", "content-type"} {
				want, co := rec.Headers[k]
				if !co {
					t.Fatalf("golden %q không có header %q", tc.golden, k)
				}
				if g := w.Header().Get(k); g != want {
					t.Errorf("header %s = %q, golden NestJS = %q", k, g, want)
				}
			}
			if tc.notReady && len(daGoi) > 0 {
				t.Errorf("đang shutdown mà vẫn gọi indicator %v — NestJS ném 503 trước health.check", daGoi)
			}
		})
	}
}
````

**`internal/health/checks_test.go`** (nội dung đầy đủ):

````go
// internal/health/checks_test.go
package health

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
)

// diaChiChet trả 127.0.0.1:<cổng> vừa được giải phóng: không tiến trình nào
// nghe, dial bị từ chối ngay. Đây là "phụ thuộc sập" bằng driver THẬT, không
// cần hạ tầng, nên chạy được trong `make test`.
func diaChiChet(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// NestJS chia lỗi indicator làm hai loại (health-check-executor.service.js,
// executeHealthIndicators): HealthCheckError được gom vào `error` ⇒ 503; lỗi
// khác bị ném tiếp ⇒ HttpExceptionFilter ⇒ 500. Indicator database và redis
// (health.controller.ts:63-70) để lỗi Prisma/ioredis bay thẳng ra, tức lỗi
// thô. RabbitMqHealthIndicator và ElasticsearchHealthIndicator bọc mọi lỗi
// thành HealthCheckError. Probe scripts/probe/p-health-down.mjs xác nhận:
// database/redis sập ⇒ 500, rabbitmq/elasticsearch down ⇒ 503.
//
// Test khoá đúng phân loại đó trên readyChecks thật, với driver thật (pgx,
// go-redis, go-elasticsearch) trỏ vào cổng không ai nghe.
func TestReadyChecks_PhanLoaiLoiNhuNestJS(t *testing.T) {
	addr := diaChiChet(t)

	pool, err := pgxpool.New(context.Background(), "postgres://probe:probe@"+addr+"/probe?connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	rdb := goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() { _ = rdb.Close() })

	esc, err := es.New(&config.Config{ElasticsearchNode: "http://" + addr})
	if err != nil {
		t.Fatal(err)
	}

	// mq.Conn giá trị 0: Connected() = false, đúng trạng thái sau khi mất
	// kết nối RabbitMQ.
	d := Deps{Pool: pool, Redis: rdb, MQ: &mq.Conn{}, ES: esc}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// true: indicator NestJS ném lỗi thô ⇒ check phải trả err (Ready ⇒ 500).
	// false: indicator NestJS ném HealthCheckError ⇒ check trả entry down.
	loiTho := map[string]bool{
		"database":      true,
		"redis":         true,
		"rabbitmq":      false,
		"elasticsearch": false,
	}

	daThay := map[string]bool{}
	for _, c := range readyChecks(d) {
		muonLoiTho, co := loiTho[c.name]
		if !co {
			t.Errorf("indicator %q chưa được phân loại trong test — NestJS ném lỗi thô hay HealthCheckError?", c.name)
			continue
		}
		daThay[c.name] = true

		entry, err := c.fn(ctx)
		if muonLoiTho {
			if err == nil {
				t.Errorf("%s sập: err = nil, entry = %v; muốn lỗi thô (NestJS trả 500)", c.name, entry)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s down: err = %v; muốn entry down, không lỗi thô (NestJS trả 503)", c.name, err)
			continue
		}
		if entry["status"] != "down" {
			t.Errorf("%s down: entry = %v; muốn status down", c.name, entry)
		}
	}
	for ten := range loiTho {
		if !daThay[ten] {
			t.Errorf("readyChecks không còn indicator %q", ten)
		}
	}
}
````

**`cmd/api/health_golden_test.go`** (nội dung đầy đủ):

````go
// cmd/api/health_golden_test.go
//
// GET /api/v1/health/ready qua router THẬT (buildRouter: middleware.Base bọc
// cây chi) so với golden do scripts/probe/p-health-down.mjs chụp. Đây là bản
// thay cho replay của test/contract, vốn bỏ qua các golden này (notServedYet:
// replay cần làm sập hạ tầng dùng chung). Chỉ gồm hai kịch bản dựng được KHÔNG
// cần hạ tầng; các kịch bản còn lại (chỉ Redis sập, chỉ RabbitMQ/ES down) cần
// phụ thuộc khác đang up và được khoá ở internal/health/handler_test.go.
//
// So như TestRouter_KhopGoldenNestJS_KhongCanHaTang: status, BYTE body (data
// là null nên byteNestJS dựng lại được), header hai chiều trừ volatile.
package main

import (
	"bytes"
	"context"
	"net"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/test/golden"
)

// diaChiChet trả 127.0.0.1:<cổng> vừa được giải phóng: không tiến trình nào
// nghe, dial bị từ chối ngay.
func diaChiChet(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// depsMoiPhuThuocSap: testDeps() với Pool/Redis/ES là driver THẬT trỏ vào
// cổng không ai nghe, MQ là mq.Conn giá trị 0 (Connected() = false).
func depsMoiPhuThuocSap(t *testing.T) routerDeps {
	t.Helper()
	addr := diaChiChet(t)
	d := testDeps()

	pool, err := pgxpool.New(context.Background(), "postgres://probe:probe@"+addr+"/probe?connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	rdb := goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() { _ = rdb.Close() })
	esc, err := es.New(&config.Config{ElasticsearchNode: "http://" + addr})
	if err != nil {
		t.Fatal(err)
	}

	d.Pool, d.Redis, d.MQ, d.ES = pool, rdb, &mq.Conn{}, esc
	return d
}

func TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang(t *testing.T) {
	for _, tc := range []struct {
		ten    string
		golden string
		deps   func(t *testing.T) routerDeps
	}{
		{
			ten: "đang shutdown", golden: "health-ready-shutting-down",
			deps: func(*testing.T) routerDeps {
				// Pool/Redis/MQ/ES = nil: nhánh shutdown trả 503 trước mọi
				// indicator, không chạm tới chúng.
				d := testDeps()
				d.Readiness.MarkNotReady()
				return d
			},
		},
		{
			// Probe ca all-down: NestJS trả ĐÚNG response của db-down (so cả
			// byte body) khi mọi phụ thuộc cùng sập.
			ten: "mọi phụ thuộc sập", golden: "health-ready-db-down",
			deps: depsMoiPhuThuocSap,
		},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			rec, err := golden.Load(tc.golden)
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			buildRouter(tc.deps(t)).ServeHTTP(w, httptest.NewRequest(rec.Request.Method, rec.Request.Path, nil))
			body := w.Body.Bytes()

			if w.Code != rec.Status {
				t.Errorf("status = %d, golden NestJS = %d; body Go: %s", w.Code, rec.Status, body)
			}
			if want := byteNestJS(t, rec); !bytes.Equal(body, want) {
				t.Errorf("body khác byte NestJS:\n  Go     = %q\n  NestJS = %q", body, want)
			}
			soSanhHeaderGolden(t, rec, w.Header())
		})
	}
}
````

- [ ] **Step 5: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/health/ ./cmd/api/ -short -count=1`

Expected: FAIL. `internal/health` không build được vì chưa có khái niệm "lỗi thô" (`check.fn` chỉ trả 1 giá trị) và chưa có chỗ tiêm check (`Handler` không có field `checks`). `cmd/api` build được và đỏ đúng hành vi: DB sập ra 503 thay vì 500 của NestJS. Header đã khớp sẵn, chỉ status và body lệch. go-redis có in thêm vài dòng `redis: ... connection refused`, bỏ qua được.

````text
# github.com/ddevtk/flash-sale-golang/internal/health [github.com/ddevtk/flash-sale-golang/internal/health.test]
internal/health/checks_test.go:86:17: assignment mismatch: 2 variables but c.fn returns 1 value
internal/health/handler_test.go:137:50: cannot use func(context.Context) (map[string]any, error) {…} (value of type func(context.Context) (map[string]any, error)) as func(ctx context.Context) map[string]any value in struct literal
internal/health/handler_test.go:150:42: unknown field checks in struct literal of type Handler
FAIL	github.com/ddevtk/flash-sale-golang/internal/health [build failed]
--- FAIL: TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang (1.74s)
    --- FAIL: TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang/mọi_phụ_thuộc_sập (1.74s)
        health_golden_test.go:101: status = 503, golden NestJS = 500; body Go: {"success":false,"data":null,"msg":"Service Unavailable Exception"}
        health_golden_test.go:104: body khác byte NestJS:
              Go     = "{\"success\":false,\"data\":null,\"msg\":\"Service Unavailable Exception\"}"
              NestJS = "{\"success\":false,\"data\":null,\"msg\":\"Internal server error\"}"
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	1.757s
FAIL
````

(Đã kiểm thêm khi soạn task: nếu chỉ thêm field `checks` và chữ ký mới mà giữ hành vi cũ (database/redis trả entry down), `internal/health` build được và đỏ đúng 3 ca `DB sập`, `Redis sập`, `RabbitMQ down đứng trước DB sập` với `status = 503, golden NestJS = 500`, cùng `database sập: err = nil ... muốn lỗi thô` và `redis sập: err = nil ...`. Bốn ca còn lại (all-up, RabbitMQ/ES down, shutdown) xanh ngay: chúng khoá hành vi đã đúng.)

- [ ] **Step 6: Cài đặt**

**`internal/health/checks.go`** (viết lại toàn bộ):

````go
// internal/health/checks.go
package health

import (
	"context"
	"fmt"

	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// check là một indicator của /health/ready: tên (khoá trong info/error/
// details) + hàm dựng ENTRY ĐẦY ĐỦ cho indicator đó.
//
// Tách khỏi handler.go (ADR-004 §5 luật 5: file handler*.go không chạm DB):
// mọi thứ gọi Postgres/Redis/RabbitMQ/Elasticsearch nằm ở đây, handler.go chỉ
// còn phần HTTP (no-store, readiness short-circuit, gom kết quả, envelope).
// Cùng package nên hành vi không đổi — golden/contract test của /health canh.
//
// fn trả entry, HOẶC err != nil khi indicator NestJS tương ứng ném LỖI THÔ
// (không phải HealthCheckError). Hai loại cho hai status khác nhau
// (health-check-executor.service.js, executeHealthIndicators):
// HealthCheckError được gom vào `error` rồi HealthCheckService ném 503; lỗi
// khác bị executor ném tiếp, HttpExceptionFilter biến thành 500 "Internal
// server error". Probe scripts/probe/p-health-down.mjs đã chạy cả hai
// (golden health-ready-*-down.json).
type check struct {
	name string
	fn   func(ctx context.Context) (map[string]any, error)
}

// R-34: mỗi check tự dựng ENTRY ĐẦY ĐỦ của nó (không chỉ status/message
// chung chung) — differ shadow-mode bắt được Go thiếu field lá
// (rabbitmq.connected, elasticsearch.cluster) mà contract test cũ (chỉ so
// tập khoá của details) không thấy. Mỗi hàm bên dưới mirror ĐÚNG field mà
// NestJS's HealthIndicator tương ứng đưa vào getStatus(key, isUp, data)
// — data merge vào entry CẢ KHI up lẫn down, không chỉ khi down.
func readyChecks(d Deps) []check {
	return []check{
		// Gọi qua platformdb.Queries (sqlc) chứ KHÔNG Pool.QueryRow thẳng:
		// HealthPing (internal/platform/platformdb/health.sql.go, sinh từ
		// db/query/platform/health.sql) trước đây không có call site nào, nên
		// đường sqlc→pgx CHƯA TỪNG chạy ở runtime. Health check là chỗ rẻ
		// nhất và sớm nhất để đường đó được thực thi thật mỗi lần probe —
		// một lỗi trong lớp sinh code (sai kiểu scan, sai sql_package) sẽ lộ
		// ra ở /health/ready thay vì ở query nghiệp vụ đầu tiên của SP1.
		//
		// Lỗi là lỗi THÔ: health.controller.ts:63-66 `await
		// this.prisma.$queryRaw...` không bọc gì, lỗi Prisma bay thẳng ra
		// (probe: PrismaClientKnownRequestError P2010 ⇒ 500).
		{"database", func(ctx context.Context) (map[string]any, error) {
			if _, err := platformdb.New(d.Pool).HealthPing(ctx); err != nil {
				return nil, fmt.Errorf("health database: %w", err)
			}
			return map[string]any{"status": "up"}, nil
		}},
		// Lỗi là lỗi THÔ, cùng lý do: health.controller.ts:67-70 `await
		// this.redis.getClient().ping()` (probe: MaxRetriesPerRequestError
		// của ioredis ⇒ 500).
		{"redis", func(ctx context.Context) (map[string]any, error) {
			if err := d.Redis.Ping(ctx).Err(); err != nil {
				return nil, fmt.Errorf("health redis: %w", err)
			}
			return map[string]any{"status": "up"}, nil
		}},
		// connected LUÔN xuất hiện (true khi up, false khi down) — khớp
		// RabbitMqHealthIndicator.isHealthy (rabbitmq.health.ts:18-23):
		// `getStatus(key, connected, { connected })`, tức data merge vào entry
		// là {connected} bất kể connected true hay false. Khi down, indicator
		// ném HealthCheckError ⇒ entry down, không bao giờ lỗi thô.
		{"rabbitmq", func(ctx context.Context) (map[string]any, error) {
			connected := d.MQ.Connected()
			status := "down"
			if connected {
				status = "up"
			}
			return map[string]any{"status": status, "connected": connected}, nil
		}},
		// ctx luôn mang deadline (WithTimeout ở trên) — ClusterHealth() của
		// es.Client không tự áp deadline, "không bao giờ treo" của nó phụ
		// thuộc hoàn toàn vào ctx truyền vào. KHÔNG BAO GIỜ gọi với
		// context.Background().
		//
		// Mirror ElasticsearchHealthIndicator.isHealthy (elasticsearch.
		// health.ts:16-33) CHÍNH XÁC hai nhánh của nó:
		//   - request cluster health THÀNH CÔNG (dù màu gì): entry luôn có
		//     "cluster" (health.status), không có "message" — kể cả khi màu
		//     là 'red' (down nhưng vẫn có cluster, không phải message).
		//   - request THẤT BẠI (lỗi mạng/timeout): entry có "message", KHÔNG
		//     có "cluster" — khác nhánh trên, không gộp chung.
		// 'green' và 'yellow' đều coi là up (single-node dev luôn 'yellow'
		// vì không có replica) — khớp `['green','yellow'].includes(status)`.
		// Indicator bọc MỌI lỗi thành HealthCheckError (khối catch) ⇒ entry
		// down, không bao giờ lỗi thô.
		{"elasticsearch", func(ctx context.Context) (map[string]any, error) {
			cluster, err := d.ES.ClusterHealth(ctx)
			if err != nil {
				return map[string]any{"status": "down", "message": err.Error()}, nil
			}
			status := "down"
			if cluster == "green" || cluster == "yellow" {
				status = "up"
			}
			return map[string]any{"status": status, "cluster": cluster}, nil
		}},
	}
}
````

**`internal/health/handler.go`**: năm khối thay thế. Mỗi khối "Thay" khớp duy nhất trong file.

Khối 1. Thay:

````go
// serviceUnavailableMsg là msg mà envelope lỗi phải mang cho CẢ BA nhánh 503
// dưới đây (Live() vượt ngưỡng heap, Ready() đang shutdown, Ready() có
// backend down) — R-32, sửa lại sau khi review chỉ ra brief gốc ("Service
// Unavailable") sai.
````

Bằng:

````go
// serviceUnavailableMsg là msg mà envelope lỗi phải mang cho CẢ BA nhánh 503
// dưới đây (Live() vượt ngưỡng heap, Ready() đang shutdown, Ready() có
// indicator down kiểu HealthCheckError: RabbitMQ, Elasticsearch) — R-32, sửa
// lại sau khi review chỉ ra brief gốc ("Service Unavailable") sai. DB/Redis
// sập KHÔNG thuộc nhánh này: đó là 500 (xem Ready).
````

Khối 2. Thay:

````go
// Kết luận: cả ba nhánh 503 của health controller đều trả CÙNG một chuỗi.
const serviceUnavailableMsg = "Service Unavailable Exception"
````

Bằng:

````go
// Kết luận: cả ba nhánh 503 của health controller đều trả CÙNG một chuỗi.
// Probe p-health-down.mjs xác nhận chuỗi này cho Ready() (golden
// health-ready-{shutting,rabbitmq,elasticsearch}-down.json).
const serviceUnavailableMsg = "Service Unavailable Exception"
````

Khối 3. Thay:

````go
// ⇒ phải đặt TRƯỚC mọi nhánh ghi response, không chỉ nhánh thành công.
````

Bằng:

````go
// Nhánh 500 (DB/Redis sập) cũng mang header này: Nest đặt header của
// @Header() ngay sau guard, trước khi gọi handler, nên lỗi ném từ handler
// vẫn giữ nó (golden health-ready-{db,redis}-down.json, chụp bằng probe).
//
// ⇒ phải đặt TRƯỚC mọi nhánh ghi response, không chỉ nhánh thành công.
````

Khối 4. Thay:

````go
type Handler struct{ d Deps }

func NewHandler(d Deps) *Handler { return &Handler{d: d} }
````

Bằng:

````go
// checks là các indicator của Ready, dựng một lần từ Deps. Là field (không
// gọi readyChecks ngay trong Ready) để handler_test.go thay bằng check giả mà
// không cần hạ tầng.
type Handler struct {
	d      Deps
	checks []check
}

func NewHandler(d Deps) *Handler { return &Handler{d: d, checks: readyChecks(d)} }
````

Khối 5. Thay:

````go
	for _, c := range readyChecks(h.d) {
		entry := c.fn(ctx)
		res.Details[c.name] = entry
````

Bằng:

````go
	for _, c := range h.checks {
		entry, err := c.fn(ctx)
		if err != nil {
			// Lỗi thô (DB/Redis sập) ⇒ 500 "Internal server error", KHÔNG
			// phải 503: HealthCheckExecutor ném tiếp mọi lỗi không phải
			// HealthCheckError và HttpExceptionFilter (@Catch() rỗng) biến
			// nó thành 500 — httpx.WriteError là bản Go của filter đó.
			// Trả ngay được: executor ném ở lỗi thô ĐẦU TIÊN nó gặp, nên một
			// indicator down đứng trước hay sau cũng không đổi kết quả (probe
			// ca db-down+rabbitmq-down cho đúng response của db-down).
			httpx.WriteError(w, err)
			return
		}
		res.Details[c.name] = entry
````

Không đổi gì khác trong `handler.go`: `import` giữ nguyên (`httpx` đã có), `Live` giữ nguyên, nhánh readiness của `Ready` giữ nguyên.

- [ ] **Step 7: Chạy test, thấy xanh**

Run: `go test ./internal/health/ ./cmd/api/ -short -count=1 -v -run 'TestReady|TestRouter_HealthReadyKhopGoldenProbe'`
Expected (bỏ các dòng `redis: ... connection refused` của go-redis):

````text
=== RUN   TestReadyChecks_PhanLoaiLoiNhuNestJS
--- PASS: TestReadyChecks_PhanLoaiLoiNhuNestJS (1.72s)
=== RUN   TestReady_KhopGoldenNestJS
=== RUN   TestReady_KhopGoldenNestJS/mọi_indicator_up
=== RUN   TestReady_KhopGoldenNestJS/DB_sập:_lỗi_thô_⇒_500
=== RUN   TestReady_KhopGoldenNestJS/Redis_sập:_lỗi_thô_⇒_500
=== RUN   TestReady_KhopGoldenNestJS/RabbitMQ_down_⇒_503
=== RUN   TestReady_KhopGoldenNestJS/Elasticsearch_down_⇒_503
=== RUN   TestReady_KhopGoldenNestJS/RabbitMQ_down_đứng_trước_DB_sập:_vẫn_500
=== RUN   TestReady_KhopGoldenNestJS/đang_shutdown_⇒_503,_không_gọi_indicator_nào
--- PASS: TestReady_KhopGoldenNestJS (0.00s)
    --- PASS: TestReady_KhopGoldenNestJS/mọi_indicator_up (0.00s)
    --- PASS: TestReady_KhopGoldenNestJS/DB_sập:_lỗi_thô_⇒_500 (0.00s)
    --- PASS: TestReady_KhopGoldenNestJS/Redis_sập:_lỗi_thô_⇒_500 (0.00s)
    --- PASS: TestReady_KhopGoldenNestJS/RabbitMQ_down_⇒_503 (0.00s)
    --- PASS: TestReady_KhopGoldenNestJS/Elasticsearch_down_⇒_503 (0.00s)
    --- PASS: TestReady_KhopGoldenNestJS/RabbitMQ_down_đứng_trước_DB_sập:_vẫn_500 (0.00s)
    --- PASS: TestReady_KhopGoldenNestJS/đang_shutdown_⇒_503,_không_gọi_indicator_nào (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/internal/health	1.735s
=== RUN   TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang
=== RUN   TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang/đang_shutdown
=== RUN   TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang/mọi_phụ_thuộc_sập
--- PASS: TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang (0.00s)
    --- PASS: TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang/đang_shutdown (0.00s)
    --- PASS: TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang/mọi_phụ_thuộc_sập (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.012s
````

- [ ] **Step 8: Cổng + commit**

```bash
go build ./... && make lint && make test
```

Expected: `make lint` in `OK: không có time.Now() lạc chỗ`, `make test` không có `FAIL`; trong đó `ok  github.com/ddevtk/flash-sale-golang/internal/health`, `ok  github.com/ddevtk/flash-sale-golang/cmd/api`, `ok  github.com/ddevtk/flash-sale-golang/test/contract`. Task không thêm integration test nên không cần `make test-int`. Các test mới cũng xanh khi chạy không `-short`, vì chúng không cần biến môi trường.

```bash
git add scripts/probe/p-health-down.mjs \
  test/golden/responses/health-ready-db-down.json \
  test/golden/responses/health-ready-redis-down.json \
  test/golden/responses/health-ready-rabbitmq-down.json \
  test/golden/responses/health-ready-elasticsearch-down.json \
  test/golden/responses/health-ready-shutting-down.json \
  internal/health/checks.go internal/health/handler.go \
  internal/health/checks_test.go internal/health/handler_test.go \
  cmd/api/health_golden_test.go test/contract/golden_replay_test.go
git commit -m "fix(health): /health/ready trả 500 khi DB/Redis sập, khớp probe NestJS (spec §7.7)" \
  -m "Probe scripts/probe/p-health-down.mjs dựng app Nest tối giản từ backend/dist (HealthController thật, filter/interceptor/guard/middleware như AppModule, helmet/CORS/prefix như main.ts) và làm sập từng phụ thuộc bằng client thật trỏ vào cổng không ai nghe. Kết quả: DB hoặc Redis sập trả 500 \"Internal server error\" (indicator ném lỗi thô, không phải HealthCheckError); RabbitMQ/ES down và đang shutdown trả 503 \"Service Unavailable Exception\". Ca all-up của probe khớp golden health-ready chụp từ app thật." \
  -m "Go trước đây trả 503 cho mọi nhánh lỗi. check.fn giờ trả thêm error cho lỗi thô (database, redis), Ready ghi 500 qua httpx.WriteError. Năm golden mới đọc từ test: internal/health (check giả + driver thật trỏ cổng chết) và cmd/api (router thật, không cần hạ tầng). test/contract bỏ qua chúng trong notServedYet vì replay cần làm sập hạ tầng dùng chung." \
  -m "Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>" \
  -m "Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc"
```

---

### Task 15: `sqlc` mục `catalogdb` + query `ListCategoriesForTree`

Query đầu tiên của context catalog (spec §9.2). Nó cũng là query đầu tiên chạm cột `timestamp` và cột uuid nullable, nên nó là nơi override cấp gốc của Task 13 (spec §9.3) được kiểm trên một package thật. Mục `catalogdb` dùng `<<: *go_chung` và **không** khai `overrides` cục bộ (luật 10).

**Files:**
- Create: `db/query/catalog/category.sql`
- Create: `internal/catalog/internal/catalogdb/kieu_test.go` (file viết tay duy nhất trong package sqlc; `make sqlc` chỉ xoá file có header sqlc)
- Modify: `sqlc.yaml` (mẫu comment ở cuối thành mục `catalogdb` thật)
- Sinh bằng `make sqlc` (không viết tay): `internal/catalog/internal/catalogdb/{db.go,models.go,category.sql.go}`

**Interfaces:**
- Consumes: 6 override cấp gốc và anchor `&go_chung` của `sqlc.yaml` (Task 13); luật 10 `kiemOverrideSqlc`, `timKieuPgtypeCam` (Task 13); `make sqlc`, `make sqlc-drift`.
- Produces (package `internal/catalog/internal/catalogdb`, chỉ code dưới `internal/catalog/` import được):
  ````go
  func New(db DBTX) *Queries
  func (q *Queries) ListCategoriesForTree(ctx context.Context) ([]CatalogCategory, error)
  type CatalogCategory struct {
  	ID        uuid.UUID
  	Name      string
  	Slug      string
  	IconUrl   *string
  	Level     int32
  	Position  int32
  	ParentID  *uuid.UUID
  	IsActive  bool
  	CreatedAt time.Time
  	UpdatedAt time.Time
  }
  ````
  Query liệt kê đủ 10 cột theo thứ tự bảng, nên sqlc trả model `CatalogCategory`, không sinh `ListCategoriesForTreeRow`.

- [ ] **Step 1: Viết test đỏ**

Test đọc kiểu trả về của chính method sinh, nên sqlc đặt tên struct là gì cũng không đổi kết luận. Tạo `internal/catalog/internal/catalogdb/kieu_test.go`:

````go
// internal/catalog/internal/catalogdb/kieu_test.go
//
// File viết tay duy nhất trong package sqlc này: `make sqlc` chỉ xoá file có
// dòng đầu là header sqlc, nên file này sống qua mọi lần sinh lại.
//
// ListCategoriesForTree là query ĐẦU TIÊN chạm cột timestamp (spec SP1 §9.3,
// S11) và cột uuid nullable của một context. Test khoá kiểu Go mà override cấp
// gốc của sqlc.yaml phải cho ra: bỏ override timestamp thì CreatedAt thành
// pgtype.Timestamp; viết override nullable dạng chuỗi thì ra con trỏ kép. Test
// đọc kiểu trả về của chính method sinh, nên sqlc đặt tên struct là gì
// (CatalogCategory hay ListCategoriesForTreeRow) cũng không đổi kết luận.
package catalogdb

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestListCategoriesForTree_KieuTheoOverrideGoc(t *testing.T) {
	m := reflect.TypeOf((*Queries).ListCategoriesForTree)
	if m.NumOut() != 2 || m.Out(0).Kind() != reflect.Slice {
		t.Fatalf("ListCategoriesForTree có chữ ký %v, muốn trả ([]<dòng>, error)", m)
	}
	dong := m.Out(0).Elem()

	muon := []struct {
		ten  string
		kieu reflect.Type
	}{
		{"ID", reflect.TypeFor[uuid.UUID]()},
		{"Name", reflect.TypeFor[string]()},
		{"Slug", reflect.TypeFor[string]()},
		{"IconUrl", reflect.TypeFor[*string]()},
		{"Level", reflect.TypeFor[int32]()},
		{"Position", reflect.TypeFor[int32]()},
		{"ParentID", reflect.TypeFor[*uuid.UUID]()},
		{"IsActive", reflect.TypeFor[bool]()},
		{"CreatedAt", reflect.TypeFor[time.Time]()},
		{"UpdatedAt", reflect.TypeFor[time.Time]()},
	}
	if dong.NumField() != len(muon) {
		t.Errorf("%v có %d field, muốn %d (10 cột của catalog.categories)", dong, dong.NumField(), len(muon))
	}
	for i, f := range muon {
		if i >= dong.NumField() {
			break
		}
		got := dong.Field(i)
		if got.Name != f.ten || got.Type != f.kieu {
			t.Errorf("field %d = %s %v, muốn %s %v", i, got.Name, got.Type, f.ten, f.kieu)
		}
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/catalog/internal/catalogdb/`
Expected: FAIL, vì package chưa có code sinh:

````
# github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb [github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb.test]
internal/catalog/internal/catalogdb/kieu_test.go:23:24: undefined: Queries
FAIL	github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb [build failed]
FAIL
````

- [ ] **Step 3: Cài đặt**

(a) Tạo `db/query/catalog/category.sql`:

````sql
-- db/query/catalog/category.sql
-- Module catalog/category (chủ bảng catalog.categories, db/ownership.yaml).

-- name: ListCategoriesForTree :many
-- GET /api/v1/categories/tree (spec SP1 §9). Khớp findMany của
-- category.service.ts:69-72: toàn bảng, không LIMIT, orderBy level → position
-- → name. PG tự sort nên collation của name giống hệt Prisma. Liệt kê 10 cột
-- tường minh theo thứ tự model Prisma.
SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
ORDER BY level ASC, "position" ASC, name ASC;
````

(b) Mục `catalogdb` thay cho mẫu comment. Thư mục query phải có query **cùng lúc** với mục mới; thư mục rỗng làm `sqlc generate` đỏ cho cả run.

Trong `sqlc.yaml`, thay:

````yaml
        omit_unused_structs: true

  # Mẫu cho context tiếp theo (bỏ comment khi có query đầu tiên):
  # - engine: postgresql
  #   schema: db/schema.sql
  #   queries: db/query/catalog
  #   gen:
  #     go:
  #       <<: *go_chung
  #       package: catalogdb
  #       out: internal/catalog/internal/catalogdb
````

bằng:

````yaml
        omit_unused_structs: true

  # catalog (spec SP1 §9.2): query đầu tiên là ListCategoriesForTree. Không
  # khai `overrides` ở đây — override cấp gốc áp cho mọi mục (luật 10).
  - engine: postgresql
    schema: db/schema.sql
    queries: db/query/catalog
    gen:
      go:
        <<: *go_chung
        package: catalogdb
        out: internal/catalog/internal/catalogdb
````

(c) Sinh code: `make sqlc`. Expected:

````
find internal -type f -name '*.go' \
	-exec awk 'FNR == 1 && $0 == "// Code generated by sqlc. DO NOT EDIT." { print FILENAME } { nextfile }' {} + \
	| xargs rm -f --
sqlc generate
````

Ba file sinh ra phải đúng như dưới đây. Không sửa tay; lệch thì kiểm lại bản sqlc (`v1.31.1`) và khối (b).

Sinh ra `internal/catalog/internal/catalogdb/db.go`:

````go
// Code generated by sqlc. DO NOT EDIT.
// versions:
//   sqlc v1.31.1

package catalogdb

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DBTX interface {
	Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error)
	Query(context.Context, string, ...interface{}) (pgx.Rows, error)
	QueryRow(context.Context, string, ...interface{}) pgx.Row
}

func New(db DBTX) *Queries {
	return &Queries{db: db}
}

type Queries struct {
	db DBTX
}

func (q *Queries) WithTx(tx pgx.Tx) *Queries {
	return &Queries{
		db: tx,
	}
}
````

Sinh ra `internal/catalog/internal/catalogdb/models.go`:

````go
// Code generated by sqlc. DO NOT EDIT.
// versions:
//   sqlc v1.31.1

package catalogdb

import (
	"time"

	"github.com/google/uuid"
)

type CatalogCategory struct {
	ID        uuid.UUID
	Name      string
	Slug      string
	IconUrl   *string
	Level     int32
	Position  int32
	ParentID  *uuid.UUID
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}
````

Sinh ra `internal/catalog/internal/catalogdb/category.sql.go`:

````go
// Code generated by sqlc. DO NOT EDIT.
// versions:
//   sqlc v1.31.1
// source: category.sql

package catalogdb

import (
	"context"
)

const listCategoriesForTree = `-- name: ListCategoriesForTree :many

SELECT id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at
FROM catalog.categories
ORDER BY level ASC, "position" ASC, name ASC
`

// db/query/catalog/category.sql
// Module catalog/category (chủ bảng catalog.categories, db/ownership.yaml).
// GET /api/v1/categories/tree (spec SP1 §9). Khớp findMany của
// category.service.ts:69-72: toàn bảng, không LIMIT, orderBy level → position
// → name. PG tự sort nên collation của name giống hệt Prisma. Liệt kê 10 cột
// tường minh theo thứ tự model Prisma.
func (q *Queries) ListCategoriesForTree(ctx context.Context) ([]CatalogCategory, error) {
	rows, err := q.db.Query(ctx, listCategoriesForTree)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []CatalogCategory
	for rows.Next() {
		var i CatalogCategory
		if err := rows.Scan(
			&i.ID,
			&i.Name,
			&i.Slug,
			&i.IconUrl,
			&i.Level,
			&i.Position,
			&i.ParentID,
			&i.IsActive,
			&i.CreatedAt,
			&i.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/catalog/internal/catalogdb/ -run . -v -count=1`
Expected:

````
=== RUN   TestListCategoriesForTree_KieuTheoOverrideGoc
--- PASS: TestListCategoriesForTree_KieuTheoOverrideGoc (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb	0.004s
````

Kiểm test có răng (khôi phục ngay sau đó). **Trước tiên sao lưu** bản `sqlc.yaml` đang có mục `catalogdb` (chưa commit, nên `git checkout` sẽ trả về bản CŨ không có mục này): `cp sqlc.yaml /tmp/sqlc.yaml.task15`. Rồi xoá hai dòng override `- db_type: "pg_catalog.timestamp"` / `go_type: "time.Time"` (bản non-null) khỏi `sqlc.yaml`, chạy `make sqlc && go test ./internal/catalog/internal/catalogdb/ -count=1`. Expected:

````
--- FAIL: TestListCategoriesForTree_KieuTheoOverrideGoc (0.00s)
    kieu_test.go:53: field 8 = CreatedAt pgtype.Timestamp, muốn CreatedAt time.Time
    kieu_test.go:53: field 9 = UpdatedAt pgtype.Timestamp, muốn UpdatedAt time.Time
FAIL
````

Sau đó khôi phục đúng bản đã sao lưu, **không** dùng `git checkout`: `cp /tmp/sqlc.yaml.task15 sqlc.yaml && rm -f /tmp/sqlc.yaml.task15 && make sqlc`, rồi `git diff --stat -- sqlc.yaml` phải còn thấy mục `catalogdb`.

- [ ] **Step 5: Cổng + commit**

```bash
go build ./... && make lint && make test
git add sqlc.yaml db/query/catalog/category.sql \
  internal/catalog/internal/catalogdb/db.go internal/catalog/internal/catalogdb/models.go \
  internal/catalog/internal/catalogdb/category.sql.go internal/catalog/internal/catalogdb/kieu_test.go
git commit -m "build(sqlc): mục catalogdb + ListCategoriesForTree cho cây category" \
  -m "Query đầu tiên của context catalog (spec SP1 §9.2): 10 cột tường minh, ORDER BY level, position, name như findMany của Nest. Mục catalogdb dùng <<: *go_chung, không khai override cục bộ. kieu_test.go khoá kiểu Go của dòng trả về (time.Time, *uuid.UUID, *string): bỏ override timestamp là đỏ." \
  -m "Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc"
make sqlc-drift
```

Expected: `make test` không có `FAIL` (`test/arch` xanh: luật 10 thấy đúng 6 override, không mục nào khai `overrides`; `timKieuPgtypeCam` quét cả `catalogdb`). `make sqlc-drift` exit 0.

---

### Task 16: module `internal/catalog/category`, route tree ở mode shadow, health/metrics qua RateLimit

Route `GET /api/v1/categories/tree` theo spec §9. Service port nguyên thuật toán 2 lượt của `category.service.ts:69-91`, dùng con trỏ `*Node`. Unit test so **byte** với output của `getTree()` thật (probe). Store test chạy trên DB trắng dựng từ `db/schema.sql`. `routes.yaml` đưa route sang `shadow`. Cùng task: RULING bọc health và `/metrics` bằng `guard.Public()`, kèm integration test trên Redis thật.

Helper DB trắng được dời sang `test/testdb` ngay ở task này (phần A), vì `store_integration_test.go` là nơi đầu tiên cần nó. Task 17 dùng lại.

**Files:**
- Create: `test/testdb/testdb.go`
- Modify: `test/integration/schema_snapshot_test.go` (bỏ `taoDatabaseTrang`/`napSchema`, dùng `testdb`), `scripts/schema-snapshot.sh` và `.github/workflows/ci.yml` (hai comment nhắc `napSchema`)
- Create: `scripts/probe/p-category-tree.mjs`; sinh `internal/catalog/category/testdata/nest-gettree.json` bằng probe
- Create: `internal/catalog/category/{service_test.go,handler_test.go,dto.go,service.go,handler.go,module.go,store_integration_test.go}`
- Create: `cmd/api/wire_catalog.go`, `cmd/api/ratelimit_integration_test.go`
- Modify: `cmd/api/wire.go` (`buildMux`: dựng `guards(d)` một lần; health + `/metrics` qua `g.Public()`; gọi `mountCatalog`)
- Modify: `cmd/api/router_test.go` (import `mirror`; `testDeps` mang ngưỡng rate limit mặc định; `publicRoutes` thêm tree; test `TestMirror_HangSoProxyTrungApi`)
- Modify: `routes.yaml` (rule tree → `shadow`)

**Interfaces:**
- Consumes: `catalogdb.New`, `(*Queries).ListCategoriesForTree`, `CatalogCategory` (Task 15); `guard.Set`, `(guard.Set).Public()` (Task 4); `guards(d routerDeps) guard.Set` (Task 5); `ratelimit.Message(window time.Duration) string` (Task 3); `mirror.Header` (Task 2); `proxy.MirrorHeader`, `proxy.MinMirrorSecretLen` (Task 7); `config.MinShadowMirrorSecretLen`, `Config.RateLimitMax/RateLimitWindowMS/ShadowMirrorSecret` (Task 1); `httpx.WriteOK/WriteError/NewTime`, `pg.New`, `appredis.New`, `appredis.Keys.RateLimit` (SP0); `testDeps()` (`router_test.go`).
- Produces:
  ````go
  // test/testdb (file thường, chỉ test import; KHÔNG import platformdb hay mirror)
  type DB struct {
  	Ten  string    // schema_selftest_<12 hex>
  	URL  string    // DIRECT_URL trỏ vào database này — cho pg.New
  	Conn *pgx.Conn
  }
  func TaoDatabaseTrang(t testing.TB) *DB   // Skip khi -short, Fatal khi thiếu DIRECT_URL, tự DROP
  func TaoDatabaseCoSchema(t testing.TB) *DB // + nạp db/schema.sql
  func NapSchema(ctx context.Context, conn *pgx.Conn, sql string) error
  func DuongDanSchemaSQL() string

  // internal/catalog/category
  type Deps struct {
  	DB     *pgxpool.Pool
  	Guards guard.Set
  }
  func New(d Deps) *Module                 // tự gọi catalogdb.New(d.DB)
  func (m *Module) Mount(r chi.Router)     // r.With(Guards.Public()).Get("/categories/tree", …)
  type Node struct { /* 10 field theo model Prisma + Children []*Node */ }

  // cmd/api
  func mountCatalog(r chi.Router, d routerDeps, g guard.Set)
  // ratelimit_integration_test.go — Task 17 dùng lại:
  func depsRedisThat(t *testing.T) (routerDeps, *goredis.Client)
  func ipRieng(t *testing.T, rdb *goredis.Client, paths ...string) string
  ````
  `routes.yaml`: `GET /api/v1/categories/tree → shadow`, đứng trước `"*" → nest`.

#### Bước A — dời helper DB trắng sang `test/testdb` (refactor, không đổi hành vi)

- [ ] **Step 1: Cài đặt**

Tạo `test/testdb/testdb.go`. So với bản cũ: nhận `testing.TB`, trả `*DB` kèm `URL` (dựng từ `DIRECT_URL` bằng `net/url`) để Task 16/17 mở `pgxpool` vào database trắng qua `pg.New`. Thêm `TaoDatabaseCoSchema`.

````go
// Package testdb dựng database Postgres TRẮNG cho integration test: mỗi test
// một database riêng (hậu tố ngẫu nhiên) trên Postgres thật, nạp
// db/schema.sql, tự xoá khi test xong.
//
// Dời từ test/integration/schema_snapshot_test.go (spec SP1 §10.1 ý 3) để
// store_integration_test.go của module và golden-fixture ở cmd/api dùng
// chung. File không phải _test.go nhưng chỉ file test import package này.
//
// Chỉ phụ thuộc pgx: test/arch cấm package ngoài platform import platformdb
// (ADR-004 §5 luật 8) và cấm mọi package ngoài allowlist import
// platform/mirror (spec SP1 §4.3).
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jackc/pgx/v5"
)

// DB là một database trắng trên Postgres thật.
type DB struct {
	// Ten là tên database: schema_selftest_<12 ký tự hex>.
	Ten string
	// URL là DIRECT_URL trỏ vào database này — để dựng pgxpool (pg.New) cho
	// router thật.
	URL string
	// Conn là connection tới database này, đóng tự động khi test xong.
	Conn *pgx.Conn
}

// TaoDatabaseTrang tạo một database HOÀN TOÀN trắng (template0) trên Postgres
// thật, tự xoá khi test kết thúc. Skip khi -short, Fatal khi thiếu DIRECT_URL.
//
// Giới hạn đã biết: khi `go test` bị giết giữa chừng (-timeout, Ctrl-C),
// t.Cleanup không chạy nên database schema_selftest_* sót lại. CI không bị
// (runner mới mỗi lần); trên Postgres dev dùng chung thì dọn tay:
// `SELECT 'DROP DATABASE ' || datname || ';' FROM pg_database WHERE datname LIKE 'schema_selftest_%'`.
func TaoDatabaseTrang(t testing.TB) *DB {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	// DIRECT_URL (Postgres thật, cổng 5432), KHÔNG phải DATABASE_URL: PgBouncer
	// chỉ biết các database khai trong cấu hình của nó, nên không nối được vào
	// database vừa tạo.
	goc := os.Getenv("DIRECT_URL")
	if goc == "" {
		t.Fatal("DIRECT_URL chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, goc)
	if err != nil {
		t.Fatalf("nối Postgres: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })

	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	ten := "schema_selftest_" + hex.EncodeToString(b)
	// template0: database hoàn toàn trắng — template1 có thể đã bị ai đó cài
	// extension, làm test pass nhờ may mắn.
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ten+" TEMPLATE template0"); err != nil {
		t.Fatalf("tạo database thử: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+ten+" WITH (FORCE)"); err != nil {
			t.Errorf("dọn database thử %s: %v", ten, err)
		}
	})

	u, err := url.Parse(goc)
	if err != nil {
		t.Fatalf("parse DIRECT_URL: %v", err)
	}
	u.Path = "/" + ten
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatalf("nối database thử: %v", err)
	}
	// Đăng ký SAU cleanup DROP ⇒ chạy TRƯỚC nó (LIFO): đóng connection rồi mới
	// xoá database. Pool nào mở vào URL cũng phải đóng trước (Cleanup đăng ký
	// sau lệnh gọi này); DROP ... WITH (FORCE) cắt nốt connection còn sót.
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return &DB{Ten: ten, URL: u.String(), Conn: conn}
}

// NapSchema nạp một file SQL do pg_dump sinh ra, giống bước "Nạp db/schema.sql"
// của job CI integration.
//
// check_function_bodies=off: đúng điều pg_dump tự đặt ở đầu dump (awk của
// scripts/schema-snapshot.sh đã bỏ dòng SET đó). CI đặt cùng giá trị qua
// PGOPTIONS ở bước nạp.
//
// Không tham số ⇒ pgx dùng simple protocol ⇒ chạy được nhiều câu lệnh trong
// một lần gửi, dừng ở lỗi đầu tiên — tương đương psql ON_ERROR_STOP.
func NapSchema(ctx context.Context, conn *pgx.Conn, sql string) error {
	if _, err := conn.Exec(ctx, "SET check_function_bodies = off"); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, sql)
	return err
}

// DuongDanSchemaSQL trả đường dẫn tuyệt đối tới db/schema.sql của repo. Dùng
// runtime.Caller vì package này được import từ nhiều thư mục, mỗi nơi một
// working directory khi `go test` chạy.
func DuongDanSchemaSQL() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("testdb: không xác định được vị trí package")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "db", "schema.sql")
}

// TaoDatabaseCoSchema = TaoDatabaseTrang + nạp db/schema.sql của repo: một
// database có đủ schema mà không có dòng dữ liệu nào.
func TaoDatabaseCoSchema(t testing.TB) *DB {
	t.Helper()
	db := TaoDatabaseTrang(t)
	raw, err := os.ReadFile(DuongDanSchemaSQL())
	if err != nil {
		t.Fatalf("đọc db/schema.sql: %v", err)
	}
	if err := NapSchema(context.Background(), db.Conn, string(raw)); err != nil {
		t.Fatalf("nạp db/schema.sql vào %s: %v", db.Ten, err)
	}
	return db
}
````

Trong `test/integration/schema_snapshot_test.go`, sáu khối sau bỏ hai hàm đã dời và chuyển lời gọi sang `testdb`:

Trong `test/integration/schema_snapshot_test.go`, thay:

````go
import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"regexp"
````

bằng:

````go
import (
	"context"
	"os"
	"regexp"
````

Trong `test/integration/schema_snapshot_test.go`, thay:

````go
	"testing"

	"github.com/jackc/pgx/v5"
)

````

bằng:

````go
	"testing"

	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

````

Trong `test/integration/schema_snapshot_test.go`, thay:

````go
}

// taoDatabaseTrang tạo một database HOÀN TOÀN trắng (template0) trên Postgres
// thật, tự xoá khi test kết thúc, và trả về connection tới nó.
//
// Giới hạn đã biết: khi `go test` bị giết giữa chừng (-timeout, Ctrl-C),
// t.Cleanup không chạy nên database schema_selftest_* sót lại. CI không bị
// (runner mới mỗi lần); trên Postgres dev dùng chung thì dọn tay:
// `SELECT 'DROP DATABASE ' || datname || ';' FROM pg_database WHERE datname LIKE 'schema_selftest_%'`.
func taoDatabaseTrang(t *testing.T) *pgx.Conn {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	// DIRECT_URL (Postgres thật, cổng 5432), KHÔNG phải DATABASE_URL: PgBouncer
	// chỉ biết các database khai trong cấu hình của nó, nên không nối được vào
	// database vừa tạo.
	url := os.Getenv("DIRECT_URL")
	if url == "" {
		t.Fatal("DIRECT_URL chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("nối Postgres: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })

	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	ten := "schema_selftest_" + hex.EncodeToString(b)
	// template0: database hoàn toàn trắng — template1 có thể đã bị ai đó cài
	// extension, làm test pass nhờ may mắn.
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ten+" TEMPLATE template0"); err != nil {
		t.Fatalf("tạo database thử: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+ten+" WITH (FORCE)"); err != nil {
			t.Errorf("dọn database thử %s: %v", ten, err)
		}
	})

	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse DIRECT_URL: %v", err)
	}
	cfg.Database = ten
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("nối database thử: %v", err)
	}
	// Đăng ký SAU cleanup DROP ⇒ chạy TRƯỚC nó (LIFO): đóng connection rồi mới
	// xoá database.
	t.Cleanup(func() { _ = conn.Close(ctx) })
	return conn
}

// napSchema nạp một file SQL do pg_dump sinh ra, giống bước "Nạp db/schema.sql"
// của job CI integration.
//
// check_function_bodies=off: đúng điều pg_dump tự đặt ở đầu dump (awk của
// scripts/schema-snapshot.sh đã bỏ dòng SET đó). CI đặt cùng giá trị qua
// PGOPTIONS ở bước nạp.
//
// Không tham số ⇒ pgx dùng simple protocol ⇒ chạy được nhiều câu lệnh trong
// một lần gửi, dừng ở lỗi đầu tiên — tương đương psql ON_ERROR_STOP.
func napSchema(ctx context.Context, conn *pgx.Conn, sql string) error {
	if _, err := conn.Exec(ctx, "SET check_function_bodies = off"); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, sql)
	return err
}

// Đỏ khi: loader nạp schema với check_function_bodies=on (mặc định của server).
// pg_dump mặc định xếp hàm trước bảng; chỉ hàm có dependency được ghi
````

bằng:

````go
}

// Đỏ khi: loader nạp schema với check_function_bodies=on (mặc định của server).
// pg_dump mặc định xếp hàm trước bảng; chỉ hàm có dependency được ghi
````

Trong `test/integration/schema_snapshot_test.go`, thay:

````go
func TestNapSchema_ChapNhanHamThamChieuBangKhaiBaoSau(t *testing.T) {
	ctx := context.Background()
	conn := taoDatabaseTrang(t)
	// Tự dựng điều kiện RED thay vì dựa vào mặc định của môi trường: nếu shell
	// có sẵn PGOPTIONS='-c check_function_bodies=off' (vd vừa chép lệnh nạp của
	// CI) hay role/database đặt sẵn giá trị đó, một napSchema quên SET vẫn xanh
	// giả. Review R-42 đã chứng minh bằng mutant.
	if _, err := conn.Exec(ctx, "SET check_function_bodies = on"); err != nil {
````

bằng:

````go
func TestNapSchema_ChapNhanHamThamChieuBangKhaiBaoSau(t *testing.T) {
	ctx := context.Background()
	conn := testdb.TaoDatabaseTrang(t).Conn
	// Tự dựng điều kiện RED thay vì dựa vào mặc định của môi trường: nếu shell
	// có sẵn PGOPTIONS='-c check_function_bodies=off' (vd vừa chép lệnh nạp của
	// CI) hay role/database đặt sẵn giá trị đó, một NapSchema quên SET vẫn xanh
	// giả. Review R-42 đã chứng minh bằng mutant.
	if _, err := conn.Exec(ctx, "SET check_function_bodies = on"); err != nil {
````

Trong `test/integration/schema_snapshot_test.go`, thay:

````go
	}
	// Hàm trước, bảng sau: thứ tự pg_dump sinh cho hàm có thân `AS $$…$$` (chuỗi,
	// không tạo dependency) — xem comment của napSchema.
	const sql = `CREATE FUNCTION public.dem_t() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT count(*) FROM public.t $$;
CREATE TABLE public.t (a integer);`
	if err := napSchema(ctx, conn, sql); err != nil {
		t.Fatalf("nạp dump có hàm tham chiếu bảng khai báo sau lỗi: %v", err)
	}
````

bằng:

````go
	}
	// Hàm trước, bảng sau: thứ tự pg_dump sinh cho hàm có thân `AS $$…$$` (chuỗi,
	// không tạo dependency) — xem comment của testdb.NapSchema.
	const sql = `CREATE FUNCTION public.dem_t() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT count(*) FROM public.t $$;
CREATE TABLE public.t (a integer);`
	if err := testdb.NapSchema(ctx, conn, sql); err != nil {
		t.Fatalf("nạp dump có hàm tham chiếu bảng khai báo sau lỗi: %v", err)
	}
````

Trong `test/integration/schema_snapshot_test.go`, thay:

````go
func TestSchemaSQL_NapDuocVaoDatabaseTrang(t *testing.T) {
	ctx := context.Background()
	conn := taoDatabaseTrang(t)
	if err := napSchema(ctx, conn, docSchemaSQL(t)); err != nil {
		t.Fatalf("nạp db/schema.sql vào database trắng lỗi — file không tự đủ: %v", err)
	}
````

bằng:

````go
func TestSchemaSQL_NapDuocVaoDatabaseTrang(t *testing.T) {
	ctx := context.Background()
	conn := testdb.TaoDatabaseTrang(t).Conn
	if err := testdb.NapSchema(ctx, conn, docSchemaSQL(t)); err != nil {
		t.Fatalf("nạp db/schema.sql vào database trắng lỗi — file không tự đủ: %v", err)
	}
````

Hai comment còn nhắc `napSchema`:

Trong `scripts/schema-snapshot.sh`, thay:

````bash
# Mỗi pattern bỏ đi đều có lý do ghi tại đây — đừng thêm pattern mới mà không ghi.
#   SET / SELECT pg_catalog.set_config : chỉ là session setup của pg_dump. Từ R-42
#     file này còn được THỰC THI (CI integration, napSchema trong test) — nơi nạp
#     phải tự đặt lại check_function_bodies=off, vì pg_dump mặc định xếp hàm
#     trước bảng (thân `AS $$…$$` là chuỗi, không tạo dependency).
````

bằng:

````bash
# Mỗi pattern bỏ đi đều có lý do ghi tại đây — đừng thêm pattern mới mà không ghi.
#   SET / SELECT pg_catalog.set_config : chỉ là session setup của pg_dump. Từ R-42
#     file này còn được THỰC THI (CI integration, testdb.NapSchema trong test) — nơi nạp
#     phải tự đặt lại check_function_bodies=off, vì pg_dump mặc định xếp hàm
#     trước bảng (thân `AS $$…$$` là chuỗi, không tạo dependency).
````

Trong `.github/workflows/ci.yml`, thay:

````yaml
      # `AS $$…$$` là chuỗi, không tạo dependency); thiếu option này, một hàm
      # LANGUAGE sql đọc bảng làm việc nạp đỏ dù dump đúng.
      # test/integration/schema_snapshot_test.go (napSchema) nạp y hệt vậy.
      - name: Nạp db/schema.sql vào Postgres của job
        run: |
````

bằng:

````yaml
      # `AS $$…$$` là chuỗi, không tạo dependency); thiếu option này, một hàm
      # LANGUAGE sql đọc bảng làm việc nạp đỏ dù dump đúng.
      # test/testdb (NapSchema, dùng ở test/integration và golden-fixture) nạp y hệt vậy.
      - name: Nạp db/schema.sql vào Postgres của job
        run: |
````

- [ ] **Step 2: Chạy test, thấy xanh (hành vi không đổi)**

Run: `set -a && . ./.env && set +a && go vet ./test/... && go test ./test/integration/ -run 'TestNapSchema|TestSchemaSQL' -count=1 -v`
Expected (các dòng `---`):

````
--- PASS: TestSchemaSQL_CoDuPhuThuocSchemaPublic (0.00s)
--- PASS: TestSchemaSQL_KhongCoDongPhuThuocMoiTruong (0.00s)
--- PASS: TestSchemaSQL_KhongChuaSoSachPrisma (0.00s)
--- PASS: TestNapSchema_ChapNhanHamThamChieuBangKhaiBaoSau (0.12s)
--- PASS: TestSchemaSQL_NapDuocVaoDatabaseTrang (0.84s)
ok  	github.com/ddevtk/flash-sale-golang/test/integration	0.972s
````

#### Bước B — probe `getTree()` thật của NestJS (bằng chứng cho unit test)

- [ ] **Step 1: Tạo probe**

Probe cho `CategoryService` THẬT (nạp từ `backend/dist`) một Prisma giả trả đúng các dòng của từng ca. Nó ghi `JSON.stringify(roots)`, tức byte thật của trường `data`, vào testdata. Không app Nest nào được khởi động, không đụng container, không sửa repo NestJS. Tạo `scripts/probe/p-category-tree.mjs`:

````js
#!/usr/bin/env node
// scripts/probe/p-category-tree.mjs
//
// SP1 lát 1a, Task 16 (spec §9.1, §9.4): CategoryService.getTree() THẬT của
// NestJS (nạp từ backend/dist) trả gì với từng ca biên? Probe cho service một
// PrismaService giả mà findMany trả đúng các dòng của ca, rồi ghi
// JSON.stringify(roots) — đúng thứ express res.json phát trong trường `data`.
//
// Vì sao cần: spec §9.4 đoán ca chu trình (A↔B, A tự làm cha) làm
// JSON.stringify ném lỗi ⇒ 500. Chạy code thật thì KHÔNG: node trong chu
// trình luôn có cha, nên không bao giờ thành root, và từ root không đi tới
// được chu trình (lần theo parentId từ một node của chu trình không bao giờ
// ra khỏi chu trình). Kết quả: 200, chu trình và mọi nhánh treo dưới nó biến
// mất khỏi cây. Go port nguyên thuật toán nên khớp y hệt.
//
// Dòng giả giữ đúng thứ tự key của model Prisma (prisma/models/catalog/
// category.prisma): findMany trả object theo thứ tự field của model, và
// `{ ...row, children: [] }` giữ thứ tự đó — nên nestJSON là byte thật.
//
// Chạy (từ gốc repo Go):
//   node scripts/probe/p-category-tree.mjs         # chỉ in
//   node scripts/probe/p-category-tree.mjs --ghi   # in + ghi testdata
// Biến môi trường: NEST_BACKEND (mặc định /home/ddevtk/code/flash-sale/backend).
'use strict';

import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const NEST_BACKEND = process.env.NEST_BACKEND ?? '/home/ddevtk/code/flash-sale/backend';
const GHI = process.argv.includes('--ghi');
const REPO_GO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const RA = path.join(REPO_GO, 'internal', 'catalog', 'category', 'testdata', 'nest-gettree.json');

const req = createRequire(path.join(NEST_BACKEND, 'package.json'));
const { CategoryService } = req(path.join(NEST_BACKEND, 'dist', 'modules/category/category.service.js'));

const U = (n) => `019ea7e7-0000-7000-8000-${String(n).padStart(12, '0')}`;
const T0 = '2026-06-08T15:43:43.445Z';

// Thứ tự key = thứ tự field của model Prisma Category.
function dong(id, ten, level, position, parentId, them = {}) {
  return {
    id: U(id),
    name: ten,
    slug: `slug-${id}`,
    iconUrl: them.iconUrl ?? null,
    level,
    position,
    parentId: parentId === null ? null : U(parentId),
    isActive: them.isActive ?? true,
    createdAt: them.createdAt ?? T0,
    updatedAt: them.updatedAt ?? T0,
  };
}

// Mỗi ca: các dòng theo ĐÚNG thứ tự query trả (level, position, name) —
// service không tự sort.
const CAC_CA = [
  {
    ten: 'thu-tu-hang',
    ghiChu: 'con gắn vào cha theo đúng thứ tự hàng; cháu gắn vào con',
    rows: [
      dong(1, 'Điện tử', 0, 0, null),
      dong(2, 'Thời trang', 0, 1, null),
      dong(3, 'Áo', 1, 0, 2),
      dong(4, 'Điện thoại', 1, 0, 1),
      dong(5, 'Laptop', 1, 1, 1),
      dong(6, 'iPhone', 2, 0, 4),
    ],
  },
  {
    ten: 'con-dung-truoc-cha',
    ghiChu: 'lượt 1 dựng đủ map trước khi gắn: con đứng trước cha trong thứ tự hàng vẫn gắn được',
    rows: [dong(1, 'Con', 0, 0, 2), dong(2, 'Cha', 1, 0, null)],
  },
  {
    ten: 'cha-khong-ton-tai',
    ghiChu: 'parentId trỏ tới id không có trong bảng: node thành root, giữ vị trí theo thứ tự hàng',
    rows: [dong(1, 'Gốc 1', 0, 0, null), dong(2, 'Mồ côi', 0, 1, 99), dong(3, 'Gốc 2', 0, 2, null)],
  },
  { ten: 'rong', ghiChu: 'bảng rỗng: data là [] (không phải null)', rows: [] },
  {
    ten: 'chu-trinh-hai-nut',
    ghiChu: 'A↔B: không node nào của chu trình thành root ⇒ biến mất, KHÔNG ném lỗi',
    rows: [dong(1, 'Gốc', 0, 0, null), dong(2, 'A', 1, 0, 3), dong(3, 'B', 1, 1, 2)],
  },
  {
    ten: 'tu-lam-cha',
    ghiChu: 'A.parentId = A: A tự gắn vào children của chính nó, không thành root ⇒ biến mất',
    rows: [dong(1, 'Gốc', 0, 0, null), dong(2, 'A', 1, 0, 2)],
  },
  {
    ten: 'chu-trinh-co-nhanh',
    ghiChu: 'nhánh treo dưới chu trình (C con của A, A↔B) cũng biến mất',
    rows: [dong(1, 'Gốc', 0, 0, null), dong(2, 'A', 1, 0, 3), dong(3, 'B', 1, 1, 2), dong(4, 'C', 2, 0, 2)],
  },
  {
    ten: 'chi-co-chu-trinh',
    ghiChu: 'mọi node nằm trong chu trình: data là []',
    rows: [dong(1, 'A', 0, 0, 2), dong(2, 'B', 0, 1, 1)],
  },
  {
    ten: 'du-cot',
    ghiChu: 'iconUrl có giá trị, isActive false, mili giây có số 0 cuối, createdAt khác updatedAt',
    rows: [
      dong(1, 'Gia dụng & "bếp"', 0, 0, null, {
        iconUrl: 'https://cdn.example/icons/gia-dung.png',
        isActive: false,
        createdAt: '2026-06-08T15:43:43.510Z',
        updatedAt: '2026-06-09T01:02:03.004Z',
      }),
    ],
  },
];

const ketQua = [];
for (const ca of CAC_CA) {
  // Prisma trả DateTime là Date; JSON.stringify gọi toISOString().
  const rowsPrisma = ca.rows.map((r) => ({ ...r, createdAt: new Date(r.createdAt), updatedAt: new Date(r.updatedAt) }));
  const svc = new CategoryService({ category: { findMany: async () => rowsPrisma } });
  const roots = await svc.getTree();
  const nestJSON = JSON.stringify(roots); // ném ở đây thì probe dừng và báo — đúng điều spec §9.4 đoán
  console.log(`${ca.ten.padEnd(20)} ${nestJSON.length} byte  ${ca.ghiChu}`);
  ketQua.push({ ten: ca.ten, ghiChu: ca.ghiChu, rows: ca.rows, nestJSON });
}

if (GHI) {
  const doc = {
    nguon: 'scripts/probe/p-category-tree.mjs — CategoryService.getTree() THẬT từ backend/dist; KHÔNG sửa tay',
    ca: ketQua,
  };
  fs.mkdirSync(path.dirname(RA), { recursive: true });
  fs.writeFileSync(RA, JSON.stringify(doc, null, 2) + '\n');
  console.log(`\nđã ghi ${path.relative(REPO_GO, RA)}`);
}
````

- [ ] **Step 2: Chạy probe, ghi testdata**

Run: `node scripts/probe/p-category-tree.mjs --ghi`
Expected:

````
thu-tu-hang          1579 byte  con gắn vào cha theo đúng thứ tự hàng; cháu gắn vào con
con-dung-truoc-cha   508 byte  lượt 1 dựng đủ map trước khi gắn: con đứng trước cha trong thứ tự hàng vẫn gắn được
cha-khong-ton-tai    753 byte  parentId trỏ tới id không có trong bảng: node thành root, giữ vị trí theo thứ tự hàng
rong                 2 byte  bảng rỗng: data là [] (không phải null)
chu-trinh-hai-nut    238 byte  A↔B: không node nào của chu trình thành root ⇒ biến mất, KHÔNG ném lỗi
tu-lam-cha           238 byte  A.parentId = A: A tự gắn vào children của chính nó, không thành root ⇒ biến mất
chu-trinh-co-nhanh   238 byte  nhánh treo dưới chu trình (C con của A, A↔B) cũng biến mất
chi-co-chu-trinh     2 byte  mọi node nằm trong chu trình: data là []
du-cot               290 byte  iconUrl có giá trị, isActive false, mili giây có số 0 cuối, createdAt khác updatedAt

đã ghi internal/catalog/category/testdata/nest-gettree.json
````

Kiểm: `sha256sum internal/catalog/category/testdata/nest-gettree.json` ra `3f9b8add40a35702607265b285e2de36580a32fb1b2889efa5f25eb23d4ad8c9`. Nếu khác, dist của NestJS đã đổi: đọc lại `category.service.js` trước khi đi tiếp, **không** sửa tay testdata.

Sinh ra `internal/catalog/category/testdata/nest-gettree.json` (để đối chiếu):

````json
{
  "nguon": "scripts/probe/p-category-tree.mjs — CategoryService.getTree() THẬT từ backend/dist; KHÔNG sửa tay",
  "ca": [
    {
      "ten": "thu-tu-hang",
      "ghiChu": "con gắn vào cha theo đúng thứ tự hàng; cháu gắn vào con",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "Điện tử",
          "slug": "slug-1",
          "iconUrl": null,
          "level": 0,
          "position": 0,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000002",
          "name": "Thời trang",
          "slug": "slug-2",
          "iconUrl": null,
          "level": 0,
          "position": 1,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000003",
          "name": "Áo",
          "slug": "slug-3",
          "iconUrl": null,
          "level": 1,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000002",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000004",
          "name": "Điện thoại",
          "slug": "slug-4",
          "iconUrl": null,
          "level": 1,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000001",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000005",
          "name": "Laptop",
          "slug": "slug-5",
          "iconUrl": null,
          "level": 1,
          "position": 1,
          "parentId": "019ea7e7-0000-7000-8000-000000000001",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000006",
          "name": "iPhone",
          "slug": "slug-6",
          "iconUrl": null,
          "level": 2,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000004",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        }
      ],
      "nestJSON": "[{\"id\":\"019ea7e7-0000-7000-8000-000000000001\",\"name\":\"Điện tử\",\"slug\":\"slug-1\",\"iconUrl\":null,\"level\":0,\"position\":0,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[{\"id\":\"019ea7e7-0000-7000-8000-000000000004\",\"name\":\"Điện thoại\",\"slug\":\"slug-4\",\"iconUrl\":null,\"level\":1,\"position\":0,\"parentId\":\"019ea7e7-0000-7000-8000-000000000001\",\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[{\"id\":\"019ea7e7-0000-7000-8000-000000000006\",\"name\":\"iPhone\",\"slug\":\"slug-6\",\"iconUrl\":null,\"level\":2,\"position\":0,\"parentId\":\"019ea7e7-0000-7000-8000-000000000004\",\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]},{\"id\":\"019ea7e7-0000-7000-8000-000000000005\",\"name\":\"Laptop\",\"slug\":\"slug-5\",\"iconUrl\":null,\"level\":1,\"position\":1,\"parentId\":\"019ea7e7-0000-7000-8000-000000000001\",\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]},{\"id\":\"019ea7e7-0000-7000-8000-000000000002\",\"name\":\"Thời trang\",\"slug\":\"slug-2\",\"iconUrl\":null,\"level\":0,\"position\":1,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[{\"id\":\"019ea7e7-0000-7000-8000-000000000003\",\"name\":\"Áo\",\"slug\":\"slug-3\",\"iconUrl\":null,\"level\":1,\"position\":0,\"parentId\":\"019ea7e7-0000-7000-8000-000000000002\",\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]}]"
    },
    {
      "ten": "con-dung-truoc-cha",
      "ghiChu": "lượt 1 dựng đủ map trước khi gắn: con đứng trước cha trong thứ tự hàng vẫn gắn được",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "Con",
          "slug": "slug-1",
          "iconUrl": null,
          "level": 0,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000002",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000002",
          "name": "Cha",
          "slug": "slug-2",
          "iconUrl": null,
          "level": 1,
          "position": 0,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        }
      ],
      "nestJSON": "[{\"id\":\"019ea7e7-0000-7000-8000-000000000002\",\"name\":\"Cha\",\"slug\":\"slug-2\",\"iconUrl\":null,\"level\":1,\"position\":0,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[{\"id\":\"019ea7e7-0000-7000-8000-000000000001\",\"name\":\"Con\",\"slug\":\"slug-1\",\"iconUrl\":null,\"level\":0,\"position\":0,\"parentId\":\"019ea7e7-0000-7000-8000-000000000002\",\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]}]"
    },
    {
      "ten": "cha-khong-ton-tai",
      "ghiChu": "parentId trỏ tới id không có trong bảng: node thành root, giữ vị trí theo thứ tự hàng",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "Gốc 1",
          "slug": "slug-1",
          "iconUrl": null,
          "level": 0,
          "position": 0,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000002",
          "name": "Mồ côi",
          "slug": "slug-2",
          "iconUrl": null,
          "level": 0,
          "position": 1,
          "parentId": "019ea7e7-0000-7000-8000-000000000099",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000003",
          "name": "Gốc 2",
          "slug": "slug-3",
          "iconUrl": null,
          "level": 0,
          "position": 2,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        }
      ],
      "nestJSON": "[{\"id\":\"019ea7e7-0000-7000-8000-000000000001\",\"name\":\"Gốc 1\",\"slug\":\"slug-1\",\"iconUrl\":null,\"level\":0,\"position\":0,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]},{\"id\":\"019ea7e7-0000-7000-8000-000000000002\",\"name\":\"Mồ côi\",\"slug\":\"slug-2\",\"iconUrl\":null,\"level\":0,\"position\":1,\"parentId\":\"019ea7e7-0000-7000-8000-000000000099\",\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]},{\"id\":\"019ea7e7-0000-7000-8000-000000000003\",\"name\":\"Gốc 2\",\"slug\":\"slug-3\",\"iconUrl\":null,\"level\":0,\"position\":2,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]"
    },
    {
      "ten": "rong",
      "ghiChu": "bảng rỗng: data là [] (không phải null)",
      "rows": [],
      "nestJSON": "[]"
    },
    {
      "ten": "chu-trinh-hai-nut",
      "ghiChu": "A↔B: không node nào của chu trình thành root ⇒ biến mất, KHÔNG ném lỗi",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "Gốc",
          "slug": "slug-1",
          "iconUrl": null,
          "level": 0,
          "position": 0,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000002",
          "name": "A",
          "slug": "slug-2",
          "iconUrl": null,
          "level": 1,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000003",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000003",
          "name": "B",
          "slug": "slug-3",
          "iconUrl": null,
          "level": 1,
          "position": 1,
          "parentId": "019ea7e7-0000-7000-8000-000000000002",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        }
      ],
      "nestJSON": "[{\"id\":\"019ea7e7-0000-7000-8000-000000000001\",\"name\":\"Gốc\",\"slug\":\"slug-1\",\"iconUrl\":null,\"level\":0,\"position\":0,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]"
    },
    {
      "ten": "tu-lam-cha",
      "ghiChu": "A.parentId = A: A tự gắn vào children của chính nó, không thành root ⇒ biến mất",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "Gốc",
          "slug": "slug-1",
          "iconUrl": null,
          "level": 0,
          "position": 0,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000002",
          "name": "A",
          "slug": "slug-2",
          "iconUrl": null,
          "level": 1,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000002",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        }
      ],
      "nestJSON": "[{\"id\":\"019ea7e7-0000-7000-8000-000000000001\",\"name\":\"Gốc\",\"slug\":\"slug-1\",\"iconUrl\":null,\"level\":0,\"position\":0,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]"
    },
    {
      "ten": "chu-trinh-co-nhanh",
      "ghiChu": "nhánh treo dưới chu trình (C con của A, A↔B) cũng biến mất",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "Gốc",
          "slug": "slug-1",
          "iconUrl": null,
          "level": 0,
          "position": 0,
          "parentId": null,
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000002",
          "name": "A",
          "slug": "slug-2",
          "iconUrl": null,
          "level": 1,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000003",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000003",
          "name": "B",
          "slug": "slug-3",
          "iconUrl": null,
          "level": 1,
          "position": 1,
          "parentId": "019ea7e7-0000-7000-8000-000000000002",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000004",
          "name": "C",
          "slug": "slug-4",
          "iconUrl": null,
          "level": 2,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000002",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        }
      ],
      "nestJSON": "[{\"id\":\"019ea7e7-0000-7000-8000-000000000001\",\"name\":\"Gốc\",\"slug\":\"slug-1\",\"iconUrl\":null,\"level\":0,\"position\":0,\"parentId\":null,\"isActive\":true,\"createdAt\":\"2026-06-08T15:43:43.445Z\",\"updatedAt\":\"2026-06-08T15:43:43.445Z\",\"children\":[]}]"
    },
    {
      "ten": "chi-co-chu-trinh",
      "ghiChu": "mọi node nằm trong chu trình: data là []",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "A",
          "slug": "slug-1",
          "iconUrl": null,
          "level": 0,
          "position": 0,
          "parentId": "019ea7e7-0000-7000-8000-000000000002",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        },
        {
          "id": "019ea7e7-0000-7000-8000-000000000002",
          "name": "B",
          "slug": "slug-2",
          "iconUrl": null,
          "level": 0,
          "position": 1,
          "parentId": "019ea7e7-0000-7000-8000-000000000001",
          "isActive": true,
          "createdAt": "2026-06-08T15:43:43.445Z",
          "updatedAt": "2026-06-08T15:43:43.445Z"
        }
      ],
      "nestJSON": "[]"
    },
    {
      "ten": "du-cot",
      "ghiChu": "iconUrl có giá trị, isActive false, mili giây có số 0 cuối, createdAt khác updatedAt",
      "rows": [
        {
          "id": "019ea7e7-0000-7000-8000-000000000001",
          "name": "Gia dụng & \"bếp\"",
          "slug": "slug-1",
          "iconUrl": "https://cdn.example/icons/gia-dung.png",
          "level": 0,
          "position": 0,
          "parentId": null,
          "isActive": false,
          "createdAt": "2026-06-08T15:43:43.510Z",
          "updatedAt": "2026-06-09T01:02:03.004Z"
        }
      ],
      "nestJSON": "[{\"id\":\"019ea7e7-0000-7000-8000-000000000001\",\"name\":\"Gia dụng & \\\"bếp\\\"\",\"slug\":\"slug-1\",\"iconUrl\":\"https://cdn.example/icons/gia-dung.png\",\"level\":0,\"position\":0,\"parentId\":null,\"isActive\":false,\"createdAt\":\"2026-06-08T15:43:43.510Z\",\"updatedAt\":\"2026-06-09T01:02:03.004Z\",\"children\":[]}]"
    }
  ]
}
````

#### Bước C — service, handler, DTO, module (TDD)

- [ ] **Step 1: Viết test đỏ**

`service_test.go` đọc testdata của probe và so **byte**: thứ tự key, `null`, định dạng thời gian. Mã hoá dùng `SetEscapeHTML(false)` như `JSON.stringify`. Envelope của `httpx` escape `<`, `>`, `&`, nhưng so có cấu trúc (differ, golden) thì hai dạng bằng nhau. Tạo `internal/catalog/category/service_test.go`:

````go
package category

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
)

// caProbe là một ca trong testdata/nest-gettree.json: các dòng query trả (đúng
// thứ tự) và JSON.stringify(roots) mà CategoryService.getTree() THẬT của NestJS
// cho ra — chụp bằng `node scripts/probe/p-category-tree.mjs --ghi`, không sửa
// tay.
type caProbe struct {
	Ten    string `json:"ten"`
	GhiChu string `json:"ghiChu"`
	Rows   []struct {
		ID        uuid.UUID  `json:"id"`
		Name      string     `json:"name"`
		Slug      string     `json:"slug"`
		IconURL   *string    `json:"iconUrl"`
		Level     int32      `json:"level"`
		Position  int32      `json:"position"`
		ParentID  *uuid.UUID `json:"parentId"`
		IsActive  bool       `json:"isActive"`
		CreatedAt time.Time  `json:"createdAt"`
		UpdatedAt time.Time  `json:"updatedAt"`
	} `json:"rows"`
	NestJSON string `json:"nestJSON"`
}

func docCaProbe(t *testing.T) []caProbe {
	t.Helper()
	raw, err := os.ReadFile("testdata/nest-gettree.json")
	if err != nil {
		t.Fatalf("đọc testdata (chạy node scripts/probe/p-category-tree.mjs --ghi): %v", err)
	}
	var doc struct {
		Ca []caProbe `json:"ca"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("testdata hỏng: %v", err)
	}
	if len(doc.Ca) == 0 {
		t.Fatal("testdata không có ca nào")
	}
	return doc.Ca
}

// dongSqlc đổi dòng của probe sang đúng kiểu sqlc sinh. pgx đọc timestamp
// (không múi giờ) ra time.Time location UTC — giống ở đây.
func (c caProbe) dongSqlc() []catalogdb.CatalogCategory {
	out := make([]catalogdb.CatalogCategory, 0, len(c.Rows))
	for _, r := range c.Rows {
		out = append(out, catalogdb.CatalogCategory{
			ID: r.ID, Name: r.Name, Slug: r.Slug, IconUrl: r.IconURL,
			Level: r.Level, Position: r.Position, ParentID: r.ParentID, IsActive: r.IsActive,
			CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
		})
	}
	return out
}

// storeGia thay catalogdb.Queries: trả đúng các dòng cho sẵn, hoặc lỗi.
type storeGia struct {
	rows []catalogdb.CatalogCategory
	err  error
}

func (s storeGia) ListCategoriesForTree(context.Context) ([]catalogdb.CatalogCategory, error) {
	return s.rows, s.err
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

// Mọi ca biên của spec §9.4 tầng unit (thứ tự anh em, cha không tồn tại, bảng
// rỗng, chu trình) — và thêm "con đứng trước cha", "đủ cột" — so BYTE với
// output của getTree() thật. Ca chu trình: spec §9.4 đoán Nest trả 500, probe
// cho thấy Nest trả 200 và chu trình biến mất (xem scripts/probe/
// p-category-tree.mjs); Go port nguyên thuật toán nên cho đúng như vậy.
func TestTree_KhopGetTreeNestJS(t *testing.T) {
	for _, ca := range docCaProbe(t) {
		t.Run(ca.Ten, func(t *testing.T) {
			nodes, err := newService(storeGia{rows: ca.dongSqlc()}).Tree(context.Background())
			if err != nil {
				t.Fatalf("Tree: %v", err)
			}
			if got := jsonNest(t, nodes); got != ca.NestJSON {
				t.Errorf("%s\n  Go   = %s\n  Nest = %s", ca.GhiChu, got, ca.NestJSON)
			}
		})
	}
}

// Bảng rỗng: sqlc trả slice nil (không có dòng nào thì không append), vẫn
// phải ra [] chứ không phải null.
func TestTree_BangRong_SliceRongKhongNil(t *testing.T) {
	nodes, err := newService(storeGia{rows: nil}).Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if nodes == nil || len(nodes) != 0 {
		t.Fatalf("Tree() = %#v, muốn slice rỗng khác nil", nodes)
	}
	if got := jsonNest(t, nodes); got != "[]" {
		t.Errorf("JSON = %s, muốn []", got)
	}
}

// Lỗi DB đi thẳng lên (bọc %w) để handler trả 500 như Prisma ném lỗi thô.
func TestTree_LoiStoreDiLen(t *testing.T) {
	goc := errors.New("pg sập")
	_, err := newService(storeGia{err: goc}).Tree(context.Background())
	if !errors.Is(err, goc) {
		t.Fatalf("err = %v, muốn bọc lỗi gốc", err)
	}
}

// Con trỏ giữ ngữ nghĩa tham chiếu như JS: node đã gắn vào cha vẫn nhận thêm
// con ở các vòng sau (cháu đứng SAU con trong thứ tự hàng).
func TestTree_NodeDaGanVanNhanThemCon(t *testing.T) {
	id := func(n byte) uuid.UUID { return uuid.UUID{15: n} }
	p := func(u uuid.UUID) *uuid.UUID { return &u }
	rows := []catalogdb.CatalogCategory{
		{ID: id(1), Name: "gốc"},
		{ID: id(2), Name: "con", ParentID: p(id(1))},
		{ID: id(3), Name: "cháu", ParentID: p(id(2))},
	}
	nodes, err := newService(storeGia{rows: rows}).Tree(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || len(nodes[0].Children) != 1 || len(nodes[0].Children[0].Children) != 1 ||
		nodes[0].Children[0].Children[0].Name != "cháu" {
		t.Fatalf("cây = %s, muốn gốc → con → cháu", jsonNest(t, nodes))
	}
}
````

Tạo `internal/catalog/category/handler_test.go`:

````go
package category

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

type treeGia struct {
	nodes []*Node
	err   error
}

func (s treeGia) Tree(context.Context) ([]*Node, error) { return s.nodes, s.err }

func goiTree(svc treeService) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	newHandler(svc).tree(rec, httptest.NewRequest(http.MethodGet, "/api/v1/categories/tree", nil))
	return rec
}

// Envelope thành công: msg của @ResponseMessage (category.controller.ts:22),
// data là mảng node đúng thứ tự key của model Prisma.
func TestHandlerTree_200Envelope(t *testing.T) {
	icon := "https://cdn.example/a.png"
	cha := uuid.MustParse("019ea7e7-0000-7000-8000-000000000009")
	n := &Node{
		ID: uuid.MustParse("019ea7e7-0000-7000-8000-000000000001"), Name: "Điện tử", Slug: "dien-tu",
		IconURL: &icon, Level: 1, Position: 2, ParentID: &cha, IsActive: true,
		CreatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 43, 510_000_000, time.UTC)),
		UpdatedAt: httpx.NewTime(time.Date(2026, 6, 8, 15, 43, 43, 0, time.UTC)),
		Children:  []*Node{},
	}
	rec := goiTree(treeGia{nodes: []*Node{n}})

	want := `{"success":true,"data":[{"id":"019ea7e7-0000-7000-8000-000000000001","name":"Điện tử","slug":"dien-tu",` +
		`"iconUrl":"https://cdn.example/a.png","level":1,"position":2,"parentId":"019ea7e7-0000-7000-8000-000000000009",` +
		`"isActive":true,"createdAt":"2026-06-08T15:43:43.510Z","updatedAt":"2026-06-08T15:43:43.000Z","children":[]}],` +
		`"msg":"Lấy cây category thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
}

// Bảng rỗng ⇒ data: [] (spec §9.4).
func TestHandlerTree_BangRong(t *testing.T) {
	rec := goiTree(treeGia{nodes: []*Node{}})
	want := `{"success":true,"data":[],"msg":"Lấy cây category thành công"}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 200 %s", rec.Code, rec.Body.String(), want)
	}
}

// Lỗi DB ⇒ 500 như Prisma ném lỗi thô qua HttpExceptionFilter.
func TestHandlerTree_LoiService500(t *testing.T) {
	rec := goiTree(treeGia{err: errors.New("pg sập")})
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
}

// Lưới an toàn (spec §9.4 "không tràn stack"): thuật toán 2 lượt không bao giờ
// đưa chu trình tới encoder (TestTree_KhopGetTreeNestJS). Nếu một thay đổi sau
// này làm được điều đó, encoding/json phát hiện chu trình con trỏ sau 1000 mức
// và writeJSON trả 500 cùng envelope — test khoá rằng Go KHÔNG tràn stack.
func TestHandlerTree_ChuTrinhToiEncoder_500KhongTranStack(t *testing.T) {
	a := &Node{Name: "A", Children: []*Node{}}
	b := &Node{Name: "B", Children: []*Node{a}}
	a.Children = append(a.Children, b)
	rec := goiTree(treeGia{nodes: []*Node{a}})
	want := `{"success":false,"data":null,"msg":"Internal server error"}`
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != want {
		t.Errorf("= %d %s\nmuốn 500 %s", rec.Code, rec.Body.String(), want)
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./internal/catalog/category/`
Expected: FAIL (build), bắt đầu bằng:

````
# github.com/ddevtk/flash-sale-golang/internal/catalog/category [github.com/ddevtk/flash-sale-golang/internal/catalog/category.test]
internal/catalog/category/handler_test.go:17:11: undefined: Node
internal/catalog/category/handler_test.go:21:44: undefined: Node
internal/catalog/category/handler_test.go:23:18: undefined: treeService
internal/catalog/category/handler_test.go:25:2: undefined: newHandler
````

- [ ] **Step 3: Cài đặt**

Tạo `internal/catalog/category/dto.go`:

````go
// internal/catalog/category/dto.go
package category

import (
	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Node là một category trong cây của GET /api/v1/categories/tree (spec SP1
// §9.1): 10 field theo ĐÚNG thứ tự model Prisma (prisma/models/catalog/
// category.prisma) — `{ ...row, children: [] }` của category.service.ts giữ
// thứ tự đó — rồi children.
//
//   - IconURL, ParentID: KHÔNG omitempty — Prisma trả null, key vẫn có mặt.
//   - CreatedAt, UpdatedAt: httpx.Time (spec gốc §5.2 ①) — TIMESTAMP(3) hiểu
//     là UTC, in "YYYY-MM-DDTHH:mm:ss.SSSZ" như Date.toISOString().
//   - Children: luôn khởi tạo []*Node{} nên lá ra [] chứ không phải null.
//     Con trỏ giữ ngữ nghĩa tham chiếu của JS: node đã gắn vào cha vẫn nhận
//     thêm con ở các vòng sau.
type Node struct {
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
	Children  []*Node    `json:"children"`
}
````

Tạo `internal/catalog/category/service.go`:

````go
// internal/catalog/category/service.go
package category

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// store là phần của catalogdb.Queries mà service dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng store giả không cần Postgres.
type store interface {
	ListCategoriesForTree(ctx context.Context) ([]catalogdb.CatalogCategory, error)
}

type service struct{ q store }

func newService(q store) *service { return &service{q: q} }

// Tree port nguyên CategoryService.getTree() (category.service.ts:69-91).
// Lỗi query đi thẳng lên (Prisma ném lỗi thô ⇒ 500).
func (s *service) Tree(ctx context.Context) ([]*Node, error) {
	rows, err := s.q.ListCategoriesForTree(ctx)
	if err != nil {
		return nil, fmt.Errorf("liệt kê category cho cây: %w", err)
	}
	return dungCay(rows), nil
}

// dungCay: đúng thuật toán 2 lượt của Nest.
//   - Lượt 1: map id → node (children rỗng) cho MỌI dòng.
//   - Lượt 2: duyệt THEO THỨ TỰ HÀNG; có parentId và cha tồn tại thì gắn vào
//     children của cha, còn lại (kể cả cha không tồn tại) thành root.
//
// Hệ quả đã kiểm bằng probe (scripts/probe/p-category-tree.mjs): node trong
// chu trình cha–con luôn có cha nên không bao giờ thành root, và từ root không
// đi tới được chu trình — chu trình cùng nhánh treo dưới nó biến mất khỏi
// kết quả, không lỗi. Không đệ quy, nên dữ liệu hỏng cũng không làm tràn stack.
func dungCay(rows []catalogdb.CatalogCategory) []*Node {
	theoID := make(map[uuid.UUID]*Node, len(rows))
	for _, r := range rows {
		theoID[r.ID] = &Node{
			ID: r.ID, Name: r.Name, Slug: r.Slug, IconURL: r.IconUrl,
			Level: r.Level, Position: r.Position, ParentID: r.ParentID, IsActive: r.IsActive,
			CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
			Children: []*Node{},
		}
	}
	roots := []*Node{}
	for _, r := range rows {
		n := theoID[r.ID]
		if r.ParentID != nil {
			if cha, co := theoID[*r.ParentID]; co {
				cha.Children = append(cha.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	return roots
}
````

Tạo `internal/catalog/category/handler.go`:

````go
// internal/catalog/category/handler.go
//
// Chỉ làm việc HTTP (ADR-004 §5 luật 5): không chạm DB, không import pgx hay
// catalogdb — test/arch (L5-handler, L5-kieu) ép điều đó.
package category

import (
	"context"
	"net/http"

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

// tree: GET /api/v1/categories/tree. Route không có DTO query nên query lạ bị
// bỏ qua; @Public() nên Authorization bị bỏ qua hoàn toàn (spec §9.1).
func (h *handler) tree(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.svc.Tree(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteOK(w, nodes, msgTree)
}
````

Tạo `internal/catalog/category/module.go`:

````go
// internal/catalog/category/module.go
package category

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
// Mỗi route bọc đúng một guard (spec §7.4): tree là @Public() bên Nest ⇒
// Public() (chỉ RateLimit theo IP).
func (m *Module) Mount(r chi.Router) {
	r.With(m.guards.Public()).Get("/categories/tree", m.h.tree)
}
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./internal/catalog/category/ -count=1 -v`
Expected (các dòng `---`/`ok`):

````
--- PASS: TestHandlerTree_200Envelope (0.00s)
--- PASS: TestHandlerTree_BangRong (0.00s)
--- PASS: TestHandlerTree_LoiService500 (0.00s)
--- PASS: TestHandlerTree_ChuTrinhToiEncoder_500KhongTranStack (0.01s)
--- PASS: TestTree_KhopGetTreeNestJS (0.00s)
--- PASS: TestTree_BangRong_SliceRongKhongNil (0.00s)
--- PASS: TestTree_LoiStoreDiLen (0.00s)
--- PASS: TestTree_NodeDaGanVanNhanThemCon (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	0.016s
````

`TestTree_KhopGetTreeNestJS` có 9 subtest, mỗi ca của testdata một subtest. Kiểm test có răng (khôi phục ngay sau đó):
- Xoá dòng `Children: []*Node{},` trong `dungCay`: 7/9 subtest FAIL (`thu-tu-hang`, `con-dung-truoc-cha`, `cha-khong-ton-tai`, `chu-trinh-hai-nut`, `tu-lam-cha`, `chu-trinh-co-nhanh`, `du-cot`).
- Đổi nhánh cuối thành `if r.ParentID == nil { roots = append(roots, n) }`, tức bỏ node có cha không tồn tại: đúng `TestTree_KhopGetTreeNestJS/cha-khong-ton-tai` FAIL.

#### Bước D — store trên Postgres thật

- [ ] **Step 1: Viết integration test**

Test này xanh ngay khi viết, vì query và service đã có. Nó khoá tầng DB: code sinh, codec của `pg.New`, collation của chính PG, và ánh xạ đủ 10 cột. Tạo `internal/catalog/category/store_integration_test.go`:

````go
package category

// Integration test trên Postgres THẬT (không mock): database trắng riêng của
// test (test/testdb), dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của
// production (CacheDescribe, codec uuid/decimal, enum). `make test-int` phủ
// ./internal/... nên test này chạy cùng test/integration; skip khi -short.

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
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

// Bảng rỗng trên DB thật: sqlc trả slice nil, cây vẫn là [] (spec §9.4).
func TestStore_BangRong_CayRong(t *testing.T) {
	pool := poolTrang(t)
	nodes, err := newService(catalogdb.New(pool)).Tree(context.Background())
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if got := jsonNest(t, nodes); got != "[]" {
		t.Errorf("cây = %s, muốn []", got)
	}
}

// Tên tiếng Việt cùng level/position (spec §9.4): thứ tự anh em do PG quyết
// định theo collation của database — Go KHÔNG tự sort. Kỳ vọng lấy từ chính
// PG (ORDER BY trên một mảng tên, độc lập với bảng và với query sqlc), vì
// collation khác nhau giữa môi trường: Postgres dev là Alpine/musl (en_US.utf8
// ở đó xếp theo byte), CI là Debian/glibc (en_US.utf8 thật: "an toàn" đứng
// trước "Zalo"). Kèm kiểm đọc/ghi đủ 10 cột: NULL, false, mili giây.
func TestStore_TenTiengViet_ThuTuTheoCollationPG(t *testing.T) {
	pool := poolTrang(t)
	ctx := context.Background()

	goc := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.categories
		(id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at)
		VALUES ($1, 'Gốc', 'goc', 'https://cdn.example/goc.png', 0, 0, NULL, false,
		        '2026-06-08 15:43:43.51', '2026-06-09 01:02:03.004')`, goc); err != nil {
		t.Fatalf("chèn gốc: %v", err)
	}
	ten := []string{"Đồ chơi", "Áo khoác", "Bếp", "an toàn", "Zalo", "Ổ cứng", "Ô tô", "Dép", "Điện thoại"}
	for i, n := range ten {
		// Cùng level 1, position 0: chỉ name quyết định thứ tự.
		if _, err := pool.Exec(ctx, `INSERT INTO catalog.categories
			(id, name, slug, level, "position", parent_id, updated_at)
			VALUES ($1, $2, $3, 1, 0, $4, '2026-06-08 15:43:43.445')`,
			uuid.New(), n, "con-"+string(rune('a'+i)), goc); err != nil {
			t.Fatalf("chèn %q: %v", n, err)
		}
	}

	var muon []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(n ORDER BY n) FROM unnest($1::text[]) AS n`, ten).Scan(&muon); err != nil {
		t.Fatalf("hỏi thứ tự của PG: %v", err)
	}
	var collate string
	if err := pool.QueryRow(ctx, `SELECT datcollate FROM pg_database WHERE datname = current_database()`).Scan(&collate); err != nil {
		t.Fatal(err)
	}
	theoByte := slices.Clone(ten)
	slices.Sort(theoByte)
	t.Logf("datcollate=%s; thứ tự PG %s thứ tự byte của Go: %q", collate,
		map[bool]string{true: "TRÙNG", false: "KHÁC"}[slices.Equal(muon, theoByte)], muon)

	nodes, err := newService(catalogdb.New(pool)).Tree(ctx)
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("có %d root, muốn 1: %s", len(nodes), jsonNest(t, nodes))
	}
	var got []string
	for _, c := range nodes[0].Children {
		got = append(got, c.Name)
		if c.IconURL != nil || c.ParentID == nil || *c.ParentID != goc || !c.IsActive {
			t.Errorf("con %q: iconUrl=%v parentId=%v isActive=%v, muốn nil, %s, true", c.Name, c.IconURL, c.ParentID, c.IsActive, goc)
		}
	}
	if !slices.Equal(got, muon) {
		t.Errorf("thứ tự anh em:\n  Go = %q\n  PG = %q", got, muon)
	}

	g := nodes[0]
	b := jsonNest(t, &Node{ID: g.ID, Name: g.Name, Slug: g.Slug, IconURL: g.IconURL, Level: g.Level,
		Position: g.Position, ParentID: g.ParentID, IsActive: g.IsActive, CreatedAt: g.CreatedAt,
		UpdatedAt: g.UpdatedAt, Children: []*Node{}})
	want := `{"id":"` + goc.String() + `","name":"Gốc","slug":"goc","iconUrl":"https://cdn.example/goc.png",` +
		`"level":0,"position":0,"parentId":null,"isActive":false,"createdAt":"2026-06-08T15:43:43.510Z",` +
		`"updatedAt":"2026-06-09T01:02:03.004Z","children":[]}`
	if b != want {
		t.Errorf("node gốc:\n  Go   = %s\n  muốn = %s", b, want)
	}
}
````

- [ ] **Step 2: Chạy test**

Run: `set -a && . ./.env && set +a && go test ./internal/catalog/category/ -run TestStore -count=1 -v`
Expected (trên Postgres dev Alpine/musl; CI glibc in `KHÁC` và một thứ tự khác, test vẫn xanh):

````
=== RUN   TestStore_BangRong_CayRong
--- PASS: TestStore_BangRong_CayRong (0.76s)
=== RUN   TestStore_TenTiengViet_ThuTuTheoCollationPG
    store_integration_test.go:84: datcollate=en_US.utf8; thứ tự PG TRÙNG thứ tự byte của Go: ["Bếp" "Dép" "Zalo" "an toàn" "Áo khoác" "Ô tô" "Điện thoại" "Đồ chơi" "Ổ cứng"]
--- PASS: TestStore_TenTiengViet_ThuTuTheoCollationPG (0.76s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/internal/catalog/category	1.531s
````

#### Bước E — router: route tree ở mode shadow, health/metrics qua RateLimit

- [ ] **Step 1: Viết test đỏ**

Trong `cmd/api/router_test.go`, bốn khối lần lượt là:
1. import `mirror`;
2. `publicRoutes` thêm tree, kèm bằng chứng `category.controller.ts:19-25`;
3. `testDeps` mang ngưỡng mặc định 100/60000. Thiếu dòng này thì sau Bước E, `TestRouter_HealthReadyKhopGoldenProbe_KhongCanHaTang/mọi_phụ_thuộc_sập` (Task 14) trả `429 … sau 0 giây`: Limiter gặp Redis chết thì fail-open với ZCARD = 0, và `0 >= 0` là 429;
4. test `TestMirror_HangSoProxyTrungApi`, đặt trước `assertViolations`.

Trong `cmd/api/router_test.go`, thay:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
````

bằng:

````go
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	"github.com/ddevtk/flash-sale-golang/internal/platform/obs"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
````

Trong `cmd/api/router_test.go`, thay:

````go
	"GET /api/v1/health":       "health/health.controller.ts:81 @Public() legacy()",
	"GET /api/v1/metrics":      "observability/metrics.controller.ts:22 @Public() — Prometheus scraper không có JWT",
}

````

bằng:

````go
	"GET /api/v1/health":       "health/health.controller.ts:81 @Public() legacy()",
	"GET /api/v1/metrics":      "observability/metrics.controller.ts:22 @Public() — Prometheus scraper không có JWT",

	"GET /api/v1/categories/tree": "modules/category/category.controller.ts:19-25 @Get('tree') @Public() getTree()",
}

````

Trong `cmd/api/router_test.go`, thay:

````go
// Hợp lệ vì Mount chỉ đăng ký route (không chạm dependency), và handler chỉ
// chạm dependency khi được gọi — test không gọi handler của route public.
func testDeps() routerDeps {
	return routerDeps{
		Cfg:       &config.Config{Env: "test", FrontendURL: "http://localhost:3000"},
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Drain:     lifecycle.NewDrainTracker(),
````

bằng:

````go
// Hợp lệ vì Mount chỉ đăng ký route (không chạm dependency), và handler chỉ
// chạm dependency khi được gọi — test không gọi handler của route public.
//
// RateLimitMax/RateLimitWindowMS = mặc định của config.Load (100, 60000):
// health và /metrics đi qua Limiter, nên test nào gắn Redis THẬT hay Redis
// chết (fail-open, ZCARD = 0) vào deps này phải thấy ngưỡng thật — với 0,
// "0 >= 0" là 429 cho mọi request.
func testDeps() routerDeps {
	return routerDeps{
		Cfg: &config.Config{Env: "test", FrontendURL: "http://localhost:3000",
			RateLimitMax: 100, RateLimitWindowMS: 60000},
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Drain:     lifecycle.NewDrainTracker(),
````

Trong `cmd/api/router_test.go`, thay:

````go
}

// assertViolations: got phải có đúng len(want) phần tử, phần tử i chứa
// want[i]. So chuỗi con để thông điệp giải thích có thể đổi mà không gãy test.
````

bằng:

````go
}

// Proxy không import internal/platform/mirror (luật 9: proxy không kéo gì của
// api vào), nên tên header và độ dài tối thiểu của bí mật được khai HAI nơi.
// cmd/api là nơi duy nhất import được cả hai (mirrorDuocImport ở
// test/arch/policy_test.go) — khoá chúng bằng nhau ở đây. Lệch tên header là
// Go không bao giờ nhận ra bản mirror: mọi request mirror ZADD như thật.
func TestMirror_HangSoProxyTrungApi(t *testing.T) {
	if proxy.MirrorHeader != mirror.Header {
		t.Errorf("proxy.MirrorHeader = %q, mirror.Header = %q", proxy.MirrorHeader, mirror.Header)
	}
	if proxy.MinMirrorSecretLen != config.MinShadowMirrorSecretLen {
		t.Errorf("proxy.MinMirrorSecretLen = %d, config.MinShadowMirrorSecretLen = %d",
			proxy.MinMirrorSecretLen, config.MinShadowMirrorSecretLen)
	}
}

// assertViolations: got phải có đúng len(want) phần tử, phần tử i chứa
// want[i]. So chuỗi con để thông điệp giải thích có thể đổi mà không gãy test.
````

`routes.yaml`, gồm header và rule mới:

Trong `routes.yaml`, thay:

````yaml
# routes.yaml — trạng thái khởi đầu của SP0: mọi thứ về NestJS.
# SP1 bắt đầu đổi từng route sang shadow rồi go, xếp rule cụ thể TRƯỚC
# wildcard "*" (rule cuối cùng — LoadRoutes/Reload từ chối nạp nếu "*"
````

bằng:

````yaml
# routes.yaml — bảng route của shadowproxy. SP0 để mọi thứ về NestJS;
# SP1 bắt đầu đổi từng route sang shadow rồi go, xếp rule cụ thể TRƯỚC
# wildcard "*" (rule cuối cùng — LoadRoutes/Reload từ chối nạp nếu "*"
````

Trong `routes.yaml`, thay:

````yaml
# và ghi log lỗi — routing đang hoạt động không bao giờ bị gián đoạn bởi
# một lần sửa file hỏng.
- match: "*"
  mode: nest
````

bằng:

````yaml
# và ghi log lỗi — routing đang hoạt động không bao giờ bị gián đoạn bởi
# một lần sửa file hỏng.
#
# Allowlist TỪNG route (spec SP1 §1.2): cấm "*" ở mode shadow/go. HEAD tự đi
# theo rule GET (P5).
- match: "GET /api/v1/categories/tree"
  mode: shadow
- match: "*"
  mode: nest
````

Tạo `cmd/api/ratelimit_integration_test.go`:

````go
// cmd/api/ratelimit_integration_test.go
//
// Rate limit trên router THẬT (buildRouter) với Redis THẬT — cùng instance,
// cùng DB index với NestJS (không mock). Skip khi -short, Fatal khi thiếu env.
//
// Mỗi test dùng một IP ngẫu nhiên 10.x.y.z làm subject (qua RemoteAddr, không
// có XFF ⇒ httpx.ClientIP lấy host của RemoteAddr), nên key rate_limit:* của
// test không đụng key của NestJS thật hay của test chạy song song; t.Cleanup
// xoá key.
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
	"github.com/ddevtk/flash-sale-golang/internal/platform/ratelimit"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// depsRedisThat: testDeps() với config thật (RATE_LIMIT_*, SHADOW_MIRROR_SECRET
// từ env) và Redis thật. Pool/MQ/ES vẫn nil: các test ở đây không gọi tới
// handler cần chúng.
func depsRedisThat(t *testing.T) (routerDeps, *goredis.Client) {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("REDIS_HOST") == "" {
		t.Fatal("REDIS_HOST chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	rdb := appredis.New(cfg)
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("nối Redis: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	d := testDeps()
	d.Cfg, d.Redis = cfg, rdb
	return d, rdb
}

// ipRieng trả một IP 10.x.y.z ngẫu nhiên và xoá mọi key rate limit của nó
// cho các path cho trước khi test xong.
func ipRieng(t *testing.T, rdb *goredis.Client, paths ...string) string {
	t.Helper()
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	ip := fmt.Sprintf("10.%d.%d.%d", b[0], b[1], b[2])
	t.Cleanup(func() {
		for _, p := range paths {
			_ = rdb.Del(context.Background(), appredis.Keys.RateLimit(ip, p)).Err()
		}
	})
	return ip
}

func goiTuIP(h http.Handler, path, ip string, hdr http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = ip + ":40000"
	for k, vs := range hdr {
		req.Header[k] = vs
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// RULING (báo cáo Track B ý 2): NestJS gắn RateLimitGuard làm APP_GUARD
// (app.module.ts:133-134); @Public() chỉ khiến JwtAuthGuard bỏ qua, KHÔNG miễn
// RateLimit — nên /health/* và /metrics cũng ZADD theo IP. buildMux bọc chúng
// bằng guard.Public(). Readiness đã lật để /health/ready và /health trả 503
// ngay, không chạm Pool/Redis/MQ/ES (Limiter vẫn chạy TRƯỚC handler).
func TestRouter_HealthVaMetrics_CoRateLimit(t *testing.T) {
	d, rdb := depsRedisThat(t)
	d.Readiness.MarkNotReady()
	h := buildRouter(d)
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/v1/health/live", http.StatusOK},
		{"/api/v1/health/ready", http.StatusServiceUnavailable},
		{"/api/v1/health", http.StatusServiceUnavailable},
		{"/api/v1/metrics", http.StatusOK},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ip := ipRieng(t, rdb, tc.path)
			rec := goiTuIP(h, tc.path, ip, nil)
			if rec.Code != tc.status {
				t.Fatalf("GET %s = %d, muốn %d: %s", tc.path, rec.Code, tc.status, rec.Body.String())
			}
			key := appredis.Keys.RateLimit(ip, tc.path)
			n, err := rdb.ZCard(context.Background(), key).Result()
			if err != nil || n != 1 {
				t.Errorf("ZCARD %s = (%d, %v), muốn 1 — route chưa bọc guard.Public()?", key, n, err)
			}
		})
	}
}

// Cây category bọc Public() (spec §9.4 "quá ngưỡng"): điền sẵn ZSET đủ
// RATE_LIMIT_MAX dòng trong cửa sổ ⇒ 429 đúng message, trước khi tới handler
// (Pool nil không bị chạm).
func TestRouter_CayCategory_QuaNguong429(t *testing.T) {
	d, rdb := depsRedisThat(t)
	const p = "/api/v1/categories/tree"
	ip := ipRieng(t, rdb, p)
	key := appredis.Keys.RateLimit(ip, p)

	now := clock.NowUTC().UnixMilli()
	zs := make([]goredis.Z, d.Cfg.RateLimitMax)
	for i := range zs {
		zs[i] = goredis.Z{Score: float64(now), Member: fmt.Sprintf("%d-dien-san-%d", now, i)}
	}
	if err := rdb.ZAdd(context.Background(), key, zs...).Err(); err != nil {
		t.Fatalf("điền sẵn ZSET: %v", err)
	}

	rec := goiTuIP(buildRouter(d), p, ip, nil)
	window := time.Duration(d.Cfg.RateLimitWindowMS) * time.Millisecond
	want := `{"success":false,"data":null,"msg":"` + ratelimit.Message(window) + `"}`
	if rec.Code != http.StatusTooManyRequests || rec.Body.String() != want {
		t.Errorf("GET %s = %d %s\nmuốn 429 %s", p, rec.Code, rec.Body.String(), want)
	}
}

// Request mang đúng dấu mirror (spec §4.4): router thật — mirror.Middleware
// trong middleware.Base với cfg.ShadowMirrorSecret, rồi Limiter — không tạo
// key nào. Đối chứng: cùng request không dấu thì có key.
func TestRouter_BanMirror_KhongTaoKeyRateLimit(t *testing.T) {
	d, rdb := depsRedisThat(t)
	h := buildRouter(d)
	const p = "/api/v1/health/live"
	ip := ipRieng(t, rdb, p)
	key := appredis.Keys.RateLimit(ip, p)
	ctx := context.Background()

	rec := goiTuIP(h, p, ip, http.Header{mirror.Header: {d.Cfg.ShadowMirrorSecret}})
	if rec.Code != http.StatusOK {
		t.Fatalf("mirror: GET %s = %d", p, rec.Code)
	}
	if n, err := rdb.Exists(ctx, key).Result(); err != nil || n != 0 {
		t.Fatalf("mirror: EXISTS %s = (%d, %v), muốn 0", key, n, err)
	}

	if rec := goiTuIP(h, p, ip, nil); rec.Code != http.StatusOK {
		t.Fatalf("thường: GET %s = %d", p, rec.Code)
	}
	if n, err := rdb.Exists(ctx, key).Result(); err != nil || n != 1 {
		t.Errorf("thường: EXISTS %s = (%d, %v), muốn 1", key, n, err)
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./cmd/api/ -short -count=1`
Expected (bỏ các dòng log `redis: … connection refused` của `TestGuards_DungTuConfigVaRedisCuaDeps`, có sẵn từ Task 5):

````
--- FAIL: TestRouter_WalkThayMoiRuleShadowGo (0.00s)
    router_test.go:267: ../../routes.yaml: 1 rule shadow/go được đối chiếu với 4 route chi
    router_test.go:270: rule "GET /api/v1/categories/tree" mode shadow: router Go KHÔNG có route GET /api/v1/categories/tree — shadowproxy sẽ đẩy traffic sang Go và nhận 404
--- FAIL: TestRouter_RouteKhongPublicTra401 (0.00s)
    router_test.go:364: 4 route chi, 4 public, 0 route không public được gọi không token
    router_test.go:372: publicRoutes có "GET /api/v1/categories/tree" nhưng router không có route này — xoá mục thừa
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.022s
FAIL
````

Run: `set -a && . ./.env && set +a && go test ./cmd/api/ -run 'TestRouter_HealthVaMetrics|TestRouter_CayCategory|TestRouter_BanMirror|TestMirror' -count=1`
Expected (IP ngẫu nhiên mỗi lần chạy):

````
--- FAIL: TestRouter_HealthVaMetrics_CoRateLimit (0.01s)
    --- FAIL: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/health/live (0.00s)
        ratelimit_integration_test.go:111: ZCARD rate_limit:10.63.218.117:/api/v1/health/live = (0, <nil>), muốn 1 — route chưa bọc guard.Public()?
    --- FAIL: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/health/ready (0.00s)
        ratelimit_integration_test.go:111: ZCARD rate_limit:10.134.111.99:/api/v1/health/ready = (0, <nil>), muốn 1 — route chưa bọc guard.Public()?
    --- FAIL: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/health (0.00s)
        ratelimit_integration_test.go:111: ZCARD rate_limit:10.117.71.53:/api/v1/health = (0, <nil>), muốn 1 — route chưa bọc guard.Public()?
    --- FAIL: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/metrics (0.00s)
        ratelimit_integration_test.go:111: ZCARD rate_limit:10.30.1.109:/api/v1/metrics = (0, <nil>), muốn 1 — route chưa bọc guard.Public()?
--- FAIL: TestRouter_CayCategory_QuaNguong429 (0.00s)
    ratelimit_integration_test.go:139: GET /api/v1/categories/tree = 404 {"success":false,"data":null,"msg":"Cannot GET /api/v1/categories/tree"}
        muốn 429 {"success":false,"data":null,"msg":"Quá nhiều request. Vui lòng thử lại sau 60 giây."}
--- FAIL: TestRouter_BanMirror_KhongTaoKeyRateLimit (0.00s)
    ratelimit_integration_test.go:166: thường: EXISTS rate_limit:10.127.85.85:/api/v1/health/live = (0, <nil>), muốn 1
FAIL
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api	0.023s
FAIL
````

`TestMirror_HangSoProxyTrungApi` xanh ngay: hai hằng đã bằng nhau từ Task 2/7. Test này là khoá hồi quy.

- [ ] **Step 3: Cài đặt**

Tạo `cmd/api/wire_catalog.go`:

````go
// cmd/api/wire_catalog.go
//
// Wiring của context catalog (ADR-004 §5: "cmd/api/wire_<ctx>.go"). cmd/api
// không import được internal/catalog/internal/catalogdb (luật internal/ của
// compiler), nên chỉ truyền pool; module tự dựng Queries (spec SP1 §9.2).
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/category"
	"github.com/ddevtk/flash-sale-golang/internal/platform/guard"
)

// mountCatalog gắn các module của catalog vào r (đã ở dưới /api/v1). g là bộ
// guard dùng chung do buildMux dựng một lần (guards(d)).
func mountCatalog(r chi.Router, d routerDeps, g guard.Set) {
	category.New(category.Deps{DB: d.Pool, Guards: g}).Mount(r)
}
````

`buildMux` dựng bộ guard một lần. Health và `/metrics` đi qua `r.With(g.Public())`: `chi.Walk` vẫn in đúng pattern cũ, nên `publicRoutes` không đổi.

Trong `cmd/api/wire.go`, thay:

````go
	r.MethodNotAllowed(notFoundEnvelope)

	r.Route("/api/v1", func(r chi.Router) {
		// Mọi module mount bằng ĐƯỜNG DẪN ĐẦY ĐỦ (ADR-004 §3 ý 4), kể cả
		// health từ khi P5 (StripSlashes ở trên) xong.
		health.New(health.Deps{
			Pool: d.Pool, Redis: d.Redis, MQ: d.MQ, ES: d.ES, Readiness: d.Readiness,
		}).Mount(r)
		r.Method(http.MethodGet, "/metrics", d.Obs.Handler())
		// SP1+ mount thêm module domain ở đây, qua wire_<ctx>.go.
	})
	return r
````

bằng:

````go
	r.MethodNotAllowed(notFoundEnvelope)

	g := guards(d)
	r.Route("/api/v1", func(r chi.Router) {
		// Mọi module mount bằng ĐƯỜNG DẪN ĐẦY ĐỦ (ADR-004 §3 ý 4), kể cả
		// health từ khi P5 (StripSlashes ở trên) xong.
		//
		// health và /metrics cũng qua RateLimit: NestJS gắn RateLimitGuard
		// làm APP_GUARD (app.module.ts:133-134), @Public() chỉ khiến
		// JwtAuthGuard bỏ qua chứ không miễn RateLimit — nên hai route này
		// ZADD theo IP như mọi route public khác.
		pub := r.With(g.Public())
		health.New(health.Deps{
			Pool: d.Pool, Redis: d.Redis, MQ: d.MQ, ES: d.ES, Readiness: d.Readiness,
		}).Mount(pub)
		pub.Method(http.MethodGet, "/metrics", d.Obs.Handler())

		// Module domain: mỗi context một wire_<ctx>.go, nhận chung bộ guard.
		mountCatalog(r, d, g)
	})
	return r
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./cmd/api/ -short -count=1`
Expected: `ok  	github.com/ddevtk/flash-sale-golang/cmd/api	1.722s`. Khoảng 1,7 giây là do ca "mọi phụ thuộc sập" giờ qua Limiter với Redis chết (go-redis thử lại).

Run: `set -a && . ./.env && set +a && go test ./cmd/api/ -run 'TestRouter_HealthVaMetrics|TestRouter_CayCategory|TestRouter_BanMirror|TestMirror' -count=1 -v`
Expected:

````
--- PASS: TestRouter_HealthVaMetrics_CoRateLimit (0.01s)
    --- PASS: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/health/live (0.00s)
    --- PASS: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/health/ready (0.00s)
    --- PASS: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/health (0.00s)
    --- PASS: TestRouter_HealthVaMetrics_CoRateLimit//api/v1/metrics (0.00s)
--- PASS: TestRouter_CayCategory_QuaNguong429 (0.01s)
--- PASS: TestRouter_BanMirror_KhongTaoKeyRateLimit (0.00s)
--- PASS: TestMirror_HangSoProxyTrungApi (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.030s
````

- [ ] **Step 5: Luật `test/arch` mới vẫn xanh trên module thật**

Run: `go test ./test/arch/ -short -count=1 -v -run 'TestKienTruc_RepoThat|TestOwnership_GoiMethodSinhDungModule'`
Expected:

````
    ownership_test.go:1264: đã kiểm 2 method sinh, 2 lời gọi
--- PASS: TestOwnership_GoiMethodSinhDungModule (0.02s)
--- PASS: TestKienTruc_RepoThat (0.69s)
ok  	github.com/ddevtk/flash-sale-golang/test/arch	0.713s
````

Hai phần tử là `HealthPing` (health) và `ListCategoriesForTree` (gọi trong `service.go`). Để kiểm luật có răng, thêm tạm vào cuối `handler.go` dòng `func (h *handler) xau(d Deps) { _ = d.DB.Ping }`. Test đỏ với:
`[L5-kieu] internal/catalog/category/handler.go: dòng 37: d.DB dùng github.com/jackc/pgx/v5/pgxpool — handler không chạm DB, kể cả qua field/biến khai ở file khác; …`.
Thêm import `internal/platform/mirror` vào `module.go` cũng đỏ (luật mirror). Xoá cả hai sau khi kiểm.

#### Bước cuối — cổng + commit

- [ ] **Step 6: Cổng + commit**

`make test-int` chưa phủ `./cmd/...` (Task 17 thêm), nên chạy riêng integration test của `cmd/api`:

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int && go test ./cmd/api/ -count=1
git add test/testdb/testdb.go test/integration/schema_snapshot_test.go scripts/schema-snapshot.sh \
  .github/workflows/ci.yml scripts/probe/p-category-tree.mjs internal/catalog/category \
  cmd/api/wire_catalog.go cmd/api/wire.go cmd/api/router_test.go cmd/api/ratelimit_integration_test.go routes.yaml
git commit -F - <<'EOF'
feat(catalog): GET /api/v1/categories/tree ở mode shadow; health, metrics qua RateLimit

- internal/catalog/category (spec SP1 §9): module/handler/service/dto. Service
  port nguyên getTree() 2 lượt với con trỏ *Node. Unit test so BYTE với
  output getTree() THẬT của Nest (scripts/probe/p-category-tree.mjs, testdata)
  cho mọi ca biên §9.4. Ca chu trình: Nest trả 200 và chu trình biến mất (spec
  đoán 500); Go khớp. Lưới an toàn: chu trình tới encoder thì 500, không tràn stack.
- store_integration_test.go: DB trắng từ db/schema.sql (test/testdb, dời từ
  test/integration), pool bằng pg.New; thứ tự tên tiếng Việt theo collation
  của chính PG (dev Alpine/musl xếp theo byte, CI glibc thì không).
- cmd/api: wire_catalog.go (mountCatalog), buildMux dựng guards một lần; health
  và /metrics bọc guard.Public() vì RateLimitGuard của Nest là APP_GUARD
  (RULING Track B). testDeps mang ngưỡng mặc định 100/60000.
- routes.yaml: GET /api/v1/categories/tree → shadow. router_test: publicRoutes
  thêm tree, khoá proxy.MirrorHeader == mirror.Header và độ dài bí mật.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` và `make test-int` không có `FAIL`. `make test-int` có thêm `ok …/internal/catalog/category` và `ok …/internal/catalog/internal/catalogdb`; bản gộp lúc viết plan đếm 308 dòng `--- PASS`, 1 `--- SKIP` (`TestAuthn_TokenNestJS_GoVerifyDuoc`). `go test ./cmd/api/ -count=1` ra `ok`.

---

### Task 17: golden kèm fixture (spec §10.1)

Route đọc DB chỉ so được với golden NestJS khi Go đọc **đúng** dữ liệu lúc chụp. Mục `requests.yaml` khai `fixture` (các bảng route đọc). `capture-golden.sh` dump data các bảng đó **cùng lượt** chụp, bằng `docker exec … pg_dump`, chỉ đọc. `cmd/api/golden_fixture_test.go` dựng DB trắng + fixture, dựng router thật với pool và Redis thật, replay qua server thật, rồi so status và body bằng **chính** `proxy.JSONDiffer`, header hai chiều. `make test-int` (job `integration` của CI) phủ `./cmd/...`.

Task chia hai phần:
- **Phần A:** cỗ máy, commit được khi NestJS không chạy. Lúc đó replay tự skip vì chưa có golden kèm fixture.
- **Phần B:** chụp golden thật cho tree. **Cần chủ dự án bật NestJS ở :8100 và hạ tầng dev.** Nếu Go lệch golden thật thì sửa Go.

**Files:**
- Create: `cmd/api/golden_fixture_test.go`
- Modify: `test/golden/golden.go` (`Request` thêm `Fixture`, `EtagFrom`, tag `yaml`; thêm `FixturesDir`, `FixtureSQL`, `BodyNest`, `YeuCauChup`)
- Create: `scripts/dump-fixture.sh`
- Modify: `scripts/capture-golden.sh` (dump fixture cùng lượt; `etagFrom`; lọc `CHI_MUC`)
- Modify: `test/golden/requests.yaml` (tài liệu hai trường mới; Phần B thêm 6 mục tree)
- Modify: `test/contract/golden_replay_test.go` (bỏ qua golden kèm fixture **tường minh**; golden kèm fixture không được nằm trong `notServedYet`)
- Modify: `Makefile` (`test-int` thêm `./cmd/...`), `.github/workflows/ci.yml` (tên bước + comment)
- Phần B: Create `test/golden/responses/categories-tree*.json` và `test/golden/fixtures/categories-tree*.sql` (do script chụp); Modify `cmd/api/golden_fixture_test.go` (`lechCoChuY`)

**Interfaces:**
- Consumes: `testdb.TaoDatabaseCoSchema`, `testdb.NapSchema`, `depsRedisThat`, `ipRieng` (Task 16); `soSanhHeaderGolden` (`router_test.go`); `proxy.NewDiffer(out io.Writer, ignore []string) *JSONDiffer`, `(*JSONDiffer).Compare(rule string, req *http.Request, nest, goResp *Captured)`, `proxy.Captured{Status, Header, Body, Err}`, `proxy.Result`, `proxy.OutcomeMatch` (Task 9); `buildRouter`; `pg.New`.
- Produces:
  ````go
  // test/golden
  type Request struct {
  	// … các trường cũ, giờ có thêm tag yaml …
  	Fixture  []string `json:"fixture" yaml:"fixture"`
  	EtagFrom string   `json:"etagFrom" yaml:"etagFrom"`
  }
  func FixturesDir() string                  // test/golden/fixtures
  func FixtureSQL(id string) (string, error) // fixtures/<id>.sql
  func BodyNest(id string) ([]byte, error)   // bodyRaw, hoặc body JSON giữ literal số
  func YeuCauChup() ([]Request, error)       // đọc requests.yaml

  // cmd/api/golden_fixture_test.go
  var lechCoChuY map[string]struct{ ma string; nestStatus int; giong string }
  ````
  - `scripts/dump-fixture.sh <file-ra> <schema.bảng>...`
  - `capture-golden.sh`: mục có `fixture` được dump trước khi chụp; `etagFrom: <id>`; `CHI_MUC=<tiền tố id>`.
  - Task 19: `docs/intentional-diffs.md` phải có ID-001, vì `lechCoChuY` trỏ tới mã đó.

#### Phần A — cỗ máy

- [ ] **Step 1: Viết test đỏ**

Tạo `cmd/api/golden_fixture_test.go`. `lechCoChuY` để rỗng; Phần B thêm ID-001 cùng lúc với golden.

````go
// cmd/api/golden_fixture_test.go
//
// Golden kèm fixture (spec SP1 §10.1): route đọc DB chỉ so được với golden
// NestJS khi Go đọc ĐÚNG dữ liệu lúc chụp. capture-golden.sh dump data các
// bảng trong `fixture` của mục requests.yaml CÙNG LƯỢT chụp, vào
// test/golden/fixtures/<id>.sql. Test ở đây dựng DB trắng từ db/schema.sql +
// fixture đó, dựng router THẬT (buildRouter) với pool và Redis thật, replay
// đúng request đã chụp qua một server thật (httptest.NewServer — net/http bỏ
// thân của HEAD như server thật), rồi so:
//   - status + body bằng CHÍNH proxy.JSONDiffer mà shadowproxy dùng (có cấu
//     trúc, lá tuyệt đối, số so theo literal) — "khớp" ở đây và "match" trong
//     phiên shadow là một định nghĩa;
//   - header hai chiều trừ volatile (soSanhHeaderGolden, router_test.go).
//
// test/contract bỏ qua các golden này TƯỜNG MINH (golden_replay_test.go):
// GO_UPSTREAM đang chạy đọc DB dev, không phải fixture.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// lechCoChuY: golden kèm fixture mà Go CỐ Ý trả khác NestJS (sai khác đã đăng
// ký ở docs/intentional-diffs.md). Test không bỏ qua chúng: nó khoá (1) golden
// vẫn đúng status Nest đã ghi ở đây — Nest đổi hành vi thì đỏ để xem lại — và
// (2) Go trả ĐÚNG như golden `giong` (status, body, header).
var lechCoChuY = map[string]struct {
	ma         string // mã trong docs/intentional-diffs.md
	nestStatus int    // status golden NestJS phải có
	giong      string // golden mà response Go phải khớp
}{}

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

// Chạy cả ở -short (chỉ đọc file): requests.yaml, golden và fixture phải khớp
// nhau theo cả hai chiều, và lechCoChuY không được mục. Nhờ vậy xoá một golden
// kèm fixture (hay quên chụp một mục mới) là đỏ, thay vì replay bên dưới lặng
// lẽ bớt đi một ca.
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

	for id, bang := range khai {
		rec, err := golden.Load(id)
		if err != nil {
			t.Errorf("requests.yaml khai %q kèm fixture %v nhưng chưa có golden (%v) — chạy scripts/capture-golden.sh", id, bang, err)
			continue
		}
		if !slices.Equal(rec.Request.Fixture, bang) {
			t.Errorf("golden %q ghi fixture %v, requests.yaml khai %v — chụp lại", id, rec.Request.Fixture, bang)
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

	files, err := os.ReadDir(golden.FixturesDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	for _, f := range files {
		id := strings.TrimSuffix(f.Name(), ".sql")
		if !slices.Contains(coFixture, id) {
			t.Errorf("fixtures/%s không thuộc golden nào kèm fixture — xoá hoặc chụp lại", f.Name())
		}
	}

	for id, l := range lechCoChuY {
		for _, can := range []string{id, l.giong} {
			if !slices.Contains(coFixture, can) {
				t.Errorf("lechCoChuY[%q] (%s) trỏ tới golden %q không có (hoặc không kèm fixture)", id, l.ma, can)
			}
		}
	}
}

// replayQuaServer gửi đúng request đã chụp tới srv và trả response (thân đã đọc).
func replayQuaServer(t *testing.T, srv *httptest.Server, r golden.Request) (*http.Response, []byte) {
	t.Helper()
	var body io.Reader
	if r.Body != "" {
		body = strings.NewReader(r.Body)
	}
	req, err := http.NewRequest(r.Method, srv.URL+r.Path, body)
	if err != nil {
		t.Fatal(err)
	}
	if r.Body != "" {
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

func TestGoldenFixture_ReplayRouterThat(t *testing.T) {
	ids := goldenCoFixture(t)
	if len(ids) == 0 {
		t.Skip("chưa có golden nào kèm fixture — chụp theo bước \"Chụp golden thật\" của plan lát 1a (Task 17), cần NestJS ở :8100")
	}
	d, rdb := depsRedisThat(t)
	ctx := context.Background()

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			rec, err := golden.Load(id)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Request.Special != "" {
				t.Fatalf("golden %q là special %q — không replay được bằng một request", id, rec.Request.Special)
			}

			db := testdb.TaoDatabaseCoSchema(t)
			fixture, err := golden.FixtureSQL(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := testdb.NapSchema(ctx, db.Conn, fixture); err != nil {
				t.Fatalf("nạp fixtures/%s.sql: %v", id, err)
			}
			pool, err := pg.New(ctx, &config.Config{DatabaseURL: db.URL})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)

			u, err := url.Parse(rec.Request.Path)
			if err != nil {
				t.Fatal(err)
			}
			// IP riêng cho subject rate limit: không đụng bucket của NestJS
			// thật hay test song song; key được xoá khi test xong.
			ip := ipRieng(t, rdb, u.EscapedPath())
			dd := d
			dd.Pool = pool
			h := buildRouter(dd)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.RemoteAddr = ip + ":40000"
				h.ServeHTTP(w, r)
			}))
			defer srv.Close()

			resp, goBody := replayQuaServer(t, srv, rec.Request)

			muon, muonID := rec, id
			if l, co := lechCoChuY[id]; co {
				if rec.Status != l.nestStatus {
					t.Fatalf("golden %q: NestJS trả %d, lechCoChuY (%s) ghi %d — Nest đổi hành vi? xem lại sai khác đã đăng ký",
						id, rec.Status, l.ma, l.nestStatus)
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

			var out bytes.Buffer
			req, _ := http.NewRequest(rec.Request.Method, rec.Request.Path, nil)
			proxy.NewDiffer(&out, nil).Compare("golden:"+id, req,
				&proxy.Captured{Status: muon.Status, Body: nestBody},
				&proxy.Captured{Status: resp.StatusCode, Header: resp.Header, Body: goBody})
			var kq proxy.Result
			if err := json.Unmarshal(out.Bytes(), &kq); err != nil {
				t.Fatalf("đọc kết quả differ %q: %v", out.String(), err)
			}
			if kq.Outcome != proxy.OutcomeMatch {
				t.Errorf("differ: outcome=%s diffs=%q\n  Go body = %s", kq.Outcome, kq.Diffs, goBody)
			}
			soSanhHeaderGolden(t, muon, resp.Header)
		})
	}
}
````

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./cmd/api/ -short -count=1`
Expected: FAIL (build):

````
# github.com/ddevtk/flash-sale-golang/cmd/api [github.com/ddevtk/flash-sale-golang/cmd/api.test]
cmd/api/golden_fixture_test.go:64:22: rec.Request.Fixture undefined (type golden.Request has no field or method Fixture)
cmd/api/golden_fixture_test.go:76:22: undefined: golden.YeuCauChup
cmd/api/golden_fixture_test.go:94:32: rec.Request.Fixture undefined (type golden.Request has no field or method Fixture)
cmd/api/golden_fixture_test.go:95:97: rec.Request.Fixture undefined (type golden.Request has no field or method Fixture)
cmd/api/golden_fixture_test.go:102:23: undefined: golden.FixtureSQL
cmd/api/golden_fixture_test.go:107:34: undefined: golden.FixturesDir
cmd/api/golden_fixture_test.go:175:27: undefined: golden.FixtureSQL
cmd/api/golden_fixture_test.go:218:28: undefined: golden.BodyNest
FAIL	github.com/ddevtk/flash-sale-golang/cmd/api [build failed]
````

- [ ] **Step 3: Cài đặt `test/golden`**

Có hai khối:
- khối 1: import `gopkg.in/yaml.v3` (đã có trong `go.mod`, vì `internal/proxy` dùng) và struct `Request`;
- khối 2: bốn hàm mới, chèn trước `IDs`.

`BodyNest` đọc `body` dạng `json.RawMessage`, không qua `float64` như `Record.Body`, vì differ so số theo literal (R-41).

Trong `test/golden/golden.go`, thay:

````go
	"sort"
	"strings"
)

// Request là phần mô tả request đã được ghi kèm vào mỗi bản chụp — đủ để
// REPLAY lại chính request đó sang một backend khác.
type Request struct {
	ID      string            `json:"id"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
	// Special != "" nghĩa là request KHÔNG dựng lại được bằng một lệnh gọi
	// HTTP đơn (xem SPECIAL_CASES trong scripts/capture-golden.sh).
	Special string `json:"special"`
	Note    string `json:"note"`
}

````

bằng:

````go
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Request là phần mô tả request đã được ghi kèm vào mỗi bản chụp — đủ để
// REPLAY lại chính request đó sang một backend khác.
//
// Cùng struct đọc được mục của requests.yaml (YeuCauChup): tag yaml khớp tên
// trường trong file đó.
type Request struct {
	ID      string            `json:"id" yaml:"id"`
	Method  string            `json:"method" yaml:"method"`
	Path    string            `json:"path" yaml:"path"`
	Body    string            `json:"body" yaml:"body"`
	Headers map[string]string `json:"headers" yaml:"headers"`
	// Special != "" nghĩa là request KHÔNG dựng lại được bằng một lệnh gọi
	// HTTP đơn (xem SPECIAL_CASES trong scripts/capture-golden.sh).
	Special string `json:"special" yaml:"special"`
	Note    string `json:"note" yaml:"note"`
	// Fixture: các bảng route đọc (spec SP1 §10.1). Khác rỗng ⇒
	// capture-golden.sh đã dump data của đúng các bảng này CÙNG LƯỢT chụp,
	// vào fixtures/<id>.sql; golden chỉ so được trên DB trắng + fixture đó
	// (cmd/api/golden_fixture_test.go), không trên DB của một Go đang chạy.
	Fixture []string `json:"fixture" yaml:"fixture"`
	// EtagFrom: id của mục chụp TRƯỚC trong cùng lượt; ETag của response đó
	// được gửi làm If-None-Match. capture-golden.sh ghi header thật vào
	// Headers, nên replay không cần đọc trường này.
	EtagFrom string `json:"etagFrom" yaml:"etagFrom"`
}

````

Trong `test/golden/golden.go`, thay:

````go
}

// IDs liệt kê mọi golden hiện có, đã sắp xếp.
func IDs() ([]string, error) {
````

bằng:

````go
}

// FixturesDir trả đường dẫn tuyệt đối tới test/golden/fixtures.
func FixturesDir() string {
	return filepath.Join(filepath.Dir(ResponsesDir()), "fixtures")
}

// FixtureSQL đọc fixtures/<id>.sql: data do pg_dump --data-only
// --column-inserts sinh CÙNG LƯỢT chụp golden <id>, nạp được bằng pgx Exec
// (simple protocol, nhiều câu lệnh).
func FixtureSQL(id string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(FixturesDir(), id+".sql"))
	if err != nil {
		return "", fmt.Errorf("đọc fixture của golden %q: %w (chạy ./scripts/capture-golden.sh?)", id, err)
	}
	return string(raw), nil
}

// BodyNest trả thân response NestJS của golden <id> dưới dạng byte để đưa cho
// differ: bodyRaw nguyên văn nếu thân không phải JSON (vd HEAD: chuỗi rỗng),
// còn không thì JSON của trường body GIỮ ĐÚNG literal số như trong file
// (json.RawMessage, không đi qua float64 như Record.Body) — differ so số theo
// literal (R-41).
func BodyNest(id string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(ResponsesDir(), id+".json"))
	if err != nil {
		return nil, fmt.Errorf("đọc golden %q: %w", id, err)
	}
	var f struct {
		Body    json.RawMessage `json:"body"`
		BodyRaw *string         `json:"bodyRaw"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("golden %q hỏng: %w", id, err)
	}
	if f.BodyRaw != nil {
		return []byte(*f.BodyRaw), nil
	}
	return f.Body, nil
}

// YeuCauChup đọc test/golden/requests.yaml — danh sách request mà
// scripts/capture-golden.sh chụp.
func YeuCauChup() ([]Request, error) {
	p := filepath.Join(filepath.Dir(ResponsesDir()), "requests.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("đọc %s: %w", p, err)
	}
	var reqs []Request
	if err := yaml.Unmarshal(raw, &reqs); err != nil {
		return nil, fmt.Errorf("%s hỏng: %w", p, err)
	}
	return reqs, nil
}

// IDs liệt kê mọi golden hiện có, đã sắp xếp.
func IDs() ([]string, error) {
````

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./cmd/api/ -short -count=1 -run 'TestGoldenFixture' -v`
Expected:

````
=== RUN   TestGoldenFixture_KhopRequestsYAMLVaFile
--- PASS: TestGoldenFixture_KhopRequestsYAMLVaFile (0.00s)
=== RUN   TestGoldenFixture_ReplayRouterThat
    golden_fixture_test.go:159: chưa có golden nào kèm fixture — chụp theo bước "Chụp golden thật" của plan lát 1a (Task 17), cần NestJS ở :8100
--- SKIP: TestGoldenFixture_ReplayRouterThat (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	0.014s
````

- [ ] **Step 5: Script dump fixture**

Tạo `scripts/dump-fixture.sh`, rồi chạy `chmod +x scripts/dump-fixture.sh`. `--disable-triggers` là bắt buộc: `catalog.categories` có FK tự tham chiếu, và dump data-only xếp hàng theo thứ tự vật lý, nên con có thể đứng trước cha.

````bash
#!/usr/bin/env bash
# scripts/dump-fixture.sh <file-ra> <schema.bảng>...
#
# Dump DATA (không schema) của các bảng cho golden kèm fixture (spec SP1
# §10.1). scripts/capture-golden.sh gọi script này ngay TRƯỚC khi chụp mục có
# `fixture`, trong cùng một lượt, để dữ liệu trong fixture là dữ liệu NestJS
# vừa đọc. Chạy riêng được để thử (chỉ đọc):
#   ./scripts/dump-fixture.sh /tmp/thu.sql catalog.categories
#
# CHỈ ĐỌC, trên container ĐANG CHẠY (docker exec). Không khởi động hay dừng
# container nào.
#
# Cờ pg_dump và lý do:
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
#
# Lọc (cùng lý do với awk của scripts/schema-snapshot.sh):
#   \restrict / \unrestrict : meta-command của psql (pg_dump 16.10+), token
#     ngẫu nhiên mỗi lần — pgx không chạy được, và làm fixture đổi byte giữa
#     hai lần chụp dù data không đổi.
#   -- Dumped from/by ... version : bản minor của Postgres, không phải data.
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "dùng: $0 <file-ra> <schema.bảng>..." >&2
  exit 2
fi
OUT=$1
shift

PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}

TFLAGS=()
for t in "$@"; do TFLAGS+=(-t "$t"); done

loi=$(mktemp)
tho=$(mktemp)
trap 'rm -f "$loi" "$tho"' EXIT

if ! docker exec "$PG_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DB" \
  --data-only --column-inserts --disable-triggers --strict-names "${TFLAGS[@]}" \
  > "$tho" 2> "$loi"; then
  cat "$loi" >&2
  echo "LỖI: pg_dump fixture thất bại ($*)" >&2
  exit 1
fi

mkdir -p "$(dirname "$OUT")"
awk '
  /^\\restrict /                    {next}
  /^\\unrestrict /                  {next}
  /^-- Dumped (from database|by pg_dump) version / {next}
  {print}
' "$tho" > "$OUT"
echo "fixture $OUT ($(grep -c '^INSERT ' "$OUT") dòng INSERT: $*)"
````

Thử lệnh trên DB dev. Lệnh chỉ đọc: `docker exec` vào container đang chạy, không khởi động hay dừng container nào.

Run: `./scripts/dump-fixture.sh /tmp/thu-fixture.sql catalog.categories`
Expected: `fixture /tmp/thu-fixture.sql (18 dòng INSERT: catalog.categories)`. Số dòng bằng số category trong DB dev; lúc viết plan là 18. File mở đầu bằng các dòng `SET …`, rồi `ALTER TABLE catalog.categories DISABLE TRIGGER ALL;`, các `INSERT … (id, name, slug, icon_url, level, "position", parent_id, is_active, created_at, updated_at) VALUES (…)`, và `ALTER TABLE catalog.categories ENABLE TRIGGER ALL;`. File **không** có dòng `\restrict`.

Run: `./scripts/dump-fixture.sh /tmp/x.sql catalog.khong_co; echo $?`
Expected:

````
pg_dump: error: no matching tables were found for pattern "catalog.khong_co"
LỖI: pg_dump fixture thất bại (catalog.khong_co)
1
````

- [ ] **Step 6: `capture-golden.sh`: fixture cùng lượt, `etagFrom`, `CHI_MUC`**

Có sáu khối:
- khối 1: comment đầu file;
- khối 2: import `os`, `subprocess`;
- khối 3: `FIXTURE_DIR`, `etags`;
- khối 4: `dump_fixture` và `capture_plain` mới; mục `etagFrom` ghi header `If-None-Match` THẬT vào request của golden;
- khối 5: lọc `CHI_MUC`;
- khối 6: gọi `dump_fixture` trước khi chụp.

Trong `scripts/capture-golden.sh`, thay:

````bash
# authn-401-session-revoked — xem requests.yaml).
#
# Chạy: NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
set -euo pipefail

````

bằng:

````bash
# authn-401-session-revoked — xem requests.yaml).
#
# Golden kèm fixture (spec SP1 §10.1): mục có `fixture: [<bảng>...]` được
# dump data bằng scripts/dump-fixture.sh (docker exec pg_dump, CHỈ ĐỌC, trên
# container flashsale_postgres đang chạy) vào test/golden/fixtures/<id>.sql
# NGAY TRƯỚC khi chụp, trong cùng lượt — nên fixture là đúng dữ liệu NestJS
# vừa đọc. cmd/api/golden_fixture_test.go replay golden đó trên DB trắng +
# fixture. Mục có `etagFrom: <id>` gửi If-None-Match = ETag của mục <id> đã
# chụp trước trong lượt, và ghi header thật vào request của golden.
#
# Chạy: NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
# Chỉ một nhóm mục (id bắt đầu bằng tiền tố):
#   CHI_MUC=categories-tree NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh
set -euo pipefail

````

Trong `scripts/capture-golden.sh`, thay:

````bash
import http.client
import json
import sys
import time
````

bằng:

````bash
import http.client
import json
import os
import subprocess
import sys
import time
````

Trong `scripts/capture-golden.sh`, thay:

````bash
REQS_FILE = Path('test/golden/requests.yaml')
reqs = yaml.safe_load(REQS_FILE.read_text(encoding='utf-8'))

# Header đổi theo từng request, HOẶC là chi tiết tầng transport không do
````

bằng:

````bash
REQS_FILE = Path('test/golden/requests.yaml')
reqs = yaml.safe_load(REQS_FILE.read_text(encoding='utf-8'))
FIXTURE_DIR = Path('test/golden/fixtures')

# ETag (header thô, trước khi lọc VOLATILE) của từng mục đã chụp trong lượt
# này — cho mục `etagFrom`.
etags = {}

# Header đổi theo từng request, HOẶC là chi tiết tầng transport không do
````

Trong `scripts/capture-golden.sh`, thay:

````bash


def capture_plain(r):
    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], r.get('body'), r.get('headers'),
    )
    guard_against_rate_limit(r['id'], status, body_text)
    write_record(r['id'], r, status, raw_headers, body_text)

````

bằng:

````bash


def dump_fixture(r):
    """Mục có `fixture`: dump data các bảng đó NGAY TRƯỚC khi chụp, cùng
    lượt (spec SP1 §10.1). Lỗi dump thì dừng — golden mà không có fixture
    khớp là golden không replay được."""
    out = FIXTURE_DIR / f"{r['id']}.sql"
    subprocess.run(['scripts/dump-fixture.sh', str(out), *r['fixture']], check=True)


def capture_plain(r):
    headers = dict(r.get('headers') or {})
    src = r.get('etagFrom')
    if src:
        if src not in etags:
            print(f"LỖI: {r['id']}: etagFrom {src!r} chưa được chụp trước trong lượt này "
                  f"(hoặc response của nó không có ETag)", file=sys.stderr)
            sys.exit(1)
        headers['If-None-Match'] = etags[src]
        # Ghi header THẬT vào request của golden: replay chỉ cần đọc headers.
        r = {**r, 'headers': headers}
    status, raw_headers, body_text = http_request(
        r.get('method', 'GET'), r['path'], r.get('body'), headers,
    )
    guard_against_rate_limit(r['id'], status, body_text)
    etag = fold_headers(raw_headers).get('etag')
    if etag:
        etags[r['id']] = etag
    write_record(r['id'], r, status, raw_headers, body_text)

````

Trong `scripts/capture-golden.sh`, thay:

````bash
}

captured = 0
for r in reqs:
````

bằng:

````bash
}

# CHI_MUC=<tiền tố id>: chỉ chụp các mục có id bắt đầu bằng tiền tố đó. Chụp
# lại CẢ file khi một phụ thuộc dev đang tắt (vd Elasticsearch) sẽ ghi đè
# golden cũ bằng response của môi trường thiếu — health-ready thành 503. Mục
# etagFrom phải cùng nhóm với mục nguồn của nó.
chi_muc = os.environ.get('CHI_MUC', '')
if chi_muc:
    reqs = [r for r in reqs if r['id'].startswith(chi_muc)]
    if not reqs:
        print(f"LỖI: CHI_MUC={chi_muc!r} không khớp mục nào trong {REQS_FILE}", file=sys.stderr)
        sys.exit(1)

captured = 0
for r in reqs:
````

Trong `scripts/capture-golden.sh`, thay:

````bash
    # toàn và không đổi hành vi các request khác.
    time.sleep(0.3)

    special = r.get('special')
````

bằng:

````bash
    # toàn và không đổi hành vi các request khác.
    time.sleep(0.3)

    if r.get('fixture'):
        dump_fixture(r)

    special = r.get('special')
````

Kiểm cú pháp:
- `bash -n scripts/capture-golden.sh`: không in gì.
- `python3 -c "s=open('scripts/capture-golden.sh').read(); compile(s.split(\"<<'PY'\n\",1)[1].rsplit('\nPY\n',1)[0],'capture','exec'); print('OK')"`: in `OK`.

- [ ] **Step 7: Tài liệu `requests.yaml`, contract replay, Makefile, CI**

Trong `test/golden/requests.yaml`, thay:

````yaml
#            script). Giá trị hiện có: "login-logout-reuse".
#   note:    ghi chú giải thích tại sao mục này tồn tại / kỳ vọng gì.

- id: health-live
````

bằng:

````yaml
#            script). Giá trị hiện có: "login-logout-reuse".
#   note:    ghi chú giải thích tại sao mục này tồn tại / kỳ vọng gì.
#   fixture: danh sách bảng (schema.bảng) mà route đọc (spec SP1 §10.1).
#            capture-golden.sh dump data các bảng đó CÙNG LƯỢT chụp vào
#            test/golden/fixtures/<id>.sql (scripts/dump-fixture.sh);
#            cmd/api/golden_fixture_test.go replay golden trên DB trắng +
#            fixture đó, và đỏ nếu mục khai fixture mà chưa có golden.
#   etagFrom: id của mục chụp TRƯỚC trong cùng lượt; ETag của response đó
#            được gửi làm If-None-Match (header thật được ghi vào request
#            của golden, nên replay không cần trường này).

- id: health-live
````

`test/contract` bỏ qua golden kèm fixture **tường minh**, không phải một bộ lọc âm thầm:
- điều kiện là trường `request.fixture` do chính golden ghi;
- mỗi golden in lý do riêng, trỏ về nơi nó được kiểm;
- `TestGoldenFixture_KhopRequestsYAMLVaFile` đỏ nếu một golden kèm fixture thiếu file hay thiếu mục trong `requests.yaml`.

Khối thứ hai chặn việc để golden kèm fixture trong `notServedYet`.

Trong `test/contract/golden_replay_test.go`, thay:

````go
			if reason, skip := notServedYet[id]; skip {
				t.Skipf("CHƯA KIỂM %s (%s %s): %s", id, rec.Request.Method, rec.Request.Path, reason)
			}
			if rec.Request.Special != "" {
````

bằng:

````go
			if reason, skip := notServedYet[id]; skip {
				t.Skipf("CHƯA KIỂM %s (%s %s): %s", id, rec.Request.Method, rec.Request.Path, reason)
			}
			// Golden kèm fixture (spec SP1 §10.1) KHÔNG phải "chưa kiểm": nó
			// được replay ở cmd/api/golden_fixture_test.go trên DB trắng +
			// fixtures/<id>.sql — đúng dữ liệu lúc chụp. Ở đây GO_UPSTREAM đọc
			// DB dev, nên so sẽ lệch vì dữ liệu chứ không vì Go. Không phải bộ
			// lọc âm thầm: điều kiện là trường request.fixture do chính golden
			// ghi, mỗi golden in lý do riêng, và test bên cmd/api đỏ nếu một
			// golden kèm fixture thiếu file hay thiếu mục trong requests.yaml.
			if len(rec.Request.Fixture) > 0 {
				t.Skipf("KIỂM Ở cmd/api/golden_fixture_test.go — %s (%s %s) kèm fixture %v: "+
					"dữ liệu lúc chụp chỉ tái lập được trên DB trắng + fixtures/%s.sql",
					id, rec.Request.Method, rec.Request.Path, rec.Request.Fixture, id)
			}
			if rec.Request.Special != "" {
````

Trong `test/contract/golden_replay_test.go`, thay:

````go
			t.Errorf("notServedYet[%q] không có lý do — mỗi mục bỏ qua phải nói vì sao", id)
		}
	}
}
````

bằng:

````go
			t.Errorf("notServedYet[%q] không có lý do — mỗi mục bỏ qua phải nói vì sao", id)
		}
		// Golden kèm fixture là route Go ĐÃ phục vụ, kiểm ở
		// cmd/api/golden_fixture_test.go — để nó trong notServedYet là che
		// mất nơi nó thật sự được kiểm.
		if rec, err := golden.Load(id); err == nil && len(rec.Request.Fixture) > 0 {
			t.Errorf("notServedYet có %q nhưng golden này kèm fixture — nó được replay ở "+
				"cmd/api/golden_fixture_test.go, xoá khỏi notServedYet", id)
		}
	}
}
````

Trong `Makefile`, thay:

````makefile
# ./internal/...: store_integration_test.go nằm cạnh module (ADR-004 §5), tự
# Skip khi -short và Fatal khi thiếu env như test/integration.
# KHÔNG dùng ./...: nó kéo cả test/contract, vốn t.Fatal khi thiếu GO_UPSTREAM
# (cần một server Go ĐANG CHẠY — lệnh này không dựng).
test-int:        ## integration test — cần docker compose đang chạy
	go test ./internal/... ./test/integration/... -v -count=1

# gofmt -l LUÔN exit 0 (chỉ liệt kê file), nên phải tự biến "có output" thành
````

bằng:

````makefile
# ./internal/...: store_integration_test.go nằm cạnh module (ADR-004 §5), tự
# Skip khi -short và Fatal khi thiếu env như test/integration.
# ./cmd/...: router THẬT với Postgres/Redis thật — golden kèm fixture
# (cmd/api/golden_fixture_test.go, spec SP1 §10.1) và rate limit của router.
# KHÔNG dùng ./...: nó kéo cả test/contract, vốn t.Fatal khi thiếu GO_UPSTREAM
# (cần một server Go ĐANG CHẠY — lệnh này không dựng).
test-int:        ## integration test — cần docker compose đang chạy
	go test ./internal/... ./cmd/... ./test/integration/... -v -count=1

# gofmt -l LUÔN exit 0 (chỉ liệt kê file), nên phải tự biến "có output" thành
````

Trong `.github/workflows/ci.yml`, thay:

````yaml
      # không có. Test đó tự skip và tự in ra nó đã không kiểm gì.
      #
      # `make test-int` = go test ./internal/... ./test/integration/... -v -count=1.
      # ./internal/... vì store_integration_test.go nằm cạnh module (ADR-004).
      # KHÔNG ./...: test/contract t.Fatal khi thiếu GO_UPSTREAM (cần server
      # Go đang chạy), job này không dựng — và spike/ giờ là module riêng.
      - name: make test-int (./internal/... ./test/integration/...)
        run: make test-int
        env:
````

bằng:

````yaml
      # không có. Test đó tự skip và tự in ra nó đã không kiểm gì.
      #
      # `make test-int` = go test ./internal/... ./cmd/... ./test/integration/... -v -count=1.
      # ./internal/... vì store_integration_test.go nằm cạnh module (ADR-004).
      # ./cmd/... vì golden kèm fixture (cmd/api/golden_fixture_test.go, spec
      # SP1 §10.1) replay router THẬT trên DB trắng + fixture, Redis thật.
      # KHÔNG ./...: test/contract t.Fatal khi thiếu GO_UPSTREAM (cần server
      # Go đang chạy), job này không dựng — và spike/ giờ là module riêng.
      - name: make test-int (./internal/... ./cmd/... ./test/integration/...)
        run: make test-int
        env:
````

- [ ] **Step 8: Cổng + commit (Phần A)**

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && env -u RUN_CROSS_BACKEND make test-int
git add cmd/api/golden_fixture_test.go test/golden/golden.go scripts/dump-fixture.sh scripts/capture-golden.sh \
  test/golden/requests.yaml test/contract/golden_replay_test.go Makefile .github/workflows/ci.yml
git commit -F - <<'EOF'
test(golden): golden kèm fixture — dump cùng lượt chụp, replay router thật trên DB trắng

Spec SP1 §10.1:
- requests.yaml có trường fixture (bảng route đọc) và etagFrom (If-None-Match
  lấy ETag của mục chụp trước). test/golden đọc được cả hai, kèm FixtureSQL,
  BodyNest (literal số giữ nguyên) và YeuCauChup (đọc requests.yaml).
- scripts/dump-fixture.sh: docker exec pg_dump --data-only --column-inserts
  --disable-triggers --strict-names, chỉ đọc; capture-golden.sh gọi nó ngay
  trước khi chụp mục có fixture, cùng lượt. CHI_MUC=<tiền tố> chỉ chụp một
  nhóm mục, để không ghi đè golden cũ bằng response của môi trường thiếu.
- cmd/api/golden_fixture_test.go: DB trắng + fixture, router thật với pool và
  Redis thật, replay qua server thật; status + body so bằng chính JSONDiffer
  của shadowproxy, header hai chiều. lechCoChuY ghi rõ kỳ vọng lệch (ID-001)
  thay vì bỏ qua. Test đồng bộ requests.yaml ↔ golden ↔ fixture chạy ở -short.
- test/contract bỏ qua golden kèm fixture TƯỜNG MINH (mỗi golden in lý do,
  trỏ về cmd/api); golden kèm fixture không được nằm trong notServedYet.
- make test-int (và job integration của CI) phủ thêm ./cmd/...

Golden thật của cây category chưa chụp: NestJS không chạy. Cỗ máy đã được
kiểm bằng golden tạm (3 category; và 18 category dev thật), không commit.

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test` không `FAIL`. `make test-int` giờ có thêm:

````
--- SKIP: TestGoldenFixture_ReplayRouterThat (0.00s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	1.775s
ok  	github.com/ddevtk/flash-sale-golang/cmd/shadowproxy	0.021s
````

Bản gộp lúc viết plan đếm 349 dòng `--- PASS`, 2 `--- SKIP`: dòng trên và `TestAuthn_TokenNestJS_GoVerifyDuoc`.

#### Phần B — chụp golden thật cho tree (cần chủ dự án bật NestJS ở :8100 và hạ tầng dev)

Agent **không** khởi động NestJS hay container. Nếu :8100 không trả lời thì dừng ở đây và báo chủ dự án. Phần A đã commit, nên CI vẫn xanh; replay skip với thông điệp trỏ về bước này.

- [ ] **Step 9: Kiểm tiền điều kiện**

Run: `node -e "fetch('http://localhost:8100/api/v1/health/live').then(r=>console.log(r.status))"`
Expected: `200`.

Run: `docker ps --format '{{.Names}}' | grep flashsale_postgres`
Expected: `flashsale_postgres`.

- [ ] **Step 10: Khai 6 mục tree trong `requests.yaml` và kỳ vọng lệch ID-001**

Sáu biến thể của spec §10.1 khớp kịch bản `categories-tree` của trafficgen (Task 18):
- 200;
- HEAD;
- dấu `/` cuối;
- `?x=1`;
- `Authorization: Bearer rac`;
- `If-None-Match` lấy ETag từ lần chụp 200.

Chèn vào cuối `test/golden/requests.yaml`:

Trong `test/golden/requests.yaml`, thay:

````yaml
    response này KHÔNG có cache-control (decorator @HealthCheck() gắn theo
    handler, mà handler thì không được gọi tới).
````

bằng:

````yaml
    response này KHÔNG có cache-control (decorator @HealthCheck() gắn theo
    handler, mà handler thì không được gọi tới).

# ── SP1 lát 1a: GET /api/v1/categories/tree (spec SP1 §9, §10.1) ──────────
# Route đọc DB ⇒ mọi mục kèm fixture: capture dump catalog.categories cùng
# lượt, cmd/api/golden_fixture_test.go replay trên DB trắng + fixture đó.
# Sáu biến thể khớp kịch bản categories-tree của test/shadow/trafficgen.

- id: categories-tree
  method: GET
  path: /api/v1/categories/tree
  fixture: [catalog.categories]
  note: >
    Cây category công khai (@Public(), category.controller.ts:19-25). ETag
    của response này được mục categories-tree-if-none-match dùng lại.

- id: categories-tree-head
  method: HEAD
  path: /api/v1/categories/tree
  fixture: [catalog.categories]
  note: >
    Express chạy handler GET cho HEAD và bỏ thân; Go dùng middleware.GetHead
    (spec §7.5, KS-R6).

- id: categories-tree-gach-cuoi
  method: GET
  path: /api/v1/categories/tree/
  fixture: [catalog.categories]
  note: >
    Express strict:false nhận MỘT dấu "/" cuối; Go dùng middleware.StripSlashes.

- id: categories-tree-query-la
  method: GET
  path: /api/v1/categories/tree?x=1
  fixture: [catalog.categories]
  note: Route không có DTO query nên query lạ bị bỏ qua.

- id: categories-tree-bearer-rac
  method: GET
  path: /api/v1/categories/tree
  headers:
    Authorization: 'Bearer rac'
  fixture: [catalog.categories]
  note: >
    @Public() nên JwtAuthGuard bỏ qua Authorization hoàn toàn, kể cả token
    hỏng (KS-R10) — không 401.

- id: categories-tree-if-none-match
  method: GET
  path: /api/v1/categories/tree
  etagFrom: categories-tree
  fixture: [catalog.categories]
  note: >
    If-None-Match = ETag vừa chụp của categories-tree ⇒ Nest 304 thân rỗng.
    Go không phát ETag, luôn 200 (ID-001, docs/intentional-diffs.md):
    cmd/api/golden_fixture_test.go (lechCoChuY) khoá golden này là 304 và Go
    trả như categories-tree.
````

`lechCoChuY` ghi rõ kỳ vọng lệch (spec §10.1 ý 6: "test ghi rõ kỳ vọng lệch thay vì bỏ qua"):

Trong `cmd/api/golden_fixture_test.go`, thay:

````go
	giong      string // golden mà response Go phải khớp
}{}
````

bằng:

````go
	giong      string // golden mà response Go phải khớp
}{
	"categories-tree-if-none-match": {ma: "ID-001", nestStatus: http.StatusNotModified, giong: "categories-tree"},
}
````

- [ ] **Step 11: Chụp**

Chỉ chụp nhóm tree. Chụp lại cả file khi một phụ thuộc dev đang tắt (ví dụ Elasticsearch) sẽ ghi đè `health-ready.json` bằng response của môi trường thiếu.

Run: `CHI_MUC=categories-tree NEST_UPSTREAM=http://localhost:8100 ./scripts/capture-golden.sh`
Expected: các dòng dưới đây. Lần thử trên server giả (xem "Kiểm chứng" ở cuối) in ra đúng như vậy khi stdout bị pipe. Khi chạy ở terminal, dòng `fixture …` và dòng status xen kẽ theo từng mục. Số dòng INSERT bằng số category trong DB dev.

````
fixture test/golden/fixtures/categories-tree.sql (18 dòng INSERT: catalog.categories)
fixture test/golden/fixtures/categories-tree-head.sql (18 dòng INSERT: catalog.categories)
fixture test/golden/fixtures/categories-tree-gach-cuoi.sql (18 dòng INSERT: catalog.categories)
fixture test/golden/fixtures/categories-tree-query-la.sql (18 dòng INSERT: catalog.categories)
fixture test/golden/fixtures/categories-tree-bearer-rac.sql (18 dòng INSERT: catalog.categories)
fixture test/golden/fixtures/categories-tree-if-none-match.sql (18 dòng INSERT: catalog.categories)
categories-tree              -> 200
categories-tree-head         -> 200
categories-tree-gach-cuoi    -> 200
categories-tree-query-la     -> 200
categories-tree-bearer-rac   -> 200
categories-tree-if-none-match -> 304
````

Kiểm tay trước khi đi tiếp. Mọi điểm lệch dưới đây đều là **hành vi Nest cần ghi lại**, không phải lý do sửa golden:
- `git status --short test/golden`: chỉ có 6 file `responses/categories-tree*.json` và 6 file `fixtures/categories-tree*.sql` mới, cùng `requests.yaml`.
- `md5sum test/golden/fixtures/*.sql`: 6 file giống hệt nhau, vì dump cùng dữ liệu và đã lọc token `\restrict`.
- Trong `categories-tree-if-none-match.json`, `request.headers.If-None-Match` là ETag weak `W/"…"` và `status` là 304.
- Trong `categories-tree-head.json`: `bodyRaw` là `""` và `status` 200.
- Nếu HEAD, dấu `/` cuối hay `?x=1` ra status khác 200, ghi vào báo cáo và điều chỉnh Go theo golden.

- [ ] **Step 12: Replay trên router thật, sửa Go nếu lệch**

Run: `go test ./cmd/api/ -short -count=1 -run TestGoldenFixture_KhopRequestsYAMLVaFile && set -a && . ./.env && set +a && go test ./cmd/api/ -run TestGoldenFixture -count=1 -v`
Expected: output dưới đây là của lần chạy với golden tạm (dữ liệu dev thật, body từ `getTree()` THẬT qua Express 5, header lấy từ golden Nest thật). Với golden thật, kỳ vọng giống vậy:

````
--- PASS: TestGoldenFixture_KhopRequestsYAMLVaFile (0.00s)
    golden_fixture_test.go:214: ID-001: NestJS 304; Go cố ý trả như golden "categories-tree"
--- PASS: TestGoldenFixture_ReplayRouterThat (5.39s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree (0.92s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-bearer-rac (0.89s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-gach-cuoi (0.90s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-head (0.90s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-if-none-match (0.89s)
    --- PASS: TestGoldenFixture_ReplayRouterThat/categories-tree-query-la (0.90s)
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	5.407s
````

Nếu đỏ, đọc `differ: outcome=… diffs=[…]` và `header …` rồi **sửa Go**. **Không** sửa golden, fixture hay ignore list. Chỗ có thể lệch mà golden tạm chưa chạm tới:
- header riêng của route: so với `route-404-unmatched.json`, tức bộ header Nest phát cho mọi response;
- header của HEAD;
- thứ tự anh em cùng `(parent_id, position)` nếu dữ liệu dev có cặp như vậy. Lúc viết plan không có (`SELECT parent_id, position, count(*) FROM catalog.categories GROUP BY 1,2 HAVING count(*) > 1` rỗng). Nếu có, CI glibc có thể xếp khác Postgres dev musl lúc chụp: báo chủ dự án, vì đây là chênh môi trường, không phải lỗi Go.

Kiểm test có răng: đổi `msgTree` trong `internal/catalog/category/handler.go` thành `"Lấy cây category"`, chạy lại lệnh trên. Expected: 5 subtest FAIL (mọi subtest trừ `categories-tree-head`, vì thân HEAD rỗng ở cả hai phía), mỗi subtest có dòng:
`golden_fixture_test.go:235: differ: outcome=diff diffs=["msg: nest=\"Lấy cây category thành công\" go=\"Lấy cây category\""]`. Khôi phục `msgTree`.

- [ ] **Step 13: Cổng + commit (Phần B)**

```bash
go build ./... && make lint && make test
set -a && . ./.env && set +a && make test-int
git add test/golden/requests.yaml test/golden/responses/categories-tree*.json test/golden/fixtures/categories-tree*.sql \
  cmd/api/golden_fixture_test.go
git commit -F - <<'EOF'
test(golden): chụp golden GET /api/v1/categories/tree kèm fixture từ NestJS thật

Sáu biến thể (spec SP1 §10.1): 200, HEAD, dấu / cuối, ?x=1, Bearer rác,
If-None-Match. Fixture catalog.categories dump cùng lượt. ID-001: Nest 304
cho If-None-Match, Go luôn 200 như categories-tree (lechCoChuY).

Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc
EOF
```

Expected: `make test-int` có `--- PASS: TestGoldenFixture_ReplayRouterThat` với 6 subtest. `make test` xanh: `test/contract` `TestGoldenSkipList_KhongCoMucThua` xanh, vì golden tree không nằm trong `notServedYet`.

---

### Task 18: `test/shadow/trafficgen`

Sinh traffic ẩn danh bắn qua shadowproxy để so NestJS với Go trên cùng request thật (spec §10.2). Package `main`, **chỉ dùng thư viện chuẩn** — không import bất kỳ package nào khác trong repo (kể cả `internal/platform/clock`), vì công cụ này đứng NGOÀI cả api lẫn shadowproxy. Kịch bản là dữ liệu Go (`scenarios_catalog.go`); bộ lập lịch là một hàm thuần (`scheduler.go`) để unit test kiểm tất định; phần bắn thật (`main.go`) dùng `net/http` và in tổng kết theo status.

**Files:**
- Create: `test/shadow/trafficgen/scenarios_catalog.go`
- Create: `test/shadow/trafficgen/scenarios_catalog_test.go`
- Create: `test/shadow/trafficgen/scheduler.go`
- Create: `test/shadow/trafficgen/scheduler_test.go`
- Create: `test/shadow/trafficgen/main.go`
- Create: `test/shadow/trafficgen/e2e_test.go`

**Interfaces:**
- Consumes: không có — package độc lập, không tiêu thụ interface nào từ task trước (Track A/B chưa cần xong; trafficgen chỉ bắn HTTP thật tới `-proxy`, không import `internal/proxy`).
- Produces:
  - `type Variant struct{ Name, Method, Path, Query string; Header http.Header }`, `func (v Variant) PathKey() string`
  - `type Scenario struct{ Name string; Variants []Variant }`, biến `catalog map[string]Scenario` (khoá `"categories-tree"`)
  - `type ScheduledRequest struct{ At time.Duration; IP string; Variant Variant }`
  - `func Schedule(scenario Scenario, n, rps, ips int) []ScheduledRequest` — hàm thuần
  - `func Run(proxyURL, routeName string, n, rps, ips int, client *http.Client, out io.Writer) (map[int]int, error)` — Task 19 (runbook §10.3) gọi gián tiếp qua `go run ./test/shadow/trafficgen -proxy ... -route categories-tree -n 300 -rps 2 -ips 20`, không gọi thẳng `Run` từ code khác.

---

#### Bước 1 — `scenarios_catalog.go`: dữ liệu kịch bản

- [ ] **Step 1: Viết test đỏ**

Tạo `test/shadow/trafficgen/scenarios_catalog_test.go`:

```go
package main

import (
	"net/http"
	"testing"
)

// TestCatalog_CategoriesTreeCoDuBienThe khoá đúng 6 biến thể của kịch bản
// categories-tree theo spec §10.2/§9.4: thường, HEAD, dấu "/" cuối, query
// lạ, Authorization rác, If-None-Match giả — để không ai lỡ tay xoá bớt một
// biến thể khi sửa catalog sau này mà không có test báo.
func TestCatalog_CategoriesTreeCoDuBienThe(t *testing.T) {
	sc, ok := catalog["categories-tree"]
	if !ok {
		t.Fatal("catalog thiếu kịch bản categories-tree")
	}

	muon := map[string]struct {
		method string
		path   string
		query  string
	}{
		"get-thuong":    {http.MethodGet, categoriesTreePath, ""},
		"head":          {http.MethodHead, categoriesTreePath, ""},
		"dau-cham-cuoi": {http.MethodGet, categoriesTreePath + "/", ""},
		"query-la":      {http.MethodGet, categoriesTreePath, "x=1"},
		"auth-rac":      {http.MethodGet, categoriesTreePath, ""},
		"if-none-match": {http.MethodGet, categoriesTreePath, ""},
	}

	if len(sc.Variants) != len(muon) {
		t.Fatalf("có %d biến thể, muốn %d", len(sc.Variants), len(muon))
	}

	thay := map[string]bool{}
	for _, v := range sc.Variants {
		thay[v.Name] = true
		want, ok := muon[v.Name]
		if !ok {
			t.Errorf("biến thể lạ, không có trong danh sách mong đợi: %q", v.Name)
			continue
		}
		if v.Method != want.method || v.Path != want.path || v.Query != want.query {
			t.Errorf("%s: got (method=%s path=%s query=%q), muốn (method=%s path=%s query=%q)",
				v.Name, v.Method, v.Path, v.Query, want.method, want.path, want.query)
		}
	}
	for name := range muon {
		if !thay[name] {
			t.Errorf("thiếu biến thể %q", name)
		}
	}

	// Header đặc thù: chỉ 2 biến thể có header, đúng nội dung theo yêu cầu
	// task 18 (Authorization: Bearer rac, If-None-Match: W/"gia").
	for _, v := range sc.Variants {
		switch v.Name {
		case "auth-rac":
			if got := v.Header.Get("Authorization"); got != "Bearer rac" {
				t.Errorf("auth-rac: Authorization = %q, muốn %q", got, "Bearer rac")
			}
		case "if-none-match":
			if got := v.Header.Get("If-None-Match"); got != `W/"gia"` {
				t.Errorf("if-none-match: If-None-Match = %q, muốn %q", got, `W/"gia"`)
			}
		default:
			if len(v.Header) != 0 {
				t.Errorf("%s: không nên có header, có %v", v.Name, v.Header)
			}
		}
	}
}

// TestVariant_PathKeyBoQuaQueryVaGiuDauCham khoá đúng khoá rate limit theo
// spec §7.3: PathKey không kèm query (query nằm ở field riêng), và dấu "/"
// cuối là một path KHÁC.
func TestVariant_PathKeyBoQuaQueryVaGiuDauCham(t *testing.T) {
	v1 := Variant{Path: categoriesTreePath}
	v2 := Variant{Path: categoriesTreePath, Query: "x=1"}
	if v1.PathKey() != v2.PathKey() {
		t.Fatalf("query không được ảnh hưởng PathKey: %q != %q", v1.PathKey(), v2.PathKey())
	}
	v3 := Variant{Path: categoriesTreePath + "/"}
	if v1.PathKey() == v3.PathKey() {
		t.Fatal("dấu '/' cuối phải tạo PathKey khác")
	}
}
```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/shadow/trafficgen/...`
Expected: FAIL khi build, với các dòng:
```
test/shadow/trafficgen/scenarios_catalog_test.go:13:12: undefined: catalog
test/shadow/trafficgen/scenarios_catalog_test.go:23:37: undefined: categoriesTreePath
...
test/shadow/trafficgen/scenarios_catalog_test.go:78:8: undefined: Variant
FAIL	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [build failed]
```

- [ ] **Step 3: Cài đặt**

Tạo file mới `test/shadow/trafficgen/scenarios_catalog.go`, toàn bộ nội dung:

```go
// Package main (test/shadow/trafficgen) sinh traffic bắn qua shadowproxy để
// so NestJS với Go trên cùng request thật (spec §10.2, runbook §10.3). Chỉ
// dùng thư viện chuẩn — không phụ thuộc bất kỳ package nào khác trong repo,
// kể cả internal/platform/clock, vì đây là công cụ vận hành đứng NGOÀI cả
// hai backend, không phải một phần của chương trình api/shadowproxy.
package main

import "net/http"

// Variant là một request cụ thể trong một kịch bản — dữ liệu THUẦN, không
// hành vi. Bộ lập lịch (scheduler.go) chỉ đọc Method/Path/Query/PathKey của
// Variant, không đọc gì khác, nên lát 1b thêm biến thể có id/login (ví dụ
// Path chứa UUID viết hoa, hoặc Header mang Authorization thật của một tài
// khoản seed — spec §11 "trafficgen có login") chỉ cần thêm giá trị Variant
// mới vào catalog bên dưới, KHÔNG cần đổi Schedule hay chữ ký của nó.
type Variant struct {
	Name   string // mô tả ngắn, dùng để test kiểm phủ đủ biến thể
	Method string
	Path   string      // đường dẫn đầy đủ dưới host; có/không dấu "/" cuối
	Query  string      // không có dấu "?"; rỗng nếu không có query
	Header http.Header // header bổ sung; nil nếu không có
}

// PathKey trả path dùng làm khoá rate limit: KHÔNG kèm query, và dấu "/"
// cuối tạo path khác — khớp key phía server (spec §7.3:
// `redis.Keys.RateLimit(subject, r.URL.EscapedPath())`, tương ứng
// `req.path` thô của Express, không đổi khi có query hay khi StripSlashes
// đổi RoutePath).
func (v Variant) PathKey() string { return v.Path }

// Scenario là dữ liệu Go thuần cho một route — tên kịch bản (tham số -route)
// cộng danh sách biến thể của nó.
type Scenario struct {
	Name     string
	Variants []Variant
}

// categoriesTreePath là path của route duy nhất ở mode shadow tại lát 1a
// (routes.yaml, spec §9.5).
const categoriesTreePath = "/api/v1/categories/tree"

// categoriesTreeScenario liệt kê các biến thể của GET /api/v1/categories/tree
// theo đúng danh sách task 18: thường, HEAD, dấu "/" cuối, query lạ,
// Authorization rác, If-None-Match giả. Route có @Public() (spec §9.1) nên
// đây là traffic ẩn danh — mọi danh tính chỉ đến từ XFF do trafficgen gán
// (main.go), không phải từ các header này.
var categoriesTreeScenario = Scenario{
	Name: "categories-tree",
	Variants: []Variant{
		{Name: "get-thuong", Method: http.MethodGet, Path: categoriesTreePath},
		{Name: "head", Method: http.MethodHead, Path: categoriesTreePath},
		{Name: "dau-cham-cuoi", Method: http.MethodGet, Path: categoriesTreePath + "/"},
		{Name: "query-la", Method: http.MethodGet, Path: categoriesTreePath, Query: "x=1"},
		{
			Name:   "auth-rac",
			Method: http.MethodGet,
			Path:   categoriesTreePath,
			Header: http.Header{"Authorization": []string{"Bearer rac"}},
		},
		{
			Name:   "if-none-match",
			Method: http.MethodGet,
			Path:   categoriesTreePath,
			Header: http.Header{"If-None-Match": []string{`W/"gia"`}},
		},
	},
}

// catalog liệt kê mọi kịch bản có thể truyền qua -route. Lát 1a chỉ có
// categories-tree; lát sau thêm kịch bản khác (context khác, hoặc biến thể
// có login) bằng cách thêm một mục Scenario mới vào đây.
var catalog = map[string]Scenario{
	"categories-tree": categoriesTreeScenario,
}
```

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/shadow/trafficgen/... -run 'TestCatalog|TestVariant' -v`
Expected:
```
=== RUN   TestCatalog_CategoriesTreeCoDuBienThe
--- PASS: TestCatalog_CategoriesTreeCoDuBienThe (0.00s)
=== RUN   TestVariant_PathKeyBoQuaQueryVaGiuDauCham
--- PASS: TestVariant_PathKeyBoQuaQueryVaGiuDauCham (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	0.005s
```

---

#### Bước 2 — `scheduler.go`: bộ lập lịch tất định

- [ ] **Step 1: Viết test đỏ**

Tạo `test/shadow/trafficgen/scheduler_test.go`:

```go
package main

import (
	"reflect"
	"sort"
	"testing"
	"time"
)

// TestSchedule_TongSoRequestDungN khoá bất biến đơn giản nhất: kết quả có
// đúng n phần tử, bất kể rps/ips.
func TestSchedule_TongSoRequestDungN(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 137, 5, 10)
	if len(reqs) != 137 {
		t.Fatalf("len(reqs) = %d, muốn 137", len(reqs))
	}
}

// TestSchedule_PhuDuBienThe khoá yêu cầu "unit test kiểm kịch bản phủ đủ
// biến thể" (HOP-DONG task 18): với n đủ lớn so với số biến thể, mọi biến
// thể của kịch bản phải xuất hiện ít nhất một lần trong lịch bắn.
func TestSchedule_PhuDuBienThe(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 60, 10, 5)
	thay := map[string]bool{}
	for _, r := range reqs {
		thay[r.Variant.Name] = true
	}
	for _, v := range categoriesTreeScenario.Variants {
		if !thay[v.Name] {
			t.Errorf("biến thể %q không xuất hiện trong lịch bắn", v.Name)
		}
	}
}

// TestSchedule_KhongVuotNhipThamSoKhacNghiet dùng tham số CỐ Ý khắc nghiệt:
// chỉ 1 IP ảo, rps rất cao. Round-robin thuần (không có cơ chế lùi thời
// điểm) sẽ dồn toàn bộ 1000 request vào đúng một khoá (IP, path) trong vài
// giây — vượt xa 100 request/60s. Test này khoá rằng Schedule tự sửa việc
// đó bằng cách lùi thời điểm, KHÔNG cần người gọi chọn tham số "khéo".
func TestSchedule_KhongVuotNhipThamSoKhacNghiet(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 1000, 200, 1)
	kiemKhongVuotNhipTheoIPvaPath(t, reqs)
}

// TestSchedule_KhongVuotNhipThamSoRunbook dùng đúng bộ tham số ví dụ ở
// runbook thật (spec §10.3 bước 4): 300 request, 2 rps, 20 IP.
func TestSchedule_KhongVuotNhipThamSoRunbook(t *testing.T) {
	reqs := Schedule(categoriesTreeScenario, 300, 2, 20)
	kiemKhongVuotNhipTheoIPvaPath(t, reqs)
}

// kiemKhongVuotNhipTheoIPvaPath quét cửa sổ trượt 60 giây bằng hai con trỏ,
// ĐỘC LẬP với thuật toán lùi thời điểm bên trong Schedule (không gọi lại bất
// kỳ hàm nội bộ nào của scheduler.go ngoài rateKey/rateLimitMax/
// rateLimitWindow, vốn cũng là khế ước công khai của gói) — để test không
// "tự chấm điểm cho chính nó".
func kiemKhongVuotNhipTheoIPvaPath(t *testing.T, reqs []ScheduledRequest) {
	t.Helper()
	theoKhoa := map[rateKey][]time.Duration{}
	for _, r := range reqs {
		k := rateKey{ip: r.IP, path: r.Variant.PathKey()}
		theoKhoa[k] = append(theoKhoa[k], r.At)
	}
	for k, times := range theoKhoa {
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		left := 0
		for right := 0; right < len(times); right++ {
			// >= chứ không phải >: khớp ZREMRANGEBYSCORE key 0 now-window
			// của rate limit thật (spec §7.3) — score CHÊNH LỆCH ĐÚNG BẰNG
			// window cũng bị loại (now-window là biên bị xoá), nên cửa sổ
			// còn lại là nửa-mở, không kèm mốc chênh lệch = window.
			for times[right]-times[left] >= rateLimitWindow {
				left++
			}
			if soLuong := right - left + 1; soLuong > rateLimitMax {
				t.Fatalf("khoá %+v: %d request trong cửa sổ 60s quanh t=%v (vượt ngưỡng %d)",
					k, soLuong, times[right], rateLimitMax)
			}
		}
	}
}

// TestSchedule_RpsDuocTonTrongKhiKhongTacNghen: khi ips đủ lớn để không bao
// giờ chạm ngưỡng rate limit, thời điểm bắn phải đúng CHÍNH XÁC i/rps —
// nghĩa là rps được tôn trọng, không bị trễ vô cớ.
func TestSchedule_RpsDuocTonTrongKhiKhongTacNghen(t *testing.T) {
	const rps = 4
	reqs := Schedule(categoriesTreeScenario, 200, rps, 100)
	for i, r := range reqs {
		want := time.Duration(float64(i) / float64(rps) * float64(time.Second))
		if r.At != want {
			t.Fatalf("request %d: At = %v, muốn đúng %v (không tắc nghẽn thì rps phải được tôn trọng)",
				i, r.At, want)
		}
	}
}

// TestSchedule_TatDinh khoá yêu cầu "hàm thuần" của HOP-DONG task 18: cùng
// tham số phải luôn ra cùng kết quả.
func TestSchedule_TatDinh(t *testing.T) {
	a := Schedule(categoriesTreeScenario, 50, 3, 7)
	b := Schedule(categoriesTreeScenario, 50, 3, 7)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("Schedule không tất định: hai lần gọi cùng tham số ra kết quả khác nhau")
	}
}

// TestIPForIndex_TatDinhVaKhacNhau khoá định dạng XFF (10.<a>.<b>.<c>, spec
// §10.2) và tính tất định/duy nhất theo chỉ số người dùng ảo.
func TestIPForIndex_TatDinhVaKhacNhau(t *testing.T) {
	if got := ipForIndex(0); got != "10.0.0.0" {
		t.Errorf("ipForIndex(0) = %q, muốn 10.0.0.0", got)
	}
	if got := ipForIndex(5); got != "10.0.0.5" {
		t.Errorf("ipForIndex(5) = %q, muốn 10.0.0.5", got)
	}
	if got := ipForIndex(300); got != "10.0.1.44" {
		t.Errorf("ipForIndex(300) = %q, muốn 10.0.1.44", got)
	}
	if ipForIndex(3) != ipForIndex(3) {
		t.Fatal("ipForIndex không tất định")
	}
	if ipForIndex(3) == ipForIndex(4) {
		t.Fatal("hai chỉ số khác nhau phải ra IP khác nhau")
	}
}
```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go test ./test/shadow/trafficgen/...`
Expected: FAIL khi build:
```
test/shadow/trafficgen/scheduler_test.go:13:10: undefined: Schedule
test/shadow/trafficgen/scheduler_test.go:57:57: undefined: ScheduledRequest
test/shadow/trafficgen/scheduler_test.go:59:18: undefined: rateKey
test/shadow/trafficgen/scheduler_test.go:68:35: undefined: rateLimitWindow
test/shadow/trafficgen/scheduler_test.go:71:46: undefined: rateLimitMax
FAIL	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen [build failed]
```

- [ ] **Step 3: Cài đặt**

Tạo file mới `test/shadow/trafficgen/scheduler.go`, toàn bộ nội dung:

```go
package main

import (
	"fmt"
	"time"
)

// rateLimitMax và rateLimitWindow khớp mặc định RATE_LIMIT_MAX/
// RATE_LIMIT_WINDOW_MS phía Go và Nest (spec §7.3, §7.6: cả hai cùng đọc
// hai biến môi trường này, và SP1 không có route nào override). trafficgen
// đứng NGOÀI cả hai backend và chỉ dùng thư viện chuẩn (không đọc
// internal/platform/config), nên chép cứng đúng giá trị mặc định ở đây.
const (
	rateLimitMax    = 100
	rateLimitWindow = 60 * time.Second
)

// ScheduledRequest là một request đã có đủ thời điểm bắn (tương đối kể từ
// lúc trafficgen bắt đầu chạy) và người dùng ảo (XFF) phụ trách nó.
type ScheduledRequest struct {
	At      time.Duration
	IP      string
	Variant Variant
}

// ipForIndex sinh XFF tất định 10.<a>.<b>.<c> cho người dùng ảo thứ idx
// (0-based, HOP-DONG task 18: "mỗi người dùng ảo có một X-Forwarded-For cố
// định, sinh tất định từ chỉ số"). idx tách thành 3 byte cơ số 256 — đủ cho
// hàng chục nghìn người dùng ảo, nhiều hơn bất kỳ phiên shadow nào cần.
func ipForIndex(idx int) string {
	a := (idx >> 16) & 0xFF
	b := (idx >> 8) & 0xFF
	c := idx & 0xFF
	return fmt.Sprintf("10.%d.%d.%d", a, b, c)
}

// rateKey là khoá dùng để đếm nhịp trong Schedule — khớp CHÍNH XÁC key rate
// limit phía server cho traffic ẩn danh (spec §7.3): theo IP (route public
// nên subject luôn là ClientIP, không có user) và path KHÔNG kèm query.
type rateKey struct {
	ip   string
	path string
}

// Schedule là hàm THUẦN nhận (scenario, n, rps, ips) và trả danh sách request
// có thời điểm tương đối — không đọc đồng hồ hệ thống hay trạng thái ngoài,
// nên cùng tham số luôn ra cùng kết quả (HOP-DONG task 18: "hàm thuần...
// nhờ vậy unit test kiểm được").
//
// Thuật toán:
//  1. Request thứ i (0-based) được giao tuần tự cho người dùng ảo i%ips và
//     biến thể i%len(Variants) — round-robin kép, phủ đều cả biến thể lẫn
//     IP bất kể n/ips/số biến thể là bao nhiêu (miễn đủ n).
//  2. Thời điểm "mong muốn" (chưa chỉnh) là i/rps giây — dàn đều đúng -rps
//     yêu cầu.
//  3. Thời điểm THẬT được chỉnh, chỉ khi cần, bằng scheduleSafe: một
//     sliding-window log riêng cho từng khoá (IP, path), CÙNG THUẬT TOÁN với
//     internal/platform/ratelimit thật (ZREMRANGEBYSCORE + đếm trước khi
//     thêm, spec §7.3) — chỉ khác là ở đây một vi phạm được SỬA bằng cách
//     lùi thời điểm tới ngay sau khi request cũ nhất trong cửa sổ hết hạn,
//     thay vì bị từ chối (429). Nhờ bước này bất biến "không cặp (IP, path)
//     nào vượt rateLimitMax trong rateLimitWindow" ĐÚNG LUÔN — kể cả khi
//     người gọi chọn -ips quá nhỏ so với -rps, không chỉ đúng với các bộ
//     tham số "hợp lý" như ví dụ runbook (spec §10.3).
func Schedule(scenario Scenario, n, rps, ips int) []ScheduledRequest {
	if n <= 0 || len(scenario.Variants) == 0 {
		return nil
	}
	if rps < 1 {
		rps = 1
	}
	if ips < 1 {
		ips = 1
	}

	out := make([]ScheduledRequest, n)
	// history[k]: thời điểm THẬT đã giao cho khoá k, theo đúng thứ tự đã
	// giao (xem scheduleSafe để biết vì sao dãy này luôn không giảm).
	history := make(map[rateKey][]time.Duration)

	for i := 0; i < n; i++ {
		v := scenario.Variants[i%len(scenario.Variants)]
		ip := ipForIndex(i % ips)
		want := time.Duration(float64(i) / float64(rps) * float64(time.Second))

		key := rateKey{ip: ip, path: v.PathKey()}
		at := scheduleSafe(history[key], want)
		history[key] = append(history[key], at)

		out[i] = ScheduledRequest{At: at, IP: ip, Variant: v}
	}
	return out
}

// scheduleSafe trả thời điểm THẬT cho một request mới của một khoá (IP,
// path), cho trước lịch sử các thời điểm ĐÃ GIAO trước đó của CHÍNH khoá đó
// (không giảm, xem bất biến bên dưới) và thời điểm mong muốn "want".
//
// Bất biến duy trì qua mỗi lần gọi: giá trị trả về luôn >= mọi phần tử của
// past, nên history[key] trong Schedule luôn là một dãy không giảm — nhờ đó
// vòng lặp đếm cửa sổ (quét từ cuối past) là đúng mà không cần sort lại.
func scheduleSafe(past []time.Duration, want time.Duration) time.Duration {
	at := want
	if n := len(past); n > 0 && past[n-1] > at {
		// "want" tự nhiên (i/rps) có thể nhỏ hơn thời điểm THẬT của lần
		// giao trước cho cùng khoá, nếu lần đó từng bị lùi vì tắc nghẽn —
		// không được giao một request "trước" request trước đó của cùng
		// khoá, nên kéo lên bằng past[n-1] trước khi kiểm cửa sổ.
		at = past[n-1]
	}

	for {
		if len(past) < rateLimitMax {
			// Tổng số request lịch sử của khoá này còn chưa tới ngưỡng —
			// dù TẤT CẢ chúng rơi vào cùng một cửa sổ với request mới,
			// tổng vẫn <= rateLimitMax. Không cần tính cửa sổ.
			return at
		}
		windowStart := at - rateLimitWindow
		// past không giảm ⇒ các phần tử "còn trong cửa sổ" (score >
		// windowStart) luôn là một dãy CON LIÊN TỤC Ở CUỐI past. Đếm bằng
		// cách lùi từ cuối, khớp đúng ZREMRANGEBYSCORE key 0 now-window
		// (loại phần tử score <= now-window) rồi ZCARD của rate limit thật.
		count := 0
		for i := len(past) - 1; i >= 0 && past[i] > windowStart; i-- {
			count++
		}
		if count < rateLimitMax {
			return at
		}
		// count >= rateLimitMax: thêm request mới ngay bây giờ sẽ vượt
		// ngưỡng. Lùi "at" tới ngay sau khi request cũ nhất CẦN loại khỏi
		// cửa sổ hết hạn — đó là phần tử xếp thứ rateLimitMax từ cuối
		// (past[len-rateLimitMax]): sau khi lùi, đúng rateLimitMax-1 phần
		// tử cũ còn trong cửa sổ, cộng request mới = đúng rateLimitMax,
		// không vượt. Lặp lại (thay vì tin một bước là đủ) để an toàn với
		// mọi trường hợp biên, dù chứng minh cho thấy một bước luôn đủ.
		boundary := past[len(past)-rateLimitMax]
		next := boundary + rateLimitWindow
		if next <= at {
			return at // phòng thủ: không lùi ngược, tránh vòng lặp vô hạn
		}
		at = next
	}
}
```

**Ghi chú (đã tự sửa trong lúc TDD):** lần chạy Step 2→4 đầu tiên, `TestSchedule_KhongVuotNhipThamSoKhacNghiet` đỏ thật: `khoá {ip:10.0.0.0 path:/api/v1/categories/tree}: 101 request trong cửa sổ 60s quanh t=1m0s (vượt ngưỡng 100)`. Nguyên nhân là bài kiểm cửa sổ trượt trong `scheduler_test.go` ban đầu dùng điều kiện `times[right]-times[left] > rateLimitWindow` (đóng ở biên), lệch với ngữ nghĩa `ZREMRANGEBYSCORE key 0 now-window` thật của spec §7.3 (biên đúng bằng window bị LOẠI, tức cửa sổ nửa-mở). Đã sửa điều kiện thành `>=` (bản đã dán ở Step 1 phía trên đã là bản sửa) — không đổi `scheduleSafe`. Đây là lỗi ở bài kiểm, không phải ở thuật toán lập lịch.

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/shadow/trafficgen/... -run TestSchedule -v` và `go test ./test/shadow/trafficgen/... -run TestIPForIndex -v`
Expected:
```
=== RUN   TestSchedule_TongSoRequestDungN
--- PASS: TestSchedule_TongSoRequestDungN (0.00s)
=== RUN   TestSchedule_PhuDuBienThe
--- PASS: TestSchedule_PhuDuBienThe (0.00s)
=== RUN   TestSchedule_KhongVuotNhipThamSoKhacNghiet
--- PASS: TestSchedule_KhongVuotNhipThamSoKhacNghiet (0.00s)
=== RUN   TestSchedule_KhongVuotNhipThamSoRunbook
--- PASS: TestSchedule_KhongVuotNhipThamSoRunbook (0.00s)
=== RUN   TestSchedule_RpsDuocTonTrongKhiKhongTacNghen
--- PASS: TestSchedule_RpsDuocTonTrongKhiKhongTacNghen (0.00s)
=== RUN   TestSchedule_TatDinh
--- PASS: TestSchedule_TatDinh (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	0.007s
=== RUN   TestIPForIndex_TatDinhVaKhacNhau
--- PASS: TestIPForIndex_TatDinhVaKhacNhau (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	0.005s
```

---

#### Bước 3 — `main.go`: bắn thật + test end-to-end

- [ ] **Step 1: Viết test đỏ**

Tạo `test/shadow/trafficgen/e2e_test.go`:

```go
package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestRun_BanThatQuaHttptestServer là test end-to-end nhỏ (HOP-DONG task 18):
// dựng một httptest.Server đóng vai shadowproxy, gọi Run với -rps CAO để
// toàn bộ lịch bắn gần như đồng thời (test chạy nhanh), rồi kiểm: đúng tổng
// số request server nhận được, XFF đúng theo từng người dùng ảo (mỗi -ips
// địa chỉ khác nhau), và có request HEAD thật (không bị proxy Go âm thầm
// đổi thành GET).
func TestRun_BanThatQuaHttptestServer(t *testing.T) {
	var mu sync.Mutex
	soLuong := 0
	xff := map[string]int{}
	soHead := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		soLuong++
		xff[r.Header.Get("X-Forwarded-For")]++
		if r.Method == http.MethodHead {
			soHead++
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	const n = 60
	const ips = 5
	var out strings.Builder
	counts, err := Run(srv.URL, "categories-tree", n, 1000, ips, srv.Client(), &out)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if soLuong != n {
		t.Fatalf("server nhận %d request, muốn %d", soLuong, n)
	}
	if len(xff) != ips {
		t.Fatalf("thấy %d giá trị X-Forwarded-For khác nhau, muốn đúng %d (bằng -ips)", len(xff), ips)
	}
	for ip, soLan := range xff {
		if !strings.HasPrefix(ip, "10.") {
			t.Errorf("XFF %q không đúng định dạng 10.<a>.<b>.<c>", ip)
		}
		if soLan == 0 {
			t.Errorf("IP %q không nhận request nào", ip)
		}
	}
	if soHead == 0 {
		t.Fatal("không thấy request HEAD nào — biến thể head chưa được bắn")
	}
	if counts[http.StatusOK] != n {
		t.Fatalf("tổng kết status 200 = %d, muốn %d", counts[http.StatusOK], n)
	}
	if out.Len() == 0 {
		t.Fatal("Run không in gì ra out — thiếu tổng kết theo status")
	}
}

// TestRun_KhongCoKichBan khoá thông điệp lỗi khi -route trỏ tới kịch bản
// không tồn tại trong catalog — người vận hành gõ sai tên phải biết ngay,
// không im lặng bắn 0 request.
func TestRun_KhongCoKichBan(t *testing.T) {
	var out strings.Builder
	_, err := Run("http://localhost:0", "khong-ton-tai", 1, 1, 1, http.DefaultClient, &out)
	if err == nil {
		t.Fatal("muốn lỗi khi -route không có trong catalog, được nil")
	}
}
```

- [ ] **Step 2: Chạy test, thấy đỏ đúng lý do**

Run: `go vet ./test/shadow/trafficgen/...`
Expected: FAIL khi build:
```
# github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen
# [github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen]
vet: test/shadow/trafficgen/e2e_test.go:38:17: undefined: Run
```

- [ ] **Step 3: Cài đặt**

Tạo file mới `test/shadow/trafficgen/main.go`, toàn bộ nội dung:

```go
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

func main() {
	proxy := flag.String("proxy", "http://localhost:8000", "địa chỉ shadowproxy")
	route := flag.String("route", "categories-tree", "tên kịch bản trong scenarios_catalog.go (không phải mẫu route trong routes.yaml)")
	n := flag.Int("n", 300, "tổng số request bắn")
	rps := flag.Int("rps", 2, "số request mỗi giây")
	ips := flag.Int("ips", 20, "số người dùng ảo — mỗi người một X-Forwarded-For cố định")
	flag.Parse()

	client := &http.Client{Timeout: 30 * time.Second}
	if _, err := Run(*proxy, *route, *n, *rps, *ips, client, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "trafficgen:", err)
		os.Exit(1)
	}
}

// Run tra catalog theo routeName, dựng lịch bắn bằng Schedule (hàm thuần,
// scheduler.go), rồi bắn thật qua client — mỗi request đúng thời điểm tương
// đối đã lập lịch, tính từ lúc Run bắt đầu. In tổng kết theo status ra out
// và trả lại cho gọi tiếp (test dùng để kiểm thêm mà không phải parse out).
func Run(proxyURL, routeName string, n, rps, ips int, client *http.Client, out io.Writer) (map[int]int, error) {
	sc, ok := catalog[routeName]
	if !ok {
		return nil, fmt.Errorf("không có kịch bản %q trong catalog (xem scenarios_catalog.go)", routeName)
	}
	reqs := Schedule(sc, n, rps, ips)

	var mu sync.Mutex
	counts := make(map[int]int)
	loiTransport := 0

	var wg sync.WaitGroup
	start := time.Now()
	for _, r := range reqs {
		wg.Add(1)
		go func(sr ScheduledRequest) {
			defer wg.Done()
			if wait := time.Until(start.Add(sr.At)); wait > 0 {
				time.Sleep(wait)
			}
			status, err := banMotRequest(client, proxyURL, sr)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				loiTransport++
				return
			}
			counts[status]++
		}(r)
	}
	wg.Wait()

	fmt.Fprintf(out, "trafficgen: kịch bản %q, %d request, %d lỗi transport\n", routeName, n, loiTransport)
	statuses := make([]int, 0, len(counts))
	for s := range counts {
		statuses = append(statuses, s)
	}
	sort.Ints(statuses)
	for _, s := range statuses {
		fmt.Fprintf(out, "  %d: %d\n", s, counts[s])
	}
	return counts, nil
}

// banMotRequest dựng và gửi đúng MỘT request theo ScheduledRequest: XFF của
// người dùng ảo phụ trách nó, cộng header riêng của biến thể (Authorization,
// If-None-Match, ...). Trả status code, hoặc lỗi nếu request không gửi được
// (transport lỗi — không tính vào tổng kết theo status).
func banMotRequest(client *http.Client, proxyURL string, sr ScheduledRequest) (int, error) {
	u := proxyURL + sr.Variant.Path
	if sr.Variant.Query != "" {
		u += "?" + sr.Variant.Query
	}
	req, err := http.NewRequest(sr.Variant.Method, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Forwarded-For", sr.IP)
	for k, vs := range sr.Variant.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}
```

- [ ] **Step 4: Chạy test, thấy xanh**

Run: `go test ./test/shadow/trafficgen/... -v -count=1`
Expected:
```
=== RUN   TestRun_BanThatQuaHttptestServer
--- PASS: TestRun_BanThatQuaHttptestServer (0.06s)
=== RUN   TestRun_KhongCoKichBan
--- PASS: TestRun_KhongCoKichBan (0.00s)
=== RUN   TestCatalog_CategoriesTreeCoDuBienThe
--- PASS: TestCatalog_CategoriesTreeCoDuBienThe (0.00s)
=== RUN   TestVariant_PathKeyBoQuaQueryVaGiuDauCham
--- PASS: TestVariant_PathKeyBoQuaQueryVaGiuDauCham (0.00s)
=== RUN   TestSchedule_TongSoRequestDungN
--- PASS: TestSchedule_TongSoRequestDungN (0.00s)
=== RUN   TestSchedule_PhuDuBienThe
--- PASS: TestSchedule_PhuDuBienThe (0.00s)
=== RUN   TestSchedule_KhongVuotNhipThamSoKhacNghiet
--- PASS: TestSchedule_KhongVuotNhipThamSoKhacNghiet (0.00s)
=== RUN   TestSchedule_KhongVuotNhipThamSoRunbook
--- PASS: TestSchedule_KhongVuotNhipThamSoRunbook (0.00s)
=== RUN   TestSchedule_RpsDuocTonTrongKhiKhongTacNghen
--- PASS: TestSchedule_RpsDuocTonTrongKhiKhongTacNghen (0.00s)
=== RUN   TestSchedule_TatDinh
--- PASS: TestSchedule_TatDinh (0.00s)
=== RUN   TestIPForIndex_TatDinhVaKhacNhau
--- PASS: TestIPForIndex_TatDinhVaKhacNhau (0.00s)
PASS
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	0.069s
```

(Đã chạy thêm `go test ./test/shadow/trafficgen/... -race -v`: cùng 11 test PASS, không phát hiện race — đáng chạy vì `main.go` bắn request bằng goroutine, `Run` dùng `sync.Mutex` bảo vệ `counts`/`loiTransport`.)

---

- [ ] **Step 5: Cổng + commit**

```bash
gofmt -l test/shadow/trafficgen/*.go   # phải rỗng; nếu không, gofmt -w rồi chạy lại
go build ./... && make lint && make test
```
Expected (lần chạy thật trên đầu nhánh, sau khi có đủ 6 file trên):
```
go vet ./...
./scripts/lint-no-time-now.sh
OK: không có time.Now() lạc chỗ
go test ./... -short
ok  	github.com/ddevtk/flash-sale-golang/cmd/api	...
?   	github.com/ddevtk/flash-sale-golang/cmd/shadowproxy	[no test files]
...
ok  	github.com/ddevtk/flash-sale-golang/internal/proxy	...
ok  	github.com/ddevtk/flash-sale-golang/test/arch	...
ok  	github.com/ddevtk/flash-sale-golang/test/contract	...
ok  	github.com/ddevtk/flash-sale-golang/test/integration	...
ok  	github.com/ddevtk/flash-sale-golang/test/shadow/trafficgen	0.068s
```

**Ghi chú quan trọng cho implementer:** `scripts/lint-no-time-now.sh` chỉ quét thư mục `internal` và `cmd` (đọc script để xác nhận: `for d in internal cmd`) — KHÔNG quét `test/`. `main.go` ở trên gọi `time.Now()` trực tiếp (dòng `start := time.Now()`), điều này CỐ Ý và AN TOÀN với gate hiện tại, vì task 18 yêu cầu package này chỉ dùng thư viện chuẩn (không được import `internal/platform/clock`, thứ sẽ phá vỡ ràng buộc "chỉ stdlib"). Đừng "sửa" chỗ này để gọi `clock.NowUTC()` — làm vậy sẽ vi phạm chính yêu cầu "chỉ dùng stdlib" của task 18.

```bash
git add test/shadow/trafficgen/scenarios_catalog.go test/shadow/trafficgen/scenarios_catalog_test.go test/shadow/trafficgen/scheduler.go test/shadow/trafficgen/scheduler_test.go test/shadow/trafficgen/main.go test/shadow/trafficgen/e2e_test.go
git commit -m "feat(shadow): thêm test/shadow/trafficgen sinh traffic ẩn danh cho categories-tree" \
  -m "Task 18 (spec §10.2): công cụ CLI đứng ngoài api/shadowproxy, chỉ dùng thư viện chuẩn, bắn request qua shadowproxy để so NestJS với Go." \
  -m "Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>" \
  -m "Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc"
```

---

### Task 19: Sổ sai khác, nhật ký cắt route, ADR-004, phiên shadow

Task cuối của lát 1a:
- Tạo `docs/intentional-diffs.md` (spec §10.5) và `docs/cutover-log.md` (spec §10.4).
- Đưa ADR-004 về đúng hiện trạng sau Task 11–13 và Task 5: luật 5 có kiểu, luật 9 trên `go list -deps`, luật 10 sáu override, luật cờ mirror, các khoảng trống đã đóng, trạng thái §8.
- Chạy **phiên shadow** theo runbook §10.3 để lấy bằng chứng DoD §10.6 mục 5.

**Files:**
- Create: `docs/intentional-diffs.md`
- Create: `docs/cutover-log.md`
- Modify: `docs/adr/004-bo-cuc-thu-muc.md` (§5 luật 5, 9, 10 + luật 11 mới; khoảng trống; "Ai ép luật nào"; §6 dòng `GET /health/`; §8)

**Interfaces:**
- Consumes:
  - `go run ./test/shadow/trafficgen -proxy … -route categories-tree -n … -rps … -ips …` (Task 18);
  - `go run ./test/shadow/report -in … -since <RFC3339> -require "<rule>" -min <n>`: exit 0 khi đạt, 1 khi chưa đạt ngưỡng, 2 khi dùng sai (Task 10);
  - `cmd/shadowproxy` với env `ROUTES_FILE`, `NEST_UPSTREAM`, `GO_UPSTREAM`, `PROXY_PORT`, `SHADOW_MIRROR_SECRET` (Task 7, 9);
  - `routes.yaml` có `GET /api/v1/categories/tree → shadow` (Task 16).
- Produces: hai file docs ở trên, được các lát sau và PR cắt route cập nhật.

- [ ] **Step 1: Tạo `docs/intentional-diffs.md`**

````markdown
# Sai khác có chủ đích (Go so với NestJS)

Hợp đồng HTTP với NestJS/frontend đóng băng (spec gốc §7.8). Mỗi dòng dưới đây là một chỗ Go **cố ý** trả khác NestJS, hoặc khác mà không thể hay không nên khớp. Không có dòng ở đây thì một sai khác là **lỗi của Go**: sửa Go, không sửa golden.

Quy tắc:
- Thêm một dòng là một **quyết định**. Phải ghi lý do, và ghi "Xem lại khi" (điều kiện buộc phải xét lại).
- Mã `ID-<nnn>` không bao giờ dùng lại. Dòng hết hiệu lực thì ghi "ĐÃ ĐÓNG <ngày> — <lý do>" vào cột Lý do, không xoá.
- Khác với `docs/ignore-list.md`: ignore list che một **đường JSON** khỏi differ, còn file này ghi **hành vi**.

| Mã | Phạm vi | NestJS | Go / proxy | Lý do | Xem lại khi |
|---|---|---|---|---|---|
| ID-001 | mọi GET đã cắt | ETag weak, trả 304 khi `req.fresh` | không phát ETag, luôn 200 | byte JSON hai bên khác nhau nên không tái tạo được ETag; API không đặt `Cache-Control` (spec SP1 S5) | FE bắt đầu dựa vào cache HTTP |
| ID-002 | mọi route qua proxy | `%xx` hỏng trong path: 400 `Failed to decode param '<raw>'` (envelope JSON) | net/http trả 400 `text/plain` `400 Bad Request` lúc parse, ở **mọi mode** | proxy không nhận được request để chuyển tiếp (khảo sát KS-R15) | có yêu cầu giữ envelope cho ca này |
| ID-003 | route đã cắt | Express không phân biệt hoa thường khi so route | `Table` và chi phân biệt, nên biến thể hoa về Nest, hoặc 404 khi đã tắt Nest | FE luôn dùng chữ thường | trước khi tắt Nest |
| ID-004 | `OPTIONS` | Nest trả preflight | `Table` so method, nên preflight luôn về Nest | Go đã có `middleware.CORS` nhưng chưa kiểm khi thiếu Nest | trước khi tắt Nest |
| ID-005 | rate limit | không có XFF: subject là `::ffff:a.b.c.d` | `a.b.c.d` | chỉ gặp ở dev; prod luôn có XFF từ ingress (spec SP1 §7.2) | đổi topology |
| ID-006 | route `Protected` | JWT gặp Redis lỗi: 401 `Token không hợp lệ` | 500 | R-35 của SP0: sự cố Redis không phải "không có phiên"; trả 401 sẽ đẩy mọi người dùng vào luồng refresh hoặc đăng xuất hàng loạt mỗi khi Redis chập chờn | — |
| ID-007 | route đang `shadow` | client có thể nhận 304 | client luôn nhận 200 đủ thân | proxy gỡ `If-None-Match`/`If-Modified-Since` để so được (P4) | tự hết khi route rời shadow |
| ID-008 | Redis sập: mọi route qua RateLimit (kể cả `/health/*`, `/metrics`) và `/health/ready` | ioredis thử lại (`maxRetriesPerRequest` mặc định 20), nên request treo lâu. Đo ở `/health/ready`: 500 sau khoảng **43 giây** | go-redis thử lại theo mặc định: khoảng 1,7 giây trong test; `/health/ready` trả 500 trong tối đa 5 giây | status và body khớp (golden `health-ready-redis-down`, nguồn probe Task 14); chỉ độ trễ khác. Probe readiness có timeout ngắn sẽ thấy Nest timeout thay vì 500 | cắt `/health/*` sang Go, hoặc chỉnh timeout Redis
| ID-009 | mọi response JSON của Go | `JSON.stringify` không escape `<`, `>`, `&` | `json.Marshal` escape thành `\u003c`, `\u003e`, `\u0026` (`internal/platform/httpx/envelope.go`) | sau khi parse JSON thì hai bên bằng nhau, nên differ và golden (so có cấu trúc) đều khớp; chỉ byte khác. Tên category có thể chứa `&` | có consumer so byte, hoặc trước khi tắt Nest (cân nhắc `SetEscapeHTML(false)`) |
````

- [ ] **Step 2: Tạo `docs/cutover-log.md`**

````markdown
# Nhật ký cắt route (strangler)

Mỗi lần đổi mode một route trong `routes.yaml` (sang `go`, hoặc về `nest` khi rollback) là **một PR riêng**, đổi **đúng một dòng** `routes.yaml` và thêm **đúng một dòng** vào bảng dưới (spec gốc §6.6, spec SP1 §10.4).

Cột số liệu chép từ `go run ./test/shadow/report -since <mốc phiên> -require "<rule>" -min 200` của phiên shadow đạt ngưỡng: match ≥ 200, diff = 0, go_error = 0. Cột "skip" là tổng `skip_429` + `skip_304`. Output đầy đủ của report dán vào PR.

Rollback: revert đúng dòng `routes.yaml`, rồi `kill -HUP <pid shadowproxy>`, rồi thêm một dòng mới ở đây với Mode `go → nest` và lý do.

| Ngày | Route | Mode | match | diff | diff_volatile | skip | go_error | PR | Ghi chú |
|---|---|---|---|---|---|---|---|---|---|
````

- [ ] **Step 3: Cập nhật ADR-004 bằng script có kiểm khớp**

Mỗi cặp dưới đây thay **đúng một** đoạn đang có. Script dừng (exit ≠ 0) nếu một đoạn cũ không khớp đúng một lần, nghĩa là ADR đã bị sửa khác đi. Khi đó đọc lại đoạn đó và sửa tay theo cùng ý.

```bash
python3 - <<'PY'
from pathlib import Path
p = Path('docs/adr/004-bo-cuc-thu-muc.md')
s = p.read_text(encoding='utf-8')
thay = [
 # §5 luật 5: thêm mức kiểu
 ("5. Handler không chạm DB. `test/arch` ép ở mức import: `handler*.go` không import `database/sql`, hệ pgx của jackc, `internal/platform/pg` hay package sqlc `*db`.",
  "5. Handler không chạm DB. `test/arch` ép ở hai mức:\n"
  "   - **Import:** `handler*.go` không import `database/sql`, hệ pgx của jackc, `internal/platform/pg` hay package sqlc `*db`.\n"
  "   - **Kiểu** (luật `L5-kieu`, từ SP1 lát 1a): `go/types`, với importer `\"gc\"` đọc export data của `go list -deps -export`, bắt mọi định danh trong `handler*.go` có object hoặc kiểu thuộc các package đó. Luật này bắt cả khi handler đi qua field của struct khai ở file khác, ví dụ `h.d.Pool.Exec(…)`. Không dùng importer `\"source\"`, vì riêng `internal/health` đã mất 2 phút 59 giây."),
 # "Ba luật bổ sung" -> "Bốn luật bổ sung"
 ("Ba luật bổ sung, cũng do `test/arch` ép:",
  "Bốn luật bổ sung, cũng do `test/arch` ép:"),
 # §5 luật 9: R-12
 ("lỗi hạ tầng hay bug nghiệp vụ không được kéo chết nó.",
  "lỗi hạ tầng hay bug nghiệp vụ không được kéo chết nó. Từ SP1 lát 1a (R-12), luật duyệt cả bao đóng qua package **ngoài** module (dữ liệu `go list -deps`), nên driver bị kéo vào gián tiếp qua thư viện ngoài cũng đỏ. Ví dụ: `pgx-google-uuid` kéo theo `pgx/v5/pgtype`."),
 # §5 luật 10: sáu override + luật 11 mới
 ("10. 4 override kiểu ở cấp gốc `sqlc.yaml` (numeric → `decimal.Decimal`/`decimal.NullDecimal`, uuid → `uuid.UUID`/`*uuid.UUID`) phải còn đúng như vậy, và không mục `sql[]` nào",
  "10. **6 override** kiểu ở cấp gốc `sqlc.yaml` phải còn đúng như vậy:\n"
  "    - numeric → `decimal.Decimal`/`decimal.NullDecimal`;\n"
  "    - uuid → `uuid.UUID`/`*uuid.UUID`;\n"
  "    - timestamp → `time.Time`/`*time.Time`, từ SP1 lát 1a. Override nullable của timestamp phải viết **dạng object** `{import, type, pointer: true}`, vì với sqlc v1.31.1 dạng chuỗi `\"*time.Time\"` sinh ra `**time.Time`.\n\n"
  "    Không mục `sql[]` nào"),
 ("Code sqlc sinh cũng không được chứa `pgtype.UUID`/`pgtype.Numeric`. Nhưng với `omit_unused_structs` và query duy nhất là `SELECT 1`, hiện không cột uuid/numeric nào được sinh: xoá cả khối override thì `make sqlc` ra y hệt. Vì vậy luật cấm pgtype chỉ bắt được override hỏng từ khi có query đầu tiên chạm cột uuid/numeric; trước đó, phần đọc `sqlc.yaml` là thứ duy nhất có răng.",
  "Code sqlc sinh cũng không được chứa `pgtype.UUID`/`pgtype.Numeric`/`pgtype.Timestamp` (so nguyên từ, để `pgtype.Timestamptz` không bị bắt nhầm), hay con trỏ kép `**`. Với `omit_unused_structs`, luật cấm kiểu trong code sinh chỉ có răng từ khi có query chạm cột kiểu đó. Trước lúc đó, phần đọc `sqlc.yaml` là thứ duy nhất có răng.\n"
  "11. Chỉ `internal/platform/middleware`, `internal/platform/obs`, `internal/platform/ratelimit` và `cmd/api` được import `internal/platform/mirror`, **kể cả trong file `_test.go`** (spec SP1 §4.3). Lý do: cờ mirror là cách duy nhất để Go chạy khác đi giữa shadow và thật. Nếu nó được đọc ở chỗ không ai ngờ, \"0 diff\" không còn chứng minh được gì."),
 # Khoảng trống: luật 5 chỉ import -> đã đóng
 ("- **Truy cập DB trong code Go chỉ được kiểm qua import; SQL trong code Go không được quét.**",
  "- **SQL trong code Go không được quét.**"),
 ("  - Luật 5 chỉ kiểm IMPORT của file `handler*.go`. Handler vẫn gọi được pool qua field của một struct khai ở file khác mà không import gì: `h.d.Pool.Exec(ctx, \"DELETE FROM catalog.products\")` trong `handler.go`, với `Deps` (có `*pgxpool.Pool`) khai ở `module.go`, vẫn build xanh và `test/arch` xanh.\n",
  "  - Đã đóng ở SP1 lát 1a: luật 5 **mức kiểu** (`L5-kieu`) bắt `h.d.Pool.Exec(…)` đi qua field của struct khai ở file khác.\n"),
 ("  - Việc BẮT BUỘC trước handler đầu tiên của SP1: kiểm có kiểu (`go/types`, importer `\"source\"`, chỉ stdlib — không thêm dependency) để bắt handler chạm kiểu pgx/pool qua bất kỳ đường nào, HOẶC thiết kế để handler chỉ giữ interface service (không giữ struct có pool) và ép thiết kế đó bằng máy.\n",
  ""),
 # Khoảng trống: (c) theo tên file -> theo method sinh
 ("nhưng TRONG một context lại suy chủ module từ TÊN FILE `.sql` và tin theo quy ước đặt tên. Ép \"một module chỉ được gọi method sinh từ đúng file query của mình\" là việc BẮT BUỘC khi SP1 thêm query thật đầu tiên.",
  "và TRONG một context, từ SP1 lát 1a, ép theo **method sinh**: module X chỉ được gọi method sqlc sinh từ `db/query/<ctx>/X[_<chủ đề>].sql`. Luật kiểm theo tên trên AST, nên có thể báo nhầm khi một method viết tay trùng tên với method sinh của module khác trong cùng context."),
 # Khoảng trống: danh sách module -> đã đóng
 ("- Danh sách module chưa đóng: luật `ownership` (b) chỉ kiểm `owner`/`writers`/`readers` đúng dạng `<ctx>/<module>` và context có thật, không kiểm module có tồn tại. Gõ nhầm (vd `catalog/prodcut`) chỉ lộ ra khi query đầu tiên của module đó bị luật (c) từ chối.",
  "- Danh sách module đã đóng từ SP1 lát 1a (`moduleADR004` trong `test/arch/policy_test.go`): gõ nhầm `owner`/`writers`/`readers` sẽ đỏ ngay. Danh sách chưa bị ép khớp với thư mục thật, vì module tương lai được khai trước."),
 # Ai ép luật nào
 ("Các luật 1, 3, 4, 5 (mức import), 8, 9, 10, luật bố cục",
  "Các luật 1, 3, 4, 5 (mức import và mức kiểu), 8, 9, 10, 11, luật bố cục"),
 # §6: health
 ("- **`GET /health/`:** giữ `r.Route(\"/health\")` như hiện tại cho tới khi xong P5 (trailing slash).",
  "- **`GET /health`:** P5 (`StripSlashes`) đã xong ở SP1 lát 1a. Từ đó health mount bằng đường dẫn đầy đủ như mọi module, và đi qua `guard.Public()` (rate limit) như Nest."),
 # §8: trạng thái
 ("1. **Kiểm luật 5 có kiểu** — trước handler đầu tiên: `go/types` với importer `\"source\"` (chỉ stdlib) bắt handler chạm kiểu pgx/pool qua bất kỳ đường nào; hoặc thiết kế handler chỉ giữ interface service và ép điều đó bằng máy.",
  "1. **Kiểm luật 5 có kiểu** — trước handler đầu tiên. **XONG ở SP1 lát 1a (Task 11):** luật `L5-kieu`, dùng `go/types` với importer `\"gc\"` trên export data. Importer `\"source\"` mất 2 phút 59 giây cho riêng `internal/health`."),
 ("không chỉ suy chủ từ tên file.",
  "không chỉ suy chủ từ tên file. **XONG ở SP1 lát 1a (Task 12).**"),
 ("— trước SQL dựng động đầu tiên.",
  "— trước SQL dựng động đầu tiên. Chưa làm, để SP1 lát 1c."),
 ("để gõ nhầm `owner`/`writers`/`readers` đỏ ngay.",
  "để gõ nhầm `owner`/`writers`/`readers` đỏ ngay. **XONG ở SP1 lát 1a (Task 12).**"),
 ("(job hiện chỉ có `postgres` và `redis`).",
  "(job hiện chỉ có `postgres` và `redis`). Không kích hoạt trong SP1, vì read path không dùng MQ."),
]
for cu, moi in thay:
    n = s.count(cu)
    if n != 1:
        raise SystemExit(f"đoạn cũ khớp {n} lần (cần đúng 1): {cu[:80]!r}")
    s = s.replace(cu, moi)
p.write_text(s, encoding='utf-8')
print(f"đã thay {len(thay)} đoạn")
PY
```

Expected: `đã thay 17 đoạn`


- [ ] **Step 4: Kiểm tài liệu**

Run:
```bash
grep -c '^| ID-0' docs/intentional-diffs.md
grep -c 'XONG ở SP1 lát 1a' docs/adr/004-bo-cuc-thu-muc.md
go build ./... && make lint && make test
```
Expected: `9`, rồi `3`, rồi cổng xanh.

- [ ] **Step 5: Commit**

```bash
git add docs/intentional-diffs.md docs/cutover-log.md docs/adr/004-bo-cuc-thu-muc.md
git commit -m "docs(sp1): sổ sai khác có chủ đích, nhật ký cắt route, ADR-004 theo lát 1a" \
  -m "intentional-diffs.md ID-001..ID-009 (spec SP1 §10.5 + độ trễ khi Redis sập + escape HTML); cutover-log.md; ADR-004: luật 5 mức kiểu, luật 9 trên go list -deps, luật 10 sáu override, luật 11 cờ mirror, khoảng trống đã đóng, §8 đánh dấu." \
  -m "Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01NoJmpDWMkxEzFNzPYmWQGc"
```

- [ ] **Step 6: Phiên shadow (CẦN CHỦ DỰ ÁN BẬT NESTJS)**

Điều kiện: NestJS chạy ở `:8100`, cùng hạ tầng dev (Postgres, PgBouncer, Redis). Agent **không** tự khởi động NestJS hay container; nếu `:8100` chưa nghe thì dừng lại và hỏi chủ dự án. Kiểm:

```bash
node -e 'fetch("http://localhost:8100/api/v1/health/live").then(r=>console.log(r.status)).catch(e=>{console.error(e.message);process.exit(1)})'
```
Expected: `200`

Chạy ba tiến trình. Nếu thực thi bằng agent, chạy hai tiến trình đầu ở chế độ nền của công cụ, không dùng `&`:

```bash
# 1) Go api — :8180
set -a && . ./.env && set +a && go run ./cmd/api

# 2) shadowproxy — :8000, cùng bí mật với api
set -a && . ./.env && set +a && ROUTES_FILE=routes.yaml NEST_UPSTREAM=http://localhost:8100 GO_UPSTREAM=http://localhost:8180 PROXY_PORT=8000 go run ./cmd/shadowproxy

# 3) mốc phiên + traffic + báo cáo
MOC=$(date -u +%Y-%m-%dT%H:%M:%SZ); echo "$MOC"
go run ./test/shadow/trafficgen -proxy http://localhost:8000 -route categories-tree -n 300 -rps 2 -ips 20
go run ./test/shadow/report -since "$MOC" -require "GET /api/v1/categories/tree" -min 200 | tee .superpowers/sdd/shadow-report-1a.md
echo "report exit=${PIPESTATUS[0]}"
```

Expected:
- trafficgen chạy khoảng 150 giây; tổng kết theo status gồm 200 (GET và HEAD). Có vài 304 cũng được, vì trafficgen gửi `If-None-Match` giả: Nest chỉ trả 304 khi ETag khớp, mà proxy lại gỡ header này ở mode shadow.
- Bảng report có hàng `GET /api/v1/categories/tree` với **match ≥ 200, diff = 0, go_error = 0**, và `report exit=0`.

Nếu có `diff` hay `go_error`:
- đọc `test/shadow/results.jsonl` (lọc `outcome` khác `match`), tìm dòng log tương ứng ở hai phía bằng `correlationId`;
- **sửa Go**, không sửa golden hay ignore list;
- chạy lại từ bước 3 với mốc mới.

`.superpowers/sdd/` có `.gitignore` riêng chứa `*`, nên báo cáo không bị commit. Nội dung `.superpowers/sdd/shadow-report-1a.md` được dán vào PR body của lát 1a (DoD §10.6 mục 5).

Dừng hai tiến trình nền sau khi xong.

- [ ] **Step 7: Không commit gì thêm ở bước shadow**

`routes.yaml` giữ tree ở `shadow`. Việc cắt sang `go` là **PR riêng một dòng** sau khi PR 1a merge, và thêm dòng đầu tiên vào `docs/cutover-log.md` (spec §10.4).

---

## Kiểm chứng plan

Plan được soạn theo cách của PR bố cục: code chạy xanh trước, plan chép từ code.

| Nhóm | Task | Nhánh thí nghiệm | Commit |
|---|---|---|---|
| Nền Go | 1–5 | `worktree-agent-ab8bded2e244ab443` | `9bb5345` `4177398` `51f78fc` `f37f6f1` `96284f2` |
| Proxy/differ | 6–10 | `worktree-agent-ac9e19b0316a8f287` | `1fa2b39` `37b5b2e` `76259f0` `2e642b3` `4314f16` |
| Máy ép | 11–13 | `worktree-agent-ac8c0bebc704d0ca7` | `0d6aaa5` `a53cc26` `f7fab6f` |
| Probe health | 14 | `worktree-agent-a5890eb8f8d241258` | `93580ba` |
| Trafficgen | 18 | `worktree-agent-a3b0b0b0dd7ea5264` | `6c4104d` |
| Gộp + catalog + golden | 15–17 | `worktree-agent-adad3828306ae3799` | gộp 5 nhánh trên, không xung đột; rồi `b1d9e53` `0bf3827` `e7d1677` |

Kết quả trên cây gộp (HEAD `e7d1677`):
- `go build ./...`, `make lint`, `make test`: xanh.
- `env -u RUN_CROSS_BACKEND make test-int` (phủ cả `./cmd/...`): 349 PASS, 2 SKIP. Hai test skip là test xuyên backend (NestJS tắt) và `TestGoldenFixture_ReplayRouterThat` (chưa có golden kèm fixture thật).
- `make sqlc-drift`: exit 0.

Mỗi nhóm kiểm bằng máy rằng các khối "Thay/Bằng" của mình, áp tuần tự lên trạng thái trước task, ra đúng từng byte file đã commit. Các test mới đều đã được thử đột biến (gài lỗi) để chắc chúng đỏ đúng chỗ. Cỗ máy golden kèm fixture (Task 17) đã chạy xanh với hai bộ golden **tạm**, rồi bộ tạm được xoá và không commit:
- 3 category viết tay;
- 18 category dev thật, body sinh từ `getTree()` thật qua Express 5.

Golden thật của tree chụp ở Task 17 Phần B, khi NestJS chạy.

## Sau khi xong

1. PR lát 1a (nhánh `sp1a` → `master`). PR body gồm:
   - tóm tắt;
   - bảng report của phiên shadow (Task 19 Step 6);
   - danh sách sai khác ID-001..ID-009;
   - các điểm "Ghi chú xuyên suốt" ở trên.
2. Sau khi merge: **PR riêng một dòng** đổi `GET /api/v1/categories/tree` sang `go`, thêm dòng đầu tiên vào `docs/cutover-log.md`.
3. Trước plan lát 1b: bổ sung mục chi tiết 1b vào spec SP1 và xin duyệt (spec §0). Mang theo các rủi ro đã biết cho 1b:
   - `StripSlashes` đặt `RoutePath` từ path đã decode (`%2F` kèm `/` cuối);
   - Go không log nguyên nhân của 500 ở `/health/ready`.
