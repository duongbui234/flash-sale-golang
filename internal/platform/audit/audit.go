// Package audit port AuditService.log của Nest (core/audit/audit.service.ts:29-58)
// cho bảng platform.audit_logs (spec SP2 §4.5, A36; hợp đồng 2a §2 Task 7):
// mỗi lần gọi ghi một dòng, fire-and-forget, lỗi INSERT bị nuốt.
//
// new_value đi qua MaskPiiDeep (mask.go, bản port maskPiiDeep của
// common/pii/pii.masker.ts; spec SP2 §12.1 M6) lúc gọi, như Nest. Chỉ
// user.registered (2b, {"email"}) có key PII; new_value của 2a ({"sid"},
// {"sid","reason"}) và của user.login.* ({"ip"}, {"ip","reason"}) không có
// key nào thuộc PII_FIELD_NAMES nên đi ra trùng từng byte. Audit của anonymize
// (2c) không đi qua đây: iam/auth ghi thẳng trong transaction (A22).
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/platformdb"
)

// hanGhi là hạn của một lần ghi, bọc cả lấy kết nối lẫn câu INSERT (A36).
// Nest không có hạn này (Prisma chờ tới khi xong).
const hanGhi = 5 * time.Second

// uaVang là user_agent khi request không có header User-Agent:
// `req.headers['user-agent'] ?? 'unknown'` (correlation-id.middleware.ts:20).
const uaVang = "unknown"

// Nguon là phần request mà AuditService đọc từ RequestContext của Nest
// (correlation-id.middleware.ts:10-21): ba cột chung ip_address, user_agent,
// correlation_id. Ở 2a cả ba luôn có giá trị (NULL chỉ ở anonymize, 2c).
type Nguon struct {
	IP            string // req.ip: httpx.ClientIP (phần tử phải nhất của XFF; ID-005 khi vắng XFF), đọc theo latin1
	UserAgent     string // dòng ĐẦU của User-Agent, đọc theo latin1; có mặt (kể cả "") thì giữ, vắng ⇒ "unknown"
	CorrelationID string // middleware.CorrelationIDFrom(r.Context()): middleware đã đọc theo luật Node
}

// NguonTu đọc Nguon từ request. Handler gọi TRƯỚC khi chạy service dưới
// context.WithoutCancel (A37), như Nest chụp RequestContext đồng bộ.
//
// Node đọc mọi byte header theo latin1 (A52), nên IP và User-Agent đi qua
// httpx.ChuoiHeaderNode (correlation id đã được middleware.CorrelationID đọc
// theo luật Node, gộp dòng và giải latin1 đúng một lần, nên lấy thẳng, không
// giải lần hai): byte ≥ 0x80 thành U+0080–U+00FF như Nest ghi, và cột
// text luôn nhận UTF-8 hợp lệ (byte thô sẽ làm INSERT lỗi 22021, mất dòng). Các
// dấu phân cách mà ClientIP tách theo (",", " ") đều là ASCII, nên đọc latin1
// sau khi tách cũng ra đúng req.ip của Node. User-Agent: Node bỏ dòng trùng
// (giữ dòng đầu, kể cả khi dòng đầu rỗng); `??` chỉ thay undefined, nên header
// rỗng vẫn là "". Corpus testdata/audit-nest.jsonl khoá cả ba.
func NguonTu(r *http.Request) Nguon {
	ua := uaVang
	if dong := r.Header.Values("User-Agent"); len(dong) > 0 {
		ua = httpx.ChuoiHeaderNode(dong[0])
	}
	return Nguon{
		IP:            httpx.ChuoiHeaderNode(httpx.ClientIP(r)),
		UserAgent:     ua,
		CorrelationID: middleware.CorrelationIDFrom(r.Context()),
	}
}

// Muc là một dòng audit (AuditEntry của Nest).
type Muc struct {
	UserID     string // "" ⇒ NULL (2b login.failed); bind dạng text, PG tự parse uuid như Prisma
	Action     string // "user.token.refreshed" | "user.refresh_token.reuse_detected" | "user.logout" (2a); "user.login.*", "user.registered" (2b)
	EntityType string // "User"
	EntityID   string
	OldValue   json.RawMessage // như NewValue; auth luôn nil (spec SP2 §4.5), feature-flag ghi bản trước (spec SP3 §9.4)
	NewValue   json.RawMessage // văn bản JSON CHƯA mask (Ghi tự mask); nil ⇒ NULL
	Nguon      Nguon
}

// khoAudit là phần platformdb mà Bo cần; test thay bằng bản giả.
type khoAudit interface {
	GhiAudit(ctx context.Context, arg platformdb.GhiAuditParams) error
}

// Bo ghi audit bất đồng bộ. Mỗi lần ghi chạy trong một goroutine được đếm;
// Cho chờ chúng ở pha 2 (drain) của lifecycle, trước khi pool Postgres đóng ở
// pha 3 (cmd/api đăng ký qua routerDeps.ChoPha2, Task 9).
type Bo struct {
	kho    khoAudit
	now    func() time.Time
	logger *slog.Logger
	han    time.Duration // production: hanGhi; test rút ngắn
	dem    boDemViec
}

// New dựng Bo trên pool Postgres của app. now nil ⇒ clock.NowUTC; logger nil
// ⇒ slog.Default().
func New(pool *pgxpool.Pool, now func() time.Time, logger *slog.Logger) *Bo {
	if now == nil {
		now = clock.NowUTC
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Bo{kho: platformdb.New(pool), now: now, logger: logger, han: hanGhi}
}

// Ghi dựng dòng NGAY lúc gọi rồi INSERT trong goroutine, không chờ:
//   - created_at = now() đọc đúng một lần, đồng bộ, đổi sang UTC rồi cắt về
//     mili giây như Date của JS (pgx gửi giờ treo tường của time.Time cho cột
//     timestamp; cột timestamp(3) tự làm TRÒN nên phải cắt trước);
//   - user_id "" ⇒ NULL; old_value, new_value = maskGiaTri (mask đồng bộ, kết quả là
//     vùng nhớ mới: bên gọi sửa slice sau khi Ghi trả về không đổi dòng);
//     ip_address, user_agent, correlation_id luôn có giá trị, kể cả "".
//
// Goroutine chạy dưới context.WithTimeout(context.WithoutCancel(ctx), 5 s):
// giữ giá trị của request nhưng không bị huỷ khi client ngắt hay handler trả
// về. Lỗi (uuid hỏng 22P02, DB sập, hết hạn) ⇒ log warn `AuditLog write
// failed` rồi nuốt (Nest log error, audit.service.ts:54-57; A36 chọn warn).
// Warn chỉ mang action và nhãn cố định của pg.NhanLoi: SQLSTATE của lỗi
// Postgres; lỗi khác thêm loai — het_han, huy hay kiểu lỗi %T. Chữ lỗi của pgx
// có thể trích giá trị cột — entity_id của user.login.failed là email, user_id
// không phải uuid nằm nguyên trong thông điệp 22P02. Panic trong goroutine
// được bắt và log Error kèm KIỂU giá trị panic (%T: giá trị có thể trích tham
// số của câu) và stack; bộ đếm vẫn giảm nên Cho không treo.
func (b *Bo) Ghi(ctx context.Context, m Muc) {
	ng := m.Nguon
	tham := platformdb.GhiAuditParams{
		UserID:        nilKhiRong(m.UserID),
		Action:        m.Action,
		EntityType:    m.EntityType,
		EntityID:      m.EntityID,
		OldValue:      b.maskGiaTri(ctx, m.Action, m.OldValue),
		NewValue:      b.maskGiaTri(ctx, m.Action, m.NewValue),
		IpAddress:     &ng.IP,
		UserAgent:     &ng.UserAgent,
		CorrelationID: &ng.CorrelationID,
		CreatedAt:     b.now().UTC().Truncate(time.Millisecond),
	}
	b.dem.them()
	go func() {
		defer b.dem.xong() // chạy SAU khi recover đã log
		defer func() {
			if r := recover(); r != nil {
				b.logger.ErrorContext(ctx, "audit: lần ghi panic",
					slog.String("panic", fmt.Sprintf("%T", r)),
					slog.String("stack", string(debug.Stack())))
			}
		}()
		ctxGhi, cancel := context.WithTimeout(context.WithoutCancel(ctx), b.han)
		defer cancel()
		if err := b.kho.GhiAudit(ctxGhi, tham); err != nil {
			sqlstate, loai := pg.NhanLoi(err)
			thuocTinh := []any{slog.String("action", tham.Action), slog.String("sqlstate", sqlstate)}
			if loai != "" {
				thuocTinh = append(thuocTinh, slog.String("loai", loai))
			}
			b.logger.WarnContext(ctxGhi, "AuditLog write failed", thuocTinh...)
		}
	}()
}

// maskGiaTri là hai dòng của AuditService.log (audit.service.ts:37-38, :48):
// `entry.newValue !== undefined ? maskPiiDeep(entry.newValue) : undefined` rồi
// `newValue: cleanedNew ?? undefined`. Chạy ĐỒNG BỘ lúc gọi như Nest:
//   - nil ⇒ nil (NULL);
//   - kết quả là null của JSON ⇒ nil: `?? undefined` làm Prisma bỏ cột, nên
//     cột là NULL chứ không phải jsonb null;
//   - MaskPiiDeep lỗi (văn bản không phải JSON, lồng quá sâu — lỗi của bên
//     gọi) ⇒ nil kèm warn `AuditLog mask failed` (action và chữ lỗi cố định
//     của MaskPiiDeep, không trích giá trị); dòng vẫn được ghi, new_value
//     NULL. Không bao giờ ghi bản chưa mask.
//
// Cùng luật cho oldValue (dòng 37 của audit.service.ts).
func (b *Bo) maskGiaTri(ctx context.Context, action string, v json.RawMessage) []byte {
	if v == nil {
		return nil
	}
	nv, err := MaskPiiDeep(v)
	if err != nil {
		b.logger.WarnContext(ctx, "AuditLog mask failed",
			slog.String("action", action), slog.String("loi", err.Error()))
		return nil
	}
	if string(nv) == "null" {
		return nil
	}
	return nv
}

// Cho chờ mọi lần Ghi đang chạy xong, kể cả lần bắt đầu trong lúc đang chờ,
// hoặc tới khi ctx xong (budget pha 2 của lifecycle).
func (b *Bo) Cho(ctx context.Context) error { return b.dem.cho(ctx) }

func nilKhiRong(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// boDemViec đếm việc đang chạy như sync.WaitGroup, nhưng cho phép thêm việc
// trong lúc có người đang chờ: ở pha 2 request còn bay vẫn gọi Ghi trong lúc
// Cho chờ, mà WaitGroup cấm Add từ 0 trong lúc Wait (panic "WaitGroup is
// reused before previous Wait has returned"). Cùng thiết kế với bộ đếm của bộ
// ghi search_log (internal/search/search_log.go); platform không import
// context nên chép lại. Giá trị 0 dùng được ngay.
type boDemViec struct {
	mu  sync.Mutex
	n   int
	het chan struct{} // đóng khi n về 0; tạo mới mỗi lần n rời 0
}

func (b *boDemViec) them() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.n == 0 {
		b.het = make(chan struct{})
	}
	b.n++
}

func (b *boDemViec) xong() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n--
	if b.n == 0 {
		close(b.het)
	}
}

// cho trả nil khi thấy n = 0; việc thêm vào sau khi kênh cũ đóng thì chờ tiếp
// trên kênh mới. ctx xong trước ⇒ lỗi bọc ctx.Err(). Kênh het đóng cùng lúc
// ctx xong thì select có thể chọn nhánh ctx: đọc lại n, về 0 rồi thì trả nil.
func (b *boDemViec) cho(ctx context.Context) error {
	for {
		b.mu.Lock()
		n, het := b.n, b.het
		b.mu.Unlock()
		if n == 0 {
			return nil
		}
		select {
		case <-het:
		case <-ctx.Done():
			b.mu.Lock()
			n = b.n
			b.mu.Unlock()
			if n == 0 {
				return nil
			}
			return fmt.Errorf("audit: còn %d lần ghi chưa xong: %w", n, ctx.Err())
		}
	}
}
