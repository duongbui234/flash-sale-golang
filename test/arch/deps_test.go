package arch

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
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Test kiến trúc ép các luật ADR-004 §5 mà compiler KHÔNG ép (xem
// rules_test.go). Chạy trong `go test ./... -short`, tức cả CI job `unit`:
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
//     luật mức FILE (L5, L6, bo-cuc), thứ go list không cung cấp. Lượt quét
//     còn gánh hai việc nữa:
//     - Đọc cả file bị build tag loại trừ, rồi gộp import của chúng vào
//     package: một file `//go:build integration` import sai vẫn bị bắt.
//     - Làm cache của `go test` ĐÚNG. go test cache kết quả theo các file và
//     thư mục mà CHÍNH tiến trình test mở; những gì tiến trình con `go list`
//     đọc thì nó không thấy. Không có lượt quét, thêm một package vi phạm mới
//     rồi chạy lại `go test ./...` có thể nhận "(cached) ok" cũ. Lượt quét
//     mở mọi thư mục và mọi file .go của module, nên mọi thay đổi đều làm
//     hỏng cache.
//
//  3. `go list -deps` có đích hẹp, cho hai việc mà (1) không làm được:
//     - `./cmd/shadowproxy`: bao đóng ĐẦY ĐỦ của proxy, gồm package NGOÀI
//     module (Repo.DepsNgoai) — driver có thể bị một thư viện ngoài kéo vào
//     (R-12). ~190 package, ~0,05 s.
//     - `-export` trên mọi package (file không _test.go) dưới internal/ và
//     cmd/: export data cho go/types — kiểu mà handler dùng (L5-kieu, ADR-004
//     §8.1) và xuất xứ chữ SQL ở sink DB (L6-sql, spec SP1 §12.2). Vì sao
//     không dùng importer "source": xem napKieu.

// TestKienTruc_RepoThat chạy mọi luật trên chính repo này.
func TestKienTruc_RepoThat(t *testing.T) {
	t.Parallel() // ba test gọi go list chạy song song: tổng thời gian ≈ test chậm nhất
	goc, err := timGocModule()
	if err != nil {
		t.Fatal(err)
	}
	r, loiNap, err := napRepo(goc)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range loiNap {
		t.Errorf("nạp repo: %s", l)
	}
	kiemKhongRong(t, r)
	for _, v := range KiemTra(r, policyADR004()) {
		t.Error(v)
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
	// L6-sql: go/types phải thật sự thấy sink DB trên repo thật. Lúc viết luật
	// (SP1 lát 1c.1) có 19: 15 lời gọi q.db.Query/QueryRow do sqlc sinh, 3 ở
	// internal/platform/pg/selftest.go, 1 ở internal/platform/pg/lock.go; Task 8
	// thêm 1 ở internal/catalog/review/store_dynamic.go (s.db.Query) ⇒ 20; lát
	// 1c.2 Task 3 thêm 1 ở internal/catalog/productview/store_dynamic.go
	// (r.db.Query của Reader.FindAllCursor) ⇒ 21; lát 1d.1 thêm 2 mà không
	// nâng sàn (q.db.Query của ListPopularQueries do sqlc sinh, QueryRow kiểm
	// TimeZone của selftest.go) ⇒ 23; lát 1d.2 Task 3 thêm 1 ở
	// internal/search/store_dynamic.go (db.Query của storeFTS.timFTS) ⇒ 24;
	// lát 1d.2 Task 4 thêm 1 (q.db.Exec của InsertSearchLog do sqlc sinh) ⇒
	// 25; lát 2a Task 7 thêm 1 (q.db.Exec của GhiAudit do sqlc sinh) ⇒ 26;
	// lát 2a Task 8 thêm 1 (q.db.Query của KhoaQuyenCuaRole do sqlc sinh) ⇒
	// 27; lát 2a Task 9 thêm 1 (q.db.QueryRow của UserTheoID do sqlc sinh) ⇒
	// 28. Thấy ít hơn = loader hỏng, luật xanh vì mù. Con số chỉ được TĂNG
	// khi thêm code.
	// Chỉ đếm LoaiSink: chỗ chữ SQL đi vào squirrel (LoaiSquirrel) và
	// .Limit()/.Offset() (LoaiLimit) cũng nằm trong f.SQL, nhưng phần
	// store_dynamic.go có chốt riêng theo từng file (kiemStoreDynamic).
	const soSinkToiThieu = 28
	soSink := 0
	for _, f := range r.Files {
		if !laFileXetSQL(f.Rel) {
			continue
		}
		for _, s := range f.SQL {
			if s.Loai == LoaiSink {
				soSink++
			}
		}
	}
	if soSink < soSinkToiThieu {
		t.Errorf("go/types chỉ thấy %d sink DB, muốn ≥ %d — luật L6-sql đang mù", soSink, soSinkToiThieu)
	}
	t.Logf("L6-sql: go/types thấy %d sink DB", soSink)
	// L6-sql, luật khởi tạo generic với kiểu squirrel (lượt vá hẹp sau
	// re-review 1c.1): Info.Instances phải thật sự được ghi. Code production
	// (không _test.go, ngoài test/) có 17 lời khởi tạo generic lúc viết luật
	// (slices.SortFunc/Contains/Clone…, cmp.Compare, atomic.Pointer); thấy ít
	// hơn sàn = Info.Instances không được ghi, luật mù.
	soKhoiTao := 0
	for _, f := range r.Files {
		if laFileXetSQL(f.Rel) {
			soKhoiTao += f.SoKhoiTaoGeneric
		}
	}
	if soKhoiTao < soKhoiTaoGenericToiThieu {
		t.Errorf("go/types chỉ thấy %d lời khởi tạo generic, muốn ≥ %d — Info.Instances không được ghi, luật "+
			"khởi tạo generic với kiểu squirrel đang mù", soKhoiTao, soKhoiTaoGenericToiThieu)
	}
	t.Logf("L6-sql: go/types thấy %d lời khởi tạo generic", soKhoiTao)
	kiemStoreDynamic(t, r)
	// so-huu-dong (ownership_test.go) chạy trên dữ kiện go/types của CHÍNH lượt
	// nạp này, cùng db/schema.sql và db/ownership.yaml thật.
	s, f, _ := napThat(t)
	loi, _ := kiemSoHuuDong(s, f, r.Files)
	baoLoi(t, "so-huu-dong", loi)
}

// soStoreDynamicToiThieu: số file store_dynamic.go (không _test.go, dưới
// internal/) mà repo thật PHẢI có. Lúc viết luật (Task 2 plan 1c.1) là 0: phần
// văn phạm của L6-sql và luật so-huu-dong mới chỉ được chứng minh trên đĩa
// (TestNapRepo_StoreDynamicTrenDia). Task 4 thêm
// internal/platform/pagination/store_dynamic.go (không sink DB, không tên
// bảng: bảng do bên gọi truyền vào) ⇒ 1; Task 8 thêm
// internal/catalog/review/store_dynamic.go (1 sink DB, bảng
// catalog.product_reviews mà module là chủ) ⇒ 2; lát 1c.2 Task 3 thêm
// internal/catalog/productview/store_dynamic.go (1 sink DB, bảng
// catalog.product_view mà module là chủ, CTE o) ⇒ 3; lát 1d.2 Task 3 thêm
// internal/search/store_dynamic.go (1 sink DB, ĐỌC CHÉO catalog.product_view
// với comment cross-read, S45) ⇒ 4. Con số chỉ được TĂNG.
const soStoreDynamicToiThieu = 4

// soKhoiTaoGenericToiThieu: sàn số lời khởi tạo generic (Info.Instances) mà
// go/types phải thấy trong code production của repo thật (TestKienTruc_RepoThat).
// Lúc viết luật (lượt vá hẹp sau re-review 1c.1) có 17; sàn thấp hơn để gỡ vài
// lời gọi slices.* không làm đỏ, nhưng 0 (Info.Instances không được ghi) thì đỏ.
const soKhoiTaoGenericToiThieu = 10

// soViTriBangToiThieu: sàn số hằng mà squirrel in ngay sau "FROM "/"JOIN "
// (File.ViTriBang) trên repo thật. Lúc viết luật tên bảng đọc phải có schema
// (S32, lát 1c.2) có 1: From(pg.IdentQuote(schemaReview, tenBangReview)) của
// internal/catalog/review/store_dynamic.go; lát 1c.2 Task 3 thêm 4 ở
// internal/catalog/productview/store_dynamic.go (From của cauPhang, From của
// CTE trong cauCTE, From("o"), Join) ⇒ 5; lát 1d.2 Task 3 thêm 1 ở
// internal/search/store_dynamic.go (From của cauFTS) ⇒ 6. 0 = bộ gom
// viTriBang mù, luật không xét tên bảng trong From/Join của squirrel. Con số
// chỉ được TĂNG.
const soViTriBangToiThieu = 6

// kiemStoreDynamic: chốt không xanh rỗng cho phần store_dynamic.go của L6-sql
// và so-huu-dong trên repo thật — đủ số file, và go/types thật sự thấy chữ
// SQL đi vào squirrel (≥ 1 ChoSQL loại squirrel), hằng chuỗi (≥ 1 HangSQL) và
// tham chiếu hàm/method của squirrel (SoDungSquirrel ≥ 1: chính bộ dò sinh
// LoaiDungSquirrel ở file khác — repo thật không có chỗ dùng squirrel nào ngoài
// store_dynamic.go, nên chỉ file này chứng minh được bộ dò không mù) ở TỪNG
// file. Thiếu = loader mù ở file đó. Cộng chung cả repo: ≥ soViTriBangToiThieu
// hằng ở vị trí FROM/JOIN của squirrel.
func kiemStoreDynamic(t *testing.T, r Repo) {
	t.Helper()
	so, soViTri := 0, 0
	for _, f := range r.Files {
		if path.Base(f.Rel) != fileDynamic || !laFileXetSQL(f.Rel) {
			continue
		}
		so++
		soViTri += len(f.ViTriBang)
		if !slices.ContainsFunc(f.SQL, func(s ChoSQL) bool { return s.Loai == LoaiSquirrel }) {
			t.Errorf("%s: go/types không thấy chữ SQL nào đi vào squirrel — L6-sql mù ở file này", f.Rel)
		}
		if len(f.HangSQL) == 0 {
			t.Errorf("%s: go/types không thấy hằng chuỗi nào — so-huu-dong mù ở file này", f.Rel)
		}
		if f.SoDungSquirrel == 0 {
			t.Errorf("%s: go/types không thấy tham chiếu hàm/method squirrel nào — bộ dò chỗ dùng squirrel "+
				"ngoài %s đang mù", f.Rel, fileDynamic)
		}
	}
	if so < soStoreDynamicToiThieu {
		t.Errorf("thấy %d file %s, muốn ≥ %d — lượt quét hay go/types hỏng", so, fileDynamic, soStoreDynamicToiThieu)
	}
	if soViTri < soViTriBangToiThieu {
		t.Errorf("go/types thấy %d hằng ở vị trí FROM/JOIN của squirrel, muốn ≥ %d — luật tên bảng đọc phải có "+
			"schema (so-huu-dong) mù với From/Join", soViTri, soViTriBangToiThieu)
	}
	t.Logf("L6-sql, so-huu-dong: %d file %s, %d hằng ở vị trí FROM/JOIN của squirrel", so, fileDynamic, soViTri)
}

// kiemKhongRong chặn kiểu hỏng nguy hiểm nhất của một test kiến trúc: xanh vì
// không nạp được gì. Loader hỏng (go list đổi định dạng, lượt quét bỏ sót
// thư mục) sẽ làm mọi luật "không thấy vi phạm". Danh sách dưới đây là những
// thứ chắc chắn có theo ADR-004 §4; đổi cây mà làm nó đỏ thì sửa danh sách.
func kiemKhongRong(t *testing.T, r Repo) {
	t.Helper()
	coPkg := map[string]bool{}
	for _, p := range r.Pkgs {
		coPkg[p.Rel] = true
	}
	for _, rel := range []string{
		"cmd/api", relShadowProxy, relHealth, relProxy,
		"internal/platform/pg", "internal/platform/redis", "internal/platform/mq",
		"test/arch", // chính package này: go list và lượt quét đều phải thấy
	} {
		if !coPkg[rel] {
			t.Errorf("không thấy package %s — loader hỏng hoặc cây đã đổi; luật có thể đang xanh vì không kiểm gì", rel)
		}
	}
	coFile := map[string]bool{}
	for _, f := range r.Files {
		coFile[f.Rel] = true
	}
	for _, rel := range []string{"internal/health/handler.go", "test/arch/deps_test.go"} {
		if !coFile[rel] {
			t.Errorf("lượt quét không thấy %s — luật mức file (L5, L6) có thể đang mù", rel)
		}
	}
}

// TestNapRepo_BatViPhamThatTrenDia chứng minh CẢ ĐƯỜNG ỐNG (go list + lượt
// quét + luật) bắt được vi phạm trên một module thật trên đĩa, rồi xanh lại
// khi gỡ vi phạm. Unit test tổng hợp chỉ chứng minh phần luật; test này chứng
// minh phần nạp dữ liệu không làm luật mù.
func TestNapRepo_BatViPhamThatTrenDia(t *testing.T) {
	t.Parallel()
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
	viet("go.mod", "module example.com/tmp\n\ngo 1.25\n")
	viet("cmd/shadowproxy/main.go", "package main\n\nfunc main() {}\n")
	viet("internal/catalog/internal/catalogdb/db.go", "package catalogdb\n")
	viet("internal/catalog/shop/shop.go", "package shop\n")
	// Hai vi phạm thật: L1 (platform → context) và L5 (handler → *db).
	viet("internal/platform/x/x.go", "package x\n\nimport _ \"example.com/tmp/internal/catalog/shop\"\n")
	viet("internal/catalog/shop/handler.go",
		"package shop\n\nimport _ \"example.com/tmp/internal/catalog/internal/catalogdb\"\n")
	// Hai chỗ lượt quét PHẢI bỏ qua, giống hệt `go list ./...`: thư mục chấm
	// (repo gốc có .claude/worktrees/ chứa nguyên bản sao repo) và module lồng
	// (spike/ sau ADR-004 §3.11). Không bỏ qua ⇒ thêm hai vi phạm L5.
	viet(".claude/worktrees/wt/internal/catalog/shop/handler.go", "package shop\n\nimport _ \"database/sql\"\n")
	viet("spike/go.mod", "module example.com/spike\n\ngo 1.25\n")
	viet("spike/handler.go", "package spike\n\nimport _ \"database/sql\"\n")

	// Policy không ngoại lệ (ngoaiLeADR004 thật cũng rỗng): ngoại lệ thêm vào
	// ADR sau này không được thành "thừa" ở module giả này.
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
	if got, want := luatCua(vs), []string{LuatPlatform, LuatHandler}; !slices.Equal(got, want) {
		t.Fatalf("có vi phạm: luật = %v, muốn %v\n%s", got, want, lietKe(vs))
	}
	for _, can := range []string{"internal/platform/x", "internal/catalog/shop/handler.go"} {
		if !strings.Contains(lietKe(vs), can) {
			t.Errorf("không vi phạm nào chỉ ra %s\n%s", can, lietKe(vs))
		}
	}

	if err := os.RemoveAll(filepath.Join(goc, "internal", "platform", "x")); err != nil {
		t.Fatal(err)
	}
	viet("internal/catalog/shop/handler.go", "package shop\n")
	if vs := nap(); len(vs) != 0 {
		t.Errorf("đã gỡ vi phạm mà vẫn đỏ:\n%s", lietKe(vs))
	}

	// Chứng minh napRepo bắt được thư mục chỉ chứa file //go:build integration
	// (file đó không xuất hiện trong go list): thư mục như vậy nhập sai vẫn bị
	// bắt (luật thấy thư mục qua lượt quét).
	viet("internal/catalog/inttest/inttest_integration_test.go",
		"//go:build integration\n\npackage inttest\n\nimport _ \"example.com/tmp/internal/platform/platformdb\"\n")
	vs = nap()
	if got, want := luatCua(vs), []string{LuatPlatformDB}; !slices.Equal(got, want) {
		t.Fatalf("thư mục build-tag-excluded: luật = %v, muốn %v\n%s", got, want, lietKe(vs))
	}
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

// ---- nạp dữ liệu ----

// goListPkg: đúng các trường xin qua -json=… (thiếu trường ⇒ giá trị rỗng).
type goListPkg struct {
	ImportPath   string
	Name         string
	Imports      []string
	TestImports  []string
	XTestImports []string
	Error        *struct{ Err string }
}

// napRepo dựng Repo cho module có gốc goc. error = không nạp được gì (dừng);
// []string = lỗi từng phần (package lỗi, lượt quét lệch go list) — test báo
// đỏ nhưng vẫn chạy luật trên phần còn lại.
func napRepo(goc string) (Repo, []string, error) {
	module, err := docModule(goc)
	if err != nil {
		return Repo{}, nil, err
	}
	files, err := quetFile(goc)
	if err != nil {
		return Repo{}, nil, fmt.Errorf("quét file: %w", err)
	}
	ds, err := goList(goc)
	if err != nil {
		return Repo{}, nil, err
	}

	// Import theo thư mục, tách file thường / file test, từ lượt quét.
	prod, test := map[string][]string{}, map[string][]string{}
	for _, f := range files {
		d := path.Dir(f.Rel)
		if d == "." {
			d = ""
		}
		if strings.HasSuffix(f.Rel, "_test.go") {
			test[d] = append(test[d], f.Imports...)
		} else {
			prod[d] = append(prod[d], f.Imports...)
		}
	}

	var loi []string
	r := Repo{Module: module, Files: files}
	vaNhan := map[string]bool{}
	for _, g := range ds {
		rel, ok := relTrongModule(module, g.ImportPath)
		if !ok {
			loi = append(loi, "go list trả package ngoài module "+module+": "+g.ImportPath)
			continue
		}
		if g.Error != nil {
			loi = append(loi, g.ImportPath+": "+g.Error.Err)
		}
		_, coProd := prod[rel]
		_, coTest := test[rel]
		if !coProd && !coTest {
			loi = append(loi, "go list thấy package "+g.ImportPath+
				" nhưng lượt quét file không đi qua thư mục đó — luật mức file đang mù chỗ này")
		}
		r.Pkgs = append(r.Pkgs, Pkg{
			Rel:         rel,
			Name:        g.Name,
			Imports:     hop(g.Imports, prod[rel]),
			TestImports: hop(g.TestImports, g.XTestImports, test[rel]),
		})
		vaNhan[rel] = true
	}
	// Tổng hợp package từ thư mục mà lượt quét thấy nhưng go list không (ví dụ:
	// thư mục chỉ chứa file //go:build integration). Theo lời bình luận ở trên
	// (dòng 40-41), một file bị build tag loại trừ vẫn phải được kiểm qua nhập
	// của nó — luật phải thấy thư mục đó ở Pkgs.
	thuMucQuet := map[string]bool{}
	for d := range prod {
		thuMucQuet[d] = true
	}
	for d := range test {
		thuMucQuet[d] = true
	}
	for d := range thuMucQuet {
		if d != "" && !vaNhan[d] {
			r.Pkgs = append(r.Pkgs, Pkg{
				Rel:         d,
				Name:        path.Base(d),
				Imports:     prod[d],
				TestImports: test[d],
			})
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

	// L5-kieu, L6-sql: go/types trên mọi package (file không _test.go) dưới
	// internal/ và cmd/.
	loiKieu, err := napKieu(goc, module, r.Files)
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

// napKieu type-check (go/types) mọi package có file không _test.go dưới
// internal/ hoặc cmd/ (bỏ file bị build tag loại), rồi ghi tại chỗ vào files:
// File.DungKieu cho handler*.go (L5-kieu), File.SQL cho mọi file (L6-sql),
// File.HangSQL/ViTriBang/GoiGhi/CrossRead cho store_dynamic.go (so-huu-dong).
//
// Import của package lấy từ EXPORT DATA mà `go list -export` để trong build
// cache (importer "gc"), không từ mã nguồn. Importer "source" type-check lại
// mọi phụ thuộc từ mã nguồn và gọi một tiến trình go list cho MỖI package
// ngoài stdlib — đo 2026-09-19: 2 phút 59 giây cho internal/health
// (go-elasticsearch kéo theo ~1.100 package), 5,2 s cho internal/platform/pg,
// 3,6 s cho internal/platform/httpx; cách này: ~0,35 s go list + ~0,1 s
// type-check cho internal/health. Vẫn chỉ stdlib.
func napKieu(goc, module string, files []File) ([]string, error) {
	thuMuc := map[string]bool{}
	for _, f := range files {
		if !laFileXetSQL(f.Rel) {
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
			// ParseComments: luật so-huu-dong đọc comment `// cross-read:` đầu file.
			af, err := parser.ParseFile(fset, filepath.Join(d.Dir, ten), nil, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			asts[path.Join(rel, ten)] = af
		}
		info, err := kiemKieuPkg(fset, d.ImportPath, asts, imp)
		if err != nil {
			loi = append(loi, "go/types "+d.ImportPath+": "+err.Error())
			continue
		}
		for f, du := range dungKieuCuaPkg(fset, d.ImportPath, asts, info) {
			files[chiSo[f]].DungKieu = du
		}
		for f, s := range choSQLCuaPkg(fset, module, asts, info) {
			fi := &files[chiSo[f]]
			fi.SQL, fi.HangSQL, fi.ViTriBang, fi.GoiGhi, fi.CrossRead = s.SQL, s.HangSQL, s.ViTriBang, s.GoiGhi, s.CrossRead
			fi.SoDungSquirrel, fi.SoKhoiTaoGeneric = s.SoDungSquirrel, s.SoKhoiTaoGeneric
		}
	}
	return loi, nil
}

// kiemKieuPkg type-check một package (files: rel → AST của MỌI file không test
// của package) một lần, ghi đủ Info cho cả L5-kieu lẫn L6-sql.
func kiemKieuPkg(fset *token.FileSet, duongPkg string, files map[string]*ast.File, imp types.Importer) (*types.Info, error) {
	var asts []*ast.File
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		asts = append(asts, files[rel])
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Defs:       map[*ast.Ident]types.Object{},
		// L6-sql: khởi tạo generic với kiểu squirrel (sql_test.go,
		// xetKhoiTaoGeneric; chốt soKhoiTaoGenericToiThieu).
		Instances: map[*ast.Ident]types.Instance{},
	}
	if _, err := (&types.Config{Importer: imp}).Check(duongPkg, fset, asts, info); err != nil {
		return nil, err
	}
	return info, nil
}

// dungKieuCuaPkg trả DungKieu của từng file handler*.go dưới internal/ của một
// package đã type-check: mọi object (Info.Uses, Info.Selections) và mọi kiểu
// (Info.Types, kiểu của object, kiểu receiver của selection) thuộc package
// KHÁC. Mỗi (dòng, package) giữ một biểu thức: cột nhỏ nhất, rồi ngắn nhất —
// vd h.d.Pool thay vì h.d.Pool.Exec(ctx, "...").
func dungKieuCuaPkg(fset *token.FileSet, duongPkg string, files map[string]*ast.File, info *types.Info) map[string][]DungKieu {
	relCuaTen := map[string]string{}
	for rel, f := range files {
		relCuaTen[fset.File(f.Pos()).Name()] = rel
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
		if !laFileHandler(rel) || !duoi(rel, relInternal) {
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
	return out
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

// goList chạy `go list` ở goc. -e: package lỗi vẫn được liệt kê thay vì làm
// cả lệnh thất bại — test kiến trúc vẫn báo được vi phạm khi cây đang dở
// dang. Chỉ lỗi CỦA CHÍNH package (Error, vd parse lỗi) được đẩy ra thành lỗi
// nạp; lỗi ở dependency (DepsErrors, vd import module chưa `go get`) để cho
// go build/vet báo — luật vẫn chạy vì import trực tiếp đã có từ lượt quét.
func goList(goc string) ([]goListPkg, error) {
	cmd := exec.Command("go", "list", "-e",
		"-json=ImportPath,Name,Imports,TestImports,XTestImports,Error", "./...")
	cmd.Dir = goc
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list ở %s: %v\n%s", goc, err, stderr.String())
	}
	var ds []goListPkg
	dec := json.NewDecoder(&out)
	for {
		var g goListPkg
		err := dec.Decode(&g)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("giải mã output go list: %w", err)
		}
		ds = append(ds, g)
	}
	if len(ds) == 0 {
		return nil, fmt.Errorf("go list ở %s không trả package nào\n%s", goc, stderr.String())
	}
	return ds, nil
}

// quetFile đọc phần import của mọi file .go trong module, bỏ qua đúng những
// gì `go list ./...` bỏ qua: thư mục bắt đầu bằng "." hoặc "_", testdata,
// vendor, và thư mục chứa go.mod riêng (module lồng).
func quetFile(goc string) ([]File, error) {
	fset := token.NewFileSet()
	var files []File
	err := filepath.WalkDir(goc, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		ten := d.Name()
		if d.IsDir() {
			if p == goc {
				return nil
			}
			if strings.HasPrefix(ten, ".") || strings.HasPrefix(ten, "_") || ten == "testdata" || ten == "vendor" {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(ten, ".go") || strings.HasPrefix(ten, ".") || strings.HasPrefix(ten, "_") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(goc, p)
		if err != nil {
			return err
		}
		file := File{Rel: filepath.ToSlash(rel)}
		for _, is := range f.Imports {
			s, err := strconv.Unquote(is.Path.Value)
			if err != nil {
				return fmt.Errorf("%s: import %s: %w", file.Rel, is.Path.Value, err)
			}
			file.Imports = append(file.Imports, s)
		}
		files = append(files, file)
		return nil
	})
	return files, err
}

// timGocModule đi ngược từ thư mục hiện tại (go test chạy ở test/arch/) lên
// tới thư mục đầu tiên có go.mod.
func timGocModule() (string, error) {
	d, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		cha := filepath.Dir(d)
		if cha == d {
			return "", errors.New("không thấy go.mod ở thư mục hiện tại hay thư mục cha nào")
		}
		d = cha
	}
}

// docModule đọc đường dẫn module từ dòng `module` của go.mod.
func docModule(goc string) (string, error) {
	b, err := os.ReadFile(filepath.Join(goc, "go.mod"))
	if err != nil {
		return "", err
	}
	for _, dong := range strings.Split(string(b), "\n") {
		f := strings.Fields(dong)
		if len(f) >= 2 && f[0] == "module" {
			if s, err := strconv.Unquote(f[1]); err == nil {
				return s, nil
			}
			return f[1], nil
		}
	}
	return "", fmt.Errorf("%s: go.mod không có dòng module", goc)
}
