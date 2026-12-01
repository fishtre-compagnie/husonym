'use client';
import { Panel } from '@/components/ds';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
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
} from './ItemParts';
import { CatalogueItem, columnCount } from './model';

interface Props {
  items: CatalogueItem[];
  accountName: string;
  onOpenUsage(item: CatalogueItem): void;
  onDelete(item: CatalogueItem): void;
}

/**
 * The transformers as a table. A click on a row, off its buttons, or Enter on a focused
 * row shows its jobs.
 */
export default function CatalogueList(props: Props): ReactElement {
  const { items, accountName, onOpenUsage, onDelete } = props;
  const t = useTranslations('connections.transformers.catalogue');
  return (
    <Panel>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="pl-4">{t('columns.transformer')}</TableHead>
            <TableHead>{t('columns.kind')}</TableHead>
            <TableHead>{t('columns.produces')}</TableHead>
            <TableHead>{t('columns.language')}</TableHead>
            <TableHead>{t('columns.guarantees')}</TableHead>
            <TableHead>{t('columns.usage')}</TableHead>
            <TableHead>
              <span className="sr-only">{t('columns.actions')}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((item) => {
            const jobs = item.usage;
            return (
              <TableRow
                key={item.key}
                tabIndex={0}
                aria-label={t('rowLabel', { name: item.name })}
                className="group cursor-pointer hover:bg-brand-soft hover:shadow-[inset_3px_0_0_var(--primary)] focus-visible:bg-brand-soft focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-link"
                onClick={(e) => {
                  if (!isOwnControl(e.target)) {
                    onOpenUsage(item);
                  }
                }}
                onKeyDown={(e) => {
                  if (
                    e.target === e.currentTarget &&
                    (e.key === 'Enter' || e.key === ' ')
                  ) {
                    e.preventDefault();
                    onOpenUsage(item);
                  }
                }}
              >
                <TableCell className="max-w-[360px] py-2.5 pl-4">
                  <div className="font-medium text-hi">{item.name}</div>
                  {item.description && (
                    <div className="truncate text-[13px] text-muted-foreground">
                      {item.description}
                    </div>
                  )}
                </TableCell>
                <TableCell>
                  <KindPill item={item} />
                </TableCell>
                <TableCell>
                  <Produces item={item} max={2} />
                </TableCell>
                <TableCell>
                  <Language item={item} short />
                </TableCell>
                <TableCell>
                  <Guarantees item={item} max={2} />
                </TableCell>
                <TableCell className="whitespace-nowrap text-[13px]">
                  {jobs.length ? (
                    <>
                      <b className="font-semibold">
                        {t('usageJobs', { count: jobs.length })}
                      </b>
                      <span className="text-muted-foreground">
                        {t('usageColumns', { count: columnCount(jobs) })}
                      </span>
                    </>
                  ) : (
                    <span className="text-muted-foreground">
                      {t('usageNone')}
                    </span>
                  )}
                  <span
                    aria-hidden
                    className="ml-2 text-[12.5px] font-medium text-link opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100"
                  >
                    {t('seeJobs')}
                  </span>
                </TableCell>
                <TableCell className="whitespace-nowrap pr-3 text-right">
                  <ItemActions
                    item={item}
                    links={itemLinks(item, accountName)}
                    onDelete={onDelete}
                    variant="icon"
                  />
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </Panel>
  );
}
