package arch

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Phần go/types của luật L6-sql (spec SP1 §12.2, ADR-004 §5 luật 6; phần luật
// thuần ở rules_test.go, luatSQL). Chỉ stdlib go/ast + go/types, không
// golang.org/x/tools: chạy trên Info mà napKieu (deps_test.go) đã type-check
// cho mọi package dưới internal/ và cmd/.
//
// Kiểm TẠI SINK: với mỗi lời gọi sink DB, đối số chữ SQL phải là hằng biên
// dịch (Info.Types[arg].Value != nil). Không lần theo luồng Sprintf → Exec
// (cần SSA), nên chặt hơn: mọi đường dựng chuỗi lúc chạy đều đỏ, kể cả đường
// không có Sprintf.

// choSQLCuaPkg trả, cho từng file (rel) của một package đã type-check, mọi lời
// gọi sink DB kèm xuất xứ đối số chữ SQL.
func choSQLCuaPkg(fset *token.FileSet, files map[string]*ast.File, info *types.Info) map[string][]ChoSQL {
	out := map[string][]ChoSQL{}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		ast.Inspect(files[rel], func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			i, laSink := viTriSQLCuaSink(call, info)
			if !laSink || i >= len(call.Args) {
				return true
			}
			arg := call.Args[i]
			xx := XuatXuKhac
			if tv, ok := info.Types[arg]; ok && tv.Value != nil {
				xx = XuatXuHang
			}
			out[rel] = append(out[rel], ChoSQL{
				Dong:   fset.Position(call.Pos()).Line,
				Loai:   LoaiSink,
				Nhan:   rutGon(types.ExprString(call.Fun)),
				Ma:     rutGon(types.ExprString(arg)),
				XuatXu: xx,
			})
			return true
		})
	}
	return out
}

// hamDuocGoi: object *types.Func mà call gọi TĨNH — hàm (kể cả qua tên
// package), method (kể cả method của interface), method expression (lech = 1:
// đối số đầu là receiver). nil nếu gọi qua giá trị hàm, builtin hay chuyển kiểu.
func hamDuocGoi(call *ast.CallExpr, info *types.Info) (fn *types.Func, lech int) {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		fn, _ = info.Uses[f].(*types.Func)
	case *ast.SelectorExpr:
		if s, ok := info.Selections[f]; ok {
			fn, _ = s.Obj().(*types.Func)
			if s.Kind() == types.MethodExpr {
				lech = 1
			}
		} else {
			fn, _ = info.Uses[f.Sel].(*types.Func)
		}
	}
	return fn, lech
}

// viTriSQLCuaSink: call có phải sink DB không, và đối số chữ SQL ở vị trí nào.
//
//	(a) hàm/method của package có tiền tố github.com/jackc/pgx hoặc
//	    database/sql, tham số kiểu string tên "sql" hoặc "query" (export data
//	    giữ tên tham số): Query/QueryRow/Exec(ctx, sql, …), Prepare(ctx, name,
//	    sql), Batch.Queue(query, …), PgConn.Exec/ExecParams, DB.QueryContext…
//	    LoadType(ctx, typeName) KHÔNG phải sink: tên kiểu đi bằng bind.
//	(b) MỌI method tên Exec, Query hay QueryRow có chữ ký (context.Context,
//	    string, ...any), bất kể package: DBTX của sqlc, interface bọc viết tay.
//	    pipe.Exec(ctx) của go-redis có một tham số nên không khớp.
func viTriSQLCuaSink(call *ast.CallExpr, info *types.Info) (int, bool) {
	fn, lech := hamDuocGoi(call, info)
	if fn == nil {
		return 0, false
	}
	sig := fn.Type().(*types.Signature)
	ps := sig.Params()
	if p := fn.Pkg(); p != nil && (strings.HasPrefix(p.Path(), "github.com/jackc/pgx") || duoi(p.Path(), "database/sql")) {
		for i := range ps.Len() {
			v := ps.At(i)
			if (v.Name() == "sql" || v.Name() == "query") && laChuoi(v.Type()) {
				return i + lech, true
			}
		}
	}
	switch fn.Name() {
	case "Exec", "Query", "QueryRow":
		if sig.Recv() != nil && sig.Variadic() && ps.Len() == 3 &&
			laContext(ps.At(0).Type()) && laChuoi(ps.At(1).Type()) && laSliceAny(ps.At(2).Type()) {
			return 1 + lech, true
		}
	}
	return 0, false
}

// laChuoi: kiểu có kiểu nền là string (kể cả hằng chưa định kiểu).
func laChuoi(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

func laContext(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}

// laSliceAny: []any / []interface{}.
func laSliceAny(t types.Type) bool {
	s, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	i, ok := s.Elem().Underlying().(*types.Interface)
	return ok && i.NumMethods() == 0
}

// rutGon cắt biểu thức dài (Sprintf với chuỗi format dài) cho thông báo vi phạm.
func rutGon(s string) string {
	const toiDa = 80
	if r := []rune(s); len(r) > toiDa {
		return string(r[:toiDa]) + "…"
	}
	return s
}

// ---- test trên đĩa ----

// modTamCoPgx dựng một module tạm example.com/tmp dùng pgx, go-redis… THẬT:
// go.mod (khối require) và go.sum chép từ repo này, module cache đã có sẵn —
// không cần mạng. Trả gốc module và hàm ghi file tương đối.
func modTamCoPgx(t *testing.T) (string, func(rel, noiDung string)) {
	t.Helper()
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
	viet("go.mod", "module example.com/tmp\n"+requireThat)
	viet("go.sum", string(goSum))
	return goc, viet
}

// choSQLCuaRepo: mọi ChoSQL của file mà L6-sql xét, dạng "rel:dòng loai xuatxu
// nhan", đã sắp xếp — để so ĐÚNG tập (bắt cả sink thừa lẫn sink sót).
func choSQLCuaRepo(r Repo) []string {
	var out []string
	for _, f := range r.Files {
		if !laFileXetSQL(f.Rel) {
			continue
		}
		for _, s := range f.SQL {
			out = append(out, strings.Join([]string{
				f.Rel + ":" + strconv.Itoa(s.Dong), s.Loai, s.XuatXu, s.Nhan}, " "))
		}
	}
	slices.Sort(out)
	return out
}

// TestNapRepo_SinkSQLTrenDia chứng minh phần go/types của L6-sql trên mã nguồn
// THẬT với pgx, database/sql và go-redis thật: ca phải đỏ và ca phải xanh của
// spec SP1 §12.2 (nửa ngoài store_dynamic.go), rồi xanh lại khi sửa đúng cách.
// Unit test tổng hợp (rules_unit_test.go) chỉ chứng minh phần luật thuần.
func TestNapRepo_SinkSQLTrenDia(t *testing.T) {
	t.Parallel()
	goc, viet := modTamCoPgx(t)
	// Ca phải ĐỎ, mỗi dòng một sink: Sprintf vào Query (service.go), ghép chuỗi
	// vào Exec, qua interface bọc viết tay, LIMIT ghép chuỗi, batch.Queue(biến),
	// database/sql QueryContext(biến).
	viet("internal/catalog/shop/service.go", `package shop

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Dem(ctx context.Context, pool *pgxpool.Pool, bang string) error {
	_, err := pool.Query(ctx, fmt.Sprintf("SELECT count(*) FROM %s", bang))
	return err
}
`)
	viet("internal/catalog/shop/store.go", `package shop

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// db: interface bọc viết tay, như DBTX của sqlc.
type db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type store struct{ db db }

func XoaCot(ctx context.Context, pool *pgxpool.Pool, cot string) error {
	q := "UPDATE catalog.shops SET " + cot + " = NULL"
	_, err := pool.Exec(ctx, q)
	return err
}

func (s *store) Mot(ctx context.Context, cauSQL string) pgx.Row {
	return s.db.QueryRow(ctx, cauSQL)
}

func Trang(ctx context.Context, pool *pgxpool.Pool, n int) error {
	const cau = "SELECT id FROM catalog.shops"
	_, err := pool.Query(ctx, cau+" LIMIT "+strconv.Itoa(n))
	return err
}

func Lo(b *pgx.Batch, cau string) {
	b.Queue(cau)
}

func Chuan(ctx context.Context, d *sql.DB, cau string) error {
	_, err := d.QueryContext(ctx, cau)
	return err
}
`)
	// Ca phải XANH: câu hằng, hằng ghép, dạng sqlc sinh (const + DBTX),
	// Errorf/Sprintf cho lỗi, LoadType (tên kiểu là bind), go-redis pipe.Exec.
	viet("internal/catalog/shop/xanh.go", `package shop

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type DBTX interface {
	Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error)
	Query(context.Context, string, ...interface{}) (pgx.Rows, error)
	QueryRow(context.Context, string, ...interface{}) pgx.Row
}

type Queries struct{ db DBTX }

const getShop = "-- name: GetShop :one\nSELECT id FROM catalog.shops WHERE id = $1"

func (q *Queries) GetShop(ctx context.Context, id string) pgx.Row {
	return q.db.QueryRow(ctx, getShop, id)
}

const bang = "catalog.shops"
const demShop = "SELECT count(*) FROM " + bang

func Xanh(ctx context.Context, pool *pgxpool.Pool, conn *pgx.Conn, rdb *redis.Client, id string) error {
	if _, err := pool.Exec(ctx, demShop); err != nil {
		return fmt.Errorf("đếm shop %s: %w", id, err)
	}
	_ = fmt.Sprintf("log %s", id)
	if _, err := conn.LoadType(ctx, id); err != nil {
		return err
	}
	pipe := rdb.Pipeline()
	_, err := pipe.Exec(ctx)
	return err
}
`)
	// Được miễn: file _test.go và cây test/ (luật không xét, loader không nạp).
	viet("internal/catalog/shop/store_test.go", `package shop

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

func taoDB(ctx context.Context, pool *pgxpool.Pool, ten string) error {
	_, err := pool.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s", ten))
	return err
}
`)
	viet("test/tienich/tienich.go", `package tienich

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Xoa(ctx context.Context, pool *pgxpool.Pool, ten string) error {
	_, err := pool.Exec(ctx, fmt.Sprintf("DROP DATABASE %s", ten))
	return err
}
`)

	p := Policy{Contexts: contextADR004, DAG: dagADR004}
	nap := func() (Repo, []ViPham) {
		t.Helper()
		r, loi, err := napRepo(goc)
		if err != nil {
			t.Fatal(err)
		}
		if len(loi) > 0 {
			t.Fatalf("fixture phải là Go hợp lệ, loader báo: %v", loi)
		}
		return r, KiemTra(r, p)
	}

	r, vs := nap()
	if got, want := choSQLCuaRepo(r), []string{
		"internal/catalog/shop/service.go:11 sink khac pool.Query",
		"internal/catalog/shop/store.go:21 sink khac pool.Exec",
		"internal/catalog/shop/store.go:26 sink khac s.db.QueryRow",
		"internal/catalog/shop/store.go:31 sink khac pool.Query",
		"internal/catalog/shop/store.go:36 sink khac b.Queue",
		"internal/catalog/shop/store.go:40 sink khac d.QueryContext",
		"internal/catalog/shop/xanh.go:24 sink hang q.db.QueryRow",
		"internal/catalog/shop/xanh.go:31 sink hang pool.Exec",
	}; !slices.Equal(got, want) {
		t.Fatalf("sink DB go/types thấy:\n  %s\nmuốn:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if got := luatCua(vs); !slices.Equal(got, slices.Repeat([]string{LuatSQL}, 6)) {
		t.Fatalf("luật = %v, muốn 6 × %s\n%s", got, LuatSQL, lietKe(vs))
	}
	if can := "internal/catalog/shop/service.go: dòng 11: pool.Query nhận fmt.Sprintf("; !strings.Contains(lietKe(vs), can) {
		t.Errorf("không vi phạm nào chứa %q\n%s", can, lietKe(vs))
	}

	// Sửa đúng cách: câu hằng, giá trị đi bằng bind.
	viet("internal/catalog/shop/service.go", `package shop

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Dem(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Query(ctx, "SELECT count(*) FROM catalog.shops")
	return err
}
`)
	viet("internal/catalog/shop/store.go", `package shop

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Trang(ctx context.Context, pool *pgxpool.Pool, n int) error {
	_, err := pool.Query(ctx, "SELECT id FROM catalog.shops LIMIT $1", n)
	return err
}
`)
	if _, vs := nap(); len(vs) != 0 {
		t.Errorf("đã gỡ vi phạm mà vẫn đỏ:\n%s", lietKe(vs))
	}
}
