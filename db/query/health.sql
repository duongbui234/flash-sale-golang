-- db/query/health.sql
-- name: HealthPing :one
SELECT 1::int AS ok;
