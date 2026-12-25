package pg

import "time"

// TimeoutTruyVanDong là hạn của MỌI truy vấn động — câu dựng trong
// store_dynamic.go (spec SP1 §12.2, quyết định S30). Route catalog (listing,
// review): handler đặt
//
//	ctx, cancel := context.WithTimeout(r.Context(), pg.TimeoutTruyVanDong)
//	defer cancel()
//
// quanh lời gọi service, nên hạn bọc cả việc lấy kết nối. FTS của GET
// /api/v1/search (internal/search/store_dynamic.go): store tự đặt hạn cho CÂU
// truy vấn, tính từ lúc đã có kết nối; việc lấy kết nối có hạn riêng
// HanLayKetNoi (service chạy dưới context.WithoutCancel, S53).
//
// Hết hạn ⇒ pgx gửi CancelRequest cho Postgres, Go trả 500 và log nguyên nhân
// qua httpx.Fail.
//
// Lý do: Postgres và PgBouncer dev không đặt timeout nào (statement_timeout =
// 0, query_timeout = 0), và khảo sát KS1c đã gặp một câu chạy quá 3 phút.
// Nest không có timeout nào ⇒ sai khác có chủ đích ID-015
// (docs/intentional-diffs.md).
const TimeoutTruyVanDong = 8 * time.Second

// HanLayKetNoi là hạn 10 giây cho việc MỞ một kết nối Postgres mới (dial, TLS,
// startup, xác thực: pool.go) và cho việc CHỜ lấy kết nối từ pool (hanLay,
// hanlay.go), áp cho mọi nơi dùng pool của New. Hết hạn thì lời gọi pool trả
// context.DeadlineExceeded; route ra 500.
//
// Khớp Nest: backend/src/core/database/prisma.service.ts:14-19 dựng
// pg.Pool{max: 30, connectionTimeoutMillis: 10_000} cho @prisma/adapter-pg, và
// pg-pool áp connectionTimeoutMillis cho cả chờ lấy client từ pool lẫn kết nối
// mới.
//
// Chỉ bọc việc LẤY/MỞ kết nối: câu truy vấn chạy dưới ctx của bên gọi, hạn của
// nó (nếu có) do bên gọi đặt. search (poolCoHan), iam/auth (store) và iam/rbac
// (khoCoHan) tự bọc thêm cùng hạn này để test tiêm được hạn ngắn.
const HanLayKetNoi = 10 * time.Second
