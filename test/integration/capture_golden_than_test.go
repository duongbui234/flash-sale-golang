package integration

// scripts/capture-golden.sh với luật golden sống auth (SP2 lát 2a, spec SP2
// §10.2(a); hợp đồng 2a Task 10): như capture_golden_test.go, chạy CHÍNH script
// với NestJS giả và GOLDEN_DIR tạm. Khoá:
//   - thân body / bodyB64 / bodyLap đi trên dây đúng byte mà
//     golden.Request.ThanByte trả cho replay; có thân mà không khai
//     Content-Type (mọi hoa/thường) thì gửi application/json, khai rồi thì chỉ
//     một dòng Content-Type; golden ghi nguyên trường thân đã khai;
//   - mục sai luật (Cookie dạng token, XSRF dạng server phát, thân, X-Forwarded-For
//     — kể cả trùng IP với mục bị CHI_MUC lọc mất) ⇒ exit 2 trước khi gọi mạng;
//   - response có Set-Cookie không bao giờ thành golden sống: exit 1, không ghi,
//     vẫn logout.

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// thanNhan: thứ NestJS giả thấy ở một request tới /api/v1/thu/than.
type thanNhan struct {
	than        []byte
	contentType []string
	encoding    string
	length      int64
}

func TestCaptureGolden_ThanByte(t *testing.T) {
	canPythonYAML(t)
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte(`{}`))
	_ = w.Close()

	n := taoNestGia(t)
	var mu sync.Mutex
	nhan := map[string]thanNhan{}
	n.khiNhan = func(r *http.Request) {
		if r.URL.Path != "/api/v1/thu/than" {
			return
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		nhan[r.Method+" "+r.Header.Get("X-Forwarded-For")] = thanNhan{
			than: raw, contentType: r.Header.Values("Content-Type"), encoding: r.Header.Get("Content-Encoding"), length: r.ContentLength,
		}
	}
	out, code, dir := chayCapture(t, n, `
- id: auth-refresh-chuoi
  method: POST
  path: /api/v1/thu/than
  body: '{"a":1} x'
  headers:
    X-Forwarded-For: '10.120.5.1'
- id: auth-refresh-gzip
  method: POST
  path: /api/v1/thu/than
  bodyB64: '`+base64.StdEncoding.EncodeToString(gz.Bytes())+`'
  headers:
    Content-Encoding: gzip
    X-Forwarded-For: '10.120.5.2'
- id: auth-refresh-lap
  method: POST
  path: /api/v1/thu/than
  bodyLap:
    mau: '0123456789'
    lan: 11264
  headers:
    X-Forwarded-For: '10.120.5.3'
- id: auth-refresh-text
  method: POST
  path: /api/v1/thu/than
  body: '{'
  headers:
    content-type: text/plain
    X-Forwarded-For: '10.120.5.4'
- id: auth-chung-khong-than
  method: DELETE
  path: /api/v1/thu/than
  headers:
    X-Forwarded-For: '10.120.5.5'
`)
	if code != 0 {
		t.Fatalf("exit=%d:\n%s", code, out)
	}
	for _, tc := range []struct {
		id, khoa, ct, enc string
	}{
		{"auth-refresh-chuoi", "POST 10.120.5.1", "application/json", ""},
		{"auth-refresh-gzip", "POST 10.120.5.2", "application/json", "gzip"},
		{"auth-refresh-lap", "POST 10.120.5.3", "application/json", ""},
		{"auth-refresh-text", "POST 10.120.5.4", "text/plain", ""},
		{"auth-chung-khong-than", "DELETE 10.120.5.5", "", ""},
	} {
		rec := docGoldenTam(t, dir, tc.id)
		muon, err := rec.Request.ThanByte()
		if err != nil {
			t.Fatalf("%s: ThanByte của golden: %v", tc.id, err)
		}
		mu.Lock()
		g, co := nhan[tc.khoa]
		mu.Unlock()
		if !co {
			t.Errorf("%s: NestJS giả không nhận request %s", tc.id, tc.khoa)
			continue
		}
		if !bytes.Equal(g.than, muon) || g.length != int64(len(muon)) {
			t.Errorf("%s: NestJS nhận %d byte (Content-Length %d), golden.ThanByte = %d byte — capture và replay dựng thân khác nhau",
				tc.id, len(g.than), g.length, len(muon))
		}
		ct := []string(nil)
		if tc.ct != "" {
			ct = []string{tc.ct}
		}
		if !slices.Equal(g.contentType, ct) || g.encoding != tc.enc {
			t.Errorf("%s: Content-Type %q, Content-Encoding %q; muốn %q, %q", tc.id, g.contentType, g.encoding, ct, tc.enc)
		}
	}
	if r := docGoldenTam(t, dir, "auth-refresh-lap").Request; r.BodyLap == nil || r.BodyLap.Mau != "0123456789" || r.BodyLap.Lan != 11264 || r.Body != "" {
		t.Errorf("golden auth-refresh-lap ghi request %+v, muốn bodyLap như requests.yaml", r)
	}
	if r := docGoldenTam(t, dir, "auth-refresh-gzip").Request; r.BodyB64 != base64.StdEncoding.EncodeToString(gz.Bytes()) {
		t.Errorf("golden auth-refresh-gzip ghi bodyB64 %q", r.BodyB64)
	}
}

func TestCaptureGolden_ChotAuthSong_Exit2(t *testing.T) {
	canPythonYAML(t)
	const auth1 = "- id: auth-refresh-a\n  method: POST\n  path: /api/v1/thu/mo\n  headers:\n    X-Forwarded-For: '10.120.5.1'\n"
	for _, tc := range []struct {
		ten, yaml, loi string
		env            []string
	}{
		{"Cookie có eyJ", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  headers:\n    Cookie: 'refreshToken=eyJ-cat-ngan'\n",
			"header Cookie có dạng token thật", nil},
		{"X-XSRF-TOKEN 64 hex", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  headers:\n    X-XSRF-TOKEN: '" + strings.Repeat("ab", 32) + "'\n",
			"dãy 64 hex thường", nil},
		{"Cookie XSRF 64 hex", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  headers:\n    cookie: 'a=1; XSRF-TOKEN=" + strings.Repeat("0", 64) + "'\n",
			"dãy 64 hex thường", nil},
		{"body và bodyB64", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  body: '{}'\n  bodyB64: 'e30='\n",
			"loại trừ nhau", nil},
		{"bodyB64 không chuẩn", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  bodyB64: 'e31='\n",
			"bodyB64 không phải base64 chuẩn", nil},
		{"bodyLap lan 0", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  bodyLap: {mau: a, lan: 0}\n",
			"bodyLap cần mau khác rỗng", nil},
		{"bodyLap vượt trần", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  bodyLap: {mau: ab, lan: 524289}\n",
			"vượt trần", nil},
		{"mục auth sống thiếu X-Forwarded-For", "- id: auth-refresh-a\n  method: POST\n  path: /api/v1/thu/mo\n",
			"golden sống auth cần đúng một header X-Forwarded-For", nil},
		{"dải 10.120.5 ở mục khác", "- id: c\n  method: POST\n  path: /api/v1/thu/mo\n  headers:\n    X-Forwarded-For: '10.120.5.9'\n",
			"thuộc dải 10.120.5.0/24", nil},
		{"trùng IP với mục bị CHI_MUC lọc mất", auth1 + "- id: auth-logout-b\n  method: POST\n  path: /api/v1/thu/mo\n  headers:\n    x-forwarded-for: '10.120.5.1'\n",
			"đã dùng ở mục 'auth-refresh-a'", []string{"CHI_MUC=auth-logout-"}},
	} {
		t.Run(tc.ten+" → exit 2 trước khi gọi mạng", func(t *testing.T) {
			t.Parallel()
			n := taoNestGia(t)
			out, code, _ := chayCapture(t, n, tc.yaml, tc.env...)
			if code != 2 || !strings.Contains(out, tc.loi) {
				t.Fatalf("exit=%d, muốn 2 và chứa %q:\n%s", code, tc.loi, out)
			}
			if got := n.cacSuKien(); len(got) != 0 {
				t.Errorf("mục sai luật mà vẫn gọi mạng: %q", got)
			}
		})
	}
}

func TestCaptureGolden_SetCookie_KhongGhi(t *testing.T) {
	canPythonYAML(t)
	phatCookie := func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/v1/thu/phat-cookie" {
			return false
		}
		w.Header().Add("Set-Cookie", "XSRF-TOKEN=gia; Max-Age=604800; Path=/; SameSite=Strict")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"success":true,"msg":"Đăng xuất thành công"}`)
		return true
	}

	t.Run("mục auth: exit 1, không ghi, báo phiên golden đã huỷ, vẫn logout", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = phatCookie
		out, code, dir := chayCapture(t, n, `
- id: kin
  method: GET
  path: /api/v1/thu/kin
  auth: golden
- id: phat-cookie
  method: POST
  path: /api/v1/thu/phat-cookie
  auth: golden
- id: sau
  method: GET
  path: /api/v1/thu/sau
`, "SEED_USER_PASSWORD="+n.matKhau)
		if code != 1 || !strings.Contains(out, "phat-cookie: response 201 có Set-Cookie") || !strings.Contains(out, "đã huỷ phiên golden") {
			t.Fatalf("exit=%d, muốn 1 và báo Set-Cookie + phiên golden đã huỷ:\n%s", code, out)
		}
		muon := []string{"login user_049900@flashsale.com", "GET /api/v1/thu/kin Bearer " + n.token,
			"POST /api/v1/thu/phat-cookie Bearer " + n.token, "logout"}
		if got := n.cacSuKien(); !slices.Equal(got, muon) {
			t.Errorf("NestJS giả nhận %q; muốn login → kin → phat-cookie → logout (không có mục `sau`)", got)
		}
		khongCoGolden(t, dir, "phat-cookie", "sau")
		khongRo(t, n, out, dir)
	})

	t.Run("mục không auth: exit 1, không ghi", func(t *testing.T) {
		t.Parallel()
		n := taoNestGia(t)
		n.traLoi = phatCookie
		out, code, dir := chayCapture(t, n, "- id: phat-cookie\n  method: POST\n  path: /api/v1/thu/phat-cookie\n")
		if code != 1 || !strings.Contains(out, "có Set-Cookie") || strings.Contains(out, "đã huỷ phiên golden") {
			t.Fatalf("exit=%d, muốn 1, báo Set-Cookie, không nhắc phiên golden:\n%s", code, out)
		}
		khongCoGolden(t, dir, "phat-cookie")
	})
}
