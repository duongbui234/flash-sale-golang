package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// rateLimitMax và rateLimitWindow khớp mặc định RATE_LIMIT_MAX/
// RATE_LIMIT_WINDOW_MS phía Go và Nest (spec §7.3, §7.6: cả hai cùng đọc
// hai biến môi trường này, và SP1 không có route nào override). trafficgen
// đứng NGOÀI cả hai backend và chỉ dùng thư viện chuẩn (không đọc
// internal/platform/config), nên chép cứng đúng giá trị mặc định ở đây.
const (
	rateLimitMax    = 100
	rateLimitWindow = 60 * time.Second
)

// thamSoTB: tham số một TokenBucket — capacity (token) và rate (token mỗi
// giây).
type thamSoTB struct {
	capacity float64
	rate     float64
}

// bangTokenBucket: tier anon của ba bucket search (spec SP1 §13.2;
// throttler/throttler.config.ts:25-38 của Nest). Ba route search công khai
// nên luôn dùng tier anon, kể cả khi request có Bearer. Như rateLimitMax,
// trafficgen chép cứng mặc định: dev không đặt env THROTTLER_* nào.
var bangTokenBucket = map[string]thamSoTB{
	"search":  {capacity: 60, rate: 1},
	"suggest": {capacity: 300, rate: 5},
	"popular": {capacity: 30, rate: 0.5},
}

// tbDuPhong: số token Schedule chừa lại trong bucket sau mỗi request (spec
// §13.2: "chừa ≥ 2 token dự phòng"). Đệm cho độ lệch giữa lịch và lúc server
// thật sự thấy request: goroutine, mạng, đồng hồ mili giây của Lua.
const tbDuPhong = 2

// tenBucket trả tên TokenBucket mà request của v tiêu, "" nếu không tiêu
// (spec §13.2). Nest khớp route không phân biệt hoa thường và nhận một "/"
// cuối, nên /api/v1/Search/Suggest và /api/v1/search/suggest/ vẫn tiêu bucket
// suggest; method (GET, HEAD), query (kể cả query làm 400 validation) và
// Bearer rác không đổi gì: guard chạy trước pipe, route công khai. Path có
// %FF (400 decode, trước mọi guard) hay segment rỗng (404) thì không khớp
// route nào, không tiêu token.
func tenBucket(v Variant) string {
	switch strings.ToLower(strings.TrimSuffix(v.Path, "/")) {
	case "/api/v1/search":
		return "search"
	case "/api/v1/search/suggest":
		return "suggest"
	case "/api/v1/search/popular":
		return "popular"
	}
	return ""
}

// khoaTB: khoá một bucket phía server, tb:<tên>:<subject>. Subject của route
// công khai luôn là IP (Nest: req.user?.id ?? req.ip, mà route @Public không
// gán req.user), nên là XFF của người dùng ảo.
type khoaTB struct {
	ten string
	ip  string
}

// bucketMoPhong: trạng thái một bucket theo đúng token_bucket.lua — tokens
// thực và thời điểm lần gọi trước. Bucket chưa có thì đầy (HMGET ra nil ⇒
// capacity).
type bucketMoPhong struct {
	co      bool
	tokens  float64
	updated time.Duration
}

// nap: số token của b tại thời điểm at ≥ b.updated, như Lua: cộng
// elapsed × rate rồi chặn ở capacity.
func (b *bucketMoPhong) nap(ts thamSoTB, at time.Duration) float64 {
	return math.Min(ts.capacity, b.tokens+(at-b.updated).Seconds()*ts.rate)
}

// tieu trả thời điểm sớm nhất ≥ at mà bucket có ít nhất 1 + tbDuPhong token,
// rồi trừ 1 token tại đó như Lua. Thời điểm trả về không bao giờ nhỏ hơn lần
// gọi trước của cùng bucket, nên thứ tự Lua thấy trùng thứ tự lập lịch.
func (b *bucketMoPhong) tieu(ts thamSoTB, at time.Duration) time.Duration {
	if !b.co {
		b.co, b.tokens, b.updated = true, ts.capacity, at
	}
	if at < b.updated {
		at = b.updated
	}
	can := math.Min(ts.capacity, 1+tbDuPhong)
	if thieu := can - b.nap(ts, at); thieu > 0 {
		at += time.Duration(math.Ceil(thieu / ts.rate * float64(time.Second)))
	}
	// Làm tròn số thực có thể thiếu một chút ở biên: nhích từng micro giây
	// (rate ≥ 0,5 ⇒ mỗi bước ≥ 5·10⁻⁷ token, vượt xa sai số).
	for b.nap(ts, at) < can {
		at += time.Microsecond
	}
	b.tokens, b.updated = b.nap(ts, at)-1, at
	return at
}

// ScheduledRequest là một request đã có đủ thời điểm bắn (tương đối kể từ
// lúc trafficgen bắt đầu chạy) và người dùng ảo phụ trách nó: Nguoi là chỉ số
// (0-based) của người đó, IP là XFF cố định của họ (= ipForIndex(Nguoi)).
type ScheduledRequest struct {
	At      time.Duration
	Nguoi   int
	IP      string
	Variant Variant
}

// ipForIndex sinh XFF tất định 10.<a>.<b>.<c> cho người dùng ảo thứ idx
// (0-based, HOP-DONG task 18: "mỗi người dùng ảo có một X-Forwarded-For cố
// định, sinh tất định từ chỉ số"). idx tách thành 3 byte cơ số 256 — đủ cho
// hàng chục nghìn người dùng ảo, nhiều hơn bất kỳ phiên shadow nào cần.
func ipForIndex(idx int) string {
	a := (idx >> 16) & 0xFF
	b := (idx >> 8) & 0xFF
	c := idx & 0xFF
	return fmt.Sprintf("10.%d.%d.%d", a, b, c)
}

// rateKey là khoá dùng để đếm nhịp trong Schedule — khớp CHÍNH XÁC key rate
// limit phía server (spec §7.3, KS1b mảng golden JWT §1.6 ý 6, đã probe):
// `rate_limit:<subject>:<path thô>`, path KHÔNG kèm query, HEAD chung key với
// GET, dấu "/" cuối là key riêng. Subject là userId (= sub của access token)
// ở route JWT, là IP ở route public — kể cả khi request public có kèm token.
type rateKey struct {
	subject string
	path    string
}

// subjectCua trả subject rate limit của một request: sub của người dùng ảo
// nếu biến thể mang token (Auth) và người đó có sub, ngược lại là IP. Người
// dùng ảo chưa có sub thì request đi không token ⇒ 401, server không ZADD;
// đếm theo IP khi đó chỉ chặt hơn mức cần.
func subjectCua(v Variant, nguoi int, ip string, subs []string) string {
	if v.Auth && nguoi < len(subs) && subs[nguoi] != "" {
		return subs[nguoi]
	}
	return ip
}

// Schedule là hàm THUẦN nhận (scenario, n, rps, ips, subs) và trả danh sách
// request có thời điểm tương đối — không đọc đồng hồ hệ thống hay trạng thái
// ngoài, nên cùng tham số luôn ra cùng kết quả (HOP-DONG task 18: "hàm
// thuần... nhờ vậy unit test kiểm được"). subs[i] là sub (userId) trong access
// token của người dùng ảo i, do main.go login xong mới truyền vào; nil với
// kịch bản không có biến thể Auth.
//
// Thuật toán:
//  1. Request thứ i (0-based) được giao tuần tự cho người dùng ảo i%ips và
//     biến thể i%len(Variants) — round-robin kép, phủ đều cả biến thể lẫn
//     IP bất kể n/ips/số biến thể là bao nhiêu (miễn đủ n).
//  2. Thời điểm "mong muốn" (chưa chỉnh) là i/rps giây — dàn đều đúng -rps
//     yêu cầu.
//  3. Thời điểm THẬT được chỉnh, chỉ khi cần, bằng scheduleSafe: một
//     sliding-window log riêng cho từng khoá (subject, path) — xem rateKey;
//     hai người dùng ảo chung một tài khoản thì chung khoá —, CÙNG THUẬT TOÁN với
//     internal/platform/ratelimit thật (ZREMRANGEBYSCORE + đếm trước khi
//     thêm, spec §7.3) — chỉ khác là ở đây một vi phạm được SỬA bằng cách
//     lùi thời điểm tới ngay sau khi request cũ nhất trong cửa sổ hết hạn,
//     thay vì bị từ chối (429). Nhờ bước này bất biến "không cặp (subject,
//     path) nào vượt rateLimitMax trong rateLimitWindow" ĐÚNG LUÔN — kể cả khi
//     người gọi chọn -ips quá nhỏ so với -rps, không chỉ đúng với các bộ
//     tham số "hợp lý" như ví dụ runbook (spec §10.3).
//  4. Biến thể tiêu TokenBucket (tenBucket khác rỗng: ba route search) còn
//     qua một mô phỏng SONG SONG theo khoá (tên, IP) — xem khoaTB —, CÙNG
//     THUẬT TOÁN với token_bucket.lua (tokens thực, nạp theo thời gian, trần
//     capacity; spec SP1 §13.2): thiếu 1 + tbDuPhong token thì lùi thời điểm
//     tới lúc bucket nạp đủ, thay vì bị từ chối. Lùi thêm không bao giờ làm
//     hỏng bước 3: mọi request cũ của khoá (subject, path) đều ≤ thời điểm vừa
//     chọn, nên cửa sổ tính tại thời điểm muộn hơn chỉ đếm ít đi. Bất biến
//     "không bucket nào bị Lua từ chối, và luôn còn ≥ tbDuPhong token" ĐÚNG
//     LUÔN, như bước 3.
func Schedule(scenario Scenario, n, rps, ips int, subs []string) []ScheduledRequest {
	if n <= 0 || len(scenario.Variants) == 0 {
		return nil
	}
	if rps < 1 {
		rps = 1
	}
	if ips < 1 {
		ips = 1
	}

	out := make([]ScheduledRequest, n)
	// history[k]: thời điểm THẬT đã giao cho khoá k, theo đúng thứ tự đã
	// giao (xem scheduleSafe để biết vì sao dãy này luôn không giảm).
	history := make(map[rateKey][]time.Duration)
	// bucket[k]: trạng thái mô phỏng của TokenBucket k (bước 4).
	bucket := make(map[khoaTB]*bucketMoPhong)

	for i := 0; i < n; i++ {
		v := scenario.Variants[i%len(scenario.Variants)]
		nguoi := i % ips
		ip := ipForIndex(nguoi)
		want := time.Duration(float64(i) / float64(rps) * float64(time.Second))

		key := rateKey{subject: subjectCua(v, nguoi, ip, subs), path: v.PathKey()}
		at := scheduleSafe(history[key], want)
		if ten := tenBucket(v); ten != "" {
			k := khoaTB{ten: ten, ip: ip}
			if bucket[k] == nil {
				bucket[k] = &bucketMoPhong{}
			}
			at = bucket[k].tieu(bangTokenBucket[ten], at)
		}
		history[key] = append(history[key], at)

		out[i] = ScheduledRequest{At: at, Nguoi: nguoi, IP: ip, Variant: v}
	}
	return out
}

// scheduleSafe trả thời điểm THẬT cho một request mới của một khoá (subject,
// path), cho trước lịch sử các thời điểm ĐÃ GIAO trước đó của CHÍNH khoá đó
// (không giảm, xem bất biến bên dưới) và thời điểm mong muốn "want".
//
// Bất biến duy trì qua mỗi lần gọi: giá trị trả về luôn >= mọi phần tử của
// past, nên history[key] trong Schedule luôn là một dãy không giảm — nhờ đó
// vòng lặp đếm cửa sổ (quét từ cuối past) là đúng mà không cần sort lại.
func scheduleSafe(past []time.Duration, want time.Duration) time.Duration {
	at := want
	if n := len(past); n > 0 && past[n-1] > at {
		// "want" tự nhiên (i/rps) có thể nhỏ hơn thời điểm THẬT của lần
		// giao trước cho cùng khoá, nếu lần đó từng bị lùi vì tắc nghẽn —
		// không được giao một request "trước" request trước đó của cùng
		// khoá, nên kéo lên bằng past[n-1] trước khi kiểm cửa sổ.
		at = past[n-1]
	}

	for {
		if len(past) < rateLimitMax {
			// Tổng số request lịch sử của khoá này còn chưa tới ngưỡng —
			// dù TẤT CẢ chúng rơi vào cùng một cửa sổ với request mới,
			// tổng vẫn <= rateLimitMax. Không cần tính cửa sổ.
			return at
		}
		windowStart := at - rateLimitWindow
		// past không giảm ⇒ các phần tử "còn trong cửa sổ" (score >
		// windowStart) luôn là một dãy CON LIÊN TỤC Ở CUỐI past. Đếm bằng
		// cách lùi từ cuối, khớp đúng ZREMRANGEBYSCORE key 0 now-window
		// (loại phần tử score <= now-window) rồi ZCARD của rate limit thật.
		count := 0
		for i := len(past) - 1; i >= 0 && past[i] > windowStart; i-- {
			count++
		}
		if count < rateLimitMax {
			return at
		}
		// count >= rateLimitMax: thêm request mới ngay bây giờ sẽ vượt
		// ngưỡng. Lùi "at" tới ngay sau khi request cũ nhất CẦN loại khỏi
		// cửa sổ hết hạn — đó là phần tử xếp thứ rateLimitMax từ cuối
		// (past[len-rateLimitMax]): sau khi lùi, đúng rateLimitMax-1 phần
		// tử cũ còn trong cửa sổ, cộng request mới = đúng rateLimitMax,
		// không vượt. Lặp lại (thay vì tin một bước là đủ) để an toàn với
		// mọi trường hợp biên, dù chứng minh cho thấy một bước luôn đủ.
		boundary := past[len(past)-rateLimitMax]
		next := boundary + rateLimitWindow
		if next <= at {
			return at // phòng thủ: không lùi ngược, tránh vòng lặp vô hạn
		}
		at = next
	}
}
