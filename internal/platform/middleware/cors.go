package middleware

import (
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
)

// CORS khớp app.enableCors({ origin: FRONTEND_URL, credentials: true }) (main.ts:33-36).
//
// R-17 (sửa sau review Task 8): NestJS cấu hình `origin` bằng MỘT STRING TĨNH
// (không phải function/mảng), nên gói `cors` bên dưới set
// Access-Control-Allow-Origin/-Credentials + Vary: Origin KHÔNG ĐIỀU KIỆN —
// trên MỌI response, bất kể request có gửi header Origin hay không, và bất
// kể Origin đó có khớp FRONTEND_URL hay không. Đã verify thực nghiệm bằng
// scripts/probe/p8-security-headers-capture.mjs nhắm vào NestJS thật ở
// :8100: GET không Origin / GET Origin sai (http://evil.example.com) / GET
// Origin khớp đều trả về access-control-allow-origin CÙNG MỘT GIÁ TRỊ tĩnh
// (chính là FRONTEND_URL đã cấu hình), không bao giờ echo lại Origin của
// request. Bản trước (điều kiện `if origin == cfg.FrontendURL`) SAI: nó sẽ
// khiến strangler proxy (task sau, mirror GET sang Go rồi diff response với
// NestJS) báo sai lệch giả cho MỌI request bị mirror mà thiếu header Origin
// — poison chính cơ chế kiểm chứng của toàn bộ cuộc di trú.
//
// Preflight (OPTIONS) cũng được capture thật, không đoán — kết quả:
//   - status luôn 204, bất kể Origin có mặt/khớp hay không.
//   - Access-Control-Allow-Methods luôn là "GET,HEAD,PUT,PATCH,POST,DELETE"
//     (giá trị cố định, không phụ thuộc route).
//   - Access-Control-Allow-Headers CHỈ xuất hiện khi request có gửi
//     Access-Control-Request-Headers — echo nguyên văn giá trị đó. Khi
//     request KHÔNG gửi header này, response KHÔNG có
//     Access-Control-Allow-Headers (không phải chuỗi rỗng).
//   - Vary trên preflight là "Origin, Access-Control-Request-Headers" — CÓ
//     THÊM token so với response thường (chỉ "Origin") — vì
//     Access-Control-Allow-Headers được set động dựa trên request.
func CORS(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", cfg.FrontendURL)
			h.Set("Access-Control-Allow-Credentials", "true")

			if r.Method == http.MethodOptions {
				h.Set("Vary", "Origin, Access-Control-Request-Headers")
				h.Set("Access-Control-Allow-Methods", "GET,HEAD,PUT,PATCH,POST,DELETE")
				if acrh := r.Header.Get("Access-Control-Request-Headers"); acrh != "" {
					h.Set("Access-Control-Allow-Headers", acrh)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}

			h.Set("Vary", "Origin")
			next.ServeHTTP(w, r)
		})
	}
}
