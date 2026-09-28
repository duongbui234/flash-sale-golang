package arch

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
)

// Phần LUẬT của test kiến trúc: hàm thuần, nhận Repo (package + import + file)
// và Policy (dữ liệu ADR-004, xem policy_test.go), trả danh sách vi phạm.
// Không exec, không đọc đĩa ⇒ unit test được bằng dữ liệu tổng hợp
// (rules_unit_test.go); phần nạp dữ liệu từ repo thật ở deps_test.go.
//
// Luật (ADR-004 §5, những luật compiler KHÔNG ép):
//
//	L1-platform   internal/platform/** không phụ thuộc context nào (trực tiếp,
//	              gián tiếp, kể cả trong file test); trong module chỉ import
//	              platform/** và events (+ test/** trong file test).
//	L3-allowlist  import chéo module giữa các module nghiệp vụ (dưới context)
//	              phải có trong allowlist, mức module, áp cả trong một context;
//	              cạnh khai mà không còn import nào dùng cũng đỏ.
//	L3-dag        import chéo context phải theo DAG; context không import
//	              health/proxy.
//	L4-events     internal/events chỉ import stdlib + uuid + decimal.
//	L5-handler    handler*.go (trừ _test.go) không import database/sql, hệ pgx
//	              của jackc, internal/platform/pg hay package *db của module.
//	              Chỉ xét IMPORT (xem laImportDB).
//	L5-kieu       handler*.go (trừ _test.go) trong internal/ không dùng object
//	              hay kiểu của các package đó qua BẤT KỲ đường nào — theo
//	              go/types (File.DungKieu), ADR-004 §8.1.
//	L6-squirrel   squirrel chỉ được import trong store_dynamic.go; thư viện
//	              bên trong của nó (lann/builder, lann/ps) không được import ở
//	              đâu cả.
//	L6-sql        mọi file không _test.go ngoài cây test/: đối số chữ SQL của
//	              mọi sink DB là hằng biên dịch; trong store_dynamic.go thì là
//	              hằng hoặc kết quả ToSql() của squirrel, và chữ SQL truyền cho
//	              squirrel theo văn phạm xuất xứ; ngoài store_dynamic.go không
//	              được DÙNG squirrel, dù không import — theo go/types
//	              (File.SQL), spec SP1 §12.2. Luật so-huu-dong của SQL động ở
//	              ownership_test.go.
//	platformdb    chỉ platform/** và health import internal/platform/platformdb.
//	mirror        chỉ mirrorDuocImport import internal/platform/mirror (spec
//	              SP1 §4.3).
//	shadowproxy   cmd/shadowproxy không phụ thuộc (kể cả gián tiếp)
//	              platform/pg|redis|mq|es hay context nào; bao đóng phụ thuộc
//	              của nó — kể cả phần NGOÀI module theo go list -deps (R-12) —
//	              không kéo driver (tiền tố shadowProxyCanImport).
//	bo-cuc        thư mục internal/<x> phải được ADR khai; thư mục gom nhóm
//	              (internal, internal/platform, context nhiều module) không có .go;
//	              dưới internal/<ctx>/internal/ chỉ internal/<ctx>/internal/<ctx>db
//	              có file .go.
//	policy        chính dữ liệu policy sai: DAG có vòng, allowlist trái DAG /
//	              thiếu lý do / khai trùng, ngoại lệ thừa / thiếu lý do / nhắm
//	              luật policy (vi phạm policy không miễn được).
//
// Luật 2 (<ctx>db chỉ context đó import) do compiler ép qua internal/. Luật 7
// (time.Now) do scripts/lint-no-time-now.sh ép.

// Pkg là một package của module chính, rút gọn về đúng thứ luật cần.
type Pkg struct {
	Rel         string   // thư mục so với gốc module, dạng "internal/catalog/shop"; "" là gốc
	Name        string   // tên trong mệnh đề package (vd "platformdb"; L5 xét cả tên này)
	Imports     []string // import trực tiếp của file KHÔNG phải _test.go
	TestImports []string // import trực tiếp của file _test.go (cả package x_test)
}

// File là một file .go, cho luật mức file (L5, L5-kieu, L6, bo-cuc).
type File struct {
	Rel     string // "internal/catalog/shop/handler.go"
	Imports []string
	// DungKieu: chỉ có ở handler*.go (không _test) thuộc package trong
	// internal/ — mọi chỗ file dùng object hay kiểu của package KHÁC, theo
	// go/types (deps_test.go, napKieu). Luật L5-kieu đọc trường này.
	DungKieu []DungKieu
	// SQL: chỉ có ở file xét SQL (laFileXetSQL: không _test.go, ngoài cây
	// test/) — mọi lời gọi sink DB, mọi chỗ chữ SQL đi vào squirrel, mọi chỗ
	// dùng squirrel ngoài store_dynamic.go, mọi kiểu tự cài interface chèn chữ
	// SQL, kèm xuất xứ, theo go/types (sql_test.go, choSQLCuaPkg). Luật L6-sql
	// đọc trường này.
	SQL []ChoSQL
	// SoDungSquirrel: số chỗ file tham chiếu hàm/method của squirrel (gọi
	// hay lấy giá trị hàm), theo go/types — ở MỌI file xét SQL, kể cả
	// store_dynamic.go. Chỉ để chốt "không xanh rỗng": chính bộ dò này sinh
	// ChoSQL LoaiDungSquirrel ở file khác store_dynamic.go.
	SoDungSquirrel int
	// SoKhoiTaoGeneric: số lời khởi tạo hàm/kiểu generic (go/types
	// Info.Instances) mà L6-sql thấy trong file — chỉ để chốt "không xanh
	// rỗng": luật cấm khởi tạo generic với kiểu squirrel (sql_test.go,
	// xetKhoiTaoGeneric) mù nếu Info.Instances không được ghi.
	SoKhoiTaoGeneric int
	// HangSQL, ViTriBang, GoiGhi, CrossRead: chỉ có ở store_dynamic.go
	// (sql_test.go, choSQLCuaPkg). Luật so-huu-dong (ownership_test.go) đọc
	// các trường này.
	HangSQL []HangSQL
	// ViTriBang: hằng mà squirrel in NGAY SAU "FROM " hay "JOIN " — mảnh gập
	// được ở đầu đối số from/join của SelectBuilder.From, UpdateBuilder.From,
	// SelectBuilder.Join/LeftJoin/RightJoin/InnerJoin/CrossJoin (sql_test.go,
	// viTriBang). Mỗi mục cũng là một HangSQL (cùng Dong, cùng GiaTri); token
	// đầu của nó là tên bảng ĐỌC, phải ghi schema (S32).
	ViTriBang []HangSQL
	GoiGhi    []GoiGhi
	CrossRead []string // phần sau "cross-read:" của từng dòng comment // đứng trước mệnh đề package
}

// HangSQL là một hằng chuỗi của store_dynamic.go ở dòng Dong: một giá trị có
// thể của biểu thức GẬP được lớn nhất (sql_test.go, giaTriHang) — hằng biên
// dịch, phép +, pg.IdentQuote(…)/pgx.Identifier{…} của toàn hằng (GiaTri là
// chuỗi đã quote như IdentQuote trả), biến cục bộ và hàm không export khai
// trong file mà mọi nguồn gập được; cộng các đoạn phần hằng liền nhau của
// pg.IdentQuote/pgx.Identifier có phần không phải hằng, kèm "." ở phía còn
// phần khác (`"catalog".`). Hằng ở vị trí bind không tính.
type HangSQL struct {
	Dong   int
	GiaTri string
}

// GoiGhi là lời gọi đặt bảng đích của câu GHI squirrel (Insert, Update, Delete,
// Replace; DeleteBuilder.From, InsertBuilder.Into, UpdateBuilder.Table) hay
// CopyFrom của pgx ở dòng Dong. Bang là giá trị hằng (gập được, duy nhất) của
// đối số tên bảng, "" nếu không phải.
type GoiGhi struct {
	Dong int
	Ham  string
	Bang string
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

// ChoSQL là một chỗ chữ SQL đi vào DB hay vào squirrel, ở dòng Dong, kèm XUẤT
// XỨ của chữ đó (sql_test.go, choSQLCuaPkg). Các loại:
//
//   - LoaiSink: đối số chữ SQL của một SINK DB. Sink = hàm hay method của
//     github.com/jackc/pgx… và database/sql có tham số string tên sql/query
//     (Query, QueryRow, Exec, Prepare, Batch.Queue, PgConn.ExecParams…), cộng
//     MỌI method Exec|Query|QueryRow có chữ ký (context.Context, string,
//     ...any) bất kể package — bắt cả DBTX của sqlc và interface bọc viết tay
//     —, method của interface tự khai khớp tên và tham số một sink, field
//     pgx.QueuedQuery.SQL / pgproto3.Parse.Query / pgproto3.Query.String /
//     mọi field chữ của pgx.TxOptions, tên bảng và cột của CopyFrom (pgx), và
//     giá trị hàm/method sink (không gọi ngay: khac).
//   - LoaiSquirrel: "vị trí chữ" của squirrel trong store_dynamic.go — mọi
//     đối số truyền cho hàm/method của squirrel (kể cả qua interface tự khai
//     khớp), trừ tham số bind theo tên (value; variadic args, values, rest,
//     dest) và context; phần tử của And/Or/ConcatExpr; khoá của map squirrel
//     (literal, x[k] = v, literal map trong sq.Eq(…)) và map thường truyền
//     thẳng; mọi chỗ DÙNG giá trị map squirrel; giá trị hàm của squirrel.
//   - LoaiLimit: .Limit()/.Offset() của squirrel — in số vào chữ SQL.
//   - LoaiDungSquirrel: chỗ dùng squirrel ngoài store_dynamic.go.
//   - LoaiTuCai: kiểu tự cài Sqlizer/PlaceholderFormat/QueryRewriter.
//   - LoaiCam: đường mà chữ SQL đi qua không kiểm được, cấm hẳn — sq.ConcatExpr
//     (trong store_dynamic.go), giao thức thô của pgconn, ghi field sink ngoài
//     literal/phép gán/&field, struct nhúng kiểu squirrel, khởi tạo generic với
//     kiểu squirrel và tham số kiểu có ràng buộc nhắc kiểu squirrel.
type ChoSQL struct {
	Dong   int
	Loai   string // LoaiSink | LoaiSquirrel | LoaiLimit | LoaiDungSquirrel | LoaiTuCai | LoaiCam
	Nhan   string // hàm nhận chữ SQL, vd "pool.QueryRow", "SelectBuilder.OrderBy"
	Ma     string // biểu thức chữ SQL (rút gọn), vd "q", `fmt.Sprintf("… %s", x)`
	XuatXu string // XuatXuHang | XuatXuToSql | XuatXuVanPham | XuatXuKhac
}

const (
	LoaiSink     = "sink"     // đối số chữ SQL của một sink DB
	LoaiSquirrel = "squirrel" // chữ SQL truyền cho squirrel
	LoaiLimit    = "limit"    // .Limit()/.Offset() của squirrel
	// LoaiDungSquirrel: một chỗ DÙNG squirrel ở file khác store_dynamic.go —
	// gọi hay lấy giá trị hàm/method của squirrel, literal/chuyển kiểu/make
	// kiểu của squirrel, ghi khoá/phần tử hay append vào map/slice của
	// squirrel, dùng giá trị map squirrel. Chỉ sinh ngoài store_dynamic.go.
	LoaiDungSquirrel = "dung-squirrel"
	// LoaiTuCai: một kiểu khai trong file xét SQL tự cài interface mà thư
	// viện gọi để lấy CHỮ SQL — ToSql() (string, []interface{}, error) của
	// squirrel.Sqlizer, ReplacePlaceholders(string) (string, error) của
	// squirrel.PlaceholderFormat (method không đến từ squirrel), RewriteQuery
	// của pgx.QueryRewriter (method không đến từ pgx).
	LoaiTuCai = "tu-cai"
	// LoaiCam: một đường mà chữ SQL đi qua không kiểm được, nên cấm hẳn ở mọi
	// file xét SQL (sql_test.go) — Ma ghi lý do: sq.ConcatExpr trong
	// store_dynamic.go; PgConn.Frontend/Conn/Hijack và hook transport của
	// pgconn.Config; chuyển kiểu sang kiểu có field sink, struct trùng cấu
	// trúc, Decode/Unmarshal* của nó, giá trị chứa nó lọt ra hàm ngoài module
	// và ngoài pgx hay vào interface; struct nhúng kiểu squirrel; khởi tạo
	// generic có đối số kiểu chứa kiểu squirrel, tham số kiểu có ràng buộc
	// nhắc kiểu squirrel (squirrel chỉ được dùng trực tiếp).
	LoaiCam = "cam"

	XuatXuHang  = "hang"  // hằng biên dịch: go/types biết giá trị (Types[e].Value)
	XuatXuToSql = "tosql" // biến cục bộ mà mọi phép gán là kết quả thứ nhất của ToSql() của squirrel
	// XuatXuVanPham: đúng văn phạm xuất xứ (sql_test.go, phanTich.laChu) — hằng,
	// pg.IdentQuote(…), phép + của chúng, biến cục bộ mà mọi phép gán đều như
	// vậy, hàm không export cùng package trả chữ như vậy.
	XuatXuVanPham = "vanpham"
	XuatXuKhac    = "khac" // mọi thứ còn lại: tham số, field, biến package, Sprintf…
)

// Repo là toàn bộ dữ liệu đầu vào của luật.
type Repo struct {
	Module string // đường dẫn module, vd "github.com/ddevtk/flash-sale-golang"
	Pkgs   []Pkg
	Files  []File
	// DepsNgoai: import trực tiếp (không test) của từng package NGOÀI module
	// (thư viện ngoài và stdlib) trong bao đóng `go list -deps
	// ./cmd/shadowproxy`. Luật shadowproxy đi xuyên qua chúng để bắt driver
	// bị kéo vào gián tiếp qua thư viện ngoài (R-12). nil: package ngoài
	// module là lá (dữ liệu tổng hợp không khai).
	DepsNgoai map[string][]string
}

// Canh là một cạnh phụ thuộc. Trong DAG: đầu mút là <context> hoặc
// <context>/<module>. Trong allowlist: đầu mút là khoá module — <context một
// module> hoặc <context nhiều module>/<module> — và LyDo bắt buộc.
type Canh struct{ Tu, Den, LyDo string }

// NgoaiLe miễn MỌI vi phạm có cùng cặp (Luat, ChoNao) — xem ngoaiLeADR004 về
// độ rộng của ChoNao theo từng luật. Không miễn được luật policy.
type NgoaiLe struct{ Luat, ChoNao, LyDo string }

// Policy là dữ liệu kiến trúc mà luật đọc (ADR-004 → policy_test.go).
type Policy struct {
	Contexts  map[string]bool // tên context → true nếu nhiều module
	DAG       []Canh
	Allowlist []Canh
	NgoaiLe   []NgoaiLe
}

// ViPham là một vi phạm. ChoNao là thư mục package hoặc file (tương đối),
// hoặc mục policy bị lỗi.
type ViPham struct{ Luat, ChoNao, ChiTiet string }

func (v ViPham) String() string { return fmt.Sprintf("[%s] %s: %s", v.Luat, v.ChoNao, v.ChiTiet) }

const (
	LuatBoCuc           = "bo-cuc"
	LuatPlatform        = "L1-platform"
	LuatAllowlist       = "L3-allowlist"
	LuatDAG             = "L3-dag"
	LuatEvents          = "L4-events"
	LuatHandler         = "L5-handler"
	LuatHandlerKieu     = "L5-kieu"
	LuatSquirrel        = "L6-squirrel"
	LuatSQL             = "L6-sql"
	LuatPlatformDB      = "platformdb"
	LuatKhongImportTest = "khong-import-test"
	LuatMirror          = "mirror"
	LuatShadow          = "shadowproxy"
	LuatPolicy          = "policy"
)

var luatBiet = map[string]bool{
	LuatBoCuc: true, LuatPlatform: true, LuatAllowlist: true, LuatDAG: true, LuatEvents: true,
	LuatHandler: true, LuatHandlerKieu: true, LuatSquirrel: true, LuatSQL: true, LuatPlatformDB: true, LuatMirror: true,
	LuatShadow: true, LuatPolicy: true, LuatKhongImportTest: true,
}

// KiemTra chạy mọi luật, áp ngoại lệ, trả vi phạm đã sắp xếp.
func KiemTra(r Repo, p Policy) []ViPham {
	c := &chiMuc{r: r, p: p, pkg: map[string]*Pkg{}, allow: map[Canh]bool{}}
	for i := range r.Pkgs {
		c.pkg[r.Pkgs[i].Rel] = &r.Pkgs[i]
	}
	for _, e := range p.Allowlist {
		c.allow[Canh{Tu: e.Tu, Den: e.Den}] = true
	}

	var vs []ViPham
	for _, luat := range []func() []ViPham{
		c.kiemPolicy, c.luatBoCuc, c.luatPlatform, c.luatCheoModule, c.luatEvents,
		c.luatHandler, c.luatHandlerKieu, c.luatSquirrel, c.luatSQL, c.luatPlatformDB, c.luatMirror, c.luatShadowProxy,
		c.luatKhongImportTest,
	} {
		vs = append(vs, luat()...)
	}
	vs = apNgoaiLe(vs, p.NgoaiLe)
	sort.Slice(vs, func(i, j int) bool { return vs[i].String() < vs[j].String() })
	return vs
}

type chiMuc struct {
	r     Repo
	p     Policy
	pkg   map[string]*Pkg // Rel → package
	allow map[Canh]bool   // (Tu, Den) của allowlist, LyDo để rỗng
}

// ---- phân loại vị trí trên cây ADR-004 §4 ----

const (
	loaiPlatform = "platform"
	loaiEvents   = "events"
	loaiHealth   = "health"
	loaiProxy    = "proxy"
	loaiContext  = "context"
	loaiNgoai    = "ngoai" // không nằm dưới internal/<x>/: cmd, test, db, spike, gốc
)

type viTri struct {
	loai      string
	ctx       string // tên context (loai == loaiContext)
	module    string // khoá module: "catalog/shop", "search"; "catalog/internal" là phần dùng chung
	dungChung bool   // internal/<ctx nhiều module>/internal/** — sqlc riêng vùng
	la        bool   // context không có trong policy
}

// viTri phân loại một thư mục. Context = thư mục con trực tiếp của internal/
// trừ platform, events, health, proxy — KỂ CẢ thư mục chưa khai (la = true):
// thư mục lạ vẫn được đối xử như context (platform không được import nó,
// DAG không có cạnh nào tới nó), đồng thời luật bo-cuc báo nó chưa khai.
func (c *chiMuc) viTri(rel string) viTri {
	ps := strings.Split(rel, "/")
	if len(ps) < 2 || ps[0] != "internal" {
		return viTri{loai: loaiNgoai}
	}
	switch ps[1] {
	case loaiPlatform, loaiEvents, loaiHealth, loaiProxy:
		return viTri{loai: ps[1]}
	}
	nhieu, co := c.p.Contexts[ps[1]]
	v := viTri{loai: loaiContext, ctx: ps[1], module: ps[1], la: !co}
	if nhieu && len(ps) >= 3 {
		v.module = ps[1] + "/" + ps[2]
		v.dungChung = ps[2] == "internal"
	}
	return v
}

// relCua trả đường dẫn tương đối nếu imp thuộc module chính.
func (c *chiMuc) relCua(imp string) (string, bool) { return relTrongModule(c.r.Module, imp) }

func relTrongModule(module, imp string) (string, bool) {
	if imp == module {
		return "", true
	}
	if rest, ok := strings.CutPrefix(imp, module+"/"); ok {
		return rest, true
	}
	return "", false
}

// duoi: rel là goc hoặc nằm trong cây goc.
func duoi(rel, goc string) bool { return rel == goc || strings.HasPrefix(rel, goc+"/") }

func duoiMot(rel string, gocs []string) bool {
	return slices.ContainsFunc(gocs, func(g string) bool { return duoi(rel, g) })
}

// laStd: đúng quy tắc của cmd/go (search.IsStandardImportPath) — phần tử đầu
// của đường dẫn không có dấu chấm. Chỉ gọi cho import NGOÀI module.
func laStd(imp string) bool {
	dau, _, _ := strings.Cut(imp, "/")
	return !strings.Contains(dau, ".")
}

// hop: hợp các tập, đã sắp xếp, không lặp.
func hop(ds ...[]string) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func trongTest(test bool) string {
	if test {
		return " (trong file _test.go)"
	}
	return ""
}

// duongDi duyệt theo chiều rộng các package TRONG module mà goc phụ thuộc.
// Bước đầu theo import của goc (kèm import file test nếu coTest — test của
// goc được link cùng goc); các bước sau chỉ theo import không-test, vì test
// của package khác không bao giờ được link vào. diTiep(rel) == false: ghi
// nhận nút nhưng không đi xuyên qua nó. Trả thứ tự gặp + map con → cha để
// dựng lại chuỗi (đường ngắn nhất).
func (c *chiMuc) duongDi(goc *Pkg, coTest bool, diTiep func(rel string) bool) ([]string, map[string]string) {
	cha := map[string]string{goc.Rel: goc.Rel}
	var thuTu, hang []string
	tham := func(tu string, imps []string) {
		for _, imp := range imps {
			rel, ok := c.relCua(imp)
			if !ok {
				continue
			}
			if _, da := cha[rel]; da {
				continue
			}
			cha[rel] = tu
			thuTu = append(thuTu, rel)
			hang = append(hang, rel)
		}
	}
	tham(goc.Rel, goc.Imports)
	if coTest {
		tham(goc.Rel, goc.TestImports)
	}
	for len(hang) > 0 {
		n := hang[0]
		hang = hang[1:]
		if pk, ok := c.pkg[n]; ok && diTiep(n) {
			tham(n, pk.Imports)
		}
	}
	return thuTu, cha
}

func chuoi(cha map[string]string, goc, den string) string {
	ds := []string{den}
	for n := den; n != goc; {
		n = cha[n]
		ds = append(ds, n)
	}
	slices.Reverse(ds)
	return strings.Join(ds, " → ")
}

// ---- L1 ----

func (c *chiMuc) luatPlatform() []ViPham {
	var vs []ViPham
	for i := range c.r.Pkgs {
		pk := &c.r.Pkgs[i]
		if c.viTri(pk.Rel).loai != loaiPlatform {
			continue
		}
		for _, nhom := range []struct {
			imps []string
			test bool
		}{{pk.Imports, false}, {pk.TestImports, true}} {
			for _, imp := range nhom.imps {
				rel, ok := c.relCua(imp)
				if !ok {
					continue // stdlib, thư viện ngoài: không phải việc của L1
				}
				vt := c.viTri(rel)
				switch {
				case vt.loai == loaiPlatform, vt.loai == loaiEvents:
				case nhom.test && duoi(rel, relTest):
				case vt.loai == loaiContext:
					vs = append(vs, ViPham{LuatPlatform, pk.Rel, fmt.Sprintf(
						"import context %q%s — platform là tầng 0, không được biết tới nghiệp vụ (ADR-004 §5 luật 1)",
						rel, trongTest(nhom.test))})
				default:
					vs = append(vs, ViPham{LuatPlatform, pk.Rel, fmt.Sprintf(
						"import %q%s — trong module, platform chỉ được import platform/**, events "+
							"(và test/** trong file test) (ADR-004 §4: platform ──► events, chỉ vậy)",
						rel, trongTest(nhom.test))})
				}
			}
		}
		// Gián tiếp: đi xuyên qua mọi thứ trừ platform (package platform khác
		// tự bị kiểm ở vòng của nó — tránh một import sai nhân thành N báo cáo)
		// và dừng ở context đầu tiên gặp trên mỗi đường.
		thuTu, cha := c.duongDi(pk, true, func(rel string) bool {
			l := c.viTri(rel).loai
			return l != loaiPlatform && l != loaiContext
		})
		for _, n := range thuTu {
			if c.viTri(n).loai == loaiContext && cha[n] != pk.Rel {
				vs = append(vs, ViPham{LuatPlatform, pk.Rel,
					"phụ thuộc gián tiếp context: " + chuoi(cha, pk.Rel, n) + " (ADR-004 §5 luật 1)"})
			}
		}
	}
	return vs
}

// ---- đồ nghề của test không được vào binary ----

// luatKhongImportTest: package dưới cmd/ hay internal/ không được import
// đường dẫn nào dưới test/ trong file THƯỜNG — chỉ xét Imports, KHÔNG xét
// TestImports (gồm cả package x_test), vì file _test.go chính là chỗ dùng
// chúng.
//
// Vì sao là luật riêng chứ không chỉ là "hiện trạng sạch": test/testauth ký
// access token bằng JWT_SECRET và SET phiên vào Redis đúng dạng NestJS ghi —
// lọt vào binary production là một cửa sau. test/testdb tạo/DROP database,
// test/golden đọc golden. Trước luật này chỉ platform/** và các context bị
// cấm (nhánh test của L1/L4), còn cmd/** thì không ai giữ: một import nhầm
// trong cmd/api/wire.go không làm test nào đỏ (M5).
func (c *chiMuc) luatKhongImportTest() []ViPham {
	var vs []ViPham
	for i := range c.r.Pkgs {
		pk := &c.r.Pkgs[i]
		if !duoiMot(pk.Rel, []string{relCmd, relInternal}) {
			continue
		}
		for _, imp := range pk.Imports {
			rel, ok := c.relCua(imp)
			if !ok || !duoi(rel, relTest) {
				continue // stdlib, thư viện ngoài, hoặc không phải test/**
			}
			vs = append(vs, ViPham{LuatKhongImportTest, pk.Rel, fmt.Sprintf(
				"import %q NGOÀI file _test.go — đồ nghề của test không được đi vào binary production "+
					"(%s ký access token bằng JWT_SECRET và SET phiên vào Redis). Cần dùng thì chuyển "+
					"lời gọi sang file _test.go.", rel, relTestAuth)})
		}
	}
	return vs
}

// ---- L3 ----

func (c *chiMuc) dagChoPhep(a, b viTri) bool {
	return slices.ContainsFunc(c.p.DAG, func(e Canh) bool {
		return (e.Tu == a.ctx || e.Tu == a.module) && (e.Den == b.ctx || e.Den == b.module)
	})
}

func (c *chiMuc) luatCheoModule() []ViPham {
	var vs []ViPham
	daDung := map[Canh]bool{}
	for _, pk := range c.r.Pkgs {
		va := c.viTri(pk.Rel)
		if va.loai != loaiContext {
			continue
		}
		for _, imp := range hop(pk.Imports, pk.TestImports) {
			rel, ok := c.relCua(imp)
			if !ok {
				continue
			}
			vb := c.viTri(rel)
			switch vb.loai {
			case loaiHealth, loaiProxy:
				vs = append(vs, ViPham{LuatDAG, pk.Rel, fmt.Sprintf(
					"import %q — context chỉ được import platform, events và context khác theo DAG (ADR-004 §4)", rel)})
				continue
			case loaiContext:
			default:
				continue // platform, events: mọi context được; cmd/test/db: không phải cạnh module
			}
			if vb.module == va.module || (vb.ctx == va.ctx && vb.dungChung) {
				continue // cùng module, hoặc sqlc riêng vùng của chính context (compiler ép phần còn lại)
			}
			if vb.ctx != va.ctx && !c.dagChoPhep(va, vb) {
				vs = append(vs, ViPham{LuatDAG, pk.Rel, fmt.Sprintf(
					"import %q: cạnh %s → %s không có trong DAG ADR-004 §4 — đọc chéo dữ liệu thì dùng "+
						"SQL `-- cross-read` ở phía đọc, không import", rel, va.module, vb.module)})
			}
			k := Canh{Tu: va.module, Den: vb.module}
			if c.allow[k] {
				daDung[k] = true
				continue
			}
			vs = append(vs, ViPham{LuatAllowlist, pk.Rel, fmt.Sprintf(
				"import %q: cạnh chéo module %s → %s chưa khai trong allowlistADR004 (policy_test.go, ADR-004 §3.7)",
				rel, va.module, vb.module)})
		}
	}
	for _, e := range c.p.Allowlist {
		k := Canh{Tu: e.Tu, Den: e.Den}
		if !daDung[k] && c.khoaHopLe(e.Tu, false) && c.khoaHopLe(e.Den, false) {
			vs = append(vs, ViPham{LuatAllowlist, "allowlist " + e.Tu + " → " + e.Den,
				"không còn import nào dùng cạnh này — xoá khỏi allowlistADR004"})
		}
	}
	return vs
}

// ---- L4 ----

func (c *chiMuc) luatEvents() []ViPham {
	var vs []ViPham
	for _, pk := range c.r.Pkgs {
		if c.viTri(pk.Rel).loai != loaiEvents {
			continue
		}
		for _, nhom := range []struct {
			imps []string
			test bool
		}{{pk.Imports, false}, {pk.TestImports, true}} {
			for _, imp := range nhom.imps {
				var ok bool
				if rel, trong := c.relCua(imp); trong {
					ok = duoi(rel, relEvents) || (nhom.test && duoi(rel, relTest))
				} else {
					ok = laStd(imp) || slices.Contains(eventsDuocImport, imp)
				}
				if !ok {
					vs = append(vs, ViPham{LuatEvents, pk.Rel, fmt.Sprintf(
						"import %q%s — events là package lá: chỉ stdlib + %s (ADR-004 §3.6, §5 luật 4)",
						imp, trongTest(nhom.test), strings.Join(eventsDuocImport, ", "))})
				}
			}
		}
	}
	return vs
}

// ---- L5 ----

func laFileHandler(rel string) bool {
	b := path.Base(rel)
	return strings.HasPrefix(b, "handler") && strings.HasSuffix(b, ".go") && !strings.HasSuffix(b, "_test.go")
}

// laImportDB: import mà handler*.go không được có —
//   - database/sql, mọi package hệ pgx của jackc (pgx, pgx/v5/...,
//     pgx-shopspring-decimal);
//   - internal/platform/pg (và gói con): wrapper pool của chính module —
//     import nó là cầm được *pgxpool.Pool mà không cần import pgx nào;
//   - package của module có tên thư mục hay tên package kết thúc bằng "db"
//     (quy ước sqlc: internal/platform/platformdb, internal/<ctx>/internal/<ctx>db).
//
// L5-handler chỉ xét IMPORT của chính file handler. Handler vẫn cầm được pool
// qua field của một struct khai ở file khác (vd Deps ở module.go) mà không
// import gì — phần đó do L5-kieu bắt, dùng CÙNG hàm này cho package của
// object/kiểu mà go/types thấy.
func (c *chiMuc) laImportDB(imp string) bool {
	if duoi(imp, "database/sql") || strings.HasPrefix(imp, "github.com/jackc/pgx") {
		return true
	}
	rel, ok := c.relCua(imp)
	if !ok {
		return false
	}
	if duoi(rel, relPlatformPG) || strings.HasSuffix(path.Base(rel), "db") {
		return true
	}
	pk, co := c.pkg[rel]
	return co && strings.HasSuffix(pk.Name, "db")
}

func (c *chiMuc) luatHandler() []ViPham {
	var vs []ViPham
	for _, f := range c.r.Files {
		if !laFileHandler(f.Rel) {
			continue
		}
		for _, imp := range f.Imports {
			if c.laImportDB(imp) {
				vs = append(vs, ViPham{LuatHandler, f.Rel, fmt.Sprintf(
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
// kiểu nào ở đây — ép bằng review. L6-sql chỉ đòi chữ SQL đó là hằng, không
// cấm handler gọi.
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
	return vs
}

// ---- L6 ----

// luatSquirrel áp cho MỌI file, kể cả _test.go. Ép nửa "import" của ADR-004
// §5 luật 6: squirrel chỉ được import trong store_dynamic.go; thư viện bên
// trong của squirrel (importNoiBoSquirrel) không được import ở đâu cả. Chỗ
// DÙNG squirrel mà không import (kiểu tự suy qua :=) và nửa "SQL dựng lúc
// chạy" là luatSQL.
func (c *chiMuc) luatSquirrel() []ViPham {
	var vs []ViPham
	for _, f := range c.r.Files {
		for _, imp := range f.Imports {
			switch {
			case duoiMot(imp, importNoiBoSquirrel):
				vs = append(vs, ViPham{LuatSquirrel, f.Rel, fmt.Sprintf(
					"import %q — thư viện bên trong của squirrel: builder.Set/Append ghi thẳng field của builder "+
						"(Limit, GroupBys, Options in nguyên văn vào chữ SQL), lách mọi vị trí chữ mà L6-sql xét; "+
						"không file nào được import, kể cả %s (ADR-004 §5 luật 6)", imp, fileDynamic)})
			case duoi(imp, importSquirrel) && path.Base(f.Rel) != fileDynamic:
				vs = append(vs, ViPham{LuatSquirrel, f.Rel, fmt.Sprintf(
					"import %q — squirrel chỉ được dùng trong %s (ranh giới injection, spec §7.6, ADR-004 §5 luật 6)",
					imp, fileDynamic)})
			}
		}
	}
	return vs
}

// laFileXetSQL: file mà L6-sql xét — MỌI file KHÔNG _test.go của module ngoài
// cây test/ (internal/, cmd/, và cả thư mục mới hay gốc module: production
// import được mọi package trong module trừ test/**). File _test.go và cây
// test/ được miễn: không file nào ở đó vào binary production (luật
// khong-import-test), và test/testdb dựng CREATE DATABASE bằng Sprintf có chủ
// đích.
func laFileXetSQL(rel string) bool {
	return !duoi(rel, relTest) && !strings.HasSuffix(rel, "_test.go")
}

// luatSQL (spec SP1 §12.2, ADR-004 §5 luật 6). Kiểm TẠI SINK, không lần theo
// luồng Sprintf → Exec: chặt hơn, và không cần SSA. Một vi phạm cho mỗi chỗ.
//
//   - Ngoài store_dynamic.go: đối số chữ SQL của sink DB là hằng biên dịch.
//     Code sqlc sinh (`const x = …; q.db.Query(ctx, x, …)`) và câu viết tay
//     bằng chuỗi hằng đều qua.
//   - Trong store_dynamic.go: đối số của sink là hằng, hoặc kết quả thứ nhất
//     của ToSql() của squirrel gán trong cùng hàm; chữ SQL truyền cho squirrel
//     đúng văn phạm xuất xứ; không .Limit()/.Offset().
//   - Ngoài store_dynamic.go: mọi chỗ DÙNG squirrel đỏ (LoaiDungSquirrel —
//     gọi method trên builder tự suy kiểu qua := không cần import, nên
//     L6-squirrel không thấy). File khác chỉ được truyền builder/Sqlizer đi
//     như giá trị mờ. Chỗ chữ vào squirrel (LoaiSquirrel, LoaiLimit) ngoài
//     store_dynamic.go cũng đỏ, bất kể xuất xứ.
//   - Mọi file: kiểu tự cài (LoaiTuCai) và đường cấm hẳn (LoaiCam) đỏ.
func (c *chiMuc) luatSQL() []ViPham {
	var vs []ViPham
	bao := func(f File, s ChoSQL, lyDo string) {
		vs = append(vs, ViPham{LuatSQL, f.Rel, fmt.Sprintf("dòng %d: %s nhận %s — %s", s.Dong, s.Nhan, s.Ma, lyDo)})
	}
	for _, f := range c.r.Files {
		if !laFileXetSQL(f.Rel) {
			continue
		}
		laDong := path.Base(f.Rel) == fileDynamic
		for _, s := range f.SQL {
			switch {
			case s.Loai == LoaiTuCai:
				vs = append(vs, ViPham{LuatSQL, f.Rel, fmt.Sprintf("dòng %d: %s tự cài %s — squirrel chèn nguyên văn "+
					"chữ SQL mà method này trả, kể cả ở vị trí bind (Expr, Set, Values), phần tử And/Or, hay cả câu "+
					"(PlaceholderFormat); pgx thay cả câu hằng của sink bằng chữ RewriteQuery trả; mọi Sqlizer/"+
					"PlaceholderFormat phải là giá trị kiểu của squirrel dùng trực tiếp, mọi QueryRewriter phải của "+
					"pgx (ADR-004 §5 luật 6)",
					s.Dong, s.Ma, s.Nhan)})
			case s.Loai == LoaiCam:
				vs = append(vs, ViPham{LuatSQL, f.Rel, fmt.Sprintf("dòng %d: %s: %s — luật không kiểm được chữ SQL đi "+
					"qua đường này, nên cấm hẳn ở mọi file (ADR-004 §5 luật 6)", s.Dong, s.Nhan, s.Ma)})
			case s.Loai == LoaiSink && s.XuatXu == XuatXuHang:
			case s.Loai == LoaiSink && laDong && s.XuatXu == XuatXuToSql:
			case s.Loai == LoaiSink && laDong:
				bao(f, s, "trong "+fileDynamic+", đối số chữ SQL của sink DB là hằng, hoặc kết quả thứ nhất của "+
					"ToSql() của squirrel gán trong cùng hàm (spec SP1 §12.2)")
			case s.Loai == LoaiSink:
				bao(f, s, "chữ SQL của sink DB phải là hằng biên dịch: giá trị đi bằng tham số bind, "+
					"định danh động chỉ dựng trong "+fileDynamic+" qua pg.IdentQuote (spec SP1 §12.2, ADR-004 §5 luật 6)")
			case !laDong:
				bao(f, s, "squirrel chỉ được DÙNG trong "+fileDynamic+" (gọi hàm/method, literal, chuyển kiểu, ghi "+
					"khoá/phần tử, dùng map squirrel) — kể cả khi file không import squirrel; file khác chỉ được "+
					"truyền builder/Sqlizer đi như giá trị mờ (ADR-004 §5 luật 6)")
			case s.Loai == LoaiDungSquirrel:
				// trong store_dynamic.go: dùng squirrel đúng chỗ
			case s.Loai == LoaiLimit:
				bao(f, s, ".Limit()/.Offset() của squirrel in số vào chữ SQL (mỗi giá trị một câu trong cache mô tả "+
					"câu lệnh của pgx) — dùng Suffix(\"LIMIT ? OFFSET ?\", n, off) (spec SP1 §12.2)")
			case s.XuatXu == XuatXuHang, s.XuatXu == XuatXuVanPham:
			default:
				bao(f, s, "chữ SQL truyền cho squirrel chỉ ghép từ hằng, pg.IdentQuote(…), phép + của chúng, biến cục "+
					"bộ mà mọi phép gán đều như vậy, và hàm không export cùng package trả chữ như vậy; giá trị đi "+
					"bằng tham số bind (spec SP1 §12.2)")
			}
		}
	}
	return vs
}

// ---- platformdb ----

func (c *chiMuc) luatPlatformDB() []ViPham {
	var vs []ViPham
	for _, pk := range c.r.Pkgs {
		if duoiMot(pk.Rel, platformDBDuocImport) {
			continue
		}
		for _, imp := range hop(pk.Imports, pk.TestImports) {
			if rel, ok := c.relCua(imp); ok && duoi(rel, relPlatformDB) {
				vs = append(vs, ViPham{LuatPlatformDB, pk.Rel, fmt.Sprintf(
					"import %q — chỉ %s được import sqlc của platform; context dùng <ctx>db của mình",
					rel, strings.Join(platformDBDuocImport, ", "))})
			}
		}
	}
	return vs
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
	return vs
}

// ---- bo-cuc ----

func (c *chiMuc) laThuMucGomNhom(d string) bool {
	if d == "internal" || d == relPlatform {
		return true
	}
	ctx, ok := strings.CutPrefix(d, "internal/")
	return ok && !strings.Contains(ctx, "/") && c.p.Contexts[ctx]
}

func (c *chiMuc) luatBoCuc() []ViPham {
	var vs []ViPham
	thuMuc := map[string]bool{}
	for _, pk := range c.r.Pkgs {
		thuMuc[pk.Rel] = true
	}
	for _, f := range c.r.Files {
		thuMuc[path.Dir(f.Rel)] = true
	}
	daBao := map[string]bool{}
	for d := range thuMuc {
		if vt := c.viTri(d); vt.loai == loaiContext && vt.la && !daBao[vt.ctx] {
			daBao[vt.ctx] = true
			vs = append(vs, ViPham{LuatBoCuc, "internal/" + vt.ctx,
				"thư mục không có trong ADR-004 §4 — khai context trong ADR + contextADR004 (và dagADR004 " +
					"nếu cần) trước khi tạo"})
		}
	}
	for _, f := range c.r.Files {
		d := path.Dir(f.Rel)
		if c.laThuMucGomNhom(d) {
			vs = append(vs, ViPham{LuatBoCuc, f.Rel,
				d + "/ chỉ để gom nhóm, không chứa file .go; không có facade theo context (ADR-004 §3.1)"})
			continue
		}
		if ctx, sai := c.ngoaiCtxDB(d); sai {
			vs = append(vs, ViPham{LuatBoCuc, f.Rel, fmt.Sprintf(
				"internal/%[1]s/internal/ chỉ chứa sqlc riêng vùng internal/%[1]s/internal/%[1]sdb/ (ADR-004 §4, §5) — "+
					"package ở đây được coi là phần dùng chung của context và miễn allowlist, nên code khác đặt ở "+
					"đây sẽ lách luật 3", ctx)})
		}
	}
	return vs
}

// ngoaiCtxDB: d nằm trong internal/<ctx đã khai>/internal/ nhưng KHÔNG phải
// đúng thư mục internal/<ctx>/internal/<ctx>db — kể cả chính
// internal/<ctx>/internal/ và mọi thư mục con khác. Context chưa khai đã do
// luật bo-cuc báo ở mức thư mục.
func (c *chiMuc) ngoaiCtxDB(d string) (string, bool) {
	ps := strings.Split(d, "/")
	if len(ps) < 3 || ps[0] != "internal" || ps[2] != "internal" {
		return "", false
	}
	if _, co := c.p.Contexts[ps[1]]; !co {
		return "", false
	}
	return ps[1], !(len(ps) == 4 && ps[3] == ps[1]+"db")
}

// ---- policy ----

// khoaHopLe: k là <context> hoặc <context>/<module>. Context một module chỉ có
// dạng <context>. Context nhiều module: dạng <context>/<module>; dạng
// <context> (cả context) chỉ hợp lệ khi caContext (DAG).
func (c *chiMuc) khoaHopLe(k string, caContext bool) bool {
	ctx, mod, coMod := strings.Cut(k, "/")
	nhieu, co := c.p.Contexts[ctx]
	switch {
	case !co:
		return false
	case !coMod:
		return !nhieu || caContext
	default:
		return nhieu && mod != "" && !strings.Contains(mod, "/")
	}
}

func ctxCua(k string) string { ctx, _, _ := strings.Cut(k, "/"); return ctx }

func (c *chiMuc) kiemPolicy() []ViPham {
	var vs []ViPham
	bao := func(cho, msg string) { vs = append(vs, ViPham{LuatPolicy, cho, msg}) }

	ke := map[string][]string{}
	for _, e := range c.p.DAG {
		cho := "DAG " + e.Tu + " → " + e.Den
		switch {
		case !c.khoaHopLe(e.Tu, true) || !c.khoaHopLe(e.Den, true):
			bao(cho, "đầu mút phải là <context> hoặc <context nhiều module>/<module> có trong contextADR004")
		case ctxCua(e.Tu) == ctxCua(e.Den):
			bao(cho, "DAG chỉ khai cạnh GIỮA hai context; cạnh trong một context khai ở allowlist")
		default:
			ke[ctxCua(e.Tu)] = append(ke[ctxCua(e.Tu)], ctxCua(e.Den))
		}
	}
	if vong := timVong(ke); vong != "" {
		bao("DAG", "có vòng giữa các context: "+vong+" (ADR-004 §4 là DAG)")
	}

	daThay := map[Canh]bool{}
	for _, e := range c.p.Allowlist {
		cho := "allowlist " + e.Tu + " → " + e.Den
		k := Canh{Tu: e.Tu, Den: e.Den}
		switch {
		case strings.TrimSpace(e.LyDo) == "":
			bao(cho, "thiếu LyDo — mỗi cạnh chéo module phải ghi vì sao cần")
		case !c.khoaHopLe(e.Tu, false) || !c.khoaHopLe(e.Den, false):
			bao(cho, "đầu mút phải là khoá module: <context một module> hoặc <context nhiều module>/<module>")
		case e.Tu == e.Den:
			bao(cho, "cạnh tự trỏ")
		case daThay[k]:
			bao(cho, "khai trùng")
		case ctxCua(e.Tu) != ctxCua(e.Den) && !c.dagChoPhep(
			viTri{ctx: ctxCua(e.Tu), module: e.Tu}, viTri{ctx: ctxCua(e.Den), module: e.Den}):
			bao(cho, "cạnh chéo context trái DAG ADR-004 §4 — phải sửa ADR + dagADR004 trước, không phải allowlist")
		}
		daThay[k] = true
	}

	for _, n := range c.p.NgoaiLe {
		cho := "ngoại lệ " + n.Luat + " @ " + n.ChoNao
		if !luatBiet[n.Luat] {
			bao(cho, "luật không tồn tại")
		}
		if n.Luat == LuatPolicy {
			bao(cho, "luật policy không được miễn — vi phạm policy là lỗi của chính dữ liệu ADR (allowlist, DAG, "+
				"ngoại lệ), sửa dữ liệu thay vì miễn")
		}
		if strings.TrimSpace(n.LyDo) == "" {
			bao(cho, "thiếu LyDo")
		}
	}
	return vs
}

// timVong trả một vòng dạng "a → b → a", hoặc "" nếu đồ thị không vòng.
// Duyệt theo khoá đã sắp xếp để thông báo ổn định giữa các lần chạy.
func timVong(ke map[string][]string) string {
	const (
		chuaTham = iota
		dangTham
		xong
	)
	mau := map[string]int{}
	var ngan []string
	var dfs func(n string) string
	dfs = func(n string) string {
		mau[n] = dangTham
		ngan = append(ngan, n)
		for _, m := range ke[n] {
			switch mau[m] {
			case dangTham:
				i := slices.Index(ngan, m)
				return strings.Join(append(slices.Clone(ngan[i:]), m), " → ")
			case chuaTham:
				if v := dfs(m); v != "" {
					return v
				}
			}
		}
		ngan = ngan[:len(ngan)-1]
		mau[n] = xong
		return ""
	}
	nut := make([]string, 0, len(ke))
	for n := range ke {
		nut = append(nut, n)
	}
	slices.Sort(nut)
	for _, n := range nut {
		if mau[n] == chuaTham {
			if v := dfs(n); v != "" {
				return v
			}
		}
	}
	return ""
}

// apNgoaiLe bỏ vi phạm được miễn và báo ngoại lệ không còn khớp gì (thừa).
// Vi phạm policy KHÔNG BAO GIỜ được miễn (kiemPolicy đã báo ngoại lệ nhắm
// luật policy, nên ở đây không báo nó "thừa" thêm lần nữa).
func apNgoaiLe(vs []ViPham, ngoaiLe []NgoaiLe) []ViPham {
	daDung := make([]bool, len(ngoaiLe))
	var out []ViPham
	for _, v := range vs {
		mien := false
		for i, n := range ngoaiLe {
			if v.Luat != LuatPolicy && n.Luat == v.Luat && n.ChoNao == v.ChoNao {
				daDung[i], mien = true, true
			}
		}
		if !mien {
			out = append(out, v)
		}
	}
	for i, n := range ngoaiLe {
		if !daDung[i] && luatBiet[n.Luat] && n.Luat != LuatPolicy {
			out = append(out, ViPham{LuatPolicy, "ngoại lệ " + n.Luat + " @ " + n.ChoNao,
				"không còn vi phạm nào khớp — xoá khỏi ngoaiLeADR004"})
		}
	}
	return out
}
