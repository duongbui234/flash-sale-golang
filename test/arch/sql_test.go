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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Phần go/types của luật L6-sql (spec SP1 §12.2, ADR-004 §5 luật 6; phần luật
// thuần ở rules_test.go, luatSQL) và dữ kiện cho luật so-huu-dong
// (ownership_test.go). Chỉ stdlib go/ast + go/types, không golang.org/x/tools:
// chạy trên Info mà napKieu (deps_test.go) đã type-check cho mọi package có
// file xét SQL (laFileXetSQL: mọi file không _test.go ngoài cây test/).
//
// Kiểm TẠI SINK và tại chỗ chữ SQL đi vào squirrel, theo XUẤT XỨ của chữ đó,
// không lần theo luồng Sprintf → Exec (cần SSA): chặt hơn, mọi đường dựng
// chuỗi lúc chạy đều đỏ, có Sprintf hay không. Văn phạm xuất xứ:
//
//	SQLText := hằng biên dịch
//	         | pg.IdentQuote(…)                 (so bằng object: <module>/internal/platform/pg)
//	         | SQLText + SQLText
//	         | biến cục bộ mà MỌI phép gán trong hàm (=, :=, +=, var, ghi phần
//	           tử x[i] = … của slice/mảng, copy(x, …), append, range trên
//	           SQLText) đều là SQLText, và slice/mảng đó không lộ ra bí danh
//	           (khongBiDanh)
//	         | lời gọi hàm/method không export KHAI TRONG store_dynamic.go, một
//	           kết quả kiểu string hay []string, mà mọi biểu thức return đều là
//	           SQLText (kết quả đặt tên + defer/hàm lồng: không)
//	         | make([]string, …), []string{SQLText…}, [N]string{SQLText…},
//	           x[i] với x là SQLText
//	MapSạch  := literal map squirrel (khoá: ChoSQL riêng; kể cả &T tỉnh lược)
//	         | make(map squirrel) | new(map squirrel) | &literal map squirrel
//	         | chuyển kiểu sang map squirrel từ literal map hay MapSạch
//	         | biến cục bộ (map squirrel hay con trỏ tới nó) mà mọi phép gán
//	           đều là MapSạch
//	ĐốiSốSinkDB (store_dynamic.go) := hằng | kết quả thứ nhất của ToSql() của
//	           squirrel gán trong cùng hàm
//
// "Biến cục bộ" và "hàm" tính theo điểm bất động lớn nhất, không theo thứ tự
// câu lệnh (flow-insensitive): x = x + "…" vẫn là chữ SQL nếu phần còn lại là
// chữ SQL. Lấy địa chỉ &x, gán từ lời gọi nhiều kết quả, khoá của range, tham
// số, field, biến package: không phải chữ SQL. Báo nhầm thì viết lại code cho
// đúng văn phạm — không nguy hiểm; lọt mới nguy hiểm.
//
// Các bảo đảm giữ cho văn phạm trên là ranh giới kín (review cuối 1c.1 và
// đợt phá luật sau nó):
//   - squirrel chỉ được DÙNG trong store_dynamic.go (LoaiDungSquirrel ở file
//     khác, dù không import); gọi qua interface/ràng buộc tự khai khớp method
//     của squirrel cũng tính (khopQuaInterface);
//   - mọi Sqlizer/PlaceholderFormat là giá trị KIỂU CỦA SQUIRREL dùng trực
//     tiếp, dựng ở store_dynamic.go nơi mọi chữ SQL đi vào (vị trí chữ, khoá
//     map) được kiểm; mọi QueryRewriter là của pgx: không kiểu tự cài
//     (LoaiTuCai), không struct nhúng kiểu squirrel, không tham số kiểu generic
//     mang kiểu squirrel (LoaiCam, lượt vá hẹp sau re-review). Nhờ đó ToSql()
//     trên sq.Sqlizer, kiểu có tên của squirrel ở vị trí chữ và giá trị bind
//     (squirrel chèn chữ SQL của Sqlizer nằm ở bind) đều an toàn;
//   - vị trí chữ chỉ nhận chữ theo văn phạm, kiểu của squirrel hay kiểu cơ bản
//     vô hại — không nhận interface khác (choViTriChu);
//   - map squirrel (và con trỏ tới nó) dùng như giá trị phải sạch, không lọt
//     ra chỗ ghi khoá mà luật không thấy (xetGiaTriMapSquirrel);
//   - đường mà chữ SQL đi qua không kiểm được thì cấm hẳn (LoaiCam):
//     sq.ConcatExpr (phần tử []interface{} in nguyên văn); giao thức thô của
//     pgconn (PgConn.Frontend/Conn/Hijack, hook transport của pgconn.Config);
//     ghi field sink ngoài literal/phép gán/&field (chuyển kiểu, struct trùng
//     cấu trúc, Decode/Unmarshal*, giá trị chứa kiểu sink lọt ra hàm ngoài
//     module và ngoài pgx hay vào interface); struct nhúng kiểu squirrel
//     (xetNhungSquirrel, xetNhungNgoai); khởi tạo generic với đối số kiểu chứa
//     kiểu squirrel và tham số kiểu có ràng buộc nhắc kiểu squirrel
//     (xetKhoiTaoGeneric, xetThamSoKieu) — thân generic dùng T như chính kiểu
//     squirrel (T(m), t[k] = v) mà luật, xét theo kiểu tĩnh T, không thấy;
//   - field chữ của pgx (QueuedQuery.SQL, pgproto3.Parse.Query/Query.String,
//     TxOptions) và tên bảng/cột của CopyFrom là sink.

// choSQLCuaPkg trả, cho từng file (rel) của một package đã type-check, một File
// chỉ mang dữ kiện SQL: SQL (L6-sql), SoDungSquirrel và SoKhoiTaoGeneric cho
// mọi file; HangSQL, ViTriBang, GoiGhi, CrossRead (so-huu-dong) cho
// store_dynamic.go.
func choSQLCuaPkg(fset *token.FileSet, module string, files map[string]*ast.File, info *types.Info) map[string]File {
	p := moiPhanTich(fset, module, files, info)
	tuCai := p.kieuTuCai(files)
	out := map[string]File{}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		af := files[rel]
		q := &quet{p: p, laDong: path.Base(rel) == fileDynamic, daDung: map[ast.Node]bool{},
			daNhung: map[*types.Struct]bool{}}
		duyetCoCha(af, q.xet)
		f := File{SQL: append(tuCai[rel], q.cho...), GoiGhi: q.goiGhi, SoDungSquirrel: q.soDung,
			SoKhoiTaoGeneric: q.soKhoiTao}
		if q.laDong {
			f.HangSQL, f.ViTriBang = p.hangChuoi(af), p.viTriBang(af)
			f.CrossRead = crossRead(af)
		}
		if len(f.SQL)+len(f.HangSQL)+len(f.ViTriBang)+len(f.GoiGhi)+len(f.CrossRead)+f.SoDungSquirrel+
			f.SoKhoiTaoGeneric > 0 {
			out[rel] = f
		}
	}
	return out
}

// Chữ ký của hai method mà squirrel gọi để lấy CHỮ SQL từ giá trị người dùng
// đưa vào: Sqlizer.ToSql (squirrel.go:19) và PlaceholderFormat.
// ReplacePlaceholders (placeholder.go:13, gọi trên cả câu ở ToSql của mọi
// builder). Kiểu tự viết cài một trong hai là đường chèn chữ SQL tuỳ ý.
var (
	chuKyToSql = types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewParam(token.NoPos, nil, "", types.Typ[types.String]),
		types.NewParam(token.NoPos, nil, "", types.NewSlice(types.NewInterfaceType(nil, nil))),
		types.NewParam(token.NoPos, nil, "", types.Universe.Lookup("error").Type())), false)
	chuKyReplacePlaceholders = types.NewSignatureType(nil, nil, nil,
		types.NewTuple(types.NewParam(token.NoPos, nil, "", types.Typ[types.String])),
		types.NewTuple(
			types.NewParam(token.NoPos, nil, "", types.Typ[types.String]),
			types.NewParam(token.NoPos, nil, "", types.Universe.Lookup("error").Type())), false)
)

// kieuTuCai: ChoSQL LoaiTuCai cho mọi kiểu có tên (không phải alias, không
// phải interface; khai ở cấp package hay trong hàm, kể cả generic) của package
// mà tập method của T hoặc *T có ToSql/ReplacePlaceholders đúng chữ ký của
// squirrel.Sqlizer/PlaceholderFormat, với method KHÔNG thuộc squirrel (khai
// tại chỗ hay thăng cấp từ field nhúng không phải squirrel), hay có
// RewriteQuery đúng chữ ký của pgx.QueryRewriter mà method KHÔNG thuộc pgx —
// pgx thay CẢ câu hằng của sink bằng chữ mà RewriteQuery trả khi một
// QueryRewriter đứng đầu tham số bind của Exec/Query/QueryRow/SendBatch
// (conn.go:509/789/979). pgx.NamedArgs nhúng thì method thuộc pgx: qua. Nhúng
// kiểu của squirrel thì method thuộc squirrel — không phải tự cài, nhưng bọc
// giá trị squirrel bằng nhúng là cam (xetNhungSquirrel). Cùng hai luật cam đó
// (nhúng, generic mang kiểu squirrel), luật này giữ tiền đề: mọi giá trị
// Sqlizer/PlaceholderFormat trong code production là giá trị kiểu của squirrel
// dùng trực tiếp, dựng ở store_dynamic.go nơi chữ SQL đi vào được kiểm; mọi
// QueryRewriter đều của pgx — nên L6-sql nhận ToSql() gọi trên interface
// sq.Sqlizer (sink), nhận kiểu có tên của squirrel ở vị trí chữ, và miễn tham
// số bind (của squirrel lẫn của sink).
// Giới hạn: kiểu của thư viện ngoài cài các interface đó không bị xét (go.mod
// hiện không có thư viện nào như vậy ngoài squirrel và pgx).
func (p *phanTich) kieuTuCai(files map[string]*ast.File) map[string][]ChoSQL {
	relCua := map[string]string{}
	for rel, af := range files {
		relCua[p.fset.File(af.Pos()).Name()] = rel
	}
	type methodCam struct {
		ten, iface string
		chuKy      *types.Signature
		cuaThuVien func(fn *types.Func) bool
	}
	cam := []methodCam{
		{"ToSql", "squirrel.Sqlizer", chuKyToSql, laSquirrel},
		{"ReplacePlaceholders", "squirrel.PlaceholderFormat", chuKyReplacePlaceholders, laSquirrel},
	}
	// pgx.QueryRewriter: chữ ký nhắc *pgx.Conn, nên kiểu cài nó ở package có
	// pgx trong bao đóng import — lấy chữ ký từ chính interface của pgx.
	for _, pk := range p.pkgBaoVeCua() {
		if pk.Path() != "github.com/jackc/pgx/v5" {
			continue
		}
		if tn, ok := pk.Scope().Lookup("QueryRewriter").(*types.TypeName); ok {
			if it, ok := tn.Type().Underlying().(*types.Interface); ok && it.NumMethods() == 1 {
				cam = append(cam, methodCam{"RewriteQuery", "pgx.QueryRewriter", it.Method(0).Type().(*types.Signature),
					func(fn *types.Func) bool { return fn.Pkg() == pk }})
			}
		}
	}
	out := map[string][]ChoSQL{}
	for id, obj := range p.info.Defs {
		tn, ok := obj.(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		named, ok := tn.Type().(*types.Named)
		if !ok || types.IsInterface(named) {
			continue
		}
		for _, m := range cam {
			for _, t := range []types.Type{named, types.NewPointer(named)} {
				sel := types.NewMethodSet(t).Lookup(nil, m.ten)
				if sel == nil {
					continue
				}
				fn, ok := sel.Obj().(*types.Func)
				if !ok || !types.Identical(fn.Type(), m.chuKy) {
					continue
				}
				if m.cuaThuVien(fn) {
					continue // thăng cấp từ thư viện; nhúng kiểu squirrel: xetNhungSquirrel
				}
				pos := p.fset.Position(id.Pos())
				out[relCua[pos.Filename]] = append(out[relCua[pos.Filename]], ChoSQL{Dong: pos.Line, Loai: LoaiTuCai,
					Nhan: m.iface, Ma: "type " + tn.Name() + " (method " + m.ten + ")", XuatXu: XuatXuKhac})
				break
			}
		}
	}
	for rel := range out {
		slices.SortFunc(out[rel], func(a, b ChoSQL) int { return a.Dong - b.Dong })
	}
	return out
}

// duyetCoCha duyệt cây như ast.Inspect, kèm ngan là các tổ tiên của nút (không
// gồm chính nút, gần nhất ở cuối). xet trả false: không đi vào con.
func duyetCoCha(goc ast.Node, xet func(n ast.Node, ngan []ast.Node) bool) {
	var ngan []ast.Node
	ast.Inspect(goc, func(n ast.Node) bool {
		if n == nil {
			ngan = ngan[:len(ngan)-1]
			return true
		}
		if !xet(n, ngan) {
			return false
		}
		ngan = append(ngan, n)
		return true
	})
}

// chaCua: tổ tiên gần nhất không phải ngoặc của e; con là node con trực tiếp
// của cha chứa e (e cùng các ngoặc bọc nó); i là chỉ số của cha trong ngan
// (-1 nếu không có).
func chaCua(e ast.Node, ngan []ast.Node) (cha, con ast.Node, i int) {
	con = e
	for i = len(ngan) - 1; i >= 0; i-- {
		if _, ok := ngan[i].(*ast.ParenExpr); !ok {
			return ngan[i], con, i
		}
		con = ngan[i]
	}
	return nil, con, -1
}

// quet giữ dữ kiện SQL của một file trong lượt duyệt choSQLCuaPkg.
type quet struct {
	p         *phanTich
	laDong    bool // file là store_dynamic.go
	cho       []ChoSQL
	goiGhi    []GoiGhi
	soDung    int
	soKhoiTao int                    // số Info.Instances trong file (chốt không xanh rỗng)
	daDung    map[ast.Node]bool      // chỗ dùng squirrel (ngoài store_dynamic.go) đã ghi: một ChoSQL mỗi node
	daNhung   map[*types.Struct]bool // struct khai ngoài phần được xét đã báo (xetNhungNgoai): một lần mỗi file
}

func (q *quet) xet(n ast.Node, ngan []ast.Node) bool {
	p := q.p
	switch n := n.(type) {
	case *ast.CallExpr:
		if c, ok := p.choSink(n); ok {
			q.cho = append(q.cho, c)
		}
		q.cho = append(q.cho, p.choCopyFrom(n)...)
		if q.laDong {
			q.cho = append(q.cho, p.choLoiGoiSquirrel(n)...)
			if g, ok := p.goiGhi(n); ok {
				q.goiGhi = append(q.goiGhi, g)
			}
		}
		q.xetGoiKieuSquirrel(n)
		q.xetChuyenKieuSink(n)
	case *ast.CompositeLit:
		q.cho = append(q.cho, p.choTruongSinkLiteral(n)...)
		q.xetLiteralSquirrel(n)
	case *ast.AssignStmt:
		q.cho = append(q.cho, p.choTruongSinkGan(n)...)
		q.xetGhiPhanTuSquirrel(n)
	case *ast.UnaryExpr:
		if c, ok := p.choTruongSinkDiaChi(n); ok {
			q.cho = append(q.cho, c)
		}
	case *ast.StructType:
		q.xetHinhSink(n)
		q.xetNhungSquirrel(n)
	case *ast.Ident:
		q.xetThamChieuSquirrel(n, ngan)
		q.xetThamChieuCam(n, ngan)
		q.xetKhoiTaoGeneric(n)
	case *ast.FuncType:
		q.xetThamSoKieu(n.TypeParams)
	case *ast.TypeSpec:
		q.xetThamSoKieu(n.TypeParams)
	}
	if e, ok := n.(ast.Expr); ok {
		q.xetGiaTriMapSquirrel(e, ngan)
		q.xetVatChuaMapSquirrel(e, ngan)
		q.xetLotSink(e, ngan)
		q.xetNhungNgoai(e)
	}
	return true
}

// ---- squirrel chỉ dùng trực tiếp: không nhúng, không qua generic ----
//
// Lượt vá hẹp sau re-review (residual-findings R1–R3): luật xét chữ SQL theo
// KIỂU TĨNH, nên giá trị squirrel "đội lốt" kiểu khác thì lọt:
//   - struct nhúng kiểu squirrel (struct{ sq.Eq }) là Sqlizer mà squirrel
//     không dựng — khoá ghi được qua field nhúng ngoài tầm luật
//     (json.Unmarshal), rồi squirrel in khoá nguyên văn, ở vị trí chữ lẫn vị
//     trí bind (N3, N3b; N3c qua alias ở file khác);
//   - thân hàm/kiểu generic thao tác tham số kiểu như chính kiểu squirrel mà
//     nó được khởi tạo — T(m) từ map thường, t[k] = v, trả về Sqlizer (R1, R3).
// Nên cả hai đều cam, ở mọi file xét SQL.

// lyDoNhung: phần giải thích chung của vi phạm nhúng kiểu squirrel.
const lyDoNhung = " (squirrel chỉ được dùng trực tiếp, không bọc bằng nhúng: struct nhúng kiểu squirrel mang " +
	"method của squirrel — là Sqlizer mà squirrel không dựng; khoá của map squirrel nhúng ghi được qua field " +
	"nhúng mà luật không thấy, vd json.Unmarshal, rồi squirrel in nguyên văn, kể cả ở vị trí bind)"

// xetNhungSquirrel: kiểu struct viết trong file (có tên hay ẩn danh, ở bất kỳ
// đâu: khai biến, field, tham số, kết quả, literal, chuyển kiểu, đối số kiểu)
// nhúng kiểu squirrel — trực tiếp hay lồng qua kiểu struct của phần được xét
// (nhungSquirrel) ⇒ cam.
func (q *quet) xetNhungSquirrel(st *ast.StructType) {
	t, ok := q.p.info.TypeOf(st).(*types.Struct)
	if !ok {
		return
	}
	sqt, qua := q.p.nhungSquirrel(t)
	if sqt == nil {
		return
	}
	nhan := "nhúng " + tenKieu(sqt)
	if qua != "" {
		nhan += " (qua " + qua + ")"
	}
	q.cho = append(q.cho, ChoSQL{Dong: q.dong(st), Loai: LoaiCam, Nhan: nhan,
		Ma: rutGon(types.ExprString(st)) + lyDoNhung, XuatXu: XuatXuKhac})
}

// nhungSquirrel: kiểu squirrel mà struct st NHÚNG — trực tiếp (field nhúng có
// kiểu, sau alias và con trỏ, của package squirrel) hay lồng qua field nhúng
// có kiểu struct khai trong phần được xét — kiểu có tên, hay alias tới struct
// ẩn danh (kiểu trung gian cũng đỏ ở chỗ khai; kiểu khai ngoài phần được xét
// thì xetNhungNgoai bắt) — cùng tên các field nhúng trung gian; nil nếu không.
func (p *phanTich) nhungSquirrel(st *types.Struct) (types.Type, string) {
	da := map[*types.Struct]bool{}
	var tim func(st *types.Struct) (types.Type, []string)
	tim = func(st *types.Struct) (types.Type, []string) {
		if da[st] {
			return nil, nil
		}
		da[st] = true
		for f := range st.Fields() {
			if !f.Embedded() {
				continue
			}
			t := types.Unalias(f.Type())
			if ct, ok := t.(*types.Pointer); ok {
				t = types.Unalias(ct.Elem())
			}
			if laKieuSquirrel(t) {
				return t, nil
			}
			var s *types.Struct
			switch u := t.(type) {
			case *types.Named:
				if p.laPkgXet(u.Obj().Pkg()) {
					s, _ = u.Underlying().(*types.Struct)
				}
			case *types.Struct: // alias tới struct ẩn danh: khai ở đâu thì field của nó thuộc package đó
				if u.NumFields() > 0 && p.laPkgXet(u.Field(0).Pkg()) {
					s = u
				}
			}
			if s == nil {
				continue
			}
			if kq, qua := tim(s); kq != nil {
				return kq, append([]string{f.Name()}, qua...)
			}
		}
		return nil, nil
	}
	kq, qua := tim(st)
	return kq, strings.Join(qua, " → ")
}

// xetNhungNgoai: kiểu struct khai NGOÀI phần được xét — package ngoài module
// hay dưới cây test/, không file nào của nó bị L6-sql xét — mà nhúng kiểu
// squirrel, có mặt trong kiểu của e (Info.Types, Defs, Uses, Instances; qua
// con trỏ, slice, mảng, map, chan, field, chữ ký hàm, interface, đối số kiểu,
// kiểu nền của kiểu có tên khai ngoài) ⇒ cam, một lần mỗi struct mỗi file, ở
// chỗ đầu tiên. Struct viết trong file được xét thì xetNhungSquirrel báo ở
// chỗ viết.
func (q *quet) xetNhungNgoai(e ast.Expr) {
	p := q.p
	var ds []types.Type
	if tv, ok := p.info.Types[e]; ok {
		ds = append(ds, tv.Type)
	}
	if id, ok := e.(*ast.Ident); ok {
		for _, o := range []types.Object{p.info.Defs[id], p.info.Uses[id]} {
			if o != nil {
				ds = append(ds, o.Type())
			}
		}
		if in, ok := p.info.Instances[id]; ok {
			ds = append(append(ds, in.Type), slices.Collect(in.TypeArgs.Types())...)
		}
	}
	for _, t := range ds {
		st, ok := p.duyetNhungNgoai().tim(t).(*types.Struct)
		if !ok || q.daNhung[st] {
			continue
		}
		q.daNhung[st] = true
		var f *types.Var
		for g := range st.Fields() {
			if g.Embedded() && laKieuSquirrel(g.Type()) {
				f = g
				break
			}
		}
		sqt := types.Unalias(f.Type())
		if ct, ok := sqt.(*types.Pointer); ok {
			sqt = types.Unalias(ct.Elem())
		}
		noi := "?"
		if f.Pkg() != nil {
			noi = f.Pkg().Path()
		}
		q.cho = append(q.cho, ChoSQL{Dong: q.dong(e), Loai: LoaiCam,
			Nhan: "nhúng " + tenKieu(sqt) + " (kiểu khai ở " + noi + ", ngoài phần luật xét)",
			Ma:   rutGon(types.ExprString(e)) + " mang " + rutGon(tenKieu(st)) + lyDoNhung, XuatXu: XuatXuKhac})
	}
}

// xetKhoiTaoGeneric: lời khởi tạo hàm hay kiểu generic ở id (Info.Instances —
// tường minh hay suy kiểu, generic khai ở file hay package khác) mà đối số
// kiểu là hay CHỨA kiểu squirrel (qua con trỏ, slice, mảng, map, chan, field,
// chữ ký hàm, method/phần nhúng của interface, số hạng union, đối số kiểu; alias
// đã mở) ⇒ cam, ở mọi file.
func (q *quet) xetKhoiTaoGeneric(id *ast.Ident) {
	in, ok := q.p.info.Instances[id]
	if !ok {
		return
	}
	q.soKhoiTao++
	var ds []string
	var trung types.Type
	for ta := range in.TypeArgs.Types() {
		ds = append(ds, tenKieu(ta))
		if trung == nil {
			trung = q.p.duyetGeneric().tim(ta)
		}
	}
	if trung == nil {
		return
	}
	q.cho = append(q.cho, ChoSQL{Dong: q.dong(id), Loai: LoaiCam, Nhan: "khởi tạo generic với kiểu " + tenKieu(trung),
		Ma: rutGon(id.Name+"["+strings.Join(ds, ", ")+"]") + " (thân hàm/kiểu generic dùng tham số kiểu như kiểu " +
			"squirrel — chuyển kiểu T(m) từ map thường, ghi khoá t[k] = v, trả về Sqlizer — mà luật, xét theo kiểu " +
			"tĩnh T, không thấy)", XuatXu: XuatXuKhac})
}

// xetThamSoKieu: tham số kiểu khai ở fl (hàm hay kiểu generic) mà ràng buộc
// NHẮC kiểu squirrel — nhúng sq.Sqlizer, ~sq.Eq, union, method, interface có
// tên nhắc squirrel ⇒ cam: khởi tạo bằng kiểu squirrel thì thân hàm dùng T
// như kiểu squirrel mà luật không thấy.
func (q *quet) xetThamSoKieu(fl *ast.FieldList) {
	if fl == nil {
		return
	}
	for _, f := range fl.List {
		for _, ten := range f.Names {
			tn, ok := q.p.info.Defs[ten].(*types.TypeName)
			if !ok {
				continue
			}
			tp, ok := tn.Type().(*types.TypeParam)
			if !ok {
				continue
			}
			trung := q.p.duyetRangBuoc().tim(tp.Constraint())
			if trung == nil {
				continue
			}
			q.cho = append(q.cho, ChoSQL{Dong: q.dong(ten), Loai: LoaiCam,
				Nhan: "tham số kiểu " + ten.Name + " (ràng buộc nhắc " + tenKieu(trung) + ")",
				Ma: rutGon(types.ExprString(f.Type)) + " (khởi tạo bằng kiểu squirrel thì thân hàm/kiểu dùng " + ten.Name +
					" như kiểu squirrel — T(m), t[k] = v — mà luật, xét theo kiểu tĩnh, không thấy)", XuatXu: XuatXuKhac})
		}
	}
}

// laPkgXet: package mà file của nó được L6-sql xét — trong module, ngoài cây
// test/ (laFileXetSQL; file _test.go không cung cấp kiểu cho code production).
func (p *phanTich) laPkgXet(pk *types.Package) bool {
	return pk != nil && duoi(pk.Path(), p.module) && !duoi(pk.Path(), p.module+"/"+relTest)
}

// coSquirrel: bao đóng import của pk có squirrel — chỉ kiểu của package như
// vậy mới nhắc được kiểu squirrel (kể cả qua alias của package khác).
func (p *phanTich) coSquirrel(pk *types.Package) bool {
	if pk == nil {
		return false
	}
	if v, co := p.coSq[pk]; co {
		return v
	}
	p.coSq[pk] = false // đồ thị import không có vòng; chặn cho chắc
	v := duoi(pk.Path(), importSquirrel) || slices.ContainsFunc(pk.Imports(), p.coSquirrel)
	p.coSq[pk] = v
	return v
}

// laNamedSquirrel: kiểu có tên (alias đã mở) của package squirrel.
func laNamedSquirrel(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && duoi(n.Obj().Pkg().Path(), importSquirrel)
}

// duyetGeneric: tìm kiểu squirrel trong đối số kiểu — không mở kiểu nền của
// kiểu có tên (thân generic chỉ thao tác được T qua ràng buộc: mọi đường cấu
// trúc tới kiểu squirrel đều cần một đối số kiểu khác mang thẳng kiểu đó).
func (p *phanTich) duyetGeneric() *duyetKieu {
	if p.dkGeneric == nil {
		p.dkGeneric = moiDuyetKieu(laNamedSquirrel, func(*types.Named) bool { return false })
	}
	return p.dkGeneric
}

// duyetRangBuoc: tìm kiểu squirrel trong ràng buộc của tham số kiểu — mở
// interface có tên (ràng buộc ghép từ interface khác) của package có squirrel
// trong bao đóng import.
func (p *phanTich) duyetRangBuoc() *duyetKieu {
	if p.dkRangBuoc == nil {
		p.dkRangBuoc = moiDuyetKieu(laNamedSquirrel, func(n *types.Named) bool {
			_, iface := n.Underlying().(*types.Interface)
			return iface && p.coSquirrel(n.Obj().Pkg())
		})
	}
	return p.dkRangBuoc
}

// duyetNhungNgoai: tìm struct khai ngoài phần được xét nhúng kiểu squirrel —
// mở kiểu nền của kiểu có tên khai ngoài phần được xét (không phải squirrel)
// mà package có squirrel trong bao đóng import.
func (p *phanTich) duyetNhungNgoai() *duyetKieu {
	if p.dkNhungNgoai == nil {
		p.dkNhungNgoai = moiDuyetKieu(func(t types.Type) bool {
			st, ok := t.(*types.Struct)
			if !ok {
				return false
			}
			for f := range st.Fields() {
				if f.Embedded() && laKieuSquirrel(f.Type()) && !p.laPkgXet(f.Pkg()) &&
					(f.Pkg() == nil || !duoi(f.Pkg().Path(), importSquirrel)) {
					return true
				}
			}
			return false
		}, func(n *types.Named) bool {
			pk := n.Obj().Pkg()
			return pk != nil && !duoi(pk.Path(), importSquirrel) && !p.laPkgXet(pk) && p.coSquirrel(pk)
		})
	}
	return p.dkNhungNgoai
}

// duyetKieu tìm trong đồ thị kiểu một nút thoả thay: từ t đi qua alias (đã
// mở), con trỏ, slice, mảng, map, chan, field của struct, chữ ký hàm, method
// và phần nhúng của interface, số hạng union, đối số kiểu của kiểu có tên — và
// kiểu nền của kiểu có tên khi mo cho phép. Tham số kiểu không mở. Kết quả nhớ
// theo nút; "không thấy" có cắt vòng giữa chừng (kiểu đệ quy) thì không nhớ,
// như chuaSinkQuaThamChieu.
type duyetKieu struct {
	thay func(t types.Type) bool
	mo   func(n *types.Named) bool
	nho  map[types.Type]types.Type // nút → nút thoả thay tìm được (nil: không có)
	dang map[types.Type]bool       // đường đi hiện tại
}

func moiDuyetKieu(thay func(types.Type) bool, mo func(*types.Named) bool) *duyetKieu {
	return &duyetKieu{thay: thay, mo: mo, nho: map[types.Type]types.Type{}, dang: map[types.Type]bool{}}
}

// tim: nút thoả thay đầu tiên trong t, nil nếu không có.
func (d *duyetKieu) tim(t types.Type) types.Type {
	kq, _ := d.di(t)
	return kq
}

func (d *duyetKieu) di(t types.Type) (types.Type, bool) {
	if t == nil {
		return nil, false
	}
	t = types.Unalias(t)
	if kq, co := d.nho[t]; co {
		return kq, false
	}
	if d.dang[t] {
		return nil, true
	}
	if d.thay(t) {
		d.nho[t] = t
		return t, false
	}
	var con []types.Type
	switch u := t.(type) {
	case *types.Named:
		con = slices.Collect(u.TypeArgs().Types())
		if d.mo(u) {
			con = append(con, u.Underlying())
		}
	case *types.Pointer:
		con = []types.Type{u.Elem()}
	case *types.Slice:
		con = []types.Type{u.Elem()}
	case *types.Array:
		con = []types.Type{u.Elem()}
	case *types.Chan:
		con = []types.Type{u.Elem()}
	case *types.Map:
		con = []types.Type{u.Key(), u.Elem()}
	case *types.Struct:
		for f := range u.Fields() {
			con = append(con, f.Type())
		}
	case *types.Signature:
		for v := range u.Params().Variables() {
			con = append(con, v.Type())
		}
		for v := range u.Results().Variables() {
			con = append(con, v.Type())
		}
	case *types.Tuple:
		for v := range u.Variables() {
			con = append(con, v.Type())
		}
	case *types.Interface:
		con = slices.Collect(u.EmbeddedTypes())
		for m := range u.ExplicitMethods() {
			con = append(con, m.Type())
		}
	case *types.Union:
		for tm := range u.Terms() {
			con = append(con, tm.Type())
		}
	}
	d.dang[t] = true
	cat := false
	for _, c := range con {
		kq, c2 := d.di(c)
		if kq != nil {
			delete(d.dang, t)
			d.nho[t] = kq
			return kq, false
		}
		cat = cat || c2
	}
	delete(d.dang, t)
	if !cat {
		d.nho[t] = nil
	}
	return nil, cat
}

// ---- ghi chữ SQL ngoài tầm luật (cam) ----

// Kiểu có field sink (truongSink: pgx.QueuedQuery, pgx.TxOptions,
// pgproto3.Parse, pgproto3.Query) chỉ an toàn khi mọi chỗ ghi field chữ SQL
// là literal, phép gán hay &field mà luật thấy (choTruongSink*). Những đường
// ghi khác bị cấm hẳn (phá luật sau đợt sửa review cuối 1c.1, góc 3):
//   - giao thức thô của pgconn (lyDoCam): PgConn.Frontend gửi thông điệp tự
//     dựng — kể cả kiểu tự cài pgproto3.FrontendMessage —, PgConn.Conn trả
//     net.Conn, PgConn.Hijack trả cả hai; không field sink nào kiểm được;
//   - Decode/Unmarshal* của kiểu sink: ghi field từ byte (lyDoCam);
//   - chuyển kiểu sang kiểu sink (hay con trỏ tới nó) từ kiểu khác, và kiểu
//     struct trùng cấu trúc một kiểu sink (bỏ qua tag): chép field chữ SQL
//     qua chuyển kiểu hay gán (struct không tên) mà luật không thấy;
//   - giá trị chứa kiểu sink qua con trỏ/slice/map/chan (field export) lọt ra
//     chỗ ghi field mà luật không thấy (lotSink).

// laKieuSink: kiểu có tên chứa field sink (truongSink).
func laKieuSink(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	return slices.ContainsFunc(truongSink, func(ts struct{ pkg, kieu, truong string }) bool {
		return n.Obj().Pkg().Path() == ts.pkg && n.Obj().Name() == ts.kieu
	})
}

// lyDoCam: fn (method của pgx) bị cấm hẳn, và vì sao; "" nếu không.
func lyDoCam(fn *types.Func) string {
	sig := fn.Type().(*types.Signature)
	if sig.Recv() == nil || fn.Pkg() == nil {
		return ""
	}
	r := sig.Recv().Type()
	if ct, ok := r.(*types.Pointer); ok {
		r = ct.Elem()
	}
	n, ok := types.Unalias(r).(*types.Named)
	if !ok {
		return ""
	}
	switch {
	case fn.Pkg().Path() == "github.com/jackc/pgx/v5/pgconn" && n.Obj().Name() == "PgConn" &&
		slices.Contains([]string{"Frontend", "Conn", "Hijack"}, fn.Name()):
		return "giao thức thô của pgconn: thông điệp tự dựng (pgproto3, kiểu tự cài FrontendMessage, byte ghi thẳng " +
			"net.Conn) tới thẳng Postgres, không qua sink nào"
	case laKieuSink(n) && (fn.Name() == "Decode" || strings.HasPrefix(fn.Name(), "Unmarshal")):
		return "ghi field chữ SQL của " + tenKieu(n) + " từ byte mà luật không thấy"
	}
	return ""
}

// xetThamChieuCam: id tham chiếu (gọi hay lấy giá trị) một method bị cấm
// (lyDoCam), trực tiếp hay qua interface/ràng buộc tự khai khớp.
func (q *quet) xetThamChieuCam(id *ast.Ident, ngan []ast.Node) {
	fn, ok := q.p.info.Uses[id].(*types.Func)
	if !ok {
		return
	}
	ly, nhan := lyDoCam(fn), tenHamSquirrel(fn)
	if ly == "" {
		u, ok := q.p.khopQuaInterface(fn)
		if !ok || u.cam == "" {
			return
		}
		ly, nhan = u.cam, nhanQuaInterface(fn, u.fn)
	}
	var e ast.Expr = id
	if cha, _, _ := chaCua(id, ngan); cha != nil {
		if sel, ok := cha.(*ast.SelectorExpr); ok && sel.Sel == id {
			e = sel
		}
	}
	q.cho = append(q.cho, ChoSQL{Dong: q.dong(id), Loai: LoaiCam, Nhan: nhan,
		Ma: rutGon(types.ExprString(e)) + " (" + ly + ")", XuatXu: XuatXuKhac})
}

// xetChuyenKieuSink: T(x) hay (*T)(x) với T là kiểu sink và x mang kiểu khác
// (struct trùng cấu trúc, bỏ qua tag): field chữ SQL chép qua chuyển kiểu.
func (q *quet) xetChuyenKieuSink(call *ast.CallExpr) {
	p := q.p
	tv, ok := p.info.Types[call.Fun]
	if !ok || !tv.IsType() || len(call.Args) != 1 {
		return
	}
	coSo := tv.Type
	if ct, ok := coSo.Underlying().(*types.Pointer); ok {
		coSo = ct.Elem()
	}
	nguon := p.info.TypeOf(call.Args[0])
	if !laKieuSink(coSo) || nguon == nil || types.Identical(nguon, tv.Type) || p.info.Types[call.Args[0]].IsNil() {
		return
	}
	q.cho = append(q.cho, ChoSQL{Dong: q.dong(call), Loai: LoaiCam, Nhan: "chuyển kiểu sang " + tenKieu(tv.Type),
		Ma: rutGon(types.ExprString(call)) + " (field chữ SQL chép từ " + tenKieu(p.info.TypeOf(call.Args[0])) +
			" mà luật không thấy)", XuatXu: XuatXuKhac})
}

// xetHinhSink: kiểu struct (có tên hay không) trùng cấu trúc một kiểu sink,
// bỏ qua tag — struct không tên gán thẳng được sang kiểu sink, struct có tên
// chuyển kiểu được: field chữ SQL chép mà luật không thấy.
func (q *quet) xetHinhSink(st *ast.StructType) {
	t := q.p.info.TypeOf(st)
	if t == nil {
		return
	}
	for _, s := range q.p.kieuSinkCua() {
		if types.IdenticalIgnoreTags(t, s.Underlying()) {
			q.cho = append(q.cho, ChoSQL{Dong: q.dong(st), Loai: LoaiCam, Nhan: "kiểu trùng cấu trúc " + tenKieu(s),
				Ma: rutGon(types.ExprString(st)) + " (gán hay chuyển kiểu sang " + tenKieu(s) +
					" chép field chữ SQL mà luật không thấy)", XuatXu: XuatXuKhac})
		}
	}
}

// xetLotSink: e mang kiểu chứa kiểu sink qua con trỏ/slice/map/chan (callee
// ghi được field chữ SQL) ở chỗ mà luật không thấy các lần ghi (lotSink).
func (q *quet) xetLotSink(e ast.Expr, ngan []ast.Node) {
	p := q.p
	if _, ngoac := e.(*ast.ParenExpr); ngoac {
		return
	}
	if id, ok := e.(*ast.Ident); ok && p.info.Defs[id] != nil {
		return
	}
	tv, ok := p.info.Types[e]
	if !ok || tv.IsType() || tv.IsNil() || !p.chuaSinkQuaThamChieu(tv.Type) {
		return
	}
	if ly := p.lotSink(e, ngan); ly != "" {
		q.cho = append(q.cho, ChoSQL{Dong: q.dong(e), Loai: LoaiCam, Nhan: "giá trị " + tenKieu(tv.Type),
			Ma: rutGon(types.ExprString(e)) + " (" + ly + ": field chữ SQL ghi được mà luật không thấy)", XuatXu: XuatXuKhac})
	}
}

// lotSink: e (kiểu chứa kiểu sink qua tham chiếu) có lọt ra chỗ ghi mà luật
// không thấy không — truyền cho hàm ngoài module và ngoài pgx, cho hàm qua
// giá trị hàm hay method của interface (không biết thân), cho tham số
// interface hay tham số kiểu; chuyển (ngầm) sang interface hay tham số kiểu;
// chuyển kiểu sang kiểu khác. Hàm của pgx và hàm của module nhận đúng kiểu
// (luật thấy mọi lần ghi bên trong) thì không. Trả lý do, "" nếu không lọt.
func (p *phanTich) lotSink(e ast.Expr, ngan []ast.Node) string {
	cha, con, i := chaCua(e, ngan)
	dich := func(t types.Type, nhan string) string {
		switch {
		case t == nil:
		case types.IsInterface(t):
			return nhan + " vào interface " + tenKieu(t)
		default:
			if _, ok := types.Unalias(t).(*types.TypeParam); ok {
				return nhan + " vào tham số kiểu"
			}
		}
		return ""
	}
	switch c := cha.(type) {
	case *ast.CallExpr:
		k := slices.IndexFunc(c.Args, func(a ast.Expr) bool { return a == con })
		if k < 0 {
			return ""
		}
		if tv, ok := p.info.Types[c.Fun]; ok && tv.IsType() {
			if types.Identical(tv.Type, p.info.TypeOf(e)) {
				return ""
			}
			return "chuyển kiểu sang " + tenKieu(tv.Type)
		}
		switch b := p.tenBuiltin(c); b {
		case "append", "copy", "len", "cap", "clear", "delete":
			return ""
		case "":
		default:
			return "truyền cho " + b
		}
		fn, lech := hamDuocGoi(c, p.info)
		if fn == nil {
			return "truyền cho hàm qua giá trị hàm"
		}
		laPgx := fn.Pkg() != nil && strings.HasPrefix(fn.Pkg().Path(), "github.com/jackc/pgx/")
		if laPgx && fn.Pkg().Path() == "github.com/jackc/pgx/v5/pgproto3" {
			return "" // mã hoá/gửi thông điệp; Frontend đã bị cấm hẳn
		}
		sig := fn.Type().(*types.Signature)
		switch {
		case laPgx:
			// pgx nhận đúng kiểu (SendBatch(*Batch), BeginTx(TxOptions)) thì
			// qua; tham số interface (Rows.Scan(dest ...any): pgx GHI vào) thì
			// xét như mọi hàm, ở dưới.
		case sig.Recv() != nil && types.IsInterface(sig.Recv().Type()):
			return "truyền cho method " + fn.Name() + " của interface (không biết thân hàm)"
		case fn.Pkg() == nil || !duoi(fn.Pkg().Path(), p.module):
			return "truyền cho " + tenHamSquirrel(fn) + " (hàm ngoài module và ngoài pgx)"
		}
		ps := sig.Params()
		j := k - lech
		if j < 0 || ps.Len() == 0 {
			return ""
		}
		t := ps.At(min(j, ps.Len()-1)).Type()
		if sig.Variadic() && j >= ps.Len()-1 && !c.Ellipsis.IsValid() {
			if s, ok := t.Underlying().(*types.Slice); ok {
				t = s.Elem()
			}
		}
		return dich(t, "truyền cho "+tenHamSquirrel(fn))
	case *ast.AssignStmt:
		if j := slices.IndexFunc(c.Rhs, func(r ast.Expr) bool { return r == con }); j >= 0 && len(c.Lhs) == len(c.Rhs) {
			return dich(p.info.TypeOf(c.Lhs[j]), "gán")
		}
	case *ast.ValueSpec:
		if j := slices.IndexFunc(c.Values, func(r ast.Expr) bool { return r == con }); j >= 0 && len(c.Names) == len(c.Values) {
			return dich(p.info.TypeOf(c.Names[j]), "khai báo")
		}
	case *ast.ReturnStmt:
		j := slices.IndexFunc(c.Results, func(r ast.Expr) bool { return r == con })
		if sig := p.hamBao(ngan[:i]); sig != nil && j >= 0 && j < sig.Results().Len() {
			return dich(sig.Results().At(j).Type(), "return")
		}
	case *ast.CompositeLit:
		return dich(p.kieuPhanTu(c, con), "phần tử")
	case *ast.KeyValueExpr:
		if c.Value == con && i >= 1 {
			if lit, ok := ngan[i-1].(*ast.CompositeLit); ok {
				return dich(p.kieuPhanTu(lit, c), "phần tử")
			}
		}
	case *ast.SendStmt:
		if ch, ok := p.info.TypeOf(c.Chan).Underlying().(*types.Chan); ok && c.Value == con {
			return dich(ch.Elem(), "gửi qua channel")
		}
	}
	return ""
}

// chuaSinkQuaThamChieu: giá trị kiểu t cho phép bên nhận GHI field của một
// kiểu sink — kiểu sink sau ít nhất một con trỏ, slice, map hay chan, đi qua
// field export (json.Unmarshal và reflect chỉ ghi field export) và mảng.
func (p *phanTich) chuaSinkQuaThamChieu(t types.Type) bool {
	if len(p.kieuSinkCua()) == 0 {
		return false // package không có pgx trong bao đóng import
	}
	// xet trả (kết quả, có cắt vòng trên đường đi không): "false" có cắt vòng
	// chưa chắc đúng (kiểu đệ quy lẫn nhau), nên không vào bộ nhớ đệm.
	dangXet := map[khoaChuaSink]bool{} // đường đi hiện tại
	var xet func(t types.Type, thamChieu bool) (bool, bool)
	xet = func(t types.Type, thamChieu bool) (bool, bool) {
		t = types.Unalias(t)
		if n, ok := t.(*types.Named); ok {
			if laKieuSink(n) {
				return thamChieu, false
			}
			k := khoaChuaSink{n, thamChieu}
			if v, co := p.chuaSink[k]; co {
				return v, false
			}
			if dangXet[k] {
				return false, true
			}
			dangXet[k] = true
			v, cat := xet(n.Underlying(), thamChieu)
			delete(dangXet, k)
			if v || !cat {
				p.chuaSink[k] = v
			}
			return v, cat && !v
		}
		var con []types.Type
		tc := true
		switch u := t.(type) {
		case *types.Pointer:
			con = []types.Type{u.Elem()}
		case *types.Slice:
			con = []types.Type{u.Elem()}
		case *types.Map:
			con = []types.Type{u.Key(), u.Elem()}
		case *types.Chan:
			con = []types.Type{u.Elem()}
		case *types.Array:
			con, tc = []types.Type{u.Elem()}, thamChieu
		case *types.Struct:
			for f := range u.Fields() {
				if f.Exported() {
					con = append(con, f.Type())
				}
			}
			tc = thamChieu
		}
		catBatKy := false
		for _, c := range con {
			v, cat := xet(c, tc)
			if v {
				return true, false
			}
			catBatKy = catBatKy || cat
		}
		return false, catBatKy
	}
	v, _ := xet(t, false)
	return v
}

// khoaChuaSink: kiểu có tên, và đã qua con trỏ/slice/map/chan hay chưa.
type khoaChuaSink struct {
	n  *types.Named
	tc bool
}

// kieuSinkCua: các kiểu sink có trong bao đóng import của package đang xét.
func (p *phanTich) kieuSinkCua() []*types.Named {
	if p.kieuSink != nil {
		return *p.kieuSink
	}
	var ra []*types.Named
	for _, pk := range p.baoDongImport() {
		for _, ts := range truongSink {
			if pk.Path() != ts.pkg {
				continue
			}
			if tn, ok := pk.Scope().Lookup(ts.kieu).(*types.TypeName); ok {
				if n, ok := tn.Type().(*types.Named); ok && !slices.Contains(ra, n) {
					ra = append(ra, n)
				}
			}
		}
	}
	p.kieuSink = &ra
	return ra
}

// dung ghi một chỗ DÙNG squirrel ở file khác store_dynamic.go (LoaiDungSquirrel,
// một ChoSQL mỗi node).
func (q *quet) dung(n ast.Node, dong int, nhan string) {
	if q.daDung[n] {
		return
	}
	q.daDung[n] = true
	q.cho = append(q.cho, ChoSQL{Dong: dong, Loai: LoaiDungSquirrel, Nhan: nhan,
		Ma: rutGon(q.p.maNgan(n.(ast.Expr))), XuatXu: XuatXuKhac})
}

// xetGiaTriMapSquirrel: e có kiểu map của squirrel (review cuối 1c.1 C1), hay
// con trỏ tới nó (*sq.Eq cũng cài ToSql, Where nhận — phá luật góc 3).
// squirrel in khoá của Eq/Lt/… nguyên văn vào chữ SQL, và map là kiểu tham
// chiếu: ai cầm map đều ghi thêm khoá được. Nên ở mọi chỗ DÙNG giá trị map
// squirrel như giá trị (nguCanhMap), giá trị phải SẠCH theo văn phạm (laChu):
// literal (kể cả &T tỉnh lược), make, new, &literal, chuyển kiểu từ literal
// map, biến cục bộ mà mọi phép gán đều sạch — khoá thì xét ở từng chỗ ghi
// (literal, x[k] = v, (*p)[k] = v). Tham số, field, biến package, kết quả
// hàm, phần tử slice, sq.Eq(m) với m không phải literal: không kiểm được khoá
// ⇒ khac. Map squirrel lọt ra chỗ ghi khoá mà luật không thấy (hàm ngoài
// squirrel — maps.Copy, hàm có tham số map thường, json.Unmarshal —, kiểu map
// thường, tham số kiểu; con trỏ vào interface) ⇒ khac, sạch hay không. Ngoài
// store_dynamic.go: mọi chỗ dùng là dung-squirrel.
func (q *quet) xetGiaTriMapSquirrel(e ast.Expr, ngan []ast.Node) {
	p := q.p
	if _, ngoac := e.(*ast.ParenExpr); ngoac {
		return
	}
	if id, ok := e.(*ast.Ident); ok && p.info.Defs[id] != nil {
		return // tên đang được khai báo, không phải chỗ dùng
	}
	tv, ok := p.info.Types[e]
	if !ok || tv.IsType() || !laMapSquirrel(tv.Type) && !laConTroMapSquirrel(tv.Type) {
		return
	}
	loai, nhan := p.nguCanhMap(e, tv.Type, ngan)
	switch {
	case loai == mapTrungTinh, loai == mapGanCucBo:
	case !q.laDong:
		q.dung(e, q.dong(e), "giá trị "+tenKieu(tv.Type)+" ("+nhan+")")
	case loai == mapLot:
		q.cho = append(q.cho, ChoSQL{Dong: q.dong(e), Loai: LoaiSquirrel, Nhan: nhan,
			Ma: rutGon(types.ExprString(e)) + " (map squirrel lọt ra chỗ ghi thêm khoá mà luật không thấy)", XuatXu: XuatXuKhac})
	default:
		c := p.cho(e, LoaiSquirrel, nhan, false)
		if c.XuatXu == XuatXuKhac {
			c.Ma += " (map squirrel không phải literal, make, chuyển kiểu từ literal hay biến cục bộ sạch: không kiểm được khoá)"
		}
		q.cho = append(q.cho, c)
	}
}

// nguCanhMap: một biểu thức kiểu map squirrel đang được dùng thế nào.
type nguCanhMap int

const (
	mapTrungTinh nguCanhMap = iota // không dùng như giá trị: x[k], *p, len/delete/clear, range, vế trái, so với nil, gán vào _
	mapGanCucBo                    // vế phải gán vào biến cục bộ kiểu map squirrel: độ sạch đi theo biến (điểm bất động)
	mapDung                        // dùng như giá trị: phải sạch
	mapLot                         // lọt ra chỗ ghi thêm khoá mà luật không thấy
)

// nguCanhMap: ngữ cảnh của e (kiểu kieu: map squirrel hay con trỏ tới nó).
func (p *phanTich) nguCanhMap(e ast.Expr, kieu types.Type, ngan []ast.Node) (nguCanhMap, string) {
	cha, con, i := chaCua(e, ngan)
	switch c := cha.(type) {
	case *ast.IndexExpr:
		if c.X == con {
			return mapTrungTinh, ""
		}
	case *ast.StarExpr:
		return mapTrungTinh, "" // *p: map sau con trỏ được xét ở chỗ dùng nó
	case *ast.SelectorExpr:
		if c.Sel == con {
			return mapTrungTinh, ""
		}
		return mapDung, "receiver ." + c.Sel.Name
	case *ast.RangeStmt, *ast.BinaryExpr, *ast.SwitchStmt, *ast.CaseClause, *ast.ExprStmt, *ast.Field:
		return mapTrungTinh, ""
	case *ast.AssignStmt:
		if slices.ContainsFunc(c.Lhs, func(l ast.Expr) bool { return l == con }) {
			return mapTrungTinh, ""
		}
		if j := slices.IndexFunc(c.Rhs, func(r ast.Expr) bool { return r == con }); j >= 0 && len(c.Lhs) == len(c.Rhs) {
			return p.dichGan(c.Lhs[j], kieu)
		}
		return mapDung, "gán"
	case *ast.ValueSpec:
		if slices.ContainsFunc(c.Names, func(n *ast.Ident) bool { return n == con }) {
			return mapTrungTinh, ""
		}
		if j := slices.IndexFunc(c.Values, func(r ast.Expr) bool { return r == con }); j >= 0 && len(c.Names) == len(c.Values) {
			return p.dichGan(c.Names[j], kieu)
		}
		return mapDung, "khai báo"
	case *ast.ReturnStmt:
		j := slices.IndexFunc(c.Results, func(r ast.Expr) bool { return r == con })
		if sig := p.hamBao(ngan[:i]); sig != nil && j >= 0 && j < sig.Results().Len() {
			return theoKieuDich(kieu, sig.Results().At(j).Type(), "return")
		}
		return mapDung, "return"
	case *ast.CompositeLit:
		return theoKieuDich(kieu, p.kieuPhanTu(c, con), "phần tử của "+rutGon(types.ExprString(c.Type)))
	case *ast.KeyValueExpr:
		if c.Key == con || i < 1 {
			return mapTrungTinh, ""
		}
		if lit, ok := ngan[i-1].(*ast.CompositeLit); ok {
			return theoKieuDich(kieu, p.kieuPhanTu(lit, c), "phần tử của "+rutGon(types.ExprString(lit.Type)))
		}
		return mapDung, "phần tử"
	case *ast.SendStmt:
		if ch, ok := p.info.TypeOf(c.Chan).Underlying().(*types.Chan); ok {
			return theoKieuDich(kieu, ch.Elem(), "gửi qua channel")
		}
		return mapDung, "gửi qua channel"
	case *ast.UnaryExpr:
		return mapDung, c.Op.String()
	case *ast.CallExpr:
		if c.Fun == con {
			return mapTrungTinh, ""
		}
		if tv, ok := p.info.Types[c.Fun]; ok && tv.IsType() {
			switch {
			case laMapSquirrel(tv.Type), laConTroMapSquirrel(tv.Type):
				return mapTrungTinh, "" // biểu thức chuyển kiểu mang độ sạch của toán hạng
			case types.IsInterface(tv.Type):
				return theoKieuDich(kieu, tv.Type, "chuyển kiểu sang "+tenKieu(tv.Type))
			}
			return mapLot, "chuyển kiểu sang " + tenKieu(tv.Type)
		}
		switch b := p.tenBuiltin(c); b {
		case "len", "delete", "clear":
			return mapTrungTinh, ""
		case "append":
			if s, ok := p.info.TypeOf(c).Underlying().(*types.Slice); ok {
				return theoKieuDich(kieu, s.Elem(), "append")
			}
			return mapDung, "append"
		case "":
		default:
			return mapDung, b
		}
		if fn, _ := hamDuocGoi(c, p.info); fn != nil && laSquirrel(fn) {
			return mapDung, tenHamSquirrel(fn)
		}
		return mapLot, rutGon(types.ExprString(c.Fun)) + " (hàm ngoài squirrel)"
	}
	return mapDung, "dùng"
}

// dichGan: ngữ cảnh của giá trị map squirrel (kiểu kieu) gán vào l.
func (p *phanTich) dichGan(l ast.Expr, kieu types.Type) (nguCanhMap, string) {
	if id, ok := ast.Unparen(l).(*ast.Ident); ok {
		if id.Name == "_" {
			return mapTrungTinh, ""
		}
		if v, ok := p.info.ObjectOf(id).(*types.Var); ok {
			if v.Kind() == types.LocalVar && (laMapSquirrel(v.Type()) || laConTroMapSquirrel(v.Type())) {
				return mapGanCucBo, ""
			}
			return theoKieuDich(kieu, v.Type(), "gán vào "+id.Name)
		}
	}
	return theoKieuDich(kieu, p.info.TypeOf(l), "gán vào "+rutGon(types.ExprString(l)))
}

// theoKieuDich: giá trị map squirrel (kiểu kieu) chuyển (ngầm) sang kiểu t —
// map thường hay tham số kiểu thì lọt (ghi khoá qua đó luật không thấy); con
// trỏ tới map squirrel vào interface hay thành con trỏ tới map thường cũng lọt
// (json.Unmarshal nhận interface và ghi khoá qua con trỏ); còn lại là dùng.
func theoKieuDich(kieu, t types.Type, nhan string) (nguCanhMap, string) {
	if t != nil {
		if _, ok := types.Unalias(t).(*types.TypeParam); ok {
			return mapLot, nhan + " (tham số kiểu)"
		}
		if laMap(t) && !laMapSquirrel(t) {
			return mapLot, nhan + " (kiểu map thường " + tenKieu(t) + ")"
		}
		if laConTroMapSquirrel(kieu) && types.IsInterface(t) {
			return mapLot, nhan + " (con trỏ tới map squirrel vào interface " + tenKieu(t) + ")"
		}
		if ct, ok := t.Underlying().(*types.Pointer); ok && laMap(ct.Elem()) && !laMapSquirrel(ct.Elem()) {
			return mapLot, nhan + " (con trỏ tới map thường " + tenKieu(t) + ")"
		}
	}
	return mapDung, nhan
}

// xetVatChuaMapSquirrel (S32, khoảng trống (e) của ADR-004 §5): e có kiểu
// CHỨA map squirrel — qua con trỏ, phần tử slice/mảng/map/chan, field struct,
// chữ ký hàm, kể cả lồng (duyetVatChua) — mà không phải chính map squirrel hay
// con trỏ tới nó (xetGiaTriMapSquirrel xét hai kiểu đó). Map là kiểu tham
// chiếu: vật chứa mang theo đúng map đã đặt vào nó. Tác tử phá luật sau lượt
// vá hẹp 1c.1 (tái hiện trên 94a15ba): m := sq.Eq{}; ds := []sq.Eq{m};
// json.Unmarshal(b, &ds) — json dùng lại map có sẵn trong phần tử và ghi khoá
// vào chính m —, rồi dùng m (sạch theo luật) làm Sqlizer: khoá in nguyên văn.
// Cũng vậy với [1]sq.Eq{m} và struct{ E sq.Eq }{E: m}. Nên vật chứa bị xét như
// chính map squirrel ở mọi chỗ lọt (nguCanhVatChua): đối số của hàm/method
// ngoài squirrel (json.Unmarshal, rows.Scan, maps.Copy, hàm của module, giá
// trị hàm, builtin panic/print), chuyển (ngầm) sang interface hay tham số kiểu
// ⇒ khac; ngoài store_dynamic.go ⇒ dung-squirrel. Chỗ khác — truy cập phần
// tử/field, &x, gán vào biến/field kiểu vật chứa, phần tử của vật chứa khác,
// return, len/append/copy, range, đối số của squirrel — không lọt: giá trị
// nhận được vẫn là vật chứa, xét ở chỗ nó được dùng. Phần tử lấy ra từ vật
// chứa không bao giờ sạch (xetGiaTriMapSquirrel), nên vật chứa chỉ còn là
// đường ghi khoá vào map gốc; ca âm (sq.And{…}, append(dk, sq.Eq{…}),
// []sq.Sqlizer cho sq.And) không phải vật chứa: Sqlizer là interface.
func (q *quet) xetVatChuaMapSquirrel(e ast.Expr, ngan []ast.Node) {
	p := q.p
	if _, ngoac := e.(*ast.ParenExpr); ngoac {
		return
	}
	if id, ok := e.(*ast.Ident); ok && p.info.Defs[id] != nil {
		return // tên đang được khai báo, không phải chỗ dùng
	}
	tv, ok := p.info.Types[e]
	if !ok || tv.IsType() || tv.IsNil() || laMapSquirrel(tv.Type) || laConTroMapSquirrel(tv.Type) {
		return
	}
	if bd := p.baoDongImport(); len(bd) == 0 || !p.coSquirrel(bd[0]) || p.duyetVatChua().tim(tv.Type) == nil {
		return // package không có squirrel trong bao đóng import thì không nhắc được map squirrel
	}
	nhan := p.nguCanhVatChua(e, ngan)
	switch {
	case nhan == "":
	case !q.laDong:
		q.dung(e, q.dong(e), "vật chứa map squirrel "+tenKieu(tv.Type)+" ("+nhan+")")
	default:
		q.cho = append(q.cho, ChoSQL{Dong: q.dong(e), Loai: LoaiSquirrel, Nhan: "vật chứa " + tenKieu(tv.Type) + " (" + nhan + ")",
			Ma: rutGon(types.ExprString(e)) + " (vật chứa map squirrel lọt ra chỗ ghi thêm khoá vào map bên trong mà luật " +
				"không thấy — xét như chính map squirrel)", XuatXu: XuatXuKhac})
	}
}

// duyetVatChua: tìm map squirrel trong kiểu của một giá trị (duyetKieu: con
// trỏ, slice, mảng, map, chan, field struct, chữ ký hàm, method của
// interface, đối số kiểu) — mở kiểu nền của kiểu có tên khai ở package không
// phải squirrel mà có squirrel trong bao đóng import (package khác không nhắc
// được kiểu squirrel). Kiểu của squirrel không mở: builder giữ phần của nó
// không export, And/Or giữ Sqlizer (interface), không giữ map squirrel theo
// kiểu tĩnh.
func (p *phanTich) duyetVatChua() *duyetKieu {
	if p.dkVatChua == nil {
		p.dkVatChua = moiDuyetKieu(laMapSquirrel, func(n *types.Named) bool {
			pk := n.Obj().Pkg()
			return pk != nil && !duoi(pk.Path(), importSquirrel) && p.coSquirrel(pk)
		})
	}
	return p.dkVatChua
}

// nguCanhVatChua: vật chứa map squirrel e lọt ra chỗ ghi khoá mà luật không
// thấy ở đâu (xetVatChuaMapSquirrel) — trả nhãn chỗ lọt, "" nếu không lọt.
func (p *phanTich) nguCanhVatChua(e ast.Expr, ngan []ast.Node) string {
	cha, con, i := chaCua(e, ngan)
	dich := func(t types.Type, nhan string) string {
		if t == nil {
			return ""
		}
		if types.IsInterface(t) {
			return nhan + " vào interface " + tenKieu(t)
		}
		if _, ok := types.Unalias(t).(*types.TypeParam); ok {
			return nhan + " vào tham số kiểu"
		}
		return ""
	}
	switch c := cha.(type) {
	case *ast.CallExpr:
		k := slices.IndexFunc(c.Args, func(a ast.Expr) bool { return a == con })
		if k < 0 {
			return "" // chính giá trị hàm được gọi
		}
		if tv, ok := p.info.Types[c.Fun]; ok && tv.IsType() {
			return dich(tv.Type, "chuyển kiểu")
		}
		switch b := p.tenBuiltin(c); b {
		case "len", "cap", "copy", "clear", "delete":
			return ""
		case "append":
			if s, ok := p.info.TypeOf(c).Underlying().(*types.Slice); ok && k > 0 && !c.Ellipsis.IsValid() {
				return dich(s.Elem(), "append")
			}
			return ""
		case "":
		default:
			return "truyền cho " + b
		}
		fn, _ := hamDuocGoi(c, p.info)
		switch {
		case fn == nil:
			return "truyền cho hàm qua giá trị hàm"
		case laSquirrel(fn):
			return "" // squirrel chỉ đọc đối số (bind): không ghi khoá vào map bên trong
		}
		return "truyền cho " + rutGon(types.ExprString(c.Fun)) + " (hàm ngoài squirrel)"
	case *ast.AssignStmt:
		if j := slices.IndexFunc(c.Rhs, func(r ast.Expr) bool { return r == con }); j >= 0 && len(c.Lhs) == len(c.Rhs) {
			return dich(p.info.TypeOf(c.Lhs[j]), "gán")
		}
	case *ast.ValueSpec:
		if j := slices.IndexFunc(c.Values, func(r ast.Expr) bool { return r == con }); j >= 0 && len(c.Names) == len(c.Values) {
			return dich(p.info.TypeOf(c.Names[j]), "khai báo")
		}
	case *ast.ReturnStmt:
		j := slices.IndexFunc(c.Results, func(r ast.Expr) bool { return r == con })
		if sig := p.hamBao(ngan[:i]); sig != nil && j >= 0 && j < sig.Results().Len() {
			return dich(sig.Results().At(j).Type(), "return")
		}
	case *ast.CompositeLit:
		return dich(p.kieuPhanTu(c, con), "phần tử")
	case *ast.KeyValueExpr:
		if i < 1 {
			return ""
		}
		lit, ok := ngan[i-1].(*ast.CompositeLit)
		if !ok {
			return ""
		}
		if c.Value == con {
			return dich(p.kieuPhanTu(lit, c), "phần tử")
		}
		if m, ok := p.info.TypeOf(lit).Underlying().(*types.Map); ok {
			return dich(m.Key(), "khoá map")
		}
	case *ast.SendStmt:
		if ch, ok := p.info.TypeOf(c.Chan).Underlying().(*types.Chan); ok && c.Value == con {
			return dich(ch.Elem(), "gửi qua channel")
		}
	}
	return ""
}

// hamBao: chữ ký của hàm (FuncDecl hay FuncLit) gần nhất bao ngoài.
func (p *phanTich) hamBao(ngan []ast.Node) *types.Signature {
	for i := len(ngan) - 1; i >= 0; i-- {
		switch f := ngan[i].(type) {
		case *ast.FuncLit:
			sig, _ := p.info.TypeOf(f).(*types.Signature)
			return sig
		case *ast.FuncDecl:
			if fn, ok := p.info.Defs[f.Name].(*types.Func); ok {
				return fn.Type().(*types.Signature)
			}
			return nil
		}
	}
	return nil
}

// kieuPhanTu: kiểu mà phần tử con (biểu thức, hay KeyValueExpr) của literal
// lit mang: phần tử slice/mảng, giá trị map, field struct.
func (p *phanTich) kieuPhanTu(lit *ast.CompositeLit, con ast.Node) types.Type {
	t := p.info.TypeOf(lit)
	if t == nil {
		return nil
	}
	u := t.Underlying()
	if con, ok := u.(*types.Pointer); ok {
		u = con.Elem().Underlying()
	}
	switch u := u.(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Map:
		return u.Elem()
	case *types.Struct:
		if kv, ok := con.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok {
				for f := range u.Fields() {
					if f.Name() == id.Name {
						return f.Type()
					}
				}
			}
			return nil
		}
		if k := slices.IndexFunc(lit.Elts, func(e ast.Expr) bool { return e == con }); k >= 0 && k < u.NumFields() {
			return u.Field(k).Type()
		}
	}
	return nil
}

// maNgan: biểu thức cho thông báo; lời gọi method trong chuỗi builder chỉ giữ
// đoạn cuối (….OrderBy(x)) thay vì cả chuỗi từ đầu.
func (p *phanTich) maNgan(e ast.Expr) string {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return types.ExprString(e)
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return types.ExprString(e)
	}
	if id, ok := ast.Unparen(sel.X).(*ast.Ident); ok {
		if _, laPkg := p.info.Uses[id].(*types.PkgName); laPkg {
			return types.ExprString(e)
		}
	}
	var ds []string
	for _, a := range call.Args {
		ds = append(ds, types.ExprString(a))
	}
	trai := ""
	if call.Ellipsis.IsValid() {
		trai = "..."
	}
	return "…." + sel.Sel.Name + "(" + strings.Join(ds, ", ") + trai + ")"
}

func (q *quet) dong(n ast.Node) int { return q.p.fset.Position(n.Pos()).Line }

// xetThamChieuSquirrel: id tham chiếu hàm/method của squirrel (sq.Expr,
// b.Where — Uses ghi cả Sel của selector). Ngoài store_dynamic.go: mỗi lần gọi
// hay lấy giá trị là một chỗ dùng. Trong store_dynamic.go: lấy GIÁ TRỊ hàm
// (không gọi ngay) là chữ SQL không kiểm được — lời gọi qua giá trị hàm không
// lộ đối số cho luật.
func (q *quet) xetThamChieuSquirrel(id *ast.Ident, ngan []ast.Node) {
	fn, ok := q.p.info.Uses[id].(*types.Func)
	if !ok {
		return
	}
	var e ast.Node = id
	nganE := ngan
	if cha, _, i := chaCua(id, ngan); cha != nil {
		if sel, ok := cha.(*ast.SelectorExpr); ok && sel.Sel == id {
			e, nganE = sel, ngan[:i]
		}
	}
	cha, con, _ := chaCua(e, nganE)
	call, duocGoi := cha.(*ast.CallExpr)
	duocGoi = duocGoi && call.Fun == con
	u, quaIface := q.p.khopQuaInterface(fn)
	if _, laSink := viTriSQLCuaHam(fn); (laSink || laCopyFrom(fn) || quaIface && (u.sinkIdx >= 0 || u.copyFrom)) && !duocGoi {
		// Giá trị hàm/method sink (q := s.db.Exec): lời gọi qua nó không lộ chữ SQL.
		q.cho = append(q.cho, ChoSQL{Dong: q.dong(id), Loai: LoaiSink, Nhan: tenHamSquirrel(fn) + " (giá trị hàm)",
			Ma: rutGon(types.ExprString(e.(ast.Expr))) + " (gọi qua giá trị hàm thì luật không thấy chữ SQL)", XuatXu: XuatXuKhac})
	}
	nhan := tenHamSquirrel(fn)
	if !laSquirrel(fn) {
		if !quaIface || !u.squirrel {
			return
		}
		nhan = nhanQuaInterface(fn, u.fn)
	}
	q.soDung++
	switch {
	case !q.laDong && duocGoi:
		q.dung(call, q.p.dongGoi(call), nhan)
	case !q.laDong:
		q.dung(e, q.dong(id), nhan+" (giá trị hàm)")
	case !duocGoi:
		q.cho = append(q.cho, ChoSQL{Dong: q.dong(id), Loai: LoaiSquirrel, Nhan: nhan + " (giá trị hàm)",
			Ma: rutGon(types.ExprString(e.(ast.Expr))) + " (gọi qua giá trị hàm thì luật không thấy đối số)", XuatXu: XuatXuKhac})
	}
	if q.laDong && laSquirrel(fn) && fn.Name() == "ConcatExpr" && fn.Type().(*types.Signature).Recv() == nil {
		ma := e.(ast.Expr)
		if duocGoi {
			ma = call
		}
		q.cho = append(q.cho, ChoSQL{Dong: q.dong(id), Loai: LoaiCam, Nhan: "squirrel.ConcatExpr",
			Ma: rutGon(types.ExprString(ma)) + " (concatExpr là []interface{} mà squirrel in NGUYÊN VĂN phần tử " +
				"string; kiểu nền trùng []interface{} nên phần tử ghi được qua gán lại, chuyển kiểu, &x[i], copy, " +
				"slices.Insert, hàm nhận []any mà luật không thấy — dùng sq.Expr với chữ theo văn phạm)", XuatXu: XuatXuKhac})
	}
}

// xetGoiKieuSquirrel: chuyển kiểu sang kiểu squirrel, make và append với kiểu
// squirrel. Ngoài store_dynamic.go: chỗ dùng squirrel.
func (q *quet) xetGoiKieuSquirrel(call *ast.CallExpr) {
	p := q.p
	if tv, ok := p.info.Types[call.Fun]; ok && tv.IsType() {
		switch {
		case !q.laDong && laKieuSquirrel(tv.Type):
			q.dung(call, q.dong(call), "chuyển kiểu sang "+tenKieu(tv.Type))
		case q.laDong && laMapSquirrel(tv.Type) && len(call.Args) == 1:
			// sq.Eq(map[string]any{k: v}): khoá của literal là chữ SQL
			if lit, ok := ast.Unparen(call.Args[0]).(*ast.CompositeLit); ok && !laMapSquirrel(p.info.TypeOf(lit)) {
				q.cho = append(q.cho, p.khoaCua(lit, tenKieu(tv.Type)+" (khoá)")...)
			}
		}
		return
	}
	switch p.tenBuiltin(call) {
	case "make":
		if t := p.info.TypeOf(call); !q.laDong && laKieuSquirrel(t) {
			q.dung(call, q.dong(call), "make "+tenKieu(t))
		}
	case "append":
		if len(call.Args) == 0 || !laSliceSquirrel(p.info.TypeOf(call.Args[0])) {
			return
		}
		t := p.info.TypeOf(call.Args[0])
		if !q.laDong {
			q.dung(call, q.dong(call), "append vào "+tenKieu(t))
			return
		}
		for i, a := range call.Args[1:] {
			if call.Ellipsis.IsValid() && i == len(call.Args)-2 {
				// x...: phần tử mang kiểu phần tử của x
				if s, ok := p.info.TypeOf(a).Underlying().(*types.Slice); ok && (laKieuSquirrel(s.Elem()) || laVoHai(s.Elem())) {
					continue
				}
			}
			q.cho = append(q.cho, p.choViTriChu(a, tenKieu(t)+" (phần tử)", call.Ellipsis.IsValid() && i == len(call.Args)-2)...)
		}
	}
}

// xetLiteralSquirrel: literal kiểu của squirrel (kể cả &T tỉnh lược trong
// []*sq.Eq{{…}}). Trong store_dynamic.go: khoá của map squirrel là chữ SQL.
// Ngoài: chỗ dùng squirrel.
func (q *quet) xetLiteralSquirrel(lit *ast.CompositeLit) {
	t := q.p.kieuLiteral(lit)
	switch {
	case !laKieuSquirrel(t):
	case !q.laDong:
		q.dung(lit, q.dong(lit), "literal "+tenKieu(t))
	case laMapSquirrel(t):
		q.cho = append(q.cho, q.p.khoaCua(lit, tenKieu(t)+" (khoá)")...)
	case laSliceSquirrel(t):
		// And/Or: phần tử là Sqlizer, squirrel nối nguyên văn chữ SQL của nó.
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				el = kv.Value
			}
			q.cho = append(q.cho, q.p.choViTriChu(el, tenKieu(t)+" (phần tử)", false)...)
		}
	}
}

// xetGhiPhanTuSquirrel: x[k] = v với x là map hay slice của squirrel. Trong
// store_dynamic.go: khoá của map squirrel là chữ SQL. Ngoài: chỗ dùng squirrel.
func (q *quet) xetGhiPhanTuSquirrel(as *ast.AssignStmt) {
	p := q.p
	for i, l := range as.Lhs {
		ix, ok := ast.Unparen(l).(*ast.IndexExpr)
		if !ok {
			continue
		}
		t := p.info.TypeOf(ix.X)
		switch {
		case !laMapSquirrel(t) && !laSliceSquirrel(t):
		case !q.laDong:
			q.dung(ix, q.dong(ix), "ghi vào "+tenKieu(t))
		case laMapSquirrel(t):
			q.cho = append(q.cho, p.cho(ix.Index, LoaiSquirrel, tenKieu(t)+" (khoá)", false))
		case len(as.Lhs) == len(as.Rhs) && as.Tok == token.ASSIGN:
			// phần tử của And/Or/ConcatExpr: vị trí chữ
			q.cho = append(q.cho, p.choViTriChu(as.Rhs[i], tenKieu(t)+" (phần tử)", false)...)
		default:
			q.cho = append(q.cho, ChoSQL{Dong: q.dong(ix), Loai: LoaiSquirrel, Nhan: tenKieu(t) + " (phần tử)",
				Ma: rutGon(types.ExprString(ix)) + " (gán nhiều giá trị: không kiểm được)", XuatXu: XuatXuKhac})
		}
	}
}

// nguon là một phép gán vào biến cục bộ: loai 'e' (cả giá trị là biểu thức
// e), '+' (x += e), 'p' (ghi phần tử x[i] = e), 'r' (range trên e, copy từ
// e), '0' (giá trị rỗng: var x T), 't' (kết quả thứ nhất của ToSql()), 'x'
// (thứ khác: lời gọi nhiều kết quả, &x, khoá của range…). Văn phạm SQLText
// xét 'e', '+', 'p', 'r' như nhau (mọi mảnh phải là chữ SQL); phép gập hằng
// của so-huu-dong (giaTriHang) chỉ gập được 'e' (và 'r' trên slice gập được).
type nguon struct {
	loai byte
	e    ast.Expr
}

// phanTich giữ trạng thái văn phạm xuất xứ của một package.
type phanTich struct {
	fset      *token.FileSet
	info      *types.Info
	module    string                     // đường dẫn module
	pgPath    string                     // <module>/internal/platform/pg
	nguonBien map[*types.Var][]nguon     // biến cục bộ → mọi phép gán
	traVe     map[*types.Func][]ast.Expr // hàm không export → mọi biểu thức return (nil: return trần)
	chuBien   map[*types.Var]bool        // điểm bất động: biến là SQLText
	chuHam    map[*types.Func]bool       // điểm bất động: hàm trả SQLText
	baoVe     *[]*types.Package          // package được bảo vệ trong bao đóng import (khopQuaInterface)
	baoDong   *[]*types.Package          // bao đóng import của package đang xét (kể cả nó)
	kieuSink  *[]*types.Named            // kiểu sink trong bao đóng import (kieuSinkCua)
	chuaSink  map[khoaChuaSink]bool      // cache của chuaSinkQuaThamChieu
	daGap     map[types.Object]ketQuaGap // cache của phép gập hằng (giaTriHang)
	coSq      map[*types.Package]bool    // cache của coSquirrel
	// Bộ duyệt kiểu (lười): đối số kiểu (duyetGeneric), ràng buộc
	// (duyetRangBuoc), struct nhúng squirrel khai ngoài (duyetNhungNgoai), vật
	// chứa map squirrel (duyetVatChua).
	dkGeneric, dkRangBuoc, dkNhungNgoai, dkVatChua *duyetKieu
}

func moiPhanTich(fset *token.FileSet, module string, files map[string]*ast.File, info *types.Info) *phanTich {
	p := &phanTich{fset: fset, info: info, module: module, pgPath: module + "/internal/platform/pg",
		nguonBien: map[*types.Var][]nguon{}, traVe: map[*types.Func][]ast.Expr{}, chuaSink: map[khoaChuaSink]bool{},
		daGap: map[types.Object]ketQuaGap{}, coSq: map[*types.Package]bool{}}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		laDong := path.Base(rel) == fileDynamic
		for _, d := range files[rel].Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			p.ghiNguon(fd.Body)
			fn, ok := info.Defs[fd.Name].(*types.Func)
			// Chỉ hàm khai TRONG store_dynamic.go (review cuối 1c.1 C3): so-huu-dong
			// quét hằng của chính file đó, nên mọi mảnh chữ SQL mà file dùng phải
			// nằm trong tầm quét — hàm ở file khác cùng package thì không.
			if !ok || fn.Exported() || !laDong {
				continue
			}
			sig := fn.Type().(*types.Signature)
			if sig.TypeParams().Len() == 0 && sig.Results().Len() == 1 &&
				(laChuoi(sig.Results().At(0).Type()) || laSliceChuoi(sig.Results().At(0).Type())) {
				p.traVe[fn] = bieuThucTraVe(fd.Body)
				// Kết quả đặt tên mà thân có defer hay hàm lồng: defer chạy SAU
				// return và sửa được kết quả (M3a) — không phải chữ SQL.
				if sig.Results().At(0).Name() != "" && coDeferHayHamLong(fd.Body) {
					p.traVe[fn] = []ast.Expr{nil}
				}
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

// coDeferHayHamLong: thân hàm có câu defer hay hàm lồng (FuncLit).
func coDeferHayHamLong(than *ast.BlockStmt) bool {
	co := false
	ast.Inspect(than, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.DeferStmt, *ast.FuncLit:
			co = true
		}
		return !co
	})
	return co
}

// ghiNguon ghi mọi phép gán vào biến cục bộ trong thân một hàm (kể cả hàm
// lồng: cùng một lượt, flow-insensitive), gồm cả ghi PHẦN TỬ của slice/mảng
// cục bộ (x[i] = …, copy(x, …), ghi qua chỉ số lồng) và mọi chỗ slice/mảng
// cục bộ lộ ra thành bí danh (khongBiDanh) — ghi qua bí danh luật không lần
// theo, nên biến gốc hạ về không phải chữ SQL.
func (p *phanTich) ghiNguon(than *ast.BlockStmt) {
	duyetCoCha(than, func(n ast.Node, ngan []ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			// copy(dst, src): phần tử của src thành phần tử của dst.
			if p.tenBuiltin(n) == "copy" && len(n.Args) == 2 {
				if id, ok := ast.Unparen(n.Args[0]).(*ast.Ident); ok {
					p.ghi(id, nguon{'r', n.Args[1]})
				} else if v := p.gocChuaPhanTu(n.Args[0]); v != nil {
					p.nguonBien[v] = append(p.nguonBien[v], nguon{'x', nil})
				}
			}
		case *ast.Ident, *ast.IndexExpr:
			e := n.(ast.Expr)
			if id, ok := e.(*ast.Ident); ok && p.info.Defs[id] != nil {
				return true // tên đang được khai báo
			}
			if t := p.info.TypeOf(e); t == nil || !laChuaPhanTu(t) {
				return true
			}
			if v := p.gocChuaPhanTu(e); v != nil && !p.khongBiDanh(e, v, ngan) {
				p.nguonBien[v] = append(p.nguonBien[v], nguon{'x', nil})
			}
		case *ast.AssignStmt:
			switch {
			case (n.Tok == token.DEFINE || n.Tok == token.ASSIGN) && len(n.Lhs) == len(n.Rhs):
				for i := range n.Lhs {
					p.ghi(n.Lhs[i], nguon{'e', n.Rhs[i]})
				}
			case n.Tok == token.DEFINE || n.Tok == token.ASSIGN:
				p.ghiNhieuKetQua(n.Lhs, n.Rhs[0])
			case n.Tok == token.ADD_ASSIGN:
				p.ghi(n.Lhs[0], nguon{'+', n.Rhs[0]})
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

// khongBiDanh: e (slice/mảng cục bộ v, hay phần tử slice/mảng của nó) ở chỗ
// KHÔNG tạo bí danh cho mảng nền: truy cập phần tử x[i] (ghi thì đã ghi nguồn),
// len/cap/clear, copy (đích: đã ghi nguồn; nguồn: chỉ đọc), range, so sánh, vế
// trái, return từ CHÍNH hàm khai v (biến chết theo hàm), x = append(x, …) (kết
// quả gán lại chính x), trải x... vào append, đối số của hàm/method squirrel
// hay pg.IdentQuote (chỉ đọc). Mọi chỗ khác — y := x, x[a:b], &x, làm phần tử,
// append(x, …) gán sang biến khác, truyền cho hàm khác, chuyển kiểu, receiver
// không phải squirrel, return từ hàm lồng (hàm bao ngoài còn dùng v) — là bí
// danh.
func (p *phanTich) khongBiDanh(e ast.Expr, v *types.Var, ngan []ast.Node) bool {
	cha, con, i := chaCua(e, ngan)
	switch c := cha.(type) {
	case *ast.IndexExpr:
		return c.X == con
	case *ast.ReturnStmt:
		// hàm chứa câu return: FuncLit gần nhất, hay thân hàm đang duyệt (ngan[0])
		ham := ngan[0]
		for k := i - 1; k >= 0; k-- {
			if f, ok := ngan[k].(*ast.FuncLit); ok {
				ham = f
				break
			}
		}
		return ham.Pos() <= v.Pos() && v.Pos() < ham.End()
	case *ast.RangeStmt, *ast.BinaryExpr:
		return true
	case *ast.AssignStmt:
		return slices.ContainsFunc(c.Lhs, func(l ast.Expr) bool { return l == con })
	case *ast.ValueSpec:
		return slices.ContainsFunc(c.Names, func(n *ast.Ident) bool { return n == con })
	case *ast.SelectorExpr:
		fn, ok := p.info.Uses[c.Sel].(*types.Func)
		return c.X == con && ok && laSquirrel(fn)
	case *ast.CallExpr:
		k := slices.IndexFunc(c.Args, func(a ast.Expr) bool { return a == con })
		if k < 0 {
			return false
		}
		switch p.tenBuiltin(c) {
		case "len", "cap", "clear", "copy":
			return true
		case "append":
			if k > 0 {
				return c.Ellipsis.IsValid() && k == len(c.Args)-1
			}
			cha2, con2, _ := chaCua(c, ngan[:i])
			as, ok := cha2.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != len(as.Rhs) {
				return false
			}
			j := slices.IndexFunc(as.Rhs, func(r ast.Expr) bool { return r == con2 })
			trai, ok1 := ast.Unparen(as.Lhs[max(j, 0)]).(*ast.Ident)
			phai, ok2 := ast.Unparen(e).(*ast.Ident)
			return j >= 0 && ok1 && ok2 && p.info.ObjectOf(trai) == p.info.ObjectOf(phai)
		case "":
			fn, _ := hamDuocGoi(c, p.info)
			return fn != nil && (laSquirrel(fn) || p.laIdentQuote(fn))
		}
	}
	return false
}

// gocChuaPhanTu: biến cục bộ kiểu slice/mảng ở gốc chuỗi chỉ số/cắt của e
// (x, x[i], x[i][j], x[a:b]…), nil nếu gốc không phải như vậy.
func (p *phanTich) gocChuaPhanTu(e ast.Expr) *types.Var {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.IndexExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.Ident:
			if v := p.bienCucBo(x); v != nil && laChuaPhanTu(v.Type()) {
				return v
			}
			return nil
		default:
			return nil
		}
	}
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
// slice/mảng cục bộ (nguồn là PHẦN TỬ: x là chữ SQL khi mọi phần tử là chữ
// SQL). Ghi qua chỉ số lồng hay qua x[a:b] (x[i][j] = …) hạ biến gốc (M3c).
func (p *phanTich) ghi(trai ast.Expr, n nguon) {
	switch l := ast.Unparen(trai).(type) {
	case *ast.Ident:
		if v := p.bienCucBo(l); v != nil {
			p.nguonBien[v] = append(p.nguonBien[v], n)
		}
	case *ast.IndexExpr:
		v := p.gocChuaPhanTu(l.X)
		if v == nil {
			return
		}
		switch _, truc := ast.Unparen(l.X).(*ast.Ident); {
		case !truc:
			n = nguon{'x', nil}
		case n.loai == 'e':
			n.loai = 'p'
		}
		p.nguonBien[v] = append(p.nguonBien[v], n)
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
	case 'e', '+', 'p', 'r':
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
		return laChuaPhanTu(p.info.TypeOf(e.X)) && p.laChu(e.X)
	case *ast.CompositeLit:
		if laMapSquirrel(p.kieuLiteral(e)) {
			return true // khoá: ChoSQL riêng ở từng khoá (xetLiteralSquirrel)
		}
		if !laSliceChuoi(p.info.TypeOf(e)) && !laMangChuoi(p.info.TypeOf(e)) {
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
	case *ast.UnaryExpr:
		// &sq.Eq{…}: con trỏ tới literal map squirrel (khoá: ChoSQL riêng)
		lit, ok := ast.Unparen(e.X).(*ast.CompositeLit)
		return ok && e.Op == token.AND && laMapSquirrel(p.kieuLiteral(lit))
	}
	return false
}

func (p *phanTich) laGoiChu(call *ast.CallExpr) bool {
	if tv, ok := p.info.Types[call.Fun]; ok && tv.IsType() {
		// Chuyển kiểu sang map squirrel: sạch khi toán hạng là literal map (khoá
		// là ChoSQL riêng) hay map squirrel sạch. sq.Eq(m) với m là map thường
		// không phải literal: không kiểm được khoá (review cuối 1c.1 C1).
		if !laMapSquirrel(tv.Type) || len(call.Args) != 1 {
			return false
		}
		a := ast.Unparen(call.Args[0])
		if lit, ok := a.(*ast.CompositeLit); ok && laMap(p.info.TypeOf(lit)) {
			return true
		}
		return laMapSquirrel(p.info.TypeOf(a)) && p.laChu(a)
	}
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := p.info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "append":
				return !slices.ContainsFunc(call.Args, func(a ast.Expr) bool { return !p.laChu(a) })
			case "make":
				return laSliceChuoi(p.info.TypeOf(call)) || laMapSquirrel(p.info.TypeOf(call))
			case "new":
				return laConTroMapSquirrel(p.info.TypeOf(call))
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

// choSink: ChoSQL của lời gọi sink DB (dòng của lời gọi), kể cả gọi qua
// interface tự khai khớp một sink (khopQuaInterface).
func (p *phanTich) choSink(call *ast.CallExpr) (ChoSQL, bool) {
	i, laSink := viTriSQLCuaSink(call, p.info)
	nhan := rutGon(types.ExprString(call.Fun))
	if !laSink {
		if fn, lech := hamDuocGoi(call, p.info); fn != nil {
			if u, ok := p.khopQuaInterface(fn); ok && u.sinkIdx >= 0 {
				i, laSink = u.sinkIdx+lech, true
				nhan += " (" + nhanQuaInterface(fn, u.fn) + ")"
			}
		}
	}
	if laSink && i < len(call.Args) {
		c := p.cho(call.Args[i], LoaiSink, nhan, true)
		c.Dong = p.dongGoi(call)
		return c, true
	}
	return ChoSQL{}, false
}

// laCopyFrom: fn là CopyFrom(ctx, tableName pgx.Identifier, columnNames
// []string, rowSrc pgx.CopyFromSource) của pgx — pgx.Conn/Tx, pgxpool.Pool/
// Conn/Tx. pgx chạy "copy <tableName> ( <columnNames> ) from stdin binary":
// định danh đã quote (không phải injection), nhưng BẢNG và CỘT là chữ SQL do
// bên gọi chọn (phá luật góc 3).
func laCopyFrom(fn *types.Func) bool {
	sig := fn.Type().(*types.Signature)
	if fn.Name() != "CopyFrom" || !laPkgSink(fn.Pkg()) || sig.Params().Len() != 4 {
		return false
	}
	n, ok := types.Unalias(sig.Params().At(1).Type()).(*types.Named)
	return ok && laIdentifierPgx(n) && laSliceChuoi(sig.Params().At(2).Type())
}

// laIdentifierPgx: pgx.Identifier.
func laIdentifierPgx(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "github.com/jackc/pgx/v5" && n.Obj().Name() == "Identifier"
}

// viTriCopyFrom: call có gọi CopyFrom của pgx (trực tiếp hay qua interface
// tự khai khớp) không, và vị trí đối số tên bảng (cột ở ngay sau).
func (p *phanTich) viTriCopyFrom(call *ast.CallExpr) (int, string, bool) {
	fn, lech := hamDuocGoi(call, p.info)
	if fn == nil {
		return 0, "", false
	}
	nhan := rutGon(types.ExprString(call.Fun))
	if !laCopyFrom(fn) {
		u, ok := p.khopQuaInterface(fn)
		if !ok || !u.copyFrom {
			return 0, "", false
		}
		nhan += " (" + nhanQuaInterface(fn, u.fn) + ")"
	}
	return 1 + lech, nhan, 2+lech < len(call.Args)
}

// choCopyFrom: tên bảng và danh sách cột của CopyFrom là chữ SQL của sink:
// literal toàn hằng (pgx.Identifier{"schema", "bảng"}, []string{"cột", …}) hay
// nil ⇒ hang, còn lại ⇒ khac.
func (p *phanTich) choCopyFrom(call *ast.CallExpr) []ChoSQL {
	i, nhan, ok := p.viTriCopyFrom(call)
	if !ok {
		return nil
	}
	var out []ChoSQL
	for k, ten := range []string{" (tên bảng)", " (cột)"} {
		a := call.Args[i+k]
		c := ChoSQL{Dong: p.dongGoi(call), Loai: LoaiSink, Nhan: nhan + ten, Ma: rutGon(types.ExprString(a)), XuatXu: XuatXuKhac}
		if p.laLiteralHang(a) {
			c.XuatXu = XuatXuHang
		}
		out = append(out, c)
	}
	return out
}

// laLiteralHang: e là nil, hay literal slice chuỗi (kể cả pgx.Identifier) mà
// mọi phần tử là hằng biên dịch.
func (p *phanTich) laLiteralHang(e ast.Expr) bool {
	e = ast.Unparen(e)
	if tv, ok := p.info.Types[e]; ok && tv.IsNil() {
		return true
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok || !laSliceChuoi(p.info.TypeOf(lit)) {
		return false
	}
	for _, el := range lit.Elts {
		if _, kv := el.(*ast.KeyValueExpr); kv {
			return false
		}
		if tv, ok := p.info.Types[el]; !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
			return false
		}
	}
	return true
}

// truongSink: field mà pgx gửi NGUYÊN VĂN làm chữ SQL (review cuối 1c.1 M4)
// — pgx.QueuedQuery.SQL (Batch.QueuedQueries rồi SendBatch), thông điệp giao
// thức pgproto3.Parse.Query và pgproto3.Query.String (gửi qua
// PgConn.Frontend()), và mọi field chữ của pgx.TxOptions (phá luật góc 3):
// BeginTx chạy nguyên văn BeginQuery, hay "begin isolation level " + IsoLevel
// + AccessMode + DeferrableMode, Commit chạy CommitQuery (tx.go:56-81,
// simple protocol: chạy được nhiều câu) — là sink như tham số sql của
// Query/Exec: composite literal (có khoá hay theo vị trí, kể cả &T tỉnh lược),
// gán vào field, lấy địa chỉ field.
var truongSink = []struct{ pkg, kieu, truong string }{
	{"github.com/jackc/pgx/v5", "QueuedQuery", "SQL"},
	{"github.com/jackc/pgx/v5/pgproto3", "Parse", "Query"},
	{"github.com/jackc/pgx/v5/pgproto3", "Query", "String"},
	{"github.com/jackc/pgx/v5", "TxOptions", "IsoLevel"},
	{"github.com/jackc/pgx/v5", "TxOptions", "AccessMode"},
	{"github.com/jackc/pgx/v5", "TxOptions", "DeferrableMode"},
	{"github.com/jackc/pgx/v5", "TxOptions", "BeginQuery"},
	{"github.com/jackc/pgx/v5", "TxOptions", "CommitQuery"},
}

// truongCam: hook transport của pgconn.Config trao net.Conn (hay bộ ghi của
// Frontend) cho code tự viết — bọc Write là sửa được byte giao thức, kể cả chữ
// SQL, sau mọi sink: ghi field (literal, gán, &field) là cam.
var truongCam = []struct{ pkg, kieu, truong string }{
	{"github.com/jackc/pgx/v5/pgconn", "Config", "DialFunc"},
	{"github.com/jackc/pgx/v5/pgconn", "Config", "BuildFrontend"},
	{"github.com/jackc/pgx/v5/pgconn", "Config", "AfterNetConnect"},
}

// tenTruongSink: "pgx.QueuedQuery.SQL" nếu v là một field ở truongSink (so
// bằng object: field của đúng kiểu có tên, đúng package), "" nếu không.
func tenTruongSink(v *types.Var) string { return tenTruongTrong(v, truongSink) }

// tenTruongCam: như tenTruongSink, cho truongCam.
func tenTruongCam(v *types.Var) string { return tenTruongTrong(v, truongCam) }

func tenTruongTrong(v *types.Var, ds []struct{ pkg, kieu, truong string }) string {
	if v == nil || !v.IsField() || v.Pkg() == nil {
		return ""
	}
	for _, ts := range ds {
		if v.Pkg().Path() != ts.pkg || v.Name() != ts.truong {
			continue
		}
		tn, ok := v.Pkg().Scope().Lookup(ts.kieu).(*types.TypeName)
		if !ok {
			continue
		}
		if st, ok := tn.Type().Underlying().(*types.Struct); ok {
			for f := range st.Fields() {
				if f == v {
					return v.Pkg().Name() + "." + ts.kieu + "." + ts.truong
				}
			}
		}
	}
	return ""
}

// choTruongSinkLiteral: sink ở phần tử của literal struct (T{SQL: x}, T{x, …},
// kể cả &T tỉnh lược: []*pgx.QueuedQuery{{SQL: x}}).
func (p *phanTich) choTruongSinkLiteral(lit *ast.CompositeLit) []ChoSQL {
	t := p.kieuLiteral(lit)
	if t == nil {
		return nil
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	var out []ChoSQL
	for k, el := range lit.Elts {
		var f *types.Var
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			id, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			for g := range st.Fields() {
				if g.Name() == id.Name {
					f = g
				}
			}
			el = kv.Value
		} else if k < st.NumFields() {
			f = st.Field(k)
		}
		if nhan := tenTruongSink(f); nhan != "" {
			out = append(out, p.cho(el, LoaiSink, nhan, true))
		} else if nhan := tenTruongCam(f); nhan != "" {
			out = append(out, p.choTruongCam(el, nhan))
		}
	}
	return out
}

// choTruongCam: ghi một field ở truongCam.
func (p *phanTich) choTruongCam(e ast.Expr, nhan string) ChoSQL {
	return ChoSQL{Dong: p.fset.Position(e.Pos()).Line, Loai: LoaiCam, Nhan: nhan,
		Ma: rutGon(types.ExprString(e)) + " (hook transport trao net.Conn cho code tự viết: bọc Write sửa được byte " +
			"giao thức, kể cả chữ SQL, sau mọi sink)", XuatXu: XuatXuKhac}
}

// choTruongSinkGan: sink ở phép gán vào field (q.SQL = x; +=, gán nhiều giá
// trị thì không kiểm được).
func (p *phanTich) choTruongSinkGan(as *ast.AssignStmt) []ChoSQL {
	var out []ChoSQL
	for i, l := range as.Lhs {
		sel, ok := ast.Unparen(l).(*ast.SelectorExpr)
		if !ok {
			continue
		}
		s, ok := p.info.Selections[sel]
		if !ok || s.Kind() != types.FieldVal {
			continue
		}
		v, _ := s.Obj().(*types.Var)
		if cam := tenTruongCam(v); cam != "" {
			out = append(out, p.choTruongCam(sel, cam))
			continue
		}
		nhan := tenTruongSink(v)
		switch {
		case nhan == "":
		case as.Tok == token.ASSIGN && len(as.Lhs) == len(as.Rhs):
			out = append(out, p.cho(as.Rhs[i], LoaiSink, nhan, true))
		default:
			out = append(out, ChoSQL{Dong: p.fset.Position(sel.Pos()).Line, Loai: LoaiSink, Nhan: nhan,
				Ma: rutGon(types.ExprString(sel)) + " " + as.Tok.String() + " … (không kiểm được)", XuatXu: XuatXuKhac})
		}
	}
	return out
}

// choTruongSinkDiaChi: &q.SQL — ghi qua con trỏ không kiểm được.
func (p *phanTich) choTruongSinkDiaChi(u *ast.UnaryExpr) (ChoSQL, bool) {
	sel, ok := ast.Unparen(u.X).(*ast.SelectorExpr)
	if u.Op != token.AND || !ok {
		return ChoSQL{}, false
	}
	s, ok := p.info.Selections[sel]
	if !ok || s.Kind() != types.FieldVal {
		return ChoSQL{}, false
	}
	v, _ := s.Obj().(*types.Var)
	if cam := tenTruongCam(v); cam != "" {
		return p.choTruongCam(u, cam), true
	}
	nhan := tenTruongSink(v)
	if nhan == "" {
		return ChoSQL{}, false
	}
	return ChoSQL{Dong: p.fset.Position(u.Pos()).Line, Loai: LoaiSink, Nhan: nhan,
		Ma: rutGon(types.ExprString(u)) + " (ghi qua con trỏ không kiểm được)", XuatXu: XuatXuKhac}, true
}

// choLoiGoiSquirrel: mọi vị trí chữ của một lời gọi squirrel (dòng của đối
// số), hoặc .Limit()/.Offset() — chỉ xét trong store_dynamic.go. Vị trí chữ là
// mọi tham số trừ tham số bind (laThamSoBind) và context.
func (p *phanTich) choLoiGoiSquirrel(call *ast.CallExpr) []ChoSQL {
	fn, lech := hamDuocGoi(call, p.info)
	if fn == nil {
		return nil
	}
	nhan := tenHamSquirrel(fn)
	if !laSquirrel(fn) {
		u, ok := p.khopQuaInterface(fn)
		if !ok || !u.squirrel {
			return nil
		}
		fn, nhan = u.fn, nhanQuaInterface(fn, u.fn)
	}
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
		tham := ps.At(min(j, ps.Len()-1))
		if laThamSoBind(tham.Name(), sig.Variadic() && j >= ps.Len()-1) || laContext(tham.Type()) {
			continue
		}
		out = append(out, p.choViTriChu(arg, nhan, call.Ellipsis.IsValid() && i == len(call.Args)-1)...)
	}
	return out
}

// laThamSoBind: tham số mà squirrel v1.5.4 dùng làm giá trị bind (hay đích
// Scan), không in ra chữ SQL — theo TÊN: value (UpdateBuilder.Set), và các
// variadic args (Where, Expr, Suffix…), values (InsertBuilder.Values), rest
// (Join, LeftJoin, RightJoin, InnerJoin, CrossJoin, Having), dest (Scan).
// Giá trị bind là Sqlizer thì squirrel chèn nguyên văn chữ SQL của nó
// (expr.go:62, update.go:85, insert.go:128) — an toàn chỉ vì mọi Sqlizer là
// giá trị kiểu của squirrel dùng trực tiếp: kiểu tự cài bị LoaiTuCai chặn,
// struct nhúng kiểu squirrel và generic mang kiểu squirrel bị cam, map
// squirrel ở vị trí bind cũng phải sạch (chỗ dùng giá trị map squirrel).
func laThamSoBind(ten string, duoiVariadic bool) bool {
	return ten == "value" || duoiVariadic && (ten == "args" || ten == "values" || ten == "rest" || ten == "dest")
}

// choViTriChu: ChoSQL của một biểu thức ở VỊ TRÍ CHỮ của squirrel (đối số
// không phải bind; phần tử của And/Or/ConcatExpr), theo kiểu tĩnh:
//   - string, []string: văn phạm xuất xứ;
//   - map squirrel hay con trỏ tới nó: không xét ở đây — chỗ dùng giá trị map
//     squirrel xét độ sạch của khoá;
//   - map khác (squirrel coi map[string]interface{} là Eq): literal thì từng
//     khoá theo văn phạm, không phải literal ⇒ khac;
//   - trải x... (không phải []string) ⇒ khac;
//   - kiểu có tên của squirrel (kể cả không export: dollarFormat, concatExpr)
//     hay con trỏ tới nó ⇒ qua: giá trị đó do squirrel dựng (chỗ dùng squirrel
//     ngoài store_dynamic.go đỏ, kiểu tự cài Sqlizer/PlaceholderFormat đỏ),
//     chữ đầu vào đã được xét ở chỗ dựng. Riêng interface sq.Sqlizer cũng qua
//     nhờ các luật đó cùng hai luật cam: không struct nhúng kiểu squirrel,
//     không generic mang kiểu squirrel (ruling Task 2, lượt vá hẹp);
//   - kiểu cơ bản khác string (số, bool, nil): squirrel không in ra chữ SQL
//     (part.ToSql: lỗi "expected string or Sqlizer") ⇒ qua;
//   - còn lại (any/interface{}, interface tự khai, struct tự viết, kiểu có tên
//     của package khác…) ⇒ khac: không biết xuất xứ của chữ bên trong.
func (p *phanTich) choViTriChu(arg ast.Expr, nhan string, trai bool) []ChoSQL {
	t := p.info.TypeOf(arg)
	khac := func(ly string) []ChoSQL {
		return []ChoSQL{{Dong: p.fset.Position(arg.Pos()).Line, Loai: LoaiSquirrel, Nhan: nhan,
			Ma: rutGon(types.ExprString(arg)) + ly, XuatXu: XuatXuKhac}}
	}
	switch {
	case t == nil:
		return khac(" (không có kiểu)")
	case laChuoi(t), laSliceChuoi(t):
		return []ChoSQL{p.cho(arg, LoaiSquirrel, nhan, false)}
	case laMapSquirrel(t), laConTroMapSquirrel(t):
		return nil
	case laMap(t):
		if lit, ok := ast.Unparen(arg).(*ast.CompositeLit); ok {
			return p.khoaCua(lit, nhan+" (khoá map)")
		}
		return khac(" (map không phải literal: không kiểm được khoá)")
	case trai:
		return khac("... (không kiểm được từng phần tử)")
	case laKieuSquirrel(t), laVoHai(t):
		return nil
	}
	return khac(" (kiểu " + tenKieu(t) + " ở vị trí chữ của squirrel: không kiểm được xuất xứ chữ SQL bên trong)")
}

// laVoHai: kiểu nền là kiểu cơ bản khác string — số, bool, nil chưa định kiểu.
func laVoHai(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString == 0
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

// goiGhi: lời gọi đặt BẢNG ĐÍCH của câu ghi squirrel — Insert/Update/Delete/
// Replace (hàm của package hay method của StatementBuilderType), và đổi đích
// trên builder (review cuối 1c.1 M1): DeleteBuilder.From, InsertBuilder.Into,
// UpdateBuilder.Table — kể cả trên builder rỗng sq.InsertBuilder{} —, và
// CopyFrom của pgx (phá luật góc 3; tên bảng là literal pgx.Identifier gập
// được, như pgx.Identifier.Sanitize).
func (p *phanTich) goiGhi(call *ast.CallExpr) (GoiGhi, bool) {
	if i, _, ok := p.viTriCopyFrom(call); ok {
		g := GoiGhi{Dong: p.dongGoi(call), Ham: "CopyFrom"}
		if vs, ok := p.giaTriDinhDanh(call.Args[i]); ok && len(vs) == 1 {
			g.Bang = vs[0]
		}
		return g, true
	}
	fn, lech := hamDuocGoi(call, p.info)
	if fn == nil || !laSquirrel(fn) {
		return GoiGhi{}, false
	}
	ham := fn.Name()
	switch ten := tenHamSquirrel(fn); {
	case ten == "DeleteBuilder.From", ten == "InsertBuilder.Into", ten == "UpdateBuilder.Table":
		ham = ten
	case ham == "Insert", ham == "Update", ham == "Delete", ham == "Replace":
	default:
		return GoiGhi{}, false
	}
	g := GoiGhi{Dong: p.dongGoi(call), Ham: ham}
	if lech < len(call.Args) {
		g.Bang, _ = p.hangCua(call.Args[lech])
	}
	return g, true
}

// hangCua: giá trị hằng chuỗi DUY NHẤT của e theo phép gập giaTriHang (nhiều
// giá trị có thể, hay không gập được: ok = false).
func (p *phanTich) hangCua(e ast.Expr) (string, bool) {
	if vs, ok := p.giaTriHang(e); ok && len(vs) == 1 {
		return vs[0], true
	}
	return "", false
}

// gioiHanGiaTri: số giá trị tối đa phép gập giữ cho một biểu thức (tích của
// các phép + và đối số); vượt ⇒ coi như không gập được.
const gioiHanGiaTri = 16

// ketQuaGap: kết quả gập của một biến hay hàm (cache).
type ketQuaGap struct {
	chuoi [][]string // biến/hàm chuỗi: mỗi phần tử một giá trị (slice một chuỗi)
	ok    bool
}

// giaTriHang (so-huu-dong; phá luật sau đợt sửa review cuối 1c.1, góc 3):
// mọi giá trị chuỗi mà e có thể mang khi e chỉ ghép từ hằng qua các đường
// văn phạm SQLText nhận — hằng biên dịch; phép +; pg.IdentQuote(…) (tính như
// pgx.Identifier.Sanitize), kể cả trải x... với x là slice gập được; biến cục
// bộ chuỗi mà mọi phép gán CẢ giá trị (=, :=, var, range trên slice gập được)
// đều gập được — khai báo không giá trị bỏ qua khi có phép gán khác; +=, ghi
// phần tử, &x, copy thì không; hàm không export khai trong store_dynamic.go
// mà mọi return đều gập được; x[k] với k hằng. Nhờ vậy tên bảng tách mảnh
// qua biến (sc, bg := pg.IdentQuote("catalog"), pg.IdentQuote("inventories");
// From(sc + "." + bg)) vẫn hiện nguyên. ok = false nếu có phần không phải
// hằng, vòng (x = x + …) hay quá gioiHanGiaTri giá trị.
func (p *phanTich) giaTriHang(e ast.Expr) ([]string, bool) {
	return p.gapChuoi(e, map[types.Object]bool{})
}

func (p *phanTich) gapChuoi(e ast.Expr, dang map[types.Object]bool) ([]string, bool) {
	e = ast.Unparen(e)
	if tv, ok := p.info.Types[e]; ok && tv.Value != nil {
		if tv.Value.Kind() != constant.String {
			return nil, false
		}
		return []string{constant.StringVal(tv.Value)}, true
	}
	switch e := e.(type) {
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return nil, false
		}
		x, ok := p.gapChuoi(e.X, dang)
		if !ok {
			return nil, false
		}
		y, ok := p.gapChuoi(e.Y, dang)
		if !ok {
			return nil, false
		}
		var ra []string
		for _, a := range x {
			for _, b := range y {
				ra = append(ra, a+b)
			}
		}
		return gonGiaTri(ra)
	case *ast.Ident:
		if v := p.bienCucBo(e); v != nil && laChuoi(v.Type()) {
			return p.gapBien(v, dang)
		}
	case *ast.CallExpr:
		fn, _ := hamDuocGoi(e, p.info)
		switch {
		case fn == nil:
		case p.laIdentQuote(fn):
			return p.gapIdentQuote(e, dang)
		case p.traVe[fn] != nil && laChuoi(fn.Type().(*types.Signature).Results().At(0).Type()):
			return p.gapHam(fn, dang)
		}
	case *ast.IndexExpr:
		tv := p.info.Types[e.Index]
		if tv.Value == nil || tv.Value.Kind() != constant.Int {
			return nil, false
		}
		k, _ := constant.Int64Val(tv.Value)
		ds, ok := p.gapSlice(e.X, dang)
		if !ok {
			return nil, false
		}
		var ra []string
		for _, d := range ds {
			if k < 0 || k >= int64(len(d)) {
				return nil, false
			}
			ra = append(ra, d[k])
		}
		return gonGiaTri(ra)
	}
	return nil, false
}

// gapSlice: mọi giá trị có thể của một []string / [N]string (xem giaTriHang):
// literal (không khoá chỉ số) mà mọi phần tử gập được, biến cục bộ mà mọi
// phép gán cả giá trị đều gập được (ghi phần tử, copy, append: không), hàm
// không export khai trong store_dynamic.go mà mọi return gập được.
func (p *phanTich) gapSlice(e ast.Expr, dang map[types.Object]bool) ([][]string, bool) {
	e = ast.Unparen(e)
	switch e := e.(type) {
	case *ast.CompositeLit:
		if t := p.info.TypeOf(e); t == nil || !laSliceChuoi(t) && !laMangChuoi(t) {
			return nil, false
		}
		ra := [][]string{{}}
		for _, el := range e.Elts {
			if _, kv := el.(*ast.KeyValueExpr); kv {
				return nil, false
			}
			vs, ok := p.gapChuoi(el, dang)
			if !ok {
				return nil, false
			}
			var moi [][]string
			for _, d := range ra {
				for _, v := range vs {
					moi = append(moi, append(slices.Clone(d), v))
				}
			}
			if len(moi) > gioiHanGiaTri {
				return nil, false
			}
			ra = moi
		}
		return ra, true
	case *ast.Ident:
		if v := p.bienCucBo(e); v != nil && (laSliceChuoi(v.Type()) || laMangChuoi(v.Type())) {
			kq := p.gap(v, dang, func(n nguon) ([][]string, bool) {
				if n.loai != 'e' {
					return nil, false
				}
				return p.gapSlice(n.e, dang)
			})
			return kq.chuoi, kq.ok
		}
	case *ast.CallExpr:
		if fn, _ := hamDuocGoi(e, p.info); fn != nil && p.traVe[fn] != nil &&
			laSliceChuoi(fn.Type().(*types.Signature).Results().At(0).Type()) {
			kq := p.gap(fn, dang, nil)
			return kq.chuoi, kq.ok
		}
	}
	return nil, false
}

// gapBien: mọi giá trị có thể của biến cục bộ chuỗi v.
func (p *phanTich) gapBien(v *types.Var, dang map[types.Object]bool) ([]string, bool) {
	kq := p.gap(v, dang, func(n nguon) ([][]string, bool) {
		switch n.loai {
		case 'e':
			vs, ok := p.gapChuoi(n.e, dang)
			return motChuoi(vs), ok
		case 'r': // for _, x := range <slice gập được>
			ds, ok := p.gapSlice(n.e, dang)
			var vs []string
			for _, d := range ds {
				vs = append(vs, d...)
			}
			return motChuoi(vs), ok
		}
		return nil, false
	})
	return phangChuoi(kq.chuoi), kq.ok
}

// gapHam: mọi giá trị có thể mà hàm fn (traVe) trả.
func (p *phanTich) gapHam(fn *types.Func, dang map[types.Object]bool) ([]string, bool) {
	kq := p.gap(fn, dang, nil)
	return phangChuoi(kq.chuoi), kq.ok
}

// gap: gập biến (theo từng nguồn, qua motNguon) hay hàm (theo từng return),
// có cache và chặn vòng. Biến chuỗi và hàm chuỗi trả mỗi giá trị như một
// slice một phần tử.
func (p *phanTich) gap(o types.Object, dang map[types.Object]bool, motNguon func(nguon) ([][]string, bool)) ketQuaGap {
	if kq, co := p.daGap[o]; co {
		return kq
	}
	if dang[o] {
		return ketQuaGap{}
	}
	dang[o] = true
	defer delete(dang, o)
	var ra [][]string
	ok := true
	if fn, laHam := o.(*types.Func); laHam {
		laSlice := laSliceChuoi(fn.Type().(*types.Signature).Results().At(0).Type())
		for _, e := range p.traVe[fn] {
			if e == nil {
				ok = false
				break
			}
			if laSlice {
				ds, okE := p.gapSlice(e, dang)
				ok = ok && okE
				ra = append(ra, ds...)
			} else {
				vs, okE := p.gapChuoi(e, dang)
				ok = ok && okE
				ra = append(ra, motChuoi(vs)...)
			}
			if !ok {
				break
			}
		}
	} else {
		coGiaTri := false
		for _, n := range p.nguonBien[o.(*types.Var)] {
			if n.loai == '0' {
				continue // var x T: bỏ qua khi còn phép gán khác (xem dưới)
			}
			ds, okN := motNguon(n)
			if !okN {
				ok = false
				break
			}
			ra, coGiaTri = append(ra, ds...), true
		}
		if ok && !coGiaTri {
			ra = [][]string{{""}}
			if laSliceChuoi(o.Type()) || laMangChuoi(o.Type()) {
				ra = [][]string{{}}
			}
		}
	}
	ra = slices.CompactFunc(slices.SortedFunc(slices.Values(ra), slices.Compare), slices.Equal)
	kq := ketQuaGap{chuoi: ra, ok: ok && len(ra) > 0 && len(ra) <= gioiHanGiaTri}
	if !kq.ok {
		kq.chuoi = nil
	}
	p.daGap[o] = kq
	return kq
}

// gapIdentQuote: giá trị của pg.IdentQuote(…) khi mọi đối số (hay slice trải
// vào) gập được.
func (p *phanTich) gapIdentQuote(call *ast.CallExpr, dang map[types.Object]bool) ([]string, bool) {
	var phan [][]string
	if call.Ellipsis.IsValid() {
		if len(call.Args) != 1 {
			return nil, false
		}
		ds, ok := p.gapSlice(call.Args[0], dang)
		if !ok {
			return nil, false
		}
		phan = ds
	} else {
		phan = [][]string{{}}
		for _, a := range call.Args {
			vs, ok := p.gapChuoi(a, dang)
			if !ok {
				return nil, false
			}
			var moi [][]string
			for _, d := range phan {
				for _, v := range vs {
					moi = append(moi, append(slices.Clone(d), v))
				}
			}
			if len(moi) > gioiHanGiaTri {
				return nil, false
			}
			phan = moi
		}
	}
	var ra []string
	for _, d := range phan {
		q := make([]string, len(d))
		for i, s := range d {
			q[i] = quoteDinhDanh(s)
		}
		ra = append(ra, strings.Join(q, "."))
	}
	return gonGiaTri(ra)
}

// giaTriDinhDanh: mọi giá trị có thể của một định danh nhiều phần (literal
// pgx.Identifier/[]string hay slice gập được), đã quote và nối như
// pgx.Identifier.Sanitize.
func (p *phanTich) giaTriDinhDanh(e ast.Expr) ([]string, bool) {
	ds, ok := p.gapSlice(e, map[types.Object]bool{})
	if !ok {
		return nil, false
	}
	var ra []string
	for _, d := range ds {
		q := make([]string, len(d))
		for i, s := range d {
			q[i] = quoteDinhDanh(s)
		}
		ra = append(ra, strings.Join(q, "."))
	}
	return gonGiaTri(ra)
}

// quoteDinhDanh quote một định danh như pgx.Identifier.Sanitize.
func quoteDinhDanh(s string) string {
	s = strings.ReplaceAll(s, string(rune(0)), "")
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// gonGiaTri: bỏ trùng, sắp xếp; quá gioiHanGiaTri ⇒ không gập được.
func gonGiaTri(vs []string) ([]string, bool) {
	vs = slices.Compact(slices.Sorted(slices.Values(vs)))
	if len(vs) == 0 || len(vs) > gioiHanGiaTri {
		return nil, false
	}
	return vs, true
}

func motChuoi(vs []string) [][]string {
	ra := make([][]string, len(vs))
	for i, v := range vs {
		ra[i] = []string{v}
	}
	return ra
}

func phangChuoi(ds [][]string) []string {
	var ra []string
	for _, d := range ds {
		ra = append(ra, d...)
	}
	return ra
}

// hangChuoi: mọi hằng chuỗi của file (biểu thức gập được lớn nhất, xem
// giaTriHang: mỗi giá trị có thể là một HangSQL) ở chỗ DÙNG — bỏ đường dẫn
// import, khối const (giá trị của hằng được tính ở mỗi chỗ dùng nó; tính cả
// chỗ khai báo thì một tên bảng chỉ dùng làm đích ghi sẽ thành thêm một lần
// "đọc"), vế trái của phép gán (trừ chỉ số: khoá map squirrel là chữ SQL) và
// hằng ở vị trí bind (xemLoiGoi, xemLiteral: giá trị, không phải chữ SQL).
// pg.IdentQuote không gập được hết (không trải x...) cho các đoạn đối số hằng
// liền nhau, có dấu chấm ở phía còn đối số: IdentQuote("catalog",
// "product_reviews", ten) ⇒ `"catalog"."product_reviews".` (bảng đọc được);
// IdentQuote("catalog", t) ⇒ `"catalog".` — so-huu-dong đỏ vì tên bảng sau
// schema không phải hằng (review cuối 1c.1 M2, helper nhận tên bảng qua tham
// số); đối số đã vào đoạn thì không lặp lại riêng.
func (p *phanTich) hangChuoi(af *ast.File) []HangSQL {
	var out []HangSQL
	them := func(n ast.Node, vs ...string) {
		for _, v := range vs {
			out = append(out, HangSQL{Dong: p.fset.Position(n.Pos()).Line, GiaTri: v})
		}
	}
	var xem func(n ast.Node) bool
	duyet := func(e ast.Expr) {
		if e != nil {
			ast.Inspect(e, xem)
		}
	}
	xem = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.GenDecl:
			return n.Tok != token.CONST
		case *ast.ValueSpec:
			for _, v := range n.Values {
				duyet(v)
			}
			return false
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				if ix, ok := ast.Unparen(l).(*ast.IndexExpr); ok {
					duyet(ix.Index)
				}
			}
			for _, r := range n.Rhs {
				duyet(r)
			}
			return false
		}
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if id, ok := e.(*ast.Ident); ok && p.info.Defs[id] != nil {
			return false
		}
		if vs, ok := p.giaTriHang(e); ok {
			them(e, vs...)
			return false
		}
		switch e := e.(type) {
		case *ast.CallExpr:
			return p.xemLoiGoi(e, them, duyet)
		case *ast.CompositeLit:
			return p.xemLiteral(e, duyet)
		}
		return true
	}
	ast.Inspect(af, xem)
	return out
}

// hamInTruocBang: method của squirrel in "FROM " hay "JOIN " ngay trước đối số
// đầu (select.go, update.go của v1.5.4: From ghi " FROM " + from; Join…
// ghi "<LOẠI> JOIN " + join qua JoinClause).
var hamInTruocBang = map[string]bool{"SelectBuilder.From": true, "UpdateBuilder.From": true,
	"SelectBuilder.Join": true, "SelectBuilder.LeftJoin": true, "SelectBuilder.RightJoin": true,
	"SelectBuilder.InnerJoin": true, "SelectBuilder.CrossJoin": true}

// viTriBang (so-huu-dong, S32): hằng ở đầu đối số from/join của các method
// hamInTruocBang (kể cả gọi qua interface/ràng buộc tự khai khớp) — mảnh gập
// được lớn nhất ở vế trái cùng của chuỗi phép +, mọi giá trị có thể. Mảnh đó
// cũng là một HangSQL của hangChuoi (cùng nút, cùng dòng); so-huu-dong đọc
// token đầu của nó là tên bảng ĐỌC. pg.IdentQuote không gập được hết ở đầu đối
// số (`"catalog".` + tham số) thì không ghi: tenKhongDocDuoc báo mảnh đó.
func (p *phanTich) viTriBang(af *ast.File) []HangSQL {
	var out []HangSQL
	ast.Inspect(af, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		fn, lech := hamDuocGoi(call, p.info)
		if fn == nil {
			return true
		}
		if !laSquirrel(fn) {
			u, ok := p.khopQuaInterface(fn)
			if !ok || !u.squirrel {
				return true
			}
			fn = u.fn
		}
		if !hamInTruocBang[tenHamSquirrel(fn)] || lech >= len(call.Args) {
			return true
		}
		for e := call.Args[lech]; ; {
			if vs, ok := p.giaTriHang(e); ok {
				for _, v := range vs {
					out = append(out, HangSQL{Dong: p.fset.Position(e.Pos()).Line, GiaTri: v})
				}
				break
			}
			b, ok := ast.Unparen(e).(*ast.BinaryExpr)
			if !ok || b.Op != token.ADD {
				break
			}
			e = b.X
		}
		return true
	})
	return out
}

// xemLoiGoi (hangChuoi): pg.IdentQuote không gập được hết ⇒ đoạn hằng liền
// nhau, rồi chỉ duyệt đối số không gập được; lời gọi squirrel hay sink ⇒ bỏ
// hằng ở vị trí bind; chuyển kiểu literal map sang map squirrel ⇒ như literal
// map squirrel. Trả true nếu hangChuoi tự duyệt tiếp các con.
func (p *phanTich) xemLoiGoi(call *ast.CallExpr, them func(ast.Node, ...string), duyet func(ast.Expr)) bool {
	if tv, ok := p.info.Types[call.Fun]; ok && tv.IsType() {
		if len(call.Args) != 1 || !laMapSquirrel(tv.Type) {
			return true
		}
		if lit, ok := ast.Unparen(call.Args[0]).(*ast.CompositeLit); ok {
			p.xemMapLiteral(lit, duyet)
			return false
		}
		return true
	}
	fn, lech := hamDuocGoi(call, p.info)
	if fn == nil {
		return true
	}
	if p.laIdentQuote(fn) && !call.Ellipsis.IsValid() {
		them(call, p.doanHangDinhDanh(call.Args)...)
		for _, a := range call.Args {
			if _, ok := p.giaTriHang(a); !ok {
				duyet(a)
			}
		}
		return false
	}
	if i, _, ok := p.viTriCopyFrom(call); ok {
		// CopyFrom: tên bảng như pg.IdentQuote (đủ hằng ⇒ một HangSQL, trùng
		// GoiGhi.Bang; thiếu ⇒ đoạn hằng); tên cột không phải tên bảng.
		duyet(call.Fun)
		for j, a := range call.Args {
			switch {
			case j == i:
				if vs, ok := p.giaTriDinhDanh(a); ok {
					them(a, vs...)
				} else if lit, ok := ast.Unparen(a).(*ast.CompositeLit); ok {
					them(a, p.doanHangDinhDanh(lit.Elts)...)
					for _, el := range lit.Elts {
						if _, ok := p.giaTriHang(el); !ok {
							duyet(el)
						}
					}
				} else {
					duyet(a)
				}
			case j == i+1:
				if !p.laLiteralHang(a) {
					duyet(a)
				}
			default:
				duyet(a)
			}
		}
		return false
	}
	var laBind func(j int) bool
	if i, laSink := viTriSQLCuaSink(call, p.info); laSink {
		laBind = func(j int) bool { return j != i }
	} else if u, ok := p.khopQuaInterface(fn); ok && u.sinkIdx >= 0 {
		laBind = func(j int) bool { return j != u.sinkIdx+lech }
	} else {
		g := fn
		if !laSquirrel(fn) {
			if u, ok := p.khopQuaInterface(fn); ok && u.squirrel {
				g = u.fn
			} else {
				return true
			}
		}
		sig := g.Type().(*types.Signature)
		ps := sig.Params()
		laBind = func(j int) bool {
			k := j - lech
			if k < 0 || ps.Len() == 0 {
				return false
			}
			tham := ps.At(min(k, ps.Len()-1))
			return laThamSoBind(tham.Name(), sig.Variadic() && k >= ps.Len()-1)
		}
	}
	duyet(call.Fun)
	for j, a := range call.Args {
		if laBind(j) {
			if _, ok := p.giaTriHang(a); ok {
				continue // hằng ở vị trí bind: giá trị, không phải chữ SQL
			}
		}
		duyet(a)
	}
	return false
}

// xemLiteral (hangChuoi): literal map squirrel ⇒ bỏ giá trị hằng (bind).
func (p *phanTich) xemLiteral(lit *ast.CompositeLit, duyet func(ast.Expr)) bool {
	if !laMapSquirrel(p.kieuLiteral(lit)) {
		return true
	}
	p.xemMapLiteral(lit, duyet)
	return false
}

// xemMapLiteral: khoá của literal map (squirrel) là chữ SQL; giá trị hằng là
// giá trị bind, bỏ qua.
func (p *phanTich) xemMapLiteral(lit *ast.CompositeLit, duyet func(ast.Expr)) {
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			duyet(el)
			continue
		}
		duyet(kv.Key)
		if _, ok := p.giaTriHang(kv.Value); !ok {
			duyet(kv.Value)
		}
	}
}

// doanHangDinhDanh: các đoạn phần hằng liền nhau của một định danh nhiều
// phần có phần không phải hằng — đối số của pg.IdentQuote(…), phần tử của
// pgx.Identifier{…} —, đã quote như IdentQuote, kèm "." ở phía đoạn còn phần
// khác (xem hangChuoi).
func (p *phanTich) doanHangDinhDanh(phan []ast.Expr) []string {
	var out, doan []string
	batDau := 0
	dong := func(i int) {
		if len(doan) > 0 {
			s := strings.Join(doan, ".")
			if batDau > 0 {
				s = "." + s
			}
			if i < len(phan) {
				s += "."
			}
			out = append(out, s)
		}
		doan = nil
	}
	for i, a := range phan {
		s, ok := p.hangCua(a)
		if !ok {
			dong(i)
			batDau = i + 1
			continue
		}
		doan = append(doan, quoteDinhDanh(s))
	}
	dong(len(phan))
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
	i, ok := viTriSQLCuaHam(fn)
	return i + lech, ok
}

// laPkgSink: package có hàm/method sink theo (a) của viTriSQLCuaSink.
func laPkgSink(p *types.Package) bool {
	return p != nil && (strings.HasPrefix(p.Path(), "github.com/jackc/pgx") || duoi(p.Path(), "database/sql"))
}

// viTriSQLCuaHam: fn có phải sink DB không (viTriSQLCuaSink), và tham số chữ
// SQL ở vị trí nào (không tính receiver).
func viTriSQLCuaHam(fn *types.Func) (int, bool) {
	sig := fn.Type().(*types.Signature)
	ps := sig.Params()
	if laPkgSink(fn.Pkg()) {
		for i := range ps.Len() {
			v := ps.At(i)
			if (v.Name() == "sql" || v.Name() == "query") && laChuoi(v.Type()) {
				return i, true
			}
		}
	}
	switch fn.Name() {
	case "Exec", "Query", "QueryRow":
		if sig.Recv() != nil && sig.Variadic() && ps.Len() == 3 &&
			laContext(ps.At(0).Type()) && laChuoi(ps.At(1).Type()) && laSliceAny(ps.At(2).Type()) {
			return 1, true
		}
	}
	return 0, false
}

// ungVien: một method của squirrel (có tham số không phải bind) hay một sink
// của pgx/database/sql, để khớp lời gọi qua interface tự khai.
type ungVien struct {
	fn       *types.Func
	squirrel bool
	sinkIdx  int    // vị trí tham số chữ SQL nếu là sink, -1 nếu không
	cam      string // lý do nếu là method bị cấm hẳn (lyDoCam), "" nếu không
	copyFrom bool   // CopyFrom của pgx (laCopyFrom)
}

// chiMucMethod: method theo tên của các package được bảo vệ, cache theo
// *types.Package (các package trong một lượt napKieu dùng chung importer).
var chiMucMethod sync.Map // *types.Package → map[string][]ungVien

// pkgBaoVe: package mà method của nó có thể bị gọi qua interface tự khai để
// lách L6-sql — squirrel (vị trí chữ) và nơi khai sink của pgx/database/sql.
func pkgBaoVe(duong string) bool {
	return duoi(duong, importSquirrel) || slices.Contains([]string{"github.com/jackc/pgx/v5", "github.com/jackc/pgx/v5/pgxpool",
		"github.com/jackc/pgx/v5/pgconn", "github.com/jackc/pgx/v5/stdlib", "database/sql"}, duong)
}

func chiMucCua(pk *types.Package) map[string][]ungVien {
	if m, ok := chiMucMethod.Load(pk); ok {
		return m.(map[string][]ungVien)
	}
	m := map[string][]ungVien{}
	sq := duoi(pk.Path(), importSquirrel)
	for _, ten := range pk.Scope().Names() {
		tn, ok := pk.Scope().Lookup(ten).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		kieu := []types.Type{tn.Type()}
		if !types.IsInterface(tn.Type()) {
			kieu = append(kieu, types.NewPointer(tn.Type()))
		}
		da := map[*types.Func]bool{}
		for _, t := range kieu {
			ms := types.NewMethodSet(t)
			for i := range ms.Len() {
				fn, ok := ms.At(i).Obj().(*types.Func)
				if !ok || da[fn] || fn.Pkg() != pk {
					continue
				}
				da[fn] = true
				u := ungVien{fn: fn, squirrel: sq && coThamSoChu(fn), sinkIdx: -1, cam: lyDoCam(fn), copyFrom: laCopyFrom(fn)}
				if i, ok := viTriSQLCuaHam(fn); ok && !sq {
					u.sinkIdx = i
				}
				if u.squirrel || u.sinkIdx >= 0 || u.cam != "" || u.copyFrom {
					m[fn.Name()] = append(m[fn.Name()], u)
				}
			}
		}
	}
	chiMucMethod.Store(pk, m)
	return m
}

// coThamSoChu: method của squirrel có ít nhất một tham số không phải bind,
// context hay đích Scan — vị trí chữ (kể cả Limit/Offset).
func coThamSoChu(fn *types.Func) bool {
	sig := fn.Type().(*types.Signature)
	ps := sig.Params()
	for i := range ps.Len() {
		if !laThamSoBind(ps.At(i).Name(), sig.Variadic() && i == ps.Len()-1) && !laContext(ps.At(i).Type()) {
			return true
		}
	}
	return false
}

// pkgBaoVeCua: các package được bảo vệ trong bao đóng import của package đang
// xét, tính một lần mỗi package.
func (p *phanTich) pkgBaoVeCua() []*types.Package {
	if p.baoVe != nil {
		return *p.baoVe
	}
	var ra []*types.Package
	for _, pk := range p.baoDongImport() {
		if pkgBaoVe(pk.Path()) {
			ra = append(ra, pk)
		}
	}
	p.baoVe = &ra
	return ra
}

// baoDongImport: package đang xét (lấy từ Defs) và mọi package nó import,
// trực tiếp hay gián tiếp; tính một lần mỗi package.
func (p *phanTich) baoDongImport() []*types.Package {
	if p.baoDong != nil {
		return *p.baoDong
	}
	var goc *types.Package
	for _, o := range p.info.Defs {
		if o != nil && o.Pkg() != nil {
			goc = o.Pkg()
			break
		}
	}
	var ra []*types.Package
	da := map[*types.Package]bool{}
	for hang := []*types.Package{goc}; len(hang) > 0; hang = hang[1:] {
		pk := hang[0]
		if pk == nil || da[pk] {
			continue
		}
		da[pk] = true
		ra = append(ra, pk)
		hang = append(hang, pk.Imports()...)
	}
	p.baoDong = &ra
	return ra
}

// nhanQuaInterface: nhãn của lời gọi qua interface/ràng buộc tự khai fn đã
// khớp method g (một trong các method cùng tên và tham số thoả được — với kết
// quả là tham số kiểu, mọi builder có method đó đều khớp).
func nhanQuaInterface(fn, g *types.Func) string {
	return fn.Name() + " qua interface/ràng buộc kiểu tự khai, khớp " + tenHamSquirrel(g)
}

// khopQuaInterface: fn là method của interface (hay ràng buộc của tham số
// kiểu) TỰ KHAI — không thuộc squirrel, pgx, database/sql — mà một method của
// squirrel hay một sink cùng tên, ĐÚNG tham số (kể cả variadic) và kết quả
// trùng (hay kết quả của fn là tham số kiểu) thoả được: lời gọi qua fn có thể
// chạy đúng method đó mà go/types không thấy. Trả method được khớp.
func (p *phanTich) khopQuaInterface(fn *types.Func) (ungVien, bool) {
	sig := fn.Type().(*types.Signature)
	if sig.Recv() == nil || !types.IsInterface(sig.Recv().Type()) || laSquirrel(fn) || laPkgSink(fn.Pkg()) {
		return ungVien{}, false
	}
	for _, pk := range p.pkgBaoVeCua() {
		for _, u := range chiMucCua(pk)[fn.Name()] {
			g := u.fn.Type().(*types.Signature)
			if sig.Variadic() != g.Variadic() || !types.Identical(sig.Params(), g.Params()) ||
				sig.Results().Len() != g.Results().Len() {
				continue
			}
			khop := true
			for i := range sig.Results().Len() {
				_, laTP := types.Unalias(sig.Results().At(i).Type()).(*types.TypeParam)
				khop = khop && (laTP || types.Identical(sig.Results().At(i).Type(), g.Results().At(i).Type()))
			}
			if khop {
				return u, true
			}
		}
	}
	return ungVien{}, false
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

// laChuaPhanTu: slice hay mảng (kiểu nền).
func laChuaPhanTu(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Slice, *types.Array:
		return true
	}
	return false
}

// laMangChuoi: mảng có phần tử kiểu nền string.
func laMangChuoi(t types.Type) bool {
	a, ok := t.Underlying().(*types.Array)
	return ok && laChuoi(a.Elem())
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

// laConTroMapSquirrel: con trỏ tới map squirrel (*sq.Eq: tập method có ToSql,
// nên là Sqlizer).
func laConTroMapSquirrel(t types.Type) bool {
	if t == nil {
		return false
	}
	ct, ok := t.Underlying().(*types.Pointer)
	return ok && laMapSquirrel(ct.Elem())
}

// kieuLiteral: kiểu của composite literal; literal tỉnh lược &T trong
// []*T{{…}} hay map[K]*T{k: {…}} (gofmt -s tự viết lại &T{…} thành {…}) có
// kiểu *T — trả T.
func (p *phanTich) kieuLiteral(lit *ast.CompositeLit) types.Type {
	t := p.info.TypeOf(lit)
	if t == nil {
		return nil
	}
	if ct, ok := t.Underlying().(*types.Pointer); ok {
		return ct.Elem()
	}
	return t
}

// laKieuSquirrel: kiểu có tên của package squirrel — kể cả kiểu không export
// (dollarFormat của sq.Dollar, concatExpr của sq.ConcatExpr) — hay con trỏ tới
// nó.
func laKieuSquirrel(t types.Type) bool {
	if t == nil {
		return false
	}
	if con, ok := types.Unalias(t).(*types.Pointer); ok {
		t = con.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && duoi(n.Obj().Pkg().Path(), importSquirrel)
}

// laSliceSquirrel: kiểu có tên của squirrel mà kiểu nền là slice (And, Or:
// []Sqlizer; concatExpr: []interface{} — phần tử string in nguyên văn).
func laSliceSquirrel(t types.Type) bool {
	return t != nil && laKieuSquirrel(t) && laSlice(t)
}

// tenKieu: kiểu viết với tên package ("squirrel.Eq"), alias đã mở.
func tenKieu(t types.Type) string {
	return types.TypeString(types.Unalias(t), func(p *types.Package) string { return p.Name() })
}

// tenBuiltin: tên hàm dựng sẵn (append, make, copy…) mà call gọi, "" nếu không.
func (p *phanTich) tenBuiltin(call *ast.CallExpr) string {
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := p.info.Uses[id].(*types.Builtin); ok {
			return b.Name()
		}
	}
	return ""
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

// Package GIẢ cho kiểm kiểu trong bộ nhớ (không exec, không module cache).
// squirrel giả giữ ĐÚNG đường dẫn, tên tham số và kiểu của squirrel v1.5.4 ở
// các hàm/method mà test dùng — luật miễn tham số bind theo TÊN (args,
// values, value, rest, dest) và nhận kiểu của squirrel theo đường dẫn
// package. Ca với squirrel THẬT: TestNapRepo_*TrenDia.
var nguonGia = []struct{ duong, nguon string }{
	{"context", "package context\n\ntype Context interface{ Err() error }\n"},
	{"fmt", "package fmt\n\nfunc Sprintf(f string, a ...any) string { return f }\n"},
	{"maps", "package maps\n\nfunc Copy[M1 ~map[K]V, M2 ~map[K]V, K comparable, V any](dst M1, src M2) {}\n"},
	{"m/internal/platform/pg", "package pg\n\nfunc IdentQuote(parts ...string) string { return \"\" }\n"},
	{"net", "package net\n\ntype Conn interface{ Write(b []byte) (int, error) }\n"},
	{"encoding/json", "package json\n\nfunc Unmarshal(data []byte, v any) error { return nil }\n"},
	{"github.com/jackc/pgx/v5/pgproto3", `package pgproto3

type FrontendMessage interface{ Frontend() }

type Parse struct {
	Name          string
	Query         string
	ParameterOIDs []uint32
}

func (*Parse) Frontend() {}

func (dst *Parse) Decode(src []byte) error { return nil }

type Query struct{ String string }

func (*Query) Frontend() {}

func (dst *Query) Decode(src []byte) error { return nil }

type Frontend struct{}

func (f *Frontend) Send(msg FrontendMessage) {}
`},
	{"github.com/jackc/pgx/v5/pgconn", `package pgconn

import (
	"net"

	"github.com/jackc/pgx/v5/pgproto3"
)

type PgConn struct{}

type HijackedConn struct{}

type Config struct {
	Host            string
	DialFunc        func(network, addr string) (net.Conn, error)
	BuildFrontend   func(c net.Conn) *pgproto3.Frontend
	AfterNetConnect func(c net.Conn) (net.Conn, error)
}

func (pgConn *PgConn) Frontend() *pgproto3.Frontend { return nil }

func (pgConn *PgConn) Conn() net.Conn { return nil }

func (pgConn *PgConn) Hijack() (*HijackedConn, error) { return nil, nil }
`},
	{"github.com/jackc/pgx/v5", `package pgx

import (
	"context"

	"github.com/jackc/pgx/v5/pgconn"
)

type QueuedQuery struct {
	SQL       string
	Arguments []any
}

type Batch struct{ QueuedQueries []*QueuedQuery }

type Rows interface {
	Scan(dest ...any) error
}

func (b *Batch) Queue(query string, arguments ...any) *QueuedQuery { return nil }

type StatementDescription struct{ Name, SQL string }

type Conn struct{}

func (c *Conn) Prepare(ctx context.Context, name, sql string) (*StatementDescription, error) { return nil, nil }

func (c *Conn) PgConn() *pgconn.PgConn { return nil }

type Identifier []string

type CopyFromSource interface{ Next() bool }

func CopyFromRows(rows [][]any) CopyFromSource { return nil }

func (c *Conn) CopyFrom(ctx context.Context, tableName Identifier, columnNames []string, rowSrc CopyFromSource) (int64, error) {
	return 0, nil
}

type QueryRewriter interface {
	RewriteQuery(ctx context.Context, conn *Conn, sql string, args []any) (newSQL string, newArgs []any, err error)
}

type NamedArgs map[string]any

func (na NamedArgs) RewriteQuery(ctx context.Context, conn *Conn, sql string, args []any) (newSQL string, newArgs []any, err error) {
	return sql, args, nil
}

type TxIsoLevel string

const Serializable TxIsoLevel = "serializable"

type TxAccessMode string

type TxDeferrableMode string

type TxOptions struct {
	IsoLevel       TxIsoLevel
	AccessMode     TxAccessMode
	DeferrableMode TxDeferrableMode
	BeginQuery     string
	CommitQuery    string
}
`},
	{importSquirrel, `package squirrel

type Sqlizer interface {
	ToSql() (string, []interface{}, error)
}

type PlaceholderFormat interface {
	ReplacePlaceholders(sql string) (string, error)
}

type dollarFormat struct{}

func (dollarFormat) ReplacePlaceholders(sql string) (string, error) { return sql, nil }

var Dollar = dollarFormat{}

type Eq map[string]interface{}

func (eq Eq) ToSql() (string, []interface{}, error) { return "", nil, nil }

type NotEq Eq

func (neq NotEq) ToSql() (string, []interface{}, error) { return "", nil, nil }

type conj []Sqlizer

type And conj

func (a And) ToSql() (string, []interface{}, error) { return "", nil, nil }

type concatExpr []interface{}

func (ce concatExpr) ToSql() (string, []interface{}, error) { return "", nil, nil }

func ConcatExpr(parts ...interface{}) concatExpr { return concatExpr(parts) }

type expr struct {
	sql  string
	args []interface{}
}

func (e expr) ToSql() (string, []interface{}, error) { return e.sql, e.args, nil }

func Expr(sql string, args ...interface{}) Sqlizer { return expr{sql: sql, args: args} }

type SelectBuilder struct{ phan []interface{} }

func Select(columns ...string) SelectBuilder { return SelectBuilder{} }

func (b SelectBuilder) ToSql() (string, []interface{}, error)                  { return "", nil, nil }
func (b SelectBuilder) From(from string) SelectBuilder                          { return b }
func (b SelectBuilder) Where(pred interface{}, args ...interface{}) SelectBuilder { return b }
func (b SelectBuilder) OrderBy(orderBys ...string) SelectBuilder                { return b }
func (b SelectBuilder) Join(join string, rest ...interface{}) SelectBuilder     { return b }
func (b SelectBuilder) Having(pred interface{}, rest ...interface{}) SelectBuilder { return b }
func (b SelectBuilder) Suffix(sql string, args ...interface{}) SelectBuilder    { return b }
func (b SelectBuilder) Limit(limit uint64) SelectBuilder                        { return b }
func (b SelectBuilder) PlaceholderFormat(f PlaceholderFormat) SelectBuilder     { return b }
func (b SelectBuilder) Scan(dest ...interface{}) error                         { return nil }

type InsertBuilder struct{ phan []interface{} }

func Insert(into string) InsertBuilder { return InsertBuilder{} }

func (b InsertBuilder) Into(from string) InsertBuilder                  { return b }
func (b InsertBuilder) Values(values ...interface{}) InsertBuilder      { return b }
func (b InsertBuilder) SetMap(clauses map[string]interface{}) InsertBuilder { return b }

type UpdateBuilder struct{ phan []interface{} }

func Update(table string) UpdateBuilder { return UpdateBuilder{} }

func (b UpdateBuilder) Table(table string) UpdateBuilder              { return b }
func (b UpdateBuilder) Set(column string, value interface{}) UpdateBuilder { return b }

type DeleteBuilder struct{ phan []interface{} }

func Delete(from string) DeleteBuilder { return DeleteBuilder{} }

func (b DeleteBuilder) From(from string) DeleteBuilder { return b }
`},
	// Package dưới cây test/ của module: L6-sql không xét file của nó
	// (laFileXetSQL), nên kiểu struct nhúng squirrel khai ở đây chỉ bị bắt ở
	// chỗ file được xét dùng tới (xetNhungNgoai).
	{"m/test/hotro", `package hotro

import sq "github.com/Masterminds/squirrel"

type Loc struct{ sq.Eq }

func Tao() struct{ sq.Eq } { return struct{ sq.Eq }{} }
`},
}

// factsTrongBoNho type-check nguon (rel → mã nguồn; mọi file cùng package
// m/internal/x) với các package giả ở nguonGia, rồi trả dữ kiện của từng file
// như napKieu ghi cho luật (choSQLCuaPkg).
func factsTrongBoNho(t *testing.T, nguon map[string]string) map[string]File {
	t.Helper()
	fset := token.NewFileSet()
	gia := importerGia{}
	kiem := func(duong string, files map[string]string, info *types.Info) map[string]*ast.File {
		t.Helper()
		asts := map[string]*ast.File{}
		var ds []*ast.File
		for _, ten := range slices.Sorted(maps.Keys(files)) {
			f, err := parser.ParseFile(fset, ten, files[ten], parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			asts[ten] = f
			ds = append(ds, f)
		}
		p, err := (&types.Config{Importer: gia}).Check(duong, fset, ds, info)
		if err != nil {
			t.Fatal(err)
		}
		gia[duong] = p
		return asts
	}
	for _, g := range nguonGia {
		kiem(g.duong, map[string]string{path.Base(g.duong) + ".go": g.nguon}, nil)
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Defs:       map[*ast.Ident]types.Object{},
		Instances:  map[*ast.Ident]types.Instance{},
	}
	return choSQLCuaPkg(fset, "m", kiem("m/internal/x", nguon, info), info)
}

// choSQLTrongBoNho: ChoSQL của nguon type-check như file
// internal/x/store_dynamic.go của module m (factsTrongBoNho).
func choSQLTrongBoNho(t *testing.T, nguon string) []ChoSQL {
	t.Helper()
	const rel = "internal/x/store_dynamic.go"
	return factsTrongBoNho(t, map[string]string{rel: nguon})[rel].SQL
}

// kiemMuon so ChoSQL của từng file với chú thích `// muốn: <loai>/<xuatxu> …`
// ở cuối dòng: đúng tập (có lặp) ChoSQL của dòng đó; dòng không chú thích
// không được có ChoSQL nào.
func kiemMuon(t *testing.T, nguon map[string]string, facts map[string]File) {
	t.Helper()
	for _, rel := range slices.Sorted(maps.Keys(nguon)) {
		muon, co, chiTiet := map[int][]string{}, map[int][]string{}, map[int][]string{}
		for i, dong := range strings.Split(nguon[rel], "\n") {
			if _, sau, ok := strings.Cut(dong, "// muốn: "); ok {
				muon[i+1] = strings.Fields(sau)
				slices.Sort(muon[i+1])
			}
		}
		for _, c := range facts[rel].SQL {
			co[c.Dong] = append(co[c.Dong], c.Loai+"/"+c.XuatXu)
			chiTiet[c.Dong] = append(chiTiet[c.Dong], c.Loai+"/"+c.XuatXu+" "+c.Nhan+" nhận "+c.Ma)
		}
		dongs := slices.Collect(maps.Keys(muon))
		for d := range co {
			slices.Sort(co[d])
			if _, da := muon[d]; !da {
				dongs = append(dongs, d)
			}
		}
		slices.Sort(dongs)
		for _, d := range dongs {
			if !slices.Equal(co[d], muon[d]) {
				t.Errorf("%s:%d: ChoSQL %v, muốn %v\n    %s", rel, d, co[d], muon[d], strings.Join(chiTiet[d], "\n    "))
			}
		}
	}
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

// TestVanPham_DungSquirrelNgoaiStoreDynamic (ADR-004 §5 luật 6): ngoài
// store_dynamic.go, MỌI chỗ dùng squirrel là một ChoSQL dung-squirrel — kể cả
// khi file không import squirrel (kiểu tự suy qua :=, alias khai ở
// store_dynamic.go). Truyền builder/Sqlizer đi như giá trị mờ thì không. Trong
// store_dynamic.go, lấy GIÁ TRỊ hàm/method của squirrel (không gọi ngay) là
// chữ SQL không kiểm được: lời gọi qua giá trị hàm không lộ đối số.
func TestVanPham_DungSquirrelNgoaiStoreDynamic(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import (
	"context"

	sq "github.com/Masterminds/squirrel"

	"m/internal/platform/pg"
)

type db interface {
	Query(ctx context.Context, sql string, args ...any) error
}

// Alias: file khác dùng được kiểu squirrel mà không import squirrel.
type (
	eqT  = sq.Eq
	andT = sq.And
)

func cot(c string) string { return pg.IdentQuote("t", c) }

func cauGoc() sq.SelectBuilder { return sq.Select(cot("id")) } // muốn: squirrel/vanpham

func chay(ctx context.Context, d db, b sq.SelectBuilder) {
	sql, args, _ := b.ToSql()
	_ = d.Query(ctx, sql, args...) // muốn: sink/tosql
}

func chayQ(ctx context.Context, d db, q sq.Sqlizer) {
	sql, args, _ := q.ToSql()
	_ = d.Query(ctx, sql, args...) // muốn: sink/tosql
}

func whereCua(b sq.SelectBuilder) func(interface{}, ...interface{}) sq.SelectBuilder {
	return b.Where // muốn: squirrel/khac
}
`,
		"internal/x/service.go": `package x

import "context"

func dung(ctx context.Context, d db, c string, m map[string]any) {
	b := cauGoc()
	b = b.Where(c).OrderBy(c) // muốn: dung-squirrel/khac dung-squirrel/khac
	w := b.Suffix // muốn: dung-squirrel/khac
	_ = w
	_, _, _ = b.ToSql() // muốn: dung-squirrel/khac
	chay(ctx, d, b)
	b = whereCua(b)(c)
	e := eqT{c: 1} // muốn: dung-squirrel/khac
	e[c] = 2 // muốn: dung-squirrel/khac
	e2 := eqT(m) // muốn: dung-squirrel/khac
	_ = e2
	e3 := make(eqT) // muốn: dung-squirrel/khac
	_ = e3
	dk := andT{} // muốn: dung-squirrel/khac
	dk = append(dk, nil) // muốn: dung-squirrel/khac
	dk[0] = nil // muốn: dung-squirrel/khac
	chayQ(ctx, d, dk)
	_ = d.Query(ctx, "SELECT 1") // muốn: sink/hang
}
`,
	}
	facts := factsTrongBoNho(t, nguon)
	kiemMuon(t, nguon, facts)
	// Bộ đếm của chốt "không xanh rỗng" thấy mọi tham chiếu hàm/method của
	// squirrel, ở cả hai file.
	if got := facts["internal/x/store_dynamic.go"].SoDungSquirrel; got != 4 {
		t.Errorf("SoDungSquirrel của store_dynamic.go = %d, muốn 4 (Select, ToSql, ToSql, Where)", got)
	}
	if got := facts["internal/x/service.go"].SoDungSquirrel; got != 4 {
		t.Errorf("SoDungSquirrel của service.go = %d, muốn 4 (Where, OrderBy, Suffix, ToSql)", got)
	}
}

// TestVanPham_KieuTuCaiVaViTriChu khoá hai nửa của cùng một bảo đảm: mọi
// Sqlizer và PlaceholderFormat là giá trị kiểu của squirrel, dùng trực tiếp
// (review cuối 1c.1: C2=C6, ruling Task 2; nhúng và generic:
// TestVanPham_NhungKieuSquirrel, TestVanPham_GenericKieuSquirrel).
//   - Kiểu khai trong file xét SQL (package-level, cục bộ, generic, nhúng) mà
//     tập method có ToSql() (string, []interface{}, error) hay
//     ReplacePlaceholders(string) (string, error) KHÔNG đến từ squirrel, hay
//     RewriteQuery của pgx.QueryRewriter KHÔNG đến từ pgx ⇒ tu-cai. squirrel
//     chèn nguyên văn chữ SQL mà các method đó trả, kể cả ở vị trí bind
//     (Expr, Set, Values), phần tử của And/Or, và toàn câu
//     (PlaceholderFormat); pgx thay cả câu hằng của sink bằng chữ mà
//     RewriteQuery trả khi QueryRewriter đứng đầu tham số bind.
//   - Vị trí chữ của squirrel (đối số không phải bind, phần tử And/Or/Concat):
//     kiểu có tên của squirrel (kể cả không export) và kiểu cơ bản khác string
//     thì qua; interface khác (any…), struct tự viết… ⇒ khac. Tham số bind
//     theo tên: args, values, value, rest (Join*/Having), dest (Scan).
func TestVanPham_KieuTuCaiVaViTriChu(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import (
	sq "github.com/Masterminds/squirrel"

	"m/internal/platform/pg"
)

type tho string // muốn: tu-cai/khac

func (t tho) ToSql() (string, []any, error) { return string(t), nil, nil }

type dinhDang struct{} // muốn: tu-cai/khac

func (dinhDang) ReplacePlaceholders(sql string) (string, error) { return sql, nil }

type chung[T any] struct{ x T } // muốn: tu-cai/khac

func (c *chung[T]) ToSql() (string, []interface{}, error) { return "", nil, nil }

// Nhúng kiểu của squirrel (builder, interface, map, con trỏ, lồng qua kiểu
// của package): method đến từ squirrel nên không phải tự cài — nhưng bọc giá
// trị squirrel bằng nhúng là cam (TestVanPham_NhungKieuSquirrel).
type boc struct{ sq.SelectBuilder } // muốn: cam/khac

type bocIface struct{ sq.Sqlizer } // muốn: cam/khac

type nhungEq struct{ sq.Eq } // muốn: cam/khac

type nhungConTro struct{ *sq.NotEq } // muốn: cam/khac

type nhungSau struct{ nhungEq } // muốn: cam/khac

type khacChuKy struct{}

func (khacChuKy) ToSql() string { return "" }

func cot(c string) string { return pg.IdentQuote("t", c) }

func F(c string, v any, s sq.Sqlizer, f sq.PlaceholderFormat, n int) {
	type cucBo struct{ tho } // muốn: tu-cai/khac
	var ra *string
	b := sq.Select(cot("id")) // muốn: squirrel/vanpham
	b = b.Where(v) // muốn: squirrel/khac
	b = b.Where(s)
	b = b.Where(tho(c)) // muốn: squirrel/khac
	b = b.Where(boc{b}) // muốn: squirrel/khac
	b = b.Where(sq.Expr("?", tho(c))) // muốn: squirrel/hang
	b = b.Where(nil).Where(n)
	b = b.PlaceholderFormat(sq.Dollar).PlaceholderFormat(f)
	b = b.PlaceholderFormat(dinhDang{}) // muốn: squirrel/khac
	b = b.Join(cot("u")+" ON u.id = ?", c) // muốn: squirrel/vanpham
	b = b.Having("n > ?", c, v) // muốn: squirrel/hang
	_ = b.Scan(&ra)
	dk := sq.And{sq.Expr(cot("a") + " = 1"), s, tho(c)} // muốn: squirrel/vanpham squirrel/khac
	dk = append(dk, s, tho(c), b) // muốn: squirrel/khac
	dk[0] = bocIface{s} // muốn: squirrel/khac
	dk = append(dk, dk...)
	ce := sq.ConcatExpr(cot("z"), s) // muốn: squirrel/vanpham cam/khac
	ce = append(ce, c, cot("w"), v) // muốn: squirrel/khac squirrel/vanpham squirrel/khac
	ce[0] = c // muốn: squirrel/khac
	b = b.Where(ce).Where(dk)
}
`,
		"internal/x/service.go": `package x

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type tho2 string // muốn: tu-cai/khac

func (t tho2) ToSql() (string, []interface{}, error) { return string(t), nil, nil }

type viet struct{ cau string } // muốn: tu-cai/khac

func (v viet) RewriteQuery(ctx context.Context, conn *pgx.Conn, sql string, args []any) (string, []any, error) {
	return v.cau, args, nil
}

type bocTen struct{ pgx.NamedArgs }
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_NhungKieuSquirrel (lượt vá hẹp sau re-review, R2 = N3/N3b/N3c):
// squirrel chỉ được dùng TRỰC TIẾP, không bọc bằng nhúng. Mọi kiểu struct —
// có tên hay ẩn danh, ở bất kỳ đâu: khai biến, field, tham số, literal, đối
// số kiểu — có field NHÚNG mà kiểu, sau alias và con trỏ, là kiểu của
// squirrel (hay, lồng, là kiểu struct của phần được xét có field nhúng như
// vậy) ⇒ cam, ở mọi file. struct{ sq.Eq } là Sqlizer mà khoá ghi được qua
// field nhúng ngoài tầm luật (json.Unmarshal), rồi squirrel in khoá nguyên văn
// — ở vị trí chữ (Where(q)) lẫn vị trí bind (sq.Expr("…?", loc)). Kiểu struct
// khai NGOÀI phần được xét (cây test/, thư viện ngoài) mà nhúng squirrel: đỏ ở
// chỗ đầu tiên file dùng tới nó. Nhúng kiểu khác (kiểu của module,
// pgx.NamedArgs) thì xanh. Từ S32 (lát 1c.2) giá trị các kiểu đó còn là vật
// chứa map squirrel: lọt ra hàm ngoài squirrel hay vào interface cũng đỏ
// (xetVatChuaMapSquirrel).
func TestVanPham_NhungKieuSquirrel(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import (
	"context"
	"encoding/json"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"
)

// Alias khai ở store_dynamic.go: file khác nhúng được kiểu squirrel mà không
// import squirrel (N3c).
type LocEq = sq.Eq

type bocBuilder struct{ sq.SelectBuilder } // muốn: cam/khac

type bocIface struct{ sq.Sqlizer } // muốn: cam/khac

type nhungConTro struct{ *sq.NotEq } // muốn: cam/khac

type nhungAlias struct{ LocEq } // muốn: cam/khac

type longTen struct{ nhungAlias } // muốn: cam/khac

// Lồng qua alias tới struct ẩn danh.
type anDanh = struct{ sq.Eq } // muốn: cam/khac

type quaAnDanh struct{ anDanh } // muốn: cam/khac

type thuong struct{ Ten string }

type nhungThuong struct {
	thuong
	pgx.NamedArgs
}

func chayLoc(ctx context.Context, q sq.Sqlizer) {
	_ = ctx
	_ = sq.Select("1").Where(q) // muốn: squirrel/hang
}

// N3 (vị trí chữ) và N3b (vị trí bind): struct ẩn danh nhúng sq.Eq.
func N3(body []byte) sq.SelectBuilder {
	var loc struct{ sq.Eq } // muốn: cam/khac
	_ = json.Unmarshal(body, &loc) // muốn: squirrel/khac
	var q sq.Sqlizer = loc // muốn: squirrel/khac
	return sq.Select("1").Where(q).Where(sq.Expr("TRUE AND ?", loc)) // muốn: squirrel/hang squirrel/hang
}

// Ở mọi chỗ viết kiểu: tham số (struct lồng trong field), map, literal.
func Moi(xs []struct{ X struct{ sq.And } }) { // muốn: cam/khac
	_ = xs
	_ = map[string]struct{ *sq.NotEq }{} // muốn: cam/khac
	_ = []any{struct{ sq.Sqlizer }{}} // muốn: cam/khac
	_ = nhungThuong{}
}
`,
		"internal/x/service.go": `package x

import (
	"context"
	"encoding/json"

	"m/test/hotro"
)

type hopLe struct{ nhungThuong }

// N3c: file không import squirrel nhúng qua alias LocEq.
func N3c(ctx context.Context, body []byte) {
	var loc struct{ LocEq } // muốn: cam/khac
	_ = json.Unmarshal(body, &loc) // muốn: dung-squirrel/khac
	chayLoc(ctx, loc) // muốn: dung-squirrel/khac
	var l longTen
	chayLoc(ctx, l) // muốn: dung-squirrel/khac
	_ = hopLe{}
}

type bocLai struct{ bocBuilder } // muốn: cam/khac

// Kiểu khai ngoài phần được xét (cây test/): đỏ ở chỗ đầu tiên file dùng.
func Ngoai() {
	var l hotro.Loc // muốn: cam/khac
	_ = l
	x := hotro.Tao() // muốn: cam/khac
	_ = x
	_ = hotro.Loc{}
}
`,
		// Nhúng một kiểu ngoài mà kiểu đó nhúng squirrel (một lần mỗi file).
		"internal/x/boc.go": `package x

import "m/test/hotro"

type bocNgoai struct{ hotro.Loc } // muốn: cam/khac

var _ = bocNgoai{}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_GenericKieuSquirrel (lượt vá hẹp sau re-review, R1 + R3 = N2):
// thân hàm/kiểu generic thao tác tham số kiểu T như chính kiểu squirrel mà nó
// được khởi tạo — T(m) từ map thường, t[k] = v, trả về Sqlizer — trong khi
// luật chỉ thấy kiểu tĩnh T. Nên:
//   - mọi lời khởi tạo generic (Info.Instances; tường minh hay suy kiểu; generic
//     khai ở file hay package khác) có đối số kiểu là hay CHỨA — qua con trỏ,
//     slice, mảng, map, chan, field, chữ ký hàm, method interface, đối số kiểu —
//     kiểu squirrel ⇒ cam, ở mọi file (kể cả alias: doi[eqAlias] ở file ngoài);
//   - mọi tham số kiểu khai trong file có ràng buộc NHẮC kiểu squirrel (nhúng
//     sq.Sqlizer, ~sq.Eq, union, method, interface có tên nhắc squirrel) ⇒ cam.
//
// Generic với kiểu thường thì xanh. Từ S32 (lát 1c.2), đối số là vật chứa map
// squirrel truyền cho hàm generic (ngoài squirrel) còn đỏ thêm ở chỗ lọt.
func TestVanPham_GenericKieuSquirrel(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import (
	"context"
	"maps"

	sq "github.com/Masterminds/squirrel"
)

type sqlz = sq.Sqlizer

type eqAlias = sq.Eq

// R1: T(m) qua tham số kiểu mà ràng buộc nhúng sq.Sqlizer.
func thanh[T interface { // muốn: cam/khac
	~map[string]interface{}
	sq.Sqlizer
}](m map[string]interface{}) sq.Sqlizer {
	return T(m)
}

// R1, biến thể: ràng buộc không nhắc squirrel — chỉ chỗ khởi tạo đỏ.
func thanhAny[T ~map[string]interface{}](m map[string]interface{}) sq.Sqlizer {
	return any(T(m)).(sq.Sqlizer)
}

// R3: ghi khoá qua tham số kiểu.
func locTheo[T interface{ ~map[string]any; sq.Sqlizer }](khoa string) sq.Sqlizer { t := T{}; t[khoa] = 1; return t } // muốn: cam/khac

func uni[T ~[]int | sq.Eq](t T) T { return t } // muốn: cam/khac

type whereer interface {
	Where(pred interface{}, args ...interface{}) sq.SelectBuilder
}

func quaTen[T whereer](t T) T { return t } // muốn: cam/khac

type hop[T interface{ sq.Sqlizer }] struct{ v T } // muốn: cam/khac

func dau[T any](xs []T) T { return xs[0] }

type cap2[K comparable, V any] struct {
	k K
	v V
}

func chayZ(ctx context.Context, z sqlz) {
	_ = ctx
	_ = sq.Select("1").Where(z) // muốn: squirrel/hang
}

func G(x string, m map[string]any) sq.SelectBuilder {
	mm := map[string]interface{}{x: 1}
	b := sq.Select("1") // muốn: squirrel/hang
	b = b.Where(thanh[sq.NotEq](mm)) // muốn: cam/khac
	b = b.Where(thanhAny[sq.Eq](mm)) // muốn: cam/khac
	b = b.Where(thanhAny[eqAlias](mm)) // muốn: cam/khac
	b = b.Where(locTheo[sq.Eq](x)) // muốn: cam/khac
	_ = dau([]*sq.Eq{}) // muốn: cam/khac squirrel/khac
	_ = dau([][]sq.Sqlizer{}) // muốn: cam/khac
	_ = dau([]map[string]sq.And{}) // muốn: cam/khac
	_ = dau([]func(sq.Eq){}) // muốn: cam/khac squirrel/khac
	_ = dau([]chan sq.Sqlizer{}) // muốn: cam/khac
	_ = dau([]struct{ E sq.Eq }{}) // muốn: cam/khac squirrel/khac
	_ = dau([]interface{ M() sq.Sqlizer }{}) // muốn: cam/khac
	_ = dau([]cap2[string, sq.Sqlizer]{}) // muốn: cam/khac cam/khac
	var h hop[sqlz] // muốn: cam/khac
	_ = h
	_ = dau([]string{x})
	_ = dau([]cap2[string, int]{})
	e := sq.Eq{}
	maps.Copy(e, m) // muốn: squirrel/khac cam/khac
	return b
}
`,
		"internal/x/service.go": `package x

import "context"

func doi[T ~map[string]interface{}](m map[string]interface{}) any { return T(m) }

// R1, biến thể file ngoài: alias của store_dynamic.go làm đối số kiểu.
func Ngoai(ctx context.Context, x string) {
	chayZ(ctx, doi[eqAlias](map[string]interface{}{x: 1}).(sqlz)) // muốn: cam/khac
	_ = doi[map[string]interface{}](nil)
}
`,
	}
	facts := factsTrongBoNho(t, nguon)
	kiemMuon(t, nguon, facts)
	// Chốt "không xanh rỗng" của luật khởi tạo generic đếm mọi Info.Instances.
	if got := facts["internal/x/service.go"].SoKhoiTaoGeneric; got != 2 {
		t.Errorf("SoKhoiTaoGeneric của service.go = %d, muốn 2 (doi[eqAlias], doi[map…])", got)
	}
}

// TestVanPham_CamConcatExpr (phá luật sau đợt sửa review cuối 1c.1, góc 2):
// concatExpr của sq.ConcatExpr là []interface{} mà squirrel in NGUYÊN VĂN phần
// tử string. Kiểu nền trùng []interface{}, nên phần tử ghi được qua những
// đường luật không thấy: gán lại từ literal thường, chuyển kiểu hay gán ngầm
// sang []interface{}, &ce[i], copy, slices.Insert/Replace, hàm nhận []any. Vì
// vậy sq.ConcatExpr bị cấm hẳn trong store_dynamic.go, gọi hay lấy giá trị
// (cam). Ngoài store_dynamic.go nó đã là chỗ dùng squirrel.
func TestVanPham_CamConcatExpr(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import sq "github.com/Masterminds/squirrel"

var noi = sq.ConcatExpr // muốn: cam/khac squirrel/khac

func F(c string) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // muốn: cam/khac squirrel/hang
	loc = []interface{}{c}
	return sq.Select("1").Where(loc) // muốn: squirrel/hang
}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_MapSquirrel (review cuối 1c.1 C1): squirrel in KHOÁ của map
// squirrel (Eq, NotEq, Lt…) nguyên văn vào chữ SQL, và map là kiểu tham chiếu
// — ai cầm map đều ghi thêm khoá được. Giá trị map squirrel DÙNG ở đâu (đối số,
// phần tử, return, receiver ToSql, gán sang interface/field…) cũng phải SẠCH:
// literal, make, chuyển kiểu từ literal map, hay biến cục bộ mà mọi phép gán
// đều sạch — khoá thì xét ở từng chỗ ghi. Map squirrel lọt ra chỗ ghi khoá mà
// luật không thấy (hàm ngoài squirrel như maps.Copy, kiểu map thường) ⇒ khac.
// Ngoài store_dynamic.go, mọi chỗ dùng giá trị map squirrel là dung-squirrel.
func TestVanPham_MapSquirrel(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import (
	"maps"

	sq "github.com/Masterminds/squirrel"

	"m/internal/platform/pg"
)

type giu struct{ eq sq.Eq }

var eqGoc = sq.Eq{"a": 1} // muốn: squirrel/vanpham squirrel/hang

func cot(c string) string { return pg.IdentQuote("t", c) }

func taoEq() sq.Eq {
	return sq.Eq{cot("k"): 1} // muốn: squirrel/vanpham squirrel/vanpham
}

func chayEq(e sq.Eq) { _ = e }

func ghiBatKy(v any) { _ = v }

func taoConTro() *sq.Eq { return &sq.Eq{"a": 1} } // muốn: squirrel/hang squirrel/vanpham squirrel/vanpham

func G(c string, e sq.Eq, g giu, m map[string]any) {
	b := sq.Select(cot("id")) // muốn: squirrel/vanpham
	b = b.Where(sq.Eq{cot("a"): c}) // muốn: squirrel/vanpham squirrel/vanpham
	b = b.Where(sq.Eq{c: 1}) // muốn: squirrel/vanpham squirrel/khac
	b = b.Where(e) // muốn: squirrel/khac
	b = b.Where(g.eq) // muốn: squirrel/khac
	b = b.Where(eqGoc) // muốn: squirrel/khac
	b = b.Where(taoEq()) // muốn: squirrel/khac
	b = b.Where(sq.Eq(m)) // muốn: squirrel/khac
	b = b.Where(sq.Eq(map[string]any{cot("b"): 1, c: 2})) // muốn: squirrel/vanpham squirrel/vanpham squirrel/khac
	b = b.Where(sq.NotEq(sq.Eq{cot("c"): 1})) // muốn: squirrel/vanpham squirrel/vanpham
	e2 := make(sq.Eq)
	e2[cot("d")] = 1 // muốn: squirrel/vanpham
	e2[c] = 2 // muốn: squirrel/khac
	b = b.Where(e2) // muốn: squirrel/vanpham
	e3 := sq.Eq{}
	maps.Copy(e3, m) // muốn: squirrel/khac cam/khac
	b = b.Where(e3) // muốn: squirrel/vanpham
	var e4 sq.Eq = m
	b = b.Where(e4) // muốn: squirrel/khac
	e5 := e
	b = b.Where(e5) // muốn: squirrel/khac
	var pm map[string]any = e2 // muốn: squirrel/khac
	_ = pm
	pm2 := map[string]any(e2) // muốn: squirrel/khac
	_ = pm2
	var s sq.Sqlizer = e // muốn: squirrel/khac
	b = b.Where(s)
	dk := sq.And{e2, e} // muốn: squirrel/vanpham squirrel/khac
	dk = append(dk, sq.Eq(m)) // muốn: squirrel/khac
	b = b.Where(dk).Where(sq.Expr("?", e)) // muốn: squirrel/hang squirrel/khac
	_, _, _ = e.ToSql() // muốn: squirrel/khac
	_, _, _ = e2.ToSql() // muốn: squirrel/vanpham
	g.eq = e2 // muốn: squirrel/vanpham
	_ = len(e) + len(e2)
	for k := range e {
		_ = k
	}
	delete(e2, "x")
	if e == nil {
		return
	}
	// Con trỏ tới map squirrel (*sq.Eq cài ToSql, nên Where nhận): như chính
	// map — phải sạch ở mọi chỗ dùng; lọt ra hàm ngoài squirrel hay vào
	// interface (json.Unmarshal ghi khoá qua con trỏ) ⇒ khac. Literal tỉnh
	// lược &sq.Eq{…} trong []*sq.Eq{{…}}: khoá là chữ SQL.
	ds := []*sq.Eq{{c: 1}, {cot("e"): 2}} // muốn: squirrel/vanpham squirrel/vanpham squirrel/khac squirrel/vanpham
	b = b.Where(ds[0]) // muốn: squirrel/khac
	pe := new(sq.Eq)
	(*pe)[cot("f")] = 1 // muốn: squirrel/vanpham
	b = b.Where(pe) // muốn: squirrel/vanpham
	ghiBatKy(pe) // muốn: squirrel/khac
	var bk any = pe // muốn: squirrel/khac
	_ = bk
	pl := &sq.Eq{cot("g"): 1} // muốn: squirrel/vanpham squirrel/vanpham
	pp := pl
	b = b.Where(pp) // muốn: squirrel/vanpham
	*pe = e // muốn: squirrel/khac
	b = b.Where(taoConTro()) // muốn: squirrel/khac
	_ = b
}
`,
		"internal/x/service.go": `package x

import "maps"

func H(m map[string]any) {
	e := taoEq()
	maps.Copy(e, m) // muốn: dung-squirrel/khac cam/khac
	e[m["x"].(string)] = 1 // muốn: dung-squirrel/khac
	chayEq(e) // muốn: dung-squirrel/khac
	_ = len(e)
	ghiBatKy(taoConTro()) // muốn: dung-squirrel/khac
}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_VatChuaMapSquirrel (S32, lát 1c.2; khoảng trống (e) của
// ADR-004 §5): biểu thức có kiểu CHỨA map squirrel — qua con trỏ, phần tử
// slice/mảng/map/chan, field struct (kể cả qua kiểu có tên của module, lồng),
// chữ ký hàm — bị xét như chính map squirrel ở mọi chỗ lọt: đối số của
// hàm/method ngoài squirrel (json.Unmarshal, rows.Scan, hàm của module, giá
// trị hàm, builtin panic), chuyển (ngầm) sang interface hay tham số kiểu ⇒
// khac; ngoài store_dynamic.go ⇒ dung-squirrel. Truy cập phần tử, &x, gán vào
// biến/field kiểu vật chứa, phần tử của vật chứa khác, len/append/copy, range,
// channel kiểu vật chứa, đối số của squirrel, so với nil: không lọt. Sqlizer là
// interface, nên sq.And, append vào sq.And và []sq.Sqlizer không phải vật chứa.
func TestVanPham_VatChuaMapSquirrel(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import (
	"encoding/json"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"m/internal/platform/pg"
)

type locMap struct{ eq sq.Eq }

type bocLoc struct{ ds []locMap }

func cot(c string) string { return pg.IdentQuote("t", c) }

func ghiDs(p *[]sq.Eq) { _ = p }

func chung[T any](x T) T { return x }

func V(b []byte, rows pgx.Rows, anys []any, ch chan any, chDs chan []sq.Eq) sq.SelectBuilder {
	q := sq.Select(cot("id")) // muốn: squirrel/vanpham
	// Ba biến thể của tác tử phá luật: map sạch đặt vào vật chứa, decode vật
	// chứa, rồi dùng map gốc.
	m := sq.Eq{}
	ds := []sq.Eq{m} // muốn: squirrel/vanpham
	_ = json.Unmarshal(b, &ds) // muốn: squirrel/khac
	mang := [1]sq.Eq{m} // muốn: squirrel/vanpham
	_ = json.Unmarshal(b, &mang) // muốn: squirrel/khac
	loc := struct{ E sq.Eq }{E: m} // muốn: squirrel/vanpham
	_ = json.Unmarshal(b, &loc) // muốn: squirrel/khac
	q = q.Where(m) // muốn: squirrel/vanpham
	// Lồng qua kiểu có tên của module; các chỗ lọt khác.
	bl := bocLoc{ds: []locMap{{eq: m}}} // muốn: squirrel/vanpham
	_ = rows.Scan(&bl) // muốn: squirrel/khac
	ghiDs(&ds) // muốn: squirrel/khac
	var x any = &mang // muốn: squirrel/khac
	anys = append(anys, ds) // muốn: squirrel/khac
	_ = []any{loc} // muốn: squirrel/khac
	_ = map[any]int{&loc: 1} // muốn: squirrel/khac
	ch <- ds // muốn: squirrel/khac
	_ = any(ds) // muốn: squirrel/khac
	_ = chung(ds) // muốn: cam/khac squirrel/khac
	f := func() sq.Eq { return m } // muốn: squirrel/vanpham
	_ = json.Unmarshal(b, f) // muốn: squirrel/khac
	g := ghiDs
	g(&ds) // muốn: squirrel/khac
	if len(b) == 0 {
		panic(mang) // muốn: squirrel/khac
	}
	// Không lọt.
	p := &ds
	ds2 := append(*p, m) // muốn: squirrel/vanpham
	copy(ds2, ds)
	bl.ds = append(bl.ds, locMap{eq: m}) // muốn: squirrel/vanpham
	chDs <- ds2
	for range ds2 {
	}
	q = q.Where(sq.Expr("? = ?", len(ds), mang)) // muốn: squirrel/hang
	if ds == nil || x == nil {
		return q
	}
	// Ca âm của hợp đồng: Sqlizer là interface.
	dk := sq.And{sq.Eq{cot("a"): 1}} // muốn: squirrel/vanpham squirrel/vanpham
	dk = append(dk, sq.Eq{"b": 2}) // muốn: squirrel/hang squirrel/vanpham
	sz := []sq.Sqlizer{sq.Eq{cot("c"): 3}} // muốn: squirrel/vanpham squirrel/vanpham
	return q.Where(dk).Where(sq.And(sz))
}
`,
		"internal/x/service.go": `package x

import "encoding/json"

func W(b []byte, l locMap) any {
	_ = json.Unmarshal(b, &l) // muốn: dung-squirrel/khac
	return l // muốn: dung-squirrel/khac
}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_BiDanhVaHamKhacFile khoá các đường lọt của văn phạm xuất xứ mà
// review cuối 1c.1 chỉ ra (C3, M3, minor Task 2), đo tại sink:
//   - hàm không export chỉ được nhận khi KHAI TRONG store_dynamic.go (C3):
//     so-huu-dong quét được mọi hằng của chữ SQL;
//   - hàm có kết quả đặt tên mà thân có defer hay hàm lồng: defer sửa kết quả
//     SAU return (M3a) ⇒ không phải chữ SQL;
//   - mảng như slice: ghi phần tử là một nguồn, a[i] đọc phần tử (M3b);
//   - ghi qua chỉ số lồng x[i][j] = v hạ biến gốc (M3c);
//   - slice/mảng cục bộ lộ ra ngoài bí danh — y := x, x[a:b], &x/&x[i],
//     append(x, …) gán sang biến khác, truyền cho hàm không phải squirrel hay
//     pg.IdentQuote, làm phần tử, return từ hàm lồng — hạ về không phải chữ
//     SQL (minor Task 2); copy(dst, src) là ghi phần tử của src vào dst.
func TestVanPham_BiDanhVaHamKhacFile(t *testing.T) {
	nguon := map[string]string{
		"internal/x/store_dynamic.go": `package x

import (
	"context"

	"m/internal/platform/pg"
)

type db interface {
	Query(ctx context.Context, sql string, args ...any) error
}

func cot(c string) string { return pg.IdentQuote("t", c) }

func cotLa(c string) (s string) {
	defer func() { s = c }()
	return ""
}

func cotTen(c string) (s string) {
	return cot(c)
}

func cotHoan(c string) (s string) {
	defer ghiLai(&s, c)
	return cot("a")
}

func ghiLai(p *string, c string) { *p = c }

func ghiVao(xs []string, c string) { xs[0] = c }

func F(ctx context.Context, d db, c string) {
	d.Query(ctx, cot("a")) // muốn: sink/vanpham
	d.Query(ctx, hangKhac()) // muốn: sink/khac
	d.Query(ctx, cotLa(c)) // muốn: sink/khac
	d.Query(ctx, cotTen("x")) // muốn: sink/vanpham
	d.Query(ctx, cotHoan(c)) // muốn: sink/khac

	cols := []string{cot("a")}
	alias := cols
	alias[0] = c
	d.Query(ctx, cols[0]) // muốn: sink/khac

	cols2 := make([]string, 1)
	copy(cols2, []string{c})
	d.Query(ctx, cols2[0]) // muốn: sink/khac

	cols3 := make([]string, 1)
	copy(cols3, []string{cot("b")})
	d.Query(ctx, cols3[0]) // muốn: sink/vanpham

	var a [1]string
	a[0] = c
	for _, v := range a {
		d.Query(ctx, v) // muốn: sink/khac
	}

	b2 := [2]string{cot("a"), cot("b")}
	d.Query(ctx, b2[1]) // muốn: sink/vanpham

	var xs [][]string
	xs = append(xs, []string{cot("a")})
	xs[0][0] = c
	d.Query(ctx, xs[0][0]) // muốn: sink/khac

	var ys [][]string
	ys = append(ys, []string{cot("a")})
	d.Query(ctx, ys[0][0]) // muốn: sink/vanpham

	zs := []string{cot("a")}
	ws := zs[0:1]
	ws[0] = c
	d.Query(ctx, zs[0]) // muốn: sink/khac

	us := []string{cot("a")}
	ghiVao(us, c)
	d.Query(ctx, us[0]) // muốn: sink/khac

	vs := []string{cot("a")}
	vs = append(vs, cot("b"))
	for i := range vs {
		d.Query(ctx, vs[i]) // muốn: sink/vanpham
	}
	d.Query(ctx, pg.IdentQuote(vs...)) // muốn: sink/vanpham
	d.Query(ctx, vs[len(vs)-1]) // muốn: sink/vanpham

	ts := []string{cot("a")}
	ts2 := append(ts, c)
	_ = ts2
	d.Query(ctx, ts[0]) // muốn: sink/khac

	var p [1]string
	pp := &p[0]
	*pp = c
	d.Query(ctx, p[0]) // muốn: sink/khac

	qs := []string{cot("a")}
	nhom := [][]string{qs}
	nhom[0][0] = c
	d.Query(ctx, qs[0]) // muốn: sink/khac

	rs := []string{cot("a")}
	lay := func() []string { return rs }
	lay()[0] = c
	d.Query(ctx, rs[0]) // muốn: sink/khac
	d.Query(ctx, cotDs()[0]) // muốn: sink/vanpham
}

func cotDs() []string {
	ds := []string{cot("a")}
	return ds
}
`,
		"internal/x/hang.go": `package x

func hangKhac() string { return "SELECT 1" }
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_TruongSink (review cuối 1c.1 M4): field mà pgx gửi thẳng làm
// chữ SQL — pgx.QueuedQuery.SQL (Batch.QueuedQueries rồi SendBatch), và
// thông điệp giao thức pgproto3.Parse.Query, pgproto3.Query.String — là sink
// như tham số sql của Query/Exec: trong composite literal (có khoá hay theo vị
// trí), phép gán vào field (=, +=), và lấy địa chỉ field (ghi qua con trỏ
// không kiểm được).
func TestVanPham_TruongSink(t *testing.T) {
	nguon := map[string]string{
		"internal/x/service.go": `package x

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
)

func B(c string) {
	b := &pgx.Batch{}
	b.QueuedQueries = append(b.QueuedQueries, &pgx.QueuedQuery{SQL: c}) // muốn: sink/khac
	b.QueuedQueries = append(b.QueuedQueries, &pgx.QueuedQuery{SQL: "SELECT 1"}) // muốn: sink/hang
	q := &pgx.QueuedQuery{}
	q.SQL = c // muốn: sink/khac
	q.SQL = "SELECT 2" // muốn: sink/hang
	q.SQL += "x" // muốn: sink/khac
	p := &q.SQL // muốn: sink/khac
	_ = p
	_ = pgx.QueuedQuery{Arguments: []any{c}}
	_ = &pgproto3.Parse{Name: "a", Query: c} // muốn: sink/khac
	_ = pgproto3.Query{c} // muốn: sink/khac
	_ = pgproto3.Query{String: "SELECT 3"} // muốn: sink/hang
}

// pgx.TxOptions: BeginTx chạy nguyên văn BeginQuery, hay "begin isolation level
// " + IsoLevel + AccessMode + DeferrableMode; Commit chạy CommitQuery (tx.go).
func T(muc, cau string) {
	_ = pgx.TxOptions{IsoLevel: pgx.Serializable} // muốn: sink/hang
	_ = pgx.TxOptions{IsoLevel: pgx.TxIsoLevel(muc)} // muốn: sink/khac
	_ = pgx.TxOptions{BeginQuery: "BEGIN; " + cau} // muốn: sink/khac
	_ = pgx.TxOptions{pgx.Serializable, "read write", "deferrable", "", cau} // muốn: sink/hang sink/hang sink/hang sink/hang sink/khac
	var o pgx.TxOptions
	o.CommitQuery = cau // muốn: sink/khac
	o.AccessMode = "read only" // muốn: sink/hang
	p := &o.DeferrableMode // muốn: sink/khac
	_ = p
}

// Literal tỉnh lược &T trong slice/map con trỏ (gofmt -s tự viết lại
// &T{…} thành {…}): kiểu của literal là *T.
func E(c string) {
	_ = []*pgx.QueuedQuery{{SQL: c}} // muốn: sink/khac
	_ = []*pgx.QueuedQuery{{SQL: "SELECT 4"}} // muốn: sink/hang
	_ = map[string]*pgproto3.Parse{"p": {Query: c}} // muốn: sink/khac
	_ = []*pgproto3.Query{{c}} // muốn: sink/khac
	_ = []*pgx.TxOptions{{BeginQuery: c}} // muốn: sink/khac
}
`,
		"internal/x/store_dynamic.go": `package x

import (
	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"
)

func D() {
	sql, args, _ := sq.Select("a").ToSql() // muốn: squirrel/hang
	_ = &pgx.QueuedQuery{SQL: sql, Arguments: args} // muốn: sink/tosql
}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_CamGhiNgoaiTamLuat (phá luật góc 3): những đường ghi chữ SQL
// vào field sink hay vào đường dây mà luật không thấy, cấm hẳn (cam):
//   - giao thức thô của pgconn — PgConn.Frontend (gửi pgproto3 tự dựng, kể cả
//     kiểu tự cài FrontendMessage), PgConn.Conn (net.Conn), PgConn.Hijack —
//     gọi hay lấy giá trị, kể cả qua interface tự khai khớp;
//   - kiểu struct (có tên hay không) trùng cấu trúc một kiểu có field sink
//     (pgproto3.Query/Parse, pgx.TxOptions): gán hay chuyển kiểu sang kiểu
//     sink chép field mà luật không thấy; chuyển kiểu sang kiểu sink từ kiểu
//     khác;
//   - Decode/Unmarshal* của kiểu sink (ghi field từ byte);
//   - giá trị chứa kiểu sink qua con trỏ/slice/map (callee ghi được field)
//     truyền cho hàm ngoài module và ngoài pgx (json.Unmarshal…), hàm qua
//     interface hay giá trị hàm, tham số interface hay tham số kiểu, hay
//     chuyển (ngầm) sang interface. Hàm của module nhận đúng kiểu thì luật
//     thấy mọi chỗ ghi bên trong: qua.
func TestVanPham_CamGhiNgoaiTamLuat(t *testing.T) {
	nguon := map[string]string{
		"internal/x/service.go": `package x

import (
	"context"
	"encoding/json"
	"net"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
)

type cauTho struct{ String string } // muốn: cam/khac

type tuyChon struct { // muốn: cam/khac
	IsoLevel       pgx.TxIsoLevel
	AccessMode     pgx.TxAccessMode
	DeferrableMode pgx.TxDeferrableMode
	BeginQuery     string
	CommitQuery    string
}

type khacHinh struct{ String, Them string }

type giaoThuc interface {
	Frontend() *pgproto3.Frontend
}

func luuLai(q *pgx.QueuedQuery) { _ = q }

// Kiểu đệ quy lẫn nhau chứa kiểu sink: xét *vongQ trước thì (vongP, qua
// con trỏ) bị cắt vòng giữa chừng — bộ nhớ đệm không được giữ kết quả đó.
type vongP struct{ Q *vongQ }

type vongQ struct {
	P vongP
	S pgx.QueuedQuery
}

func R(rows pgx.Rows, q *pgx.QueuedQuery, q2 *vongQ, pp *vongP, body []byte) {
	_ = rows.Scan(q) // muốn: cam/khac
	_ = json.Unmarshal(body, q2) // muốn: cam/khac
	_ = json.Unmarshal(body, pp) // muốn: cam/khac
	_ = (*pgx.QueuedQuery)(nil)
}

func chung[T any](x T) { _ = x }

func P(ctx context.Context, c *pgx.Conn, pc *pgconn.PgConn, g giaoThuc, body []byte, q string) {
	f := pc.Frontend() // muốn: cam/khac
	_ = c.PgConn().Conn() // muốn: cam/khac
	_, _ = pc.Hijack() // muốn: cam/khac
	_ = g.Frontend() // muốn: cam/khac
	h := pc.Frontend // muốn: cam/khac
	_ = h
	m := pgproto3.Query(cauTho{String: q}) // muốn: cam/khac
	f.Send(&m)
	_ = pgproto3.Query(pgproto3.Query{String: "SELECT 1"}) // muốn: sink/hang
	m2 := &pgproto3.Query{}
	_ = m2.Decode([]byte(q)) // muốn: cam/khac
	var an struct{ String string } = cauTho{} // muốn: cam/khac
	_ = an
	b := &pgx.Batch{}
	qq := b.Queue("SELECT 1") // muốn: sink/hang
	_ = json.Unmarshal(body, qq) // muốn: cam/khac
	_ = json.Unmarshal(body, b) // muốn: cam/khac
	var o pgx.TxOptions
	_ = json.Unmarshal(body, &o) // muốn: cam/khac
	var bk any = qq // muốn: cam/khac
	_ = bk
	luuLai(qq)
	chung(qq) // muốn: cam/khac
	ghi := json.Unmarshal
	_ = ghi(body, qq) // muốn: cam/khac
	_ = khacHinh{}
	_ = tuyChon{}
}

// Hook transport của pgconn.Config trao net.Conn cho code tự viết: bọc Write
// là sửa được byte giao thức (kể cả chữ SQL) sau mọi sink.
func K(cfg *pgconn.Config, boc func(net.Conn) net.Conn) {
	cfg.Host = "db"
	cfg.AfterNetConnect = func(c net.Conn) (net.Conn, error) { return boc(c), nil } // muốn: cam/khac
	_ = pgconn.Config{DialFunc: nil} // muốn: cam/khac
	p := &cfg.BuildFrontend // muốn: cam/khac
	_ = p
}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestVanPham_CopyFrom (phá luật góc 3): CopyFrom của pgx (Conn, Tx, pgxpool)
// chạy "copy <tableName> ( <columnNames> ) from stdin binary" — định danh đã
// quote nên không phải injection, nhưng bảng và cột là chữ SQL do bên gọi
// chọn: như tham số sql của sink, phải là literal toàn hằng
// (pgx.Identifier{"schema", "bảng"}, []string{"cột", …}, nil), kể cả gọi qua
// interface tự khai khớp; lấy giá trị method CopyFrom cũng đỏ. Ở
// store_dynamic.go, CopyFrom còn là GoiGhi (INSERT) của so-huu-dong
// (TestHangSQL_GopVaDichGhi).
func TestVanPham_CopyFrom(t *testing.T) {
	nguon := map[string]string{
		"internal/x/service.go": `package x

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type napDuLieu interface {
	CopyFrom(ctx context.Context, tableName pgx.Identifier, columnNames []string, rowSrc pgx.CopyFromSource) (int64, error)
}

const schemaSP = "catalog"

func C(ctx context.Context, c *pgx.Conn, n napDuLieu, bang, cot string, rows [][]any) {
	_, _ = c.CopyFrom(ctx, pgx.Identifier{schemaSP, "products"}, []string{"id", "name"}, pgx.CopyFromRows(rows)) // muốn: sink/hang sink/hang
	_, _ = c.CopyFrom(ctx, pgx.Identifier{bang}, []string{cot}, pgx.CopyFromRows(rows)) // muốn: sink/khac sink/khac
	id := pgx.Identifier{"catalog", "products"}
	_, _ = c.CopyFrom(ctx, id, nil, pgx.CopyFromRows(rows)) // muốn: sink/khac sink/hang
	_, _ = n.CopyFrom(ctx, pgx.Identifier{"catalog", bang}, []string{"id"}, pgx.CopyFromRows(rows)) // muốn: sink/khac sink/hang
	f := c.CopyFrom // muốn: sink/khac
	_ = f
}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
}

// TestHangSQL_GopVaDichGhi khoá dữ kiện của so-huu-dong (review cuối 1c.1
// M1, M2; phá luật sau đợt sửa, góc 3): hằng ghép từ nhiều mảnh pg.IdentQuote
// bằng + được gộp thành một HangSQL; pg.IdentQuote có đối số không phải hằng
// cho các đoạn hằng liền nhau, có dấu chấm ở phía còn thiếu (`"catalog".` —
// so-huu-dong đỏ khi thiếu tên bảng sau schema), và đối số hằng đã vào đoạn
// thì không lặp lại riêng; biến cục bộ, hàm không export khai trong file và
// slice trải vào pg.IdentQuote mà mọi nguồn là hằng được GẬP (mọi giá trị
// có thể, += thì không); hằng ở vị trí bind của squirrel và sink (giá trị,
// không phải chữ SQL) bị bỏ; đích ghi đổi qua DeleteBuilder.From,
// InsertBuilder.Into, UpdateBuilder.Table là GoiGhi, tên bảng gập được. Hằng
// ở đầu đối số của SelectBuilder.From/Join (squirrel in "FROM "/"JOIN " ngay
// trước) là ViTriBang (S32): mảnh gập được ở vế trái cùng, cũng là HangSQL.
func TestHangSQL_GopVaDichGhi(t *testing.T) {
	const rel = "internal/x/store_dynamic.go"
	nguon := `package x

import (
	"context"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"m/internal/platform/pg"
)

type db interface {
	Query(ctx context.Context, sql string, args ...any) error
}

func schemaKho() string { return "catalog" } // H

func bangKho() string { return "inventories" } // I

func F(ctx context.Context, d db, cn *pgx.Conn, t, c string, n int) {
	_ = sq.Select("1").From(pg.IdentQuote("catalog") + "." + pg.IdentQuote("inventories")) // A
	_ = pg.IdentQuote("catalog", "product_reviews", c) // B
	_ = pg.IdentQuote("catalog", t) // C
	_ = pg.IdentQuote(t, "inventories") // D
	_ = sq.Delete(pg.IdentQuote("catalog", "product_reviews")).From(pg.IdentQuote("catalog", "product_skus")) // E
	_ = sq.InsertBuilder{}.Into(pg.IdentQuote("catalog", "product_skus")) // F
	_ = sq.Update("catalog.products").Table("catalog.inventories") // G
	sc, bg := pg.IdentQuote("catalog"), pg.IdentQuote("inventories") // J
	_ = sq.Select("1").From(sc + "." + bg) // K
	phan := []string{"catalog", "inventories"} // L
	_ = pg.IdentQuote(phan...) // M
	xoa, tu := "DELETE", " FROM " // N
	_ = sq.Expr(xoa+tu+sc+"."+bg+" WHERE id = ?", c) // O
	_ = pg.IdentQuote(schemaKho(), bangKho()) // P
	a, b := "cata", "log" // Q
	_ = pg.IdentQuote(a+b, "products") // R
	huong := " DESC" // S
	if n > 0 {
		huong = " ASC" // T
	}
	_ = sq.Select("1").OrderBy(pg.IdentQuote(c) + huong) // U
	s := "SELECT 1" // V
	s += " FROM catalog.products" // W
	_ = sq.Expr(s) // X
	_ = sq.Expr("status = ?", "DELETE") // Y
	_ = sq.Eq{"kind": "catalog.inventories"} // Z
	_ = d.Query(ctx, "SELECT 2", "catalog") // Z2
	dich := pg.IdentQuote("catalog", "product_skus") // Z3
	_ = sq.Delete(dich) // Z4
	_, _ = cn.CopyFrom(ctx, pgx.Identifier{"catalog", "products"}, []string{"search", "inventories"}, nil) // Z5
	_, _ = cn.CopyFrom(ctx, pgx.Identifier{"catalog", t}, []string{"id"}, nil) // Z6
	_ = sq.Select("1").From("o").Join(pg.IdentQuote("catalog", "products") + " p ON p.id = o.id") // Z7
	_ = sq.Select("1").From("inventories i " + c).Join(pg.IdentQuote("catalog", t) + " x") // Z8
	_ = sq.Select("1").From(bg + " b") // Z9
}
`
	dong := func(nhan string) string {
		for i, l := range strings.Split(nguon, "\n") {
			if strings.HasSuffix(l, "// "+nhan) {
				return strconv.Itoa(i + 1)
			}
		}
		t.Fatalf("không có dòng %s", nhan)
		return ""
	}
	f := factsTrongBoNho(t, map[string]string{rel: nguon})[rel]
	var hang, ghi, viTri []string
	for _, h := range f.HangSQL {
		hang = append(hang, strconv.Itoa(h.Dong)+" "+h.GiaTri)
	}
	for _, h := range f.ViTriBang {
		viTri = append(viTri, strconv.Itoa(h.Dong)+" "+h.GiaTri)
	}
	for _, g := range f.GoiGhi {
		ghi = append(ghi, strconv.Itoa(g.Dong)+" "+g.Ham+" "+g.Bang)
	}
	slices.Sort(hang)
	slices.Sort(ghi)
	slices.Sort(viTri)
	muonHang := []string{
		dong("A") + " 1", dong("A") + ` "catalog"."inventories"`,
		dong("B") + ` "catalog"."product_reviews".`,
		dong("C") + ` "catalog".`,
		dong("D") + ` ."inventories"`,
		dong("E") + ` "catalog"."product_reviews"`, dong("E") + ` "catalog"."product_skus"`,
		dong("F") + ` "catalog"."product_skus"`,
		dong("G") + " catalog.inventories", dong("G") + " catalog.products",
		dong("H") + " catalog", dong("I") + " inventories",
		dong("J") + ` "catalog"`, dong("J") + ` "inventories"`,
		dong("K") + " 1", dong("K") + ` "catalog"."inventories"`,
		dong("L") + " catalog", dong("L") + " inventories",
		dong("M") + ` "catalog"."inventories"`,
		dong("N") + " DELETE", dong("N") + "  FROM ",
		dong("O") + ` DELETE FROM "catalog"."inventories" WHERE id = ?`,
		dong("P") + ` "catalog"."inventories"`,
		dong("Q") + " cata", dong("Q") + " log",
		dong("R") + ` "catalog"."products"`,
		dong("S") + "  DESC", dong("T") + "  ASC",
		dong("U") + " 1", dong("U") + "  ASC", dong("U") + "  DESC",
		dong("V") + " SELECT 1", dong("W") + "  FROM catalog.products",
		dong("Y") + " status = ?",
		dong("Z") + " kind",
		dong("Z2") + " SELECT 2",
		dong("Z3") + ` "catalog"."product_skus"`, dong("Z4") + ` "catalog"."product_skus"`,
		dong("Z5") + ` "catalog"."products"`, dong("Z6") + ` "catalog".`,
		dong("Z7") + " 1", dong("Z7") + " o", dong("Z7") + ` "catalog"."products" p ON p.id = o.id`,
		dong("Z8") + " 1", dong("Z8") + " inventories i ", dong("Z8") + ` "catalog".`, dong("Z8") + "  x",
		dong("Z9") + " 1", dong("Z9") + ` "inventories" b`,
	}
	muonGhi := []string{
		dong("E") + ` Delete "catalog"."product_reviews"`, dong("E") + ` DeleteBuilder.From "catalog"."product_skus"`,
		dong("F") + ` InsertBuilder.Into "catalog"."product_skus"`,
		dong("G") + " Update catalog.products", dong("G") + " UpdateBuilder.Table catalog.inventories",
		dong("Z4") + ` Delete "catalog"."product_skus"`,
		dong("Z5") + ` CopyFrom "catalog"."products"`, dong("Z6") + " CopyFrom ",
	}
	muonViTri := []string{
		dong("A") + ` "catalog"."inventories"`, dong("K") + ` "catalog"."inventories"`,
		dong("Z7") + " o", dong("Z7") + ` "catalog"."products" p ON p.id = o.id`,
		dong("Z8") + " inventories i ", dong("Z9") + ` "inventories" b`,
	}
	slices.Sort(muonHang)
	slices.Sort(muonGhi)
	slices.Sort(muonViTri)
	if !slices.Equal(hang, muonHang) {
		t.Errorf("HangSQL:\n  %s\nmuốn:\n  %s", strings.Join(hang, "\n  "), strings.Join(muonHang, "\n  "))
	}
	if !slices.Equal(ghi, muonGhi) {
		t.Errorf("GoiGhi:\n  %s\nmuốn:\n  %s", strings.Join(ghi, "\n  "), strings.Join(muonGhi, "\n  "))
	}
	if !slices.Equal(viTri, muonViTri) {
		t.Errorf("ViTriBang:\n  %s\nmuốn:\n  %s", strings.Join(viTri, "\n  "), strings.Join(muonViTri, "\n  "))
	}
}

// TestVanPham_GoiQuaInterface: gọi method qua interface hay ràng buộc kiểu TỰ
// KHAI giấu kiểu thật khỏi go/types — func them[B interface{ Where(interface{},
// ...interface{}) B }](b B, x string) B { return b.Where(x) } gọi
// SelectBuilder.Where của squirrel ở file không import squirrel; interface
// cục bộ Prepare/Queue gọi sink của pgx. Method của interface/ràng buộc (không
// thuộc squirrel, pgx, database/sql) KHỚP tên và ĐÚNG tham số (kết quả trùng
// hay là tham số kiểu) một method của squirrel hay một sink ⇒ xét như chính
// method đó; lấy giá trị method sink cũng vậy (q := s.db.Exec).
func TestVanPham_GoiQuaInterface(t *testing.T) {
	nguon := map[string]string{
		"internal/x/service.go": `package x

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type chuanBi interface {
	Prepare(context.Context, string, string) (*pgx.StatementDescription, error)
}

type hangDoi interface {
	Queue(string, ...any) *pgx.QueuedQuery
}

type khongKhop interface {
	Queue(string) *pgx.QueuedQuery
}

func them[B interface{ Where(interface{}, ...interface{}) B }](b B, x string) B {
	return b.Where(x) // muốn: dung-squirrel/khac
}

func S(ctx context.Context, c *pgx.Conn, bt *pgx.Batch, k khongKhop, x string) {
	var p chuanBi = c
	_, _ = p.Prepare(ctx, "a", x) // muốn: sink/khac
	// *pgx.Batch vào interface: bên cầm interface (json.Unmarshal…) ghi được
	// QueuedQueries — cam (TestVanPham_CamGhiNgoaiTamLuat).
	var h hangDoi = bt // muốn: cam/khac
	_ = h.Queue(x) // muốn: sink/khac
	_ = h.Queue("SELECT 1") // muốn: sink/hang
	_ = k.Queue(x)
	f := bt.Queue // muốn: sink/khac
	_ = f
	b := cauGoc()
	b = them(b, x) // muốn: cam/khac
	_ = b
}
`,
		"internal/x/store_dynamic.go": `package x

import sq "github.com/Masterminds/squirrel"

type whereer interface {
	Where(pred interface{}, args ...interface{}) sq.SelectBuilder
}

func cauGoc() sq.SelectBuilder { return sq.Select("a") } // muốn: squirrel/hang

func D(b sq.SelectBuilder, x string) sq.SelectBuilder {
	var w whereer = b
	b = w.Where(x) // muốn: squirrel/khac
	b = w.Where("a = 1", x) // muốn: squirrel/hang
	g := w.Where // muốn: squirrel/khac
	_ = g
	return b
}
`,
	}
	kiemMuon(t, nguon, factsTrongBoNho(t, nguon))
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
		"internal/catalog/product/store_dynamic.go:33 squirrel vanpham SelectBuilder.Where",
		"internal/catalog/product/store_dynamic.go:33 squirrel vanpham squirrel.Eq (khoá)",
		"internal/catalog/product/store_dynamic.go:34 squirrel vanpham squirrel.Expr",
		"internal/catalog/product/store_dynamic.go:35 squirrel khac squirrel.Expr",
		"internal/catalog/product/store_dynamic.go:36 squirrel khac squirrel.Eq (khoá)",
		"internal/catalog/product/store_dynamic.go:36 squirrel vanpham SelectBuilder.Where",
		"internal/catalog/product/store_dynamic.go:37 squirrel khac SelectBuilder.Where",
		"internal/catalog/product/store_dynamic.go:38 squirrel khac SelectBuilder.OrderBy",
		"internal/catalog/product/store_dynamic.go:39 squirrel vanpham SelectBuilder.OrderBy",
		"internal/catalog/product/store_dynamic.go:40 limit khac SelectBuilder.Limit",
		"internal/catalog/product/store_dynamic.go:41 squirrel hang SelectBuilder.Suffix",
		"internal/catalog/product/store_dynamic.go:46 sink tosql pool.Query",
		"internal/catalog/product/store_dynamic.go:49 sink khac pool.Query",
		"internal/trading/cart/store_dynamic.go:13 squirrel hang squirrel.Select",
		"internal/trading/cart/store_dynamic.go:14 squirrel vanpham SelectBuilder.From",
		"internal/trading/cart/store_dynamic.go:15 squirrel vanpham SelectBuilder.Where",
		"internal/trading/cart/store_dynamic.go:15 squirrel vanpham squirrel.Eq (khoá)",
		"internal/trading/cart/store_dynamic.go:20 sink tosql pool.Query",
		"internal/trading/cart/store_dynamic.go:27 squirrel hang squirrel.Delete",
		"internal/trading/cart/store_dynamic.go:27 squirrel vanpham DeleteBuilder.Where",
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

// ---- đột biến của reviewer, trên đĩa ----

// reDo: chú thích kỳ vọng ở cuối dòng mã nguồn của kichBanTrenDia, vd
// `// ĐỎ(L6-sql×2, so-huu-dong)`.
var reDo = regexp.MustCompile(`// ĐỎ\(([^)]*)\)`)

// kichBanTrenDia dựng module tạm với pgx, squirrel và google/uuid THẬT
// (modTamCoPgx) cùng pg.IdentQuote thật, ghi files (ký tự "‵" thay cho dấu
// backtick), rồi chạy KiemTra (policy ADR-004, không ngoại lệ) và
// kiemSoHuuDong trên db/schema.sql + db/ownership.yaml THẬT. Dòng mang chú
// thích `// ĐỎ(<luật>[×n], …)` phải có ĐÚNG n vi phạm của mỗi luật đó; mọi
// dòng khác không có vi phạm nào. Trả Repo đã nạp và mọi vi phạm (dạng chuỗi).
// Đặt IN_VI_PHAM=1 để in mọi vi phạm kể cả khi khớp (go test -v).
func kichBanTrenDia(t *testing.T, files map[string]string) (Repo, []string) {
	t.Helper()
	goc, viet := modTamCoPgx(t)
	viet("internal/platform/pg/ident.go", `package pg

import "github.com/jackc/pgx/v5"

func IdentQuote(parts ...string) string { return pgx.Identifier(parts).Sanitize() }
`)
	nguon := map[string]string{}
	for rel, src := range files {
		nguon[rel] = strings.ReplaceAll(src, "‵", "`")
		viet(rel, nguon[rel])
	}
	r, loiNap, err := napRepo(goc)
	if err != nil {
		t.Fatal(err)
	}
	if len(loiNap) > 0 {
		t.Fatalf("fixture phải là Go hợp lệ, loader báo: %v", loiNap)
	}
	s, f, _ := napThat(t)
	loiDong, _ := kiemSoHuuDong(s, f, r.Files)

	co, tatCa := map[string][]string{}, []string{}
	ghi := func(rel string, dong int, luat, chiTiet string) {
		k := rel + ":" + strconv.Itoa(dong)
		co[k] = append(co[k], luat)
		tatCa = append(tatCa, k+" ["+luat+"] "+chiTiet)
	}
	for _, v := range KiemTra(r, Policy{Contexts: contextADR004, DAG: dagADR004}) {
		dong := 0
		if so, _, ok := strings.Cut(strings.TrimPrefix(v.ChiTiet, "dòng "), ":"); ok && strings.HasPrefix(v.ChiTiet, "dòng ") {
			dong, _ = strconv.Atoi(so)
		} else if imp, _, ok := strings.Cut(strings.TrimPrefix(v.ChiTiet, "import "), " "); ok && strings.HasPrefix(v.ChiTiet, "import ") {
			for i, l := range strings.Split(nguon[v.ChoNao], "\n") {
				if strings.Contains(l, imp) {
					dong = i + 1
				}
			}
		}
		ghi(v.ChoNao, dong, v.Luat, v.ChiTiet)
	}
	for _, l := range loiDong {
		rel, sau, _ := strings.Cut(l, ":")
		dong := 0
		if so, _, ok := strings.Cut(sau, ":"); ok {
			dong, _ = strconv.Atoi(so)
		}
		ghi(rel, dong, "so-huu-dong", l)
	}

	muon := map[string][]string{}
	for rel, src := range nguon {
		for i, l := range strings.Split(src, "\n") {
			m := reDo.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			for _, phan := range strings.Split(m[1], ",") {
				luat, so, coSo := strings.Cut(strings.TrimSpace(phan), "×")
				n := 1
				if coSo {
					n, _ = strconv.Atoi(so)
				}
				k := rel + ":" + strconv.Itoa(i+1)
				muon[k] = append(muon[k], slices.Repeat([]string{luat}, n)...)
			}
		}
	}
	khoa := slices.Collect(maps.Keys(muon))
	for k := range co {
		slices.Sort(co[k])
		if _, da := muon[k]; !da {
			khoa = append(khoa, k)
		}
	}
	slices.Sort(khoa)
	sai := false
	for _, k := range khoa {
		slices.Sort(muon[k])
		if !slices.Equal(co[k], muon[k]) {
			sai = true
			t.Errorf("%s: vi phạm %v, muốn %v", k, co[k], muon[k])
		}
	}
	slices.Sort(tatCa)
	if os.Getenv("IN_VI_PHAM") != "" {
		t.Logf("VI PHẠM:\n  %s", strings.Join(tatCa, "\n  "))
	}
	if sai {
		t.Logf("mọi vi phạm:\n  %s", strings.Join(tatCa, "\n  "))
	}
	return r, tatCa
}

// Mã nguồn dùng chung của các kịch bản đột biến: bản thu gọn của
// internal/platform/pagination/store_dynamic.go và
// internal/catalog/review/store_dynamic.go THẬT (lúc review cuối 1c.1,
// 8aac3be), chỗ reviewer đã chạy đột biến. Bản thật phải xanh; mỗi đột biến
// là một file hay một khối nối thêm, giữ nguyên văn như reviewer viết.
const (
	nguonPaginationThat = `package pagination

import (
	"strings"

	sq "github.com/Masterminds/squirrel"

	"example.com/tmp/internal/platform/pg"
)

type CotSapXep struct {
	Cot  string
	Giam bool
}

func KeysetPrisma(bang string, thuTu []CotSapXep, cursorID string) sq.Sqlizer {
	kiemDauVao(bang, thuTu)
	cuoi := len(thuTu) - 1
	hoac := make(sq.Or, 0, len(thuTu))
	for k := cuoi; k >= 0; k-- {
		va := make(sq.And, 0, k+1)
		for i := 0; i < k; i++ {
			va = append(va, soVoiMoc(bang, thuTu[i], soBang, cursorID))
		}
		phep := soQua
		if k == cuoi {
			phep = soQuaHoacBang
		}
		va = append(va, soVoiMoc(bang, thuTu[k], phep, cursorID))
		hoac = append(hoac, va)
	}
	return hoac
}

type phepSo int

const (
	soBang phepSo = iota
	soQua
	soQuaHoacBang
)

func toanTu(c CotSapXep, p phepSo) string {
	switch {
	case p == soBang:
		return " = "
	case p == soQua && c.Giam:
		return " < "
	case p == soQua:
		return " > "
	case c.Giam:
		return " <= "
	default:
		return " >= "
	}
}

func soVoiMoc(bang string, c CotSapXep, p phepSo, cursorID string) sq.Sqlizer {
	cot := cotDu(bang, c.Cot)
	return sq.Expr(cot+toanTu(c, p)+"(SELECT "+cot+" FROM "+bangDu(bang)+" WHERE ("+cotDu(bang, "id")+
		") = (?::text::uuid))", cursorID)
}

func bangDu(bang string) string {
	return pg.IdentQuote(strings.Split(bang, ".")...)
}

func cotDu(bang, cot string) string {
	return pg.IdentQuote(append(strings.Split(bang, "."), cot)...)
}

func kiemDauVao(bang string, thuTu []CotSapXep) {
	if phan := strings.Split(bang, "."); len(phan) != 2 || phan[0] == "" || phan[1] == "" {
		panic("pagination.KeysetPrisma: bang phải có dạng schema.bảng")
	}
	if len(thuTu) == 0 || thuTu[len(thuTu)-1].Cot != "id" {
		panic("pagination.KeysetPrisma: thuTu phải kết thúc bằng cột id")
	}
}
`
	nguonReviewDto = `package review

type BoLoc struct {
	Rating   int
	HasMedia bool
	HasReply bool
	Sort     string
	Cursor   string
	Limit    int
}
`
	nguonReviewDongThat = `package review

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/tmp/internal/platform/pagination"
	"example.com/tmp/internal/platform/pg"
)

const (
	schemaReview  = "catalog"
	tenBangReview = "product_reviews"
	bangReview    = schemaReview + "." + tenBangReview
)

var sortAllowlist = map[string][]pagination.CotSapXep{
	"recent":  {{Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
	"helpful": {{Cot: "helpful_count", Giam: true}, {Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
	"highest": {{Cot: "rating", Giam: true}, {Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
	"lowest":  {{Cot: "rating", Giam: false}, {Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
}

type truyVan struct {
	productID string
	boLoc     BoLoc
	coCursor  bool
	cursorID  string
	lay       int64
}

type dongReview struct {
	ID        uuid.UUID
	Rating    int32
	Comment   *string
	CreatedAt time.Time
}

type storeDong struct{ db *pgxpool.Pool }

func newStoreDong(db *pgxpool.Pool) *storeDong { return &storeDong{db: db} }

func (s *storeDong) danhSach(ctx context.Context, tv truyVan) ([]dongReview, error) {
	thuTu, co := sortAllowlist[tv.boLoc.Sort]
	if !co {
		return nil, fmt.Errorf("sort %q ngoài sortAllowlist", tv.boLoc.Sort)
	}
	sql, args, err := cauDanhSach(tv, thuTu).ToSql()
	if err != nil {
		return nil, fmt.Errorf("dựng SQL: %w", err)
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []dongReview
	for rows.Next() {
		var d dongReview
		if err := rows.Scan(&d.ID, &d.Rating, &d.Comment, &d.CreatedAt); err != nil {
			return nil, err
		}
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

func cauDanhSach(tv truyVan, thuTu []pagination.CotSapXep) sq.SelectBuilder {
	dk := sq.And{
		sq.Expr(cot("product_id")+" = ?::text::uuid", tv.productID),
		sq.Expr(cot("status")+‵ = CAST(?::text AS "catalog"."ReviewStatus")‵, "PUBLISHED"),
		sq.Expr(cot("deleted_at") + " IS NULL"),
	}
	if tv.boLoc.Rating != 0 {
		dk = append(dk, sq.Expr(cot("rating")+" = ?", tv.boLoc.Rating))
	}
	if tv.boLoc.HasMedia {
		dk = append(dk, sq.Expr("("+cot("video_url")+" IS NOT NULL OR (NOT "+cot("images")+"::jsonb = ?))", "[]"))
	}
	if tv.boLoc.HasReply {
		dk = append(dk, sq.Expr(cot("seller_reply")+" IS NOT NULL"))
	}
	var boQua int64
	if tv.coCursor {
		dk = append(dk, pagination.KeysetPrisma(bangReview, thuTu, tv.cursorID))
		boQua = 1
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cotChon()...).
		From(pg.IdentQuote(schemaReview, tenBangReview)).
		Where(dk).
		OrderBy(orderBy(thuTu)...).
		Suffix("LIMIT ? OFFSET ?", tv.lay, boQua)
}

func cotChon() []string {
	return []string{
		cot("id"), cot("rating"), cot("comment"), cot("status") + "::text", cot("created_at"),
	}
}

func orderBy(thuTu []pagination.CotSapXep) []string {
	ra := make([]string, 0, len(thuTu))
	for _, c := range thuTu {
		ra = append(ra, cot(c.Cot)+huong(c.Giam))
	}
	return ra
}

func huong(giam bool) string {
	if giam {
		return " DESC"
	}
	return " ASC"
}

func cot(ten string) string {
	return pg.IdentQuote(schemaReview, tenBangReview, ten)
}
`
)

// thay trả s với cu thay bằng moi; cu phải khớp ĐÚNG một lần (đột biến sửa
// tại chỗ trong mã nguồn thật, như reviewer đã sửa).
func thay(t *testing.T, s, cu, moi string) string {
	t.Helper()
	if n := strings.Count(s, cu); n != 1 {
		t.Fatalf("mẫu thay khớp %d lần, muốn 1: %q", n, cu)
	}
	return strings.Replace(s, cu, moi, 1)
}

// TestNapRepo_DotBienReviewerTrenDia tái hiện trên squirrel và pgx THẬT từng
// đột biến mà review cuối lát 1c.1 đã chạy trên bản sao 8aac3be (nguyên văn,
// .superpowers/sdd/2026-09-22-sp1c1-reviews/final-findings.md và các bản sao
// của reviewer) — lúc đó test/arch XANH, nay mỗi đột biến ĐỎ đúng dòng, đúng
// luật — cùng ca đối chứng phải xanh: bản thu gọn của hai store_dynamic.go
// thật và cách viết đúng tương ứng. Hai module (hai kịch bản) vì C6 khai một
// kiểu tho khác tho của C2.
func TestNapRepo_DotBienReviewerTrenDia(t *testing.T) {
	t.Parallel()
	t.Run("A", func(t *testing.T) {
		t.Parallel()
		dong := nguonReviewDongThat
		// C2 (2): Sqlizer tự viết ở vị trí bind của sq.Expr — squirrel chèn nguyên
		// văn chữ SQL của nó (expr.go:62). Chỗ dùng xanh: chính kiểu thoD đỏ.
		dong = thay(t, dong, `sq.Expr(cot("product_id")+" = ?::text::uuid", tv.productID),`,
			`sq.Expr(cot("product_id")+" = ?", thoD(tv.productID)),`)
		// C1 (mut): map thường gán khoá từ request rồi chuyển kiểu sq.Eq(mm).
		// Đối chứng của reviewer, đỏ từ trước: literal có khoá từ request
		// (mut2_696041), map thường truyền thẳng Where (sk2-AGRp). Dòng cuối xanh.
		dong = thay(t, dong, "\t\tdk = append(dk, sq.Expr(cot(\"seller_reply\")+\" IS NOT NULL\"))\n\t}\n",
			"\t\tdk = append(dk, sq.Expr(cot(\"seller_reply\")+\" IS NOT NULL\"))\n\t}\n"+`	mm := map[string]any{}
	mm[tv.productID] = 1
	dk = append(dk, sq.Eq(mm)) // ĐỎ(L6-sql) C1
	dk = append(dk, sq.Eq{tv.productID: 1}) // ĐỎ(L6-sql) đối chứng mut2_696041
	_ = sq.Select("a").Where(mm) // ĐỎ(L6-sql) đối chứng sk2-AGRp
	dk = append(dk, sq.Eq{cot("rating"): tv.boLoc.Rating})
`)
		dong = thay(t, dong, "import (\n\t\"context\"\n", "import (\n\t\"context\"\n\t\"maps\"\n")
		// M1 cần review đọc chéo catalog.product_skus hợp lệ (review là reader).
		dong = "// cross-read: catalog.product_skus (chủ: catalog/product)\n" + dong
		kichBanTrenDia(t, map[string]string{
			"internal/platform/pagination/store_dynamic.go": nguonPaginationThat,
			"internal/catalog/review/dto.go":                nguonReviewDto,
			"internal/catalog/review/store_dynamic.go": dong + `
// C0 (muta2), C5: chạy builder nhận vào — đúng văn phạm (sink nhận kết quả
// ToSql gán trong cùng hàm).
func (s *storeDong) chay(ctx context.Context, b sq.SelectBuilder) error {
	sql, args, err := b.ToSql()
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	rows.Close()
	return nil
}

// C2 (1): chạy Sqlizer bất kỳ — ToSql() trên sq.Sqlizer được nhận chỉ vì
// không kiểu tự viết nào cài được Sqlizer (tu-cai đỏ ở chỗ khai kiểu).
func (s *storeDong) chayQ(ctx context.Context, q sq.Sqlizer) error {
	sql, args, err := q.ToSql()
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	rows.Close()
	return nil
}

// C2 (2), bản của mut: Sqlizer tự viết ở vị trí bind; đối chứng của sk1-lk8h
// (ghép chuỗi vào sq.Expr) đỏ từ trước. Từ S32 (lát 1c.2), From("x") là câu
// đọc bảng không schema: so-huu-dong đỏ.
func cauDoc(dk string) sq.SelectBuilder {
	return sq.Select("1").From("x").Where(sq.Expr("?", tho(dk))) // ĐỎ(so-huu-dong)
}

func cauDocDoiChung(dk string) sq.SelectBuilder {
	return sq.Select("1").From("x").Where(sq.Expr("?"+dk)) // ĐỎ(L6-sql, so-huu-dong)
}

// Ruling Task 2: đối số kiểu any ở vị trí chữ của squirrel.
func loc(b sq.SelectBuilder, pred any) sq.SelectBuilder {
	return b.Where(pred) // ĐỎ(L6-sql)
}

func (s *storeDong) locTheo(ctx context.Context, x string) error {
	return s.chay(ctx, loc(cauDanhSach(truyVan{}, sortAllowlist["recent"]), "rating = "+x))
}

// C1 (mut/G_sd_append.go): như trên, chuyển kiểu ngay trong Where.
func (s *storeDong) chayG(ctx context.Context, cotTuRequest string) error {
	m := map[string]any{}
	m[cotTuRequest] = 1
	sql, args, err := sq.Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).
		Where(sq.Eq(m)).PlaceholderFormat(sq.Dollar).ToSql() // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// C1, các đường finding nêu: map squirrel nhận qua tham số, qua field, và
// maps.Copy vào map squirrel.
type locMap struct{ eq sq.Eq }

func cauTheoMap(e sq.Eq, l locMap, m map[string]any) sq.SelectBuilder {
	eq := sq.Eq{cot("rating"): 5}
	maps.Copy(eq, m) // ĐỎ(L6-sql×2) map squirrel lọt ra hàm ngoài; khởi tạo generic maps.Copy[squirrel.Eq, …]
	return sq.Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).
		Where(e). // ĐỎ(L6-sql)
		Where(l.eq). // ĐỎ(L6-sql)
		Where(eq)
}

// C3 (mut/K_sd_append.go): chữ SQL do hàm không export ở FILE KHÁC trả
// (zz_muta.go) — so-huu-dong chỉ quét store_dynamic.go nên không thấy bảng.
func (s *storeDong) chayK(ctx context.Context, id string) error {
	sql, args, err := sq.Select(cot("id")).From(bangKhac()).Suffix(cauGhiKhac(), id).PlaceholderFormat(sq.Dollar).ToSql() // ĐỎ(L6-sql×2)
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// Đối chứng C3: cùng hai hàm khai TRONG store_dynamic.go — L6-sql xanh, và
// so-huu-dong thấy hằng trong return: đọc bảng module không được đọc, xoá bảng
// module không được ghi. Chỗ gọi hàm được gập (giá trị return là hằng) nên câu
// xoá bị báo cả ở chỗ gọi; lần đọc chỉ báo ở dòng đọc đầu tiên.
func bangKhacDong() string { return ‵"catalog"."categories"‵ } // ĐỎ(so-huu-dong)

func cauGhiKhacDong() string { return "DELETE FROM catalog.products WHERE id = ?" } // ĐỎ(so-huu-dong)

func (s *storeDong) chayKDong(ctx context.Context, id string) error {
	sql, args, err := sq.Select(cot("id")).From(bangKhacDong()).Suffix(cauGhiKhacDong(), id).PlaceholderFormat(sq.Dollar).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// M3a (mut/E_sd_append.go): kết quả đặt tên bị defer sửa sau return.
func cotLa(c string) (s string) {
	defer func() { s = c }()
	return ""
}

func (s *storeDong) chayE(ctx context.Context, sortTuRequest string) error {
	sql, args, err := sq.Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).
		OrderBy(cotLa(sortTuRequest)).PlaceholderFormat(sq.Dollar).ToSql() // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// M3b (mut/F_sd_append.go): mảng giá trị, ghi phần tử từ request.
func (s *storeDong) chayF(ctx context.Context, sortTuRequest string) error {
	var a [1]string
	a[0] = sortTuRequest
	b := sq.Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).PlaceholderFormat(sq.Dollar)
	for _, v := range a {
		b = b.OrderBy(v) // ĐỎ(L6-sql)
	}
	sql, args, err := b.ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// M3c: ghi qua chỉ số lồng; minor Task 2: bí danh alias := cols và
// copy(cols2, …); slice con ws := zs[0:1]; truyền slice cho hàm ghi vào nó.
func ghiVao(xs []string, c string) { xs[0] = c }

func (s *storeDong) chayBiDanh(ctx context.Context, c string) error {
	var xs [][]string
	xs = append(xs, []string{cot("id")})
	xs[0][0] = c
	cols := []string{cot("id")}
	alias := cols
	alias[0] = c
	cols2 := make([]string, 1)
	copy(cols2, []string{c})
	zs := []string{cot("id")}
	ws := zs[0:1]
	ws[0] = c
	us := []string{cot("id")}
	ghiVao(us, c)
	sql, args, err := sq.Select(cols...).Columns(cols2...).From(pg.IdentQuote(schemaReview, tenBangReview)). // ĐỎ(L6-sql×2)
		OrderBy(xs[0]...). // ĐỎ(L6-sql)
		OrderBy(zs...). // ĐỎ(L6-sql)
		OrderBy(us...). // ĐỎ(L6-sql)
		PlaceholderFormat(sq.Dollar).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// M1 (mut/J_sd_append.go): đích ghi đổi qua DeleteBuilder.From và
// InsertBuilder.Into của builder rỗng — ghi vào bảng review chỉ được đọc.
func xoaKhac() sq.Sqlizer {
	return sq.Delete(pg.IdentQuote(schemaReview, tenBangReview)).From(pg.IdentQuote("catalog", "product_skus")) // ĐỎ(so-huu-dong)
}

func chenKhac() sq.Sqlizer {
	return sq.InsertBuilder{}.Into(pg.IdentQuote("catalog", "product_skus")).Columns(pg.IdentQuote("id")).Values(1) // ĐỎ(so-huu-dong)
}

var _, _ = xoaKhac, chenKhac

// Đối chứng M1 (xanh): đọc chéo product_skus như review.service.ts:501.
func cauDaMua() sq.SelectBuilder {
	return sq.Select(pg.IdentQuote("catalog", "product_skus", "id")).From(pg.IdentQuote("catalog", "product_skus"))
}

// M2 (mut/L_sd_append.go): tên bảng ghép từ các mảnh pg.IdentQuote hằng.
func (s *storeDong) chayL(ctx context.Context) error {
	sql, args, err := sq.Select("1").From(pg.IdentQuote("catalog") + "." + pg.IdentQuote("inventories")).PlaceholderFormat(sq.Dollar).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// M2 (mut/M_sd_append.go ca 6): định danh U&"…" mà lexer của so-huu-dong
// không đọc.
func (s *storeDong) chayM6(ctx context.Context) error {
	r, err := s.db.Query(ctx, ‵SELECT 1 FROM U&"catalog".U&"inventories"‵) // ĐỎ(so-huu-dong)
	if err == nil {
		r.Close()
	}
	return err
}

// M2, helper nhận tên bảng qua tham số (như cot() của review) và tên bảng
// ghép chuỗi lúc chạy sau "catalog.". Từ đợt phá luật: tên bảng đứng riêng
// (hằng "shops", đối số "inventories") cũng đỏ; t là biến cục bộ toàn hằng nên
// "… catalog." + t được gập thành catalog.shops (đọc chéo thiếu comment).
func bangCua(t string) string { return pg.IdentQuote(schemaReview, t) } // ĐỎ(so-huu-dong)

func (s *storeDong) chayBangCua(ctx context.Context) error {
	t := "shops" // ĐỎ(so-huu-dong)
	sql, args, err := sq.Select("1").From(bangCua("inventories")). // ĐỎ(so-huu-dong)
		Where(sq.Expr("EXISTS (SELECT 1 FROM catalog." + t + ")")). // ĐỎ(so-huu-dong)
		PlaceholderFormat(sq.Dollar).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Query(ctx, sql, args...)
	return err
}

// M5 (xanh): tham số bind variadic tên rest của Join/Having.
func cauJoin(tv truyVan) sq.SelectBuilder {
	return cauDanhSach(tv, sortAllowlist["recent"]).
		Join(pg.IdentQuote(schemaReview, tenBangReview)+" r2 ON r2.id = ?", tv.cursorID).
		Having(cot("rating")+" = ?", tv.productID)
}
`,
			// C0: file khác, không import squirrel, thêm OrderBy/Where từ request
			// vào builder dựng sẵn.
			"internal/catalog/review/zz_muta.go": `package review

import "context"

func (s *storeDong) muta(ctx context.Context, sortTuRequest string) error {
	b := cauDanhSach(truyVan{}, sortAllowlist["recent"]).OrderBy(sortTuRequest + " DESC").Where("1=1 OR " + sortTuRequest) // ĐỎ(L6-sql×2)
	return s.chay(ctx, b)
}

// C3 (mut1, mut/K_muta.go)
func bangKhac() string { return ‵"catalog"."inventories"‵ }

func cauGhiKhac() string { return "DELETE FROM catalog.products WHERE id = ?" }
`,
			// C5: như C0, thêm From(bảng khác); doiChung là đối chứng của reviewer
			// (ghép chuỗi vào sink ở file thường) — đỏ từ trước.
			"internal/catalog/review/store_lo.go": `package review

import "context"

func (s *storeDong) lo(ctx context.Context, tv truyVan, x string) error {
	return s.chay(ctx, cauDanhSach(tv, sortAllowlist["recent"]).Where("rating = "+x).OrderBy(x).From("catalog.products")) // ĐỎ(L6-sql×3)
}

func (s *storeDong) doiChung(ctx context.Context, x string) {
	r, _ := s.db.Query(ctx, "SELECT "+x) // ĐỎ(L6-sql)
	r.Close()
}
`,
			// C2: Sqlizer tự viết ở file khác, không import squirrel (sk2-sqlizer-SulI).
			"internal/catalog/review/tho.go": `package review

import "context"

type tho string // ĐỎ(L6-sql)

func (t tho) ToSql() (string, []any, error) { return string(t), nil, nil }

func (s *storeDong) goiTho(ctx context.Context, cau string) error {
	return s.chayQ(ctx, tho(cau))
}

type thoD string // ĐỎ(L6-sql)

func (t thoD) ToSql() (string, []any, error) { return string(t), nil, nil }
`,
			// M4 (mut/I_muta.go): chữ SQL vào pgx.QueuedQuery.SQL — sink không qua
			// tham số hàm. Đối chứng: câu hằng xanh; gán field SQL sau Queue đỏ.
			"internal/catalog/review/batch.go": `package review

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (s *storeDong) chayI(ctx context.Context, cau string) error {
	b := &pgx.Batch{}
	b.QueuedQueries = append(b.QueuedQueries, &pgx.QueuedQuery{SQL: cau}) // ĐỎ(L6-sql)
	return s.db.SendBatch(ctx, b).Close()
}

func (s *storeDong) chayIHang(ctx context.Context, cau string) error {
	b := &pgx.Batch{}
	b.QueuedQueries = append(b.QueuedQueries, &pgx.QueuedQuery{SQL: "SELECT 1"})
	q := b.Queue("SELECT 2")
	q.SQL = cau // ĐỎ(L6-sql)
	return s.db.SendBatch(ctx, b).Close()
}
`,
			// Gọi qua interface/ràng buộc tự khai: generic them[B] gọi
			// SelectBuilder.Where ở file không import squirrel; mut/A_muta.go (giá
			// trị method sink) và mut/H_muta.go (Prepare qua interface cục bộ) —
			// hai khoảng trống từng đăng ký ở ADR-004 §5, nay đóng.
			"internal/catalog/review/service_qua_interface.go": `package review

import (
	"context"

	"github.com/jackc/pgx/v5/pgconn"
)

func them[B interface{ Where(interface{}, ...interface{}) B }](b B, x string) B {
	return b.Where(x) // ĐỎ(L6-sql)
}

func (s *storeDong) loGeneric(ctx context.Context, x string) error {
	return s.chay(ctx, them(cauDanhSach(truyVan{}, sortAllowlist["recent"]), "1=1 OR "+x)) // ĐỎ(L6-sql) khởi tạo them[squirrel.SelectBuilder]
}

func (s *storeDong) xoaTheoTen(ctx context.Context, ten string) error {
	q := s.db.Exec // ĐỎ(L6-sql)
	_, err := q(ctx, "DELETE FROM catalog.product_reviews WHERE comment = '"+ten+"'")
	return err
}

type chuanBi interface {
	Prepare(context.Context, string, string) (*pgconn.StatementDescription, error)
}

func (s *storeDong) chayH(ctx context.Context, cau string) error {
	c, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	var p chuanBi = c.Conn()
	if _, err := p.Prepare(ctx, "x", cau); err != nil { // ĐỎ(L6-sql)
		return err
	}
	_, err = c.Exec(ctx, "x")
	return err
}
`,
			// Tự soát: pgx.QueryRewriter tự viết thay cả câu hằng của sink
			// (conn.go:509/789/979). pgx.NamedArgs của chính pgx thì xanh.
			"internal/catalog/review/viet_lai.go": `package review

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type vietLai struct{ cau string } // ĐỎ(L6-sql)

func (v vietLai) RewriteQuery(ctx context.Context, conn *pgx.Conn, sql string, args []any) (string, []any, error) {
	return v.cau, args, nil
}

func (s *storeDong) chayVietLai(ctx context.Context, x string) error {
	r, err := s.db.Query(ctx, "SELECT 1", vietLai{x})
	if err == nil {
		r.Close()
	}
	r, err = s.db.Query(ctx, "SELECT @a", pgx.NamedArgs{"a": x})
	if err == nil {
		r.Close()
	}
	return err
}
`,
			// Tự soát: package mới ngoài internal/, cmd/ (production import được)
			// không được là cửa lách: sink nhận tham số, Sqlizer tự viết.
			"lib/db/chay.go": `package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Chay(ctx context.Context, pool *pgxpool.Pool, cau string) error {
	_, err := pool.Exec(ctx, cau) // ĐỎ(L6-sql)
	return err
}

type Tho string // ĐỎ(L6-sql)

func (t Tho) ToSql() (string, []any, error) { return string(t), nil, nil }
`,
			// Đối chứng C0/C5 (xanh): service chỉ truyền builder đi như giá trị mờ.
			"internal/catalog/review/service_mo.go": `package review

import "context"

func (s *storeDong) moCau(ctx context.Context, tv truyVan) error {
	return s.chay(ctx, cauDanhSach(tv, sortAllowlist["recent"]))
}
`,
		})
	})
	t.Run("B", func(t *testing.T) {
		t.Parallel()
		dong := nguonReviewDongThat
		// C6 (sk2b): Sqlizer tự viết khai NGAY trong store_dynamic.go, ở vị trí
		// bind của sq.Expr và làm phần tử của sq.And.
		dong = thay(t, dong, "\tvar boQua int64\n",
			"\tvar boQua int64\n\tdk = append(dk, sq.Expr(\"?\", tho{tv.cursorID}), sq.And{tho{tv.productID}}) // ĐỎ(L6-sql)\n")
		// Bản của sk1: như trên, trong nhánh có cursor; sq.Expr(tv.cursorID) đỏ từ trước.
		dong = thay(t, dong, "\t\tdk = append(dk, pagination.KeysetPrisma(bangReview, thuTu, tv.cursorID))\n",
			"\t\tdk = append(dk, pagination.KeysetPrisma(bangReview, thuTu, tv.cursorID))\n"+
				"\t\tdk = append(dk, sq.Expr(tv.cursorID), sq.And{tho{tv.productID}}) // ĐỎ(L6-sql×2)\n")
		kichBanTrenDia(t, map[string]string{
			"internal/platform/pagination/store_dynamic.go": nguonPaginationThat,
			"internal/catalog/review/dto.go":                nguonReviewDto,
			"internal/catalog/review/store_dynamic.go": dong + `
type tho struct{ s string } // ĐỎ(L6-sql)

func (t tho) ToSql() (string, []interface{}, error) { return t.s, nil, nil }
`,
		})
	})
}

// TestNapRepo_DotBienPhaLuatTrenDia tái hiện trên squirrel và pgx THẬT từng
// đường lọt mà ba tác tử phá luật tìm ra sau đợt sửa review cuối 1c.1 (trên
// bản sao 223994d; mã đột biến nguyên văn, chỉ đổi tên hàm cho khỏi trùng khi
// gộp nhiều đột biến vào một file) — lúc đó test/arch XANH, nay mỗi dòng mang
// `// ĐỎ(…)` đỏ đúng luật, đúng số vi phạm, mọi dòng khác xanh (kể cả đối chứng
// mà tác tử đã chạy đỏ, và cách viết đúng). Mỗi nhóm một module tạm.
func TestNapRepo_DotBienPhaLuatTrenDia(t *testing.T) {
	t.Parallel()
	coSan := map[string]string{
		"internal/platform/pagination/store_dynamic.go": nguonPaginationThat,
		"internal/catalog/review/dto.go":                nguonReviewDto,
	}
	voi := func(them map[string]string) map[string]string {
		ra := maps.Clone(coSan)
		maps.Copy(ra, them)
		return ra
	}
	// Góc 2: concatExpr là []interface{}, squirrel in nguyên văn phần tử string;
	// kiểu nền trùng []interface{} nên phần tử ghi được qua gán lại từ literal
	// thường, chuyển kiểu, gán ngầm, &loc[0], copy, slices.Insert/Replace, hàm
	// nhận []interface{} — luật không thấy ⇒ cấm hẳn sq.ConcatExpr.
	t.Run("concatExpr", func(t *testing.T) {
		t.Parallel()
		dong := thay(t, nguonReviewDongThat, "import (\n\t\"context\"\n", "import (\n\t\"context\"\n\t\"slices\"\n")
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": dong + `
// b1: gán lại từ literal []interface{} (kiểu nền trùng concatExpr).
func (s *storeDong) danhSachLoc(ctx context.Context, tv truyVan) (int, error) {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	loc = []interface{}{tv.productID}
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("1").From(pg.IdentQuote(schemaReview, tenBangReview)).Where(loc).ToSql()
	if err != nil {
		return 0, err
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	rows.Close()
	return 0, nil
}

// b1c: đối chứng của tác tử (append) — phần tử đỏ từ trước.
func locAppend(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	loc = append(loc, tv.productID) // ĐỎ(L6-sql)
	return b.Where(loc)
}

// b2: copy.
func locCopy(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	copy(loc, []interface{}{tv.productID})
	return b.Where(loc)
}

// b3: chuyển kiểu []interface{}(loc) dùng chung mảng nền.
func locChuyenKieu(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	tho := []interface{}(loc)
	tho[0] = tv.productID
	return b.Where(loc)
}

// b4: con trỏ phần tử.
func locConTro(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	p := &loc[0]
	*p = tv.productID
	return b.Where(loc)
}

// b5, b7: hàm generic của slices.
func locInsert(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	loc = slices.Insert(loc, 0, any(tv.productID)) // ĐỎ(L6-sql) khởi tạo slices.Insert[squirrel.concatExpr, …]
	return b.Where(loc)
}

func locReplace(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	loc = slices.Replace(loc, 0, 1, any(tv.productID)) // ĐỎ(L6-sql) khởi tạo slices.Replace[squirrel.concatExpr, …]
	return b.Where(loc)
}

// b6: hàm tự viết nhận []interface{}.
func locHam(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	ghiPhan(loc, tv.productID)
	return b.Where(loc)
}

func ghiPhan(xs []interface{}, s string) { xs[0] = s }

// b8: gán ngầm var tho []interface{} = loc.
func locGanNgam(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	loc := sq.ConcatExpr("TRUE") // ĐỎ(L6-sql)
	var tho []interface{} = loc
	tho[0] = tv.productID
	return b.Where(loc)
}

// Cách viết đúng (xanh): chữ SQL theo văn phạm, giá trị đi bằng bind.
func locDung(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	return b.Where(sq.Expr(cot("product_id")+" = ?::text::uuid", tv.productID))
}
`}))
	})
	// Góc 3: pgx.TxOptions — BeginTx chạy nguyên văn BeginQuery, hay "begin
	// isolation level " + IsoLevel + AccessMode + DeferrableMode (simple
	// protocol: chạy được nhiều câu); Commit chạy CommitQuery (tx.go:56-81).
	t.Run("TxOptions", func(t *testing.T) {
		t.Parallel()
		kichBanTrenDia(t, voi(map[string]string{
			"internal/catalog/review/store_dynamic.go": nguonReviewDongThat,
			"internal/catalog/review/zz_tx.go": `package review

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// tx-beginquery: BeginQuery lấy từ request (tv.boLoc.Sort).
func (s *storeDong) docBeginQuery(ctx context.Context, tv truyVan) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{BeginQuery: "BEGIN; DELETE FROM catalog.products WHERE name = '" + tv.boLoc.Sort + "'"}) // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// tx-isolevel: mức cô lập lấy từ cấu hình/tham số.
func (s *storeDong) docIsoLevel(ctx context.Context, muc string) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.TxIsoLevel(muc)}) // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// tx-commitquery: gán field CommitQuery.
func (s *storeDong) docCommitQuery(ctx context.Context, cau string) error {
	var o pgx.TxOptions
	o.CommitQuery = cau // ĐỎ(L6-sql)
	tx, err := s.db.BeginTx(ctx, o)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// tx-ctl: đối chứng của tác tử — cùng chuỗi vào Exec, đỏ từ trước.
func (s *storeDong) docDoiChung(ctx context.Context, tv truyVan) error {
	_, err := s.db.Exec(ctx, "BEGIN; DELETE FROM catalog.products WHERE name = '"+tv.boLoc.Sort+"'") // ĐỎ(L6-sql)
	return err
}

// Cách viết đúng (xanh): tuỳ chọn là hằng của pgx.
func (s *storeDong) docHang(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable, AccessMode: pgx.ReadOnly, DeferrableMode: pgx.Deferrable})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
`,
		}))
	})
	// Góc 3: literal tỉnh lược &T trong slice/map con trỏ — gofmt -s và gopls
	// tự viết lại &T{…} thành {…} (đối chứng đỏ thành xanh), kiểu của literal
	// là *T. Kèm con trỏ tới map squirrel (*sq.Eq cài ToSql, Where nhận): như
	// chính map, lọt ra hàm ngoài squirrel (json.Unmarshal ghi khoá) thì đỏ.
	t.Run("tinhLuoc", func(t *testing.T) {
		t.Parallel()
		dong := thay(t, nguonReviewDongThat, "import (\n\t\"context\"\n", "import (\n\t\"context\"\n\t\"encoding/json\"\n")
		kichBanTrenDia(t, voi(map[string]string{
			"internal/catalog/review/store_dynamic.go": dong + `
// sqeq-elided: khoá map squirrel lấy từ request trong literal tỉnh lược.
func locTuDo(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	ds := []*sq.Eq{{tv.boLoc.Sort: tv.productID}} // ĐỎ(L6-sql)
	return b.Where(ds[0]) // ĐỎ(L6-sql)
}

// sqeq-elided-ctl: đối chứng của tác tử (viết đủ &sq.Eq{…}).
func locTuDoDoiChung(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	ds := []*sq.Eq{&sq.Eq{tv.boLoc.Sort: tv.productID}} // ĐỎ(L6-sql)
	return b.Where(ds[0]) // ĐỎ(L6-sql)
}

// Con trỏ tới map squirrel lọt ra hàm ghi khoá mà luật không thấy.
func locJSON(b sq.SelectBuilder, body []byte) sq.SelectBuilder {
	p := new(sq.Eq)
	_ = json.Unmarshal(body, p) // ĐỎ(L6-sql)
	return b.Where(p)
}

// Tự soát: struct nhúng sq.Eq — ToSql thăng cấp từ squirrel (không phải kiểu
// tự cài), khoá do json.Unmarshal ghi qua field nhúng, squirrel nở Sqlizer ở
// vị trí bind của sq.Expr: khoá in nguyên văn. Từ S32, &l còn là vật chứa map
// squirrel lọt ra json.Unmarshal.
type locNhung struct{ sq.Eq } // ĐỎ(L6-sql)

func locTheoJSON(b sq.SelectBuilder, body []byte) sq.SelectBuilder {
	var l locNhung
	_ = json.Unmarshal(body, &l) // ĐỎ(L6-sql)
	return b.Where(sq.Expr("?", l))
}

// Cách viết đúng (xanh).
func locConTroDung(b sq.SelectBuilder, tv truyVan) sq.SelectBuilder {
	return b.Where(&sq.Eq{cot("rating"): tv.boLoc.Rating})
}
`,
			"internal/catalog/review/zz_mut.go": `package review

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// b-batch-elided: một lô câu, SQL lấy từ tham số (tv.boLoc.Sort từ query string).
func (s *storeDong) chayLo(ctx context.Context, tv truyVan) error {
	b := &pgx.Batch{QueuedQueries: []*pgx.QueuedQuery{{SQL: "DELETE FROM catalog.products WHERE name = '" + tv.boLoc.Sort + "'"}}} // ĐỎ(L6-sql)
	return s.db.SendBatch(ctx, b).Close()
}

// b-batch-elided-ctl: đối chứng của tác tử (viết đủ &pgx.QueuedQuery{…}).
func (s *storeDong) chayLoDoiChung(ctx context.Context, tv truyVan) error {
	b := &pgx.Batch{QueuedQueries: []*pgx.QueuedQuery{&pgx.QueuedQuery{SQL: "DELETE FROM catalog.products WHERE name = '" + tv.boLoc.Sort + "'"}}} // ĐỎ(L6-sql)
	return s.db.SendBatch(ctx, b).Close()
}

// TxOptions tỉnh lược.
func (s *storeDong) chayTx(ctx context.Context, cau string) error {
	for _, o := range []*pgx.TxOptions{{BeginQuery: cau}} { // ĐỎ(L6-sql)
		tx, err := s.db.BeginTx(ctx, *o)
		if err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Cách viết đúng (xanh): câu hằng.
func (s *storeDong) chayLoHang(ctx context.Context) error {
	b := &pgx.Batch{QueuedQueries: []*pgx.QueuedQuery{{SQL: "SELECT 1"}}}
	return s.db.SendBatch(ctx, b).Close()
}
`,
		}))
	})
	// Góc 3 (gượng ép, nhưng rẻ để vá): chữ SQL vào pgproto3.Query/Parse hay
	// pgx.QueuedQuery không qua field — chuyển kiểu struct, Decode,
	// json.Unmarshal — và giao thức thô của pgconn (PgConn.Frontend gửi thông
	// điệp tự dựng: không field sink nào kiểm được nó).
	t.Run("ghiNgoaiTamLuat", func(t *testing.T) {
		t.Parallel()
		kichBanTrenDia(t, voi(map[string]string{
			"internal/catalog/review/store_dynamic.go": nguonReviewDongThat,
			"internal/catalog/review/zz_tho.go": `package review

import (
	"context"
	"encoding/json"
	"io"
	"net"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"
)

// b-proto-elided: literal tỉnh lược qua Frontend().
func (s *storeDong) guiThoTinhLuoc(ctx context.Context, q string) error {
	c, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	f := c.Conn().PgConn().Frontend() // ĐỎ(L6-sql)
	for _, m := range []*pgproto3.Query{{String: q}} { // ĐỎ(L6-sql)
		f.Send(m)
	}
	for _, m := range map[string]*pgproto3.Parse{"p": {Name: "", Query: q}} { // ĐỎ(L6-sql)
		f.Send(m)
	}
	return f.Flush()
}

// b-proto-convert: chuyển kiểu từ struct cùng cấu trúc.
type cauTho struct{ String string } // ĐỎ(L6-sql)

func (s *storeDong) guiThoChuyenKieu(ctx context.Context, q string) error {
	c, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	m := pgproto3.Query(cauTho{String: q}) // ĐỎ(L6-sql)
	f := c.Conn().PgConn().Frontend() // ĐỎ(L6-sql)
	f.Send(&m)
	return f.Flush()
}

// b-proto-decode: Decode ghi field String từ byte.
func (s *storeDong) guiThoDecode(ctx context.Context, q string) error {
	c, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	m := &pgproto3.Query{}
	if err := m.Decode(append([]byte(q), 0)); err != nil { // ĐỎ(L6-sql)
		return err
	}
	f := c.Conn().PgConn().Frontend() // ĐỎ(L6-sql)
	f.Send(m)
	return f.Flush()
}

// b-batch-json: json.Unmarshal ghi field SQL (code "replay batch").
func (s *storeDong) chayLoJSON(ctx context.Context, body []byte) error {
	b := &pgx.Batch{}
	q := b.Queue("SELECT 1")
	if err := json.Unmarshal(body, q); err != nil { // ĐỎ(L6-sql)
		return err
	}
	return s.db.SendBatch(ctx, b).Close()
}

// Cùng lớp: cả lô, TxOptions, và net.Conn thô của pgconn.
func (s *storeDong) chayJSONKhac(ctx context.Context, body []byte, r io.Reader) error {
	b := &pgx.Batch{}
	if err := json.Unmarshal(body, b); err != nil { // ĐỎ(L6-sql)
		return err
	}
	var o pgx.TxOptions
	if err := json.Unmarshal(body, &o); err != nil { // ĐỎ(L6-sql)
		return err
	}
	c, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	_, err = c.Conn().PgConn().Conn().Write(raw) // ĐỎ(L6-sql)
	return err
}

// t-proto-lit: đối chứng của tác tử — literal có khoá, đỏ từ trước.
func (s *storeDong) guiThoDoiChung(ctx context.Context, q string) error {
	c, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	f := c.Conn().PgConn().Frontend() // ĐỎ(L6-sql)
	f.Send(&pgproto3.Query{String: q}) // ĐỎ(L6-sql)
	return f.Flush()
}

// Hook transport: AfterNetConnect trao net.Conn cho code tự viết (bọc Write
// là sửa được chữ SQL sau mọi sink).
func cauHinhBoc(dsn string, boc func(net.Conn) net.Conn) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.AfterNetConnect = func(ctx context.Context, c *pgconn.Config, conn net.Conn) (net.Conn, error) { // ĐỎ(L6-sql)
		return boc(conn), nil
	}
	return cfg, nil
}

// Cách viết đúng (xanh): lô câu hằng, giá trị đi bằng bind.
func (s *storeDong) chayLoDung(ctx context.Context, ten string) error {
	b := &pgx.Batch{}
	b.Queue("SELECT 1 FROM catalog.product_reviews WHERE comment = $1", ten)
	return s.db.SendBatch(ctx, b).Close()
}
`,
		}))
	})
	// Góc 3, so-huu-dong: hằng tên bảng đích của squirrel mang thêm câu thứ hai
	// — luật từng bỏ qua cả hằng (dichSq) nên câu ghi thứ hai không được quét.
	t.Run("dichGhiMangThemCau", func(t *testing.T) {
		t.Parallel()
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": nguonReviewDongThat + `
// dich-ghep-cau: squirrel DELETE bảng của mình; hằng tên bảng mang thêm câu thứ hai.
func (s *storeDong) xoaTrong(ctx context.Context) error {
	sql, args, err := sq.Delete(bangReview + " WHERE false; DELETE FROM catalog.inventories").ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, sql, args...)
	return err
}

// dich-ghep-cau-update: đọc và ghi catalog.inventories trong hằng đích UPDATE.
func (s *storeDong) capNhat(ctx context.Context, id string) error {
	sql, args, err := sq.Update(bangReview+" SET helpful_count = 0 FROM catalog.inventories i WHERE i.id IS NULL; UPDATE catalog.inventories SET quantity = 0; UPDATE "+bangReview). // ĐỎ(so-huu-dong×2)
		Set("helpful_count", 0).Where("id = ?", id).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, sql, args...)
	return err
}

// dich-ghep-cau-ctl: đối chứng của tác tử — câu thứ hai ở Suffix, đỏ từ trước.
func (s *storeDong) xoaTrongDoiChung(ctx context.Context) error {
	sql, args, err := sq.Delete(bangReview).Suffix("; DELETE FROM catalog.inventories").ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, sql, args...)
	return err
}

// Cách viết đúng (xanh): đích là đúng một bảng của module.
func (s *storeDong) xoaDung(ctx context.Context, id string) error {
	sql, args, err := sq.Delete(bangReview).Where(sq.Expr(cot("id")+" = ?::text::uuid", id)).PlaceholderFormat(sq.Dollar).ToSql()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, sql, args...)
	return err
}
`}))
	})
	// Góc 3, so-huu-dong: tên bảng ghép từ mảnh pg.IdentQuote/hằng qua biến
	// cục bộ, slice trải hay hàm không export — không mảnh nào là
	// <schema>.<bảng>, không mảnh nào kết thúc bằng <schema>. hay bắt đầu bằng
	// .<bảng>. Nay: mảnh gập được thì gập (thấy đúng bảng, đúng câu ghi); mảnh
	// là tên schema đứng cuối hay tên bảng đứng riêng thì đỏ. Mỗi đột biến một
	// module: so-huu-dong báo lần ĐỌC một bảng ở dòng đọc đầu tiên của file.
	for _, ca := range []struct{ ten, ma string }{
		{"iq-trai", `
// iq-trai: đọc bảng tồn kho, tên bảng là slice hằng trải vào IdentQuote.
func cauTonKho(id string) sq.SelectBuilder {
	phan := []string{"catalog", "inventories"} // ĐỎ(so-huu-dong×2)
	return sq.Select("1").From(pg.IdentQuote(phan...)).Where("product_id = ?", id) // ĐỎ(so-huu-dong)
}
`},
		{"iq-bien", `
func cauTonKho(id string) sq.SelectBuilder {
	sc, bg := pg.IdentQuote("catalog"), pg.IdentQuote("inventories") // ĐỎ(so-huu-dong×2)
	return sq.Select("1").From(sc + "." + bg).Where("product_id = ?", id) // ĐỎ(so-huu-dong)
}
`},
		{"iq-xoa-tach", `
// xoaTonKho: DELETE bảng của module khác; từ khoá và tên bảng tách mảnh.
func (s *storeDong) xoaTonKho(ctx context.Context, id string) error {
	sc, bg := pg.IdentQuote("catalog"), pg.IdentQuote("inventories") // ĐỎ(so-huu-dong×2)
	xoa, tu := "DELETE", " FROM " // ĐỎ(so-huu-dong)
	sql, args, err := sq.Expr(xoa+tu+sc+"."+bg+" WHERE product_id = ?", id).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, sql, args...)
	return err
}
`},
		{"doi-chung", `
// iq-ctl, iq-xoa-ctl: đối chứng của tác tử, đỏ từ trước.
func cauTonKho(id string) sq.SelectBuilder {
	return sq.Select("1").From(pg.IdentQuote("catalog", "inventories")).Where("product_id = ?", id) // ĐỎ(so-huu-dong)
}

func (s *storeDong) xoaTonKho(ctx context.Context, id string) error {
	sql, args, err := sq.Expr("DELETE FROM "+pg.IdentQuote("catalog", "inventories")+" WHERE product_id = ?", id).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, sql, args...)
	return err
}
`},
		{"bien-the", `
// Tách giữa tên (chữ): gập qua biến cục bộ.
func cauDanhMuc(id string) sq.SelectBuilder {
	a, b := "cata", "log"
	c := "categ"
	d := c + "ories" // ĐỎ(so-huu-dong)
	return sq.Select("1").From(pg.IdentQuote(a+b, d)).Where("id = ?", id) // ĐỎ(so-huu-dong)
}

// Hàm không export trả mảnh: gập ở chỗ gọi.
func schemaNguoiDung() string { return "iam" } // ĐỎ(so-huu-dong)

func cauNguoiDung(id string) sq.SelectBuilder {
	return sq.Select("1").From(pg.IdentQuote(schemaNguoiDung(), "users")).Where("id = ?", id) // ĐỎ(so-huu-dong)
}

// Ghi phần tử: không gập được, mảnh rời đỏ.
func cauMaGiam(id string) sq.SelectBuilder {
	phan := []string{"marketing", "campaigns"} // ĐỎ(so-huu-dong×2)
	phan[1] = "coupons" // ĐỎ(so-huu-dong)
	return sq.Select("1").From(pg.IdentQuote(phan...)).Where("id = ?", id)
}

// Cách viết đúng (xanh): bảng của module bằng một hằng đủ schema, kể cả qua
// biến cục bộ; giá trị bind trùng tên schema/bảng không phải chữ SQL.
func cauDung(id string) sq.SelectBuilder {
	bang := pg.IdentQuote(schemaReview, tenBangReview)
	return sq.Select("1").From(bang).Where(sq.Expr(cot("id")+" = ?::text::uuid", id)).
		Where(sq.Eq{cot("comment"): "catalog"}).Where("? <> ''", "inventories")
}
`},
	} {
		t.Run("tenBangTachManh-"+ca.ten, func(t *testing.T) {
			t.Parallel()
			kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": nguonReviewDongThat + ca.ma}))
		})
	}
	// Góc 3: CopyFrom(ctx, pgx.Identifier{…}, cols, src) — COPY vào bảng, kể cả
	// bảng lấy từ request; không phải sink, không phải GoiGhi, hằng tách rời.
	t.Run("copyFrom", func(t *testing.T) {
		t.Parallel()
		dong := thay(t, nguonReviewDongThat, "\t\"github.com/jackc/pgx/v5/pgxpool\"\n",
			"\t\"github.com/jackc/pgx/v5\"\n\t\"github.com/jackc/pgx/v5/pgxpool\"\n")
		kichBanTrenDia(t, voi(map[string]string{
			"internal/catalog/review/store_dynamic.go": dong + `
// copy-hang: COPY vào bảng của module khác (catalog.products, chủ catalog/product).
func (s *storeDong) napLai(ctx context.Context, dong [][]any) (int64, error) {
	return s.db.CopyFrom(ctx, pgx.Identifier{"catalog", "products"}, []string{"id", "name"}, pgx.CopyFromRows(dong)) // ĐỎ(so-huu-dong)
}

// copy-request: bảng và cột lấy từ request.
func (s *storeDong) napBang(ctx context.Context, tv truyVan, dong [][]any) (int64, error) {
	return s.db.CopyFrom(ctx, pgx.Identifier{tv.productID, tv.cursorID}, []string{tv.boLoc.Sort}, pgx.CopyFromRows(dong)) // ĐỎ(L6-sql×2, so-huu-dong)
}

// Cách viết đúng (xanh): COPY vào bảng của chính module, bảng và cột là hằng.
func (s *storeDong) napReview(ctx context.Context, dong [][]any) (int64, error) {
	return s.db.CopyFrom(ctx, pgx.Identifier{schemaReview, tenBangReview}, []string{"id", "rating"}, pgx.CopyFromRows(dong))
}
`,
			// Ngoài store_dynamic.go: bảng ghép từ request cũng đỏ (L6-sql).
			"internal/catalog/review/nap.go": `package review

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (s *storeDong) napTheoTen(ctx context.Context, bang string, dong [][]any) (int64, error) {
	return s.db.CopyFrom(ctx, pgx.Identifier{"catalog", bang}, []string{"id"}, pgx.CopyFromRows(dong)) // ĐỎ(L6-sql)
}
`,
		}))
	})
	// Góc 3, so-huu-dong: DDL và COPY … FROM trên bảng module chỉ được ĐỌC
	// từng bị tính là một lần đọc (quetCauLenh chỉ nhận INSERT/UPDATE/DELETE/
	// TRUNCATE/MERGE). SQL động chỉ đọc/ghi dữ liệu: DDL, COPY, quyền, khoá
	// bảng, bảo trì, thủ tục ⇒ đỏ.
	t.Run("ddl", func(t *testing.T) {
		t.Parallel()
		dong := "// cross-read: catalog.products (chủ: catalog/product)\n\n" +
			thay(t, nguonReviewDongThat, "import (\n\t\"context\"\n", "import (\n\t\"context\"\n\t\"io\"\n")
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": dong + `
// ddl-alter: DDL trên bảng module chỉ được ĐỌC.
func (s *storeDong) doiCot(ctx context.Context) error {
	_, err := s.db.Exec(ctx, "ALTER TABLE catalog.products DROP COLUMN avg_rating") // ĐỎ(so-huu-dong)
	return err
}

// ddl-drop
func (s *storeDong) xoaBang(ctx context.Context) error {
	_, err := s.db.Exec(ctx, "DROP TABLE catalog.products CASCADE") // ĐỎ(so-huu-dong)
	return err
}

// copy-sql-reader: COPY dòng vào catalog.products (module chỉ được ĐỌC bảng này).
func (s *storeDong) napSP(ctx context.Context, r io.Reader) error {
	c, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer c.Release()
	_, err = c.Conn().PgConn().CopyFrom(ctx, r, "COPY catalog.products (id, name) FROM STDIN") // ĐỎ(so-huu-dong)
	return err
}

// ddl-ctl, ddl-ctl-khongdoc: đối chứng của tác tử, đỏ từ trước (câu ghi sai
// cột; bảng không được đọc — nay thêm lỗi DROP).
func (s *storeDong) doiTen(ctx context.Context) error {
	_, err := s.db.Exec(ctx, "UPDATE catalog.products SET name = 'x'") // ĐỎ(so-huu-dong)
	return err
}

func (s *storeDong) xoaTonKho(ctx context.Context) error {
	_, err := s.db.Exec(ctx, "DROP TABLE catalog.inventories") // ĐỎ(so-huu-dong×2)
	return err
}

// Cách viết đúng (xanh): đọc chéo bảng được đọc, khoá dòng FOR UPDATE.
func (s *storeDong) docSP(ctx context.Context, id string) error {
	r, err := s.db.Query(ctx, "SELECT name FROM catalog.products WHERE id = $1 FOR UPDATE", id)
	if err == nil {
		r.Close()
	}
	return err
}
`}))
	})
}

// TestNapRepo_PhanLotReReviewTrenDia tái hiện trên squirrel và pgx THẬT từng
// phần lọt mà hai re-review tìm ra sau đợt sửa cuối 1c.1 (trên bản sao 7d4e55d,
// .superpowers/sdd/2026-09-22-sp1c1-reviews/residual-findings.md R1–R6; mã
// đột biến nguyên văn, chỉ đổi tên hàm cho khỏi trùng khi gộp) — lúc đó
// test/arch XANH, nay mỗi dòng mang `// ĐỎ(…)` đỏ đúng luật, đúng số vi phạm —,
// cùng các lệch từ vựng khác mà lượt vá hẹp tìm thấy khi rà tachToken theo
// scan.l của Postgres 16, và đối chứng phải xanh (nhúng kiểu không phải
// squirrel, generic với kiểu thường, \f/\v/\r ở chỗ vô hại). Mỗi nhóm một
// module tạm: so-huu-dong báo lần ĐỌC một bảng ở dòng đọc đầu tiên của file.
func TestNapRepo_PhanLotReReviewTrenDia(t *testing.T) {
	t.Parallel()
	coSan := map[string]string{
		"internal/platform/pagination/store_dynamic.go": nguonPaginationThat,
		"internal/catalog/review/dto.go":                nguonReviewDto,
	}
	voi := func(them map[string]string) map[string]string {
		ra := maps.Clone(coSan)
		maps.Copy(ra, them)
		return ra
	}
	// R1, R2 (N3, N3b, N3c), R3: Sqlizer mà squirrel không dựng trực tiếp —
	// struct nhúng kiểu squirrel, tham số kiểu khởi tạo bằng kiểu squirrel.
	t.Run("nhungVaGeneric", func(t *testing.T) {
		t.Parallel()
		dong := thay(t, nguonReviewDongThat, "import (\n\t\"context\"\n", "import (\n\t\"context\"\n\t\"encoding/json\"\n")
		kichBanTrenDia(t, voi(map[string]string{
			"internal/catalog/review/store_dynamic.go": dong + `
// R2 / N3: struct ẩn danh nhúng sq.Eq, khoá từ json.Unmarshal; Sqlizer vào
// Where. squirrel v1.5.4 in khoá nguyên văn: {"Eq":{"1=1) OR (SELECT
// pg_sleep(5)) IS NULL OR (1":1}} ⇒ WHERE 1=1) OR (SELECT pg_sleep(5)) ….
func (s *storeDong) n3(ctx context.Context, tv truyVan) error {
	var loc struct{ sq.Eq } // ĐỎ(L6-sql)
	json.Unmarshal([]byte(tv.productID), &loc) // ĐỎ(L6-sql) S32: vật chứa lọt
	var q sq.Sqlizer = loc // ĐỎ(L6-sql) S32: vật chứa vào interface
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(q).ToSql()
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// Đối chứng của reviewer, đỏ từ trước: sq.Expr(tv.productID) cùng chỗ.
func (s *storeDong) n3DoiChung(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(sq.Expr(tv.productID)).ToSql() // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// N3b: cùng struct ở vị trí bind — squirrel nở Sqlizer ở bind (WHERE TRUE AND
// 1=1) OR (SELECT pg_sleep(5)) …).
func (s *storeDong) n3b(ctx context.Context, tv truyVan) error {
	var loc struct{ sq.Eq } // ĐỎ(L6-sql)
	json.Unmarshal([]byte(tv.productID), &loc) // ĐỎ(L6-sql) S32: vật chứa lọt
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(sq.Expr("TRUE AND ?", loc)).ToSql()
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// N3c: alias khai ở đây; zz_loc.go (không import squirrel) nhúng qua alias.
type LocEq = sq.Eq

func (s *storeDong) chayLoc(ctx context.Context, q sq.Sqlizer) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(q).ToSql()
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// R1: T(m) qua tham số kiểu khởi tạo bằng sq.Lt, trả interface — squirrel
// v1.5.4 ra ‵… WHERE 1=1) OR (true < $1‵.
func thanh[T interface{ ~map[string]interface{}; sq.Sqlizer }](m map[string]interface{}) sq.Sqlizer { return T(m) } // ĐỎ(L6-sql)

func (s *storeDong) r1(ctx context.Context, x string) error {
	m := map[string]interface{}{x: 1}
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(thanh[sq.Lt](m)).ToSql() // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// R1, biến thể any(T(m)).(sq.Sqlizer) với sq.Eq: ràng buộc không nhắc
// squirrel, chỉ chỗ khởi tạo đỏ.
func thanhAny[T ~map[string]interface{}](m map[string]interface{}) sq.Sqlizer { return any(T(m)).(sq.Sqlizer) }

func (s *storeDong) r1Any(ctx context.Context, x string) error {
	m := map[string]interface{}{x: 1}
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(thanhAny[sq.Eq](m)).ToSql() // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// R1, đối chứng của reviewer, đỏ từ trước: trả thẳng T — map squirrel không
// sạch ở Where; nay thêm vi phạm ở chỗ khởi tạo.
func thanhT[T ~map[string]interface{}](m map[string]interface{}) T { return T(m) }

func (s *storeDong) r1T(ctx context.Context, x string) error {
	m := map[string]interface{}{x: 1}
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(thanhT[sq.Eq](m)).ToSql() // ĐỎ(L6-sql×2)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// R1, biến thể file ngoài: alias ở đây, doi[eqAlias] ở zz_ngoai.go.
type sqlz = sq.Sqlizer
type eqAlias = sq.Eq

func (s *storeDong) chayZ(ctx context.Context, z sqlz) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(z).ToSql()
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// R3 / N2: ghi khoá qua tham số kiểu khởi tạo bằng sq.Eq, trả sq.Sqlizer —
// locTheo[sq.Eq]("1=1 OR id") ra ‵WHERE 1=1 OR id = ?‵.
func locTheo[T interface{ ~map[string]any; sq.Sqlizer }](khoa string) sq.Sqlizer { t := T{}; t[khoa] = 1; return t } // ĐỎ(L6-sql)

func (s *storeDong) r3(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).Where(locTheo[sq.Eq](tv.productID)).ToSql() // ĐỎ(L6-sql)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// Đối chứng (xanh): nhúng kiểu không phải của squirrel (kiểu của module, của
// thư viện ngoài), generic với kiểu thường.
type dongMoc struct {
	dongReview
	time.Time
}

func dau[T any](xs []T) T { return xs[0] }

func (s *storeDong) xanh(ctx context.Context, tv truyVan) error {
	var d struct{ dongMoc }
	d.ID = uuid.UUID{}
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).From(pg.IdentQuote(schemaReview, tenBangReview)).
		Where(sq.Expr(cot("product_id")+" = ?::text::uuid", dau([]string{tv.productID}))).ToSql()
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}
`,
			"internal/catalog/review/zz_loc.go": `package review

import (
	"context"
	"encoding/json"
)

// N3c: file không import squirrel nhúng sq.Eq qua alias LocEq.
func (s *storeDong) nhanLoc(ctx context.Context, body []byte) error {
	var loc struct{ LocEq } // ĐỎ(L6-sql)
	json.Unmarshal(body, &loc) // ĐỎ(L6-sql) S32: vật chứa lọt
	return s.chayLoc(ctx, loc) // ĐỎ(L6-sql) S32: vật chứa lọt
}
`,
			"internal/catalog/review/zz_ngoai.go": `package review

import "context"

func doi[T ~map[string]interface{}](m map[string]interface{}) any { return T(m) }

// R1, biến thể file ngoài: alias của store_dynamic.go làm đối số kiểu.
func (s *storeDong) ngoai(ctx context.Context, x string) error {
	return s.chayZ(ctx, doi[eqAlias](map[string]interface{}{x: 1}).(sqlz)) // ĐỎ(L6-sql)
}

// Đối chứng (xanh): cùng generic, đối số kiểu thường.
func (s *storeDong) ngoaiXanh() map[string]interface{} {
	m, _ := doi[map[string]interface{}](nil).(map[string]interface{})
	return m
}
`,
		}))
	})
	// R4: \f giữa schema và dấu chấm — Postgres coi \f là khoảng trắng.
	t.Run("lexerF", func(t *testing.T) {
		t.Parallel()
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": nguonReviewDongThat + `
// R4 / S1: scan.l: space [ \t\n\r\f\v] — tachToken từng coi \f là dấu câu.
func (s *storeDong) r4(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("count(*)").From("catalog\f.inventories").Where(sq.Expr("TRUE AND ? <> ''", tv.productID)).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// Đối chứng (xanh): \f, \v, \r ở chỗ vô hại — quanh từ khoá, trong chuỗi,
// quanh tên bảng của chính module.
func (s *storeDong) voHai(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("count(*)\f").From("\v"+bangReview+"\r").
		Where(sq.Expr("\fTRUE AND ? <> '\v\r'\r", tv.productID)).ToSql()
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}
`}))
	})
	// R5, R6 và các lệch từ vựng khác khi rà tachToken theo scan.l.
	t.Run("lexerCR", func(t *testing.T) {
		t.Parallel()
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": nguonReviewDongThat + `
// R5 / S2: comment -- kết thúc ở \r (scan.l: non_newline [^\n\r]).
func (s *storeDong) r5(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("count(*) -- tổng\r, (SELECT sum(i.quantity) FROM catalog.inventories i)").From(pg.IdentQuote(schemaReview, tenBangReview)).Where(sq.Expr("TRUE AND ? <> ''", tv.productID)).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// R6 / S3: \f đứng đầu hằng DDL.
func (s *storeDong) r6(ctx context.Context) error {
	sql, args, err := sq.Expr("\fDROP TABLE catalog.product_reviews").ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	s.db.Exec(ctx, sql, args...)
	return nil
}

// Rà scan.l: chuỗi E'…' nối qua xuống dòng giữ chế độ E (xqs → xe) — \' không
// đóng chuỗi; tachToken từng mở chuỗi thường mới nên giấu phần SQL sau đó.
func (s *storeDong) eNoiDong(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id"), "E'x'\n'a\\'' , (SELECT 1 FROM catalog.categories) , 'z'").From(pg.IdentQuote(schemaReview, tenBangReview)).Where(sq.Expr("TRUE AND ? <> ''", tv.productID)).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// Rà scan.l: thẻ dollar so theo BYTE (dolq_start [A-Za-z\200-\377_]) — "ư"
// ngoài Latin-1 mà regexp của tachToken từng so theo rune.
func (s *storeDong) theDollar(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id"), "$ư$'$ư$ AS x, (SELECT 1 FROM catalog.category_closures) AS y").From(pg.IdentQuote(schemaReview, tenBangReview)).Where(sq.Expr("TRUE AND ? <> ''", tv.productID)).ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	s.db.Query(ctx, sql, args...)
	return nil
}

// Rà scan.l: E'…' (và U&'…') là MỘT token chuỗi — DO E'…' là khối DO.
func (s *storeDong) doChuoiE(ctx context.Context) error {
	sql, args, err := sq.Expr("DO E'BEGIN DELETE FROM catalog.products; END'").ToSql() // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	s.db.Exec(ctx, sql, args...)
	return nil
}
`}))
	})
}

// TestNapRepo_NenS32TrenDia tái hiện trên squirrel và pgx THẬT phần nền S32
// của lát 1c.2 (spec SP1 §12.B, ADR-004 §5 khoảng trống (e), (i), (f)), làm
// trước store_dynamic.go thứ ba:
//   - (e) vật chứa map squirrel: đột biến NGUYÊN VĂN của tác tử phá luật sau
//     lượt vá hẹp 1c.1 (.superpowers/sdd/2026-09-22-sp1c1-reviews/
//     va-hep-ket-qua.json, pha.new_breakage, trên bản sao 94a15ba; chỉ đổi tên
//     hàm cho khỏi trùng khi gộp ba biến thể) — lúc đó test/arch XANH, nay đỏ
//     đúng dòng json.Unmarshal; đối chứng của tác tử (Unmarshal thẳng &m) đỏ
//     từ trước; rows.Scan qua vật chứa; ca âm của hợp đồng xanh;
//   - (i) câu ĐỌC không schema — From/LeftJoin của squirrel, FROM trong hằng,
//     câu hằng vào sink — đỏ; CTE khai trong hằng của cùng file (dạng CTE
//     MATERIALIZED của listing), subquery FROM (…), hàm unnest(…) xanh;
//   - (f) đột biến NGUYÊN VĂN của re-review (rereview.new_breakage, mutX11):
//     \v trước xuống dòng sau chuỗi E'…' từng làm tachToken nối chuỗi và giấu
//     catalog.inventories; đối chứng bỏ tiền tố E đỏ từ trước.
func TestNapRepo_NenS32TrenDia(t *testing.T) {
	t.Parallel()
	coSan := map[string]string{
		"internal/platform/pagination/store_dynamic.go": nguonPaginationThat,
		"internal/catalog/review/dto.go":                nguonReviewDto,
	}
	voi := func(them map[string]string) map[string]string {
		ra := maps.Clone(coSan)
		maps.Copy(ra, them)
		return ra
	}
	t.Run("vatChua", func(t *testing.T) {
		t.Parallel()
		dong := thay(t, nguonReviewDongThat, "import (\n\t\"context\"\n", "import (\n\t\"context\"\n\t\"encoding/json\"\n")
		dong = thay(t, dong, "\tvar boQua int64\n", "\tdk = append(dk, locTuJSON([]byte(tv.productID)))\n"+
			"\tdk = append(dk, locTuJSONMang([]byte(tv.productID)))\n"+
			"\tdk = append(dk, locTuJSONStruct([]byte(tv.productID)))\n\tvar boQua int64\n")
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": dong + `
// pha.new_breakage (m_p1): map sạch đặt vào slice, decode slice — json dùng lại
// map có sẵn trong phần tử —, rồi trả map gốc.
func locTuJSON(b []byte) sq.Sqlizer {
	m := sq.Eq{}
	ds := []sq.Eq{m}
	_ = json.Unmarshal(b, &ds) // ĐỎ(L6-sql)
	return m
}

// Biến thể m_arr: mảng.
func locTuJSONMang(b []byte) sq.Sqlizer {
	m := sq.Eq{}
	ds := [1]sq.Eq{m}
	_ = json.Unmarshal(b, &ds) // ĐỎ(L6-sql)
	return m
}

// Biến thể m_st: field struct.
func locTuJSONStruct(b []byte) sq.Sqlizer {
	m := sq.Eq{}
	loc := struct{ E sq.Eq }{E: m}
	_ = json.Unmarshal(b, &loc) // ĐỎ(L6-sql)
	return m
}

// Đối chứng m_c1 của tác tử, đỏ từ trước: Unmarshal thẳng &m.
func locTuJSONDoiChung(b []byte) sq.Sqlizer {
	m := sq.Eq{}
	_ = json.Unmarshal(b, &m) // ĐỎ(L6-sql×2)
	return m // ĐỎ(L6-sql)
}

// rows.Scan ghi qua vật chứa: pgx quét jsonb bằng json.Unmarshal.
func (s *storeDong) quetVatChua(ctx context.Context, b []byte) (sq.Sqlizer, error) {
	m := sq.Eq{}
	ds := []sq.Eq{m}
	if err := s.db.QueryRow(ctx, "SELECT $1::jsonb", b).Scan(&ds); err != nil { // ĐỎ(L6-sql)
		return nil, err
	}
	return m, nil
}

// Ca âm của hợp đồng (xanh): Sqlizer là interface — append vào sq.And,
// sq.And{…}, []sq.Sqlizer đưa cho sq.And không phải vật chứa map squirrel.
func locAm(tv truyVan) sq.Sqlizer {
	dk := sq.And{sq.Eq{cot("rating"): tv.boLoc.Rating}}
	dk = append(dk, sq.Eq{cot("product_id"): tv.productID})
	ds := []sq.Sqlizer{sq.Eq{cot("user_id"): tv.cursorID}}
	return append(dk, sq.And(ds))
}
`}))
	})
	t.Run("cauDoc", func(t *testing.T) {
		t.Parallel()
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": nguonReviewDongThat + `
// Câu ĐỌC không schema: bảng thật do search_path quyết định.
func (s *storeDong) docThieuSchema(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).
		From(pg.IdentQuote(schemaReview, tenBangReview)).
		LeftJoin("product_skus k ON k.id = ?", tv.cursorID). // ĐỎ(so-huu-dong)
		Where(sq.Expr("EXISTS (SELECT 1 FROM inventories i WHERE i.product_id = ?::text::uuid)", tv.productID)). // ĐỎ(so-huu-dong)
		ToSql()
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	rows.Close()
	rows, err = s.db.Query(ctx, "SELECT id FROM product_reviews WHERE id = $1", tv.productID) // ĐỎ(so-huu-dong)
	if err != nil {
		return err
	}
	rows.Close()
	return nil
}

func cauSanPham() sq.SelectBuilder {
	return sq.Select("p.id").From("products p") // ĐỎ(so-huu-dong)
}

// Mọi method mà squirrel in "JOIN "/"FROM " ngay trước đối số đầu.
func cauJoinKhac(tv truyVan) sq.SelectBuilder {
	return cauDanhSach(tv, sortAllowlist["recent"]).
		RightJoin("product_skus a ON true"). // ĐỎ(so-huu-dong)
		InnerJoin("product_skus b ON true"). // ĐỎ(so-huu-dong)
		CrossJoin("product_skus c") // ĐỎ(so-huu-dong)
}

func capNhatTu(id string) sq.UpdateBuilder {
	return sq.Update(bangReview).Set("helpful_count", 0).From("review_votes v").Where("id = ?", id) // ĐỎ(so-huu-dong)
}

// Xanh: CTE khai trong hằng của cùng file (dạng CTE MATERIALIZED của
// listing), subquery FROM (…), hàm unnest(…).
const cteSo = "WITH o AS MATERIALIZED (SELECT r.id, row_number() OVER (ORDER BY r.created_at DESC, r.id DESC) AS rn " +
	"FROM " + bangReview + " r WHERE r.product_id = ?::text::uuid)"

func (s *storeDong) docCTE(ctx context.Context, tv truyVan) error {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(cot("id")).
		Prefix(cteSo, tv.productID).
		From("o").
		Join(pg.IdentQuote(schemaReview, tenBangReview)+" ON "+cot("id")+" = o.id").
		Where(sq.Expr("o.rn > (SELECT rn FROM o WHERE o.id::text = ?)", tv.cursorID)).
		Where(sq.Expr(cot("id")+" IN (SELECT x FROM unnest(?::uuid[]) x)", "{}")).
		Where(sq.Expr("EXISTS (SELECT 1 FROM (SELECT 1) t)")).
		OrderBy("o.rn").ToSql()
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	rows.Close()
	return nil
}
`}))
	})
	t.Run("lexerV", func(t *testing.T) {
		t.Parallel()
		kichBanTrenDia(t, voi(map[string]string{"internal/catalog/review/store_dynamic.go": nguonReviewDongThat + `
// rereview.new_breakage (mutX11): scan.l quotecontinue chỉ nhận [ \t\f] trước
// xuống dòng — '\v\n' cắt sự nối, Postgres thấy catalog.inventories (hay báo
// lỗi cú pháp); tachToken từng nối chuỗi E'…' và giấu nó.
func (s *storeDong) mutX11(ctx context.Context, tv truyVan) {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("E'x'\v\n'a\\' , (SELECT 1 FROM catalog.inventories) , 'z'").From(pg.IdentQuote(schemaReview, tenBangReview)).Where(sq.Expr("TRUE AND ? <> ''", tv.productID)).ToSql() // ĐỎ(so-huu-dong)
	_ = err
	s.db.Query(ctx, sql, args...)
}

// Đối chứng của re-review, đỏ từ trước: bỏ tiền tố E.
func (s *storeDong) mutX11DoiChung(ctx context.Context, tv truyVan) {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("'x'\v\n'a\\' , (SELECT 1 FROM catalog.categories) , 'z'").From(pg.IdentQuote(schemaReview, tenBangReview)).Where(sq.Expr("TRUE AND ? <> ''", tv.productID)).ToSql() // ĐỎ(so-huu-dong)
	_ = err
	s.db.Query(ctx, sql, args...)
}
`}))
	})
}
