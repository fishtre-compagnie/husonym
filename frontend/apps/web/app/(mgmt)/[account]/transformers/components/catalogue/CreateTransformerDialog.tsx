'use client';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { useAccount } from '@/components/providers/account-provider';
import { useAccountAiProvider } from '@/libs/hooks/useAccountAiProvider';
import { cn } from '@/libs/utils';
import { getErrorMessage } from '@/util/util';
import { create } from '@bufbuild/protobuf';
import {
  createConnectQueryKey,
  useMutation,
  useQuery,
} from '@connectrpc/connect-query';
import {
  GenerateJavascriptTransformerResponse,
  TransformerConfigSchema,
  TransformerSource,
  TransformersService,
} from '@husonym/sdk';
import { MagicWandIcon, MixerHorizontalIcon } from '@radix-ui/react-icons';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  ComponentPropsWithRef,
  FormEvent,
  ReactElement,
  ReactNode,
  useState,
} from 'react';
import { toast } from 'sonner';
import {
  useGuaranteeLabel,
  useLanguageLabel,
  usePiiCategoryLabel,
} from './labels';

interface Props {
  open: boolean;
  onOpenChange(open: boolean): void;
  accountName: string;
}

type Step = 'choose' | 'describe' | 'preview';

// The examples offered under each field, by key of their translation.
const HAVE_EXAMPLES = [
  'firstName',
  'lastName',
  'city',
  'email',
  'nir',
  'customerCode',
] as const;
const WANT_EXAMPLES = [
  'italianFirstName',
  'spanishCity',
  'maskedEnd',
  'validCheckDigit',
  'sameFormat',
] as const;

// What a transformer name may be, as CreateUserDefinedTransformer takes it.
const NAME_PATTERN = /^[a-z0-9-]{3,100}$/;

// The name the AI proposed, made free among the account's transformers by a numbered
// suffix, so that the first try of "Confirmer" does not fail on a name already taken.
function freeName(proposed: string, taken: ReadonlySet<string>): string {
  if (!taken.has(proposed)) {
    return proposed;
  }
  for (let i = 2; ; i++) {
    const suffix = `-${i}`;
    const candidate = `${proposed.slice(0, 100 - suffix.length)}${suffix}`;
    if (!taken.has(candidate)) {
      return candidate;
    }
  }
}

/**
 * Creating a transformer: describe it to the AI, or start from an existing transformer.
 * The AI needs the account's provider; without one its choice stays visible, unavailable,
 * says why, and leads who may set one up to the settings.
 *
 * Described, the transformer is written and tried on invented values by the API, then shown
 * before anything is created: the user confirms it, or goes back to the description.
 */
export default function CreateTransformerDialog(props: Props): ReactElement {
  const { open, onOpenChange, accountName } = props;
  const t = useTranslations('connections.transformers.create');
  const router = useRouter();
  const ai = useAccountAiProvider();
  const aiAvailable = ai.isConfigured;

  const [step, setStep] = useState<Step>('choose');
  const [have, setHave] = useState('');
  const [want, setWant] = useState('');
  const [result, setResult] = useState<GenerateJavascriptTransformerResponse>();
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const { account } = useAccount();
  const { data: userDefined } = useQuery(
    TransformersService.method.getUserDefinedTransformers,
    { accountId: account?.id ?? '' },
    { enabled: open && !!account?.id }
  );
  const takenNames = new Set(
    (userDefined?.transformers ?? []).map((u) => u.name)
  );

  function close(next: boolean): void {
    onOpenChange(next);
    if (!next) {
      // A dialog opened again starts over.
      setStep('choose');
      setHave('');
      setWant('');
      setResult(undefined);
    }
  }

  const aiChoice = (
    <Choice
      icon={<MagicWandIcon className="h-5 w-5" />}
      title={t('aiTitle')}
      description={t('aiDescription')}
      disabled={!aiAvailable}
      onSelect={() => setStep('describe')}
    />
  );

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <Stepper current={step} />
          <DialogTitle className="font-display text-xl">
            {step === 'choose'
              ? t('title')
              : step === 'describe'
                ? t('describe.title')
                : t('preview.title')}
          </DialogTitle>
          <DialogDescription className="sr-only">
            {t(`steps.${step}`)}
          </DialogDescription>
        </DialogHeader>

        {step === 'choose' && (
          <>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-2">
                {aiAvailable ? (
                  aiChoice
                ) : (
                  <TooltipProvider delayDuration={100}>
                    <Tooltip>
                      <TooltipTrigger asChild>{aiChoice}</TooltipTrigger>
                      <TooltipContent>{t('aiNotConfigured')}</TooltipContent>
                    </Tooltip>
                  </TooltipProvider>
                )}
                {!aiAvailable && !ai.isLoading && (
                  <p className="m-0 px-1 text-[13px] text-muted-foreground">
                    {ai.canConfigure ? (
                      <Link
                        href={`/${accountName}/settings/ai`}
                        onClick={() => close(false)}
                      >
                        {t('aiConfigure')}
                      </Link>
                    ) : (
                      t('aiAskAdmin')
                    )}
                  </p>
                )}
              </div>
              <Choice
                icon={<MixerHorizontalIcon className="h-5 w-5" />}
                title={t('manualTitle')}
                description={t('manualDescription')}
                onSelect={() => {
                  close(false);
                  router.push(`/${accountName}/new/transformer`);
                }}
              />
            </div>
            <div className="flex justify-end">
              <Button variant="outline" onClick={() => close(false)}>
                {t('cancel')}
              </Button>
            </div>
          </>
        )}

        {step === 'describe' && (
          <DescribeStep
            have={have}
            want={want}
            onHaveChange={setHave}
            onWantChange={setWant}
            onBack={() => setStep('choose')}
            onCancel={() => close(false)}
            onBuilt={(built) => {
              setResult(built);
              setName(freeName(built.name, takenNames));
              setDescription(built.description);
              setStep('preview');
            }}
          />
        )}

        {step === 'preview' && result && (
          <PreviewStep
            have={have}
            want={want}
            result={result}
            name={name}
            nameTaken={takenNames.has(name)}
            description={description}
            onNameChange={setName}
            onDescriptionChange={setDescription}
            onEdit={() => setStep('describe')}
            onCancel={() => close(false)}
            onCreated={() => close(false)}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function Stepper({ current }: { current: Step }): ReactElement {
  const t = useTranslations('connections.transformers.create.steps');
  const steps: Step[] = ['choose', 'describe', 'preview'];
  const index = steps.indexOf(current);
  return (
    <ol className="m-0 flex list-none flex-wrap gap-3 p-0 text-xs uppercase tracking-[0.08em] text-muted-foreground">
      {steps.map((step, i) => (
        <li
          key={step}
          aria-current={i === index ? 'step' : undefined}
          className={cn(
            'flex items-center gap-1.5',
            i === index && 'font-semibold text-hi'
          )}
        >
          <span
            className={cn(
              'grid size-5 place-items-center rounded-full border border-line-soft text-[11px]',
              i <= index && 'border-primary bg-brand-soft text-link'
            )}
          >
            {i < index ? '✓' : i + 1}
          </span>
          {t(step)}
        </li>
      ))}
    </ol>
  );
}

interface DescribeProps {
  have: string;
  want: string;
  onHaveChange(value: string): void;
  onWantChange(value: string): void;
  onBack(): void;
  onCancel(): void;
  onBuilt(result: GenerateJavascriptTransformerResponse): void;
}

function DescribeStep(props: DescribeProps): ReactElement {
  const { have, want, onHaveChange, onWantChange, onBack, onCancel, onBuilt } =
    props;
  const t = useTranslations('connections.transformers.create.describe');
  const { account } = useAccount();
  const [error, setError] = useState<string>();
  const { mutateAsync, isPending } = useMutation(
    TransformersService.method.generateJavascriptTransformer
  );

  // Exactly what the request carries to the API, which builds the prompt from it alone.
  const sent = { have: have.trim(), want: want.trim() };

  async function onSubmit(e: FormEvent): Promise<void> {
    e.preventDefault();
    if (!sent.have) {
      setError(t('haveRequired'));
      return;
    }
    if (!sent.want) {
      setError(t('wantRequired'));
      return;
    }
    setError(undefined);
    try {
      const built = await mutateAsync({
        accountId: account?.id ?? '',
        have: sent.have,
        want: sent.want,
      });
      onBuilt(built);
    } catch (err) {
      setError(getErrorMessage(err));
    }
  }

  return (
    <form
      className="flex min-w-0 flex-col gap-4"
      onSubmit={onSubmit}
      noValidate
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor="ai-have" className="text-sm font-semibold">
          {t('have')}
        </Label>
        <Input
          id="ai-have"
          value={have}
          onChange={(e) => onHaveChange(e.target.value)}
          placeholder={t('havePlaceholder')}
          maxLength={300}
          autoComplete="off"
          autoFocus={!have}
        />
        <Examples
          examples={HAVE_EXAMPLES.map((key) => t(`haveExamples.${key}`))}
          onPick={onHaveChange}
        />
      </div>
      <div aria-hidden="true" className="text-center text-muted-foreground">
        ↓
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="ai-want" className="text-sm font-semibold">
          {t('want')}
        </Label>
        <Input
          id="ai-want"
          value={want}
          onChange={(e) => onWantChange(e.target.value)}
          placeholder={t('wantPlaceholder')}
          maxLength={500}
          autoComplete="off"
          autoFocus={!!have}
        />
        <Examples
          examples={WANT_EXAMPLES.map((key) => t(`wantExamples.${key}`))}
          onPick={onWantChange}
        />
      </div>
      <details className="min-w-0 rounded-xl border border-line-soft px-3 py-2 text-sm">
        <summary className="cursor-pointer">
          <b>{t('sentTitle')}</b> {t('sentSummary')}
        </summary>
        <pre className="mt-2 whitespace-pre-wrap break-words font-mono text-xs">
          {JSON.stringify(sent, null, 2)}
        </pre>
      </details>
      {error && (
        <p role="alert" className="m-0 text-sm text-danger-fg">
          {error}
        </p>
      )}
      {isPending && (
        <div
          role="status"
          className="flex items-center gap-3 rounded-xl bg-brand-soft px-3 py-2 text-sm"
        >
          <span
            aria-hidden="true"
            className="size-4 animate-spin rounded-full border-2 border-primary border-t-transparent"
          />
          <span>
            <b>{t('building')}</b>{' '}
            <span className="text-muted-foreground">{t('buildingDetail')}</span>
          </span>
        </div>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <Button
          type="button"
          variant="outline"
          className="mr-auto"
          onClick={onBack}
        >
          {t('back')}
        </Button>
        <Button type="button" variant="outline" onClick={onCancel}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={isPending}>
          {t('build')}
        </Button>
      </div>
    </form>
  );
}

function Examples(props: {
  examples: string[];
  onPick(value: string): void;
}): ReactElement {
  const { examples, onPick } = props;
  return (
    <div className="flex flex-wrap gap-1.5">
      {examples.map((example) => (
        <button
          key={example}
          type="button"
          className="rounded-full border border-line-soft px-2.5 py-0.5 text-xs text-muted-foreground hover:border-primary hover:text-foreground"
          onClick={() => onPick(example)}
        >
          {example}
        </button>
      ))}
    </div>
  );
}

interface PreviewProps {
  have: string;
  want: string;
  result: GenerateJavascriptTransformerResponse;
  name: string;
  // Another transformer of the account already has this name.
  nameTaken: boolean;
  description: string;
  onNameChange(value: string): void;
  onDescriptionChange(value: string): void;
  onEdit(): void;
  onCancel(): void;
  onCreated(): void;
}

function PreviewStep(props: PreviewProps): ReactElement {
  const {
    have,
    want,
    result,
    name,
    nameTaken,
    description,
    onNameChange,
    onDescriptionChange,
    onEdit,
    onCancel,
    onCreated,
  } = props;
  const t = useTranslations('connections.transformers.create.preview');
  const categoryLabel = usePiiCategoryLabel();
  const guaranteeLabel = useGuaranteeLabel();
  const languageLabel = useLanguageLabel();
  const { account } = useAccount();
  const queryClient = useQueryClient();
  const { mutateAsync, isPending } = useMutation(
    TransformersService.method.createUserDefinedTransformer
  );

  const verification = result.verification;
  const ok = verification?.ok ?? false;
  const nameValid = NAME_PATTERN.test(name);
  const failing = (verification?.checks ?? []).filter((c) => !c.passed);
  const categories = result.suggestFor?.categories ?? [];
  const guarantees = result.suggestFor?.guarantees ?? [];

  async function onConfirm(): Promise<void> {
    try {
      await mutateAsync({
        accountId: account?.id ?? '',
        name,
        description,
        source: TransformerSource.TRANSFORM_JAVASCRIPT,
        transformerConfig: create(TransformerConfigSchema, {
          config: {
            case: 'transformJavascriptConfig',
            value: { code: result.code },
          },
        }),
        labels: result.labels,
        suggestFor: result.suggestFor,
      });
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: createConnectQueryKey({
            schema: TransformersService.method.getUserDefinedTransformers,
            cardinality: undefined,
          }),
        }),
        queryClient.invalidateQueries({
          queryKey: createConnectQueryKey({
            schema: TransformersService.method.getTransformerUsage,
            cardinality: undefined,
          }),
        }),
      ]);
      toast.success(
        categories.length > 0
          ? t('createdSuggested', {
              name,
              categories: categories.map(categoryLabel).join(', '),
            })
          : t('created', { name })
      );
      onCreated();
    } catch (err) {
      toast.error(t('createError'), { description: getErrorMessage(err) });
    }
  }

  return (
    // min-w-0: a grid item of the dialog, it would otherwise take the width of its widest
    // line (a line of code), and every field of the step with it.
    <div className="flex min-w-0 flex-col gap-4">
      <p className="m-0 text-sm">
        <span className="text-muted-foreground">{t('asked')}</span> {have}{' '}
        <span className="text-muted-foreground">→</span> {want}
      </p>
      <div className="flex flex-col gap-2">
        <Label htmlFor="pv-name">{t('name')}</Label>
        <Input
          id="pv-name"
          value={name}
          onChange={(e) => onNameChange(e.target.value)}
          autoComplete="off"
          aria-invalid={!nameValid || nameTaken || undefined}
          className="font-mono"
        />
        {!nameValid && (
          <p className="m-0 text-xs text-danger-fg">{t('nameInvalid')}</p>
        )}
        {nameValid && nameTaken && (
          <p className="m-0 text-xs text-danger-fg">{t('nameTaken')}</p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="pv-description">{t('description')}</Label>
        <Input
          id="pv-description"
          value={description}
          onChange={(e) => onDescriptionChange(e.target.value)}
          autoComplete="off"
        />
      </div>

      <div className="flex flex-col gap-2">
        <span className="text-xs uppercase tracking-[0.08em] text-muted-foreground">
          {t('samplesTitle')}
        </span>
        <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] gap-x-3 gap-y-1 font-mono text-[13px]">
          {(verification?.samples ?? []).map((sample, i) => (
            <SampleRow
              key={i}
              input={sample.input ?? 'null'}
              output={sample.error ? undefined : (sample.output ?? 'null')}
              error={sample.error}
            />
          ))}
        </div>
      </div>

      <dl className="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm">
        <dt className="text-muted-foreground">{t('suggestedFor')}</dt>
        <dd className="m-0 flex flex-wrap gap-1.5">
          {categories.length > 0 ? (
            <>
              {categories.map((c) => (
                <Tag key={c}>{categoryLabel(c)}</Tag>
              ))}
              {result.suggestFor?.locale && (
                <Tag>{languageLabel(result.suggestFor.locale)}</Tag>
              )}
            </>
          ) : (
            <span className="text-muted-foreground">{t('neverSuggested')}</span>
          )}
        </dd>
        <dt className="text-muted-foreground">{t('guarantees')}</dt>
        <dd className="m-0 flex flex-wrap gap-1.5">
          {guarantees.length > 0 ? (
            guarantees.map((g) => <Tag key={g}>{guaranteeLabel(g)}</Tag>)
          ) : (
            <span className="text-muted-foreground">—</span>
          )}
        </dd>
        <dt className="text-muted-foreground">{t('labels')}</dt>
        <dd className="m-0 flex flex-wrap gap-1.5">
          {result.labels.length > 0 ? (
            result.labels.map((l) => <Tag key={l}>{l}</Tag>)
          ) : (
            <span className="text-muted-foreground">—</span>
          )}
        </dd>
      </dl>

      <div
        role="status"
        className={cn(
          'rounded-xl border px-3 py-2 text-sm',
          ok
            ? 'border-line-soft bg-brand-soft'
            : 'border-danger-fg text-danger-fg'
        )}
      >
        <b>{ok ? t('verified') : t('notVerified')}</b>
        {failing.map((check) => (
          <div key={check.check} className="mt-1">
            {t(`checks.${checkKey(check.check)}`)}
            {check.detail && (
              <span className="block font-mono text-xs">{check.detail}</span>
            )}
          </div>
        ))}
      </div>

      <details className="min-w-0 rounded-xl border border-line-soft px-3 py-2 text-sm">
        <summary className="cursor-pointer">{t('showCode')}</summary>
        <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words font-mono text-xs">
          {result.code}
        </pre>
      </details>

      <div className="flex flex-wrap justify-end gap-2">
        <Button
          type="button"
          variant="outline"
          className="mr-auto"
          onClick={onEdit}
        >
          {t('edit')}
        </Button>
        <Button type="button" variant="outline" onClick={onCancel}>
          {t('cancel')}
        </Button>
        <Button
          type="button"
          disabled={!ok || !nameValid || nameTaken || isPending}
          onClick={onConfirm}
        >
          {t('confirm')}
        </Button>
      </div>
    </div>
  );
}

// The checks the API reports, by the key of their translation; an unknown one reads as
// the code not doing what it declares.
const CHECK_KEYS = {
  no_randomness: 'noRandomness',
  runs: 'runs',
  changes_value: 'changesValue',
  keeps_null: 'keepsNull',
  deterministic: 'deterministic',
  keeps_format: 'keepsFormat',
  keeps_length: 'keepsLength',
  unique: 'unique',
  max_length: 'maxLength',
  spread: 'spread',
} as const;

function checkKey(
  check: string
): (typeof CHECK_KEYS)[keyof typeof CHECK_KEYS] | 'other' {
  return check in CHECK_KEYS
    ? CHECK_KEYS[check as keyof typeof CHECK_KEYS]
    : 'other';
}

function SampleRow(props: {
  input: string;
  output?: string;
  error?: string;
}): ReactElement {
  const { input, output, error } = props;
  return (
    <>
      <span className="truncate text-muted-foreground">{input}</span>
      <span aria-hidden="true" className="text-muted-foreground">
        →
      </span>
      {error ? (
        <span className="truncate text-danger-fg">{error}</span>
      ) : (
        <span className="truncate">{output}</span>
      )}
    </>
  );
}

function Tag({ children }: { children: ReactNode }): ReactElement {
  return (
    <span className="rounded-full bg-muted px-2 py-0.5 text-xs">
      {children}
    </span>
  );
}

interface ChoiceProps {
  icon: ReactNode;
  title: string;
  description: string;
  disabled?: boolean;
  onSelect(): void;
}

/**
 * A choice of the dialog. Unavailable, it stays focusable (aria-disabled, not disabled),
 * so its tooltip still says why.
 */
function Choice(
  props: ChoiceProps & Omit<ComponentPropsWithRef<'button'>, 'onSelect'>
): ReactElement {
  const { icon, title, description, disabled, onSelect, className, ...rest } =
    props;
  return (
    <button
      type="button"
      {...rest}
      aria-disabled={disabled || undefined}
      onClick={(e) => {
        rest.onClick?.(e);
        if (!disabled) {
          onSelect();
        }
      }}
      className={cn(
        'flex flex-col items-start gap-2 rounded-2xl border border-line-soft bg-card p-4 text-left transition-colors',
        disabled
          ? 'cursor-not-allowed opacity-60'
          : 'cursor-pointer hover:border-primary hover:bg-brand-soft',
        className
      )}
    >
      <span className="grid size-9 place-items-center rounded-xl bg-brand-soft text-link">
        {icon}
      </span>
      <b className="text-sm font-semibold text-hi">{title}</b>
      <span className="text-[13px] text-muted-foreground">{description}</span>
    </button>
  );
}
