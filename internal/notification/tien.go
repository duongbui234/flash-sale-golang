package notification

import (
	"math"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// tienVi là helper formatVnd của template Nest: `Number(s).toLocaleString('vi-VN') + ' ₫'`,
// tối đa ba chữ số lẻ, làm tròn nửa ra xa 0. Không phải số hữu hạn thì giữ nguyên chuỗi.
func tienVi(s string) string {
	f := jsquery.ToNumber(s)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return s
	}
	// ICU làm tròn trên chữ thập phân ngắn nhất của double, không phải giá trị nhị phân.
	nguyen, le, _ := strings.Cut(decimal.NewFromFloat(math.Abs(f)).Round(3).String(), ".")
	var b strings.Builder
	if math.Signbit(f) {
		b.WriteByte('-')
	}
	for i, c := range nguyen {
		if i > 0 && (len(nguyen)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if le != "" {
		b.WriteString("," + le)
	}
	return b.String() + " ₫"
}

// tienTu đọc số tiền trong thân sự kiện, chuỗi thập phân hay số JSON; khác thì "".
func tienTu(v jsbody.Value) string {
	switch v.Kieu() {
	case jsbody.KieuSo:
		return tienVi(strconv.FormatFloat(v.So(), 'f', -1, 64))
	case jsbody.KieuChuoi:
		if s := v.ChuoiUTF8(); s != "" {
			return tienVi(s)
		}
	}
	return ""
}
