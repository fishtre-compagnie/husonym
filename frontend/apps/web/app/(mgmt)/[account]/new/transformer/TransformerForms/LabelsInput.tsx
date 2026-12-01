'use client';
import { cn } from '@/libs/utils';
import { Cross2Icon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { KeyboardEvent, ReactElement, useId, useState } from 'react';

const MAX_LABELS = 20;
const MAX_LABEL_LENGTH = 50;

interface Props {
  value: string[];
  onChange(labels: string[]): void;
  /** The labels the account's other transformers carry, offered in one click. */
  suggestions: string[];
  disabled?: boolean;
}

/**
 * The labels of a transformer as chips: Enter or a comma adds what is typed, × removes a
 * chip, Backspace in an empty field removes the last one.
 */
export default function LabelsInput(props: Props): ReactElement {
  const { value, onChange, suggestions, disabled } = props;
  const t = useTranslations('connections.transformers.labelsField');
  const [draft, setDraft] = useState('');
  const [error, setError] = useState<string>();
  const errorId = useId();

  // Adds the labels typed, in one change; false, with the reason shown, when one of them
  // cannot be added.
  function add(...raws: string[]): boolean {
    const next = [...value];
    for (const raw of raws) {
      const label = raw.trim();
      if (!label || next.includes(label)) {
        continue;
      }
      if (label.length > MAX_LABEL_LENGTH) {
        setError(t('tooLong'));
        return false;
      }
      if (next.length >= MAX_LABELS) {
        setError(t('tooMany'));
        return false;
      }
      next.push(label);
    }
    setError(undefined);
    if (next.length !== value.length) {
      onChange(next);
    }
    return true;
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>): void {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault();
      if (add(draft)) {
        setDraft('');
      }
    } else if (e.key === 'Backspace' && draft === '' && value.length > 0) {
      e.preventDefault();
      onChange(value.slice(0, -1));
    }
  }

  const offered = suggestions.filter((s) => !value.includes(s));

  return (
    <div className="flex flex-col gap-2">
      <div
        className={cn(
          'flex min-h-10 flex-wrap items-center gap-1.5 rounded-[10px] border border-input bg-card px-2 py-1.5 focus-within:ring-1 focus-within:ring-ring',
          disabled && 'opacity-50'
        )}
      >
        {value.map((label) => (
          <span
            key={label}
            className="inline-flex items-center gap-1 rounded-md bg-brand-soft py-0.5 pl-2 pr-1 text-xs text-link"
          >
            {label}
            <button
              type="button"
              disabled={disabled}
              aria-label={t('remove', { label })}
              className="grid size-4 cursor-pointer place-items-center rounded hover:bg-primary/10"
              onClick={() => onChange(value.filter((l) => l !== label))}
            >
              <Cross2Icon className="h-3 w-3" />
            </button>
          </span>
        ))}
        <input
          value={draft}
          disabled={disabled}
          onChange={(e) => {
            const next = e.target.value;
            // A comma typed or pasted closes the label before it.
            if (next.includes(',')) {
              const parts = next.split(',');
              const rest = parts.pop() ?? '';
              setDraft(add(...parts) ? rest : next);
              return;
            }
            setDraft(next);
          }}
          onKeyDown={onKeyDown}
          onBlur={() => {
            if (draft.trim() && add(draft)) {
              setDraft('');
            }
          }}
          placeholder={value.length ? t('placeholderMore') : t('placeholder')}
          aria-label={t('inputLabel')}
          aria-invalid={!!error}
          aria-describedby={error ? errorId : undefined}
          autoComplete="off"
          className="min-w-[10ch] flex-1 border-0 bg-transparent px-1 py-0.5 text-sm outline-none placeholder:text-muted-foreground/70"
        />
      </div>
      {error && (
        <p id={errorId} className="m-0 text-[13px] text-danger-fg">
          {error}
        </p>
      )}
      {offered.length > 0 && !disabled && (
        <div className="flex flex-wrap items-center gap-1.5 text-[13px]">
          <span className="text-muted-foreground">{t('existing')}</span>
          {offered.map((label) => (
            <button
              key={label}
              type="button"
              className="cursor-pointer rounded-md border border-dashed border-border px-2 py-0.5 text-xs text-foreground hover:border-primary hover:text-link"
              onClick={() => add(label)}
            >
              {t('add', { label })}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
