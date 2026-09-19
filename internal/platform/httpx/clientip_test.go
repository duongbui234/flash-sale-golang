package httpx

import (
	"net/http/httptest"
	"testing"
)

// ClientIP phải trả ĐÚNG req.ip của Express với `trust proxy = 1`
// (BE/main.ts:52): proxy-addr@2.0.7 lấy phần tử PHẢI NHẤT của XFF do
// forwarded@0.2.0 tách, không có XFF thì lấy địa chỉ socket. Spec SP1 §7.2,
// khảo sát KS-R4. Rate limit dùng giá trị này làm subject của key Redis dùng
// chung với NestJS, nên lệch một ký tự là hai backend đếm hai bucket khác nhau.
func TestClientIP_KhopReqIpExpressTrustProxy1(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		xff        []string // mỗi phần tử là MỘT dòng header X-Forwarded-For
		khac       map[string]string
		want       string
	}{
		{"không XFF: host của RemoteAddr IPv4", "192.0.2.10:54321", nil, nil, "192.0.2.10"},
		{"không XFF: host của RemoteAddr IPv6", "[2001:db8::7]:443", nil, nil, "2001:db8::7"},
		{"RemoteAddr không có cổng: trả nguyên văn", "192.0.2.10", nil, nil, "192.0.2.10"},
		{"XFF một phần tử", "10.0.0.1:1", []string{"203.0.113.5"}, nil, "203.0.113.5"},
		{"XFF nhiều phần tử: lấy PHẢI NHẤT", "10.0.0.1:1", []string{"198.51.100.1, 198.51.100.2, 203.0.113.5"}, nil, "203.0.113.5"},
		// Node gộp các dòng x-forwarded-for lặp bằng ", " trước khi forwarded tách.
		{"XFF nhiều dòng: nối rồi lấy phải nhất", "10.0.0.1:1", []string{"198.51.100.1, 198.51.100.2", "203.0.113.5"}, nil, "203.0.113.5"},
		{"phần tử rỗng bị bỏ", "10.0.0.1:1", []string{"198.51.100.1,,203.0.113.5,"}, nil, "203.0.113.5"},
		{"XFF không có phần tử nào: về RemoteAddr", "192.0.2.10:1", []string{" , ,"}, nil, "192.0.2.10"},
		// forwarded@0.2.0 chỉ cắt dấu cách 0x20, không cắt tab.
		{"chỉ cắt dấu cách, giữ tab", "10.0.0.1:1", []string{"198.51.100.1,\t203.0.113.5"}, nil, "\t203.0.113.5"},
		// Khác middleware.RealIP của chi: không đọc True-Client-IP/X-Real-IP (giả
		// mạo được), và không lấy phần tử TRÁI nhất.
		{"bỏ qua True-Client-IP và X-Real-IP", "10.0.0.1:1", []string{"203.0.113.5"},
			map[string]string{"True-Client-IP": "1.1.1.1", "X-Real-IP": "2.2.2.2"}, "203.0.113.5"},
		{"không XFF thì cũng bỏ qua X-Real-IP", "192.0.2.10:1", nil,
			map[string]string{"X-Real-IP": "2.2.2.2"}, "192.0.2.10"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tc.remoteAddr
			for _, v := range tc.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			for k, v := range tc.khac {
				r.Header.Set(k, v)
			}
			if got := ClientIP(r); got != tc.want {
				t.Errorf("ClientIP = %q, muốn %q", got, tc.want)
			}
		})
	}
}
