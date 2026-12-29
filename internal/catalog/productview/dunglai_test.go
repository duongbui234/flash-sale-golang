package productview

import (
	"math"
	"testing"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsbody"
)

func parseThan(t *testing.T, s string) jsbody.Value {
	t.Helper()
	v, err := jsbody.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Bảng đo từ Nest 7919b98 (p-offline pv-quantri): batchSize không qua DTO, đi thẳng vào LIMIT.
// Chuỗi và số tới Postgres dạng văn bản, Infinity thành null (LIMIT NULL là không giới hạn).
func TestDocCoLo_BatchSizeLa_NhuNest(t *testing.T) {
	chuoi := func(s string) *string { return &s }
	for _, c := range []struct {
		than string
		van  *string
		so   float64
	}{
		{`{}`, chuoi("200"), 200},
		{`[1]`, chuoi("200"), 200},
		{`{"batchSize":null}`, chuoi("200"), 200},
		{`{"batchSize":3}`, chuoi("3"), 3},
		{`{"batchSize":1e2}`, chuoi("100"), 100},
		{`{"batchSize":-0}`, chuoi("0"), 0},
		{`{"batchSize":2.5}`, chuoi("2.5"), 2.5},
		{`{"batchSize":1e21}`, chuoi("1e+21"), 1e21},
		{`{"batchSize":"3"}`, chuoi("3"), 3},
		{`{"batchSize":" 5 "}`, chuoi(" 5 "), 5},
		{`{"batchSize":"0x10"}`, chuoi("0x10"), 16},
		{`{"batchSize":"1_0"}`, chuoi("1_0"), math.NaN()},
		{`{"batchSize":""}`, chuoi(""), 0},
		{`{"batchSize":1e400}`, nil, math.Inf(1)},
		{`{"batchSize":-1e400}`, nil, math.Inf(-1)},
	} {
		co, err := docCoLo(parseThan(t, c.than))
		if err != nil {
			t.Errorf("%s: %v", c.than, err)
			continue
		}
		if (co.van == nil) != (c.van == nil) || co.van != nil && *co.van != *c.van {
			t.Errorf("%s: LIMIT = %v, muốn %v", c.than, co.van, c.van)
		}
		if co.so != c.so && !(math.IsNaN(co.so) && math.IsNaN(c.so)) {
			t.Errorf("%s: số so với độ dài lô = %v, muốn %v", c.than, co.so, c.so)
		}
	}
	for _, than := range []string{`{"batchSize":true}`, `{"batchSize":[3]}`, `{"batchSize":[]}`, `{"batchSize":{}}`} {
		if _, err := docCoLo(parseThan(t, than)); err == nil {
			t.Errorf("%s: không lỗi, Nest trả 500", than)
		}
	}
}
