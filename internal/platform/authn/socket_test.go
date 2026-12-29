package authn

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ddevtk/flash-sale-golang/test/testredis"
)

// Luật của SocketAuthService.authenticate (Nest 7919b98) trên Redis thật. Đồng hồ đứng ở
// giây 1000.
func TestXacThucSocket(t *testing.T) {
	if testing.Short() || os.Getenv("REDIS_HOST") == "" {
		t.Skip("cần REDIS_HOST (không chạy ở -short)")
	}
	rdb := testredis.DB15(t)
	ctx := context.Background()
	for k, gt := range map[string]string{
		"session:s1": "u1", "session:rong": "", "session:chan": "u1", "blocklist:sid:chan": "1",
		"session:chan-rong": "u1", "blocklist:sid:chan-rong": "",
	} {
		if err := rdb.Set(ctx, k, gt, 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
	v := &Verifier{secret: testSecret, rdb: rdb, now: dongHoCoDinh(1_000_000)}
	for _, tc := range []struct {
		ten, payload, userID, sid string
		exp                       float64
	}{
		{"đủ", `{"sub":"u1","sid":"s1","tokenType":"access","exp":1900}`, "u1", "s1", 1900},
		{"exp lẻ giây", `{"sub":"u1","sid":"s1","tokenType":"access","exp":1900.5}`, "u1", "s1", 1900.5},
		{"chỉ có userId", `{"userId":"u2","sid":"s1","tokenType":"access","exp":1900}`, "u2", "s1", 1900},
		{"sub null thì lấy userId", `{"sub":null,"userId":"u2","id":"u3","sid":"s1","tokenType":"access","exp":1900}`, "u2", "s1", 1900},
		{"chỉ có id", `{"id":"u3","sid":"s1","tokenType":"access","exp":1900}`, "u3", "s1", 1900},
		{"blocklist rỗng là không chặn", `{"sub":"u1","sid":"chan-rong","tokenType":"access","exp":1900}`, "u1", "chan-rong", 1900},
		{"sub rỗng không rơi xuống userId", `{"sub":"","userId":"u2","sid":"s1","tokenType":"access","exp":1900}`, "", "", 0},
		{"refresh token", `{"sub":"u1","sid":"s1","tokenType":"refresh","exp":1900}`, "", "", 0},
		{"thiếu tokenType", `{"sub":"u1","sid":"s1","exp":1900}`, "", "", 0},
		{"thiếu sid", `{"sub":"u1","tokenType":"access","exp":1900}`, "", "", 0},
		{"thiếu exp", `{"sub":"u1","sid":"s1","tokenType":"access"}`, "", "", 0},
		{"exp là chuỗi", `{"sub":"u1","sid":"s1","tokenType":"access","exp":"1900"}`, "", "", 0},
		{"hết hạn", `{"sub":"u1","sid":"s1","tokenType":"access","exp":999}`, "", "", 0},
		{"không người dùng", `{"sid":"s1","tokenType":"access","exp":1900}`, "", "", 0},
		{"phiên không có", `{"sub":"u1","sid":"mat","tokenType":"access","exp":1900}`, "", "", 0},
		{"phiên rỗng", `{"sub":"u1","sid":"rong","tokenType":"access","exp":1900}`, "", "", 0},
		{"phiên bị chặn", `{"sub":"u1","sid":"chan","tokenType":"access","exp":1900}`, "", "", 0},
	} {
		p, err := v.XacThucSocket(ctx, kyPayload(t, tc.payload))
		if tc.sid == "" {
			if !errors.Is(err, ErrTokenSocket) {
				t.Errorf("%s: %+v, %v; muốn ErrTokenSocket", tc.ten, p, err)
			}
			continue
		}
		if err != nil || p != (PhienSocket{UserID: tc.userID, SID: tc.sid, Exp: tc.exp}) {
			t.Errorf("%s: %+v, %v", tc.ten, p, err)
		}
	}

	for sid, muon := range map[string]bool{"s1": true, "mat": false, "rong": false, "chan": false, "chan-rong": true} {
		if song, err := v.PhienConSong(ctx, sid); err != nil || song != muon {
			t.Errorf("PhienConSong(%s) = %v, %v", sid, song, err)
		}
	}
}

// Token hỏng không chạm Redis; Redis chết là lỗi khác ErrTokenSocket để log phân biệt được.
func TestXacThucSocket_TokenHongVaRedisChet(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:9", MaxRetries: -1, DialerRetries: 1})
	defer func() { _ = rdb.Close() }()
	v := &Verifier{secret: testSecret, rdb: rdb, now: dongHoCoDinh(1_000_000)}
	tot := kyPayload(t, `{"sub":"u1","sid":"s1","tokenType":"access","exp":1900}`)
	phan := strings.Split(tot, ".")
	for _, raw := range []string{"", "rác", "a.b.c", phan[0] + "." + phan[1] + ".AAAA", "eyJhbGciOiJub25lIn0." + phan[1] + "."} {
		if _, err := v.XacThucSocket(context.Background(), raw); !errors.Is(err, ErrTokenSocket) {
			t.Errorf("%q: %v, muốn ErrTokenSocket", raw, err)
		}
	}
	if _, err := v.XacThucSocket(context.Background(), tot); err == nil || errors.Is(err, ErrTokenSocket) {
		t.Errorf("Redis chết: %v", err)
	}
	if song, err := v.PhienConSong(context.Background(), "s1"); err == nil || song {
		t.Errorf("Redis chết: PhienConSong = %v, %v", song, err)
	}
}
