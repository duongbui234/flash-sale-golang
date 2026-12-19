package middleware

import "net/http"

// SecurityHeaders tái hiện apiHelmet (common/middleware/security-headers.ts).
// Giá trị PHẢI khớp golden chụp từ NestJS đang chạy thật — xem
// scripts/probe/p8-security-headers-capture.mjs và
// test/golden/headers/api-v1.json — và security_test.go so khớp từng key.
// Danh sách + giá trị dưới đây không được suy đoán từ tài liệu helmet: chúng
// được chép lại nguyên văn từ header thật do NestJS trả về, vì helmet có
// default option phức tạp (vd. contentSecurityPolicy có nhiều directive hơn
// một CSP "tối giản" viết tay sẽ đoán ra). helmet 8.3 (Nest 475ac71) xếp
// directive CSP sau default-src theo thứ tự chữ cái (đo bằng app của
// scripts/probe/p-health-down.mjs trên dist 475ac71).
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy",
			"default-src 'none';base-uri 'none';font-src 'self' https: data:;form-action 'none';"+
				"frame-ancestors 'none';img-src 'self' data:;object-src 'none';"+
				"script-src 'self';script-src-attr 'none';style-src 'self' https: 'unsafe-inline';"+
				"upgrade-insecure-requests")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-site")
		h.Set("Origin-Agent-Cluster", "?1")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-DNS-Prefetch-Control", "off")
		h.Set("X-Download-Options", "noopen")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Permitted-Cross-Domain-Policies", "none")
		h.Set("X-XSS-Protection", "0")
		// hidePoweredBy: Go không tự set X-Powered-By nên không cần gỡ.
		next.ServeHTTP(w, r)
	})
}
