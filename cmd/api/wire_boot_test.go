package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"
)

// TestViecBoot_LoiThiKhongBoot: DB chết ⇒ viecBoot trả lỗi nêu việc hỏng (run
// trả lỗi đó ra, process không nghe HTTP).
func TestViecBoot_LoiThiKhongBoot(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgresql://x:x@127.0.0.1:9/x?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1})
	defer rdb.Close()
	ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
	defer huy()
	err = viecBoot(ctx, routerDeps{Pool: pool, Redis: rdb, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err == nil || !strings.Contains(err.Error(), "đồng bộ quyền") {
		t.Fatalf("err = %v, muốn lỗi nêu \"đồng bộ quyền\"", err)
	}
}

// TestRun_ViecBootTruocWorkerVaHTTP: viecBoot đứng trước dungWorkers,
// chayWorkers và ListenAndServe ở thân run(): worker search-sync ghi vào alias
// products khi chưa có index thì Elasticsearch tự tạo index sai mapping, và
// request đầu tiên không được thấy bảng quyền trống.
func TestRun_ViecBootTruocWorkerVaHTTP(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	viTri := map[string]token.Pos{}
	for _, d := range f.Decls {
		fd, la := d.(*ast.FuncDecl)
		if !la || fd.Name.Name != "run" {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			c, la := n.(*ast.CallExpr)
			if !la {
				return true
			}
			switch h := c.Fun.(type) {
			case *ast.Ident:
				viTri[h.Name] = c.Pos()
			case *ast.SelectorExpr:
				viTri[h.Sel.Name] = c.Pos()
			}
			return true
		})
	}
	boot := viTri["viecBoot"]
	if boot == token.NoPos {
		t.Fatal("run() không gọi viecBoot")
	}
	for _, sau := range []string{"dungWorkers", "chayWorkers", "ListenAndServe"} {
		if viTri[sau] == token.NoPos || viTri[sau] < boot {
			t.Errorf("run() gọi %s trước viecBoot (hay không gọi)", sau)
		}
	}
}
