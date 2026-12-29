package replaydiff

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// ScriptOffline: app Nest offline tổng quát, tính từ gốc repo.
const ScriptOffline = "scripts/probe/p-offline.mjs"

func moiClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
}

// ── N ───────────────────────────────────────────────────────────────────────

// BenNest là app Nest offline chạy `p-offline.mjs --phuc-vu`.
type BenNest struct {
	URL, URLDieuKhien string
	client            *http.Client
	moi               sync.Once
}

// layClient: Gui được gọi song song (ca đua), nên khởi tạo một lần.
func (b *BenNest) layClient() *http.Client {
	b.moi.Do(func() {
		if b.client == nil {
			b.client = moiClient()
		}
	})
	return b.client
}

func (b *BenNest) dieuKhien(ctx context.Context, duong string, v any) error {
	than, _ := json.Marshal(v)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.URLDieuKhien+duong, bytes.NewReader(than))
	if err != nil {
		return err
	}
	res, err := b.layClient().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	tl, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("điều khiển %s: %d %s", duong, res.StatusCode, tl)
	}
	return nil
}

// GuiWorker gửi bước worker tới cổng điều khiển /__dieu-khien/worker của
// p-offline.mjs --module worker-<tên>. Thân AMQP/ES trên dây là văn bản thô
// (bodyText), đổi bằng ThanTuVanBan như bộ ghi phía Go.
func (b *BenNest) GuiWorker(ctx context.Context, s golden.BuocWorker) (KetQuaWorker, error) {
	// payloadText: JSON.parse phía Node làm tròn số lớn — gửi kèm văn bản thô
	// để content của message đúng byte Payload như phía Go.
	v := struct {
		golden.BuocWorker
		PayloadText *string `json:"payloadText,omitempty"`
	}{BuocWorker: s}
	if s.Payload != nil {
		t := string(s.Payload)
		v.PayloadText = &t
	}
	than, err := json.Marshal(v)
	if err != nil {
		return KetQuaWorker{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.URLDieuKhien+"/__dieu-khien/worker", bytes.NewReader(than))
	if err != nil {
		return KetQuaWorker{}, err
	}
	res, err := b.layClient().Do(req)
	if err != nil {
		return KetQuaWorker{}, err
	}
	defer res.Body.Close()
	tl, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return KetQuaWorker{}, fmt.Errorf("điều khiển /__dieu-khien/worker: %d %s", res.StatusCode, tl)
	}
	return giaiMaKetQuaNest(tl)
}

// giaiMaKetQuaNest đọc {"ketQua","amqp":[{…,"bodyText"}],"es":[{…,"bodyText"}],"s3"}.
func giaiMaKetQuaNest(tl []byte) (KetQuaWorker, error) {
	var v struct {
		KetQua string `json:"ketQua"`
		AMQP   []struct {
			BanGhiAMQP
			BodyText string `json:"bodyText"`
		} `json:"amqp"`
		ES []struct {
			BanGhiES
			BodyText string `json:"bodyText"`
		} `json:"es"`
		S3 []ThaoTacS3 `json:"s3"`
	}
	err := json.Unmarshal(tl, &v)
	if err == nil && v.KetQua != KetQuaAck && v.KetQua != KetQuaNack && v.KetQua != KetQuaNackRequeue {
		err = fmt.Errorf("ketQua %q", v.KetQua)
	}
	if err != nil {
		return KetQuaWorker{}, fmt.Errorf("kết quả worker Nest hỏng (%v): %s", err, tl)
	}
	kq := KetQuaWorker{KetQua: v.KetQua, S3: v.S3}
	for _, a := range v.AMQP {
		g := a.BanGhiAMQP
		g.Body, g.Headers = ThanTuVanBan([]byte(a.BodyText)), ChuanHeaderAMQP(g.Headers)
		kq.AMQP = append(kq.AMQP, g)
	}
	for _, e := range v.ES {
		g := e.BanGhiES
		g.Body = ThanTuVanBan([]byte(e.BodyText))
		kq.ES = append(kq.ES, g)
	}
	return kq, nil
}

func (b *BenNest) Xoa(ctx context.Context) error {
	return b.dieuKhien(ctx, "/__dieu-khien/xoa", map[string]any{})
}
func (b *BenNest) DatDongHo(ms int64) error {
	return b.dieuKhien(context.Background(), "/__dieu-khien/dong-ho", map[string]any{"ms": ms})
}
func (b *BenNest) Gui(ctx context.Context, m golden.MucOffline) (PhanHoi, error) {
	return GuiHTTP(ctx, b.layClient(), b.URL, m)
}

// ── G ───────────────────────────────────────────────────────────────────────

// BenGo là router Go (URL của httptest.NewServer(buildRouter(d))) trên
// database Pool, đồng hồ DatNow; Redis DB 15 dùng chung với N.
type BenGo struct {
	URL    string
	Pool   *pgxpool.Pool
	Redis  *goredis.Client
	Seed   string // tên file trong test/testdb/seed (seed của module)
	Cho    func(context.Context) error
	DatNow func(ms int64)
	client *http.Client
	moi    sync.Once
}

var reDB15 = regexp.MustCompile(`(^| )db=15( |$)`)

// FlushDB15 kiểm kết nối ở DB 15 (CLIENT INFO) rồi FLUSHDB.
func FlushDB15(ctx context.Context, rdb *goredis.Client) error {
	cn := rdb.Conn()
	defer cn.Close()
	info, err := cn.ClientInfo(ctx).Result()
	if err != nil {
		return err
	}
	if info.DB != 15 {
		return fmt.Errorf("replaydiff: Redis không ở DB 15 (db=%d)", info.DB)
	}
	return cn.FlushDB(ctx).Err()
}

// DatPhien đặt session:off-<role> của ba role như xoa() của p-offline.mjs.
func DatPhien(ctx context.Context, rdb *goredis.Client) error {
	for _, role := range []string{"ADMIN", "SELLER", "USER"} {
		v := fmt.Sprintf(`{"userId":%q,"role":%q}`, UID[role], role)
		if err := rdb.Set(ctx, "session:"+SID(role), v, 86400*time.Second).Err(); err != nil {
			return err
		}
	}
	return nil
}

// DatPhienThem đặt các phiên của <seed>.redis.json (nếu có; khoá "_…" bỏ qua),
// sau DatPhien — như xoa() của p-offline.mjs.
func DatPhienThem(ctx context.Context, rdb *goredis.Client, seed string) error {
	f := strings.TrimSuffix(testdb.DuongDanSeed(seed), ".sql") + ".redis.json"
	raw, err := os.ReadFile(f)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("%s: %w", f, err)
	}
	for k, v := range m {
		if strings.HasPrefix(k, "_") {
			continue
		}
		if err := datKhoaThu(ctx, rdb, k, v); err != nil {
			return fmt.Errorf("%s: khoá %s: %w", f, k, err)
		}
	}
	return nil
}

// datKhoaThu: chuỗi đặt hạn một ngày; mảng [member, score] là ZSET không hạn (phòng chờ
// của flash sale). Cùng luật với xoa() của p-offline.mjs.
func datKhoaThu(ctx context.Context, rdb *goredis.Client, k string, v json.RawMessage) error {
	var chuoi string
	if err := json.Unmarshal(v, &chuoi); err == nil {
		return rdb.Set(ctx, k, chuoi, 86400*time.Second).Err()
	}
	var cap [][2]any
	if err := json.Unmarshal(v, &cap); err != nil {
		return err
	}
	zs := make([]goredis.Z, len(cap))
	for i, c := range cap {
		diem, ok := c[1].(float64)
		if !ok {
			return fmt.Errorf("phần tử %d không có score số", i)
		}
		zs[i] = goredis.Z{Member: c[0], Score: diem}
	}
	return rdb.ZAdd(ctx, k, zs...).Err()
}

func (b *BenGo) Xoa(ctx context.Context) error {
	if err := FlushDB15(ctx, b.Redis); err != nil {
		return err
	}
	if err := testdb.DatLaiIDTatDinh(ctx, b.Pool); err != nil { // kiểm tên database thử trước mọi ghi
		return err
	}
	raw, err := os.ReadFile(testdb.DuongDanSeed(b.Seed))
	if err != nil {
		return err
	}
	if _, err := b.Pool.Exec(ctx, string(raw)); err != nil {
		return fmt.Errorf("nạp seed %s: %w", b.Seed, err)
	}
	if err := DatPhien(ctx, b.Redis); err != nil {
		return err
	}
	return DatPhienThem(ctx, b.Redis, b.Seed)
}

func (b *BenGo) DatDongHo(ms int64) error { b.DatNow(ms); return nil }

func (b *BenGo) Gui(ctx context.Context, m golden.MucOffline) (PhanHoi, error) {
	b.moi.Do(func() { // Gui được gọi song song (ca đua)
		if b.client == nil {
			b.client = moiClient()
		}
	})
	return GuiHTTP(ctx, b.client, b.URL, m)
}

// ── App Nest ────────────────────────────────────────────────────────────────

type boDem struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *boDem) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *boDem) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// MoAppNest chạy `node p-offline.mjs --module <module> --phuc-vu 0
// --dieu-khien 0` ở gocRepo trên database dbURL (id tất định + seed), secret
// CI, PROBE_KHOA_DB15=da-giu — bên gọi PHẢI đang giữ khoá Redis DB 15. Chờ
// dòng sẵn sàng (≤ 2 phút); cleanup đóng stdin, quá 30 s thì kill.
func MoAppNest(t testing.TB, gocRepo, module, dbURL string) *BenNest {
	t.Helper()
	cmd := exec.Command("node", ScriptOffline, "--module", module, "--phuc-vu", "0", "--dieu-khien", "0")
	cmd.Dir = gocRepo
	cmd.Env = append(os.Environ(), "PROBE_DATABASE_URL="+dbURL, "JWT_SECRET="+SecretCI, "PROBE_KHOA_DB15=da-giu")
	vao, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	ra, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	loi := &boDem{}
	cmd.Stderr = loi
	if err := cmd.Start(); err != nil {
		t.Fatalf("chạy app Nest offline: %v", err)
	}
	dong := make(chan string, 1)
	docXong := make(chan struct{})
	go func() {
		defer close(docXong)
		sc := bufio.NewScanner(ra)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		gui := false
		for sc.Scan() {
			// Prisma in prisma:error ra stdout; chỉ dòng JSON sanSang là tín hiệu.
			if !gui && strings.HasPrefix(sc.Text(), `{"sanSang"`) {
				dong <- sc.Text()
				gui = true
			}
		}
		if !gui {
			dong <- ""
		}
	}()
	t.Cleanup(func() {
		_ = vao.Close()
		xong := make(chan error, 1)
		go func() {
			<-docXong
			xong <- cmd.Wait()
		}()
		select {
		case <-xong:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			<-xong
		}
	})
	var s struct {
		SanSang       bool `json:"sanSang"`
		Cong          int  `json:"cong"`
		CongDieuKhien int  `json:"congDieuKhien"`
	}
	select {
	case d := <-dong:
		if err := json.Unmarshal([]byte(d), &s); err != nil || !s.SanSang || s.Cong == 0 || s.CongDieuKhien == 0 {
			t.Fatalf("app Nest offline không sẵn sàng (dòng %q):\n%s", d, loi.String())
		}
	case <-time.After(2 * time.Minute):
		t.Fatalf("app Nest offline: chờ sẵn sàng quá 2 phút:\n%s", loi.String())
	}
	return &BenNest{URL: fmt.Sprintf("http://127.0.0.1:%d", s.Cong), URLDieuKhien: fmt.Sprintf("http://127.0.0.1:%d", s.CongDieuKhien)}
}

func (b *BenNest) ChoAudit(ctx context.Context) error {
	return b.dieuKhien(ctx, "/__dieu-khien/cho-audit", map[string]any{})
}
func (b *BenGo) ChoAudit(ctx context.Context) error {
	if b.Cho != nil {
		return b.Cho(ctx)
	}
	return nil
}
