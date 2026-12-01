'use client';
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Cross2Icon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import NextLink from 'next/link';
import { ReactElement, useState } from 'react';
import { Tag } from './ItemParts';
import { CatalogueItem, columnCount } from './model';

interface Props {
  item: CatalogueItem | undefined;
  accountName: string;
  onClose(): void;
}

/** The jobs that use a transformer, each a link to its mapping. */
export default function UsagePanel(props: Props): ReactElement {
  const { accountName, onClose } = props;
  const t = useTranslations('connections.transformers.usage');
  // The panel keeps showing its transformer while it slides out.
  const [shown, setShown] = useState(props.item);
  if (props.item && props.item !== shown) {
    setShown(props.item);
  }
  const item = props.item ?? shown;
  const jobs = item?.usage ?? [];
  return (
    <Sheet open={!!props.item} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="flex w-full flex-col gap-0 p-0 sm:max-w-md">
        <SheetHeader className="flex-row items-start justify-between gap-3 space-y-0 border-b border-line-soft px-5 py-4">
          <div className="min-w-0">
            <SheetTitle className="break-words text-base">
              {item?.name}
            </SheetTitle>
            <SheetDescription className="text-[13px]">
              {jobs.length
                ? t('summary', {
                    jobs: jobs.length,
                    columns: columnCount(jobs),
                  })
                : t('none')}
            </SheetDescription>
          </div>
          <SheetClose
            aria-label={t('close')}
            className="grid size-8 shrink-0 cursor-pointer place-items-center rounded-lg text-muted-foreground transition-colors hover:bg-hover hover:text-foreground"
          >
            <Cross2Icon className="h-4 w-4" />
          </SheetClose>
        </SheetHeader>
        <div className="flex flex-1 flex-col gap-2.5 overflow-y-auto p-5">
          {jobs.length === 0 && (
            <p className="m-0 text-sm text-muted-foreground">{t('empty')}</p>
          )}
          {jobs.map((job) => (
            <NextLink
              key={job.jobId}
              href={`/${accountName}/jobs/${job.jobId}/mapping`}
              aria-label={t('openMappingOf', { name: job.jobName })}
              className="group relative flex flex-col gap-2 rounded-xl border border-line-soft px-3 py-2.5 text-foreground no-underline transition-colors hover:border-primary hover:bg-brand-soft focus-visible:border-primary focus-visible:bg-brand-soft focus-visible:outline-none"
            >
              <span className="flex min-w-0 flex-wrap items-center gap-2 text-[13.5px]">
                <span className="min-w-0 truncate font-mono">
                  {job.jobName}
                </span>
                <span className="whitespace-nowrap text-muted-foreground">
                  {t('columns', { count: job.columns.length })}
                </span>
                <span
                  aria-hidden
                  className="ml-auto whitespace-nowrap text-[13px] font-medium text-link opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100 [@media(hover:none)]:opacity-100"
                >
                  {t('openMapping')}
                </span>
              </span>
              <span className="flex flex-wrap gap-1">
                {job.columns.map((c) => {
                  const ref = [c.schema, c.table, c.column]
                    .filter(Boolean)
                    .join('.');
                  return (
                    <Tag key={ref} className="font-mono">
                      {ref}
                    </Tag>
                  );
                })}
              </span>
            </NextLink>
          ))}
        </div>
      </SheetContent>
    </Sheet>
  );
}
