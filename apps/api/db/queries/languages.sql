-- name: ListActiveLanguages :many
SELECT code, name, native_name, direction, is_active, sort_order
FROM languages
WHERE is_active = TRUE
ORDER BY sort_order ASC, code ASC;

-- name: GetLanguageByCode :one
SELECT code, name, native_name, direction, is_active, sort_order
FROM languages
WHERE code = $1;
