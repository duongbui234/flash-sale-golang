package realtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf8"
)

// Loại gói Socket.IO v5 (PacketType của socket.io-parser). 5 và 6 là gói nhị phân.
const (
	goiVaoNsp  = 0 // CONNECT
	goiRoi     = 1 // DISCONNECT
	goiSuKien  = 2 // EVENT
	goiAck     = 3 // ACK
	goiVaoHong = 4 // CONNECT_ERROR
)

// tenCam là RESERVED_EVENTS: client gửi các tên này là gói hỏng.
var tenCam = []string{"connect", "connect_error", "disconnect", "disconnecting", "newListener", "removeListener"}

var errGoiSocket = errors.New("gói socket.io hỏng")

// goiVao là một gói client gửi. duLieu nil ⇒ gói không có dữ liệu. Id ack không giữ: gateway
// của Nest không bao giờ trả ack.
type goiVao struct {
	loai   byte
	nsp    string
	duLieu json.RawMessage
}

// docGoi là Decoder.decodeString của socket.io-parser 4.2.7: s là phần sau ký tự "4" của
// Engine.IO. Lỗi ⇒ bên gọi đóng kết nối, như Client.onerror. Khác Nest (ID-068): gói nhị
// phân cũng là lỗi, vì không sự kiện nào dùng.
func docGoi(s []byte) (goiVao, error) {
	var g goiVao
	// Number(kyTu): khoảng trắng và chuỗi rỗng ra 0.
	c, n := utf8.DecodeRune(s)
	switch {
	case n == 0, trangJS(c):
	case c >= '0' && c <= '4':
		g.loai = byte(c - '0')
	default:
		return g, errGoiSocket
	}
	s = s[n:]
	g.nsp = "/"
	if len(s) > 0 && s[0] == '/' {
		nsp, sau, _ := bytes.Cut(s, []byte{','})
		g.nsp, s = string(nsp), sau
	}
	// id: parser ăn mọi ký tự mà Number(c) == c, gồm cả khoảng trắng.
	s = bytes.TrimLeftFunc(s, func(c rune) bool { return c >= '0' && c <= '9' || trangJS(c) })
	if len(s) == 0 {
		return g, nil
	}
	if !json.Valid(s) || !duLieuHop(g.loai, s) {
		return g, errGoiSocket
	}
	g.duLieu = s
	return g, nil
}

// duLieuHop là Decoder.isPayloadValid; s là JSON đúng, không có khoảng trắng đầu.
func duLieuHop(loai byte, s []byte) bool {
	switch loai {
	case goiVaoNsp:
		return s[0] == '{'
	case goiSuKien:
		ds := mangJSON(s)
		if len(ds) == 0 {
			return false
		}
		if ds[0][0] == '"' {
			var ten string
			return json.Unmarshal(ds[0], &ten) == nil && !slices.Contains(tenCam, ten)
		}
		return ds[0][0] == '-' || ds[0][0] >= '0' && ds[0][0] <= '9'
	case goiAck:
		return s[0] == '['
	case goiVaoHong:
		return s[0] == '{' || s[0] == '"'
	}
	return false // DISCONNECT không mang dữ liệu
}

// mangJSON tách phần tử của một mảng JSON; không phải mảng ⇒ nil.
func mangJSON(s []byte) []json.RawMessage {
	if len(s) == 0 || s[0] != '[' {
		return nil
	}
	var ds []json.RawMessage
	_ = json.Unmarshal(s, &ds)
	return ds
}

// trangJS là khoảng trắng của Number() trong JS (StrWhiteSpaceChar).
func trangJS(c rune) bool {
	switch c {
	case ' ', '\t', '\n', '\v', '\f', '\r', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return c >= 0x2000 && c <= 0x200a
}

// khungGoi ghi một gói cho client: "4" của Engine.IO rồi Encoder.encodeAsString.
func khungGoi(loai byte, nsp string, duLieu []byte) []byte {
	b := make([]byte, 0, 3+len(nsp)+len(duLieu))
	b = append(b, '4', '0'+loai)
	if nsp != "/" {
		b = append(append(b, nsp...), ',')
	}
	return append(b, duLieu...)
}
