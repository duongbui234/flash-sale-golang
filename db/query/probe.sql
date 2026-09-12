-- name: ProbeFullTextSearch :many
SELECT id, name
FROM catalog.product_view
WHERE search_vector @@ to_tsquery('simple', $1)
ORDER BY ts_rank(search_vector, to_tsquery('simple', $1)) DESC, id ASC
LIMIT 24;
