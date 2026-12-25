package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/ddevtk/flash-sale-golang/internal/platform/breaker"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

const tranThanCong = 1 << 20

// khachCong là client mặc định để gọi cổng, chỉ nói HTTP/1.1. Ở HTTP/2, net/http tự
// gửi lại cả POST đã gửi trọn thân khi máy chủ đóng stream bằng PROTOCOL_ERROR hay
// REFUSED_STREAM, lặp tới hết hạn: một lượt hoàn có thể thành hàng trăm request. Ở
// HTTP/1.1, POST chỉ được gửi lại khi chưa byte nào đi. axios của Nest cũng chỉ nói 1.1.
var khachCong = moiKhachCong()

func moiKhachCong() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP1(true)
	return &http.Client{Transport: t}
}

// loiAxios mang nguyên văn thông điệp mà axios đưa cho Nest.
type loiAxios string

func (e loiAxios) Error() string { return string(e) }

// thieuBien là TypeError của ConfigService.getOrThrow.
func thieuBien(ten string) loiAxios {
	return loiAxios(`Configuration key "` + ten + `" does not exist`)
}

// goiCong POST than tới url và đọc thân trả lời như axios: 2xx là thành công, bỏ BOM,
// thân không phải JSON là chuỗi. client nil ⇒ khachCong. url nil là biến env ten
// vắng: Nest đọc nó trong hàm được breaker bọc nên lỗi đó cũng là một lượt hỏng.
func goiCong(ctx context.Context, client *http.Client, url *string, ten string, than []byte, han time.Duration) (jsbody.Value, error) {
	if url == nil {
		return jsbody.Value{}, thieuBien(ten)
	}
	if client == nil {
		client = khachCong
	}
	ctx, huy := context.WithTimeout(ctx, han)
	defer huy()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, *url, bytes.NewReader(than))
	if err != nil {
		return jsbody.Value{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return jsbody.Value{}, err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, tranThanCong))
	if err != nil {
		return jsbody.Value{}, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return jsbody.Value{}, loiAxios(fmt.Sprintf("Request failed with status code %d", res.StatusCode))
	}
	b = bytes.TrimPrefix(b, []byte("\uFEFF"))
	v, err := jsbody.Parse(b)
	if err != nil {
		return jsbody.ChuoiTuByte(b), nil //nolint:nilerr // axios bỏ qua lỗi JSON.parse
	}
	return v, nil
}

// loiMang dịch lỗi mạng của Go sang câu của Node: Nest đưa câu đó cho client hay
// ghi vào payment_transactions. Lỗi không có câu tương ứng thì chỉ nói "Network
// Error"; nguyên nhân ở log. han là hạn HTTP của lượt gọi.
func loiMang(err error, han time.Duration) string {
	var (
		ax  loiAxios
		dns *net.DNSError
		op  *net.OpError
		ne  net.Error
	)
	switch {
	case errors.Is(err, breaker.ErrOpen), errors.Is(err, breaker.ErrTimeout), errors.As(err, &ax):
		return err.Error()
	case errors.As(err, &dns):
		return "getaddrinfo ENOTFOUND " + dns.Name
	case errors.Is(err, syscall.ECONNREFUSED) && errors.As(err, &op) && op.Addr != nil:
		return "connect ECONNREFUSED " + op.Addr.String()
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		return "socket hang up"
	case errors.As(err, &ne) && ne.Timeout():
		return fmt.Sprintf("timeout of %dms exceeded", han.Milliseconds())
	}
	return "Network Error"
}
