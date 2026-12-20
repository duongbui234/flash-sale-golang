package replaydiff

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

func TestSoThan(t *testing.T) {
	ca := []struct {
		ten  string
		n, g string
		khop bool
	}{
		{"thứ tự key", `{"a":1,"b":"x"}`, `{"b":"x","a":1}`, true},
		{"khoảng trắng", `{"a":[1, 2]}`, "{ \"a\" : [ 1,2 ] }", true},
		{"số khác chuỗi", `1`, `"1"`, false},
		{"chuỗi thập phân giữ nguyên", `"100.0000"`, `"100"`, false},
		{"null khác thiếu key", `{"a":null}`, `{}`, false},
		{"số chính xác, không làm tròn", `12345678901234567`, `12345678901234568`, false},
		{"cùng giá trị số khác cách viết", `1e2`, `100`, true},
		{"thứ tự mảng", `[1,2]`, `[2,1]`, false},
		{"bool khác số", `true`, `1`, false},
		{"lồng nhau", `{"a":{"b":[{"c":"d"}]}}`, `{"a":{"b":[{"c":"e"}]}}`, false},
		{"rỗng hai bên", ``, ``, true},
		{"rỗng một bên", ``, `{}`, false},
	}
	for _, c := range ca {
		d := SoThan(json.RawMessage(c.n), json.RawMessage(c.g))
		if (d == "") != c.khop {
			t.Errorf("%s: SoThan(%s, %s) = %q, muốn khớp=%v", c.ten, c.n, c.g, d, c.khop)
		}
	}
}

// TestThanAMQP_SoLon_KhopNest (review focus 5 của plan SP4a): outbox của
// Nest đọc payload jsonb qua Prisma (adapter-pg: JSON.parse) rồi
// JSON.stringify lại, nên số nguyên vượt 2^53 bị làm tròn. Giá trị Nest chụp
// bằng chính bộ parse jsonb của adapter-pg trên Postgres cục bộ:
// '{"n": 12345678901234567, "p": "100.0000"}'::jsonb ⇒ dưới. Go đọc jsonb thô
// sẽ lệch; Go phải ra đúng giá trị Nest ra (Task 7).
func TestThanAMQP_SoLon_KhopNest(t *testing.T) {
	const nest = `{"n":12345678901234568,"p":"100.0000"}`
	const goJsonbTho = `{"n": 12345678901234567, "p": "100.0000"}`
	if d := SoThan(json.RawMessage(nest), json.RawMessage(goJsonbTho)); d == "" {
		t.Fatal("SoThan coi 12345678901234567 khớp 12345678901234568 — lá số phải so chính xác")
	}
	var v any
	if err := json.Unmarshal([]byte(goJsonbTho), &v); err != nil {
		t.Fatal(err)
	}
	quaFloat, _ := json.Marshal(v) // float64 như Number của JS
	if d := SoThan(json.RawMessage(nest), quaFloat); d != "" {
		t.Fatalf("Go qua float64 phải khớp Nest: %s", d)
	}
}

// benGia là BenWorker không database: GuiWorker trả kq cố định, đếm lượt.
type benGia struct {
	kq   KetQuaWorker
	loi  error
	xoa  int
	buoc []golden.BuocWorker
}

func (b *benGia) Xoa(context.Context) error { b.xoa++; return nil }
func (b *benGia) DatDongHo(int64) error     { return nil }
func (b *benGia) Gui(context.Context, golden.MucOffline) (PhanHoi, error) {
	return PhanHoi{}, errors.New("benGia: không có HTTP")
}
func (b *benGia) ChoAudit(context.Context) error { return nil }
func (b *benGia) GuiWorker(_ context.Context, s golden.BuocWorker) (KetQuaWorker, error) {
	b.buoc = append(b.buoc, s)
	return b.kq, b.loi
}

func bienTheGia(ten ...string) []BienTheWorker {
	var ra []BienTheWorker
	for _, t := range ten {
		ra = append(ra, BienTheWorker{Ten: t, Worker: "search-popular",
			Buoc: []golden.BuocWorker{{Loai: "nhip", Worker: "search-popular", MsDongHo: 1}}})
	}
	return ra
}

func TestChayWorker_DemCap(t *testing.T) {
	ctx := context.Background()
	ds := bienTheGia("a", "b", "c")
	n, g := &benGia{kq: KetQuaWorker{KetQua: KetQuaAck}}, &benGia{kq: KetQuaWorker{KetQua: KetQuaAck}}
	b, err := ChayWorker(ctx, n, g, NoiTrangThai{}, ds, 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Cap) != 15 || n.xoa != 15 || g.xoa != 15 {
		t.Fatalf("muốn 15 cặp, mỗi bên 15 lần Xoa; có %d cặp, Xoa N %d G %d", len(b.Cap), n.xoa, g.xoa)
	}
	if err := b.Dat(0, 5); err != nil {
		t.Fatalf("3 biến thể × 5 cặp phải qua cổng: %v", err)
	}
	// 4 cặp mỗi biến thể ⇒ cổng ≥ 5 đỏ.
	b4, err := ChayWorker(ctx, n, g, NoiTrangThai{}, ds, 0, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := b4.Dat(0, 5); err == nil {
		t.Fatal("4 cặp mỗi biến thể mà cổng ≥ 5 vẫn qua")
	}
	// Consumer/publisher: ≥ 100 cặp cả worker ⇒ 3 biến thể × 34.
	b100, err := ChayWorker(ctx, n, g, NoiTrangThai{}, ds, 100, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(b100.Cap) != 102 {
		t.Fatalf("muốn 102 cặp (3 × 34), có %d", len(b100.Cap))
	}
	if err := b100.Dat(100, 5); err != nil {
		t.Fatal(err)
	}
	if b100.Cap[0].Route != "search-popular" {
		t.Fatalf("Route của cặp phải là tên worker, có %q", b100.Cap[0].Route)
	}
}

func TestChayWorker_LechAckLaDiff(t *testing.T) {
	n, g := &benGia{kq: KetQuaWorker{KetQua: KetQuaAck}}, &benGia{kq: KetQuaWorker{KetQua: KetQuaNack}}
	b, err := ChayWorker(context.Background(), n, g, NoiTrangThai{}, bienTheGia("a"), 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if b.Dat(0, 5) == nil || !strings.Contains(b.Cap[0].Diff, "ack") {
		t.Fatalf("ack lệch phải thành diff, có %+v", b.Cap[0])
	}
	// Ruling R-9: nack và nack-requeue là hai kết quả khác nhau.
	n, g = &benGia{kq: KetQuaWorker{KetQua: KetQuaNack}}, &benGia{kq: KetQuaWorker{KetQua: KetQuaNackRequeue}}
	b, err = ChayWorker(context.Background(), n, g, NoiTrangThai{}, bienTheGia("a"), 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if b.Dat(0, 5) == nil || !strings.Contains(b.Cap[0].Diff, KetQuaNackRequeue) {
		t.Fatalf("nack ≠ nack-requeue phải thành diff, có %+v", b.Cap[0])
	}
}

func TestKetQuaCuaInbox(t *testing.T) {
	ca := map[inbox.KetQua]string{inbox.Ack: KetQuaAck, inbox.Nack: KetQuaNack, inbox.NackRequeue: KetQuaNackRequeue}
	for k, muon := range ca {
		if got := KetQuaCuaInbox(k); got != muon {
			t.Errorf("KetQuaCuaInbox(%v) = %q, muốn %q", k, got, muon)
		}
	}
}

func TestGiaiMaKetQuaNest(t *testing.T) {
	kq, err := giaiMaKetQuaNest([]byte(`{"ketQua":"nack-requeue","amqp":[{"exchange":"e","routingKey":"k","messageId":"1","type":"t","persistent":true,"headers":{},"bodyText":"{}"}],"es":[],"s3":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if kq.KetQua != KetQuaNackRequeue || len(kq.AMQP) != 1 || !kq.AMQP[0].Persistent {
		t.Fatalf("giải mã sai: %+v", kq)
	}
	for _, hong := range []string{`{"amqp":[]}`, `{"ketQua":"ack-la"}`, `{"ack":true}`, `khong-json`} {
		if _, err := giaiMaKetQuaNest([]byte(hong)); err == nil {
			t.Errorf("%s phải là lỗi", hong)
		}
	}
}

func TestChayWorker_SoAMQPvaES(t *testing.T) {
	amqpN := BanGhiAMQP{Exchange: "x", RoutingKey: "k", Body: json.RawMessage(`{"a":1,"b":2}`), MessageID: "1", Type: "k",
		Headers: map[string]any{"x-event-id": "1"}}
	amqpG := amqpN
	amqpG.Body = json.RawMessage(`{"b":2, "a":1}`) // D12: thứ tự key, khoảng trắng không tính
	esN := BanGhiES{Method: "PUT", Path: "/products/_doc/1", Body: json.RawMessage(`{"n":"x"}`)}
	esG := esN
	n := &benGia{kq: KetQuaWorker{KetQua: KetQuaAck, AMQP: []BanGhiAMQP{amqpN}, ES: []BanGhiES{esN}, S3: []ThaoTacS3{{"DELETE", "k"}}}}
	g := &benGia{kq: KetQuaWorker{KetQua: KetQuaAck, AMQP: []BanGhiAMQP{amqpG}, ES: []BanGhiES{esG}, S3: []ThaoTacS3{{"DELETE", "k"}}}}
	b, err := ChayWorker(context.Background(), n, g, NoiTrangThai{}, bienTheGia("a"), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Dat(0, 1); err != nil {
		t.Fatalf("khác thứ tự key body AMQP phải khớp: %v", err)
	}
	lech := []func(k *KetQuaWorker){
		func(k *KetQuaWorker) { k.AMQP[0].Body = json.RawMessage(`{"a":"1","b":2}`) },
		func(k *KetQuaWorker) { k.AMQP[0].RoutingKey = "khac" },
		func(k *KetQuaWorker) { k.AMQP[0].Persistent = !k.AMQP[0].Persistent },
		func(k *KetQuaWorker) { k.AMQP[0].Headers = map[string]any{"x-event-id": 1} },
		func(k *KetQuaWorker) { k.AMQP = nil },
		func(k *KetQuaWorker) { k.ES[0].Path = "/khac" },
		func(k *KetQuaWorker) { k.ES[0].Body = json.RawMessage(`{"n":null}`) },
		func(k *KetQuaWorker) { k.S3 = []ThaoTacS3{{"HEAD", "k"}} },
	}
	for i, f := range lech {
		kq := KetQuaWorker{KetQua: KetQuaAck, AMQP: []BanGhiAMQP{amqpG}, ES: []BanGhiES{esG}, S3: []ThaoTacS3{{"DELETE", "k"}}}
		kq.AMQP = slices.Clone(kq.AMQP)
		kq.ES = slices.Clone(kq.ES)
		f(&kq)
		g := &benGia{kq: kq}
		b, err := ChayWorker(context.Background(), n, g, NoiTrangThai{}, bienTheGia("a"), 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		if b.Dat(0, 1) == nil {
			t.Errorf("ca lệch %d không thành diff", i)
		}
	}
}

func TestChayWorker_LoiHaTangTraNgay(t *testing.T) {
	n, g := &benGia{kq: KetQuaWorker{KetQua: KetQuaAck}}, &benGia{loi: errors.New("hỏng")}
	if _, err := ChayWorker(context.Background(), n, g, NoiTrangThai{}, bienTheGia("a"), 0, 5); err == nil {
		t.Fatal("lỗi GuiWorker phải trả lỗi")
	}
	if _, err := ChayWorker(context.Background(), n, n, NoiTrangThai{}, nil, 0, 5); err == nil {
		t.Fatal("không biến thể nào phải là lỗi")
	}
}

func TestDocMucWorker(t *testing.T) {
	dir := t.TempDir()
	viet := func(ten, noiDung string) string {
		f := filepath.Join(dir, ten)
		if err := os.WriteFile(f, []byte(noiDung), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	ok := viet("ok.muc.jsonl", `{"id":"worker-search-popular-rong","buoc":[{"loai":"nhip","worker":"search-popular","msDongHo":5}]}
{"id":"worker-x-hai-lan","buoc":[{"loai":"message","worker":"x","queue":"q","routingKey":"k","payload":{"a":12345678901234567},"messageId":"m","headers":{"x-event-id":"e"},"msDongHo":1},{"loai":"message","worker":"x","queue":"q","payload":{},"msDongHo":1}]}
`)
	ds, err := DocMucWorker(ok)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 || ds[0].Worker != "search-popular" || ds[1].Ten != "worker-x-hai-lan" || len(ds[1].Buoc) != 2 {
		t.Fatalf("đọc sai: %+v", ds)
	}
	if string(ds[1].Buoc[0].Payload) != `{"a":12345678901234567}` || *ds[1].Buoc[0].MessageID != "m" {
		t.Fatalf("payload phải giữ nguyên byte: %s", ds[1].Buoc[0].Payload)
	}
	hong := map[string]string{
		"loai-la":     `{"id":"a","buoc":[{"loai":"http","worker":"x","msDongHo":1}]}`,
		"thieu-queue": `{"id":"a","buoc":[{"loai":"message","worker":"x","msDongHo":1}]}`,
		"hai-worker":  `{"id":"a","buoc":[{"loai":"nhip","worker":"x","msDongHo":1},{"loai":"nhip","worker":"y","msDongHo":1}]}`,
		"rong":        `{"id":"a","buoc":[]}`,
		"trung-id":    `{"id":"a","buoc":[{"loai":"nhip","worker":"x","msDongHo":1}]}` + "\n" + `{"id":"a","buoc":[{"loai":"nhip","worker":"x","msDongHo":1}]}`,
		"truong-la":   `{"id":"a","buoc":[{"loai":"nhip","worker":"x","msDongHo":1,"seedd":"x"}]}`,
		"khong-dong":  "\n",
	}
	for ten, nd := range hong {
		if _, err := DocMucWorker(viet(ten, nd)); err == nil {
			t.Errorf("%s: muốn lỗi", ten)
		}
	}
}

func TestChuanCotNow(t *testing.T) {
	s := func(v string) *string { return &v }
	d := Dump{"platform.outbox_events": {
		{"id": s("1"), "published_at": s("2026-12-20 01:00:00.5"), "next_retry_at": nil, "created_at": s("2026-12-20 01:00:00")},
		{"id": s("2"), "published_at": s("2026-12-20 01:00:00.123"), "next_retry_at": s("2026-12-27 01:00:00"), "created_at": s("x")},
		{"id": s("3"), "published_at": s("2026-12-20 01:00:00.5"), "next_retry_at": nil, "created_at": s("y")},
		{"id": s("4"), "published_at": s("2026-11-14 03:04:05.678"), "next_retry_at": nil, "created_at": s("z")},
	}}
	d["platform.outbox_events"] = append(d["platform.outbox_events"],
		map[string]*string{"id": s("5"), "published_at": s("2026-11-13 03:04:05.678"), "next_retry_at": nil, "created_at": s("w")})
	// Đồng hồ ảo của MỌI bước được chừa, không chỉ bước cuối.
	ao := []time.Time{time.UnixMilli(1794539045678), time.UnixMilli(1794625445678)}
	ChuanCotNow(d, map[string][]string{"platform.outbox_events": {"published_at", "next_retry_at"}}, ao)
	r := d["platform.outbox_events"]
	got := []string{*r[0]["published_at"], *r[1]["published_at"], *r[2]["published_at"], *r[1]["next_retry_at"], *r[3]["published_at"],
		*r[4]["published_at"]}
	want := []string{"<now:2>", "<now:1>", "<now:2>", "<now:1>", "2026-11-14 03:04:05.678", "2026-11-13 03:04:05.678"}
	if !slices.Equal(got, want) || r[0]["next_retry_at"] != nil || *r[0]["created_at"] != "2026-12-20 01:00:00" {
		t.Fatalf("chuẩn hoá sai: %v (muốn %v), NULL và đồng hồ ảo giữ nguyên, cột ngoài danh sách giữ nguyên", got, want)
	}
}

// TestCotNowServer_CoTrongIgnoreList: mỗi cột chuẩn hoá phải có một dòng (kèm
// lý do) ở docs/ignore-list.md (spec SP4 §6.1).
func TestCotNowServer_CoTrongIgnoreList(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "ignore-list.md"))
	if err != nil {
		t.Fatal(err)
	}
	for bang, cs := range CotNowServer {
		for _, c := range cs {
			if !strings.Contains(string(raw), "| `"+bang+"."+c+"` |") {
				t.Errorf("docs/ignore-list.md thiếu dòng cho `%s.%s`", bang, c)
			}
		}
	}
	if !strings.Contains(string(raw), "body AMQP/ES") {
		t.Error("docs/ignore-list.md thiếu dòng thứ tự key/khoảng trắng body AMQP/ES (D12)")
	}
}

func TestGhiES(t *testing.T) {
	es := MoGhiES()
	t.Cleanup(es.Close)
	if err := es.DatKichBan(json.RawMessage(`[{"status":201,"body":{"result":"created"}},{"status":404,"body":{"found":false}}]`)); err != nil {
		t.Fatal(err)
	}
	goi := func(method, duong, than string, gz bool) (int, string, string) {
		var r io.Reader = strings.NewReader(than)
		if gz {
			var b bytes.Buffer
			w := gzip.NewWriter(&b)
			w.Write([]byte(than))
			w.Close()
			r = &b
		}
		req, _ := http.NewRequest(method, es.URL+duong, r)
		if gz {
			req.Header.Set("Content-Encoding", "gzip")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		tl, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(tl), res.Header.Get("X-Elastic-Product")
	}
	if st, tl, sp := goi("PUT", "/products/_doc/1?refresh=false", `{"b":1, "a":2}`, true); st != 201 || tl != `{"result":"created"}` || sp != "Elasticsearch" {
		t.Fatalf("response 1: %d %s %q", st, tl, sp)
	}
	if st, _, _ := goi("POST", "/_bulk", "{\"index\":{}}\n{\"a\":1}\n", false); st != 404 {
		t.Fatalf("response 2: %d", st)
	}
	if st, _, _ := goi("DELETE", "/products/_doc/2", "", false); st != 404 {
		t.Fatalf("hết kịch bản phải lặp phần tử cuối, có %d", st)
	}
	ghi := es.Lay()
	want := []BanGhiES{
		{Method: "PUT", Path: "/products/_doc/1?refresh=false", Body: json.RawMessage(`{"b":1, "a":2}`)},
		{Method: "POST", Path: "/_bulk", Body: json.RawMessage(`{"ndjson":[{"index":{}},{"a":1}]}`)},
		{Method: "DELETE", Path: "/products/_doc/2"},
	}
	if len(ghi) != len(want) {
		t.Fatalf("ghi %d request, muốn %d: %+v", len(ghi), len(want), ghi)
	}
	for i := range want {
		if ghi[i].Method != want[i].Method || ghi[i].Path != want[i].Path || SoThan(ghi[i].Body, want[i].Body) != "" {
			t.Errorf("request %d: %+v, muốn %+v", i, ghi[i], want[i])
		}
	}
	if len(es.Lay()) != 0 {
		t.Fatal("Lay phải xoá nhật ký")
	}
	// Vắng kịch bản ⇒ 200 {}.
	if err := es.DatKichBan(nil); err != nil {
		t.Fatal(err)
	}
	if st, tl, _ := goi("GET", "/", "", false); st != 200 || tl != `{}` {
		t.Fatalf("mặc định: %d %s", st, tl)
	}
	// body null ⇒ {} như `p.body ?? {}` của ES giả phía Nest.
	if err := es.DatKichBan(json.RawMessage(`{"status":200,"body":null}`)); err != nil {
		t.Fatal(err)
	}
	if st, tl, _ := goi("POST", "/_bulk", "", false); st != 200 || tl != `{}` {
		t.Fatalf("body null: %d %s, muốn 200 {}", st, tl)
	}
	// treMs: request được ghi ngay, response trả sau.
	if err := es.DatKichBan(json.RawMessage(`{"status":200,"body":{},"treMs":150}`)); err != nil {
		t.Fatal(err)
	}
	bd := time.Now()
	if st, _, _ := goi("PUT", "/cham", "", false); st != 200 || time.Since(bd) < 150*time.Millisecond {
		t.Fatalf("treMs: %d sau %v, muốn 200 sau ≥ 150ms", st, time.Since(bd))
	}
	if es.DatKichBan(json.RawMessage(`{"status":200,"treMs":-1}`)) == nil {
		t.Fatal("treMs âm phải lỗi")
	}
	if es.DatKichBan(json.RawMessage(`{"status":"x"}`)) == nil {
		t.Fatal("kịch bản sai kiểu phải lỗi")
	}
}

func TestGhiAMQP(t *testing.T) {
	ctx := context.Background()
	a := &GhiAMQP{}
	m := mq.TinNhan{Exchange: "product.events", RoutingKey: "product.created", Body: []byte(`{"id":"p"}`),
		MessageID: "7", Type: "product.created", Timestamp: time.Unix(1, 0),
		Headers: amqp.Table{"x-event-id": "7", "traceparent": "00-abc", "x-aggregate-type": "product"}}
	if err := a.Publish(ctx, m); err != nil {
		t.Fatal(err)
	}
	a.DatCongTac(golden.BuocWorker{BrokerTuChoi: true})
	if err := a.Publish(ctx, m); err == nil {
		t.Fatal("broker từ chối phải trả lỗi")
	}
	a.DatCongTac(golden.BuocWorker{MatKetNoi: true})
	if err := a.Publish(ctx, m); !errors.Is(err, mq.ErrMatKetNoi) {
		t.Fatalf("mất kết nối phải trả mq.ErrMatKetNoi, có %v", err)
	}
	if a.Connected() {
		t.Fatal("mất kết nối mà Connected() true")
	}
	ghi := a.Lay()
	if len(ghi) != 2 {
		t.Fatalf("muốn 2 lượt publish được ghi (thành công + bị từ chối; mất kết nối không tới broker), có %d", len(ghi))
	}
	g := ghi[0]
	if g.Exchange != "product.events" || g.RoutingKey != "product.created" || g.MessageID != "7" || g.Type != "product.created" ||
		!g.Persistent || string(g.Body) != `{"id":"p"}` || len(g.Headers) != 2 || g.Headers["traceparent"] != nil {
		t.Fatalf("bản ghi sai (traceparent phải bỏ): %+v", g)
	}
	if len(a.Lay()) != 0 {
		t.Fatal("Lay phải xoá nhật ký")
	}
}

func TestThanTuVanBan(t *testing.T) {
	ca := map[string]string{
		``:                       ``,
		`{"a":1}`:                `{"a":1}`,
		"{\"a\":1}\n{\"b\":2}\n": `{"ndjson":[{"a":1},{"b":2}]}`,
		`khong-json`:             `"khong-json"`,
	}
	for vao, muon := range ca {
		if got := ThanTuVanBan([]byte(vao)); SoThan(got, json.RawMessage(muon)) != "" || (muon == "") != (len(got) == 0) {
			t.Errorf("ThanTuVanBan(%q) = %s, muốn %s", vao, got, muon)
		}
	}
}

func TestBenGoWorker_Nhip(t *testing.T) {
	es := MoGhiES()
	t.Cleanup(es.Close)
	a := &GhiAMQP{}
	var chay int
	b := &BenGoWorker{BenGo: &BenGo{}, AMQP: a, ES: es, Job: map[string]func(context.Context) error{
		"search-popular": func(ctx context.Context) error {
			chay++
			_ = a.Publish(ctx, mq.TinNhan{Exchange: "e", RoutingKey: "k", Body: []byte(`{}`)})
			res, err := http.Post(es.URL+"/x", "application/json", strings.NewReader(`{"q":1}`))
			if err == nil {
				res.Body.Close()
			}
			return nil
		}}}
	kq, err := b.GuiWorker(context.Background(), golden.BuocWorker{Loai: "nhip", Worker: "search-popular", BrokerTuChoi: true,
		ESTraVe: json.RawMessage(`{"status":500,"body":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if chay != 1 || kq.KetQua != KetQuaAck || len(kq.AMQP) != 1 || len(kq.ES) != 1 || kq.ES[0].Path != "/x" {
		t.Fatalf("nhịp: chạy %d lần, kq %+v", chay, kq)
	}
	if _, err := b.GuiWorker(context.Background(), golden.BuocWorker{Loai: "nhip", Worker: "khac"}); err == nil {
		t.Fatal("worker không có job phải lỗi")
	}
	if _, err := b.GuiWorker(context.Background(), golden.BuocWorker{Loai: "message", Worker: "search-popular", Queue: "q"}); err == nil {
		t.Fatal("queue không có consumer phải lỗi")
	}
}

// Ruling R-9: thân rỗng / không phải JSON ⇒ nack-requeue, handler không chạy
// (inbox.XuLy trả trước khi đụng database, nên Pool nil được).
func TestBenGoWorker_ThanHong_NackRequeue(t *testing.T) {
	var chay int
	b := &BenGoWorker{BenGo: &BenGo{}, Consumer: map[string]inbox.Consumer{"q": {TenNest: "product-view", Queue: "q",
		Handler: func(context.Context, pgx.Tx, []byte) error { chay++; return nil }}}}
	for _, than := range []json.RawMessage{nil, json.RawMessage(`{"a":`)} {
		kq, err := b.GuiWorker(context.Background(), golden.BuocWorker{Loai: "message", Worker: "product-view", Queue: "q", Payload: than})
		if err != nil {
			t.Fatal(err)
		}
		if kq.KetQua != KetQuaNackRequeue || chay != 0 {
			t.Fatalf("thân %q: kết quả %q, handler %d lần; muốn nack-requeue, 0", than, kq.KetQua, chay)
		}
	}
}

// Phán quyết R-10: hàm job trả lỗi ⇒ "nack" (như @Cron của Nest ném).
func TestBenGoWorker_NhipLoi_Nack(t *testing.T) {
	b := &BenGoWorker{BenGo: &BenGo{}, Job: map[string]func(context.Context) error{
		"outbox-cleanup": func(context.Context) error { return errors.New("hỏng") }}}
	kq, err := b.GuiWorker(context.Background(), golden.BuocWorker{Loai: "nhip", Worker: "outbox-cleanup"})
	if err != nil || kq.KetQua != KetQuaNack {
		t.Fatalf("GuiWorker = (%+v, %v), muốn nack", kq, err)
	}
}

// GiuKhoaAdvisory: trong bước, phiên khác thấy khoá đang giữ
// (pg_try_advisory_xact_lock false); sau bước khoá được nhả.
func TestBenGoWorker_GiuKhoaAdvisory(t *testing.T) {
	if testing.Short() {
		t.Skip("integration: cần Postgres")
	}
	ctx := context.Background()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pgxpool.New(ctx, db.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	thu := func() bool {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('outbox-cleanup-cron'))`).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	var trongBuoc bool
	b := &BenGoWorker{BenGo: &BenGo{Pool: pool}, Job: map[string]func(context.Context) error{
		"outbox-cleanup": func(context.Context) error { trongBuoc = thu(); return nil }}}
	if _, err := b.GuiWorker(ctx, golden.BuocWorker{Loai: "nhip", Worker: "outbox-cleanup", GiuKhoaAdvisory: "outbox-cleanup-cron"}); err != nil {
		t.Fatal(err)
	}
	if trongBuoc {
		t.Fatal("trong bước: phiên của worker lấy được khoá, muốn bị giữ")
	}
	if !thu() {
		t.Fatal("sau bước: khoá chưa được nhả")
	}
}
