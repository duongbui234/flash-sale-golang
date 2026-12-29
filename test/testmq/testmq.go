// Package testmq mở một vhost tạm trên RabbitMQ thử, để test có hàng đợi riêng
// mà không đụng vhost / (test/integration xoá sạch vhost đó).
package testmq

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// VHost tạo một vhost tạm và trả URL AMQP trỏ vào nó; test xong thì xoá.
//
// Cần RABBITMQ_URL, RABBITMQ_MGMT_URL ở loopback và RABBITMQ_TEST_XOA_SACH=1
// (lời đồng ý dùng broker thử). Thiếu, hay -short ⇒ skip.
func VHost(t *testing.T) string {
	t.Helper()
	raw, mgmt := os.Getenv("RABBITMQ_URL"), os.Getenv("RABBITMQ_MGMT_URL")
	if testing.Short() || raw == "" || mgmt == "" || os.Getenv("RABBITMQ_TEST_XOA_SACH") != "1" {
		t.Skip("cần RabbitMQ thử: RABBITMQ_URL, RABBITMQ_MGMT_URL, RABBITMQ_TEST_XOA_SACH=1, không có -short")
	}
	u, err := kiemURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kiemURL(mgmt); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	ten := "test-" + hex.EncodeToString(b)
	goi := func(method string) {
		req, err := http.NewRequest(method, strings.TrimSuffix(mgmt, "/")+"/api/vhosts/"+ten, nil)
		if err != nil {
			t.Fatal(err)
		}
		mk, _ := u.User.Password()
		req.SetBasicAuth(u.User.Username(), mk)
		req.Header.Set("Content-Type", "application/json")
		res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode/100 != 2 {
			t.Fatalf("testmq: %s vhost %s: HTTP %d", method, ten, res.StatusCode)
		}
	}
	goi(http.MethodPut) // người tạo có toàn quyền trên vhost mới
	t.Cleanup(func() { goi(http.MethodDelete) })
	u.Path = "/" + ten
	return u.String()
}

func kiemURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("testmq: %w", err)
	}
	if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("testmq: %q không phải loopback", u.Hostname())
	}
	return u, nil
}
