package middleware

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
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
	soHttp, soGop := 0, 0
	for sc.Scan() {
		var d struct {
			Loai    string            `json:"loai"`
			ID      string            `json:"id"`
			Ten     string            `json:"ten"`
			Dong    []string          `json:"dong"`
			Ra      string            `json:"ra"`
			Tho     string            `json:"tho"`
			Headers map[string]string `json:"headers"`
		}
		if json.Unmarshal(sc.Bytes(), &d) != nil {
			continue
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
		echo, ctx := chay(r)
		if muon == "" {
			if !reReqUUID.MatchString(ctx) || echo != ctx {
				t.Errorf("%s: rỗng ⇒ ctx=%q echo=%q, muốn req-<uuid v4>", d.ID, ctx, echo)
			}
			continue
		}
		if ctx != muon || echo != muon {
			t.Errorf("%s: ctx=%q echo=%q, Node %q", d.ID, ctx, echo, muon)
		}
	}
	if soHttp < 4 || soGop < 2 {
		t.Fatalf("corpus quá ít ca: http=%d gop=%d", soHttp, soGop)
	}
}

func TestCorrelationID_CaTay(t *testing.T) {
	// Byte 0xE9 thô: Node đọc latin1 thành "é", echo ghi UTF-8 C3 A9
	// (do-cid-node.out: ["req-é"] ⇒ 582d…2d c3a9 khi đọc lại bằng latin1).
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header["X-Correlation-Id"] = []string{"req-\xe9"}
	echo, ctx := chay(r)
	if ctx != "req-é" || echo != "req-\xc3\xa9" {
		t.Errorf("E9: ctx=%q echo=%x", ctx, echo)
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
