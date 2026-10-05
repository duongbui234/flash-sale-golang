package authn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// Double-submit: cookie XSRF-TOKEN phải khớp header X-XSRF-TOKEN, độ dài
// UTF-16 rồi byte, so sánh constant-time (csrf.service.ts dùng
// crypto.timingSafeEqual).
func TestCSRFMatch(t *testing.T) {
	emoji := string(rune(0x1F600))
	tests := []struct {
		name           string
		cookie, header string
		want           bool
	}{
		{"khớp", "abc123", "abc123", true},
		{"lệch", "abc123", "abc124", false},
		{"cookie rỗng", "", "abc123", false},
		{"header rỗng", "abc123", "", false},
		{"cả hai rỗng", "", "", false},
		{"khác độ dài", "abc", "abcd", false},
		{"ký tự 2 byte khớp", "é", "é", true},
		{"cùng 2 byte, UTF-16 1 và 2", "é", "ab", false},
		{"ngoài BMP khớp", emoji, emoji, true},
		{"cùng UTF-16 2, byte 4 và 2", emoji, "ab", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := csrfMatch(tc.cookie, tc.header); got != tc.want {
				t.Errorf("csrfMatch(%q,%q) = %v, want %v", tc.cookie, tc.header, got, tc.want)
			}
		})
	}
}

// .length của chuỗi JS: ký tự ngoài BMP là một cặp surrogate, tính 2.
func TestDoDaiUTF16(t *testing.T) {
	for _, tc := range []struct {
		s    string
		muon int
	}{
		{"", 0}, {"abc", 3}, {"é", 1}, {"Ã©", 2}, {string(rune(0x1F600)), 2}, {"a" + string(rune(0x1F600)) + "é", 4},
		{string(rune(0xFFFF)), 1}, {string(rune(0x10000)), 2},
	} {
		if got := doDaiUTF16(tc.s); got != tc.muon {
			t.Errorf("doDaiUTF16(%q) = %d, muốn %d", tc.s, got, tc.muon)
		}
	}
}

// GET/HEAD/OPTIONS đi qua không cần CSRF (csrf.guard.ts).
func TestCSRFRequired(t *testing.T) {
	safe := []string{"GET", "HEAD", "OPTIONS"}
	for _, m := range safe {
		if csrfRequired(m) {
			t.Errorf("%s không được yêu cầu CSRF", m)
		}
	}
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if !csrfRequired(m) {
			t.Errorf("%s phải yêu cầu CSRF", m)
		}
	}
}

// Test HTTP-level của Verifier.CSRF() — thuần, không cần Redis (CSRF() không
// đụng tới v.secret/v.rdb) nên dùng &Verifier{} giá trị zero là đủ.
func TestCSRF_Middleware(t *testing.T) {
	v := &Verifier{}
	okCalled := false
	h := v.CSRF()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	run := func(method string, cookie, header *string) *httptest.ResponseRecorder {
		okCalled = false
		r := httptest.NewRequest(method, "/x", nil)
		if cookie != nil {
			r.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: *cookie})
		}
		if header != nil {
			r.Header.Set(CSRFHeaderName, *header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	str := func(s string) *string { return &s }

	t.Run("GET bỏ qua CSRF dù không có cookie/header", func(t *testing.T) {
		rec := run(http.MethodGet, nil, nil)
		if rec.Code != http.StatusOK || !okCalled {
			t.Fatalf("GET phải qua được, status=%d okCalled=%v", rec.Code, okCalled)
		}
	})

	t.Run("POST cookie khớp header thì qua", func(t *testing.T) {
		rec := run(http.MethodPost, str("tok"), str("tok"))
		if rec.Code != http.StatusOK || !okCalled {
			t.Fatalf("POST cookie=header phải qua được, status=%d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST cookie lệch header thì 403", func(t *testing.T) {
		rec := run(http.MethodPost, str("tok1"), str("tok2"))
		if rec.Code != http.StatusForbidden || okCalled {
			t.Fatalf("POST cookie!=header phải 403 và KHÔNG gọi handler, status=%d okCalled=%v", rec.Code, okCalled)
		}
		// R-34: message này user-visible (FE render qua toast.error cho mọi lỗi
		// không phải 401 — interceptors.ts) nên PHẢI khớp nguyên văn
		// csrf.guard.ts:33 (corpus khoá MsgCSRF: TestMsgCSRF_KhopGuardNest).
		if bodyMsg(t, rec) != MsgCSRF {
			t.Errorf("msg = %q, muốn %q", bodyMsg(t, rec), MsgCSRF)
		}
	})

	t.Run("POST thiếu cookie thì 403", func(t *testing.T) {
		rec := run(http.MethodPost, nil, str("tok"))
		if rec.Code != http.StatusForbidden || okCalled {
			t.Fatalf("POST thiếu cookie phải 403, status=%d", rec.Code)
		}
	})

	t.Run("POST thiếu header thì 403", func(t *testing.T) {
		rec := run(http.MethodPost, str("tok"), nil)
		if rec.Code != http.StatusForbidden || okCalled {
			t.Fatalf("POST thiếu header phải 403, status=%d", rec.Code)
		}
	})
}

// testdata/csrf-node.jsonl do scripts/probe/p-csrf.mjs sinh (Node v24.15,
// cookie-parser 1.4.7, CsrfGuard + CsrfService của dist Nest, Express 5.2.1;
// chạy offline). Sinh lại:
//
//	node scripts/probe/p-csrf.mjs --ghi
const duongCorpusCSRF = "testdata/csrf-node.jsonl"

const dauCorpusCSRF = `{"_dau":{"node":"v24.15.0","script":"scripts/probe/p-csrf.mjs","ghiChu":"Sinh từ Node — KHÔNG sửa tay"}}`

type ketQuaGuard struct {
	Qua    bool   `json:"qua"`
	Status int    `json:"status,omitempty"`
	Msg    string `json:"msg,omitempty"`
}

type caCSRF struct {
	Loai   string      `json:"loai"`
	ID     string      `json:"id"`
	Lop    string      `json:"lop"`
	Tho    string      `json:"tho"`
	Nest   ketQuaGuard `json:"nest"`
	KhongJ ketQuaGuard `json:"khongJ"`
}

// docCorpusCSRF kiểm dòng đầu rồi nhóm các dòng còn lại theo "loai".
func docCorpusCSRF(t *testing.T) map[string][]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(duongCorpusCSRF)
	if err != nil {
		t.Fatalf("đọc corpus: %v (sinh bằng: node scripts/probe/p-csrf.mjs --ghi)", err)
	}
	dong := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if dong[0] != dauCorpusCSRF {
		t.Fatalf("dòng đầu corpus = %s\nmuốn %s", dong[0], dauCorpusCSRF)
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

// giaiChatCSRF giải một dòng corpus vào T, từ chối trường lạ.
func giaiChatCSRF[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("giải dòng corpus: %v\n%s", err, raw)
	}
	return v
}

// Sàn số ca: m4 đủ 16 ca của KS2 M4 §1.4 (ca 17 là JWT, không phải CSRF);
// năm lớp lệch của CS-C5 (a–e) và lớp byte ≥ 0x80 trộn %XX đều có ca.
func TestCorpusCSRF_DauVaPhuLop(t *testing.T) {
	c := docCorpusCSRF(t)
	pb := giaiChatCSRF[struct {
		Loai         string `json:"loai"`
		CookieParser string `json:"cookieParser"`
		Cookie       string `json:"cookie"`
		Express      string `json:"express"`
	}](t, c["phien-ban"][0])
	if pb.CookieParser != "1.4.7" || pb.Cookie != "0.7.2" || pb.Express != "5.2.1" {
		t.Errorf("phiên bản thư viện = %+v", pb)
	}
	theoLop := map[string]int{}
	for _, raw := range c["ca"] {
		theoLop[giaiChatCSRF[caCSRF](t, raw).Lop]++
	}
	if theoLop["m4"] != 16 {
		t.Errorf("lớp m4 có %d ca, muốn 16", theoLop["m4"])
	}
	for _, lop := range []string{"a", "b", "c", "d", "e", "byte-cao", "khac"} {
		if theoLop[lop] < 3 {
			t.Errorf("lớp %s có %d ca, sàn 3", lop, theoLop[lop])
		}
	}
	if len(c["phat"]) < 3 || len(c["xoa"]) < 2 {
		t.Errorf("phat %d dòng, xoa %d dòng; sàn 3 và 2", len(c["phat"]), len(c["xoa"]))
	}
}

// Request thô (byte) qua server net/http thật rồi Verifier.CSRF() phải ra đúng
// kết quả CsrfGuard của Nest khi bỏ JSONCookies (khongJ). Nest có JSONCookies
// (nest) chỉ khác khongJ ở ca cookie XSRF-TOKEN dạng "j:<JSON>" (ID-027).
func TestCSRF_KhopNodeQuaServerThat(t *testing.T) {
	v := &Verifier{}
	h := v.CSRF()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	nhan := make(chan *http.Request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nhan <- r.Clone(context.Background())
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	lechJ := 0
	for _, raw := range docCorpusCSRF(t)["ca"] {
		ca := giaiChatCSRF[caCSRF](t, raw)
		tho, err := base64.StdEncoding.DecodeString(ca.Tho)
		if err != nil {
			t.Fatalf("%s: base64: %v", ca.ID, err)
		}
		got := guiCSRFQuaServer(t, srv, tho)
		var r *http.Request
		select {
		case r = <-nhan:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: handler không nhận request", ca.ID)
		}
		if got != ca.KhongJ {
			t.Errorf("%s (lớp %s): Go %+v, Nest bỏ JSONCookies %+v (Nest %+v)", ca.ID, ca.Lop, got, ca.KhongJ, ca.Nest)
		}
		if ca.Nest != ca.KhongJ {
			lechJ++
			if c, _ := httpx.DocCookie(r, CSRFCookieName); !strings.HasPrefix(c, "j:") {
				t.Errorf("%s: Nest %+v khác khongJ %+v mà cookie %q không phải j: (ngoài ID-027)", ca.ID, ca.Nest, ca.KhongJ, c)
			}
		}
	}
	if lechJ == 0 {
		t.Error("corpus không còn ca j: nào làm Nest khác Go (ID-027 mất phép kiểm)")
	}
}

// guiCSRFQuaServer gửi đúng byte tho và đọc kết quả của Verifier.CSRF():
// 204 ⇒ qua; 403 ⇒ msg của envelope.
func guiCSRFQuaServer(t *testing.T, srv *httptest.Server, tho []byte) ketQuaGuard {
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
	method := string(tho[:bytes.IndexByte(tho, ' ')])
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: method})
	if err != nil {
		t.Fatalf("đọc response: %v", err)
	}
	defer resp.Body.Close()
	than, _ := io.ReadAll(resp.Body)
	switch resp.StatusCode {
	case http.StatusNoContent:
		return ketQuaGuard{Qua: true}
	case http.StatusForbidden:
		var env struct {
			Msg string `json:"msg"`
		}
		if err := json.Unmarshal(than, &env); err != nil {
			t.Fatalf("thân 403 không phải envelope: %s", than)
		}
		return ketQuaGuard{Status: resp.StatusCode, Msg: env.Msg}
	default:
		t.Fatalf("status lạ %d: %s", resp.StatusCode, than)
		return ketQuaGuard{}
	}
}

// MsgCSRF = message của ForbiddenException mà CsrfGuard thật ném (mọi ca 403
// của corpus), không gõ lại từ code Nest.
func TestMsgCSRF_KhopGuardNest(t *testing.T) {
	so := 0
	for _, raw := range docCorpusCSRF(t)["ca"] {
		ca := giaiChatCSRF[caCSRF](t, raw)
		for _, kq := range []ketQuaGuard{ca.Nest, ca.KhongJ} {
			if kq.Qua {
				continue
			}
			so++
			if kq.Status != http.StatusForbidden || kq.Msg != MsgCSRF {
				t.Errorf("%s: Nest %d %q, Go MsgCSRF %q", ca.ID, kq.Status, kq.Msg, MsgCSRF)
			}
		}
	}
	if so == 0 {
		t.Fatal("corpus không có ca 403 nào")
	}
}

// PhatCSRF = CsrfService.issueToken thật (randomBytes và Date.now cố định ở
// probe): dev và production, cùng giá trị token.
func TestPhatCSRF_KhopCsrfService(t *testing.T) {
	type caPhat struct {
		Loai      string   `json:"loai"`
		NodeEnv   string   `json:"nodeEnv"`
		NowMs     int64    `json:"nowMs"`
		Token     string   `json:"token"`
		SetCookie []string `json:"setCookie"`
	}
	for _, raw := range docCorpusCSRF(t)["phat"] {
		ca := giaiChatCSRF[caPhat](t, raw)
		w := httptest.NewRecorder()
		goi := 0
		PhatCSRF(w, ca.NodeEnv == "production", time.UnixMilli(ca.NowMs), func() string { goi++; return ca.Token })
		if goi != 1 {
			t.Errorf("%s: sinh gọi %d lần, muốn 1", ca.NodeEnv, goi)
		}
		if got := w.Header().Values("Set-Cookie"); !slices.Equal(got, ca.SetCookie) {
			t.Errorf("%s @%d:\n Go   %q\n Nest %q", ca.NodeEnv, ca.NowMs, got, ca.SetCookie)
		}
	}
}

// sinh nil ⇒ Hex32NgauNhien: 64 hex chữ thường, mỗi lần một giá trị.
func TestPhatCSRF_SinhNil_Hex32(t *testing.T) {
	mau := regexp.MustCompile(`^XSRF-TOKEN=([0-9a-f]{64}); Max-Age=604800; Path=/; Expires=Thu, 08 Jan 1970 00:00:00 GMT; SameSite=Strict$`)
	var tok []string
	for range 2 {
		w := httptest.NewRecorder()
		PhatCSRF(w, false, time.UnixMilli(0), nil)
		sc := w.Header().Values("Set-Cookie")
		if len(sc) != 1 || !mau.MatchString(sc[0]) {
			t.Fatalf("Set-Cookie = %q, muốn khớp %s", sc, mau)
		}
		tok = append(tok, mau.FindStringSubmatch(sc[0])[1])
	}
	if tok[0] == tok[1] {
		t.Error("hai lần PhatCSRF ra cùng token")
	}
}

// XoaCSRF = CsrfService.clearToken thật: dev và production đều không Secure,
// không SameSite.
func TestXoaCSRF_KhopCsrfService(t *testing.T) {
	type caXoa struct {
		Loai      string   `json:"loai"`
		NodeEnv   string   `json:"nodeEnv"`
		SetCookie []string `json:"setCookie"`
	}
	for _, raw := range docCorpusCSRF(t)["xoa"] {
		ca := giaiChatCSRF[caXoa](t, raw)
		w := httptest.NewRecorder()
		XoaCSRF(w)
		if got := w.Header().Values("Set-Cookie"); !slices.Equal(got, ca.SetCookie) {
			t.Errorf("%s:\n Go   %q\n Nest %q", ca.NodeEnv, got, ca.SetCookie)
		}
	}
}
