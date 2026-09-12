package proxy

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)

// Differ nhận cặp response Nest/Go của cùng một request để so sánh. Cài đặt
// thật ở Task 21 — ở task này diff luôn là nil (xem cmd/shadowproxy), nên
// mọi lời gọi p.diff.Compare phải qua nil-check trước.
type Differ interface {
	Compare(req *http.Request, nest, goResp *Captured)
}

// Captured là bản chụp một response upstream (status/header/body) để đưa
// cho Differ so sánh — không phải *http.Response thật, vì response thật đã
// bị httptest.ResponseRecorder tiêu thụ vào bộ nhớ.
type Captured struct {
	Status int
	Header http.Header
	Body   []byte
}

// maxMirrorBodyBytes chặn trên kích thước body được buffer vào RAM để bắn
// mirror sang Go. Chỉ áp dụng cho nhánh shadow, và nhánh shadow chỉ chạy
// với GET/HEAD (xem hard gate trong ServeHTTP) — về mặt ngữ nghĩa HTTP,
// GET/HEAD gần như luôn không mang body, nên một GET/HEAD với body vượt
// 1MiB gần chắc chắn là bất thường (client hỏng hoặc lạm dụng), không phải
// traffic thật. Ta không cần một giới hạn tinh vi hơn ở đây: nhánh mutation
// (POST/PUT/...) không bao giờ đi qua io.ReadAll này — httputil.ReverseProxy
// stream thẳng, không buffer — nên upload lớn trên các route ghi vẫn không
// bị chặn hay tốn RAM thêm.
const maxMirrorBodyBytes = 1 << 20 // 1MiB

// mirrorTimeout giới hạn thời gian goroutine mirror chờ Go trả lời — mirror
// không có client thật đang chờ, nhưng vẫn cần một trần để một Go service
// treo không làm rò rỉ goroutine vô thời hạn.
const mirrorTimeout = 10 * time.Second

type Proxy struct {
	table  *Table
	nest   *httputil.ReverseProxy
	goRP   *httputil.ReverseProxy
	diff   Differ
	logger *slog.Logger

	// wg đếm các goroutine mirror còn đang chạy nền. Shutdown dùng nó để
	// cho mirror một cơ hội chạy xong thay vì bị giết ngang khi tiến trình
	// thoát — xem doc comment của Shutdown.
	wg sync.WaitGroup
}

// New dựng Proxy. diff có thể là nil (chưa cài Differ — Task 21); mọi
// đường gọi p.diff.Compare bên dưới đều nil-check trước.
func New(table *Table, nestURL, goURL string, diff Differ, logger *slog.Logger) (*Proxy, error) {
	n, err := url.Parse(nestURL)
	if err != nil {
		return nil, err
	}
	g, err := url.Parse(goURL)
	if err != nil {
		return nil, err
	}
	return &Proxy{
		table:  table,
		nest:   httputil.NewSingleHostReverseProxy(n),
		goRP:   httputil.NewSingleHostReverseProxy(g),
		diff:   diff,
		logger: logger,
	}, nil
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch p.table.Mode(r.Method, r.URL.Path) {
	case ModeGo:
		p.goRP.ServeHTTP(w, r)

	case ModeShadow:
		p.serveShadow(w, r)

	default: // ModeNest và bất kỳ giá trị lạ nào khác — an toàn về phía Nest
		p.nest.ServeHTTP(w, r)
	}
}

func (p *Proxy) serveShadow(w http.ResponseWriter, r *http.Request) {
	// CHỐT AN TOÀN CỨNG: chỉ mirror phương thức idempotent. Mirror một
	// mutation nghĩa là chạy nó hai lần — hai order, hai lần trừ kho, hai
	// outbox row (spec §6.2). Đây là kiểm tra bằng CODE, không phải bằng
	// quy ước trong routes.yaml — dù routes.yaml có khai "shadow" cho một
	// POST (do nhầm hoặc do một điều chỉnh tương lai), nhánh này vẫn từ
	// chối mirror và chỉ phục vụ như ModeNest. Đừng nới điều kiện này ra.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		p.logger.Warn("bỏ qua mirror: chỉ mirror GET/HEAD",
			slog.String("method", r.Method), slog.String("path", r.URL.Path))
		p.nest.ServeHTTP(w, r)
		return
	}

	// Đọc body có giới hạn (xem doc comment maxMirrorBodyBytes). Nếu vượt
	// ngưỡng, KHÔNG mirror — nhưng vẫn phải phục vụ Nest với body ĐẦY ĐỦ,
	// nguyên vẹn: ghép lại phần đã đọc (qua LimitReader) với phần còn lại
	// của stream gốc, không được cắt cụt request thật của client.
	limited := io.LimitReader(r.Body, maxMirrorBodyBytes+1)
	head, _ := io.ReadAll(limited)
	_ = r.Body.Close()
	if len(head) > maxMirrorBodyBytes {
		p.logger.Warn("bỏ qua mirror: body vượt ngưỡng buffer",
			slog.String("path", r.URL.Path), slog.Int("limit_bytes", maxMirrorBodyBytes))
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(head), r.Body))
		p.nest.ServeHTTP(w, r)
		return
	}
	body := head

	// Bản sao cho Go chạy nền; client KHÔNG BAO GIỜ thấy response này —
	// nó chỉ tồn tại để Differ so sánh (Task 21).
	mirror := r.Clone(context.WithoutCancel(r.Context()))
	mirror.Body = io.NopCloser(bytes.NewReader(body))
	mirror.RequestURI = ""

	r.Body = io.NopCloser(bytes.NewReader(body))
	nestRec := httptest.NewRecorder()
	p.nest.ServeHTTP(nestRec, r)

	copyTo(w, nestRec)

	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer func() {
			if rec := recover(); rec != nil {
				p.logger.Error("mirror panic", slog.Any("error", rec))
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
		defer cancel()
		goRec := httptest.NewRecorder()
		p.goRP.ServeHTTP(goRec, mirror.WithContext(ctx))
		if p.diff != nil {
			p.diff.Compare(mirror,
				&Captured{Status: nestRec.Code, Header: nestRec.Header().Clone(), Body: nestRec.Body.Bytes()},
				&Captured{Status: goRec.Code, Header: goRec.Header().Clone(), Body: goRec.Body.Bytes()})
		}
	}()
}

// Shutdown chờ (bounded bởi ctx) các goroutine mirror đang bay dở kết thúc.
// Chúng không ảnh hưởng gì tới client — response thật đã được ghi và trả
// xong trước khi goroutine mirror được spawn — nên bị giết ngang lúc tiến
// trình thoát không làm hỏng bất kỳ request nào đang phục vụ. Lý do vẫn nên
// gọi Shutdown: (1) một Go service treo trong mirrorTimeout không nên kéo
// dài quá trình tắt máy vô thời hạn — ctx ở đây chặn trên; (2) từ Task 21
// trở đi, Differ nhiều khả năng ghi kết quả so sánh xuống đĩa/log — cho
// mirror một cơ hội chạy xong thay vì bị cắt ngang giữa chừng giúp không
// mất/không làm hỏng dữ liệu so sánh đó, dù ở Task 19 này (diff == nil)
// chưa có gì để mất.
func (p *Proxy) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		p.logger.Info("mirror goroutines đã xong")
	case <-ctx.Done():
		p.logger.Warn("hết hạn chờ mirror goroutines, thoát dù còn request mirror đang bay")
	}
}

func copyTo(w http.ResponseWriter, rec *httptest.ResponseRecorder) {
	for k, vs := range rec.Header() {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}
