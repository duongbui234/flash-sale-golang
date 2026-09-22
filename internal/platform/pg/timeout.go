package pg

import "time"

// TimeoutTruyVanDong là hạn của MỌI truy vấn động — câu dựng trong
// store_dynamic.go (spec SP1 §12.2, quyết định S30). Handler đặt
//
//	ctx, cancel := context.WithTimeout(r.Context(), pg.TimeoutTruyVanDong)
//	defer cancel()
//
// quanh lời gọi service. Hết hạn ⇒ pgx gửi CancelRequest cho Postgres, Go trả
// 500 và log nguyên nhân qua httpx.Fail.
//
// Lý do: Postgres và PgBouncer dev không đặt timeout nào (statement_timeout =
// 0, query_timeout = 0), và khảo sát KS1c đã gặp một câu chạy quá 3 phút.
// Nest không có timeout nào ⇒ sai khác có chủ đích ID-015
// (docs/intentional-diffs.md).
const TimeoutTruyVanDong = 8 * time.Second
