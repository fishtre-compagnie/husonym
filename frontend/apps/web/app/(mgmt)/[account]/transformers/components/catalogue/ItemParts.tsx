'use client';
import { Pill } from '@/components/ds';
import { Button } from '@/components/ui/button';
import { cn } from '@/libs/utils';
import { CopyIcon, Pencil1Icon, TrashIcon } from '@radix-ui/react-icons';
import { useTranslations } from 'next-intl';
import NextLink from 'next/link';
import { ReactElement, ReactNode } from 'react';
import {
  useGuaranteeLabel,
  useLanguageLabel,
  usePiiCategoryLabel,
} from './labels';
import { CatalogueItem } from './model';

/**
 * Whether a click landed on something of its own (a button, a link, a field): the card
 * or the row around it then leaves it alone.
 */
export function isOwnControl(target: EventTarget | null): boolean {
  return (
    target instanceof Element &&
    !!target.closest('button, a, input, textarea, select, [role="dialog"]')
  );
}

/** A small tag; it turns to the card's color when the card or row around it is hovered. */
export function Tag(props: {
  children: ReactNode;
  className?: string;
}): ReactElement {
  return (
    <span
      className={cn(
        'inline-flex items-center whitespace-nowrap rounded-md bg-surface-2 px-1.5 py-0.5 text-xs text-foreground transition-colors group-hover:bg-card',
        props.className
      )}
    >
      {props.children}
    </span>
  );
}

export function KindPill(props: { item: CatalogueItem }): ReactElement {
  const t = useTranslations('connections.transformers.catalogue');
  return props.item.kind === 'udt' ? (
    <Pill tone="brand">{t('kindUdt')}</Pill>
  ) : (
    <Pill>{t('kindSystem')}</Pill>
  );
}

function Dim(props: { children: ReactNode }): ReactElement {
  return (
    <span className="text-[13px] text-muted-foreground">{props.children}</span>
  );
}

/** The tags of a list, the first `max` of them and a count of the others. */
function Tags(props: { values: string[]; max?: number }): ReactElement {
  const { values, max = values.length } = props;
  return (
    <span className="flex flex-wrap gap-1">
      {values.slice(0, max).map((v) => (
        <Tag key={v}>{v}</Tag>
      ))}
      {values.length > max && <Tag>+{values.length - max}</Tag>}
    </span>
  );
}

/** What a transformer writes: its categories, or any category. */
export function Produces(props: {
  item: CatalogueItem;
  max?: number;
}): ReactElement {
  const t = useTranslations('connections.transformers.catalogue');
  const categoryLabel = usePiiCategoryLabel();
  if (props.item.categories.length === 0) {
    return <Dim>{t('anyCategory')}</Dim>;
  }
  return (
    <Tags values={props.item.categories.map(categoryLabel)} max={props.max} />
  );
}

/** The language of its values, or that they carry none. */
export function Language(props: {
  item: CatalogueItem;
  short?: boolean;
}): ReactElement {
  const t = useTranslations('connections.transformers.catalogue');
  const languageLabel = useLanguageLabel();
  if (!props.item.language) {
    return (
      <Dim>{props.short ? t('allLanguages') : t('languageIndependent')}</Dim>
    );
  }
  return props.short ? (
    <span className="text-[13px]">{languageLabel(props.item.language)}</span>
  ) : (
    <Tag>{languageLabel(props.item.language)}</Tag>
  );
}

/** What it guarantees of its values. */
export function Guarantees(props: {
  item: CatalogueItem;
  max?: number;
}): ReactElement {
  const guaranteeLabel = useGuaranteeLabel();
  if (props.item.guarantees.length === 0) {
    return <Dim>—</Dim>;
  }
  return (
    <Tags values={props.item.guarantees.map(guaranteeLabel)} max={props.max} />
  );
}

export interface ItemLinks {
  edit?: string;
  clone: string;
}

/** Where the actions of an item lead. */
export function itemLinks(item: CatalogueItem, accountName: string): ItemLinks {
  if (item.kind === 'udt') {
    return {
      edit: `/${accountName}/transformers/${item.udtId}`,
      clone: `/${accountName}/new/transformer?from=${item.udtId}`,
    };
  }
  return {
    clone: `/${accountName}/new/transformer?transformer=${item.source}`,
  };
}

/**
 * Edit (a user-defined transformer), clone, delete (a user-defined transformer): as
 * buttons with their names on a card, as icons in a row of the list.
 */
export function ItemActions(props: {
  item: CatalogueItem;
  links: ItemLinks;
  onDelete(item: CatalogueItem): void;
  variant: 'text' | 'icon';
}): ReactElement {
  const { item, links, onDelete, variant } = props;
  const t = useTranslations('connections.transformers.catalogue');
  const icon = variant === 'icon';
  const size = icon ? 'icon' : 'sm';
  const iconClass = icon ? 'size-8' : undefined;
  return (
    <>
      {links.edit && (
        <Button
          asChild
          variant="ghost"
          size={size}
          className={cn(iconClass, !icon && 'border border-border bg-card')}
        >
          <NextLink
            href={links.edit}
            aria-label={icon ? t('editNamed', { name: item.name }) : undefined}
            title={icon ? t('edit') : undefined}
          >
            {icon ? <Pencil1Icon /> : t('edit')}
          </NextLink>
        </Button>
      )}
      <Button
        asChild
        variant="ghost"
        size={size}
        className={cn(iconClass, !icon && 'border border-border bg-card')}
      >
        <NextLink
          href={links.clone}
          aria-label={icon ? t('cloneNamed', { name: item.name }) : undefined}
          title={icon ? t('clone') : undefined}
        >
          {icon ? <CopyIcon /> : t('clone')}
        </NextLink>
      </Button>
      {item.kind === 'udt' && (
        <Button
          type="button"
          variant="ghost"
          size={size}
          className={cn(
            iconClass,
            'text-danger-fg hover:text-danger-fg',
            !icon && 'border border-border bg-card'
          )}
          aria-label={icon ? t('deleteNamed', { name: item.name }) : undefined}
          title={icon ? t('delete') : undefined}
          onClick={() => onDelete(item)}
        >
          {icon ? <TrashIcon /> : t('delete')}
        </Button>
      )}
    </>
  );
}
