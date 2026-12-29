package integration

// Bộ test RabbitMQ THẬT của SP4a (spec SP4 §6.3; plan SP4a Task 13): topology
// Go khớp topology Nest 475ac71 chụp từ broker thật
// (test/golden/rabbitmq-topology-475ac71.json, scripts/probe/p-chup-topology.sh),
// đường broker của platform/inbox (Qos, khai, bind, Nack sang DLQ, khử trùng,
// đăng ký lại, cancel, drain khi tắt máy) và của outbox publisher (broker đứt,
// treo, chặn connection; thuộc tính message).
//
// Skip khi -short, khi RABBITMQ_URL chưa set, hay khi RABBITMQ_TEST_XOA_SACH
// khác "1" (job integration của CI đặt cả hai; local:
// RABBITMQ_URL=amqp://guest:guest@127.0.0.1:5672/ RABBITMQ_TEST_XOA_SACH=1).
// Management API ở RABBITMQ_MGMT_URL, mặc định http://<host của
// RABBITMQ_URL>:15672. Broker phải là broker THỬ ở loopback: mỗi test xoá mọi
// queue, exchange không mặc định và connection của vhost / trước và sau khi
// chạy (so topology cần broker trắng, và nhờ vậy chạy lại bao nhiêu lần cũng
// như nhau). Hai lớp rào (moBroker): RABBITMQ_TEST_XOA_SACH=1 là lời đồng ý
// rõ ràng cho việc xoá sạch — broker dev cũng nghe ở localhost:5672 trên máy
// dev, nên loopback thôi không đủ; và cả RABBITMQ_URL lẫn RABBITMQ_MGMT_URL
// phải trỏ localhost / 127.0.0.0/8 / ::1, không thì Fatal (hostLoopback).
//
// "Broker tắt" mô phỏng bằng proxy TCP trong test (proxyTCP) đứng giữa
// mq.Conn và broker: cắt (đóng mọi socket, từ chối nối mới) hay treo (ngừng
// chuyển byte, giữ socket). Cách này chạy như nhau ở local (không có docker)
// và trên CI (service container không dừng được từ trong job), và cắt được
// đúng lúc giữa nhịp. Ca connection.blocked thật (memory alarm qua
// rabbitmqctl) chỉ chạy khi có rabbitmqctl dùng được (local), CI Skip. Ca đó
// đặt ngưỡng bộ nhớ về 0 và trả lại trong t.Cleanup: giết tiến trình test giữa
// chừng thì broker local kẹt memory alarm — gỡ bằng
// `rabbitmqctl set_vm_memory_high_watermark 0.4`.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/productview"
	"github.com/ddevtk/flash-sale-golang/internal/catalog/review"
	"github.com/ddevtk/flash-sale-golang/internal/flashsale"
	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/internal/platform/outbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/internal/search"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

const fixtureTopologyRabbit = "../golden/rabbitmq-topology-475ac71.json"

// queueNgoaiSP4a: queue Nest khai lúc khởi động mà Go chưa port (consumer của
// SP6: NotificationDispatchConsumer). Bỏ khỏi
// fixture (cùng binding của chúng) khi so với topology Go. Tên nào ở đây mà
// fixture không có ⇒ Fatal, để danh sách không mục theo Nest.
var queueNgoaiSP4a = []string{
	"notifications.dispatch.q",
	"notifications.dispatch.review.q",
}

// ---------------------------------------------------------------------------
// Broker thử và management API

type brokerThu struct {
	host       string
	port       int
	user, pass string
	mgmt       string
	http       *http.Client
}

// moBroker trả broker thử đã xoá sạch (và xoá lại khi test xong).
func moBroker(t *testing.T) *brokerThu {
	t.Helper()
	if testing.Short() {
		t.Skip("integration: cần RabbitMQ")
	}
	raw := os.Getenv("RABBITMQ_URL")
	if raw == "" {
		t.Skip("RABBITMQ_URL chưa set — bộ test RabbitMQ thật chỉ chạy khi có broker thử (CI có)")
	}
	if lyDo := lyDoKhongXoaSach(os.Getenv(bienXoaSach)); lyDo != "" {
		t.Skip(lyDo)
	}
	host, err := hostLoopback("RABBITMQ_URL", raw)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw) // hostLoopback đã parse được
	port := 5672
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			t.Fatalf("RABBITMQ_URL cổng %q: %v", p, err)
		}
	}
	user, pass := "guest", "guest"
	if u.User != nil {
		user = u.User.Username()
		if p, ok := u.User.Password(); ok {
			pass = p
		}
	}
	mgmt := os.Getenv("RABBITMQ_MGMT_URL")
	if mgmt == "" {
		mgmt = "http://" + net.JoinHostPort(host, "15672")
	}
	// Mọi lệnh phá (xoaSach: đóng connection, xoá queue/exchange) đi qua
	// management API, nên chính URL này phải ở loopback — kiểm RABBITMQ_URL
	// thôi thì RABBITMQ_MGMT_URL trỏ broker thật vẫn bị xoá sạch.
	if _, err := hostLoopback("RABBITMQ_MGMT_URL", mgmt); err != nil {
		t.Fatal(err)
	}
	b := &brokerThu{host: host, port: port, user: user, pass: pass, mgmt: strings.TrimRight(mgmt, "/"),
		http: &http.Client{Timeout: 10 * time.Second}}
	b.xoaSach(t)
	t.Cleanup(func() { b.xoaSach(t) }) // đăng ký ĐẦU ⇒ chạy CUỐI, sau khi connection của test đã đóng
	return b
}

// bienXoaSach: biến môi trường bật bộ test. Chỉ giá trị đúng "1" mới bật —
// "true", "yes", "0"... đều coi là chưa đồng ý, để không ai bật nhầm.
const bienXoaSach = "RABBITMQ_TEST_XOA_SACH"

// lyDoKhongXoaSach trả "" khi giá trị gt của RABBITMQ_TEST_XOA_SACH cho phép
// xoá sạch broker, khác đi trả lý do Skip. Rào thứ nhất của moBroker: broker
// dev cũng nghe ở localhost:5672/15672 trên máy dev, nên rào loopback không
// phân biệt được broker thử với broker dev — phải có lời đồng ý rõ ràng.
func lyDoKhongXoaSach(gt string) string {
	if gt == "1" {
		return ""
	}
	return bienXoaSach + "=1 chưa set — bộ test RabbitMQ thật XOÁ mọi queue/exchange/connection của vhost /; " +
		"chỉ đặt biến này khi RABBITMQ_URL trỏ broker THỬ dùng riêng cho test (CI có), không bao giờ broker dev"
}

// hostLoopback trả host của URL raw (đọc từ biến môi trường ten) khi host đó
// là localhost hay IP loopback (127.0.0.0/8, ::1); khác đi (kể cả thiếu host
// hay không parse được) ⇒ lỗi. Rào chắn của moBroker: bộ test xoá mọi
// queue/exchange/connection của vhost /, chỉ được chạm broker thử ở loopback.
func hostLoopback(ten, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%s: %v", ten, err)
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return host, nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return host, nil
	}
	return "", fmt.Errorf("%s trỏ tới %q: bộ test xoá mọi queue/exchange/connection của vhost /, chỉ chạy trên broker thử ở loopback (localhost, 127.0.0.0/8, ::1)", ten, host)
}

// TestHostLoopback: rào chắn loopback của moBroker (unit, chạy cả khi -short).
func TestHostLoopback(t *testing.T) {
	duoc := []string{
		"amqp://guest:guest@127.0.0.1:5672/",
		"amqp://localhost",
		"http://LOCALHOST:15672",
		"http://guest:guest@127.0.0.1:15672",
		"http://127.4.5.6:15672/",
		"http://[::1]:15672",
	}
	for _, raw := range duoc {
		if _, err := hostLoopback("X", raw); err != nil {
			t.Errorf("hostLoopback(%q) = %v, muốn được", raw, err)
		}
	}
	cam := []string{
		"http://rabbit.prod.internal:15672",
		"http://10.0.0.5:15672",
		"http://0.0.0.0:15672",
		"http://localhost.example.com:15672",
		"http://127.0.0.1.nip.io:15672",
		"http://guest:guest@[2001:db8::1]:15672",
		"localhost:15672", // thiếu scheme ⇒ không có host
		"",
		"http://%zz",
	}
	for _, raw := range cam {
		if host, err := hostLoopback("X", raw); err == nil {
			t.Errorf("hostLoopback(%q) = %q, nil; muốn lỗi", raw, host)
		}
	}
}

// TestLyDoKhongXoaSach: rào đồng ý của moBroker (unit, chạy cả khi -short).
func TestLyDoKhongXoaSach(t *testing.T) {
	if lyDo := lyDoKhongXoaSach("1"); lyDo != "" {
		t.Errorf(`lyDoKhongXoaSach("1") = %q, muốn ""`, lyDo)
	}
	for _, gt := range []string{"", "0", "true", "yes", " 1", "1 ", "01", "TRUE"} {
		lyDo := lyDoKhongXoaSach(gt)
		if lyDo == "" || !strings.Contains(lyDo, bienXoaSach+"=1") {
			t.Errorf("lyDoKhongXoaSach(%q) = %q, muốn lý do Skip nêu %s=1", gt, lyDo, bienXoaSach)
		}
	}
}

func (b *brokerThu) urlAMQP() string {
	return fmt.Sprintf("amqp://%s:%s@%s/", url.PathEscape(b.user), url.PathEscape(b.pass), net.JoinHostPort(b.host, strconv.Itoa(b.port)))
}

// goi gọi management API; mã khác 2xx ⇒ Fatal (trừ 404 khi choPhep404).
func (b *brokerThu) goi(t testing.TB, method, path string, body any, out any, choPhep404 bool) {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, b.mgmt+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(b.user, b.pass)
	req.Header.Set("content-type", "application/json")
	resp, err := b.http.Do(req)
	if err != nil {
		t.Fatalf("management %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusNotFound && choPhep404 {
		return
	}
	if resp.StatusCode/100 != 2 {
		t.Fatalf("management %s %s: %d %s", method, path, resp.StatusCode, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("management %s %s: parse: %v (%s)", method, path, err, raw)
		}
	}
}

func macDinh(ten string) bool { return ten == "" || strings.HasPrefix(ten, "amq.") }

// xoaSach đóng mọi connection rồi xoá mọi queue và exchange không mặc định của
// vhost /.
func (b *brokerThu) xoaSach(t testing.TB) {
	t.Helper()
	var conns []struct {
		Name  string `json:"name"`
		Vhost string `json:"vhost"`
	}
	b.goi(t, http.MethodGet, "/api/connections", nil, &conns, false)
	for _, c := range conns {
		if c.Vhost == "/" {
			b.goi(t, http.MethodDelete, "/api/connections/"+url.PathEscape(c.Name), nil, nil, true)
		}
	}
	var qs []struct {
		Name string `json:"name"`
	}
	b.goi(t, http.MethodGet, "/api/queues/%2F", nil, &qs, false)
	for _, q := range qs {
		b.goi(t, http.MethodDelete, "/api/queues/%2F/"+url.PathEscape(q.Name), nil, nil, true)
	}
	var es []struct {
		Name string `json:"name"`
	}
	b.goi(t, http.MethodGet, "/api/exchanges/%2F", nil, &es, false)
	for _, e := range es {
		if !macDinh(e.Name) {
			b.goi(t, http.MethodDelete, "/api/exchanges/%2F/"+url.PathEscape(e.Name), nil, nil, true)
		}
	}
}

// ---------------------------------------------------------------------------
// Topology: cùng bộ lọc với scripts/probe/p-chup-topology.sh (chỉ trường cấu
// hình; bỏ exchange mặc định và binding ngầm của exchange "").

type topoExchange struct {
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Durable    bool           `json:"durable"`
	AutoDelete bool           `json:"auto_delete"`
	Internal   bool           `json:"internal"`
	Arguments  map[string]any `json:"arguments"`
}

type topoQueue struct {
	Name       string         `json:"name"`
	Durable    bool           `json:"durable"`
	AutoDelete bool           `json:"auto_delete"`
	Exclusive  bool           `json:"exclusive"`
	Arguments  map[string]any `json:"arguments"`
}

type topoBinding struct {
	Source          string         `json:"source"`
	Destination     string         `json:"destination"`
	DestinationType string         `json:"destination_type"`
	RoutingKey      string         `json:"routing_key"`
	Arguments       map[string]any `json:"arguments"`
}

func (x topoBinding) khoa() string {
	return x.Source + " -> " + x.DestinationType + ":" + x.Destination + " [" + x.RoutingKey + "]"
}

type topologyRabbit struct {
	Exchanges []topoExchange `json:"exchanges"`
	Queues    []topoQueue    `json:"queues"`
	Bindings  []topoBinding  `json:"bindings"`
}

// tinNhanMgmt là một message lấy qua /api/queues/.../get, đã lọc như script:
// timestamp ⇒ "<có>".
type tinNhanMgmt struct {
	Exchange        string         `json:"exchange"`
	RoutingKey      string         `json:"routing_key"`
	Payload         string         `json:"payload"`
	PayloadEncoding string         `json:"payload_encoding"`
	Properties      map[string]any `json:"properties"`
}

type fixtureRabbit struct {
	topologyRabbit
	TinNhanOutbox tinNhanMgmt `json:"tin_nhan_outbox"`
}

func docFixtureRabbit(t *testing.T) fixtureRabbit {
	t.Helper()
	raw, err := os.ReadFile(fixtureTopologyRabbit)
	if err != nil {
		t.Fatalf("đọc fixture: %v", err)
	}
	var f fixtureRabbit
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if len(f.Exchanges) == 0 || len(f.Queues) == 0 || len(f.Bindings) == 0 {
		t.Fatal("fixture topology rỗng")
	}
	return f
}

func (x *topologyRabbit) sap() {
	sort.Slice(x.Exchanges, func(i, j int) bool { return x.Exchanges[i].Name < x.Exchanges[j].Name })
	sort.Slice(x.Queues, func(i, j int) bool { return x.Queues[i].Name < x.Queues[j].Name })
	sort.Slice(x.Bindings, func(i, j int) bool { return x.Bindings[i].khoa() < x.Bindings[j].khoa() })
}

// chupTopology đọc topology hiện tại của vhost / qua management API.
func (b *brokerThu) chupTopology(t *testing.T) topologyRabbit {
	t.Helper()
	var x topologyRabbit
	var es []topoExchange
	b.goi(t, http.MethodGet, "/api/exchanges/%2F", nil, &es, false)
	for _, e := range es {
		if !macDinh(e.Name) {
			x.Exchanges = append(x.Exchanges, e)
		}
	}
	b.goi(t, http.MethodGet, "/api/queues/%2F", nil, &x.Queues, false)
	var bs []topoBinding
	b.goi(t, http.MethodGet, "/api/bindings/%2F", nil, &bs, false)
	for _, bd := range bs {
		if bd.Source != "" {
			x.Bindings = append(x.Bindings, bd)
		}
	}
	x.sap()
	return x
}

// themID048 thêm orders.dlq mà chỉ Go khai (ID-048) vào topology Nest.
func themID048(t *testing.T, f topologyRabbit) topologyRabbit {
	t.Helper()
	const q, dlx = "orders.dlq", "orders.dlx"
	for _, bd := range f.Bindings {
		if bd.Source == dlx {
			t.Fatalf("Nest đã gắn %s sau %s: bỏ ID-048", bd.Destination, dlx)
		}
	}
	out := topologyRabbit{Exchanges: f.Exchanges, Queues: slices.Clone(f.Queues), Bindings: slices.Clone(f.Bindings)}
	out.Queues = append(out.Queues, topoQueue{Name: q, Durable: true, Arguments: map[string]any{}})
	out.Bindings = append(out.Bindings, topoBinding{Source: dlx, Destination: q, DestinationType: "queue", RoutingKey: "#", Arguments: map[string]any{}})
	out.sap()
	return out
}

// boNgoaiSP4a bỏ queueNgoaiSP4a (và binding tới chúng) khỏi topology Nest.
func boNgoaiSP4a(t *testing.T, f topologyRabbit) topologyRabbit {
	t.Helper()
	bo := map[string]bool{}
	for _, q := range queueNgoaiSP4a {
		bo[q] = true
	}
	var out topologyRabbit
	out.Exchanges = f.Exchanges
	thay := map[string]bool{}
	for _, q := range f.Queues {
		if bo[q.Name] {
			thay[q.Name] = true
			continue
		}
		out.Queues = append(out.Queues, q)
	}
	for _, q := range queueNgoaiSP4a {
		if !thay[q] {
			t.Fatalf("queueNgoaiSP4a có %s nhưng fixture Nest không có — cập nhật danh sách", q)
		}
	}
	for _, bd := range f.Bindings {
		if bd.DestinationType == "queue" && bo[bd.Destination] {
			continue
		}
		out.Bindings = append(out.Bindings, bd)
	}
	return out
}

// soTopology báo từng phần tử thiếu, thừa hay khác tham số.
func soTopology(t *testing.T, muon, co topologyRabbit) {
	t.Helper()
	so := func(loai string, m, c map[string]any) {
		for k, v := range m {
			cv, ok := c[k]
			if !ok {
				t.Errorf("%s %s: Nest có, Go không khai", loai, k)
				continue
			}
			if !reflect.DeepEqual(v, cv) {
				t.Errorf("%s %s khác:\n  Nest: %+v\n  Go:   %+v", loai, k, v, cv)
			}
		}
		for k := range c {
			if _, ok := m[k]; !ok {
				t.Errorf("%s %s: Go khai, Nest không có", loai, k)
			}
		}
	}
	thanh := func(x topologyRabbit) (e, q, b map[string]any) {
		e, q, b = map[string]any{}, map[string]any{}, map[string]any{}
		for _, v := range x.Exchanges {
			e[v.Name] = v
		}
		for _, v := range x.Queues {
			q[v.Name] = v
		}
		for _, v := range x.Bindings {
			b[v.khoa()] = v
		}
		return e, q, b
	}
	me, mq_, mb := thanh(muon)
	ce, cq, cb := thanh(co)
	so("exchange", me, ce)
	so("queue", mq_, cq)
	so("binding", mb, cb)
}

// khaiTheoFixture khai đúng tham số fixture (topology Nest) qua amqp091 thô.
// Lỗi đầu tiên (vd PRECONDITION_FAILED) được trả ngay.
func khaiTheoFixture(conn *amqp.Connection, f topologyRabbit) error {
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()
	for _, e := range f.Exchanges {
		if err := ch.ExchangeDeclare(e.Name, e.Type, e.Durable, e.AutoDelete, e.Internal, false, bangAMQP(e.Arguments)); err != nil {
			return fmt.Errorf("exchange %s: %w", e.Name, err)
		}
	}
	for _, q := range f.Queues {
		if _, err := ch.QueueDeclare(q.Name, q.Durable, q.AutoDelete, q.Exclusive, false, bangAMQP(q.Arguments)); err != nil {
			return fmt.Errorf("queue %s: %w", q.Name, err)
		}
	}
	for _, bd := range f.Bindings {
		var err error
		if bd.DestinationType == "exchange" {
			err = ch.ExchangeBind(bd.Destination, bd.RoutingKey, bd.Source, false, bangAMQP(bd.Arguments))
		} else {
			err = ch.QueueBind(bd.Destination, bd.RoutingKey, bd.Source, false, bangAMQP(bd.Arguments))
		}
		if err != nil {
			return fmt.Errorf("binding %s: %w", bd.khoa(), err)
		}
	}
	return nil
}

// bangAMQP: argument JSON ⇒ amqp.Table; số nguyên (x-message-ttl…) về int64
// như client Nest gửi.
func bangAMQP(m map[string]any) amqp.Table {
	if len(m) == 0 {
		return nil
	}
	t := amqp.Table{}
	for k, v := range m {
		if f, ok := v.(float64); ok && f == float64(int64(f)) {
			v = int64(f)
		}
		t[k] = v
	}
	return t
}

// ---------------------------------------------------------------------------
// Phía Go: consumer và khai báo như cmd/api/wire_workers.go

var hanThuMQ = pg.HanTxTheoEnv("test")

// consumerSP4a dựng consumer của 5 worker inbox (4 của SP4a, stock-reservation của
// SP5) bằng cách CHÉP LẠI thân các hàm dựng của cmd/api/wire_workers.go
// (taoReviewAggregation, taoProductView, taoSearchSync, taoSearchCategoryMoved,
// taoStockReservation) — chúng ở package main, test không
// import được. Sửa các hàm đó thì sửa theo ở đây. Client ES nil: handler
// search không chạy ở đây (test nào cần handler đều thay Handler).
func consumerSP4a(pool *pgxpool.Pool, log *slog.Logger) map[string][]inbox.Consumer {
	rv := review.New(review.Deps{DB: pool, Now: clock.NowUTC, Env: "test", Logger: log})
	g := productview.NewGhi(pool, hanThuMQ, clock.NowUTC, log)
	s := search.NewDongBo(nil, productview.NewReader(pool), breaker.New(search.CauHinhBreakerESBulkIndex(0), log, nil), log)
	return map[string][]inbox.Consumer{
		worker.ReviewAggregation:   review.ConsumerTongHop(rv),
		worker.ProductView:         productview.Consumers(g),
		worker.SearchSync:          {search.ConsumerDongBo(s, nil)},
		worker.SearchCategoryMoved: {search.ConsumerCategoryMoved(s, clock.NowUTC)},
		worker.StockReservation:    {flashsale.ConsumerTraKho(flashsale.DepsNgam{DB: pool, Env: "test", Logger: log})},
	}
}

func tenSap(m map[string][]inbox.Consumer) []string {
	ten := make([]string, 0, len(m))
	for k := range m {
		ten = append(ten, k)
	}
	sort.Strings(ten)
	return ten
}

// consumerTheoQueue lấy consumer SP4a của queue.
func consumerTheoQueue(t *testing.T, pool *pgxpool.Pool, queue string) (string, inbox.Consumer) {
	t.Helper()
	m := consumerSP4a(pool, logImMQ())
	for _, ten := range tenSap(m) {
		for _, c := range m[ten] {
			if c.Queue == queue {
				return ten, c
			}
		}
	}
	t.Fatalf("không có consumer SP4a cho queue %s", queue)
	return "", inbox.Consumer{}
}

// khaiTopologyMQ = khaiTopologyMQ của wire_workers.go: mq.KhaiTopology trên
// channel tạm.
func khaiTopologyMQ(c *mq.Conn) error {
	ch, err := c.Channel()
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()
	return mq.KhaiTopology(ch)
}

// khaiGo khai toàn bộ topology SP4a như cmd/api khi bật cả 10 worker:
// mq.KhaiTopology (exchange, DLX, DLQ — outbox publisher cần) rồi Chay từng
// worker inbox (Qos, QueueDeclare, QueueBind, Consume), sau đó Dung/Cho.
func khaiGo(ctx context.Context, c *mq.Conn, pool *pgxpool.Pool) error {
	if err := khaiTopologyMQ(c); err != nil {
		return fmt.Errorf("khai topology: %w", err)
	}
	m := consumerSP4a(pool, logImMQ())
	for _, ten := range tenSap(m) {
		w := inbox.NewWorker(ten, c, pool, m[ten], hanThuMQ, lifecycle.NewDrainTracker(), logImMQ())
		if err := w.Chay(ctx); err != nil {
			return err
		}
		if err := w.Dung(ctx); err != nil {
			return err
		}
		if err := w.Cho(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Hạ tầng dùng chung của test

func logImMQ() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// bufLog là io.Writer an toàn cho nhiều goroutine (log của worker).
type bufLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *bufLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *bufLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// poolMQ: database trắng riêng (test/testdb) + pool của pg.New (30 kết nối).
func poolMQ(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// connMQ: mq.Conn của production tới host:port (broker hay proxyTCP).
func (b *brokerThu) connMQ(t *testing.T, host string, port int) *mq.Conn {
	t.Helper()
	c, err := mq.New(&config.Config{RabbitMQHost: host, RabbitMQPort: port, RabbitMQUser: b.user, RabbitMQPass: b.pass}, logImMQ())
	if err != nil {
		t.Fatalf("mq.New(%s:%d): %v", host, port, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// amqpTho: connection amqp091 thô để gửi message thử, đọc DLQ, khai theo
// fixture.
func (b *brokerThu) amqpTho(t *testing.T) *amqp.Connection {
	t.Helper()
	c, err := amqp.Dial(b.urlAMQP())
	if err != nil {
		t.Fatalf("amqp.Dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// gui publish một message như outbox publisher (persistent); eventID rỗng ⇒
// không có header x-event-id; msgID rỗng ⇒ không có messageId.
func gui(t *testing.T, c *amqp.Connection, exchange, rk, msgID, eventID string, body []byte) {
	t.Helper()
	ch, err := c.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()
	if err := ch.Confirm(false); err != nil {
		t.Fatal(err)
	}
	h := amqp.Table{}
	if eventID != "" {
		h["x-event-id"] = eventID
	}
	ctx, huy := context.WithTimeout(context.Background(), 5*time.Second)
	defer huy()
	dc, err := ch.PublishWithDeferredConfirmWithContext(ctx, exchange, rk, true, false,
		amqp.Publishing{Headers: h, DeliveryMode: amqp.Persistent, MessageId: msgID, Body: body})
	if err != nil {
		t.Fatalf("publish %s/%s: %v", exchange, rk, err)
	}
	if ok, err := dc.WaitContext(ctx); err != nil || !ok {
		t.Fatalf("confirm %s/%s: ack=%v err=%v", exchange, rk, ok, err)
	}
}

// demSan: số message READY của queue (passive declare — thời gian thực, không
// chờ thống kê của management). Queue không tồn tại ⇒ -1.
func demSan(t *testing.T, c *amqp.Connection, queue string) int {
	t.Helper()
	ch, err := c.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()
	q, err := ch.QueueDeclarePassive(queue, false, false, false, false, nil)
	if err != nil {
		var ae *amqp.Error
		if errors.As(err, &ae) && ae.Code == amqp.NotFound {
			return -1
		}
		t.Fatalf("passive declare %s: %v", queue, err)
	}
	return q.Messages
}

// choDen chờ f() đúng tới han, không thì Fatal kèm moTa.
func choDen(t *testing.T, han time.Duration, moTa string, f func() bool) {
	t.Helper()
	het := time.Now().Add(han)
	for !f() {
		if time.Now().After(het) {
			t.Fatalf("hết %v mà chưa: %s", han, moTa)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// chayWorker Chay worker inbox; cleanup Dung + Cho (gọi lại được).
func chayWorker(t *testing.T, ten string, c *mq.Conn, pool *pgxpool.Pool, cs []inbox.Consumer, log *slog.Logger) worker.Worker {
	t.Helper()
	w := inbox.NewWorker(ten, c, pool, cs, hanThuMQ, lifecycle.NewDrainTracker(), log)
	if err := w.Chay(context.Background()); err != nil {
		t.Fatalf("Chay %s: %v", ten, err)
	}
	t.Cleanup(func() {
		ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
		defer huy()
		_ = w.Dung(ctx)
		_ = w.Cho(ctx)
	})
	return w
}

func demDongMQ(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// demTheoKhoa đếm số lần handler chạy theo event id (header x-event-id hay
// messageId không có ở handler, nên thân mang "k").
type demTheoKhoa struct {
	mu sync.Mutex
	n  map[string]int
}

func (d *demTheoKhoa) them(k string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.n == nil {
		d.n = map[string]int{}
	}
	d.n[k]++
}

func (d *demTheoKhoa) lay(k string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.n[k]
}

func khoaTrongThan(t *testing.T, body []byte) string {
	var v struct {
		K string `json:"k"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		t.Errorf("thân %s: %v", body, err)
	}
	return v.K
}

// ---------------------------------------------------------------------------
// Proxy TCP: cắt / treo đường tới broker

type proxyTCP struct {
	ln   net.Listener
	dich string

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	cat   bool          // từ chối nối mới
	treoC chan struct{} // khác nil ⇒ đang treo; đóng khi thả
}

func moProxy(t *testing.T, dich string) *proxyTCP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxyTCP{ln: ln, dich: dich, conns: map[net.Conn]struct{}{}}
	go p.nhan()
	t.Cleanup(func() { _ = ln.Close(); p.catHet() })
	return p
}

func (p *proxyTCP) cong() int { return p.ln.Addr().(*net.TCPAddr).Port }

func (p *proxyTCP) nhan() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		cat := p.cat
		p.mu.Unlock()
		if cat {
			_ = c.Close()
			continue
		}
		d, err := net.Dial("tcp", p.dich)
		if err != nil {
			_ = c.Close()
			continue
		}
		p.mu.Lock()
		p.conns[c], p.conns[d] = struct{}{}, struct{}{}
		p.mu.Unlock()
		go p.chuyen(c, d)
		go p.chuyen(d, c)
	}
}

// chuyen chép src → dst; đang treo thì không đọc, không ghi.
func (p *proxyTCP) chuyen(src, dst net.Conn) {
	defer func() { _ = src.Close(); _ = dst.Close() }()
	buf := make([]byte, 32<<10)
	for {
		p.choTha()
		n, err := src.Read(buf)
		if n > 0 {
			p.choTha()
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *proxyTCP) choTha() {
	p.mu.Lock()
	c := p.treoC
	p.mu.Unlock()
	if c != nil {
		<-c
	}
}

// treo: ngừng chuyển byte theo cả hai chiều, giữ socket (broker "đơ").
func (p *proxyTCP) treo() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.treoC == nil {
		p.treoC = make(chan struct{})
	}
}

// tha: chuyển tiếp lại (byte đọng được gửi đi).
func (p *proxyTCP) tha() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.treoC != nil {
		close(p.treoC)
		p.treoC = nil
	}
}

// catHet: đóng mọi socket và từ chối nối mới (broker tắt).
func (p *proxyTCP) catHet() {
	p.mu.Lock()
	p.cat = true
	for c := range p.conns {
		_ = c.Close()
	}
	p.conns = map[net.Conn]struct{}{}
	p.mu.Unlock()
	p.tha() // goroutine chuyen đang chờ thả thoát ra (socket đã đóng)
}

// noiLai: nhận nối mới lại (broker bật lại).
func (p *proxyTCP) noiLai() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cat = false
}

// ---------------------------------------------------------------------------
// 1. Topology

// TestTopology_GoKhopNest: Go khai trên broker trắng mọi exchange, DLX, DLQ,
// queue consumer và binding của consumerSP4a (như cmd/api), đọc lại qua
// management API và so từng phần tử, từng argument với topology Nest 475ac71
// chụp từ broker thật (trừ queueNgoaiSP4a, thêm orders.dlq của ID-048).
func TestTopology_GoKhopNest(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	f := docFixtureRabbit(t)
	c := b.connMQ(t, b.host, b.port)

	if err := khaiGo(context.Background(), c, pool); err != nil {
		t.Fatalf("khai topology Go: %v", err)
	}
	co := b.chupTopology(t)
	soTopology(t, boNgoaiSP4a(t, themID048(t, f.topologyRabbit)), co)
	if !t.Failed() {
		t.Logf("khớp Nest: %d exchange, %d queue, %d binding", len(co.Exchanges), len(co.Queues), len(co.Bindings))
	}
}

// TestTopology_KhaiLaiThamSoNest_KhongPreconditionFailed: trong quãng chạy
// chồng, hai backend khai cùng tên trên một broker theo thứ tự bất kỳ. Khai
// topology Go chồng lên topology Nest (tham số fixture) và ngược lại: không
// PRECONDITION_FAILED, và topology sau cùng đúng bằng topology Nest cộng orders.dlq
// (ID-048). Xác nhận ruling R-7 (durable true) trên broker thật.
// Ca đối chứng: khai lại một queue với durable lật thì broker báo 406 —
// phép thử bắt được sai tham số.
func TestTopology_KhaiLaiThamSoNest_KhongPreconditionFailed(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	f := docFixtureRabbit(t)
	ctx := context.Background()

	t.Run("go-sau-nest", func(t *testing.T) {
		b.xoaSach(t)
		if err := khaiTheoFixture(b.amqpTho(t), f.topologyRabbit); err != nil {
			t.Fatalf("khai theo fixture Nest: %v", err)
		}
		if err := khaiGo(ctx, b.connMQ(t, b.host, b.port), pool); err != nil {
			t.Fatalf("Go khai sau Nest: %v", err)
		}
		soTopology(t, themID048(t, f.topologyRabbit), b.chupTopology(t))
	})

	t.Run("nest-sau-go", func(t *testing.T) {
		b.xoaSach(t)
		if err := khaiGo(ctx, b.connMQ(t, b.host, b.port), pool); err != nil {
			t.Fatalf("Go khai: %v", err)
		}
		if err := khaiTheoFixture(b.amqpTho(t), f.topologyRabbit); err != nil {
			t.Fatalf("khai theo fixture Nest sau Go: %v", err)
		}
		soTopology(t, themID048(t, f.topologyRabbit), b.chupTopology(t))
	})

	t.Run("doi-chung-durable-lat-bi-406", func(t *testing.T) {
		b.xoaSach(t)
		conn := b.amqpTho(t)
		if err := khaiTheoFixture(conn, f.topologyRabbit); err != nil {
			t.Fatal(err)
		}
		ch, err := conn.Channel()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ch.Close() }()
		_, err = ch.QueueDeclare("review.aggregation.created.q", false, false, false, false,
			amqp.Table{"x-dead-letter-exchange": "review.events.dlx"})
		var ae *amqp.Error
		if !errors.As(err, &ae) || ae.Code != amqp.PreconditionFailed {
			t.Fatalf("khai lại với durable=false: err = %v, muốn PRECONDITION_FAILED (406)", err)
		}
	})
}

// ---------------------------------------------------------------------------
// 2–4. Consumer

// TestConsumer_LoiVaoDLQ: handler lỗi ⇒ Nack(requeue=false) ⇒ message tới
// ĐÚNG DLQ, cho mọi consumer của consumerSP4a. DLQ đích suy từ fixture Nest (argument
// x-dead-letter-exchange của queue ⇒ binding "#" của DLX đó), không từ bảng
// Go: một DLX không có DLQ bind thì broker drop message và test đỏ (orders.dlx của Nest
// đúng là như vậy, Go thêm orders.dlq: ID-048). Tx của
// handler rollback: không dòng processed_events nào.
func TestConsumer_LoiVaoDLQ(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	f := docFixtureRabbit(t)
	c := b.connMQ(t, b.host, b.port)
	tho := b.amqpTho(t)
	if err := khaiTopologyMQ(c); err != nil {
		t.Fatal(err)
	}

	dlxCuaQueue := map[string]string{}
	for _, q := range f.Queues {
		if s, ok := q.Arguments["x-dead-letter-exchange"].(string); ok {
			dlxCuaQueue[q.Name] = s
		}
	}
	dlqCuaDLX := map[string]string{}
	for _, bd := range themID048(t, f.topologyRabbit).Bindings {
		if bd.RoutingKey == "#" && bd.DestinationType == "queue" {
			dlqCuaDLX[bd.Source] = bd.Destination
		}
	}

	loi := errors.New("handler lỗi cố ý")
	muon := map[string][]string{} // DLQ → queue nguồn
	m := consumerSP4a(pool, logImMQ())
	tong := 0
	for _, ten := range tenSap(m) {
		cs := m[ten]
		for i := range cs {
			cs[i].Handler, cs[i].HandlerSau = func(context.Context, pgx.Tx, []byte) error { return loi }, nil
			dlx, ok := dlxCuaQueue[cs[i].Queue]
			if !ok {
				t.Fatalf("queue %s: fixture Nest không có x-dead-letter-exchange", cs[i].Queue)
			}
			dlq, ok := dlqCuaDLX[dlx]
			if !ok {
				t.Fatalf("queue %s: DLX %s không có DLQ bind \"#\" trong fixture", cs[i].Queue, dlx)
			}
			muon[dlq] = append(muon[dlq], cs[i].Queue)
			tong++
		}
		chayWorker(t, ten, c, pool, cs, logImMQ())
	}
	for _, ten := range tenSap(m) {
		for _, cs := range m[ten] {
			gui(t, tho, cs.Exchange, cs.RoutingKey, "dlq-"+cs.Queue, "dlq-"+cs.Queue, []byte(`{"productId":"x"}`))
		}
	}

	dem := func() int {
		n := 0
		for dlq := range muon {
			if k := demSan(t, tho, dlq); k > 0 {
				n += k
			}
		}
		return n
	}
	choDen(t, 15*time.Second, fmt.Sprintf("%d message vào DLQ", tong), func() bool { return dem() >= tong })

	ch, err := tho.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()
	for dlq, nguon := range muon {
		var co []string
		for {
			d, ok, err := ch.Get(dlq, true)
			if err != nil {
				t.Fatalf("get %s: %v", dlq, err)
			}
			if !ok {
				break
			}
			xd, _ := d.Headers["x-death"].([]any)
			if len(xd) == 0 {
				t.Errorf("%s: message %s không có x-death", dlq, d.MessageId)
				continue
			}
			x, _ := xd[0].(amqp.Table)
			if x["reason"] != "rejected" {
				t.Errorf("%s: message %s x-death.reason = %v, muốn rejected", dlq, d.MessageId, x["reason"])
			}
			q, _ := x["queue"].(string)
			if d.MessageId != "dlq-"+q {
				t.Errorf("%s: message %s chết ở queue %s", dlq, d.MessageId, q)
			}
			co = append(co, q)
		}
		sort.Strings(co)
		sort.Strings(nguon)
		if !reflect.DeepEqual(co, nguon) {
			t.Errorf("%s: nhận từ %v, muốn %v", dlq, co, nguon)
		}
	}
	for _, ten := range tenSap(m) {
		for _, cs := range m[ten] {
			if n := demSan(t, tho, cs.Queue); n != 0 {
				t.Errorf("%s còn %d message (Nack phải requeue=false)", cs.Queue, n)
			}
		}
	}
	if n := demDongMQ(t, pool, `SELECT count(*) FROM platform.processed_events`); n != 0 {
		t.Errorf("processed_events có %d dòng, muốn 0 (tx của handler lỗi phải rollback)", n)
	}
}

// TestConsumer_GuiLai_ProcessedEventsChan: cùng event gửi lại ⇒
// processed_events chặn, handler chạy đúng một lần, message lặp vẫn được ack.
// Gồm: hai bản cùng x-event-id (giao song song trong prefetch — INSERT thứ hai
// chờ khoá PK rồi không ra dòng), hai bản chỉ có messageId, và event mà Nest
// đã xử lý (dòng processed_events với chuỗi consumer Nest có sẵn) ⇒ Go ack
// bỏ qua (quãng chạy chồng, Review Focus 1). Ack thật được kiểm sau Dung/Cho
// và đóng connection: message chưa ack sẽ quay lại queue.
func TestConsumer_GuiLai_ProcessedEventsChan(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	c := b.connMQ(t, b.host, b.port)
	tho := b.amqpTho(t)
	if err := khaiTopologyMQ(c); err != nil {
		t.Fatal(err)
	}
	ten, cs := consumerTheoQueue(t, pool, "review.aggregation.created.q")
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO platform.processed_events (event_id, consumer) VALUES ('nest-1', $1)`, cs.TenNest); err != nil {
		t.Fatal(err)
	}
	var dem demTheoKhoa
	var tong atomic.Int64
	cs.Handler = func(_ context.Context, _ pgx.Tx, body []byte) error {
		dem.them(khoaTrongThan(t, body))
		tong.Add(1)
		return nil
	}
	w := chayWorker(t, ten, c, pool, []inbox.Consumer{cs}, logImMQ())

	gui(t, tho, cs.Exchange, cs.RoutingKey, "m-lap-1", "lap-1", []byte(`{"k":"lap-1"}`))
	gui(t, tho, cs.Exchange, cs.RoutingKey, "m-lap-1b", "lap-1", []byte(`{"k":"lap-1"}`))
	gui(t, tho, cs.Exchange, cs.RoutingKey, "lap-2", "", []byte(`{"k":"lap-2"}`))
	gui(t, tho, cs.Exchange, cs.RoutingKey, "lap-2", "", []byte(`{"k":"lap-2"}`))
	gui(t, tho, cs.Exchange, cs.RoutingKey, "m-nest-1", "nest-1", []byte(`{"k":"nest-1"}`))

	choDen(t, 10*time.Second, "handler chạy cho lap-1 và lap-2", func() bool { return tong.Load() >= 2 })
	choDen(t, 10*time.Second, "queue nguồn hết message", func() bool { return demSan(t, tho, cs.Queue) == 0 })
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	if err := w.Dung(ctx); err != nil {
		t.Fatal(err)
	}
	if err := w.Cho(ctx); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()

	for k, muon := range map[string]int{"lap-1": 1, "lap-2": 1, "nest-1": 0} {
		if n := dem.lay(k); n != muon {
			t.Errorf("handler chạy %d lần cho %s, muốn %d", n, k, muon)
		}
	}
	if n := tong.Load(); n != 2 {
		t.Errorf("handler chạy tổng %d lần, muốn 2", n)
	}
	choDen(t, 5*time.Second, "connection đóng hẳn", func() bool { return !c.Connected() })
	if n := demSan(t, tho, cs.Queue); n != 0 {
		t.Errorf("sau khi đóng connection, %s còn %d message: có message chưa được ack", cs.Queue, n)
	}
	if n := demSan(t, tho, "review.events.dlq"); n != 0 {
		t.Errorf("review.events.dlq có %d message, muốn 0 (message lặp phải ack, không nack)", n)
	}
	for k, muon := range map[string]int{"lap-1": 1, "lap-2": 1, "nest-1": 1} {
		if n := demDongMQ(t, pool, `SELECT count(*) FROM platform.processed_events WHERE event_id = $1 AND consumer = $2`,
			k, cs.TenNest); n != muon {
			t.Errorf("processed_events(%s, %s) = %d dòng, muốn %d", k, cs.TenNest, n, muon)
		}
	}
}

// TestConsumer_Prefetch10: basic.qos 10 có hiệu lực trên broker thật — với
// handler chặn, đúng 10 message được giao (đang xử lý), 15 còn READY trong
// queue; management API báo prefetch_count 10 cho consumer. Thả handler ⇒ cả
// 25 xong.
func TestConsumer_Prefetch10(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	c := b.connMQ(t, b.host, b.port)
	tho := b.amqpTho(t)
	if err := khaiTopologyMQ(c); err != nil {
		t.Fatal(err)
	}
	ten, cs := consumerTheoQueue(t, pool, "product-view.product-created.q")
	nha := make(chan struct{})
	var dangChay, xong atomic.Int64
	cs.Handler = func(ctx context.Context, _ pgx.Tx, _ []byte) error {
		dangChay.Add(1)
		select {
		case <-nha:
		case <-ctx.Done():
		}
		xong.Add(1)
		return nil
	}
	chayWorker(t, ten, c, pool, []inbox.Consumer{cs}, logImMQ())
	const soTin = 25
	for i := 0; i < soTin; i++ {
		id := fmt.Sprintf("pf-%02d", i)
		gui(t, tho, cs.Exchange, cs.RoutingKey, id, id, []byte(`{}`))
	}

	choDen(t, 10*time.Second, "10 handler đang chạy", func() bool { return dangChay.Load() >= 10 })
	time.Sleep(700 * time.Millisecond) // broker không giao thêm khi đã đủ 10 chưa ack
	if n := dangChay.Load(); n != 10 {
		t.Errorf("handler đang chạy = %d, muốn đúng 10 (prefetch)", n)
	}
	if n := demSan(t, tho, cs.Queue); n != soTin-10 {
		t.Errorf("%s READY = %d, muốn %d", cs.Queue, n, soTin-10)
	}
	var consumers []struct {
		ConsumerTag   string `json:"consumer_tag"`
		PrefetchCount int    `json:"prefetch_count"`
		Queue         struct {
			Name string `json:"name"`
		} `json:"queue"`
	}
	choDen(t, 10*time.Second, "management thấy consumer của "+cs.Queue, func() bool {
		b.goi(t, http.MethodGet, "/api/consumers/%2F", nil, &consumers, false)
		for _, x := range consumers {
			if x.Queue.Name == cs.Queue {
				return true
			}
		}
		return false
	})
	for _, x := range consumers {
		if x.Queue.Name == cs.Queue && x.PrefetchCount != 10 {
			t.Errorf("consumer %s prefetch_count = %d, muốn 10", x.ConsumerTag, x.PrefetchCount)
		}
	}

	close(nha)
	choDen(t, 15*time.Second, "cả 25 message xong", func() bool { return xong.Load() == soTin })
	choDen(t, 5*time.Second, "queue hết message", func() bool { return demSan(t, tho, cs.Queue) == 0 })
}

// TestConsumer_NhieuKhoa: một consumer bind nhiều khoá nhận đủ tin của từng
// khoá trên một queue, handler biết khoá của delivery, và khoá không bind thì
// không tới.
func TestConsumer_NhieuKhoa(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	c := b.connMQ(t, b.host, b.port)
	tho := b.amqpTho(t)
	if err := khaiTopologyMQ(c); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	nhan := map[string]string{}
	cs := inbox.Consumer{TenNest: "thu-nhieu-khoa", Queue: "thu.nhieu-khoa.q", Exchange: "orders.events",
		RoutingKeys: []string{"order.placed", "order.paid"}, Durable: true,
		HandlerTin: func(_ context.Context, _ pgx.Tx, tin inbox.Tin) (func(context.Context), error) {
			return func(context.Context) {
				mu.Lock()
				defer mu.Unlock()
				nhan[tin.EventID] = tin.RoutingKey
			}, nil
		}}
	chayWorker(t, "thu", c, pool, []inbox.Consumer{cs}, logImMQ())
	muon := map[string]string{"nk-1": "order.placed", "nk-2": "order.paid"}
	for id, k := range muon {
		gui(t, tho, cs.Exchange, k, id, id, []byte(`{}`))
	}
	choDen(t, 10*time.Second, "đủ hai tin", func() bool { mu.Lock(); defer mu.Unlock(); return len(nhan) == 2 })
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(nhan, muon) {
		t.Errorf("nhận %v, muốn %v", nhan, muon)
	}
	var bind []struct {
		RoutingKey string `json:"routing_key"`
		Source     string `json:"source"`
	}
	b.goi(t, http.MethodGet, "/api/queues/%2F/"+cs.Queue+"/bindings", nil, &bind, false)
	var khoa []string
	for _, x := range bind {
		if x.Source == cs.Exchange {
			khoa = append(khoa, x.RoutingKey)
		}
	}
	slices.Sort(khoa)
	if !slices.Equal(khoa, []string{"order.paid", "order.placed"}) {
		t.Errorf("binding %q", khoa)
	}
}

// TestConsumer_DangKyLai: đăng ký lại của inbox trên broker thật (deferred
// Task 3).
//
//   - mat-ket-noi: đường tới broker đứt (proxy cắt rồi cho nối lại) khi một
//     message đang xử lý. Handler xong ⇒ tx commit (processed_events) nhưng
//     ack trên connection đã chết thất bại ⇒ broker trả message về queue.
//     mq.Conn nối lại, inbox đăng ký lại (Qos, khai, bind, Consume), message
//     được giao lại và processed_events chặn: handler KHÔNG chạy lần hai,
//     message được ack. Message mới sau đó được xử lý.
//   - broker-huy-consumer: queue bị xoá khi đang consume ⇒ broker gửi
//     basic.cancel, kênh giao đóng mà channel còn mở. inbox đăng ký lại trên
//     channel MỚI (khai lại queue đúng tham số Nest) và đóng channel cũ trong
//     khi một delivery của nó còn đang xử lý: ack của delivery đó thất bại
//     (log "inbox: ack/nack failed"), không panic, không treo; tx của nó vẫn
//     commit nên lần giao lại (nếu broker còn giữ message) bị processed_events
//     chặn. Message mới trên subscription mới được xử lý.
func TestConsumer_DangKyLai(t *testing.T) {
	t.Run("mat-ket-noi", func(t *testing.T) {
		b := moBroker(t)
		pool := poolMQ(t)
		px := moProxy(t, net.JoinHostPort(b.host, strconv.Itoa(b.port)))
		c := b.connMQ(t, "127.0.0.1", px.cong())
		tho := b.amqpTho(t)
		if err := khaiTopologyMQ(c); err != nil {
			t.Fatal(err)
		}
		ten, cs := consumerTheoQueue(t, pool, "review.aggregation.edited.q")
		nha := make(chan struct{})
		var dem demTheoKhoa
		vao := make(chan string, 10)
		cs.Handler = func(_ context.Context, _ pgx.Tx, body []byte) error {
			k := khoaTrongThan(t, body)
			dem.them(k)
			vao <- k
			if k == "rc-1" {
				<-nha
			}
			return nil
		}
		w := chayWorker(t, ten, c, pool, []inbox.Consumer{cs}, logImMQ())

		gui(t, tho, cs.Exchange, cs.RoutingKey, "rc-1", "rc-1", []byte(`{"k":"rc-1"}`))
		if k := <-vao; k != "rc-1" {
			t.Fatalf("handler nhận %s", k)
		}
		px.catHet()
		choDen(t, 5*time.Second, "mq.Conn thấy mất kết nối", func() bool { return !c.Connected() })
		px.noiLai()
		close(nha) // tx commit; ack trên connection chết thất bại ⇒ broker requeue
		choDen(t, 15*time.Second, "mq.Conn nối lại", func() bool { return c.Connected() })

		gui(t, tho, cs.Exchange, cs.RoutingKey, "rc-2", "rc-2", []byte(`{"k":"rc-2"}`))
		choDen(t, 15*time.Second, "message mới được xử lý sau đăng ký lại", func() bool { return dem.lay("rc-2") == 1 })
		choDen(t, 10*time.Second, "queue hết message (rc-1 giao lại đã ack)", func() bool { return demSan(t, tho, cs.Queue) == 0 })
		ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
		defer huy()
		_ = w.Dung(ctx)
		if err := w.Cho(ctx); err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
		choDen(t, 5*time.Second, "connection đóng", func() bool { return !c.Connected() })
		if n := demSan(t, tho, cs.Queue); n != 0 {
			t.Errorf("%s còn %d message sau khi đóng: chưa ack", cs.Queue, n)
		}
		if n := dem.lay("rc-1"); n != 1 {
			t.Errorf("handler chạy %d lần cho rc-1, muốn 1 (lần giao lại phải bị processed_events chặn)", n)
		}
		if n := demDongMQ(t, pool, `SELECT count(*) FROM platform.processed_events WHERE consumer = $1`, cs.TenNest); n != 2 {
			t.Errorf("processed_events có %d dòng, muốn 2", n)
		}
	})

	t.Run("broker-huy-consumer", func(t *testing.T) {
		b := moBroker(t)
		pool := poolMQ(t)
		f := docFixtureRabbit(t)
		c := b.connMQ(t, b.host, b.port)
		tho := b.amqpTho(t)
		if err := khaiTopologyMQ(c); err != nil {
			t.Fatal(err)
		}
		ten, cs := consumerTheoQueue(t, pool, "review.aggregation.removed.q")
		nha := make(chan struct{})
		var dem demTheoKhoa
		vao := make(chan string, 10)
		cs.Handler = func(_ context.Context, _ pgx.Tx, body []byte) error {
			k := khoaTrongThan(t, body)
			dem.them(k)
			vao <- k
			if k == "huy-1" {
				<-nha
			}
			return nil
		}
		var nhatKy bufLog
		w := chayWorker(t, ten, c, pool, []inbox.Consumer{cs}, slog.New(slog.NewTextHandler(&nhatKy, nil)))

		gui(t, tho, cs.Exchange, cs.RoutingKey, "huy-1", "huy-1", []byte(`{"k":"huy-1"}`))
		if k := <-vao; k != "huy-1" {
			t.Fatalf("handler nhận %s", k)
		}
		b.goi(t, http.MethodDelete, "/api/queues/%2F/"+url.PathEscape(cs.Queue), nil, nil, false)
		choDen(t, 15*time.Second, "inbox khai lại queue và đăng ký lại", func() bool {
			return strings.Contains(nhatKy.String(), "inbox: consumer re-subscribed")
		})
		gui(t, tho, cs.Exchange, cs.RoutingKey, "huy-2", "huy-2", []byte(`{"k":"huy-2"}`))
		choDen(t, 10*time.Second, "message mới được xử lý", func() bool { return dem.lay("huy-2") == 1 })

		close(nha) // delivery của channel cũ (đã đóng) trả lời ⇒ ack thất bại, chỉ log
		choDen(t, 10*time.Second, "log ack thất bại của delivery thuộc channel cũ", func() bool {
			return strings.Contains(nhatKy.String(), "inbox: ack/nack failed")
		})
		ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
		defer huy()
		_ = w.Dung(ctx)
		if err := w.Cho(ctx); err != nil {
			t.Fatalf("Cho sau broker-cancel: %v", err)
		}
		if n := demDongMQ(t, pool, `SELECT count(*) FROM platform.processed_events WHERE event_id = 'huy-1'`); n != 1 {
			t.Errorf("processed_events(huy-1) = %d, muốn 1 (tx commit dù ack thất bại)", n)
		}
		// Queue khai lại đúng tham số Nest.
		var q topoQueue
		b.goi(t, http.MethodGet, "/api/queues/%2F/"+url.PathEscape(cs.Queue), nil, &q, false)
		for _, nq := range f.Queues {
			if nq.Name == cs.Queue && !reflect.DeepEqual(nq, q) {
				t.Errorf("queue khai lại = %+v, Nest = %+v", q, nq)
			}
		}
	})
}

// TestTopology_MatDinhNghia_PhucHoi: broker mất definitions (khởi động lại
// không giữ dữ liệu: mọi connection đứt, mọi exchange và queue mất).
// Golevelup chạy lại setupInitChannel (exchange, DLQ, binding DLQ) trên
// channel mới sau mỗi lần nối lại, trước setup của subscriber; Go phải phục
// hồi tương đương (final review I1).
//
//   - publisher: chỉ có outbox publisher (không consumer nào khai giùm):
//     channel confirm mới khai lại topology, nhịp ĐẦU sau khi nối lại publish
//     được (không 404 ⇒ nack ⇒ retry, rồi FAILED), DLQ có lại.
//   - consumer: inbox đăng ký lại khai lại topology chung rồi queue + bind
//     (không NOT_FOUND ở QueueBind); event outbox publish sau đó tới
//     consumer; message handler lỗi tới review.events.dlq (DLQ khai lại và
//     bind).
func TestTopology_MatDinhNghia_PhucHoi(t *testing.T) {
	// moi dựng broker sạch, proxy, mq.Conn qua proxy (đã khai topology) và
	// outbox publisher thật.
	moi := func(t *testing.T) (*brokerThu, *pgxpool.Pool, *proxyTCP, *mq.Conn, *outbox.Publisher) {
		b := moBroker(t)
		pool := poolMQ(t)
		px := moProxy(t, net.JoinHostPort(b.host, strconv.Itoa(b.port)))
		c := b.connMQ(t, "127.0.0.1", px.cong())
		if err := khaiTopologyMQ(c); err != nil {
			t.Fatal(err)
		}
		return b, pool, px, c, publisherThat(pool, c)
	}
	// seed chèn một event review.created (ProductReview ⇒ review.events).
	seed := func(t *testing.T, pool *pgxpool.Pool, k string) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(context.Background(), `INSERT INTO platform.outbox_events
			(aggregate_type, aggregate_id, event_type, payload) VALUES ('ProductReview', $1, 'review.created', jsonb_build_object('k', $1::text))
			RETURNING id`, k).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// motNhip: một nhịp publisher phải publish đúng một event.
	motNhip := func(t *testing.T, p *outbox.Publisher, moTa string) {
		t.Helper()
		if daPhat, thatBai, err := p.MotNhip(context.Background()); err != nil || daPhat != 1 || thatBai != 0 {
			t.Fatalf("nhịp %s: daPhat=%d thatBai=%d err=%v, muốn 1, 0, nil", moTa, daPhat, thatBai, err)
		}
	}
	// matDinhNghia: "broker khởi động lại mất dữ liệu" — cắt đường, xoá mọi
	// queue/exchange, cho nối lại, chờ mq.Conn nối lại.
	matDinhNghia := func(t *testing.T, b *brokerThu, px *proxyTCP, c *mq.Conn) {
		t.Helper()
		px.catHet()
		choDen(t, 5*time.Second, "mq.Conn thấy mất kết nối", func() bool { return !c.Connected() })
		b.xoaSach(t)
		var ex topoExchange
		b.goi(t, http.MethodGet, "/api/exchanges/%2F/review.events", nil, &ex, true)
		if ex.Name != "" {
			t.Fatalf("review.events vẫn còn sau xoaSach: %+v", ex)
		}
		px.noiLai()
		choDen(t, 15*time.Second, "mq.Conn nối lại", func() bool { return c.Connected() })
	}

	t.Run("publisher", func(t *testing.T) {
		b, pool, px, c, p := moi(t)
		seed(t, pool, "truoc")
		motNhip(t, p, "trước khi mất definitions") // publisher đã có channel
		matDinhNghia(t, b, px, c)

		id := seed(t, pool, "sau")
		motNhip(t, p, "đầu tiên sau khi nối lại") // channel mới khai lại exchange ⇒ không 404
		if d := docOutbox(t, pool, id); d.Status != "PUBLISHED" || d.RetryCount != 0 {
			t.Errorf("event sau = %+v, muốn PUBLISHED, retry 0", d)
		}
		tho := b.amqpTho(t)
		for _, q := range mq.DLQs {
			if n := demSan(t, tho, q.Ten); n != 0 {
				t.Errorf("DLQ %s: %d message (-1 = không có), muốn có lại và rỗng", q.Ten, n)
			}
		}
	})

	t.Run("consumer", func(t *testing.T) {
		b, pool, px, c, p := moi(t)
		ten, cs := consumerTheoQueue(t, pool, "review.aggregation.created.q")
		var dem demTheoKhoa
		cs.Handler = func(_ context.Context, _ pgx.Tx, body []byte) error {
			k := khoaTrongThan(t, body)
			dem.them(k)
			if k == "loi" {
				return errors.New("handler lỗi giả")
			}
			return nil
		}
		var nhatKy bufLog
		chayWorker(t, ten, c, pool, []inbox.Consumer{cs}, slog.New(slog.NewTextHandler(&nhatKy, nil)))

		seed(t, pool, "truoc")
		motNhip(t, p, "trước khi mất definitions")
		choDen(t, 10*time.Second, "consumer nhận event trước", func() bool { return dem.lay("truoc") == 1 })
		matDinhNghia(t, b, px, c)
		choDen(t, 15*time.Second, "inbox khai lại topology và đăng ký lại", func() bool {
			return strings.Contains(nhatKy.String(), "inbox: consumer re-subscribed")
		})
		if s := nhatKy.String(); strings.Contains(s, "NOT_FOUND") {
			t.Errorf("đăng ký lại gặp NOT_FOUND (thiếu khai lại topology):\n%s", s)
		}

		seed(t, pool, "sau")
		motNhip(t, p, "đầu tiên sau khi nối lại")
		choDen(t, 10*time.Second, "consumer nhận event sau khi phục hồi", func() bool { return dem.lay("sau") == 1 })

		seed(t, pool, "loi")
		motNhip(t, p, "event handler lỗi")
		tho := b.amqpTho(t)
		choDen(t, 10*time.Second, "message lỗi tới review.events.dlq (DLQ khai lại và bind)", func() bool {
			return demSan(t, tho, "review.events.dlq") == 1
		})
	})
}

// ---------------------------------------------------------------------------
// 5. Publisher

// seedOutbox chèn n event PENDING (aggregateType SearchSync ⇒ search.events)
// và trả id của chúng.
func seedOutbox(t *testing.T, pool *pgxpool.Pool, n int, nhan string) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		var id int64
		if err := pool.QueryRow(context.Background(), `INSERT INTO platform.outbox_events
			(aggregate_type, aggregate_id, event_type, payload) VALUES ('SearchSync', $1, 'p-thu.broker', '{"a":1}')
			RETURNING id`, fmt.Sprintf("%s-%d", nhan, i)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

type dongOutbox struct {
	Status     string
	RetryCount int
	CoHenLai   bool // next_retry_at có giá trị
	LastError  string
}

func docOutbox(t *testing.T, pool *pgxpool.Pool, id int64) dongOutbox {
	t.Helper()
	var d dongOutbox
	if err := pool.QueryRow(context.Background(), `SELECT status::text, retry_count,
		next_retry_at IS NOT NULL, COALESCE(last_error, '') FROM platform.outbox_events WHERE id = $1`, id).
		Scan(&d.Status, &d.RetryCount, &d.CoHenLai, &d.LastError); err != nil {
		t.Fatal(err)
	}
	return d
}

// kiemRetryMot: event về nhánh retry đúng luật (retry_count 1 < max 5 ⇒ vẫn
// PENDING, next_retry_at = NOW() + 1² giây, last_error nguyên chữ Nest).
// NOW() là giờ BẮT ĐẦU tx của nhịp (như Nest), nên sau một nhịp bị chặn 2 s
// next_retry_at đã ở quá khứ — chỉ kiểm là có giá trị.
func kiemRetryMot(t *testing.T, pool *pgxpool.Pool, ids []int64) {
	t.Helper()
	muon := dongOutbox{Status: "PENDING", RetryCount: 1, CoHenLai: true, LastError: "AMQP publish returned false"}
	for _, id := range ids {
		if d := docOutbox(t, pool, id); d != muon {
			t.Errorf("event %d = %+v, muốn %+v", id, d, muon)
		}
	}
}

// phatHetSauKhiPhucHoi đưa next_retry_at của các event về tới hạn rồi chạy
// nhịp tới khi mọi event đã PUBLISHED.
func phatHetSauKhiPhucHoi(t *testing.T, p *outbox.Publisher, pool *pgxpool.Pool, ids []int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE platform.outbox_events SET next_retry_at = NULL
		WHERE id = ANY($1) AND status = 'PENDING'`, ids); err != nil {
		t.Fatal(err)
	}
	choDen(t, 20*time.Second, "mọi event PUBLISHED sau khi broker phục hồi", func() bool {
		if _, _, err := p.MotNhip(context.Background()); err != nil {
			t.Logf("nhịp: %v", err)
		}
		for _, id := range ids {
			if docOutbox(t, pool, id).Status != "PUBLISHED" {
				time.Sleep(200 * time.Millisecond)
				return false
			}
		}
		return true
	})
}

func publisherThat(pool *pgxpool.Pool, c *mq.Conn) *outbox.Publisher {
	return outbox.NewPublisher(pool, c.NewPublisher(), breaker.New(outbox.CauHinhBreaker(0, 0), logImMQ(), nil), logImMQ())
}

// hanNhip: nhịp có event gặp broker đứt/treo phải xong trước breaker timeout
// + 1 s (spec §6.3 ý 5, plan Task 13).
var hanNhip = outbox.CauHinhBreaker(0, 0).Timeout + time.Second

// demGoroutine đọc runtime.NumGoroutine sau khi các goroutine ngắn ngủi lắng
// xuống (GC, timer của pgx...): lấy min trong 300 ms.
func demGoroutine() int {
	n := runtime.NumGoroutine()
	for i := 0; i < 6; i++ {
		time.Sleep(50 * time.Millisecond)
		if k := runtime.NumGoroutine(); k < n {
			n = k
		}
	}
	return n
}

// nhipBiChan chạy soNhip nhịp, mỗi nhịp một event mới, khi đường tới broker
// không đi được (treo / connection.blocked): mỗi nhịp phải xong trong hanNhip,
// event về nhánh retry; trả số goroutine tăng thêm so với g0 và thời gian của
// từng nhịp.
func nhipBiChan(t *testing.T, p *outbox.Publisher, pool *pgxpool.Pool, soNhip int, g0 int) (ids []int64, tang int, thoiGian []time.Duration) {
	t.Helper()
	for i := 0; i < soNhip; i++ {
		id := seedOutbox(t, pool, 1, fmt.Sprintf("chan-%d", i))
		bd := time.Now()
		daPhat, thatBai, err := p.MotNhip(context.Background())
		dur := time.Since(bd)
		if err != nil || daPhat != 0 || thatBai < 1 {
			t.Fatalf("nhịp %d: daPhat=%d thatBai=%d err=%v, muốn 0, ≥1, nil", i, daPhat, thatBai, err)
		}
		if dur >= hanNhip {
			t.Errorf("nhịp %d kéo dài %v, muốn < %v (breaker timeout + 1 s)", i, dur, hanNhip)
		}
		t.Logf("nhịp %d bị chặn xong sau %v", i, dur.Round(time.Millisecond))
		thoiGian = append(thoiGian, dur)
		kiemRetryMot(t, pool, id)
		// Hoãn event vừa hỏng để nhịp sau chỉ có đúng một event mới: mỗi event
		// bị chặn tốn trọn breaker timeout, hạn hanNhip tính cho một publish.
		if _, err := pool.Exec(context.Background(), `UPDATE platform.outbox_events
			SET next_retry_at = NOW() + interval '1 hour' WHERE id = ANY($1)`, id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id...)
	}
	tang = demGoroutine() - g0
	return ids, tang, thoiGian
}

// idKenhMoi mở một channel thăm trên c, đọc id mà amqp091 cấp rồi đóng nó.
// Bộ cấp id của amqp091 (allocator.next) xoay vòng tăng dần, không lấy lại id
// vừa trả, nên hiệu id của hai lần thăm trừ 1 là số channel id đã cấp ở giữa
// (channel_max 2047 là trần của số này trên một connection). id là field
// không xuất của *amqp.Channel: đọc bằng reflect (chỉ đọc).
func idKenhMoi(t *testing.T, c *mq.Conn) int {
	t.Helper()
	ch, err := c.Channel()
	if err != nil {
		t.Fatalf("mở channel thăm: %v", err)
	}
	id := int(reflect.ValueOf(ch).Elem().FieldByName("id").Uint())
	_ = ch.Close()
	return id
}

// TestPublisher_BrokerTat_TraVeNgay: broker tắt/đơ giữa nhịp publisher ⇒
// publish trả lỗi trong hạn breaker, tx không treo, event ở lại PENDING với
// retry_count=1 (spec §6.3 ý 5; Review Focus 2).
//
//   - cat-giua-nhip: đường tới broker treo rồi bị cắt hẳn (đóng socket) khi
//     publish đang chờ confirm: confirm đang chờ thành nack ngay, cả nhịp xong
//     trong hanNhip, mọi event về nhánh retry; nhịp kế khi còn mất kết nối
//     trả ngay (ErrMatKetNoi, không chạm breaker); broker về ⇒ event được
//     publish.
//   - treo: broker nhận TCP mà không trả gì (proxy ngừng chuyển byte,
//     connection không đóng, KHÔNG có connection.blocked): mỗi nhịp xong sau
//     đúng breaker timeout (2 s) thay vì treo tới khi tx 30 s hết hạn
//     (deferred T2 (b), T7 mục 5). Goroutine: mỗi publish bị treo để lại ≤ 2
//     goroutine (lượt gửi đang chờ socket và goroutine đóng channel), và TẤT
//     CẢ được giải phóng khi đường thông lại. Fail nhanh theo NotifyBlocked
//     (ID-042) KHÔNG áp dụng ở đây — đường treo không phải broker chặn, nên
//     mức "≤ 2 mỗi publish" giữ nguyên và ca này kiểm nó vẫn như cũ. Breaker
//     rabbitmq-publish KHÔNG chặn trên số này khi publish tuần tự — 2 s mỗi
//     lần thì cửa sổ lăn 10 s chỉ có ≤ 5 lượt, dưới volumeThreshold 10 nên
//     breaker không bao giờ mở; chặn trên thật là lúc đường thông lại hay
//     connection chết (heartbeat).
//   - connection-blocked: memory alarm thật của broker (rabbitmqctl
//     set_vm_memory_high_watermark 0 ⇒ connection.blocked). ID-042 ("Bỏ qua
//     nhịp"): lượt publish đang chờ lúc connection bị chặn trả mq.ErrBiChan
//     ngay và dừng lô; các nhịp sau bỏ qua hẳn (không SQL, không publish).
//     Suốt alarm mọi event ở nguyên PENDING retry_count 0, không
//     next_retry_at; chỉ lượt đang chờ lúc bị chặn để lại ≤ 2 goroutine (cả
//     ca, không theo số nhịp); mq.Publisher gọi thẳng trả mq.ErrBiChan ngay,
//     không mở channel (đo bằng id channel amqp091 cấp: không tăng suốt quãng
//     bị chặn); bỏ chặn ⇒ các nhịp kế tự publish hết, không cần sửa dòng. Chỉ
//     chạy khi rabbitmqctl dùng được (local); CI Skip. Ngưỡng được trả lại
//     trong t.Cleanup; GIẾT tiến trình test giữa chừng (Ctrl-C hai lần, kill,
//     timeout của go test) thì cleanup không chạy và broker local KẸT memory
//     alarm (mọi publisher bị chặn) — gỡ bằng
//     `rabbitmqctl set_vm_memory_high_watermark 0.4`.
func TestPublisher_BrokerTat_TraVeNgay(t *testing.T) {
	t.Run("cat-giua-nhip", func(t *testing.T) {
		b := moBroker(t)
		pool := poolMQ(t)
		px := moProxy(t, net.JoinHostPort(b.host, strconv.Itoa(b.port)))
		c := b.connMQ(t, "127.0.0.1", px.cong())
		if err := khaiTopologyMQ(c); err != nil {
			t.Fatal(err)
		}
		p := publisherThat(pool, c)
		am := seedOutbox(t, pool, 1, "am")
		if n, _, err := p.MotNhip(context.Background()); err != nil || n != 1 {
			t.Fatalf("nhịp khởi động: daPhat=%d err=%v", n, err)
		}

		ids := seedOutbox(t, pool, 2, "cat")
		px.treo()
		go func() { time.Sleep(300 * time.Millisecond); px.catHet() }()
		bd := time.Now()
		daPhat, thatBai, err := p.MotNhip(context.Background())
		dur := time.Since(bd)
		if err != nil || daPhat != 0 || thatBai != 2 {
			t.Fatalf("nhịp bị cắt: daPhat=%d thatBai=%d err=%v, muốn 0, 2, nil", daPhat, thatBai, err)
		}
		if dur >= hanNhip {
			t.Errorf("nhịp bị cắt kéo dài %v, muốn < %v", dur, hanNhip)
		}
		t.Logf("nhịp bị cắt giữa chừng xong sau %v (cắt ở 300 ms)", dur.Round(time.Millisecond))
		kiemRetryMot(t, pool, ids)

		choDen(t, 5*time.Second, "mq.Conn thấy mất kết nối", func() bool { return !c.Connected() })
		them := seedOutbox(t, pool, 1, "mat")
		bd = time.Now()
		if _, thatBai, err := p.MotNhip(context.Background()); err != nil || thatBai < 1 {
			t.Fatalf("nhịp khi mất kết nối: thatBai=%d err=%v", thatBai, err)
		}
		if dur := time.Since(bd); dur >= time.Second {
			t.Errorf("nhịp khi mất kết nối kéo dài %v, muốn trả ngay (< 1 s)", dur)
		}
		kiemRetryMot(t, pool, them)

		px.noiLai()
		choDen(t, 15*time.Second, "mq.Conn nối lại", func() bool { return c.Connected() })
		phatHetSauKhiPhucHoi(t, p, pool, append(append(ids, them...), am...))
	})

	t.Run("treo", func(t *testing.T) {
		b := moBroker(t)
		pool := poolMQ(t)
		px := moProxy(t, net.JoinHostPort(b.host, strconv.Itoa(b.port)))
		c := b.connMQ(t, "127.0.0.1", px.cong())
		if err := khaiTopologyMQ(c); err != nil {
			t.Fatal(err)
		}
		p := publisherThat(pool, c)
		seedOutbox(t, pool, 1, "am")
		if n, _, err := p.MotNhip(context.Background()); err != nil || n != 1 {
			t.Fatalf("nhịp khởi động: daPhat=%d err=%v", n, err)
		}
		g0 := demGoroutine()
		px.treo()
		const soNhip = 3
		ids, tang, thoiGian := nhipBiChan(t, p, pool, soNhip, g0)
		t.Logf("goroutine: trước %d, sau %d nhịp bị treo +%d", g0, soNhip, tang)
		// Treo không phải connection.blocked: ≤ 2 goroutine mỗi publish như
		// trước ID-042 (xem doc của test), và mỗi nhịp vẫn chờ trọn breaker
		// timeout chứ không fail nhanh.
		if tang > 2*soNhip+2 {
			t.Errorf("goroutine tăng %d sau %d publish bị treo, muốn ≤ %d (≤ 2 mỗi publish)", tang, soNhip, 2*soNhip+2)
		}
		hetGio := outbox.CauHinhBreaker(0, 0).Timeout
		for i, d := range thoiGian {
			if d < hetGio-100*time.Millisecond {
				t.Errorf("nhịp treo %d xong sau %v, muốn ≈ breaker timeout %v (treo không fail nhanh)", i, d, hetGio)
			}
		}
		if !c.Connected() {
			t.Fatal("connection phải còn sống khi chỉ treo (ca này không phải mất kết nối)")
		}
		if c.BiChan() {
			t.Fatal("treo bằng proxy không phải connection.blocked, mà mq.Conn báo bị chặn")
		}
		px.tha()
		choDen(t, 10*time.Second, "goroutine bị treo được giải phóng khi đường thông", func() bool { return demGoroutine() <= g0+2 })
		phatHetSauKhiPhucHoi(t, p, pool, ids)
	})

	t.Run("connection-blocked", func(t *testing.T) {
		b := moBroker(t)
		ctl := rabbitmqctlDungDuoc(t)
		pool := poolMQ(t)
		c := b.connMQ(t, b.host, b.port)
		if err := khaiTopologyMQ(c); err != nil {
			t.Fatal(err)
		}
		p := publisherThat(pool, c)
		seedOutbox(t, pool, 1, "am")
		if n, _, err := p.MotNhip(context.Background()); err != nil || n != 1 {
			t.Fatalf("nhịp khởi động: daPhat=%d err=%v", n, err)
		}
		nguong := docNguongBoNho(t, ctl)
		tho := b.amqpTho(t)
		bao := tho.NotifyBlocked(make(chan amqp.Blocking, 4))
		idTruoc := idKenhMoi(t, c)
		g0 := demGoroutine() // sau khi mở tho: goroutine của nó không tính vào phần tăng
		// Từ đây broker ở memory alarm tới khi đặt lại ngưỡng. Process bị giết
		// trước cleanup ⇒ broker local kẹt alarm; gỡ tay:
		// rabbitmqctl set_vm_memory_high_watermark 0.4
		chayCtl(t, ctl, "set_vm_memory_high_watermark", "0")
		t.Cleanup(func() { chayCtl(t, ctl, "set_vm_memory_high_watermark", nguong) })
		choBlocked(t, tho, bao, true)

		// c đã publish (nhịp khởi động) nên broker thường báo connection.blocked
		// cho c ngay khi alarm bật và nhịp 0 đã bỏ qua từ đầu (RabbitMQ 3.12.1
		// local); nếu thông báo tới muộn, lượt publish đầu của nhịp 0 chạm alarm
		// và trả mq.ErrBiChan ngay khi tin tới, lô dừng ở đó (event ấy ở nguyên).
		// Các nhịp sau thấy BiChan và bỏ qua. Mỗi nhịp thêm event mới: không
		// event nào bị chạm.
		const soNhip = 8
		var ids []int64
		for i := 0; i < soNhip; i++ {
			ids = append(ids, seedOutbox(t, pool, 2, fmt.Sprintf("chan-%d", i))...)
			bd := time.Now()
			daPhat, thatBai, err := p.MotNhip(context.Background())
			dur := time.Since(bd)
			if err != nil || daPhat != 0 || thatBai != 0 {
				t.Fatalf("nhịp bị chặn %d: daPhat=%d thatBai=%d err=%v, muốn 0, 0, nil (bỏ qua, không đi nhánh retry)",
					i, daPhat, thatBai, err)
			}
			t.Logf("nhịp bị chặn %d xong sau %v", i, dur.Round(time.Millisecond))
			if dur >= hanNhip {
				t.Errorf("nhịp bị chặn %d kéo dài %v, muốn < %v", i, dur, hanNhip)
			}
			if i > 0 && dur >= 100*time.Millisecond {
				t.Errorf("nhịp bị chặn %d kéo dài %v, muốn trả ngay (< 100 ms, bỏ qua nhịp)", i, dur)
			}
			if i == 0 && !c.BiChan() {
				t.Fatal("mq.Conn không thấy connection.blocked sau khi publish trong alarm")
			}
		}
		nguyen := dongOutbox{Status: "PENDING"}
		for _, id := range ids {
			if d := docOutbox(t, pool, id); d != nguyen {
				t.Errorf("event %d trong alarm = %+v, muốn %+v (không retry_count, không next_retry_at)", id, d, nguyen)
			}
		}
		tang := demGoroutine() - g0
		t.Logf("goroutine: trước %d, sau %d nhịp bị chặn +%d", g0, soNhip, tang)
		// Chỉ lượt đang chờ lúc bị chặn để lại goroutine (lượt gửi chờ socket
		// và goroutine đóng channel): ≤ 2 cho cả ca, cộng 2 dư như mức cũ.
		if tang > 2+2 {
			t.Errorf("goroutine tăng %d sau %d nhịp bị chặn, muốn ≤ 4 (không tăng theo số nhịp)", tang, soNhip)
		}
		pt := c.NewPublisher()
		bd := time.Now()
		err := pt.Publish(context.Background(), mq.TinNhan{Exchange: "search.events", RoutingKey: "p-thu.broker"})
		if !errors.Is(err, mq.ErrBiChan) || time.Since(bd) > 50*time.Millisecond {
			t.Errorf("Publish khi bị chặn = %v sau %v, muốn mq.ErrBiChan ngay", err, time.Since(bd))
		}
		t.Logf("lỗi khi bị chặn: %v", err)

		chayCtl(t, ctl, "set_vm_memory_high_watermark", nguong)
		choBlocked(t, nil, bao, false)
		choDen(t, 10*time.Second, "mq.Conn thấy connection.unblocked", func() bool { return !c.BiChan() })
		// Không channel nào được mở trên c suốt quãng bị chặn: lượt đầu dùng
		// channel có sẵn, các lượt sau không tới bước mở channel.
		if soCap := idKenhMoi(t, c) - idTruoc - 1; soCap != 0 {
			t.Errorf("amqp091 cấp %d channel id trên c trong quãng bị chặn, muốn 0", soCap)
		}
		choDen(t, 10*time.Second, "goroutine bị chặn được giải phóng khi bỏ chặn", func() bool { return demGoroutine() <= g0+2 })
		// Event tự đi tiếp: không sửa next_retry_at, chỉ chạy nhịp.
		choDen(t, 20*time.Second, "mọi event PUBLISHED sau khi bỏ chặn (không sửa dòng)", func() bool {
			if _, _, err := p.MotNhip(context.Background()); err != nil {
				t.Logf("nhịp: %v", err)
			}
			for _, id := range ids {
				if docOutbox(t, pool, id).Status != "PUBLISHED" {
					time.Sleep(200 * time.Millisecond)
					return false
				}
			}
			return true
		})
		for _, id := range ids {
			if d := docOutbox(t, pool, id); d.RetryCount != 0 {
				t.Errorf("event %d PUBLISHED với retry_count %d, muốn 0", id, d.RetryCount)
			}
		}
	})
}

// rabbitmqctlDungDuoc: đường dẫn rabbitmqctl nếu nó điều khiển được node (ca
// memory alarm); không thì Skip.
func rabbitmqctlDungDuoc(t *testing.T) string {
	t.Helper()
	ctl, err := exec.LookPath("rabbitmqctl")
	if err != nil {
		t.Skip("không có rabbitmqctl (CI): ca connection.blocked thật chỉ chạy local; ca treo bằng proxy đã phủ cùng đường code")
	}
	ctx, huy := context.WithTimeout(context.Background(), 20*time.Second)
	defer huy()
	if out, err := exec.CommandContext(ctx, ctl, "-q", "status").CombinedOutput(); err != nil {
		t.Skipf("rabbitmqctl không điều khiển được node: %v %s", err, out)
	}
	return ctl
}

func chayCtl(t *testing.T, ctl string, args ...string) string {
	t.Helper()
	ctx, huy := context.WithTimeout(context.Background(), 20*time.Second)
	defer huy()
	out, err := exec.CommandContext(ctx, ctl, append([]string{"-q"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("rabbitmqctl %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// docNguongBoNho: vm_memory_high_watermark hiện tại (tương đối) để trả lại
// sau test; dạng khác (absolute) ⇒ Skip, không đoán.
func docNguongBoNho(t *testing.T, ctl string) string {
	t.Helper()
	v := chayCtl(t, ctl, "eval", "vm_memory_monitor:get_vm_memory_high_watermark().")
	if _, err := strconv.ParseFloat(v, 64); err != nil {
		t.Skipf("vm_memory_high_watermark = %q, không phải tỉ lệ: không đặt lại được an toàn", v)
	}
	return v
}

// choBlocked chờ connection.blocked (active) hay connection.unblocked trên
// bao. Broker chỉ chặn (và báo) connection khi nó publish trong lúc alarm, nên
// khi chờ chặn, tho publish một message rác (exchange mặc định, routing key
// không queue nào) mỗi giây.
func choBlocked(t *testing.T, tho *amqp.Connection, bao <-chan amqp.Blocking, active bool) {
	t.Helper()
	var ch *amqp.Channel
	if tho != nil {
		var err error
		if ch, err = tho.Channel(); err != nil {
			t.Fatal(err)
		}
	}
	het := time.After(15 * time.Second)
	nhip := time.NewTicker(time.Second)
	defer nhip.Stop()
	for {
		if ch != nil {
			_ = ch.PublishWithContext(context.Background(), "", "p-thu.khong-co-queue", false, false, amqp.Publishing{Body: []byte("x")})
		}
		select {
		case x := <-bao:
			if x.Active == active {
				return
			}
		case <-nhip.C:
		case <-het:
			t.Fatalf("không nhận connection.blocked active=%v sau 15 s", active)
		}
	}
}

// TestPublisher_ThuocTinhKhopNest: message outbox Go gửi qua broker thật có
// đúng thuộc tính và body như message publisher Nest 475ac71 gửi cho cùng dòng
// outbox (fixture tin_nhan_outbox, chụp bằng p-chup-topology.sh): không
// content-type (ruling R-4), delivery_mode 2, message_id/type/header như Nest,
// có timestamp; body là JSON.stringify của payload jsonb (số > 2^53 làm tròn
// như V8, 1.50 ⇒ 1.5; D12, Review Focus 5). traceparent của Nest bỏ qua: Go
// không có OpenTelemetry (ID-040, ruling R-5).
func TestPublisher_ThuocTinhKhopNest(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	f := docFixtureRabbit(t)
	c := b.connMQ(t, b.host, b.port)
	if err := khaiTopologyMQ(c); err != nil {
		t.Fatal(err)
	}
	const qBat = "p-chup.thuoc-tinh.q"
	ch, err := b.amqpTho(t).Channel()
	if err != nil {
		t.Fatal(err)
	}
	// durable (xoá trong cleanup): queue transient không exclusive là tính năng
	// deprecated transient_nonexcl_queues của RabbitMQ 3.13+; exclusive cũng
	// không được vì management API đọc message (/get) qua connection riêng của
	// nó ⇒ 405 RESOURCE_LOCKED.
	if _, err := ch.QueueDeclare(qBat, true, false, false, false, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		b.goi(t, http.MethodDelete, "/api/queues/%2F/"+url.PathEscape(qBat), nil, nil, true)
	})
	if err := ch.QueueBind(qBat, f.TinNhanOutbox.RoutingKey, f.TinNhanOutbox.Exchange, false, nil); err != nil {
		t.Fatal(err)
	}
	// Cùng câu chèn với p-chup-topology.sh.
	if _, err := pool.Exec(context.Background(), `INSERT INTO platform.outbox_events
		(id, aggregate_type, aggregate_id, event_type, payload)
		VALUES (990001, 'SearchSync', 'p-chup-aggregate', 'p-chup.thuoc-tinh',
		        '{"n": 12345678901234567, "p": "100.0000", "s": "ă", "x": [1.50, null, true]}')`); err != nil {
		t.Fatal(err)
	}
	p := publisherThat(pool, c)
	if n, _, err := p.MotNhip(context.Background()); err != nil || n != 1 {
		t.Fatalf("nhịp: daPhat=%d err=%v", n, err)
	}

	var ms []tinNhanMgmt
	choDen(t, 10*time.Second, "message tới queue bắt", func() bool {
		b.goi(t, http.MethodPost, "/api/queues/%2F/"+url.PathEscape(qBat)+"/get",
			map[string]any{"count": 1, "ackmode": "ack_requeue_false", "encoding": "auto"}, &ms, false)
		return len(ms) == 1
	})
	co := ms[0]
	if _, ok := co.Properties["timestamp"]; ok {
		co.Properties["timestamp"] = "<có>"
	}
	muon := f.TinNhanOutbox
	if h, ok := muon.Properties["headers"].(map[string]any); ok {
		delete(h, "traceparent")
		delete(h, "tracestate")
	}
	if ct, ok := co.Properties["content_type"]; ok {
		t.Errorf("Go đặt content_type %v, Nest (golevelup 9.1.2) không đặt (R-4)", ct)
	}
	if !reflect.DeepEqual(muon, co) {
		g, _ := json.MarshalIndent(co, "", "  ")
		n, _ := json.MarshalIndent(muon, "", "  ")
		t.Errorf("message outbox khác Nest:\n  Go:   %s\n  Nest: %s", g, n)
	}
}

// ---------------------------------------------------------------------------
// 6. Tắt máy

// TestShutdown_ChoMessageDangXuLy: tắt máy khi một message đang xử lý (spec
// §6.3 ý 6, §3.5). Pha 1 (Dung) basic.cancel: message gửi sau đó không được
// giao. Pha 2 (Cho) chờ handler: chưa trả khi handler còn chạy, trả ngay khi
// handler xong. Message được ack TRƯỚC pha 3: đóng connection sau Cho, queue
// chỉ còn message gửi sau Dung (message đang xử lý không quay lại).
func TestShutdown_ChoMessageDangXuLy(t *testing.T) {
	b := moBroker(t)
	pool := poolMQ(t)
	c := b.connMQ(t, b.host, b.port)
	tho := b.amqpTho(t)
	if err := khaiTopologyMQ(c); err != nil {
		t.Fatal(err)
	}
	ten, cs := consumerTheoQueue(t, pool, "search.sync.category-moved")
	nha := make(chan struct{})
	vao := make(chan string, 4)
	var dem demTheoKhoa
	cs.Handler = func(_ context.Context, _ pgx.Tx, body []byte) error {
		k := khoaTrongThan(t, body)
		dem.them(k)
		vao <- k
		<-nha
		return nil
	}
	w := inbox.NewWorker(ten, c, pool, []inbox.Consumer{cs}, hanThuMQ, lifecycle.NewDrainTracker(), logImMQ())
	if err := w.Chay(context.Background()); err != nil {
		t.Fatal(err)
	}
	gui(t, tho, cs.Exchange, cs.RoutingKey, "tat-1", "tat-1", []byte(`{"k":"tat-1"}`))
	if k := <-vao; k != "tat-1" {
		t.Fatalf("handler nhận %s", k)
	}

	ctx, huy := context.WithTimeout(context.Background(), lifecycle.Phase2Budget)
	defer huy()
	if err := w.Dung(ctx); err != nil {
		t.Fatalf("pha 1 Dung: %v", err)
	}
	gui(t, tho, cs.Exchange, cs.RoutingKey, "tat-2", "tat-2", []byte(`{"k":"tat-2"}`))

	choXong := make(chan error, 1)
	go func() { choXong <- w.Cho(ctx) }()
	select {
	case err := <-choXong:
		t.Fatalf("pha 2 Cho trả (%v) khi handler còn đang chạy", err)
	case <-time.After(500 * time.Millisecond):
	}
	close(nha)
	select {
	case err := <-choXong:
		if err != nil {
			t.Fatalf("pha 2 Cho: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pha 2 Cho không trả sau khi handler xong")
	}
	if n := demSan(t, tho, cs.Queue); n != 1 {
		t.Errorf("trước pha 3, %s READY = %d, muốn 1 (tat-2 không được giao sau Dung)", cs.Queue, n)
	}
	// Pha 3: đóng connection. Message chưa ack sẽ quay lại queue.
	_ = c.Close()
	choDen(t, 5*time.Second, "connection đóng", func() bool { return !c.Connected() })
	time.Sleep(300 * time.Millisecond)
	if n := demSan(t, tho, cs.Queue); n != 1 {
		t.Errorf("sau pha 3, %s READY = %d, muốn 1: tat-1 phải được ack trước khi đóng channel", cs.Queue, n)
	}
	if n := dem.lay("tat-2"); n != 0 {
		t.Errorf("handler chạy %d lần cho tat-2, muốn 0 (đã cancel ở pha 1)", n)
	}
	if n := demDongMQ(t, pool, `SELECT count(*) FROM platform.processed_events WHERE event_id = 'tat-1'`); n != 1 {
		t.Errorf("processed_events(tat-1) = %d, muốn 1", n)
	}
}
