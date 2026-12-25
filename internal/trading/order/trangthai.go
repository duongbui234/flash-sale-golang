package order

// Máy trạng thái đơn: port order-state-machine.ts (Nest 3ed244e), khoá bằng
// testdata/trang-thai.jsonl.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

// trading."OrderStatus".
const (
	choThanhToan = "PENDING"
	daTra        = "PAID"
	dangXuLy     = "PROCESSING"
	daGui        = "SHIPPED"
	daGiao       = "DELIVERED"
	hoanTat      = "COMPLETED"
	daHuy        = "CANCELLED"
	daHoan       = "REFUNDED"
)

// HanGiuDon là ORDER_PENDING_HOLD_MS (order-hold.ts): đơn PENDING quá hạn này
// bị cron order-expiry huỷ, và hạn thanh toán không vượt created_at + nó.
const HanGiuDon = 15*time.Minute + 30*time.Second

// chuyenDuoc là ORDER_TRANSITIONS; thứ tự đích vào thông điệp lỗi.
var chuyenDuoc = map[string][]string{
	choThanhToan: {daTra, daHuy},
	daTra:        {dangXuLy, daHuy, daHoan},
	dangXuLy:     {daGui, daHuy},
	daGui:        {daGiao},
	daGiao:       {hoanTat, daHoan},
	hoanTat:      {daHoan},
	daHuy:        {},
	daHoan:       {},
}

// DuocChuyen port canTransition.
func DuocChuyen(tu, sang string) bool { return slices.Contains(chuyenDuoc[tu], sang) }

// kiemChuyen port assertTransition.
func kiemChuyen(tu, sang string) error {
	duoc := chuyenDuoc[tu]
	if slices.Contains(duoc, sang) {
		return nil
	}
	msg := fmt.Sprintf("Không thể chuyển Order từ %s → %s. Cho phép: [%s]", tu, sang, strings.Join(duoc, ", "))
	if tu == daHuy || tu == daHoan {
		msg = fmt.Sprintf("Order %s là terminal state — không thể transition sang %s", tu, sang)
	}
	ds := []byte{'['}
	for i, s := range duoc {
		if i > 0 {
			ds = append(ds, ',')
		}
		ds = jsjson.AppendChuoi(ds, s)
	}
	return loiDon{loai: httpx.ErrBadRequest, ma: "INVALID_ORDER_TRANSITION", msg: msg, chiTiet: []httpx.CapKV{
		{Key: "from", GiaTri: jsjson.AppendChuoi(nil, tu)}, {Key: "to", GiaTri: jsjson.AppendChuoi(nil, sang)},
		{Key: "allowed", GiaTri: append(ds, ']')}}}
}
