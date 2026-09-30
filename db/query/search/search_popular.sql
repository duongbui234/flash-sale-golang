-- db/query/search/search_popular.sql
-- Module search (chủ bảng search.search_log, db/ownership.yaml), chủ đề popular.

-- name: ListPopularQueries :many
-- GET /api/v1/search/popular (spec SP1 §13.A2 "SQL"). Câu Nest NGUYÊN VĂN
-- (search-popular.service.ts:49-57, $queryRaw không tham số):
--   - NOW() là đồng hồ Postgres, không truyền thời gian từ Go;
--   - cửa sổ so cột timestamp với timestamptz nên theo TimeZone của phiên
--     (NB-019; pg.SelfTest đòi UTC);
--   - query nhóm nguyên văn: iphone, Iphone, " iphone" là ba nhóm (NB-020);
--   - ORDER BY không tie-break: tập ở biên LIMIT 20 tuỳ plan (NB-018).
-- internal/search/store_test.go khoá câu này (theo token) với đúng byte mà
-- Prisma gửi; store_integration_test.go chạy hai câu dưới hai plan.
SELECT query, COUNT(*)::int AS "searchCount"
FROM search.search_log
WHERE created_at > NOW() - INTERVAL '7 days'
  AND result_count > 0
GROUP BY query
ORDER BY COUNT(*) DESC
LIMIT 20;
