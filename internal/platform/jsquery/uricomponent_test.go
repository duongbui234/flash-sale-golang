package jsquery

import "testing"

func TestMaHoaURIComponent(t *testing.T) {
	for vao, ra := range map[string]string{
		"aZ09-_.!~*'()": "aZ09-_.!~*'()",
		"{a}/b?c#d e":   "%7Ba%7D%2Fb%3Fc%23d%20e",
		"$&+,:;=@":      "%24%26%2B%2C%3A%3B%3D%40",
		"Đ":             "%C4%90",
	} {
		if got := MaHoaURIComponent(vao); got != ra {
			t.Errorf("MaHoaURIComponent(%q) = %q, muốn %q", vao, got, ra)
		}
	}
}
