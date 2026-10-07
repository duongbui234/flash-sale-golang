package golden

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// requests.yaml đọc ở chế độ strict: gõ sai tên trường (vd `fixtures:` thay
// vì `fixture:`) phải là lỗi. Đọc lỏng thì trường sai bị bỏ qua im lặng — mục
// đó thành "không kèm fixture", và mọi test dựa vào trường ấy xanh rỗng.
func TestDocYeuCauChup_TruongLaBaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name string
		yaml string
		ten  string // tên trường lạ phải có trong lỗi
	}{
		{
			name: "fixtures thay vì fixture",
			yaml: `
- id: categories-tree
  method: GET
  path: /api/v1/categories/tree
  fixtures: [catalog.categories]
`,
			ten: "fixtures",
		},
		{
			name: "etag_from thay vì etagFrom",
			yaml: `
- id: categories-tree-if-none-match
  method: GET
  path: /api/v1/categories/tree
  etag_from: categories-tree
`,
			ten: "etag_from",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := docYeuCauChup([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("không báo lỗi với trường lạ %q; đọc được %+v", tc.ten, reqs)
			}
			if !strings.Contains(err.Error(), tc.ten) {
				t.Errorf("lỗi không nêu trường lạ %q: %v", tc.ten, err)
			}
		})
	}
}

func TestDocYeuCauChup_DocDuTruong(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/a?x=1
  body: '{"k":1}'
  headers:
    Authorization: 'Bearer rac'
  special: login-logout-reuse
  note: ghi chú
  fixture: [catalog.categories, catalog.products]
  etagFrom: b
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 1 {
		t.Fatalf("đọc được %d mục, muốn 1", len(reqs))
	}
	r := reqs[0]
	if r.ID != "a" || r.Method != "GET" || r.Path != "/api/v1/a?x=1" || r.Body != `{"k":1}` ||
		r.Headers["Authorization"] != "Bearer rac" || r.Special != "login-logout-reuse" ||
		r.Note != "ghi chú" || r.EtagFrom != "b" ||
		!slices.Equal(r.Fixture, []string{"catalog.categories", "catalog.products"}) {
		t.Errorf("đọc sai: %+v", r)
	}
}

// Phần tử `fixture` dạng WHERE (spec SP1 §11.6) được đọc nguyên văn, và dạng
// nguyên bảng vẫn dùng được trong cùng danh sách.
func TestDocYeuCauChup_FixtureWhereHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000204/images
  fixture:
    - catalog.categories
    - "catalog.products WHERE id = '5b1b0000-0000-7000-8000-000000000204'"
    - "catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products WHERE deleted = 0 LIMIT 1)"
`))
	if err != nil {
		t.Fatal(err)
	}
	muon := []string{
		"catalog.categories",
		"catalog.products WHERE id = '5b1b0000-0000-7000-8000-000000000204'",
		"catalog.product_images WHERE product_id IN (SELECT id FROM catalog.products WHERE deleted = 0 LIMIT 1)",
	}
	if !slices.Equal(reqs[0].Fixture, muon) {
		t.Errorf("fixture = %q, muốn %q", reqs[0].Fixture, muon)
	}
}

// Phần tử `fixture` sai dạng là lỗi ngay ở `make test`, theo cùng luật với
// scripts/dump-fixture.sh — không đợi tới lượt chụp golden mới biết.
func TestDocYeuCauChup_FixtureSaiDangBaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fixture string // dòng YAML sau "fixture: "
		loi     string // chuỗi con phải có trong lỗi
	}{
		{"thiếu schema", `["categories"]`, "sai dạng"},
		{"chữ hoa trong tên bảng", `["catalog.Shops"]`, "sai dạng"},
		{"where viết thường", `["catalog.shops where id = 1"]`, "sai dạng"},
		{"hai dấu cách trước WHERE", `["catalog.shops  WHERE id = 1"]`, "sai dạng"},
		{"xuống dòng trong điều kiện", `["catalog.shops WHERE id = 1\nOR true"]`, "sai dạng"},
		{"điều kiện rỗng", `["catalog.shops WHERE   "]`, "điều kiện WHERE rỗng"},
		{"có dấu chấm phẩy", `["catalog.shops WHERE id = 1; DELETE FROM catalog.shops"]`, "không được chứa ';'"},
		{"bảng khai hai lần", `["catalog.shops", "catalog.shops WHERE id = 1"]`, "khai hơn một lần"},
		{"ORDER BY không có WHERE", `["catalog.shops ORDER BY id"]`, "sai dạng"},
		{"ORDER BY có DESC", `["catalog.shops WHERE true ORDER BY id DESC"]`, "ORDER BY sai dạng"},
		{"ORDER BY chữ hoa trong định danh", `["catalog.shops WHERE true ORDER BY Id"]`, "ORDER BY sai dạng"},
		{"ORDER BY thiếu dấu cách sau phẩy", `["catalog.shops WHERE true ORDER BY status,ctid"]`, "ORDER BY sai dạng"},
		{"ORDER BY hai dấu cách", `["catalog.shops WHERE true ORDER BY  id"]`, "ORDER BY sai dạng"},
		{"ORDER BY rỗng", `["catalog.shops WHERE true ORDER BY "]`, "ORDER BY sai dạng"},
		{"order by viết thường", `["catalog.shops WHERE true order by id"]`, "ORDER BY sai dạng"},
		{"ORDER BY ngay sau WHERE", `["catalog.shops WHERE ORDER BY id"]`, "ORDER BY sai dạng"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "- id: muc-thu\n  method: GET\n  path: /api/v1/x\n  fixture: " + tc.fixture + "\n"
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), "muc-thu") {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
}

// Dạng thứ ba của phần tử `fixture` (spec SP1 §11.6, mở rộng ở lát 1b.2):
// "<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]". ORDER
// BY nằm TRONG điều kiện (subquery, kết thúc bằng ")") không bị coi là phần sắp.
func TestDocYeuCauChup_FixtureOrderByHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/products/5b1b0000-0000-7000-8000-000000000205
  fixture:
    - "catalog.product_skus WHERE product_id = '5b1b0000-0000-7000-8000-000000000205' ORDER BY status, ctid"
    - "catalog.inventories WHERE sku_id IN (SELECT id FROM catalog.product_skus ORDER BY id LIMIT 3)"
    - "catalog.products WHERE id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1) ORDER BY _ctid_1"
`))
	if err != nil {
		t.Fatal(err)
	}
	muon := []string{
		"catalog.product_skus WHERE product_id = '5b1b0000-0000-7000-8000-000000000205' ORDER BY status, ctid",
		"catalog.inventories WHERE sku_id IN (SELECT id FROM catalog.product_skus ORDER BY id LIMIT 3)",
		"catalog.products WHERE id IN (SELECT id FROM catalog.products ORDER BY id LIMIT 1) ORDER BY _ctid_1",
	}
	if !slices.Equal(reqs[0].Fixture, muon) {
		t.Errorf("fixture = %q, muốn %q", reqs[0].Fixture, muon)
	}
}

// tachFixture là chỗ DUY NHẤT tách một phần tử fixture thành bảng, điều kiện và
// danh sách sắp — cùng hai biểu thức với scripts/dump-fixture.sh.
func TestTachFixture(t *testing.T) {
	for _, tc := range []struct {
		muc, bang, dk string
		sap           []string
	}{
		{"catalog.shops", "catalog.shops", "", nil},
		{"catalog.shops WHERE id = 1", "catalog.shops", "id = 1", nil},
		{"catalog.product_skus WHERE product_id = 'x' ORDER BY status, ctid", "catalog.product_skus", "product_id = 'x'", []string{"status", "ctid"}},
		{"catalog.a WHERE id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3)", "catalog.a", "id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3)", nil},
		{"catalog.a WHERE id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3) ORDER BY ctid", "catalog.a", "id IN (SELECT id FROM catalog.a ORDER BY id LIMIT 3)", []string{"ctid"}},
	} {
		bang, dk, sap, err := tachFixture(tc.muc)
		if err != nil {
			t.Errorf("%q: %v", tc.muc, err)
			continue
		}
		if bang != tc.bang || dk != tc.dk || !slices.Equal(sap, tc.sap) {
			t.Errorf("%q: tách ra (%q, %q, %q), muốn (%q, %q, %q)", tc.muc, bang, dk, sap, tc.bang, tc.dk, tc.sap)
		}
	}
}

// Trường `auth` (spec SP1 §11.6): mục cần access token. requests.yaml chỉ ghi
// KIỂU; token thật gắn lúc gửi (capture) hoặc tự ký (replay).
func TestDocYeuCauChup_AuthHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: a
  method: GET
  path: /api/v1/products/x
  auth: golden
- id: b
  method: GET
  path: /api/v1/products/x
  auth: golden-thua
  headers:
    X-Thu: '1'
- id: c
  method: GET
  path: /api/v1/products/x
`))
	if err != nil {
		t.Fatal(err)
	}
	if reqs[0].Auth != AuthGolden || reqs[1].Auth != AuthGoldenThua || reqs[2].Auth != "" {
		t.Fatalf("auth đọc sai: %q %q %q", reqs[0].Auth, reqs[1].Auth, reqs[2].Auth)
	}
	for _, tc := range []struct {
		r    Request
		muon string
	}{
		{reqs[0], "Bearer tok.en"},
		{reqs[1], "Bearer tok.en thua"},
	} {
		got, err := tc.r.Authorization("tok.en")
		if err != nil || got != tc.muon {
			t.Errorf("mục %q: Authorization = %q, %v; muốn %q", tc.r.ID, got, err, tc.muon)
		}
	}
	if got, err := reqs[2].Authorization("tok.en"); err == nil {
		t.Errorf("mục không có auth mà Authorization trả %q, muốn lỗi", got)
	}
}

// Luật của `auth` và chốt chống rò token, trên requests.yaml: sai là `make
// test` đỏ, không đợi tới lượt chụp.
func TestDocYeuCauChup_AuthSaiBaoLoi(t *testing.T) {
	for _, tc := range []struct {
		name string
		muc  string // các dòng YAML sau id/method/path
		loi  string
	}{
		{"giá trị lạ", "  auth: access\n", `auth "access" không hợp lệ`},
		{"chữ hoa", "  auth: Golden\n", `auth "Golden" không hợp lệ`},
		{"kèm special", "  auth: golden\n  special: login-logout-reuse\n", "không được kèm special"},
		{"kèm header Authorization", "  auth: golden\n  headers:\n    Authorization: 'Bearer rac'\n", "không được tự khai header Authorization"},
		{"kèm header authorization chữ thường", "  auth: golden-thua\n  headers:\n    authorization: 'x'\n", "không được tự khai header Authorization"},
		{"token thật trong headers", "  headers:\n    Authorization: 'Bearer eyJ-dang-token-that'\n", "token thật"},
		{"token thật, tên header chữ thường", "  headers:\n    authorization: 'Bearer eyJ-dang-token-that'\n", "token thật"},
		{"Cookie có eyJ", "  headers:\n    Cookie: 'refreshToken=eyJ-dang-token'\n", "header Cookie có dạng token thật"},
		{"cookie chữ thường có eyJ", "  headers:\n    cookie: 'a=1; refreshToken=xeyJ'\n", "header Cookie có dạng token thật"},
		{"Cookie XSRF 64 hex", "  headers:\n    Cookie: 'XSRF-TOKEN=" + strings.Repeat("0a", 32) + "'\n", "dãy 64 hex thường"},
		{"X-XSRF-TOKEN 64 hex", "  headers:\n    x-xsrf-token: '" + strings.Repeat("f", 64) + "'\n", "dãy 64 hex thường"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "- id: muc-thu\n  method: GET\n  path: /api/v1/x\n" + tc.muc
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), "muc-thu") {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
	// Token rác cố ý (401) vẫn hợp lệ: không bắt đầu bằng "Bearer eyJ".
	if _, err := docYeuCauChup([]byte("- id: a\n  method: GET\n  path: /x\n  headers:\n    Authorization: 'Bearer rac'\n")); err != nil {
		t.Errorf("Bearer rac bị từ chối: %v", err)
	}
	// Vẫn hợp lệ: cookie giả; 63 hex; 65 hex (64 hex dính thêm hex); 64 hex HOA; chuỗi
	// giả 64 ký tự kiểu cặp CSRF của requests.yaml ("gia-" + 60 số 0).
	for _, v := range []string{
		"refreshToken=abc.def.ghi", "XSRF-TOKEN=" + strings.Repeat("a", 63), "XSRF-TOKEN=" + strings.Repeat("a", 65),
		"XSRF-TOKEN=" + strings.Repeat("A", 64), "XSRF-TOKEN=gia-" + strings.Repeat("0", 60),
	} {
		raw := "- id: a\n  method: POST\n  path: /x\n  headers:\n    Cookie: '" + v + "'\n    X-XSRF-TOKEN: '" + v + "'\n"
		if _, err := docYeuCauChup([]byte(raw)); err != nil {
			t.Errorf("Cookie %q bị từ chối: %v", v, err)
		}
	}
}

// Chốt chống rò token, chạy ở -short trên MỌI file đã commit của test/golden:
// request ghi trong golden phải qua cùng luật với requests.yaml (kiemAuth), và
// không file nào chứa chuỗi dạng JWT ở bất kỳ đâu.
//
// M0 + T3(f): quét THÔ chạy cả trên requests.yaml và fixtures/*.sql, không
// chỉ responses/*.json. kiemAuth chỉ nhìn headers.Authorization với regex neo
// `^Bearer eyJ`, nên "Bearer␠␠eyJ…", "bearer eyJ…", Cookie, body, note hay
// comment YAML đều lọt; rò chỉ bị bắt SAU khi mục đó được chụp (write_record
// chép nguyên mục vào `request` của golden). Fixture là dump bảng catalog nên
// hôm nay chưa chứa token, nhưng sẽ có fixture của iam/sessions ở SP sau.
func TestGolden_KhongGoldenNaoRoToken(t *testing.T) {
	ids, err := IDs()
	if err != nil {
		t.Fatal(err)
	}
	duong := []string{RequestsPath()}
	for _, id := range ids {
		rec, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := kiemAuth(rec.Request); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
		duong = append(duong, filepath.Join(ResponsesDir(), id+".json"))
	}
	fx, err := os.ReadDir(FixturesDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	for _, f := range fx {
		duong = append(duong, filepath.Join(FixturesDir(), f.Name()))
	}
	if len(duong) < 2 {
		t.Fatalf("chỉ quét %d file — danh sách file phải gồm requests.yaml, mọi golden và mọi fixture", len(duong))
	}
	for _, d := range duong {
		raw, err := os.ReadFile(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := kiemRoToken(raw); err != nil {
			t.Errorf("%s: %v", filepath.Base(d), err)
		}
	}
}

// Ca đỏ tổng hợp của M0: ba dạng rò mà kiemAuth (regex neo trên riêng
// Authorization) KHÔNG thấy, còn quét thô thì thấy. Dựng JWT lúc chạy để
// không có chuỗi dạng token nào nằm nguyên trong repo.
func TestKiemRoToken_BatDuocChoMaKiemAuthKhongThay(t *testing.T) {
	jwt := "eyJ" + strings.Repeat("h", 33) + ".eyJ" + strings.Repeat("p", 40) + "." + strings.Repeat("s", 43)
	for _, tc := range []struct{ ten, raw string }{
		{"requests.yaml: Authorization hai dấu cách",
			"- id: muc-thu\n  method: GET\n  path: /x\n  headers:\n    Authorization: 'Bearer  " + jwt + "'\n"},
		{"requests.yaml: Authorization scheme chữ thường",
			"- id: muc-thu\n  method: GET\n  path: /x\n  headers:\n    Authorization: 'bearer " + jwt + "'\n"},
		{"requests.yaml: Cookie refreshToken",
			"- id: muc-thu\n  method: GET\n  path: /x\n  headers:\n    Cookie: 'refreshToken=" + jwt + "'\n"},
		{"fixtures/*.sql: token trong literal",
			"INSERT INTO iam.sessions (id, token) VALUES ('1', '" + jwt + "');\n"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			if err := kiemRoToken([]byte(tc.raw)); err == nil {
				t.Error("kiemRoToken không thấy chuỗi dạng JWT")
			}
			// Chứng minh vì sao cần quét thô: luật cũ (kiemAuth trên mục đã
			// parse) để lọt đúng các ca này.
			if reqs, err := docYeuCauChup([]byte(tc.raw)); err == nil && len(reqs) == 1 {
				if err := kiemAuth(reqs[0]); err != nil {
					t.Skipf("kiemAuth đã bắt được ca này (%v) — không còn là khoảng trống", err)
				}
			}
		})
	}
}

// kiemRoToken phải bắt được JWT nằm ở bất kỳ đâu trong file, và không bắt nhầm
// các chuỗi golden hiện có.
func TestKiemRoToken(t *testing.T) {
	// Dựng lúc chạy: không để một chuỗi dạng JWT nằm nguyên trong repo.
	jwt := "eyJ" + strings.Repeat("h", 33) + ".eyJ" + strings.Repeat("p", 40) + "." + strings.Repeat("s", 43)
	for _, tc := range []struct {
		name string
		raw  string
		ro   bool
	}{
		{"JWT trong header request", `{"request":{"headers":{"Authorization":"Bearer ` + jwt + `"}}}`, true},
		{"JWT trong thân response", `{"body":{"data":{"accessToken":"` + jwt + `"}}}`, true},
		{"JWT trong cookie", `{"headers":{"set-cookie":"refreshToken=` + jwt + `; Path=/"}}`, true},
		{"Bearer rác", `{"request":{"headers":{"Authorization":"Bearer this-is-not-a-valid-jwt"}}}`, false},
		{"chữ eyJ lẻ", `{"body":{"msg":"eyJ không phải token"}}`, false},
	} {
		if err := kiemRoToken([]byte(tc.raw)); (err != nil) != tc.ro {
			t.Errorf("%s: kiemRoToken = %v, muốn rò=%v", tc.name, err, tc.ro)
		}
	}
}

// File rỗng không phải "không có mục nào để chụp" hợp lệ: capture-golden.sh
// không có gì để chụp và test đồng bộ requests.yaml ↔ golden mất căn cứ.
func TestDocYeuCauChup_RongBaoLoi(t *testing.T) {
	for _, raw := range []string{"", "# chỉ có comment\n", "[]\n"} {
		if reqs, err := docYeuCauChup([]byte(raw)); err == nil {
			t.Errorf("%q: không báo lỗi; đọc được %+v", raw, reqs)
		}
	}
}

// M11: comment của cả hai file khẳng định ba biểu thức tách một phần tử
// `fixture` là "CÙNG biểu thức" ở bash và Go. Không test nào so văn bản chúng:
// parity chỉ dựa vào hai bảng ca chép tay (TestTachFixture ở đây và bảng dạng
// sai của test/integration/dump_fixture_test.go), nên một lần sửa regex ở một
// file là hai bên lệch nhau mà mọi cổng vẫn xanh.
//
// Test này so ĐÚNG VĂN BẢN, và kiểm luôn `export LC_ALL=C` của script: dưới
// locale UTF-8, `[[ =~ ]]` của bash dùng regcomp của glibc nên dải `[a-z]` đi
// theo collation (chữ có dấu lọt vào), còn RE2 của Go so theo byte. Cùng văn
// bản chỉ có nghĩa "cùng luật" khi script chạy ở locale C.
func TestRegexFixture_KhopVoiDumpFixtureSh(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("không xác định được vị trí package")
	}
	sh := filepath.Join(filepath.Dir(file), "..", "..", "scripts", "dump-fixture.sh")
	raw, err := os.ReadFile(sh)
	if err != nil {
		t.Fatalf("đọc %s: %v", sh, err)
	}
	src := string(raw)

	if !regexp.MustCompile(`(?m)^export LC_ALL=C$`).MatchString(src) {
		t.Errorf("%s thiếu dòng `export LC_ALL=C`: dải [a-z] của bash sẽ theo locale, "+
			"không còn cùng luật với RE2 của Go", sh)
	}
	for _, tc := range []struct {
		ten string         // tên biến trong script
		re  *regexp.Regexp // biểu thức tương ứng ở đây
	}{
		{"MAU", mauFixture},
		{"MAU_SAP", mauSapFixture},
		{"MAU_SAP_SAI", mauSapSaiFixture},
	} {
		m := regexp.MustCompile(`(?m)^` + tc.ten + `='(.*)'$`).FindStringSubmatch(src)
		if m == nil {
			t.Errorf("%s không có dòng %s='…'", sh, tc.ten)
			continue
		}
		if m[1] != tc.re.String() {
			t.Errorf("biểu thức %s lệch nhau:\n  %s: %s\n  golden.go: %s", tc.ten, sh, m[1], tc.re)
		}
	}
}

// kiemPath (cùng luật với kiem_muc của scripts/capture-golden.sh): path mở
// đầu bằng "/" — absolute-form ("http://…/api/v1/auth/login") thì Express vẫn
// khớp route mà luật theo path của golden không thấy; mục method ghi (khác
// GET/HEAD) không có "#" (parseurl của Express cắt ở "#"). GET có "#" vẫn nhận
// (products-reviews-thang).
func TestDocYeuCauChup_Path(t *testing.T) {
	for _, tc := range []struct {
		ten, method, path string
		hopLe             bool
	}{
		{"absolute-form", "POST", "http://localhost:8100/api/v1/auth/login", false},
		{"không mở đầu bằng /", "POST", "api/v1/auth/register", false},
		{"rỗng", "GET", "", false},
		{"GET absolute-form", "GET", "http://x/api/v1/categories/tree", false},
		{"POST có #", "POST", "/api/v1/x#y", false},
		{"PATCH có #", "PATCH", "/api/v1/x?a#b", false},
		{"GET có #", "GET", "/api/v1/products/x/reviews?limit=5#&x=1", true},
		{"HEAD có #", "HEAD", "/api/v1/x#y", true},
		{"POST thường", "POST", "/api/v1/x?x=1", true},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			_, err := docYeuCauChup([]byte("- id: a\n  method: " + tc.method + "\n  path: '" + tc.path + "'\n"))
			if tc.hopLe && err != nil {
				t.Fatalf("path %q bị từ chối: %v", tc.path, err)
			}
			if !tc.hopLe && (err == nil || !strings.Contains(err.Error(), "path")) {
				t.Fatalf("docYeuCauChup(%s %q) = %v, muốn lỗi nêu path", tc.method, tc.path, err)
			}
		})
	}
}
