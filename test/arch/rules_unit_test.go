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
// sau khi tách: handler.go chỉ còn HTTP, phần chạm DB ở checks.go/module.go).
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
			m("internal/search"), m("internal/flashsale"), m("internal/iam/sellerapp")),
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

	r.Files = []File{
		// internal/health sau khi tách (ADR-004 §3): handler.go chỉ còn HTTP;
		// phần chạm DB ở checks.go/module.go — L5 chỉ xét file handler*.go.
		{Rel: "internal/health/handler.go", Imports: []string{"net/http", m("internal/platform/httpx")}},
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
		{Rel: "internal/platform/pg/pg.go", Imports: []string{"github.com/jackc/pgx/v5/pgxpool"}},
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

	// L6 — squirrel chỉ trong store_dynamic.go.
	{ten: "L6 squirrel trong store.go",
		sua:  themFile("internal/catalog/shop/store.go", importSquirrel),
		muon: []string{LuatSquirrel}},
	{ten: "L6 squirrel trong store_dynamic_test.go",
		sua:  themFile("internal/search/store_dynamic_test.go", importSquirrel),
		muon: []string{LuatSquirrel}},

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
