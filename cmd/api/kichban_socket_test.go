// cmd/api/kichban_socket_test.go
//
// Bộ kịch bản socket.io-client thật của frontend chạy y nguyên với máy chủ Nest rồi máy chủ Go,
// qua proxy thật (SP6 lát 3, spec §8 mục 4 và 5). Bốn lượt = {máy chủ Nest, Go} × {bên phát
// Nest, Go}, nên cũng là bằng chứng hai chiều: client nối Go nhận sự kiện Nest phát và ngược
// lại, đăng xuất ở bên này ngắt socket ở bên kia.
package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/authn"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

// khacCoY: ca mà Go cố ý khác Nest, và mã trong docs/intentional-diffs.md.
var khacCoY = map[string]string{
	"http-polling":     "ID-064",
	"eio-3":            "ID-064",
	"su-kien-nhi-phan": "ID-068",
}

// redisTam đọc SOCKET_SONG_REDIS=<host:cổng>. Kênh của adapter không theo DB: gói thử trên
// Redis của dev sẽ tới client thật, nên cổng 6379 bị từ chối.
func redisTam(t *testing.T) (addr, host, cong string) {
	t.Helper()
	addr = os.Getenv("SOCKET_SONG_REDIS")
	if addr == "" {
		t.Skip("cần SOCKET_SONG_REDIS=<host:cổng> của một Redis tạm, Node và dist của Nest")
	}
	host, cong, _ = strings.Cut(addr, ":")
	if cong == "" || cong == "6379" {
		t.Fatalf("SOCKET_SONG_REDIS=%q: phải là Redis tạm, không phải cổng 6379 của dev", addr)
	}
	return addr, host, cong
}

// lenhKB là một lệnh của kịch bản cho bên phát.
type lenhKB struct {
	Phat   string          `json:"phat,omitempty"`
	User   string          `json:"user,omitempty"`
	CD     string          `json:"cd,omitempty"`
	DuLieu json.RawMessage `json:"duLieu,omitempty"`
	Ngat   string          `json:"ngat,omitempty"`
	Tat    bool            `json:"tat,omitempty"`
}

// nodeKB là một script Node nói chuyện từng dòng JSON.
type nodeKB struct {
	cmd *exec.Cmd
	vao io.WriteCloser
	ra  *bufio.Scanner
	mu  sync.Mutex
}

func moNodeKB(t *testing.T, env []string, script string, ts ...string) *nodeKB {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 150*time.Second)
	n := &nodeKB{cmd: exec.CommandContext(ctx, "node", append([]string{"../../scripts/probe/" + script}, ts...)...)}
	n.cmd.Env = append(os.Environ(), env...)
	n.cmd.Stderr = os.Stderr
	vao, err := n.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	ra, err := n.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := n.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	n.vao, n.ra = vao, bufio.NewScanner(ra)
	n.ra.Buffer(nil, 16<<20)
	t.Cleanup(func() { huy(); _ = n.cmd.Wait() })
	return n
}

func (n *nodeKB) doc(v any) error {
	if !n.ra.Scan() {
		return io.ErrUnexpectedEOF
	}
	return json.Unmarshal(n.ra.Bytes(), v)
}

// phatNest nhờ pod Nest làm một lệnh và chờ nó làm xong.
func (n *nodeKB) phatNest(l lenhKB) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if _, err := n.vao.Write(append(b, '\n')); err != nil {
		return err
	}
	var x struct{ Xong bool }
	return n.doc(&x)
}

// phatGo làm cùng lệnh ấy bằng BoPhat và BoNgat, dựng dữ liệu như code sản phẩm: giữ thứ tự
// khoá, thời điểm là chuỗi ISO.
func phatGo(ctx context.Context, phat *realtime.BoPhat, rdb *goredis.Client, l lenhKB) error {
	if l.Ngat != "" {
		for _, nsp := range realtime.NamespaceDaDangKy {
			if err := rdb.Publish(ctx, realtime.KenhYeuCau(nsp), realtime.ThongDiepNgat("go-thu", l.Ngat)).Err(); err != nil {
				return err
			}
		}
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(l.DuLieu)))
	v, err := doiTuJSON(dec)
	if err != nil {
		return err
	}
	d, _ := v.(realtime.Doi)
	bayGio := clock.NowUTC().Format("2006-01-02T15:04:05.000Z")
	nsp, phong := "/flash-sale", "user:"+l.User
	if l.CD != "" {
		phong = "campaign:" + l.CD
	}
	switch l.Phat {
	case "stock_update":
		d = append(d, realtime.Cap{Khoa: "updatedAt", GiaTri: bayGio})
	case "campaign_ended":
		d = append(d, realtime.Cap{Khoa: "endedAt", GiaTri: bayGio})
	case "notification:new":
		d = append(d, realtime.Cap{Khoa: "createdAt", GiaTri: bayGio})
	}
	if strings.HasPrefix(l.Phat, "notification:") {
		nsp = "/notifications"
	}
	phat.Phat(ctx, nsp, realtime.SuKien{Phong: phong, Ten: l.Phat, DuLieu: d})
	return nil
}

// doiTuJSON đọc JSON thành Doi, giữ thứ tự khoá.
func doiTuJSON(dec *json.Decoder) (any, error) {
	tk, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tk {
	case json.Delim('{'):
		d := realtime.Doi{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := doiTuJSON(dec)
			if err != nil {
				return nil, err
			}
			d = append(d, realtime.Cap{Khoa: k.(string), GiaTri: v})
		}
		_, err = dec.Token()
		return d, err
	case json.Delim('['):
		ds := []any{}
		for dec.More() {
			v, err := doiTuJSON(dec)
			if err != nil {
				return nil, err
			}
			ds = append(ds, v)
		}
		_, err = dec.Token()
		return ds, err
	}
	return tk, nil
}

// proxyKB là proxy thật nạp routes.yaml thật, với rule socket đặt ở mode.
func proxyKB(t *testing.T, mode, nest, goURL string) string {
	t.Helper()
	raw, err := os.ReadFile(routesYAML)
	if err != nil {
		t.Fatal(err)
	}
	const luat = "- match: \"GET /socket.io/\"\n  mode: "
	truoc, sau, co := strings.Cut(string(raw), luat)
	if !co {
		t.Fatal("routes.yaml thiếu rule GET /socket.io/")
	}
	_, sau, _ = strings.Cut(sau, "\n")
	duong := filepath.Join(t.TempDir(), "routes.yaml")
	if err := os.WriteFile(duong, []byte(truoc+luat+mode+"\n"+sau), 0o600); err != nil {
		t.Fatal(err)
	}
	bang, err := proxy.LoadRoutes(duong)
	if err != nil {
		t.Fatal(err)
	}
	p, err := proxy.New(bang, nest, goURL, strings.Repeat("x", proxy.MinMirrorSecretLen), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestKichBanSocket(t *testing.T) {
	addr, host, cong := redisTam(t)
	// SOCKET_NEST_URL, SOCKET_JWT_SECRET: dùng một Nest nguyên vẹn (dist/main.js, cùng Redis tạm)
	// làm máy chủ thay cho pod tối thiểu; pod vẫn là bên phát.
	secret := cmp.Or(os.Getenv("SOCKET_JWT_SECRET"), authn.Hex32NgauNhien())
	env := []string{"JWT_SECRET=" + secret, "REDIS_HOST=" + host, "REDIS_PORT=" + cong}

	pod := moNodeKB(t, env, "p-socket-pod.mjs")
	var p struct{ Cong int }
	if err := pod.doc(&p); err != nil {
		t.Fatal(err)
	}
	nestURL := "http://127.0.0.1:" + strconv.Itoa(p.Cong)
	if u := os.Getenv("SOCKET_NEST_URL"); u != "" {
		nestURL = u
	}

	rdb, rdbPub := goredis.NewClient(&goredis.Options{Addr: addr}), goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() { _ = rdb.Close(); _ = rdbPub.Close() })
	d := testDeps()
	d.Cfg.JWTSecret, d.Redis = secret, rdb
	rt := dungRealtime(d, rdbPub)
	if err := rt.BatDau(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.DungNghe)
	goSrv := httptest.NewServer(handlerAPI(d.Cfg, http.NotFoundHandler(), rt))
	t.Cleanup(goSrv.Close)
	phat := realtime.NewBoPhat(rdb, "", nil, nil)
	phatBangGo := func(l lenhKB) error { return phatGo(t.Context(), phat, rdb, l) }

	// chay một lượt kịch bản; phat làm các lệnh của nó.
	chay := func(t *testing.T, mode string, phat func(lenhKB) error, ts ...string) map[string]any {
		thang := map[string]string{"nest": nestURL, "go": goSrv.URL}[mode]
		kb := moNodeKB(t, env, "p-socket-kichban.mjs", append([]string{proxyKB(t, mode, nestURL, goSrv.URL), thang}, ts...)...)
		for {
			var x struct {
				Lenh   *lenhKB
				KetQua map[string]any
			}
			if err := kb.doc(&x); err != nil {
				t.Fatalf("kịch bản dừng sớm: %v", err)
			}
			if x.Lenh == nil {
				return x.KetQua
			}
			if err := phat(*x.Lenh); err != nil {
				t.Fatalf("lệnh %+v: %v", *x.Lenh, err)
			}
			if _, err := io.WriteString(kb.vao, "xong\n"); err != nil {
				t.Fatal(err)
			}
		}
	}

	luot := []struct {
		ten, mode string
		phat      func(lenhKB) error
		kq        map[string]any
	}{
		{ten: "máy chủ Nest, Nest phát", mode: "nest", phat: pod.phatNest},
		{ten: "máy chủ Nest, Go phát", mode: "nest", phat: phatBangGo},
		{ten: "máy chủ Go, Nest phát", mode: "go", phat: pod.phatNest},
		{ten: "máy chủ Go, Go phát", mode: "go", phat: phatBangGo},
	}
	t.Run("bốn lượt", func(t *testing.T) {
		for i := range luot {
			t.Run(luot[i].ten, func(t *testing.T) {
				t.Parallel()
				luot[i].kq = chay(t, luot[i].mode, luot[i].phat)
			})
		}
	})
	if t.Failed() {
		return
	}
	goc := luot[0].kq
	if d := os.Getenv("SOCKET_KETQUA"); d != "" { // xem tận mắt khi cần
		for i, l := range luot {
			b, _ := json.MarshalIndent(l.kq, "", " ")
			_ = os.WriteFile(filepath.Join(d, strconv.Itoa(i)+".json"), b, 0o600)
		}
	}
	if len(goc) < 17 {
		t.Errorf("chỉ có %d ca", len(goc))
	}
	b, _ := json.Marshal(goc)
	for _, sk := range []string{"stock_update", "queue_position", "campaign_ended", "checkout_ready", "order_result", "notification:new", "notification:unread-count", "notification:read", "subscribed", "unsubscribed", "INVALID_CAMPAIGN_ID"} {
		if !strings.Contains(string(b), `"`+sk+`"`) {
			t.Errorf("lượt gốc không có %s", sk)
		}
	}
	for ten, kq := range goc {
		if m, la := kq.(map[string]any); la && m["loi"] != nil {
			t.Errorf("ca %s hỏng ngay ở Nest: %v", ten, m["loi"])
		}
	}
	for _, l := range luot[1:] {
		for ten := range goc {
			giong := reflect.DeepEqual(goc[ten], l.kq[ten])
			ma, coY := khacCoY[ten]
			switch {
			case coY && l.mode == "go" && giong:
				t.Errorf("%s, ca %s: giống Nest, nhưng %s nói là khác", l.ten, ten, ma)
			case !giong && (!coY || l.mode == "nest"):
				lechKB(t, l.ten+", ca "+ten, goc[ten], l.kq[ten])
			}
		}
	}
	// Các ca khác cố ý khoá luôn giá trị của Go.
	for _, l := range luot[2:] {
		const tuChoi = `{"h":{"access-control-allow-credentials":"true","access-control-allow-origin":"http://localhost:3000","content-type":"application/json","vary":"Origin"},"ma":400,"than":"{\"code\":0,\"message\":\"Transport unknown\"}"}`
		for ten, muon := range map[string]string{
			"http-polling":     `{"bundle":` + tuChoi + `,"mo":` + tuChoi + `,"nangCap":[{"loai":"text/html","ma":400,"than":"Transport unknown"}],"sid":` + tuChoi + `}`,
			"eio-3":            `[{"loai":"text/html","ma":400,"than":"Unsupported protocol version"}]`,
			"su-kien-nhi-phan": `["0{\"sid\":\"S\",\"upgrades\":[],\"pingInterval\":25000,\"pingTimeout\":20000,\"maxPayload\":1000000}","40/flash-sale,{\"sid\":\"S\"}",{"dong":1005,"giay":0}]`,
		} {
			if b, _ := json.Marshal(l.kq[ten]); string(b) != muon {
				t.Errorf("%s, ca %s = %s\nmuốn %s", l.ten, ten, b, muon)
			}
		}
	}

	if os.Getenv("SOCKET_NEST_URL") != "" {
		return // không giết Nest của người khác
	}
	// Tắt máy: Go đóng êm, Nest bị giết. Client không phân biệt được.
	var tatNest, tatGo map[string]any
	t.Run("tắt", func(t *testing.T) {
		tatGo = chay(t, "go", func(lenhKB) error { return rt.Tat(t.Context()) }, "tat")
		tatNest = chay(t, "nest", func(lenhKB) error { return pod.cmd.Process.Kill() }, "tat")
	})
	if !reflect.DeepEqual(tatGo, tatNest) || !strings.Contains(string(jsonKB(tatGo)), "transport close") {
		t.Errorf("tắt máy:\n Go   %s\n Nest %s", jsonKB(tatGo), jsonKB(tatNest))
	}
}

// lechKB chỉ in nhánh khác nhau: một ca có tới hai mươi nhánh.
func lechKB(t *testing.T, ten string, goc, co any) {
	t.Helper()
	a, laA := goc.(map[string]any)
	b, laB := co.(map[string]any)
	if !laA || !laB {
		t.Errorf("%s:\n gốc %s\n  có %s", ten, jsonKB(goc), jsonKB(co))
		return
	}
	for k := range a {
		if !reflect.DeepEqual(a[k], b[k]) {
			lechKB(t, ten+"/"+k, a[k], b[k])
		}
	}
}

func jsonKB(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
