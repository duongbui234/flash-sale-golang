package log

import (
	"context"
	"log/slog"
	"os"

	"github.com/ddevtk/flash-sale-golang/internal/platform/middleware"
)

// correlationHandler gắn correlationId vào MỌI log record VÀ che PII của mọi
// attribute trước khi giao xuống handler bên dưới — thay cho AsyncLocalStorage
// + Winston format + PiiMasker của NestJS.
//
// Vì sao che Ở ĐÂY chứ không ở call site: che tại call site là một quy ước
// mà người ta phải nhớ, và chỉ cần một chỗ quên là mật khẩu/token nằm trong
// log vĩnh viễn. Đặt ở handler thì KHÔNG CÓ đường vòng: mọi record, từ mọi
// package, dù dùng slog.Info hay logger.With, đều phải đi qua đây.
type correlationHandler struct{ slog.Handler }

func (h correlationHandler) Handle(ctx context.Context, r slog.Record) error {
	// Record phải được DỰNG LẠI chứ không sửa tại chỗ: slog.Record không có
	// API xoá/ghi đè attr, chỉ có AddAttrs. Giữ nguyên Time/Level/Message/PC
	// để handler bên dưới (và source location, nếu bật) không đổi.
	masked := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		masked.AddAttrs(maskAttr(a))
		return true
	})
	if id := middleware.CorrelationIDFrom(ctx); id != "" {
		masked.AddAttrs(slog.String("correlationId", id))
	}
	return h.Handler.Handle(ctx, masked)
}

// WithAttrs cũng phải che: logger.With("password", x) KHÔNG đi qua Handle —
// slog đẩy attr đó thẳng xuống handler một lần bằng WithAttrs rồi mọi record
// sau đó mang nó theo. Chỉ che trong Handle là để hở đúng lỗ đó.
func (h correlationHandler) WithAttrs(a []slog.Attr) slog.Handler {
	masked := make([]slog.Attr, len(a))
	for i, attr := range a {
		masked[i] = maskAttr(attr)
	}
	return correlationHandler{h.Handler.WithAttrs(masked)}
}

// maskAttr áp PII masking cho MỘT attribute, ngang maskPiiDeep của NestJS
// chạy trên info của Winston: mỗi attr là một khoá cấp ngoài của info.
//
// Resolve() trước: một giá trị LogValuer (vd. một struct tự khai LogValue())
// chưa resolve thì Kind() là KindLogValuer và ta sẽ không thấy chuỗi bên
// trong — che hụt. Resolve xong mới phân loại.
//
//   - Khoá PII, MỌI Kind → maskGiaTriPII (P6 — S43; xem pii.go): chuỗi che
//     theo ĐỊNH DẠNG của TÊN TRƯỜNG, nên một secret chứa '@' không bị che
//     kiểu email và lộ phần domain; số và bool in như String() của JS rồi
//     che (slog.Int("phone", 912345678) → "91****5678"); group, map, slice,
//     struct, error… thay cả khối bằng "********", như Nest với object dưới
//     khoá PII.
//   - KindGroup   → đệ quy từng attr con.
//   - KindAny     → MaskDeep: map/slice lồng nhau (vd. cả body request log
//     ra một khối) là đường rò rỉ rộng nhất; struct và map/slice có kiểu
//     được chuẩn hoá bằng JSON round-trip trước. Riêng error giữ nguyên:
//     JSONHandler in nó bằng err.Error(), còn round-trip sẽ biến nó thành {}.
//   - còn lại (chuỗi, số, bool, time, duration dưới khoá thường) → giữ
//     nguyên: che số ngoài khoá PII sẽ phá log vận hành. q và query không
//     phải khoá PII nên ghi thô, như Nest (S43).
func maskAttr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	if piiFields[a.Key] {
		return slog.Any(a.Key, maskGiaTriPII(a.Key, v.Any()))
	}
	switch v.Kind() {
	case slog.KindGroup:
		subs := v.Group()
		out := make([]any, 0, len(subs))
		for _, sub := range subs {
			out = append(out, maskAttr(sub))
		}
		return slog.Group(a.Key, out...)
	case slog.KindAny:
		if _, laLoi := v.Any().(error); laLoi {
			return slog.Attr{Key: a.Key, Value: v}
		}
		return slog.Any(a.Key, MaskDeep(v.Any()))
	default:
		return slog.Attr{Key: a.Key, Value: v}
	}
}
func (h correlationHandler) WithGroup(name string) slog.Handler {
	return correlationHandler{h.Handler.WithGroup(name)}
}

// New trả logger JSON có cấu trúc, khớp định dạng Winston đang ship lên ELK.
func New(env string) *slog.Logger {
	level := slog.LevelInfo
	if env == "development" {
		level = slog.LevelDebug
	}
	base := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(correlationHandler{base})
}
