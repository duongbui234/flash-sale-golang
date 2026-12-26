package flashsale

import (
	_ "embed"

	goredis "github.com/redis/go-redis/v9"
)

// flash_purchase và flash_compensate chép nguyên từ backend/src/modules/flash-sale/lua của Nest: cùng SHA1
// nên hai bên dùng chung một bản trong cache script của Redis. Script.Run gửi EVALSHA,
// gặp NOSCRIPT thì gửi lại cả script.
var (
	//go:embed lua/flash_purchase.lua
	vanBanMua string
	//go:embed lua/flash_compensate.lua
	vanBanHoan string

	//go:embed lua/phat_ve.lua
	vanBanPhatVe string

	luaMua  = goredis.NewScript(vanBanMua)  // lát 4
	luaHoan = goredis.NewScript(vanBanHoan) // KEYS suất, hạn mức; ARGV số lượng

	luaPhatVe = goredis.NewScript(vanBanPhatVe) // của riêng Go
)
