package replaydiff

// Bộ chạy parallel replay (spec SP3 §4.3; plan sp3a Task 10): mỗi cặp chạy
// một biến thể lên N (app Nest offline) rồi G (router Go), mỗi bên trên
// database riêng vừa Xoa, so status, header không volatile, thân, dump bảng
// (NOW() server thay NowServer), tập bảng đổi số dòng và Redis DB 15.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/golden"
	"github.com/ddevtk/flash-sale-golang/test/shadow/authdiff"
	"github.com/ddevtk/flash-sale-golang/test/testauth"
)

// Hằng chung với scripts/probe/p-offline.mjs: secret CI, user seed, cặp CSRF.
const (
	SecretCI = "ci-secret"
	csrf     = "9a8b7c6d5e4f30211203f4e5d6c7b8a99a8b7c6d5e4f30211203f4e5d6c7b8a9"
	csrfLech = "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"
)

// UID: user seed (test/testdb/seed/auth-seed.sql) của ba role — cùng UID của p-offline.mjs.
var UID = map[string]string{
	"ADMIN":  "5b2c0000-0000-7000-8000-000000000a01",
	"SELLER": "5b2c0000-0000-7000-8000-000000000a02",
	"USER":   "5b2c0000-0000-7000-8000-000000049941",
}

// SID: sid phiên của role (session:off-<role>, đặt sau mỗi Xoa).
func SID(role string) string { return "off-" + strings.ToLower(role) }

// PhanHoi là response của một bước.
type PhanHoi struct {
	Status int
	Header http.Header
	Than   []byte
}

// Ben là một bên của cặp.
type Ben interface {
	// Xoa: FLUSHDB Redis DB 15 (kiểm db=15), nạp lại seed module, đặt lại
	// chuỗi id tất định, đặt phiên của ba role.
	Xoa(ctx context.Context) error
	// DatDongHo đặt đồng hồ (ms Unix) cho request kế.
	DatDongHo(ms int64) error
	Gui(ctx context.Context, m golden.MucOffline) (PhanHoi, error)
	ChoAudit(context.Context) error
}

// DungYeuCau dựng request của mục trên gốc URL goc ("" ⇒ path trơn, cho
// httptest): token access ký secret CI ở đồng hồ của mục, cặp CSRF như
// p-offline.mjs, XFF cố định.
func DungYeuCau(goc string, m golden.MucOffline) (*http.Request, error) {
	var than io.Reader = http.NoBody
	if m.Body != nil {
		than = strings.NewReader(*m.Body)
	}
	req, err := http.NewRequest(m.Method, goc+m.Path, than)
	if err != nil {
		return nil, err
	}
	if m.ContentType != nil {
		req.Header.Set("Content-Type", *m.ContentType)
	}
	req.Header.Set("X-Forwarded-For", "10.140.0.1")
	if m.Auth != nil {
		role := *m.Auth
		sub, sid := UID[role], SID(role)
		if m.Sub != nil {
			sub = *m.Sub
		}
		if m.Sid != nil {
			sid = *m.Sid
		}
		tok, err := testauth.MintAccess(SecretCI, sub, role, sid, time.UnixMilli(m.MsDongHo), 900*time.Second)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if m.Csrf == "co" || m.Csrf == "lech" {
			req.Header.Set("Cookie", "XSRF-TOKEN="+csrf)
			h := csrf
			if m.Csrf == "lech" {
				h = csrfLech
			}
			req.Header.Set("X-XSRF-TOKEN", h)
		}
	}
	if m.Authorization != nil {
		req.Header.Set("Authorization", *m.Authorization)
	}
	// Audit ghi correlation_id và user_agent: hằng để dump hai bên so được.
	switch m.Module {
	case "category":
		req.Header.Set("X-Correlation-ID", "ks3a-offline")
		req.Header.Set("User-Agent", "ks3a-probe")
	case "feature-flags":
		req.Header.Set("X-Correlation-ID", "ks3b-offline")
		req.Header.Set("User-Agent", "ks3b-probe")
	case "shop":
		req.Header.Set("X-Correlation-ID", "ks3c-offline")
		req.Header.Set("User-Agent", "ks3c-probe")
	case "flash-mua":
		req.Header.Set("X-Correlation-ID", "ks5l4-offline")
		req.Header.Set("User-Agent", "ks5l4-probe")
	case "thong-bao":
		req.Header.Set("X-Correlation-ID", "ks6l2-offline")
		req.Header.Set("User-Agent", "ks6l2-probe")
	case "product-image":
		// Nest 475ac71: thân lỗi mang correlationId; proxy shadow gửi cùng id
		// cho hai bên, nên replay cũng gửi một id hằng.
		req.Header.Set("X-Correlation-ID", "ks3d1-offline")
		req.Header.Set("User-Agent", "ks3d1-probe")
	case "upload":
		req.Header.Set("X-Correlation-ID", "ks3d2-offline")
		req.Header.Set("User-Agent", "ks3d2-probe")
	case "product":
		req.Header.Set("X-Correlation-ID", "ks3e-offline")
		req.Header.Set("User-Agent", "ks3e-probe")
	case "voucher":
		req.Header.Set("X-Correlation-ID", "ks3f-offline")
		req.Header.Set("User-Agent", "ks3f-probe")
	case "review":
		req.Header.Set("X-Correlation-ID", "ks3g-offline")
		req.Header.Set("User-Agent", "ks3g-probe")
	case "cart":
		req.Header.Set("X-Correlation-ID", "ks4b1-offline")
		req.Header.Set("User-Agent", "ks4b1-probe")
	case "trading":
		req.Header.Set("X-Correlation-ID", "ks4b2-offline")
		req.Header.Set("User-Agent", "ks4b2-probe")
	case "tien":
		req.Header.Set("X-Correlation-ID", "ks4b3-offline")
		req.Header.Set("User-Agent", "ks4b3-probe")
	case "don":
		req.Header.Set("X-Correlation-ID", "ks4b4-offline")
		req.Header.Set("User-Agent", "ks4b4-probe")
	case "hoan":
		req.Header.Set("X-Correlation-ID", "ks4b5-offline")
		req.Header.Set("User-Agent", "ks4b5-probe")
	case "flash-quantri":
		req.Header.Set("X-Correlation-ID", "ks5l3-offline")
		req.Header.Set("User-Agent", "ks5l3-probe")
	case "flash-doc":
		req.Header.Set("X-Correlation-ID", "ks5l1-offline")
		req.Header.Set("User-Agent", "ks5l1-probe")
	case "pv-quantri", "search-quantri":
		req.Header.Set("X-Correlation-ID", "ks6l1-offline")
		req.Header.Set("User-Agent", "ks6l1-probe")
	}
	if m.IdemKey != nil {
		req.Header["Idempotency-Key"] = []string{*m.IdemKey}
	}
	return req, nil
}

// GuiHTTP gửi mục tới server goc.
func GuiHTTP(ctx context.Context, c *http.Client, goc string, m golden.MucOffline) (PhanHoi, error) {
	req, err := DungYeuCau(goc, m)
	if err != nil {
		return PhanHoi{}, err
	}
	res, err := c.Do(req.WithContext(ctx))
	if err != nil {
		return PhanHoi{}, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return PhanHoi{Status: res.StatusCode, Header: res.Header, Than: b}, err
}

// ── Kịch bản ────────────────────────────────────────────────────────────────

// BienThe là một chuỗi bước; Route là route của bước cuối.
type BienThe struct {
	Ten, Route string
	Buoc       []golden.MucOffline
	// KhacDaDuyet: mã ID- mà biến thể này BẮT BUỘC lệch Nest đúng như đã duyệt
	// (khacID044); không lệch hay lệch thêm đều là diff.
	KhacDaDuyet string
}

var reSegID = regexp.MustCompile(`^/api/v1/categories/[^/]+`)

// Lát 3c: id trong path shop admin và đơn đăng ký seller.
var (
	reShopAdminID = regexp.MustCompile(`^/api/v1/shops/admin/[^/]+/(ban|unban)$`)
	reDonID       = regexp.MustCompile(`^/api/v1/seller-application/[^/]+/(approve|reject)$`)
	// Lát 3d.1: ảnh sản phẩm.
	reAnhSP = regexp.MustCompile(`^/api/v1/products/[^/]+/images(/[^/]+(/main)?)?$`)
	// Lát 3d.2: DELETE /upload/:id.
	reUploadID = regexp.MustCompile(`^/api/v1/upload/[^/]+$`)
	// Lát 3e: ghi sản phẩm (/products/:id, /restore, /skus[/:skuId], /attributes).
	reSPGhi = regexp.MustCompile(`^/api/v1/products/[^/]+(/restore|/attributes|/skus(/[^/]+)?)?$`)
	// Lát 3f: voucher.
	reVoucherCode = regexp.MustCompile(`^/api/v1/vouchers/[^/]+$`)
	reShopVoucher = regexp.MustCompile(`^/api/v1/shops/[^/]+/vouchers$`)
	reVoucherID   = regexp.MustCompile(`^/api/v1/(dashboard|admin)/vouchers/[^/]+(/stats|/audit)?$`)
	// Lát 3g: review (/reviews/me là route tĩnh của GET).
	reReviewID      = regexp.MustCompile(`^/api/v1/reviews/([^/]+)(/reports|/votes)?$`)
	reReviewSeller  = regexp.MustCompile(`^/api/v1/seller/reviews/[^/]+/reply$`)
	reReviewKiemDuy = regexp.MustCompile(`^/api/v1/admin/reviews/[^/]+/status$`)
	// SP5 lát 1: hai route đọc chiến dịch và tìm SKU, kể cả gạch cuối.
	reFlashDoc = regexp.MustCompile(`^/api/v1/(products/skus/search|flash-sale/campaigns)(?:/([^/]+))?/?$`)
	// SP5 lát 3: sáu route quản trị.
	reFlashQuanTri = regexp.MustCompile(`^/api/v1/flash-sale/campaigns(?:/([^/]+)(?:/(schedule|cancel)|/items/([^/]+)|/(items))?)?/?$`)
	// SP5 lát 4: ba route người mua.
	reFlashMua = regexp.MustCompile(`^/api/v1/flash-sale/campaigns/[^/]+/(queue/join|queue/position|purchase)/?$`)
	// SP6 lát 1: dựng lại một product view, và route quản trị kèm gạch cuối.
	reDungLaiView = regexp.MustCompile(`^/api/v1/admin/product-view/[^/]+/rebuild/?$`)
	reQuanTri6l1  = regexp.MustCompile(`^(/api/v1/admin/(?:product-view/_rebuild-all|search/reindex|search/dlq/(?:replay|size)))/$`)
	// SP6 lát 2: sáu route thông báo; read-all, unread-count là route tĩnh.
	reThongBao = regexp.MustCompile(`^/api/v1/(me/notification-preferences|notifications(?:/unread-count|/read-all|/([^/]+)/read)?)/?$`)
	// SP4b lát 1: dòng giỏ hàng.
	reDongGio = regexp.MustCompile(`^/api/v1/cart/items/[^/]+(/select)?$`)
	// SP4b lát 2–5: đơn, thanh toán, hoàn tiền, đặt hàng.
	reTrading   = regexp.MustCompile(`^/api/v1/(orders|payments|refund-requests|admin/payments|admin/refund-requests|webhooks/(?:vnpay|momo|mock)|checkout)(/|$)`)
	reTradingID = regexp.MustCompile(`^/api/v1/(orders|payments|refund-requests|admin/payments|admin/refund-requests)/([^/]+)(/timeline|/transactions|/cancel|/confirm|/ship|/confirm-delivered|/refund|/refund-request|/approve|/reject|/refund-transactions/[^/]+/resolve)?$`)
)

// RouteCua: "METHOD path mẫu" — segment id thay {id}.
func RouteCua(method, path string) string {
	path, _, _ = strings.Cut(path, "?")
	if path == "/api/v1/cart/" { // gạch cuối là cùng route
		path = "/api/v1/cart"
	}
	if reDungLaiView.MatchString(path) { // SP6 lát 1
		return method + " /api/v1/admin/product-view/{id}/rebuild"
	}
	if m := reQuanTri6l1.FindStringSubmatch(path); m != nil {
		return method + " " + m[1]
	}
	if m := reThongBao.FindStringSubmatch(path); m != nil { // SP6 lát 2
		if m[2] != "" {
			return method + " /api/v1/notifications/{id}/read"
		}
		return method + " /api/v1/" + m[1]
	}
	if m := reFlashMua.FindStringSubmatch(path); m != nil { // SP5 lát 4
		return method + " /api/v1/flash-sale/campaigns/{id}/" + m[1]
	}
	if m := reFlashQuanTri.FindStringSubmatch(path); m != nil && method != http.MethodGet { // SP5 lát 3
		goc := method + " /api/v1/flash-sale/campaigns"
		switch {
		case m[2] != "":
			return goc + "/{id}/" + m[2]
		case m[3] != "":
			return goc + "/{id}/items/{itemId}"
		case m[4] != "":
			return goc + "/{id}/items"
		case m[1] != "":
			return goc + "/{id}"
		}
		return goc
	}
	if m := reFlashDoc.FindStringSubmatch(path); m != nil && method == http.MethodGet { // SP5 lát 1
		if m[2] != "" {
			return "GET /api/v1/flash-sale/campaigns/{idOrSlug}"
		}
		return "GET /api/v1/" + m[1]
	}
	if reTrading.MatchString(path) {
		path = strings.TrimSuffix(path, "/")
		m := reTradingID.FindStringSubmatch(path)
		if m == nil || m[1] == "payments" && m[2] == "providers" || m[1] == "refund-requests" && m[2] == "me" {
			return method + " " + path
		}
		if strings.HasPrefix(m[3], "/refund-transactions/") {
			m[3] = "/refund-transactions/{txnId}/resolve"
		}
		return method + " /api/v1/" + m[1] + "/{id}" + m[3]
	}
	if strings.HasPrefix(path, "/api/v1/admin/feature-flags/") {
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/admin/feature-flags/"), "/")
		if name != "" {
			return method + " /api/v1/admin/feature-flags/{name}"
		}
		path = "/api/v1/admin/feature-flags"
	}
	if m := reShopAdminID.FindStringSubmatch(path); m != nil {
		return method + " /api/v1/shops/admin/{id}/" + m[1]
	}
	if m := reAnhSP.FindStringSubmatch(path); m != nil {
		switch {
		case m[2] != "":
			return method + " /api/v1/products/{productId}/images/{imageId}/main"
		case m[1] != "":
			return method + " /api/v1/products/{productId}/images/{imageId}"
		}
		return method + " /api/v1/products/{productId}/images"
	}
	if m := reSPGhi.FindStringSubmatch(path); m != nil && method != http.MethodGet {
		switch {
		case m[2] != "":
			return method + " /api/v1/products/{id}/skus/{skuId}"
		case m[1] != "":
			return method + " /api/v1/products/{id}" + m[1]
		}
		return method + " /api/v1/products/{id}"
	}
	if method == http.MethodGet && reVoucherCode.MatchString(path) && path != "/api/v1/vouchers/my" {
		return method + " /api/v1/vouchers/{code}"
	}
	if reShopVoucher.MatchString(path) {
		return method + " /api/v1/shops/{id}/vouchers"
	}
	if m := reVoucherID.FindStringSubmatch(path); m != nil {
		return method + " /api/v1/" + m[1] + "/vouchers/{id}" + m[2]
	}
	if m := reReviewID.FindStringSubmatch(path); m != nil && !(method == http.MethodGet && m[1] == "me" && m[2] == "") {
		return method + " /api/v1/reviews/{id}" + m[2]
	}
	if reReviewSeller.MatchString(path) {
		return method + " /api/v1/seller/reviews/{id}/reply"
	}
	if reReviewKiemDuy.MatchString(path) {
		return method + " /api/v1/admin/reviews/{id}/status"
	}
	if m := reDongGio.FindStringSubmatch(path); m != nil {
		return method + " /api/v1/cart/items/{id}" + m[1]
	}
	if method == http.MethodDelete && reUploadID.MatchString(path) {
		return method + " /api/v1/upload/{id}"
	}
	if m := reDonID.FindStringSubmatch(path); m != nil {
		return method + " /api/v1/seller-application/{id}/" + m[1]
	}
	if p := reSegID.ReplaceAllString(path, "/api/v1/categories/{id}"); p != path {
		return method + " " + p
	}
	return method + " " + path
}

var reIDBuoc = regexp.MustCompile(`\{id:(\d+)\}`)

// ThayIDBuoc thay "{id:N}" trong path bằng data.id (chuỗi) của response bước
// N của chính bên đang chạy (lát 3e: id sinh ở tầng app — uuidv7 với trạng
// thái đơn điệu cả tiến trình — không biết trước được). Bước N không có
// data.id ⇒ "khong-co-id" (hai bên cùng nhận 404/400 nếu cùng lệch).
func ThayIDBuoc(path string, phs []PhanHoi) string {
	return reIDBuoc.ReplaceAllStringFunc(thayConTro(thayDongGio(path, phs), phs), func(s string) string {
		var n int
		fmt.Sscan(reIDBuoc.FindStringSubmatch(s)[1], &n)
		if n < len(phs) {
			var v struct {
				Data struct {
					ID any `json:"id"`
				} `json:"data"`
			}
			if json.Unmarshal(phs[n].Than, &v) == nil {
				if id, ok := v.Data.ID.(string); ok {
					return id
				}
			}
		}
		return "khong-co-id"
	})
}

var reConTroBuoc = regexp.MustCompile(`\{nextCursor:(\d+)\}`)

// thayConTro thay "{nextCursor:N}" bằng data.nextCursor (thoát cho query) của
// response bước N (SP4b lát 2: lật trang bằng con trỏ của chính bên đang
// chạy). Bước N không có con trỏ ⇒ "het-trang".
func thayConTro(path string, phs []PhanHoi) string {
	return reConTroBuoc.ReplaceAllStringFunc(path, func(s string) string {
		var n int
		fmt.Sscan(reConTroBuoc.FindStringSubmatch(s)[1], &n)
		if n < len(phs) {
			var v struct {
				Data struct {
					NextCursor string `json:"nextCursor"`
				} `json:"data"`
			}
			if json.Unmarshal(phs[n].Than, &v) == nil && v.Data.NextCursor != "" {
				return url.QueryEscape(v.Data.NextCursor)
			}
		}
		return "het-trang"
	})
}

var reDongBuoc = regexp.MustCompile(`\{dong:(\d+):([0-9a-f]+)\}`)

// thayDongGio thay "{dong:N:đuôi}" bằng id của dòng giỏ đầu tiên trong
// response bước N có skuId kết thúc bằng đuôi (SP4b lát 1: response giỏ hàng
// không có data.id). Không thấy ⇒ "khong-co-id".
func thayDongGio(path string, phs []PhanHoi) string {
	return reDongBuoc.ReplaceAllStringFunc(path, func(s string) string {
		m := reDongBuoc.FindStringSubmatch(s)
		var n int
		fmt.Sscan(m[1], &n)
		if n >= len(phs) {
			return "khong-co-id"
		}
		var v struct {
			Data struct {
				Shops []struct {
					Items []struct {
						ID    string `json:"id"`
						SkuID string `json:"skuId"`
					} `json:"items"`
				} `json:"shops"`
			} `json:"data"`
		}
		if json.Unmarshal(phs[n].Than, &v) == nil {
			for _, shop := range v.Data.Shops {
				for _, d := range shop.Items {
					if strings.HasSuffix(d.SkuID, m[2]) {
						return d.ID
					}
				}
			}
		}
		return "khong-co-id"
	})
}

// DocMuc đọc <m>.muc.jsonl: mỗi dòng {"id","muc"} là một biến thể một bước.
func DocMuc(file string) ([]BienThe, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var ra []BienThe
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var d struct {
			ID  string            `json:"id"`
			Muc golden.MucOffline `json:"muc"`
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			return nil, err
		}
		ra = append(ra, BienThe{Ten: d.ID, Route: RouteCua(d.Muc.Method, d.Muc.Path), Buoc: []golden.MucOffline{d.Muc}})
	}
	return ra, sc.Err()
}

// RouteGhi3a là bốn route ghi của lát 3a; SoBienTheMuc3a là số dòng của
// test/golden/offline/category.muc.jsonl (65 ca KS3).
var RouteGhi3a = []string{
	"POST /api/v1/categories",
	"PATCH /api/v1/categories/{id}",
	"PATCH /api/v1/categories/{id}/move",
	"DELETE /api/v1/categories/{id}",
}

const SoBienTheMuc3a = 65

// KichBan3a: 65 biến thể của category.muc.jsonl cộng ba chuỗi nhiều bước
// (spec SP3 §7.2).
func KichBan3a(fileMuc string) ([]BienThe, error) {
	ds, err := DocMuc(fileMuc)
	if err != nil {
		return nil, err
	}
	// Cổng không được xanh khi file mục bị cắt hay thiếu route (review cuối lát
	// 3a): đúng 65 biến thể một bước (KS3 M1 §1.4) phủ đủ bốn route ghi.
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteGhi3a {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", fileMuc, r)
		}
	}
	if len(ds) != SoBienTheMuc3a || len(routes) != len(RouteGhi3a) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			fileMuc, len(ds), len(routes), SoBienTheMuc3a, len(RouteGhi3a))
	}
	const ms = 1794625445678
	admin, co, ct := "ADMIN", "co", "application/json"
	buoc := func(method, path, body string) golden.MucOffline {
		m := golden.MucOffline{Module: "category", Method: method, Path: "/api/v1/categories" + path, Auth: &admin, Csrf: co, MsDongHo: ms}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	const (
		idMoi = "01a00000-0000-7000-8000-000000000001"
		a     = "01900000-0000-7000-8000-00000000000a"
		a1    = "01900000-0000-7000-8000-0000000000a1"
		a1a   = "01900000-0000-7000-8000-000000000a1a"
		a2    = "01900000-0000-7000-8000-0000000000a2"
		b     = "01900000-0000-7000-8000-00000000000b"
	)
	chuoi := []BienThe{
		{Ten: "chuoi-create-move-delete", Buoc: []golden.MucOffline{
			buoc("POST", "", `{"name":"Chuỗi","slug":"chuoi","parentId":"`+a1+`"}`),
			buoc("PATCH", "/"+idMoi+"/move", `{"newParentId":"`+b+`"}`),
			buoc("DELETE", "/"+idMoi, ""),
		}},
		{Ten: "chuoi-move-hai-tang", Buoc: []golden.MucOffline{
			buoc("PATCH", "/"+a1+"/move", `{"newParentId":"`+b+`"}`),
			buoc("PATCH", "/"+a+"/move", `{"newParentId":"`+a1a+`"}`),
			buoc("PATCH", "/"+a+"/move", `{"newParentId":"`+b+`"}`),
		}},
		{Ten: "chuoi-doi-slug-roi-tao-slug-cu", Buoc: []golden.MucOffline{
			buoc("PATCH", "/"+a2, `{"slug":"a2-moi"}`),
			buoc("POST", "", `{"name":"x","slug":"a2"}`),
		}},
	}
	for i := range chuoi {
		cuoi := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(cuoi.Method, cuoi.Path)
	}
	return append(ds, chuoi...), nil
}

// LechCoChuY: biến thể Go lệch Nest có chủ đích — chỉ so status, dump, bảng
// đổi và Redis (không thân, không header).
var LechCoChuY = map[string]string{"category-off-c-than-urlenc": "ID-023"}

// ── Trạng thái ──────────────────────────────────────────────────────────────

// NoiTrangThai: nơi đọc trạng thái của hai bên. Rỗng (PoolN nil) ⇒ chỉ so
// response (test bộ so).
type NoiTrangThai struct {
	PoolN, PoolG *pgxpool.Pool
	Redis        *goredis.Client // DB 15 dùng chung, không gắn vết
	Bang         []Bang
	KenhN, KenhG string
}

type trangThai struct {
	pub   []string
	dump  Dump
	doi   []string
	redis []KhoaRedisChuan
	lau   time.Duration // từ lúc đặt lại trạng thái tới lúc chụp xong
}

// KhoaRedisChuan là authdiff.KhoaRedis sau ChuanRedis.
type KhoaRedisChuan struct {
	Key    string
	Kieu   string
	GiaTri any
	TTLMs  int64
}

// ChuanRedis: member zset rate_limit:* "<ms>-<ngẫu nhiên>" ⇒ "<ms>-*" (như
// vetAuth của SP2). TTL giữ nguyên; SoRedis so có dung sai.
func ChuanRedis(ds []KhoaRedisChuan) []KhoaRedisChuan {
	ra := slices.Clone(ds)
	for i, k := range ra {
		// SMEMBERS không có thứ tự (Redis 7.0 trả theo bảng băm của từng
		// instance): sắp chuỗi thành viên trước khi so.
		if k.Kieu == "set" {
			if mang, ok := k.GiaTri.([]any); ok {
				moi := slices.Clone(mang)
				slices.SortFunc(moi, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
				ra[i].GiaTri = moi
			}
			continue
		}
		if k.Kieu != "zset" || !strings.HasPrefix(k.Key, "rate_limit:") {
			continue
		}
		mang, _ := k.GiaTri.([]any)
		moi := make([]any, len(mang))
		for j, p := range mang {
			cap, _ := p.([]any)
			if len(cap) == 2 {
				if s, ok := cap[0].(string); ok {
					if i := strings.IndexByte(s, '-'); i >= 0 {
						s = s[:i+1] + "*"
					}
					moi[j] = []any{s, cap[1]}
					continue
				}
			}
			moi[j] = p
		}
		ra[i].GiaTri = moi
	}
	return ra
}

// SoRedis: cùng tập key, kiểu, giá trị; TTL trong ±3 s (đồng hồ thật trôi giữa
// N và G). TTL đọc được là TTL lúc đặt trừ thời gian đã trôi, nên máy tải nặng thì
// dung sai là lau: lượt chạy lâu hơn trong hai lượt.
func SoRedis(n, g []KhoaRedisChuan, lau time.Duration) string {
	dungSai := float64(max(3*time.Second, lau).Milliseconds())
	if len(n) != len(g) {
		return fmt.Sprintf("Redis: %d key ở N, %d ở G", len(n), len(g))
	}
	for i := range n {
		a, b := n[i], g[i]
		if a.Key != b.Key || a.Kieu != b.Kieu || !reflect.DeepEqual(a.GiaTri, b.GiaTri) {
			return fmt.Sprintf("Redis key %s: N %v, G %v", a.Key, a, b)
		}
		if (a.TTLMs < 0) != (b.TTLMs < 0) || math.Abs(float64(a.TTLMs-b.TTLMs)) > dungSai {
			return fmt.Sprintf("Redis key %s: TTL N %d, G %d", a.Key, a.TTLMs, b.TTLMs)
		}
	}
	return ""
}

func dumpRedis(ctx context.Context, rdb *goredis.Client) ([]KhoaRedisChuan, error) {
	ds, err := authdiff.DumpRedis(ctx, rdb)
	if err != nil {
		return nil, err
	}
	// Qua JSON để GiaTri thành []any như KhoaRedis đọc từ JSON.
	b, err := json.Marshal(ds)
	if err != nil {
		return nil, err
	}
	var ra []KhoaRedisChuan
	var tho []authdiff.KhoaRedis
	if err := json.Unmarshal(b, &tho); err != nil {
		return nil, err
	}
	for _, k := range tho {
		ra = append(ra, KhoaRedisChuan{Key: k.Key, Kieu: k.Kieu, GiaTri: k.GiaTri, TTLMs: k.TTLMs})
	}
	return ChuanRedis(ra), nil
}

// ── Chạy ────────────────────────────────────────────────────────────────────

// KetQuaCap là một cặp.
type KetQuaCap struct {
	Route, BienThe string
	Khop           bool
	Diff           string
	Ma             string // status và code của Nest ở bước cuối
}

// maTraLoi là "<status> <code>" của ph.
func maTraLoi(ph PhanHoi) string {
	var t struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(ph.Than, &t) // thân không phải JSON: chỉ có status
	return strings.TrimSpace(fmt.Sprintf("%d %s", ph.Status, t.Code))
}

// BangKetQua là mọi cặp của một lượt.
type BangKetQua struct{ Cap []KetQuaCap }

// soCapCho: số cặp mỗi biến thể để route đủ toiThieuRoute và biến thể đủ toiThieuBienThe.
func soCapCho(ds []BienThe, toiThieuRoute, toiThieuBienThe int) map[string]int {
	dem := map[string]int{}
	for _, b := range ds {
		dem[b.Route]++
	}
	ra := map[string]int{}
	for r, n := range dem {
		ra[r] = max(toiThieuBienThe, (toiThieuRoute+n-1)/n)
	}
	return ra
}

// Chay chạy mọi biến thể với số cặp đủ ngưỡng. Lỗi hạ tầng (gửi, Xoa, dump)
// trả ngay; lệch hành vi ghi vào cặp.
func Chay(ctx context.Context, n, g Ben, st NoiTrangThai, ds []BienThe, toiThieuRoute, toiThieuBienThe int) (BangKetQua, error) {
	var b BangKetQua
	soCap := soCapCho(ds, toiThieuRoute, toiThieuBienThe)
	for _, bt := range ds {
		for range soCap[bt.Route] {
			phN, ttN, err := chayBen(ctx, n, st.PoolN, st, bt, st.KenhN)
			if err != nil {
				return b, fmt.Errorf("%s ở N: %w", bt.Ten, err)
			}
			phG, ttG, err := chayBen(ctx, g, st.PoolG, st, bt, st.KenhG)
			if err != nil {
				return b, fmt.Errorf("%s ở G: %w", bt.Ten, err)
			}
			d := soCap1(bt, phN, phG, ttN, ttG)
			b.Cap = append(b.Cap, KetQuaCap{Route: bt.Route, BienThe: bt.Ten, Khop: d == "", Diff: d, Ma: maTraLoi(phN[len(phN)-1])})
		}
	}
	return b, nil
}

func chayBen(ctx context.Context, ben Ben, pool *pgxpool.Pool, st NoiTrangThai, bt BienThe, kenh string) ([]PhanHoi, trangThai, error) {
	var tt trangThai
	dau := time.Now()
	if err := ben.Xoa(ctx); err != nil {
		return nil, tt, err
	}
	var sub *goredis.PubSub
	barrier := kenh + ":barrier"
	if kenh != "" {
		if !strings.HasPrefix(kenh, "ks3b-") {
			return nil, tt, fmt.Errorf("kênh thử không an toàn: %s", kenh)
		}
		sub = st.Redis.Subscribe(ctx, kenh, barrier)
		defer sub.Close()
		for range 2 {
			if _, err := sub.Receive(ctx); err != nil {
				return nil, tt, err
			}
		}
	}
	moc, err := chupTruoc(ctx, pool, st)
	if err != nil {
		return nil, tt, err
	}
	var phs []PhanHoi
	for _, m := range bt.Buoc {
		if err := ben.DatDongHo(m.MsDongHo); err != nil {
			return nil, tt, err
		}
		m.Path = ThayIDBuoc(m.Path, phs)
		ph, err := ben.Gui(ctx, m)
		if err != nil {
			return nil, tt, err
		}
		phs = append(phs, ph)
		// Việc nền (audit, saga, IPN mock) xong rồi mới sang bước sau: chúng ghi
		// bảng và lấy id từ cùng dãy với bước sau.
		if err := ben.ChoAudit(ctx); err != nil {
			return nil, tt, err
		}
	}
	if sub != nil {
		if err := st.Redis.Publish(ctx, barrier, "done").Err(); err != nil {
			return nil, tt, err
		}
		for {
			msg, err := sub.ReceiveMessage(ctx)
			if err != nil {
				return nil, tt, err
			}
			if msg.Channel == barrier {
				break
			}
			tt.pub = append(tt.pub, msg.Payload)
		}
	}
	if err := moc.chupSau(ctx, pool, st, time.UnixMilli(bt.Buoc[len(bt.Buoc)-1].MsDongHo), nil, &tt); err != nil {
		return nil, tt, err
	}
	tt.lau = time.Since(dau)
	return phs, tt, nil
}

// mocChup là trạng thái chụp trước khi chạy một biến thể trên một bên.
type mocChup struct {
	truoc    Dump
	demTruoc map[string]int64
	cotTG    map[string][]string
	t0       time.Time
}

// chupTruoc dump bảng, đếm dòng mọi bảng, lấy cột thời gian (pool nil ⇒ bỏ)
// rồi ghi giờ thật bắt đầu.
func chupTruoc(ctx context.Context, pool *pgxpool.Pool, st NoiTrangThai) (mocChup, error) {
	var m mocChup
	var err error
	if pool != nil {
		if m.truoc, err = DumpBang(ctx, pool, st.Bang); err != nil {
			return m, err
		}
		if m.demTruoc, err = DemMoiBang(ctx, pool); err != nil {
			return m, err
		}
		if m.cotTG, err = CotThoiGian(ctx, pool, st.Bang); err != nil {
			return m, err
		}
	}
	m.t0 = time.Now()
	return m, nil
}

// chupSau (pool nil ⇒ không làm gì): dump bảng, chuan (nếu có) chạy trên
// dump thô, rồi ThayNowServer theo đồng hồ ảo ao và cửa sổ giờ thật; bảng
// đổi số dòng; Redis DB 15.
func (m mocChup) chupSau(ctx context.Context, pool *pgxpool.Pool, st NoiTrangThai, ao time.Time, chuan func(Dump), tt *trangThai) error {
	t1 := time.Now()
	if pool == nil {
		return nil
	}
	var err error
	if tt.dump, err = DumpBang(ctx, pool, st.Bang); err != nil {
		return err
	}
	if chuan != nil {
		chuan(tt.dump)
	}
	ThayNowServer(m.truoc, tt.dump, m.cotTG, ao, m.t0, t1)
	demSau, err := DemMoiBang(ctx, pool)
	if err != nil {
		return err
	}
	tt.doi = BangDoiSoDong(m.demTruoc, demSau)
	if st.Redis != nil {
		if tt.redis, err = dumpRedis(ctx, st.Redis); err != nil {
			return err
		}
	}
	return nil
}

// volatile: đúng VOLATILE của scripts/capture-golden.sh và p-offline.mjs.
var volatile = map[string]bool{"date": true, "content-length": true, "etag": true, "x-correlation-id": true,
	"set-cookie": true, "connection": true, "keep-alive": true, "x-ratelimit-remaining": true,
	"x-ratelimit-reset": true, "retry-after": true}

func headerSo(h http.Header) []string {
	var ra []string
	for k, vs := range h {
		if volatile[strings.ToLower(k)] {
			continue
		}
		for _, v := range vs {
			ra = append(ra, strings.ToLower(k)+": "+v)
		}
	}
	slices.Sort(ra)
	return ra
}

func soCap1(bt BienThe, phN, phG []PhanHoi, ttN, ttG trangThai) string {
	lech := LechCoChuY[bt.Ten] != ""
	for i := range phN {
		n, g := phN[i], phG[i]
		if n.Status != g.Status {
			return fmt.Sprintf("bước %d: status N %d, G %d (thân N %s)", i, n.Status, g.Status, n.Than)
		}
		if lech {
			continue
		}
		if bt.Buoc[i].Path == "/api/v1/feature-flags/bootstrap" {
			n.Than = ChuanEvaluatedAt(n.Than)
			g.Than = ChuanEvaluatedAt(g.Than)
		}
		g.Than = ChuanID009(g.Than)
		if !bytes.Equal(n.Than, g.Than) {
			return fmt.Sprintf("bước %d: thân\n N %s\n G %s", i, n.Than, g.Than)
		}
		if hn, hg := headerSo(n.Header), headerSo(g.Header); !slices.Equal(hn, hg) {
			return fmt.Sprintf("bước %d: header\n N %v\n G %v", i, hn, hg)
		}
	}
	switch bt.KhacDaDuyet {
	case "":
	case "ID-044":
		if s := khacID044(&ttN, ttG); s != "" {
			return s
		}
	default:
		return "KhacDaDuyet lạ: " + bt.KhacDaDuyet
	}
	if !reflect.DeepEqual(ttN.dump, ttG.dump) {
		bn, _ := json.Marshal(ttN.dump)
		bg, _ := json.Marshal(ttG.dump)
		return fmt.Sprintf("dump bảng lệch\n N %s\n G %s", bn, bg)
	}
	if !slices.Equal(ttN.doi, ttG.doi) {
		return fmt.Sprintf("bảng đổi số dòng: N %v, G %v", ttN.doi, ttG.doi)
	}
	if !slices.Equal(ttN.pub, ttG.pub) {
		return fmt.Sprintf("Pub/Sub: N %v, G %v", ttN.pub, ttG.pub)
	}
	if len(bt.Buoc) > 0 && bt.Buoc[0].Module == "feature-flags" {
		// ID-039: Go không ghi L2 khi GET, vẫn so mọi key Redis khác.
		ttN.redis = boL2Flag(ttN.redis)
		ttG.redis = boL2Flag(ttG.redis)
	}
	return SoRedis(ttN.redis, ttG.redis, max(ttN.lau, ttG.lau))
}

// khacID044: đặt hàng hỏng thì Nest còn để lại dòng ví của mã vừa tự nhận, Go thì
// không. Đòi N thừa ít nhất một dòng, mọi dòng thừa đều chưa dùng, rồi bỏ chúng
// khỏi ttN để phần còn lại được so như thường.
func khacID044(ttN *trangThai, ttG trangThai) string {
	const vi = "marketing.voucher_wallets"
	khoa := func(m map[string]*string) string { return *m["user_id"] + " " + *m["coupon_id"] }
	coG := map[string]bool{}
	for _, m := range ttG.dump[vi] {
		coG[khoa(m)] = true
	}
	var giu []map[string]*string
	thua := 0
	for _, m := range ttN.dump[vi] {
		if coG[khoa(m)] {
			giu = append(giu, m)
			continue
		}
		if m["used_at"] != nil || m["order_group_id"] != nil {
			return "ID-044: dòng ví thừa ở N đã dùng: " + khoa(m)
		}
		thua++
	}
	if thua == 0 {
		return "ID-044: N không thừa dòng ví nào, biến thể không còn kiểm đúng sai khác đã duyệt"
	}
	d := maps.Clone(ttN.dump)
	d[vi] = giu
	ttN.dump = d
	if !slices.Contains(ttG.doi, vi) {
		ttN.doi = slices.DeleteFunc(slices.Clone(ttN.doi), func(t string) bool { return t == vi })
	}
	return ""
}

// Dat: mỗi route ≥ toiThieuRoute cặp, mỗi biến thể ≥ toiThieuBienThe cặp, 0
// diff.
func (b BangKetQua) Dat(toiThieuRoute, toiThieuBienThe int) error {
	route, bt := map[string]int{}, map[string]int{}
	var loi []string
	for _, c := range b.Cap {
		route[c.Route]++
		bt[c.BienThe]++
		if !c.Khop {
			loi = append(loi, c.BienThe)
		}
	}
	if len(loi) > 0 {
		return fmt.Errorf("replaydiff: %d cặp lệch (đầu tiên: %s)", len(loi), loi[0])
	}
	for r, n := range route {
		if n < toiThieuRoute {
			return fmt.Errorf("replaydiff: route %s chỉ %d cặp, muốn ≥ %d", r, n, toiThieuRoute)
		}
	}
	for t, n := range bt {
		if n < toiThieuBienThe {
			return fmt.Errorf("replaydiff: biến thể %s chỉ %d cặp, muốn ≥ %d", t, n, toiThieuBienThe)
		}
	}
	return nil
}

// In: bảng theo route (cặp, khớp, diff, số biến thể), số biến thể theo mã trả lời
// (khớp mà toàn 401 là chưa thử gì), rồi diff đầu tiên của mỗi biến thể lệch — bảng
// dán vào PR cắt.
func (b BangKetQua) In(w io.Writer) {
	type dong struct{ cap, khop, bt int }
	route := map[string]*dong{}
	btCua := map[string]map[string]bool{}
	diffDau, ma := map[string]string{}, map[string]map[string]int{}
	for _, c := range b.Cap {
		d := route[c.Route]
		if d == nil {
			d = &dong{}
			route[c.Route] = d
			btCua[c.Route], ma[c.Route] = map[string]bool{}, map[string]int{}
		}
		d.cap++
		if !btCua[c.Route][c.BienThe] {
			ma[c.Route][c.Ma]++
		}
		btCua[c.Route][c.BienThe] = true
		if c.Khop {
			d.khop++
		} else if diffDau[c.BienThe] == "" {
			diffDau[c.BienThe] = c.Diff
		}
	}
	fmt.Fprintln(w, "| Route | Biến thể | Cặp | Khớp | Diff |")
	fmt.Fprintln(w, "|---|---|---|---|---|")
	for _, r := range slices.Sorted(func(yield func(string) bool) {
		for k := range route {
			if !yield(k) {
				return
			}
		}
	}) {
		d := route[r]
		fmt.Fprintf(w, "| `%s` | %d | %d | %d | %d |\n", r, len(btCua[r]), d.cap, d.khop, d.cap-d.khop)
	}
	for _, r := range slices.Sorted(maps.Keys(ma)) {
		var ds []string
		for _, m := range slices.Sorted(maps.Keys(ma[r])) {
			if m != "" {
				ds = append(ds, fmt.Sprintf("%s ×%d", m, ma[r][m]))
			}
		}
		if len(ds) > 0 {
			fmt.Fprintf(w, "\nNest trả ở `%s`, số biến thể: %s\n", r, strings.Join(ds, "; "))
		}
	}
	for _, t := range slices.Sorted(func(yield func(string) bool) {
		for k := range diffDau {
			if !yield(k) {
				return
			}
		}
	}) {
		fmt.Fprintf(w, "\nDIFF %s:\n%s\n", t, diffDau[t])
	}
	h := sha256.New()
	for _, c := range b.Cap {
		fmt.Fprintf(h, "%s|%s|%v\n", c.Route, c.BienThe, c.Khop)
	}
	fmt.Fprintf(w, "\n%d cặp; dấu bảng sha256 %x\n", len(b.Cap), h.Sum(nil)[:8])
}

var reEvaluatedAt = regexp.MustCompile(`"evaluatedAt":"[^"\\]*"`)

func ChuanEvaluatedAt(b []byte) []byte {
	return reEvaluatedAt.ReplaceAll(b, []byte(`"evaluatedAt":"<now>"`))
}
func boL2Flag(ds []KhoaRedisChuan) []KhoaRedisChuan {
	return slices.DeleteFunc(slices.Clone(ds), func(k KhoaRedisChuan) bool { return k.Key == "feature-flags:cache" })
}

var RouteGhi3b = []string{
	"GET /api/v1/admin/feature-flags", "GET /api/v1/admin/feature-flags/{name}",
	"POST /api/v1/admin/feature-flags", "PATCH /api/v1/admin/feature-flags/{name}",
	"DELETE /api/v1/admin/feature-flags/{name}", "GET /api/v1/feature-flags/bootstrap",
}

func KichBan3b(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, route := range RouteGhi3b {
		if !routes[route] {
			return nil, fmt.Errorf("thiếu route %s", route)
		}
	}
	if len(ds) != 110 || len(routes) != 6 {
		return nil, fmt.Errorf("muốn 110 biến thể trên 6 route, có %d trên %d", len(ds), len(routes))
	}
	admin, ct := "ADMIN", "application/json"
	step := func(method, path, body string) golden.MucOffline {
		m := golden.MucOffline{Module: "feature-flags", Method: method, Path: "/api/v1" + path, Auth: &admin, Csrf: "co", MsDongHo: 1794625445678}
		if body != "" {
			m.Body = &body
			m.ContentType = &ct
		}
		return m
	}
	get := func(name string) golden.MucOffline { return step("GET", "/admin/feature-flags/"+name, "") }
	sequences := []BienThe{
		{Ten: "feature-flags-chuoi-hai-lan", Buoc: []golden.MucOffline{get("ks_b"), get("ks_b")}},
		{Ten: "feature-flags-chuoi-vang-tao-get", Buoc: []golden.MucOffline{get("ks_moi"), step("POST", "/admin/feature-flags", `{"name":"ks_moi"}`), get("ks_moi")}},
		{Ten: "feature-flags-chuoi-get-sua-get", Buoc: []golden.MucOffline{get("ks_a"), step("PATCH", "/admin/feature-flags/ks_a", `{"expectedVersion":1,"enabled":true}`), get("ks_a")}},
		{Ten: "feature-flags-chuoi-get-xoa-get", Buoc: []golden.MucOffline{get("ks_a"), step("DELETE", "/admin/feature-flags/ks_a", ""), get("ks_a")}},
		{Ten: "feature-flags-chuoi-bootstrap-rong", Buoc: []golden.MucOffline{step("DELETE", "/admin/feature-flags/enable_review_images", ""), step("DELETE", "/admin/feature-flags/loyalty_program", ""), step("DELETE", "/admin/feature-flags/new_checkout_flow", ""), step("DELETE", "/admin/feature-flags/ks_b", ""), step("GET", "/feature-flags/bootstrap", "")}},
	}
	for i := range sequences {
		last := sequences[i].Buoc[len(sequences[i].Buoc)-1]
		sequences[i].Route = RouteCua(last.Method, last.Path)
	}
	LechCoChuY["feature-flags-off-c-than-urlenc"] = "ID-023"
	return append(ds, sequences...), nil
}

// RouteGhi3c là 11 route của lát 3c (shop seller/admin, đơn đăng ký seller);
// SoBienTheMuc3c là số dòng của test/golden/offline/shop.muc.jsonl (sinh bởi
// scripts/probe/sinh-muc-3c.mjs).
var RouteGhi3c = []string{
	"POST /api/v1/seller-application/apply", "GET /api/v1/seller-application/me",
	"GET /api/v1/seller-application/pending", "PATCH /api/v1/seller-application/{id}/approve",
	"PATCH /api/v1/seller-application/{id}/reject",
	"GET /api/v1/shops/me", "PATCH /api/v1/shops/me", "PATCH /api/v1/shops/me/status",
	"GET /api/v1/shops/admin/list", "PATCH /api/v1/shops/admin/{id}/ban", "PATCH /api/v1/shops/admin/{id}/unban",
}

const SoBienTheMuc3c = 132

// KichBan3c: biến thể của shop.muc.jsonl cộng các chuỗi nhiều bước (nộp lại
// sau từ chối, duyệt đơn vừa nộp, ban rồi seller sửa, đổi trạng thái hai lần).
func KichBan3c(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteGhi3c {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", file, r)
		}
	}
	if len(ds) != SoBienTheMuc3c || len(routes) != len(RouteGhi3c) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc3c, len(RouteGhi3c))
	}
	ct := "application/json"
	buoc := func(role, method, path, body string) golden.MucOffline {
		r := role
		m := golden.MucOffline{Module: "shop", Method: method, Path: "/api/v1" + path, Auth: &r, Csrf: "co", MsDongHo: 1794625445678}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	const (
		donMoi     = "01a00000-0000-7000-8000-000000000001" // id đầu tiên của uuid_generate_v7 tất định
		donCho     = "01900000-0000-7000-8000-0000000ca001"
		shopSeller = "01900000-0000-7000-8000-0000000c0001"
		shopBan    = "01900000-0000-7000-8000-0000000c0002"
	)
	apply := func(body string) golden.MucOffline { return buoc("USER", "POST", "/seller-application/apply", body) }
	chuoi := []BienThe{
		{Ten: "shop-chuoi-nop-roi-xem", Buoc: []golden.MucOffline{apply(`{"shopName":"A","taxCode":"1"}`), buoc("USER", "GET", "/seller-application/me", "")}},
		{Ten: "shop-chuoi-nop-hai-lan", Buoc: []golden.MucOffline{apply(`{"shopName":"A"}`), apply(`{"shopName":"B"}`)}},
		{Ten: "shop-chuoi-nop-tu-choi-nop-lai", Buoc: []golden.MucOffline{
			apply(`{"shopName":"A","description":"d","taxCode":"t"}`),
			buoc("ADMIN", "PATCH", "/seller-application/"+donMoi+"/reject", `{"reason":"thiếu"}`),
			apply(`{"shopName":"B"}`),
			buoc("USER", "GET", "/seller-application/me", "")}},
		{Ten: "shop-chuoi-nop-lai-xoa-mo-ta", Buoc: []golden.MucOffline{
			apply(`{"shopName":"A","description":"d","taxCode":"t"}`),
			buoc("ADMIN", "PATCH", "/seller-application/"+donMoi+"/reject", `{"reason":"x"}`),
			apply(`{"shopName":"B","description":null}`)}},
		{Ten: "shop-chuoi-nop-duyet-list", Buoc: []golden.MucOffline{
			apply(`{"shopName":"Mới <i>toanh</i>","description":"<b>d</b>"}`),
			buoc("ADMIN", "GET", "/seller-application/pending", ""),
			buoc("ADMIN", "PATCH", "/seller-application/"+donMoi+"/approve", ""),
			buoc("ADMIN", "GET", "/shops/admin/list?ownerId="+UID["USER"], "")}},
		{Ten: "shop-chuoi-duyet-hai-lan", Buoc: []golden.MucOffline{
			buoc("ADMIN", "PATCH", "/seller-application/"+donCho+"/approve", ""),
			buoc("ADMIN", "PATCH", "/seller-application/"+donCho+"/approve", "")}},
		{Ten: "shop-chuoi-tu-choi-roi-duyet", Buoc: []golden.MucOffline{
			buoc("ADMIN", "PATCH", "/seller-application/"+donCho+"/reject", `{"reason":"r"}`),
			buoc("ADMIN", "PATCH", "/seller-application/"+donCho+"/approve", "")}},
		{Ten: "shop-chuoi-ban-seller-sua", Buoc: []golden.MucOffline{
			buoc("ADMIN", "PATCH", "/shops/admin/"+shopSeller+"/ban", `{"reason":"vi phạm"}`),
			buoc("SELLER", "PATCH", "/shops/me", `{"name":"x"}`),
			buoc("SELLER", "PATCH", "/shops/me/status", `{"status":0}`),
			buoc("SELLER", "GET", "/shops/me", "")}},
		{Ten: "shop-chuoi-ban-unban-sua", Buoc: []golden.MucOffline{
			buoc("ADMIN", "PATCH", "/shops/admin/"+shopSeller+"/ban", `{"reason":"r"}`),
			buoc("ADMIN", "PATCH", "/shops/admin/"+shopSeller+"/unban", ""),
			buoc("SELLER", "PATCH", "/shops/me", `{"description":"sau unban"}`)}},
		{Ten: "shop-chuoi-unban-hai-lan", Buoc: []golden.MucOffline{
			buoc("ADMIN", "PATCH", "/shops/admin/"+shopBan+"/unban", ""),
			buoc("ADMIN", "PATCH", "/shops/admin/"+shopBan+"/unban", "")}},
		{Ten: "shop-chuoi-trang-thai-hai-lan", Buoc: []golden.MucOffline{
			buoc("SELLER", "PATCH", "/shops/me/status", `{"status":0}`),
			buoc("SELLER", "PATCH", "/shops/me/status", `{"status":0}`),
			buoc("SELLER", "PATCH", "/shops/me/status", `{"status":1}`),
			buoc("SELLER", "GET", "/shops/me", "")}},
		{Ten: "shop-chuoi-sua-roi-list", Buoc: []golden.MucOffline{
			buoc("SELLER", "PATCH", "/shops/me", `{"name":"Đổi","description":"m"}`),
			buoc("ADMIN", "GET", "/shops/admin/list?limit=2", "")}},
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}

// ChuanID009 đưa thân JSON của Go về byte JSON.stringify cho ID-009
// (docs/intentional-diffs.md): json.Marshal escape <, >, & thành \u003c,
// \u003e, \u0026 và U+2028/U+2029 thành \u2028/\u2029; Node xuất nguyên. Chỉ
// đổi escape thật (gạch chéo ngược mở escape, không phải nửa sau của \\), nên
// chuỗi người dùng chứa văn bản "\u003c" (trên dây là \\u003c) giữ nguyên.
func ChuanID009(b []byte) []byte {
	thay := map[string]string{`\u003c`: "<", `\u003e`: ">", `\u0026`: "&", `\u2028`: "\u2028", `\u2029`: "\u2029"}
	var ra bytes.Buffer
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' || i+1 >= len(b) {
			ra.WriteByte(b[i])
			continue
		}
		if b[i+1] == 'u' && i+6 <= len(b) {
			if v, ok := thay[string(b[i:i+6])]; ok {
				ra.WriteString(v)
				i += 5
				continue
			}
		}
		ra.Write(b[i : i+2])
		i++
	}
	return ra.Bytes()
}

// RouteGhi3d1 là 3 route ghi ảnh sản phẩm của lát 3d.1.
var RouteGhi3d1 = []string{
	"POST /api/v1/products/{productId}/images",
	"PATCH /api/v1/products/{productId}/images/{imageId}/main",
	"DELETE /api/v1/products/{productId}/images/{imageId}",
}

// SoBienTheMuc3d1: số dòng của product-image.muc.jsonl (scripts/probe/sinh-muc-3d1.mjs).
const SoBienTheMuc3d1 = 103

// KichBan3d1: biến thể một bước của file cộng chuỗi nhiều bước (main duy
// nhất qua chuỗi thao tác, xoá rồi thao tác lại, ADMIN trên shop người khác),
// chuỗi kết bằng GET danh sách để so trạng thái qua thân phản hồi.
func KichBan3d1(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteGhi3d1 {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", file, r)
		}
	}
	if len(ds) != SoBienTheMuc3d1 || len(routes) != len(RouteGhi3d1) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc3d1, len(RouteGhi3d1))
	}
	ct := "application/json"
	buoc := func(role, method, path, body string) golden.MucOffline {
		m := golden.MucOffline{Module: "product-image", Method: method, Path: "/api/v1" + path, Csrf: "co", MsDongHo: 1794625445678}
		if role != "" {
			r := role
			m.Auth = &r
		}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	const (
		sp      = "01900000-0000-7000-8000-0000000d0001"
		spKhac  = "01900000-0000-7000-8000-0000000d0002"
		spTrong = "01900000-0000-7000-8000-0000000d0004"
		a1      = "01900000-0000-7000-8000-0000000e0001"
		a2      = "01900000-0000-7000-8000-0000000e0002"
		a3      = "01900000-0000-7000-8000-0000000e0003"
		moi1    = "01a00000-0000-7000-8000-000000000001" // id đầu tiên của uuid_generate_v7 tất định
		moi2    = "01a00000-0000-7000-8000-000000000002"
	)
	tao := func(role, p, body string) golden.MucOffline {
		return buoc(role, "POST", "/products/"+p+"/images", body)
	}
	main := func(role, p, a string) golden.MucOffline {
		return buoc(role, "PATCH", "/products/"+p+"/images/"+a+"/main", "")
	}
	xoa := func(role, p, a string) golden.MucOffline {
		return buoc(role, "DELETE", "/products/"+p+"/images/"+a, "")
	}
	list := func(p string) golden.MucOffline { return buoc("", "GET", "/products/"+p+"/images", "") }
	url := `"url":"http://localhost:9000/p/moi.png"`
	chuoi := []BienThe{
		{Ten: "pimg-chuoi-tao-main-list", Buoc: []golden.MucOffline{tao("SELLER", sp, `{`+url+`,"isMain":true}`), list(sp)}},
		{Ten: "pimg-chuoi-tao-roi-main", Buoc: []golden.MucOffline{tao("SELLER", sp, `{`+url+`,"position":2}`), main("SELLER", sp, moi1), list(sp)}},
		{Ten: "pimg-chuoi-main-a2-a3", Buoc: []golden.MucOffline{main("SELLER", sp, a2), main("SELLER", sp, a3), list(sp)}},
		{Ten: "pimg-chuoi-xoa-roi-main", Buoc: []golden.MucOffline{xoa("SELLER", sp, a1), main("SELLER", sp, a1)}},
		{Ten: "pimg-chuoi-xoa-hai-lan", Buoc: []golden.MucOffline{xoa("SELLER", sp, a2), xoa("SELLER", sp, a2)}},
		{Ten: "pimg-chuoi-tao-hai-xoa-moi", Buoc: []golden.MucOffline{
			tao("SELLER", spTrong, `{`+url+`}`), tao("SELLER", spTrong, `{`+url+`,"isMain":true,"alt":"b"}`),
			xoa("SELLER", spTrong, moi1), list(spTrong)}},
		{Ten: "pimg-chuoi-admin-sp-khac", Buoc: []golden.MucOffline{tao("ADMIN", spKhac, `{`+url+`,"isMain":true}`), list(spKhac)}},
		{Ten: "pimg-chuoi-main-hai-lan", Buoc: []golden.MucOffline{main("SELLER", sp, a2), main("SELLER", sp, a2)}},
		{Ten: "pimg-chuoi-xoa-main-tao-main", Buoc: []golden.MucOffline{xoa("SELLER", sp, a1), tao("SELLER", sp, `{`+url+`,"isMain":true}`), list(sp)}},
		{Ten: "pimg-chuoi-tao-main-hai-lan", Buoc: []golden.MucOffline{
			tao("SELLER", spTrong, `{`+url+`,"isMain":true}`), tao("SELLER", spTrong, `{`+url+`,"isMain":true}`), list(spTrong)}},
		{Ten: "pimg-chuoi-seller-tao-admin-main", Buoc: []golden.MucOffline{tao("SELLER", sp, `{`+url+`}`), main("ADMIN", sp, moi1), list(sp)}},
		{Ten: "pimg-chuoi-xoa-list", Buoc: []golden.MucOffline{xoa("SELLER", sp, a3), list(sp)}},
		{Ten: "pimg-chuoi-tao-hai-main-moi2", Buoc: []golden.MucOffline{
			tao("SELLER", sp, `{`+url+`}`), tao("SELLER", sp, `{`+url+`}`), main("SELLER", sp, moi2), xoa("SELLER", sp, moi1)}},
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}

// RouteGhi3d2 là 7 route của lát 3d.2 (upload, logo shop).
var RouteGhi3d2 = []string{
	"POST /api/v1/upload/presigned",
	"POST /api/v1/upload/confirm",
	"DELETE /api/v1/upload/{id}",
	"POST /api/v1/upload/review-image",
	"POST /api/v1/upload/review-video",
	"POST /api/v1/shops/me/logo/upload-url",
	"PATCH /api/v1/shops/me/logo/confirm",
}

// SoBienTheMuc3d2: số dòng của upload.muc.jsonl (scripts/probe/sinh-muc-3d2.mjs).
const SoBienTheMuc3d2 = 184

// KichBan3d2: biến thể một bước của file cộng chuỗi nhiều bước (ký → xác nhận
// → xoá; ký lại cùng checksum; logo hai lần; xác nhận hỏng rồi ký lại).
// Object key mới của mỗi chuỗi là 2026/11/14/0a000000-…-000000000001.<đuôi>
// (UUID tất định hai bên), có sẵn trên MinIO giả theo seed.
func KichBan3d2(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteGhi3d2 {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", file, r)
		}
	}
	if len(ds) != SoBienTheMuc3d2 || len(routes) != len(RouteGhi3d2) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc3d2, len(RouteGhi3d2))
	}
	ct := "application/json"
	buoc := func(role, method, path, body string) golden.MucOffline {
		r := role
		m := golden.MucOffline{Module: "upload", Method: method, Path: "/api/v1" + path, Auth: &r, Csrf: "co", MsDongHo: 1794625445678}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	const (
		moi1 = "01a00000-0000-7000-8000-000000000001" // id đầu của uuid_generate_v7 tất định
		moi2 = "01a00000-0000-7000-8000-000000000002"
		moi3 = "01a00000-0000-7000-8000-000000000003"
		f02  = "01900000-0000-7000-8000-0000000f0002"
		f03  = "01900000-0000-7000-8000-0000000f0003"
		f06  = "01900000-0000-7000-8000-0000000f0006"
		f14  = "01900000-0000-7000-8000-0000000f0014"
		r01  = "01900000-0000-7000-8000-0000000f1001"
		r03  = "01900000-0000-7000-8000-0000000f1003"
		r04  = "01900000-0000-7000-8000-0000000f1004"
	)
	ky := func(role, path, checksum, ten, mime string, size int, loai string) golden.MucOffline {
		b := fmt.Sprintf(`{%s"originalName":%q,"mimeType":%q,"size":%d,"checksum":%q}`, loai, ten, mime, size, checksum)
		return buoc(role, "POST", path, b)
	}
	kyPNG := func(checksum string) golden.MucOffline {
		return ky("SELLER", "/upload/presigned", checksum, "moi.png", "image/png", 1234, `"type":1,`)
	}
	xn := func(role, id string, loai int) golden.MucOffline {
		return buoc(role, "POST", "/upload/confirm", fmt.Sprintf(`{"fileObjectId":%q,"entityType":%d,"entityId":"sp-x"}`, id, loai))
	}
	xoa := func(role, id string) golden.MucOffline { return buoc(role, "DELETE", "/upload/"+id, "") }
	logo := func(id string) golden.MucOffline {
		return buoc("SELLER", "PATCH", "/shops/me/logo/confirm", fmt.Sprintf(`{"fileObjectId":%q}`, id))
	}
	chuoi := []BienThe{
		{Ten: "upl-chuoi-ky-xn-xoa", Buoc: []golden.MucOffline{kyPNG("ck-c1"), xn("SELLER", moi1, 1), xoa("SELLER", moi2)}},
		{Ten: "upl-chuoi-ky-hai-lan", Buoc: []golden.MucOffline{kyPNG("ck-c2"), kyPNG("ck-c2")}},
		{Ten: "upl-chuoi-ky-xn-ky-lai", Buoc: []golden.MucOffline{kyPNG("ck-c3"), xn("SELLER", moi1, 1), kyPNG("ck-c3")}},
		{Ten: "upl-chuoi-ky-xn-xn", Buoc: []golden.MucOffline{kyPNG("ck-c4"), xn("SELLER", moi1, 1), xn("ADMIN", moi1, 8), xoa("SELLER", moi2)}},
		{Ten: "upl-chuoi-video-review", Buoc: []golden.MucOffline{
			ky("USER", "/upload/review-video", "ck-c5", "clip.mp4", "video/mp4", 777777, ""), xn("ADMIN", moi1, 9)}},
		{Ten: "upl-chuoi-anh-review-sai-co", Buoc: []golden.MucOffline{
			ky("USER", "/upload/review-image", "ck-c6", "r.png", "image/png", 999, ""), xn("SELLER", moi1, 8), kyPNG("ck-c6")}},
		{Ten: "upl-chuoi-logo-moi", Buoc: []golden.MucOffline{
			ky("SELLER", "/shops/me/logo/upload-url", "ck-c7", "l.webp", "image/webp", 4321, ""), logo(moi1), logo(f14)}},
		{Ten: "upl-chuoi-xn-hai-lan", Buoc: []golden.MucOffline{xn("SELLER", f02, 1), xn("SELLER", f02, 3)}},
		{Ten: "upl-chuoi-lech-co-ky-lai", Buoc: []golden.MucOffline{xn("SELLER", f03, 1), kyPNG("ck-lech-co"), xn("SELLER", moi1, 1)}},
		{Ten: "upl-chuoi-xoa-het-ref", Buoc: []golden.MucOffline{xoa("SELLER", r03), xoa("SELLER", r04), xoa("SELLER", r03)}},
		{Ten: "upl-chuoi-xoa-hai-lan", Buoc: []golden.MucOffline{xoa("SELLER", r01), xoa("SELLER", r01)}},
		{Ten: "upl-chuoi-chua-len-hai-lan", Buoc: []golden.MucOffline{xn("SELLER", f06, 1), xn("SELLER", f06, 1), kyPNG("ck-chua-len")}},
		{Ten: "upl-chuoi-logo-xoa-ref", Buoc: []golden.MucOffline{logo(f14), xoa("SELLER", moi1), logo(f14)}},
		{Ten: "upl-chuoi-ky-ba-file", Buoc: []golden.MucOffline{kyPNG("ck-c8"), kyPNG("ck-c9"), xn("SELLER", moi2, 1), xn("SELLER", moi3, 1)}},
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}

// RouteGhi3e là 7 route ghi sản phẩm của lát 3e.
var RouteGhi3e = []string{
	"POST /api/v1/products",
	"PATCH /api/v1/products/{id}",
	"DELETE /api/v1/products/{id}",
	"PATCH /api/v1/products/{id}/restore",
	"PATCH /api/v1/products/{id}/skus/{skuId}",
	"POST /api/v1/products/{id}/attributes",
	"POST /api/v1/products/{id}/skus",
}

// SoBienTheMuc3e: số dòng của product.muc.jsonl (scripts/probe/sinh-muc-3e.mjs).
const SoBienTheMuc3e = 421

// KichBan3e: biến thể một bước của file cộng chuỗi nhiều bước (tạo rồi đọc/
// sửa, xoá rồi khôi phục, thêm thuộc tính rồi SKU, quá cửa sổ đăng nhập gần
// đây giữa hai bước).
func KichBan3e(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteGhi3e {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", file, r)
		}
	}
	if len(ds) != SoBienTheMuc3e || len(routes) != len(RouteGhi3e) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc3e, len(RouteGhi3e))
	}
	const ms = 1794625445678
	ct := "application/json"
	buoc := func(role, method, path, body string) golden.MucOffline {
		m := golden.MucOffline{Module: "product", Method: method, Path: "/api/v1" + path, Csrf: "co", MsDongHo: ms}
		if role != "" {
			r := role
			m.Auth = &r
		}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	const (
		sp      = "01900000-0000-7000-8000-0000000d0001"
		spKhac  = "01900000-0000-7000-8000-0000000d0002"
		spXoa   = "01900000-0000-7000-8000-0000000d0003"
		spTrong = "01900000-0000-7000-8000-0000000d0004"
		sku1    = "01900000-0000-7000-8000-0000000f0001"
		shop4   = "01900000-0000-7000-8000-0000000c0004"
		cat     = "01900000-0000-7000-8000-000000001001"
		// {id:N}: data.id của response bước N (ThayIDBuoc) — id sản phẩm mới
		// sinh bằng uuidv7 ở tầng app, trạng thái đơn điệu cả lượt chạy.
		spMoi = "{id:0}"
	)
	seller2 := func(m golden.MucOffline) golden.MucOffline {
		sub, sid := "5b2c0000-0000-7000-8000-000000049944", "off-seller2"
		m.Sub, m.Sid = &sub, &sid
		return m
	}
	luc := func(m golden.MucOffline, ms int64) golden.MucOffline { m.MsDongHo = ms; return m }
	doc := func(p string) golden.MucOffline { return buoc("SELLER", "GET", "/products/"+p, "") }
	tao := func(role, body string) golden.MucOffline { return buoc(role, "POST", "/products", body) }
	sua := func(role, p, body string) golden.MucOffline { return buoc(role, "PATCH", "/products/"+p, body) }
	xoa := func(role, p string) golden.MucOffline { return buoc(role, "DELETE", "/products/"+p, "") }
	kp := func(role, p string) golden.MucOffline { return buoc(role, "PATCH", "/products/"+p+"/restore", "") }
	ssku := func(role, p, s, body string) golden.MucOffline {
		return buoc(role, "PATCH", "/products/"+p+"/skus/"+s, body)
	}
	tt := func(role, p, body string) golden.MucOffline {
		return buoc(role, "POST", "/products/"+p+"/attributes", body)
	}
	ts := func(role, p, body string) golden.MucOffline { return buoc(role, "POST", "/products/"+p+"/skus", body) }
	thanTao := `{"name":"Áo mới","categoryId":"` + cat + `","attributes":[{"name":"Màu","values":["Đỏ"]}],` +
		`"skus":[{"sku":"AO-1","price":10,"originalPrice":12,"attributes":{"Màu":"Đỏ"},"stock":4}]}`
	thanTaoRong := `{"name":"Áo trống","categoryId":"` + cat + `","attributes":[],"skus":[]}`
	thanTaoAdmin := `{"shopId":"` + shop4 + `","name":"Của shop bốn","categoryId":"` + cat + `","attributes":[],"skus":[]}`
	chuoi := []BienThe{
		{Ten: "prod-chuoi-tao-doc", Buoc: []golden.MucOffline{tao("SELLER", thanTao), doc(spMoi)}},
		{Ten: "prod-chuoi-tao-sua-doc", Buoc: []golden.MucOffline{tao("SELLER", thanTao), sua("SELLER", spMoi, `{"name":"Đổi tên","description":"<b>x</b>"}`), doc(spMoi)}},
		{Ten: "prod-chuoi-tao-hai-lan", Buoc: []golden.MucOffline{tao("SELLER", thanTaoRong), tao("SELLER", thanTaoRong)}},
		{Ten: "prod-chuoi-tao-trung-sku", Buoc: []golden.MucOffline{tao("SELLER", thanTao), tao("SELLER", thanTao)}},
		{Ten: "prod-chuoi-xoa-doc-kp-doc", Buoc: []golden.MucOffline{xoa("SELLER", sp), doc(sp), kp("SELLER", sp), doc(sp)}},
		{Ten: "prod-chuoi-xoa-hai-lan", Buoc: []golden.MucOffline{xoa("SELLER", sp), xoa("SELLER", sp)}},
		{Ten: "prod-chuoi-kp-roi-sua", Buoc: []golden.MucOffline{kp("SELLER", spXoa), sua("SELLER", spXoa, `{"name":"Mũ lại"}`)}},
		{Ten: "prod-chuoi-kp-hai-lan", Buoc: []golden.MucOffline{kp("SELLER", spXoa), kp("SELLER", spXoa)}},
		{Ten: "prod-chuoi-tt-roi-ts", Buoc: []golden.MucOffline{
			tt("SELLER", spTrong, `{"name":"Cỡ","values":["40","41"]}`),
			ts("SELLER", spTrong, `{"sku":"G-40","price":5,"originalPrice":6,"attributes":{"Cỡ":"40"},"stock":2}`), doc(spTrong)}},
		{Ten: "prod-chuoi-ts-roi-ssku", Buoc: []golden.MucOffline{
			ts("SELLER", sp, `{"sku":"DT-A-DO-L","price":5,"originalPrice":6,"attributes":{"Màu":"Đỏ","Size":"L"},"stock":2}`),
			ssku("SELLER", sp, "{id:0}", `{"price":7,"status":0}`), doc(sp)}},
		{Ten: "prod-chuoi-ssku-doc", Buoc: []golden.MucOffline{ssku("SELLER", sp, sku1, `{"originalPrice":2000000}`), doc(sp)}},
		{Ten: "prod-chuoi-xoa-roi-ssku", Buoc: []golden.MucOffline{xoa("SELLER", sp), ssku("SELLER", sp, sku1, `{"status":1}`)}},
		{Ten: "prod-chuoi-xoa-roi-tt", Buoc: []golden.MucOffline{xoa("SELLER", sp), tt("SELLER", sp, `{"name":"X","values":["y"]}`)}},
		{Ten: "prod-chuoi-xoa-roi-ts", Buoc: []golden.MucOffline{xoa("ADMIN", sp), ts("ADMIN", sp, `{"sku":"Z","price":1,"originalPrice":1,"attributes":{"Màu":"Đỏ","Size":"M"},"stock":1}`)}},
		{Ten: "prod-chuoi-admin-tao-seller2-sua", Buoc: []golden.MucOffline{tao("ADMIN", thanTaoAdmin), seller2(sua("SELLER", spMoi, `{"name":"Seller2 sửa"}`)), doc(spMoi)}},
		{Ten: "prod-chuoi-admin-tao-seller-sua", Buoc: []golden.MucOffline{tao("ADMIN", thanTaoAdmin), sua("SELLER", spMoi, `{"name":"Không phải chủ"}`)}},
		{Ten: "prod-chuoi-tao-tt-ts", Buoc: []golden.MucOffline{
			tao("SELLER", thanTao), tt("SELLER", spMoi, `{"name":"Size","values":["S"],"position":3}`),
			ts("SELLER", spMoi, `{"sku":"AO-2","price":1,"originalPrice":1,"attributes":{"Size":"S","Màu":"Đỏ"},"stock":1}`), doc(spMoi)}},
		{Ten: "prod-chuoi-tao-xoa-kp", Buoc: []golden.MucOffline{tao("SELLER", thanTao), xoa("SELLER", spMoi), kp("SELLER", spMoi), doc(spMoi)}},
		{Ten: "prod-chuoi-ts-hai-lan", Buoc: []golden.MucOffline{
			ts("SELLER", spTrong, `{"sku":"G-1","price":1,"originalPrice":1,"attributes":{},"stock":1}`),
			ts("SELLER", spTrong, `{"sku":"G-2","price":1,"originalPrice":1,"attributes":{},"stock":1}`),
			ssku("SELLER", spTrong, "{id:1}", `{"price":3}`)}},
		{Ten: "prod-chuoi-sua-qua-cua-so", Buoc: []golden.MucOffline{
			sua("SELLER", sp, `{"name":"Trong cửa sổ"}`), luc(sua("SELLER", sp, `{"name":"Quá cửa sổ"}`), 1794626300001)}},
		{Ten: "prod-chuoi-sua-bien-cua-so", Buoc: []golden.MucOffline{luc(sua("SELLER", sp, `{"name":"Đúng biên"}`), 1794626300000), doc(sp)}},
		{Ten: "prod-chuoi-sua-rong-doc", Buoc: []golden.MucOffline{sua("SELLER", sp, `{}`), doc(sp)}},
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}

// RouteVoucher3f là 15 route voucher của lát 3f.
var RouteVoucher3f = []string{
	"GET /api/v1/vouchers",
	"GET /api/v1/vouchers/my",
	"GET /api/v1/vouchers/{code}",
	"POST /api/v1/vouchers/claim",
	"GET /api/v1/shops/{id}/vouchers",
	"POST /api/v1/dashboard/vouchers",
	"GET /api/v1/dashboard/vouchers",
	"PATCH /api/v1/dashboard/vouchers/{id}",
	"DELETE /api/v1/dashboard/vouchers/{id}",
	"GET /api/v1/dashboard/vouchers/{id}/stats",
	"POST /api/v1/admin/vouchers",
	"GET /api/v1/admin/vouchers",
	"PATCH /api/v1/admin/vouchers/{id}",
	"DELETE /api/v1/admin/vouchers/{id}",
	"GET /api/v1/admin/vouchers/{id}/audit",
}

// SoBienTheMuc3f: số dòng của voucher.muc.jsonl (scripts/probe/sinh-muc-3f.mjs).
const SoBienTheMuc3f = 455

// KichBan3f: biến thể một bước của voucher.muc.jsonl rồi chuỗi nhiều bước
// (id coupon mới do uuid_generate_v7 của DB sinh — bộ đếm tất định mỗi lượt
// nên "{id:N}" của ThayIDBuoc trỏ đúng coupon vừa tạo).
func KichBan3f(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteVoucher3f {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", file, r)
		}
	}
	if len(ds) != SoBienTheMuc3f || len(routes) != len(RouteVoucher3f) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc3f, len(RouteVoucher3f))
	}
	const ms = 1794625445678
	ct := "application/json"
	buoc := func(role, method, path, body string) golden.MucOffline {
		m := golden.MucOffline{Module: "voucher", Method: method, Path: "/api/v1" + path, Csrf: "co", MsDongHo: ms}
		if role != "" {
			r := role
			m.Auth = &r
		}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	user2 := func(m golden.MucOffline) golden.MucOffline {
		sub, sid := "5b2c0000-0000-7000-8000-000000049945", "off-user2"
		m.Sub, m.Sid = &sub, &sid
		return m
	}
	const (
		shopMoi = "01900000-0000-7000-8000-0000000e000b"
		shop20  = "01900000-0000-7000-8000-0000000e0003"
		plat10  = "01900000-0000-7000-8000-0000000e0001"
		k001    = "01900000-0000-7000-8000-0000000b0001"
		moi     = "{id:0}"
	)
	thanTao := `{"code":"CHUOI-1","type":"FIXED_AMOUNT","discountValue":"5000","usageLimit":2,"perUserLimit":1,` +
		`"startDate":"2026-11-01T00:00:00Z","endDate":"2026-11-30T00:00:00Z"}`
	thanTaoTrung := `{"code":"PLAT10","type":"FIXED_AMOUNT","discountValue":"5000","usageLimit":2,"perUserLimit":1,` +
		`"startDate":"2026-11-01T00:00:00Z","endDate":"2026-11-30T00:00:00Z"}`
	thanATao := `{"code":"CHUOI-A","kind":"DISCOUNT","type":"PERCENTAGE","discountValue":"3","usageLimit":0,"perUserLimit":1,` +
		`"startDate":"2026-11-01T00:00:00Z","endDate":"2026-12-30T00:00:00Z"}`
	thanATaoCo := `{"code":"CHUOI-B","kind":"SHIPPING","type":"FIXED_AMOUNT","discountValue":"3","usageLimit":0,"perUserLimit":1,` +
		`"startDate":"2026-11-01T00:00:00Z","endDate":"2026-12-30T00:00:00Z","campaignId":"` + k001 + `"}`
	thanATaoTran := `{"code":"CHUOI-C","kind":"DISCOUNT","type":"PERCENTAGE","discountValue":"99999999999999999","usageLimit":0,` +
		`"perUserLimit":1,"startDate":"2026-11-01T00:00:00Z","endDate":"2026-12-30T00:00:00Z"}`
	claim := func(code string) golden.MucOffline {
		return buoc("USER", "POST", "/vouchers/claim", `{"code":"`+code+`"}`)
	}
	stao := func(body string) golden.MucOffline { return buoc("SELLER", "POST", "/dashboard/vouchers", body) }
	atao := func(body string) golden.MucOffline { return buoc("ADMIN", "POST", "/admin/vouchers", body) }
	ssua := func(id, body string) golden.MucOffline {
		return buoc("SELLER", "PATCH", "/dashboard/vouchers/"+id, body)
	}
	sxoa := func(id string) golden.MucOffline { return buoc("SELLER", "DELETE", "/dashboard/vouchers/"+id, "") }
	stats := func(id string) golden.MucOffline {
		return buoc("SELLER", "GET", "/dashboard/vouchers/"+id+"/stats", "")
	}
	code := func(c string) golden.MucOffline { return buoc("USER", "GET", "/vouchers/"+c, "") }
	chuoi := []BienThe{
		{Ten: "vc-chuoi-tao-doc-claim-my-stats", Buoc: []golden.MucOffline{stao(thanTao), code("CHUOI-1"), claim("CHUOI-1"),
			buoc("USER", "GET", "/vouchers/my?status=usable", ""), stats(moi)}},
		{Ten: "vc-chuoi-tao-gia-han-list", Buoc: []golden.MucOffline{stao(thanTao),
			ssua(moi, `{"endDate":"2026-12-25T00:00:00Z","usageLimit":1}`), buoc("SELLER", "GET", "/dashboard/vouchers?limit=2", "")}},
		{Ten: "vc-chuoi-tao-xoa-doc-claim", Buoc: []golden.MucOffline{stao(thanTao), sxoa(moi), code("CHUOI-1"), claim("CHUOI-1")}},
		{Ten: "vc-chuoi-xoa-hai-lan", Buoc: []golden.MucOffline{sxoa(shopMoi), sxoa(shopMoi)}},
		{Ten: "vc-chuoi-xoa-roi-stats", Buoc: []golden.MucOffline{sxoa(shopMoi), stats(shopMoi)}},
		{Ten: "vc-chuoi-claim-hai-lan", Buoc: []golden.MucOffline{claim("SHIP15"), claim("SHIP15")}},
		{Ten: "vc-chuoi-claim-user2-stats", Buoc: []golden.MucOffline{user2(claim("SHOP20")), stats(shop20)}},
		{Ten: "vc-chuoi-admin-tao-co-campaign-list", Buoc: []golden.MucOffline{atao(thanATaoCo), buoc("ADMIN", "GET", "/admin/vouchers?kind=SHIPPING", "")}},
		{Ten: "vc-chuoi-admin-tao-sua-claim", Buoc: []golden.MucOffline{atao(thanATao),
			buoc("ADMIN", "PATCH", "/admin/vouchers/"+moi, `{"usageLimit":1,"isActive":true}`), claim("CHUOI-A"), user2(claim("CHUOI-A"))}},
		{Ten: "vc-chuoi-admin-tao-tat-claim", Buoc: []golden.MucOffline{atao(thanATao),
			buoc("ADMIN", "PATCH", "/admin/vouchers/"+moi, `{"isActive":false}`), claim("CHUOI-A")}},
		{Ten: "vc-chuoi-admin-tao-xoa-doc", Buoc: []golden.MucOffline{atao(thanATao),
			buoc("ADMIN", "DELETE", "/admin/vouchers/"+moi, ""), code("CHUOI-A"), buoc("ADMIN", "GET", "/admin/vouchers", "")}},
		{Ten: "vc-chuoi-sua-end-list-public", Buoc: []golden.MucOffline{ssua(shopMoi, `{"endDate":"2026-11-25T00:00:00Z"}`),
			buoc("USER", "GET", "/vouchers?limit=50", "")}},
		{Ten: "vc-chuoi-sua-null-van-doi-end", Buoc: []golden.MucOffline{ssua(shopMoi, `{"endDate":"2026-12-01T00:00:00Z","usageLimit":null}`),
			code("SHOPMOI")}},
		{Ten: "vc-chuoi-code-trung-roi-tao", Buoc: []golden.MucOffline{stao(thanTaoTrung), stao(thanTao)}},
		{Ten: "vc-chuoi-tran-roi-tao", Buoc: []golden.MucOffline{atao(thanATaoTran), atao(thanATao)}},
		{Ten: "vc-chuoi-axoa-khong-co-roi-tao", Buoc: []golden.MucOffline{
			buoc("ADMIN", "DELETE", "/admin/vouchers/01900000-0000-7000-8000-0000000effff", ""), atao(thanATao)}},
		{Ten: "vc-chuoi-asua-roi-audit", Buoc: []golden.MucOffline{buoc("ADMIN", "PATCH", "/admin/vouchers/"+plat10, `{"endDate":"2026-11-10T00:00:00Z"}`),
			claim("PLAT10"), user2(claim("PLAT10")), buoc("ADMIN", "GET", "/admin/vouchers/"+plat10+"/audit", "")}},
		{Ten: "vc-chuoi-list-trang-hai", Buoc: []golden.MucOffline{buoc("USER", "GET", "/vouchers?limit=2", ""),
			buoc("USER", "GET", "/vouchers?limit=2&cursor=01900000-0000-7000-8000-0000000e000a", "")}},
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}

// RouteReview3g là 11 route ghi review của lát 3g.
var RouteReview3g = []string{
	"POST /api/v1/reviews",
	"GET /api/v1/reviews/me",
	"DELETE /api/v1/reviews/{id}",
	"PATCH /api/v1/reviews/{id}",
	"POST /api/v1/reviews/{id}/reports",
	"POST /api/v1/reviews/{id}/votes",
	"DELETE /api/v1/reviews/{id}/votes",
	"GET /api/v1/seller/reviews",
	"PATCH /api/v1/seller/reviews/{id}/reply",
	"GET /api/v1/admin/reviews/queue",
	"PATCH /api/v1/admin/reviews/{id}/status",
}

// SoBienTheMuc3g: số dòng của review.muc.jsonl (scripts/probe/sinh-muc-3g.mjs).
const SoBienTheMuc3g = 300

// KichBan3g: biến thể một bước của review.muc.jsonl cộng chuỗi nhiều bước
// (idempotency: replay, nhả khoá khi lỗi; tạo → sửa → xoá; báo cáo đủ ngưỡng
// → hàng chờ → kiểm duyệt; vote bật/tắt; trả lời seller; rate limit 3/giờ).
func KichBan3g(file string) ([]BienThe, error) {
	ds, err := DocMuc(file)
	if err != nil {
		return nil, err
	}
	routes := map[string]bool{}
	for _, b := range ds {
		routes[b.Route] = true
	}
	for _, r := range RouteReview3g {
		if !routes[r] {
			return nil, fmt.Errorf("replaydiff: %s thiếu route %s", file, r)
		}
	}
	if len(ds) != SoBienTheMuc3g || len(routes) != len(RouteReview3g) {
		return nil, fmt.Errorf("replaydiff: %s có %d biến thể trên %d route, muốn %d trên %d",
			file, len(ds), len(routes), SoBienTheMuc3g, len(RouteReview3g))
	}
	const ms = 1794625445678
	ct := "application/json"
	buoc := func(role, method, path, body string) golden.MucOffline {
		m := golden.MucOffline{Module: "review", Method: method, Path: "/api/v1" + path, Csrf: "co", MsDongHo: ms}
		if role != "" {
			r := role
			m.Auth = &r
		}
		if body != "" {
			b := body
			m.ContentType, m.Body = &ct, &b
		}
		return m
	}
	idem := func(m golden.MucOffline, k string) golden.MucOffline {
		m.IdemKey = &k
		return m
	}
	phien := func(m golden.MucOffline, sub, sid string) golden.MucOffline {
		m.Sub, m.Sid = &sub, &sid
		return m
	}
	user2 := func(m golden.MucOffline) golden.MucOffline {
		return phien(m, "5b2c0000-0000-7000-8000-000000049945", "off-user2")
	}
	user3 := func(m golden.MucOffline) golden.MucOffline {
		return phien(m, "5b2c0000-0000-7000-8000-000000049942", "off-user3")
	}
	const (
		i1   = "01900000-0000-7000-8000-000000330001"
		i5   = "01900000-0000-7000-8000-000000330005"
		i10  = "01900000-0000-7000-8000-00000033000a"
		i11  = "01900000-0000-7000-8000-00000033000b"
		i12  = "01900000-0000-7000-8000-00000033000c"
		r01  = "01900000-0000-7000-8000-000000340001"
		r06  = "01900000-0000-7000-8000-000000340006"
		r07  = "01900000-0000-7000-8000-000000340007"
		r08  = "01900000-0000-7000-8000-000000340008"
		r10  = "01900000-0000-7000-8000-00000034000a"
		p1   = "01900000-0000-7000-8000-000000300001"
		moi  = "{id:0}"
		anh  = "http://minio.test:9000/flashsale/2026/11/01/b.png"
		phim = "http://minio.test:9000/flashsale/2026/11/01/v.mp4"
	)
	than := func(item string, them string) string {
		return `{"orderItemId":"` + item + `","rating":5` + them + `}`
	}
	tao := func(item, k string) golden.MucOffline {
		return idem(buoc("USER", "POST", "/reviews", than(item, "")), k)
	}
	sua := func(id, body string) golden.MucOffline { return buoc("USER", "PATCH", "/reviews/"+id, body) }
	me := buoc("USER", "GET", "/reviews/me", "")
	vote := func(id string) golden.MucOffline { return buoc("USER", "POST", "/reviews/"+id+"/votes", "") }
	bovote := func(id string) golden.MucOffline { return buoc("USER", "DELETE", "/reviews/"+id+"/votes", "") }
	bc := func(id string) golden.MucOffline {
		return buoc("USER", "POST", "/reviews/"+id+"/reports", `{"reason":"SPAM"}`)
	}
	kd := func(id, st string) golden.MucOffline {
		return buoc("ADMIN", "PATCH", "/admin/reviews/"+id+"/status", `{"status":"`+st+`"}`)
	}
	tl := func(id, s string) golden.MucOffline {
		return buoc("SELLER", "PATCH", "/seller/reviews/"+id+"/reply", `{"reply":"`+s+`"}`)
	}
	chuoi := []BienThe{
		{Ten: "rv-chuoi-tao-phat-lai-me", Buoc: []golden.MucOffline{tao(i1, "k-c1"), tao(i1, "k-c1"), me}},
		{Ten: "rv-chuoi-tao-sua-sua-me", Buoc: []golden.MucOffline{tao(i1, "k-c2"), sua(moi, `{"rating":3}`),
			sua(moi, `{"comment":"đéo ổn"}`), me}},
		{Ten: "rv-chuoi-tao-media-xoa-hai-lan-vote", Buoc: []golden.MucOffline{
			idem(buoc("USER", "POST", "/reviews", than(i10, `,"images":["`+anh+`"],"videoUrl":"`+phim+`"`)), "k-c3"),
			buoc("USER", "DELETE", "/reviews/"+moi, ""), buoc("USER", "DELETE", "/reviews/"+moi, ""), vote(moi)}},
		{Ten: "rv-chuoi-bao-cao-co-hang-cho-kiem-duyet", Buoc: []golden.MucOffline{bc(r10), vote(r10),
			buoc("ADMIN", "GET", "/admin/reviews/queue", ""), kd(r10, "PUBLISHED"), vote(r10)}},
		{Ten: "rv-chuoi-vote-vote-bo", Buoc: []golden.MucOffline{vote(r06), vote(r06),
			buoc("USER", "GET", "/products/"+p1+"/reviews?sort=helpful", ""), bovote(r06)}},
		{Ten: "rv-chuoi-tra-loi-hai-lan-me", Buoc: []golden.MucOffline{tl(r06, "Cảm ơn"), tl(r06, "Lần hai"),
			user2(me)}},
		{Ten: "rv-chuoi-an-tra-loi-sua", Buoc: []golden.MucOffline{kd(r06, "HIDDEN"), tl(r06, "x"),
			user2(sua(r06, `{"rating":1}`)), kd(r06, "HIDDEN")}},
		{Ten: "rv-chuoi-chiem-khoa-treo-phat-lai", Buoc: []golden.MucOffline{tao(i10, "k-treo"), tao(i10, "k-treo")}},
		{Ten: "rv-chuoi-than-mang-nha-khoa", Buoc: []golden.MucOffline{
			idem(buoc("USER", "POST", "/reviews", "[]"), "k-c4"), tao(i1, "k-c4")}},
		{Ten: "rv-chuoi-dto-loi-nha-khoa", Buoc: []golden.MucOffline{
			idem(buoc("USER", "POST", "/reviews", `{"orderItemId":"`+i1+`","rating":0}`), "k-c5"), tao(i1, "k-c5")}},
		{Ten: "rv-chuoi-loi-nghiep-vu-nha-khoa", Buoc: []golden.MucOffline{tao(i5, "k-c6"), tao(i5, "k-c6")}},
		{Ten: "rv-chuoi-rate-limit-3-gio", Buoc: []golden.MucOffline{tao(i1, "k-a"), tao(i10, "k-b"), tao(i12, "k-c"),
			tao(i1, "k-d")}},
		{Ten: "rv-chuoi-sua-idem-phat-lai", Buoc: []golden.MucOffline{idem(sua(r01, `{"rating":2}`), "k-p1"),
			idem(sua(r01, `{"rating":2}`), "k-p1"), me}},
		{Ten: "rv-chuoi-xoa-roi-tao-lai", Buoc: []golden.MucOffline{buoc("USER", "DELETE", "/reviews/"+r01, ""),
			tao(i11, "k-c7")}},
		{Ten: "rv-chuoi-bo-vote-vote-vote", Buoc: []golden.MucOffline{bovote(r07), vote(r07), vote(r07)}},
		{Ten: "rv-chuoi-duyet-vote-bao-cao", Buoc: []golden.MucOffline{kd(r08, "PUBLISHED"), vote(r08), bc(r08),
			user3(bc(r08))}},
		{Ten: "rv-chuoi-user3-bao-cao-r06", Buoc: []golden.MucOffline{user3(bc(r06)), kd(r06, "HIDDEN"), user3(vote(r06))}},
	}
	for i := range chuoi {
		last := chuoi[i].Buoc[len(chuoi[i].Buoc)-1]
		chuoi[i].Route = RouteCua(last.Method, last.Path)
	}
	return append(ds, chuoi...), nil
}
