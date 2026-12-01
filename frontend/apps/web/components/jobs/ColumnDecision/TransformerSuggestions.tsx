import { Pill } from '@/components/ds';
import { categoryKey } from '@/components/jobs/JobMappingTable/RgpdCell';
import { TransformerResult } from '@/components/jobs/SchemaTable/transformer-handler';
import {
  isOfferedSelected,
  OfferedTransformer,
  transformerKey,
} from '@/components/jobs/SchemaTable/TransformerSelect';
import { useAccount } from '@/components/providers/account-provider';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { cn } from '@/libs/utils';
import { JobMappingTransformerForm } from '@/yup-validations/jobs';
import { useQuery } from '@connectrpc/connect-query';
import {
  ExcludedTransformer,
  TransformerExclusionReason,
  TransformerRef,
  TransformersService,
  TransformerSuggestion,
  TransformerSuggestionReason,
} from '@husonym/sdk';
import { CheckIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { ReactElement, useState } from 'react';

// The column the suggestions are asked for. Only a column of personal data gets them.
export interface SuggestionsTarget {
  connectionId: string;
  schema: string;
  table: string;
  column: string;
  // The category the PII detection gave the column.
  dataCategory: string;
}

// How many suggestions the panel shows.
const SHOWN = 3;

interface Suggested {
  offered: OfferedTransformer;
  suggestion: TransformerSuggestion;
}

export interface ColumnSuggestions {
  status: 'loading' | 'error' | 'ready';
  // The category the reasons speak of.
  category: string;
  // The best ones among the transformers the column is offered, best first.
  suggested: Suggested[];
  excluded: ExcludedTransformer[];
}

function refKey(ref: TransformerRef | undefined): string | undefined {
  switch (ref?.transformer.case) {
    case 'systemSource':
      return `system:${ref.transformer.value}`;
    case 'userDefinedTransformerId':
      return `userDefined:${ref.transformer.value}`;
    default:
      return undefined;
  }
}

// The suggestions of one column, kept per column by the query cache. A suggestion is kept only
// when it is among the transformers the column is offered (the ones of the select), so that
// using it gives the same value as picking it there.
export function useColumnSuggestions(
  target: SuggestionsTarget | undefined,
  getTransformers: () => TransformerResult
): ColumnSuggestions | undefined {
  const { account } = useAccount();
  // The panel is mounted per column: what it is offered does not change while it is open.
  const [available] = useState(() =>
    target ? getTransformers() : { system: [], userDefined: [] }
  );
  const enabled = !!target && !!account?.id;
  const { data, isLoading, isError } = useQuery(
    TransformersService.method.getTransformerSuggestions,
    {
      accountId: account?.id ?? '',
      connectionId: target?.connectionId ?? '',
      schema: target?.schema ?? '',
      table: target?.table ?? '',
      columns: target ? [target.column] : [],
    },
    { enabled, staleTime: 5 * 60 * 1000, retry: false }
  );
  if (!target) {
    return undefined;
  }
  if (isError) {
    return { status: 'error', category: '', suggested: [], excluded: [] };
  }
  if (isLoading || !data) {
    return { status: 'loading', category: '', suggested: [], excluded: [] };
  }

  const column = data.columns.find((c) => c.column === target.column);
  const byKey = new Map<string, OfferedTransformer>([
    ...available.userDefined.map((u): [string, OfferedTransformer] => {
      const o: OfferedTransformer = { kind: 'userDefined', transformer: u };
      return [transformerKey(o), o];
    }),
    ...available.system.map((s): [string, OfferedTransformer] => {
      const o: OfferedTransformer = { kind: 'system', transformer: s };
      return [transformerKey(o), o];
    }),
  ]);
  const suggested: Suggested[] = [];
  for (const suggestion of column?.suggestions ?? []) {
    const key = refKey(suggestion.transformer);
    const offered = key ? byKey.get(key) : undefined;
    if (offered) {
      suggested.push({ offered, suggestion });
    }
    if (suggested.length === SHOWN) {
      break;
    }
  }
  return {
    status: 'ready',
    category: column?.dataCategory || target.dataCategory,
    suggested,
    excluded: column?.excluded ?? [],
  };
}

type ReasonKey =
  | 'categoryValue'
  | 'writesValue'
  | 'languageMatch'
  | 'keepsCheckDigit'
  | 'keepsFormat'
  | 'deterministic'
  | 'systemTransformer'
  | 'name';

const REASON_KEYS: Partial<Record<TransformerSuggestionReason, ReasonKey>> = {
  [TransformerSuggestionReason.CATEGORY_VALUE]: 'categoryValue',
  [TransformerSuggestionReason.WRITES_VALUE]: 'writesValue',
  [TransformerSuggestionReason.LANGUAGE_MATCH]: 'languageMatch',
  [TransformerSuggestionReason.KEEPS_CHECK_DIGIT]: 'keepsCheckDigit',
  [TransformerSuggestionReason.KEEPS_FORMAT]: 'keepsFormat',
  [TransformerSuggestionReason.DETERMINISTIC]: 'deterministic',
  [TransformerSuggestionReason.SYSTEM_TRANSFORMER]: 'systemTransformer',
  [TransformerSuggestionReason.NAME]: 'name',
};

type ExclusionKey =
  | 'needsConfiguration'
  | 'passthroughOnPersonalData'
  | 'foreignKey'
  | 'nullOnNotNull'
  | 'noColumnDefault'
  | 'valueOutOfRange'
  | 'maxLengthExceeded'
  | 'notUnique';

const EXCLUSION_KEYS: Partial<
  Record<TransformerExclusionReason, ExclusionKey>
> = {
  [TransformerExclusionReason.NEEDS_CONFIGURATION]: 'needsConfiguration',
  [TransformerExclusionReason.PASSTHROUGH_ON_PERSONAL_DATA]:
    'passthroughOnPersonalData',
  [TransformerExclusionReason.FOREIGN_KEY]: 'foreignKey',
  [TransformerExclusionReason.NULL_ON_NOT_NULL]: 'nullOnNotNull',
  [TransformerExclusionReason.NO_COLUMN_DEFAULT]: 'noColumnDefault',
  [TransformerExclusionReason.VALUE_OUT_OF_RANGE]: 'valueOutOfRange',
  [TransformerExclusionReason.MAX_LENGTH_EXCEEDED]: 'maxLengthExceeded',
  [TransformerExclusionReason.NOT_UNIQUE]: 'notUnique',
};

// What the first suggestion wins on, the way a person reads it: a system transformer is not
// a quality, nor is its name, and writing a value goes without saying once it writes a
// realistic one.
function winsOn(reasons: TransformerSuggestionReason[]): ReasonKey[] {
  const keys = reasons
    .map((r) => REASON_KEYS[r])
    .filter(
      (k): k is ReasonKey =>
        k !== undefined && k !== 'systemTransformer' && k !== 'name'
    );
  return (
    keys.includes('categoryValue')
      ? keys.filter((k) => k !== 'writesValue')
      : keys
  ).slice(0, 3);
}

interface Props {
  suggestions: ColumnSuggestions;
  value: JobMappingTransformerForm;
  onPick(offered: OfferedTransformer): void;
  createHref?: string;
}

// The transformers suggested for the column, why the first wins and what the others lose
// on, and why the excluded ones are not offered.
export default function TransformerSuggestions(props: Props): ReactElement {
  const { suggestions, value, onPick, createHref } = props;
  const t = useTranslations('mapping.columnDecision.suggestions');
  const tCategory = useTranslations('mapping.jobMappingTable.rgpdCell');

  const catKey = suggestions.category
    ? categoryKey(suggestions.category)
    : undefined;
  const category = catKey
    ? tCategory(`categories.${catKey}`)
    : suggestions.category;

  return (
    <section className="flex flex-col gap-3">
      <Label>{t('title')}</Label>
      {suggestions.status === 'loading' && (
        <div className="flex flex-col gap-2" aria-busy>
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-14 w-full" />
        </div>
      )}
      {suggestions.status === 'error' && (
        <p className="text-xs text-muted-foreground">{t('error')}</p>
      )}
      {suggestions.status === 'ready' &&
        (suggestions.suggested.length === 0 ? (
          <Alert variant="warning">
            <AlertTitle>{t('none.title')}</AlertTitle>
            <AlertDescription>
              {t('none.body')}{' '}
              {createHref && (
                <a
                  href={createHref}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-link underline-offset-2 hover:underline"
                >
                  {t('none.create')}
                </a>
              )}
            </AlertDescription>
          </Alert>
        ) : (
          <>
            <ul className="flex flex-col gap-2">
              {suggestions.suggested.map(({ offered, suggestion }, i) => {
                const chosen = isOfferedSelected(value, offered);
                const why =
                  i === 0
                    ? winsOn(suggestion.reasons).map((k) =>
                        t(`wins.${k}`, { category })
                      )
                    : [REASON_KEYS[suggestion.lostOn]]
                        .filter((k): k is ReasonKey => k !== undefined)
                        .map((k) => t(`lost.${k}`, { category }));
                return (
                  <li
                    key={transformerKey(offered)}
                    className={cn(
                      'flex flex-col gap-1 rounded-lg border px-3 py-2',
                      chosen
                        ? 'border-link/40 bg-brand-soft'
                        : 'border-line-soft'
                    )}
                  >
                    <div className="flex flex-row flex-wrap items-center gap-2">
                      <span className="text-sm font-medium">
                        {offered.transformer.name}
                      </span>
                      {i === 0 && <Pill tone="brand">{t('recommended')}</Pill>}
                      {offered.kind === 'userDefined' && (
                        <Pill tone="quiet">{t('custom')}</Pill>
                      )}
                      <div className="grow" />
                      {chosen ? (
                        <span className="inline-flex items-center gap-1 text-xs font-medium text-ok">
                          <CheckIcon className="h-3.5 w-3.5" />
                          {t('chosen')}
                        </span>
                      ) : (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="h-7"
                          onClick={() => onPick(offered)}
                        >
                          {t('use')}
                        </Button>
                      )}
                    </div>
                    {why.length > 0 && (
                      <p className="text-xs text-muted-foreground">
                        {why.join(' · ')}
                      </p>
                    )}
                  </li>
                );
              })}
            </ul>
            <WhyNotOthers excluded={suggestions.excluded} category={category} />
          </>
        ))}
    </section>
  );
}

// The transformers the column does not take. The ones made for another type or another
// category are counted, not listed: there are dozens, and the reason is the same.
function WhyNotOthers(props: {
  excluded: ExcludedTransformer[];
  category: string;
}): ReactElement {
  const { excluded, category } = props;
  const t = useTranslations('mapping.columnDecision.suggestions');

  const listed = excluded.filter((e) => EXCLUSION_KEYS[e.reason] !== undefined);
  const otherKind = excluded.filter(
    (e) => e.reason === TransformerExclusionReason.WRONG_DATA_KIND
  ).length;
  const otherCategory = excluded.filter(
    (e) => e.reason === TransformerExclusionReason.CATEGORY_MISMATCH
  ).length;

  return (
    <details className="text-xs">
      <summary className="cursor-pointer text-muted-foreground hover:text-foreground">
        {t('whyNot')}
      </summary>
      <ul className="mt-2 flex flex-col gap-1">
        {listed.map((e) => {
          const key = EXCLUSION_KEYS[e.reason];
          return (
            <li key={refKey(e.transformer) ?? e.name}>
              <span className="font-medium">{e.name}</span>{' '}
              <span className="text-muted-foreground">
                {key ? t(`excluded.${key}`) : ''}
              </span>
            </li>
          );
        })}
        {otherCategory > 0 && (
          <li className="text-muted-foreground">
            {t('excluded.categoryMismatch', {
              count: otherCategory,
              category,
            })}
          </li>
        )}
        {otherKind > 0 && (
          <li className="text-muted-foreground">
            {t('excluded.wrongDataKind', { count: otherKind })}
          </li>
        )}
        {listed.length === 0 && otherCategory === 0 && otherKind === 0 && (
          <li className="text-muted-foreground">{t('noneExcluded')}</li>
        )}
      </ul>
    </details>
  );
}
