'use client';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip';
import { useAccountAiProvider } from '@/libs/hooks/useAccountAiProvider';
import { cn } from '@/libs/utils';
import { MagicWandIcon, MixerHorizontalIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { ComponentPropsWithRef, ReactElement, ReactNode } from 'react';

interface Props {
  open: boolean;
  onOpenChange(open: boolean): void;
  accountName: string;
}

/**
 * The first step of creating a transformer: describe it to the AI, or start from an
 * existing transformer. The AI needs the account's provider; without one its choice
 * stays visible, unavailable, and says why.
 */
export default function CreateTransformerDialog(props: Props): ReactElement {
  const { open, onOpenChange, accountName } = props;
  const t = useTranslations('connections.transformers.create');
  const router = useRouter();
  const ai = useAccountAiProvider();
  const aiAvailable = ai.isConfigured;

  const aiChoice = (
    <Choice
      icon={<MagicWandIcon className="h-5 w-5" />}
      title={t('aiTitle')}
      description={t('aiDescription')}
      disabled={!aiAvailable}
      onSelect={() => {
        // Lot 4: the describe step opens here once the account has a provider.
      }}
    />
  );

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <p className="m-0 text-xs uppercase tracking-[0.08em] text-muted-foreground">
            {t('step')}
          </p>
          <DialogTitle className="font-display text-xl">
            {t('title')}
          </DialogTitle>
          <DialogDescription className="sr-only">{t('step')}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3 sm:grid-cols-2">
          {aiAvailable ? (
            aiChoice
          ) : (
            <TooltipProvider delayDuration={100}>
              <Tooltip>
                <TooltipTrigger asChild>{aiChoice}</TooltipTrigger>
                <TooltipContent>{t('aiNotConfigured')}</TooltipContent>
              </Tooltip>
            </TooltipProvider>
          )}
          <Choice
            icon={<MixerHorizontalIcon className="h-5 w-5" />}
            title={t('manualTitle')}
            description={t('manualDescription')}
            onSelect={() => {
              onOpenChange(false);
              router.push(`/${accountName}/new/transformer`);
            }}
          />
        </div>
        <div className="flex justify-end">
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('cancel')}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

interface ChoiceProps {
  icon: ReactNode;
  title: string;
  description: string;
  disabled?: boolean;
  onSelect(): void;
}

/**
 * A choice of the dialog. Unavailable, it stays focusable (aria-disabled, not disabled),
 * so its tooltip still says why.
 */
function Choice(
  props: ChoiceProps & Omit<ComponentPropsWithRef<'button'>, 'onSelect'>
): ReactElement {
  const { icon, title, description, disabled, onSelect, className, ...rest } =
    props;
  return (
    <button
      type="button"
      {...rest}
      aria-disabled={disabled || undefined}
      onClick={(e) => {
        rest.onClick?.(e);
        if (!disabled) {
          onSelect();
        }
      }}
      className={cn(
        'flex flex-col items-start gap-2 rounded-2xl border border-line-soft bg-card p-4 text-left transition-colors',
        disabled
          ? 'cursor-not-allowed opacity-60'
          : 'cursor-pointer hover:border-primary hover:bg-brand-soft',
        className
      )}
    >
      <span className="grid size-9 place-items-center rounded-xl bg-brand-soft text-link">
        {icon}
      </span>
      <b className="text-sm font-semibold text-hi">{title}</b>
      <span className="text-[13px] text-muted-foreground">{description}</span>
    </button>
  );
}
