package httpx

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// testdata/cookie-node.jsonl do scripts/probe/p-cookie.mjs sinh (Node v24.15,
// cookie-parser 1.4.7, cookie 0.7.2, Express 5.2.1, AuthController,
// CsrfService, TransformInterceptor của dist Nest; chạy offline). Test đọc
// giá trị kỳ vọng từ đó, không chép tay. Sinh lại:
//
//	node scripts/probe/p-cookie.mjs --ghi
const duongCorpusCookie = "testdata/cookie-node.jsonl"

// dauCorpusCookie là dòng đầu bắt buộc của corpus (hợp đồng 2a).
const dauCorpusCookie = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-cookie.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

// headerHoi là năm header mà Go đọc theo luật Node (CSRF, cookie, audit,
// correlation, Bearer); probe ghi req.headers của đúng năm tên này.
var headerHoi = []string{"cookie", "x-xsrf-token", "user-agent", "x-correlation-id", "authorization"}

// docCorpusCookie kiểm dòng đầu rồi nhóm các dòng còn lại theo "loai".
func docCorpusCookie(t *testing.T) map[string][]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(duongCorpusCookie)
	if err != nil {
		t.Fatalf("đọc corpus: %v (sinh bằng: node scripts/probe/p-cookie.mjs --ghi)", err)
	}
	dong := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if dong[0] != dauCorpusCookie {
		t.Fatalf("dòng đầu corpus = %s\nmuốn %s", dong[0], dauCorpusCookie)
	}
	theoLoai := map[string][]json.RawMessage{}
	for i, d := range dong[1:] {
		var l struct {
			Loai string `json:"loai"`
		}
		if err := json.Unmarshal([]byte(d), &l); err != nil || l.Loai == "" {
			t.Fatalf("dòng %d không có loai: %v", i+2, err)
		}
		theoLoai[l.Loai] = append(theoLoai[l.Loai], json.RawMessage(d))
	}
	return theoLoai
}

// giaiChat giải một dòng corpus vào T, từ chối trường lạ (probe và test lệch
// nhau thì đỏ ngay).
func giaiChat[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("giải dòng corpus: %v\n%s", err, raw)
	}
	return v
}

type giaTriJS struct {
	Kieu string `json:"kieu"`
	JSON string `json:"json"`
}

type caHTTP struct {
	Loai    string            `json:"loai"`
	ID      string            `json:"id"`
	Tho     string            `json:"tho"`
	Headers map[string]string `json:"headers"`
	Parse   [][2]string       `json:"parse"`
	Cookies []cookieJS        `json:"cookies"`
}

// cookieJS là một cặp [tên, {kieu, json}] của req.cookies sau cookie-parser.
type cookieJS struct {
	Ten string
	Gia giaTriJS
}

func (c *cookieJS) UnmarshalJSON(b []byte) error {
	var cap2 []json.RawMessage
	if err := json.Unmarshal(b, &cap2); err != nil {
		return err
	}
	if len(cap2) != 2 {
		return fmt.Errorf("cookie phải là cặp [tên, giá trị], có %d phần tử", len(cap2))
	}
	if err := json.Unmarshal(cap2[0], &c.Ten); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(cap2[1]))
	dec.DisallowUnknownFields()
	return dec.Decode(&c.Gia)
}

// Sàn số dòng mỗi nhóm: corpus bị sinh thiếu thì đỏ, không xanh rỗng.
func TestCorpusCookie_DauVaPhienBan(t *testing.T) {
	c := docCorpusCookie(t)
	if len(c["phien-ban"]) != 1 {
		t.Fatalf("cần đúng 1 dòng phien-ban, có %d", len(c["phien-ban"]))
	}
	pb := giaiChat[struct {
		Loai         string `json:"loai"`
		CookieParser string `json:"cookieParser"`
		Cookie       string `json:"cookie"`
		Express      string `json:"express"`
	}](t, c["phien-ban"][0])
	if pb.CookieParser != "1.4.7" || pb.Cookie != "0.7.2" || pb.Express != "5.2.1" {
		t.Errorf("phiên bản thư viện = %+v, muốn cookie-parser 1.4.7, cookie 0.7.2, express 5.2.1", pb)
	}
	for loai, san := range map[string]int{"gop": 50, "http": 110, "dat": 25, "controller": 4, "than": 2} {
		if len(c[loai]) < san {
			t.Errorf("nhóm %s có %d dòng, sàn %d", loai, len(c[loai]), san)
		}
	}
}

// Các ca của Review Focus (3) phải có trong corpus: sinh lại mà rơi mất thì đỏ.
func TestCorpusCookie_PhuCaBien(t *testing.T) {
	co := map[string]bool{}
	for _, raw := range docCorpusCookie(t)["http"] {
		co[giaiChat[caHTTP](t, raw).ID] = true
	}
	for _, id := range []string{
		"refresh-trung-ten-dau-rong", "trung-ten-dau-rong", "trung-ten-hai-dong", "ten-khac-hoa",
		"nhay-kep", "nhay-kep-don", "pct-abc", "pct-hong-cuoi", "pct-surrogate", "pct-overlong",
		"pct-emoji", "byte-cao", "byte-cao-tron-pct", "byte-cao-truoc-pct-noi", "byte-cao-moi-byte",
		"hai-dong", "dong-rong-dau", "xsrf-hai-dong", "xsrf-dong-rong-dau", "ua-hai-dong",
		"cid-hai-dong", "auth-hai-dong", "j-chuoi", "j-mang", "j-doi-tuong-refresh", "j-pct",
		"khong-bang-truoc", "ten-rong", "mot-ky-tu",
	} {
		if !co[id] {
			t.Errorf("corpus thiếu ca %q", id)
		}
	}
}

// guiThoQuaServer gửi đúng byte tho tới server net/http thật và trả request
// mà handler nhận (đã Clone). Đi qua bộ đọc header của net/http như request
// thật: cắt OWS, giữ byte ≥ 0x80, gom dòng trùng tên.
func guiThoQuaServer(t *testing.T, srv *httptest.Server, nhan <-chan *http.Request, tho []byte) *http.Request {
	t.Helper()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("nối server: %v", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(tho); err != nil {
		t.Fatalf("ghi request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatalf("đọc response: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("net/http trả %d cho request Node nhận được", resp.StatusCode)
	}
	select {
	case r := <-nhan:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("handler không nhận request")
		return nil
	}
}

func serverGhiRequest(t *testing.T) (*httptest.Server, <-chan *http.Request) {
	t.Helper()
	nhan := make(chan *http.Request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nhan <- r.Clone(context.Background())
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv, nhan
}

// Request thô (byte) qua server net/http thật rồi HeaderNode, DocCookie phải
// ra đúng req.headers và cookie.parse của Node trên cùng byte. req.cookies của
// cookie-parser chỉ khác cookie.parse ở giá trị "j:<JSON>" (JSONCookies), và Go
// giữ chuỗi thô ở đó (ID-027).
func TestDocCookie_KhopNodeQuaServerThat(t *testing.T) {
	srv, nhan := serverGhiRequest(t)
	vangThem := []string{"XSRF-TOKEN", "refreshToken", "xsrf-token", "RefreshToken", "khong-co", ""}
	lechJ := 0
	for _, raw := range docCorpusCookie(t)["http"] {
		ca := giaiChat[caHTTP](t, raw)
		tho, err := base64.StdEncoding.DecodeString(ca.Tho)
		if err != nil {
			t.Fatalf("%s: base64: %v", ca.ID, err)
		}
		r := guiThoQuaServer(t, srv, nhan, tho)
		for _, h := range headerHoi {
			muon, coNode := ca.Headers[h]
			if got, ok := HeaderNode(r, h); ok != coNode || got != muon {
				t.Errorf("%s: HeaderNode(%q) = %q, %v; Node %q, %v", ca.ID, h, got, ok, muon, coNode)
			}
		}
		coTen := map[string]bool{}
		for _, p := range ca.Parse {
			coTen[p[0]] = true
			if got, ok := DocCookie(r, p[0]); !ok || got != p[1] {
				t.Errorf("%s: DocCookie(%q) = %q, %v; cookie.parse %q", ca.ID, p[0], got, ok, p[1])
			}
		}
		for _, ten := range vangThem {
			if coTen[ten] {
				continue
			}
			if got, ok := DocCookie(r, ten); ok {
				t.Errorf("%s: DocCookie(%q) = %q, true; Node không có cookie này", ca.ID, ten, got)
			}
		}
		for _, c := range ca.Cookies {
			i := slices.IndexFunc(ca.Parse, func(p [2]string) bool { return p[0] == c.Ten })
			if i < 0 {
				t.Errorf("%s: req.cookies có %q mà cookie.parse không có", ca.ID, c.Ten)
				continue
			}
			var s string
			if c.Gia.Kieu == "string" && json.Unmarshal([]byte(c.Gia.JSON), &s) == nil && s == ca.Parse[i][1] {
				continue
			}
			// JSONCookies đã đổi giá trị: chỉ được xảy ra với "j:" (ID-027).
			if !strings.HasPrefix(ca.Parse[i][1], "j:") {
				t.Errorf("%s: req.cookies[%q] = %s %s khác cookie.parse %q mà không phải j:", ca.ID, c.Ten, c.Gia.Kieu, c.Gia.JSON, ca.Parse[i][1])
			}
			lechJ++
		}
	}
	if lechJ == 0 {
		t.Error("corpus không còn ca j: nào mà cookie-parser đổi giá trị (ID-027 mất phép kiểm)")
	}
}

// tuyChonExpress là options đưa vào res.cookie / res.clearCookie của Express.
type tuyChonExpress struct {
	MaxAge   *int64 `json:"maxAge"`
	Path     string `json:"path"`
	HttpOnly bool   `json:"httpOnly"`
	Secure   bool   `json:"secure"`
	SameSite string `json:"sameSite"`
}

// sameSiteGo đổi chữ Nest truyền cho Express ('lax', 'strict', 'none') sang
// giá trị TuyChonCookie nhận.
func sameSiteGo(t *testing.T, s string) string {
	t.Helper()
	v, ok := map[string]string{"": "", "lax": "Lax", "strict": "Strict", "none": "None"}[s]
	if !ok {
		t.Fatalf("sameSite lạ trong corpus: %q", s)
	}
	return v
}

// DatCookie, XoaCookie = res.cookie, res.clearCookie của Express 5.2.1 +
// cookie@0.7.2: thứ tự thuộc tính, Max-Age = floor(ms/1000), Expires =
// toUTCString(now + ms), encodeURIComponent, Path mặc định "/", clearCookie bỏ
// Max-Age.
func TestDatCookie_KhopExpress(t *testing.T) {
	type caDat struct {
		Loai      string         `json:"loai"`
		ID        string         `json:"id"`
		Ten       string         `json:"ten"`
		GiaTri    string         `json:"giaTri"`
		TuyChon   tuyChonExpress `json:"tuyChon"`
		Xoa       bool           `json:"xoa"`
		NowMs     int64          `json:"nowMs"`
		SetCookie string         `json:"setCookie"`
	}
	for _, raw := range docCorpusCookie(t)["dat"] {
		ca := giaiChat[caDat](t, raw)
		tc := TuyChonCookie{
			Path:     ca.TuyChon.Path,
			HttpOnly: ca.TuyChon.HttpOnly,
			Secure:   ca.TuyChon.Secure,
			SameSite: sameSiteGo(t, ca.TuyChon.SameSite),
		}
		if ca.TuyChon.MaxAge != nil {
			tc.MaxAgeMs = *ca.TuyChon.MaxAge
		}
		w := httptest.NewRecorder()
		if ca.Xoa {
			XoaCookie(w, ca.Ten, tc)
		} else {
			DatCookie(w, ca.Ten, ca.GiaTri, tc, time.UnixMilli(ca.NowMs))
		}
		if got := w.Header().Values("Set-Cookie"); !slices.Equal(got, []string{ca.SetCookie}) {
			t.Errorf("%s:\n Go      %q\n Express %q", ca.ID, got, ca.SetCookie)
		}
	}
}

// AuthController thật (refreshTokens, logout) ở development và production:
// refreshToken rồi XSRF-TOKEN, mỗi cookie một lần Date.now() (mốc probe cách
// nhau qua ranh giới giây nên hai Expires khác nhau). Tuỳ chọn Go dưới đây là
// đúng tuỳ chọn hợp đồng 2a giao cho handler của Task 9 và cho PhatCSRF,
// XoaCSRF.
func TestDatCookie_KhopAuthControllerNest(t *testing.T) {
	type caCtl struct {
		Loai      string   `json:"loai"`
		ID        string   `json:"id"`
		NodeEnv   string   `json:"nodeEnv"`
		GiaTri    string   `json:"giaTri"`
		Xsrf      string   `json:"xsrf"`
		DocDongHo []int64  `json:"docDongHo"`
		SetCookie []string `json:"setCookie"`
	}
	for _, raw := range docCorpusCookie(t)["controller"] {
		ca := giaiChat[caCtl](t, raw)
		secure := ca.NodeEnv == "production"
		w := httptest.NewRecorder()
		switch {
		case strings.HasPrefix(ca.ID, "refresh-"):
			if len(ca.DocDongHo) != 2 {
				t.Fatalf("%s: Nest đọc Date.now() %d lần, muốn 2 (mỗi res.cookie một lần)", ca.ID, len(ca.DocDongHo))
			}
			DatCookie(w, "refreshToken", ca.GiaTri, TuyChonCookie{MaxAgeMs: 604800000, Path: "/api/v1/auth/refresh", HttpOnly: true, Secure: secure, SameSite: "Lax"}, time.UnixMilli(ca.DocDongHo[0]))
			DatCookie(w, "XSRF-TOKEN", ca.Xsrf, TuyChonCookie{MaxAgeMs: 604800000, Path: "/", Secure: secure, SameSite: "Strict"}, time.UnixMilli(ca.DocDongHo[1]))
		case strings.HasPrefix(ca.ID, "logout-"):
			if len(ca.DocDongHo) != 0 {
				t.Fatalf("%s: logout đọc Date.now() %d lần, muốn 0", ca.ID, len(ca.DocDongHo))
			}
			XoaCookie(w, "refreshToken", TuyChonCookie{Path: "/api/v1/auth/refresh", HttpOnly: true, Secure: secure, SameSite: "Lax"})
			XoaCookie(w, "XSRF-TOKEN", TuyChonCookie{Path: "/"})
		default:
			t.Fatalf("ca controller lạ: %s", ca.ID)
		}
		if got := w.Header().Values("Set-Cookie"); !slices.Equal(got, ca.SetCookie) {
			t.Errorf("%s:\n Go   %q\n Nest %q", ca.ID, got, ca.SetCookie)
		}
	}
}

func TestDatCookie_SameSiteLa_Panic(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("SameSite \"lax\" (chữ thường) phải panic: Go chỉ nhận hằng đúng chữ (cookie@0.7.2 toLowerCase nên nhận 'lax' — Go chặt hơn do chọn API)")
		}
	}()
	DatCookie(httptest.NewRecorder(), "a", "b", TuyChonCookie{SameSite: "lax"}, time.UnixMilli(0))
}
