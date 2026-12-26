package realtime

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"
)

// Phat gửi mỗi sự kiện vào kênh của phòng nó. Kênh có tiền tố riêng của test: Pub/Sub
// không theo DB, dùng "socket.io" là tới pod Nest của dev.
func TestPhat_RedisThat(t *testing.T) {
	if testing.Short() || os.Getenv("REDIS_HOST") == "" {
		t.Skip("cần REDIS_HOST (không chạy ở -short)")
	}
	cong := os.Getenv("REDIS_PORT")
	if cong == "" {
		cong = "6379"
	}
	rdb := goredis.NewClient(&goredis.Options{Addr: os.Getenv("REDIS_HOST") + ":" + cong, Password: os.Getenv("REDIS_PASSWORD")})
	t.Cleanup(func() { _ = rdb.Close() })
	ctx, huy := context.WithTimeout(context.Background(), 10*time.Second)
	defer huy()
	tienTo := "ks5l2-" + uidNgauNhien()
	sub := rdb.PSubscribe(ctx, tienTo+"*")
	t.Cleanup(func() { _ = sub.Close() })
	if _, err := sub.Receive(ctx); err != nil {
		t.Fatal(err)
	}
	b := NewBoPhat(rdb, tienTo, prometheus.NewRegistry(), nil)
	b.Phat(ctx, "/flash-sale", SuKien{Phong: "user:u1", Ten: "a", DuLieu: Doi{{"x", int64(1)}}}, SuKien{Phong: "campaign:c1", Ten: "b", DuLieu: Doi{}})
	b.Phat(ctx, "/flash-sale") // không có gì để gửi
	for _, want := range []string{"#/flash-sale#user:u1#", "#/flash-sale#campaign:c1#"} {
		m, err := sub.ReceiveMessage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if m.Channel != tienTo+want || !strings.Contains(m.Payload, "/flash-sale") {
			t.Errorf("kênh %q, muốn %q", m.Channel, tienTo+want)
		}
	}
}

// Redis chết: không trả lỗi cho bên gọi, đếm từng sự kiện, một dòng cảnh báo.
func TestPhat_RedisChet(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialTimeout: 200 * time.Millisecond})
	t.Cleanup(func() { _ = rdb.Close() })
	reg := prometheus.NewRegistry()
	var nhat bytes.Buffer
	b := NewBoPhat(rdb, "", reg, slog.New(slog.NewTextHandler(&nhat, nil)))
	b.Phat(context.Background(), "/flash-sale", SuKien{Ten: "checkout_ready"}, SuKien{Ten: "checkout_ready"}, SuKien{Ten: "stock_update"})
	mfs, err := reg.Gather()
	if err != nil || len(mfs) != 1 || mfs[0].GetName() != "realtime_publish_errors_total" {
		t.Fatalf("metric = %v, %v", mfs, err)
	}
	dem := map[string]float64{}
	for _, m := range mfs[0].GetMetric() {
		dem[m.GetLabel()[0].GetValue()] = m.GetCounter().GetValue()
	}
	if len(dem) != 2 || dem["checkout_ready"] != 2 || dem["stock_update"] != 1 {
		t.Errorf("đếm lỗi = %v", dem)
	}
	if n := strings.Count(nhat.String(), "level=WARN"); n != 1 {
		t.Errorf("%d cảnh báo, muốn 1:\n%s", n, nhat.String())
	}
	if got := b.kenh("/flash-sale", "user:u1"); got != "socket.io#/flash-sale#user:u1#" {
		t.Errorf("kênh mặc định = %q", got)
	}
}
