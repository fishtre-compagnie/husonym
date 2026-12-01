'use client';
import ButtonText from '@/components/ButtonText';
import { PageBody, PageHeader, Panel } from '@/components/ds';
import { useAccount } from '@/components/providers/account-provider';
import SkeletonTable from '@/components/skeleton/SkeletonTable';
import { Button } from '@/components/ui/button';
import { useQuery } from '@connectrpc/connect-query';
import { TransformersService } from '@husonym/sdk';
import { PlusIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { ReactElement, useMemo, useState } from 'react';
import CatalogueGrid from './components/catalogue/CatalogueGrid';
import CatalogueList from './components/catalogue/CatalogueList';
import CreateTransformerDialog from './components/catalogue/CreateTransformerDialog';
import DeleteTransformerDialog from './components/catalogue/DeleteTransformerDialog';
import FilterBar, { CatalogueView } from './components/catalogue/FilterBar';
import { buildCatalogue, Filters, passes } from './components/catalogue/model';
import UsagePanel from './components/catalogue/UsagePanel';

export default function Transformers(): ReactElement {
  const t = useTranslations('connections.transformers');
  const { account } = useAccount();
  const [createOpen, setCreateOpen] = useState(false);
  return (
    <PageBody className="transformer-page">
      <PageHeader
        title={t('list.title')}
        description={t('list.description')}
        actions={
          <Button onClick={() => setCreateOpen(true)}>
            <ButtonText leftIcon={<PlusIcon />} text={t('create.button')} />
          </Button>
        }
      />
      <Catalogue />
      <CreateTransformerDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        accountName={account?.name ?? ''}
      />
    </PageBody>
  );
}

// Where the choice between the grid and the list is kept, in this browser.
const VIEW_STORAGE_KEY = 'husonym.transformers.view';

function readStoredView(): CatalogueView {
  if (typeof window === 'undefined') {
    return 'grid';
  }
  try {
    return window.localStorage.getItem(VIEW_STORAGE_KEY) === 'list'
      ? 'list'
      : 'grid';
  } catch {
    // Storage unavailable (private window, blocked site data): the grid.
    return 'grid';
  }
}

function storeView(view: CatalogueView): void {
  try {
    window.localStorage.setItem(VIEW_STORAGE_KEY, view);
  } catch {
    // Storage unavailable: the choice lasts as long as the page.
  }
}

function Catalogue(): ReactElement {
  const t = useTranslations('connections.transformers');
  const { account } = useAccount();
  const accountId = account?.id ?? '';
  const { data: systemData, isLoading: systemLoading } = useQuery(
    TransformersService.method.getSystemTransformers
  );
  const {
    data: udtData,
    isLoading: udtLoading,
    refetch: refetchUdts,
  } = useQuery(
    TransformersService.method.getUserDefinedTransformers,
    { accountId },
    { enabled: !!accountId }
  );
  const {
    data: usageData,
    isLoading: usageLoading,
    error: usageError,
    refetch: refetchUsage,
  } = useQuery(
    TransformersService.method.getTransformerUsage,
    { accountId },
    { enabled: !!accountId }
  );

  const items = useMemo(
    () =>
      buildCatalogue(
        systemData?.transformers ?? [],
        udtData?.transformers ?? [],
        usageData?.usages ?? []
      ),
    [systemData, udtData, usageData]
  );

  const [query, setQuery] = useState('');
  const [filters, setFilters] = useState<Filters>({});
  // Read once on the client; the server renders the skeleton, which no view changes.
  const [view, setView] = useState<CatalogueView>(readStoredView);
  const [usageKey, setUsageKey] = useState<string>();
  const [deleteKey, setDeleteKey] = useState<string>();

  const shown = useMemo(
    () => items.filter((item) => passes(item, query, filters)),
    [items, query, filters]
  );

  if (systemLoading || udtLoading || usageLoading || !accountId) {
    return <SkeletonTable />;
  }

  const accountName = account?.name ?? '';
  const openUsage = (item: { key: string }) => setUsageKey(item.key);
  const askDelete = (item: { key: string }) => setDeleteKey(item.key);

  return (
    <div className="flex flex-col gap-4">
      <FilterBar
        items={items}
        query={query}
        onQueryChange={setQuery}
        filters={filters}
        onFiltersChange={setFilters}
        resultCount={shown.length}
        view={view}
        onViewChange={(next) => {
          setView(next);
          storeView(next);
        }}
      />
      {usageError && (
        <p className="m-0 text-sm text-danger-fg">{t('usage.loadError')}</p>
      )}
      {shown.length === 0 ? (
        <Panel className="px-5 py-10 text-center text-sm text-muted-foreground">
          {t('catalogue.empty')}
        </Panel>
      ) : view === 'list' ? (
        <CatalogueList
          items={shown}
          accountName={accountName}
          onOpenUsage={openUsage}
          onDelete={askDelete}
        />
      ) : (
        <CatalogueGrid
          items={shown}
          accountName={accountName}
          onOpenUsage={openUsage}
          onDelete={askDelete}
        />
      )}
      <UsagePanel
        item={items.find((i) => i.key === usageKey)}
        accountName={accountName}
        onClose={() => setUsageKey(undefined)}
      />
      <DeleteTransformerDialog
        item={items.find((i) => i.key === deleteKey)}
        onClose={() => setDeleteKey(undefined)}
        onDeleted={() => {
          refetchUdts();
          refetchUsage();
        }}
      />
    </div>
  );
}
