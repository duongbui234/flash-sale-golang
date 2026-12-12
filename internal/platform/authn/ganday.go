// internal/platform/authn/ganday.go
package authn

import (
	"context"
	"errors"
	"math"
	"strings"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/internal/platform/clock"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	appredis "github.com/ddevtk/flash-sale-golang/internal/platform/redis"
)

// CuaSoGanDayMs = RECENT_AUTH_WINDOW_MS của require-recent-auth.guard.ts:5.
const CuaSoGanDayMs = 15 * 60 * 1000

// Thông điệp 401 của RequireRecentAuthGuard (require-recent-auth.guard.ts).
const (
	MsgPhienKhongHopLe = "Phiên đăng nhập không hợp lệ"
	MsgPhienThuHoi     = "Phiên đăng nhập đã bị thu hồi"
	MsgCanDangNhapLai  = "Vui lòng đăng nhập lại để thực hiện thao tác nhạy cảm"
)

// KetQuaGanDay là kết quả của RequireRecentAuthGuard.
type KetQuaGanDay int

const (
	GanDayQua         KetQuaGanDay = iota // return true
	GanDayThuHoi                          // !sessionRaw ⇒ 401 MsgPhienThuHoi
	GanDayCanDangNhap                     // !lastAuthAt || quá 15 phút ⇒ 401 MsgCanDangNhapLai
)

// ErrPhienNull: session:<sid> là literal JSON null ⇒ `session.lastAuthAt` ném
// TypeError ⇒ Nest 500.
var ErrPhienNull = errors.New("authn: session:<sid> là null (TypeError của RequireRecentAuthGuard)")

// KiemGanDay = RequireRecentAuthGuard.canActivate (require-recent-auth.guard.ts:
// 16-34; lát 3e) cho sid của JWT (Go luôn có sid khác rỗng — nhánh `!sid` của
// Nest không tới được sau Verifier.Middleware):
//
//	GET session:<sid>; nil hay "" ⇒ GanDayThuHoi;
//	JSON.parse (ném ⇒ {}); null ⇒ ErrPhienNull;
//	lastAuthAt = session.lastAuthAt ?? session.createdAt (chỉ object có field);
//	!lastAuthAt || Date.now() − lastAuthAt > 900000 ⇒ GanDayCanDangNhap.
//
// Phép trừ là của JS: chuỗi, mảng, true đi qua ToNumber ("abc", {} ⇒ NaN ⇒ so
// sánh false ⇒ QUA, NB-089). Đồng hồ đọc một lần, sau GET, như Date.now() của
// Nest. Lỗi Redis (cả WRONGTYPE) ⇒ trả lỗi (500).
func (v *Verifier) KiemGanDay(ctx context.Context, sid string) (KetQuaGanDay, error) {
	tho, err := v.rdb.Get(ctx, appredis.Keys.Session(sid)).Result()
	if errors.Is(err, goredis.Nil) {
		return GanDayThuHoi, nil
	}
	if err != nil {
		return GanDayQua, err
	}
	if tho == "" {
		return GanDayThuHoi, nil
	}
	phien, err := jsbody.Parse([]byte(chuoiUTF8Node([]byte(tho))))
	if err != nil {
		phien = jsbody.TaoObject(nil, nil) // catch ⇒ {}
	}
	if phien.Kieu() == jsbody.KieuNull {
		return GanDayQua, ErrPhienNull
	}
	moc, _ := phien.Lay("lastAuthAt")
	if k := moc.Kieu(); k == jsbody.KieuUndefined || k == jsbody.KieuNull {
		moc, _ = phien.Lay("createdAt")
	}
	now := v.now
	if now == nil {
		now = clock.NowUTC
	}
	if !truthyJS(moc) || float64(now().UnixMilli())-soJSCua(moc) > CuaSoGanDayMs {
		return GanDayCanDangNhap, nil
	}
	return GanDayQua, nil
}

// truthyJS: ToBoolean của JS.
func truthyJS(v jsbody.Value) bool {
	switch v.Kieu() {
	case jsbody.KieuUndefined, jsbody.KieuNull:
		return false
	case jsbody.KieuBool:
		return v.Bool()
	case jsbody.KieuSo:
		return v.So() != 0 && !math.IsNaN(v.So())
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8() != ""
	}
	return true
}

// soJSCua: ToNumber của JS (toán hạng của phép trừ): mảng ⇒ ToNumber(String(
// mảng)), object ⇒ NaN.
func soJSCua(v jsbody.Value) float64 {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return math.NaN()
	case jsbody.KieuNull:
		return 0
	case jsbody.KieuBool:
		if v.Bool() {
			return 1
		}
		return 0
	case jsbody.KieuSo:
		return v.So()
	case jsbody.KieuChuoi:
		return jsquery.ToNumber(v.ChuoiWTF8())
	case jsbody.KieuMang:
		return jsquery.ToNumber(chuoiJSCua(v))
	}
	return math.NaN()
}

// chuoiJSCua: String(v) của JS cho giá trị JSON (mảng ⇒ join(","), phần tử
// null ⇒ ""; object ⇒ "[object Object]").
func chuoiJSCua(v jsbody.Value) string {
	switch v.Kieu() {
	case jsbody.KieuUndefined:
		return "undefined"
	case jsbody.KieuNull:
		return "null"
	case jsbody.KieuBool:
		if v.Bool() {
			return "true"
		}
		return "false"
	case jsbody.KieuSo:
		return string(jsjson.AppendSo(nil, v.So()))
	case jsbody.KieuChuoi:
		return v.ChuoiWTF8()
	case jsbody.KieuMang:
		ps := v.Mang()
		phan := make([]string, len(ps))
		for i, p := range ps {
			if k := p.Kieu(); k != jsbody.KieuNull && k != jsbody.KieuUndefined {
				phan[i] = chuoiJSCua(p)
			}
		}
		return strings.Join(phan, ",")
	}
	return "[object Object]"
}
