'use client';
import {
  EMPTY_SUGGEST_FOR,
  isJavascriptSource,
  toLabelsRequest,
  toSuggestForForm,
  toSuggestForRequest,
} from '@/app/(mgmt)/[account]/new/transformer/TransformerForms/declaration';
import LabelsInput from '@/app/(mgmt)/[account]/new/transformer/TransformerForms/LabelsInput';
import SuggestForFields from '@/app/(mgmt)/[account]/new/transformer/TransformerForms/SuggestForFields';
import TransformerForm from '@/app/(mgmt)/[account]/new/transformer/TransformerForms/TransformerForm';
import LicenseFeatureNotice from '@/components/LicenseFeatureNotice';
import LearnMoreLink from '@/components/labels/LearnMoreLink';
import { useAccount } from '@/components/providers/account-provider';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { Select, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useLicenseFeature } from '@/libs/hooks/useLicense';
import { getErrorMessage, getTransformerSourceString } from '@/util/util';
import {
  convertTransformerConfigSchemaToTransformerConfig,
  convertTransformerConfigToForm,
} from '@/yup-validations/jobs';
import { UpdateUserDefinedTransformerFormValues } from '@/yup-validations/transformer-validations';
import { useMutation, useQuery } from '@connectrpc/connect-query';
import { yupResolver } from '@/util/yup-form-resolver';
import { TransformersService, UserDefinedTransformer } from '@husonym/sdk';
import NextLink from 'next/link';
import { ReactElement, useMemo } from 'react';
import { useForm, useWatch } from 'react-hook-form';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';
import { constructDocsLink } from '../../EditTransformerOptions';

interface Props {
  currentTransformer: UserDefinedTransformer;
  onUpdated(transformer: UserDefinedTransformer): void;
}

export default function UpdateTransformerForm(props: Props): ReactElement {
  const { currentTransformer, onUpdated } = props;
  const t = useTranslations('connections.transformers.form');
  const tLabels = useTranslations('connections.transformers.labelsField');
  const { account } = useAccount();
  const { allowed } = useLicenseFeature('custom_transformers');
  const { mutateAsync: isTransformerNameAvailableAsync } = useMutation(
    TransformersService.method.isTransformerNameAvailable
  );
  const { mutateAsync: isJavascriptCodeValid } = useMutation(
    TransformersService.method.validateUserJavascriptCode
  );

  const form = useForm({
    mode: 'onChange',
    resolver: yupResolver(UpdateUserDefinedTransformerFormValues),
    values: {
      name: currentTransformer?.name ?? '',
      description: currentTransformer?.description ?? '',
      id: currentTransformer?.id ?? '',
      config: convertTransformerConfigToForm(currentTransformer.config),
      // The update replaces the labels and the declaration: the form holds them to send
      // them back, or saving would wipe them.
      labels: [...(currentTransformer?.labels ?? [])],
      suggestFor: toSuggestForForm(currentTransformer?.suggestFor),
    },
    context: {
      name: currentTransformer?.name,
      accountId: account?.id ?? '',
      isTransformerNameAvailable: isTransformerNameAvailableAsync,
      isUserJavascriptCodeValid: isJavascriptCodeValid,
    },
  });
  const { mutateAsync } = useMutation(
    TransformersService.method.updateUserDefinedTransformer
  );
  const { data: udtsData } = useQuery(
    TransformersService.method.getUserDefinedTransformers,
    { accountId: account?.id ?? '' },
    { enabled: !!account?.id }
  );
  // The jobs using this transformer: changing what it does changes what they write.
  const { data: usageData } = useQuery(
    TransformersService.method.getTransformerUsage,
    { accountId: account?.id ?? '' },
    { enabled: !!account?.id }
  );
  const usedBy = useMemo(
    () =>
      (usageData?.usages ?? []).find(
        (u) =>
          u.transformer?.transformer.case === 'userDefinedTransformerId' &&
          u.transformer.transformer.value === currentTransformer.id
      )?.jobs ?? [],
    [usageData, currentTransformer.id]
  );
  const initialConfig = useMemo(
    () =>
      JSON.stringify(convertTransformerConfigToForm(currentTransformer.config)),
    [currentTransformer.config]
  );
  const watchedConfig = useWatch({ control: form.control, name: 'config' });
  const configChanged = JSON.stringify(watchedConfig) !== initialConfig;

  const existingLabels = useMemo(
    () =>
      [
        ...new Set((udtsData?.transformers ?? []).flatMap((x) => x.labels)),
      ].sort(),
    [udtsData]
  );

  async function onSubmit(
    values: UpdateUserDefinedTransformerFormValues
  ): Promise<void> {
    if (!account || !currentTransformer) {
      return;
    }
    try {
      const transformer = await mutateAsync({
        transformerId: currentTransformer.id,
        description: values.description,
        name: values.name,
        transformerConfig: convertTransformerConfigSchemaToTransformerConfig(
          values.config
        ),
        labels: toLabelsRequest(values.labels),
        // Sent back whatever the source: a declaration made through the API stays.
        suggestFor: toSuggestForRequest(values.suggestFor),
      });
      toast.success(t('updated'));
      if (transformer.transformer) {
        onUpdated(transformer.transformer);
      }
    } catch (err) {
      console.error(err);
      toast.error(t('updateError'), {
        description: getErrorMessage(err),
      });
    }
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(onSubmit)}>
        <LicenseFeatureNotice feature="custom_transformers" className="mb-4" />
        <FormField
          name="source"
          render={() => (
            <FormItem>
              <FormLabel>{t('sourceLabel')}</FormLabel>
              <FormDescription>
                {t('sourceDescription')}{' '}
                <LearnMoreLink
                  href={constructDocsLink(currentTransformer.source)}
                />
              </FormDescription>
              <FormControl>
                <Select disabled={true}>
                  <SelectTrigger>
                    <SelectValue
                      placeholder={getTransformerSourceString(
                        currentTransformer.source
                      )}
                    />
                  </SelectTrigger>
                </Select>
              </FormControl>
            </FormItem>
          )}
        />
        <div className="pt-8">
          <FormField
            control={form.control}
            name="name"
            render={({ field: { onChange, ...field } }) => (
              <FormItem>
                <FormLabel>{t('nameLabel')}</FormLabel>
                <FormDescription>{t('nameDescription')}</FormDescription>
                <FormControl>
                  <Input
                    placeholder={t('namePlaceholder')}
                    {...field}
                    onChange={async ({ target: { value } }) => {
                      onChange(value);
                      await form.trigger('name');
                    }}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          <div>
            <FormField
              control={form.control}
              name="description"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('descriptionLabel')}</FormLabel>
                  <FormDescription>
                    {t('descriptionDescription')}
                  </FormDescription>
                  <FormControl>
                    <Input placeholder={t('namePlaceholder')} {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>
          <FormField
            control={form.control}
            name="labels"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{tLabels('label')}</FormLabel>
                <FormDescription>{tLabels('description')}</FormDescription>
                <FormControl>
                  <LabelsInput
                    value={field.value ?? []}
                    onChange={field.onChange}
                    suggestions={existingLabels}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          {isJavascriptSource(currentTransformer.source) && (
            <FormField
              control={form.control}
              name="suggestFor"
              render={({ field }) => (
                <FormItem>
                  <FormControl>
                    <SuggestForFields
                      value={field.value ?? EMPTY_SUGGEST_FOR}
                      onChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          )}
        </div>
        <div>
          <FormField
            control={form.control}
            name="config"
            render={({ field }) => (
              <FormItem>
                <FormControl>
                  <TransformerForm
                    value={convertTransformerConfigSchemaToTransformerConfig(
                      field.value
                    )}
                    setValue={(newValue) => {
                      field.onChange(convertTransformerConfigToForm(newValue));
                    }}
                    disabled={false}
                    errors={form.formState.errors}
                  />
                </FormControl>
              </FormItem>
            )}
          />
        </div>
        {configChanged && usedBy.length > 0 && (
          <Alert variant="warning" className="mt-4">
            <AlertTitle>
              {t('changeInUse.title', { count: usedBy.length })}
            </AlertTitle>
            <AlertDescription>
              {t('changeInUse.body', {
                jobs: usedBy.map((j) => j.jobName).join(', '),
              })}
            </AlertDescription>
          </Alert>
        )}
        <div className="flex flex-row justify-between py-4">
          <NextLink href={`/${account?.name}/transformers`}>
            <Button type="button">{t('back')}</Button>
          </NextLink>
          <Button type="submit" disabled={!allowed}>
            {t('save')}
          </Button>
        </div>
      </form>
    </Form>
  );
}
