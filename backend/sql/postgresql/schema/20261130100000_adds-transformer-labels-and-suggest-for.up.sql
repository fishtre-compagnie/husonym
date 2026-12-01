-- The labels a user-defined transformer is sorted by, and what it declares it is made for,
-- which the suggestions rank it with (see backend/pkg/transformercaps).
--
-- The declaration is kept in columns, not in a jsonb document: its categories are a closed
-- vocabulary — the ones the PII detection reports — that a query may filter on (which
-- transformers are made for emails), and each column holds one shape the database checks.
-- A transformer declares something when it names at least one category: suggest_categories
-- is empty, and the two others with it, when it declares nothing.
ALTER TABLE husonym_api.transformers
  ADD COLUMN IF NOT EXISTS labels text[] NOT NULL DEFAULT '{}',
  -- The data categories it writes a realistic value for.
  ADD COLUMN IF NOT EXISTS suggest_categories text[] NOT NULL DEFAULT '{}',
  -- The locale of the values it writes, as a BCP 47 tag: fr, fr-FR.
  ADD COLUMN IF NOT EXISTS suggest_locale text NULL,
  -- The guarantees it declares, by the name of their TransformerGuarantee:
  -- TRANSFORMER_GUARANTEE_UNIQUE...
  ADD COLUMN IF NOT EXISTS suggest_guarantees text[] NOT NULL DEFAULT '{}';
