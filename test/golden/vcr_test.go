package golden

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Trường `es`, `redis`, `probe` (spec SP1 §13.2) đọc strict như mọi trường.
func TestDocYeuCauChup_TruongSearchHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: suggest-bronze
  method: GET
  path: /api/v1/search/suggest?q=bronze
  es: vcr
  redis:
    search:popular:v1:top20: '[]'
- id: suggest-es-chet
  method: GET
  path: /api/v1/search/suggest?q=ab
  es: chet
  probe: search-offline
- id: popular-co-du-lieu
  method: GET
  path: /api/v1/search/popular
  probe: search-offline
  redis:
    search:popular:v1:top20: '[{"query":"Soft Bronze","searchCount":5}]'
  fixture: ["search.search_log WHERE result_count > 0"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if r := reqs[0]; r.ES != ESVCR || r.Probe != "" || !maps.Equal(r.Redis, map[string]string{"search:popular:v1:top20": "[]"}) {
		t.Errorf("mục 0 đọc sai: %+v", r)
	}
	if r := reqs[1]; r.ES != ESChet || r.Probe != ProbeSearchOffline || r.Redis != nil {
		t.Errorf("mục 1 đọc sai: %+v", r)
	}
	if r := reqs[2]; r.ES != "" || r.Probe != ProbeSearchOffline || r.Redis["search:popular:v1:top20"] != `[{"query":"Soft Bronze","searchCount":5}]` {
		t.Errorf("mục 2 đọc sai: %+v", r)
	}
	for _, ten := range []string{"es_mode", "Redis", "probes"} {
		raw := "- id: muc-thu\n  method: GET\n  path: /api/v1/search/suggest?q=ab\n  " + ten + ": vcr\n"
		if _, err := docYeuCauChup([]byte(raw)); err == nil || !strings.Contains(err.Error(), ten) {
			t.Errorf("trường gõ sai %q: err = %v, muốn lỗi nêu tên trường", ten, err)
		}
	}
}

// Luật của `es`/`redis`/`probe` trên requests.yaml: sai là `make test` đỏ,
// không đợi tới lượt chụp. Cùng luật với kiem_muc của scripts/capture-golden.sh.
func TestDocYeuCauChup_TruongSearchSaiLuat(t *testing.T) {
	for _, tc := range []struct {
		name string
		muc  string // các dòng YAML sau id/method/path
		loi  string
	}{
		{"es lạ", "  es: that\n", `es "that" không hợp lệ`},
		{"es chữ hoa", "  es: VCR\n", `es "VCR" không hợp lệ`},
		{"probe lạ", "  probe: health-down\n", `probe "health-down" không hợp lệ`},
		{"es chet không có probe", "  es: chet\n", `es "chet" chỉ đi cùng probe`},
		{"es kèm special", "  es: vcr\n  special: login-logout-reuse\n", `es "vcr": không được kèm special`},
		{"probe kèm special", "  probe: search-offline\n  special: login-logout-reuse\n", "không được kèm special"},
		{"probe kèm auth", "  probe: search-offline\n  auth: golden\n", "không được kèm auth"},
		{"probe kèm etagFrom", "  probe: search-offline\n  etagFrom: nguon\n", "không được kèm etagFrom"},
		{"redis rỗng", "  redis: {}\n", "redis rỗng"},
		{"redis key lạ", "  redis:\n    search:v2:suggest:result:ab: 'x'\n", `key "search:v2:suggest:result:ab" không được khai`},
		{"redis hai key, một lạ", "  redis:\n    search:popular:v1:top20: '[]'\n    tb:suggest:1.2.3.4: 'x'\n", `key "tb:suggest:1.2.3.4" không được khai`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "- id: muc-thu\n  method: GET\n  path: /api/v1/search/suggest?q=ab\n" + tc.muc
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), `"muc-thu"`) {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
	// probe kèm cursorFrom: luật cursorFrom (mục nguồn đứng trước) qua, luật
	// probe vẫn chặn.
	raw := "- id: nguon\n  method: GET\n  path: /api/v1/search?q=ab\n" +
		"- id: muc-thu\n  method: GET\n  path: /api/v1/search?q=ab&cursor={cursor}\n  cursorFrom: nguon\n  probe: search-offline\n"
	if _, err := docYeuCauChup([]byte(raw)); err == nil || !strings.Contains(err.Error(), "không được kèm cursorFrom") {
		t.Errorf("probe kèm cursorFrom: err = %v, muốn lỗi", err)
	}
}

func TestLaGoldenSearch_VaReplayOCmdAPI(t *testing.T) {
	v1 := map[string]string{"search:popular:v1:top20": "[]"}
	for _, tc := range []struct {
		ten            string
		r              Request
		search, cmdAPI bool
	}{
		{"suggest 400 (không es, không fixture)", Request{Path: "/api/v1/search/suggest?q=a"}, true, true},
		{"suggest vcr", Request{Path: "/api/v1/search/suggest?q=ab", ES: ESVCR}, true, true},
		{"popular kèm fixture", Request{Path: "/api/v1/search/popular", Fixture: []string{"search.search_log"}}, true, true},
		{"/search (1d.2)", Request{Path: "/api/v1/search?q=ab"}, true, true},
		{"/ cuối", Request{Path: "/api/v1/search/"}, true, true},
		{"special tb-het: replay làm cạn bucket rồi gửi một request", Request{Path: "/api/v1/search/popular", Special: SpecialTbHet}, true, true},
		{"special khác trên route search: không replay bằng một request", Request{Path: "/api/v1/search/popular", Special: "login-logout-reuse"}, true, false},
		{"special tb-het ngoài route search", Request{Path: "/api/v1/categories/tree", Special: SpecialTbHet}, false, false},
		{"viết hoa rơi về Nest (ID-003)", Request{Path: "/api/v1/Search/Suggest?q=ab"}, false, false},
		{"tiền tố giống mà không phải route search", Request{Path: "/api/v1/searchx"}, false, false},
		{"redis trên path khác vẫn là golden search", Request{Path: "/api/v1/x", Redis: v1}, true, false},
		{"route cũ kèm fixture", Request{Path: "/api/v1/categories/tree", Fixture: []string{"catalog.categories"}}, false, true},
		{"route cũ không fixture", Request{Path: "/api/v1/health/live"}, false, false},
	} {
		if got := tc.r.LaGoldenSearch(); got != tc.search {
			t.Errorf("%s: LaGoldenSearch = %v, muốn %v", tc.ten, got, tc.search)
		}
		if got := tc.r.ReplayOCmdAPI(); got != tc.cmdAPI {
			t.Errorf("%s: ReplayOCmdAPI = %v, muốn %v", tc.ten, got, tc.cmdAPI)
		}
	}
}

const vcrMau = `{
  "path": "/api/v1/search/suggest?q=bronze",
  "request": {
    "index": "products",
    "body": {"query": {"bool": {"must": {"match": {"name.autocomplete": {"query": "bronze", "operator": "and"}}}}}, "size": 5}
  },
  "response": {
    "status": 200,
    "body": {"timed_out": false, "hits": {"total": {"value": 1, "relation": "eq"}, "hits": []}}
  }
}
`

func TestDocVCR(t *testing.T) {
	v, err := docVCR([]byte(vcrMau))
	if err != nil {
		t.Fatal(err)
	}
	if v.Path != "/api/v1/search/suggest?q=bronze" || v.Request.Index != "products" || v.Response.Status != 200 ||
		!strings.HasPrefix(string(v.Request.Body), `{"query"`) || !strings.Contains(string(v.Response.Body), `"hits"`) {
		t.Errorf("đọc sai: %+v", v)
	}
	for _, tc := range []struct{ ten, thay, bang, loi string }{
		{"trường lạ", `"path"`, `"took": 1, "path"`, "took"},
		{"path không có /", `"path": "/api`, `"path": "api`, "phải bắt đầu bằng /"},
		{"index khác alias", `"index": "products"`, `"index": "products_v1_202609290942"`, "request.index"},
		{"body không phải object", `"body": {"query": {"bool": {"must": {"match": {"name.autocomplete": {"query": "bronze", "operator": "and"}}}}}, "size": 5}`,
			`"body": [{"query": "bronze"}]`, "request.body"},
		{"body null", `"body": {"query": {"bool": {"must": {"match": {"name.autocomplete": {"query": "bronze", "operator": "and"}}}}}, "size": 5}`,
			`"body": null`, "request.body"},
		{"status 0", `"status": 200`, `"status": 0`, "không phải mã HTTP"},
		{"thiếu response.body", `"status": 200,
    "body": {"timed_out": false, "hits": {"total": {"value": 1, "relation": "eq"}, "hits": []}}`, `"status": 200`, "response.body"},
		{"hai object", "}\n}\n", "}\n}\n{}\n", "sau object JSON đầu tiên"},
	} {
		raw := strings.Replace(vcrMau, tc.thay, tc.bang, 1)
		if raw == vcrMau {
			t.Fatalf("%s: ca hỏng không đổi được mẫu", tc.ten)
		}
		if _, err := docVCR([]byte(raw)); err == nil || !strings.Contains(err.Error(), tc.loi) {
			t.Errorf("%s: err = %v, muốn chứa %q", tc.ten, err, tc.loi)
		}
	}
}

// Luật của thư mục es/ phải có răng — chạy trên thư mục TỔNG HỢP.
func TestKiemThuMucES_BatDuocViPham(t *testing.T) {
	vcr := func(id, path string) Request {
		return Request{ID: id, Method: "GET", Path: path, ES: ESVCR}
	}
	pathMau := "/api/v1/search/suggest?q=bronze"
	pathDaGui := func(r Request) (string, error) {
		if r.CursorFrom != "" {
			return "", errors.New("không có golden nguồn")
		}
		return r.Path, nil
	}
	for _, tc := range []struct {
		name string
		file map[string]string // tên → nội dung; tên kết thúc bằng "/" là thư mục
		reqs []Request
		want []string
	}{
		{"mục vcr có file đúng path; mục chet và mục thường không có file: không vi phạm",
			map[string]string{"a.json": vcrMau},
			[]Request{vcr("a", pathMau), {ID: "b", ES: ESChet, Probe: ProbeSearchOffline}, {ID: "c"}}, nil},
		{"không có thư mục và không mục vcr: không vi phạm", nil, []Request{{ID: "c"}}, nil},
		{"mục vcr thiếu file", nil, []Request{vcr("a", pathMau)}, []string{`mục "a" khai ` + "`es: vcr`: đọc VCR es/a.json"}},
		{"file hỏng", map[string]string{"a.json": "{"}, []Request{vcr("a", pathMau)}, []string{"VCR es/a.json hỏng"}},
		{"path lệch", map[string]string{"a.json": vcrMau}, []Request{vcr("a", pathMau+"&x=1")},
			[]string{`es/a.json ghi path "` + pathMau + `", mục gửi path "` + pathMau + `&x=1"`}},
		{"không dựng được path đã gửi", map[string]string{"a.json": vcrMau},
			[]Request{{ID: "a", Path: pathMau, ES: ESVCR, CursorFrom: "x"}}, []string{`mục "a": không có golden nguồn`}},
		{"mục chet có file", map[string]string{"b.json": vcrMau},
			[]Request{{ID: "b", ES: ESChet, Probe: ProbeSearchOffline}}, []string{`mục "b" không khai ` + "`es: vcr`" + ` nhưng có es/b.json`}},
		{"file mồ côi", map[string]string{"a.json": vcrMau, "z.json": vcrMau},
			[]Request{vcr("a", pathMau)}, []string{"es/z.json mồ côi"}},
		{"file lạ và thư mục con", map[string]string{"a.json": vcrMau, "ghi-chu.txt": "x", "cu/": ""},
			[]Request{vcr("a", pathMau)}, []string{"es/cu: không phải file <id>.json", "es/ghi-chu.txt: không phải file <id>.json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "es")
			if tc.file != nil {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for ten, nd := range tc.file {
				if strings.HasSuffix(ten, "/") {
					if err := os.Mkdir(filepath.Join(dir, strings.TrimSuffix(ten, "/")), 0o700); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := os.WriteFile(filepath.Join(dir, ten), []byte(nd), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := KiemThuMucES(dir, tc.reqs, pathDaGui)
			if len(got) != len(tc.want) {
				t.Fatalf("số vi phạm = %d, muốn %d\n got: %q\nwant: %q", len(got), len(tc.want), got, tc.want)
			}
			for i := range tc.want {
				if !strings.Contains(got[i], tc.want[i]) {
					t.Errorf("vi phạm [%d] = %q\nmuốn chứa %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// Chốt -short trên repo thật (spec SP1 §13.2): thư mục es/ khớp các mục
// `es: vcr` của requests.yaml theo cả hai chiều. Lát 1d.1 Task 6 chưa có mục
// nào (Task 10 chụp golden suggest), nên test in số mục được kiểm.
func TestGolden_ThuMucESKhopRequestsYAML(t *testing.T) {
	reqs, err := YeuCauChup()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range KiemThuMucES(ESDir(), reqs, PathDaGui) {
		t.Error(v)
	}
	n := 0
	for _, r := range reqs {
		if r.ES == ESVCR {
			n++
		}
	}
	t.Logf("%d mục es: vcr", n)
}

// Chốt -short trên mọi golden đã commit: request ghi trong golden qua cùng
// luật `es`/`redis`/`probe` với requests.yaml (kiemTruongSearch), và trường
// nguon khớp probe (kiemNguon).
func TestGolden_TruongSearchVaNguon(t *testing.T) {
	ids, err := IDs()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		rec, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := kiemTruongSearch(rec.Request); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
		if err := kiemNguon(rec); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
	}
}

func TestKiemNguon(t *testing.T) {
	for _, tc := range []struct {
		ten   string
		probe string
		nguon string
		loi   bool
	}{
		{"Nest sống, không nguon", "", "", false},
		{"probe, đúng nguon", ProbeSearchOffline, "probe:p-search-offline", false},
		{"probe, thiếu nguon", ProbeSearchOffline, "", true},
		{"probe, nguon của probe khác", ProbeSearchOffline, "probe:p-health-down", true},
		{"probe authn, đúng nguon", ProbeAuthnBlocklist, "probe:p-authn-blocklist", false},
		{"probe authn, nguon của probe search", ProbeAuthnBlocklist, "probe:p-search-offline", true},
		{"Nest sống mà ghi nguon", "", "probe:p-search-offline", true},
	} {
		rec := Record{Request: Request{ID: "g", Probe: tc.probe}, Nguon: tc.nguon}
		if err := kiemNguon(rec); (err != nil) != tc.loi {
			t.Errorf("%s: kiemNguon = %v, muốn lỗi=%v", tc.ten, err, tc.loi)
		}
	}
}

// Hằng của trường search (spec SP1 §13.2), của `auth`/probe authn-blocklist
// (spec SP2 §11.1), của golden sống auth (spec SP2 §10.2(a): tiền tố id, path
// /api/v1/auth/* của lát 2b, dải X-Forwarded-For, dạng XSRF thật, trần thân
// lặp) và của golden offline auth (spec SP2 §10.2(b): tiền tố id, dải
// X-Forwarded-For, path) có hai bản: ở đây và ở scripts/capture-golden.sh
// (kiem_truong_search, kiem_muc, kiem_xff, kiem_than, kiem_probe_auth_off,
// KHOA_V1). Test so đúng văn bản các dòng đó của script, để sửa một bên mà
// quên bên kia là đỏ.
func TestHangSearch_KhopCaptureGoldenSh(t *testing.T) {
	sh := filepath.Join(filepath.Dir(RequestsPath()), "..", "..", "scripts", "capture-golden.sh")
	raw, err := os.ReadFile(sh)
	if err != nil {
		t.Fatalf("đọc %s: %v", sh, err)
	}
	if len(KhoaRedisDuocKhai) != 1 {
		t.Fatalf("KhoaRedisDuocKhai có %d key — capture-golden.sh chỉ biết một (KHOA_V1)", len(KhoaRedisDuocKhai))
	}
	dong := strings.Split(string(raw), "\n")
	for _, muon := range []string{
		"ES_HOP_LE = ('" + ESVCR + "', '" + ESChet + "')",
		"PROBE_HOP_LE = ('" + ProbeSearchOffline + "', '" + ProbeAuthnBlocklist + "', '" + ProbeAuthOffline + "')",
		"AUTH_HOP_LE = ('" + AuthGolden + "', '" + AuthGoldenThua + "')",
		"AUTH_PROBE = ('" + AuthGoldenBlocklist + "', '" + AuthGoldenPhienRong + "')",
		"MAU_PATH_AUTHN = re.compile(r'" + mauPathAuthnBlocklist.String() + "')",
		"KHOA_V1 = '" + KhoaRedisDuocKhai[0] + "'",
		"TB_HET = '" + SpecialTbHet + "'",
		"MAU_PATH_TB_HET = re.compile(r'" + mauPathTbHet.String() + "')",
		"TIEN_TO_AUTH_SONG = '" + TienToAuthSong + "'",
		"MAU_PATH_AUTH_SONG = re.compile(r'" + mauPathAuthSong.String() + "')",
		"MAU_XFF_AUTH = re.compile(r'" + mauXFFAuth.String() + "')",
		"MAU_XSRF_THAT = re.compile(r'" + mauXSRFThat.String() + "')",
		"THAN_LAP_TOI_DA = " + strconv.Itoa(ThanLapToiDa),
		"TIEN_TO_AUTH_OFF = '" + TienToAuthOffline + "'",
		"TIEN_TO_AUTH_OFF_PROD = '" + TienToAuthOfflineProd + "'",
		"MAU_XFF_AUTH_OFF = re.compile(r'" + mauXFFAuthOff.String() + "')",
		"PATH_AUTH_OFF = ('" + PathAuthRefresh + "', '" + PathAuthLogout + "', '" + PathAuthLogin + "', '" + PathAuthRegister + "')",
		"HAU_TO_KHONG_XFF = '" + HauToKhongXFF + "'",
		"LENH_REDIS_DUOC = ('" + strings.Join(LenhRedisDuoc, "', '") + "')",
	} {
		if !slices.Contains(dong, muon) {
			t.Errorf("scripts/capture-golden.sh không có dòng %q — hằng hai bên đã lệch", muon)
		}
	}
}
