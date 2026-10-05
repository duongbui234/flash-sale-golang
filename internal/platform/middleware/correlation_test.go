package middleware

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

var reReqUUID = regexp.MustCompile(`^req-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// chay đưa request qua CorrelationID, trả header echo (byte thô) và giá trị context.
func chay(r *http.Request) (echo, ctx string) {
	w := httptest.NewRecorder()
	CorrelationID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx = CorrelationIDFrom(r.Context())
	})).ServeHTTP(w, r)
	return w.Header().Get("X-Correlation-ID"), ctx
}

// Oracle: correlation-id.middleware.ts:10-13 chạy trên Node v24 (spec SP2 §18
// mục 8): req.headers['x-correlation-id'] đọc latin1, nhiều dòng nối ", ";
// rỗng/vắng ⇒ "req-<uuid>". Corpus cookie-node.jsonl sinh từ Node thật.
func TestCorrelationID_KhopCorpusNode(t *testing.T) {
	f, err := os.Open("../httpx/testdata/cookie-node.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	soHttp, soGop, dong := 0, 0, 0
	for sc.Scan() {
		dong++
		var d struct {
			Loai    string            `json:"loai"`
			ID      string            `json:"id"`
			Ten     string            `json:"ten"`
			Dong    []string          `json:"dong"`
			Ra      string            `json:"ra"`
			Tho     string            `json:"tho"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("cookie-node.jsonl dòng %d hỏng: %v", dong, err)
		}
		var r *http.Request
		var muon string
		switch {
		case d.Loai == "http" && d.Headers != nil:
			if _, co := d.Headers["x-correlation-id"]; !co {
				continue
			}
			raw, err := base64.StdEncoding.DecodeString(d.Tho)
			if err != nil {
				t.Fatal(err)
			}
			r, err = http.ReadRequest(bufio.NewReader(bytes.NewReader(raw)))
			if err != nil {
				t.Fatalf("%s: %v", d.ID, err)
			}
			muon = d.Headers["x-correlation-id"]
			soHttp++
		case d.Loai == "gop" && strings.EqualFold(d.Ten, "X-Correlation-ID"):
			r = httptest.NewRequest(http.MethodPost, "/p", nil)
			r.Header["X-Correlation-Id"] = d.Dong
			muon = d.Ra
			soGop++
		default:
			continue
		}
		ten := d.ID
		if ten == "" {
			ten = fmt.Sprintf("gop %q", d.Dong)
		}
		// Corpus chỉ có giá trị Node ĐỌC (context); byte echo trên dây do
		// TestCorrelationID_EchoTrenDayKhopNest khoá.
		_, ctx := chay(r)
		if muon == "" {
			if !reReqUUID.MatchString(ctx) {
				t.Errorf("%s: rỗng ⇒ ctx=%q, muốn req-<uuid v4>", ten, ctx)
			}
			continue
		}
		if ctx != muon {
			t.Errorf("%s: ctx=%q, Node %q", ten, ctx, muon)
		}
	}
	if soHttp < 4 || soGop < 2 {
		t.Fatalf("corpus quá ít ca: http=%d gop=%d", soHttp, soGop)
	}
}

func TestCorrelationID_CaTay(t *testing.T) {
	// Byte E9 thô: Node đọc latin1 thành "é" (context UTF-8); echo giữ byte E9.
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header["X-Correlation-Id"] = []string{"req-\xe9"}
	echo, ctx := chay(r)
	if ctx != "req-é" || echo != "req-\xe9" {
		t.Errorf("E9: ctx=%q echo=%x", ctx, echo)
	}
	// Một dòng rỗng ⇒ falsy ⇒ req-<uuid>; echo bằng ctx.
	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header["X-Correlation-Id"] = []string{""}
	echo, ctx = chay(r)
	if !reReqUUID.MatchString(ctx) || echo != ctx {
		t.Errorf("một dòng rỗng: ctx=%q echo=%q", ctx, echo)
	}
	// Hai dòng rỗng ⇒ ", " truthy, dùng làm id như Nest.
	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header["X-Correlation-Id"] = []string{"", ""}
	echo, ctx = chay(r)
	if ctx != ", " || echo != ", " {
		t.Errorf("hai dòng rỗng: ctx=%q echo=%q", ctx, echo)
	}
	// Vắng.
	echo, ctx = chay(httptest.NewRequest(http.MethodGet, "/", nil))
	if !reReqUUID.MatchString(ctx) || echo != ctx {
		t.Errorf("vắng: ctx=%q echo=%q", ctx, echo)
	}
}

// Oracle echo: cid-echo-nest.jsonl do scripts/probe/p-cid-echo.mjs sinh từ
// NestFactory offline (CorrelationIdMiddleware + HttpExceptionFilter thật,
// Express 5.2.1) — byte Nest ghi trên dây ở 200, 401, 404. So byte header thô
// của server Go thật với corpus.
func TestCorrelationID_EchoTrenDayKhopNest(t *testing.T) {
	f, err := os.Open("testdata/cid-echo-nest.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	if !sc.Scan() {
		t.Fatal("corpus rỗng")
	}
	var dau struct {
		Dau struct{ Node, Script string } `json:"_dau"`
	}
	if err := json.Unmarshal(sc.Bytes(), &dau); err != nil || dau.Dau.Node != "v24.15.0" || dau.Dau.Script != "scripts/probe/p-cid-echo.mjs" {
		t.Fatalf("dòng _dau sai: %s (%v)", sc.Bytes(), err)
	}
	srv := httptest.NewServer(CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))
	defer srv.Close()
	so, dong := 0, 1
	for sc.Scan() {
		dong++
		var d struct {
			ID      string   `json:"id"`
			Duong   string   `json:"duong"`
			DongTho []string `json:"dongTho"`
			Dang    string   `json:"dang"`
			EchoHex string   `json:"echoHex"`
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			t.Fatalf("corpus dòng %d hỏng: %v", dong, err)
		}
		var rq bytes.Buffer
		rq.WriteString("GET /p HTTP/1.1\r\nHost: x\r\nConnection: close\r\n")
		for _, h := range d.DongTho {
			b, err := hex.DecodeString(h)
			if err != nil {
				t.Fatal(err)
			}
			rq.WriteString("X-Correlation-ID: ")
			rq.Write(b)
			rq.WriteString("\r\n")
		}
		rq.WriteString("\r\n")
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write(rq.Bytes()); err != nil {
			t.Fatalf("%s/%s: ghi request: %v", d.ID, d.Duong, err)
		}
		// Byte thô trên dây, đọc thẳng net.Conn (không qua client Go): khoảng
		// trắng cuối giá trị nếu thiếu là do server net/http cắt khi GHI.
		raw, err := io.ReadAll(c)
		c.Close()
		if err != nil {
			t.Fatal(err)
		}
		het := bytes.Index(raw, []byte("\r\n\r\n"))
		if het < 0 {
			t.Fatalf("%s/%s: response không có dòng trống kết thúc header (%d byte): %q", d.ID, d.Duong, len(raw), raw)
		}
		var got []string
		for _, l := range bytes.Split(raw[:het], []byte("\r\n"))[1:] {
			if k, v, ok := bytes.Cut(l, []byte(":")); ok && strings.EqualFold(string(k), "X-Correlation-ID") {
				got = append(got, strings.TrimPrefix(string(v), " "))
			}
		}
		if len(got) != 1 {
			t.Fatalf("%s/%s: %d dòng echo", d.ID, d.Duong, len(got))
		}
		if d.Dang == "req-uuid" {
			if !reReqUUID.MatchString(got[0]) {
				t.Errorf("%s/%s: echo %q, muốn req-<uuid v4>", d.ID, d.Duong, got[0])
			}
		} else {
			nest, err := hex.DecodeString(d.EchoHex)
			if err != nil {
				t.Fatal(err)
			}
			// net/http luôn cắt khoảng trắng đầu/cuối giá trị khi ghi header
			// (Node giữ nguyên): hai dòng rỗng ⇒ Nest ", " trên dây, Go ","
			// (ID-032; OWS không mang nghĩa theo RFC 9110 §5.5). Chỉ ca
			// hai-dong-rong được cắt OWS cuối; ca khác mà phép cắt đổi giá
			// trị Nest ⇒ đỏ (corpus đổi, phải xét lại ID-032).
			muon := string(nest)
			if cat := strings.TrimRight(muon, " \t"); d.ID == "hai-dong-rong" {
				muon = cat
			} else if cat != muon {
				t.Errorf("%s/%s: echo Nest %x có OWS cuối — chỉ ca hai-dong-rong được cắt (ID-032)", d.ID, d.Duong, nest)
			}
			if got[0] != muon {
				t.Errorf("%s/%s: echo %x, Nest %x (cắt OWS cuối chỉ ở hai-dong-rong)", d.ID, d.Duong, got[0], muon)
			}
		}
		so++
	}
	if so != 18 {
		t.Fatalf("số ca = %d, muốn 18", so)
	}
}
