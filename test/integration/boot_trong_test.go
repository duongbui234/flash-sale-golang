package integration

// Bài boot trên hạ tầng trống (spec SP6 §8 mục 8): chạy binary cmd/api thật trên
// database chỉ có schema, Redis DB 15 rỗng, RabbitMQ đã xoá sạch và (khi có
// ES_THAT) Elasticsearch chưa có index products nào. Không có Nest. Sau khi ghép
// bốn lát chỉ cần chạy lại:
//
//	go test ./test/integration -count=1 -run TestBootTrong -v
//
// Cần DIRECT_URL, REDIS_HOST, REDIS_PORT, và RabbitMQ thử như
// rabbitmq_sp4a_test.go (thiếu thì skip). Vắng ES_THAT thì process trỏ vào cổng
// chết và phần kiểm index được bỏ, có ghi log. Mọi worker của worker.TatCa được
// bật, nên worker thêm sau này tự vào bài.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
	"github.com/ddevtk/flash-sale-golang/test/testes"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// haTangTrong là hạ tầng trống của một ca test.
type haTangTrong struct {
	t      *testing.T
	db     *testdb.DB
	rdb    *goredis.Client
	broker *brokerThu
	es     *testes.ES // nil khi vắng ES_THAT
	bin    string     // binary cmd/api
}

func moHaTangTrong(t *testing.T) *haTangTrong {
	t.Helper()
	h := &haTangTrong{t: t, broker: moBroker(t)}
	h.rdb = testredis.DB15(t)
	h.db = testdb.TaoDatabaseCoSchema(t)
	if os.Getenv("ES_THAT") == "" {
		t.Log("KHÔNG kiểm Elasticsearch: thiếu ES_THAT")
	} else {
		h.es = testes.Mo(t)
	}
	h.bin = filepath.Join(t.TempDir(), "api")
	cmd := exec.Command("go", "build", "-o", h.bin, "./cmd/api")
	cmd.Dir = "../.."
	if ra, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/api: %v\n%s", err, ra)
	}
	return h
}

// moiTruong là toàn bộ môi trường của process con: không thừa hưởng biến nào
// ngoài PATH, để thiếu một biến thì thấy ngay. Go và Nest dùng chung.
func (h *haTangTrong) moiTruong(dbURL string, cong int, them ...string) []string {
	o := h.rdb.Options()
	host, port, err := net.SplitHostPort(o.Addr)
	if err != nil {
		h.t.Fatal(err)
	}
	es := "http://127.0.0.1:9"
	if h.es != nil {
		es = h.es.URL
	}
	return append([]string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + h.t.TempDir(), "TZ=UTC", "NODE_ENV=development",
		"PORT=" + strconv.Itoa(cong), "FRONTEND_URL=http://localhost:3000",
		"DATABASE_URL=" + dbURL, "DIRECT_URL=" + dbURL,
		"REDIS_HOST=" + host, "REDIS_PORT=" + port, "REDIS_PASSWORD=" + o.Password, "REDIS_DB=15",
		"FEATURE_FLAGS_PUBSUB_CHANNEL=boot-trong-" + h.db.Ten,
		"RABBITMQ_HOST=" + h.broker.host, "RABBITMQ_PORT=" + strconv.Itoa(h.broker.port),
		"RABBITMQ_USER=" + h.broker.user, "RABBITMQ_PASS=" + h.broker.pass, "RABBITMQ_URI=" + h.broker.urlAMQP(),
		"MINIO_ENDPOINT=127.0.0.1", "MINIO_PORT=9", "MINIO_ACCESS_KEY=x", "MINIO_SECRET_KEY=x", "MINIO_BUCKET=x",
		"SMTP_HOST=127.0.0.1", "SMTP_PORT=9",
		"JWT_SECRET=boot-trong-access", "JWT_REFRESH_SECRET=boot-trong-refresh",
		"SHADOW_MIRROR_SECRET=boot-trong-mirror-secret-0123456789-0123456789",
		"ELASTICSEARCH_NODE=" + es, "RATE_LIMIT_MAX=100000",
	}, them...)
}

func batMoiWorker() string { return "GO_WORKERS_ON=" + strings.Join(worker.TatCa, ",") }

// nhatKy gom stdout và stderr của process con.
type nhatKy struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (n *nhatKy) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.b.Write(p)
}

func (n *nhatKy) String() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.b.String()
}

// tienTrinh là một process con đang chạy.
type tienTrinh struct {
	cmd *exec.Cmd
	url string
	log *nhatKy
	het chan struct{} // đóng khi process thoát
	loi error         // đọc sau khi het đóng
	mot sync.Once
}

func congTrong(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// chay khởi động process con; test xong thì tắt nó (chỉ theo PID của chính nó).
func (h *haTangTrong) chay(cong int, env []string, ten string, thamSo ...string) *tienTrinh {
	h.t.Helper()
	p := &tienTrinh{log: &nhatKy{}, het: make(chan struct{}), url: "http://127.0.0.1:" + strconv.Itoa(cong)}
	p.cmd = exec.Command(ten, thamSo...)
	p.cmd.Env, p.cmd.Dir = env, h.t.TempDir() // thư mục rỗng: không nạp .env nào
	p.cmd.Stdout, p.cmd.Stderr = p.log, p.log
	if err := p.cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	go func() { p.loi = p.cmd.Wait(); close(p.het) }()
	h.t.Cleanup(func() { p.tat(h.t) })
	return p
}

func (h *haTangTrong) chayGo(them ...string) *tienTrinh {
	h.t.Helper()
	cong := congTrong(h.t)
	return h.chay(cong, h.moiTruong(h.db.URL, cong, them...), h.bin)
}

// tat gửi SIGTERM rồi chờ process thoát; quá 20 giây thì giết.
func (p *tienTrinh) tat(t *testing.T) {
	p.mot.Do(func() {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-p.het:
		case <-time.After(20 * time.Second):
			t.Errorf("process %s không thoát sau SIGTERM 20 giây", p.url)
			_ = p.cmd.Process.Kill()
			<-p.het
		}
	})
}

// choSanSang chờ /health/ready trả muon.
func (p *tienTrinh) choSanSang(t *testing.T, muon int) {
	t.Helper()
	han := time.Now().Add(40 * time.Second)
	cuoi := "chưa nghe HTTP"
	for time.Now().Before(han) {
		select {
		case <-p.het:
			t.Fatalf("process thoát khi đang boot: %v\n%s", p.loi, p.log)
		default:
		}
		if res, err := http.Get(p.url + "/api/v1/health/ready"); err == nil {
			b, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode == muon {
				return
			}
			cuoi = fmt.Sprintf("%d %s", res.StatusCode, b)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("chờ /health/ready trả %d quá 40 giây, lần cuối: %s\n%s", muon, cuoi, p.log)
}

// khongLoi đòi log của process không có dòng mức ERROR.
func (p *tienTrinh) khongLoi(t *testing.T) {
	t.Helper()
	for d := range strings.Lines(p.log.String()) {
		if strings.Contains(d, `"level":"ERROR"`) || strings.Contains(d, "level=ERROR") {
			t.Errorf("log có dòng ERROR: %s", d)
		}
	}
}

// nguoi là một trình duyệt: giữ cookie, gửi Bearer và X-XSRF-TOKEN như frontend.
type nguoi struct {
	t     *testing.T
	goc   string
	http  *http.Client
	token string
}

func (h *haTangTrong) nguoiMoi(p *tienTrinh) *nguoi {
	jar, err := cookiejar.New(nil)
	if err != nil {
		h.t.Fatal(err)
	}
	return &nguoi{t: h.t, goc: p.url + "/api/v1", http: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

// goi gửi một request JSON, đòi status muon, rồi giải `data` vào ra (nil: bỏ qua).
func (n *nguoi) goi(muon int, method, duong string, than, ra any) {
	n.t.Helper()
	var body io.Reader
	if than != nil {
		b, err := json.Marshal(than)
		if err != nil {
			n.t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, n.goc+duong, body)
	if err != nil {
		n.t.Fatal(err)
	}
	if than != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if n.token != "" {
		req.Header.Set("Authorization", "Bearer "+n.token)
	}
	for _, c := range n.http.Jar.Cookies(req.URL) {
		if c.Name == "XSRF-TOKEN" {
			req.Header.Set("X-XSRF-TOKEN", c.Value)
		}
	}
	res, err := n.http.Do(req)
	if err != nil {
		n.t.Fatalf("%s %s: %v", method, duong, err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != muon {
		n.t.Fatalf("%s %s: %d %s; muốn %d", method, duong, res.StatusCode, b, muon)
	}
	if ra == nil {
		return
	}
	var env struct{ Data json.RawMessage }
	if err := json.Unmarshal(b, &env); err != nil {
		n.t.Fatalf("%s %s: %v (%s)", method, duong, err, b)
	}
	if err := json.Unmarshal(env.Data, ra); err != nil {
		n.t.Fatalf("%s %s: %v (%s)", method, duong, err, b)
	}
}

const matKhauThu = "Bootrong123"

func (n *nguoi) vao(duong, email string) (quyen []string) {
	n.t.Helper()
	than := map[string]string{"email": email, "password": matKhauThu}
	if duong == "register" {
		than["name"] = "Người thử"
	}
	var ra struct {
		AccessToken string
		Permissions []string
	}
	n.goi(http.StatusCreated, http.MethodPost, "/auth/"+duong, than, &ra)
	if ra.AccessToken == "" {
		n.t.Fatalf("%s %s: không có accessToken", duong, email)
	}
	n.token = ra.AccessToken
	return ra.Permissions
}

// cho chờ dieuKien đúng, tối đa 30 giây.
func (h *haTangTrong) cho(viec string, p *tienTrinh, dieuKien func() bool) {
	h.t.Helper()
	for han := time.Now().Add(30 * time.Second); !dieuKien(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(han) {
			h.t.Fatalf("chờ %s quá 30 giây\n%s", viec, p.log)
		}
	}
}

func (h *haTangTrong) hoi(cau string, thamSo ...any) string {
	h.t.Helper()
	var s *string
	if err := h.db.Conn.QueryRow(context.Background(), cau, thamSo...).Scan(&s); err != nil {
		h.t.Fatalf("%s: %v", cau, err)
	}
	if s == nil {
		return ""
	}
	return *s
}

// demBoot là số dòng ba việc boot phải để lại trên hạ tầng trống: quyền, quyền
// của vai trò, cờ, và hai sequence không cháy số.
const (
	cauDemBoot = `SELECT concat_ws(' ', (SELECT count(*) FROM iam.permissions), (SELECT count(*) FROM iam.role_permissions),
		(SELECT count(*) FROM platform.feature_flags), (SELECT last_value FROM iam.permissions_id_seq),
		(SELECT last_value FROM iam.role_permissions_id_seq))`
	muonDemBoot = "63 103 5 63 103"
)

// kiemBoot kiểm dấu vết của ba việc boot.
func (h *haTangTrong) kiemBoot() {
	h.t.Helper()
	if got := h.hoi(cauDemBoot); got != muonDemBoot {
		h.t.Errorf("quyền, quyền-của-vai-trò, cờ, hai sequence = %q, muốn %q", got, muonDemBoot)
	}
	for _, vaiTro := range []string{"ADMIN", "SELLER", "USER"} {
		if ttl := h.rdb.TTL(context.Background(), "perms:"+vaiTro).Val(); ttl <= 0 || ttl > time.Hour {
			h.t.Errorf("TTL perms:%s = %v, muốn trong (0, 1h]", vaiTro, ttl)
		}
	}
	if h.es == nil {
		return
	}
	if alias, index := h.chupES(); len(alias) != 1 || len(index) != 1 {
		h.t.Errorf("alias products trỏ %q, có %d index; muốn đúng một", alias, len(index))
	}
}

func (h *haTangTrong) chupES() ([]string, map[string]testes.Anh) {
	h.t.Helper()
	alias, index, err := h.es.Chup()
	if err != nil {
		h.t.Fatal(err)
	}
	return alias, index
}

// muonTopology là topology của Nest (fixture) mà Go phải tự khai trên broker trắng.
func muonTopology(t *testing.T) topologyRabbit {
	t.Helper()
	return themID048(t, boNgoaiSP4a(t, docFixtureRabbit(t).topologyRabbit))
}

// TestBootTrong_DungDuoc: hạ tầng trống, một process Go, không có Nest ⇒ khách
// đăng ký, đăng nhập, được phân quyền đúng, thấy cờ; exchange và queue tự khai
// đủ; người bán đăng sản phẩm thì khách tìm thấy. Quản trị viên đầu tiên phải
// nâng bằng SQL: cả hai backend không có đường nào khác.
func TestBootTrong_DungDuoc(t *testing.T) {
	h := moHaTangTrong(t)
	p := h.chayGo(batMoiWorker())
	sanSang := http.StatusOK
	if h.es == nil {
		sanSang = http.StatusServiceUnavailable
	}
	p.choSanSang(t, sanSang)
	h.kiemBoot()
	soTopology(t, muonTopology(t), h.broker.chupTopology(t))

	khach := h.nguoiMoi(p)
	khach.vao("register", "khach@thu.test")
	quyen := khach.vao("login", "khach@thu.test")
	if muon := strings.Split(h.hoi(`SELECT string_agg(p.key, ' ') FROM iam.role_permissions rp
		JOIN iam.permissions p ON p.id = rp.permission_id WHERE rp.role = 'USER'`), " "); len(quyen) != len(muon) {
		t.Errorf("đăng nhập trả %d quyền %q, bảng có %d", len(quyen), quyen, len(muon))
	}
	khach.goi(http.StatusForbidden, http.MethodGet, "/seller-application/pending", nil, nil)

	qt := h.nguoiMoi(p)
	qt.vao("register", "quantri@thu.test")
	if _, err := h.db.Conn.Exec(context.Background(), `UPDATE iam.users SET role = 'ADMIN' WHERE email = 'quantri@thu.test'`); err != nil {
		t.Fatal(err)
	}
	if quyen := qt.vao("login", "quantri@thu.test"); len(quyen) != 63 {
		t.Errorf("quản trị viên có %d quyền, muốn 63", len(quyen))
	}
	qt.goi(http.StatusOK, http.MethodGet, "/seller-application/pending", nil, nil)

	var co struct{ Flags map[string]bool }
	khach.goi(http.StatusOK, http.MethodGet, "/feature-flags/bootstrap", nil, &co)
	if len(co.Flags) != 3 {
		t.Errorf("cờ cho frontend = %v, muốn 3 cờ", co.Flags)
	}

	ban := h.nguoiMoi(p)
	ban.vao("register", "ban@thu.test")
	ban.goi(http.StatusCreated, http.MethodPost, "/seller-application/apply", map[string]string{"shopName": "Tiệm thử"}, nil)
	don := h.hoi(`SELECT id::text FROM iam.seller_applications`)
	qt.goi(http.StatusOK, http.MethodPatch, "/seller-application/"+don+"/approve", nil, nil)
	ban.vao("login", "ban@thu.test")
	qt.goi(http.StatusCreated, http.MethodPost, "/categories", map[string]string{"name": "Áo", "slug": "ao"}, nil)
	ban.goi(http.StatusCreated, http.MethodPost, "/products", map[string]any{
		"name": "Áo khoác chống nước", "categoryId": h.hoi(`SELECT id::text FROM catalog.categories`),
		"attributes": []any{map[string]any{"name": "Cỡ", "values": []string{"M"}}},
		"skus":       []any{map[string]any{"sku": "AK-M", "price": 250000, "originalPrice": 300000, "attributes": map[string]string{"Cỡ": "M"}, "stock": 5}},
	}, nil)

	// Đường đi: outbox ⇒ RabbitMQ ⇒ index (vắng Elasticsearch thì product_view).
	// Chờ xong rồi mới tìm: kết quả rỗng bị cache 60 giây.
	h.cho("sản phẩm vào chỗ tìm kiếm", p, func() bool {
		if h.es == nil {
			return h.hoi(`SELECT count(*)::text FROM catalog.product_view`) == "1"
		}
		_, index := h.chupES()
		for _, a := range index {
			if len(a.TaiLieu) == 1 {
				return true
			}
		}
		return false
	})
	var kq any
	khach.goi(http.StatusOK, http.MethodGet, "/search?q="+url.QueryEscape("ao khoac"), nil, &kq)
	if b, _ := json.Marshal(kq); !strings.Contains(string(b), "Áo khoác chống nước") {
		t.Errorf("tìm \"ao khoac\" không ra sản phẩm vừa đăng: %s", b)
	}
	if h.es != nil {
		if _, index := h.chupES(); len(index) != 1 {
			t.Errorf("có %d index products_v*, muốn 1", len(index))
		}
		p.khongLoi(t)
	}
	p.tat(t)
	if p.loi != nil {
		t.Errorf("tắt bằng SIGTERM: %v", p.loi)
	}
}

// TestBootTrong_NhieuProcess: 8 process boot cùng lúc trên hạ tầng trống ⇒ cả 8
// phục vụ được, dữ liệu như một process, một index (ID-070).
func TestBootTrong_NhieuProcess(t *testing.T) {
	h := moHaTangTrong(t)
	ps := make([]*tienTrinh, 8)
	for i := range ps {
		ps[i] = h.chayGo(batMoiWorker())
	}
	sanSang := http.StatusOK
	if h.es == nil {
		sanSang = http.StatusServiceUnavailable
	}
	for _, p := range ps {
		p.choSanSang(t, sanSang)
	}
	h.kiemBoot()
	soTopology(t, muonTopology(t), h.broker.chupTopology(t))
	if h.es != nil {
		for _, p := range ps {
			p.khongLoi(t)
		}
	}
	var wg sync.WaitGroup
	for _, p := range ps {
		wg.Go(func() { p.tat(t) })
	}
	wg.Wait()
}

// anhDB là mọi dòng của mọi bảng, kèm xmin và ctid (đổi khi dòng bị ghi, dù giá
// trị cũ), và mọi sequence.
func (h *haTangTrong) anhDB() map[string][]string {
	h.t.Helper()
	ctx := context.Background()
	ds := func(cau string) (ra []string) {
		h.t.Helper()
		rows, err := h.db.Conn.Query(ctx, cau)
		if err != nil {
			h.t.Fatalf("%s: %v", cau, err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				h.t.Fatal(err)
			}
			ra = append(ra, s)
		}
		if err := rows.Err(); err != nil {
			h.t.Fatal(err)
		}
		return ra
	}
	anh := map[string][]string{
		"sequence": ds(`SELECT format('%s.%s %s', schemaname, sequencename, last_value) FROM pg_sequences ORDER BY 1`),
	}
	for _, b := range ds(`SELECT format('%I.%I', n.nspname, c.relname) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'r' AND n.nspname NOT IN ('pg_catalog', 'information_schema') ORDER BY 1`) {
		anh[b] = ds(`SELECT concat_ws(' ', t.xmin, t.ctid, to_jsonb(t)) FROM ` + b + ` t ORDER BY 1`)
	}
	return anh
}

// khoaRedis là một khoá của DB 15.
type khoaRedis struct {
	Loai, GiaTri string
	TTL          time.Duration
}

func (h *haTangTrong) anhRedis() map[string]khoaRedis {
	h.t.Helper()
	ctx := context.Background()
	ra := map[string]khoaRedis{}
	khoa, err := h.rdb.Keys(ctx, "*").Result()
	if err != nil {
		h.t.Fatal(err)
	}
	for _, k := range khoa {
		if strings.HasPrefix(k, "rate_limit:") {
			continue // do chính choSanSang gọi /health/ready
		}
		x := khoaRedis{Loai: h.rdb.Type(ctx, k).Val(), TTL: h.rdb.TTL(ctx, k).Val()}
		switch x.Loai {
		case "string":
			x.GiaTri = h.rdb.Get(ctx, k).Val()
		case "set":
			v := h.rdb.SMembers(ctx, k).Val()
			slices.Sort(v)
			x.GiaTri = strings.Join(v, " ")
		}
		ra[k] = x
	}
	return ra
}

// TestBootTrong_LanHaiKhongGhi: boot lại trên hạ tầng đã đủ ⇒ chỉ mô tả và
// updated_at của 5 cờ, và cache quyền trong Redis, được ghi. Worker tắt: bài này
// đo riêng ba việc boot.
func TestBootTrong_LanHaiKhongGhi(t *testing.T) {
	h := moHaTangTrong(t)
	boot := func() {
		t.Helper()
		p := h.chayGo()
		if h.es == nil {
			p.choSanSang(t, http.StatusServiceUnavailable)
		} else {
			p.choSanSang(t, http.StatusOK)
			p.khongLoi(t)
		}
		p.tat(t)
	}
	boot()
	h.kiemBoot()
	// Admin chỉnh cờ, và mô tả bị sửa tay: lần hai trả mô tả về, giữ phần còn lại.
	if _, err := h.db.Conn.Exec(context.Background(), `UPDATE platform.feature_flags SET enabled = NOT enabled, rollout_percentage = 37, description = 'cũ', version = 9`); err != nil {
		t.Fatal(err)
	}
	db1, redis1 := h.anhDB(), h.anhRedis()
	const cauCo = `SELECT string_agg(concat_ws('|', name, enabled, rollout_percentage, version, created_at), ' ' ORDER BY name) FROM platform.feature_flags`
	co1 := h.hoi(cauCo)
	var alias1 []string
	var es1 map[string]testes.Anh
	if h.es != nil {
		alias1, es1 = h.chupES()
	}
	topo1 := h.broker.chupTopology(t)

	boot()
	db2 := h.anhDB()
	for b, dong := range db2 {
		if b != "platform.feature_flags" && !slices.Equal(dong, db1[b]) {
			t.Errorf("boot lần hai ghi %s:\n trước %q\n sau   %q", b, db1[b], dong)
		}
	}
	if slices.Equal(db1["platform.feature_flags"], db2["platform.feature_flags"]) {
		t.Error("ảnh DB không thấy việc ghi mô tả cờ: phép so ở trên không bắt được gì")
	}
	if co2 := h.hoi(cauCo); co2 != co1 {
		t.Errorf("boot lần hai đổi cờ ngoài mô tả:\n trước %s\n sau   %s", co1, co2)
	}
	if n := h.hoi(`SELECT count(*)::text FROM platform.feature_flags WHERE description <> 'cũ' AND description <> ''`); n != "5" {
		t.Errorf("%s cờ được trả lại mô tả, muốn 5", n)
	}
	redis2 := h.anhRedis()
	if len(redis1) != 3 || len(redis2) != 3 {
		t.Errorf("khoá Redis sau hai lần boot: %q rồi %q, muốn đúng 3 khoá perms:*", slices.Sorted(maps.Keys(redis1)), slices.Sorted(maps.Keys(redis2)))
	}
	for k, v := range redis2 {
		if v.GiaTri != redis1[k].GiaTri {
			t.Errorf("khoá %s đổi giá trị: %q thành %q", k, redis1[k].GiaTri, v.GiaTri)
		}
	}
	if h.es != nil {
		alias2, es2 := h.chupES()
		if !slices.Equal(alias1, alias2) || fmt.Sprint(es1) != fmt.Sprint(es2) {
			t.Errorf("boot lần hai đổi Elasticsearch: alias %q thành %q", alias1, alias2)
		}
	}
	soTopology(t, topo1, h.broker.chupTopology(t))
}

// TestBootTrong_ESChet_VanBoot: Elasticsearch chết ⇒ một dòng ERROR, vẫn boot, vẫn
// đăng ký được và tìm kiếm rơi về Postgres (NB-213 nói cái giá).
func TestBootTrong_ESChet_VanBoot(t *testing.T) {
	h := moHaTangTrong(t)
	p := h.chayGo(batMoiWorker(), "ELASTICSEARCH_NODE=http://127.0.0.1:9")
	p.choSanSang(t, http.StatusServiceUnavailable)
	if n := strings.Count(p.log.String(), "Failed to bootstrap product index"); n != 1 {
		t.Errorf("log có %d dòng báo tạo index hỏng, muốn 1:\n%s", n, p.log)
	}
	if got := h.hoi(cauDemBoot); got != muonDemBoot {
		t.Errorf("quyền và cờ = %q, muốn %q", got, muonDemBoot)
	}
	k := h.nguoiMoi(p)
	k.vao("register", "khach@thu.test")
	k.goi(http.StatusOK, http.MethodGet, "/search?q=ao", nil, nil)
}

// TestBootTrong_LoiGhi_KhongNgheHTTP: không ghi được bảng quyền hay bảng cờ ⇒
// process thoát với mã khác 0, log nêu đúng việc hỏng, và chưa từng nghe HTTP.
func TestBootTrong_LoiGhi_KhongNgheHTTP(t *testing.T) {
	for _, ca := range []struct{ ten, sql, muonLog string }{
		{"quyen", `ALTER TABLE iam.role_permissions ADD CONSTRAINT hong CHECK (role <> 'USER')`, "đồng bộ quyền"},
		{"co", `ALTER TABLE platform.feature_flags ADD CONSTRAINT hong CHECK (name = '')`, "gieo cờ mặc định"},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			h := moHaTangTrong(t)
			if _, err := h.db.Conn.Exec(context.Background(), ca.sql); err != nil {
				t.Fatal(err)
			}
			p := h.chayGo(batMoiWorker())
			select {
			case <-p.het:
			case <-time.After(30 * time.Second):
				t.Fatalf("process vẫn sống sau 30 giây:\n%s", p.log)
			}
			log := p.log.String()
			if p.loi == nil || !strings.Contains(log, ca.muonLog) {
				t.Errorf("thoát với %v, log phải nêu %q:\n%s", p.loi, ca.muonLog, log)
			}
			if strings.Contains(log, "api đang lắng nghe") {
				t.Errorf("process đã nghe HTTP dù %s hỏng:\n%s", ca.muonLog, log)
			}
		})
	}
}
