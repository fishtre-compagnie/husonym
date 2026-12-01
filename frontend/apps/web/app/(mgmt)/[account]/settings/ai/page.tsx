'use client';

import SubPageHeader from '@/components/headers/SubPageHeader';
import { useAccount } from '@/components/providers/account-provider';
import { Skeleton } from '@/components/ui/skeleton';
import { useTranslations } from 'next-intl';
import { ReactElement } from 'react';
import AiProviderCard from './components/AiProviderCard';

export default function Page(): ReactElement {
  const { account } = useAccount();
  const t = useTranslations('settings.ai');
  if (!account?.id) {
    return <Skeleton className="w-full h-12" />;
  }
  return (
    <div className="flex flex-col gap-5">
      <SubPageHeader header={t('title')} description={t('description')} />
      <AiProviderCard accountId={account.id} />
    </div>
  );
}
