package golden

import (
	"fmt"
	"regexp"
)

// Golden `probe: authn-blocklist` (SP2 lát 2a.0, spec SP2 §11.1, §10.2): 401
// của JwtAuthGuard ở hai trạng thái phiên mà Nest sống không cho dựng lại theo
// ý muốn — phiên còn mà có blocklist ("phiên ma" của race hai refresh, KS2 L5,
// PT-C4), và `session:<sid>` là chuỗi rỗng (`if (!session)`, KS2 R20). Response
// chụp từ app Nest tối giản scripts/probe/p-authn-blocklist.mjs (JwtAuthGuard
// THẬT của dist, Redis giả); golden ghi "nguon": "probe:p-authn-blocklist".
//
// Trạng thái phiên nằm ở trường `auth` (chỉ hai giá trị dưới đây, chỉ đi cùng
// probe này): probe dựng nó trong Redis giả lúc chụp, replay
// (cmd/api/golden_fixture_test.go, taoPhienGolden) ghi đúng trạng thái đó vào
// DB Redis riêng của replay, ký token tạm rồi gửi "Bearer <tok>".
const (
	ProbeAuthnBlocklist = "authn-blocklist"

	// AuthGoldenBlocklist: session:<sid> đúng dạng Nest ghi (5 key) VÀ
	// blocklist:sid:<sid> = "1" ⇒ 401 "Token / Phiên đăng nhập đã bị thu hồi".
	AuthGoldenBlocklist = "golden-blocklist"
	// AuthGoldenPhienRong: session:<sid> = "" (không blocklist) ⇒ 401 "Phiên
	// đăng nhập đã bị thu hồi" (chuỗi rỗng là falsy với `if (!session)`).
	AuthGoldenPhienRong = "golden-phien-rong"
)

// mauPathAuthnBlocklist: path của mục probe authn-blocklist — đúng route mà
// controller giả của probe gắn, GET /api/v1/products/{idOrSlug} (route Protected()
// đã cắt sang Go), một segment khác rỗng, không query. Cùng biểu thức với
// MAU_PATH_AUTHN của scripts/capture-golden.sh.
var mauPathAuthnBlocklist = regexp.MustCompile(`^/api/v1/products/[^/?#]+$`)

// PhienProbeAuthn: auth là một trạng thái phiên của probe authn-blocklist (không
// phải phiên thật login lúc chụp như AuthGolden, AuthGoldenThua).
func PhienProbeAuthn(auth string) bool {
	return auth == AuthGoldenBlocklist || auth == AuthGoldenPhienRong
}

// kiemProbeAuthn: luật của mục probe authn-blocklist — cùng luật với
// kiem_probe_authn của scripts/capture-golden.sh:
//   - auth là AuthGoldenBlocklist hoặc AuthGoldenPhienRong;
//   - GET đúng route chi tiết sản phẩm (mauPathAuthnBlocklist);
//   - không special, etagFrom, cursorFrom, es, redis, fixture, headers, body: app
//     tối giản chỉ dựng lại MỘT request GET với một header Authorization.
func kiemProbeAuthn(r Request) error {
	if !PhienProbeAuthn(r.Auth) {
		return fmt.Errorf("probe %q: cần auth %q hoặc %q (trạng thái phiên probe dựng), có %q",
			ProbeAuthnBlocklist, AuthGoldenBlocklist, AuthGoldenPhienRong, r.Auth)
	}
	if r.Method != "GET" || !mauPathAuthnBlocklist.MatchString(r.Path) {
		return fmt.Errorf("probe %q chỉ chụp được GET /api/v1/products/{idOrSlug} (có %s %q)", ProbeAuthnBlocklist, r.Method, r.Path)
	}
	for _, c := range []struct {
		ten string
		co  bool
	}{
		{"special", r.Special != ""}, {"etagFrom", r.EtagFrom != ""}, {"cursorFrom", r.CursorFrom != ""},
		{"es", r.ES != ""}, {"redis", r.Redis != nil}, {"fixture", len(r.Fixture) > 0},
		{"headers", len(r.Headers) > 0}, {"body", r.Body != ""},
	} {
		if c.co {
			return fmt.Errorf("probe %q: không được kèm %s", ProbeAuthnBlocklist, c.ten)
		}
	}
	return nil
}
