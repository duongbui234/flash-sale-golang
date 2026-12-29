package testes

import "testing"

// Chốt là hàm thuần: không request nào tới Elasticsearch của dev.
func TestKiemURL_ChanDev(t *testing.T) {
	const dev = "http://127.0.0.1:9200"
	for dc, muonLoi := range map[string]bool{
		"http://127.0.0.1:25901":  false,
		"http://127.0.0.1:9200":   true,
		"http://localhost:25901":  true,
		"http://127.0.0.1":        true,
		"http://10.0.0.5:25901":   true,
		"://":                     true,
		"http://127.0.0.1:9200/x": true,
	} {
		if err := kiemURL(dc, dev); (err != nil) != muonLoi {
			t.Errorf("kiemURL(%q) = %v, muốn lỗi = %v", dc, err, muonLoi)
		}
	}
	if err := kiemURL("http://127.0.0.1:25901", "http://localhost:25901"); err == nil {
		t.Error("ES_THAT trùng cổng ELASTICSEARCH_NODE phải bị chặn")
	}
}
