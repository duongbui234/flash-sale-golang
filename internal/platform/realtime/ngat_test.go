package realtime

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// Thân request đúng từng byte JSON.stringify của redis-adapter 8.3.0
// (disconnectSockets, dist/index.js): uid, type 4, opts {rooms, except}, close.
func TestThongDiepNgat_DungDinhDangAdapter(t *testing.T) {
	muon := `{"uid":"Ab3xYz","type":4,"opts":{"rooms":["session:0f8b4c2e-3d1a-4b6f-9e2d-7a5c1b3e9f00"],"except":[]},"close":true}`
	if got := string(ThongDiepNgat("Ab3xYz", "0f8b4c2e-3d1a-4b6f-9e2d-7a5c1b3e9f00")); got != muon {
		t.Errorf("= %s\nmuốn %s", got, muon)
	}
	if KenhYeuCau("/notifications") != "socket.io-request#/notifications#" {
		t.Errorf("kênh = %q", KenhYeuCau("/notifications"))
	}
	if u := uidNgauNhien(); len(u) != 6 {
		t.Errorf("uid %q", u)
	}
}

// NgatPhien trên Redis thật: mỗi namespace đã đăng ký nhận đúng một request
// trên kênh của nó, cùng uid của bộ gửi. Không REDIS_HOST ⇒ bỏ qua.
func TestNgatPhien_RedisThat(t *testing.T) {
	if testing.Short() || os.Getenv("REDIS_HOST") == "" {
		t.Skip("cần REDIS_HOST (không chạy ở -short)")
	}
	rdb := goredis.NewClient(&goredis.Options{Addr: diaChiRedis()})
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	var kenh []string
	for _, ns := range NamespaceDaDangKy {
		kenh = append(kenh, KenhYeuCau(ns))
	}
	sub := rdb.Subscribe(ctx, kenh...)
	t.Cleanup(func() { _ = sub.Close() })
	for range kenh { // xác nhận subscribe của từng kênh
		if _, err := sub.Receive(ctx); err != nil {
			t.Fatal(err)
		}
	}
	xong := make(chan struct{}, 1)
	b := NewBoNgat(rdb, nil)
	b.xong = xong
	b.NgatPhien(ctx, "sid-thu")
	select {
	case <-xong:
	case <-time.After(5 * time.Second):
		t.Fatal("NgatPhien không gửi xong")
	}
	nhan := map[string]string{}
	for range NamespaceDaDangKy {
		m, err := sub.ReceiveTimeout(ctx, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		msg := m.(*goredis.Message)
		nhan[msg.Channel] = msg.Payload
	}
	for _, k := range kenh {
		if nhan[k] != string(ThongDiepNgat(b.uid, "sid-thu")) {
			t.Errorf("kênh %s nhận %q", k, nhan[k])
		}
	}
}

// Bộ nil hay không Redis: không làm gì, không panic.
func TestNgatPhien_NilKhongLamGi(t *testing.T) {
	var b *BoNgat
	b.NgatPhien(context.Background(), "x")
	(&BoNgat{}).NgatPhien(context.Background(), "x")
}

// diaChiRedis: REDIS_HOST cùng REDIS_PORT (vắng thì 6379), như testredis và
// p-socket-ngat.mjs. Gắn cứng 6379 thì Go và pod Node nói hai Redis khác nhau.
func diaChiRedis() string {
	return net.JoinHostPort(os.Getenv("REDIS_HOST"), cmp.Or(os.Getenv("REDIS_PORT"), "6379"))
}

// Bộ ngắt của Go ngắt được socket của một pod Socket.IO THẬT (socket.io 4.8.4
// + @socket.io/redis-adapter 8.3.0 của repo Nest, scripts/probe/p-socket-
// ngat.mjs): hai socket của phiên ở hai namespace bị ngắt, socket của phiên
// khác còn. Cần NEST_BACKEND (node_modules) và REDIS_HOST; không chạy ở -short.
func TestNgatPhien_PodSocketIOThat(t *testing.T) {
	nest := os.Getenv("NEST_BACKEND")
	if testing.Short() || os.Getenv("REDIS_HOST") == "" || nest == "" {
		t.Skip("cần NEST_BACKEND và REDIS_HOST (không chạy ở -short)")
	}
	if _, err := os.Stat(filepath.Join(nest, "node_modules", "socket.io")); err != nil {
		t.Skipf("NEST_BACKEND chưa cài node_modules: %v", err)
	}
	sidNgat, sidKhac := "r1-ngat-"+uidNgauNhien(), "r1-khac-"+uidNgauNhien()
	cmd := exec.Command("node", filepath.Join("..", "..", "..", "scripts", "probe", "p-socket-ngat.mjs"), sidNgat, sidKhac)
	cmd.Env = os.Environ()
	ra, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var loi bytes.Buffer
	cmd.Stderr = &loi
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	sc := bufio.NewScanner(ra)
	if !sc.Scan() || sc.Text() != `{"sanSang":true}` {
		t.Fatalf("pod không sẵn sàng: %q, stderr %s", sc.Text(), loi.String())
	}
	rdb := goredis.NewClient(&goredis.Options{Addr: diaChiRedis()})
	t.Cleanup(func() { _ = rdb.Close() })
	NewBoNgat(rdb, nil).NgatPhien(context.Background(), sidNgat)
	if !sc.Scan() {
		t.Fatalf("pod không in kết quả, stderr %s", loi.String())
	}
	if got := sc.Text(); got != `{"A":true,"B":true,"C":false}` {
		t.Fatalf("kết quả %s, muốn A, B bị ngắt và C còn; stderr %s", got, loi.String())
	}
}
