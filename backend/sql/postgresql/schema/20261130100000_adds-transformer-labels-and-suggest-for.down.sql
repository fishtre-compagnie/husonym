ALTER TABLE husonym_api.transformers
  DROP COLUMN IF EXISTS suggest_guarantees,
  DROP COLUMN IF EXISTS suggest_locale,
  DROP COLUMN IF EXISTS suggest_categories,
  DROP COLUMN IF EXISTS labels;
