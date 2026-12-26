-- phat_ve.lua — gọi một lô người ra khỏi phòng chờ và đặt vé cho họ, trong MỘT lệnh: chết
-- giữa chừng thì hoặc chưa ai rời phòng chờ, hoặc ai cũng đã có vé (ID-047; Nest làm hai
-- lệnh nên có thể lấy người ra mà không đặt được vé).
--
-- KEYS[1] = flash:nhip:{campaignId}:{lượt}  danh sách: process đã làm, rồi những người đã gọi
-- KEYS[2] = flash:queue:{campaignId}
-- ARGV[1] = process gọi       ARGV[2] = số người một lô   ARGV[3] = giây vé sống
-- ARGV[4] = tiền tố khoá vé   ARGV[5] = '1': chỉ lấy lại lô mà chính process này đã gọi
--
-- Trả về: những người vừa có vé; rỗng nếu lượt này đã có process làm.

if ARGV[5] == '1' then
  local cu = redis.call('LRANGE', KEYS[1], 0, -1)
  local ra = {}
  if cu[1] == ARGV[1] then
    for i = 2, #cu do
      -- XX: vé đã dùng thì thôi; còn thì tính lại đủ hạn, vì giờ người ta mới được báo.
      if redis.call('SET', ARGV[4] .. cu[i], '1', 'EX', ARGV[3], 'XX') then
        ra[#ra + 1] = cu[i]
      end
    end
  end
  return ra
end

if redis.call('EXISTS', KEYS[1]) == 1 then
  return {}
end
-- Ghi khoá lượt TRƯỚC: Redis đầy thì lệnh này bị từ chối khi chưa ai rời phòng chờ.
redis.call('RPUSH', KEYS[1], ARGV[1])
redis.call('EXPIRE', KEYS[1], ARGV[3])
local lo = redis.call('ZPOPMIN', KEYS[2], ARGV[2])
local ra = {}
for i = 1, #lo, 2 do
  if lo[i] ~= '' then
    ra[#ra + 1] = lo[i]
    redis.call('RPUSH', KEYS[1], lo[i])
    redis.call('SET', ARGV[4] .. lo[i], '1', 'EX', ARGV[3])
  end
end
return ra
