// Package flashsale port module flash-sale của Nest b3212fc (spec SP5): hai route đọc
// công khai, sáu route quản trị chiến dịch và ba việc chạy ngầm.
package flashsale

import (
	"math"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// ── Response ────────────────────────────────────────────────────────────────

// ChienDichTran là object Prisma thô của FlashSaleCampaign, đúng thứ tự khoá.
type ChienDichTran struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	Slug            string     `json:"slug"`
	StartTime       ngayPrisma `json:"startTime"`
	EndTime         ngayPrisma `json:"endTime"`
	Status          string     `json:"status"`
	MaxUserPerSku   int32      `json:"maxUserPerSku"`
	QueueBatchSize  int32      `json:"queueBatchSize"`
	QueueIntervalMs int32      `json:"queueIntervalMs"`
	CreatedBy       *uuid.UUID `json:"createdBy"`
	CreatedAt       httpx.Time `json:"createdAt"`
	UpdatedAt       httpx.Time `json:"updatedAt"`
}

// ChienDich là ChienDichTran kèm items.
type ChienDich[I any] struct {
	ChienDichTran
	Items []I `json:"items"` // luôn non-nil ⇒ []
}

// ngayPrisma là một DateTime Prisma đọc từ DB: từ năm 10000 trở đi Prisma ra Invalid
// Date, JSON.stringify in null.
type ngayPrisma struct{ httpx.Time }

func (n ngayPrisma) MarshalJSON() ([]byte, error) {
	if n.Time.Time().Year() > 9999 {
		return []byte("null"), nil
	}
	return n.Time.MarshalJSON()
}

type Item struct {
	ID             uuid.UUID  `json:"id"`
	CampaignID     uuid.UUID  `json:"campaignId"`
	SkuID          uuid.UUID  `json:"skuId"`
	FlashSalePrice string     `json:"flashSalePrice"`
	AllocatedStock int32      `json:"allocatedStock"`
	SoldCount      int32      `json:"soldCount"`
	CreatedAt      httpx.Time `json:"createdAt"`
	UpdatedAt      httpx.Time `json:"updatedAt"`
}

// ItemDangBan là item của chiến dịch ACTIVE, thêm số suất còn lại đọc từ Redis.
type ItemDangBan struct {
	Item
	RemainingStock soJS `json:"remainingStock"`
}

// ChiTiet là ChienDich cộng nguồn của số còn lại: "redis" khi ACTIVE, không thì "db".
type ChiTiet[I any] struct {
	ChienDich[I]
	StockSource string `json:"stockSource"`
}

// soJS là một số JS qua JSON.stringify: NaN và ±Infinity ra null.
type soJS float64

func (s soJS) MarshalJSON() ([]byte, error) {
	f := float64(s)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return []byte("null"), nil
	}
	return []byte(httpx.SoJSNode(f)), nil
}

// ── Query ───────────────────────────────────────────────────────────────────

var (
	trangThaiChienDich = []string{"DRAFT", "SCHEDULED", "PRE_WARMING", "ACTIVE", "ENDED", "CANCELLED"}
	trangThaiMacDinh   = []string{"SCHEDULED", "PRE_WARMING", "ACTIVE"}
)

const (
	trangThaiDangBan = "ACTIVE"
	gioiHanMacDinh   = 20
)

// schemaDanhSach là ListCampaignsQueryDto; corpus testdata/dto.jsonl khoá từng byte.
// status chỉ có @IsString sau một @Transform bỏ mọi thứ không phải chuỗi, nên không
// bao giờ lỗi.
var schemaDanhSach = jsquery.Schema{Fields: []jsquery.Field{
	{Name: "status", KhongKiem: true},
	{Name: "limit", Conv: jsquery.ConvNumber, Checks: []jsquery.Check{
		jsquery.Max(100, "limit must not be greater than 100"),
		jsquery.Min(1, "limit must not be less than 1"),
		jsquery.IsInt("limit must be an integer number"),
	}},
}}

type boLoc struct {
	trangThai []string
	gioiHan   int32
}

// statusCua: khoá lặp là mảng, @Transform đổi thành undefined ⇒ coi như vắng.
func statusCua(v jsquery.Values) (string, bool) {
	if !v.Has("status") {
		return "", false
	}
	ds := v.Mang("status")
	if len(ds) != 1 {
		return "", false
	}
	return ds[0], true
}

// docBoLoc là ValidationPipe rồi phần đầu FlashSaleCampaignController.list: giá trị
// lạ trong status bị bỏ, không còn giá trị nào thì 400.
func docBoLoc(q jsquery.Query) (boLoc, error) {
	v, err := schemaDanhSach.Validate(q)
	if err != nil {
		return boLoc{}, err
	}
	b := boLoc{trangThai: trangThaiMacDinh, gioiHan: gioiHanMacDinh}
	if v.Has("limit") {
		b.gioiHan = int32(v.Number("limit"))
	}
	if s, _ := statusCua(v); s != "" {
		b.trangThai = nil
		for p := range strings.SplitSeq(s, ",") {
			if p = strings.ToUpper(jsquery.TrimJS(p)); slices.Contains(trangThaiChienDich, p) {
				b.trangThai = append(b.trangThai, p)
			}
		}
		if len(b.trangThai) == 0 {
			return boLoc{}, loi{loai: httpx.ErrBadRequest, ma: "FLASH_SALE_INVALID_STATUS_FILTER", msg: "Status không hợp lệ"}
		}
	}
	return b, nil
}

// ── Lỗi ─────────────────────────────────────────────────────────────────────

// loi là HttpException của Nest: mã, thông điệp và khoá thêm mà filter đưa vào
// details.
type loi struct {
	loai    error // sentinel httpx quyết status
	ma, msg string
	chiTiet []httpx.CapKV
}

func (e loi) Error() string             { return e.msg }
func (e loi) Is(t error) bool           { return t == e.loai }
func (e loi) UserMessage() string       { return e.msg }
func (e loi) MaLoi() string             { return e.ma }
func (e loi) ChiTietLoi() []httpx.CapKV { return e.chiTiet }

// MaLoi500: mọi loi là một HttpException của Nest, nên 500 cũng giữ code.
func (e loi) MaLoi500() string { return e.ma }

// errKhongThay là CampaignNotFoundException; thamSo là id hay slug người gọi gửi.
func errKhongThay(thamSo string) error {
	return loi{loai: httpx.ErrNotFound, ma: "FLASH_SALE_CAMPAIGN_NOT_FOUND", msg: "Không tìm thấy chiến dịch " + thamSo,
		chiTiet: []httpx.CapKV{{Key: "campaignIdOrSlug", GiaTri: jsjson.AppendChuoi(nil, thamSo)}}}
}
