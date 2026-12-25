package jsbody

import "testing"

func TestChuoiJS(t *testing.T) {
	for vao, muon := range map[string]string{
		`null`: "null", `true`: "true", `false`: "false", `-0`: "0", `1e21`: "1e+21", `0.1`: "0.1", `"a,b"`: "a,b",
		`[]`: "", `[1,null,["x",[]],{}]`: "1,,x,,[object Object]", `{"a":1}`: "[object Object]",
	} {
		v, err := Parse([]byte(vao))
		if err != nil {
			t.Fatal(err)
		}
		if co := ChuoiJS(v); co != muon {
			t.Errorf("ChuoiJS(%s) = %q, muốn %q", vao, co, muon)
		}
	}
	if co := ChuoiJS(Undefined); co != "undefined" {
		t.Errorf("ChuoiJS(undefined) = %q", co)
	}
}
