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
// startup, xác thực — cả pool, pool.go) và cho việc CHỜ lấy kết nối từ pool
// trong module search (poolCoHan, internal/search/store.go), iam/auth (store,
// internal/iam/auth/store.go) và iam/rbac (khoCoHan, internal/iam/rbac/store.go),
// dùng bởi:
//   - popular (refresh v1): hết hạn ⇒ refreshPopular của Nest nuốt lỗi và trả
//     `items: []`; Go đi cùng nhánh "DB lỗi ⇒ []" (S15);
//   - FTS của GET /api/v1/search (store_dynamic.go): hết hạn ⇒ 500;
//   - ghi search_log (search_log.go): lần ghi còn nằm trong hạn 5 giây của
//     chính nó (hanGhiSearchLog bọc cả lấy kết nối lẫn INSERT), nên thực tế
//     chờ tối đa 5 giây;
//   - iam/auth: đọc iam.users của refresh (UserTheoID); service chạy dưới
//     context.WithoutCancel (spec SP2 A37) nên đây là hạn duy nhất của việc
//     lấy kết nối; hết hạn ⇒ 500;
//   - iam/rbac: dựng lại perms:<role> (KhoaQuyenCuaRole) khi cache hụt, cùng
//     lý do.
//
// Khớp Nest: backend/src/core/database/prisma.service.ts:14-19 dựng
// pg.Pool{max: 30, connectionTimeoutMillis: 10_000} cho @prisma/adapter-pg, và
// pg-pool áp connectionTimeoutMillis cho cả chờ lấy client từ pool lẫn kết nối
// mới.
//
// Chỉ bound việc LẤY/MỞ kết nối: câu truy vấn popular vẫn không có hạn (spec
// SP1 §13.A2); câu FTS có hạn TimeoutTruyVanDong; INSERT search_log nằm trong
// hạn 5 giây nói trên.
const HanLayKetNoi = 10 * time.Second
