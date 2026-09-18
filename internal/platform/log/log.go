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

// maskAttr áp PII masking cho MỘT attribute, đệ quy vào slog.Group.
//
// Resolve() trước: một giá trị LogValuer (vd. một struct tự khai LogValue())
// chưa resolve thì Kind() là KindLogValuer và ta sẽ không thấy chuỗi bên
// trong — che hụt. Resolve xong mới phân loại.
//
//   - KindString  → MaskValue(key, s): chọn ĐỊNH DẠNG che theo TÊN TRƯỜNG
//     (xem pii.go), nên một secret chứa '@' không bị che kiểu email và lộ
//     phần domain.
//   - KindGroup   → đệ quy từng attr con; tên trường có ý nghĩa PII nằm ở
//     attr con, không phải ở tên nhóm.
//   - KindAny     → MaskDeep: map/slice lồng nhau (vd. cả body request log
//     ra một khối) là đường rò rỉ rộng nhất.
//   - còn lại (int/bool/time/duration...) → giữ nguyên: không phải chuỗi thì
//     không có gì để che theo định dạng, và che số sẽ phá log vận hành.
func maskAttr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, MaskValue(a.Key, v.String()))
	case slog.KindGroup:
		subs := v.Group()
		out := make([]any, 0, len(subs))
		for _, sub := range subs {
			out = append(out, maskAttr(sub))
		}
		return slog.Group(a.Key, out...)
	case slog.KindAny:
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
