package flashsale

// Phòng chờ: port FlashSaleQueueService.joinQueue và getPosition. Gọi người ra
// khỏi hàng là việc của lịch (viec_phatve.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/platform/realtime"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

const choMoiHangKhiMatCauHinh = 5 // giây mỗi người khi Redis không còn cấu hình

// phatSuKien gửi sự kiện tới người đang xem (realtime.BoPhat).
type phatSuKien interface {
	Phat(ctx context.Context, nsp string, ds ...realtime.SuKien)
}

// muaHang là phía người mua: phòng chờ (file này) và đặt đơn (mua.go).
type muaHang struct {
	rdb *goredis.Client // phòng chờ
	// rdbMua là client không gửi lại lệnh (appredis.NewNgam), của đường mua.
	rdbMua *goredis.Client
	db     *pgxpool.Pool
	han    pg.HanTx
	co     interface {
		Bat(ctx context.Context, ten, userID string) bool
	}
	phat  phatSuKien
	nhom  func() uuid.UUID // groupId và idempotencyKey của đơn
	ngau3 func() [3]byte   // ba byte cuối của số đơn
	now   func() time.Time
	log   *slog.Logger
}

// ViTri là trả lời của join.
type ViTri struct {
	Position int64 `json:"position"`
	ChoGiay  int64 `json:"estimatedWaitSeconds"`
}

// TrangThaiCho là trả lời của position: hai số chỉ có khi IN_QUEUE.
type TrangThaiCho struct {
	Status   string `json:"status"`
	Position *int64 `json:"position,omitempty"`
	ChoGiay  *int64 `json:"estimatedWaitSeconds,omitempty"`
}

// cauHinhBan là phần cấu hình trong Redis mà đường người mua đọc.
type cauHinhBan struct {
	Status          string    `json:"status"`
	StartTime       time.Time `json:"startTime"`
	EndTime         time.Time `json:"endTime"`
	MaxUserPerSku   int32     `json:"maxUserPerSku"`
	QueueBatchSize  int32     `json:"queueBatchSize"`
	QueueIntervalMs int32     `json:"queueIntervalMs"`
}

// docCauHinh đọc flash:campaign:{cd}; không còn khoá ⇒ (nil, nil).
func docCauHinh(ctx context.Context, rdb *goredis.Client, cd string) (*cauHinhBan, error) {
	raw, co, err := daCo(rdb.Get(ctx, appredis.Keys.FlashCampaign(cd)).Result())
	if err != nil || !co {
		return nil, err
	}
	var ch cauHinhBan
	if err := json.Unmarshal([]byte(raw), &ch); err != nil {
		return nil, fmt.Errorf("flash sale: cấu hình của %s trong Redis hỏng: %w", cd, err)
	}
	return &ch, nil
}

// dangMoBan là ba phép kiểm chung của join và purchase: đang ACTIVE, đã mở, chưa đóng.
func (s *muaHang) dangMoBan(ch *cauHinhBan) error {
	if ch.Status != ttBan {
		return errKhongBan(ch.Status)
	}
	bayGio := s.now()
	if bayGio.Before(ch.StartTime) {
		return errNgoaiGio("BEFORE_START", "Chiến dịch chưa bắt đầu")
	}
	if !bayGio.Before(ch.EndTime) {
		return errNgoaiGio("AFTER_END", "Chiến dịch đã kết thúc")
	}
	return nil
}

func errKhongBan(trangThai string) error {
	return errKhongConNhap("FLASH_SALE_CAMPAIGN_NOT_ACTIVE", trangThai,
		"Chiến dịch đang ở trạng thái "+trangThai+", không thể thực hiện thao tác này")
}

func errNgoaiGio(lyDo, msg string) error {
	return loi400("FLASH_SALE_CAMPAIGN_TIME_BOUND", msg, kvChuoi("reason", lyDo))
}

// VaoHang xếp uid vào cuối hàng; đã đứng trong hàng thì giữ nguyên chỗ (ZADD NX).
func (s *muaHang) VaoHang(ctx context.Context, cd string, uid uuid.UUID) (ViTri, error) {
	ch, err := docCauHinh(ctx, s.rdb, cd)
	if err != nil {
		return ViTri{}, err
	}
	if ch == nil {
		return ViTri{}, errKhongThay(cd)
	}
	if err := s.dangMoBan(ch); err != nil {
		return ViTri{}, err
	}
	hang, ai := appredis.Keys.FlashQueue(cd), uid.String()
	if err := s.rdb.ZAddNX(ctx, hang, goredis.Z{Score: float64(s.now().UnixMilli()), Member: ai}).Err(); err != nil {
		return ViTri{}, err
	}
	thu, err := s.rdb.ZRank(ctx, hang, ai).Result()
	if errors.Is(err, goredis.Nil) {
		// Lịch gọi mất người này giữa hai lệnh.
		return ViTri{}, loi{loai: httpx.ErrBadRequest, ma: "FLASH_SALE_QUEUE_RACE", msg: "Bạn đã được gọi vào checkout. Vui lòng kiểm tra thông báo."}
	}
	if err != nil {
		return ViTri{}, err
	}
	return ViTri{Position: thu + 1, ChoGiay: uocCho(thu+1, ch.QueueBatchSize, ch.QueueIntervalMs)}, nil
}

// ViTri trả chỗ đứng; không còn trong hàng thì hỏi vé.
func (s *muaHang) ViTri(ctx context.Context, cd string, uid uuid.UUID) (TrangThaiCho, error) {
	ai := uid.String()
	thu, err := s.rdb.ZRank(ctx, appredis.Keys.FlashQueue(cd), ai).Result()
	switch {
	case err == nil:
		ch, err := docCauHinh(ctx, s.rdb, cd)
		if err != nil {
			return TrangThaiCho{}, err
		}
		viTri := thu + 1
		cho := viTri * choMoiHangKhiMatCauHinh
		if ch != nil {
			cho = uocCho(viTri, ch.QueueBatchSize, ch.QueueIntervalMs)
		}
		return TrangThaiCho{Status: "IN_QUEUE", Position: &viTri, ChoGiay: &cho}, nil
	case !errors.Is(err, goredis.Nil):
		return TrangThaiCho{}, err
	}
	co, err := s.rdb.Exists(ctx, appredis.Keys.FlashCheckout(cd, ai)).Result()
	if err != nil {
		return TrangThaiCho{}, err
	}
	if co == 1 {
		return TrangThaiCho{Status: "CHECKOUT_READY"}, nil
	}
	return TrangThaiCho{Status: "NOT_IN_QUEUE"}, nil
}

// uocCho là estimateWait: số giây tới đợt gọi có người đứng thứ viTri.
func uocCho(viTri int64, lo, nhipMs int32) int64 {
	moiDot := int64(max(1, lo))
	dot := (viTri + moiDot - 1) / moiDot
	return (dot*int64(nhipMs) + 999) / 1000
}
