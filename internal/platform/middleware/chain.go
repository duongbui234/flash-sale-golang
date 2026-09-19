package middleware

import (
	"log/slog"
	"net/http"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mirror"
)

// Base trả về middleware chain toàn cục, THEO ĐÚNG THỨ TỰ ĐÃ CHỐT Ở ADR-001
// (docs/adr/001-thu-tu-middleware-chain.md). Đừng đổi thứ tự ở đây mà không
// cập nhật ADR — frontend xử lý 401 khác 403 (401 kích hoạt /auth/refresh).
//
// QUY ƯỚC THỨ TỰ (bắt buộc, xem Apply()): phần tử [0] của slice trả về là
// middleware NGOÀI CÙNG (chạy pre-code trước tiên, post-code sau cùng);
// phần tử cuối là NGOÀI CÙNG PHÍA HANDLER (chạy pre-code cuối cùng, sát
// handler nhất). Bất kỳ ai lắp chain này (bằng Apply() hay bất kỳ hàm nào
// khác) PHẢI tôn trọng quy ước [0]=ngoài cùng — đảo ngược thứ tự sẽ đảo
// ngược hệ quả 401-trước-403 mà ADR-001 đo được.
//
// ADR-001 chỉ đo và chốt thứ tự 5 guard phụ thuộc I/O (JwtAuth → RateLimit →
// TokenBucket → FeatureFlag → Csrf); 5 middleware I/O-free dưới đây không
// nằm trong phạm vi đo của ADR-001 (chúng không phải APP_GUARD của NestJS)
// nhưng thứ tự của chúng vẫn phải tôn trọng hệ quả của ADR-001: security
// header + CORS phải áp cho MỌI response kể cả response lỗi do guard/handler
// panic (nên đứng ngoài cùng); correlation ID phải có mặt trước khi Recover
// log panic hay AccessLog log request (nên đứng trước cả hai); Recover phải
// bọc ngoài AccessLog + toàn bộ chain phía trong (guard I/O của Task 18 +
// handler) để không có gì phía trong panic mà thoát khỏi envelope lỗi chuẩn.
//
// R-19 — CORS đứng NGOÀI SecurityHeaders (không phải ngược lại): NestJS
// đăng ký `app.enableCors(...)` ở main.ts:33 TRƯỚC `app.use(apiHelmet)` ở
// main.ts:58. Express chạy middleware theo đúng thứ tự đăng ký, nên CORS
// chạy trước helmet. Trên request OPTIONS (preflight), gói `cors` tự trả
// lời và kết thúc response (short-circuit) mà không gọi `next()` — nghĩa
// là helmet KHÔNG BAO GIỜ chạy cho preflight, đã verify thực nghiệm trên
// NestJS thật ở :8100 (xem TestBase_Preflight_KhongCoSecurityHeaders):
// response OPTIONS có đủ 3 header CORS nhưng KHÔNG có bất kỳ header bảo
// mật nào (không CSP, không HSTS, không X-Frame-Options...). Go phải mô
// phỏng đúng thứ tự đăng ký này: CORS ở vị trí [0] (ngoài cùng), để khi nó
// short-circuit trên OPTIONS, SecurityHeaders (nằm phía trong, tại [1])
// không bao giờ được gọi tới — y hệt việc helmet không bao giờ chạy trên
// preflight thật.
//
// Với request KHÔNG PHẢI OPTIONS, việc hoán đổi này không đổi hành vi quan
// sát được: SecurityHeaders và CORS chỉ Set() các header KHÁC KEY nhau rồi
// gọi next — không đọc lại header của nhau — nên tập header cuối cùng là
// hợp của cả hai bất kể ai chạy trước. Thứ tự chỉ có ý nghĩa đúng một chỗ:
// CORS chấm dứt chain sớm trên OPTIONS.
//
// Các middleware phụ thuộc I/O (rate limit, CSRF, JWT) được thêm ở Task 18,
// chèn vào đúng vị trí ADR-001 chỉ định — tức là SAU AccessLog, TRƯỚC handler.
//
// Drain đứng ở vị trí [0] — NGOÀI CÙNG, ngoài cả CORS. Hai lý do:
//  1. "Request đang bay" phải tính TOÀN BỘ thời gian request ở trong tiến
//     trình, kể cả phần CORS short-circuit một preflight — pha 2 shutdown
//     chờ đúng cái đó.
//  2. Nó KHÔNG đọc/ghi header và KHÔNG short-circuit, nên đặt nó ra ngoài
//     CORS không đụng tới hệ quả R-19 (CORS phải ở ngoài SecurityHeaders để
//     helmet không bao giờ chạy trên preflight) — quan hệ thứ tự GIỮA CORS
//     và SecurityHeaders vẫn y nguyên, chỉ dịch cả hai vào trong một nấc.
//     TestBase_Preflight_KhongCoSecurityHeaders vẫn khoá hệ quả đó.
//
// mirror.Middleware (spec SP1 §7.1) đứng NGAY SAU CorrelationID, trước
// Recover/AccessLog: access log của request mirror mang nhãn mirror (AccessLog
// đọc mirror.Is), và header X-Shadow-Mirror bị xoá trước khi bất kỳ tầng nào
// có thể log nó. Log panic của Recover KHÔNG gắn nhãn mirror — nó chỉ có
// correlationId (do log handler thêm), và request panic không có dòng access
// log (AccessLog không chạy phần sau next khi panic). Muốn tách log panic của
// bản mirror thì phải thêm attr mirror trong Recover. Nó không đọc/ghi header response và không short-circuit,
// nên không đụng tới hệ quả R-19 hay thứ tự ADR-001.
// TestBase_MirrorNgaySauCorrelationID khoá vị trí này.
func Base(cfg *config.Config, logger *slog.Logger, drain Drainer) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		Drain(drain),
		CORS(cfg),
		func(next http.Handler) http.Handler { return SecurityHeaders(next) },
		func(next http.Handler) http.Handler { return CorrelationID(next) },
		mirror.Middleware(cfg.ShadowMirrorSecret),
		Recover(logger),
		AccessLog(logger),
	}
}

// Apply bọc h bằng mws theo quy ước: mws[0] là NGOÀI CÙNG.
//
// Nghĩa là kết quả tương đương mws[0](mws[1](...(mws[n-1](h))...)) — mws[0]
// chạy code-trước-khi-gọi-next đầu tiên (nhận request trước tiên) và
// code-sau-khi-next-trả-về sau cùng (thấy response sau cùng); mws[n-1] là
// middleware sát h nhất. Đây LÀ quy ước bắt buộc của Base() — được ép bằng
// code (test TestApply_ThuTu_Mws0LaNgoaiCung) thay vì chỉ ghi trong comment,
// vì đảo ngược thứ tự này đảo ngược đúng hệ quả ADR-001 đo được (401 trước
// 403 khi thiếu cả JWT lẫn CSRF hợp lệ).
func Apply(mws []func(http.Handler) http.Handler, h http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
