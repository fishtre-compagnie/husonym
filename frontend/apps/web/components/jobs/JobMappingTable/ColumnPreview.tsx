import { Skeleton } from '@/components/ui/skeleton';
import { cn } from '@/libs/utils';
import { toJsonString } from '@bufbuild/protobuf';
import { useMutation } from '@connectrpc/connect-query';
import {
  ColumnReadPreview,
  ColumnSampleValue,
  ConnectionDataService,
  TransformerConfig,
  TransformerConfigSchema,
} from '@husonym/sdk';
import { useTranslations } from 'next-intl';
import { ReactElement, ReactNode, useEffect, useState } from 'react';

interface Props {
  // Faux tant que l'aperçu n'est pas visible : il ne lit rien.
  enabled: boolean;
  connectionId: string;
  schema: string;
  table: string;
  column: string;
  // Nombre de valeurs demandées.
  limit?: number;
  // Transformer à essayer sur ces valeurs. Sans lui, l'aperçu montre la colonne telle quelle ;
  // avec lui, chaque valeur à côté de ce que le transformer en fait.
  transformer?: TransformerConfig;
  // Hauteur maximale du tableau, qui défile au-delà.
  maxHeightClassName?: string;
  // Pour un transformer qui compose la colonne à partir d'autres : le transformer de chacune
  // des autres colonnes, tel que le mapping le donne. L'aperçu montre alors ces colonnes.
  rowTransformers?: Record<string, TransformerConfig>;
  // La colonne doit garder des valeurs distinctes à elle seule (clé primaire entière, ou
  // contrainte d'unicité qui ne porte que sur elle) : deux valeurs fondues en une y sont refusées.
  uniqueColumn?: boolean;
  // Dit si le transformer montré fond des valeurs distinctes en une, à chaque lecture.
  onCollapseChange?(collapses: boolean): void;
}

// Une ligne de l'aperçu : la valeur lue, et ce qu'en fait le transformer quand il y en a un.
interface PreviewRow {
  input: ColumnSampleValue;
  output?: ColumnSampleValue;
  error?: string;
  // Les colonnes lues par une valeur composée, avant et après leur transformer.
  reads?: ColumnReadPreview[];
}

// Ce qu'une lecture a rendu, sous la clé de la requête qui l'a produit.
interface LoadResult {
  key: string;
  rows?: PreviewRow[];
  distinct?: { inputs: number; outputs?: number };
  // Le transformer, avec ses options, garantit des valeurs distinctes (réponse de l'API).
  guaranteesUnique?: boolean;
  error?: string;
}

// Nombre de lignes affichées par défaut : assez pour juger une colonne d'un coup
// d'œil sans transformer la fenêtre en explorateur de données.
const DEFAULT_LIMIT = 20;

// Aperçu des premières valeurs d'une colonne, avant et après un transformer.
//
// Sert la levée de doute : face à un badge « à vérifier », regarder les données
// réelles est le moyen le plus rapide de trancher. Avec un transformer, il sert aussi
// à voir ce qu'il produira avant de s'y engager — et surtout s'il ramène des valeurs
// différentes à la même, ce qu'une colonne unique refuserait. Il est en lecture seule,
// et se relit quand le transformer change.
export default function ColumnPreview({
  enabled,
  connectionId,
  schema,
  table,
  column,
  limit = DEFAULT_LIMIT,
  transformer,
  maxHeightClassName = 'max-h-[55vh]',
  rowTransformers,
  uniqueColumn = false,
  onCollapseChange,
}: Props): ReactElement {
  const t = useTranslations('mapping.jobMappingTable.preview');
  const { mutateAsync: getSample } = useMutation(
    ConnectionDataService.method.getColumnSampleValues
  );
  const { mutateAsync: previewTransformer } = useMutation(
    ConnectionDataService.method.previewColumnTransformer
  );

  // Clé stable du transformer : l'objet change d'identité à chaque rendu, sa
  // sérialisation non — sans elle, l'effet relancerait la lecture en boucle.
  const transformerKey = transformer
    ? toJsonString(TransformerConfigSchema, transformer)
    : '';
  const rowTransformersKey = rowTransformers
    ? JSON.stringify(
        Object.keys(rowTransformers)
          .sort()
          .map((c) => [
            c,
            toJsonString(TransformerConfigSchema, rowTransformers[c]),
          ])
      )
    : '';
  // What is being read. A result is kept with the key of the request that produced it, so that
  // one arriving for an older request is never shown for the current one — and "loading" is
  // simply the absence of a result for this key.
  const requestKey = JSON.stringify([
    connectionId,
    schema,
    table,
    column,
    limit,
    transformerKey,
    rowTransformersKey,
  ]);
  const [result, setResult] = useState<LoadResult | null>(null);

  useEffect(() => {
    if (!enabled) {
      return;
    }
    let cancelled = false;

    const load = transformer
      ? previewTransformer({
          connectionId,
          schema,
          table,
          column,
          transformer,
          limit,
          rowTransformers,
        }).then((resp) => ({
          rows: resp.values.map((v): PreviewRow => ({
            input: v.input!,
            output: v.output,
            error: v.error,
            reads: v.reads,
          })),
          distinct: {
            inputs: resp.distinctInputs,
            outputs: resp.distinctOutputs,
          },
          guaranteesUnique: resp.guaranteesUnique,
        }))
      : getSample({ connectionId, schema, table, column, limit }).then(
          (resp) => ({
            rows: resp.values.map((v): PreviewRow => ({ input: v })),
            distinct: {
              inputs: new Set(
                resp.values.filter((v) => !v.isNull).map((v) => v.value)
              ).size,
            },
          })
        );

    load
      .then((loaded) => {
        if (!cancelled) {
          setResult({ key: requestKey, ...loaded });
        }
      })
      .catch((e: unknown) => {
        if (!cancelled) {
          setResult({
            key: requestKey,
            error: e instanceof Error ? e.message : t('unknownError'),
          });
        }
      });
    // Un aperçu déjà fermé, ou dont le transformer a changé entre-temps, ne doit pas écrire
    // un résultat périmé.
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [enabled, requestKey]);

  // Le résultat précédent reste affiché pendant la relecture : le remplacer par
  // des squelettes décalait tout le panneau à chaque option touchée.
  const current = result?.key === requestKey ? result : null;
  const shown = current ?? result;
  const isReloading = current === null && result !== null;
  const rows = shown?.rows ?? null;
  // Les colonnes lues, dans l'ordre du modèle : celles de la première ligne.
  const readColumns = rows?.[0]?.reads?.map((r) => r.column) ?? [];
  const distinct = shown?.distinct ?? null;
  const error = shown?.error ?? null;

  const inputs = rows?.map((r) => r.input) ?? [];
  const filled = inputs.filter((v) => !v.isNull && v.value !== '').length;
  const nulls = inputs.filter((v) => v.isNull).length;
  const empties = inputs.filter((v) => !v.isNull && v.value === '').length;
  const failures = rows?.filter((r) => r.error).length ?? 0;
  // Une valeur en échec ne produit rien, ce qui fait baisser le compte d'après sans
  // que le transformer ait rien confondu : l'alerte ne vaut que si tout a abouti.
  const collapses =
    failures === 0 &&
    distinct?.outputs !== undefined &&
    distinct.outputs < distinct.inputs;
  useEffect(() => {
    onCollapseChange?.(collapses);
  }, [collapses, onCollapseChange]);

  if (error) {
    return (
      <p className="rounded-lg border border-danger-line bg-danger-soft px-3 py-2 text-sm text-danger-fg">
        {t('couldNotRead', { error })}
      </p>
    );
  }

  if (rows === null) {
    return (
      <div className="flex flex-col gap-2 py-2">
        {Array.from({ length: 8 }).map((_, i) => (
          <Skeleton key={i} className="h-7 w-full" />
        ))}
      </div>
    );
  }

  return (
    <div
      className={cn(
        'flex flex-col gap-3',
        isReloading && 'opacity-50 transition-opacity'
      )}
      aria-busy={isReloading}
    >
      {/* Compteurs : ils portent souvent la réponse à eux seuls (une colonne
          entièrement nulle, ou à valeur unique, se juge sans lire le détail). */}
      <div className="text-muted-foreground flex flex-wrap gap-x-4 gap-y-1 text-xs">
        <span>{t.rich('rows', { count: rows.length, strong })}</span>
        <span>
          {distinct?.outputs !== undefined
            ? t.rich('distinctBeforeAfter', {
                inputs: distinct.inputs,
                outputs: distinct.outputs,
                strong,
              })
            : t.rich('distinct', { inputs: distinct?.inputs ?? 0, strong })}
        </span>
        {nulls > 0 && <span>{t('nulls', { count: nulls })}</span>}
        {empties > 0 && <span>{t('empties', { count: empties })}</span>}
        {failures > 0 && (
          <span className="text-danger-fg">
            {t('failed', { count: failures })}
          </span>
        )}
        {filled === 0 && rows.length > 0 && (
          <span className="text-warn-fg">{t('noUsableValue')}</span>
        )}
      </div>

      {collapses && uniqueColumn && (
        // Des valeurs différentes deviennent la même, sur une colonne qui doit les garder
        // distinctes : l'écriture échouerait à coup sûr, le panneau refuse le transformer.
        <p
          role="alert"
          className="rounded-lg border border-danger-line bg-danger-soft px-3 py-2 text-sm text-danger-fg"
        >
          {t('collapsesUnique', {
            inputs: distinct?.inputs ?? 0,
            outputs: distinct?.outputs ?? 0,
          })}
        </p>
      )}
      {uniqueColumn &&
        transformer &&
        !collapses &&
        !shown?.guaranteesUnique &&
        distinct?.outputs !== undefined && (
          // L'échantillon ne montre pas de doublon, mais il ne couvre que quelques lignes :
          // sur toute la table, un transformer qui ne garantit pas l'unicité peut en produire.
          <p className="rounded-lg border border-warn-line bg-warn-soft px-3 py-2 text-sm text-warn-fg">
            <strong className="font-semibold">
              {t('mayBreakUniquenessTitle')}
            </strong>{' '}
            {t('mayBreakUniqueness', { count: rows?.length ?? 0 })}
          </p>
        )}

      <div
        className={cn(
          'overflow-auto rounded-xl border border-line-soft',
          maxHeightClassName
        )}
      >
        <table className="w-full text-sm">
          <thead className="sticky top-0 bg-surface-2">
            <tr>
              <th className="text-muted-foreground w-12 px-3 py-2 text-right text-xs font-medium">
                #
              </th>
              {readColumns.map((c) => (
                <th
                  key={c}
                  className="text-muted-foreground px-3 py-2 text-left text-xs font-medium font-mono"
                >
                  {c}
                </th>
              ))}
              <th className="text-muted-foreground px-3 py-2 text-left text-xs font-medium">
                {transformer ? t('before') : t('value')}
              </th>
              {transformer && (
                <th className="text-muted-foreground px-3 py-2 text-left text-xs font-medium">
                  {t('after')}
                </th>
              )}
            </tr>
          </thead>
          <tbody>
            {rows.length === 0 && (
              <tr>
                <td
                  colSpan={(transformer ? 3 : 2) + readColumns.length}
                  className="text-muted-foreground px-3 py-6 text-center text-sm"
                >
                  {t('noRows')}
                </td>
              </tr>
            )}
            {rows.map((r, i) => (
              <tr
                key={i}
                className={cn(
                  'border-t',
                  i % 2 === 1 && 'bg-muted/20',
                  'hover:bg-muted/40'
                )}
              >
                <td className="text-muted-foreground px-3 py-1.5 text-right font-mono text-xs tabular-nums">
                  {i + 1}
                </td>
                {readColumns.map((c) => {
                  const read = r.reads?.find((x) => x.column === c);
                  return (
                    <td
                      key={c}
                      className="px-3 py-1.5 font-mono text-xs break-all"
                    >
                      {read?.input && (
                        <span className="text-muted-foreground block line-through decoration-muted-foreground/50">
                          <SampleValue value={read.input} />
                        </span>
                      )}
                      {read?.output && (
                        <span className="block">
                          <SampleValue value={read.output} />
                        </span>
                      )}
                    </td>
                  );
                })}
                <td className="px-3 py-1.5 font-mono text-xs break-all">
                  <SampleValue value={r.input} />
                </td>
                {transformer && (
                  <td className="px-3 py-1.5 font-mono text-xs break-all">
                    {r.error ? (
                      <span className="text-danger-fg">{r.error}</span>
                    ) : r.output ? (
                      <SampleValue value={r.output} />
                    ) : null}
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-muted-foreground text-xs">
        {transformer
          ? t('footerTransformer', { limit })
          : t('footer', { limit })}
      </p>
    </div>
  );
}

function strong(chunks: ReactNode): ReactElement {
  return <strong className="text-foreground">{chunks}</strong>;
}

function SampleValue({ value }: { value: ColumnSampleValue }): ReactElement {
  const t = useTranslations('mapping.jobMappingTable.preview');
  if (value.isNull) {
    return <span className="text-muted-foreground/60 italic">NULL</span>;
  }
  if (value.value === '') {
    return (
      <span className="text-muted-foreground/60 italic">
        {t('emptyString')}
      </span>
    );
  }
  return <>{value.value}</>;
}
