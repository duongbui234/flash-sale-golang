package idempotency

import (
	"encoding/hex"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

// Hash khớp hashRequestBody của Node (giá trị chụp bằng node: canonicalizeJson
// chép từ canonicalize.util.ts, sha256 hex): key chỉ số mảng, surrogate lẻ,
// U+FFFF so với cặp surrogate (thứ tự UTF-16 khác thứ tự byte UTF-8), số mũ.
func TestHash_KhopNode(t *testing.T) {
	ca := []struct{ than, hex string }{
		{`{"b":1,"a":[1,{"z":null,"y":"\ud800x"}],"10":2,"2":3,"￿":1,"😀":2,"é":1.5e300}`, "eecfde0ad2cb2a2758bb8a0020e5048319bb67f59c8f8db7e4bc5a0b11296183"},
		{`{}`, "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
	}
	for _, c := range ca {
		v, err := jsbody.Parse([]byte(c.than))
		if err != nil {
			t.Fatal(err)
		}
		if got := hex.EncodeToString(Hash(v)); got != c.hex {
			t.Errorf("%s: %s, muốn %s", c.than, got, c.hex)
		}
	}
	// body undefined ⇒ sha256("")
	if got := hex.EncodeToString(Hash(jsbody.Undefined)); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Errorf("undefined: %s", got)
	}
}
