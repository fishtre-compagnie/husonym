'use client';
import {
  GUARANTEES,
  PII_CATEGORIES,
  usePiiCategoryLabel,
} from '@/app/(mgmt)/[account]/transformers/components/catalogue/labels';
import { Segmented } from '@/components/ds';
import { cn } from '@/libs/utils';
import { useTranslations } from 'next-intl';
import { ReactElement, useId, useMemo } from 'react';
import { SuggestForFormValue } from './declaration';

interface Props {
  value: SuggestForFormValue;
  onChange(value: SuggestForFormValue): void;
  disabled?: boolean;
}

type LanguageChoice = 'all' | 'fr' | 'en';

/**
 * When to suggest a JavaScript transformer: the categories of data it writes, the
 * language of its values, what its code guarantees. Without a category it is never
 * suggested, so the language and the guarantees wait for one.
 */
export default function SuggestForFields(props: Props): ReactElement {
  const { value, onChange, disabled } = props;
  const t = useTranslations('connections.transformers.suggestFor');
  const categoryLabel = usePiiCategoryLabel();
  const hintId = useId();
  const needsCategory = value.categories.length === 0;

  const categories = useMemo(
    () =>
      [...PII_CATEGORIES].sort((a, b) =>
        categoryLabel(a).localeCompare(categoryLabel(b))
      ),
    [categoryLabel]
  );

  // A locale the form did not write (fr-FR, de) shows as its language, and stays as it
  // is until another is picked.
  const language: LanguageChoice = value.locale
    ? value.locale.toLowerCase().startsWith('fr')
      ? 'fr'
      : value.locale.toLowerCase().startsWith('en')
        ? 'en'
        : 'all'
    : 'all';

  function toggleCategory(category: string): void {
    onChange({
      ...value,
      categories: value.categories.includes(category)
        ? value.categories.filter((c) => c !== category)
        : [...value.categories, category],
    });
  }

  function toggleGuarantee(guarantee: number): void {
    onChange({
      ...value,
      guarantees: value.guarantees.includes(guarantee)
        ? value.guarantees.filter((g) => g !== guarantee)
        : [...value.guarantees, guarantee].sort((a, b) => a - b),
    });
  }

  return (
    <fieldset
      disabled={disabled}
      aria-describedby={hintId}
      className="flex flex-col gap-4 rounded-2xl border border-line-soft bg-card p-4"
    >
      <legend className="px-1 font-display text-base font-semibold">
        {t('title')}
      </legend>
      <p id={hintId} className="m-0 text-[13px] text-muted-foreground">
        {t('hint')}
      </p>
      <div className="flex flex-col gap-2">
        <span className="text-sm font-medium">{t('categories')}</span>
        <div className="flex flex-wrap gap-1.5">
          {categories.map((category) => {
            const on = value.categories.includes(category);
            return (
              <button
                key={category}
                type="button"
                aria-pressed={on}
                onClick={() => toggleCategory(category)}
                className={cn(
                  'cursor-pointer rounded-full border px-2.5 py-1 text-xs transition-colors',
                  on
                    ? 'border-primary bg-brand-soft text-link'
                    : 'border-border bg-card text-foreground hover:bg-hover'
                )}
              >
                {categoryLabel(category)}
              </button>
            );
          })}
        </div>
      </div>
      <div
        className={cn(
          'flex flex-col gap-4',
          needsCategory && 'pointer-events-none opacity-50'
        )}
        aria-disabled={needsCategory || undefined}
        inert={needsCategory || undefined}
      >
        {needsCategory && (
          <p className="m-0 text-[13px] text-muted-foreground">
            {t('needsCategory')}
          </p>
        )}
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{t('language')}</span>
          <Segmented<LanguageChoice>
            ariaLabel={t('language')}
            className="w-fit"
            value={language}
            onChange={(next) =>
              onChange({ ...value, locale: next === 'all' ? '' : next })
            }
            options={[
              { value: 'all', label: t('languageAll') },
              { value: 'fr', label: t('languageFr') },
              { value: 'en', label: t('languageEn') },
            ]}
          />
        </div>
        <div className="flex flex-col gap-2">
          <span className="text-sm font-medium">{t('guarantees')}</span>
          <div className="grid gap-1.5 sm:grid-cols-2">
            {GUARANTEES.map((g) => (
              <label
                key={g.value}
                className="flex cursor-pointer items-center gap-2 text-sm"
              >
                <input
                  type="checkbox"
                  className="size-4 accent-[var(--primary)]"
                  checked={value.guarantees.includes(g.value)}
                  onChange={() => toggleGuarantee(g.value)}
                />
                {t(`guaranteeLabels.${g.key}`)}
              </label>
            ))}
          </div>
        </div>
      </div>
    </fieldset>
  );
}
