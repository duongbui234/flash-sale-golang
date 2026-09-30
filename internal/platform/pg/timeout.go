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

// HanLayKetNoi là hạn 10 giây cho việc MỞ một kết nối Postgres mới (dial, TLS,
// startup, xác thực — cả pool, pool.go) và cho việc CHỜ lấy kết nối từ pool
// của route popular (internal/search/store.go). Khớp Nest:
// backend/src/core/database/prisma.service.ts:14-19 dựng
// pg.Pool{max: 30, connectionTimeoutMillis: 10_000} cho @prisma/adapter-pg, và
// pg-pool áp connectionTimeoutMillis cho cả chờ lấy client từ pool lẫn kết nối
// mới. Hết hạn ⇒ refreshPopular của Nest nuốt lỗi và trả `items: []`; Go đi
// cùng nhánh "DB lỗi ⇒ []" (S15).
//
// Chỉ bound việc LẤY/MỞ kết nối: câu truy vấn popular vẫn không có hạn (spec
// SP1 §13.A2).
const HanLayKetNoi = 10 * time.Second
