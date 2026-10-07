package golden

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

// Thân request của golden (hợp đồng 2a Task 10): body (chuỗi), bodyB64 (byte),
// bodyLap (mẫu lặp) đọc strict, và ThanByte trả đúng byte mà
// scripts/capture-golden.sh gửi.
func TestDocYeuCauChup_ThanHopLe(t *testing.T) {
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte(`{}`))
	_ = w.Close()
	b64 := base64.StdEncoding.EncodeToString(gz.Bytes())
	reqs, err := docYeuCauChup([]byte(`
- id: chuoi
  method: POST
  path: /api/v1/x
  body: '{"a":1} x'
- id: byte
  method: POST
  path: /api/v1/x
  bodyB64: '` + b64 + `'
  headers:
    Content-Encoding: gzip
- id: bom
  method: POST
  path: /api/v1/x
  bodyB64: '77u/e30='
- id: lap
  method: POST
  path: /api/v1/x
  bodyLap:
    mau: '0123456789'
    lan: 11264
- id: rong
  method: POST
  path: /api/v1/x
  body: ''
  bodyB64: ''
  bodyLap: null
- id: khong
  method: POST
  path: /api/v1/x
`))
	if err != nil {
		t.Fatal(err)
	}
	muon := map[string][]byte{
		"chuoi": []byte(`{"a":1} x`),
		"byte":  gz.Bytes(),
		"bom":   []byte("\xef\xbb\xbf{}"),
		"lap":   []byte(strings.Repeat("0123456789", 11264)),
		"rong":  nil,
		"khong": nil,
	}
	for _, r := range reqs {
		got, err := r.ThanByte()
		if err != nil {
			t.Errorf("%s: ThanByte lỗi %v", r.ID, err)
			continue
		}
		if !bytes.Equal(got, muon[r.ID]) || (got == nil) != (muon[r.ID] == nil) {
			t.Errorf("%s: ThanByte = %d byte (nil=%v), muốn %d byte (nil=%v)", r.ID, len(got), got == nil, len(muon[r.ID]), muon[r.ID] == nil)
		}
	}
	if n := len(muon["lap"]); n != 112640 {
		t.Errorf("thân lặp %d byte, muốn 112640 (110 KiB > trần 102400 của body-parser)", n)
	}
}

func TestDocYeuCauChup_ThanSaiLuat(t *testing.T) {
	for _, tc := range []struct {
		ten, muc, loi string
	}{
		{"body và bodyB64", "  body: '{}'\n  bodyB64: 'e30='\n", "loại trừ nhau: mục khai body, bodyB64"},
		{"body và bodyLap", "  body: '{}'\n  bodyLap: {mau: a, lan: 1}\n", "loại trừ nhau: mục khai body, bodyLap"},
		{"bodyB64 và bodyLap", "  bodyB64: 'e30='\n  bodyLap: {mau: a, lan: 1}\n", "loại trừ nhau: mục khai bodyB64, bodyLap"},
		{"bodyB64 thiếu đệm", "  bodyB64: 'e30'\n", "bodyB64 không phải base64 chuẩn"},
		{"bodyB64 bảng chữ URL", "  bodyB64: '-_8='\n", "bodyB64 không phải base64 chuẩn"},
		{"bodyB64 có khoảng trắng", "  bodyB64: 'e3 0='\n", "bodyB64 không phải base64 chuẩn"},
		{"bodyB64 không chuẩn (bit thừa ở ký tự cuối)", "  bodyB64: 'e31='\n", "bodyB64 không phải base64 chuẩn"},
		{"bodyLap mau rỗng", "  bodyLap: {mau: '', lan: 3}\n", "bodyLap cần mau khác rỗng"},
		{"bodyLap lan 0", "  bodyLap: {mau: a, lan: 0}\n", "lan ≥ 1"},
		{"bodyLap lan âm", "  bodyLap: {mau: a, lan: -1}\n", "lan ≥ 1"},
		{"bodyLap rỗng", "  bodyLap: {}\n", "bodyLap cần mau khác rỗng"},
		{"bodyLap vượt trần", "  bodyLap: {mau: '01', lan: " + strconv.Itoa(ThanLapToiDa/2+1) + "}\n", "vượt trần"},
		{"bodyLap khoá lạ", "  bodyLap: {mau: a, lan: 1, them: 2}\n", "them"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			raw := "- id: muc-thu\n  method: POST\n  path: /api/v1/x\n" + tc.muc
			reqs, err := docYeuCauChup([]byte(raw))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("lỗi = %v; muốn chứa %q", err, tc.loi)
			}
		})
	}
	// Biên: đúng trần thì nhận; ThanByte của request lỗi trả lỗi, không trả byte.
	ok := Request{ID: "bien", BodyLap: &BodyLap{Mau: "01", Lan: ThanLapToiDa / 2}}
	if b, err := ok.ThanByte(); err != nil || len(b) != ThanLapToiDa {
		t.Errorf("thân đúng trần: %d byte, %v; muốn %d, nil", len(b), err, ThanLapToiDa)
	}
	if b, err := (Request{ID: "hai", Body: "{}", BodyB64: "e30="}).ThanByte(); err == nil || b != nil {
		t.Errorf("request hai thân: ThanByte = %q, %v; muốn lỗi", b, err)
	}
}

// Luật X-Forwarded-For (spec SP2 §10.7; hợp đồng 2a Task 10) trên cả file.
// Từ lát 2b (hợp đồng 2b §2 Task 9) golden sống auth nhận theo cả path
// /api/v1/auth/* (luật path): mục id khác tiền tố auth- trên path đó (như
// validation-* của SP0 tới /auth/login) cũng cần XFF 10.120.5.<n>.
func TestDocYeuCauChup_XFF(t *testing.T) {
	mucPath := func(id, path, xff string) string {
		s := "- id: " + id + "\n  method: POST\n  path: " + path + "\n"
		if xff != "" {
			s += "  headers:\n    " + xff + "\n"
		}
		return s
	}
	// muc: mục auth-* tới /api/v1/auth/refresh, mục khác tới path ngoài /api/v1/auth/.
	muc := func(id, xff string) string {
		if strings.HasPrefix(id, TienToAuthSong) {
			return mucPath(id, "/api/v1/auth/refresh", xff)
		}
		return mucPath(id, "/api/v1/x", xff)
	}
	if _, err := docYeuCauChup([]byte(muc("auth-refresh-a", "X-Forwarded-For: '10.120.5.1'") +
		muc("auth-refresh-b", "x-forwarded-for: '10.120.5.254'") + muc("search-tb", "X-Forwarded-For: '10.77.10.31'") +
		muc("khong-xff", "") + mucPath("validation-a", "/api/v1/auth/login", "X-Forwarded-For: '10.120.5.40'") +
		mucPath("dang-ky-b", "/api/v1/auth/register?x=1", "X-Forwarded-For: '10.120.5.41'"))); err != nil {
		t.Fatalf("file hợp lệ bị từ chối: %v", err)
	}
	for _, tc := range []struct{ ten, yaml, loi string }{
		{"auth thiếu XFF", muc("auth-refresh-a", ""), "cần đúng một header X-Forwarded-For"},
		{"auth XFF ngoài dải", muc("auth-refresh-a", "X-Forwarded-For: '10.120.6.1'"), "cần đúng một header X-Forwarded-For"},
		{"auth XFF n = 0", muc("auth-refresh-a", "X-Forwarded-For: '10.120.5.0'"), "cần đúng một header X-Forwarded-For"},
		{"auth XFF n = 255", muc("auth-refresh-a", "X-Forwarded-For: '10.120.5.255'"), "cần đúng một header X-Forwarded-For"},
		{"auth XFF số 0 đầu", muc("auth-refresh-a", "X-Forwarded-For: '10.120.5.07'"), "cần đúng một header X-Forwarded-For"},
		{"auth XFF hai IP", muc("auth-refresh-a", "X-Forwarded-For: '10.120.5.1, 10.120.5.2'"), "cần đúng một header X-Forwarded-For"},
		{"auth XFF hai header", "- id: auth-refresh-a\n  method: POST\n  path: /x\n  headers:\n    X-Forwarded-For: '10.120.5.1'\n    x-forwarded-for: '10.120.5.2'\n",
			"cần đúng một header X-Forwarded-For"},
		{"dải auth ở mục khác", muc("search-tb", "X-Forwarded-For: '10.120.5.9'"), "thuộc dải 10.120.5.0/24"},
		{"trùng giữa hai mục auth", muc("auth-refresh-a", "X-Forwarded-For: '10.120.5.3'") + muc("auth-logout-b", "X-Forwarded-For: '10.120.5.3'"),
			`đã dùng ở mục "auth-refresh-a"`},
		{"trùng giữa hai mục khác", muc("tb-a", "X-Forwarded-For: '10.77.10.31'") + muc("tb-b", "x-forwarded-for: '10.77.10.31'"),
			`đã dùng ở mục "tb-a"`},
		{"luật path: validation thiếu XFF", mucPath("validation-a", "/api/v1/auth/login", ""), "cần đúng một header X-Forwarded-For"},
		{"luật path: XFF ngoài dải", mucPath("validation-a", "/api/v1/auth/login", "X-Forwarded-For: '10.77.10.31'"),
			"cần đúng một header X-Forwarded-For"},
		{"dải auth ở path gần giống", mucPath("x", "/api/v1/authx/login", "X-Forwarded-For: '10.120.5.9'"), "thuộc dải 10.120.5.0/24"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			reqs, err := docYeuCauChup([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("không báo lỗi; đọc được %+v", reqs)
			}
			if !strings.Contains(err.Error(), tc.loi) {
				t.Errorf("lỗi = %v; muốn chứa %q", err, tc.loi)
			}
		})
	}
}

// Golden sống auth: id tiền tố auth- hay path /api/v1/auth/* (luật path, lát
// 2b), không probe; replay ở cmd/api (Redis DB 15).
func TestLaGoldenAuthSong_VaReplayOCmdAPI(t *testing.T) {
	for _, tc := range []struct {
		r      Request
		auth   bool
		replay bool
	}{
		{Request{ID: "auth-refresh-khong-cookie"}, true, true},
		{Request{ID: "auth-logout-csrf-thieu", Auth: AuthGolden}, true, true},
		{Request{ID: "auth-chung-404"}, true, true},
		{Request{ID: "auth-off-refresh-ok", Probe: "auth-offline"}, false, false},
		{Request{ID: "authn-401-bad-token"}, false, false},
		{Request{ID: "health-live"}, false, false},
		// Luật path (hợp đồng 2b §2 Task 9): mục Nest sống tới /api/v1/auth/*.
		{Request{ID: "validation-key-la", Method: "POST", Path: "/api/v1/auth/login"}, true, true},
		{Request{ID: "x", Method: "POST", Path: "/api/v1/auth/register?a=1"}, true, true},
		{Request{ID: "auth-off-login-ok", Path: "/api/v1/auth/login", Probe: "auth-offline"}, false, false},
		{Request{ID: "x", Path: "/api/v1/authx"}, false, false},
		{Request{ID: "x", Path: "/api/v1/products/auth/login"}, false, false},
	} {
		if got := tc.r.LaGoldenAuthSong(); got != tc.auth {
			t.Errorf("%s: LaGoldenAuthSong = %v, muốn %v", tc.r.ID, got, tc.auth)
		}
		if got := tc.r.ReplayOCmdAPI(); got != tc.replay {
			t.Errorf("%s: ReplayOCmdAPI = %v, muốn %v", tc.r.ID, got, tc.replay)
		}
	}
}

// Chốt -short trên mọi golden đã commit: request ghi trong golden qua cùng luật
// thân (kiemThan) và X-Forwarded-For (kiemXFF) với requests.yaml.
func TestGolden_ThanVaXFFKhopLuat(t *testing.T) {
	ids, err := IDs()
	if err != nil {
		t.Fatal(err)
	}
	var reqs []Request
	for _, id := range ids {
		rec, err := Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := kiemThan(rec.Request); err != nil {
			t.Errorf("golden %q: %v", id, err)
		}
		reqs = append(reqs, rec.Request)
	}
	if err := kiemXFF(reqs); err != nil {
		t.Error(err)
	}
}
