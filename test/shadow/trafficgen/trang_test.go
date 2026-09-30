package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Cursor do trafficgen tự dựng phải trùng từng byte cursor mà NestJS phát cho
// cùng (id, createdAt). Giá trị kỳ vọng sinh bằng CHÍNH encodeCursor trong
// dist của NestJS (backend/dist/shared/utils/cursor.js, Node v24.15.0) với
// createdAt = new Date("2026-01-01T00:00:00.000Z"); decodeCursor của NestJS
// đọc lại đúng id.
func TestCursorTuDung_KhopNest(t *testing.T) {
	for _, tc := range []struct{ id, muon string }{
		{"5b1b0000-0000-7000-8000-000000007063",
			"eyJpZCI6IjViMWIwMDAwLTAwMDAtNzAwMC04MDAwLTAwMDAwMDAwNzA2MyIsImNyZWF0ZWRBdCI6IjIwMjYtMDEtMDFUMDA6MDA6MDAuMDAwWiJ9"},
		{"00000000-0000-7000-8000-000000000000",
			"eyJpZCI6IjAwMDAwMDAwLTAwMDAtNzAwMC04MDAwLTAwMDAwMDAwMDAwMCIsImNyZWF0ZWRBdCI6IjIwMjYtMDEtMDFUMDA6MDA6MDAuMDAwWiJ9"},
		{"khong-phai-uuid",
			"eyJpZCI6Imtob25nLXBoYWktdXVpZCIsImNyZWF0ZWRBdCI6IjIwMjYtMDEtMDFUMDA6MDA6MDAuMDAwWiJ9"},
	} {
		if got := cursorTuDung(tc.id); got != tc.muon {
			t.Errorf("cursorTuDung(%q) = %q, muốn %q", tc.id, got, tc.muon)
		}
	}
}

// docTrang chỉ đếm response 2xx có data.items là mảng khác rỗng, và chỉ lấy
// nextCursor từ response đó; mọi dạng khác cho (false, "").
func TestDocTrang(t *testing.T) {
	for _, tc := range []struct {
		ten     string
		status  int
		than    string
		coItems bool
		next    string
	}{
		{"trang có items và cursor", 200, `{"success":true,"data":{"items":[{"id":"a"}],"nextCursor":"eyJ"},"msg":"ok"}`, true, "eyJ"},
		{"trang cuối", 200, `{"success":true,"data":{"items":[{"id":"a"},{"id":"b"}],"nextCursor":null},"msg":"ok"}`, true, ""},
		{"trang rỗng", 200, `{"success":true,"data":{"items":[],"nextCursor":null},"msg":"ok"}`, false, ""},
		{"2xx khác 200", 201, `{"success":true,"data":{"items":[1],"nextCursor":"c"},"msg":"ok"}`, true, "c"},
		{"data rỗng (route không phải danh sách)", 200, `{"success":true,"data":{},"msg":"ok"}`, false, ""},
		{"data null", 200, `{"success":true,"data":null,"msg":"ok"}`, false, ""},
		{"lỗi 400", 400, `{"success":false,"data":null,"msg":"limit must not be greater than 50"}`, false, ""},
		{"500 lỡ có items", 500, `{"success":true,"data":{"items":[1],"nextCursor":"c"},"msg":"x"}`, false, ""},
		{"items không phải mảng", 200, `{"success":true,"data":{"items":{"a":1},"nextCursor":"c"},"msg":"ok"}`, false, ""},
		{"thân rỗng (HEAD)", 200, ``, false, ""},
		{"không phải JSON", 200, `<html>`, false, ""},
		{"vượt trần bị cắt", 200, `{"success":true,"data":{"items":["` + strings.Repeat("x", tranThanTrang) + `"],"nextCursor":"c"}}`, false, ""},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			coItems, next := docTrang(tc.status, strings.NewReader(tc.than))
			if coItems != tc.coItems || next != tc.next {
				t.Errorf("docTrang = (%v, %q), muốn (%v, %q)", coItems, next, tc.coItems, tc.next)
			}
		})
	}
}

// Hai con số DoD: "nối trang" chỉ tính lượt gửi nextCursor thật mà trang nhận
// về khác rỗng; ngưỡng 0 là không kiểm; thiếu ngưỡng nào thì lỗi nêu ngưỡng đó.
func TestDemThan_CongVaKiemNguong(t *testing.T) {
	var d demThan
	for _, kq := range []ketQua{
		{status: 200, coItems: true},
		{status: 200, coItems: true, noiTrang: true},
		{status: 200, noiTrang: true}, // gửi cursor thật nhưng trang rỗng: không tính nối trang
		{status: 200},
	} {
		d.cong(kq)
	}
	if d.coItems != 2 || d.noiTrang != 1 || d.guiCursor != 2 {
		t.Fatalf("demThan = %+v, muốn coItems 2, noiTrang 1, guiCursor 2", d)
	}
	if err := d.kiemNguong(0, 0); err != nil {
		t.Errorf("ngưỡng 0: %v", err)
	}
	if err := d.kiemNguong(2, 1); err != nil {
		t.Errorf("đúng bằng ngưỡng: %v", err)
	}
	err := d.kiemNguong(3, 2)
	if err == nil || !strings.Contains(err.Error(), "có items 2 < -min-co-items 3") ||
		!strings.Contains(err.Error(), "nối trang 1 < -min-noi-trang 2") {
		t.Errorf("thiếu cả hai ngưỡng: err = %v", err)
	}
	if maThoat(err) != 1 {
		t.Errorf("maThoat = %d, muốn 1", maThoat(err))
	}
}

// docSanPham chỉ đếm response 2xx có data.products là mảng khác rỗng; mọi dạng
// khác cho false (spec SP1 §13.A: "response có data.products khác rỗng").
func TestDocSanPham(t *testing.T) {
	for _, tc := range []struct {
		ten    string
		status int
		than   string
		muon   bool
	}{
		{"có products", 200, `{"success":true,"data":{"products":[{"productId":"p"}],"suggestions":[]},"msg":"ok"}`, true},
		{"products rỗng", 200, `{"success":true,"data":{"products":[],"suggestions":["x"]},"msg":"ok"}`, false},
		{"chỉ có suggestions", 200, `{"success":true,"data":{"suggestions":["x"]},"msg":"ok"}`, false},
		{"items thay products", 200, `{"success":true,"data":{"items":[1]},"msg":"ok"}`, false},
		{"products null", 200, `{"success":true,"data":{"products":null},"msg":"ok"}`, false},
		{"products không phải mảng", 200, `{"success":true,"data":{"products":{"a":1}},"msg":"ok"}`, false},
		{"data null (NB-027)", 200, `{"success":true,"data":null,"msg":"ok"}`, false},
		{"2xx khác 200", 204, `{"success":true,"data":{"products":[1]},"msg":"ok"}`, true},
		{"400", 400, `{"success":false,"data":null,"msg":"q must be longer than or equal to 2 characters"}`, false},
		{"500 lỡ có products", 500, `{"success":true,"data":{"products":[1]},"msg":"x"}`, false},
		{"thân rỗng (HEAD)", 200, ``, false},
		{"không phải JSON", 200, `<html>`, false},
		{"vượt trần bị cắt", 200, `{"success":true,"data":{"products":["` + strings.Repeat("x", tranThanTrang) + `"]}}`, false},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			if got := docSanPham(tc.status, strings.NewReader(tc.than)); got != tc.muon {
				t.Errorf("docSanPham = %v, muốn %v", got, tc.muon)
			}
		})
	}
}

// Con số "có products" chỉ cộng từ ketQua.coSanPham, không lẫn với có items;
// ngưỡng 0 là không kiểm; thiếu ngưỡng thì lỗi nêu ngưỡng, exit 1.
func TestDemThan_KiemNguongSanPham(t *testing.T) {
	var d demThan
	for _, kq := range []ketQua{{status: 200, coSanPham: true}, {status: 200, coSanPham: true}, {status: 200, coItems: true},
		{status: 200}} {
		d.cong(kq)
	}
	if d.coSanPham != 2 || d.coItems != 1 {
		t.Fatalf("demThan = %+v, muốn coSanPham 2, coItems 1", d)
	}
	if err := d.kiemNguongSanPham(0); err != nil {
		t.Errorf("ngưỡng 0: %v", err)
	}
	if err := d.kiemNguongSanPham(2); err != nil {
		t.Errorf("đúng bằng ngưỡng: %v", err)
	}
	err := d.kiemNguongSanPham(3)
	if err == nil || err.Error() != "dưới ngưỡng DoD của route suggest (spec SP1 §13.A): có products 2 < -min-co-products 3" ||
		maThoat(err) != 1 {
		t.Errorf("thiếu ngưỡng: err = %v", err)
	}
}

// khoaGia: khoá nối trang nhìn từ phía server — XFF, path thô, query gốc (bỏ
// cursor).
type khoaGia struct{ xff, path, query string }

// cursorPhat: một nextCursor server giả đã phát — cho ai (khoá) và trang sau
// bắt đầu ở đâu.
type cursorPhat struct {
	khoa  khoaGia
	viTri int
}

// nestTrangGia: NestJS giả cho route danh sách có cursor, dạng GET
// /api/v1/products/{productId}/reviews (spec SP1 §12.A, KS1c mảng reviews §2–§3):
//   - mỗi path có soItem[path] item; trang theo limit (mặc định 20) và cursor;
//     nextCursor khác null chỉ khi còn item sau trang (take limit+1 của Prisma);
//   - nextCursor là chuỗi mờ "trang-<n>", mỗi lần phát một chuỗi mới, nên server
//     biết chính xác cursor nào đã phát cho ai, cho khoá nào;
//   - cursor KHÔNG do server phát thì giải như decodeCursor của NestJS: không
//     giải được ⇒ trang 1; id trong moc (dòng có thật nhưng bị WHERE loại, kể
//     cả dạng "{uuid}" mà Postgres nhận) ⇒ nuốt một dòng (KS-R8); id khác
//     không phải UUID ⇒ 500 (22P02); id khác ⇒ [].
//
// Server tự đếm hai con số DoD để đối chiếu với dòng trafficgen in ra, và bắt
// hai lỗi nối trang: noiSai (cursor đã phát cho người/khoá khác, hoặc không
// phải cursor mới nhất của khoá) và boLo (khoá nối trang có cursor chờ mà
// request lại không mang cursor). Mỗi request chờ tre trước khi xử lý, để
// các request cùng khoá chồng lên nhau khi trafficgen bắn -rps rất cao: thiếu
// bước chờ request liền trước (boTrang.cho) thì test đỏ.
type nestTrangGia struct {
	tre      time.Duration
	mu       sync.Mutex
	soItem   map[string]int  // path thô ⇒ số item
	moc      map[string]bool // id cursor "có thật nhưng bị lọc" ⇒ nuốt một dòng
	queryNoi map[string]bool // query gốc của biến thể nối trang (để bắt boLo)

	demPhat int
	phat    map[string]cursorPhat
	choDung map[khoaGia]string // khoá ⇒ cursor mới nhất chưa dùng

	coItems, noiTrang, noiSai, boLo int
	yeuCau                          []string // "<method> <RequestURI>"
}

func taoNestTrangGia(soItem map[string]int, queryNoi ...string) *nestTrangGia {
	n := &nestTrangGia{tre: 5 * time.Millisecond, soItem: soItem, moc: map[string]bool{}, queryNoi: map[string]bool{},
		phat: map[string]cursorPhat{}, choDung: map[khoaGia]string{}}
	for _, q := range queryNoi {
		n.queryNoi[q] = true
	}
	return n
}

// mauUUIDLong: regex UUID lỏng (8-4-4-4-12 hex, không phân biệt hoa thường).
var mauUUIDLong = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// tachCursor tách tham số cursor (đã decode) khỏi query thô; phần còn lại giữ
// nguyên thứ tự là query gốc.
func tachCursor(raw string) (goc, cursor string, limit int) {
	limit = 20
	var giu []string
	for _, doan := range strings.Split(raw, "&") {
		if doan == "" {
			continue
		}
		k, v, _ := strings.Cut(doan, "=")
		switch k {
		case "cursor":
			cursor, _ = url.QueryUnescape(v)
			continue
		case "limit":
			if n, err := strconv.Atoi(v); err == nil {
				limit = n
			}
		}
		giu = append(giu, doan)
	}
	return strings.Join(giu, "&"), cursor, limit
}

func (n *nestTrangGia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	time.Sleep(n.tre)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.yeuCau = append(n.yeuCau, r.Method+" "+r.RequestURI)
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	goc, cursor, limit := tachCursor(r.URL.RawQuery)
	k := khoaGia{r.Header.Get("X-Forwarded-For"), r.URL.EscapedPath(), goc}
	tong := n.soItem[k.path]
	viTri, daPhat := 0, false
	if cursor != "" {
		p, ok := n.phat[cursor]
		switch {
		case ok:
			daPhat, viTri = true, p.viTri
			if p.khoa != k || n.choDung[k] != cursor {
				n.noiSai++
			}
		default:
			var c struct {
				ID        *string `json:"id"`
				CreatedAt *string `json:"createdAt"`
			}
			raw, _ := base64.RawURLEncoding.DecodeString(cursor)
			switch {
			case json.Unmarshal(raw, &c) != nil || c.ID == nil || c.CreatedAt == nil:
				viTri = 0 // không giải được ⇒ trang 1
			case n.moc[*c.ID]:
				viTri = 1
			case !mauUUIDLong.MatchString(*c.ID):
				vietLoi(w, http.StatusInternalServerError, "Internal server error")
				return
			default:
				viTri = tong
			}
		}
	} else if _, cho := n.choDung[k]; cho && n.queryNoi[goc] {
		n.boLo++
	}
	delete(n.choDung, k)

	viTri = min(viTri, tong)
	het := min(viTri+limit, tong)
	items := make([]string, 0, het-viTri)
	for j := viTri; j < het; j++ {
		items = append(items, fmt.Sprintf(`{"id":"item-%d"}`, j))
	}
	next := "null"
	if het < tong {
		n.demPhat++
		c := fmt.Sprintf("trang-%d", n.demPhat)
		n.phat[c] = cursorPhat{khoa: k, viTri: het}
		n.choDung[k] = c
		next = strconv.Quote(c)
	}
	if len(items) > 0 {
		n.coItems++
		if daPhat {
			n.noiTrang++
		}
	}
	vietEnvelope(w, http.StatusOK, fmt.Sprintf(`{"success":true,"data":{"items":[%s],"nextCursor":%s},"msg":"Thao tác thành công"}`,
		strings.Join(items, ","), next))
}

// kichBanTrangThu: kịch bản tối thiểu có đọc thân, 7 biến thể: hai biến thể
// nối trang KHÁC khoá trên cùng path 60 item (limit 7; sort helpful limit 9),
// một biến thể nối trang tới HẾT trang trên path 10 item (limit 7: trang 2 có
// nextCursor null, lượt sau lại là trang 1), trang 1 thường, HEAD, product
// rỗng, và cursor tự dựng trỏ id không tồn tại (trang rỗng).
const (
	pathTrangThu = "/api/v1/products/5b1b0000-0000-7000-8000-000000000209/reviews"
	pathNhoThu   = "/api/v1/products/5b1b0000-0000-7000-8000-000000000205/reviews"
	pathRongThu  = "/api/v1/products/019ea7e7-739f-752a-a731-eac04d3d484b/reviews"
)

var kichBanTrangThu = Scenario{
	Name: "thu-trang",
	Variants: []Variant{
		{Name: "noi-a", Method: http.MethodGet, Path: pathTrangThu, Query: "limit=7", NoiTrang: true},
		{Name: "trang1", Method: http.MethodGet, Path: pathTrangThu, DocThan: true},
		{Name: "noi-b", Method: http.MethodGet, Path: pathTrangThu, Query: "sort=helpful&limit=9", NoiTrang: true},
		{Name: "head", Method: http.MethodHead, Path: pathTrangThu},
		{Name: "noi-het", Method: http.MethodGet, Path: pathNhoThu, Query: "limit=7", NoiTrang: true},
		{Name: "rong", Method: http.MethodGet, Path: pathRongThu, DocThan: true},
		{Name: "khong-co", Method: http.MethodGet, Path: pathTrangThu,
			Query: "cursor=" + cursorTuDung("00000000-0000-7000-8000-000000000000"), DocThan: true},
	},
}

// nestTrangThu: NestJS giả cho kichBanTrangThu.
func nestTrangThu() *nestTrangGia {
	return taoNestTrangGia(map[string]int{pathTrangThu: 60, pathNhoThu: 10}, "limit=7", "sort=helpful&limit=9")
}

// Nối trang bắn thật qua NestJS giả, -rps rất cao (105 request trong khoảng
// 1 ms, mỗi response trễ 5 ms: request cùng khoá chồng lên nhau). 5 người
// dùng ảo trên chu kỳ 7 biến thể (nguyên tố cùng nhau) nên mỗi (người, biến
// thể) gặp nhau đúng 3 lần trong 105 request, và mọi người dùng ảo cùng dùng
// ba khoá nối trang. Chuỗi noi-a, noi-b: trang 1 (không đếm), trang 2, trang
// 3; chuỗi noi-het: trang 1, trang 2 (cuối, nextCursor null), rồi lại trang
// 1 ⇒ 5 người × (2 + 2 + 1) = 25 lượt nối trang. Có items = 15 trang1 + 15
// noi-a + 15 noi-b + 15 noi-het = 60. Server không thấy lần nào nối sai
// người, sai khoá, dùng lại cursor cũ, hay bỏ lỡ cursor đang chờ; dòng
// trafficgen in ra khớp đúng số server tự đếm.
func TestRun_DocThan_NoiTrangDungNguoiDungKhoa(t *testing.T) {
	dangKyKichBanThu(t, kichBanTrangThu)
	nest := nestTrangThu()
	srv := httptest.NewServer(nest)
	t.Cleanup(srv.Close)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-trang", N: 105, RPS: 100000, IPs: 5,
		MinCoItems: 60, MinNoiTrang: 25, Client: srv.Client(), Out: &out})
	nest.mu.Lock()
	defer nest.mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 105 || len(counts) != 1 {
		t.Errorf("counts = %v, muốn 200:105", counts)
	}
	if nest.coItems != 60 || nest.noiTrang != 25 {
		t.Errorf("server đếm có items %d, nối trang %d; muốn 60 và 25", nest.coItems, nest.noiTrang)
	}
	if nest.noiSai != 0 || nest.boLo != 0 {
		t.Errorf("nối sai %d lần, bỏ lỡ cursor đang chờ %d lần; muốn 0 và 0", nest.noiSai, nest.boLo)
	}
	muon := "trafficgen: có items 60, nối trang 25 (gửi nextCursor thật 25 lần)\n"
	if !strings.Contains(out.String(), muon) {
		t.Errorf("out thiếu dòng %q:\n%s", muon, out.String())
	}
	// Cursor nối vào CUỐI query gốc; biến thể không nối trang không bao giờ
	// mang cursor server phát.
	noi := 0
	for _, yc := range nest.yeuCau {
		_, sau, co := strings.Cut(yc, "cursor=trang-")
		switch {
		case !co:
		case strings.HasPrefix(yc, "GET "+pathTrangThu+"?limit=7&cursor=trang-"),
			strings.HasPrefix(yc, "GET "+pathTrangThu+"?sort=helpful&limit=9&cursor=trang-"),
			strings.HasPrefix(yc, "GET "+pathNhoThu+"?limit=7&cursor=trang-"):
			if _, err := strconv.Atoi(sau); err != nil {
				t.Errorf("cursor không nằm cuối query: %q", yc)
			}
			noi++
		default:
			t.Errorf("biến thể không nối trang mang cursor server phát: %q", yc)
		}
	}
	if noi != 25 {
		t.Errorf("%d request mang cursor server phát, muốn 25", noi)
	}
}

// Thiếu ngưỡng nào thì Run in đủ tổng kết rồi trả lỗi nêu ngưỡng đó; main exit
// 1 (spec §12.5: trafficgen exit 1 khi thiếu ngưỡng).
func TestRun_DocThan_DuoiNguong_Exit1(t *testing.T) {
	dangKyKichBanThu(t, kichBanTrangThu)
	for _, tc := range []struct {
		ten                     string
		minCoItems, minNoiTrang int
		loi                     string
	}{
		{"thiếu có items", 61, 25, "có items 60 < -min-co-items 61"},
		{"thiếu nối trang", 60, 26, "nối trang 25 < -min-noi-trang 26"},
	} {
		t.Run(tc.ten, func(t *testing.T) {
			nest := nestTrangThu()
			srv := httptest.NewServer(nest)
			t.Cleanup(srv.Close)
			var out strings.Builder
			_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "thu-trang", N: 105, RPS: 100000, IPs: 5,
				MinCoItems: tc.minCoItems, MinNoiTrang: tc.minNoiTrang, Client: srv.Client(), Out: &out})
			if err == nil || !strings.Contains(err.Error(), tc.loi) {
				t.Fatalf("err = %v, muốn chứa %q", err, tc.loi)
			}
			if maThoat(err) != 1 {
				t.Errorf("maThoat = %d, muốn 1", maThoat(err))
			}
			if !strings.Contains(out.String(), "trafficgen: có items 60, nối trang 25") {
				t.Errorf("out thiếu dòng hai con số:\n%s", out.String())
			}
		})
	}
}

// Kịch bản cũ không đọc thân: output không có dòng hai con số, và cờ ngưỡng
// với kịch bản đó là lỗi cấu hình (exit 2) trước khi gửi request nào — phiên
// shadow của route không phải danh sách không được "đạt ngưỡng" vô nghĩa.
func TestRun_KichBanKhongDocThan(t *testing.T) {
	var mu sync.Mutex
	soYeuCau := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		soYeuCau++
		mu.Unlock()
		vietEnvelope(w, http.StatusOK, `{"success":true,"data":{"items":[1],"nextCursor":"c"},"msg":"ok"}`)
	}))
	t.Cleanup(srv.Close)

	var out strings.Builder
	if _, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "categories-tree", N: 12, RPS: 1000, IPs: 2,
		Client: srv.Client(), Out: &out}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if strings.Contains(out.String(), "có items") {
		t.Errorf("kịch bản cũ in dòng hai con số:\n%s", out.String())
	}
	for _, sc := range catalog {
		if sc.docThan() {
			t.Errorf("kịch bản tĩnh %q có biến thể đọc thân", sc.Name)
		}
	}

	mu.Lock()
	truoc := soYeuCau
	mu.Unlock()
	for _, tc := range []struct{ minCoItems, minNoiTrang int }{{100, 0}, {0, 30}, {-1, 0}} {
		_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "categories-tree", N: 12, RPS: 1000, IPs: 2,
			MinCoItems: tc.minCoItems, MinNoiTrang: tc.minNoiTrang, Client: srv.Client(), Out: &out})
		if !errors.Is(err, errCauHinh) || maThoat(err) != 2 {
			t.Errorf("ngưỡng %+v: err = %v, muốn errCauHinh (exit 2)", tc, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if soYeuCau != truoc {
		t.Errorf("đã gửi %d request dù cấu hình sai", soYeuCau-truoc)
	}
}
