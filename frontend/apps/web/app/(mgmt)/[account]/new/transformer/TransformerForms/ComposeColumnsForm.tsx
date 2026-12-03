'use client';
import { Pill } from '@/components/ds';
import {
  ComposeContextValue,
  readState,
  ReadState,
  useComposeContext,
} from '@/components/jobs/ColumnDecision/compose-context';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Label } from '@/components/ui/label';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/libs/utils';
import { create } from '@bufbuild/protobuf';
import {
  ComposeColumns,
  ComposeColumnsSchema,
  ComposeOnEmpty,
  ComposePart,
  ComposePartSchema,
} from '@husonym/sdk';
import { Cross2Icon, PlusIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { ReactElement, ReactNode, useEffect, useRef } from 'react';
import { TransformerConfigProps } from './util';

interface Props extends TransformerConfigProps<ComposeColumns> {}

// The rules for a row whose column is empty, in the order they are offered.
const ON_EMPTY: {
  value: ComposeOnEmpty;
  key: 'skip' | 'generateEmail' | 'null' | 'fail';
}[] = [
  { value: ComposeOnEmpty.SKIP_PART, key: 'skip' },
  { value: ComposeOnEmpty.GENERATE_EMAIL, key: 'generateEmail' },
  { value: ComposeOnEmpty.NULL, key: 'null' },
  { value: ComposeOnEmpty.FAIL, key: 'fail' },
];

function columnPart(column: string): ComposePart {
  return create(ComposePartSchema, { part: { case: 'column', value: column } });
}

function textPart(text: string): ComposePart {
  return create(ComposePartSchema, { part: { case: 'text', value: text } });
}

// The columns a template reads, each once, in its order.
export function composedColumns(value: ComposeColumns): string[] {
  const columns: string[] = [];
  for (const p of value.parts) {
    if (p.part.case === 'column' && !columns.includes(p.part.value)) {
      columns.push(p.part.value);
    }
  }
  return columns;
}

// The template written the way the run reads it: {first_name}.{last_name}@example.com.
export function templateText(value: ComposeColumns): string {
  return value.parts
    .map((p) =>
      p.part.case === 'column' ? `{${p.part.value}}` : (p.part.value ?? '')
    )
    .join('');
}

// Builds the value of the column from other columns of the row and fixed text. It needs the table
// the column sits in: outside the mapping of a job it only says so.
export default function ComposeColumnsForm(props: Props): ReactElement {
  const { value, setValue, isDisabled } = props;
  const t = useTranslations('connections.newTransformer.compose');
  const context = useComposeContext();

  // A unique column is composed with distinct values from the start: picking the transformer on
  // it turns the option on once, and leaves it to the person afterwards.
  const primed = useRef(false);
  useEffect(() => {
    if (primed.current || !context?.unique) {
      return;
    }
    primed.current = true;
    if (value.parts.length === 0 && !value.unique) {
      setValue(create(ComposeColumnsSchema, { ...value, unique: true }));
    }
  }, [context, value, setValue]);

  if (!context) {
    return (
      <p className="rounded-xl border border-line-soft bg-card p-3 text-sm text-muted-foreground">
        {t('mappingOnly')}
      </p>
    );
  }

  function update(patch: Partial<ComposeColumns>): void {
    setValue(create(ComposeColumnsSchema, { ...value, ...patch }));
  }

  function setParts(parts: ComposePart[]): void {
    update({ parts });
  }

  // A column goes before the fixed text that holds the @, with a dot before it when something
  // already precedes it: {a} then {b} gives {a}.{b}, not {a}{b}.
  function addColumn(column: string): void {
    const parts = [...value.parts];
    const at = parts.findIndex(
      (p) => p.part.case === 'text' && (p.part.value ?? '').includes('@')
    );
    const index = at < 0 ? parts.length : at;
    const added: ComposePart[] = [];
    if (index > 0 && parts[index - 1].part.case === 'column') {
      added.push(textPart('.'));
    }
    added.push(columnPart(column));
    parts.splice(index, 0, ...added);
    setParts(parts);
  }

  const reads = composedColumns(value);
  const offered = context.columns.filter((c) => c.column !== context.column);

  return (
    <div className="flex flex-col gap-4">
      <section className="flex flex-col gap-2">
        <div className="flex items-baseline justify-between gap-2">
          <Label>{t('template')}</Label>
          <span className="text-xs text-muted-foreground">
            {t('templateHint')}
          </span>
        </div>
        <div
          className="flex min-h-11 flex-wrap items-center gap-1.5 rounded-xl border border-line-soft bg-card p-2"
          aria-label={t('template')}
        >
          {value.parts.length === 0 && (
            <span className="px-1 text-sm text-muted-foreground">
              {t('emptyTemplate')}
            </span>
          )}
          {value.parts.map((p, i) =>
            p.part.case === 'column' ? (
              <ColumnChip
                key={i}
                column={p.part.value}
                state={readState(context, p.part.value)}
                disabled={isDisabled}
                removeLabel={t('remove', { part: p.part.value })}
                onRemove={() => setParts(value.parts.filter((_, j) => j !== i))}
              />
            ) : (
              <TextChip
                key={i}
                text={p.part.value ?? ''}
                disabled={isDisabled}
                label={t('fixedText')}
                removeLabel={t('remove', { part: p.part.value ?? '' })}
                onChange={(text) =>
                  setParts(
                    value.parts.map((q, j) => (j === i ? textPart(text) : q))
                  )
                }
                onRemove={() => setParts(value.parts.filter((_, j) => j !== i))}
              />
            )
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={isDisabled}
              >
                <PlusIcon /> {t('addColumn')}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent
              align="start"
              className="max-h-80 w-80 overflow-auto"
            >
              <DropdownMenuLabel className="text-xs text-muted-foreground">
                {t('columnsOf')}
              </DropdownMenuLabel>
              {offered.map((c) => (
                <DropdownMenuItem
                  key={c.column}
                  onSelect={() => addColumn(c.column)}
                  className="flex justify-between gap-3"
                >
                  <span className="truncate font-mono text-xs">{c.column}</span>
                  <Pill
                    tone={
                      c.config?.config.case === 'passthroughConfig'
                        ? 'warn'
                        : 'muted'
                    }
                    className="max-w-40 truncate"
                  >
                    {c.transformerName || t('noTransformer')}
                  </Pill>
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={isDisabled}
            onClick={() => setParts([...value.parts, textPart('')])}
          >
            <PlusIcon /> {t('addText')}
          </Button>
        </div>
        {value.parts.length > 0 && (
          <p className="font-mono text-xs text-muted-foreground break-all">
            {templateText(value)}
          </p>
        )}
      </section>

      {reads.length > 0 && (
        <section className="flex flex-col gap-2">
          <div className="flex items-baseline justify-between gap-2">
            <Label>{t('reads')}</Label>
            <span className="text-xs text-muted-foreground">
              {t('readsHint')}
            </span>
          </div>
          {reads.map((column) => (
            <ReadRow
              key={column}
              context={context}
              column={column}
              onDrop={() => setParts(dropColumn(value.parts, column))}
            />
          ))}
        </section>
      )}

      <section className="flex flex-col gap-2">
        <Label>{t('formatting')}</Label>
        <SwitchRow
          label={t('lowercase')}
          checked={value.lowercase}
          disabled={isDisabled}
          onChange={(lowercase) => update({ lowercase })}
        />
        <SwitchRow
          label={t('stripAccents')}
          description={t('stripAccentsHint')}
          checked={value.stripAccents}
          disabled={isDisabled}
          onChange={(stripAccents) => update({ stripAccents })}
        />
        <SwitchRow
          label={t('stripSpecial')}
          description={t('stripSpecialHint')}
          checked={value.stripSpecialCharacters}
          disabled={isDisabled}
          onChange={(stripSpecialCharacters) =>
            update({ stripSpecialCharacters })
          }
        />
      </section>

      <section className="flex flex-col gap-2">
        <Label>{t('uniqueness')}</Label>
        <SwitchRow
          label={t('unique')}
          description={
            context.unique ? t('uniqueHintUniqueColumn') : t('uniqueHint')
          }
          checked={value.unique}
          disabled={isDisabled}
          onChange={(unique) => update({ unique })}
        />
      </section>

      <section className="flex flex-col gap-2">
        <Label>{t('onEmpty')}</Label>
        <RadioGroup
          value={String(
            value.onEmpty === ComposeOnEmpty.UNSPECIFIED
              ? ComposeOnEmpty.SKIP_PART
              : value.onEmpty
          )}
          onValueChange={(v) => update({ onEmpty: Number(v) })}
          disabled={isDisabled}
          className="gap-1"
        >
          {ON_EMPTY.map((o) => (
            <label
              key={o.key}
              className="flex cursor-pointer items-start gap-2 rounded-lg px-1 py-1 text-sm"
            >
              <RadioGroupItem value={String(o.value)} className="mt-0.5" />
              <span className="flex flex-col">
                <span>{t(`onEmptyOptions.${o.key}.label`)}</span>
                <span className="text-xs text-muted-foreground">
                  {t(`onEmptyOptions.${o.key}.hint`)}
                </span>
              </span>
            </label>
          ))}
        </RadioGroup>
      </section>
    </div>
  );
}

// Removes a column from a template, with the separator next to it.
function dropColumn(parts: ComposePart[], column: string): ComposePart[] {
  const out: ComposePart[] = [];
  for (let i = 0; i < parts.length; i++) {
    const p = parts[i];
    if (p.part.case === 'column' && p.part.value === column) {
      const prev = out[out.length - 1];
      if (
        prev?.part.case === 'text' &&
        !(prev.part.value ?? '').includes('@')
      ) {
        out.pop();
      }
      continue;
    }
    out.push(p);
  }
  return out;
}

function ColumnChip(props: {
  column: string;
  state: ReadState;
  disabled?: boolean;
  removeLabel: string;
  onRemove(): void;
}): ReactElement {
  const { column, state, disabled, removeLabel, onRemove } = props;
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 rounded-md py-0.5 pl-2 pr-0.5 font-mono text-xs font-medium',
        state === 'ok' && 'bg-brand-soft text-link',
        state === 'passthrough' && 'bg-warn-soft text-warn-fg',
        state === 'missing' &&
          'bg-danger-soft text-danger-fg underline decoration-wavy underline-offset-2'
      )}
    >
      {column}
      <button
        type="button"
        aria-label={removeLabel}
        disabled={disabled}
        onClick={onRemove}
        className="rounded p-0.5 opacity-70 hover:opacity-100"
      >
        <Cross2Icon className="h-3 w-3" />
      </button>
    </span>
  );
}

function TextChip(props: {
  text: string;
  label: string;
  disabled?: boolean;
  removeLabel: string;
  onChange(text: string): void;
  onRemove(): void;
}): ReactElement {
  const { text, label, disabled, removeLabel, onChange, onRemove } = props;
  return (
    <span className="inline-flex items-center rounded-md border border-dashed border-line-soft pl-1">
      <input
        aria-label={label}
        value={text}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        style={{ width: `${Math.max(2, text.length + 1)}ch` }}
        className="bg-transparent py-0.5 font-mono text-xs outline-hidden"
      />
      <button
        type="button"
        aria-label={removeLabel}
        disabled={disabled}
        onClick={onRemove}
        className="rounded p-0.5 opacity-70 hover:opacity-100"
      >
        <Cross2Icon className="h-3 w-3" />
      </button>
    </span>
  );
}

function ReadRow(props: {
  context: ComposeContextValue;
  column: string;
  onDrop(): void;
}): ReactElement {
  const { context, column, onDrop } = props;
  const t = useTranslations('connections.newTransformer.compose');
  const state = readState(context, column);
  const found = context.columns.find((c) => c.column === column);

  const frame: Record<ReadState, string> = {
    ok: 'border-line-soft',
    passthrough: 'border-warn-line bg-warn-soft',
    missing: 'border-danger-line bg-danger-soft',
  };
  const mark: Record<ReadState, ReactNode> = {
    ok: <span className="font-bold text-ok">✓</span>,
    passthrough: <span className="font-bold text-warn-fg">!</span>,
    missing: <span className="font-bold text-danger-fg">✕</span>,
  };

  return (
    <div
      className={cn(
        'grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-2.5 gap-y-0.5 rounded-lg border px-3 py-2 text-sm',
        frame[state]
      )}
    >
      {mark[state]}
      <span>
        <span className="font-mono">{column}</span>
        {found && (
          <span className="text-muted-foreground">
            {' · '}
            {found.transformerName || t('noTransformer')}
          </span>
        )}
      </span>
      <span className="col-start-2 text-xs text-muted-foreground">
        {state === 'ok' && t('readOk')}
        {state === 'passthrough' && (
          <span className="text-foreground">
            {t('readPassthrough', { column })}
          </span>
        )}
        {state === 'missing' && (
          <span className="text-foreground">
            {column === context.column
              ? t('readSelf')
              : t('readMissing', { column })}{' '}
            <button
              type="button"
              onClick={onDrop}
              className="text-link underline underline-offset-2"
            >
              {t('dropFromTemplate')}
            </button>
          </span>
        )}
      </span>
    </div>
  );
}

function SwitchRow(props: {
  label: string;
  description?: string;
  checked: boolean;
  disabled?: boolean;
  onChange(checked: boolean): void;
}): ReactElement {
  const { label, description, checked, disabled, onChange } = props;
  return (
    <label className="flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-line-soft bg-card p-3">
      <span className="flex flex-col gap-0.5">
        <span className="text-sm font-medium">{label}</span>
        {description && (
          <span className="text-xs text-muted-foreground">{description}</span>
        )}
      </span>
      <Switch
        checked={checked}
        onCheckedChange={onChange}
        disabled={disabled}
      />
    </label>
  );
}
