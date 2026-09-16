package middleware

import "net/http"

// DrainSourceHTTP là tên nguồn mà middleware Drain đếm vào. PHẢI khớp chuỗi
// mà hook pha 2 trong cmd/api/main.go truyền cho DrainTracker.AwaitDrain —
// hai chuỗi lệch nhau thì bộ đếm vẫn tăng nhưng pha 2 chờ một nguồn KHÁC và
// về 0 ngay, tức là quay lại đúng bug mà middleware này sinh ra để sửa.
const DrainSourceHTTP = "http"

// Drainer là phần giao diện của lifecycle.DrainTracker mà middleware cần.
// Khai ở đây (thay vì import thẳng lifecycle) để package middleware không
// phụ thuộc vào package lifecycle: quan hệ duy nhất giữa hai bên là "đếm
// vào/ra", không cần biết pha shutdown là gì.
type Drainer interface {
	Add(source string)
	Done(source string)
}

// Drain đếm request HTTP đang bay để pha 2 của shutdown thực sự CÓ gì để
// chờ. Đây là bản port của DrainTrackerMiddleware bên NestJS, vốn được áp
// toàn cục bằng `forRoutes('*')` (backend/src/app.module.ts:139) — spec §4.3
// ánh xạ nó sang lifecycle.Drain.
//
// Vì sao phải có: srv.Shutdown ở pha 1 chỉ có 2s ngân sách rồi bị bỏ rơi;
// nếu không ai tăng bộ đếm thì AwaitDrain ở pha 2 thấy 0 việc và trả về
// NGAY, và pha 3 đóng pool/Redis/RabbitMQ NGAY BÊN DƯỚI các handler còn
// đang chạy. Toàn bộ lý lẽ của terminationGracePeriodSeconds=45 (15s preStop
// + 2+20+5 + 3s đệm) giả định 2/20/5 là thật.
//
// defer Done chạy cả khi handler panic (panic unwind vẫn chạy defer), nên
// một panic không bao giờ để lại bộ đếm treo vĩnh viễn ở 1 — nếu có, mọi
// shutdown sau đó sẽ đốt hết 20s ngân sách pha 2 rồi mới đi tiếp.
func Drain(d Drainer) func(http.Handler) http.Handler {
	// Panic lúc DỰNG chain (boot), không phải lúc phục vụ request. Một
	// Drainer nil sẽ nil-deref ở request đầu tiên — tức là lỗi lập trình lộ
	// ra dưới dạng panic ngẫu nhiên trong production. Ở đây nó lộ ra ngay
	// khi tiến trình khởi động, kèm câu nói rõ vấn đề. Đây cũng là hàng rào
	// chống đúng kiểu hỏng mà middleware này sinh ra để sửa: một bộ đếm
	// KHÔNG BAO GIỜ được tăng, trong im lặng.
	if d == nil {
		panic("middleware.Drain: Drainer nil — pha 2 shutdown sẽ không có gì để chờ")
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d.Add(DrainSourceHTTP)
			defer d.Done(DrainSourceHTTP)
			next.ServeHTTP(w, r)
		})
	}
}
