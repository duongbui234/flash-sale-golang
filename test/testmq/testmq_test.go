package testmq

import "testing"

func TestKiemURL_ChiLoopback(t *testing.T) {
	for raw, muonLoi := range map[string]bool{
		"amqp://a:b@127.0.0.1:25701/": false, "http://localhost:15672": false, "http://[::1]:1": false,
		"amqp://a:b@10.0.0.5:5672/": true, "http://localhost.example.com": true, "": true, "http://%zz": true,
	} {
		if _, err := kiemURL(raw); (err != nil) != muonLoi {
			t.Errorf("kiemURL(%q) = %v, muốn lỗi = %v", raw, err, muonLoi)
		}
	}
}
