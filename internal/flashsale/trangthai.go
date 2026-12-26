package flashsale

import (
	"slices"
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
)

const ttNhap, ttHuy = "DRAFT", "CANCELLED"

// chuyenSang là FLASH_SALE_CAMPAIGN_TRANSITIONS; trạng thái không có ở đây là cuối đường.
var chuyenSang = map[string][]string{
	ttNhap: {ttHen, ttHuy},
	ttHen:  {ttNap, ttHuy},
	ttNap:  {ttBan},
	ttBan:  {ttHet},
}

// chuyenDuoc là assertFlashSaleCampaignTransition.
func chuyenDuoc(tu, sang string) error {
	cho := chuyenSang[tu]
	if slices.Contains(cho, sang) {
		return nil
	}
	msg := "Campaign " + tu + " là terminal state — không thể transition sang " + sang
	if len(cho) > 0 {
		msg = "Không thể chuyển campaign từ " + tu + " → " + sang + ". Cho phép: [" + strings.Join(cho, ", ") + "]"
	}
	allowed := []byte{'['}
	for i, s := range cho {
		if i > 0 {
			allowed = append(allowed, ',')
		}
		allowed = jsjson.AppendChuoi(allowed, s)
	}
	return loi{loai: httpx.ErrBadRequest, ma: "INVALID_FLASH_SALE_CAMPAIGN_TRANSITION", msg: msg,
		chiTiet: []httpx.CapKV{kvChuoi("from", tu), kvChuoi("to", sang), {Key: "allowed", GiaTri: append(allowed, ']')}}}
}
