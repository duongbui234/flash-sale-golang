package golden

// Golden special `tb-het` (spec SP1 §13.A2 "Golden"; GET /api/v1/search từ lát
// 1d.2): 429 của TokenBucket khi bucket của một IP đã cạn. Nest sống chỉ tới
// nhánh này sau `capacity` request liên tiếp (popular: 30, search: 60), nên
// request của golden KHÔNG dựng lại được bằng một lệnh gọi HTTP đơn:
//   - capture (capture_tb_het của scripts/capture-golden.sh) làm cạn bucket
//     tb:<tên>:<ip> của một X-Forwarded-For riêng bằng GET liên tiếp, rồi gửi
//     request của mục và chỉ ghi response đó;
//   - replay (cmd/api, lamCanBucketTbHet) HSET tb:<tên>:<ip> `tokens 0`,
//     `updated` ở tương lai xa (Lua không nạp thêm token), rồi gửi đúng request
//     đã ghi.
// Subject của bucket là IP: route search công khai, không có user. Nest (trust
// proxy 1) và httpx.ClientIP của Go đều lấy phần tử PHẢI NHẤT của
// X-Forwarded-For, nên một header XFF chứa đúng một IP cho capture và replay
// cùng một bucket, tách khỏi bucket của 127.0.0.1 và của mọi mục khác.

import (
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
)

// SpecialTbHet: giá trị Request.Special của golden 429 TokenBucket. Cùng giá
// trị với TB_HET của scripts/capture-golden.sh (TestHangSearch_KhopCaptureGoldenSh).
const SpecialTbHet = "tb-het"

// mauPathTbHet: path (kèm query) của route có TokenBucket mà golden tb-het được
// khai — suggest, popular (lát 1d.1), GET /api/v1/search (lát 1d.2). So đúng
// chữ như router Go (biến thể viết hoa rơi về Nest, ID-003); nhận một "/" cuối
// và query. Nhóm 1 là tên bucket của suggest, popular: `@TokenBucket({ name })`
// của hai route trùng segment cuối; /search (3 segment, nhóm 1 rỗng) dùng
// bucket "search". Cùng biểu thức với MAU_PATH_TB_HET của
// scripts/capture-golden.sh.
var mauPathTbHet = regexp.MustCompile(`^/api/v1/search(?:/(suggest|popular))?/?(\?.*)?$`)

// TbHet trả bucket mà golden special tb-het làm cạn: tên ("search",
// "suggest", "popular", theo route) và subject (IP duy nhất của header
// X-Forwarded-For). Lỗi khi r không phải special tb-het hoặc sai luật của
// kiemTbHet.
func (r Request) TbHet() (ten, ip string, err error) {
	if r.Special != SpecialTbHet {
		return "", "", fmt.Errorf("golden %q: special %q, không phải %q", r.ID, r.Special, SpecialTbHet)
	}
	if err := kiemTbHet(r); err != nil {
		return "", "", fmt.Errorf("golden %q: %w", r.ID, err)
	}
	ten = mauPathTbHet.FindStringSubmatch(r.Path)[1]
	if ten == "" {
		ten = "search"
	}
	return ten, xffCua(r), nil
}

// xffCua: giá trị header X-Forwarded-For của r (tên so không phân biệt hoa
// thường), "" khi không khai.
func xffCua(r Request) string {
	for k, v := range r.Headers {
		if strings.EqualFold(k, "X-Forwarded-For") {
			return v
		}
	}
	return ""
}

// kiemTbHet: luật của mục special tb-het — mục của requests.yaml lẫn request
// ghi trong golden đã commit. Cùng luật với kiem_tb_het của
// scripts/capture-golden.sh:
//   - method GET hoặc HEAD; path khớp mauPathTbHet;
//   - header X-Forwarded-For khai đúng một lần, giá trị là MỘT địa chỉ IP (không
//     danh sách, không dấu cách): bucket riêng của mục;
//   - không kèm es, probe, redis, fixture, etagFrom (cursorFrom và auth đã bị
//     luật của chúng chặn): 429 xảy ra trước service, không đọc ES, Redis hay
//     bảng nào của route.
func kiemTbHet(r Request) error {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return fmt.Errorf("special %q: method %q, muốn GET hoặc HEAD", SpecialTbHet, r.Method)
	}
	if !mauPathTbHet.MatchString(r.Path) {
		return fmt.Errorf("special %q: path %q không phải route có TokenBucket (search, suggest, popular)", SpecialTbHet, r.Path)
	}
	so := 0
	for k := range r.Headers {
		if strings.EqualFold(k, "X-Forwarded-For") {
			so++
		}
	}
	xff := xffCua(r)
	switch {
	case so == 0:
		return fmt.Errorf("special %q: thiếu header X-Forwarded-For — bucket của mục phải riêng, không dùng bucket của 127.0.0.1", SpecialTbHet)
	case so > 1:
		return fmt.Errorf("special %q: header X-Forwarded-For khai %d lần", SpecialTbHet, so)
	case net.ParseIP(xff) == nil:
		return fmt.Errorf("special %q: X-Forwarded-For %q phải là MỘT địa chỉ IP", SpecialTbHet, xff)
	}
	for _, c := range []struct{ ten, gt string }{
		{"es", r.ES}, {"probe", r.Probe}, {"etagFrom", r.EtagFrom},
	} {
		if c.gt != "" {
			return fmt.Errorf("special %q: không được kèm %s %q", SpecialTbHet, c.ten, c.gt)
		}
	}
	if r.Redis != nil {
		return fmt.Errorf("special %q: không được kèm redis — 429 xảy ra trước service", SpecialTbHet)
	}
	if len(r.Fixture) > 0 {
		return fmt.Errorf("special %q: không được kèm fixture — 429 xảy ra trước service", SpecialTbHet)
	}
	return nil
}
