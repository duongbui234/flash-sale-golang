package product

import (
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
)

// Kỳ vọng đo trên Nest b3212fc; TestReplaydiff_5l1 so lại với Nest thật.
func TestThamSoTimSku(t *testing.T) {
	const khongLoc = "<không lọc>"
	for _, tc := range []struct {
		query, tu string
		gioiHan   int32
	}{
		{"", khongLoc, 20},
		{"limit=", khongLoc, 20},
		{"limit=0", khongLoc, 1},
		{"limit=-5", khongLoc, 1},
		{"limit=1.9", khongLoc, 1},
		{"limit=1e9", khongLoc, 1},
		{"limit=0x1f", khongLoc, 1},
		{"limit=2abc", khongLoc, 2},
		{"limit=%202", khongLoc, 2},
		{"limit=+3", khongLoc, 3},
		{"limit=50", khongLoc, 50},
		{"limit=51", khongLoc, 50},
		{"limit=999999999999999999999999", khongLoc, 50},
		{"limit=1&limit=2", khongLoc, 1},
		{"limit[]=1", khongLoc, 20},
		{"limit[a]=1", khongLoc, 20},
		{"q=", khongLoc, 20},
		{"q=%20%20", khongLoc, 20},
		{"q=%EF%BB%BFs1%C2%A0", "s1", 20},
		{"q=a&q=b", "a,b", 20},
		{"q=%20a&q=b%20", "a,b", 20},
		{"q[]=S1", khongLoc, 20},
		{"hacker=1&q=S1", "S1", 20},
		{"q=%25&limit=7", "%", 7},
	} {
		tu, gioiHan, err := thamSoTimSku(jsquery.Parse(tc.query))
		if err != nil {
			t.Errorf("%q: %v", tc.query, err)
			continue
		}
		got := khongLoc
		if tu != nil {
			got = *tu
		}
		if got != tc.tu || gioiHan != tc.gioiHan {
			t.Errorf("%q ⇒ (%q, %d), muốn (%q, %d)", tc.query, got, gioiHan, tc.tu, tc.gioiHan)
		}
	}
	// parseInt ra NaN: Prisma nhận `take: NaN` và ném, tức 500 (NB-162).
	for _, q := range []string{"limit=abc", "limit=Infinity", "limit=NaN", "limit=null", "limit=a&limit=2", "limit=%20"} {
		_, _, err := thamSoTimSku(jsquery.Parse(q))
		if status, _ := httpx.StatusFor(err); err == nil || status != 500 {
			t.Errorf("%q: err = %v (status %d), muốn lỗi 500", q, err, status)
		}
	}
}
