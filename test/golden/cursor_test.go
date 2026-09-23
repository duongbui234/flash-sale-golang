package golden

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// cursorNest dựng cursor đúng dạng Nest phát (shared/utils/cursor.ts):
// base64url không padding của JSON.stringify({id, createdAt}).
func cursorNest(id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(`{"id":"` + id + `","createdAt":"2026-09-01T10:00:00.123Z"}`))
}

// Trường `cursorFrom` (spec SP1 §12.5) đọc strict như mọi trường khác; mục trang
// sau khai path có đúng một {cursor} và trỏ về mục đứng TRƯỚC.
func TestDocYeuCauChup_CursorFromHopLe(t *testing.T) {
	reqs, err := docYeuCauChup([]byte(`
- id: trang-1
  method: GET
  path: /api/v1/products/x/reviews?limit=2
- id: trang-2
  method: GET
  path: /api/v1/products/x/reviews?limit=2&cursor={cursor}
  cursorFrom: trang-1
`))
	if err != nil {
		t.Fatal(err)
	}
	if reqs[0].CursorFrom != "" || reqs[1].CursorFrom != "trang-1" {
		t.Errorf("cursorFrom đọc sai: %q, %q", reqs[0].CursorFrom, reqs[1].CursorFrom)
	}
	if _, err := docYeuCauChup([]byte("- id: a\n  method: GET\n  path: /x\n  cursor_from: b\n")); err == nil ||
		!strings.Contains(err.Error(), "cursor_from") {
		t.Errorf("trường gõ sai cursor_from: err = %v, muốn lỗi nêu tên trường", err)
	}
}

// Luật của `cursorFrom` và id trùng, trên requests.yaml: sai là `make test` đỏ,
// không đợi tới lượt chụp. Cùng luật với kiem_thu_tu của scripts/capture-golden.sh.
func TestDocYeuCauChup_CursorFromSaiLuat(t *testing.T) {
	const nguon = "- id: nguon\n  method: GET\n  path: /api/v1/x?limit=2\n"
	for _, tc := range []struct {
		name string
		yaml string
		loi  string
	}{
		{"trỏ tới mục đứng SAU",
			"- id: muc-thu\n  method: GET\n  path: /api/v1/x?cursor={cursor}\n  cursorFrom: nguon\n" + nguon,
			"không phải id của một mục đứng TRƯỚC"},
		{"trỏ tới chính nó",
			nguon + "- id: muc-thu\n  method: GET\n  path: /api/v1/x?cursor={cursor}\n  cursorFrom: muc-thu\n",
			"không phải id của một mục đứng TRƯỚC"},
		{"trỏ tới id không có",
			nguon + "- id: muc-thu\n  method: GET\n  path: /api/v1/x?cursor={cursor}\n  cursorFrom: khong-co\n",
			"không phải id của một mục đứng TRƯỚC"},
		{"path không có {cursor}",
			nguon + "- id: muc-thu\n  method: GET\n  path: /api/v1/x?cursor=abc\n  cursorFrom: nguon\n",
			"phải chứa đúng một {cursor} (có 0)"},
		{"path có hai {cursor}",
			nguon + "- id: muc-thu\n  method: GET\n  path: /api/v1/x?cursor={cursor}&c={cursor}\n  cursorFrom: nguon\n",
			"phải chứa đúng một {cursor} (có 2)"},
		{"{cursor} mà không khai cursorFrom",
			nguon + "- id: muc-thu\n  method: GET\n  path: /api/v1/x?cursor={cursor}\n",
			"không khai cursorFrom"},
		{"kèm special",
			nguon + "- id: muc-thu\n  method: GET\n  path: /api/v1/x?cursor={cursor}\n  cursorFrom: nguon\n  special: login-logout-reuse\n",
			"không được kèm special"},
		{"id trùng",
			nguon + "- id: muc-thu\n  method: GET\n  path: /api/v1/a\n- id: muc-thu\n  method: GET\n  path: /api/v1/b\n",
			"khai hơn một lần"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := docYeuCauChup([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) || !strings.Contains(err.Error(), `"muc-thu"`) {
				t.Errorf("lỗi = %v; muốn chứa %q và id mục", err, tc.loi)
			}
		})
	}
}

// NextCursor chỉ trả chuỗi khác rỗng: trang cuối (null), thiếu trường, sai kiểu
// hay thân không phải envelope đều là lỗi — không bao giờ là chuỗi rỗng để nối
// thành "cursor=".
func TestRecord_NextCursor(t *testing.T) {
	c := cursorNest("5b1b0000-0000-7000-8000-000000007001")
	rec := func(body any) Record { return Record{Request: Request{ID: "g"}, Body: body} }
	data := func(v any) any { return map[string]any{"success": true, "data": v, "msg": "ok"} }
	if got, err := rec(data(map[string]any{"items": []any{}, "nextCursor": c})).NextCursor(); err != nil || got != c {
		t.Errorf("NextCursor = %q, %v; muốn %q", got, err, c)
	}
	for _, tc := range []struct {
		name string
		body any
		loi  string
	}{
		{"null (trang cuối)", data(map[string]any{"items": []any{}, "nextCursor": nil}), "không phải chuỗi"},
		{"thiếu nextCursor", data(map[string]any{"items": []any{}}), "không có nextCursor"},
		{"số", data(map[string]any{"nextCursor": 1.0}), "không phải chuỗi"},
		{"chuỗi rỗng", data(map[string]any{"nextCursor": ""}), "rỗng"},
		{"data null", data(nil), "`data`"},
		{"thân không phải JSON", nil, "không phải object JSON"},
	} {
		if got, err := rec(tc.body).NextCursor(); err == nil || !strings.Contains(err.Error(), tc.loi) {
			t.Errorf("%s: NextCursor = %q, %v; muốn lỗi chứa %q", tc.name, got, err, tc.loi)
		}
	}
}

// pathDaGui: path mà capture đã GỬI cho một mục requests.yaml — nguyên văn, hoặc
// {cursor} thay bằng nextCursor của golden nguồn.
func TestPathDaGui(t *testing.T) {
	c := cursorNest("5b1b0000-0000-7000-8000-000000007020")
	goldens := map[string]Record{
		"nguon": {Request: Request{ID: "nguon"}, Body: map[string]any{"data": map[string]any{"nextCursor": c}}},
		"cuoi":  {Request: Request{ID: "cuoi"}, Body: map[string]any{"data": map[string]any{"nextCursor": nil}}},
	}
	load := func(id string) (Record, error) {
		if r, ok := goldens[id]; ok {
			return r, nil
		}
		return Record{}, errors.New("không có golden " + id)
	}
	for _, tc := range []struct {
		r         Request
		muon, loi string
	}{
		{r: Request{ID: "a", Path: "/api/v1/x?limit=2"}, muon: "/api/v1/x?limit=2"},
		{r: Request{ID: "a", Path: "/api/v1/x?limit=2&cursor={cursor}", CursorFrom: "nguon"}, muon: "/api/v1/x?limit=2&cursor=" + c},
		{r: Request{ID: "a", Path: "/api/v1/x?cursor={cursor}", CursorFrom: "cuoi"}, loi: `mục "a": cursorFrom "cuoi"`},
		{r: Request{ID: "a", Path: "/api/v1/x?cursor={cursor}", CursorFrom: "khong-co"}, loi: "không có golden khong-co"},
	} {
		got, err := pathDaGui(tc.r, load)
		if tc.loi != "" {
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("%+v: pathDaGui = %q, %v; muốn lỗi chứa %q", tc.r, got, err, tc.loi)
			}
			continue
		}
		if err != nil || got != tc.muon {
			t.Errorf("%+v: pathDaGui = %q, %v; muốn %q", tc.r, got, err, tc.muon)
		}
	}
}

// Chốt -short trên golden đã commit (spec SP1 §12.5): golden có cursorFrom phải
// có golden nguồn, nguồn có data.nextCursor, và path chứa ĐÚNG MỘT lần chuỗi đó.
// Lát 1c.1 Task 5 chưa có golden nào như vậy (Task 9 thêm golden reviews trang
// 2/3), nên test in số golden được kiểm.
func TestGolden_CursorFromKhopNextCursorNguon(t *testing.T) {
	ids, err := IDs()
	if err != nil {
		t.Fatal(err)
	}
	recs := map[string]Record{}
	n := 0
	for _, id := range ids {
		rec, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		recs[id] = rec
		if rec.Request.CursorFrom != "" {
			n++
		}
	}
	for _, v := range kiemCursorGolden(recs) {
		t.Error(v)
	}
	t.Logf("%d golden có cursorFrom", n)
}

// Luật trên phải có răng — chạy trên golden TỔNG HỢP.
func TestKiemCursorGolden_BatDuocViPham(t *testing.T) {
	c := cursorNest("5b1b0000-0000-7000-8000-000000007020")
	nguon := Record{Request: Request{ID: "nguon", Path: "/api/v1/x?limit=2"},
		Body: map[string]any{"data": map[string]any{"items": []any{1.0}, "nextCursor": c}}}
	cuoi := Record{Request: Request{ID: "cuoi", Path: "/api/v1/x?limit=2"},
		Body: map[string]any{"data": map[string]any{"items": []any{}, "nextCursor": nil}}}
	dich := func(id, path, from string) Record {
		return Record{Request: Request{ID: id, Path: path, CursorFrom: from}}
	}
	for _, tc := range []struct {
		name string
		dich Record
		want string // "" ⇒ không vi phạm
	}{
		{"path chứa đúng nextCursor của nguồn", dich("d", "/api/v1/x?limit=2&cursor="+c, "nguon"), ""},
		{"path còn chuỗi giữ chỗ", dich("d", "/api/v1/x?limit=2&cursor={cursor}", "nguon"), `golden "d": path`},
		{"path mang cursor khác", dich("d", "/api/v1/x?cursor="+cursorNest("khac"), "nguon"), `golden "d": path`},
		{"path mang cursor hai lần", dich("d", "/api/v1/x?cursor="+c+"&c="+c, "nguon"), `golden "d": path`},
		{"nguồn không có golden", dich("d", "/api/v1/x?cursor="+c, "khong-co"), `golden "d": cursorFrom "khong-co" không có golden`},
		{"nguồn là trang cuối", dich("d", "/api/v1/x?cursor=", "cuoi"), `golden "d": cursorFrom "cuoi"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := kiemCursorGolden(map[string]Record{"nguon": nguon, "cuoi": cuoi, tc.dich.Request.ID: tc.dich})
			switch {
			case tc.want == "" && len(got) != 0:
				t.Errorf("vi phạm %q, muốn không có", got)
			case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)):
				t.Errorf("vi phạm %q, muốn đúng một vi phạm chứa %q", got, tc.want)
			}
		})
	}
}

// Chốt chống rò token (kiemRoToken, kiemAuth) không bắt nhầm cursor: cursor là
// base64url của JSON nên cũng bắt đầu bằng "eyJ", nhưng không có dấu chấm — mẫu
// JWT cần ba phần nối bằng dấu chấm (spec SP1 §12.5).
func TestKiemRoToken_KhongBatNhamCursor(t *testing.T) {
	c1 := cursorNest("5b1b0000-0000-7000-8000-000000007020")
	c2 := cursorNest("5b1b0000-0000-7000-8000-000000007040")
	if !strings.HasPrefix(c1, "eyJ") || strings.ContainsAny(c1+c2, ".=+/") {
		t.Fatalf("cursor tổng hợp sai dạng: %q", c1)
	}
	golden := `{"request":{"id":"d","path":"/api/v1/x?limit=2&cursor=` + c1 + `","cursorFrom":"nguon"},` +
		`"body":{"data":{"items":[],"nextCursor":"` + c2 + `"}}}`
	if err := kiemRoToken([]byte(golden)); err != nil {
		t.Errorf("golden có cursor bị coi là rò token: %v", err)
	}
	yaml := "- id: nguon\n  method: GET\n  path: /api/v1/x?cursor=" + c1 + "\n" +
		"- id: d\n  method: GET\n  path: /api/v1/x?cursor={cursor}\n  cursorFrom: nguon\n"
	if err := kiemRoToken([]byte(yaml)); err != nil {
		t.Errorf("requests.yaml có cursor bị coi là rò token: %v", err)
	}
	if _, err := docYeuCauChup([]byte(yaml)); err != nil {
		t.Errorf("requests.yaml có cursor bị từ chối: %v", err)
	}
}
