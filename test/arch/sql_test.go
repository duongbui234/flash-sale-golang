package arch

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Phần go/types của luật L6-sql (spec SP1 §12.2, ADR-004 §5 luật 6; phần luật
// thuần ở rules_test.go, luatSQL) và dữ kiện cho luật so-huu-dong
// (ownership_test.go). Chỉ stdlib go/ast + go/types, không golang.org/x/tools:
// chạy trên Info mà napKieu (deps_test.go) đã type-check cho mọi package dưới
// internal/ và cmd/.
//
// Kiểm TẠI SINK và tại chỗ chữ SQL đi vào squirrel, theo XUẤT XỨ của chữ đó,
// không lần theo luồng Sprintf → Exec (cần SSA): chặt hơn, mọi đường dựng
// chuỗi lúc chạy đều đỏ, có Sprintf hay không. Văn phạm xuất xứ:
//
//	SQLText := hằng biên dịch
//	         | pg.IdentQuote(…)                 (so bằng object: <module>/internal/platform/pg)
//	         | SQLText + SQLText
//	         | biến cục bộ mà MỌI phép gán trong hàm (=, :=, +=, var, x[i] =,
//	           append, range trên SQLText) đều là SQLText
//	         | lời gọi hàm/method không export cùng package, một kết quả kiểu
//	           string hay []string, mà mọi biểu thức return đều là SQLText
//	         | make([]string, …), []string{SQLText…}, x[i] với x là SQLText
//	ĐốiSốSinkDB (store_dynamic.go) := hằng | kết quả thứ nhất của ToSql() của
//	           squirrel gán trong cùng hàm
//
// "Biến cục bộ" và "hàm" tính theo điểm bất động lớn nhất, không theo thứ tự
// câu lệnh (flow-insensitive): x = x + "…" vẫn là chữ SQL nếu phần còn lại là
// chữ SQL. Lấy địa chỉ &x, gán từ lời gọi nhiều kết quả, khoá của range, tham
// số, field, biến package: không phải chữ SQL. Báo nhầm thì viết lại code cho
// đúng văn phạm — không nguy hiểm; lọt mới nguy hiểm.

// choSQLCuaPkg trả, cho từng file (rel) của một package đã type-check, một File
// chỉ mang dữ kiện SQL: SQL (L6-sql) cho mọi file; HangSQL, GoiGhi, CrossRead
// (so-huu-dong) cho store_dynamic.go.
func choSQLCuaPkg(fset *token.FileSet, module string, files map[string]*ast.File, info *types.Info) map[string]File {
	p := moiPhanTich(fset, module, files, info)
	out := map[string]File{}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		af := files[rel]
		laDong := path.Base(rel) == fileDynamic
		var f File
		ast.Inspect(af, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				f.SQL = append(f.SQL, p.choCuaLoiGoi(n)...)
				if g, ok := p.goiGhi(n); ok && laDong {
					f.GoiGhi = append(f.GoiGhi, g)
				}
			case *ast.CompositeLit:
				f.SQL = append(f.SQL, p.khoaMapSquirrel(n)...)
			case *ast.AssignStmt:
				f.SQL = append(f.SQL, p.ganKhoaMapSquirrel(n)...)
			}
			return true
		})
		if laDong {
			f.HangSQL = p.hangChuoi(af)
			f.CrossRead = crossRead(af)
		}
		if len(f.SQL)+len(f.HangSQL)+len(f.GoiGhi)+len(f.CrossRead) > 0 {
			out[rel] = f
		}
	}
	return out
}

// nguon là một phép gán vào biến cục bộ: loai 'e' (biểu thức e), 'r' (range
// trên e), '0' (giá trị rỗng: var x T), 't' (kết quả thứ nhất của ToSql()),
// 'x' (thứ khác: lời gọi nhiều kết quả, &x, khoá của range…).
type nguon struct {
	loai byte
	e    ast.Expr
}

// phanTich giữ trạng thái văn phạm xuất xứ của một package.
type phanTich struct {
	fset      *token.FileSet
	info      *types.Info
	pgPath    string                     // <module>/internal/platform/pg
	nguonBien map[*types.Var][]nguon     // biến cục bộ → mọi phép gán
	traVe     map[*types.Func][]ast.Expr // hàm không export → mọi biểu thức return (nil: return trần)
	chuBien   map[*types.Var]bool        // điểm bất động: biến là SQLText
	chuHam    map[*types.Func]bool       // điểm bất động: hàm trả SQLText
}

func moiPhanTich(fset *token.FileSet, module string, files map[string]*ast.File, info *types.Info) *phanTich {
	p := &phanTich{fset: fset, info: info, pgPath: module + "/internal/platform/pg",
		nguonBien: map[*types.Var][]nguon{}, traVe: map[*types.Func][]ast.Expr{}}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		for _, d := range files[rel].Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			p.ghiNguon(fd.Body)
			fn, ok := info.Defs[fd.Name].(*types.Func)
			if !ok || fn.Exported() {
				continue
			}
			sig := fn.Type().(*types.Signature)
			if sig.TypeParams().Len() == 0 && sig.Results().Len() == 1 &&
				(laChuoi(sig.Results().At(0).Type()) || laSliceChuoi(sig.Results().At(0).Type())) {
				p.traVe[fn] = bieuThucTraVe(fd.Body)
			}
		}
	}
	// Điểm bất động LỚN NHẤT: mọi biến/hàm bắt đầu là SQLText, lặp tới khi
	// không còn cái nào bị hạ xuống. Chỉ hạ, không nâng ⇒ dừng.
	p.chuBien, p.chuHam = map[*types.Var]bool{}, map[*types.Func]bool{}
	for v := range p.nguonBien {
		p.chuBien[v] = true
	}
	for fn, es := range p.traVe {
		p.chuHam[fn] = len(es) > 0
	}
	for doi := true; doi; {
		doi = false
		for v, ns := range p.nguonBien {
			if p.chuBien[v] && slices.ContainsFunc(ns, func(n nguon) bool { return !p.nguonLaChu(n) }) {
				p.chuBien[v], doi = false, true
			}
		}
		for fn, es := range p.traVe {
			if p.chuHam[fn] && slices.ContainsFunc(es, func(e ast.Expr) bool { return e == nil || !p.laChu(e) }) {
				p.chuHam[fn], doi = false, true
			}
		}
	}
	return p
}

// bieuThucTraVe: biểu thức của mọi câu return trong thân hàm (bỏ qua hàm lồng
// func(){…}); return trần hay nhiều biểu thức ghi nil.
func bieuThucTraVe(than *ast.BlockStmt) []ast.Expr {
	var es []ast.Expr
	ast.Inspect(than, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(n.Results) == 1 {
				es = append(es, n.Results[0])
			} else {
				es = append(es, nil)
			}
		}
		return true
	})
	return es
}

// ghiNguon ghi mọi phép gán vào biến cục bộ trong thân một hàm (kể cả hàm
// lồng: cùng một lượt, flow-insensitive).
func (p *phanTich) ghiNguon(than *ast.BlockStmt) {
	ast.Inspect(than, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			switch {
			case (n.Tok == token.DEFINE || n.Tok == token.ASSIGN) && len(n.Lhs) == len(n.Rhs):
				for i := range n.Lhs {
					p.ghi(n.Lhs[i], nguon{'e', n.Rhs[i]})
				}
			case n.Tok == token.DEFINE || n.Tok == token.ASSIGN:
				p.ghiNhieuKetQua(n.Lhs, n.Rhs[0])
			case n.Tok == token.ADD_ASSIGN:
				p.ghi(n.Lhs[0], nguon{'e', n.Rhs[0]})
			default:
				for _, l := range n.Lhs {
					p.ghi(l, nguon{'x', nil})
				}
			}
		case *ast.GenDecl:
			if n.Tok != token.VAR {
				return true
			}
			for _, sp := range n.Specs {
				vs := sp.(*ast.ValueSpec)
				switch {
				case len(vs.Values) == 0:
					for _, ten := range vs.Names {
						p.ghi(ten, nguon{'0', nil})
					}
				case len(vs.Values) == len(vs.Names):
					for i, ten := range vs.Names {
						p.ghi(ten, nguon{'e', vs.Values[i]})
					}
				default:
					lhs := make([]ast.Expr, len(vs.Names))
					for i, ten := range vs.Names {
						lhs[i] = ten
					}
					p.ghiNhieuKetQua(lhs, vs.Values[0])
				}
			}
		case *ast.RangeStmt:
			if n.Key != nil {
				p.ghi(n.Key, nguon{'x', nil})
			}
			if n.Value != nil {
				p.ghi(n.Value, nguon{'r', n.X})
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				p.ghi(n.X, nguon{'x', nil})
			}
		}
		return true
	})
}

// ghiNhieuKetQua: a, b, c := f() — a nhận 't' nếu f là ToSql() của squirrel,
// mọi biến khác nhận 'x'.
func (p *phanTich) ghiNhieuKetQua(lhs []ast.Expr, rhs ast.Expr) {
	dau := nguon{'x', nil}
	if call, ok := ast.Unparen(rhs).(*ast.CallExpr); ok && p.laGoiToSql(call) {
		dau = nguon{'t', nil}
	}
	for i, l := range lhs {
		if i == 0 {
			p.ghi(l, dau)
		} else {
			p.ghi(l, nguon{'x', nil})
		}
	}
}

// ghi thêm một nguồn cho biến cục bộ ở vế trái: x = …, hoặc x[i] = … với x là
// slice cục bộ (nguồn là PHẦN TỬ: slice là chữ SQL khi mọi phần tử là chữ SQL).
func (p *phanTich) ghi(trai ast.Expr, n nguon) {
	switch l := ast.Unparen(trai).(type) {
	case *ast.Ident:
		if v := p.bienCucBo(l); v != nil {
			p.nguonBien[v] = append(p.nguonBien[v], n)
		}
	case *ast.IndexExpr:
		if id, ok := ast.Unparen(l.X).(*ast.Ident); ok {
			if v := p.bienCucBo(id); v != nil && laSlice(v.Type()) {
				p.nguonBien[v] = append(p.nguonBien[v], n)
			}
		}
	}
}

func (p *phanTich) bienCucBo(id *ast.Ident) *types.Var {
	if v, ok := p.info.ObjectOf(id).(*types.Var); ok && v.Kind() == types.LocalVar {
		return v
	}
	return nil
}

func (p *phanTich) nguonLaChu(n nguon) bool {
	switch n.loai {
	case 'e', 'r':
		return p.laChu(n.e)
	case '0':
		return true
	}
	return false
}

// laChu: e đúng văn phạm SQLText (xem đầu file).
func (p *phanTich) laChu(e ast.Expr) bool {
	e = ast.Unparen(e)
	if tv, ok := p.info.Types[e]; ok && tv.Value != nil {
		return tv.Value.Kind() == constant.String
	}
	if tv, ok := p.info.Types[e]; ok && tv.IsNil() {
		return true
	}
	switch e := e.(type) {
	case *ast.BinaryExpr:
		return e.Op == token.ADD && p.laChu(e.X) && p.laChu(e.Y)
	case *ast.Ident:
		v, ok := p.info.Uses[e].(*types.Var)
		return ok && p.chuBien[v]
	case *ast.IndexExpr:
		return laSlice(p.info.TypeOf(e.X)) && p.laChu(e.X)
	case *ast.CompositeLit:
		if !laSliceChuoi(p.info.TypeOf(e)) {
			return false
		}
		for _, el := range e.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				el = kv.Value
			}
			if !p.laChu(el) {
				return false
			}
		}
		return true
	case *ast.CallExpr:
		return p.laGoiChu(e)
	}
	return false
}

func (p *phanTich) laGoiChu(call *ast.CallExpr) bool {
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := p.info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "append":
				return !slices.ContainsFunc(call.Args, func(a ast.Expr) bool { return !p.laChu(a) })
			case "make":
				return laSliceChuoi(p.info.TypeOf(call))
			}
			return false
		}
	}
	fn, _ := hamDuocGoi(call, p.info)
	return fn != nil && (p.laIdentQuote(fn) || p.chuHam[fn])
}

func (p *phanTich) laIdentQuote(fn *types.Func) bool {
	return fn.Pkg() != nil && fn.Pkg().Path() == p.pgPath && fn.Name() == "IdentQuote"
}

func (p *phanTich) laGoiToSql(call *ast.CallExpr) bool {
	fn, _ := hamDuocGoi(call, p.info)
	return fn != nil && fn.Name() == "ToSql" && laSquirrel(fn)
}

// laToSql: e là biến cục bộ mà mọi phép gán là kết quả thứ nhất của ToSql().
func (p *phanTich) laToSql(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := p.info.Uses[id].(*types.Var)
	ns := p.nguonBien[v]
	return ok && len(ns) > 0 && !slices.ContainsFunc(ns, func(n nguon) bool { return n.loai != 't' })
}

func (p *phanTich) xuatXu(e ast.Expr, choToSql bool) string {
	switch {
	case p.info.Types[e].Value != nil:
		return XuatXuHang
	case choToSql && p.laToSql(e):
		return XuatXuToSql
	case p.laChu(e):
		return XuatXuVanPham
	}
	return XuatXuKhac
}

// dongGoi: dòng của TÊN hàm được gọi — trong chuỗi builder trải nhiều dòng
// (sq.Select(…). … .Limit(10)) là dòng có Limit, không phải dòng đầu chuỗi.
func (p *phanTich) dongGoi(call *ast.CallExpr) int {
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		return p.fset.Position(sel.Sel.Pos()).Line
	}
	return p.fset.Position(call.Pos()).Line
}

func (p *phanTich) cho(e ast.Expr, loai, nhan string, choToSql bool) ChoSQL {
	return ChoSQL{Dong: p.fset.Position(e.Pos()).Line, Loai: loai, Nhan: nhan,
		Ma: rutGon(types.ExprString(e)), XuatXu: p.xuatXu(e, choToSql)}
}

// choCuaLoiGoi: ChoSQL của một lời gọi — sink DB (dòng của lời gọi), hoặc
// mọi vị trí chữ của squirrel (dòng của đối số), hoặc .Limit()/.Offset().
func (p *phanTich) choCuaLoiGoi(call *ast.CallExpr) []ChoSQL {
	if i, laSink := viTriSQLCuaSink(call, p.info); laSink && i < len(call.Args) {
		c := p.cho(call.Args[i], LoaiSink, rutGon(types.ExprString(call.Fun)), true)
		c.Dong = p.dongGoi(call)
		return []ChoSQL{c}
	}
	fn, lech := hamDuocGoi(call, p.info)
	if fn == nil || !laSquirrel(fn) {
		return nil
	}
	nhan := tenHamSquirrel(fn)
	sig := fn.Type().(*types.Signature)
	if sig.Recv() != nil && (fn.Name() == "Limit" || fn.Name() == "Offset") && len(call.Args) == 1 {
		return []ChoSQL{{Dong: p.dongGoi(call), Loai: LoaiLimit, Nhan: nhan,
			Ma: rutGon(types.ExprString(call.Args[0])), XuatXu: XuatXuKhac}}
	}
	var out []ChoSQL
	ps := sig.Params()
	for i, arg := range call.Args {
		j := i - lech
		if j < 0 || ps.Len() == 0 {
			continue
		}
		duoiVariadic := sig.Variadic() && j >= ps.Len()-1
		ten := ps.At(min(j, ps.Len()-1)).Name()
		if ten == "value" || (duoiVariadic && (ten == "args" || ten == "values")) {
			continue
		}
		t := p.info.TypeOf(arg)
		trai := call.Ellipsis.IsValid() && i == len(call.Args)-1
		switch {
		case laChuoi(t), laSliceChuoi(t):
			out = append(out, p.cho(arg, LoaiSquirrel, nhan, false))
		case laMapSquirrel(t):
			// khoá đã xét ở chỗ dựng map (khoaMapSquirrel, ganKhoaMapSquirrel)
		case laMap(t):
			if lit, ok := ast.Unparen(arg).(*ast.CompositeLit); ok {
				out = append(out, p.khoaCua(lit, nhan+" (khoá map)")...)
			} else {
				out = append(out, ChoSQL{Dong: p.fset.Position(arg.Pos()).Line, Loai: LoaiSquirrel, Nhan: nhan,
					Ma: rutGon(types.ExprString(arg)) + " (map không phải literal: không kiểm được khoá)", XuatXu: XuatXuKhac})
			}
		case trai:
			out = append(out, ChoSQL{Dong: p.fset.Position(arg.Pos()).Line, Loai: LoaiSquirrel, Nhan: nhan,
				Ma: rutGon(types.ExprString(arg)) + "... (không kiểm được từng phần tử)", XuatXu: XuatXuKhac})
		}
	}
	return out
}

func (p *phanTich) khoaCua(lit *ast.CompositeLit, nhan string) []ChoSQL {
	var out []ChoSQL
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			out = append(out, p.cho(kv.Key, LoaiSquirrel, nhan, false))
		}
	}
	return out
}

// khoaMapSquirrel: khoá của literal kiểu map của squirrel (sq.Eq{…}, sq.Lt{…}…)
// ở bất kỳ đâu trong file là chữ SQL.
func (p *phanTich) khoaMapSquirrel(lit *ast.CompositeLit) []ChoSQL {
	t := p.info.TypeOf(lit)
	if !laMapSquirrel(t) {
		return nil
	}
	return p.khoaCua(lit, "squirrel."+types.Unalias(t).(*types.Named).Obj().Name()+" (khoá)")
}

// ganKhoaMapSquirrel: eq[k] = v với eq là map của squirrel ⇒ k là chữ SQL.
func (p *phanTich) ganKhoaMapSquirrel(as *ast.AssignStmt) []ChoSQL {
	var out []ChoSQL
	for _, l := range as.Lhs {
		if ix, ok := ast.Unparen(l).(*ast.IndexExpr); ok && laMapSquirrel(p.info.TypeOf(ix.X)) {
			ten := types.Unalias(p.info.TypeOf(ix.X)).(*types.Named).Obj().Name()
			out = append(out, p.cho(ix.Index, LoaiSquirrel, "squirrel."+ten+" (khoá)", false))
		}
	}
	return out
}

// goiGhi: lời gọi Insert/Update/Delete/Replace của squirrel (hàm của package
// hay method của StatementBuilderType).
func (p *phanTich) goiGhi(call *ast.CallExpr) (GoiGhi, bool) {
	fn, lech := hamDuocGoi(call, p.info)
	if fn == nil || !laSquirrel(fn) {
		return GoiGhi{}, false
	}
	switch fn.Name() {
	case "Insert", "Update", "Delete", "Replace":
	default:
		return GoiGhi{}, false
	}
	g := GoiGhi{Dong: p.dongGoi(call), Ham: fn.Name()}
	if lech < len(call.Args) {
		g.Bang, _ = p.hangCua(call.Args[lech])
	}
	return g, true
}

// hangCua: giá trị hằng chuỗi của e — hằng biên dịch, hoặc pg.IdentQuote(…)
// mà mọi đối số là hằng chuỗi (tính như pgx.Identifier.Sanitize).
func (p *phanTich) hangCua(e ast.Expr) (string, bool) {
	if tv, ok := p.info.Types[e]; ok && tv.Value != nil {
		if tv.Value.Kind() != constant.String {
			return "", false
		}
		return constant.StringVal(tv.Value), true
	}
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() {
		return "", false
	}
	if fn, _ := hamDuocGoi(call, p.info); fn == nil || !p.laIdentQuote(fn) {
		return "", false
	}
	var phan []string
	for _, a := range call.Args {
		s, ok := p.hangCua(a)
		if !ok {
			return "", false
		}
		s = strings.ReplaceAll(s, string(rune(0)), "")
		phan = append(phan, `"`+strings.ReplaceAll(s, `"`, `""`)+`"`)
	}
	return strings.Join(phan, "."), true
}

// hangChuoi: mọi hằng chuỗi của file (biểu thức hằng lớn nhất, và
// pg.IdentQuote của toàn hằng) ở chỗ DÙNG — bỏ đường dẫn import và khối
// const (giá trị của hằng được tính ở mỗi chỗ dùng nó; tính cả chỗ khai báo
// thì một tên bảng chỉ dùng làm đích ghi sẽ thành thêm một lần "đọc").
func (p *phanTich) hangChuoi(af *ast.File) []HangSQL {
	var out []HangSQL
	ast.Inspect(af, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.GenDecl:
			return n.Tok != token.CONST
		}
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if s, ok := p.hangCua(e); ok {
			out = append(out, HangSQL{Dong: p.fset.Position(e.Pos()).Line, GiaTri: s})
			return false
		}
		return true
	})
	return out
}

// crossRead: phần sau "cross-read:" của mọi dòng comment // đứng trước mệnh
// đề package (cần parser.ParseComments).
func crossRead(af *ast.File) []string {
	var out []string
	for _, cg := range af.Comments {
		if cg.End() > af.Package {
			break
		}
		for _, c := range cg.List {
			noiDung := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			if sau, ok := strings.CutPrefix(noiDung, "cross-read:"); ok {
				out = append(out, strings.TrimSpace(sau))
			}
		}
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

func laSlice(t types.Type) bool {
	_, ok := t.Underlying().(*types.Slice)
	return ok
}

// laSliceChuoi: slice có phần tử kiểu nền string.
func laSliceChuoi(t types.Type) bool {
	s, ok := t.Underlying().(*types.Slice)
	return ok && laChuoi(s.Elem())
}

func laMap(t types.Type) bool {
	_, ok := t.Underlying().(*types.Map)
	return ok
}

func laSquirrel(fn *types.Func) bool {
	return fn.Pkg() != nil && duoi(fn.Pkg().Path(), importSquirrel)
}

// laMapSquirrel: kiểu có tên của squirrel mà kiểu nền là map (Eq, NotEq, Lt,
// LtOrEq, Gt, GtOrEq, Like, NotLike, ILike, NotILike).
func laMapSquirrel(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && duoi(n.Obj().Pkg().Path(), importSquirrel) && laMap(n)
}

// tenHamSquirrel: "SelectBuilder.Where", "squirrel.Expr".
func tenHamSquirrel(fn *types.Func) string {
	if r := fn.Type().(*types.Signature).Recv(); r != nil {
		t := r.Type()
		if con, ok := t.(*types.Pointer); ok {
			t = con.Elem()
		}
		if n, ok := types.Unalias(t).(*types.Named); ok {
			return n.Obj().Name() + "." + fn.Name()
		}
	}
	return "squirrel." + fn.Name()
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

// ---- văn phạm xuất xứ, trong bộ nhớ ----

// importerGia trả package đã type-check sẵn theo đường dẫn.
type importerGia map[string]*types.Package

func (m importerGia) Import(duong string) (*types.Package, error) {
	if p, ok := m[duong]; ok {
		return p, nil
	}
	return nil, os.ErrNotExist
}

// choSQLTrongBoNho type-check nguon như file internal/x/store_dynamic.go của
// module m, với context, fmt và m/internal/platform/pg GIẢ (không exec, không
// module cache), rồi trả ChoSQL của file.
func choSQLTrongBoNho(t *testing.T, nguon string) []ChoSQL {
	t.Helper()
	fset := token.NewFileSet()
	gia := importerGia{}
	kiem := func(duong, ten, src string, info *types.Info) (*types.Package, *ast.File) {
		t.Helper()
		f, err := parser.ParseFile(fset, ten, src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		p, err := (&types.Config{Importer: gia}).Check(duong, fset, []*ast.File{f}, info)
		if err != nil {
			t.Fatal(err)
		}
		return p, f
	}
	gia["context"], _ = kiem("context", "context.go", "package context\n\ntype Context interface{ Err() error }\n", nil)
	gia["fmt"], _ = kiem("fmt", "fmt.go", "package fmt\n\nfunc Sprintf(f string, a ...any) string { return f }\n", nil)
	gia["m/internal/platform/pg"], _ = kiem("m/internal/platform/pg", "ident.go",
		"package pg\n\nfunc IdentQuote(parts ...string) string { return \"\" }\n", nil)
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Defs:       map[*ast.Ident]types.Object{},
	}
	const rel = "internal/x/store_dynamic.go"
	_, f := kiem("m/internal/x", rel, nguon, info)
	return choSQLCuaPkg(fset, "m", map[string]*ast.File{rel: f}, info)[rel].SQL
}

// TestVanPham_XuatXuTungBieuThuc khoá văn phạm xuất xứ từng dạng biểu thức:
// mỗi dòng có chú thích "// muốn: <xuất xứ>" phải có đúng một sink DB với
// xuất xứ đó (sink nhận chữ đã phân loại, kể cả vanpham mà luật sẽ từ chối ở
// sink), và không dòng nào khác có sink.
func TestVanPham_XuatXuTungBieuThuc(t *testing.T) {
	const nguon = `package x

import (
	"context"
	"fmt"

	"m/internal/platform/pg"
)

type db interface {
	Query(ctx context.Context, sql string, args ...any) error
}

const bang = "catalog.products"

var bienGoi = "SELECT 1"

type loc struct{ Cot string }

func cot(c string) string { return pg.IdentQuote(c) }

func huong(giam bool) string {
	if giam {
		return " DESC"
	}
	return " ASC"
}

func thamSo(c string) string { return c }

func Cot(c string) string { return pg.IdentQuote(c) }

func vong(n int) string {
	if n == 0 {
		return "x"
	}
	return vong(n-1) + ","
}

func tran() (s string) {
	s = "a"
	return
}

func hai() (string, string) { return "a", "b" }

func F(ctx context.Context, d db, c string, l loc, n int) {
	d.Query(ctx, "SELECT 1")                      // muốn: hang
	d.Query(ctx, "SELECT * FROM "+bang)           // muốn: hang
	d.Query(ctx, pg.IdentQuote(c))                // muốn: vanpham
	d.Query(ctx, "SELECT "+cot(c)+huong(n > 0))   // muốn: vanpham
	d.Query(ctx, c)                               // muốn: khac
	d.Query(ctx, l.Cot)                           // muốn: khac
	d.Query(ctx, bienGoi)                         // muốn: khac
	d.Query(ctx, fmt.Sprintf("SELECT %s", c))     // muốn: khac
	d.Query(ctx, thamSo(c))                       // muốn: khac
	d.Query(ctx, Cot(c))                          // muốn: khac
	d.Query(ctx, vong(n))                         // muốn: vanpham
	d.Query(ctx, tran())                          // muốn: khac

	s := "SELECT "
	s += cot(c)
	s = s + " FROM " + bang
	d.Query(ctx, s) // muốn: vanpham

	u := "SELECT "
	u += c
	d.Query(ctx, u) // muốn: khac

	var v string
	if n > 0 {
		v = cot("id")
	}
	d.Query(ctx, v) // muốn: vanpham

	w := "x"
	p := &w
	_ = p
	d.Query(ctx, w) // muốn: khac

	cols := []string{cot("id")}
	cols = append(cols, cot("ten"), " ")
	cols[0] = pg.IdentQuote("a", "b")
	for _, col := range cols {
		d.Query(ctx, col) // muốn: vanpham
	}
	d.Query(ctx, cols[1]) // muốn: vanpham

	xau := make([]string, 0)
	xau = append(xau, c)
	for _, col := range xau {
		d.Query(ctx, col) // muốn: khac
	}
	for k := range map[string]int{"a": 1} {
		d.Query(ctx, k) // muốn: khac
	}

	a, b := hai()
	_ = b
	d.Query(ctx, a) // muốn: khac

	var dong string
	func() { dong = c }()
	d.Query(ctx, dong) // muốn: khac
}
`
	muon := map[int]string{}
	for i, dong := range strings.Split(nguon, "\n") {
		if _, sau, ok := strings.Cut(dong, "// muốn: "); ok {
			muon[i+1] = sau
		}
	}
	got := map[int]string{}
	for _, c := range choSQLTrongBoNho(t, nguon) {
		if c.Loai != LoaiSink {
			t.Errorf("dòng %d: loại %s, muốn chỉ có sink", c.Dong, c.Loai)
		}
		if _, lap := got[c.Dong]; lap {
			t.Errorf("dòng %d: hai sink", c.Dong)
		}
		got[c.Dong] = c.XuatXu
	}
	for _, d := range slices.Sorted(maps.Keys(muon)) {
		if got[d] != muon[d] {
			t.Errorf("dòng %d: xuất xứ %q, muốn %q", d, got[d], muon[d])
		}
	}
	if len(got) != len(muon) {
		t.Errorf("thấy %d sink, muốn %d", len(got), len(muon))
	}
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

// TestNapRepo_StoreDynamicTrenDia chứng minh phần go/types của nửa
// store_dynamic.go (L6-sql) và dữ kiện của so-huu-dong trên mã nguồn THẬT với
// pgx và squirrel v1.5.4 thật (go.mod của repo phải có squirrel — spec SP1
// §12.2): ca phải đỏ và ca phải xanh của spec, rồi xanh lại khi sửa đúng cách.
func TestNapRepo_StoreDynamicTrenDia(t *testing.T) {
	t.Parallel()
	goc, viet := modTamCoPgx(t)
	// pg.IdentQuote của module tạm: luật so object theo <module>/internal/platform/pg.
	viet("internal/platform/pg/ident.go", `package pg

import "strings"

func IdentQuote(parts ...string) string {
	q := make([]string, len(parts))
	for i, p := range parts {
		q[i] = "\"" + strings.ReplaceAll(p, "\"", "\"\"") + "\""
	}
	return strings.Join(q, ".")
}
`)
	// Ca phải ĐỎ (6): Sprintf vào sq.Expr, khoá sq.Eq từ input, Where(tham số
	// string), OrderBy(input + " DESC"), .Limit(), sink nhận chữ ghép thêm sau
	// ToSql(). Ca phải XANH trong cùng file: Select(cols...) dựng bằng
	// make/append/hàm không export, From(hằng), khoá sq.Eq qua hàm trả
	// IdentQuote, sq.Expr(chữ + " = ?", bind), hướng sort là biến cục bộ toàn
	// hằng, Suffix("LIMIT ? OFFSET ?", bind), sink nhận kết quả ToSql().
	viet("internal/catalog/product/store_dynamic.go", `package product

import (
	"context"
	"fmt"
	"strconv"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/tmp/internal/platform/pg"
)

const bang = `+"`"+`"catalog"."products"`+"`"+`

func cot(c string) string { return bang + "." + pg.IdentQuote(c) }

type Loc struct {
	Sort string
	Cot  string
}

func Tim(ctx context.Context, pool *pgxpool.Pool, loc Loc, dk string, id string, n int) error {
	cols := make([]string, 0, 2)
	for _, c := range []string{"id", "name"} {
		cols = append(cols, cot(c))
	}
	huong := " DESC"
	if loc.Sort == "cu" {
		huong = " ASC"
	}
	b := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cols...).From(bang).
		Where(sq.Eq{cot("status"): 1}).
		Where(sq.Expr(cot("id")+" = ?", id)).
		Where(sq.Expr(fmt.Sprintf("%s = ?", loc.Cot), 1)).
		Where(sq.Eq{loc.Cot: 1}).
		Where(dk).
		OrderBy(loc.Sort + " DESC").
		OrderBy(cot("created_at") + huong).
		Limit(10).
		Suffix("LIMIT ? OFFSET ?", n+1, 0)
	sql, args, err := b.ToSql()
	if err != nil {
		return err
	}
	if _, err := pool.Query(ctx, sql, args...); err != nil {
		return err
	}
	_, err = pool.Query(ctx, sql+" LIMIT "+strconv.Itoa(n), args...)
	return err
}
`)
	// so-huu-dong: trading/cart đọc catalog.products (có trong readers của dữ
	// liệu tổng hợp) mà thiếu comment cross-read; xoá catalog.inventories qua
	// sq.Delete mà không phải writer. Tên bảng là hằng ghép và
	// pg.IdentQuote của toàn hằng — go/types fold được.
	viet("internal/trading/cart/store_dynamic.go", `package cart

import (
	"context"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/tmp/internal/platform/pg"
)

func Dem(ctx context.Context, pool *pgxpool.Pool) error {
	b := sq.Select("count(*)").
		From(pg.IdentQuote("catalog", "products")).
		Where(sq.Eq{pg.IdentQuote("status"): 1}).PlaceholderFormat(sq.Dollar)
	sql, args, err := b.ToSql()
	if err != nil {
		return err
	}
	_, err = pool.Query(ctx, sql, args...)
	return err
}

const bangKho = "catalog" + "." + "inventories"

func Xoa() sq.Sqlizer {
	return sq.Delete(bangKho).Where(sq.Eq{pg.IdentQuote("id"): 1})
}
`)

	p := Policy{Contexts: contextADR004, DAG: dagADR004}
	nap := func() (Repo, []ViPham, []string) {
		t.Helper()
		r, loi, err := napRepo(goc)
		if err != nil {
			t.Fatal(err)
		}
		if len(loi) > 0 {
			t.Fatalf("fixture phải là Go hợp lệ, loader báo: %v", loi)
		}
		s, f := napTongHop(t)
		loiDong, soFile := kiemSoHuuDong(s, f, r.Files)
		if soFile != 2 {
			t.Fatalf("so-huu-dong xét %d file %s, muốn 2", soFile, fileDynamic)
		}
		return r, KiemTra(r, p), loiDong
	}

	r, vs, loiDong := nap()
	if got, want := choSQLCuaRepo(r), []string{
		"internal/catalog/product/store_dynamic.go:32 squirrel hang SelectBuilder.From",
		"internal/catalog/product/store_dynamic.go:32 squirrel vanpham StatementBuilderType.Select",
		"internal/catalog/product/store_dynamic.go:33 squirrel vanpham squirrel.Eq (khoá)",
		"internal/catalog/product/store_dynamic.go:34 squirrel vanpham squirrel.Expr",
		"internal/catalog/product/store_dynamic.go:35 squirrel khac squirrel.Expr",
		"internal/catalog/product/store_dynamic.go:36 squirrel khac squirrel.Eq (khoá)",
		"internal/catalog/product/store_dynamic.go:37 squirrel khac SelectBuilder.Where",
		"internal/catalog/product/store_dynamic.go:38 squirrel khac SelectBuilder.OrderBy",
		"internal/catalog/product/store_dynamic.go:39 squirrel vanpham SelectBuilder.OrderBy",
		"internal/catalog/product/store_dynamic.go:40 limit khac SelectBuilder.Limit",
		"internal/catalog/product/store_dynamic.go:41 squirrel hang SelectBuilder.Suffix",
		"internal/catalog/product/store_dynamic.go:46 sink tosql pool.Query",
		"internal/catalog/product/store_dynamic.go:49 sink khac pool.Query",
		"internal/trading/cart/store_dynamic.go:13 squirrel hang squirrel.Select",
		"internal/trading/cart/store_dynamic.go:14 squirrel vanpham SelectBuilder.From",
		"internal/trading/cart/store_dynamic.go:15 squirrel vanpham squirrel.Eq (khoá)",
		"internal/trading/cart/store_dynamic.go:20 sink tosql pool.Query",
		"internal/trading/cart/store_dynamic.go:27 squirrel hang squirrel.Delete",
		"internal/trading/cart/store_dynamic.go:27 squirrel vanpham squirrel.Eq (khoá)",
	}; !slices.Equal(got, want) {
		t.Fatalf("chữ SQL go/types thấy:\n  %s\nmuốn:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if got := luatCua(vs); !slices.Equal(got, slices.Repeat([]string{LuatSQL}, 6)) {
		t.Fatalf("luật = %v, muốn 6 × %s\n%s", got, LuatSQL, lietKe(vs))
	}
	for _, can := range []string{
		"dòng 35: squirrel.Expr nhận fmt.Sprintf(\"%s = ?\", loc.Cot) — chữ SQL truyền cho squirrel",
		"dòng 40: SelectBuilder.Limit nhận 10 — .Limit()/.Offset() của squirrel in số vào chữ SQL",
		"dòng 49: pool.Query nhận sql + \" LIMIT \" + strconv.Itoa(n) — trong store_dynamic.go",
	} {
		if !strings.Contains(lietKe(vs), can) {
			t.Errorf("không vi phạm nào chứa %q\n%s", can, lietKe(vs))
		}
	}
	khopLoi(t, loiDong, [][]string{
		{"internal/trading/cart/store_dynamic.go:14", "module trading/cart đọc chéo catalog.products"},
		{"internal/trading/cart/store_dynamic.go:27", "module trading/cart DELETE catalog.inventories", "(squirrel Delete)"},
	})

	// Sửa đúng cách: bỏ các dòng đỏ; cart khai cross-read và bỏ câu xoá.
	viet("internal/catalog/product/store_dynamic.go", `package product

import (
	"context"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/tmp/internal/platform/pg"
)

const bang = `+"`"+`"catalog"."products"`+"`"+`

func cot(c string) string { return bang + "." + pg.IdentQuote(c) }

func Tim(ctx context.Context, pool *pgxpool.Pool, id string, n int) error {
	b := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(bang).
		Where(sq.Expr(cot("id")+" = ?", id)).
		OrderBy(cot("created_at") + " DESC").
		Suffix("LIMIT ? OFFSET ?", n+1, 0)
	sql, args, err := b.ToSql()
	if err != nil {
		return err
	}
	_, err = pool.Query(ctx, sql, args...)
	return err
}
`)
	viet("internal/trading/cart/store_dynamic.go", `// cross-read: catalog.products (chủ: catalog/product)
package cart

import (
	"context"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/tmp/internal/platform/pg"
)

func Dem(ctx context.Context, pool *pgxpool.Pool) error {
	b := sq.Select("count(*)").
		From(pg.IdentQuote("catalog", "products")).
		Where(sq.Eq{pg.IdentQuote("status"): 1}).PlaceholderFormat(sq.Dollar)
	sql, args, err := b.ToSql()
	if err != nil {
		return err
	}
	_, err = pool.Query(ctx, sql, args...)
	return err
}
`)
	if _, vs, loiDong := nap(); len(vs)+len(loiDong) != 0 {
		t.Errorf("đã gỡ vi phạm mà vẫn đỏ:\n%s  %s", lietKe(vs), strings.Join(loiDong, "\n  "))
	}
}
