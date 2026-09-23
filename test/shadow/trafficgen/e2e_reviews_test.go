package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// nestReviewsGia bọc nestTrangGia (trang_test.go) bằng các luật đứng TRƯỚC
// service của route reviews ở NestJS (spec SP1 §12.A, KS1c mảng reviews §1,
// §4), theo đúng thứ tự: decode segment ("%FF" ⇒ 400), validate query (key
// lạ, cursor lặp, limit/rating/sort sai ⇒ 400), rồi mới tới UUID của path ⇒
// 400. Chỉ phân biệt status, không tái hiện msg[0].
func nestReviewsGia(n *nestTrangGia) http.Handler {
	hopLe := map[string]bool{"rating": true, "hasMedia": true, "hasReply": true, "sort": true, "cursor": true, "limit": true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seg, _, _ := strings.Cut(strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1/products/"), "/")
		if seg == "%FF" {
			vietLoi(w, http.StatusBadRequest, "Failed to decode param '%FF'")
			return
		}
		dem := map[string]int{}
		for _, doan := range strings.Split(r.URL.RawQuery, "&") {
			if doan == "" {
				continue
			}
			k, v, _ := strings.Cut(doan, "=")
			dem[k]++
			so, loiSo := strconv.Atoi(v)
			switch {
			case !hopLe[k], dem[k] > 1,
				k == "limit" && (loiSo != nil || so < 1 || so > 50),
				k == "rating" && (loiSo != nil || so < 1 || so > 5),
				k == "sort" && !slices.Contains(sortReviews, v):
				vietLoi(w, http.StatusBadRequest, "query sai: "+doan)
				return
			}
		}
		if !mauUUIDLong.MatchString(seg) {
			vietLoi(w, http.StatusBadRequest, "Validation failed (uuid is expected)")
			return
		}
		n.ServeHTTP(w, r)
	})
}

// Kịch bản products-reviews bắn thật qua NestJS giả, -rps rất cao (280
// request trong khoảng 3 ms, mỗi response trễ 5 ms: request cùng khoá chồng
// lên nhau). 7 người dùng ảo trên chu kỳ 20 (nguyên tố cùng nhau): mỗi
// (người, slot) gặp nhau đúng 2 lần trong 280 request, và mọi người dùng ảo
// cùng dùng 5 khoá nối trang của …0209. Mỗi chuỗi: trang 1 (không đếm) rồi
// trang 2 ⇒ 7 × 5 = 35 lượt nối trang. Kiểm: status theo chu kỳ (17 slot 2xx, 2 slot 400, 1 slot
// 500); hai con số trafficgen in ra khớp đúng số server tự đếm và đạt ngưỡng
// truyền vào; không lần nào nối sai người, sai khoá, dùng cursor cũ hay bỏ
// lỡ cursor đang chờ; request-line đúng dạng từng kiểu.
func TestRun_ProductsReviews_QuaNestGia(t *testing.T) {
	d := docDuLieuMau(t)
	p209, p205 := d.Seed.Reviews.Products[0], d.Seed.Reviews.Products[1]
	soItem := map[string]int{}
	for id, so := range map[string]int{p209: 60, p205: 2} {
		soItem[pathReviews(id)] = so
		soItem[pathReviews(id)+"/"] = so
		soItem[pathReviews(strings.ToUpper(id))] = so
	}
	var queryNoi []string
	for _, q := range queryNoiTrang {
		queryNoi = append(queryNoi, q)
	}
	nest := taoNestTrangGia(soItem, queryNoi...)
	for _, id := range d.Seed.Reviews.Cursors {
		nest.moc[id] = true
	}
	srv := httptest.NewServer(nestReviewsGia(nest))
	t.Cleanup(srv.Close)

	var out strings.Builder
	counts, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-reviews", N: 280, RPS: 100000, IPs: 7,
		Data: d, MinCoItems: 100, MinNoiTrang: 35, Client: srv.Client(), Out: &out})
	nest.mu.Lock()
	defer nest.mu.Unlock()
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out.String())
	}
	if counts[200] != 238 || counts[400] != 28 || counts[500] != 14 || len(counts) != 3 {
		t.Errorf("counts = %v, muốn 200:238 400:28 500:14", counts)
	}
	if nest.noiTrang != 35 || nest.noiSai != 0 || nest.boLo != 0 {
		t.Errorf("server đếm nối trang %d, nối sai %d, bỏ lỡ %d; muốn 35, 0, 0", nest.noiTrang, nest.noiSai, nest.boLo)
	}
	muon := "trafficgen: có items " + strconv.Itoa(nest.coItems) + ", nối trang 35 (gửi nextCursor thật 35 lần)\n"
	if !strings.Contains(out.String(), muon) {
		t.Errorf("out thiếu dòng %q:\n%s", muon, out.String())
	}

	thay := map[string]bool{}
	for _, yc := range nest.yeuCau {
		thay[yc] = true
	}
	for _, muon := range []string{
		"GET " + pathReviews(p209),
		"GET " + pathReviews(p205),
		"HEAD " + pathReviews(p209),
		"GET " + pathReviews(p205) + "/",
		"GET " + pathReviews(strings.ToUpper(p209)),
		"GET " + pathReviews(d.Reviews.Products[0]),
		"GET " + pathReviews(p209) + "?sort=helpful",
		"GET " + pathReviews(p209) + "?hasMedia=false",
		"GET " + pathReviews(p209) + "?limit=7",
		"GET " + pathReviews(p209) + "?sort=helpful&cursor=" + cursorTuDung(d.Seed.Reviews.Cursors[0]),
		"GET " + pathReviews(p209) + "?cursor=" + cursorTuDung(idRac),
	} {
		if !thay[muon] {
			t.Errorf("NestJS giả không nhận %q", muon)
		}
	}
	for _, yc := range nest.yeuCau {
		if strings.HasPrefix(yc, "GET "+pathReviews(p209)+"?limit=7&cursor=trang-") {
			return
		}
	}
	t.Error("không có request nối trang nào của noi-recent mang nextCursor server phát")
}

// Seed lát 1c chưa nạp (nhóm seed.reviews rỗng — đúng output của
// trafficgen-data.sh lúc đó) thì Run từ chối trước khi bắn.
func TestRun_ProductsReviews_ChuaSeed_TuChoi(t *testing.T) {
	d := docDuLieuMau(t)
	ban := *d
	ban.Seed.Reviews = NhomSeedReviews{}
	nest := taoNestTrangGia(nil)
	srv := httptest.NewServer(nest)
	t.Cleanup(srv.Close)

	var out strings.Builder
	_, err := Run(context.Background(), ThamSo{Proxy: srv.URL, Route: "products-reviews", N: 20, RPS: 1000, IPs: 2,
		Data: &ban, MinCoItems: 100, MinNoiTrang: 30, Client: srv.Client(), Out: &out})
	if err == nil || !strings.Contains(err.Error(), "seed-sp1b.sql") {
		t.Fatalf("err = %v, muốn lỗi chỉ tới scripts/seed-sp1b.sql", err)
	}
	nest.mu.Lock()
	defer nest.mu.Unlock()
	if len(nest.yeuCau) != 0 {
		t.Errorf("đã bắn %d request dù seed chưa nạp", len(nest.yeuCau))
	}
}
