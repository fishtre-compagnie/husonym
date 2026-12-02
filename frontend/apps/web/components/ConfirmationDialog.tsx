import { cn } from '@/libs/utils';
import { AlertDialogTitle } from '@radix-ui/react-alert-dialog';
import { ReactElement, ReactNode, useState, type JSX } from 'react';
import ButtonText from './ButtonText';
import Spinner from './Spinner';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTrigger,
} from './ui/alert-dialog';
import { Button, ButtonProps, buttonVariants } from './ui/button';
import { useTranslations } from 'next-intl';

export interface Props {
  // What opens the dialog; null for none, when the dialog is opened from elsewhere (a menu)
  // through open and onOpenChange.
  trigger?: ReactNode | null;
  headerText?: string;
  description?: string;
  body?: JSX.Element;
  buttonText?: string;
  buttonVariant?: ButtonProps['variant'] | null | undefined;
  buttonIcon?: ReactNode;
  containerClassName?: string;
  onConfirm(): void | Promise<void>;
  // Set both to open the dialog from outside; left unset, the trigger opens it.
  open?: boolean;
  onOpenChange?(open: boolean): void;
}

export default function ConfirmationDialog(props: Props): ReactElement {
  const t = useTranslations('common');
  const {
    trigger = <Button type="button">{t('confirm.trigger')}</Button>,
    headerText = t('confirm.header'),
    description = t('confirm.description'),
    body,
    buttonText = t('confirm.button'),
    buttonVariant,
    buttonIcon,
    containerClassName,
    onConfirm,
  } = props;
  const [ownOpen, setOwnOpen] = useState(false);
  const controlled =
    props.open !== undefined && props.onOpenChange !== undefined;
  const open = controlled ? !!props.open : ownOpen;
  const setOpen = (next: boolean): void =>
    controlled ? props.onOpenChange?.(next) : setOwnOpen(next);
  const [isTrying, setIsTrying] = useState(false);

  async function onClick(): Promise<void> {
    if (isTrying) {
      return;
    }
    setIsTrying(true);
    try {
      await onConfirm();
      setOpen(false);
    } finally {
      setIsTrying(false);
    }
  }
  return (
    <AlertDialog open={open} onOpenChange={setOpen}>
      {trigger !== null && (
        <AlertDialogTrigger asChild>{trigger}</AlertDialogTrigger>
      )}
      <AlertDialogContent className={cn(containerClassName)}>
        <AlertDialogHeader className="gap-2">
          <AlertDialogTitle className="text-xl">{headerText}</AlertDialogTitle>
          <AlertDialogDescription className="tracking-tight">
            {description}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="pt-6">{body}</div>
        <AlertDialogFooter className="w-full flex sm:justify-between mt-4">
          <AlertDialogCancel>{t('cancel')}</AlertDialogCancel>
          <AlertDialogAction
            onClick={(e) => {
              e.preventDefault();
              onClick();
            }}
            className={cn(buttonVariants({ variant: buttonVariant }))}
          >
            <ButtonText
              leftIcon={isTrying ? <Spinner /> : buttonIcon}
              text={buttonText}
            />
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
