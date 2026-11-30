import {
  SystemTransformer,
  TransformerGuarantee,
  TransformerRef,
  TransformerSource,
  TransformerUsage,
  TransformerUsageJob,
  UserDefinedTransformer,
} from '@husonym/sdk';

/** A transformer of the catalogue: a system one, or one of the account's. */
export interface CatalogueItem {
  /** Unique among the items: `system:<source>` or `udt:<id>`. */
  key: string;
  kind: 'system' | 'udt';
  name: string;
  description: string;
  source: TransformerSource;
  /** The id of a user-defined transformer; empty for a system one. */
  udtId: string;
  /** The name of the system transformer a user-defined one is made from. */
  baseName: string;
  /** The categories it writes a realistic value for; empty, it is generic. */
  categories: string[];
  /** The language of its values, as an ISO 639-1 code; empty when they carry none. */
  language: string;
  guarantees: TransformerGuarantee[];
  labels: string[];
  /** The jobs whose mappings use it, with their columns. */
  usage: TransformerUsageJob[];
}

/** The fields the catalogue filters on, in the order their chips show. */
export const FILTER_FIELDS = [
  'category',
  'language',
  'job',
  'kind',
  'guarantee',
  'label',
] as const;
export type FilterField = (typeof FILTER_FIELDS)[number];

/** The values chosen for each field; a field with none is not filtered. */
export type Filters = Partial<Record<FilterField, string[]>>;

/** The value of the category field for a transformer that writes any value. */
export const GENERIC_CATEGORY = 'generic';
/** The value of the language field for a transformer whose values carry none. */
export const NO_LANGUAGE = 'none';
/** The value of the job field for a transformer no job uses. */
export const NO_JOB = 'none';

/**
 * Whether an item must have every chosen value of a field (the guarantees), or any
 * one of them (the other fields).
 */
export function isAllOf(field: FilterField): boolean {
  return field === 'guarantee';
}

/** The key of the item a usage names, as `CatalogueItem.key`. */
export function refKey(ref: TransformerRef | undefined): string | undefined {
  switch (ref?.transformer.case) {
    case 'systemSource':
      return `system:${ref.transformer.value}`;
    case 'userDefinedTransformerId':
      return `udt:${ref.transformer.value}`;
    default:
      return undefined;
  }
}

/** The language of a BCP 47 locale: `fr-FR` → `fr`. */
export function languageOf(locale: string): string {
  return locale.split('-')[0]?.toLowerCase() ?? '';
}

/** The transformers of the account and the system ones, by name, with their usage. */
export function buildCatalogue(
  system: SystemTransformer[],
  userDefined: UserDefinedTransformer[],
  usages: TransformerUsage[]
): CatalogueItem[] {
  const usageByKey = new Map<string, TransformerUsageJob[]>();
  for (const usage of usages) {
    const key = refKey(usage.transformer);
    if (key) {
      usageByKey.set(key, usage.jobs);
    }
  }
  const baseNames = new Map(system.map((t) => [t.source, t.name]));
  const items: CatalogueItem[] = [
    ...userDefined.map((t): CatalogueItem => {
      const key = `udt:${t.id}`;
      return {
        key,
        kind: 'udt',
        name: t.name,
        description: t.description,
        source: t.source,
        udtId: t.id,
        baseName: baseNames.get(t.source) ?? '',
        categories: t.capabilities?.categories ?? [],
        language: languageOf(t.capabilities?.locale ?? ''),
        guarantees: t.capabilities?.guarantees ?? [],
        labels: t.labels,
        usage: usageByKey.get(key) ?? [],
      };
    }),
    ...system.map((t): CatalogueItem => {
      const key = `system:${t.source}`;
      return {
        key,
        kind: 'system',
        name: t.name,
        description: t.description,
        source: t.source,
        udtId: '',
        baseName: '',
        categories: t.capabilities?.categories ?? [],
        language: languageOf(t.capabilities?.locale ?? ''),
        guarantees: t.capabilities?.guarantees ?? [],
        labels: [],
        usage: usageByKey.get(key) ?? [],
      };
    }),
  ];
  return items.sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })
  );
}

/** The number of columns a usage counts, over all its jobs. */
export function columnCount(usage: TransformerUsageJob[]): number {
  return usage.reduce((n, job) => n + job.columns.length, 0);
}

/** Whether an item has one value of a field. */
export function hasValue(
  item: CatalogueItem,
  field: FilterField,
  value: string
): boolean {
  switch (field) {
    case 'category':
      return value === GENERIC_CATEGORY
        ? item.categories.length === 0
        : item.categories.includes(value);
    case 'language':
      return value === NO_LANGUAGE
        ? item.language === ''
        : item.language === value;
    case 'job':
      return value === NO_JOB
        ? item.usage.length === 0
        : item.usage.some((job) => job.jobId === value);
    case 'kind':
      return item.kind === value;
    case 'guarantee':
      return item.guarantees.includes(Number(value) as TransformerGuarantee);
    case 'label':
      return item.labels.includes(value);
  }
}

/** Whether an item's name, description or labels hold the query, whatever the case. */
export function matchesQuery(item: CatalogueItem, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) {
    return true;
  }
  return [item.name, item.description, ...item.labels].some((s) =>
    s.toLowerCase().includes(q)
  );
}

/**
 * Whether an item passes the query and the filters. `skip` leaves a field out: the
 * counts of a field's values are the items its other filters let through.
 */
export function passes(
  item: CatalogueItem,
  query: string,
  filters: Filters,
  skip?: FilterField
): boolean {
  if (!matchesQuery(item, query)) {
    return false;
  }
  return FILTER_FIELDS.every((field) => {
    const values = filters[field] ?? [];
    if (field === skip || values.length === 0) {
      return true;
    }
    return isAllOf(field)
      ? values.every((v) => hasValue(item, field, v))
      : values.some((v) => hasValue(item, field, v));
  });
}

/**
 * The values a field takes over the items, in the order the chip lists them. The
 * job values are job ids; the guarantees are their enum numbers, as strings.
 */
export function fieldValues(
  items: CatalogueItem[],
  field: FilterField
): string[] {
  switch (field) {
    case 'category': {
      const all = new Set(items.flatMap((i) => i.categories));
      return [...[...all].sort(), GENERIC_CATEGORY];
    }
    case 'language': {
      const all = new Set(items.map((i) => i.language).filter(Boolean));
      return [...[...all].sort(), NO_LANGUAGE];
    }
    case 'job': {
      const names = jobNames(items);
      const ids = [...names.keys()].sort((a, b) =>
        (names.get(a) ?? '').localeCompare(names.get(b) ?? '')
      );
      return [...ids, NO_JOB];
    }
    case 'kind':
      return ['system', 'udt'];
    case 'guarantee':
      return [
        TransformerGuarantee.KEEPS_FORMAT,
        TransformerGuarantee.KEEPS_LENGTH,
        TransformerGuarantee.UNIQUE,
        TransformerGuarantee.DETERMINISTIC,
        TransformerGuarantee.VALID_CHECK_DIGIT,
      ].map(String);
    case 'label':
      return [...new Set(items.flatMap((i) => i.labels))].sort();
  }
}

/** The job names of a catalogue, by job id. */
export function jobNames(items: CatalogueItem[]): Map<string, string> {
  const names = new Map<string, string>();
  items.forEach((i) =>
    i.usage.forEach((job) => names.set(job.jobId, job.jobName))
  );
  return names;
}
