'use client';
import ButtonText from '@/components/ButtonText';
import Spinner from '@/components/Spinner';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { getErrorMessage } from '@/util/util';
import { useMutation } from '@connectrpc/connect-query';
import { TransformersService } from '@husonym/sdk';
import { TrashIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { ReactElement, useState } from 'react';
import { toast } from 'sonner';
import { CatalogueItem } from './model';

interface Props {
  item: CatalogueItem | undefined;
  onClose(): void;
  onDeleted(item: CatalogueItem): void;
}

/** Asks before deleting a user-defined transformer, naming the jobs and columns using it. */
export default function DeleteTransformerDialog(props: Props): ReactElement {
  const { onClose, onDeleted } = props;
  const t = useTranslations('connections.transformers.deleteDialog');
  const [deleting, setDeleting] = useState(false);
  const { mutateAsync } = useMutation(
    TransformersService.method.deleteUserDefinedTransformer
  );
  // The dialog keeps showing its transformer while it fades out.
  const [shown, setShown] = useState(props.item);
  if (props.item && props.item !== shown) {
    setShown(props.item);
  }
  const item = props.item ?? shown;
  const jobs = item?.usage ?? [];

  async function onConfirm(): Promise<void> {
    if (!item || deleting) {
      return;
    }
    setDeleting(true);
    try {
      await mutateAsync({ transformerId: item.udtId });
      toast.success(t('deleted', { name: item.name }));
      onDeleted(item);
      onClose();
    } catch (err) {
      toast.error(t('error'), { description: getErrorMessage(err) });
    } finally {
      setDeleting(false);
    }
  }

  return (
    <AlertDialog
      open={!!props.item}
      onOpenChange={(open) => !open && !deleting && onClose()}
    >
      <AlertDialogContent>
        <AlertDialogHeader className="gap-2">
          <AlertDialogTitle className="text-xl">
            {t('title', { name: item?.name ?? '' })}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {jobs.length ? t('usedInHint') : t('notUsed')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {jobs.length > 0 && (
          <div className="rounded-xl border border-warn-line bg-warn-soft px-4 py-3 text-sm">
            <p className="m-0 font-semibold text-warn-fg">
              {t('usedIn', { count: jobs.length })}
            </p>
            <ul className="m-0 mt-2 flex max-h-60 list-none flex-col gap-1.5 overflow-y-auto p-0">
              {jobs.map((job) => (
                <li key={job.jobId}>
                  <span className="font-mono">{job.jobName}</span>{' '}
                  <span className="text-muted-foreground">
                    ({t('jobColumns', { count: job.columns.length })})
                  </span>
                  <span className="mt-0.5 block break-words font-mono text-xs text-muted-foreground">
                    {job.columns
                      .map((c) =>
                        [c.schema, c.table, c.column].filter(Boolean).join('.')
                      )
                      .join(', ')}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        )}
        <AlertDialogFooter className="mt-2 flex w-full sm:justify-between">
          <AlertDialogCancel disabled={deleting}>
            {t('cancel')}
          </AlertDialogCancel>
          <Button
            type="button"
            variant="destructive"
            onClick={onConfirm}
            disabled={deleting}
          >
            <ButtonText
              leftIcon={deleting ? <Spinner /> : <TrashIcon />}
              text={t('confirm')}
            />
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
