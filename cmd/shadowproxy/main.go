// cmd/shadowproxy đứng ở cổng frontend đã trỏ tới (mặc định 8000) và định
// tuyến từng request tới NestJS, tới Go, hoặc tới NestJS kèm mirror sang Go
// để so sánh — theo routes.yaml. routes.yaml là cơ chế cutover VÀ rollback
// của cả cuộc di trú (task-19): đổi một route sang "go" và đổi lại là cùng
// một dòng cấu hình, áp dụng ngay qua SIGHUP, không cần restart.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/proxy"
)

// shutdownTimeout giới hạn tổng thời gian SIGTERM/SIGINT được phép chờ:
// (1) http.Server ngưng nhận connection mới và trả nốt request đang phục
// vụ, rồi (2) các goroutine mirror còn bay dở (xem proxy.Proxy.Shutdown).
const shutdownTimeout = 10 * time.Second

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// Bí mật dấu mirror (spec §4.2 mục 4): bắt buộc, tối thiểu
	// proxy.MinMirrorSecretLen byte, kiểm TRƯỚC mọi việc khác. Không cho
	// "env rỗng thì tắt mirror": Go cũng bắt buộc có bí mật, và nếu hai bên
	// lệch nhau thì Go âm thầm chạy tác dụng phụ lần hai cho mỗi bản mirror.
	// Chỉ log độ dài, KHÔNG BAO GIỜ log giá trị (§4.2 mục 6).
	mirrorSecret := os.Getenv("SHADOW_MIRROR_SECRET")
	if len(mirrorSecret) < proxy.MinMirrorSecretLen {
		logger.Error("SHADOW_MIRROR_SECRET thiếu hoặc quá ngắn — không boot",
			slog.Int("len", len(mirrorSecret)), slog.Int("min", proxy.MinMirrorSecretLen))
		os.Exit(1)
	}

	routesPath := env("ROUTES_FILE", "routes.yaml")
	table, err := proxy.LoadRoutes(routesPath)
	if err != nil {
		logger.Error("nạp routes.yaml", slog.String("error", err.Error()))
		os.Exit(1)
	}

	// test/shadow/results.jsonl: MỖI cặp Nest/Go đã so là một dòng
	// proxy.Result (spec §6.1), kể cả cặp khớp; test/shadow/report đọc file
	// này. Không track trong git (/test/shadow/*.jsonl trong .gitignore), nên
	// phải tự tạo thư mục; MkdirAll không lỗi nếu đã tồn tại. Mở APPEND: các
	// phiên nối tiếp nhau, report lọc phiên bằng -since.
	if err := os.MkdirAll("test/shadow", 0o755); err != nil {
		logger.Error("tạo test/shadow", slog.String("error", err.Error()))
		os.Exit(1)
	}
	resultsFile, err := os.OpenFile("test/shadow/results.jsonl",
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		logger.Error("mở file kết quả", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer resultsFile.Close()

	// Ignore list: mỗi mục PHẢI có lý do ở docs/ignore-list.md. Rỗng lúc
	// khởi đầu (xem docs/ignore-list.md) — không có gì bị che khỏi differ.
	differ := proxy.NewDiffer(resultsFile, nil)

	p, err := proxy.New(table,
		env("NEST_UPSTREAM", "http://localhost:8100"),
		env("GO_UPSTREAM", "http://localhost:8180"),
		mirrorSecret,
		differ,
		logger)
	if err != nil {
		logger.Error("dựng proxy", slog.String("error", err.Error()))
		os.Exit(1)
	}

	// SIGHUP nạp lại routes.yaml — cutover và rollback không cần restart.
	// Reload thất bại (file hỏng/thiếu) GIỮ NGUYÊN bảng đang chạy — xem
	// Table.Reload — nên một routes.yaml hỏng không bao giờ làm gián đoạn
	// routing đang hoạt động tốt.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			if err := table.Reload(routesPath); err != nil {
				logger.Error("nạp lại routes.yaml thất bại — GIỮ bảng cũ, routing KHÔNG đổi",
					slog.String("error", err.Error()), slog.String("path", routesPath))
				continue
			}
			logger.Info("đã nạp lại routes.yaml", slog.String("path", routesPath))
		}
	}()

	addr := ":" + env("PROXY_PORT", "8000")
	// ReadHeaderTimeout chặn Slowloris. Ở ĐÂY quan trọng hơn ở cmd/api: đây
	// là cổng frontend thật sự trỏ vào (mặc định 8000), tức là bề mặt tiếp
	// xúc Internet của cả hệ. Go không đặt timeout mặc định nào cho việc đọc
	// header, nên thiếu dòng này một client nhỏ giọt header có thể giữ
	// goroutine + connection vô thời hạn. 10s — cùng giá trị với cmd/api.
	srv := &http.Server{Addr: addr, Handler: p, ReadHeaderTimeout: 10 * time.Second}

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("shadowproxy đang lắng nghe", slog.String("addr", addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		logger.Error("listen", slog.String("error", err.Error()))
		os.Exit(1)
	case <-sigCtx.Done():
		logger.Info("nhận tín hiệu dừng, đang tắt")
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		// Ngưng nhận connection mới, chờ request client đang phục vụ trả
		// lời xong trước — KHÔNG cắt ngang response đang gửi cho client.
		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("http shutdown", slog.String("error", err.Error()))
		}
		// Cho các mirror goroutine còn bay dở (shadow mode) một cơ hội
		// chạy xong trong phần ngân sách shutdownTimeout còn lại, thay vì
		// bị giết ngang khi tiến trình thoát (xem proxy.Proxy.Shutdown).
		p.Shutdown(ctx)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fmt.Sprint(def)
}
