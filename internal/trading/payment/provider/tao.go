package provider

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// YeuCauTao là CreatePaymentRequest.
type YeuCauTao struct {
	PaymentID      string
	SoTien         decimal.Decimal
	TienTe         string
	MoTa           string
	IP             string
	TraVe          jsbody.Value // returnUrl; đọc lại từ metadata thì có thể không phải chuỗi
	Locale         string       // "vn", "en", hay "" khi khách không gửi
	HetHan, TaoLuc time.Time
}

// KetQuaTao là CreatePaymentResult. MaGD nil: cổng chưa cấp mã (VNPay).
type KetQuaTao struct {
	URL  string
	MaGD *string
}

// CongTao tạo lượt thanh toán ở một cổng. Lỗi khớp httpx.ErrBadGateway là
// BadGatewayException của Nest (cổng từ chối hay không với tới); lỗi khác là
// thiếu cấu hình hay dữ liệu cổng không đọc được (500).
type CongTao interface {
	Tao(ctx context.Context, y YeuCauTao) (KetQuaTao, error)
}

// loiCong: msg là câu Nest trả client, goc là nguyên nhân cho log.
type loiCong struct {
	msg string
	goc error
}

func (e loiCong) Error() string {
	if e.goc != nil && !strings.HasSuffix(e.msg, e.goc.Error()) {
		return e.msg + ": " + e.goc.Error()
	}
	return e.msg
}
func (e loiCong) Unwrap() error       { return e.goc }
func (e loiCong) Is(t error) bool     { return t == httpx.ErrBadGateway }
func (e loiCong) UserMessage() string { return e.msg }

func sinhUUID(f func() string) string {
	if f != nil {
		return f()
	}
	return uuid.NewString()
}
