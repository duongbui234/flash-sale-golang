package proxy

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "routes.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTable_KhopCuThePhaiThangWildcard(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	tests := []struct {
		method, path string
		want         Mode
	}{
		{"GET", "/api/v1/products", ModeShadow},
		{"GET", "/api/v1/products/7c9e6679", ModeGo},
		{"POST", "/api/v1/products", ModeNest}, // method khác → rơi wildcard
		{"GET", "/api/v1/cart", ModeNest},
	}
	for _, tc := range tests {
		if got := tbl.Mode(tc.method, tc.path); got != tc.want {
			t.Errorf("Mode(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

// Không có wildcard thì mặc định vẫn phải là nest — an toàn khi thiếu cấu hình.
func TestTable_MacDinhNest(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `[]`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := tbl.Mode("GET", "/bat/ky"); got != ModeNest {
		t.Errorf("mặc định = %v, want ModeNest", got)
	}
}

// TestTable_ModeKhongHopLe: mode ngoài nest/shadow/go phải bị từ chối lúc
// nạp — thà fail-fast lúc load còn hơn để một giá trị rác lọt vào bảng rồi
// gây hành vi khó hiểu lúc match.
func TestTable_ModeKhongHopLe(t *testing.T) {
	_, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products"
  mode: banana
`))
	if err == nil {
		t.Fatal("mong đợi lỗi với mode không hợp lệ, nhận nil")
	}
	if !strings.Contains(err.Error(), "banana") {
		t.Errorf("lỗi phải nêu giá trị mode sai; nhận: %v", err)
	}
}

// TestParseRules_MauKhongBaoGioKhop: mẫu rule mà sau P7 (tachPath từ chối
// segment rỗng, path phải bắt đầu bằng "/") không bao giờ khớp request nào
// là rule CHẾT IM LẶNG — nguy hiểm nhất ở rule nest ngoại lệ kiểu /shops/me:
// gõ sai thì /shops/me rơi vào {id} shadow/go. Từ chối lúc nạp, toàn-hoặc-
// không như P9 (Reload giữ bảng cũ).
func TestParseRules_MauKhongBaoGioKhop(t *testing.T) {
	tests := []struct{ ten, match, loi string }{
		{"segment rỗng giữa pattern", "GET /api/v1/shops//me", "segment rỗng"},
		{"segment rỗng ở đầu sau prefix", "GET /api//v1/x", "segment rỗng"},
		{"path chỉ là /", "GET /", "segment rỗng"},
		{"path rỗng", "GET ", `phải bắt đầu bằng "/"`},
		{"khoảng trắng thừa giữa method và path", "GET  /api/v1/x", `phải bắt đầu bằng "/"`},
		{"path không bắt đầu bằng /", "GET api/v1/x", `phải bắt đầu bằng "/"`},
		{"method viết thường", "get /api/v1/x", "method"},
		{"method có ký tự lạ", "G-T /api/v1/x", "method"},
		{"rule trùng khoá (method, segment)", "GET /api/v1/shops/me/", "trùng"},
	}
	for _, tc := range tests {
		t.Run(tc.ten, func(t *testing.T) {
			_, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/shops/me"
  mode: nest
- match: "`+tc.match+`"
  mode: nest
- match: "*"
  mode: nest
`))
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("match %q: err = %v, muốn lỗi chứa %q", tc.match, err, tc.loi)
			}
		})
	}
	// Mẫu hợp lệ vẫn nạp được: "/" cuối (Trim), rule HEAD riêng trước GET cùng path.
	if _, err := LoadRoutes(writeTemp(t, `
- match: "HEAD /api/v1/x"
  mode: nest
- match: "GET /api/v1/x"
  mode: nest
- match: "POST /api/v1/cart/"
  mode: nest
- match: "*"
  mode: nest
`)); err != nil {
		t.Errorf("mẫu hợp lệ bị từ chối: %v", err)
	}
}

// TestParseRules_Sample (spec §12.B): trường sample của rule đọc strict — chỉ
// nhận số YAML (!!int, !!float) trong (0, 1]. Không khai thì Rule.Sample = 0,
// nghĩa là mirror mọi request. Khai sai thì cả file bị từ chối, như mode sai:
// một sample gõ sai mà lặng lẽ thành "mirror hết" sẽ đổi tải mirror lên
// PgBouncer, còn thành "mirror rất ít" thì phiên shadow rỗng mà không ai hay.
// Chuỗi (kể cả "0.5" có ngoặc), rỗng, ~, bool, NaN, vô cực, danh sách, map
// đều sai.
func TestParseRules_Sample(t *testing.T) {
	rule := func(dong string) string {
		return "- match: \"GET /api/v1/products\"\n  mode: shadow\n" + dong + "- match: \"*\"\n  mode: nest\n"
	}
	for _, tc := range []struct {
		dong string
		muon float64
	}{
		{"", 0},
		{"  sample: 0.4\n", 0.4},
		{"  sample: 1\n", 1},
		{"  sample: 1.0\n", 1},
		{"  sample: .25\n", 0.25},
		{"  sample: 1e-3\n", 0.001},
	} {
		tbl, err := LoadRoutes(writeTemp(t, rule(tc.dong)))
		if err != nil {
			t.Errorf("%q: LoadRoutes lỗi %v, muốn nạp được", tc.dong, err)
			continue
		}
		if got := tbl.Match("GET", "/api/v1/products").Sample; got != tc.muon {
			t.Errorf("%q: Rule.Sample = %v, muốn %v", tc.dong, got, tc.muon)
		}
	}
	const khongPhaiSo, ngoaiKhoang = "phải là một số", "nằm ngoài (0, 1]"
	for _, tc := range []struct{ dong, loi string }{
		{"  sample: 0\n", ngoaiKhoang},
		{"  sample: 0.0\n", ngoaiKhoang},
		{"  sample: -0.1\n", ngoaiKhoang},
		{"  sample: 1.5\n", ngoaiKhoang},
		{"  sample: 1.0000001\n", ngoaiKhoang},
		{"  sample: .nan\n", ngoaiKhoang},
		{"  sample: .inf\n", ngoaiKhoang},
		{"  sample:\n", ngoaiKhoang},
		{"  sample: ~\n", ngoaiKhoang},
		{"  sample: \"0.5\"\n", khongPhaiSo},
		{"  sample: '0.5'\n", khongPhaiSo},
		{"  sample: 50%\n", khongPhaiSo},
		{"  sample: abc\n", khongPhaiSo},
		{"  sample: true\n", khongPhaiSo},
		{"  sample: 1e400\n", khongPhaiSo},
		{"  sample: [0.5]\n", khongPhaiSo},
		{"  sample: {s: 0.5}\n", khongPhaiSo},
	} {
		tbl, err := LoadRoutes(writeTemp(t, rule(tc.dong)))
		if err == nil || tbl != nil {
			t.Errorf("%q: LoadRoutes = (%v, %v), muốn lỗi và không có bảng", tc.dong, tbl, err)
			continue
		}
		for _, chua := range []string{"sample", `rule "GET /api/v1/products"`, tc.loi} {
			if !strings.Contains(err.Error(), chua) {
				t.Errorf("%q: lỗi phải chứa %q; nhận: %v", tc.dong, chua, err)
			}
		}
	}
}

// TestTable_WildcardKhongPhaiCuoiCung: đây là judgement call của task-19 —
// wildcard "*" đặt sớm sẽ che khuất MỌI rule cụ thể xếp sau nó (Mode() trả
// rule đầu tiên khớp). Thay vì chỉ ghi chú bằng comment và tin người viết
// routes.yaml sẽ luôn xếp đúng thứ tự, ta validate cứng lúc LoadRoutes/
// Reload: "*" phải là rule cuối cùng, nếu không thì từ chối nạp — che khuất
// một rule "go"/"shadow" quan trọng phía sau bằng sai thứ tự file là một
// lớp lỗi hoàn toàn có thể tự động bắt được, và cấu hình này càng nhạy cảm
// (nó là toàn bộ cơ chế cutover/rollback) thì càng nên fail-fast thay vì
// im lặng làm sai.
func TestTable_WildcardKhongPhaiCuoiCung(t *testing.T) {
	_, err := LoadRoutes(writeTemp(t, `
- match: "*"
  mode: nest
- match: "GET /api/v1/products"
  mode: go
`))
	if err == nil {
		t.Fatal("mong đợi lỗi khi \"*\" không phải rule cuối, nhận nil")
	}
	if !strings.Contains(err.Error(), "*") {
		t.Errorf("lỗi phải nhắc tới wildcard; nhận: %v", err)
	}
}

// TestTable_ReloadThatBai_GiuBangCu: đây là toàn bộ lý do route table dùng
// atomic.Pointer thay vì field thường — routes.yaml hỏng lúc SIGHUP không
// được phép làm sập bảng đang chạy tốt. Table cũ (đã LoadRoutes thành
// công) phải tiếp tục phục vụ y nguyên sau một Reload thất bại.
func TestTable_ReloadThatBai_GiuBangCu(t *testing.T) {
	good := writeTemp(t, `
- match: "GET /api/v1/products"
  mode: go
- match: "*"
  mode: nest
`)
	tbl, err := LoadRoutes(good)
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := tbl.Mode("GET", "/api/v1/products"); got != ModeGo {
		t.Fatalf("trước reload: Mode = %v, want ModeGo", got)
	}

	bad := writeTemp(t, `not: [valid, yaml, mapping`)
	if err := tbl.Reload(bad); err == nil {
		t.Fatal("mong đợi Reload lỗi với YAML hỏng, nhận nil")
	}

	// Bảng cũ phải còn nguyên — vẫn ModeGo, KHÔNG rơi về ModeNest mặc định.
	if got := tbl.Mode("GET", "/api/v1/products"); got != ModeGo {
		t.Errorf("sau reload lỗi: Mode = %v, want ModeGo (giữ bảng cũ)", got)
	}
}

// TestTable_ReloadThanhCong_ApDungBangMoi: chiều ngược lại — reload với file
// hợp lệ phải thay bảng ngay, đây chính là cơ chế cutover/rollback (§6.1).
func TestTable_ReloadThanhCong_ApDungBangMoi(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := tbl.Mode("GET", "/api/v1/products"); got != ModeNest {
		t.Fatalf("trước reload: Mode = %v, want ModeNest", got)
	}

	next := writeTemp(t, `- match: "GET /api/v1/products"
  mode: go
- match: "*"
  mode: nest
`)
	if err := tbl.Reload(next); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if got := tbl.Mode("GET", "/api/v1/products"); got != ModeGo {
		t.Errorf("sau reload: Mode = %v, want ModeGo", got)
	}
}

// TestTable_Rules: Rules() là cửa sổ CHỈ-ĐỌC cho code ngoài package
// (cmd/api/router_test.go đối chiếu routes.yaml với router chi) — để bên đó
// không phải viết parser routes.yaml thứ hai có thể lệch ngữ nghĩa với
// parseRules. Phải: đúng thứ tự file, tách đúng method/path, "*" không có
// method/path, và là BẢN SAO (sửa kết quả không được đụng bảng đang chạy).
func TestTable_Rules(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "GET /api/v1/cart/"
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	got := tbl.Rules()
	want := []Rule{
		{Match: "GET /api/v1/products/{id}", Method: "GET", Path: "/api/v1/products/{id}", Mode: ModeGo},
		{Match: "GET /api/v1/cart/", Method: "GET", Path: "/api/v1/cart/", Mode: ModeShadow},
		{Match: "*", Mode: ModeNest},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Rules() = %+v\nwant %+v", got, want)
	}

	// Bản sao: sửa phần tử trả về không được đổi hành vi Mode() của bảng.
	got[0].Mode = ModeNest
	if m := tbl.Mode("GET", "/api/v1/products/7c9e6679"); m != ModeGo {
		t.Errorf("sửa kết quả Rules() làm đổi bảng: Mode = %v, want ModeGo", m)
	}

	// Bảng chưa nạp (zero value) → nil, không panic.
	if r := (&Table{}).Rules(); r != nil {
		t.Errorf("Table rỗng: Rules() = %+v, want nil", r)
	}
}

// TestTable_Match_TraVeRule (P6): Match trả CẢ rule khớp, để proxy thống kê
// được theo mẫu route (vd "GET /api/v1/products/{id}") chứ không theo URL
// cụ thể. Không rule nào khớp thì trả Rule{Mode: ModeNest}: Match rỗng,
// mode an toàn về phía Nest.
func TestTable_Match_TraVeRule(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{id}"
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	tests := []struct {
		method, path string
		want         Rule
	}{
		{"GET", "/api/v1/products/7c9e6679",
			Rule{Match: "GET /api/v1/products/{id}", Method: "GET", Path: "/api/v1/products/{id}", Mode: ModeShadow}},
		{"POST", "/api/v1/products/7c9e6679", Rule{Match: "*", Mode: ModeNest}},
	}
	for _, tc := range tests {
		if got := tbl.Match(tc.method, tc.path); got != tc.want {
			t.Errorf("Match(%s %s) = %+v, muốn %+v", tc.method, tc.path, got, tc.want)
		}
	}

	khongWildcard, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{id}"
  mode: shadow
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := khongWildcard.Match("GET", "/api/v1/cart"); got != (Rule{Mode: ModeNest}) {
		t.Errorf("không rule nào khớp: Match = %+v, muốn Rule{Mode: ModeNest}", got)
	}
	if got := (&Table{}).Match("GET", "/api/v1/cart"); got != (Rule{Mode: ModeNest}) {
		t.Errorf("bảng chưa nạp: Match = %+v, muốn Rule{Mode: ModeNest}", got)
	}
}

// TestTable_HEADDungRuleGET (P5, S13): Express trả HEAD bằng handler GET,
// nên HEAD của một route đang shadow cũng phải được mirror. Rule GET khớp
// request HEAD; rule của method khác (POST) thì không. Mode() đi qua Match
// nên cho cùng kết quả.
func TestTable_HEADDungRuleGET(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "POST /api/v1/cart"
  mode: go
- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := tbl.Match("HEAD", "/api/v1/products"); got.Match != "GET /api/v1/products" || got.Mode != ModeShadow {
		t.Errorf("Match(HEAD /api/v1/products) = %+v, muốn rule GET mode shadow", got)
	}
	if got := tbl.Mode("HEAD", "/api/v1/products"); got != ModeShadow {
		t.Errorf("Mode(HEAD /api/v1/products) = %v, muốn ModeShadow", got)
	}
	if got := tbl.Mode("HEAD", "/api/v1/cart"); got != ModeNest {
		t.Errorf("Mode(HEAD /api/v1/cart) = %v, muốn ModeNest (HEAD không khớp rule POST)", got)
	}
}

// TestTable_RuleHEADRiengDatTruocThang (P5): muốn HEAD đi khác GET thì đặt
// một rule HEAD riêng TRƯỚC rule GET. Thứ tự "rule đầu tiên thắng" giữ
// nguyên: rule HEAD đặt SAU rule GET thì rule GET khớp trước và thắng.
func TestTable_RuleHEADRiengDatTruocThang(t *testing.T) {
	truoc, err := LoadRoutes(writeTemp(t, `
- match: "HEAD /api/v1/products"
  mode: nest
- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := truoc.Match("HEAD", "/api/v1/products"); got.Match != "HEAD /api/v1/products" || got.Mode != ModeNest {
		t.Errorf("rule HEAD đặt trước: Match(HEAD) = %+v, muốn rule HEAD mode nest", got)
	}
	if got := truoc.Mode("GET", "/api/v1/products"); got != ModeShadow {
		t.Errorf("rule HEAD đặt trước: Mode(GET) = %v, muốn ModeShadow", got)
	}

	sau, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products"
  mode: shadow
- match: "HEAD /api/v1/products"
  mode: nest
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := sau.Match("HEAD", "/api/v1/products"); got.Match != "GET /api/v1/products" || got.Mode != ModeShadow {
		t.Errorf("rule HEAD đặt sau: Match(HEAD) = %+v, muốn rule GET (khớp trước) mode shadow", got)
	}
}

// TestTable_Match_TrenEscapedPath (P7, KS-R7): Match nhận path ở dạng ESCAPE
// (r.URL.EscapedPath()) và so từng segment NGUYÊN VĂN, như Express so route
// trên pathname thô:
//   - "%2F" nằm trong MỘT segment: /products/x%2Fimages là {id}="x%2Fimages"
//     (chi và Express cùng route vào detail), không phải rule images;
//   - segment escape không được decode: tre%65 không phải tree;
//   - chỉ bỏ đúng MỘT "/" cuối;
//   - segment rỗng ("//" ở đầu, giữa hay cuối) và path không bắt đầu bằng "/"
//     không khớp rule cụ thể nào: đi theo "*" (SP6 lát 4);
//   - vì vậy placeholder không bao giờ khớp segment rỗng.
func TestTable_Match_TrenEscapedPath(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/products/{productId}/images"
  mode: shadow
- match: "GET /api/v1/products/{id}"
  mode: go
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	tests := []struct {
		path string
		want string // Rule.Match muốn nhận
	}{
		{"/api/v1/products/7c9e6679/images", "GET /api/v1/products/{productId}/images"},
		{"/api/v1/products/x%2Fimages", "GET /api/v1/products/{id}"},
		{"/api/v1/products/%7Ba%7D", "GET /api/v1/products/{id}"},
		{"/api/v1/categories/tree", "GET /api/v1/categories/tree"},
		{"/api/v1/categories/tree/", "GET /api/v1/categories/tree"},
		{"/api/v1/categories/tre%65", "*"},
		{"/api/v1/categories%2Ftree", "*"},
		{"/api/v1/categories/tree//", "*"},
		{"//api/v1/categories/tree", "*"},
		{"api/v1/categories/tree", "*"},
		{"/api/v1/products//images", "*"},
		{"/", "*"},
		{"", "*"},
	}
	for _, tc := range tests {
		got := tbl.Match(http.MethodGet, tc.path)
		if got.Match != tc.want {
			t.Errorf("Match(GET %q) = %+v, muốn rule %q", tc.path, got, tc.want)
		}
	}
}

// TestTable_RuleNestKhongPhanBietHoaThuong (P8, KS1b nền Go §2): Express so
// route không phân biệt hoa thường, nên Nest trả 401 cho /shops/ME (route
// @Get('me')). Rule mode nest vì vậy so literal không phân biệt hoa thường —
// chiều an toàn, chỉ đẩy thêm traffic về Nest. Rule shadow/go vẫn phân biệt
// (ID-003): biến thể hoa rơi xuống rule sau, cuối cùng về Nest qua "*".
// Literal so trên path escape nên "%6De" không phải "me" (Express cũng vậy).
func TestTable_RuleNestKhongPhanBietHoaThuong(t *testing.T) {
	tbl, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/shops/me"
  mode: nest
- match: "GET /api/v1/shops/{id}"
  mode: shadow
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	tests := []struct{ method, path, want string }{
		{"GET", "/api/v1/shops/me", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/ME", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/mE", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/me/", "GET /api/v1/shops/me"},
		{"HEAD", "/api/v1/shops/me", "GET /api/v1/shops/me"},
		{"GET", "/API/V1/Shops/Me", "GET /api/v1/shops/me"},
		{"GET", "/api/v1/shops/%6De", "GET /api/v1/shops/{id}"},
		{"GET", "/api/v1/shops/019ea7e7-5a6d-73e0-9dd1-5766fae854b3", "GET /api/v1/shops/{id}"},
		{"GET", "/API/v1/shops/019ea7e7-5a6d-73e0-9dd1-5766fae854b3", "*"},
		{"GET", "/api/v1/categories/TREE", "*"},
	}
	for _, tc := range tests {
		if got := tbl.Match(tc.method, tc.path); got.Match != tc.want {
			t.Errorf("Match(%s %s) = %+v, muốn rule %q", tc.method, tc.path, got, tc.want)
		}
	}

	// Thứ tự quyết định: {id} đứng trước thì nuốt /shops/me.
	nguoc, err := LoadRoutes(writeTemp(t, `
- match: "GET /api/v1/shops/{id}"
  mode: shadow
- match: "GET /api/v1/shops/me"
  mode: nest
`))
	if err != nil {
		t.Fatalf("LoadRoutes: %v", err)
	}
	if got := nguoc.Match("GET", "/api/v1/shops/me"); got.Match != "GET /api/v1/shops/{id}" || got.Mode != ModeShadow {
		t.Errorf("{id} đứng trước: Match(GET /api/v1/shops/me) = %+v, muốn rule {id} mode shadow", got)
	}
}

// TestTable_WildcardShadowBiTuChoi (P9, spec §1.2; SP6 §7.5): "*" nhận nest hay
// go, không nhận shadow: mirror mọi path, kể cả path Go chưa có, chỉ sinh nhiễu
// và nhân đôi tải đọc. LoadRoutes lẫn Reload (SIGHUP) đều từ chối; Reload lỗi thì
// giữ bảng cũ.
func TestTable_WildcardShadowBiTuChoi(t *testing.T) {
	const yaml = `
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: shadow
`
	_, err := LoadRoutes(writeTemp(t, yaml))
	if err == nil || !strings.Contains(err.Error(), `"*"`) || !strings.Contains(err.Error(), "shadow") {
		t.Fatalf("LoadRoutes \"*\" mode shadow: err = %v, muốn lỗi nêu \"*\" và mode", err)
	}
	for _, cu := range []Mode{ModeNest, ModeGo} {
		tbl := tableWithMode(t, "- match: \"*\"\n  mode: "+string(cu)+"\n")
		if err := tbl.Reload(writeTemp(t, yaml)); err == nil {
			t.Fatal("Reload \"*\" mode shadow: err = nil, muốn lỗi")
		}
		if got := tbl.Match("GET", "/api/v1/cart"); got != (Rule{Match: "*", Mode: cu}) {
			t.Errorf("sau Reload lỗi: Match = %+v, muốn bảng cũ (\"*\" %s)", got, cu)
		}
	}
}

// TestTable_WildcardGo_NhanMoiThuConLai (SP6 §7.5): "*" ở go thì mọi request
// không khớp rule cụ thể đi Go: route lạ, method lạ, preflight, biến thể hoa
// thường, và path mà tachPath từ chối (segment rỗng, "/", "*" của OPTIONS *,
// chuỗi rỗng). Rule nest cụ thể còn lại vẫn thắng. Lùi là đổi lại một dòng.
func TestTable_WildcardGo_NhanMoiThuConLai(t *testing.T) {
	for _, mode := range []Mode{ModeGo, ModeNest} {
		tbl := tableWithMode(t, `- match: "GET /api/v1/shops/me"
  mode: nest
- match: "GET /api/v1/shops/{id}"
  mode: go
- match: "*"
  mode: `+string(mode)+"\n")
		for _, c := range []struct{ method, path string }{
			{"GET", "/"}, {"GET", ""}, {"GET", "//"}, {"GET", "///"}, {"OPTIONS", "*"}, {"GET", "/zzz"},
			{"GET", "/api//v1/shops/x"}, {"GET", "//api/v1/shops/x"}, {"GET", "/api/v1/shops//"}, {"GET", "/api/v1/shops/x//"},
			{"GET", "/API/v1/shops/x"}, {"OPTIONS", "/api/v1/shops/x"}, {"DELETE", "/api/v1/shops/x"}, {"PROPFIND", "/api/v1/shops/x"},
			{"GET", "/socket.io/"}, {"GET", "/api/docs"},
		} {
			if got := tbl.Match(c.method, c.path); got != (Rule{Match: "*", Mode: mode}) {
				t.Errorf("\"*\" %s: Match(%s %q) = %+v, muốn rule \"*\"", mode, c.method, c.path, got)
			}
		}
		if got := tbl.Match("GET", "/api/v1/shops/me"); got.Mode != ModeNest || got.Match == "*" {
			t.Errorf("\"*\" %s: rule nest cụ thể không thắng: %+v", mode, got)
		}
	}
	// Không có "*" thì path lạ vẫn về Nest, như thiếu cấu hình.
	khong := tableWithMode(t, "- match: \"GET /x\"\n  mode: go\n")
	for _, path := range []string{"/", "//x", "/y", ""} {
		if got := khong.Match("GET", path); got != (Rule{Mode: ModeNest}) {
			t.Errorf("không có \"*\": Match(GET %q) = %+v, muốn Rule{Mode: ModeNest}", path, got)
		}
	}
}

// TestParseRules_ShadowChiNhanGET (spec SP2 A46, §11.4): proxy chỉ mirror
// GET/HEAD (chốt cứng của serveShadow), nên rule mode shadow có method khác
// đúng chữ "GET" — kể cả HEAD (đã theo rule GET), "*", chữ thường — là rule
// vô ích: Nest vẫn phục vụ, mỗi request một dòng warn, differ không có dòng
// nào. parseRules từ chối với lỗi nêu số thứ tự (đếm từ 1) và mẫu của rule,
// nên cả LoadRoutes lẫn Reload (SIGHUP) đều không nạp; Reload lỗi thì giữ bảng
// cũ. Method khác GET ở mode go hay nest vẫn hợp lệ (route ghi đi thẳng nest
// → go).
func TestParseRules_ShadowChiNhanGET(t *testing.T) {
	for _, match := range []string{
		"POST /api/v1/auth/refresh", "PUT /api/v1/x", "PATCH /api/v1/x", "DELETE /api/v1/x",
		"HEAD /api/v1/products", "OPTIONS /api/v1/x", "* /api/v1/x", "get /api/v1/products",
	} {
		t.Run(match, func(t *testing.T) {
			yaml := `
- match: "GET /api/v1/categories/tree"
  mode: go
- match: "` + match + `"
  mode: shadow
- match: "*"
  mode: nest
`
			muon := "rule 2 (" + match + "): mode shadow chỉ nhận method GET (spec SP2 A46)"
			_, err := LoadRoutes(writeTemp(t, yaml))
			if err == nil || !strings.HasSuffix(err.Error(), ": "+muon) {
				t.Fatalf("LoadRoutes: err = %v, muốn kết thúc bằng %q", err, muon)
			}

			tbl := tableWithMode(t, `- match: "GET /api/v1/categories/tree"
  mode: go
- match: "*"
  mode: nest
`)
			if err := tbl.Reload(writeTemp(t, yaml)); err == nil || !strings.HasSuffix(err.Error(), ": "+muon) {
				t.Fatalf("Reload: err = %v, muốn kết thúc bằng %q", err, muon)
			}
			if got := tbl.Mode(http.MethodGet, "/api/v1/categories/tree"); got != ModeGo {
				t.Errorf("sau Reload lỗi: Mode(GET tree) = %v, muốn ModeGo (giữ bảng cũ)", got)
			}
		})
	}

	t.Run("GET shadow; POST, PUT, HEAD ở mode go hay nest vẫn nạp được", func(t *testing.T) {
		tbl, err := LoadRoutes(writeTemp(t, `
- match: "HEAD /api/v1/products"
  mode: nest
- match: "GET /api/v1/products"
  mode: shadow
- match: "POST /api/v1/auth/refresh"
  mode: go
- match: "PUT /api/v1/x"
  mode: nest
- match: "*"
  mode: nest
`))
		if err != nil {
			t.Fatalf("LoadRoutes: %v", err)
		}
		if got := tbl.Mode(http.MethodPost, "/api/v1/auth/refresh"); got != ModeGo {
			t.Errorf("Mode(POST refresh) = %v, muốn ModeGo", got)
		}
	})
}

// TestRoutesYAML_RuleMeDungTruocThamSo: trên routes.yaml THẬT, /shops/me và
// /vouchers/my (cả "/" cuối, HEAD) có rule riêng đứng trước GET /shops/{id} và
// GET /vouchers/{code}, nên không bị nuốt. Mode không ghim: SP6 lát 1 đưa hai
// rule này sang go. Biến thể hoa thì tuỳ mode: nest so không phân biệt (P8) nên
// vẫn vào rule riêng, go so literal nên vào rule tham số (ID-054).
func TestRoutesYAML_RuleMeDungTruocThamSo(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	for _, c := range []struct{ path, hoa, rule, thamSo string }{
		{"/api/v1/shops/me", "/api/v1/shops/ME", "GET /api/v1/shops/me", "GET /api/v1/shops/{id}"},
		{"/api/v1/vouchers/my", "/api/v1/vouchers/My", "GET /api/v1/vouchers/my", "GET /api/v1/vouchers/{code}"},
	} {
		var mode Mode
		for _, r := range []struct{ method, path string }{
			{"GET", c.path}, {"GET", c.path + "/"}, {"HEAD", c.path},
		} {
			got := tbl.Match(r.method, r.path)
			if got.Match != c.rule {
				t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule %q", r.method, r.path, got, c.rule)
			}
			mode = got.Mode
		}
		muon := c.rule
		if mode != ModeNest {
			muon = c.thamSo
		}
		if got := tbl.Match("GET", c.hoa); got.Match != muon {
			t.Errorf("routes.yaml: Match(GET %s) = %+v, muốn rule %q khi %q ở mode %s", c.hoa, got, muon, c.rule, mode)
		}
	}
}

func TestRoutesYAML_SP3C(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	want := []string{
		"GET /api/v1/seller-application/me",
		"GET /api/v1/seller-application/pending",
		"GET /api/v1/shops/admin/list",
		"POST /api/v1/seller-application/apply",
		"PATCH /api/v1/seller-application/{id}/reject",
		"PATCH /api/v1/seller-application/{id}/approve",
		"PATCH /api/v1/shops/me",
		"PATCH /api/v1/shops/me/status",
		"PATCH /api/v1/shops/admin/{id}/ban",
		"PATCH /api/v1/shops/admin/{id}/unban",
	}
	got := make(map[string]Mode)
	for _, rule := range tbl.Rules() {
		got[rule.Match] = rule.Mode
	}
	for _, match := range want {
		if mode, ok := got[match]; !ok {
			t.Errorf("routes.yaml: thiếu rule %q", match)
		} else if mode != ModeGo {
			t.Errorf("routes.yaml: rule %q mode = %s, muốn go", match, mode)
		}
	}
}

func TestRoutesYAML_SP3E(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	want := []string{
		"PATCH /api/v1/products/{id}/skus/{skuId}",
		"POST /api/v1/products/{id}/attributes",
		"POST /api/v1/products/{id}/skus",
		"PATCH /api/v1/products/{id}",
		"DELETE /api/v1/products/{id}",
		"PATCH /api/v1/products/{id}/restore",
		"POST /api/v1/products",
	}
	got := make(map[string]Mode)
	for _, rule := range tbl.Rules() {
		got[rule.Match] = rule.Mode
	}
	for _, match := range want {
		t.Run(match, func(t *testing.T) {
			if mode, ok := got[match]; !ok {
				t.Errorf("routes.yaml: thiếu rule %q", match)
			} else if mode != ModeGo {
				t.Errorf("routes.yaml: rule %q mode = %s, muốn go", match, mode)
			}
		})
	}
}

func TestRoutesYAML_SP3D1(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	want := []string{
		"POST /api/v1/products/{productId}/images",
		"PATCH /api/v1/products/{productId}/images/{imageId}/main",
		"DELETE /api/v1/products/{productId}/images/{imageId}",
	}
	got := make(map[string]Mode)
	for _, rule := range tbl.Rules() {
		got[rule.Match] = rule.Mode
	}
	for _, match := range want {
		t.Run(match, func(t *testing.T) {
			if mode, ok := got[match]; !ok {
				t.Errorf("routes.yaml: thiếu rule %q", match)
			} else if mode != ModeGo {
				t.Errorf("routes.yaml: rule %q mode = %s, muốn go", match, mode)
			}
		})
	}
}

func TestRoutesYAML_SP3F(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	want := []struct {
		match string
		mode  Mode
	}{
		{"GET /api/v1/vouchers", ModeGo},
		{"GET /api/v1/vouchers/{code}", ModeGo},
		{"GET /api/v1/shops/{id}/vouchers", ModeGo},
		{"GET /api/v1/dashboard/vouchers", ModeGo},
		{"GET /api/v1/dashboard/vouchers/{id}/stats", ModeGo},
		{"GET /api/v1/admin/vouchers", ModeGo},
		{"GET /api/v1/admin/vouchers/{id}/audit", ModeGo},
		{"POST /api/v1/vouchers/claim", ModeGo},
		{"POST /api/v1/dashboard/vouchers", ModeGo},
		{"PATCH /api/v1/dashboard/vouchers/{id}", ModeGo},
		{"DELETE /api/v1/dashboard/vouchers/{id}", ModeGo},
		{"POST /api/v1/admin/vouchers", ModeGo},
		{"PATCH /api/v1/admin/vouchers/{id}", ModeGo},
		{"DELETE /api/v1/admin/vouchers/{id}", ModeGo},
	}
	got := make(map[string]Mode)
	for _, rule := range tbl.Rules() {
		got[rule.Match] = rule.Mode
	}
	for _, tc := range want {
		t.Run(tc.match, func(t *testing.T) {
			if mode, ok := got[tc.match]; !ok {
				t.Errorf("routes.yaml: thiếu rule %q", tc.match)
			} else if mode != tc.mode {
				t.Errorf("routes.yaml: rule %q mode = %s, muốn %s", tc.match, mode, tc.mode)
			}
		})
	}
}

func TestRoutesYAML_SP3D2(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	want := []string{
		"POST /api/v1/upload/presigned",
		"POST /api/v1/upload/confirm",
		"DELETE /api/v1/upload/{id}",
		"POST /api/v1/upload/review-image",
		"POST /api/v1/upload/review-video",
		"POST /api/v1/shops/me/logo/upload-url",
		"PATCH /api/v1/shops/me/logo/confirm",
	}
	got := make(map[string]Mode)
	for _, rule := range tbl.Rules() {
		got[rule.Match] = rule.Mode
	}
	for _, match := range want {
		t.Run(match, func(t *testing.T) {
			if mode, ok := got[match]; !ok {
				t.Errorf("routes.yaml: thiếu rule %q", match)
			} else if mode != ModeGo {
				t.Errorf("routes.yaml: rule %q mode = %s, muốn go", match, mode)
			}
		})
	}
}

func TestRoutesYAML_SP3G(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	want := []string{
		"GET /api/v1/reviews/me",
		"GET /api/v1/seller/reviews",
		"GET /api/v1/admin/reviews/queue",
		"POST /api/v1/reviews/{id}/votes",
		"DELETE /api/v1/reviews/{id}/votes",
		"POST /api/v1/reviews/{id}/reports",
		"PATCH /api/v1/seller/reviews/{id}/reply",
		"PATCH /api/v1/admin/reviews/{id}/status",
		"DELETE /api/v1/reviews/{id}",
		"POST /api/v1/reviews",
		"PATCH /api/v1/reviews/{id}",
	}
	got := make(map[string]Mode)
	for _, rule := range tbl.Rules() {
		got[rule.Match] = rule.Mode
	}
	for _, match := range want {
		t.Run(match, func(t *testing.T) {
			if mode, ok := got[match]; !ok {
				t.Errorf("routes.yaml: thiếu rule %q", match)
			} else if mode != ModeGo {
				t.Errorf("routes.yaml: rule %q mode = %s, muốn go", match, mode)
			}
		})
	}
}

// muonModeBatBien kiểm mode của các rule mà mode KHÔNG đổi theo tiến độ cắt
// route: không khớp gì ("") luôn nest (P7). "*" không bị ghim: SP6 lát 4 đổi nó
// sang go. Rule của route đang cắt (shadow → go, hay rollback về nest) KHÔNG bị
// ghim mode: PR cắt route là PR MỘT DÒNG trên routes.yaml (spec §10.4, §11.A) và
// PR rollback cũng vậy — cả hai phải xanh CI mà không sửa test. Phần còn lại do
// máy khác lo: rule shadow/go nào cũng phải có golden
// (cmd/api TestGoldenFixture_MoiRuleShadowGoCoGolden) và có route chi
// (cmd/api router_test luật (a)).
func muonModeBatBien(t *testing.T, method, path string, got Rule) {
	t.Helper()
	switch got.Match {
	case "":
		if got.Mode != ModeNest {
			t.Errorf("routes.yaml: Match(%s %s) = %+v, rule %q phải luôn mode nest", method, path, got, got.Match)
		}
	}
}

// bienTheHoaVeNest là giá trị "rule muốn nhận" cho biến thể hoa/thường của
// một route (vd /API/…, /Products/…/Images): rule shadow/go so literal phân biệt
// hoa thường nên nó rơi xuống "*" (ID-003), tức về Nest cho tới khi "*" sang go;
// rule nest so không phân biệt (P8) nên chính rule route khớp.
const bienTheHoaVeNest = "(biến thể hoa/thường → \"*\")"

// muonRule kiểm Match(method, path) ra rule muon; muon là bienTheHoaVeNest thì
// chấp nhận "*", hoặc ruleRoute khi nó còn mode nest. Sau đó kiểm mode bất biến.
func muonRule(t *testing.T, tbl *Table, method, path, muon, ruleRoute string) {
	t.Helper()
	got := tbl.Match(method, path)
	if muon == bienTheHoaVeNest {
		if got.Match != "*" && (got.Match != ruleRoute || got.Mode != ModeNest) {
			t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn \"*\" hoặc %q (mode nest)", method, path, got, ruleRoute)
		}
		return
	}
	if got.Match != muon {
		t.Errorf("routes.yaml: Match(%s %s) = %+v, muốn rule %q", method, path, got, muon)
	}
	muonModeBatBien(t, method, path, got)
}

// TestRoutesYAML_ShopsID: rule GET /api/v1/shops/{id} trên routes.yaml THẬT
// (spec §11.A) KHÔNG nuốt /shops/me (TestRoutesYAML_RuleMeDungTruocThamSo):
// mọi segment đơn khác "me" vào rule {id}, kể cả "m%65" — Express so trên path
// thô nên Nest cũng coi đó là :id (KS1b mảng shops, C6). Rule {id} so literal phân
// biệt hoa thường khi ở shadow/go: /API/... về "*" (ID-003) — bất biến là về
// Nest (bienTheHoaVeNest). Một dòng theo khoá chính, tất định ⇒ không khai
// spec. Mode của rule {id} KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_ShopsID(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/shops/{id}", "019ea7e7-6e96-719b-8d0f-c4849ec277db"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/shops/" + uuid, rule},
		{"GET", "/api/v1/shops/" + uuid + "/", rule},
		{"HEAD", "/api/v1/shops/" + uuid, rule},
		{"GET", "/api/v1/shops/abc", rule},
		{"GET", "/api/v1/shops/admin", rule},
		{"GET", "/api/v1/shops/m%65", rule},
		{"GET", "/api/v1/shops/me", "GET /api/v1/shops/me"},
		// Segment rỗng không khớp rule cụ thể nào (P7): theo "*".
		{"GET", "/api/v1/shops//", "*"},
		{"GET", "/api/v1/shops/" + uuid + "//", "*"},
		{"GET", "/API/v1/shops/" + uuid, bienTheHoaVeNest},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	if got := tbl.Match("GET", "/api/v1/shops/"+uuid); got.Spec != nil {
		t.Errorf("routes.yaml: Spec của rule shops/{id} = %+v, muốn nil (tất định, không unordered/volatile)", got.Spec)
	}
}

// TestRoutesYAML_ProductImages: rule GET /api/v1/products/{productId}/images
// trên routes.yaml THẬT (spec §11.A) khai unordered by [position, createdAt]
// (spec §11.5): Q2 không tie-break, hai ảnh trùng (position, created_at) có
// thứ tự không xác định. Rule 5 segment không nuốt /products/{idOrSlug} (4
// segment) hay /products/{id}/reviews (segment cuối khác) — KS1b mảng images
// §5. Ở shadow/go rule so literal phân biệt hoa thường: /Products/…/Images về
// "*" (ID-003) — bất biến là về Nest (bienTheHoaVeNest). Mode của rule images
// KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_ProductImages(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/products/{productId}/images", "019ea7e7-736c-753f-a134-600cdf4d7387"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/products/" + uuid + "/images", rule},
		{"GET", "/api/v1/products/" + uuid + "/images/", rule},
		{"HEAD", "/api/v1/products/" + uuid + "/images", rule},
		{"GET", "/api/v1/products/abc/images", rule},
		{"GET", "/api/v1/products/skus/images", rule},
		{"GET", "/api/v1/products/%FF/images", rule},
		// Segment rỗng không khớp rule cụ thể nào (P7): theo "*".
		{"GET", "/api/v1/products//images", "*"},
		{"GET", "/api/v1/products/" + uuid + "/images//", "*"},
		{"GET", "/api/v1/Products/" + uuid + "/Images", bienTheHoaVeNest},
		{"GET", "/api/v1/products/" + uuid, "GET /api/v1/products/{idOrSlug}"},
		{"GET", "/api/v1/products/" + uuid + "/reviews", "GET /api/v1/products/{productId}/reviews"},
		{"GET", "/api/v1/products/" + uuid + "/images/x", "*"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	got := tbl.Match("GET", "/api/v1/products/"+uuid+"/images")
	if got.Spec == nil || !reflect.DeepEqual(got.Spec.Unordered, map[string][]string{"data": {"position", "createdAt"}}) || len(got.Spec.Volatile) != 0 {
		t.Errorf("routes.yaml: Spec của rule images = %+v, muốn Unordered {data: [position createdAt]}, không volatile", got.Spec)
	}
}

// TestRoutesYAML_ProductReviews: rule GET /api/v1/products/{productId}/reviews
// trên routes.yaml THẬT (spec §12.A), đứng cạnh rule images.
//   - Dưới /products/:x/reviews* Nest chỉ có đúng route này
//     (review.controller.ts:114-119 @Controller({ path: 'products' })
//     @Get(':productId/reviews') @Public()); POST/PATCH/DELETE của review nằm
//     dưới /reviews, /seller/reviews, /admin/reviews — khác prefix. Rule 5
//     segment không va images (segment cuối khác), detail (4 segment) hay
//     danh sách /products (3).
//   - Mọi segment đơn vào rule — uuid, "abc", "skus", %FF — vì Nest cũng coi
//     đó là :productId (400 của ParseUUIDPipe, hay của decode, do route trả).
//   - Ở shadow/go rule so literal phân biệt hoa thường: /Reviews về "*" (Nest
//     trả 200, router Go không khớp — ID-003); bất biến là về Nest.
//   - KHÔNG unordered: mọi ORDER BY kết thúc bằng id (S31). KHÔNG volatile:
//     dev không có vote trong phiên, và khai helpfulCount sẽ che lỗi đọc nhầm
//     cột (spec §12.A, S31).
//
// Mode của rule reviews KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_ProductReviews(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/products/{productId}/reviews", "5b1b0000-0000-7000-8000-000000000209"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/products/" + uuid + "/reviews", rule},
		{"GET", "/api/v1/products/" + uuid + "/reviews/", rule},
		{"HEAD", "/api/v1/products/" + uuid + "/reviews", rule},
		{"GET", "/api/v1/products/5B1B0000-0000-7000-8000-000000000209/reviews", rule},
		{"GET", "/api/v1/products/abc/reviews", rule},
		{"GET", "/api/v1/products/skus/reviews", rule},
		{"GET", "/api/v1/products/%FF/reviews", rule},
		// Segment rỗng không khớp rule cụ thể nào (P7): theo "*".
		{"GET", "/api/v1/products//reviews", "*"},
		{"GET", "/api/v1/products/" + uuid + "/reviews//", "*"},
		{"GET", "/api/v1/products/" + uuid + "/Reviews", bienTheHoaVeNest},
		{"GET", "/api/v1/Products/" + uuid + "/reviews", bienTheHoaVeNest},
		{"GET", "/api/v1/products/" + uuid + "/reviews/x", "*"},
		{"POST", "/api/v1/products/" + uuid + "/reviews", "*"},
		{"GET", "/api/v1/reviews/me", "GET /api/v1/reviews/me"},
		{"GET", "/api/v1/products/" + uuid + "/images", "GET /api/v1/products/{productId}/images"},
		{"GET", "/api/v1/products/" + uuid, "GET /api/v1/products/{idOrSlug}"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	if got := tbl.Match("GET", "/api/v1/products/"+uuid+"/reviews"); got.Spec != nil {
		t.Errorf("routes.yaml: Spec của rule reviews = %+v, muốn nil (không unordered, không volatile — S31)", got.Spec)
	}
}

// TestRoutesYAML_CategoriesDescendants: rule descendants trên routes.yaml
// THẬT (spec §11.A, §11.5) khai unordered data theo by [depth] — dãy depth
// phải bằng nhau theo vị trí, chỉ đoạn cùng depth mới so như multiset. Không
// va rule tree (khác số segment) hay breadcrumb (segment cuối khác). "tree"
// vào rule này như Nest coi "tree" là :id. Mode của rule descendants (và của
// tree/breadcrumb) KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_CategoriesDescendants(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/categories/{id}/descendants", "019ea7e7-70d7-77b2-9815-aee09d13ccde"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/categories/" + uuid + "/descendants", rule},
		{"GET", "/api/v1/categories/" + uuid + "/descendants/", rule},
		{"HEAD", "/api/v1/categories/" + uuid + "/descendants", rule},
		{"GET", "/api/v1/categories/tree/descendants", rule},
		{"GET", "/api/v1/categories/abc/descendants", rule},
		{"GET", "/api/v1/categories/%FF/descendants", rule},
		// Segment rỗng không khớp rule cụ thể nào (P7): theo "*".
		{"GET", "/api/v1/categories//descendants", "*"},
		{"GET", "/api/v1/categories/" + uuid + "/descendants//", "*"},
		{"GET", "/api/v1/Categories/" + uuid + "/Descendants", bienTheHoaVeNest},
		{"GET", "/api/v1/categories/" + uuid + "/descendants/x", "*"},
		{"GET", "/api/v1/categories/" + uuid + "/breadcrumb", "GET /api/v1/categories/{id}/breadcrumb"},
		{"GET", "/api/v1/categories/tree", "GET /api/v1/categories/tree"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	got := tbl.Match("GET", "/api/v1/categories/"+uuid+"/descendants")
	if got.Spec == nil || !reflect.DeepEqual(got.Spec.Unordered, map[string][]string{"data": {"depth"}}) || len(got.Spec.Volatile) != 0 {
		t.Errorf("routes.yaml: Spec của rule descendants = %+v, muốn Unordered {data: [depth]}, không volatile", got.Spec)
	}
}

// TestRoutesYAML_ProductsDetail: rule GET /api/v1/products/{idOrSlug} trên
// routes.yaml THẬT (spec §11.B) — rule đầu tiên khai volatile, và KHÔNG khai
// unordered: thứ tự skus là hợp đồng (FE thêm SKU active đầu tiên vào giỏ, S6).
//   - Nest không có route GET tĩnh MỘT segment nào dưới /api/v1/products/:
//     product.controller.ts chỉ có @Get() (0 segment), @Get('skus/search') (2)
//     và @Get(':idOrSlug'); review.controller.ts @Get(':productId/reviews') (2);
//     product-image.controller.ts mount 'products/:productId/images' (2). Nên
//     mọi segment đơn — uuid, slug, "abc", cả "skus" — là :idOrSlug (golden
//     products-detail-skus: 404 "Không tìm thấy sản phẩm"), và KHÔNG cần rule
//     nest đứng trước như /shops/me.
//   - Rule 4 segment không nuốt danh sách /products (3), /products/skus/search,
//     /products/{id}/reviews hay /products/{id}/images (5). PATCH/DELETE
//     /products/{id} của Nest cùng hình dạng nhưng khác method ⇒ rule SP3e.
//   - volatile phải đúng NGUYÊN VĂN danh sách của spec §11.B (KS-R18): thêm một
//     đường là che một lệch thật, bớt một đường là phiên shadow đỏ oan.
//
// Mode của rule detail KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_ProductsDetail(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/products/{idOrSlug}", "019ea7e7-736c-753f-a134-600cdf4d7387"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/products/" + uuid, rule},
		{"GET", "/api/v1/products/" + uuid + "/", rule},
		{"HEAD", "/api/v1/products/" + uuid, rule},
		{"GET", "/api/v1/products/handmade-bronze-pants-600cdf4d7387", rule},
		{"GET", "/api/v1/products/abc", rule},
		{"GET", "/api/v1/products/skus", rule},
		{"GET", "/api/v1/products/%FF", rule},
		{"GET", "/api/v1/products/a%2Fb", rule},
		// Segment rỗng không khớp rule cụ thể nào (P7): theo "*".
		{"GET", "/api/v1/products//", "*"},
		{"GET", "/api/v1/products/" + uuid + "//", "*"},
		{"GET", "/api/v1/Products/" + uuid, bienTheHoaVeNest},
		{"GET", "/api/v1/products", "GET /api/v1/products"},
		{"GET", "/api/v1/products/", "GET /api/v1/products"},
		{"GET", "/api/v1/products/skus/search", "GET /api/v1/products/skus/search"},
		{"GET", "/api/v1/products/" + uuid + "/reviews", "GET /api/v1/products/{productId}/reviews"},
		{"GET", "/api/v1/products/" + uuid + "/images", "GET /api/v1/products/{productId}/images"},
		{"PATCH", "/api/v1/products/" + uuid, "PATCH /api/v1/products/{id}"},
		{"DELETE", "/api/v1/products/" + uuid, "DELETE /api/v1/products/{id}"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	muonVolatile := map[string]bool{
		"data.viewedAt":                            true,
		"data.updatedAt":                           true,
		"data.totalStock":                          true,
		"data.skus[*].soldCount":                   true,
		"data.skus[*].inventory.totalStock":        true,
		"data.skus[*].inventory.reservedStock":     true,
		"data.skus[*].inventory.flashSaleReserved": true,
		"data.skus[*].inventory.flashSaleSold":     true,
		"data.skus[*].inventory.updatedAt":         true,
	}
	got := tbl.Match("GET", "/api/v1/products/"+uuid)
	if got.Spec == nil || len(got.Spec.Unordered) != 0 || !reflect.DeepEqual(got.Spec.Volatile, muonVolatile) {
		t.Errorf("routes.yaml: Spec của rule detail = %+v, muốn không unordered và volatile đúng 9 đường của spec §11.B: %v", got.Spec, muonVolatile)
	}
}

// TestRoutesYAML_ProductsList: rule GET /api/v1/products trên routes.yaml
// THẬT (spec §12.B), đứng sau rule detail, trước "*".
//   - Nest: @Controller('products') @Get() (product.controller.ts:38,57), không
//     @Public ⇒ JwtAuthGuard toàn cục. Rule 3 segment không va detail (4
//     segment), reviews, images hay skus/search (5); POST /products (tạo sản
//     phẩm) cùng hình dạng nhưng khác method ⇒ rule SP3e.
//   - "/" cuối vào rule (Express strict:false; Go RoutePath); "//" có segment
//     rỗng nên không khớp rule nào (Nest 404). Query không tham gia khớp rule.
//   - Ở shadow/go rule so literal phân biệt hoa thường: /PRODUCTS về "*" (Nest
//     khớp route, router Go không — ID-003); bất biến là về Nest.
//   - KHÔNG unordered: bốn ORDER BY kết thúc bằng id (S31). volatile đúng 3
//     đường của spec §12.B: consumer của Nest cập nhật product_view bất đồng
//     bộ. minPrice, avgRating, reviewCount là khoá sort — đổi giữa hai lượt
//     đọc là đổi thứ tự, volatile không che được nên không khai.
//
// Mode của rule listing KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_ProductsList(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule, uuid = "GET /api/v1/products", "019ea7e7-736c-753f-a134-600cdf4d7387"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/products", rule},
		{"GET", "/api/v1/products/", rule},
		{"HEAD", "/api/v1/products", rule},
		{"HEAD", "/api/v1/products/", rule},
		// Segment rỗng không khớp rule cụ thể nào (P7): theo "*".
		{"GET", "/api/v1/products//", "*"},
		{"GET", "/api/v1/PRODUCTS", bienTheHoaVeNest},
		{"GET", "/api/v1/Products/", bienTheHoaVeNest},
		{"POST", "/api/v1/products", "POST /api/v1/products"},
		{"GET", "/api/v1/product", "*"},
		{"GET", "/api/v1/products/" + uuid, "GET /api/v1/products/{idOrSlug}"},
		{"GET", "/api/v1/products/skus", "GET /api/v1/products/{idOrSlug}"},
		{"GET", "/api/v1/products/skus/search", "GET /api/v1/products/skus/search"},
		{"GET", "/api/v1/products/" + uuid + "/reviews", "GET /api/v1/products/{productId}/reviews"},
		{"GET", "/api/v1/products/" + uuid + "/images", "GET /api/v1/products/{productId}/images"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	muonVolatile := map[string]bool{
		"data.items[*].viewedAt":   true,
		"data.items[*].updatedAt":  true,
		"data.items[*].totalStock": true,
	}
	got := tbl.Match("GET", "/api/v1/products")
	if got.Spec == nil || len(got.Spec.Unordered) != 0 || !reflect.DeepEqual(got.Spec.Volatile, muonVolatile) {
		t.Errorf("routes.yaml: Spec của rule listing = %+v, muốn không unordered và volatile đúng 3 đường của spec §12.B: %v", got.Spec, muonVolatile)
	}
}

// TestRoutesYAML_SearchSuggest: rule GET /api/v1/search/suggest trên
// routes.yaml THẬT (spec §13.A "Proxy"), đứng sau rule listing, trước "*".
//   - Nest: @Controller('search') @Public() cấp lớp, @Get('suggest')
//     (search.controller.ts:38-39, :57-62). Rule 4 segment không va
//     GET /api/v1/search (3 segment, lát 1d.2) hay popular (segment cuối khác).
//   - "/" cuối vào rule; segment rỗng ("//") không khớp rule nào (Nest 404);
//     segment thứ năm (/suggest/x, /suggest/%FF) về "*". Query không tham gia
//     khớp rule.
//   - Ở shadow/go rule so literal phân biệt hoa thường: /Search/Suggest về
//     "*" (ID-003); bất biến là về Nest.
//   - KHÔNG volatile, KHÔNG unordered: top-5 tất định trên dev (1 shard, 0
//     replica); lệch TẬP thì unordered cũng không cứu (KS1d Hd D3, D4, C8).
//
// Mode của rule suggest KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_SearchSuggest(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule = "GET /api/v1/search/suggest"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/search/suggest", rule},
		{"GET", "/api/v1/search/suggest/", rule},
		{"HEAD", "/api/v1/search/suggest", rule},
		{"HEAD", "/api/v1/search/suggest/", rule},
		// Segment rỗng không khớp rule cụ thể nào (P7): theo "*".
		{"GET", "/api/v1/search/suggest//", "*"},
		{"GET", "/api/v1/search//suggest", "*"},
		{"GET", "/api/v1/search/Suggest", bienTheHoaVeNest},
		{"GET", "/api/v1/Search/Suggest/", bienTheHoaVeNest},
		{"POST", "/api/v1/search/suggest", "*"},
		{"GET", "/api/v1/search/suggest/x", "*"},
		{"GET", "/api/v1/search/suggest/%FF", "*"},
		{"GET", "/api/v1/search/suggestx", "*"},
		{"GET", "/api/v1/search", "GET /api/v1/search"},
		{"GET", "/api/v1/search/", "GET /api/v1/search"},
		{"GET", "/api/v1/search/popular", "GET /api/v1/search/popular"},
		{"GET", "/api/v1/products", "GET /api/v1/products"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	if got := tbl.Match("GET", "/api/v1/search/suggest"); got.Spec != nil {
		t.Errorf("routes.yaml: Spec của rule suggest = %+v, muốn nil (không volatile, không unordered — spec §13.A)", got.Spec)
	}
}

// TestRoutesYAML_SearchPopular: rule GET /api/v1/search/popular trên
// routes.yaml THẬT (spec §13.A2 "Proxy", S50), ngay sau rule suggest.
//   - Nest: @Get('popular') dưới cùng @Controller('search') @Public()
//     (search.controller.ts:64-69). 4 segment, segment cuối khác suggest.
//   - "/" cuối vào rule; "popular//", "search//popular" không khớp rule nào
//     (Nest 404); "popular%00", "/popular/%FF", "/%FF/popular" về "*".
//   - /search/Popular về Nest (ID-003).
//   - unordered đúng khối của spec: data.items theo [searchCount] — item không
//     có id, ORDER BY COUNT(*) DESC không tie-break (NB-018). Không volatile.
//
// Mode của rule popular KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_SearchPopular(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule = "GET /api/v1/search/popular"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/search/popular", rule},
		{"GET", "/api/v1/search/popular/", rule},
		{"HEAD", "/api/v1/search/popular", rule},
		{"HEAD", "/api/v1/search/popular/", rule},
		{"GET", "/api/v1/search/popular//", "*"},
		{"GET", "/api/v1/search//popular", "*"},
		{"GET", "/api/v1/search/Popular", bienTheHoaVeNest},
		{"GET", "/api/v1/SEARCH/POPULAR", bienTheHoaVeNest},
		{"GET", "/api/v1/search/popular%00", "*"},
		{"GET", "/api/v1/search/popular/%FF", "*"},
		{"GET", "/api/v1/search/%FF/popular", "*"},
		{"POST", "/api/v1/search/popular", "*"},
		{"GET", "/api/v1/search/suggest", "GET /api/v1/search/suggest"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	muon := &CompareSpec{Unordered: map[string][]string{"data.items": {"searchCount"}}}
	if got := tbl.Match("GET", "/api/v1/search/popular"); !reflect.DeepEqual(got.Spec, muon) {
		t.Errorf("routes.yaml: Spec của rule popular = %+v, muốn %+v (unordered data.items theo [searchCount], không volatile — S50)", got.Spec, muon)
	}
}

// TestRoutesYAML_Search: rule GET /api/v1/search trên routes.yaml THẬT (spec
// §13.B "Differ và proxy", S36), sau rule popular, trước "*".
//   - Nest: @Get() dưới @Controller('search') @Public() cấp lớp
//     (search.controller.ts:38-39, :47-48). Rule 3 segment không va suggest,
//     popular (4 segment) hay route nào khác; segment thứ tư (/search/x,
//     /search/%FF) về "*" (Nest 404 hay 400 decode).
//   - "/" cuối vào rule; "search//", "v1//search" không khớp rule nào (Nest
//     404). Query không tham gia khớp rule.
//   - Ở shadow/go rule so literal phân biệt hoa thường: /Search, /API/v1/search
//     về "*" (ID-003); bất biến là về Nest.
//   - KHÔNG volatile: response không có trường thời gian. KHÔNG unordered: mọi
//     sort kết thúc bằng productId asc nên thứ tự toàn phần; hai bên cùng nhánh
//     (ES hay FTS) thì tất định (KS1d Sr §11).
//
// Mode của rule search KHÔNG bị ghim (muonModeBatBien).
func TestRoutesYAML_Search(t *testing.T) {
	tbl, err := LoadRoutes(filepath.Join("..", "..", "routes.yaml"))
	if err != nil {
		t.Fatalf("nạp routes.yaml: %v", err)
	}
	const rule = "GET /api/v1/search"
	for _, c := range []struct{ method, path, rule string }{
		{"GET", "/api/v1/search", rule},
		{"GET", "/api/v1/search/", rule},
		{"HEAD", "/api/v1/search", rule},
		{"HEAD", "/api/v1/search/", rule},
		{"GET", "/api/v1/search//", "*"},
		{"GET", "/api/v1//search", "*"},
		{"GET", "/api/v1/Search", bienTheHoaVeNest},
		{"GET", "/API/v1/search/", bienTheHoaVeNest},
		{"POST", "/api/v1/search", "*"},
		{"GET", "/api/v1/search/x", "*"},
		{"GET", "/api/v1/search/%FF", "*"},
		{"GET", "/api/v1/searchx", "*"},
		{"GET", "/api/v1/search%00", "*"},
		{"GET", "/api/v1/search/suggest", "GET /api/v1/search/suggest"},
		{"GET", "/api/v1/search/popular", "GET /api/v1/search/popular"},
		{"GET", "/api/v1/products", "GET /api/v1/products"},
	} {
		muonRule(t, tbl, c.method, c.path, c.rule, rule)
	}

	if got := tbl.Match("GET", "/api/v1/search"); got.Spec != nil {
		t.Errorf("routes.yaml: Spec của rule search = %+v, muốn nil (không volatile, không unordered — spec §13.B, S36)", got.Spec)
	}
}
