package main

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

// hashTB: hash Redis của một bucket (HMGET tokens updated). co = false khi key
// chưa có hoặc đã hết PEXPIRE.
type hashTB struct {
	co              bool
	tokens, updated float64
}

// luaTokenBucket chép từng dòng throttler/token-bucket.lua của Nest (KS1d Nn
// §2.3; spec SP1 §13.2), độc lập với bucketMoPhong của scheduler.go. now là
// mili giây (Nest truyền Date.now()). Trả allowed (0 hay 1), math.floor của
// tokens còn lại, resetMs và PEXPIRE (ms) như Lua.
func luaTokenBucket(h *hashTB, capacity, rate, cost, now float64) (allowed int, conLai, resetMs, pexpire float64) {
	tokens, updated := capacity, now // local tokens = tonumber(data[1]) or capacity; updated = … or now
	if h.co {
		tokens, updated = h.tokens, h.updated
	}
	elapsedSec := math.Max(0, (now-updated)/1000)
	tokens = math.Min(capacity, tokens+elapsedSec*rate)
	if tokens >= cost {
		tokens -= cost
		allowed = 1
	}
	*h = hashTB{co: true, tokens: tokens, updated: now} // HMSET key tokens … updated now
	pexpire = math.Ceil((capacity / rate) * 1000 * 2)
	if allowed == 0 {
		resetMs = math.Ceil(((cost - tokens) / rate) * 1000)
	}
	return allowed, math.Floor(tokens), resetMs, pexpire
}

// thamSoSpec: bảng tier anon của spec SP1 §13.2, gõ lại độc lập với
// bangTokenBucket: {capacity, rate}.
var thamSoSpec = map[string][2]float64{
	"search":  {60, 1},
	"suggest": {300, 5},
	"popular": {30, 0.5},
}

// thongDiep429: msg của 429 TokenBucket (throttler/throttler.exceptions.ts:11).
func thongDiep429(ten string, resetMs float64) string {
	return fmt.Sprintf("Rate limit exceeded for '%s'. Retry after %gs.", ten, math.Ceil(resetMs/1000))
}

// Bản chép Lua ra đúng hành vi Nest đã probe (KS1d Nn §2.2–2.5, Hd §1.2):
//   - popular: 32 GET liền nhau (mỗi 4 ms) ⇒ 1–30 cho qua, Remaining 29 xuống
//     0; 31 và 32 bị từ chối "Retry after 2s." (bucket còn 0,06 token);
//   - suggest: 300 cho qua rồi từ chối "Retry after 1s." (mini-app KS1d Sg);
//     search: 60 rồi "Retry after 1s.";
//   - popular còn ≥ 0,5 token thì "Retry after 1s." (Nn §2.5: "1s. hoặc 2s.");
//   - PEXPIRE 120 000 ms cho cả ba; bucket hết hạn thì lần sau đầy lại.
func TestLuaTokenBucket_KhopHanhViNest(t *testing.T) {
	var h hashTB
	sucChua, rate := thamSoSpec["popular"][0], thamSoSpec["popular"][1]
	for k := 0; k < 32; k++ {
		allowed, conLai, resetMs, pexpire := luaTokenBucket(&h, sucChua, rate, 1, 1_790_675_300_000+4*float64(k))
		switch {
		case k < 30:
			if allowed != 1 || conLai != float64(29-k) || resetMs != 0 {
				t.Errorf("popular lần %d: allowed %d, còn %g, resetMs %g; muốn 1, %d, 0", k+1, allowed, conLai, resetMs, 29-k)
			}
		default:
			if allowed != 0 || conLai != 0 || thongDiep429("popular", resetMs) != "Rate limit exceeded for 'popular'. Retry after 2s." {
				t.Errorf("popular lần %d: allowed %d, còn %g, %q", k+1, allowed, conLai, thongDiep429("popular", resetMs))
			}
		}
		if pexpire != 120000 {
			t.Fatalf("PEXPIRE popular = %g, muốn 120000", pexpire)
		}
	}
	if math.Abs(h.tokens-0.062) > 1e-9 {
		t.Errorf("popular sau 32 lần: tokens %v, muốn ≈ 0,062", h.tokens)
	}
	// Nạp thêm 1 100 ms: 0,062 + 0,55 = 0,612 < 1 ⇒ vẫn từ chối, nhưng 1s.
	if allowed, _, resetMs, _ := luaTokenBucket(&h, sucChua, rate, 1, h.updated+1100); allowed != 0 ||
		thongDiep429("popular", resetMs) != "Rate limit exceeded for 'popular'. Retry after 1s." {
		t.Errorf("popular còn 0,6 token: allowed %d, %q", allowed, thongDiep429("popular", resetMs))
	}

	for _, ten := range []string{"suggest", "search"} {
		var h hashTB
		sucChua, rate := thamSoSpec[ten][0], thamSoSpec[ten][1]
		for k := 0; k <= int(sucChua); k++ {
			allowed, _, resetMs, pexpire := luaTokenBucket(&h, sucChua, rate, 1, 1_790_675_300_000)
			if (allowed == 1) != (k < int(sucChua)) || pexpire != 120000 {
				t.Fatalf("%s lần %d: allowed %d, PEXPIRE %g", ten, k+1, allowed, pexpire)
			}
			if k == int(sucChua) && thongDiep429(ten, resetMs) != "Rate limit exceeded for '"+ten+"'. Retry after 1s." {
				t.Errorf("%s lần %d: %q", ten, k+1, thongDiep429(ten, resetMs))
			}
		}
	}

	// Hết PEXPIRE thì key mất: HMGET ra nil, bucket đầy lại.
	h = hashTB{}
	luaTokenBucket(&h, 30, 0.5, 1, 1000)
	h = hashTB{}
	if allowed, conLai, _, _ := luaTokenBucket(&h, 30, 0.5, 1, 1000+120000); allowed != 1 || conLai != 29 {
		t.Errorf("sau khi key hết hạn: allowed %d, còn %g; muốn 1, 29", allowed, conLai)
	}
}

// bucketMoPhong.tieu trên dãy thời điểm mong muốn tự dựng — dồn dập, nghỉ dài
// (lâu hơn capacity/rate, bucket đầy lại nhưng không vượt capacity), và lùi
// về quá khứ (path khác cùng bucket mà RateLimit đã lùi path trước): thời điểm
// trả về không giảm và không sớm hơn mong muốn; phát lại qua bản chép Lua thì
// luôn còn ≥ tbDuPhong token; và là thời điểm SỚM NHẤT — request nào bị lùi
// thì 1 ms trước đó Lua chưa có đủ 1 + tbDuPhong token.
func TestBucketMoPhong_KhopLua(t *testing.T) {
	ms := time.Millisecond
	var want []time.Duration
	for i := range 40 {
		want = append(want, time.Duration(i)*ms)
	}
	for range 40 {
		want = append(want, 1000*time.Second)
	}
	want = append(want, 500*time.Second, 10*time.Second, 1001*time.Second, 1001*time.Second)
	for ten, spec := range thamSoSpec {
		b, ts := &bucketMoPhong{}, bangTokenBucket[ten]
		var h hashTB
		var truoc time.Duration
		for i, w := range want {
			at := b.tieu(ts, w)
			if at < w || at < truoc {
				t.Fatalf("%s request %d: tieu(%v) = %v, trước đó %v — không được sớm hơn mong muốn hay lần trước",
					ten, i, w, at, truoc)
			}
			if at > max(w, truoc) && h.co {
				nowTruoc := float64(at-ms) / float64(ms)
				if co := math.Min(spec[0], h.tokens+math.Max(0, (nowTruoc-h.updated)/1000)*spec[1]); co >= 1+tbDuPhong {
					t.Errorf("%s request %d: lùi tới %v dù 1 ms trước đó Lua đã có %.4f token", ten, i, at, co)
				}
			}
			if allowed, _, _, _ := luaTokenBucket(&h, spec[0], spec[1], 1, float64(at)/float64(ms)); allowed != 1 ||
				h.tokens < tbDuPhong-1e-9 {
				t.Fatalf("%s request %d lúc %v: allowed %d, còn %.6f token", ten, i, at, allowed, h.tokens)
			}
			truoc = at
		}
	}
}

// bangTokenBucket trùng bảng của spec §13.2, và capacity nào cũng đủ chừa
// tbDuPhong token.
func TestBangTokenBucket_KhopSpec(t *testing.T) {
	if len(bangTokenBucket) != len(thamSoSpec) {
		t.Fatalf("bangTokenBucket có %d bucket, spec có %d", len(bangTokenBucket), len(thamSoSpec))
	}
	for ten, ts := range bangTokenBucket {
		spec, co := thamSoSpec[ten]
		if !co || ts.capacity != spec[0] || ts.rate != spec[1] {
			t.Errorf("bucket %q: capacity %g rate %g, spec %v", ten, ts.capacity, ts.rate, spec)
		}
		if ts.capacity < 1+tbDuPhong {
			t.Errorf("bucket %q: capacity %g < 1 + tbDuPhong", ten, ts.capacity)
		}
	}
	if tbDuPhong < 2 {
		t.Errorf("tbDuPhong = %d, spec §13.2 đòi chừa ≥ 2 token", tbDuPhong)
	}
}

// tenBucket: ba route search, không phân biệt hoa thường, một "/" cuối;
// method, query và header không đổi gì. %FF, segment rỗng, %00, route khác
// thì không tiêu token.
func TestTenBucket(t *testing.T) {
	for _, tc := range []struct{ path, muon string }{
		{"/api/v1/search", "search"},
		{"/api/v1/search/", "search"},
		{"/API/V1/SEARCH", "search"},
		{"/api/v1/search/suggest", "suggest"},
		{"/api/v1/search/suggest/", "suggest"},
		{"/api/v1/Search/Suggest", "suggest"},
		{"/api/v1/search/popular", "popular"},
		{"/api/v1/SEARCH/POPULAR/", "popular"},
		{"/api/v1/search/popular/%FF", ""},
		{"/api/v1/search/suggest/%FF", ""},
		{"/api/v1/search/%FF", ""},
		{"/api/v1/search//popular", ""},
		{"/api/v1/search/popular//", ""},
		{"/api/v1/search/popular%00", ""},
		{"/api/v1/search/suggestx", ""},
		{"/api/v1/products", ""},
		{"/api/v1/categories/tree", ""},
	} {
		for _, v := range []Variant{
			{Method: http.MethodGet, Path: tc.path},
			{Method: http.MethodHead, Path: tc.path, Query: "q=a"},
			{Method: http.MethodGet, Path: tc.path, Query: "x=1", Header: http.Header{"Authorization": []string{"Bearer rac"}}},
		} {
			if got := tenBucket(v); got != tc.muon {
				t.Errorf("tenBucket(%s %s?%s) = %q, muốn %q", v.Method, v.Path, v.Query, got, tc.muon)
			}
		}
	}
}

// bucketTheoSpec: tên bucket tính lại từ path, độc lập với tenBucket: bỏ một
// "/" cuối, tách segment, so từng segment không phân biệt hoa thường.
func bucketTheoSpec(path string) string {
	seg := strings.Split(strings.TrimPrefix(strings.TrimSuffix(path, "/"), "/"), "/")
	la := func(muon ...string) bool {
		if len(seg) != len(muon) {
			return false
		}
		for i := range muon {
			if !strings.EqualFold(seg[i], muon[i]) {
				return false
			}
		}
		return true
	}
	switch {
	case la("api", "v1", "search"):
		return "search"
	case la("api", "v1", "search", "suggest"):
		return "suggest"
	case la("api", "v1", "search", "popular"):
		return "popular"
	}
	return ""
}

// kiemKhongVuotTokenBucket phát lại lịch qua bản chép Lua (luaTokenBucket),
// theo từng bucket (tên, IP) và theo thứ tự thời gian như server thấy, độc
// lập với bucketMoPhong. Hai lượt: now là mili giây thực (từ ns) thì trước
// mỗi request bucket phải còn ≥ 1 + tbDuPhong token; now cắt về mili giây
// nguyên như Date.now() thì không request nào bị từ chối.
func kiemKhongVuotTokenBucket(t *testing.T, reqs []ScheduledRequest) {
	t.Helper()
	type khoa struct{ ten, ip string }
	theoKhoa := map[khoa][]time.Duration{}
	for _, r := range reqs {
		if ten := bucketTheoSpec(r.Variant.Path); ten != "" {
			k := khoa{ten, r.IP}
			theoKhoa[k] = append(theoKhoa[k], r.At)
		}
	}
	for k, ds := range theoKhoa {
		sort.SliceStable(ds, func(i, j int) bool { return ds[i] < ds[j] })
		sucChua, rate := thamSoSpec[k.ten][0], thamSoSpec[k.ten][1]
		var thuc, catMs hashTB
		for i, at := range ds {
			now := float64(at) / float64(time.Millisecond)
			for _, h := range []*hashTB{&thuc, &catMs} {
				if h.co && now-h.updated >= math.Ceil(sucChua/rate*1000*2) {
					*h = hashTB{} // hết PEXPIRE
				}
			}
			if allowed, _, _, _ := luaTokenBucket(&thuc, sucChua, rate, 1, now); allowed != 1 || thuc.tokens < tbDuPhong-1e-9 {
				t.Fatalf("bucket %s:%s, request thứ %d lúc %v: allowed %d, còn %.6f token (muốn ≥ %d)",
					k.ten, k.ip, i+1, at, allowed, thuc.tokens, tbDuPhong)
			}
			if allowed, _, resetMs, _ := luaTokenBucket(&catMs, sucChua, rate, 1, math.Floor(now)); allowed != 1 {
				t.Fatalf("bucket %s:%s, request thứ %d lúc %v (ms nguyên): %s", k.ten, k.ip, i+1, at, thongDiep429(k.ten, resetMs))
			}
		}
	}
}

// kichBanTBThu: mọi dạng path của ba route search mà trafficgen có thể bắn —
// GET, HEAD, "/" cuối, viết hoa, 400 validation, Bearer rác — cùng hai dạng
// không tiêu token (%FF và segment rỗng).
var kichBanTBThu = Scenario{
	Name: "thu-tb",
	Variants: []Variant{
		{Name: "search", Method: http.MethodGet, Path: "/api/v1/search", Query: "q=so"},
		{Name: "suggest", Method: http.MethodGet, Path: "/api/v1/search/suggest", Query: "q=so"},
		{Name: "suggest-head", Method: http.MethodHead, Path: "/api/v1/search/suggest", Query: "q=so"},
		{Name: "suggest-gach-cuoi", Method: http.MethodGet, Path: "/api/v1/search/suggest/", Query: "q=so"},
		{Name: "suggest-hoa", Method: http.MethodGet, Path: "/api/v1/Search/Suggest", Query: "q=so"},
		{Name: "suggest-400", Method: http.MethodGet, Path: "/api/v1/search/suggest", Query: "q=a"},
		{Name: "popular", Method: http.MethodGet, Path: "/api/v1/search/popular"},
		{Name: "popular-bearer", Method: http.MethodGet, Path: "/api/v1/search/popular",
			Header: http.Header{"Authorization": []string{"Bearer rac"}}},
		{Name: "popular-ff", Method: http.MethodGet, Path: "/api/v1/search/popular/%FF"},
		{Name: "popular-rong", Method: http.MethodGet, Path: "/api/v1/search//popular"},
	},
}

// kichBanMotPath: kịch bản một biến thể GET trên path cho trước. Tên thay "/"
// bằng "." để tên subtest không tách tầng.
func kichBanMotPath(path string) Scenario {
	return Scenario{Name: "mot-path" + strings.ReplaceAll(path, "/", "."),
		Variants: []Variant{{Name: "get", Method: http.MethodGet, Path: path}}}
}

// Bộ lập lịch không vượt TokenBucket lẫn RateLimit (spec §13.2): bảng ca gồm
// tham số khắc nghiệt (1 IP, rps rất cao, bucket popular chỉ nạp 0,5 token/s)
// và tham số runbook; mỗi lịch phát lại qua bản chép Lua và qua phép quét cửa
// sổ 60 s độc lập.
func TestSchedule_KhongVuotTokenBucket(t *testing.T) {
	for _, tc := range []struct {
		sc          Scenario
		n, rps, ips int
	}{
		{kichBanTBThu, 3000, 1000, 1},
		{kichBanTBThu, 3000, 1000, 3},
		{kichBanTBThu, 300, 3, 20},
		{kichBanMotPath("/api/v1/search/popular"), 200, 1000, 1},
		{kichBanMotPath("/api/v1/search"), 500, 1000, 2},
		{kichBanMotPath("/api/v1/search/suggest"), 1000, 1000, 1},
	} {
		t.Run(fmt.Sprintf("%s/n%d/rps%d/ips%d", tc.sc.Name, tc.n, tc.rps, tc.ips), func(t *testing.T) {
			reqs := Schedule(tc.sc, tc.n, tc.rps, tc.ips, nil)
			kiemKhongVuotTokenBucket(t, reqs)
			kiemKhongVuotNhip(t, reqs, nil)
		})
	}
}

// Bucket popular (30 token, 0,5 token/s), một IP, 1000 rps: đúng 28 request
// đầu đi đúng giờ (30 − tbDuPhong), request thứ 29 phải chờ bucket nạp lại
// gần 2 giây, và từ đó mỗi request cách nhau khoảng 2 giây (1 token / 0,5).
// Viết hoa và "/" cuối vẫn là bucket popular.
func TestSchedule_TokenBucket_Chua2TokenDuPhong(t *testing.T) {
	for _, path := range []string{"/api/v1/search/popular", "/api/v1/Search/Popular/"} {
		reqs := Schedule(kichBanMotPath(path), 40, 1000, 1, nil)
		for i, r := range reqs {
			want := time.Duration(i) * time.Millisecond
			switch {
			case i < 28 && r.At != want:
				t.Errorf("%s request %d: At = %v, muốn đúng %v (bucket còn đủ token)", path, i, r.At, want)
			case i >= 28 && r.At <= want:
				t.Errorf("%s request %d: At = %v, phải bị lùi (bucket còn dưới %d token)", path, i, r.At, 1+tbDuPhong)
			case i > 28 && (r.At-reqs[i-1].At < 1999*time.Millisecond || r.At-reqs[i-1].At > 2001*time.Millisecond):
				t.Errorf("%s request %d: cách request trước %v, muốn ≈ 2s", path, i, r.At-reqs[i-1].At)
			}
		}
		if reqs[28].At < 1970*time.Millisecond || reqs[28].At > 2010*time.Millisecond {
			t.Errorf("%s request 29: At = %v, muốn ≈ 2s", path, reqs[28].At)
		}
	}
}

// %FF ở path (400 decode) và segment rỗng (404) không tiêu token: lịch chỉ
// chịu RateLimit (100 / 60 s mỗi path) — 250 request một IP ⇒ đúng 150 bị lùi
// quá 60 s, như mọi path không phải search.
func TestSchedule_TokenBucket_PathKhongKhopKhongTieu(t *testing.T) {
	for _, path := range []string{"/api/v1/search/popular/%FF", "/api/v1/search//popular", "/api/v1/search/suggest/%FF"} {
		reqs := Schedule(kichBanMotPath(path), 250, 1000, 1, nil)
		lui := 0
		for i, r := range reqs {
			if r.At >= rateLimitWindow {
				lui++
			} else if want := time.Duration(i) * time.Millisecond; r.At != want {
				t.Errorf("%s request %d: At = %v, muốn đúng %v", path, i, r.At, want)
			}
		}
		if lui != 150 {
			t.Errorf("%s: %d request bị lùi quá 60s, muốn 150 (chỉ RateLimit)", path, lui)
		}
	}
}

// Tham số runbook (-ips 20; -rps 3 cho suggest, 2 cho popular và search,
// spec §13.2): mỗi IP ≤ 0,15 request/s, dưới mọi rate, nên TokenBucket không
// làm chậm request nào — thời điểm bắn đúng i/rps.
func TestSchedule_TokenBucket_ThamSoRunbookKhongLamCham(t *testing.T) {
	for _, rps := range []int{2, 3} {
		for i, r := range Schedule(kichBanTBThu, 300, rps, 20, nil) {
			if want := time.Duration(float64(i) / float64(rps) * float64(time.Second)); r.At != want {
				t.Fatalf("-rps %d request %d: At = %v, muốn đúng %v", rps, i, r.At, want)
			}
		}
	}
}
