'use client';
import { SingleTableSchemaFormValues } from '@/app/(mgmt)/[account]/new/job/job-form-validations';
import { Action, Option } from '@/components/DualListBox/DualListBox';
import SkeletonTable from '@/components/skeleton/SkeletonTable';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useLicenseFeature } from '@/libs/hooks/useLicense';
import { Transformer } from '@/shared/transformers';
import {
  convertJobMappingTransformerFormToJobMappingTransformer,
  convertJobMappingTransformerToForm,
  JobMappingFormValues,
  JobMappingTransformerForm,
  SchemaFormValues,
  VirtualForeignConstraintFormValues,
} from '@/yup-validations/jobs';
import { create } from '@bufbuild/protobuf';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { useMutation } from '@connectrpc/connect-query';
import {
  ColumnPiiDetection,
  ColumnPiiVerdict,
  ConnectionDataService,
  GetConnectionSchemaResponse,
  JobMapping,
  JobMappingTransformerSchema,
  PiiConfidence,
  PiiScanStatus,
  PiiDetectionMethod,
  SystemTransformer,
  TransformerSource,
  ValidateJobMappingsResponse,
} from '@husonym/sdk';
import { Row } from '@tanstack/react-table';
import { useTranslations } from 'next-intl';
import { ReactElement, useEffect, useMemo, useRef, useState } from 'react';
import { toast } from 'sonner';
import { FieldErrors } from 'react-hook-form';
import { AppTableFeatures } from '../../table/features';
import {
  getGeneratedStatement,
  getIdentityStatement,
} from '../JobMappingTable/AttributesCell';
import { JobMappingRow, SQL_COLUMNS } from '../JobMappingTable/Columns';
import { ColumnDecisionTarget } from '../JobMappingTable/MappingDecisionPanel';
import JobMappingTable from '../JobMappingTable/JobMappingTable';
import { rgpdState } from '../JobMappingTable/rgpd-state';
import { ErrorLevel, FormError } from './FormErrorsCard';
import { ImportMappingsConfig } from './ImportJobMappingsButton';
import { getVirtualForeignKeysColumns } from './VirtualFkColumns';
import VirtualFkPageTable from './VirtualFkPageTable';
import { VirtualForeignKeyForm } from './VirtualForeignKeyForm';
import { JobType, SchemaConstraintHandler } from './schema-constraint-handler';
import { TransformerResult } from './transformer-handler';
import { useOnExportMappings } from './useOnExportMappings';
import MappingScopeBar from './MappingScopeBar';
import MappingExplorer, {
  SuggestionPlan,
  SuggestionScope,
} from '../JobMappingTable/MappingExplorer';
import { handleDataTypeBadge } from './util';
import { oldestScan } from './pii-scan-cache';

interface Props {
  data: JobMappingFormValues[];
  virtualForeignKeys?: VirtualForeignConstraintFormValues[];
  addVirtualForeignKey?: (vfk: VirtualForeignConstraintFormValues) => void;
  removeVirtualForeignKey?: (index: number) => void;
  jobType: JobType;
  schema: Record<string, GetConnectionSchemaResponse>;
  isSchemaDataReloading: boolean;
  constraintHandler: SchemaConstraintHandler;
  selectedTables: Set<string>;
  onSelectedTableToggle(items: Set<string>, action: Action): void;
  isJobMappingsValidating?: boolean;

  onValidate?(): void;

  formErrors: FormError[];
  onImportMappingsClick(
    jobmappings: JobMapping[],
    importConfig: ImportMappingsConfig
  ): void;
  onTransformerUpdate(index: number, config: JobMappingTransformerForm): void;
  getAvailableTransformers(index: number): TransformerResult;
  getTransformerFromField(index: number): Transformer;
  onTransformerBulkUpdate(
    indices: number[],
    config: JobMappingTransformerForm
  ): void;
  getAvailableTransformersForBulk(
    rows: Row<AppTableFeatures, JobMappingRow>[]
  ): TransformerResult;
  getTransformerFromFieldValue(value: JobMappingTransformerForm): Transformer;
  onApplyDefaultClick(override: boolean): void;
  hasMissingSourceColumnMappings: boolean;
  onRemoveMissingSourceColumnMappings(): void;
  // Id de la connexion SOURCE. S'il est fourni (jobs sync), active le scan de
  // contenu PII (Presidio). Absent pour les jobs generate (rien à échantillonner).
  sourceConnectionId?: string;
  // Applique d'office, au chargement, les transformers suggérés aux colonnes
  // détectées comme personnelles et encore en Passthrough. Réservé à la CRÉATION
  // d'un job : sur un job existant, Passthrough est un choix de l'utilisateur, et
  // l'écraser en ouvrant l'écran changerait son anonymisation sans le dire.
  applyPiiOnLoad?: boolean;
}

interface ResolvedPii {
  isSensitive: boolean;
  suggestedTransformerSource: TransformerSource;
  dataCategory?: string;
  confidence: PiiConfidence;
  method: PiiDetectionMethod;
  evidence: string;
  // true si le scan de contenu n'a pas pu analyser la colonne.
  contentNotAnalyzed: boolean;
}

export function SchemaTable(props: Props): ReactElement {
  const {
    data,
    virtualForeignKeys,
    addVirtualForeignKey,
    removeVirtualForeignKey,
    constraintHandler,
    jobType,
    schema,
    selectedTables,
    onSelectedTableToggle,
    formErrors,
    isJobMappingsValidating,
    onValidate,
    onImportMappingsClick,
    onTransformerUpdate,
    getAvailableTransformers,
    getTransformerFromField,
    getAvailableTransformersForBulk,
    getTransformerFromFieldValue,
    onApplyDefaultClick,
    onTransformerBulkUpdate,
    hasMissingSourceColumnMappings,
    onRemoveMissingSourceColumnMappings,
    sourceConnectionId,
    applyPiiOnLoad = false,
  } = props;
  const t = useTranslations('mapping.schemaTable');
  const tScan = useTranslations('mapping.schemaTable.scan');
  const tConstraints = useTranslations('mapping.schemaTable.constraints');
  const tVfk = useTranslations('mapping.schemaTable.virtualForeignKeys');

  // --- Scan de contenu PII (Presidio) ---------------------------------------
  const [contentPii, setContentPii] = useState<
    Record<string, ColumnPiiVerdict>
  >({});
  // Les tables dont le dernier scan a échoué : leurs colonnes n'ont pas été
  // analysées, et le disent, au lieu de passer pour des colonnes sans donnée
  // personnelle.
  const [notScannedTables, setNotScannedTables] = useState<Set<string>>(
    new Set()
  );
  const [isScanningPii, setIsScanningPii] = useState(false);
  // La lecture des scans conservés, avant toute analyse. Elle n'est pas montrée
  // comme une analyse : rouvrir l'écran ne lit rien de la source, à part le schéma
  // des tables, et n'a pas à afficher « Analyse… ».
  const [isReadingKeptScans, setIsReadingKeptScans] = useState(false);
  // Les tables dont le scan conservé n'a pas pu être revérifié contre la source :
  // il est repris tel quel, et l'écran le dit.
  const [unverifiedTables, setUnverifiedTables] = useState<Set<string>>(
    new Set()
  );
  const { allowed: isPiiDetectionAllowed, isLoading: isLicenseLoading } =
    useLicenseFeature('pii_detection');
  const { mutateAsync: detectPii } = useMutation(
    ConnectionDataService.method.detectPiiInConnectionData
  );
  const { mutateAsync: getPiiScanResults } = useMutation(
    ConnectionDataService.method.getPiiScanResults
  );
  // La date de l'analyse de chaque table : celle conservée par l'API pour une table
  // reprise telle quelle, l'heure du scan pour une table analysée ici.
  const [scanDates, setScanDates] = useState<Record<string, Date | undefined>>(
    {}
  );

  // Verdict RGPD d'une colonne. Après le scan de contenu, c'est celui que le
  // backend a rendu en réconciliant le nom et le contenu (piidetect.Reconcile) ;
  // avant, celui du nom seul, tel que le schéma le porte. L'écran ne tranche rien
  // lui-même : la règle vit au backend, qui la sert aussi à la CLI et aux agents.
  const resolvePiiWith = (
    verdicts: Record<string, ColumnPiiVerdict>,
    colKey: { schema: string; table: string; column: string }
  ): ResolvedPii => {
    const v = verdicts[`${colKey.schema}.${colKey.table}.${colKey.column}`];
    if (v) {
      return {
        isSensitive: v.isSensitive,
        suggestedTransformerSource: v.suggestedTransformerSource,
        dataCategory: v.dataCategory || undefined,
        confidence: v.piiConfidence,
        method: v.piiDetectionMethod,
        evidence: v.piiEvidence,
        contentNotAnalyzed: v.contentNotAnalyzed,
      };
    }
    return {
      isSensitive: constraintHandler.getIsSensitive(colKey),
      suggestedTransformerSource:
        constraintHandler.getSuggestedTransformerSource(colKey),
      dataCategory: constraintHandler.getDataCategory(colKey),
      confidence: constraintHandler.getPiiConfidence(colKey),
      method: constraintHandler.getPiiDetectionMethod(colKey),
      evidence: constraintHandler.getPiiEvidence(colKey),
      contentNotAnalyzed: notScannedTables.has(
        `${colKey.schema}.${colKey.table}`
      ),
    };
  };

  const resolvePii = (colKey: {
    schema: string;
    table: string;
    column: string;
  }): ResolvedPii => resolvePiiWith(contentPii, colKey);

  // Le scan de contenu est asynchrone : pendant qu'il tourne, l'utilisateur peut
  // ajouter ou retirer des tables, ou choisir un transformer. Les suggestions
  // s'appliquent donc à l'état COURANT, lu via cette ref, et non à la copie de
  // `data` capturée au lancement — dont les indices ne désignent plus les mêmes
  // lignes et qui voit encore en passthrough une colonne réglée entre-temps.
  const latest = useRef({
    data,
    onTransformerUpdate,
    getAvailableTransformers,
  });
  useEffect(() => {
    latest.current = { data, onTransformerUpdate, getAvailableTransformers };
  });

  // Applique à chaque colonne encore en passthrough le transformer que `pick`
  // suggère (UNSPECIFIED = rien). Ne touche jamais :
  //  - un choix explicite de l'utilisateur ;
  //  - une clé primaire ou étrangère (réelle ou virtuelle) : lui donner son propre
  //    générateur casserait l'intégrité référentielle (users.email et
  //    orders.user_email recevraient chacun des valeurs différentes). La colonne
  //    reste signalée par son badge ; le choix revient à l'utilisateur.
  // Retourne le nombre de colonnes modifiées.
  const applyPiiSuggestions = (
    pick: (colKey: {
      schema: string;
      table: string;
      column: string;
    }) => TransformerSource
  ): number => {
    const {
      data: rows,
      onTransformerUpdate: update,
      getAvailableTransformers: available,
    } = latest.current;
    let applied = 0;
    rows.forEach((d, idx) => {
      const colKey = { schema: d.schema, table: d.table, column: d.column };
      const source = pick(colKey);
      if (source === TransformerSource.UNSPECIFIED) {
        return;
      }
      const currentCase = d.transformer?.config?.case;
      if (currentCase && currentCase !== 'passthroughConfig') {
        return; // choix explicite : on ne touche pas
      }
      if (
        constraintHandler.getIsPrimaryKey(colKey) ||
        constraintHandler.getIsForeignKey(colKey)[0] ||
        constraintHandler.getIsVirtualForeignKey(colKey)[0]
      ) {
        return;
      }
      const sys = available(idx).system.find((t) => t.source === source);
      if (!sys) {
        return;
      }
      update(
        idx,
        convertJobMappingTransformerToForm(
          create(JobMappingTransformerSchema, { config: sys.config })
        )
      );
      applied++;
    });
    return applied;
  };

  // Ce que « Appliquer les suggestions » changerait : chaque colonne personnelle qui a
  // un transformer suggéré, offert pour sa colonne, et qui n'a pas déjà ce transformer.
  // 'clear' ne touche que les colonnes encore en clair (Passthrough, ou sans transformer) ;
  // 'all' remplace aussi les choix déjà faits. Les clés (primaires, étrangères, virtuelles)
  // restent comme elles sont : un transformer y casserait les liens entre les tables.
  const suggestionChanges = (
    scope: SuggestionScope
  ): { index: number; transformer: SystemTransformer }[] => {
    const { data: rows, getAvailableTransformers: available } = latest.current;
    const changes: { index: number; transformer: SystemTransformer }[] = [];
    rows.forEach((d, idx) => {
      const colKey = { schema: d.schema, table: d.table, column: d.column };
      const pii = resolvePii(colKey);
      if (
        !pii.isSensitive ||
        pii.suggestedTransformerSource === TransformerSource.UNSPECIFIED
      ) {
        return;
      }
      if (
        constraintHandler.getIsPrimaryKey(colKey) ||
        constraintHandler.getIsForeignKey(colKey)[0] ||
        constraintHandler.getIsVirtualForeignKey(colKey)[0]
      ) {
        return;
      }
      const currentCase = d.transformer?.config?.case;
      if (
        scope === 'clear' &&
        currentCase &&
        currentCase !== 'passthroughConfig'
      ) {
        return;
      }
      const transformer = available(idx).system.find(
        (t) => t.source === pii.suggestedTransformerSource
      );
      if (!transformer || transformer.config?.config.case === currentCase) {
        return;
      }
      changes.push({ index: idx, transformer });
    });
    return changes;
  };

  function planSuggestions(scope: SuggestionScope): SuggestionPlan {
    const byName = new Map<string, number>();
    const changes = suggestionChanges(scope);
    changes.forEach(({ transformer }) =>
      byName.set(transformer.name, (byName.get(transformer.name) ?? 0) + 1)
    );
    return {
      count: changes.length,
      byTransformer: [...byName.entries()]
        .map(([name, count]) => ({ name, count }))
        .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name)),
    };
  }

  function applySuggestions(scope: SuggestionScope): number {
    const { onTransformerUpdate: update } = latest.current;
    const changes = suggestionChanges(scope);
    changes.forEach(({ index, transformer }) =>
      update(
        index,
        convertJobMappingTransformerToForm(
          create(JobMappingTransformerSchema, { config: transformer.config })
        )
      )
    );
    return changes.length;
  }

  // Détection DÉTERMINISTE par NOM : appliquée automatiquement.
  const applyNamePiiSuggestions = (): void => {
    applyPiiSuggestions((colKey) =>
      constraintHandler.getIsSensitive(colKey)
        ? constraintHandler.getSuggestedTransformerSource(colKey)
        : TransformerSource.UNSPECIFIED
    );
  };

  // Détection de contenu CONFIRMÉE (clé de contrôle vérifiée) : appliquée comme
  // celle par nom, à toute colonne encore en passthrough — y compris une colonne
  // que son nom a reconnue et qu'on a remise en passthrough. Une détection
  // statistique ou ambiguë ne l'est jamais. C'est la détection brute qui décide
  // ici, pas le verdict affiché : le comportement reste celui d'avant le verdict.
  const applyContentPiiSuggestions = (
    detections: ColumnPiiDetection[]
  ): number => {
    const byColumn = new Map(
      detections.map((d) => [`${d.schema}.${d.table}.${d.column}`, d])
    );
    return applyPiiSuggestions((colKey) => {
      const d = byColumn.get(
        `${colKey.schema}.${colKey.table}.${colKey.column}`
      );
      // UNSPECIFIED : pas de générateur adapté (IBAN, SIRET, date...).
      return d?.piiConfidence === PiiConfidence.CONFIRMED
        ? d.suggestedTransformerSource
        : TransformerSource.UNSPECIFIED;
    });
  };

  // Tables déjà analysées, et connexion à laquelle ces détections se rapportent.
  // Sans ce suivi, le scan automatique ne couvrait que les tables présentes au
  // premier rendu : dans le flux de création, où les tables sont cochées une à
  // une, les suivantes gardaient le badge « — », qui se lit « aucune donnée
  // personnelle trouvée » et non « pas encore analysé ».
  const scanned = useRef<{ connectionId?: string; tables: Set<string> }>({
    connectionId: sourceConnectionId,
    tables: new Set<string>(),
  });

  // scope 'new' : les tables pas encore analysées, pour le scan de fond.
  // scope 'all' : toutes, pour un clic explicite sur « Analyser le contenu ».
  const onScanContent = async (scope: 'new' | 'all' = 'all'): Promise<void> => {
    if (!sourceConnectionId) {
      return;
    }
    // Les détections appartiennent à la connexion sur laquelle elles ont été
    // lues : après un changement de source, elles ne décrivent plus rien.
    if (scanned.current.connectionId !== sourceConnectionId) {
      scanned.current = {
        connectionId: sourceConnectionId,
        tables: new Set<string>(),
      };
      setContentPii({});
      setNotScannedTables(new Set());
      setUnverifiedTables(new Set());
      setScanDates({});
    }

    const tables = new Map<string, { schema: string; table: string }>();
    data.forEach((d) => {
      const key = `${d.schema}.${d.table}`;
      if (scope === 'new' && scanned.current.tables.has(key)) {
        return;
      }
      tables.set(key, { schema: d.schema, table: d.table });
    });
    if (tables.size === 0) {
      return;
    }

    // Les tables que ce passage couvre, scan conservé repris ou scan relancé.
    const covered = new Set(tables.keys());
    // Celles dont le scan conservé est repris sans avoir pu être revérifié.
    const unverified = new Set<string>();

    if (scope === 'new') {
      setIsReadingKeptScans(true);
    } else {
      setIsScanningPii(true);
    }
    try {
      const next: Record<string, ColumnPiiVerdict> = {};
      // Ce que le scan a trouvé, avant réconciliation : c'est ce qu'il annonce.
      const found: ColumnPiiDetection[] = [];
      // Ce que les scans conservés avaient trouvé : appliqué comme un scan neuf, mais
      // pas réannoncé à chaque ouverture de l'écran.
      const foundBefore: ColumnPiiDetection[] = [];
      const dates: Record<string, Date | undefined> = {};

      // Le scan de fond reprend d'abord ce que l'API a conservé. L'API dit de chaque
      // scan s'il décrit encore sa table (mêmes colonnes, mêmes types, lus comme le
      // scan les a lus). Seules sont analysées ici une table qui a changé et une
      // table jamais analysée, absente de la réponse. Un scan que l'API n'a pas pu
      // revérifier, la source ne répondant pas, est repris : l'échec d'une
      // vérification ne dit pas que la table a changé, et le prendre pour un
      // changement relançait l'analyse de toutes les tables du job. Le bouton,
      // lui, relance tout.
      if (scope === 'new') {
        try {
          const kept = await getPiiScanResults({
            connectionId: sourceConnectionId,
            tables: [...tables.values()],
          });
          for (const result of kept.results) {
            const key = `${result.schema}.${result.table}`;
            if (!tables.has(key) || result.status === PiiScanStatus.CHANGED) {
              continue;
            }
            if (result.status === PiiScanStatus.UNVERIFIED) {
              unverified.add(key);
            }
            result.verdicts.forEach((v) => {
              next[`${v.schema}.${v.table}.${v.column}`] = v;
            });
            foundBefore.push(...result.detections);
            dates[key] = result.scannedAt
              ? timestampDate(result.scannedAt)
              : undefined;
            tables.delete(key);
            scanned.current.tables.add(key);
          }
        } catch (e) {
          // Sans les scans conservés, l'écran analyse comme avant.
          console.warn('scans conservés illisibles', e);
        }
        setIsReadingKeptScans(false);
      }

      // L'état « Analyse… » ne s'affiche que s'il reste des tables à analyser.
      if (tables.size > 0) {
        setIsScanningPii(true);
      }

      // Une table en échec (volumineuse, verrouillée, droits manquants) ne doit pas
      // emporter le scan des autres : sur une base réelle, une seule table lente
      // faisait perdre le résultat de toutes celles déjà analysées.
      const failed: string[] = [];
      for (const { schema: sch, table: tbl } of tables.values()) {
        try {
          const resp = await detectPii({
            connectionId: sourceConnectionId,
            schema: sch,
            table: tbl,
            sampleSize: 20,
          });
          resp.verdicts.forEach((v) => {
            next[`${v.schema}.${v.table}.${v.column}`] = v;
          });
          found.push(...resp.detections);
          dates[`${sch}.${tbl}`] = new Date();
        } catch (e) {
          failed.push(`${sch}.${tbl}`);
          console.warn(`scan PII impossible sur ${sch}.${tbl}`, e);
        }
        // Analysée, y compris en échec : le scan de fond reprend à chaque table
        // ajoutée, et une table qui échoue à chaque essai le relancerait sans
        // fin. Son échec est annoncé, et le bouton la réessaie.
        scanned.current.tables.add(`${sch}.${tbl}`);
      }
      // Les détections des tables qui viennent d'être analysées remplacent les
      // leurs ; celles des autres tables, analysées plus tôt, sont conservées.
      const rescanned = covered;
      setContentPii((prev) => {
        const merged: Record<string, ColumnPiiVerdict> = {};
        Object.entries(prev).forEach(([key, value]) => {
          const table = key.slice(0, key.lastIndexOf('.'));
          if (!rescanned.has(table)) {
            merged[key] = value;
          }
        });
        return { ...merged, ...next };
      });
      setNotScannedTables((prev) => {
        const kept = [...prev].filter((table) => !rescanned.has(table));
        return new Set([...kept, ...failed]);
      });
      setUnverifiedTables((prev) => {
        const kept = [...prev].filter((table) => !rescanned.has(table));
        return new Set([...kept, ...unverified]);
      });
      setScanDates((prev) => ({ ...prev, ...dates }));

      // Les tables non analysées sont annoncées, et leurs colonnes portent le badge
      // « non analysée » : sans cela, l'absence de détection passerait pour une
      // absence de donnée personnelle.
      if (failed.length > 0) {
        toast.warning(
          tScan('tablesNotScanned', {
            count: failed.length,
            tables:
              failed.slice(0, 3).join(', ') + (failed.length > 3 ? '…' : ''),
          })
        );
      }
      // De même les colonnes que l'analyse de contenu n'a pas pu traiter : elles
      // portent un badge, pour ne pas passer pour des colonnes sans donnée
      // personnelle. Leur nombre est celui des badges, annoncé au clic seulement :
      // le scan de fond enchaînerait un message par table.
      const notAnalyzed = Object.values(next).filter(
        (v) =>
          rgpdState({
            isSensitive: v.isSensitive,
            confidence: v.piiConfidence,
            contentNotAnalyzed: v.contentNotAnalyzed,
          }) === 'not_analyzed'
      ).length;
      if (notAnalyzed > 0 && scope === 'all') {
        toast.warning(tScan('columnsNotAnalyzed', { count: notAnalyzed }));
      }

      // Les détections prouvées par une clé de contrôle (NIR mod 97, IBAN,
      // Luhn...) sont appliquées comme celles issues du nom. Celles qui reposent
      // sur un modèle statistique ou un format ambigu ne le sont jamais : elles
      // s'affichent en badge orange pour que l'utilisateur lève le doute.
      const applied = applyPiiOnLoad
        ? applyContentPiiSuggestions([...foundBefore, ...found])
        : 0;

      const confirmed = found.filter(
        (d) => d.piiConfidence === PiiConfidence.CONFIRMED
      ).length;
      const toReview = found.filter(
        (d) => d.piiConfidence === PiiConfidence.NEEDS_REVIEW
      ).length;

      // Le scan de fond avance table par table : il n'annonce que ce qu'il
      // trouve, sinon la création d'un job enchaînerait un toast par table.
      if (scope === 'new' && confirmed === 0 && toReview === 0) {
        return;
      }
      if (confirmed === 0 && toReview === 0) {
        // Rien trouvé ne vaut que pour ce qui a été analysé.
        if (notAnalyzed === 0 && failed.length === 0) {
          toast.success(tScan('nothingFound'));
        }
      } else {
        const parts: string[] = [];
        if (confirmed > 0) {
          parts.push(
            tScan('confirmed', { count: confirmed }) +
              (applied > 0 ? tScan('applied', { count: applied }) : '')
          );
        }
        if (toReview > 0) {
          parts.push(tScan('toReview', { count: toReview }));
        }
        toast.success(parts.join(' · '));
      }
    } catch (e) {
      toast.error(
        tScan('failed', {
          error: e instanceof Error ? e.message : tScan('unknownError'),
        })
      );
    } finally {
      setIsReadingKeptScans(false);
      setIsScanningPii(false);
    }
  };

  // Auto-application des suggestions par NOM au chargement. Le garde
  // « passthrough uniquement » rend l'opération idempotente (pas de boucle).
  //
  // Réservée à la CRÉATION d'un job (applyPiiOnLoad) : sur un job existant, une
  // colonne laissée en Passthrough est un choix de l'utilisateur, et le simple
  // fait d'ouvrir l'écran Source pour changer autre chose la remplaçait par un
  // générateur, formulaire marqué modifié, sans rien annoncer.
  //
  // data.length est une dépendance indispensable : à la création, les tables sont
  // ajoutées après le montage, sans que constraintHandler change. Sans elle,
  // l'effet ne se rejouait jamais sur les colonnes ajoutées — les colonnes
  // reconnues par leur nom (LIB_NOM_CLIENT, LIB_VILLE_CLIENT…) restaient en
  // Passthrough avec un badge rouge, alors que celles prouvées par clé de contrôle
  // étaient bien traitées, puisque leur application suit le scan de contenu.
  useEffect(() => {
    if (!applyPiiOnLoad || !sourceConnectionId || data.length === 0) {
      return;
    }
    applyNamePiiSuggestions();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [applyPiiOnLoad, constraintHandler, sourceConnectionId, data.length]);

  // Scan de contenu en tâche de fond : sans lui, l'écran affiche un état partiel
  // (seules les colonnes reconnues par leur nom sont qualifiées) jusqu'à ce que
  // l'utilisateur pense à cliquer sur le bouton. Il ne remplace jamais un
  // transformer déjà choisi — cf. la garde « passthrough uniquement » dans
  // applyContentPiiSuggestions — et n'en applique aucun sur un job existant.
  //
  // Il reprend à chaque table ajoutée : onScanContent('new') n'analyse que celles
  // qu'il n'a pas encore vues, et ne fait rien quand il n'en reste aucune.
  //
  // Le scan est la fonctionnalité pii_detection de la licence. Personne ne l'a
  // demandé : sans elle il n'est pas lancé, plutôt que de laisser l'API refuser
  // chaque table et l'écran annoncer « N table(s) not scanned » sans dire pourquoi.
  // Il attend que la licence soit lue, pour ne pas partir avant de le savoir.
  useEffect(() => {
    if (
      !sourceConnectionId ||
      data.length === 0 ||
      isScanningPii ||
      isReadingKeptScans
    ) {
      return;
    }
    if (isLicenseLoading || !isPiiDetectionAllowed) {
      return;
    }
    void onScanContent('new');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    sourceConnectionId,
    data.length,
    isScanningPii,
    isReadingKeptScans,
    isLicenseLoading,
    isPiiDetectionAllowed,
  ]);

  // L'analyse la plus ancienne parmi les tables affichées : ce que l'écran montre
  // peut dater d'elle, et le bouton la relance.
  const lastScannedAt = useMemo(() => {
    const tables = new Set(data.map((d) => `${d.schema}.${d.table}`));
    return oldestScan([...tables].map((key) => scanDates[key]));
  }, [data, scanDates]);
  const hasUnverifiedScans = useMemo(
    () => data.some((d) => unverifiedTables.has(`${d.schema}.${d.table}`)),
    [data, unverifiedTables]
  );

  const piiScanProps = {
    showPiiScan: !!sourceConnectionId,
    onScanContent: () => onScanContent('all'),
    isScanningPii,
    // Propagé jusqu'aux cellules (via meta) pour l'aperçu des valeurs.
    sourceConnectionId,
  };
  // --------------------------------------------------------------------------

  const tableData = useMemo((): JobMappingRow[] => {
    return data.map((d): JobMappingRow => {
      const colKey = {
        schema: d.schema,
        table: d.table,
        column: d.column,
      };
      const isPrimaryKey = constraintHandler.getIsPrimaryKey(colKey);
      const [isForeignKey, fkCols] = constraintHandler.getIsForeignKey(colKey);
      const [isVirtualForeignKey, vfkCols] =
        constraintHandler.getIsVirtualForeignKey(colKey);
      const isUnique = constraintHandler.getIsUniqueConstraint(colKey);

      const constraintPieces: string[] = [];
      if (isPrimaryKey) {
        constraintPieces.push(tConstraints('primaryKey'));
      }
      if (isForeignKey) {
        fkCols.forEach((col) =>
          constraintPieces.push(tConstraints('foreignKey', { column: col }))
        );
      }
      if (isVirtualForeignKey) {
        vfkCols.forEach((col) =>
          constraintPieces.push(
            tConstraints('virtualForeignKey', { column: col })
          )
        );
      }
      if (isUnique) {
        constraintPieces.push(tConstraints('unique'));
      }
      const constraints = constraintPieces.join('\n');

      const generatedType = constraintHandler.getGeneratedType(colKey);
      const identityType = constraintHandler.getIdentityType(colKey);

      const attributePieces: string[] = [];
      if (generatedType) {
        attributePieces.push(getGeneratedStatement(generatedType));
      } else if (identityType) {
        attributePieces.push(getIdentityStatement(identityType));
      }
      attributePieces.push(
        constraintHandler.getIsNullable(colKey)
          ? tConstraints('nullable')
          : tConstraints('notNullable')
      );
      const attributes = attributePieces.join('\n');

      return {
        schema: d.schema,
        table: d.table,
        column: d.column,
        dataType: handleDataTypeBadge(constraintHandler.getDataType(colKey)),
        attributes: {
          value: attributes,
          generatedType: generatedType,
          identityType: identityType,
        },
        constraints: {
          value: constraints,
          foreignKey: [isForeignKey, fkCols],
          virtualForeignKey: [isVirtualForeignKey, vfkCols],
          isPrimaryKey: isPrimaryKey,
          isUnique: isUnique,
        },
        isNullable: constraintHandler.getIsNullable(colKey),
        transformer: d.transformer,
        ...(() => {
          const pii = resolvePii(colKey);
          return {
            isSensitive: pii.isSensitive,
            dataCategory: pii.dataCategory,
            suggestedTransformerSource: pii.suggestedTransformerSource,
            piiConfidence: pii.confidence,
            piiDetectionMethod: pii.method,
            piiEvidence: pii.evidence,
            contentNotAnalyzed: pii.contentNotAnalyzed,
          };
        })(),
      };
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, constraintHandler, contentPii, notScannedTables, tConstraints]);

  function getColumnDecision(index: number): ColumnDecisionTarget | undefined {
    const row = tableData[index];
    if (!row) {
      return undefined;
    }
    const constraints = row.constraints.value
      .split('\n')
      .filter(Boolean)
      .join(' · ');
    return {
      schema: row.schema,
      table: row.table,
      column: row.column,
      dataType: row.dataType,
      transformer: row.transformer,
      isSensitive: row.isSensitive,
      dataCategory: row.dataCategory,
      constraints: constraints || undefined,
      isUnique: row.constraints.isPrimaryKey || row.constraints.isUnique,
      rowColumns: tableData
        .filter(
          (other) =>
            other.schema === row.schema &&
            other.table === row.table &&
            other.column !== row.column
        )
        .map((other) => ({
          column: other.column,
          dataType: other.dataType,
          transformerName: other.transformer.config.case
            ? (getTransformerFromFieldValue(other.transformer)?.name ?? '')
            : '',
          config: other.transformer.config.case
            ? convertJobMappingTransformerFormToJobMappingTransformer(
                other.transformer
              ).config
            : undefined,
        })),
      isUniqueAlone: constraintHandler.getIsUniqueAlone({
        schema: row.schema,
        table: row.table,
        column: row.column,
      }),
    };
  }

  const virtualForeignKeyColumns = useMemo(() => {
    return getVirtualForeignKeysColumns({ removeVirtualForeignKey, t: tVfk });
  }, [removeVirtualForeignKey, tVfk]);

  // it is imperative that this is stable to not cause infinite re-renders of the listbox(s)
  const dualListBoxOpts = useMemo(
    () => getDualListBoxOptions(new Set(Object.keys(schema)), data),
    [schema, data]
  );

  const columnCounts = useMemo(
    () =>
      Object.fromEntries(
        Object.entries(schema).map(([key, resp]) => [key, resp.schemas.length])
      ),
    [schema]
  );

  const { onClick: onExportMappingsClick } = useOnExportMappings<JobMappingRow>(
    {
      jobMappings: data,
    }
  );

  if (!data) {
    return <SkeletonTable />;
  }

  // A job that reads a source gets the mapping drawn table by table; the jobs that
  // generate their data keep the flat list of columns.
  const mapping =
    jobType === 'sync' ? (
      <MappingExplorer
        rows={tableData}
        onTransformerUpdate={onTransformerUpdate}
        getAvailableTransformers={getAvailableTransformers}
        getTransformerFromField={getTransformerFromField}
        getTransformerFromFieldValue={getTransformerFromFieldValue}
        getAvailableTransformersForBulk={getAvailableTransformersForBulk}
        onTransformerBulkUpdate={onTransformerBulkUpdate}
        getColumnDecision={getColumnDecision}
        onApplyDefaultClick={onApplyDefaultClick}
        planSuggestions={planSuggestions}
        onApplySuggestions={applySuggestions}
        onExport={(indices, shouldFormat) =>
          onExportMappingsClick(
            indices.map(
              (index) => ({ index }) as Row<AppTableFeatures, JobMappingRow>
            ),
            shouldFormat
          )
        }
        onImport={onImportMappingsClick}
        hasMissingSourceColumnMappings={hasMissingSourceColumnMappings}
        onRemoveMissingSourceColumnMappings={
          onRemoveMissingSourceColumnMappings
        }
        {...piiScanProps}
        lastScannedAt={lastScannedAt}
        hasUnverifiedScans={hasUnverifiedScans}
      />
    ) : (
      <JobMappingTable
        data={tableData}
        columns={SQL_COLUMNS}
        displayApplyDefaultTransformersButton={false}
        onTransformerUpdate={onTransformerUpdate}
        getAvailableTransformers={getAvailableTransformers}
        getTransformerFromField={getTransformerFromField}
        onExportMappingsClick={onExportMappingsClick}
        onImportMappingsClick={onImportMappingsClick}
        isApplyDefaultTransformerButtonDisabled={data.length === 0}
        getAvalableTransformersForBulk={getAvailableTransformersForBulk}
        getTransformerFromFieldValue={getTransformerFromFieldValue}
        onTransformerBulkUpdate={onTransformerBulkUpdate}
        onApplyDefaultClick={onApplyDefaultClick}
        onDeleteRow={() => console.warn('on delete row is not implemented')}
        onDuplicateRow={() =>
          console.warn('on duplicate row is not implemented')
        }
        canRenameColumn={() => false}
        onRowUpdate={() => console.warn('onRowUpdate is not implemented')}
        getAvailableCollectionsByRow={() => {
          console.warn('getAvailableCollections is not implemented');
          return [];
        }}
        hasMissingSourceColumnMappings={hasMissingSourceColumnMappings}
        onRemoveMissingSourceColumnMappings={
          onRemoveMissingSourceColumnMappings
        }
        getColumnDecision={getColumnDecision}
        {...piiScanProps}
      />
    );

  return (
    <div className="flex flex-col gap-6">
      <MappingScopeBar
        options={dualListBoxOpts}
        selected={selectedTables}
        onChange={onSelectedTableToggle}
        mode={jobType === 'generate' ? 'single' : 'many'}
        columnCount={data.length}
        columnCounts={columnCounts}
        formErrors={formErrors}
        isValidating={isJobMappingsValidating}
        onValidate={onValidate}
      />

      {virtualForeignKeys && addVirtualForeignKey ? (
        <Tabs defaultValue="mappings">
          <TabsList>
            <TabsTrigger value="mappings">{t('tabs.mapping')}</TabsTrigger>
            <TabsTrigger value="virtualforeignkeys">
              {t('tabs.virtualForeignKeys')}
            </TabsTrigger>
          </TabsList>
          <TabsContent value="mappings" className="pt-4">
            {mapping}
          </TabsContent>
          <TabsContent value="virtualforeignkeys">
            <div className="flex flex-col gap-6 pt-4">
              <VirtualForeignKeyForm
                schema={schema}
                constraintHandler={constraintHandler}
                selectedTables={selectedTables}
                addVirtualForeignKey={addVirtualForeignKey}
              />
              <VirtualFkPageTable
                columns={virtualForeignKeyColumns}
                data={virtualForeignKeys}
              />
            </div>
          </TabsContent>
        </Tabs>
      ) : (
        mapping
      )}
    </div>
  );
}

function getDualListBoxOptions(
  tables: Set<string>,
  jobmappings: JobMappingFormValues[]
): Option[] {
  jobmappings.forEach((jm) => tables.add(`${jm.schema}.${jm.table}`));
  return Array.from(tables).map((table): Option => ({ value: table }));
}

function extractAllFormErrors(
  errors: FieldErrors<SchemaFormValues | SingleTableSchemaFormValues>,
  values: JobMappingFormValues[],
  path = ''
): FormError[] {
  let messages: FormError[] = [];

  for (const key in errors) {
    let newPath = path;

    if (!isNaN(Number(key))) {
      const index = Number(key);
      if (index < values.length) {
        const value = values[index];
        const column = `${value.schema}.${value.table}.${value.column}`;
        newPath = path ? `${path}.${column}` : column;
      }
    }
    const error = (errors as any)[key as unknown as any] as any; // eslint-disable-line @typescript-eslint/no-explicit-any

    if (!error) {
      continue;
    }
    if (error.message) {
      messages.push({
        path: newPath,
        message: error.message,
        type: error.type,
        level: 'error',
      });
    } else {
      messages = messages.concat(extractAllFormErrors(error, values, newPath));
    }
  }
  return messages;
}

export function getAllFormErrors(
  formErrors: FieldErrors<SchemaFormValues | SingleTableSchemaFormValues>,
  values: JobMappingFormValues[],
  validationErrors: ValidateJobMappingsResponse | undefined
): FormError[] {
  let messages: FormError[] = [];
  const formErr = extractAllFormErrors(formErrors, values);
  if (!validationErrors) {
    return formErr;
  }
  const colErr = validationErrors.columnErrors.map((e) => {
    return {
      path: `${e.schema}.${e.table}.${e.column}`,
      message: e.errorReports.map((r) => r.message).join('. '),
      level: 'error' as ErrorLevel,
    };
  });
  // A table the job cannot copy at all, such as one outside the database its source
  // connection is limited to.
  const tableErr = validationErrors.tableErrors.map((e) => {
    return {
      path: `${e.schema}.${e.table}`,
      message: e.errorReports.map((r) => r.message).join('. '),
      level: 'error' as ErrorLevel,
    };
  });
  const colWarnings = validationErrors.columnWarnings.map((e) => {
    return {
      path: `${e.schema}.${e.table}.${e.column}`,
      message: e.warningReports.map((w) => w.message).join('. '),
      level: 'warning' as ErrorLevel,
    };
  });
  const dbErr = validationErrors.databaseErrors?.errorReports.map((e) => {
    return {
      path: '',
      message: e.message,
      level: 'error' as ErrorLevel,
    };
  });
  messages = messages.concat(tableErr, colErr, formErr, colWarnings);
  if (dbErr) {
    messages = messages.concat(dbErr);
  }

  return messages;
}
