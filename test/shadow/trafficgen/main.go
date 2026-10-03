package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"sync"
	"syscall"
	"time"
)

func main() { os.Exit(chay()) }

// tinHieuDung: các tín hiệu làm Run dừng bắn rồi logout. SIGHUP có trong danh
// sách vì đóng terminal hay rớt SSH gửi đúng tín hiệu đó, và mặc định nó giết
// tiến trình NGAY — không chạy defer, nên 18 phiên của một lượt shadow sẽ nằm
// lại Redis tới hết TTL 7 ngày (M2/M9). capture-golden.sh cũng bắt cả ba.
var tinHieuDung = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

// chay là thân của main, tách ra để defer chạy xong trước os.Exit.
func chay() int {
	proxy := flag.String("proxy", "http://localhost:8000", "địa chỉ shadowproxy")
	route := flag.String("route", "categories-tree", "tên kịch bản trong scenarios_catalog.go (không phải mẫu route trong routes.yaml)")
	n := flag.Int("n", 300, "tổng số request bắn")
	rps := flag.Int("rps", 2, "số request mỗi giây")
	ips := flag.Int("ips", 20, "số người dùng ảo — mỗi người một X-Forwarded-For cố định")
	data := flag.String("data", "", "file JSON do scripts/trafficgen-data.sh sinh; bắt buộc với kịch bản đọc id "+
		"(categories-breadcrumb, categories-descendants, shops-id, products-images, products-detail, products-reviews, "+
		"products-list, search-suggest, search)")
	accounts := flag.String("accounts", "user_%06d@flashsale.com", "mẫu email (fmt, đúng một %d) của dải tài khoản seed "+
		"dành cho kịch bản cần login (products-detail, products-list); mật khẩu đọc từ env SEED_USER_PASSWORD, mặc định "+
		"SMOKE_USER_PASSWORD")
	accountFrom := flag.Int("account-from", 49901, "số của tài khoản đầu dải")
	accountCount := flag.Int("account-count", 20, "số tài khoản trong dải; người dùng ảo i dùng tài khoản i % count")
	minCoItems := flag.Int("min-co-items", 0, "ngưỡng DoD route danh sách (spec §12.5, mức 100): số response 2xx có data.items "+
		"khác rỗng; thiếu ⇒ exit 1. 0 là không kiểm. Chỉ dùng với kịch bản đọc thân response (products-reviews, "+
		"products-list, search)")
	minNoiTrang := flag.Int("min-noi-trang", 0, "ngưỡng DoD route danh sách (spec §12.5, mức 30): số lượt nối trang bằng "+
		"nextCursor thật mà trang nhận về khác rỗng; thiếu ⇒ exit 1. 0 là không kiểm")
	minCoProducts := flag.Int("min-co-products", 0, "ngưỡng DoD route suggest (spec §13.A, mức 100): số response 2xx "+
		"có data.products khác rỗng; thiếu ⇒ exit 1. 0 là không kiểm. Chỉ dùng với kịch bản search-suggest")
	chiNang := flag.Bool("chi-nang", false, fmt.Sprintf("đo tải (spec §12.B): chỉ bắn request nặng của kịch bản "+
		"(products-list: popular/price_* có cursor trên tập không lọc shop); trần -rps của kịch bản thay bằng "+
		"trần %d, bậc cao nhất của thang đo tải 2/5/10 rps (-rps lớn hơn là lỗi cấu hình)", rpsToiDaChiNang))
	flag.Parse()

	var d *DuLieu
	if *data != "" {
		var err error
		if d, err = DocFileDuLieu(*data); err != nil {
			fmt.Fprintln(os.Stderr, "trafficgen:", err)
			return 1
		}
	}

	// Ctrl-C/SIGTERM/SIGHUP huỷ context: Run dừng bắn rồi logout mọi phiên đã login.
	// Sau tín hiệu đầu, trả việc xử lý tín hiệu về mặc định để Ctrl-C lần hai
	// thoát ngay nếu logout bị treo.
	ctx, dung := signal.NotifyContext(context.Background(), tinHieuDung...)
	defer dung()
	go func() {
		<-ctx.Done()
		dung()
	}()

	// Client KHÔNG có Jar: cookie của từng người dùng ảo do auth.go tự giữ.
	client := &http.Client{Timeout: 30 * time.Second}
	_, err := Run(ctx, ThamSo{
		Proxy: *proxy, Route: *route, N: *n, RPS: *rps, IPs: *ips, Data: d,
		TaiKhoan:   TaiKhoan{Mau: *accounts, Tu: *accountFrom, SoLuong: *accountCount, MatKhau: matKhauTuEnv(os.Getenv)},
		MinCoItems: *minCoItems, MinNoiTrang: *minNoiTrang, MinCoProducts: *minCoProducts, ChiNang: *chiNang,
		Client: client, Out: os.Stdout,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "trafficgen:", err)
		return maThoat(err)
	}
	return 0
}

// rpsToiDaChiNang: trần -rps của chế độ -chi-nang, bậc cao nhất của thang đo
// tải 2/5/10 rps (spec SP1 §12.B). Chế độ này thay trần của kịch bản
// (products-list: 5) chứ không bỏ trần: 5 rps request nặng đã làm NestJS dev
// bão hoà (hết hạn lấy kết nối pool, cron nền lỗi, heap sát trần —
// docs/cutover-log.md), nên gõ nhầm -rps 100 phải là lỗi cấu hình chứ không
// phải một lượt bắn.
const rpsToiDaChiNang = 10

// ThamSo là tham số của một lượt Run: các cờ của main, cộng Client và Out để
// test tiêm vào.
type ThamSo struct {
	Proxy    string  // -proxy
	Route    string  // -route: tên kịch bản
	N        int     // -n
	RPS      int     // -rps
	IPs      int     // -ips
	Data     *DuLieu // -data; nil nếu không truyền
	TaiKhoan TaiKhoan
	// MinCoItems, MinNoiTrang: -min-co-items, -min-noi-trang (spec §12.5); 0
	// là không kiểm. Khác 0 thì kịch bản phải đọc thân response.
	MinCoItems, MinNoiTrang int
	// MinCoProducts: -min-co-products (spec §13.A); 0 là không kiểm. Khác 0 thì
	// kịch bản phải đếm data.products (Variant.DocSanPham).
	MinCoProducts int
	// ChiNang: -chi-nang — bắn Scenario.ChiNang thay cho Variants; trần -rps
	// là rpsToiDaChiNang thay cho trần của kịch bản.
	ChiNang bool
	Client  *http.Client // không được có Jar khi kịch bản cần login
	Out     io.Writer
}

// nguoiCanToken trả chỉ số (tăng dần) của những người dùng ảo được giao ít
// nhất một biến thể Auth trong n request đầu — cùng phép chia round-robin kép
// với Schedule (request i: người i%ips, biến thể i%len). Chỉ những người này
// login: mỗi vòng login + logout là một phiên Redis 7 ngày (đóng lại ở cuối
// lượt) và HAI dòng platform.audit_logs — user.login.success và user.logout
// (spec §11.2; bảng "đã đo" của docs/cutover-log.md).
func nguoiCanToken(sc Scenario, n, ips int) []int {
	if len(sc.Variants) == 0 {
		return nil
	}
	if ips < 1 {
		ips = 1
	}
	can := map[int]bool{}
	for i := 0; i < n; i++ {
		if sc.Variants[i%len(sc.Variants)].Auth {
			can[i%ips] = true
		}
	}
	out := make([]int, 0, len(can))
	for i := range can {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// Run tra kịch bản theo p.Route (timKichBan; kịch bản theo id dựng từ p.Data,
// kịch bản tĩnh bỏ qua p.Data). Kịch bản có biến thể Auth thì login trước
// (auth.go): mỗi người dùng ảo cần token login đúng một lần bằng XFF của
// mình. Sau đó dựng lịch bắn bằng Schedule (hàm thuần, scheduler.go) với sub
// vừa nhận, rồi bắn thật qua p.Client — mỗi request đúng thời điểm tương đối
// đã lập lịch, tính từ lúc bắt đầu bắn. In tổng kết theo status ra p.Out và
// trả lại cho gọi tiếp (test dùng để kiểm thêm mà không phải parse out).
//
// Đã login thì LUÔN logout trước khi trả về — kể cả khi login giữa chừng
// hỏng, một phiên hỏng hẳn, hay ctx bị huỷ (Ctrl-C): dừng bắn, logout, trả lỗi.
//
// Có request lỗi transport (proxy không nghe, kết nối đứt, hết timeout) thì
// vẫn in tổng kết nhưng TRẢ LỖI kèm số lỗi và một lỗi mẫu, để main exit ≠ 0:
// phiên shadow không được "thành công" khi proxy chết (spec §10.3 bước 4).
// Request đã gửi đi thì lỗi của nó luôn là lỗi transport, kể cả khi lượt bắn
// vừa bị huỷ; "chưa bắn" chỉ đếm request chưa gửi (errChuaBan).
//
// Kịch bản có biến thể đọc thân response (route danh sách, spec §12.5) in thêm
// một dòng hai con số — response có data.items khác rỗng và lượt nối trang —
// rồi trả lỗi nếu con số nào dưới ngưỡng p.MinCoItems/p.MinNoiTrang. Kịch bản
// không đọc thân thì không có dòng đó. Kịch bản đếm data.products (route
// suggest, spec §13.A) in dòng "có products" và xét ngưỡng p.MinCoProducts theo
// cùng cách. Mọi kịch bản in thêm p50/p95/p99 độ trễ của các response 2xx
// (dotai.go).
//
// p.ChiNang thay lịch bằng Scenario.ChiNang (chỉ request nặng) và trần -rps
// bằng rpsToiDaChiNang; ngoài chế độ đó, trần là Scenario.RPSToiDa. -rps vượt
// trần là lỗi cấu hình, báo trước khi login.
func Run(ctx context.Context, p ThamSo) (counts map[int]int, err error) {
	sc, err := timKichBan(p.Route, p.Data)
	if err != nil {
		return nil, err
	}
	// T5(a): kiem chặn -ips < 1 trước khi login; kịch bản public không login
	// nên chặn ở đây, cho mọi kịch bản.
	if p.IPs < 1 {
		return nil, fmt.Errorf("%w: -ips = %d, cần ít nhất 1 người dùng ảo", errCauHinh, p.IPs)
	}
	tenKichBan := fmt.Sprintf("%q", p.Route)
	if p.ChiNang {
		if len(sc.ChiNang) == 0 {
			return nil, fmt.Errorf("%w: kịch bản %q không có request nặng, không chạy được với -chi-nang", errCauHinh,
				p.Route)
		}
		if p.RPS > rpsToiDaChiNang {
			return nil, fmt.Errorf("%w: -rps %d vượt trần %d của -chi-nang (bậc cao nhất của thang đo tải 2/5/10 rps, "+
				"spec SP1 §12.B)", errCauHinh, p.RPS, rpsToiDaChiNang)
		}
		// Trần của -chi-nang vừa kiểm ở trên; trần của kịch bản không áp.
		sc.Variants, sc.RPSToiDa = sc.ChiNang, 0
		tenKichBan += " (-chi-nang: chỉ request nặng)"
	}
	if sc.RPSToiDa > 0 && p.RPS > sc.RPSToiDa {
		return nil, fmt.Errorf("%w: -rps %d vượt trần %d của kịch bản %q (spec SP1 §12.B); đo tải request nặng thì "+
			"chạy với -chi-nang (trần %d)", errCauHinh, p.RPS, sc.RPSToiDa, p.Route, rpsToiDaChiNang)
	}
	docThan := sc.docThan()
	if p.MinCoItems < 0 || p.MinNoiTrang < 0 {
		return nil, fmt.Errorf("%w: -min-co-items %d, -min-noi-trang %d: ngưỡng không được âm", errCauHinh,
			p.MinCoItems, p.MinNoiTrang)
	}
	if (p.MinCoItems != 0 || p.MinNoiTrang != 0) && !docThan {
		return nil, fmt.Errorf("%w: kịch bản %q không đọc thân response; -min-co-items và -min-noi-trang chỉ dùng "+
			"cho kịch bản route danh sách (products-reviews, products-list, search)", errCauHinh, p.Route)
	}
	docSanPham := sc.docSanPham()
	if p.MinCoProducts < 0 {
		return nil, fmt.Errorf("%w: -min-co-products %d: ngưỡng không được âm", errCauHinh, p.MinCoProducts)
	}
	if p.MinCoProducts != 0 && !docSanPham {
		return nil, fmt.Errorf("%w: kịch bản %q không đếm data.products; -min-co-products chỉ dùng cho kịch bản "+
			"search-suggest", errCauHinh, p.Route)
	}

	var bp *boPhien
	var subs []string
	if nguoi := nguoiCanToken(sc, p.N, p.IPs); len(nguoi) > 0 {
		if err := p.TaiKhoan.kiem(p.IPs); err != nil {
			return nil, err
		}
		if p.Client.Jar != nil {
			return nil, errors.New("http.Client có Jar: cookie của các người dùng ảo sẽ trộn vào nhau; dùng client không Jar")
		}
		bp = moBoPhien(p.Proxy, p.Client, p.TaiKhoan)
		defer func() {
			dong, tong, loiLogout := bp.dangXuat(ctx)
			fmt.Fprintf(p.Out, "trafficgen: refresh %d lần, logout %d/%d\n", bp.soRefresh.Load(), dong, tong)
			switch {
			case loiLogout == nil:
			case dong < tong:
				// Lượt đã hỏng thì vẫn giữ lỗi logout (T5(b)): người chạy phải
				// biết còn phiên nằm lại Redis.
				err = errors.Join(err, fmt.Errorf("logout không hết, phiên còn lại trong Redis tới khi hết TTL: %w", loiLogout))
			default:
				// Đóng hết phiên rồi, lỗi còn lại chỉ là sự cố dọc đường (vd
				// refresh 5xx trước khi logout): báo chứ không làm hỏng lượt.
				fmt.Fprintf(p.Out, "trafficgen: cảnh báo khi logout: %v\n", loiLogout)
			}
		}()
		if err := bp.dangNhap(ctx, nguoi); err != nil {
			return nil, err
		}
		fmt.Fprintf(p.Out, "trafficgen: đăng nhập %d người dùng ảo, %d tài khoản (%s…)\n",
			len(nguoi), bp.soTaiKhoan(), p.TaiKhoan.Email(nguoi[0]))
		subs = bp.subs(p.IPs)
	}
	reqs := Schedule(sc, p.N, p.RPS, p.IPs, subs)
	bt := moBoTrang(reqs)

	// huy(lỗi) dừng cả lượt bắn: một phiên đăng nhập hỏng hẳn thì mọi request
	// Auth sau đó chỉ còn là 401 == 401 vô nghĩa.
	ctxBan, huy := context.WithCancelCause(ctx)
	defer huy(nil)

	var mu sync.Mutex
	counts = make(map[int]int)
	loiTransport, chuaBan := 0, 0
	var loiMau error
	var dem demThan
	var tre demTre

	var wg sync.WaitGroup
	start := time.Now()
	for i, r := range reqs {
		wg.Add(1)
		go func(i int, sr ScheduledRequest) {
			defer wg.Done()
			kq, err := banDungGio(ctxBan, huy, p, bp, bt, start, i, sr)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, errChuaBan):
				chuaBan++
			case err != nil:
				loiTransport++
				if loiMau == nil {
					loiMau = err
				}
			default:
				counts[kq.status]++
				dem.cong(kq)
				tre.them(kq)
			}
		}(i, r)
	}
	wg.Wait()

	fmt.Fprintf(p.Out, "trafficgen: kịch bản %s, %d request, %d lỗi transport\n", tenKichBan, p.N, loiTransport)
	statuses := make([]int, 0, len(counts))
	for s := range counts {
		statuses = append(statuses, s)
	}
	sort.Ints(statuses)
	for _, s := range statuses {
		fmt.Fprintf(p.Out, "  %d: %d\n", s, counts[s])
	}
	if docThan {
		fmt.Fprintf(p.Out, "trafficgen: có items %d, nối trang %d (gửi nextCursor thật %d lần)\n",
			dem.coItems, dem.noiTrang, dem.guiCursor)
	}
	if docSanPham {
		fmt.Fprintf(p.Out, "trafficgen: có products %d\n", dem.coSanPham)
	}
	if dong := tre.dong(); dong != "" {
		fmt.Fprintln(p.Out, dong)
	}
	if ctxBan.Err() != nil {
		fmt.Fprintf(p.Out, "trafficgen: dừng giữa chừng, %d request chưa bắn\n", chuaBan)
		return counts, fmt.Errorf("dừng giữa chừng (%d/%d request chưa bắn): %w", chuaBan, p.N, context.Cause(ctxBan))
	}
	if loiTransport > 0 {
		return counts, fmt.Errorf("%d/%d request lỗi transport (proxy %s không nghe?), ví dụ: %w",
			loiTransport, p.N, p.Proxy, loiMau)
	}
	if err := dem.kiemNguong(p.MinCoItems, p.MinNoiTrang); err != nil {
		return counts, err
	}
	if err := dem.kiemNguongSanPham(p.MinCoProducts); err != nil {
		return counts, err
	}
	return counts, nil
}

// errChuaBan đánh dấu lỗi của request CHƯA được gửi đi: lượt bắn bị huỷ
// trước giờ bắn, hoặc không lấy được token. Request đã gửi mà lỗi thì là lỗi
// transport, kể cả khi lượt bắn bị huỷ ngay sau đó (T5(c)).
var errChuaBan = errors.New("chưa bắn")

// banDungGio chờ tới thời điểm đã lập lịch rồi bắn. Biến thể Auth lấy token
// NGAY TRƯỚC khi bắn (bearer tự refresh nếu token sắp hết hạn); không lấy
// được token thì huỷ cả lượt bắn (huy). Biến thể nối trang chờ thêm request
// liền trước cùng khoá (bt) xong, rồi gửi kèm nextCursor mà request đó nhận.
// Mọi lỗi trước khi gửi đều bọc errChuaBan.
func banDungGio(ctx context.Context, huy context.CancelCauseFunc, p ThamSo, bp *boPhien, bt *boTrang, start time.Time,
	i int, sr ScheduledRequest) (ketQua, error) {
	defer bt.danhDauXong(i)
	if wait := time.Until(start.Add(sr.At)); wait > 0 {
		hen := time.NewTimer(wait)
		defer hen.Stop()
		select {
		case <-hen.C:
		case <-ctx.Done():
		}
	}
	if err := bt.cho(ctx, i); err != nil {
		return ketQua{}, fmt.Errorf("%w: %w", errChuaBan, err)
	}
	if err := ctx.Err(); err != nil {
		return ketQua{}, fmt.Errorf("%w: %w", errChuaBan, err)
	}
	authorization := ""
	if sr.Variant.Auth {
		tok, err := bp.bearer(ctx, sr.Nguoi)
		if err != nil {
			huy(err)
			return ketQua{}, fmt.Errorf("%w: %w", errChuaBan, err)
		}
		authorization = "Bearer " + tok + sr.Variant.AuthDuoi
	}
	kq, err := banMotRequest(ctx, p.Client, p.Proxy, sr, authorization, bt.lay(i))
	bt.ghi(i, kq.nextCursor)
	return kq, err
}

// banMotRequest dựng và gửi đúng MỘT request theo ScheduledRequest: XFF của
// người dùng ảo phụ trách nó, header riêng của biến thể (If-None-Match, ...),
// Authorization nếu biến thể mang token, và cursor (nextCursor thật của lượt
// trước, "" nếu không có) nối vào cuối query. Trả status code — cùng số đếm
// thân response nếu biến thể đọc thân (data.items/nextCursor, hay
// data.products), và độ trễ tới lúc đọc hết thân —, hoặc
// lỗi nếu request không gửi được (transport lỗi — không tính vào tổng kết theo
// status).
func banMotRequest(ctx context.Context, client *http.Client, proxyURL string, sr ScheduledRequest, authorization,
	cursor string) (ketQua, error) {
	u := proxyURL + sr.Variant.Path
	query := sr.Variant.Query
	if cursor != "" {
		if query != "" {
			query += "&"
		}
		query += "cursor=" + url.QueryEscape(cursor)
	}
	if query != "" {
		u += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, sr.Variant.Method, u, nil)
	if err != nil {
		return ketQua{}, err
	}
	req.Header.Set("X-Forwarded-For", sr.IP)
	for k, vs := range sr.Variant.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}

	batDau := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return ketQua{}, err
	}
	defer resp.Body.Close()
	kq := ketQua{status: resp.StatusCode, noiTrang: cursor != ""}
	switch {
	case sr.Variant.docThan():
		kq.coItems, kq.nextCursor = docTrang(resp.StatusCode, resp.Body)
	case sr.Variant.DocSanPham:
		kq.coSanPham = docSanPham(resp.StatusCode, resp.Body)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	kq.tre = time.Since(batDau)
	return kq, nil
}
