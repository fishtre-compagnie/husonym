import TransformerForm from '@/app/(mgmt)/[account]/new/transformer/TransformerForms/TransformerForm';
import ColumnPreview from '@/components/jobs/JobMappingTable/ColumnPreview';
import { TransformerResult } from '@/components/jobs/SchemaTable/transformer-handler';
import TransformerSelect, {
  offeredToForm,
  transformerKey,
} from '@/components/jobs/SchemaTable/TransformerSelect';
import { useAccount } from '@/components/providers/account-provider';
import { Transformer } from '@/shared/transformers';
import { Form } from '@/components/ui/form';
import { Label } from '@/components/ui/label';
import { useDebouncedValue } from '@/libs/hooks/useDebouncedValue';
import { getTransformerSelectButtonText } from '@/util/util';
import { yupResolver } from '@/util/yup-form-resolver';
import {
  EditJobMappingTransformerConfigFormContext,
  EditJobMappingTransformerConfigFormValues,
} from '@/yup-validations/transformer-validations';
import {
  convertJobMappingTransformerFormToJobMappingTransformer,
  convertJobMappingTransformerToForm,
  convertTransformerConfigToForm,
  JobMappingTransformerForm,
} from '@/yup-validations/jobs';
import { create, toJsonString } from '@bufbuild/protobuf';
import { useMutation } from '@connectrpc/connect-query';
import {
  JobMappingTransformerSchema,
  TransformerConfig,
  TransformerConfigSchema,
  TransformersService,
} from '@husonym/sdk';
import { useTranslations } from 'next-intl';
import { ReactElement, ReactNode, useEffect, useState } from 'react';
import { useForm } from 'react-hook-form';
import { RowColumn, useComposeContext } from './compose-context';
import TransformerSuggestions, {
  SuggestionsTarget,
  useColumnSuggestions,
} from './TransformerSuggestions';

interface PreviewTarget {
  connectionId: string;
  schema: string;
  table: string;
  column: string;
  // The column must hold distinct values by itself: a transformer the preview shows merging
  // two of them is refused.
  isUniqueAlone?: boolean;
}

interface Props {
  value: JobMappingTransformerForm;
  onChange(value: JobMappingTransformerForm): void;
  // Filtrés par type, et sur la page Source par contraintes de colonne.
  getTransformers(): TransformerResult;
  selected: Transformer;
  disabled?: boolean;
  // Absent pour un job generate : il n'y a aucune donnée à lire.
  preview?: PreviewTarget;
  onValidChange?(valid: boolean): void;
  placeholder?: string;
  origin?: ReactNode;
  // The column to suggest transformers for. Absent, no suggestion is asked for.
  suggestionsFor?: SuggestionsTarget;
  // Where creating a transformer opens, in a new tab.
  createTransformerHref?: string;
}

export function toConfig(
  transformer: JobMappingTransformerForm
): TransformerConfig | undefined {
  if (!transformer.config.case) {
    return undefined;
  }
  return convertJobMappingTransformerFormToJobMappingTransformer(transformer)
    .config;
}

// Deux configs identiques partagent la clé, même si les objets diffèrent.
export function configKey(transformer: JobMappingTransformerForm): string {
  const config = toConfig(transformer);
  return config ? toJsonString(TransformerConfigSchema, config) : '';
}

// Le transformer, ses options et ce qu'ils font des valeurs de la colonne.
export default function ColumnDecisionFields(props: Props): ReactElement {
  const {
    value,
    onChange,
    getTransformers,
    selected,
    disabled = false,
    preview,
    onValidChange,
    placeholder,
    origin,
    suggestionsFor,
    createTransformerHref,
  } = props;

  const t = useTranslations('mapping.columnDecision.fields');
  const { account } = useAccount();
  const { mutateAsync: isJavascriptCodeValid } = useMutation(
    TransformersService.method.validateUserJavascriptCode
  );

  const config = toConfig(value);
  const compose = useComposeContext();
  // Le parent porte la valeur ; ce formulaire ne sert qu'à valider les options.
  const form = useForm<
    EditJobMappingTransformerConfigFormValues,
    EditJobMappingTransformerConfigFormContext
  >({
    mode: 'onChange',
    resolver: yupResolver(EditJobMappingTransformerConfigFormValues),
    defaultValues: {
      config: convertTransformerConfigToForm(
        config ?? create(TransformerConfigSchema)
      ),
    },
    context: {
      accountId: account?.id ?? '',
      isUserJavascriptCodeValid: isJavascriptCodeValid,
      composeColumns: compose?.columns.map((c) => c.column),
    },
  });

  const { isValid } = form.formState;
  // The preview showed two distinct values made one, on a column that must keep them apart.
  const [breaksUniqueness, setBreaksUniqueness] = useState(false);
  useEffect(() => {
    onValidChange?.(isValid && !breaksUniqueness);
  }, [isValid, breaksUniqueness, onValidChange]);

  function update(next: TransformerConfig): void {
    form.setValue('config', convertTransformerConfigToForm(next), {
      shouldValidate: true,
    });
    onChange(
      convertJobMappingTransformerToForm(
        create(JobMappingTransformerSchema, { config: next })
      )
    );
  }

  const suggestions = useColumnSuggestions(suggestionsFor, getTransformers);

  const previewed = useDebouncedValue(value, 400);
  const previewConfig = toConfig(previewed);

  return (
    <>
      <section className="flex flex-col gap-3">
        <div className="flex flex-row items-center gap-2">
          <Label htmlFor="column-decision-transformer">
            {t('transformer')}
          </Label>
          <div className="grow" />
          {origin}
        </div>
        <TransformerSelect
          getTransformers={getTransformers}
          value={value}
          buttonText={getTransformerSelectButtonText(
            selected,
            placeholder ?? t('placeholder')
          )}
          buttonClassName="w-full"
          buttonTextClassName="grow"
          onSelect={(next) => {
            const nextConfig = toConfig(next);
            update(nextConfig ?? create(TransformerConfigSchema));
          }}
          disabled={disabled}
          suggested={suggestions?.suggested.map((s) =>
            transformerKey(s.offered)
          )}
          createHref={createTransformerHref}
        />
        <Form {...form}>
          {/* Clé sur le seul transformer : suivre la config remonterait le
              formulaire à chaque frappe, et le champ perdrait le focus. */}
          <TransformerForm
            key={config?.config.case ?? 'none'}
            value={config ?? create(TransformerConfigSchema, {})}
            setValue={update}
            disabled={disabled}
            errors={form.formState.errors}
          />
        </Form>
      </section>

      {suggestions && !disabled && (
        <TransformerSuggestions
          suggestions={suggestions}
          value={value}
          onPick={(offered) => {
            const nextConfig = toConfig(offeredToForm(offered));
            update(nextConfig ?? create(TransformerConfigSchema));
          }}
          createHref={createTransformerHref}
        />
      )}

      {preview && (
        <section className="flex flex-col gap-3">
          <Label>{t('beforeAfter')}</Label>
          <ColumnPreview
            enabled
            connectionId={preview.connectionId}
            schema={preview.schema}
            table={preview.table}
            column={preview.column}
            transformer={
              previewConfig?.config.case === 'passthroughConfig'
                ? undefined
                : previewConfig
            }
            rowTransformers={
              previewConfig?.config.case === 'composeColumnsConfig'
                ? rowTransformersOf(compose?.columns)
                : undefined
            }
            maxHeightClassName="max-h-72"
            uniqueColumn={preview.isUniqueAlone}
            onCollapseChange={(collapses) =>
              setBreaksUniqueness(!!preview.isUniqueAlone && collapses)
            }
          />
        </section>
      )}
    </>
  );
}

// The transformers the mapping gives the other columns, as the preview of a composed column
// takes them.
function rowTransformersOf(
  columns: RowColumn[] | undefined
): Record<string, TransformerConfig> {
  const out: Record<string, TransformerConfig> = {};
  for (const c of columns ?? []) {
    if (c.config) {
      out[c.column] = c.config;
    }
  }
  return out;
}
