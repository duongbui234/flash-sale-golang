package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Timeout của server api (spec SP2 §18 mục 10): ReadHeaderTimeout 10 s chặn
// Slowloris; ReadTimeout 300 s = server.requestTimeout mặc định của Node —
// jsbody đọc thân trong handler nên thiếu nó thì member gzip rỗng liên tiếp,
// FNAME/FCOMMENT không NUL hay client gửi chậm giữ goroutine mãi. WriteTimeout
// và IdleTimeout không đặt; IdleTimeout = 0 nên kết nối keep-alive rảnh cũng
// đóng sau ReadTimeout (hành vi của net/http).
func TestServerAPI_TimeoutNhuNode(t *testing.T) {
	h := http.NotFoundHandler()
	s := serverAPI(":0", h)
	if s.Addr != ":0" || s.Handler == nil {
		t.Fatalf("Addr = %q, Handler = %v", s.Addr, s.Handler)
	}
	if s.ReadHeaderTimeout != 10*time.Second || s.ReadTimeout != 300*time.Second ||
		s.WriteTimeout != 0 || s.IdleTimeout != 0 {
		t.Errorf("timeout = header %v, read %v, write %v, idle %v; muốn 10s, 300s, 0, 0",
			s.ReadHeaderTimeout, s.ReadTimeout, s.WriteTimeout, s.IdleTimeout)
	}
}

// run() sinh hash dummy của login bằng auth.SinhDummy() (cost 12) TRƯỚC
// buildRouter; lỗi ⇒ return fmt.Errorf("bcrypt dummy: %w", err), không boot;
// đúng biến đó đi vào routerDeps.DummyBcrypt (spec SP2 §12.1 M7, §12.4; hợp
// đồng 2b §2 Task 7, §3 mục 2). run() cần Postgres, Redis, RabbitMQ thật nên
// test đọc cây cú pháp của main.go: câu sinh, câu kiểm lỗi ngay sau nó, rồi
// MỘT câu dựng routerDeps{…, DummyBcrypt: <biến đó>} đứng sau và lời gọi
// buildRouter không trước nó, cả ba ở thân run() (không trong nhánh). TestBuildRouter_DummyBcryptVaoAuth
// khoá chặng routerDeps → auth.Deps.
func TestRun_SinhDummyTruocRouter(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := func(n ast.Node) string {
		var b bytes.Buffer
		if err := printer.Fprint(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	var run *ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "run" && fd.Recv == nil {
			run = fd
		}
	}
	if run == nil {
		t.Fatal("main.go không có func run")
	}
	// viTriRouter: câu dựng routerDeps{…} (`deps := routerDeps{…}`, dùng
	// chung cho buildRouter và dungWorkers); viTriGoi: câu gọi buildRouter.
	viTriSinh, viTriRouter, viTriGoi := -1, -1, -1
	for i, st := range run.Body.List {
		switch {
		case in(st) == "dummy, err := auth.SinhDummy()":
			viTriSinh = i
		case strings.Contains(in(st), "routerDeps{"):
			viTriRouter = i
		}
		if strings.Contains(in(st), "buildRouter(") {
			viTriGoi = i
		}
	}
	if viTriSinh < 0 || viTriRouter < 0 || viTriSinh > viTriRouter || viTriGoi < viTriRouter {
		t.Fatalf("thân run(): câu `dummy, err := auth.SinhDummy()` ở %d, routerDeps{…} ở %d, buildRouter ở %d — muốn đủ cả ba, theo thứ tự đó", viTriSinh, viTriRouter, viTriGoi)
	}
	if goi, dung := in(run.Body.List[viTriGoi]), in(run.Body.List[viTriRouter]); viTriGoi != viTriRouter &&
		(!strings.HasPrefix(dung, "deps := routerDeps{") || goi != "handler := buildRouter(deps)") {
		t.Errorf("buildRouter không nhận đúng routerDeps{…} chứa DummyBcrypt:\n%s\n%s", dung, goi)
	}
	if got, muon := in(run.Body.List[viTriSinh+1]), "if err != nil {\n\treturn fmt.Errorf(\"bcrypt dummy: %w\", err)\n}"; got != muon {
		t.Errorf("câu sau SinhDummy:\n%s\nmuốn:\n%s", got, muon)
	}
	coTruong := false
	ast.Inspect(run.Body.List[viTriRouter], func(n ast.Node) bool {
		if kv, ok := n.(*ast.KeyValueExpr); ok && in(kv) == "DummyBcrypt: dummy" {
			coTruong = true
		}
		return true
	})
	if !coTruong {
		t.Errorf("routerDeps{…} của run() thiếu `DummyBcrypt: dummy`:\n%s", in(run.Body.List[viTriRouter]))
	}
	if n := strings.Count(in(f), "auth.SinhDummy()"); n != 1 {
		t.Errorf("main.go gọi auth.SinhDummy() %d lần, muốn đúng 1", n)
	}
}
