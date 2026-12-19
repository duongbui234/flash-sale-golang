package middleware

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// DecodeSegments port bước decode path của middleware toàn cục NestJS (spec
// SP1 §11.4; KS1b mảng nền Go, bản sửa C1).
//
// AppModule.configure áp CorrelationId/DrainTracker/HttpMetrics với
// forRoutes('*') (app.module.ts:139). Với setGlobalPrefix('api/v1'), Nest
// đăng ký lớp đó thành '/api/v1/{*path}'; path-to-regexp tách giá trị wildcard
// theo "/" và decodeURIComponent TỪNG segment (router@2.2.0 layer.js:219-233).
// Segment nào hỏng thì Express trả 400 "Failed to decode param '<segment thô>'"
// — trước mọi guard (không 401, không ZADD) và kể cả khi không route nào khớp.
//
// Vì vậy middleware này phải đứng ở cấp mux (buildMux), TRƯỚC bước so route:
//   - path THÔ = r.URL.RawPath nếu khác rỗng, không thì r.URL.EscapedPath()
//     (duongTho) — khi RawPath rỗng thì EscapedPath() chính là path gốc;
//   - chỉ xét path bằng prefix hoặc bắt đầu bằng prefix + "/", so tiền tố
//     KHÔNG phân biệt hoa thường như Express (probe: "/API/V1/zzz/%FF" → 400).
//     Ngoài tiền tố thì đi tiếp (Nest: "/zzz/%FF" → 404 của router);
//   - segment hợp lệ khi url.PathUnescape không lỗi VÀ kết quả là UTF-8 hợp lệ
//     (decodeURIComponent ném URIError cho overlong, surrogate, chuỗi cụt);
//   - msg in NGUYÊN segment thô, giữ hoa/thường ('%ff' khác '%FF');
//   - response 400 KHÔNG có X-Correlation-ID: lỗi decode của Nest xảy ra ở
//     chính lớp forRoutes('*') chứa CorrelationIdMiddleware, nên header đó
//     không bao giờ được đặt (golden categories-breadcrumb-pct-ff). Ở Go,
//     CorrelationID (Base) đã chạy trước nên phải gỡ header; id vẫn nằm trong
//     context cho log. Cùng lý do, thân lỗi mang correlationId "unknown"
//     (RequestContext chưa có; đo trên Nest 475ac71 bằng p-offline).
//
// Giới hạn đã biết (spec §11.4): "%zz" bị net/http chặn trước router (ID-002).
func DecodeSegments(prefix string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if seg, hong := segmentHong(duongTho(r), prefix); hong {
				w.Header().Del("X-Correlation-ID")
				httpx.WriteLoi(w, r, httpx.ThanLoi{Status: http.StatusBadRequest, Msg: "Failed to decode param '" + seg + "'", NgoaiNguCanh: true})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// DecodePathParams decode param của route đã khớp theo kiểu Express (spec SP1
// §11.4): decodeParam = decodeURIComponent ĐÚNG MỘT LẦN cho mỗi param
// (router@2.2.0 layer.js:72, 219-233). Là middleware inline (guard.Set gắn nó
// đầu Public()/Protected()), nên chạy SAU khi chi khớp route và TRƯỚC authn,
// RateLimit — đúng thứ tự Nest: khớp route (404) → JwtAuthGuard (401) →
// RateLimit → handler.
//
// Cần RoutePath ở cấp mux: nhờ nó rctx.URLParams luôn ở dạng thô. Với mỗi
// param (theo thứ tự khai trong pattern):
//   - rỗng → 404 "Cannot <METHOD> <originalUrl>" (httpx.WriteRouteNotFound):
//     chi khớp "/categories//breadcrumb" với id="", còn path-to-regexp của
//     Express không cho param rỗng nên không route nào khớp;
//   - url.PathUnescape rồi ghi đè Values[i], để handler dùng chi.URLParam như
//     bình thường. Lỗi hoặc UTF-8 hỏng → 400 như DecodeSegments. Với route
//     dưới /api/v1 thì DecodeSegments đã chặn trước; nhánh này là lưới an
//     toàn, không để byte hỏng tới handler.
//
// Bỏ qua key "*": đó là wildcard mà chi Mount (r.Route("/api/v1")) dùng để
// nối sub-router, bị chi đặt về rỗng trước khi vào sub-router — không phải
// param của route.
func DecodePathParams(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rctx := chi.RouteContext(r.Context()); rctx != nil {
			p := &rctx.URLParams
			for i := range p.Values {
				if i < len(p.Keys) && p.Keys[i] == "*" {
					continue
				}
				raw := p.Values[i]
				if raw == "" {
					httpx.WriteRouteNotFound(w, r)
					return
				}
				v, err := url.PathUnescape(raw)
				if err != nil || !utf8.ValidString(v) {
					httpx.WriteLoi(w, r, httpx.ThanLoi{Status: http.StatusBadRequest, Msg: "Failed to decode param '" + raw + "'", NgoaiNguCanh: true})
					return
				}
				p.Values[i] = v
			}
		}
		next.ServeHTTP(w, r)
	})
}

// duongTho trả path THÔ của request, đúng chuỗi Express so route: RawPath nếu
// net/url giữ nó (path gốc khác escape(Path)), không thì EscapedPath() — lúc
// đó escape(Path) trùng path gốc. KHÔNG dùng thẳng EscapedPath(): nó bỏ
// RawPath có ký tự như "{", "|" và escape lại, nên "{a}%FF" thành
// "%7Ba%7D%FF" (KS1b, bản sửa C7).
func duongTho(r *http.Request) string {
	if r.URL.RawPath != "" {
		return r.URL.RawPath
	}
	return r.URL.EscapedPath()
}

// segmentHong trả segment đầu tiên (thô) dưới prefix không decode được.
func segmentHong(p, prefix string) (string, bool) {
	if len(p) < len(prefix) || !strings.EqualFold(p[:len(prefix)], prefix) {
		return "", false
	}
	rest := p[len(prefix):]
	if rest != "" && rest[0] != '/' {
		return "", false // "/api/v1%FF", "/api/v12/…": không thuộc '/api/v1/{*path}'
	}
	for _, seg := range strings.Split(rest, "/") {
		if v, err := url.PathUnescape(seg); err != nil || !utf8.ValidString(v) {
			return seg, true
		}
	}
	return "", false
}
