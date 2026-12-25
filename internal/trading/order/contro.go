// internal/trading/order/contro.go
//
// Con trỏ của GET /orders (order-list-query.dto.ts: encodeCursor,
// decodeCursor). Khác pagination.Decode của catalog: ở đây payload không được
// kiểm kiểu, nên JSON hợp lệ mang giá trị sai chỉ hỏng lúc Prisma chạy (500),
// còn JSON không đọc được là 400.
package order

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

const maxTimeMs = 8.64e15 // TimeClip của ECMAScript

// errConTroHong: Prisma ném khi dựng truy vấn (Invalid Date, id không phải
// chuỗi) — không phải HttpException ⇒ 500.
var errConTroHong = errors.New("order: con trỏ mang giá trị Prisma từ chối")

// conTro là payload đã giải của cursor.
type conTro struct {
	Luc time.Time
	// ID nil: payload thiếu id ⇒ `{ id: { lt: undefined } }`, Prisma bỏ điều
	// kiện đó. Nguyên văn, Postgres tự kiểm uuid.
	ID *string
	// Hong: truy vấn ném khi chạy. Người bán không có shop nhận trang rỗng 200
	// trước khi chạm tới nó.
	Hong error
}

// giaiConTro port decodeCursor; lỗi 400 INVALID_CURSOR khi JSON.parse ném hay
// payload là null (đọc thuộc tính của null ném).
func giaiConTro(s string, loc *time.Location) (*conTro, error) {
	v, err := jsbody.Parse([]byte(pagination.GiaiUTF8Node(pagination.GiaiBase64URLNode(s))))
	if err != nil || v.Kieu() == jsbody.KieuNull {
		return nil, loiConTro()
	}
	ct := &conTro{}
	ngay, _ := v.Lay("createdAt")
	ms, ok := ngayTu(ngay, loc)
	if !ok {
		ct.Hong = fmt.Errorf("%w: createdAt", errConTroHong)
		return ct, nil
	}
	ct.Luc = time.UnixMilli(ms).UTC()
	if ct.Luc.Year() <= 0 { // Prisma gửi năm <= 0 thành chuỗi Postgres từ chối ⇒ 500
		ct.Hong = fmt.Errorf("%w: createdAt năm %d", errConTroHong, ct.Luc.Year())
		return ct, nil
	}
	switch id, _ := v.Lay("id"); id.Kieu() {
	case jsbody.KieuUndefined:
	case jsbody.KieuChuoi:
		chuoi := id.ChuoiUTF8()
		ct.ID = &chuoi
	default:
		ct.Hong = fmt.Errorf("%w: id", errConTroHong)
	}
	return ct, nil
}

// ngayTu là new Date(v).getTime() với v là giá trị JSON hay undefined;
// ok=false khi NaN.
func ngayTu(v jsbody.Value, loc *time.Location) (int64, bool) {
	switch v.Kieu() {
	case jsbody.KieuNull:
		return 0, true
	case jsbody.KieuBool:
		if v.Bool() {
			return 1, true
		}
		return 0, true
	case jsbody.KieuSo:
		f := math.Trunc(v.So())
		if math.IsNaN(f) || math.Abs(f) > maxTimeMs {
			return 0, false
		}
		return int64(f), true
	case jsbody.KieuChuoi, jsbody.KieuMang:
		return jsquery.NgayJS(chuoiJS(v), loc)
	default:
		return 0, false
	}
}

// chuoiJS là String(v): mảng nối phần tử bằng dấu phẩy, null và undefined
// trong mảng thành rỗng.
func chuoiJS(v jsbody.Value) string {
	switch v.Kieu() {
	case jsbody.KieuChuoi:
		return v.ChuoiUTF8()
	case jsbody.KieuSo:
		return string(jsjson.AppendSo(nil, v.So()))
	case jsbody.KieuBool:
		if v.Bool() {
			return "true"
		}
		return "false"
	case jsbody.KieuMang:
		ps := v.Mang()
		ss := make([]string, len(ps))
		for i, p := range ps {
			if p.Kieu() != jsbody.KieuNull {
				ss[i] = chuoiJS(p)
			}
		}
		return strings.Join(ss, ",")
	default:
		return "[object Object]"
	}
}
