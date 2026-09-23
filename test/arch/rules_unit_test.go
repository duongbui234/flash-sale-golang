package arch

import (
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
)

// Unit test cho luật bằng dữ liệu TỔNG HỢP: không exec, không đọc đĩa.
//
// Cách dựng: coBan() là một cây ADR-004 thu nhỏ nhưng đủ mọi loại cạnh hợp lệ
// (DAG, allowlist, sqlc riêng vùng, x_test tự import, helper test/**, health
// sau khi tách: handler.go chỉ còn HTTP, phần chạm DB ở checks.go/module.go;
// cờ mirror và đúng bốn package được đọc nó; bao đóng ngoài module của
// shadowproxy; sink DB mà chữ SQL là hằng, như code sqlc sinh).
// Ca "hop le" chạy nó nguyên vẹn và phải ra 0 vi phạm, nên mọi
// ca khác chỉ cần thêm MỘT đột biến và so ĐÚNG tập luật bị vi phạm — vừa bắt
// luật bỏ sót, vừa bắt luật báo lan sang luật khác.
//
// Module giả là example.com/app (không phải module thật) để chứng minh luật
// không ngầm phụ thuộc đường dẫn module của repo.

const modThu = "example.com/app"

// m đổi đường dẫn tương đối thành import path trong module giả.
func m(rel string) string { return modThu + "/" + rel }

func coBan() Repo {
	pk := func(rel string, imps ...string) Pkg {
		return Pkg{Rel: rel, Name: path.Base(rel), Imports: imps}
	}
	r := Repo{Module: modThu}
	r.Pkgs = []Pkg{
		pk("cmd/api", m("internal/health"), m("internal/platform/pg"), m("internal/catalog/shop"),
			m("internal/search"), m("internal/flashsale"), m("internal/iam/sellerapp"), m("internal/platform/mirror")),
		pk("cmd/shadowproxy", "net/http", m("internal/proxy"), m("internal/platform/clock")),
		pk("internal/proxy", "net/http", "gopkg.in/yaml.v3"),
		pk("internal/health", m("internal/platform/pg"), m("internal/platform/platformdb"),
			"github.com/jackc/pgx/v5/pgxpool"),

		pk("internal/platform/clock", "time"),
		pk("internal/platform/config", "os"),
		pk("internal/platform/pg", m("internal/platform/config"), "github.com/jackc/pgx/v5/pgxpool"),
		pk("internal/platform/redis", m("internal/platform/config"), "github.com/redis/go-redis/v9"),
		pk("internal/platform/mq", m("internal/events"), "github.com/rabbitmq/amqp091-go"), // platform ──► events: được
		pk("internal/platform/platformdb", "github.com/jackc/pgx/v5"),
		pk("internal/platform/httpx", "net/http"),
		// Cờ mirror và đúng các package được đọc nó (spec SP1 §4.3).
		pk("internal/platform/mirror", "context", "crypto/subtle", "net/http"),
		pk("internal/platform/middleware", m("internal/platform/mirror"), m("internal/platform/httpx")),
		pk("internal/platform/obs", m("internal/platform/mirror")),
		pk("internal/platform/ratelimit", m("internal/platform/mirror"), "github.com/redis/go-redis/v9"),

		pk("internal/events", "encoding/json", "github.com/google/uuid", "github.com/shopspring/decimal"),
		pk("test/golden", "encoding/json"),

		pk("internal/catalog/internal/catalogdb", "github.com/jackc/pgx/v5"),
		pk("internal/catalog/shop", m("internal/catalog/internal/catalogdb"), m("internal/platform/httpx"),
			m("internal/events")),
		pk("internal/catalog/product", m("internal/catalog/internal/catalogdb")),
		pk("internal/catalog/review", m("internal/catalog/product")), // allowlist, trong một context
		pk("internal/catalog/stock", m("internal/catalog/internal/catalogdb")),
		pk("internal/catalog/productview", m("internal/catalog/internal/catalogdb")),
		pk("internal/marketing/voucher", m("internal/platform/pg")),
		pk("internal/trading/order", m("internal/marketing/voucher"), m("internal/catalog/stock")),
		pk("internal/flashsale", m("internal/trading/order"), m("internal/featureflag")),
		pk("internal/featureflag", m("internal/platform/redis")),
		pk("internal/search", m("internal/search/internal/searchdb"), m("internal/catalog/productview")),
		pk("internal/search/internal/searchdb", "github.com/jackc/pgx/v5"), // sqlc trong context một module
		pk("internal/iam/sellerapp", m("internal/catalog/shop")),
	}
	// Import của file test mà luật phải để yên.
	themTest(&r, "internal/platform/httpx", "testing", m("test/golden"))               // platform test dùng helper test/**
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
			"github.com/jackc/pgx/v5/pgxpool"}},
		{Rel: "internal/catalog/shop/handler.go", Imports: []string{"net/http", m("internal/platform/httpx")}},
		{Rel: "internal/catalog/shop/handler_admin.go", Imports: []string{"net/http"}},
		{Rel: "internal/catalog/shop/handler_test.go", Imports: []string{"testing", "github.com/jackc/pgx/v5"}}, // L5 bỏ qua _test.go
		{Rel: "internal/catalog/shop/store.go", Imports: []string{m("internal/catalog/internal/catalogdb"),
			"github.com/jackc/pgx/v5"}},
		{Rel: "internal/search/store_dynamic.go", Imports: []string{importSquirrel, "github.com/jackc/pgx/v5"}},
		{Rel: "internal/search/handler.go", Imports: []string{"net/http"}},
		{Rel: "internal/platform/pg/pg.go", Imports: []string{"github.com/jackc/pgx/v5/pgxpool"},
			SQL: []ChoSQL{{Dong: 23, Loai: LoaiSink, Nhan: "pool.QueryRow", Ma: "`SELECT 1`", XuatXu: XuatXuHang}}},
		// Code sqlc sinh: const getPublicShop = `…`; q.db.QueryRow(ctx, getPublicShop, id).
		{Rel: "internal/catalog/internal/catalogdb/shop.sql.go", Imports: []string{"context"},
			SQL: []ChoSQL{{Dong: 30, Loai: LoaiSink, Nhan: "q.db.QueryRow", Ma: "getPublicShop", XuatXu: XuatXuHang}}},
		{Rel: "cmd/api/main.go", Imports: []string{m("internal/health")}},
	}
	return r
}

// policyThu = policy thật của ADR-004 (context, DAG, ngoại lệ) + một allowlist
// phủ đúng các cạnh chéo module của coBan(). Clone để ca test sửa thoải mái
// mà không đụng biến toàn cục.
func policyThu() Policy {
	p := policyADR004()
	p.Contexts = maps.Clone(p.Contexts)
	p.DAG = slices.Clone(p.DAG)
	p.NgoaiLe = slices.Clone(p.NgoaiLe)
	p.Allowlist = []Canh{
		{Tu: "catalog/review", Den: "catalog/product", LyDo: "review hiện tên sản phẩm"},
		{Tu: "trading/order", Den: "marketing/voucher", LyDo: "áp voucher khi tạo đơn"},
		{Tu: "trading/order", Den: "catalog/stock", LyDo: "giữ tồn kho khi tạo đơn"},
		{Tu: "flashsale", Den: "trading/order", LyDo: "chốt đơn flash-sale"},
		{Tu: "flashsale", Den: "featureflag", LyDo: "bật/tắt chiến dịch"},
		{Tu: "search", Den: "catalog/productview", LyDo: "xếp hạng theo lượt xem"},
		{Tu: "iam/sellerapp", Den: "catalog/shop", LyDo: "duyệt đơn mở shop"},
	}
	return p
}

// ---- đột biến ----

type dotBien = func(r *Repo, p *Policy)

func timPkg(r *Repo, rel string) *Pkg {
	for i := range r.Pkgs {
		if r.Pkgs[i].Rel == rel {
			return &r.Pkgs[i]
		}
	}
	r.Pkgs = append(r.Pkgs, Pkg{Rel: rel, Name: path.Base(rel)})
	return &r.Pkgs[len(r.Pkgs)-1]
}

func themTest(r *Repo, rel string, imps ...string) {
	pk := timPkg(r, rel)
	pk.TestImports = append(pk.TestImports, imps...)
}

func them(rel string, imps ...string) dotBien {
	return func(r *Repo, _ *Policy) {
		pk := timPkg(r, rel)
		pk.Imports = append(pk.Imports, imps...)
	}
}

func themTrongTest(rel string, imps ...string) dotBien {
	return func(r *Repo, _ *Policy) { themTest(r, rel, imps...) }
}

func themFile(rel string, imps ...string) dotBien {
	return func(r *Repo, _ *Policy) {
		for i := range r.Files {
			if r.Files[i].Rel == rel {
				r.Files[i].Imports = append(r.Files[i].Imports, imps...)
				return
			}
		}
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

// themSQL thêm chỗ đưa chữ SQL vào DB (kết quả go/types) vào file rel.
func themSQL(rel string, ds ...ChoSQL) dotBien {
	return func(r *Repo, _ *Policy) {
		for i := range r.Files {
			if r.Files[i].Rel == rel {
				r.Files[i].SQL = append(r.Files[i].SQL, ds...)
				return
			}
		}
		r.Files = append(r.Files, File{Rel: rel, SQL: ds})
	}
}

// sinkKhac: một sink DB mà chữ SQL KHÔNG phải hằng — dạng Sprintf của
// internal/platform/pg/selftest.go trước lát 1c.1.
func sinkKhac(dong int) ChoSQL {
	return ChoSQL{Dong: dong, Loai: LoaiSink, Nhan: "pool.QueryRow", Ma: "q", XuatXu: XuatXuKhac}
}

// themDepNgoai thêm import cho một package ngoài module trong DepsNgoai.
func themDepNgoai(pkg string, imps ...string) dotBien {
	return func(r *Repo, _ *Policy) { r.DepsNgoai[pkg] = append(r.DepsNgoai[pkg], imps...) }
}

func themAllowlist(tu, den, lyDo string) dotBien {
	return func(_ *Repo, p *Policy) { p.Allowlist = append(p.Allowlist, Canh{Tu: tu, Den: den, LyDo: lyDo}) }
}

func ghep(ds ...dotBien) dotBien {
	return func(r *Repo, p *Policy) {
		for _, d := range ds {
			d(r, p)
		}
	}
}

// ---- các ca ----

type caLuat struct {
	ten  string
	sua  dotBien
	muon []string // đúng tập (có lặp) Luat của các vi phạm
	chua string   // nếu khác "": phải xuất hiện trong ít nhất một vi phạm
}

var cacCaLuat = []caLuat{
	{ten: "hop le: cay mau ADR-004"},

	// L1 — platform không import context; platform ──► events, chỉ vậy.
	{ten: "L1 platform import thang context",
		sua:  them("internal/platform/x", m("internal/catalog/shop")),
		muon: []string{LuatPlatform}, chua: `import context "internal/catalog/shop"`},
	{ten: "L1 platform import context trong file test",
		sua:  themTrongTest("internal/platform/httpx", m("internal/catalog/shop")),
		muon: []string{LuatPlatform}, chua: "_test.go"},
	{ten: "L1 platform phu thuoc context gian tiep qua helper test",
		sua:  them("test/golden", m("internal/catalog/shop")),
		muon: []string{LuatPlatform}, chua: "internal/platform/httpx → test/golden → internal/catalog/shop"},
	{ten: "L1 platform import health",
		sua:  them("internal/platform/pg", m("internal/health")),
		muon: []string{LuatPlatform}, chua: "chỉ được import platform"},
	{ten: "L1 platform import thu muc chua khai",
		sua:  ghep(them("internal/foo", "fmt"), them("internal/platform/pg", m("internal/foo"))),
		muon: []string{LuatBoCuc, LuatPlatform}},

	// L3 — cạnh chéo module phải có allowlist; cạnh chéo context phải theo DAG.
	{ten: "L3 cheo module trong mot context chua khai",
		sua:  them("internal/catalog/shop", m("internal/catalog/stock")),
		muon: []string{LuatAllowlist}, chua: "catalog/shop → catalog/stock"},
	{ten: "L3 cheo module chi trong file test van phai khai",
		sua:  themTrongTest("internal/catalog/review", m("internal/catalog/shop")),
		muon: []string{LuatAllowlist}},
	{ten: "L3 cheo context trai DAG",
		sua:  them("internal/search", m("internal/trading/order")),
		muon: []string{LuatAllowlist, LuatDAG}},
	{ten: "L3 canh nguoc chieu DAG",
		sua:  them("internal/catalog/stock", m("internal/flashsale")),
		muon: []string{LuatAllowlist, LuatDAG}},
	{ten: "L3 DAG chi cho dung module dich",
		sua:  them("internal/iam/sellerapp", m("internal/catalog/product")),
		muon: []string{LuatAllowlist, LuatDAG}},
	{ten: "L3 DAG chi cho dung module nguon",
		sua:  them("internal/iam/auth", m("internal/catalog/shop")),
		muon: []string{LuatAllowlist, LuatDAG}},
	{ten: "L3 DAG khong bac cau",
		sua:  them("internal/flashsale", m("internal/marketing/voucher")),
		muon: []string{LuatAllowlist, LuatDAG}},
	{ten: "L3 context import health",
		sua:  them("internal/search", m("internal/health")),
		muon: []string{LuatDAG}},
	{ten: "L3 allowlist khai canh trai DAG",
		sua: ghep(themAllowlist("search", "trading/order", "thử"),
			them("internal/search", m("internal/trading/order"))),
		muon: []string{LuatDAG, LuatPolicy}},
	{ten: "L3 allowlist thua",
		sua:  themAllowlist("catalog/review", "catalog/category", "thử"),
		muon: []string{LuatAllowlist}, chua: "không còn import nào"},

	// Đồ nghề của test không được vào binary: cmd/** và internal/** không
	// import test/** trong file THƯỜNG (file _test.go thì được).
	{ten: "test-helper cmd import test/testauth",
		sua:  them("cmd/api", m("test/testauth")),
		muon: []string{LuatKhongImportTest}, chua: "test/testauth"},
	{ten: "test-helper internal import test/golden",
		sua:  them("internal/catalog/product", m("test/golden")),
		muon: []string{LuatKhongImportTest}, chua: "internal/catalog/product"},
	{ten: "test-helper internal platform import test/testdb",
		sua:  them("internal/platform/pg", m("test/testdb")),
		muon: []string{LuatKhongImportTest, LuatPlatform}},
	{ten: "test-helper gian tiep qua package thuong",
		sua:  ghep(them("internal/catalog/product", m("internal/catalog/stock")), them("internal/catalog/stock", m("test/testauth"))),
		muon: []string{LuatAllowlist, LuatKhongImportTest}},
	{ten: "test-helper trong file _test.go thi duoc",
		sua:  themTrongTest("internal/catalog/product", m("test/testauth")),
		muon: []string{}},
	{ten: "test-helper package duoi test/ import test/ thi duoc",
		sua:  them("test/golden", m("test/testauth")),
		muon: []string{}},

	// L4 — events là lá: stdlib + uuid + decimal.
	{ten: "L4 events import platform",
		sua:  them("internal/events", m("internal/platform/clock")),
		muon: []string{LuatEvents}},
	{ten: "L4 events import thu vien ngoai",
		sua:  them("internal/events", "github.com/go-chi/chi/v5"),
		muon: []string{LuatEvents}},
	{ten: "L4 events import context trong file test",
		sua:  themTrongTest("internal/events", m("internal/catalog/shop")),
		muon: []string{LuatEvents}},

	// L5 — handler*.go không chạm DB.
	{ten: "L5 handler import pgx",
		sua:  themFile("internal/catalog/shop/handler.go", "github.com/jackc/pgx/v5"),
		muon: []string{LuatHandler}, chua: "internal/catalog/shop/handler.go"},
	{ten: "L5 handler import pgxpool",
		sua:  themFile("internal/search/handler.go", "github.com/jackc/pgx/v5/pgxpool"),
		muon: []string{LuatHandler}},
	{ten: "L5 handler phu import ctxdb",
		sua:  themFile("internal/catalog/shop/handler_admin.go", m("internal/catalog/internal/catalogdb")),
		muon: []string{LuatHandler}},
	{ten: "L5 handler import database/sql",
		sua:  themFile("internal/search/handler.go", "database/sql"),
		muon: []string{LuatHandler}},
	{ten: "L5 handler import package ten db o duong dan khac",
		sua: ghep(func(r *Repo, _ *Policy) { timPkg(r, "db/gen").Name = "db" },
			themFile("internal/search/handler.go", m("db/gen"))),
		muon: []string{LuatHandler}},
	// platform/pg là wrapper pool của module: import nó = cầm *pgxpool.Pool
	// mà không cần import pgx nào (tên thư mục/package không kết thúc "db").
	{ten: "L5 handler import platform/pg",
		sua:  themFile("internal/catalog/shop/handler_x.go", m("internal/platform/pg")),
		muon: []string{LuatHandler}, chua: `internal/catalog/shop/handler_x.go: import "example.com/app/internal/platform/pg"`},
	{ten: "L5 handler import goi con cua platform/pg",
		sua:  themFile("internal/search/handler.go", m("internal/platform/pg/pgtest")),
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
		sua:  themFile("internal/catalog/shop/store.go", importSquirrel),
		muon: []string{LuatSquirrel}},
	{ten: "L6 squirrel trong store_dynamic_test.go",
		sua:  themFile("internal/search/store_dynamic_test.go", importSquirrel),
		muon: []string{LuatSquirrel}},

	// L6-sql — file không _test.go dưới internal/, cmd/: chữ SQL của sink DB
	// là hằng biên dịch (spec SP1 §12.2). Ca sink thật (Sprintf, ghép chuỗi,
	// interface bọc, batch.Queue…) chạy trên mã nguồn ở sql_test.go.
	{ten: "L6-sql Sprintf vao Query",
		sua: themSQL("internal/catalog/shop/service.go",
			ChoSQL{Dong: 12, Loai: LoaiSink, Nhan: "s.pool.Query", Ma: `fmt.Sprintf("SELECT %s", x)`, XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: `internal/catalog/shop/service.go: dòng 12: s.pool.Query nhận fmt.Sprintf("SELECT %s", x)`},
	{ten: "L6-sql selftest.go truoc lat 1c.1",
		sua:  themSQL("internal/platform/pg/selftest.go", sinkKhac(48)),
		muon: []string{LuatSQL}, chua: "internal/platform/pg/selftest.go: dòng 48: pool.QueryRow nhận q"},
	{ten: "L6-sql moi sink mot vi pham",
		sua:  themSQL("internal/catalog/shop/store.go", sinkKhac(20), sinkKhac(31)),
		muon: []string{LuatSQL, LuatSQL}},
	{ten: "L6-sql cmd cung bi xet",
		sua:  themSQL("cmd/api/wire.go", sinkKhac(40)),
		muon: []string{LuatSQL}},
	{ten: "L6-sql store_dynamic.go sink khong phai hang",
		sua:  themSQL("internal/search/store_dynamic.go", sinkKhac(15)),
		muon: []string{LuatSQL}},
	// Mọi package của module ngoài cây test/ đều vào được binary (chỉ test/**
	// bị luật khong-import-test chặn), nên thư mục mới ngoài internal/, cmd/
	// cũng bị xét — không thì một package lib/db có sink nhận tham số là cửa
	// lách cả L6-sql.
	{ten: "L6-sql thu muc moi ngoai internal cmd cung bi xet",
		sua:  themSQL("lib/db/chay.go", sinkKhac(10)),
		muon: []string{LuatSQL}, chua: "lib/db/chay.go: dòng 10"},
	{ten: "L6-sql file o goc module cung bi xet",
		sua:  themSQL("main.go", sinkKhac(5)),
		muon: []string{LuatSQL}},
	{ten: "hop le: L6-sql mien file _test.go",
		sua: themSQL("internal/catalog/shop/store_test.go", sinkKhac(9))},
	{ten: "hop le: L6-sql mien cay test/",
		sua: themSQL("test/testdb/testdb.go", sinkKhac(70))},
	// L6-sql nửa trong store_dynamic.go: sink nhận hằng hoặc kết quả ToSql();
	// chữ SQL truyền cho squirrel đúng văn phạm xuất xứ; không .Limit()/.Offset().
	// Ca go/types thật ở sql_test.go (TestNapRepo_StoreDynamicTrenDia).
	{ten: "hop le: L6-sql store_dynamic.go sink nhan ket qua ToSql",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 40, Loai: LoaiSink, Nhan: "s.pool.Query", Ma: "sql", XuatXu: XuatXuToSql})},
	{ten: "hop le: L6-sql store_dynamic.go chu squirrel hang va van pham",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 30, Loai: LoaiSquirrel, Nhan: "SelectBuilder.OrderBy", Ma: `cot(c) + " DESC"`, XuatXu: XuatXuVanPham},
			ChoSQL{Dong: 31, Loai: LoaiSquirrel, Nhan: "SelectBuilder.Suffix", Ma: `"LIMIT ? OFFSET ?"`, XuatXu: XuatXuHang})},
	{ten: "L6-sql ket qua ToSql ngoai store_dynamic.go",
		sua: themSQL("internal/catalog/shop/store.go",
			ChoSQL{Dong: 22, Loai: LoaiSink, Nhan: "s.pool.Query", Ma: "sql", XuatXu: XuatXuToSql}),
		muon: []string{LuatSQL}, chua: "phải là hằng biên dịch"},
	{ten: "L6-sql store_dynamic.go sink nhan chu van pham",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 41, Loai: LoaiSink, Nhan: "s.pool.Query", Ma: `"SELECT " + pg.IdentQuote(c)`, XuatXu: XuatXuVanPham}),
		muon: []string{LuatSQL}, chua: "kết quả thứ nhất của ToSql() của squirrel gán trong cùng hàm"},
	{ten: "L6-sql store_dynamic.go OrderBy input",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 29, Loai: LoaiSquirrel, Nhan: "SelectBuilder.OrderBy", Ma: `opts.Sort + " DESC"`, XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: `dòng 29: SelectBuilder.OrderBy nhận opts.Sort + " DESC" — chữ SQL truyền cho squirrel`},
	{ten: "L6-sql store_dynamic.go khoa sq.Eq tu request",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 27, Loai: LoaiSquirrel, Nhan: "squirrel.Eq (khoá)", Ma: "r.URL.Query().Get(\"cot\")", XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}},
	{ten: "L6-sql store_dynamic.go Limit",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 33, Loai: LoaiLimit, Nhan: "SelectBuilder.Limit", Ma: "20", XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: `dùng Suffix("LIMIT ? OFFSET ?", n, off)`},
	// squirrel ngoài store_dynamic.go: mọi chỗ DÙNG đều đỏ (L6-sql), không cần
	// import — gọi method trên builder tự suy kiểu qua := (C0/C5 review cuối
	// 1c.1). Chỗ chữ vào squirrel (LoaiSquirrel/LoaiLimit) ngoài
	// store_dynamic.go cũng đỏ bất kể xuất xứ (bộ nạp không sinh chúng ở đó,
	// nhưng luật không tin dữ liệu).
	{ten: "L6-sql dung squirrel ngoai store_dynamic.go khong import",
		sua: themSQL("internal/catalog/review/zz_muta.go",
			ChoSQL{Dong: 6, Loai: LoaiDungSquirrel, Nhan: "SelectBuilder.OrderBy", Ma: `….OrderBy(sortTuRequest + " DESC")`, XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: "internal/catalog/review/zz_muta.go: dòng 6: SelectBuilder.OrderBy nhận ….OrderBy(sortTuRequest + \" DESC\") — squirrel chỉ được DÙNG trong store_dynamic.go"},
	{ten: "L6-sql dung squirrel ngoai store_dynamic.go moi cho mot vi pham",
		sua: themSQL("internal/catalog/review/store_lo.go",
			ChoSQL{Dong: 6, Loai: LoaiDungSquirrel, Nhan: "SelectBuilder.Where", Ma: "b.Where(x)", XuatXu: XuatXuKhac},
			ChoSQL{Dong: 6, Loai: LoaiDungSquirrel, Nhan: "SelectBuilder.From", Ma: `b.From("catalog.products")`, XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL, LuatSQL}},
	{ten: "hop le: L6-sql dung squirrel trong store_dynamic.go",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 20, Loai: LoaiDungSquirrel, Nhan: "SelectBuilder.Where", Ma: "b.Where(dk)", XuatXu: XuatXuKhac})},
	{ten: "L6-sql chu squirrel ngoai store_dynamic.go van do du da co L6-squirrel",
		sua: ghep(themFile("internal/catalog/shop/store.go", importSquirrel),
			themSQL("internal/catalog/shop/store.go",
				ChoSQL{Dong: 29, Loai: LoaiSquirrel, Nhan: "SelectBuilder.OrderBy", Ma: "x", XuatXu: XuatXuKhac},
				ChoSQL{Dong: 33, Loai: LoaiLimit, Nhan: "SelectBuilder.Limit", Ma: "20", XuatXu: XuatXuKhac})),
		muon: []string{LuatSquirrel, LuatSQL, LuatSQL}},
	// Kiểu tự viết cài interface chèn chữ SQL của squirrel (Sqlizer,
	// PlaceholderFormat): đỏ ở MỌI file xét SQL, trong hay ngoài
	// store_dynamic.go (review cuối 1c.1 C2=C6). squirrel chèn nguyên văn chữ
	// SQL mà ToSql() trả — kể cả ở vị trí bind (Expr, Set, Values) và phần tử
	// And/Or — nên mọi Sqlizer phải là giá trị kiểu của squirrel dùng trực tiếp
	// (không tự cài; không nhúng, không generic: loại cam).
	{ten: "L6-sql kieu tu cai Sqlizer o file thuong",
		sua: themSQL("internal/catalog/review/tho.go",
			ChoSQL{Dong: 5, Loai: LoaiTuCai, Nhan: "squirrel.Sqlizer", Ma: "type tho (method ToSql)", XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: "internal/catalog/review/tho.go: dòng 5: type tho (method ToSql) tự cài squirrel.Sqlizer"},
	{ten: "L6-sql kieu tu cai PlaceholderFormat trong store_dynamic.go",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 9, Loai: LoaiTuCai, Nhan: "squirrel.PlaceholderFormat", Ma: "type dinhDang (method ReplacePlaceholders)", XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: "type dinhDang (method ReplacePlaceholders) tự cài squirrel.PlaceholderFormat"},
	{ten: "L6-sql kieu tu cai o cmd",
		sua: themSQL("cmd/api/x.go",
			ChoSQL{Dong: 3, Loai: LoaiTuCai, Nhan: "squirrel.Sqlizer", Ma: "type t (method ToSql)", XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}},
	{ten: "hop le: kieu tu cai trong file _test.go",
		sua: themSQL("internal/catalog/review/tho_test.go",
			ChoSQL{Dong: 3, Loai: LoaiTuCai, Nhan: "squirrel.Sqlizer", Ma: "type tho (method ToSql)", XuatXu: XuatXuKhac})},
	// Đường mà chữ SQL đi qua không kiểm được (sq.ConcatExpr, giao thức thô của
	// pgconn, field sink ghi ngoài tầm luật): cấm hẳn, trong hay ngoài
	// store_dynamic.go, thông báo mang lý do riêng (không phải lý do của sink
	// hay của chỗ dùng squirrel).
	{ten: "L6-sql cam trong store_dynamic.go",
		sua: themSQL("internal/search/store_dynamic.go",
			ChoSQL{Dong: 12, Loai: LoaiCam, Nhan: "squirrel.ConcatExpr", Ma: "sq.ConcatExpr(\"TRUE\") (phần tử in nguyên văn)", XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: "internal/search/store_dynamic.go: dòng 12: squirrel.ConcatExpr: sq.ConcatExpr(\"TRUE\") (phần tử in nguyên văn) — luật không kiểm được chữ SQL đi qua đường này"},
	{ten: "L6-sql cam o file thuong",
		sua: themSQL("internal/catalog/review/zz_mut.go",
			ChoSQL{Dong: 15, Loai: LoaiCam, Nhan: "PgConn.Frontend", Ma: "c.PgConn().Frontend()", XuatXu: XuatXuKhac}),
		muon: []string{LuatSQL}, chua: "internal/catalog/review/zz_mut.go: dòng 15: PgConn.Frontend: c.PgConn().Frontend() — luật không kiểm được chữ SQL đi qua đường này"},
	{ten: "hop le: cam trong file _test.go",
		sua: themSQL("internal/catalog/review/zz_mut_test.go",
			ChoSQL{Dong: 15, Loai: LoaiCam, Nhan: "PgConn.Frontend", Ma: "c.PgConn().Frontend()", XuatXu: XuatXuKhac})},
	// Thư viện bên trong của squirrel: builder.Set/Append ghi thẳng field của
	// builder (Limit, GroupBys, Options là chuỗi in nguyên văn) — lách mọi vị
	// trí chữ. Cấm import ở MỌI file, kể cả store_dynamic.go.
	{ten: "L6-squirrel lann/builder trong store_dynamic.go",
		sua:  themFile("internal/search/store_dynamic.go", "github.com/lann/builder"),
		muon: []string{LuatSquirrel}, chua: `internal/search/store_dynamic.go: import "github.com/lann/builder"`},
	{ten: "L6-squirrel lann/ps trong file thuong",
		sua:  themFile("internal/catalog/shop/store.go", "github.com/lann/ps"),
		muon: []string{LuatSquirrel}},
	// Ngoại lệ L6-sql miễn theo FILE (ngoaiLeADR004), như L5-handler.
	{ten: "hop le: ngoai le L6-sql khop file",
		sua: ghep(themSQL("internal/platform/pg/selftest.go", sinkKhac(48), sinkKhac(52)),
			func(_ *Repo, p *Policy) {
				p.NgoaiLe = append(p.NgoaiLe, NgoaiLe{LuatSQL, "internal/platform/pg/selftest.go", "thử"})
			})},

	// platformdb — chỉ platform/** và health.
	{ten: "platformdb bi context import",
		sua:  them("internal/catalog/shop", m("internal/platform/platformdb")),
		muon: []string{LuatPlatformDB}},
	{ten: "platformdb bi cmd import",
		sua:  them("cmd/api", m("internal/platform/platformdb")),
		muon: []string{LuatPlatformDB}},
	{ten: "platformdb bi file test ngoai platform import",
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
	{ten: "shadowproxy import thang redis",
		sua:  them("cmd/shadowproxy", m("internal/platform/redis")),
		muon: []string{LuatShadow}},
	{ten: "shadowproxy phu thuoc gian tiep pg",
		sua:  them("internal/proxy", m("internal/platform/pg")),
		muon: []string{LuatShadow}, chua: "cmd/shadowproxy → internal/proxy → internal/platform/pg"},
	{ten: "shadowproxy phu thuoc gian tiep context",
		sua:  them("internal/proxy", m("internal/featureflag")),
		muon: []string{LuatShadow}, chua: "internal/proxy → internal/featureflag"},
	{ten: "shadowproxy phu thuoc goi con cua mq",
		sua:  them("internal/proxy", m("internal/platform/mq/topology")),
		muon: []string{LuatShadow}},
	{ten: "shadowproxy import thang pgx",
		sua:  them("cmd/shadowproxy", "github.com/jackc/pgx/v5/pgxpool"),
		muon: []string{LuatShadow}, chua: "github.com/jackc/pgx"},
	{ten: "shadowproxy phu thuoc gian tiep go-redis",
		sua:  them("internal/proxy", "github.com/redis/go-redis/v9"),
		muon: []string{LuatShadow}, chua: "github.com/redis/go-redis"},
	{ten: "shadowproxy phu thuoc gian tiep amqp091",
		sua:  them("internal/proxy", "github.com/rabbitmq/amqp091-go"),
		muon: []string{LuatShadow}, chua: "github.com/rabbitmq/amqp091-go"},
	{ten: "shadowproxy phu thuoc gian tiep platform/es",
		sua:  them("internal/proxy", m("internal/platform/es")),
		muon: []string{LuatShadow}, chua: "cmd/shadowproxy → internal/proxy → internal/platform/es"},
	{ten: "shadowproxy import thang go-elasticsearch",
		sua:  them("cmd/shadowproxy", "github.com/elastic/go-elasticsearch/v8"),
		muon: []string{LuatShadow}, chua: "github.com/elastic/go-elasticsearch"},
	// Tiền tố driver so bằng HasPrefix thuần, không đòi ranh giới "/":
	// module anh em cùng tiền tố (wrapper driver) cũng bị cấm.
	{ten: "shadowproxy phu thuoc gian tiep wrapper pgx-shopspring-decimal",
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
	{ten: "bo-cuc thu muc internal chua khai",
		sua:  them("internal/foo", "fmt"),
		muon: []string{LuatBoCuc}, chua: "internal/foo"},
	{ten: "bo-cuc file go o thu muc gom nhom cua context",
		sua:  themFile("internal/catalog/catalog.go", "fmt"),
		muon: []string{LuatBoCuc}},
	{ten: "bo-cuc file go o internal/platform",
		sua:  themFile("internal/platform/doc.go"),
		muon: []string{LuatBoCuc}},
	{ten: "bo-cuc file go o internal",
		sua:  themFile("internal/doc.go"),
		muon: []string{LuatBoCuc}},
	{ten: "hop le: context mot module co file o goc",
		sua: themFile("internal/search/search.go", "fmt")},
	// internal/<ctx>/internal/ chỉ chứa <ctx>db/: package nằm ở đó được coi
	// là "sqlc riêng vùng" và miễn allowlist, nên code dùng chung đặt ở đó
	// (hay file .go đặt thẳng vào) sẽ lách luật 3.
	{ten: "hop le: file trong ctxdb",
		sua: themFile("internal/catalog/internal/catalogdb/models.go", "context")},
	{ten: "bo-cuc file go dat thang trong internal cua context",
		sua:  themFile("internal/catalog/internal/helper.go", "fmt"),
		muon: []string{LuatBoCuc}, chua: "internal/catalog/internal/helper.go"},
	{ten: "bo-cuc goi khac ctxdb trong internal cua context",
		sua:  themFile("internal/catalog/internal/util/util.go", "fmt"),
		muon: []string{LuatBoCuc}, chua: "internal/catalog/internal/catalogdb"},
	{ten: "bo-cuc ctxdb sai ten context",
		sua:  themFile("internal/catalog/internal/searchdb/db.go"),
		muon: []string{LuatBoCuc}},
	{ten: "bo-cuc file go dat thang trong internal cua context mot module",
		sua:  themFile("internal/search/internal/x.go"),
		muon: []string{LuatBoCuc}},

	// policy — chính dữ liệu policy_test.go sai.
	// Ngoại lệ thật của ADR-004 hiện rỗng, nên mỗi ca tự dựng ngoại lệ nó cần.
	{ten: "policy ngoai le thua",
		sua: func(_ *Repo, p *Policy) {
			p.NgoaiLe = append(p.NgoaiLe, NgoaiLe{LuatHandler, "internal/catalog/shop/handler.go", "không khớp vi phạm nào"})
		},
		muon: []string{LuatPolicy}, chua: "ngoại lệ"},
	{ten: "hop le: ngoai le khop vi pham va co ly do",
		sua: ghep(themFile("internal/catalog/shop/handler_x.go", "github.com/jackc/pgx/v5"),
			func(_ *Repo, p *Policy) {
				p.NgoaiLe = append(p.NgoaiLe, NgoaiLe{LuatHandler, "internal/catalog/shop/handler_x.go", "thử"})
			})},
	{ten: "policy ngoai le thieu ly do",
		sua: ghep(themFile("internal/catalog/shop/handler_x.go", "github.com/jackc/pgx/v5"),
			func(_ *Repo, p *Policy) {
				p.NgoaiLe = append(p.NgoaiLe, NgoaiLe{LuatHandler, "internal/catalog/shop/handler_x.go", ""})
			}),
		muon: []string{LuatPolicy}},
	// Ngoại lệ không được miễn vi phạm policy: policy là lỗi của chính dữ
	// liệu ADR (allowlist thiếu lý do, DAG có vòng...), miễn nó là tắt kiểm.
	{ten: "policy ngoai le khong che duoc vi pham policy",
		sua: func(_ *Repo, p *Policy) {
			p.Allowlist[0].LyDo = ""
			p.NgoaiLe = append(p.NgoaiLe, NgoaiLe{LuatPolicy, "allowlist catalog/review → catalog/product", "che lỗi"})
		},
		muon: []string{LuatPolicy, LuatPolicy}, chua: "thiếu LyDo"},
	{ten: "policy ngoai le cho luat policy khong khop gi chi bao mot lan",
		sua:  func(_ *Repo, p *Policy) { p.NgoaiLe = append(p.NgoaiLe, NgoaiLe{LuatPolicy, "x", "thử"}) },
		muon: []string{LuatPolicy}, chua: "không được miễn"},
	{ten: "policy ngoai le cho luat khong ton tai",
		sua:  func(_ *Repo, p *Policy) { p.NgoaiLe = append(p.NgoaiLe, NgoaiLe{"L9", "x.go", "thử"}) },
		muon: []string{LuatPolicy}},
	{ten: "policy allowlist thieu ly do",
		sua:  func(_ *Repo, p *Policy) { p.Allowlist[0].LyDo = " " },
		muon: []string{LuatPolicy}},
	{ten: "policy allowlist khoa module sai",
		sua:  themAllowlist("catalog", "search", "context nhiều module không phải khoá module"),
		muon: []string{LuatPolicy}},
	{ten: "policy allowlist khai trung",
		sua:  themAllowlist("search", "catalog/productview", "trùng"),
		muon: []string{LuatPolicy}},
	{ten: "policy DAG co vong",
		sua:  func(_ *Repo, p *Policy) { p.DAG = append(p.DAG, Canh{Tu: "catalog/stock", Den: "flashsale"}) },
		muon: []string{LuatPolicy}, chua: "vòng"},
	{ten: "policy DAG dau mut khong ton tai",
		sua:  func(_ *Repo, p *Policy) { p.DAG = append(p.DAG, Canh{Tu: "foo", Den: "search"}) },
		muon: []string{LuatPolicy}},
	{ten: "policy DAG canh trong mot context",
		sua:  func(_ *Repo, p *Policy) { p.DAG = append(p.DAG, Canh{Tu: "catalog/shop", Den: "catalog/stock"}) },
		muon: []string{LuatPolicy}},
}

func TestLuat_DuLieuTongHop(t *testing.T) {
	for _, ca := range cacCaLuat {
		t.Run(ca.ten, func(t *testing.T) {
			r, p := coBan(), policyThu()
			if ca.sua != nil {
				ca.sua(&r, &p)
			}
			vs := KiemTra(r, p)

			got := luatCua(vs)
			want := slices.Clone(ca.muon)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("luật vi phạm = %v, muốn %v\n%s", got, want, lietKe(vs))
			}
			if ca.chua != "" && !strings.Contains(lietKe(vs), ca.chua) {
				t.Errorf("không vi phạm nào chứa %q\n%s", ca.chua, lietKe(vs))
			}
		})
	}
}

// luatCua trả tập (có lặp, đã sort) Luat của các vi phạm.
func luatCua(vs []ViPham) []string {
	out := []string{}
	for _, v := range vs {
		out = append(out, v.Luat)
	}
	slices.Sort(out)
	return out
}

func lietKe(vs []ViPham) string {
	var b strings.Builder
	for _, v := range vs {
		b.WriteString("  " + v.String() + "\n")
	}
	return b.String()
}
