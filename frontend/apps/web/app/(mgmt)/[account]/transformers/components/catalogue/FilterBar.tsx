'use client';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import { cn } from '@/libs/utils';
import { TransformerGuarantee } from '@husonym/sdk';
import {
  CheckIcon,
  ChevronDownIcon,
  Cross2Icon,
  ListBulletIcon,
  MagnifyingGlassIcon,
  ViewGridIcon,
} from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { ReactElement, useCallback, useMemo, useState } from 'react';
import {
  useGuaranteeLabel,
  useLanguageLabel,
  usePiiCategoryLabel,
} from './labels';
import {
  CatalogueItem,
  FILTER_FIELDS,
  FilterField,
  Filters,
  GENERIC_CATEGORY,
  NO_JOB,
  NO_LANGUAGE,
  fieldValues,
  hasValue,
  isAllOf,
  jobNames,
  passes,
} from './model';

export type CatalogueView = 'grid' | 'list';

interface Props {
  items: CatalogueItem[];
  query: string;
  onQueryChange(query: string): void;
  filters: Filters;
  onFiltersChange(filters: Filters): void;
  resultCount: number;
  view: CatalogueView;
  onViewChange(view: CatalogueView): void;
}

/**
 * The search, one chip per field (always shown: a click opens its values), the count of
 * the results, and the choice between the grid and the list.
 */
export default function FilterBar(props: Props): ReactElement {
  const {
    items,
    query,
    onQueryChange,
    filters,
    onFiltersChange,
    resultCount,
    view,
    onViewChange,
  } = props;
  const t = useTranslations('connections.transformers.catalogue');
  const valueLabel = useValueLabel(items);
  const hasFilters = FILTER_FIELDS.some((f) => (filters[f] ?? []).length > 0);

  function setField(field: FilterField, values: string[]): void {
    const next = { ...filters };
    if (values.length) {
      next[field] = values;
    } else {
      delete next[field];
    }
    onFiltersChange(next);
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <label className="relative w-full sm:w-64">
        <span className="sr-only">{t('searchLabel')}</span>
        <MagnifyingGlassIcon
          aria-hidden
          className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
        />
        <Input
          type="search"
          className="h-9 pl-9"
          placeholder={t('searchPlaceholder')}
          value={query}
          onChange={(e) => onQueryChange(e.target.value)}
        />
      </label>
      {FILTER_FIELDS.map((field) => (
        <FilterChip
          key={field}
          field={field}
          items={items}
          query={query}
          filters={filters}
          selected={filters[field] ?? []}
          onChange={(values) => setField(field, values)}
          valueLabel={valueLabel}
        />
      ))}
      {(hasFilters || query) && (
        <Button
          variant="link"
          size="sm"
          className="px-1"
          onClick={() => {
            onFiltersChange({});
            onQueryChange('');
          }}
        >
          {t('clearAll')}
        </Button>
      )}
      <div className="ml-auto flex items-center gap-3">
        <span
          className="text-sm text-muted-foreground tabular-nums"
          aria-live="polite"
        >
          {t('results', { count: resultCount })}
        </span>
        <div
          role="group"
          aria-label={t('view')}
          className="flex rounded-[10px] border border-border bg-card p-[3px]"
        >
          {(
            [
              ['grid', t('viewGrid'), <ViewGridIcon key="g" />],
              ['list', t('viewList'), <ListBulletIcon key="l" />],
            ] as const
          ).map(([value, label, icon]) => (
            <button
              key={value}
              type="button"
              aria-pressed={view === value}
              aria-label={label}
              title={label}
              onClick={() => onViewChange(value)}
              className={cn(
                'grid size-7 cursor-pointer place-items-center rounded-[7px] transition-colors',
                view === value
                  ? 'bg-brand-soft text-link'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              {icon}
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}

type ValueLabel = (field: FilterField, value: string) => string;

/** The label of each value of each field. */
function useValueLabel(items: CatalogueItem[]): ValueLabel {
  const t = useTranslations('connections.transformers.catalogue');
  const categoryLabel = usePiiCategoryLabel();
  const languageLabel = useLanguageLabel();
  const guaranteeLabel = useGuaranteeLabel();
  const names = useMemo(() => jobNames(items), [items]);
  return useCallback(
    (field: FilterField, value: string) => {
      switch (field) {
        case 'category':
          return value === GENERIC_CATEGORY
            ? t('generic')
            : categoryLabel(value);
        case 'language':
          return value === NO_LANGUAGE ? t('noLanguage') : languageLabel(value);
        case 'job':
          return value === NO_JOB ? t('noJob') : (names.get(value) ?? value);
        case 'kind':
          return value === 'udt' ? t('kindUdt') : t('kindSystem');
        case 'guarantee':
          return guaranteeLabel(Number(value) as TransformerGuarantee);
        case 'label':
          return value;
      }
    },
    [t, categoryLabel, languageLabel, guaranteeLabel, names]
  );
}

interface FilterChipProps {
  field: FilterField;
  items: CatalogueItem[];
  query: string;
  filters: Filters;
  selected: string[];
  onChange(values: string[]): void;
  valueLabel: ValueLabel;
}

/**
 * A field's chip. Idle, its name; a click opens its values as a checklist with the count
 * of the results each would give. Active, it shows its selection and an × that removes it.
 */
function FilterChip(props: FilterChipProps): ReactElement {
  const { field, items, query, filters, selected, onChange, valueLabel } =
    props;
  const t = useTranslations('connections.transformers.catalogue');
  const [open, setOpen] = useState(false);
  const fieldLabel = t(`fields.${field}`);
  const active = selected.length > 0;

  const options = useMemo(
    () =>
      fieldValues(items, field).map((value) => ({
        value,
        count: items.filter(
          (i) => passes(i, query, filters, field) && hasValue(i, field, value)
        ).length,
      })),
    [items, field, query, filters]
  );

  function toggle(value: string): void {
    onChange(
      selected.includes(value)
        ? selected.filter((v) => v !== value)
        : [...selected, value]
    );
  }

  const shown = selected.map((v) => valueLabel(field, v));
  const summary =
    shown.length > 2
      ? `${shown.slice(0, 2).join(', ')} +${shown.length - 2}`
      : shown.join(` ${isAllOf(field) ? t('joinAnd') : t('joinOr')} `);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      {active ? (
        <span className="inline-flex items-stretch overflow-hidden rounded-full border border-primary bg-brand-soft text-[13px] text-link">
          <PopoverTrigger asChild>
            <button
              type="button"
              className="cursor-pointer py-1 pl-3 pr-1.5 hover:bg-primary/10"
            >
              <span className="opacity-80">
                {t('activeField', { field: fieldLabel })}
              </span>{' '}
              {summary}
            </button>
          </PopoverTrigger>
          <button
            type="button"
            aria-label={t('removeFilter', { field: fieldLabel })}
            className="cursor-pointer py-1 pl-1.5 pr-2.5 hover:bg-primary/10"
            onClick={() => onChange([])}
          >
            <Cross2Icon className="h-3.5 w-3.5" />
          </button>
        </span>
      ) : (
        <PopoverTrigger asChild>
          <button
            type="button"
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-border bg-card py-1 pl-3 pr-2.5 text-[13px] text-foreground transition-colors hover:bg-hover aria-expanded:bg-hover"
          >
            {fieldLabel}
            <ChevronDownIcon
              aria-hidden
              className="h-3.5 w-3.5 text-muted-foreground"
            />
          </button>
        </PopoverTrigger>
      )}
      <PopoverContent align="start" className="w-72 p-1.5">
        <div className="flex items-center justify-between px-2 py-1.5 text-xs text-muted-foreground">
          <span>
            {fieldLabel}
            {isAllOf(field) && ` · ${t('allOf')}`}
          </span>
          {active && (
            <button
              type="button"
              className="cursor-pointer text-link hover:underline"
              onClick={() => onChange([])}
            >
              {t('clearField')}
            </button>
          )}
        </div>
        <div
          role="group"
          aria-label={fieldLabel}
          className="max-h-72 overflow-y-auto"
        >
          {options.map(({ value, count }) => {
            const checked = selected.includes(value);
            return (
              <button
                key={value}
                type="button"
                aria-pressed={checked}
                onClick={() => toggle(value)}
                className="flex w-full cursor-pointer items-center justify-between gap-3 rounded-lg px-2 py-1.5 text-left text-sm hover:bg-hover"
              >
                <span className="flex min-w-0 items-center gap-2">
                  <span
                    aria-hidden
                    className={cn(
                      'grid size-4 shrink-0 place-items-center rounded border',
                      checked
                        ? 'border-primary bg-primary text-primary-foreground'
                        : 'border-input bg-card'
                    )}
                  >
                    {checked && <CheckIcon className="h-3 w-3" />}
                  </span>
                  <span className="truncate">{valueLabel(field, value)}</span>
                </span>
                <span className="text-xs text-muted-foreground tabular-nums">
                  {count}
                </span>
              </button>
            );
          })}
        </div>
      </PopoverContent>
    </Popover>
  );
}
