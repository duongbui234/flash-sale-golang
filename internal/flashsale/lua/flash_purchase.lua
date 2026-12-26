-- ============================================================================
-- flash_purchase.lua — Atomic stock decrement + per-user limit + status guard.
--
-- Redis chạy single-threaded → Lua script chạy hoàn toàn atomic, không có
-- operation nào xen giữa. Không cần distributed lock, không cần Redlock.
--
-- KEYS[1] = flash:stock:{campaignId}:{skuId}                 (INTEGER)
-- KEYS[2] = flash:user_limit:{campaignId}:{userId}:{skuId}   (INTEGER)
-- KEYS[3] = flash:campaign:{campaignId}                      (JSON, có field "status")
--
-- ARGV[1] = quantity (số lượng định mua)
-- ARGV[2] = maxUserPerSku (giới hạn mua tối đa của 1 user)
--
-- Returns:
--   1  = SUCCESS (đã DECRBY stock + INCRBY user_limit)
--  -1  = OUT_OF_STOCK (stock không đủ — đã rollback)
--  -2  = USER_LIMIT_EXCEEDED (vượt giới hạn — không chạm stock)
--  -3  = CAMPAIGN_NOT_ACTIVE (meta thiếu / status ≠ ACTIVE — không chạm stock)
-- ============================================================================

-- Step 0: Status guard. Nếu meta thiếu hoặc status ≠ ACTIVE → reject ngay.
-- Window kẹt: admin flip campaign sang ENDED giữa lúc user đang mua. Nếu không
-- check ở đây, có thể violate DB CHECK `sold_count <= allocated_stock`.
local metaRaw = redis.call('GET', KEYS[3])
if not metaRaw then
  return -3
end
-- cjson.decode raise error nếu JSON hỏng → caller sẽ catch như NOSCRIPT chung.
local meta = cjson.decode(metaRaw)
if meta.status ~= 'ACTIVE' then
  return -3
end

-- Step 1: Check user limit TRƯỚC. Nếu fail → không cần chạm stock.
local currentUserPurchases = tonumber(redis.call('GET', KEYS[2]) or '0')
local requestedQty = tonumber(ARGV[1])
local maxPerUser = tonumber(ARGV[2])

if currentUserPurchases + requestedQty > maxPerUser then
  return -2
end

-- Step 2: Atomic DECRBY rồi check. DECRBY trả về giá trị sau khi trừ.
local remainingAfterDecrement = redis.call('DECRBY', KEYS[1], requestedQty)

if remainingAfterDecrement < 0 then
  -- Rollback — INCRBY ngay trong cùng atomic block.
  redis.call('INCRBY', KEYS[1], requestedQty)
  return -1
end

-- Step 3: Stock decrement OK → tăng user_limit để track quota.
redis.call('INCRBY', KEYS[2], requestedQty)

return 1
