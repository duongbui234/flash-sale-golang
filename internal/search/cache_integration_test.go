package search

// Integration test của boNhoDem trên Redis THẬT (spec SP1 §13.A
// "Integration": chuỗi lệnh GET/SET NX/poll/Lua của layHoacTinh). Key có hậu
// tố ngẫu nhiên và nằm dưới gotest:, KHÔNG dưới search:* hay lock:search:*:
// golden replay (cmd/api) DEL hai mẫu đó trước mỗi golden search và chạy song
// song với package này.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// redisThat nối Redis THẬT theo config thật. Skip khi -short, Fatal khi thiếu
// env (cùng quy ước test/integration/helper_test.go).
func redisThat(t *testing.T) *goredis.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("bỏ qua integration test ở chế độ -short")
	}
	if os.Getenv("REDIS_HOST") == "" {
		t.Fatal("REDIS_HOST chưa set — chạy: set -a && . .env && set +a && make test-int")
	}
	_, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	rdb := testredis.DB15(t)
	return rdb
}

// khoaRieng trả key gotest:search-cache:<hex> và tự DEL key cùng khoá của nó.
func khoaRieng(t *testing.T, rdb *goredis.Client) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	key := "gotest:search-cache:" + hex.EncodeToString(b)
	t.Cleanup(func() { rdb.Del(context.Background(), key, appredis.Keys.Lock(key)) })
	return key
}

// ghiLenh ghi tên lệnh (và key) đi qua client rồi cho đi tiếp tới Redis thật.
type ghiLenh struct {
	mu   sync.Mutex
	lenh []string
}

func (h *ghiLenh) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *ghiLenh) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}
func (h *ghiLenh) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		a := cmd.Args()
		ten := chuoiThamSo(a[0])
		if ten == "eval" {
			ten += " " + chuoiThamSo(a[3]) // khoá
		} else if len(a) > 1 {
			ten += " " + chuoiThamSo(a[1])
		}
		h.mu.Lock()
		h.lenh = append(h.lenh, ten)
		h.mu.Unlock()
		return next(ctx, cmd)
	}
}

func (h *ghiLenh) layVaXoa() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := strings.Join(h.lenh, ", ")
	h.lenh = nil
	return s
}

// boNhoDemThat: boNhoDem trên Redis thật, có ghi lệnh; sleeper không ngủ thật.
func boNhoDemThat(t *testing.T) (*boNhoDem, *goredis.Client, *ghiLenh) {
	t.Helper()
	rdb := redisThat(t)
	h := &ghiLenh{}
	rdb.AddHook(h)
	b := moiBoNhoDem(rdb, nil)
	b.ngu = func(context.Context, time.Duration) error { return nil }
	return b, rdb, h
}

// Miss rồi hit: đúng chuỗi lệnh, giá trị có TTL, khoá được nhả bằng Lua thật.
func TestLayHoacTinh_RedisThat_TruotRoiTrung(t *testing.T) {
	b, rdb, h := boNhoDemThat(t)
	ctx := context.Background()
	key := khoaRieng(t, rdb)
	d := &tinhDem{giaTri: []byte(`{"products":[],"suggestions":["ʰΣΑ"]}`)}

	got, err := b.layHoacTinh(ctx, key, 300*time.Second, hopLeJSON, d.tinh)
	if err != nil || string(got) != string(d.giaTri) || d.n != 1 {
		t.Fatalf("lần 1: got = %s, lỗi %v, số lần tính %d", got, err, d.n)
	}
	if s, muon := h.layVaXoa(), "get "+key+", set lock:"+key+", set "+key+", eval lock:"+key; s != muon {
		t.Errorf("lần 1: lệnh = %s\nmuốn %s", s, muon)
	}
	if v, _ := rdb.Get(ctx, key).Result(); v != string(d.giaTri) {
		t.Errorf("Redis = %q, muốn %s", v, d.giaTri)
	}
	if ttl := rdb.TTL(ctx, key).Val(); ttl <= 290*time.Second || ttl > 300*time.Second {
		t.Errorf("TTL = %v, muốn ~300s", ttl)
	}
	if n := rdb.Exists(ctx, appredis.Keys.Lock(key)).Val(); n != 0 {
		t.Errorf("khoá còn sau khi nhả (EXISTS = %d)", n)
	}
	h.layVaXoa() // bỏ GET/TTL/EXISTS của chính test

	lai, err := b.layHoacTinh(ctx, key, 300*time.Second, hopLeJSON, d.tinh)
	if err != nil || string(lai) != string(got) || d.n != 1 {
		t.Errorf("lần 2: got = %s, lỗi %v, số lần tính %d; muốn hit cùng byte", lai, err, d.n)
	}
	if s := h.layVaXoa(); s != "get "+key {
		t.Errorf("lần 2: lệnh = %s, muốn chỉ get", s)
	}
}

// Khoá đang bị người khác giữ: 3 lần GET khi chờ, tự tính, tự SET, và không
// chạm khoá (không EVAL).
func TestLayHoacTinh_RedisThat_KhoaNguoiKhac(t *testing.T) {
	b, rdb, h := boNhoDemThat(t)
	ctx := context.Background()
	key := khoaRieng(t, rdb)
	if err := rdb.Set(ctx, appredis.Keys.Lock(key), "khoa-nguoi-khac", 5*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	h.layVaXoa()
	d := &tinhDem{giaTri: []byte(`[]`)}
	if _, err := b.layHoacTinh(ctx, key, 60*time.Second, hopLeJSON, d.tinh); err != nil || d.n != 1 {
		t.Fatalf("lỗi %v, số lần tính %d", err, d.n)
	}
	muon := "get " + key + ", set lock:" + key + ", get " + key + ", get " + key + ", get " + key + ", set " + key
	if s := h.layVaXoa(); s != muon {
		t.Errorf("lệnh = %s\nmuốn %s", s, muon)
	}
	if v, _ := rdb.Get(ctx, appredis.Keys.Lock(key)).Result(); v != "khoa-nguoi-khac" {
		t.Errorf("khoá người khác = %q, muốn giữ nguyên", v)
	}
}

// Khoá hết hạn trong lúc tính rồi bị người khác lấy: Lua compare-and-delete
// thật KHÔNG xoá khoá mang token khác.
func TestLayHoacTinh_RedisThat_NhaKhoaChiXoaTokenCuaMinh(t *testing.T) {
	b, rdb, _ := boNhoDemThat(t)
	ctx := context.Background()
	key := khoaRieng(t, rdb)
	tinh := func(ctx context.Context) ([]byte, bool, error) {
		if err := rdb.Set(ctx, appredis.Keys.Lock(key), "token-nguoi-khac", 5*time.Second).Err(); err != nil {
			return nil, false, err
		}
		return []byte(`{}`), false, nil
	}
	if _, err := b.layHoacTinh(ctx, key, 60*time.Second, hopLeJSON, tinh); err != nil {
		t.Fatal(err)
	}
	if v, _ := rdb.Get(ctx, appredis.Keys.Lock(key)).Result(); v != "token-nguoi-khac" {
		t.Errorf("khoá = %q, muốn token của người khác còn nguyên", v)
	}
}

func TestRedisHelper_DB15(t *testing.T) {
	rdb := redisThat(t)
	if rdb.Options().DB != 15 {
		t.Fatalf("helper uses DB%d, want DB15", rdb.Options().DB)
	}
}
