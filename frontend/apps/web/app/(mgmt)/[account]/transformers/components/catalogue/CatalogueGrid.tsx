'use client';
import { useTranslations } from 'next-intl';
import { ReactElement } from 'react';
import {
  Guarantees,
  isOwnControl,
  ItemActions,
  itemLinks,
  KindPill,
  Language,
  Produces,
  Tag,
} from './ItemParts';
import { CatalogueItem, columnCount } from './model';

interface Props {
  items: CatalogueItem[];
  accountName: string;
  onOpenUsage(item: CatalogueItem): void;
  onDelete(item: CatalogueItem): void;
}

/** The transformers as cards. A click on a card, off its buttons, shows its jobs. */
export default function CatalogueGrid(props: Props): ReactElement {
  const { items, accountName, onOpenUsage, onDelete } = props;
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-3">
      {items.map((item) => (
        <TransformerCard
          key={item.key}
          item={item}
          accountName={accountName}
          onOpenUsage={onOpenUsage}
          onDelete={onDelete}
        />
      ))}
    </div>
  );
}

function TransformerCard(props: {
  item: CatalogueItem;
  accountName: string;
  onOpenUsage(item: CatalogueItem): void;
  onDelete(item: CatalogueItem): void;
}): ReactElement {
  const { item, accountName, onOpenUsage, onDelete } = props;
  const t = useTranslations('connections.transformers.catalogue');
  const jobs = item.usage;
  return (
    <article
      className="group flex cursor-pointer flex-col gap-2.5 rounded-2xl border border-line-soft bg-card px-4 py-3.5 transition-colors hover:border-primary hover:bg-brand-soft"
      onClick={(e) => {
        if (!isOwnControl(e.target)) {
          onOpenUsage(item);
        }
      }}
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <h3 className="m-0 min-w-0 break-words text-sm font-medium text-hi">
          {item.name}
        </h3>
        <KindPill item={item} />
      </div>
      {item.description && (
        <p className="m-0 line-clamp-3 text-[13px] text-muted-foreground">
          {item.description}
        </p>
      )}
      <dl className="m-0 grid grid-cols-[auto_1fr] items-baseline gap-x-3 gap-y-1.5 text-[13px]">
        <dt className="text-muted-foreground">{t('produces')}</dt>
        <dd className="m-0">
          <Produces item={item} />
        </dd>
        <dt className="text-muted-foreground">{t('language')}</dt>
        <dd className="m-0">
          <Language item={item} />
        </dd>
        <dt className="text-muted-foreground">{t('guarantees')}</dt>
        <dd className="m-0">
          <Guarantees item={item} />
        </dd>
        {item.baseName && (
          <>
            <dt className="text-muted-foreground">{t('basedOn')}</dt>
            <dd className="m-0">{item.baseName}</dd>
          </>
        )}
        {item.labels.length > 0 && (
          <>
            <dt className="text-muted-foreground">{t('labels')}</dt>
            <dd className="m-0 flex flex-wrap gap-1">
              {item.labels.map((label) => (
                <Tag key={label} className="text-link">
                  {label}
                </Tag>
              ))}
            </dd>
          </>
        )}
      </dl>
      <button
        type="button"
        onClick={() => onOpenUsage(item)}
        className="flex cursor-pointer flex-col gap-1.5 border-0 border-t border-line-soft bg-transparent pt-2.5 text-left text-[13px] group-hover:border-primary/30"
      >
        <span className="flex w-full items-baseline gap-2">
          <span
            className={
              jobs.length ? 'text-foreground' : 'text-muted-foreground'
            }
          >
            {jobs.length
              ? t.rich('usedIn', {
                  jobs: jobs.length,
                  columns: columnCount(jobs),
                  b: (chunks) => <b className="font-semibold">{chunks}</b>,
                })
              : t('usedInNone')}
          </span>
          <span
            aria-hidden
            className="ml-auto whitespace-nowrap text-[12.5px] font-medium text-link opacity-0 transition-opacity group-hover:opacity-100 [@media(hover:none)]:opacity-100"
          >
            {t('seeJobs')}
          </span>
        </span>
        {jobs.length > 0 && (
          <span className="flex flex-wrap gap-1">
            {jobs.slice(0, 3).map((job) => (
              <Tag key={job.jobId} className="font-mono">
                {job.jobName}
              </Tag>
            ))}
            {jobs.length > 3 && (
              <Tag>{t('moreJobs', { count: jobs.length - 3 })}</Tag>
            )}
          </span>
        )}
      </button>
      <div className="mt-auto flex gap-1.5 border-t border-line-soft pt-2.5 group-hover:border-primary/30">
        <ItemActions
          item={item}
          links={itemLinks(item, accountName)}
          onDelete={onDelete}
          variant="text"
        />
      </div>
    </article>
  );
}
