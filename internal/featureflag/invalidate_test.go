package featureflag

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// kenhThu: kênh Pub/Sub riêng mỗi test — KHÔNG BAO GIỜ kênh mặc định (L1 của
// Nest dev nghe kênh đó, Global Constraints của plan sp3b).
func kenhThu(t testing.TB) string {
	t.Helper()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "ks3b-test:" + hex.EncodeToString(b)
}

// nghe subscribe kenh, trả hàm lấy các message đã nhận (chờ tối đa d cho n
// message).
func nghe(t *testing.T, rdb *goredis.Client, kenh string) func(n int, d time.Duration) []string {
	t.Helper()
	ps := rdb.Subscribe(context.Background(), kenh)
	if _, err := ps.Receive(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ps.Close() })
	ch := ps.Channel()
	var nhan []string
	return func(n int, d time.Duration) []string {
		het := time.After(d)
		for len(nhan) < n {
			select {
			case m := <-ch:
				nhan = append(nhan, m.Payload)
			case <-het:
				return nhan
			}
		}
		return nhan
	}
}

// hookLoi làm lệnh tên ten trả lỗi giả.
type hookLoi struct{ ten string }

func (h hookLoi) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h hookLoi) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if cmd.Name() == h.ten {
			cmd.SetErr(errors.New("lỗi giả " + h.ten))
			return cmd.Err()
		}
		return next(ctx, cmd)
	}
}
func (h hookLoi) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

func TestInvalidator_PayloadDungByte(t *testing.T) {
	ctx := context.Background()
	rdb := testredis.DB15(t)
	kenh := kenhThu(t)
	lay := nghe(t, rdb, kenh)
	if err := rdb.HSet(ctx, "feature-flags:cache", "ks_a", "{}", "ks_b", "{}").Err(); err != nil {
		t.Fatal(err)
	}
	iv := NewInvalidator(rdb, kenh, nil)
	if err := iv.Xoa(ctx, "ks_a", 2, "updated"); err != nil {
		t.Fatal(err)
	}
	if err := iv.Xoa(ctx, "ks_b", 4, "deleted"); err != nil {
		t.Fatal(err)
	}
	got := lay(2, 2*time.Second)
	muon := []string{`{"flagName":"ks_a","version":2,"action":"updated"}`, `{"flagName":"ks_b","version":4,"action":"deleted"}`}
	if len(got) != 2 || got[0] != muon[0] || got[1] != muon[1] {
		t.Fatalf("message %q, muốn %q", got, muon)
	}
	if n, _ := rdb.HLen(ctx, "feature-flags:cache").Result(); n != 0 {
		t.Errorf("hash còn %d field", n)
	}
}

// Tên có ký tự JSON đặc biệt: JSON.stringify của Node (không escape '<', '>', '&').
func TestInvalidator_TenDacBiet_NhuJSONStringify(t *testing.T) {
	rdb := testredis.DB15(t)
	kenh := kenhThu(t)
	lay := nghe(t, rdb, kenh)
	if err := NewInvalidator(rdb, kenh, nil).Xoa(context.Background(), `a<b>&"c`, 1, "updated"); err != nil {
		t.Fatal(err)
	}
	if got := lay(1, 2*time.Second); len(got) != 1 || got[0] != `{"flagName":"a<b>&\"c","version":1,"action":"updated"}` {
		t.Fatalf("message %q", got)
	}
}

func TestInvalidator_HDELLoi_VanPublish(t *testing.T) {
	rdb := testredis.DB15(t)
	kenh := kenhThu(t)
	lay := nghe(t, rdb, kenh)
	rdbLoi := goredis.NewClient(rdb.Options())
	t.Cleanup(func() { _ = rdbLoi.Close() })
	rdbLoi.AddHook(hookLoi{"hdel"})
	if err := NewInvalidator(rdbLoi, kenh, nil).Xoa(context.Background(), "ks_a", 2, "updated"); err != nil {
		t.Fatalf("HDEL lỗi phải chỉ warn: %v", err)
	}
	if got := lay(1, 2*time.Second); len(got) != 1 {
		t.Fatalf("không publish sau HDEL lỗi: %q", got)
	}
}

func TestInvalidator_PublishLoi_TraLoi(t *testing.T) {
	rdb := testredis.DB15(t)
	rdbLoi := goredis.NewClient(rdb.Options())
	t.Cleanup(func() { _ = rdbLoi.Close() })
	rdbLoi.AddHook(hookLoi{"publish"})
	if err := NewInvalidator(rdbLoi, kenhThu(t), nil).Xoa(context.Background(), "ks_a", 2, "updated"); err == nil {
		t.Fatal("PUBLISH lỗi phải trả lỗi")
	}
}

func TestInvalidator_KenhRong_Panic(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("kênh rỗng phải panic")
		}
	}()
	NewInvalidator(nil, "", nil)
}

func TestInvalidator_DB15TuChoiKenhMacDinh(t *testing.T) {
	// Không kết nối: cấu hình sai phải bị chặn trước mọi HDEL/PUBLISH.
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", DB: 15})
	defer rdb.Close()
	defer func() {
		if recover() == nil {
			t.Fatal("DB15 không được dùng kênh invalidate mặc định")
		}
	}()
	NewInvalidator(rdb, "feature-flags:invalidate", nil)
}

func TestInvalidator_DB0ChoPhepKenhMacDinh(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", DB: 0})
	defer rdb.Close()
	NewInvalidator(rdb, "feature-flags:invalidate", nil)
}
