// cmd/api/socket_song_test.go
//
// Sự kiện flash sale mà Go phát có tới đúng trình duyệt không (SP5 lát 2, Task 6): pod Nest
// thật (FlashSaleGateway, RedisIoAdapter) và socket.io-client thật của frontend. So từng byte
// với Nest thì TestReplayWorker/flash-sale đã làm; test này chứng minh cả đường đi.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
)

// SOCKET_SONG_REDIS=<host:cổng của Redis TẠM>: adapter thật dùng kênh "socket.io…", và
// Pub/Sub không theo DB, nên không bao giờ chạy trên Redis của dev.
func TestSocketSong(t *testing.T) {
	addr := os.Getenv("SOCKET_SONG_REDIS")
	if addr == "" {
		t.Skip("cần SOCKET_SONG_REDIS=<host:cổng> của một Redis tạm, Node và dist của Nest")
	}
	host, cong, _ := strings.Cut(addr, ":")
	if cong == "" || cong == "6379" {
		t.Fatalf("SOCKET_SONG_REDIS=%q: phải là Redis tạm, không phải cổng 6379 của dev", addr)
	}
	const a, b, cd = "5b2c0000-0000-7000-8000-000000049941", "5b2c0000-0000-7000-8000-000000049942", "01900000-0000-7000-8000-000000060001"
	ctx, huy := context.WithTimeout(t.Context(), 40*time.Second)
	defer huy()
	cmd := exec.CommandContext(ctx, "node", "../../scripts/probe/p-socket-flash.mjs")
	cmd.Env = append(os.Environ(), "REDIS_HOST="+host, "REDIS_PORT="+cong, "USER_A="+a, "USER_B="+b, "CD="+cd)
	cmd.Stderr = os.Stderr
	vao, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	ra, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(ra)
	doc := func(v any) {
		t.Helper()
		if !sc.Scan() {
			t.Fatalf("script dừng sớm: %v", cmd.Wait())
		}
		if err := json.Unmarshal(sc.Bytes(), v); err != nil {
			t.Fatalf("%q: %v", sc.Text(), err)
		}
	}
	var ss struct{ SanSang bool }
	if doc(&ss); !ss.SanSang {
		t.Fatal("script chưa sẵn sàng")
	}

	rdb := goredis.NewClient(&goredis.Options{Addr: addr})
	defer func() { _ = rdb.Close() }()
	d := func(cs ...any) (ra realtime.Doi) {
		for i := 0; i < len(cs); i += 2 {
			ra = append(ra, realtime.Cap{Khoa: cs[i].(string), GiaTri: cs[i+1]})
		}
		return ra
	}
	phong := "campaign:" + cd
	realtime.NewBoPhat(rdb, "", nil, nil).Phat(ctx, "/flash-sale",
		realtime.SuKien{Phong: "user:" + a, Ten: "checkout_ready", DuLieu: d("campaignId", cd, "expiresInSeconds", int64(300), "message", "Đến lượt bạn!")},
		realtime.SuKien{Phong: "user:" + b, Ten: "order_result", DuLieu: d("campaignId", cd, "status", "success", "orderId", "o1", "message", "Đặt hàng thành công")},
		realtime.SuKien{Phong: phong, Ten: "queue_position", DuLieu: d("totalInQueue", int64(1234), "lastBatchSize", int64(50))},
		realtime.SuKien{Phong: phong, Ten: "stock_update", DuLieu: d("campaignId", cd, "stocks", d("s1", float64(-2), "s2", float64(70000)), "updatedAt", "2026-12-26T00:00:00.000Z")},
		realtime.SuKien{Phong: phong, Ten: "campaign_ended", DuLieu: d("campaignId", cd, "endedAt", "2026-12-26T00:00:00.000Z")},
		realtime.SuKien{Phong: "campaign:khac", Ten: "campaign_ended", DuLieu: d()})
	if _, err := io.WriteString(vao, "xong\n"); err != nil {
		t.Fatal(err)
	}
	var kq struct{ Nhan map[string][]any }
	doc(&kq)
	_ = cmd.Wait()

	chung := `["queue_position",{"totalInQueue":1234,"lastBatchSize":50}],["stock_update",{"campaignId":"` + cd + `","stocks":{"s1":-2,"s2":70000},"updatedAt":"2026-12-26T00:00:00.000Z"}],["campaign_ended",{"campaignId":"` + cd + `","endedAt":"2026-12-26T00:00:00.000Z"}]`
	moi := `["checkout_ready",{"campaignId":"` + cd + `","expiresInSeconds":300,"message":"Đến lượt bạn!"}]`
	var want map[string][]any
	if err := json.Unmarshal([]byte(`{"a1":[`+moi+`,`+chung+`],"a2":[`+moi+`],"b1":[["order_result",{"campaignId":"`+cd+`","status":"success","orderId":"o1","message":"Đặt hàng thành công"}],`+chung+`]}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(kq.Nhan, want) {
		t.Errorf("trình duyệt nhận\n%v\nmuốn\n%v", kq.Nhan, want)
	}
}
