-- name: GetUserDefinedTransformersByAccount :many
SELECT t.* from husonym_api.transformers t
INNER JOIN husonym_api.accounts a ON a.id = t.account_id
WHERE a.id = sqlc.arg('accountId')
ORDER BY t.name ASC;

-- name: GetUserDefinedTransformerById :one
SELECT * from husonym_api.transformers WHERE id = $1;

-- name: CreateUserDefinedTransformer :one
INSERT INTO husonym_api.transformers (
  name, description, source, account_id, transformer_config, created_by_id, updated_by_id,
  labels, suggest_categories, suggest_locale, suggest_guarantees
) VALUES (
  $1, $2, $3, $4, $5, $6, $7,
  COALESCE(sqlc.arg('labels')::text[], '{}'), COALESCE(sqlc.arg('suggestCategories')::text[], '{}'), sqlc.narg('suggestLocale'),
  COALESCE(sqlc.arg('suggestGuarantees')::text[], '{}')
)
RETURNING *;

-- name: DeleteUserDefinedTransformerById :exec
DELETE FROM husonym_api.transformers WHERE id = $1;


-- name: UpdateUserDefinedTransformer :one
UPDATE husonym_api.transformers
SET
  name = $1,
  description = $2,
  transformer_config = $3,
  updated_by_id = $4,
  labels = COALESCE(sqlc.arg('labels')::text[], '{}'),
  suggest_categories = COALESCE(sqlc.arg('suggestCategories')::text[], '{}'),
  suggest_locale = sqlc.narg('suggestLocale'),
  suggest_guarantees = COALESCE(sqlc.arg('suggestGuarantees')::text[], '{}')
WHERE id = $5
RETURNING *;


-- name: IsTransformerNameAvailable :one
SELECT count(t.id) from husonym_api.transformers t
INNER JOIN husonym_api.accounts a ON a.id = t.account_id
WHERE a.id = sqlc.arg('accountId') and t.name = sqlc.arg('transformerName');

-- name: CountUserDefinedTransformersOutsideAccount :one
SELECT count(t.id) from husonym_api.transformers t
WHERE t.id = ANY(sqlc.arg('transformerIds')::uuid[]) and t.account_id <> sqlc.arg('accountId');
