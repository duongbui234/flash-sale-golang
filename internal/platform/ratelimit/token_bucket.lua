-- KEYS[1]  bucket key
-- ARGV[1]  capacity
-- ARGV[2]  refillPerSec
-- ARGV[3]  cost
-- ARGV[4]  now (ms, client-supplied to avoid TIME round-trip in cluster mode)
local key      = KEYS[1]
local capacity = tonumber(ARGV[1])
local rate     = tonumber(ARGV[2])
local cost     = tonumber(ARGV[3])
local now      = tonumber(ARGV[4])

local data    = redis.call('HMGET', key, 'tokens', 'updated')
local tokens  = tonumber(data[1]) or capacity
local updated = tonumber(data[2]) or now

local elapsedSec = math.max(0, (now - updated) / 1000)
tokens = math.min(capacity, tokens + elapsedSec * rate)

local allowed = 0
if tokens >= cost then
  tokens = tokens - cost
  allowed = 1
end

redis.call('HMSET',  key, 'tokens', tokens, 'updated', now)
redis.call('PEXPIRE', key, math.ceil((capacity / rate) * 1000 * 2))

local resetMs = 0
if allowed == 0 then
  resetMs = math.ceil(((cost - tokens) / rate) * 1000)
end

return { allowed, math.floor(tokens), resetMs }
