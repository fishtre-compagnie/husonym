import { useAccount } from '@/components/providers/account-provider';
import { useQuery } from '@connectrpc/connect-query';
import {
  AccountSettingService,
  ResourcePermission_Action,
  ResourcePermission_Type,
  UserAccountService,
} from '@husonym/sdk';

/**
 * Whether the account has an AI provider set up, which describing a transformer in words
 * needs, and whether the caller may set one up: editing the account is what it takes.
 *
 * Configured means the account holds the setting. A deployment that keeps no account
 * settings answers the read with an error, which reads as not configured.
 */
export function useAccountAiProvider(): {
  isConfigured: boolean;
  isLoading: boolean;
  canConfigure: boolean;
} {
  const { account } = useAccount();
  const accountId = account?.id ?? '';
  const { data, isLoading } = useQuery(
    AccountSettingService.method.getAccountSettings,
    { accountId },
    { enabled: !!accountId, retry: false }
  );
  const { data: permission } = useQuery(
    UserAccountService.method.hasPermission,
    {
      accountId,
      resource: {
        type: ResourcePermission_Type.ACCOUNT,
        id: accountId,
        action: ResourcePermission_Action.UPDATE,
      },
    },
    { enabled: !!accountId }
  );
  return {
    isConfigured: !!data?.settings.some(
      (s) => s.config?.config.case === 'aiProvider'
    ),
    isLoading,
    canConfigure: permission?.hasPermission ?? false,
  };
}
