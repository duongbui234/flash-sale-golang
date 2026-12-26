-- ============================================================================
-- flash_compensate.lua — Atomic rollback của (stock + user_limit) khi DB tx fail
-- sau lúc flash_purchase đã decrement Redis.
--
-- Why script atomic thay vì 2 lệnh `INCRBY stock` + `DECRBY user_limit` riêng:
--   Nếu DECRBY thứ 2 fail (network blip, Redis crash) → user_limit vẫn cao
--   trong khi stock đã hoàn → user bị lock vĩnh viễn (USER_LIMIT_EXCEEDED).
--   Lua script chạy single-threaded → 2 thao tác all-or-nothing.
--
-- KEYS[1] = flash:stock:{campaignId}:{skuId}
-- KEYS[2] = flash:user_limit:{campaignId}:{userId}:{skuId}
--
-- ARGV[1] = quantity (số lượng cần hoàn)
--
-- Returns:
--   1 = OK
-- ============================================================================

local qty = tonumber(ARGV[1])

-- Hoàn stock — luôn safe.
redis.call('INCRBY', KEYS[1], qty)

-- Hoàn user_limit — clamp về 0 nếu sẽ âm (defensive cho trường hợp
-- caller gọi compensate mà user_limit chưa được tăng vì purchase chưa qua step 3).
local current = tonumber(redis.call('GET', KEYS[2]) or '0')
local newLimit = current - qty
if newLimit < 0 then
  newLimit = 0
end

if newLimit == 0 then
  redis.call('DEL', KEYS[2])
else
  redis.call('SET', KEYS[2], newLimit)
end

return 1
