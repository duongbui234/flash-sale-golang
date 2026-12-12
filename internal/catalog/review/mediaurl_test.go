package review

import "testing"

// Giá trị chụp từ `new URL(s)` của Node v22 (host, pathname; nil ⇒ TypeError).
func TestPhanTichURL_KhopNode(t *testing.T) {
	ca := []struct {
		vao, host, path string
		ok              bool
	}{
		{"http://localhost:9000/flashsale/a.png", "localhost:9000", "/flashsale/a.png", true},
		{"HTTP://LOCALHOST:9000/flashsale/a.png", "localhost:9000", "/flashsale/a.png", true},
		{"http://localhost:09000/flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:80/flashsale/a", "localhost", "/flashsale/a", true},
		{"http://localhost/flashsale/a", "localhost", "/flashsale/a", true},
		{"https://localhost:443/x", "localhost", "/x", true},
		{"http://u:p@localhost:9000/flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://a@b@localhost:9000/flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:9000/x/../flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:9000/flashsale/./a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:9000/flashsale/..", "localhost:9000", "/", true},
		{"http://localhost:9000/flashsale/sub/..", "localhost:9000", "/flashsale/", true},
		{"http://localhost:9000/%2E%2E/flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:9000\\flashsale\\a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:9000/flashsale/a b", "localhost:9000", "/flashsale/a%20b", true},
		{"http://localhost:9000/flashsale/\"{}`", "localhost:9000", "/flashsale/%22%7B%7D%60", true},
		{"http://localhost:9000/flashsale/\u1ea3nh.png", "localhost:9000", "/flashsale/%E1%BA%A3nh.png", true},
		{"http://loc%61lhost:9000/flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://\uff4c\uff4f\uff43\uff41\uff4c\uff48\uff4f\uff53\uff54:9000/flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:99999/flashsale/a", "", "", false},
		{"http://localhost:9a/flashsale/a", "", "", false},
		{"http://[::1]:9000/flashsale/a", "[::1]:9000", "/flashsale/a", true},
		{"http://127.0.0.1:9000/flashsale/a?x#y", "127.0.0.1:9000", "/flashsale/a", true},
		{"ftp://localhost:21/flashsale/a", "localhost", "/flashsale/a", true},
		{"http:///localhost:9000/flashsale/a", "localhost:9000", "/flashsale/a", true},
		{"http://localhost:9000", "localhost:9000", "/", true},
		{"http://localhost:9000/flashsale", "localhost:9000", "/flashsale", true},
		{"http://localhost:9000/FLASHSALE/a", "localhost:9000", "/FLASHSALE/a", true},
		{"http://localhost:9000/flash%73ale/a", "localhost:9000", "/flash%73ale/a", true},
		{"http://localhost:9000//flashsale/a", "localhost:9000", "//flashsale/a", true},
		{"http://localhost:9000/flashsale//a", "localhost:9000", "/flashsale//a", true},
		{"http://localhost:/flashsale/a", "localhost", "/flashsale/a", true},
		{"http://localhost:9000/flashsale/%zz", "localhost:9000", "/flashsale/%zz", true},
		{"http://localhost:9000/flashsale/\u007f", "localhost:9000", "/flashsale/%7F", true},
	}
	for _, c := range ca {
		u, ok := phanTichURL(c.vao)
		if ok != c.ok || (ok && (u.host != c.host || u.pathname != c.path)) {
			t.Errorf("%q: Go (%q, %q, %v), Node (%q, %q, %v)", c.vao, u.host, u.pathname, ok, c.host, c.path, c.ok)
		}
	}
}
