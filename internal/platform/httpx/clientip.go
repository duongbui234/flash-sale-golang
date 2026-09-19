package httpx

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP mô phỏng req.ip của Express với `trust proxy = 1` (BE/main.ts:52),
// spec SP1 §7.2. Đã đọc nguồn proxy-addr@2.0.7 và forwarded@0.2.0:
//  1. Node gộp các dòng X-Forwarded-For lặp bằng ", ".
//  2. forwarded tách theo ",", chỉ cắt dấu cách 0x20 (KHÔNG cắt tab) và bỏ
//     phần tử rỗng.
//  3. trust = 1 nghĩa là chỉ tin một hop (socket), nên kết quả là phần tử PHẢI
//     NHẤT của XFF.
//  4. Không còn phần tử nào thì trả địa chỉ socket, ở đây là host của
//     r.RemoteAddr.
//
// Tuyệt đối không dùng middleware.RealIP của chi: nó ưu tiên True-Client-IP
// và X-Real-IP rồi mới tới phần tử TRÁI nhất của XFF, vừa khác Nest vừa bị giả
// mạo được (khảo sát KS-R4).
//
// Ca đã biết (chỉ gặp ở dev, vì ingress luôn ghi XFF): không có XFF thì Node
// trả dạng IPv4-mapped "::ffff:1.2.3.4", Go trả "1.2.3.4".
func ClientIP(r *http.Request) string {
	if vals := r.Header.Values("X-Forwarded-For"); len(vals) > 0 {
		parts := strings.Split(strings.Join(vals, ", "), ",")
		for i := len(parts) - 1; i >= 0; i-- {
			if p := strings.Trim(parts[i], " "); p != "" {
				return p
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
