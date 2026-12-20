// internal/search/loi_es.go
//
// Thử lại và phân loại lỗi ES của phía ghi search (SP4a Task 11; tách khỏi
// dongbo.go ở vòng sửa 1): goiES/thuLai port ResilientCallService.execute
// ('es-bulk-index') + RetryService.execute; coTheThuLaiES/maTrangThaiES port
// isRetryable (resilience/error-classifier.ts) và getter statusCode của
// ResponseError (@elastic/transport 8.11.0) trên lỗi của *es.Client.
package search

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/es"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// goiES = resilient.execute('es-bulk-index', f, ES_WRITE_OPTS): breaker bọc
// vòng thử lại. Khác breaker es-search của route (ID-017), ở đây lời gọi ES
// KHÔNG bị huỷ khi breaker hết giờ: opossum chỉ từ chối lời hứa, action của
// Nest (RetryService + client ES) chạy tiếp tới cùng.
func (s *DongBo) goiES(ctx context.Context, f func(context.Context) error) error {
	return s.ngat.Do(ctx, func(c context.Context) error {
		c = context.WithoutCancel(c)
		return s.thuLai(func() error { return f(c) })
	})
}

// thuLai là RetryService.execute: tối đa 3 lượt; sau lượt lỗi chưa phải cuối,
// isRetryable sai ⇒ dừng, isRetryable tự ném (TypeError) ⇒ lỗi đó thay lỗi
// gốc; trễ full jitter r × min(3000, 300 × 2^(lượt−1)) ms.
func (s *DongBo) thuLai(f func() error) error {
	var loi error
	for lan := 1; lan <= soLanThuES; lan++ {
		loi = f()
		if loi == nil {
			return nil
		}
		if lan == soLanThuES {
			break
		}
		thu, nem := coTheThuLaiES(loi)
		if nem != nil {
			return nem
		}
		if !thu {
			break
		}
		exp := math.Min(float64(treToiDaES), float64(treCoSoES)*math.Pow(2, float64(lan-1)))
		s.ngu(time.Duration(s.ngauNhien() * exp))
	}
	return loi
}

// ── Phân loại lỗi như Nest ───────────────────────────────────────────────────

// loiTypeError là TypeError mà code JS của Nest ném trên lỗi ES lạ (message
// không phải chuỗi khi isRetryable gọi .includes; root_cause có phần tử null
// khi dựng ResponseError). Nó thay lỗi gốc: không Unwrap về *es.ResponseError,
// nên deleteProduct không thấy statusCode 404.
type loiTypeError struct{ msg string }

func (e *loiTypeError) Error() string { return "TypeError: " + e.msg }

// loiES là cách Nest nhìn một lỗi của client ES: err.name, message (có thể
// không phải chuỗi) và statusCode; nem khác nil khi chính việc dựng lỗi đã
// ném.
type loiES struct {
	ten      string // err.name: TimeoutError, ConnectionError, ResponseError…
	msg      string
	msgChuoi bool
	ma       float64 // statusCode; NaN = undefined
	nem      error
}

// docLoiES dựng loiES cho lỗi transport của Go theo lỗi tương ứng của
// @elastic/transport 8.11 (Transport.js, errors.js).
func docLoiES(err error) loiES {
	var re *es.ResponseError
	if !errors.As(err, &re) {
		return loiES{ten: es.TenLoiNest(err), msg: chuLoiTransport(err), msgChuoi: true, ma: math.NaN()}
	}
	if len(re.Body) == 0 {
		// Thân rỗng không deserialize: meta.body = '' ⇒ message ''.
		return loiES{ten: "ResponseError", msgChuoi: true, ma: float64(re.Status)}
	}
	than, perr := jsbody.Parse(re.Body)
	if perr != nil {
		// Thân không phải JSON với Content-Type JSON: DeserializationError
		// (không có statusCode, message của JSON.parse).
		return loiES{ten: "DeserializationError", msg: perr.Error(), msgChuoi: true, ma: math.NaN()}
	}
	l := loiES{ten: "ResponseError", ma: float64(re.Status)}
	if laObject(than) {
		if st := truong(than, "status"); st.Kieu() == jsbody.KieuSo {
			l.ma = st.So() // getter statusCode: body.status số thắng HTTP status
		}
	}
	e := truong(than, "error")
	typ := truong(e, "type")
	switch {
	case laObject(than) && laCoGiaTri(e) && laCoGiaTri(typ):
		msg, chuoi := typ, typ.Kieu() == jsbody.KieuChuoi
		ghep := ""
		if cb := truong(e, "caused_by"); laObject(cb) {
			ghep = "\n\tCaused by:\n\t\t" + chuoiJS(truong(cb, "type")) + ": " + chuoiJS(truong(cb, "reason"))
			chuoi = true
		}
		if rc := truong(e, "root_cause"); rc.Kieu() == jsbody.KieuMang && len(rc.Mang()) > 0 {
			ds := []string{"\tRoot causes:"}
			for _, x := range rc.Mang() {
				if x.Kieu() == jsbody.KieuNull {
					l.nem = &loiTypeError{msg: "Cannot read properties of null (reading 'type')"}
					return l
				}
				ds = append(ds, "\t\t"+chuoiJS(truong(x, "type"))+": "+chuoiJS(truong(x, "reason")))
			}
			ghep += "\n" + strings.Join(ds, "\n")
			chuoi = true
		}
		l.msg, l.msgChuoi = chuoiJS(msg)+ghep, chuoi
	case laObject(than):
		l.msg, l.msgChuoi = string(than.JSON()), true
	case than.Kieu() == jsbody.KieuChuoi:
		l.msg, l.msgChuoi = than.ChuoiWTF8(), true
	case than.Kieu() == jsbody.KieuNull:
		l.msg, l.msgChuoi = "Response Error", true
	default: // số, bool: message không phải chuỗi
	}
	return l
}

// chuLoiTransport: message của lỗi @elastic/transport 8.11.0 tương ứng với
// lỗi Go không phải ResponseError, đủ để isRetryable quyết như Nest:
// TimeoutError (chờ header quá requestTimeout) là "Request timed out"
// (UndiciConnection.js:138-139) — không có chữ "timeout", thử lại nhờ
// err.name; dial quá hạn là ConnectTimeoutError "Connect Timeout Error"; quá
// hạn đọc thân là BodyTimeoutError "Body Timeout Error" — hai lỗi này là
// ConnectionError, thử lại nhờ chữ "timeout". Lỗi khác (từ chối/đứt kết nối,
// product check) không có chữ "timeout".
func chuLoiTransport(err error) string {
	switch {
	case errors.Is(err, es.ErrThanQuaHan):
		return "Body Timeout Error"
	case es.TenLoiNest(err) == "TimeoutError":
		return "Request timed out"
	}
	var h interface{ Timeout() bool }
	if errors.As(err, &h) && h.Timeout() {
		return "Connect Timeout Error"
	}
	return err.Error()
}

// coTheThuLaiES = isRetryable (resilience/error-classifier.ts) trên lỗi của
// client ES, theo thứ tự của Nest: breaker mở (message có "Breaker is open")
// ⇒ không; 4xx ⇒ không; mã mạng (`code`) ⇒ có; 5xx ⇒ có; isTimeoutError
// (`err.name === 'TimeoutError'` hay message có "timeout", không phân biệt
// hoa thường) ⇒ có; "cluster_block_exception" ⇒ có. Lỗi của
// @elastic/transport không có `status`, `response.status` hay `code` nên ba
// nhánh 4xx/mạng/5xx không bao giờ khớp (NB-112). message không phải chuỗi ⇒
// `.includes` của nhánh breaker ném TypeError (nem).
func coTheThuLaiES(err error) (thu bool, nem error) {
	if errors.Is(err, breaker.ErrOpen) {
		return false, nil
	}
	var te *loiTypeError
	if errors.As(err, &te) {
		return false, nil // TypeError của Node: không có chữ timeout
	}
	l := docLoiES(err)
	if l.nem != nil {
		return false, nil
	}
	if !l.msgChuoi {
		return false, &loiTypeError{msg: "err.message?.includes is not a function"}
	}
	if strings.Contains(l.msg, "Breaker is open") {
		return false, nil
	}
	if l.ten == "TimeoutError" || strings.Contains(strings.ToLower(l.msg), "timeout") {
		return true, nil
	}
	return strings.Contains(l.msg, "cluster_block_exception"), nil
}

// maTrangThaiES = statusCode mà deleteProduct đọc: getter statusCode của
// ResponseError (body.status số thắng HTTP status), undefined (NaN) cho mọi
// lỗi khác — kể cả lỗi hết giờ, breaker mở hay TypeError.
func maTrangThaiES(err error) float64 {
	var te *loiTypeError
	if errors.As(err, &te) {
		return math.NaN()
	}
	var re *es.ResponseError
	if !errors.As(err, &re) {
		return math.NaN()
	}
	l := docLoiES(err)
	if l.nem != nil {
		return math.NaN()
	}
	return l.ma
}
