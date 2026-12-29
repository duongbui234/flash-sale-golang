package authn

import (
	"context"
	"errors"

	"github.com/golang-jwt/jwt/v5"
)

// ErrTokenSocket: token hỏng, hết hạn hay phiên đã bị thu hồi. Lỗi khác là Redis hỏng; với
// client hai loại như nhau (đều bị ngắt), với người vận hành thì không.
var ErrTokenSocket = errors.New("token socket không hợp lệ")

// PhienSocket là SocketClaims của Nest. Exp là giây Unix, đúng số trong token.
type PhienSocket struct {
	UserID, SID string
	Exp         float64
}

// claimsSocket: khác claims của HTTP ở chỗ người dùng lấy theo `sub ?? userId ?? id`.
type claimsSocket struct {
	Sub       *string `json:"sub"`
	UserID    *string `json:"userId"`
	ID        *string `json:"id"`
	SID       string  `json:"sid"`
	TokenType string  `json:"tokenType"`
	jwt.RegisteredClaims
}

// XacThucSocket là SocketAuthService.authenticate (Nest 7919b98): như JwtAuthGuard, thêm
// ba tên của người dùng và bắt buộc có exp, vì socket được hẹn giờ ngắt theo nó.
func (v *Verifier) XacThucSocket(ctx context.Context, raw string) (PhienSocket, error) {
	var c claimsSocket
	if err := v.kiemToken(raw, &c); err != nil {
		return PhienSocket{}, ErrTokenSocket
	}
	exp, err := expTrongPayload(raw)
	if err != nil || exp == nil || *exp == 0 {
		return PhienSocket{}, ErrTokenSocket
	}
	uid := ""
	for _, x := range []*string{c.Sub, c.UserID, c.ID} { // `??` chỉ bỏ qua null và vắng
		if x != nil {
			uid = *x
			break
		}
	}
	if c.TokenType != "access" || uid == "" || c.SID == "" {
		return PhienSocket{}, ErrTokenSocket
	}
	song, err := v.PhienConSong(ctx, c.SID)
	if err != nil {
		return PhienSocket{}, err
	}
	if !song {
		return PhienSocket{}, ErrTokenSocket
	}
	return PhienSocket{UserID: uid, SID: c.SID, Exp: *exp}, nil
}

// PhienConSong: session:{sid} còn và blocklist:sid:{sid} không có, như checkSession.
func (v *Verifier) PhienConSong(ctx context.Context, sid string) (bool, error) {
	st, err := v.checkSession(ctx, sid)
	return err == nil && st == sessionOK, err
}
