package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

func main() {
	proxy := flag.String("proxy", "http://localhost:8000", "địa chỉ shadowproxy")
	route := flag.String("route", "categories-tree", "tên kịch bản trong scenarios_catalog.go (không phải mẫu route trong routes.yaml)")
	n := flag.Int("n", 300, "tổng số request bắn")
	rps := flag.Int("rps", 2, "số request mỗi giây")
	ips := flag.Int("ips", 20, "số người dùng ảo — mỗi người một X-Forwarded-For cố định")
	data := flag.String("data", "", "file JSON do scripts/trafficgen-data.sh sinh; bắt buộc với kịch bản đọc id "+
		"(categories-breadcrumb, categories-descendants, shops-id, products-images)")
	flag.Parse()

	var d *DuLieu
	if *data != "" {
		var err error
		if d, err = DocFileDuLieu(*data); err != nil {
			fmt.Fprintln(os.Stderr, "trafficgen:", err)
			os.Exit(1)
		}
	}
	client := &http.Client{Timeout: 30 * time.Second}
	if _, err := Run(*proxy, *route, *n, *rps, *ips, d, client, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "trafficgen:", err)
		os.Exit(1)
	}
}

// Run tra kịch bản theo routeName (timKichBan; kịch bản theo id dựng từ d,
// kịch bản tĩnh bỏ qua d), dựng lịch bắn bằng Schedule (hàm thuần,
// scheduler.go), rồi bắn thật qua client — mỗi request đúng thời điểm tương
// đối đã lập lịch, tính từ lúc Run bắt đầu. In tổng kết theo status ra out
// và trả lại cho gọi tiếp (test dùng để kiểm thêm mà không phải parse out).
//
// Có request lỗi transport (proxy không nghe, kết nối đứt, hết timeout) thì
// vẫn in tổng kết nhưng TRẢ LỖI kèm số lỗi và một lỗi mẫu, để main exit ≠ 0:
// phiên shadow không được "thành công" khi proxy chết (spec §10.3 bước 4).
func Run(proxyURL, routeName string, n, rps, ips int, d *DuLieu, client *http.Client, out io.Writer) (map[int]int, error) {
	sc, err := timKichBan(routeName, d)
	if err != nil {
		return nil, err
	}
	reqs := Schedule(sc, n, rps, ips)

	var mu sync.Mutex
	counts := make(map[int]int)
	loiTransport := 0
	var loiMau error

	var wg sync.WaitGroup
	start := time.Now()
	for _, r := range reqs {
		wg.Add(1)
		go func(sr ScheduledRequest) {
			defer wg.Done()
			if wait := time.Until(start.Add(sr.At)); wait > 0 {
				time.Sleep(wait)
			}
			status, err := banMotRequest(client, proxyURL, sr)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				loiTransport++
				if loiMau == nil {
					loiMau = err
				}
				return
			}
			counts[status]++
		}(r)
	}
	wg.Wait()

	fmt.Fprintf(out, "trafficgen: kịch bản %q, %d request, %d lỗi transport\n", routeName, n, loiTransport)
	statuses := make([]int, 0, len(counts))
	for s := range counts {
		statuses = append(statuses, s)
	}
	sort.Ints(statuses)
	for _, s := range statuses {
		fmt.Fprintf(out, "  %d: %d\n", s, counts[s])
	}
	if loiTransport > 0 {
		return counts, fmt.Errorf("%d/%d request lỗi transport (proxy %s không nghe?), ví dụ: %w",
			loiTransport, n, proxyURL, loiMau)
	}
	return counts, nil
}

// banMotRequest dựng và gửi đúng MỘT request theo ScheduledRequest: XFF của
// người dùng ảo phụ trách nó, cộng header riêng của biến thể (Authorization,
// If-None-Match, ...). Trả status code, hoặc lỗi nếu request không gửi được
// (transport lỗi — không tính vào tổng kết theo status).
func banMotRequest(client *http.Client, proxyURL string, sr ScheduledRequest) (int, error) {
	u := proxyURL + sr.Variant.Path
	if sr.Variant.Query != "" {
		u += "?" + sr.Variant.Query
	}
	req, err := http.NewRequest(sr.Variant.Method, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Forwarded-For", sr.IP)
	for k, vs := range sr.Variant.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}
