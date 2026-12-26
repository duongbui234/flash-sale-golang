package realtime

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
	goredis "github.com/redis/go-redis/v9"
)

// SuKien là một lần `server.to(Phong).emit(Ten, DuLieu)` của một gateway Nest.
type SuKien struct {
	Phong, Ten string
	DuLieu     Doi
}

// BoPhat gửi sự kiện Socket.IO tới client đang nối vào các pod Nest: PUBLISH đúng gói mà
// broadcast() của @socket.io/redis-adapter 8.3.0 gửi giữa các pod, lên kênh
// "socket.io#<nsp>#<phòng>#". Pod nào có người trong phòng thì đẩy xuống socket; pod
// không có thì bỏ. uid khác uid của mọi pod nên không pod nào coi là gói của mình.
type BoPhat struct {
	rdb    *goredis.Client
	tienTo string
	uid    string
	loi    *prometheus.CounterVec
	log    *slog.Logger
}

// NewBoPhat: rdb là client riêng cho Pub/Sub như NewBoNgat; tienTo "" ⇒ "socket.io", key
// mặc định của adapter. Test PHẢI đặt tiền tố khác: Pub/Sub của Redis không theo DB.
func NewBoPhat(rdb *goredis.Client, tienTo string, reg prometheus.Registerer, log *slog.Logger) *BoPhat {
	if tienTo == "" {
		tienTo = "socket.io"
	}
	if log == nil {
		log = slog.Default()
	}
	b := &BoPhat{rdb: rdb, tienTo: tienTo, uid: uidNgauNhien(), log: log, loi: prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "realtime_publish_errors_total", Help: "Socket.IO events Go could not publish to Redis"}, []string{"event"})}
	if reg != nil {
		reg.MustRegister(b.loi)
	}
	return b
}

// Phat gửi các sự kiện theo thứ tự trong một pipeline, hạn HanGui. Lỗi không trả về: như
// Nest, sự kiện chỉ là phần hiển thị và không được làm hỏng việc chính. Nhưng mất
// checkout_ready là người mua có vé mà không thấy nút mua, nên mỗi sự kiện hỏng được đếm.
func (b *BoPhat) Phat(ctx context.Context, nsp string, ds ...SuKien) {
	if b == nil || len(ds) == 0 {
		return
	}
	ctx, huy := context.WithTimeout(context.WithoutCancel(ctx), HanGui)
	defer huy()
	pipe := b.rdb.Pipeline()
	lenh := make([]*goredis.IntCmd, len(ds))
	for i, sk := range ds {
		lenh[i] = pipe.Publish(ctx, b.kenh(nsp, sk.Phong), goi(b.uid, nsp, sk))
	}
	_, _ = pipe.Exec(ctx) // lỗi nằm ở từng lệnh
	hong := 0
	var loiDau error
	for i, l := range lenh {
		if err := l.Err(); err != nil {
			b.loi.WithLabelValues(ds[i].Ten).Inc()
			if hong++; loiDau == nil {
				loiDau = err
			}
		}
	}
	if hong > 0 {
		b.log.WarnContext(ctx, "realtime: không phát được sự kiện", slog.String("namespace", nsp), slog.Int("hong", hong),
			slog.Int("tong", len(ds)), slog.String("error", loiDau.Error()))
	}
}

func (b *BoPhat) kenh(nsp, phong string) string { return b.tienTo + "#" + nsp + "#" + phong + "#" }

// goi là [uid, packet, opts] của adapter: packet kiểu EVENT (2), opts.flags rỗng.
func goi(uid, nsp string, sk SuKien) []byte {
	duLieu := sk.DuLieu
	if duLieu == nil {
		duLieu = Doi{}
	}
	return maHoa(nil, []any{uid,
		Doi{{"type", int64(2)}, {"data", []any{sk.Ten, duLieu}}, {"nsp", nsp}},
		Doi{{"rooms", []any{sk.Phong}}, {"except", []any{}}, {"flags", Doi{}}}})
}
