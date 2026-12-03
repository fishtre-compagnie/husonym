'use client';

import ConfirmationDialog from '@/components/ConfirmationDialog';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { MagicWandIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { ReactElement, useState } from 'react';
import { toast } from 'sonner';
import type { SuggestionPlan, SuggestionScope } from './MappingExplorer';

interface Props {
  plan(scope: SuggestionScope): SuggestionPlan;
  onApply(scope: SuggestionScope): number;
  // Classes of the button, to size it like its neighbours.
  className?: string;
}

// How many transformers the summary names before it counts the others.
const NAMED = 6;

// Applies the suggested transformer of every column of personal data, in one go, rather than
// column after column. The columns still in clear by default; every one when asked, which
// brings back the suggestions after the whole mapping was set to Passthrough.
export default function ApplySuggestionsButton(props: Props): ReactElement {
  const { plan, onApply, className } = props;
  const t = useTranslations(
    'mapping.jobMappingTable.explorer.applySuggestions'
  );
  const [scope, setScope] = useState<SuggestionScope>('clear');

  const clear = plan('clear');
  const all = plan('all');
  const chosen = scope === 'clear' ? clear : all;
  const named = chosen.byTransformer.slice(0, NAMED);
  const others = chosen.byTransformer
    .slice(NAMED)
    .reduce((n, x) => n + x.count, 0);

  return (
    <ConfirmationDialog
      trigger={
        <Button
          type="button"
          variant="outline"
          className={className}
          disabled={all.count === 0}
          title={all.count === 0 ? t('nothing') : undefined}
        >
          <MagicWandIcon className="mr-2 h-4 w-4" />
          {t('button', { count: clear.count })}
        </Button>
      }
      headerText={t('header')}
      description={t('description')}
      containerClassName="max-w-xl"
      buttonText={t('confirm', { count: chosen.count })}
      body={
        <div className="flex flex-col gap-5">
          <RadioGroup
            value={scope}
            onValueChange={(v) => setScope(v as SuggestionScope)}
            className="flex flex-col gap-3"
          >
            <ScopeOption
              value="clear"
              title={t('scopeClear', { count: clear.count })}
              description={t('scopeClearDescription')}
            />
            <ScopeOption
              value="all"
              title={t('scopeAll', { count: all.count })}
              description={t('scopeAllDescription')}
            />
          </RadioGroup>
          <div className="rounded-xl bg-muted px-4 py-3 text-sm">
            {chosen.count === 0 ? (
              <p className="m-0 text-muted-foreground">{t('noChange')}</p>
            ) : (
              <ul className="m-0 flex list-none flex-col gap-1 p-0">
                {named.map((x) => (
                  <li key={x.name} className="flex justify-between gap-4">
                    <span>{x.name}</span>
                    <span className="tabular-nums text-muted-foreground">
                      {t('columns', { count: x.count })}
                    </span>
                  </li>
                ))}
                {others > 0 && (
                  <li className="text-muted-foreground">
                    {t('others', { count: others })}
                  </li>
                )}
              </ul>
            )}
          </div>
          <p className="m-0 text-xs text-muted-foreground">{t('note')}</p>
        </div>
      }
      onConfirm={() => {
        const applied = onApply(scope);
        toast.success(t('applied', { count: applied }));
      }}
    />
  );
}

function ScopeOption(props: {
  value: SuggestionScope;
  title: string;
  description: string;
}): ReactElement {
  const { value, title, description } = props;
  const id = `apply-suggestions-${value}`;
  return (
    <div className="flex items-start gap-3">
      <RadioGroupItem value={value} id={id} className="mt-0.5" />
      <Label htmlFor={id} className="flex cursor-pointer flex-col gap-1">
        <span className="font-medium">{title}</span>
        <span className="font-normal text-muted-foreground">{description}</span>
      </Label>
    </div>
  );
}
