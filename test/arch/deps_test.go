package arch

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

// TestKienTruc_RepoThat chạy mọi luật trên chính repo này.
func TestKienTruc_RepoThat(t *testing.T) {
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
	return r, loi, nil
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
