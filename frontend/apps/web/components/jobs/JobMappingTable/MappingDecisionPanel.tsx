import ColumnDecisionFields, {
  configKey,
} from '@/components/jobs/ColumnDecision/ColumnDecisionFields';
import ColumnDecisionPanel, {
  PanelNavigation,
} from '@/components/jobs/ColumnDecision/ColumnDecisionPanel';
import { TransformerResult } from '@/components/jobs/SchemaTable/transformer-handler';
import { useAccount } from '@/components/providers/account-provider';
import { Pill } from '@/components/ds';
import { Button } from '@/components/ui/button';
import { Transformer } from '@/shared/transformers';
import { JobMappingTransformerForm } from '@/yup-validations/jobs';
import {
  ComposeProvider,
  RowColumn,
} from '@/components/jobs/ColumnDecision/compose-context';
import { useTranslations } from 'next-intl';
import { ReactElement, useCallback, useMemo, useState } from 'react';

export interface ColumnDecisionTarget {
  schema: string;
  table: string;
  column: string;
  dataType: string;
  transformer: JobMappingTransformerForm;
  // Détection RGPD : la colonne porte-t-elle une donnée personnelle, et laquelle.
  isSensitive: boolean;
  dataCategory?: string;
  constraints?: string;
  // The column takes no value twice: a primary or a unique key.
  isUnique?: boolean;
  // The other columns of the table, as mapped now: what a composed value may read.
  rowColumns?: RowColumn[];
  // The column must hold distinct values by itself (whole primary key, or a unique constraint
  // of its own): a transformer that merges two of them cannot be written there.
  isUniqueAlone?: boolean;
}

interface Props {
  target: ColumnDecisionTarget;
  getTransformers(): TransformerResult;
  getTransformerFromFieldValue(value: JobMappingTransformerForm): Transformer;
  sourceConnectionId?: string;
  navigation?: PanelNavigation;
  onClose(): void;
  onApply(transformer: JobMappingTransformerForm): void;
}

// « Apply » écrit dans le formulaire de la page ; Update enregistre le job.
export default function MappingDecisionPanel(props: Props): ReactElement {
  const {
    target,
    getTransformers,
    getTransformerFromFieldValue,
    sourceConnectionId,
    navigation,
    onClose,
    onApply,
  } = props;

  const t = useTranslations('mapping.jobMappingTable.decisionPanel');
  const { account } = useAccount();
  const [draft, setDraft] = useState<JobMappingTransformerForm>(
    target.transformer
  );
  const [optionsValid, setOptionsValid] = useState(true);
  const onValidChange = useCallback(
    (valid: boolean) => setOptionsValid(valid),
    []
  );

  const changed = configKey(draft) !== configKey(target.transformer);
  const composeContext = useMemo(
    () =>
      target.rowColumns
        ? {
            column: target.column,
            columns: target.rowColumns,
            unique: target.isUnique ?? false,
          }
        : null,
    [target.column, target.rowColumns, target.isUnique]
  );

  return (
    <ColumnDecisionPanel
      title={target.column}
      location={`${target.schema}.${target.table}`}
      navigation={navigation}
      onClose={onClose}
      badges={
        <>
          <Pill className="font-mono font-normal">{target.dataType}</Pill>
          {target.constraints && (
            <Pill className="font-mono">{target.constraints}</Pill>
          )}
          {target.isSensitive && (
            <Pill tone="warn">
              {t('personalData')}
              {target.dataCategory ? `: ${target.dataCategory}` : ''}
            </Pill>
          )}
        </>
      }
      meta={t('meta')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            disabled={!changed || !draft.config.case || !optionsValid}
            title={changed ? undefined : t('pickFirst')}
            onClick={() => {
              onApply(draft);
              onClose();
            }}
          >
            {t('apply')}
          </Button>
        </>
      }
    >
      <ComposeProvider value={composeContext}>
        <ColumnDecisionFields
          value={draft}
          onChange={setDraft}
          getTransformers={getTransformers}
          selected={getTransformerFromFieldValue(draft)}
          onValidChange={onValidChange}
          // Suggestions only for a column of personal data, read from the source's schema.
          suggestionsFor={
            sourceConnectionId && target.dataCategory
              ? {
                  connectionId: sourceConnectionId,
                  schema: target.schema,
                  table: target.table,
                  column: target.column,
                  dataCategory: target.dataCategory,
                }
              : undefined
          }
          createTransformerHref={
            account?.name ? `/${account.name}/new/transformer` : undefined
          }
          preview={
            sourceConnectionId
              ? {
                  connectionId: sourceConnectionId,
                  schema: target.schema,
                  table: target.table,
                  column: target.column,
                  isUniqueAlone: target.isUniqueAlone,
                }
              : undefined
          }
        />
      </ComposeProvider>
    </ColumnDecisionPanel>
  );
}
