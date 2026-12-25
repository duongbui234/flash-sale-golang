package provider

import (
	"crypto/sha256"
	"net/http"
	"strings"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// MoMo: HMAC-SHA256 trên chuỗi thô thứ tự khoá cố định, không mã hoá URL
// (momo.signer.ts). nil là biến env vắng: Nest không kiểm lúc boot mà ném lúc
// gọi.
type MoMo struct {
	KhoaTruyCap, BiMat                      *string
	MaDoiTac, Endpoint, IPNURL, RedirectURL *string
	RefundEndpoint                          *string
	UUID                                    func() string // nil ⇒ uuid v4 ngẫu nhiên
	HTTP                                    *http.Client  // nil ⇒ khachCong
	CB                                      *breaker.Breaker
}

// khoaKyMoMo: các khoá sau accessKey, đúng thứ tự ký của IPN.
var khoaKyMoMo = [...]string{"amount", "extraData", "message", "orderId", "orderInfo", "orderType", "partnerCode",
	"payType", "requestId", "responseTime", "resultCode", "transId"}

// thanChuoi đổi mọi giá trị sang chuỗi như controller (momo-webhook.controller.ts:35-41):
// null, undefined ⇒ "", còn lại String(v).
func thanChuoi(than jsbody.Value) jsbody.Value {
	var ks []string
	var vs []jsbody.Value
	for k, v := range than.CacCap() {
		s := ""
		if v.Kieu() != jsbody.KieuNull && v.Kieu() != jsbody.KieuUndefined {
			s = jsbody.ChuoiJS(v)
		}
		ks, vs = append(ks, k), append(vs, jsbody.Chuoi(s))
	}
	return jsbody.TaoObject(ks, vs)
}

// DocIPN: thành công chỉ khi resultCode là 0; mã đang xử lý (1000, 7000, 8000,
// 9000) vì vậy là thất bại, port nguyên (NB-127). resultCode rỗng: Number("")
// là 0 nên là thành công, như Nest.
func (c MoMo) DocIPN(than jsbody.Value) (KetQua, error) {
	if c.KhoaTruyCap == nil {
		return KetQua{}, loiCauHinh("MOMO_ACCESS_KEY")
	}
	if c.BiMat == nil {
		return KetQua{}, loiCauHinh("MOMO_SECRET_KEY")
	}
	t := thanChuoi(than)
	lay := func(k string) string { v, _ := t.Lay(k); return v.ChuoiWTF8() }

	var b strings.Builder
	b.WriteString("accessKey=" + *c.KhoaTruyCap)
	for _, k := range khoaKyMoMo {
		b.WriteString("&" + k + "=" + lay(k))
	}
	chu := func(k string) jsbody.Value { return jsbody.Chuoi(lay(k)) }
	k := KetQua{PaymentID: chu("orderId"), MaGD: chu("transId"), Ma: chu("resultCode"), Tho: t.JSON()}
	k.HopLe = khopChuKy(chu("signature"), hmacHex(sha256.New, *c.BiMat, jsbody.Chuoi(b.String()).ChuoiUTF8()), 64)
	if _, co := t.Lay("resultCode"); co {
		k.ThanhCong = jsquery.ToNumber(lay("resultCode")) == 0
	}
	tien := "0"
	if _, co := t.Lay("amount"); co {
		tien = lay("amount")
	}
	var err error
	k.SoTien, err = jsquery.DecimalJS(tien)
	return k, err
}
