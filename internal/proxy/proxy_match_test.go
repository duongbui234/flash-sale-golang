package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// diffCall là một lần proxy gọi Differ: Compare, hoặc BoQuaSample
// (boQuaSample = true, nest và goResp nil).
type diffCall struct {
	rule         Rule
	req          *http.Request
	nest, goResp *Captured
	boQuaSample  bool
}

// fakeDiffer ghi lại mọi lời gọi Compare và BoQuaSample vào channel để test
// đọc ra.
type fakeDiffer struct{ calls chan diffCall }

func newFakeDiffer() *fakeDiffer { return &fakeDiffer{calls: make(chan diffCall, 16)} }

func (f *fakeDiffer) Compare(rule Rule, req *http.Request, nest, goResp *Captured) {
	f.calls <- diffCall{rule: rule, req: req, nest: nest, goResp: goResp}
}

func (f *fakeDiffer) BoQuaSample(rule Rule, req *http.Request) {
	f.calls <- diffCall{rule: rule, req: req, boQuaSample: true}
}

// cho đợi một lời gọi Differ (Compare hay BoQuaSample), tối đa 2s.
func (f *fakeDiffer) cho(t *testing.T) diffCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("Differ không được gọi (Compare hay BoQuaSample) trong 2s")
		return diffCall{}
	}
}

// shadowProxy dựng proxy trỏ tới hai upstream thật với bảng routes cho
// trước và differ giả; trả proxy, differ và upstream Go.
func shadowProxy(t *testing.T, routes string) (*Proxy, *fakeDiffer, *recordingUpstream) {
	t.Helper()
	nest := httptest.NewServer(newRecordingUpstream(`{"from":"nest"}`).handler())
	t.Cleanup(nest.Close)
	goUp := newRecordingUpstream(`{"from":"go"}`)
	goSrv := httptest.NewServer(goUp.handler())
	t.Cleanup(goSrv.Close)
	d := newFakeDiffer()
	p, err := New(tableWithMode(t, routes), nest.URL, goSrv.URL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p, d, goUp
}

// TestProxy_HEADToiRouteShadow_DuocMirror (P5): HEAD tới route có rule GET
// mode shadow thì được mirror, bản mirror giữ method HEAD, và differ nhận
// mẫu của rule GET.
func TestProxy_HEADToiRouteShadow_DuocMirror(t *testing.T) {
	p, d, goUp := shadowProxy(t, `- match: "GET /api/v1/products"
  mode: shadow
- match: "*"
  mode: nest
`)
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodHead, "/api/v1/products", nil))

	select {
	case r := <-goUp.seen:
		if r.Method != http.MethodHead {
			t.Errorf("mirror có method %s, muốn HEAD", r.Method)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("HEAD tới route shadow không được mirror trong 2s")
	}
	if c := d.cho(t); c.rule.Match != "GET /api/v1/products" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products", c.rule.Match)
	}
}

// TestProxy_TruyenMauRuleChoDiffer (P6): differ nhận MẪU của rule khớp
// (Rule.Match), không phải URL cụ thể, để báo cáo đếm được theo route.
func TestProxy_TruyenMauRuleChoDiffer(t *testing.T) {
	p, d, _ := shadowProxy(t, `- match: "GET /api/v1/products/{id}"
  mode: shadow
- match: "*"
  mode: nest
`)
	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/products/7c9e6679?x=1", nil))

	c := d.cho(t)
	if c.rule.Match != "GET /api/v1/products/{id}" {
		t.Errorf("differ nhận rule %q, muốn GET /api/v1/products/{id}", c.rule.Match)
	}
	if got := c.req.URL.RequestURI(); got != "/api/v1/products/7c9e6679?x=1" {
		t.Errorf("differ nhận request %q, muốn /api/v1/products/7c9e6679?x=1", got)
	}
}

// TestProxy_TruyenRuleDaKhopChoDiffer (spec §11.5): differ nhận NGUYÊN Rule
// đã khớp lúc request tới, kể cả Spec. Proxy không tra lại bảng trong
// goroutine mirror, nên một lần Reload (SIGHUP) chen vào giữa lúc khớp rule
// và lúc so cũng không làm differ đọc nhầm Spec của bảng mới.
func TestProxy_TruyenRuleDaKhopChoDiffer(t *testing.T) {
	nest := httptest.NewServer(newRecordingUpstream(`{"from":"nest"}`).handler())
	t.Cleanup(nest.Close)
	choReload := make(chan struct{})
	goSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-choReload
		_, _ = w.Write([]byte(`{"from":"go"}`))
	}))
	t.Cleanup(goSrv.Close)
	tbl := tableWithMode(t, `- match: "GET /api/v1/x/{id}"
  mode: shadow
  volatile: [data.cu]
`)
	d := newFakeDiffer()
	p, err := New(tbl, nest.URL, goSrv.URL, testMirrorSecret, d, silentLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	daKhop := tbl.Match(http.MethodGet, "/api/v1/x/7")

	p.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/x/7", nil))
	if err := tbl.Reload(writeTemp(t, `- match: "GET /api/v1/x/{id}"
  mode: shadow
  volatile: [data.moi]
`)); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	close(choReload)

	c := d.cho(t)
	if c.rule != daKhop {
		t.Errorf("differ nhận rule %+v, muốn đúng rule đã khớp %+v", c.rule, daKhop)
	}
	if c.rule.Spec == nil || !c.rule.Spec.Volatile["data.cu"] || c.rule.Spec.Volatile["data.moi"] {
		t.Errorf("differ nhận Spec %+v, muốn Spec của bảng lúc khớp (volatile data.cu)", c.rule.Spec)
	}
}
