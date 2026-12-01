'use client';

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { useAccountAiProvider } from '@/libs/hooks/useAccountAiProvider';
import { cn } from '@/libs/utils';
import { getErrorMessage } from '@/util/util';
import { create } from '@bufbuild/protobuf';
import { useMutation, useQuery } from '@connectrpc/connect-query';
import {
  AccountSettingConfigSchema,
  AccountSettingService,
  Code,
  ConnectError,
  SettingCheck,
  SettingCheckLevel,
} from '@husonym/sdk';
import { useTranslations } from 'next-intl';
import { FormEvent, ReactElement, useState } from 'react';
import { toast } from 'sonner';

// The field the fingerprint of the key is filed under, as protosecret names it.
const KEY_FINGERPRINT = 'ai_provider.api_key';

// What an empty base URL stands for, on the backend as here.
const DEFAULT_BASE_URL = 'https://api.openai.com/v1';

interface Props {
  accountId: string;
}

/**
 * The account's AI provider: an OpenAI-compatible base URL, a key and a model. The key
 * never comes back: once saved, only its fingerprint shows, and replacing it is asked for.
 * Only who may edit the account changes it; the others read what is set.
 */
export default function AiProviderCard(props: Props): ReactElement {
  const { accountId } = props;
  const t = useTranslations('settings.ai');
  const { canConfigure } = useAccountAiProvider();
  const { data, isLoading, error, refetch } = useQuery(
    AccountSettingService.method.getAccountSettings,
    { accountId },
    { enabled: !!accountId, retry: false }
  );

  if (isLoading) {
    return <Skeleton className="w-full h-48" />;
  }
  // A deployment with no encryption password holds no account settings at all.
  if (error instanceof ConnectError && error.code === Code.Unimplemented) {
    return (
      <Alert variant="warning">
        <AlertTitle>{t('unavailableTitle')}</AlertTitle>
        <AlertDescription>{t('unavailableDescription')}</AlertDescription>
      </Alert>
    );
  }
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertTitle>{t('readError')}</AlertTitle>
        <AlertDescription>{getErrorMessage(error)}</AlertDescription>
      </Alert>
    );
  }

  const setting = data?.settings.find(
    (s) => s.config?.config.case === 'aiProvider'
  );
  const held =
    setting?.config?.config.case === 'aiProvider'
      ? setting.config.config.value
      : undefined;
  const fingerprint = setting?.secretFingerprints[KEY_FINGERPRINT];

  // The form starts from what is held: keyed on it, it starts over once a save changed it.
  return (
    <AiProviderForm
      key={`${held?.baseUrl}|${held?.model}|${fingerprint}`}
      accountId={accountId}
      readOnly={!canConfigure}
      isSet={!!setting}
      heldBaseUrl={held?.baseUrl}
      heldModel={held?.model}
      fingerprint={fingerprint}
      onSaved={async () => {
        await refetch();
      }}
    />
  );
}

interface FormProps {
  accountId: string;
  readOnly: boolean;
  isSet: boolean;
  heldBaseUrl?: string;
  heldModel?: string;
  fingerprint?: string;
  onSaved(): Promise<void>;
}

function AiProviderForm(props: FormProps): ReactElement {
  const {
    accountId,
    readOnly,
    isSet: setting,
    heldBaseUrl,
    heldModel,
    fingerprint,
    onSaved,
  } = props;
  const t = useTranslations('settings.ai');
  const { mutateAsync: setSetting, isPending: isSaving } = useMutation(
    AccountSettingService.method.setAccountSetting
  );
  const { mutateAsync: testSetting, isPending: isTesting } = useMutation(
    AccountSettingService.method.testAccountSetting
  );

  const [baseUrl, setBaseUrl] = useState(heldBaseUrl || DEFAULT_BASE_URL);
  const [model, setModel] = useState(heldModel ?? '');
  const [apiKey, setApiKey] = useState('');
  const [replacingKey, setReplacingKey] = useState(false);
  const [checks, setChecks] = useState<SettingCheck[]>();

  // A key is typed when there is none yet, or when replacing the one held.
  const typingKey = !fingerprint || replacingKey;

  function config() {
    return create(AccountSettingConfigSchema, {
      config: {
        case: 'aiProvider',
        // An empty key keeps the one the account holds.
        value: {
          baseUrl: baseUrl.trim(),
          apiKey: typingKey ? apiKey : '',
          model,
        },
      },
    });
  }

  async function onTest(): Promise<void> {
    try {
      const resp = await testSetting({ accountId, config: config() });
      setChecks(resp.checks);
    } catch (err) {
      setChecks(undefined);
      toast.error(t('testError'), { description: getErrorMessage(err) });
    }
  }

  async function onSave(e: FormEvent): Promise<void> {
    e.preventDefault();
    try {
      await setSetting({ accountId, config: config() });
      setApiKey('');
      setReplacingKey(false);
      await onSaved();
      toast.success(t('saved'));
    } catch (err) {
      toast.error(t('saveError'), { description: getErrorMessage(err) });
    }
  }

  const canSubmit =
    !!model.trim() && (!typingKey || !!apiKey.trim()) && !readOnly;

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('cardTitle')}</CardTitle>
        <CardDescription>{t('cardDescription')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form className="flex flex-col gap-5" onSubmit={onSave}>
          {readOnly && (
            <Alert>
              <AlertDescription>
                {setting ? t('readOnly') : t('readOnlyNone')}
              </AlertDescription>
            </Alert>
          )}
          <div className="flex flex-col gap-2">
            <Label htmlFor="ai-base-url">{t('baseUrl')}</Label>
            <p className="m-0 text-sm text-muted-foreground">
              {t('baseUrlHelp')}
            </p>
            <Input
              id="ai-base-url"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder={DEFAULT_BASE_URL}
              autoComplete="off"
              disabled={readOnly}
              className="max-w-md font-mono"
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="ai-api-key">{t('apiKey')}</Label>
            {!typingKey ? (
              <div className="flex flex-row flex-wrap items-center gap-3">
                <span className="text-sm">
                  {t('keySet')}{' '}
                  <code className="rounded bg-muted px-2 py-0.5 font-mono text-sm">
                    {fingerprint}
                  </code>
                </span>
                {!readOnly && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setReplacingKey(true)}
                  >
                    {t('replaceKey')}
                  </Button>
                )}
              </div>
            ) : (
              <div className="flex flex-row items-center gap-2">
                <Input
                  id="ai-api-key"
                  type="password"
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                  autoComplete="off"
                  disabled={readOnly}
                  className="max-w-md font-mono"
                />
                {replacingKey && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setReplacingKey(false);
                      setApiKey('');
                    }}
                  >
                    {t('keepKey')}
                  </Button>
                )}
              </div>
            )}
            <p className="m-0 text-sm text-muted-foreground">
              {t('apiKeyHelp')}
            </p>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="ai-model">{t('model')}</Label>
            <Input
              id="ai-model"
              value={model}
              onChange={(e) => setModel(e.target.value)}
              placeholder="gpt-4o-mini"
              autoComplete="off"
              disabled={readOnly}
              className="max-w-md font-mono"
            />
          </div>
          {checks && <CheckList checks={checks} />}
          {!readOnly && (
            <div className="flex flex-row gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={!canSubmit || isTesting}
                onClick={onTest}
              >
                {isTesting ? t('testing') : t('test')}
              </Button>
              <Button type="submit" disabled={!canSubmit || isSaving}>
                {t('save')}
              </Button>
            </div>
          )}
        </form>
      </CardContent>
    </Card>
  );
}

function CheckList({ checks }: { checks: SettingCheck[] }): ReactElement {
  return (
    <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
      {checks.map((check) => (
        <li
          key={check.check}
          className={cn(
            'text-sm',
            check.level === SettingCheckLevel.BLOCKING && 'text-danger-fg',
            check.level === SettingCheckLevel.WARNING && 'text-warning-fg'
          )}
        >
          <span aria-hidden="true">
            {check.level === SettingCheckLevel.BLOCKING
              ? '✕ '
              : check.level === SettingCheckLevel.WARNING
                ? '! '
                : '✓ '}
          </span>
          {check.detail}
          {check.remedy && (
            <span className="block text-muted-foreground">{check.remedy}</span>
          )}
        </li>
      ))}
    </ul>
  );
}
