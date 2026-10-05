package audit

// Unit test của bộ ghi audit (spec SP2 §4.5, A36, A37, A52; hợp đồng 2a §2
// Task 7): Nguon đọc từ request như RequestContext của Nest (khoá bằng corpus
// testdata/audit-nest.jsonl của scripts/probe/p-audit-sql.mjs), dòng ghi, đồng
// hồ đọc một lần lúc gọi, context tách khỏi request, lỗi bị nuốt kèm warn, và
// việc chờ goroutine ghi ở pha drain của lifecycle. Kho giả không chạm
// Postgres; audit_integration_test.go chạy INSERT thật.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/lifecycle"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// khoGia ghi lại mỗi lần GhiAudit: tham số, ctx và ctx.Err() lúc gọi. mo khác
// nil thì mỗi lần gọi chờ một token trên mo trước khi trả loi; batDau nhận
// action khi lần gọi bắt đầu, xong nhận action khi lần gọi trả về.
type khoGia struct {
	mu     sync.Mutex
	tham   []platformdb.GhiAuditParams
	ctx    []context.Context
	errLuc []error
	loi    error
	batDau chan string
	mo     chan struct{}
	xong   chan string
}

func (k *khoGia) GhiAudit(ctx context.Context, arg platformdb.GhiAuditParams) error {
	k.mu.Lock()
	k.tham = append(k.tham, arg)
	k.ctx = append(k.ctx, ctx)
	k.errLuc = append(k.errLuc, ctx.Err())
	k.mu.Unlock()
	if k.batDau != nil {
		k.batDau <- arg.Action
	}
	if k.mo != nil {
		<-k.mo
	}
	if k.xong != nil {
		defer func() { k.xong <- arg.Action }()
	}
	return k.loi
}

// moiBoThu: Bo trên kho giả, log JSON vào bộ đệm, đồng hồ giả now.
func moiBoThu(kho khoAudit, now func() time.Time) (*Bo, *bytes.Buffer) {
	var buf bytes.Buffer
	b := New(nil, now, slog.New(slog.NewJSONHandler(&buf, nil)))
	b.kho = kho
	return b, &buf
}

func dongHoCoDinh(t time.Time) func() time.Time { return func() time.Time { return t } }

// choXong: Cho với trần 3 s (test đỏ nhanh thay vì treo).
func choXong(t *testing.T, b *Bo) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := b.Cho(ctx); err != nil {
		t.Fatalf("Cho: %v", err)
	}
}

// canhBao trả msg của mọi dòng log mức WARN.
func canhBao(t *testing.T, buf *bytes.Buffer) []string {
	t.Helper()
	var out []string
	for _, dong := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(dong) == 0 {
			continue
		}
		var m struct{ Level, Msg string }
		if err := json.Unmarshal(dong, &m); err != nil {
			t.Fatalf("dòng log không phải JSON: %s", dong)
		}
		if m.Level == "WARN" {
			out = append(out, m.Msg)
		}
	}
	return out
}

// trongTran chạy f, Fatal nếu quá tran; trả kết quả và thời gian chạy.
func trongTran[T any](t *testing.T, tran time.Duration, f func() T) (T, time.Duration) {
	t.Helper()
	kq := make(chan T, 1)
	batDau := time.Now()
	go func() { kq <- f() }()
	select {
	case v := <-kq:
		return v, time.Since(batDau)
	case <-time.After(tran):
		t.Fatalf("quá %v", tran)
		var rong T
		return rong, tran
	}
}

// thamPhang là GhiAuditParams với con trỏ đã giải (nil ⇒ "<NULL>") để so.
type thamPhang struct {
	UserID, Action, EntityType, EntityID, NewValue, IP, UA, Corr string
	CreatedAt                                                    time.Time
}

func phang(p platformdb.GhiAuditParams) thamPhang {
	s := func(v *string) string {
		if v == nil {
			return "<NULL>"
		}
		return *v
	}
	nv := "<NULL>"
	if p.NewValue != nil {
		nv = string(p.NewValue)
	}
	return thamPhang{s(p.UserID), p.Action, p.EntityType, p.EntityID, nv, s(p.IpAddress), s(p.UserAgent),
		s(p.CorrelationID), p.CreatedAt}
}

const (
	uidThu = "5b2c0000-0000-7000-8000-000004994100"
	sidThu = "0f8b4c2e-3d1a-4b6f-9e2d-7a5c1b3e9f00"
)

// New: now nil ⇒ clock.NowUTC (created_at là giờ thật, UTC, chẵn mili giây);
// logger nil ⇒ slog.Default(); hạn mỗi lần ghi 5 s (A36); kho là platformdb
// trên pool đưa vào.
func TestNew_MacDinh(t *testing.T) {
	b := New(nil, nil, nil)
	if b.han != 5*time.Second {
		t.Errorf("han = %v, muốn 5s (A36)", b.han)
	}
	if b.logger != slog.Default() {
		t.Error("logger nil không thành slog.Default()")
	}
	if _, la := b.kho.(*platformdb.Queries); !la {
		t.Errorf("kho = %T, muốn *platformdb.Queries", b.kho)
	}
	kho := &khoGia{}
	b.kho = kho
	truoc := time.Now().UTC().Truncate(time.Millisecond)
	b.Ghi(context.Background(), Muc{Action: "user.logout"})
	sau := time.Now().UTC()
	choXong(t, b)
	if len(kho.tham) != 1 {
		t.Fatalf("GhiAudit gọi %d lần, muốn 1", len(kho.tham))
	}
	c := kho.tham[0].CreatedAt
	if c.Before(truoc) || c.After(sau) || c.Nanosecond()%int(time.Millisecond) != 0 || c.Location() != time.UTC {
		t.Errorf("now nil: created_at = %v, muốn giờ thật UTC trong [%v, %v], chẵn mili giây", c, truoc, sau)
	}
}

// Dòng ghi: mọi cột lấy nguyên từ Muc và Nguon; created_at = giờ UTC của đồng
// hồ app cắt về mili giây (đồng hồ giả ở +07, phần nano 999999999 ⇒ .999, không
// làm tròn lên giây sau như cột timestamp(3) sẽ làm).
func TestBoGhi_DongGhi(t *testing.T) {
	gio := time.Date(2026, 10, 5, 10, 20, 30, 999999999, time.FixedZone("ICT", 7*3600))
	kho := &khoGia{}
	b, buf := moiBoThu(kho, dongHoCoDinh(gio))
	b.Ghi(context.Background(), Muc{
		UserID:     uidThu,
		Action:     "user.refresh_token.reuse_detected",
		EntityType: "User",
		EntityID:   uidThu,
		NewValue:   json.RawMessage(`{"sid":"` + sidThu + `","reason":"missing_session"}`),
		Nguon:      Nguon{IP: "10.120.5.9", UserAgent: "Mozilla/5.0 thu", CorrelationID: "corr-dong-ghi"},
	})
	choXong(t, b)

	muon := thamPhang{
		UserID: uidThu, Action: "user.refresh_token.reuse_detected", EntityType: "User", EntityID: uidThu,
		NewValue: `{"sid":"` + sidThu + `","reason":"missing_session"}`,
		IP:       "10.120.5.9", UA: "Mozilla/5.0 thu", Corr: "corr-dong-ghi",
		CreatedAt: time.Date(2026, 10, 5, 3, 20, 30, 999000000, time.UTC),
	}
	if len(kho.tham) != 1 || phang(kho.tham[0]) != muon {
		t.Fatalf("tham số = %+v, muốn [%+v]", kho.tham, muon)
	}
	if kho.tham[0].CreatedAt.Location() != time.UTC {
		t.Errorf("created_at ở múi %v, muốn UTC (pgx gửi giờ treo tường)", kho.tham[0].CreatedAt.Location())
	}
	if buf.Len() != 0 {
		t.Errorf("ghi thành công mà có log: %s", buf.String())
	}
}

// user_id "" ⇒ NULL (login.failed của 2b: Prisma bỏ cột); new_value nil ⇒
// NULL. ip_address, user_agent, correlation_id rỗng vẫn là chuỗi rỗng, không
// NULL (NULL chỉ ở anonymize, 2c).
func TestBoGhi_RongVaNil(t *testing.T) {
	kho := &khoGia{}
	b, _ := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	b.Ghi(context.Background(), Muc{Action: "user.login.failed", EntityType: "User", EntityID: "ai@do.vn"})
	choXong(t, b)
	if len(kho.tham) != 1 {
		t.Fatalf("GhiAudit gọi %d lần, muốn 1", len(kho.tham))
	}
	p := kho.tham[0]
	if p.UserID != nil || p.NewValue != nil {
		t.Errorf("user_id = %v, new_value = %q, muốn cả hai NULL", p.UserID, p.NewValue)
	}
	for ten, v := range map[string]*string{"ip_address": p.IpAddress, "user_agent": p.UserAgent, "correlation_id": p.CorrelationID} {
		if v == nil || *v != "" {
			t.Errorf("%s = %v, muốn chuỗi rỗng (không NULL)", ten, v)
		}
	}
}

// new_value được chép lúc gọi: bên gọi sửa slice sau khi Ghi trả về (lúc
// INSERT còn chưa chạy) không đổi dòng ghi, như maskPiiDeep của Nest trả object
// mới đồng bộ.
func TestBoGhi_ChepNewValue(t *testing.T) {
	kho := &khoGia{batDau: make(chan string, 1), mo: make(chan struct{})}
	b, _ := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	nv := []byte(`{"sid":"a"}`)
	b.Ghi(context.Background(), Muc{Action: "user.logout", NewValue: nv})
	copy(nv, `{"sid":"b"}`)
	<-kho.batDau
	kho.mo <- struct{}{}
	choXong(t, b)
	if got := string(kho.tham[0].NewValue); got != `{"sid":"a"}` {
		t.Errorf("new_value = %s, muốn {\"sid\":\"a\"} (giá trị lúc gọi Ghi)", got)
	}
}

// Đồng hồ đọc ĐÚNG MỘT lần mỗi Ghi, đồng bộ trong Ghi: hai lần Ghi trong lúc
// INSERT còn treo đã đọc đủ hai lần; đồng hồ chạy tiếp trước khi INSERT chạy
// không đổi created_at; goroutine không đọc thêm.
func TestBoGhi_DocDongHoMotLanLucGoi(t *testing.T) {
	goc := time.Date(2026, 10, 5, 1, 2, 3, 0, time.UTC)
	var soLan atomic.Int64
	now := func() time.Time { return goc.Add(time.Duration(soLan.Add(1)) * time.Second) }
	kho := &khoGia{batDau: make(chan string, 2), mo: make(chan struct{})}
	b, _ := moiBoThu(kho, now)

	b.Ghi(context.Background(), Muc{Action: "a"})
	b.Ghi(context.Background(), Muc{Action: "b"})
	if n := soLan.Load(); n != 2 {
		t.Fatalf("sau hai lần Ghi (INSERT còn treo), đồng hồ đọc %d lần, muốn 2", n)
	}
	soLan.Store(100)
	<-kho.batDau
	<-kho.batDau
	kho.mo <- struct{}{}
	kho.mo <- struct{}{}
	choXong(t, b)
	if n := soLan.Load(); n != 100 {
		t.Errorf("goroutine ghi đọc thêm đồng hồ %d lần", n-100)
	}
	var got []time.Time
	for _, p := range kho.tham {
		got = append(got, p.CreatedAt)
	}
	slices.SortFunc(got, func(x, y time.Time) int { return x.Compare(y) })
	muon := []time.Time{goc.Add(time.Second), goc.Add(2 * time.Second)}
	if !slices.EqualFunc(got, muon, time.Time.Equal) {
		t.Errorf("created_at = %v, muốn %v (giá trị lúc gọi Ghi)", got, muon)
	}
}

type khoaCtxThu struct{}

// Goroutine chạy dưới WithTimeout(WithoutCancel(ctx), 5 s) (A36, A37): request
// đã huỷ (client ngắt, handler trả về) vẫn ghi; giữ giá trị của request; hạn 5 s
// đếm từ lúc ghi; ctx bị huỷ sau khi ghi xong (không rò timer).
func TestBoGhi_CtxTachKhoiRequest(t *testing.T) {
	kho := &khoGia{}
	b, _ := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), khoaCtxThu{}, "req-1"))
	cancel()
	truoc := time.Now()
	b.Ghi(ctx, Muc{Action: "user.logout"})
	choXong(t, b)

	if len(kho.ctx) != 1 {
		t.Fatalf("GhiAudit gọi %d lần, muốn 1", len(kho.ctx))
	}
	c := kho.ctx[0]
	if kho.errLuc[0] != nil {
		t.Errorf("ctx lúc ghi đã xong (%v): request huỷ không được làm mất dòng audit", kho.errLuc[0])
	}
	if v, _ := c.Value(khoaCtxThu{}).(string); v != "req-1" {
		t.Errorf("ctx mất giá trị của request: %q", v)
	}
	han, co := c.Deadline()
	if !co || han.Before(truoc.Add(5*time.Second)) || han.After(time.Now().Add(5*time.Second)) {
		t.Errorf("hạn = %v (có: %v), muốn 5 s kể từ lúc ghi", han, co)
	}
	if c.Err() == nil {
		t.Error("ctx của lần ghi chưa bị huỷ sau khi ghi xong")
	}
}

// Lỗi INSERT (uuid hỏng, DB sập, hết hạn) bị nuốt: đúng một warn
// `AuditLog write failed: <msg>` cho mỗi lần, cùng chữ với Nest
// (audit.service.ts:54-57), không log nào khác.
func TestBoGhi_LoiNuotVaCanhBao(t *testing.T) {
	const msg = `ERROR: invalid input syntax for type uuid: "abc" (SQLSTATE 22P02)`
	kho := &khoGia{loi: errors.New(msg)}
	b, buf := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	b.Ghi(context.Background(), Muc{UserID: "abc", Action: "user.refresh_token.reuse_detected"})
	b.Ghi(context.Background(), Muc{UserID: "abc", Action: "user.logout"})
	choXong(t, b)

	muon := []string{"AuditLog write failed: " + msg, "AuditLog write failed: " + msg}
	if got := canhBao(t, buf); !slices.Equal(got, muon) {
		t.Errorf("warn = %q, muốn %q", got, muon)
	}
	if got := strings.Count(buf.String(), "\n"); got != 2 {
		t.Errorf("có %d dòng log, muốn 2 (chỉ hai warn):\n%s", got, buf.String())
	}
}

// khoPanic: GhiAudit panic (lỗi lập trình trong driver, pool nil).
type khoPanic struct{ soLan atomic.Int32 }

func (k *khoPanic) GhiAudit(context.Context, platformdb.GhiAuditParams) error {
	k.soLan.Add(1)
	panic("pg nổ")
}

// Goroutine ghi panic: không sập tiến trình, log Error kèm stack cho từng lần,
// bộ đếm vẫn giảm nên Cho trả nil; Bo dùng tiếp được.
func TestBoGhi_PanicKhongSapTienTrinh(t *testing.T) {
	kho := &khoPanic{}
	b, buf := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	b.Ghi(context.Background(), Muc{Action: "user.token.refreshed"})
	b.Ghi(context.Background(), Muc{Action: "user.logout"})
	choXong(t, b)
	if got := kho.soLan.Load(); got != 2 {
		t.Fatalf("GhiAudit gọi %d lần, muốn 2", got)
	}
	var soLoi int
	for _, d := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var r struct {
			Level, Msg, Panic, Stack string
		}
		if err := json.Unmarshal([]byte(d), &r); err != nil {
			t.Fatalf("dòng log không phải JSON: %s", d)
		}
		if r.Level != "ERROR" || r.Msg != "audit: lần ghi panic" || r.Panic != "pg nổ" ||
			!strings.Contains(r.Stack, "GhiAudit") {
			t.Errorf("log = %s, muốn ERROR `audit: lần ghi panic` kèm panic và stack", d)
			continue
		}
		soLoi++
	}
	if soLoi != 2 {
		t.Errorf("có %d dòng log Error hợp lệ, muốn 2:\n%s", soLoi, buf.String())
	}
	if b.dem.n != 0 {
		t.Errorf("bộ đếm = %d sau khi mọi lần ghi panic, muốn 0", b.dem.n)
	}
}

// Fire-and-forget: Ghi trả về ngay khi INSERT còn treo; Cho chờ đúng những lần
// ghi đang chạy, ctx xong trước thì trả lỗi bọc ctx.Err() kèm số lần còn lại.
func TestBoCho_ChoGoroutineGhi(t *testing.T) {
	kho := &khoGia{batDau: make(chan string, 4), mo: make(chan struct{})}
	b, _ := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))

	daHuy, huy := context.WithCancel(context.Background())
	huy()
	if err := b.Cho(daHuy); err != nil {
		t.Fatalf("chưa có lần ghi nào: Cho = %v, muốn nil ngay cả khi ctx đã huỷ", err)
	}

	// Ghi trả về ngay dù INSERT còn treo: Nest không await auditLog.create.
	trongTran(t, time.Second, func() struct{} {
		b.Ghi(context.Background(), Muc{Action: "a"})
		b.Ghi(context.Background(), Muc{Action: "b"})
		return struct{}{}
	})
	<-kho.batDau
	<-kho.batDau

	err, _ := trongTran(t, time.Second, func() error { return b.Cho(daHuy) })
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "còn 2 lần ghi chưa xong") {
		t.Errorf("hai lần ghi đang treo, ctx đã huỷ: Cho = %v, muốn lỗi context.Canceled `còn 2 lần ghi chưa xong`", err)
	}
	quaHan, huy2 := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer huy2()
	if err, _ := trongTran(t, time.Second, func() error { return b.Cho(quaHan) }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("ctx quá hạn: Cho = %v, muốn context.DeadlineExceeded", err)
	}

	kho.mo <- struct{}{}
	kho.mo <- struct{}{}
	choXong(t, b)
	if err := b.Cho(daHuy); err != nil {
		t.Errorf("mọi lần ghi đã xong: Cho = %v, muốn nil", err)
	}
}

// Lần ghi bắt đầu trong lúc Cho đang chờ cũng được chờ (request còn bay ở pha
// 2 vẫn gọi Ghi); dùng lại Bo sau khi Cho đã trả về.
func TestBoCho_GhiTrongLucDangCho(t *testing.T) {
	kho := &khoGia{batDau: make(chan string, 4), mo: make(chan struct{}), xong: make(chan string, 4)}
	b, _ := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))

	b.Ghi(context.Background(), Muc{Action: "a"})
	<-kho.batDau
	kq := make(chan error, 1)
	go func() { kq <- b.Cho(context.Background()) }()
	b.Ghi(context.Background(), Muc{Action: "b"})
	<-kho.batDau

	kho.mo <- struct{}{}
	<-kho.xong
	select {
	case err := <-kq:
		t.Fatalf("Cho trả về (%v) khi lần ghi thứ hai còn chạy", err)
	case <-time.After(50 * time.Millisecond):
	}
	kho.mo <- struct{}{}
	select {
	case err := <-kq:
		if err != nil {
			t.Fatalf("Cho = %v, muốn nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Cho treo sau khi mọi lần ghi đã xong")
	}

	b.Ghi(context.Background(), Muc{Action: "c"})
	<-kho.batDau
	kho.mo <- struct{}{}
	choXong(t, b)
	if got := len(kho.tham); got != 3 {
		t.Errorf("ghi %d dòng, muốn 3", got)
	}
}

// Bộ đếm về 0 rồi rời 0 ngay (một lần ghi xong đúng lúc lần khác bắt đầu)
// trong khi cho đang chờ trên kênh của lượt cũ: kênh cũ đóng nhưng cho phải
// chờ tiếp lần ghi mới. Đây là chỗ sync.WaitGroup panic. Test dựng đúng thứ tự
// đó bằng cách giữ khoá của bộ đếm qua cả hai thao tác xong() và them().
func TestBoDemViec_VeKhongRoiRoiLaiChoTiep(t *testing.T) {
	var b boDemViec
	b.them()
	kq := make(chan error, 1)
	go func() { kq <- b.cho(context.Background()) }()
	time.Sleep(20 * time.Millisecond) // để cho kịp chờ trên kênh của lượt đầu

	b.mu.Lock()
	b.n--
	close(b.het) // như xong(): về 0
	b.het = make(chan struct{})
	b.n++ // như them(): rời 0
	b.mu.Unlock()
	select {
	case err := <-kq:
		t.Fatalf("cho trả về (%v) khi còn một việc đang chạy", err)
	case <-time.After(50 * time.Millisecond):
	}

	b.xong()
	select {
	case err := <-kq:
		if err != nil {
			t.Fatalf("cho = %v, muốn nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cho treo sau khi việc cuối đã xong")
	}
}

// ctxDoneGoiHam: ctx đã huỷ, lần đầu Done() được gọi thì chạy khi (trước khi
// trả kênh đã đóng). boDemViec.cho gọi Done() lúc dựng select, SAU khi đã chụp
// n > 0 và kênh het: khi = xong() làm n về 0 và đóng het ngay lúc đó, nên cả
// hai nhánh của select cùng sẵn sàng và Go chọn ngẫu nhiên.
type ctxDoneGoiHam struct {
	context.Context
	khi  func()
	once sync.Once
	done chan struct{}
}

func moiCtxDoneGoiHam(khi func()) *ctxDoneGoiHam {
	c := &ctxDoneGoiHam{Context: context.Background(), khi: khi, done: make(chan struct{})}
	close(c.done)
	return c
}

func (c *ctxDoneGoiHam) Done() <-chan struct{} {
	c.once.Do(c.khi)
	return c.done
}

func (c *ctxDoneGoiHam) Err() error { return context.Canceled }

// ctx xong ĐÚNG lúc việc cuối xong: select có thể chọn nhánh ctx, nhưng n đã
// về 0 nên cho vẫn trả nil, không báo lỗi giả "còn 0 lần ghi". Mỗi lượt chọn
// nhánh ctx với xác suất 1/2; 200 lượt thì bản lỗi gần như chắc chắn đỏ.
func TestBoDemViec_CtxXongCungLucVeKhong(t *testing.T) {
	for i := range 200 {
		var b boDemViec
		b.them()
		if err := b.cho(moiCtxDoneGoiHam(b.xong)); err != nil {
			t.Fatalf("lượt %d: cho = %v, muốn nil (việc cuối đã xong khi ctx xong)", i, err)
		}
		if b.n != 0 {
			t.Fatalf("lượt %d: n = %d sau khi xong, muốn 0", i, b.n)
		}
	}
}

// khoThuTu ghi "insert-xong:<action>" vào nhật ký dùng chung TRƯỚC khi
// GhiAudit trả về, tức trước khi goroutine ghi báo xong.
type khoThuTu struct {
	*khoGia
	ghiLai func(string)
}

func (k khoThuTu) GhiAudit(ctx context.Context, arg platformdb.GhiAuditParams) error {
	err := k.khoGia.GhiAudit(ctx, arg)
	k.ghiLai("insert-xong:" + arg.Action)
	return err
}

// Shutdown thật của lifecycle: Cho đăng ký ở pha 2 (drain, tên "drain-audit"
// như wire_iam.go của Task 9) giữ pha 3 (đóng pool) lại tới khi INSERT đang
// chạy xong — dòng audit không bị cắt khi tắt tiến trình.
func TestBoCho_ShutdownPha2ChoGhi(t *testing.T) {
	var mu sync.Mutex
	var thuTu []string
	ghiLai := func(s string) {
		mu.Lock()
		thuTu = append(thuTu, s)
		mu.Unlock()
	}
	kho := &khoGia{batDau: make(chan string, 1), mo: make(chan struct{})}
	b, _ := moiBoThu(khoThuTu{kho, ghiLai}, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))

	sd := lifecycle.NewShutdown(slog.New(slog.NewJSONHandler(io.Discard, nil)))
	sd.RegisterPhase2("drain-audit", b.Cho)
	sd.RegisterPhase3("pg-close", func(context.Context) error { ghiLai("pg-close"); return nil })

	b.Ghi(context.Background(), Muc{Action: "user.logout"})
	<-kho.batDau
	xong := make(chan struct{})
	go func() { _ = sd.Run(context.Background(), "SIGTERM"); close(xong) }()

	select {
	case <-xong:
		t.Fatal("shutdown xong khi INSERT còn chạy")
	case <-time.After(50 * time.Millisecond):
	}
	kho.mo <- struct{}{}
	select {
	case <-xong:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown treo sau khi INSERT xong")
	}
	mu.Lock()
	defer mu.Unlock()
	if muon := []string{"insert-xong:user.logout", "pg-close"}; !slices.Equal(thuTu, muon) {
		t.Errorf("thứ tự = %q, muốn %q (pha 3 chỉ chạy sau khi INSERT xong)", thuTu, muon)
	}
}

// docNguon chạy NguonTu sau middleware.CorrelationID (như chuỗi middleware
// của router) trên request r.
func docNguon(r *http.Request) Nguon {
	var ng Nguon
	middleware.CorrelationID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ng = NguonTu(r)
	})).ServeHTTP(httptest.NewRecorder(), r)
	return ng
}

// NguonTu theo RequestContext của Nest (correlation-id.middleware.ts:10-21,
// spec §4.5, A52): ip = phần tử phải nhất của XFF (không XFF ⇒ host của
// RemoteAddr, ID-005); user_agent = dòng đầu (kể cả rỗng), vắng ⇒ "unknown";
// correlation_id = X-Correlation-ID gửi lên hoặc "req-<uuid v4>"; byte của cả
// ba đọc theo latin1.
func TestNguonTu_CacCa(t *testing.T) {
	for _, c := range []struct {
		ten    string
		header map[string][]string
		muon   Nguon // CorrelationID "" ⇒ kiểm dạng req-<uuid>
	}{
		{"không UA, không XFF", nil, Nguon{IP: "192.0.2.1", UserAgent: "unknown"}},
		{"UA rỗng giữ rỗng", map[string][]string{"User-Agent": {""}}, Nguon{IP: "192.0.2.1", UserAgent: ""}},
		{"hai dòng UA ⇒ dòng đầu", map[string][]string{"User-Agent": {"a", "b"}}, Nguon{IP: "192.0.2.1", UserAgent: "a"}},
		{"dòng đầu rỗng vẫn thắng", map[string][]string{"User-Agent": {"", "b"}}, Nguon{IP: "192.0.2.1", UserAgent: ""}},
		{"UA byte UTF-8 đọc theo latin1", map[string][]string{"User-Agent": {"\xe1\xba\xa1 \xff"}},
			Nguon{IP: "192.0.2.1", UserAgent: "\xc3\xa1\xc2\xba\xc2\xa1 \xc3\xbf"}},
		{"XFF phần tử phải nhất, correlation gửi lên",
			map[string][]string{"X-Forwarded-For": {"1.1.1.1, 10.120.5.9"}, "X-Correlation-Id": {"corr-thu"}, "User-Agent": {"ua"}},
			Nguon{IP: "10.120.5.9", UserAgent: "ua", CorrelationID: "corr-thu"}},
		{"XFF hai dòng nối như Node", map[string][]string{"X-Forwarded-For": {"1.1.1.1", "10.120.5.10 "}},
			Nguon{IP: "10.120.5.10", UserAgent: "unknown"}},
		{"XFF và correlation byte cao đọc theo latin1",
			map[string][]string{"X-Forwarded-For": {"10.1.\xe9.\xff"}, "X-Correlation-Id": {"c-\xe9"}},
			Nguon{IP: "10.1.\xc3\xa9.\xc3\xbf", UserAgent: "unknown", CorrelationID: "c-\xc3\xa9"}},
	} {
		t.Run(c.ten, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
			for k, v := range c.header {
				r.Header[k] = v
			}
			got := docNguon(r)
			if c.muon.CorrelationID == "" {
				if !strings.HasPrefix(got.CorrelationID, "req-") || len(got.CorrelationID) != 40 {
					t.Errorf("correlation_id = %q, muốn req-<uuid v4>", got.CorrelationID)
				}
				got.CorrelationID = ""
			}
			if got != c.muon {
				t.Errorf("NguonTu = %+v, muốn %+v", got, c.muon)
			}
		})
	}
}

// caNest là một dòng của testdata/audit-nest.jsonl, do
// scripts/probe/p-audit-sql.mjs sinh từ AuditService.log THẬT của Nest (Express
// của Nest với trust proxy 1, CorrelationIdMiddleware, Prisma THẬT; đồng hồ
// đứng yên): một request HTTP thô và dòng audit Nest ghi cho nó.
type caNest struct {
	Ca     string `json:"ca"`
	YeuCau string `json:"yeuCau"` // base64 byte request HTTP thô
	Muc    struct {
		UserID       *string `json:"userId"`
		Action       string  `json:"action"`
		EntityType   string  `json:"entityType"`
		EntityID     string  `json:"entityId"`
		NewValueJSON string  `json:"newValueJSON"`
	} `json:"muc"`
	Nguon struct { // ba cột chung Nest ghi
		IP            string `json:"ip"`
		UserAgent     string `json:"userAgent"`
		CorrelationID string `json:"correlationId"`
	} `json:"nguon"`
	DongHoMs int64    `json:"dongHoMs"`
	SQL      string   `json:"sql"`    // câu Prisma nguyên văn
	ThamSo   []string `json:"thamSo"` // tham số trên dây (node-pg gửi chuỗi, kiểu do PG suy)
}

// docCorpusNest đọc corpus, kiểm dòng đầu `_dau` (hợp đồng 2a "Cách viết phần
// plan": Node v24.15.0, đúng script, "KHÔNG sửa tay") và số ca.
func docCorpusNest(t *testing.T) []caNest {
	t.Helper()
	b, err := os.ReadFile("testdata/audit-nest.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	dong := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	var dau struct {
		Dau *struct{ Node, Script, GhiChu string } `json:"_dau"`
	}
	if err := json.Unmarshal([]byte(dong[0]), &dau); err != nil || dau.Dau == nil || dau.Dau.Node != "v24.15.0" ||
		dau.Dau.Script != "scripts/probe/p-audit-sql.mjs" || dau.Dau.GhiChu != "Sinh từ Node — KHÔNG sửa tay" {
		t.Fatalf("dòng đầu corpus sai: %s", dong[0])
	}
	var ds []caNest
	for _, d := range dong[1:] {
		var c caNest
		dec := json.NewDecoder(strings.NewReader(d))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			t.Fatalf("dòng corpus hỏng: %v: %s", err, d)
		}
		ds = append(ds, c)
	}
	if len(ds) != 18 {
		t.Fatalf("corpus có %d ca, muốn 18", len(ds))
	}
	return ds
}

// guiTho gửi đúng byte request tới srv qua một kết nối TCP mới và trả status.
func guiTho(t *testing.T, srv *httptest.Server, byteYC []byte) int {
	t.Helper()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write(byteYC); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res.StatusCode
}

// Cùng byte request ⇒ cùng ba cột chung với Nest: mỗi request thô của corpus
// gửi qua server HTTP thật của Go (parser net/http, middleware.CorrelationID)
// ra đúng ip, user_agent, correlation_id mà RequestContext của Nest ghi. Phủ:
// user_agent vắng ⇒ "unknown", rỗng, hai dòng (dòng đầu thắng, kể cả rỗng),
// khoảng trắng và tab hai đầu, byte ≥ 0x80; XFF hai dòng, byte ≥ 0x80 trong
// XFF và X-Correlation-ID (latin1).
func TestNguonTu_KhopNestTheoCorpus(t *testing.T) {
	ds := docCorpusNest(t)
	kq := make(chan Nguon, 1)
	srv := httptest.NewServer(middleware.CorrelationID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kq <- NguonTu(r)
		w.WriteHeader(http.StatusCreated)
	})))
	defer srv.Close()
	for _, c := range ds {
		byteYC, err := base64.StdEncoding.DecodeString(c.YeuCau)
		if err != nil {
			t.Fatal(err)
		}
		if st := guiTho(t, srv, byteYC); st != http.StatusCreated {
			t.Fatalf("%s: status %d, muốn 201 (server Go từ chối request?)", c.Ca, st)
		}
		if got, muon := <-kq, Nguon(c.Nguon); got != muon {
			t.Errorf("%s: NguonTu = %+q, Nest = %+q", c.Ca, got, muon)
		}
	}
}

// piiFieldNames chép PII_FIELD_NAMES của Nest (common/pii/pii.constants.ts),
// danh sách khoá mà maskPiiDeep mask trong new_value.
var piiFieldNames = []string{
	"email", "phone", "phoneNumber", "phone_number", "idNumber", "id_number", "cmnd", "cccd",
	"password", "passwordHash", "password_hash", "refreshToken", "refresh_token", "accessToken",
	"access_token", "token", "jwt", "apiKey", "api_key", "secret",
	"address", "streetAddress", "street_address",
}

// maskPiiDeep không làm ở 2a (hợp đồng 2a §2 Task 7): payload của ba action
// 2a chỉ có khoá sid, reason — không khoá nào thuộc PII_FIELD_NAMES, nên Nest
// lưu nguyên. Bo cũng ghi nguyên byte bên gọi đưa.
func TestGhi_PayloadAuth2a_KhongCoKhoaPII(t *testing.T) {
	for _, k := range []string{"sid", "reason"} {
		if slices.Contains(piiFieldNames, k) {
			t.Fatalf("khoá %q thuộc PII_FIELD_NAMES: 2a phải port maskPiiDeep", k)
		}
	}
	payload := []string{
		`{"sid":"` + sidThu + `"}`,
		`{"sid":"` + sidThu + `","reason":"missing_session"}`,
		`{"sid":"` + sidThu + `","reason":"refresh_token_reuse_detected"}`,
	}
	kho := &khoGia{}
	b, _ := moiBoThu(kho, dongHoCoDinh(time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)))
	for _, p := range payload {
		b.Ghi(context.Background(), Muc{Action: "user.refresh_token.reuse_detected", NewValue: json.RawMessage(p)})
	}
	choXong(t, b)
	var got []string
	for _, p := range kho.tham {
		got = append(got, string(p.NewValue))
	}
	slices.Sort(got)
	slices.Sort(payload)
	if !slices.Equal(got, payload) {
		t.Errorf("new_value = %q, muốn nguyên byte %q", got, payload)
	}
}

// Correlation id đã được middleware đọc theo luật Node (latin1 một lần, nhiều
// dòng nối ", "); NguonTu lấy thẳng, không giải latin1 lần hai (Task 14).
func TestNguonTu_CorrelationMotLanGiaiLatin1(t *testing.T) {
	for _, c := range []struct {
		ten  string
		dong []string
		muon string
	}{
		{"byte E9 ⇒ é (không Ã©)", []string{"\xe9"}, "\xc3\xa9"},
		{"hai dòng nối ', '", []string{"a", "b"}, "a, b"},
	} {
		t.Run(c.ten, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
			r.Header["X-Correlation-Id"] = c.dong
			if got := docNguon(r).CorrelationID; got != c.muon {
				t.Errorf("CorrelationID = %q, muốn %q", got, c.muon)
			}
		})
	}
}
