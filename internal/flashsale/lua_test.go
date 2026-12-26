package flashsale

import "testing"

// SHA1 mà Nest b3212fc nạp vào Redis (log boot "Loaded flash_*.lua"): hai bên chạy
// đúng một script.
func TestLua_TrungNest(t *testing.T) {
	if got := luaMua.Hash(); got != "e4a5ac1dcc6bf8bd1c53a67d5d8f3762b0e3693f" {
		t.Errorf("flash_purchase.lua: %s", got)
	}
	if got := luaHoan.Hash(); got != "c15f1471401d7c81a9625b066afb84c769946855" {
		t.Errorf("flash_compensate.lua: %s", got)
	}
}
