// internal/platform/httpx/time.go
package httpx

import (
	"strconv"
	"time"
)

// layout khớp chính xác Date.toISOString() của JavaScript: đúng 3 chữ số
// thập phân, luôn hậu tố Z. KHÔNG dùng time.RFC3339Nano — nó cắt số 0 cuối,
// nên 10:20:30.000 sẽ ra "10:20:30Z" và lệch hợp đồng.
const jsISOLayout = "2006-01-02T15:04:05.000Z"

type Time struct{ t time.Time }

func NewTime(t time.Time) Time { return Time{t: t.UTC()} }

func (x Time) Time() time.Time { return x.t }
func (x Time) IsZero() bool    { return x.t.IsZero() }

func (x Time) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(x.t.UTC().Format(jsISOLayout))), nil
}

func (x *Time) UnmarshalJSON(b []byte) error {
	s, err := strconv.Unquote(string(b))
	if err != nil {
		return err
	}
	parsed, err := time.Parse(jsISOLayout, s)
	if err != nil {
		return err
	}
	x.t = parsed.UTC()
	return nil
}
