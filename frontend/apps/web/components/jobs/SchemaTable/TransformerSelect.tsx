import TruncatedText from '@/components/TruncatedText';
import { Pill } from '@/components/ds';
import { Button } from '@/components/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover';
import { cn } from '@/libs/utils';
import {
  JobMappingTransformerForm,
  convertJobMappingTransformerToForm,
} from '@/yup-validations/jobs';
import { create } from '@bufbuild/protobuf';
import {
  JobMappingTransformerSchema,
  SystemTransformer,
  TransformerConfigSchema,
  UserDefinedTransformer,
  UserDefinedTransformerConfigSchema,
} from '@husonym/sdk';
import { CaretSortIcon, CheckIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { ReactElement, useEffect, useState } from 'react';
import { TransformerResult } from './transformer-handler';

type Side = 'top' | 'right' | 'bottom' | 'left';

interface Props {
  getTransformers(): {
    system: SystemTransformer[];
    userDefined: UserDefinedTransformer[];
  };
  value: JobMappingTransformerForm;
  buttonText: string;
  buttonClassName?: string;
  // Par défaut dimensionné pour une cellule de tableau.
  buttonTextClassName?: string;
  onSelect(value: JobMappingTransformerForm): void;
  side?: Side;
  disabled: boolean;
  notFoundText?: string;
  // Keys (see transformerKey) of the transformers suggested for the column, best first. They
  // come first, in a group of their own, as long as they are among the ones offered.
  suggested?: string[];
  // Where creating a transformer opens, in a new tab. No such entry without it.
  createHref?: string;
}

// A transformer the list offers.
export type OfferedTransformer =
  | { kind: 'system'; transformer: SystemTransformer }
  | { kind: 'userDefined'; transformer: UserDefinedTransformer };

// The key a suggestion and an offered transformer share: the source of a system transformer,
// the id of a user-defined one.
export function transformerKey(offered: OfferedTransformer): string {
  return offered.kind === 'system'
    ? `system:${offered.transformer.source}`
    : `userDefined:${offered.transformer.id}`;
}

// The mapping value of a transformer picked from the list: a system transformer with its
// default config, a user-defined one by its id.
export function offeredToForm(
  offered: OfferedTransformer
): JobMappingTransformerForm {
  const config =
    offered.kind === 'system'
      ? offered.transformer.config
      : create(TransformerConfigSchema, {
          config: {
            case: 'userDefinedTransformerConfig',
            value: create(UserDefinedTransformerConfigSchema, {
              id: offered.transformer.id,
            }),
          },
        });
  return convertJobMappingTransformerToForm(
    create(JobMappingTransformerSchema, { config })
  );
}

// Whether the mapping value is that transformer, the way the list ticks it.
export function isOfferedSelected(
  value: JobMappingTransformerForm | undefined,
  offered: OfferedTransformer
): boolean {
  if (offered.kind === 'system') {
    return value?.config.case === offered.transformer.config?.config.case;
  }
  return (
    value?.config?.case === 'userDefinedTransformerConfig' &&
    value.config.value.id === offered.transformer.id
  );
}

export default function TransformerSelect(props: Props): ReactElement {
  const {
    getTransformers,
    value,
    onSelect,
    buttonText,
    side,
    disabled,
    buttonClassName,
    buttonTextClassName = 'lg:w-[200px]',
    notFoundText,
    suggested,
    createHref,
  } = props;
  const t = useTranslations('mapping.schemaTable.transformerSelect');
  const [open, setOpen] = useState(false);

  const [{ system, userDefined }, setTransformerResult] =
    useState<TransformerResult>({ system: [], userDefined: [] });

  useEffect(() => {
    if (open) {
      setTransformerResult(getTransformers());
    }
  }, [open]);

  // The suggested ones first, in their order; the others stay in their groups.
  const offered: OfferedTransformer[] = [
    ...userDefined.map((u): OfferedTransformer => ({
      kind: 'userDefined',
      transformer: u,
    })),
    ...system.map((s): OfferedTransformer => ({
      kind: 'system',
      transformer: s,
    })),
  ];
  const byKey = new Map(offered.map((o) => [transformerKey(o), o]));
  const suggestedOffered = (suggested ?? [])
    .map((key) => byKey.get(key))
    .filter((o): o is OfferedTransformer => o !== undefined);
  const suggestedKeys = new Set(suggestedOffered.map(transformerKey));
  const userDefinedRest = offered.filter(
    (o) => o.kind === 'userDefined' && !suggestedKeys.has(transformerKey(o))
  );
  const systemRest = offered.filter(
    (o) => o.kind === 'system' && !suggestedKeys.has(transformerKey(o))
  );

  function item(o: OfferedTransformer, recommended = false): ReactElement {
    return (
      <CommandItem
        key={transformerKey(o)}
        onSelect={() => {
          onSelect(offeredToForm(o));
          setOpen(false);
        }}
        value={o.transformer.name}
      >
        <div className="flex flex-row items-center w-full gap-2">
          <CheckIcon
            className={cn(
              'h-4 w-4 shrink-0',
              isOfferedSelected(value, o) ? 'opacity-100' : 'opacity-0'
            )}
          />
          <div className="items-center min-w-0">
            {o.kind === 'userDefined' ? (
              <TruncatedText text={o.transformer.name} maxWidth={200} />
            ) : (
              o.transformer.name
            )}
          </div>
          {recommended && (
            <Pill tone="brand" className="ml-auto">
              {t('recommended')}
            </Pill>
          )}
        </div>
      </CommandItem>
    );
  }

  return (
    // `modal` : sinon le verrou de défilement du panneau (react-remove-scroll)
    // avale la molette sur cette liste, portée hors de son sous-arbre.
    <Popover open={open} onOpenChange={setOpen} modal>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          role="combobox"
          aria-expanded={open}
          disabled={disabled}
          className={cn('justify-between', buttonClassName)}
        >
          <div
            className={cn(
              'whitespace-nowrap truncate text-left',
              buttonTextClassName
            )}
          >
            {buttonText}
          </div>
          <CaretSortIcon className="ml-2 h-4 w-4 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        className="w-[350px] p-0"
        avoidCollisions={true} // this prevents the popover from overflowing out of the viewport (meaning there is content the user isn't able to access)
        side={side}
      >
        <Command>
          <CommandInput placeholder={t('search')} />
          <div>
            <CommandList className="max-h-[600px]">
              <CommandEmpty>{notFoundText ?? t('notFound')}</CommandEmpty>
              {suggestedOffered.length > 0 && (
                <CommandGroup heading={t('suggested')}>
                  {suggestedOffered.map((o, i) => item(o, i === 0))}
                </CommandGroup>
              )}
              {userDefinedRest.length > 0 && (
                <CommandGroup heading={t('custom')}>
                  {userDefinedRest.map((o) => item(o))}
                </CommandGroup>
              )}
              {systemRest.length > 0 && (
                <CommandGroup heading={t('system')}>
                  {systemRest.map((o) => item(o))}
                </CommandGroup>
              )}
            </CommandList>
          </div>
          {createHref && (
            <a
              href={createHref}
              target="_blank"
              rel="noopener noreferrer"
              onClick={() => setOpen(false)}
              className="block border-t border-line-soft px-3 py-2 text-sm text-link hover:bg-surface-2"
            >
              {t('create')}
            </a>
          )}
        </Command>
      </PopoverContent>
    </Popover>
  );
}
