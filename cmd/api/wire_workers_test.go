// cmd/api/wire_workers_test.go
//
// Bật worker chạy ngầm theo GO_WORKERS_ON và tắt chúng theo 3 pha (spec SP4
// §3.4; plan SP4a Task 6). Bảng bangWorker có dần dòng thật (Task 7–12); test
// luồng chung tráo bảng và khaiTopologyMQ bằng bản giả qua dungBangGia.
package main

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/mq"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
	"github.com/ddevtk/flash-sale-golang/internal/platform/worker"
)

// nhatKy ghi thứ tự sự kiện từ nhiều goroutine (các hook một pha chạy song
// song).
type nhatKy struct {
	mu sync.Mutex
	su []string
}

func (n *nhatKy) ghi(s string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.su = append(n.su, s)
}

func (n *nhatKy) lay() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.su)
}

// workerGia dựng worker ghi mọi lời gọi vào nk.
func workerGia(ten string, nk *nhatKy) worker.Worker {
	return worker.Worker{
		Ten:  ten,
		Chay: func(context.Context) error { nk.ghi("chay " + ten); return nil },
		Dung: func(context.Context) error { nk.ghi("dung " + ten); return nil },
		Cho:  func(context.Context) error { nk.ghi("cho " + ten); return nil },
	}
}

// dungBangGia tráo bangWorker thành bang và khaiTopologyMQ thành bản đếm số
// lần gọi; trả về con trỏ bộ đếm. Khôi phục khi test xong (test không chạy
// song song).
func dungBangGia(t *testing.T, bang map[string]dongBangWorker) *int {
	t.Helper()
	cuBang, cuTopo := bangWorker, khaiTopologyMQ
	t.Cleanup(func() { bangWorker, khaiTopologyMQ = cuBang, cuTopo })
	soLan := new(int)
	bangWorker = bang
	khaiTopologyMQ = func(*mq.Conn) error { *soLan++; return nil }
	return soLan
}

func TestDungWorkers_Rong_KhongGiChay(t *testing.T) {
	nk := &nhatKy{}
	soTopo := dungBangGia(t, map[string]dongBangWorker{
		worker.SearchPopular: {Tao: func(routerDeps) (worker.Worker, error) {
			return workerGia(worker.SearchPopular, nk), nil
		}},
		worker.OutboxPublisher: {CanMQ: true, Tao: func(routerDeps) (worker.Worker, error) {
			return workerGia(worker.OutboxPublisher, nk), nil
		}},
	})
	ws, err := dungWorkers(testDeps(), []string{})
	if err != nil {
		t.Fatalf("dungWorkers(rỗng) lỗi: %v", err)
	}
	if len(ws) != 0 {
		t.Errorf("dungWorkers(rỗng) = %d worker, muốn 0", len(ws))
	}
	if *soTopo != 0 {
		t.Errorf("khai topology %d lần khi không worker nào bật, muốn 0", *soTopo)
	}
	if su := nk.lay(); len(su) != 0 {
		t.Errorf("worker bị gọi khi không bật: %v", su)
	}
}

// Bảng thật lúc này rỗng: mọi tên hợp lệ chưa đăng ký đều làm boot lỗi.
func TestDungWorkers_TenChuaDangKy_Loi(t *testing.T) {
	soTopo := dungBangGia(t, map[string]dongBangWorker{
		worker.SearchPopular: {Tao: func(routerDeps) (worker.Worker, error) {
			return workerGia(worker.SearchPopular, &nhatKy{}), nil
		}},
	})
	_, err := dungWorkers(testDeps(), []string{worker.SearchPopular, worker.FileGC, worker.ProductView})
	if err == nil {
		t.Fatal("dungWorkers với tên chưa đăng ký không lỗi")
	}
	for _, ten := range []string{worker.FileGC, worker.ProductView} {
		if !strings.Contains(err.Error(), ten) {
			t.Errorf("lỗi %q không nêu tên %s", err, ten)
		}
	}
	if strings.Contains(err.Error(), worker.SearchPopular) {
		t.Errorf("lỗi %q nêu cả tên đã đăng ký %s", err, worker.SearchPopular)
	}
	if *soTopo != 0 {
		t.Errorf("khai topology %d lần dù boot lỗi, muốn 0", *soTopo)
	}
}

// Bảng thật (không tráo): tên hợp lệ chưa có dòng ⇒ lỗi.
func TestDungWorkers_BangThat_TenHopLeChuaCo_Loi(t *testing.T) {
	var chuaCo string
	for _, ten := range worker.TatCa {
		if _, ok := bangWorker[ten]; !ok {
			chuaCo = ten
			break
		}
	}
	if chuaCo == "" {
		t.Skip("bangWorker đã đủ mọi worker")
	}
	if _, err := dungWorkers(testDeps(), []string{chuaCo}); err == nil {
		t.Fatalf("dungWorkers với %s (chưa có dòng) không lỗi", chuaCo)
	}
}

// Dòng outbox (Task 7), idempotency-cleanup (Task 8), review-aggregation
// (Task 9), product-view (Task 10), hai consumer search (Task 11) và hai cron
// search (Task 12) của bảng thật: dựng được worker đúng tên mà không chạm
// Postgres hay broker; publisher và consumer cần MQ (khai topology), cron
// không.
func TestBangWorker_Outbox(t *testing.T) {
	d := testDeps()
	d.MQ = &mq.Conn{}
	for ten, canMQ := range map[string]bool{worker.OutboxPublisher: true, worker.OutboxCleanup: false,
		worker.IdempotencyCleanup: false, worker.PaymentExpiry: false, worker.OrderExpiry: false, worker.OrderAutoComplete: false, worker.ReviewAggregation: true, worker.ProductView: true,
		worker.SearchSync: true, worker.SearchCategoryMoved: true, worker.SearchLogPartition: false,
		worker.SearchPopular: false, worker.StockReservation: true, worker.FlashSale: false, worker.FlashSaleMetrics: false,
		worker.NotificationDispatch: true} {
		dong, ok := bangWorker[ten]
		if !ok {
			t.Fatalf("bangWorker thiếu %s", ten)
		}
		if dong.CanMQ != canMQ {
			t.Errorf("%s: CanMQ = %v, muốn %v", ten, dong.CanMQ, canMQ)
		}
		w, err := dong.Tao(d)
		if err != nil || w.Ten != ten || w.Chay == nil || w.Dung == nil || w.Cho == nil {
			t.Errorf("%s: Tao = (%+v, %v)", ten, w, err)
		}
	}
}

// Ba worker flash sale phải dùng client không gửi lại lệnh: gửi lại một lần cộng suất là
// bán quá.
func TestDepsFlashNgam_ClientKhongGuiLai(t *testing.T) {
	d := testDeps()
	d.Redis, d.RedisNgam = appredis.New(d.Cfg), appredis.NewNgam(d.Cfg)
	defer func() { _, _ = d.Redis.Close(), d.RedisNgam.Close() }()
	if got := depsFlashNgam(d).Redis; got != d.RedisNgam || got.Options().MaxRetries != 0 {
		t.Errorf("client gửi lại %d lần", got.Options().MaxRetries)
	}
}

// file-gc (Task 12): không MQ; thiếu MINIO_ENDPOINT/MINIO_BUCKET ⇒ Tao lỗi
// (không boot, như getOrThrow MINIO_* của Nest); đủ ⇒ worker đúng tên.
func TestBangWorker_FileGC(t *testing.T) {
	dong, ok := bangWorker[worker.FileGC]
	if !ok || dong.CanMQ {
		t.Fatalf("bangWorker[file-gc] = (%+v, %v), muốn có dòng, CanMQ false", dong, ok)
	}
	d := testDeps()
	cfg := *d.Cfg
	cfg.MinioEndpoint, cfg.MinioBucket = "", ""
	d.Cfg = &cfg
	if _, err := dong.Tao(d); err == nil {
		t.Fatal("Tao file-gc thiếu MINIO_* không lỗi")
	}
	cfg.MinioEndpoint, cfg.MinioPort, cfg.MinioBucket = "minio.test", 9000, "flashsale"
	w, err := dong.Tao(d)
	if err != nil || w.Ten != worker.FileGC || w.Chay == nil || w.Dung == nil || w.Cho == nil {
		t.Fatalf("Tao file-gc = (%+v, %v)", w, err)
	}
}

// Breaker rabbitmq-publish của outbox-publisher lấy timeout và ngưỡng lỗi từ
// RESILIENCE_RABBITMQ_PUBLISH_TIMEOUT_MS / _ERROR_THR_PCT đã nạp vào Cfg.
func TestCauHinhBreakerPublish_TheoCfg(t *testing.T) {
	d := testDeps()
	d.Cfg.ResilienceRabbitMQPublishTimeoutMS, d.Cfg.ResilienceRabbitMQPublishErrorThrPct = 750, 45
	c := cauHinhBreakerPublish(d)
	if c.Ten != "rabbitmq-publish" || c.Timeout != 750*time.Millisecond || c.NguongLoiPhanTram != 45 {
		t.Errorf("cauHinhBreakerPublish = %+v, muốn timeout 750ms, ngưỡng 45", c)
	}
}

// Hai worker search dùng CHUNG một breaker es-bulk-index cho cả process (Nest:
// breaker dính theo tên trong CircuitBreakerService), timeout theo
// RESILIENCE_ES_BULK_INDEX_TIMEOUT_MS.
func TestBreakerESBulkIndex_DungChung(t *testing.T) {
	datLaiBreakerESBulkIndex(t)
	d := testDeps()
	if a, b := breakerESBulkIndex(d), breakerESBulkIndex(d); a == nil || a != b {
		t.Errorf("breakerESBulkIndex = %p, %p; muốn cùng một breaker", a, b)
	}
}

// Topology khai đúng một lần khi có ≥ 1 worker cần MQ, không khai khi không
// worker nào cần; worker trả về theo thứ tự trong bat.
func TestDungWorkers_TopologyMotLanKhiCanMQ(t *testing.T) {
	nk := &nhatKy{}
	dong := func(ten string, canMQ bool) dongBangWorker {
		return dongBangWorker{CanMQ: canMQ, Tao: func(routerDeps) (worker.Worker, error) {
			return workerGia(ten, nk), nil
		}}
	}
	bang := map[string]dongBangWorker{
		worker.ReviewAggregation: dong(worker.ReviewAggregation, true),
		worker.ProductView:       dong(worker.ProductView, true),
		worker.SearchPopular:     dong(worker.SearchPopular, false),
	}

	soTopo := dungBangGia(t, bang)
	ws, err := dungWorkers(testDeps(), []string{worker.SearchPopular})
	if err != nil || len(ws) != 1 {
		t.Fatalf("dungWorkers(cron) = %d worker, lỗi %v", len(ws), err)
	}
	if *soTopo != 0 {
		t.Errorf("khai topology %d lần khi không worker nào cần MQ, muốn 0", *soTopo)
	}

	soTopo = dungBangGia(t, bang)
	bat := []string{worker.ProductView, worker.SearchPopular, worker.ReviewAggregation}
	ws, err = dungWorkers(testDeps(), bat)
	if err != nil {
		t.Fatalf("dungWorkers lỗi: %v", err)
	}
	if *soTopo != 1 {
		t.Errorf("khai topology %d lần, muốn 1", *soTopo)
	}
	var ten []string
	for _, w := range ws {
		ten = append(ten, w.Ten)
	}
	if !slices.Equal(ten, bat) {
		t.Errorf("thứ tự worker = %v, muốn %v", ten, bat)
	}
	if su := nk.lay(); len(su) != 0 {
		t.Errorf("dungWorkers đã gọi worker (muốn chỉ dựng): %v", su)
	}
}

// Topology lỗi (broker từ chối) ⇒ boot lỗi.
func TestDungWorkers_TopologyLoi_Loi(t *testing.T) {
	dungBangGia(t, map[string]dongBangWorker{
		worker.ProductView: {CanMQ: true, Tao: func(routerDeps) (worker.Worker, error) {
			return workerGia(worker.ProductView, &nhatKy{}), nil
		}},
	})
	khaiTopologyMQ = func(*mq.Conn) error { return mq.ErrMatKetNoi }
	if _, err := dungWorkers(testDeps(), []string{worker.ProductView}); err == nil {
		t.Fatal("topology lỗi mà dungWorkers không lỗi")
	}
}

// Bộ dựng trả worker mang tên khác dòng bảng ⇒ lỗi (dòng đăng ký sai).
func TestDungWorkers_TenWorkerLech_Loi(t *testing.T) {
	dungBangGia(t, map[string]dongBangWorker{
		worker.FileGC: {Tao: func(routerDeps) (worker.Worker, error) {
			return workerGia(worker.SearchPopular, &nhatKy{}), nil
		}},
	})
	if _, err := dungWorkers(testDeps(), []string{worker.FileGC}); err == nil {
		t.Fatal("tên worker lệch dòng bảng mà không lỗi")
	}
}

func TestChayWorkers_GoiChayTheoThuTu(t *testing.T) {
	nk := &nhatKy{}
	ws := []worker.Worker{workerGia("a", nk), workerGia("b", nk)}
	if err := chayWorkers(context.Background(), testDeps().Logger, ws); err != nil {
		t.Fatalf("chayWorkers lỗi: %v", err)
	}
	if su := nk.lay(); !slices.Equal(su, []string{"chay a", "chay b"}) {
		t.Errorf("thứ tự = %v", su)
	}
}

func TestChayWorkers_Loi_DungLaiVaNeuTen(t *testing.T) {
	nk := &nhatKy{}
	hong := workerGia("b", nk)
	hong.Chay = func(context.Context) error { return mq.ErrMatKetNoi }
	ws := []worker.Worker{workerGia("a", nk), hong, workerGia("c", nk)}
	err := chayWorkers(context.Background(), testDeps().Logger, ws)
	if err == nil || !strings.Contains(err.Error(), "b") {
		t.Fatalf("chayWorkers lỗi = %v, muốn lỗi nêu worker b", err)
	}
	if su := nk.lay(); slices.Contains(su, "chay c") {
		t.Errorf("worker sau worker lỗi vẫn chạy: %v", su)
	}
}

// Thứ tự tắt máy: pha 1 workers-stop gọi Dung của MỌI worker, xong pha 1 mới
// tới pha 2 (workers-drain gọi Cho, song song với drain-http), pha 3 (mq-close)
// sau cùng. Đăng ký như run() làm: readiness-flip, http-stop-accepting rồi
// dangKyTatWorkers, rồi drain-http, rồi mq-close.
func TestShutdown_WorkerDungTruocHTTP(t *testing.T) {
	nk := &nhatKy{}
	ws := []worker.Worker{workerGia("a", nk), workerGia("b", nk)}
	sd := lifecycle.NewShutdown(slog.New(slog.NewTextHandler(io.Discard, nil)))
	sd.RegisterPhase1("http-stop-accepting", func(context.Context) error { nk.ghi("pha1 http"); return nil })
	dangKyTatWorkers(sd, ws)
	sd.RegisterPhase2("drain-http", func(context.Context) error { nk.ghi("pha2 http"); return nil })
	sd.RegisterPhase3("mq-close", func(context.Context) error { nk.ghi("pha3 mq"); return nil })

	if err := sd.Run(context.Background(), "SIGTERM"); err != nil {
		t.Fatalf("Run lỗi: %v", err)
	}
	su := nk.lay()
	vt := func(s string) int {
		i := slices.Index(su, s)
		if i < 0 {
			t.Fatalf("thiếu %q trong %v", s, su)
		}
		return i
	}
	for _, dung := range []string{"dung a", "dung b", "pha1 http"} {
		for _, sau := range []string{"cho a", "cho b", "pha2 http"} {
			if vt(dung) > vt(sau) {
				t.Errorf("%q (pha 1) chạy sau %q (pha 2): %v", dung, sau, su)
			}
		}
	}
	for _, cho := range []string{"cho a", "cho b", "pha2 http"} {
		if vt(cho) > vt("pha3 mq") {
			t.Errorf("%q (pha 2) chạy sau mq-close (pha 3): %v", cho, su)
		}
	}
	if vt("dung a") > vt("dung b") || vt("cho a") > vt("cho b") {
		t.Errorf("Dung/Cho không theo thứ tự worker: %v", su)
	}
}

func TestTaoNotificationEmail_ThieuHost_KhongBoot(t *testing.T) {
	d := testDeps()
	cfg := *d.Cfg
	cfg.MailFrom, cfg.SMTPHost, cfg.SMTPPort = "no-reply@fs.test", "", 1025
	d.Cfg = &cfg
	if _, err := dungWorkers(d, []string{worker.NotificationEmail}); err == nil || !strings.Contains(err.Error(), "SMTP_HOST") {
		t.Fatalf("thiếu SMTP_HOST: %v", err)
	}
	cfg.SMTPHost = "smtp.test"
	if ws, err := dungWorkers(d, []string{worker.NotificationEmail}); err != nil || len(ws) != 1 {
		t.Fatalf("đủ cấu hình: %v", err)
	}
	if bangWorker[worker.NotificationEmail].CanMQ {
		t.Error("worker email không cần RabbitMQ")
	}
}
