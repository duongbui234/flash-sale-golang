package replaydiff

// Replay mức handler của worker SP4a (spec SP4 §6.1, §6.4): mỗi biến thể là
// chuỗi bước "message" (đưa một message vào consumer) hay "nhip" (một nhịp
// cron/publisher), chạy lên N (p-offline.mjs --module worker-<tên>: consumer/
// service THẬT của Nest) rồi G (BenGoWorker: inbox.XuLy, hàm job của
// platform/cron). Mỗi cặp so ack, nhật ký AMQP/ES/MinIO, dump bảng (cột
// NOW() chuẩn hoá theo CotNowServer), bảng đổi số dòng và Redis DB 15.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/inbox"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// BienTheWorker là một dòng của worker-<tên>.muc.jsonl.
type BienTheWorker struct {
	Ten, Worker string
	Buoc        []golden.BuocWorker
}

// KetQuaWorker là kết quả một bước trên một bên. KetQua là cách bên trả lời
// broker (KetQuaAck, KetQuaNack, KetQuaNackRequeue); bước "nhip" là KetQuaAck
// khi method @Cron (Nest) không ném, KetQuaNack khi ném.
type KetQuaWorker struct {
	KetQua string       `json:"ketQua"`
	AMQP   []BanGhiAMQP `json:"amqp"`
	ES     []BanGhiES   `json:"es"`
	S3     []ThaoTacS3  `json:"s3"`
	// SuKien: gói Socket.IO phát trong bước (BenSuKien), "phòng gói" theo thứ tự.
	SuKien []string `json:"-"`
}

// Giá trị KetQuaWorker.KetQua, cùng chuỗi phía p-offline-worker.mjs.
const (
	KetQuaAck         = "ack"          // channel.ack
	KetQuaNack        = "nack"         // nack(requeue=false): handler trả Nack của BaseConsumer.dispatch
	KetQuaNackRequeue = "nack-requeue" // nack(requeue=true): JSON.parse thân ném, hay lỗi thoát handler (golevelup REQUEUE)
)

// KetQuaCuaInbox đổi kết quả inbox.XuLy sang chuỗi KetQuaWorker.KetQua.
func KetQuaCuaInbox(k inbox.KetQua) string {
	switch k {
	case inbox.Ack:
		return KetQuaAck
	case inbox.NackRequeue:
		return KetQuaNackRequeue
	}
	return KetQuaNack
}

// BenWorker là một bên của cặp replay worker.
type BenWorker interface {
	Ben
	// GuiWorker nạp b.Seed (nếu có) vào database của bên, đặt công tắc bộ
	// ghi AMQP/ES theo b, chạy bước rồi trả kết quả.
	GuiWorker(ctx context.Context, b golden.BuocWorker) (KetQuaWorker, error)
}

// DocMucWorker đọc worker-<tên>.muc.jsonl: mỗi dòng {"id","buoc":[…]} là một
// biến thể. Lỗi khi file không có dòng nào, id rỗng/trùng, trường lạ, bước
// không có loai hợp lệ, "message" thiếu queue, hay các bước khác worker.
func DocMucWorker(file string) ([]BienTheWorker, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var ra []BienTheWorker
	da := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for n := 1; sc.Scan(); n++ {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var d struct {
			ID   string              `json:"id"`
			Buoc []golden.BuocWorker `json:"buoc"`
		}
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&d); err != nil {
			return nil, fmt.Errorf("%s dòng %d: %w", file, n, err)
		}
		if err := kiemBienThe(d.ID, d.Buoc); err != nil {
			return nil, fmt.Errorf("%s dòng %d: %w", file, n, err)
		}
		if da[d.ID] {
			return nil, fmt.Errorf("%s dòng %d: id %q trùng", file, n, d.ID)
		}
		da[d.ID] = true
		ra = append(ra, BienTheWorker{Ten: d.ID, Worker: d.Buoc[0].Worker, Buoc: d.Buoc})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(ra) == 0 {
		return nil, fmt.Errorf("%s: không có biến thể nào", file)
	}
	return ra, nil
}

func kiemBienThe(id string, bs []golden.BuocWorker) error {
	if id == "" {
		return fmt.Errorf("thiếu id")
	}
	if len(bs) == 0 {
		return fmt.Errorf("%s: không có bước", id)
	}
	for i, b := range bs {
		switch {
		case b.Worker == "":
			return fmt.Errorf("%s bước %d: thiếu worker", id, i)
		case b.Worker != bs[0].Worker:
			return fmt.Errorf("%s bước %d: worker %q khác %q", id, i, b.Worker, bs[0].Worker)
		case b.Loai == "message" && b.Queue == "":
			return fmt.Errorf("%s bước %d: message thiếu queue", id, i)
		case b.Loai != "message" && b.Loai != "nhip":
			return fmt.Errorf("%s bước %d: loai %q", id, i, b.Loai)
		}
	}
	return nil
}

// ChayWorker chạy mọi biến thể, mỗi biến thể max(toiThieuBienThe,
// ⌈toiThieu / số biến thể của worker⌉) cặp — consumer/publisher toiThieu 100,
// cron 0 (spec SP4 §6.4). Route của cặp là tên worker, nên BangKetQua.Dat(
// toiThieu, toiThieuBienThe) là cổng. Lỗi hạ tầng trả ngay; lệch ghi vào cặp.
func ChayWorker(ctx context.Context, n, g BenWorker, st NoiTrangThai, ds []BienTheWorker, toiThieu, toiThieuBienThe int) (BangKetQua, error) {
	var b BangKetQua
	if len(ds) == 0 {
		return b, fmt.Errorf("replaydiff: không có biến thể worker nào")
	}
	dem := map[string]int{}
	for _, bt := range ds {
		dem[bt.Worker]++
	}
	for _, bt := range ds {
		soCap := max(toiThieuBienThe, (toiThieu+dem[bt.Worker]-1)/dem[bt.Worker])
		for range soCap {
			kqN, ttN, err := chayBenWorker(ctx, n, st.PoolN, st, bt)
			if err != nil {
				return b, fmt.Errorf("%s ở N: %w", bt.Ten, err)
			}
			kqG, ttG, err := chayBenWorker(ctx, g, st.PoolG, st, bt)
			if err != nil {
				return b, fmt.Errorf("%s ở G: %w", bt.Ten, err)
			}
			d := soCapWorker(kqN, kqG, ttN, ttG)
			b.Cap = append(b.Cap, KetQuaCap{Route: bt.Worker, BienThe: bt.Ten, Khop: d == "", Diff: d})
		}
	}
	return b, nil
}

// khoangCachBuoc: thời gian chờ giữa hai bước của một biến thể (chayBenWorker).
const khoangCachBuoc = 2 * time.Millisecond

func chayBenWorker(ctx context.Context, ben BenWorker, pool *pgxpool.Pool, st NoiTrangThai, bt BienTheWorker) ([]KetQuaWorker, trangThai, error) {
	var tt trangThai
	dau := time.Now()
	if err := ben.Xoa(ctx); err != nil {
		return nil, tt, err
	}
	moc, err := chupTruoc(ctx, pool, st)
	if err != nil {
		return nil, tt, err
	}
	var kqs []KetQuaWorker
	for i, b := range bt.Buoc {
		if i > 0 {
			// Cột NOW() (CotNowServer) lưu timestamp(3): hai bước của bên
			// nhanh (Go, < 1 ms mỗi message) có thể rơi cùng một ms, gộp hạng
			// <now:k> mà bên kia tách ⇒ diff giả. Cách nhau ≥ 2 ms giữa hai
			// bước ⇒ NOW() của mỗi tx khác ms, hạng theo đúng thứ tự bước.
			time.Sleep(khoangCachBuoc)
		}
		if err := ben.DatDongHo(b.MsDongHo); err != nil {
			return nil, tt, err
		}
		kq, err := ben.GuiWorker(ctx, b)
		if err != nil {
			return nil, tt, err
		}
		kqs = append(kqs, kq)
	}
	if err := ben.ChoAudit(ctx); err != nil {
		return nil, tt, err
	}
	ao := time.UnixMilli(bt.Buoc[len(bt.Buoc)-1].MsDongHo)
	dongHo := make([]time.Time, 0, len(bt.Buoc))
	for _, b := range bt.Buoc {
		dongHo = append(dongHo, time.UnixMilli(b.MsDongHo))
	}
	chuan := func(d Dump) { ChuanCotNow(d, CotNowServer, dongHo) }
	if err := moc.chupSau(ctx, pool, st, ao, chuan, &tt); err != nil {
		return nil, tt, err
	}
	tt.lau = time.Since(dau)
	return kqs, tt, nil
}

func soCapWorker(kqN, kqG []KetQuaWorker, ttN, ttG trangThai) string {
	for i := range kqN {
		n, g := kqN[i], kqG[i]
		if n.KetQua != g.KetQua {
			return fmt.Sprintf("bước %d: kết quả (ack/nack) N %q, G %q", i, n.KetQua, g.KetQua)
		}
		if d := soAMQP(n.AMQP, g.AMQP); d != "" {
			return fmt.Sprintf("bước %d: %s", i, d)
		}
		if d := soES(n.ES, g.ES); d != "" {
			return fmt.Sprintf("bước %d: %s", i, d)
		}
		if !slices.Equal(n.S3, g.S3) {
			return fmt.Sprintf("bước %d: MinIO N %v, G %v", i, n.S3, g.S3)
		}
		if !slices.Equal(n.SuKien, g.SuKien) {
			return fmt.Sprintf("bước %d: sự kiện Socket.IO\n N %s\n G %s", i, strings.Join(n.SuKien, "\n   "), strings.Join(g.SuKien, "\n   "))
		}
	}
	return soTrangThai(ttN, ttG)
}

func soAMQP(n, g []BanGhiAMQP) string {
	if len(n) != len(g) {
		return fmt.Sprintf("AMQP: %d lượt publish ở N, %d ở G\n N %v\n G %v", len(n), len(g), n, g)
	}
	for i := range n {
		a, b := n[i], g[i]
		if a.Exchange != b.Exchange || a.RoutingKey != b.RoutingKey || a.MessageID != b.MessageID || a.Type != b.Type ||
			a.Persistent != b.Persistent {
			return fmt.Sprintf("AMQP %d: N %s/%s id=%s type=%s persistent=%v, G %s/%s id=%s type=%s persistent=%v", i,
				a.Exchange, a.RoutingKey, a.MessageID, a.Type, a.Persistent, b.Exchange, b.RoutingKey, b.MessageID, b.Type, b.Persistent)
		}
		hn, _ := json.Marshal(ChuanHeaderAMQP(a.Headers))
		hg, _ := json.Marshal(ChuanHeaderAMQP(b.Headers))
		if d := SoThan(hn, hg); d != "" {
			return fmt.Sprintf("AMQP %d header: %s", i, d)
		}
		if d := SoThan(a.Body, b.Body); d != "" {
			return fmt.Sprintf("AMQP %d body: %s\n N %s\n G %s", i, d, a.Body, b.Body)
		}
	}
	return ""
}

func soES(n, g []BanGhiES) string {
	if len(n) != len(g) {
		return fmt.Sprintf("ES: %d request ở N, %d ở G\n N %v\n G %v", len(n), len(g), n, g)
	}
	for i := range n {
		a, b := n[i], g[i]
		if a.Method != b.Method || a.Path != b.Path {
			return fmt.Sprintf("ES %d: N %s %s, G %s %s", i, a.Method, a.Path, b.Method, b.Path)
		}
		if d := SoThan(a.Body, b.Body); d != "" {
			return fmt.Sprintf("ES %d body: %s\n N %s\n G %s", i, d, a.Body, b.Body)
		}
	}
	return ""
}

// soTrangThai so dump, bảng đổi số dòng và Redis (như phần cuối soCap1).
func soTrangThai(n, g trangThai) string {
	if d := soDump(n.dump, g.dump); d != "" {
		return d
	}
	if !slices.Equal(n.doi, g.doi) {
		return fmt.Sprintf("bảng đổi số dòng: N %v, G %v", n.doi, g.doi)
	}
	return SoRedis(n.redis, g.redis, max(n.lau, g.lau))
}

func soDump(n, g Dump) string {
	bn, _ := json.Marshal(n)
	bg, _ := json.Marshal(g)
	if !bytes.Equal(bn, bg) {
		return fmt.Sprintf("dump bảng lệch\n N %s\n G %s", bn, bg)
	}
	return ""
}

// ── So thân (D12) ───────────────────────────────────────────────────────────

// SoThan so hai thân JSON theo D12 (spec SP4 §6.1): cấu trúc và lá tuyệt đối,
// đúng kiểu; object không kể thứ tự key, khoảng trắng không tính; số so như
// số JSON chính xác (big.Rat, không qua float64); null khác thiếu key. Trả ""
// khi khớp, không thì đường JSON và lý do đầu tiên. Thân rỗng chỉ khớp rỗng.
func SoThan(n, g json.RawMessage) string {
	rn, rg := len(bytes.TrimSpace(n)) == 0, len(bytes.TrimSpace(g)) == 0
	if rn || rg {
		if rn && rg {
			return ""
		}
		return fmt.Sprintf("$: N rỗng=%v, G rỗng=%v", rn, rg)
	}
	vn, err := giaiMa(n)
	if err != nil {
		return "$: N không phải JSON: " + err.Error()
	}
	vg, err := giaiMa(g)
	if err != nil {
		return "$: G không phải JSON: " + err.Error()
	}
	return soGiaTri("$", vn, vg)
}

func giaiMa(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("thừa dữ liệu sau giá trị JSON")
	}
	return v, nil
}

func kieuJSON(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "bool"
	case json.Number:
		return "số"
	case string:
		return "chuỗi"
	case []any:
		return "mảng"
	default:
		return "object"
	}
}

func soGiaTri(duong string, n, g any) string {
	if kn, kg := kieuJSON(n), kieuJSON(g); kn != kg {
		return fmt.Sprintf("%s: kiểu N %s (%v), G %s (%v)", duong, kn, n, kg, g)
	}
	switch a := n.(type) {
	case nil:
		return ""
	case bool, string:
		if n != g {
			return fmt.Sprintf("%s: N %q, G %q", duong, fmt.Sprint(n), fmt.Sprint(g))
		}
	case json.Number:
		b := g.(json.Number)
		ra, ok1 := new(big.Rat).SetString(a.String())
		rb, ok2 := new(big.Rat).SetString(b.String())
		if !ok1 || !ok2 || ra.Cmp(rb) != 0 {
			return fmt.Sprintf("%s: số N %s, G %s", duong, a, b)
		}
	case []any:
		b := g.([]any)
		if len(a) != len(b) {
			return fmt.Sprintf("%s: mảng N %d phần tử, G %d", duong, len(a), len(b))
		}
		for i := range a {
			if d := soGiaTri(fmt.Sprintf("%s[%d]", duong, i), a[i], b[i]); d != "" {
				return d
			}
		}
	case map[string]any:
		b := g.(map[string]any)
		khoa := map[string]bool{}
		for k := range a {
			khoa[k] = true
		}
		for k := range b {
			khoa[k] = true
		}
		ds := make([]string, 0, len(khoa))
		for k := range khoa {
			ds = append(ds, k)
		}
		sort.Strings(ds)
		for _, k := range ds {
			va, coA := a[k]
			vb, coB := b[k]
			if coA != coB {
				return fmt.Sprintf("%s.%s: có ở N=%v, có ở G=%v", duong, k, coA, coB)
			}
			if d := soGiaTri(duong+"."+k, va, vb); d != "" {
				return d
			}
		}
	}
	return ""
}

// ── Cột NOW() ───────────────────────────────────────────────────────────────

// CotNowServer: cột thời gian do NOW()/CURRENT_TIMESTAMP của Postgres ghi
// (bởi worker, hay bởi seed tính tương đối theo giờ database) — không tất
// định giữa N và G. Mỗi cột có một dòng kèm lý do ở docs/ignore-list.md
// (TestCotNowServer_CoTrongIgnoreList); ChuanCotNow chỉ giữ "có/không và cùng
// thứ tự" (spec SP4 §6.1).
var CotNowServer = map[string][]string{
	"platform.outbox_events":    {"published_at", "next_retry_at"},
	"platform.processed_events": {"processed_at"},
	"catalog.product_view":      {"viewed_at"},
	"platform.idempotency_keys": {"expires_at"},
	"search.search_log":         {"created_at"},
}

// ChuanCotNow (tại chỗ): mỗi cột của cot trong d, giá trị khác NULL và khác
// mọi đồng hồ ảo trong ao (đồng hồ của từng bước của biến thể) thành
// "<now:k>" với k là hạng (từ 1) của giá trị trong các giá trị khác nhau đó
// của cột trong bảng, theo thời gian tăng dần. NULL và giá trị bằng một đồng
// hồ ảo (ghi từ Date/Deps.Now ở bước nào đó, tất định) giữ nguyên — một bên
// ghi đồng hồ ảo, bên kia ghi NOW() vẫn lộ thành diff.
func ChuanCotNow(d Dump, cot map[string][]string, ao []time.Time) {
	aoText := map[string]bool{}
	for _, t := range ao {
		aoText[VanBanTimestamp(t)] = true
	}
	doi := func(v *string) bool { return v != nil && !aoText[*v] }
	for bang, cs := range cot {
		dong := d[bang]
		for _, c := range cs {
			var gt []string
			for _, m := range dong {
				if v := m[c]; doi(v) && !slices.Contains(gt, *v) {
					gt = append(gt, *v)
				}
			}
			slices.SortFunc(gt, soThoiGian)
			for _, m := range dong {
				if v := m[c]; doi(v) {
					s := fmt.Sprintf("<now:%d>", slices.Index(gt, *v)+1)
					m[c] = &s
				}
			}
		}
	}
}

// soThoiGian so hai văn bản timestamp::text theo thời gian; không parse được
// thì so chuỗi.
func soThoiGian(a, b string) int {
	const mau = "2006-01-02 15:04:05.999999"
	ta, ea := time.Parse(mau, a)
	tb, eb := time.Parse(mau, b)
	if ea != nil || eb != nil {
		return strings.Compare(a, b)
	}
	return ta.Compare(tb)
}

// ── Bên Go ──────────────────────────────────────────────────────────────────

// TinNhanDenCua dựng delivery của bước message như broker giao: thân đúng
// byte Payload, messageId, routing key, headers (số JSON là float64).
func TinNhanDenCua(b golden.BuocWorker) inbox.TinNhanDen {
	m := inbox.TinNhanDen{Body: b.Payload, RoutingKey: b.RoutingKey}
	if b.MessageID != nil {
		m.MessageID = *b.MessageID
	}
	if b.Headers != nil {
		m.Headers = amqp.Table(b.Headers)
	}
	return m
}

// BenGoWorker là bên Go của replay worker trên database BenGo.Pool (Xoa,
// DatDongHo của BenGo). Bước message gọi inbox.XuLy với Consumer[queue]
// (cùng đường code với broker thật, chỉ thay nguồn message); bước nhip gọi
// Job[worker]: hàm trả lỗi mà cron.Job của worker bọc (MotNhip, DonDep, …);
// lỗi ⇒ KetQuaNack như @Cron của Nest ném (phán quyết R-10). Builder của
// từng worker (Task 7–12) nối GhiAMQP làm publisher và GhiES.URL làm
// ELASTICSEARCH_NODE của worker.
type BenGoWorker struct {
	*BenGo
	Consumer map[string]inbox.Consumer
	Job      map[string]func(context.Context) error
	Han      pg.HanTx
	Log      *slog.Logger
	AMQP     *GhiAMQP // nil ⇒ worker không publish
	ES       *GhiES   // nil ⇒ worker không gọi ES
	// DatRedisLoi bật/tắt lỗi trả lời trên client Redis RIÊNG của worker
	// (BuocWorker.RedisLoi; builder cài hook vào client đó). nil ⇒ worker
	// không có client tráo được: bước RedisLoi là lỗi hạ tầng.
	DatRedisLoi func(bool)
	// Viec chạy một việc của worker flash-sale (bước nhip có viec, chienDich).
	Viec func(ctx context.Context, viec, chienDich string) error
}

func (b *BenGoWorker) GuiWorker(ctx context.Context, s golden.BuocWorker) (KetQuaWorker, error) {
	kq := KetQuaWorker{}
	if s.Seed != "" {
		raw, err := os.ReadFile(testdb.DuongDanSeed(s.Seed))
		if err != nil {
			return kq, err
		}
		if _, err := b.Pool.Exec(ctx, string(raw)); err != nil {
			return kq, fmt.Errorf("nạp seed bước %s: %w", s.Seed, err)
		}
	}
	if b.AMQP != nil {
		b.AMQP.DatCongTac(s)
		b.AMQP.Lay()
	}
	if b.ES != nil {
		if err := b.ES.DatKichBan(s.ESTraVe); err != nil {
			return kq, err
		}
	}
	if s.GiuKhoaAdvisory != "" {
		nha, err := GiuKhoaAdvisory(ctx, b.Pool, s.GiuKhoaAdvisory)
		if err != nil {
			return kq, err
		}
		defer nha()
	}
	if err := DatRedisBuoc(ctx, b.Redis, s.RedisDat); err != nil {
		return kq, err
	}
	for k, ds := range s.RedisHang {
		for i, m := range ds {
			if err := b.Redis.ZAdd(ctx, k, goredis.Z{Score: float64(i + 1), Member: m}).Err(); err != nil {
				return kq, err
			}
		}
	}
	if s.RedisLoi {
		if b.DatRedisLoi == nil {
			return kq, fmt.Errorf("replaydiff: bước redisLoi mà G không có client Redis tráo được")
		}
		b.DatRedisLoi(true)
		defer b.DatRedisLoi(false)
	}
	switch s.Loai {
	case "message":
		c, ok := b.Consumer[s.Queue]
		if !ok {
			return kq, fmt.Errorf("replaydiff: G không có consumer cho queue %q", s.Queue)
		}
		log := b.Log
		if log == nil {
			log = slog.New(slog.DiscardHandler)
		}
		kq.KetQua = KetQuaCuaInbox(inbox.XuLy(ctx, b.Pool, c, TinNhanDenCua(s), b.Han, log))
	case "nhip":
		f, ok := b.Job[s.Worker]
		if s.Viec != "" {
			f, ok = func(ctx context.Context) error { return b.Viec(ctx, s.Viec, s.ChienDich) }, b.Viec != nil
		}
		if !ok {
			return kq, fmt.Errorf("replaydiff: G không có job cho worker %q", s.Worker)
		}
		kq.KetQua = KetQuaAck
		if err := f(ctx); err != nil {
			kq.KetQua = KetQuaNack
		}
	default:
		return kq, fmt.Errorf("replaydiff: loai bước %q", s.Loai)
	}
	if b.AMQP != nil {
		kq.AMQP = b.AMQP.Lay()
	}
	if b.ES != nil {
		kq.ES = b.ES.Lay()
	}
	return kq, nil
}

// DatRedisBuoc: SET k v EX 600 cho mỗi key của BuocWorker.RedisDat (theo thứ
// tự key). Bên Nest: chayBuocWorker của p-offline-worker.mjs, cùng lệnh.
func DatRedisBuoc(ctx context.Context, rdb *goredis.Client, ds map[string]string) error {
	ks := make([]string, 0, len(ds))
	for k := range ds {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	for _, k := range ks {
		if err := rdb.Set(ctx, k, ds[k], 600*time.Second).Err(); err != nil {
			return fmt.Errorf("replaydiff: đặt Redis %s: %w", k, err)
		}
	}
	return nil
}

// LoiRedisGia là lỗi trả lời Redis (goredis.Error) mà HookRedisLoi trả khi
// bật — như ReplyError của ioredis bên Nest.
type LoiRedisGia struct{}

func (LoiRedisGia) Error() string {
	return "READONLY You can't write against a read only replica. (replaydiff)"
}
func (LoiRedisGia) RedisError() {}

// HookRedisLoi: hook go-redis; Bat true ⇒ mọi lệnh (đơn và pipeline) trả
// LoiRedisGia, không gửi tới Redis.
type HookRedisLoi struct{ Bat atomic.Bool }

func (h *HookRedisLoi) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h *HookRedisLoi) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if h.Bat.Load() {
			cmd.SetErr(LoiRedisGia{})
			return LoiRedisGia{}
		}
		return next(ctx, cmd)
	}
}

func (h *HookRedisLoi) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		if h.Bat.Load() {
			for _, c := range cmds {
				c.SetErr(LoiRedisGia{})
			}
			return LoiRedisGia{}
		}
		return next(ctx, cmds)
	}
}

// GiuKhoaAdvisory giữ pg_advisory_xact_lock(hashtext(ten)) trong một tx mở
// trên một kết nối riêng của pool (khác phiên với worker) tới khi gọi nha
// (rollback rồi trả kết nối). Bên Nest: chayBuocWorker của
// p-offline-worker.mjs, cùng câu.
func GiuKhoaAdvisory(ctx context.Context, pool *pgxpool.Pool, ten string) (nha func(), err error) {
	c, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := c.Begin(ctx)
	if err != nil {
		c.Release()
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, ten); err != nil {
		_ = tx.Rollback(ctx)
		c.Release()
		return nil, fmt.Errorf("replaydiff: giữ khoá advisory %q: %w", ten, err)
	}
	return func() {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		c.Release()
	}, nil
}

// BenS3Worker bọc một BenWorker có MinIO giả (file-gc): trước Xoa chuyển
// S3Gia sang database của bên và xoá nhật ký; sau mỗi bước điền S3 bằng nhật
// ký thao tác object của S3Gia.
type BenS3Worker struct {
	BenWorker
	S3   *S3Gia
	Pool *pgxpool.Pool
}

func (b BenS3Worker) Xoa(ctx context.Context) error {
	b.S3.DatPool(b.Pool)
	b.S3.LayThaoTac()
	return b.BenWorker.Xoa(ctx)
}

func (b BenS3Worker) GuiWorker(ctx context.Context, s golden.BuocWorker) (KetQuaWorker, error) {
	b.S3.LayThaoTac()
	kq, err := b.BenWorker.GuiWorker(ctx, s)
	kq.S3 = b.S3.LayThaoTac()
	return kq, err
}
