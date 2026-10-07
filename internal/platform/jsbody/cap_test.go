package jsbody

import (
	"slices"
	"testing"
)

// TestValue_CacCap_NhuKeysVaLay: CacCap cho đúng các cặp của Keys + Lay (thứ
// tự Object.keys, key trùng giữ vị trí đầu và giá trị cuối, key số trước),
// dừng khi yield trả false, và không cho cặp nào với kiểu khác object.
func TestValue_CacCap_NhuKeysVaLay(t *testing.T) {
	for _, than := range []string{`{}`, `{"b":1,"a":[2],"b":{"c":3},"10":4,"2":null,"__proto__":"x"}`,
		`{"x":{"y":{}}}`} {
		v := phanTichOK(t, than)
		var keys []string
		for k, gt := range v.CacCap() {
			keys = append(keys, k)
			muon, co := v.Lay(k)
			if !co || muon != gt {
				t.Errorf("%s: cặp %q khác Lay", than, k)
			}
		}
		if !slices.Equal(keys, v.Keys()) {
			t.Errorf("%s: key %q, Keys %q", than, keys, v.Keys())
		}
	}
	v := phanTichOK(t, `{"a":1,"b":2,"c":3}`)
	n := 0
	for range v.CacCap() {
		n++
		if n == 2 {
			break
		}
	}
	if n != 2 {
		t.Errorf("dừng sớm: %d cặp", n)
	}
	for _, khac := range []Value{Undefined, phanTichOK(t, "null"), phanTichOK(t, `"x"`), phanTichOK(t, `[{"a":1}]`)} {
		for k := range khac.CacCap() {
			t.Errorf("kiểu %d: có cặp %q", khac.Kieu(), k)
		}
	}
}
