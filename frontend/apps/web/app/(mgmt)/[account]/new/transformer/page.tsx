'use client';

import { PageBody, PageHeader } from '@/components/ds';
import LearnMoreLink from '@/components/labels/LearnMoreLink';
import LicenseFeatureNotice from '@/components/LicenseFeatureNotice';
import { useAccount } from '@/components/providers/account-provider';
import { Button } from '@/components/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command';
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
import { Select, SelectContent, SelectTrigger } from '@/components/ui/select';
import { useLicenseFeature } from '@/libs/hooks/useLicense';
import { cn } from '@/libs/utils';
import { getErrorMessage } from '@/util/util';
import {
  convertTransformerConfigSchemaToTransformerConfig,
  convertTransformerConfigToForm,
} from '@/yup-validations/jobs';
import { create } from '@bufbuild/protobuf';
import { useMutation, useQuery } from '@connectrpc/connect-query';
import { yupResolver } from '@/util/yup-form-resolver';
import {
  GenerateBoolSchema,
  SystemTransformerSchema,
  TransformerConfigSchema,
  TransformerSource,
  TransformersService,
} from '@husonym/sdk';
import { CheckIcon } from '@radix-ui/react-icons';
import { useRouter, useSearchParams } from 'next/navigation';
import { ReactElement, useEffect, useMemo, useState } from 'react';
import { useForm } from 'react-hook-form';
import { useTranslations } from 'next-intl';
import { toast } from 'sonner';
import { CreateUserDefinedTransformerFormValues } from '../../../../../yup-validations/transformer-validations';
import { constructDocsLink } from '../../transformers/EditTransformerOptions';
import {
  EMPTY_SUGGEST_FOR,
  isJavascriptSource,
  toLabelsRequest,
  toSuggestForForm,
  toSuggestForRequest,
} from './TransformerForms/declaration';
import LabelsInput from './TransformerForms/LabelsInput';
import SuggestForFields from './TransformerForms/SuggestForFields';
import TransformerForm from './TransformerForms/TransformerForm';

function getTransformerSource(sourceStr: string): TransformerSource {
  const sourceNum = parseInt(sourceStr, 10);
  if (isNaN(sourceNum) || !TransformerSource[sourceNum]) {
    return TransformerSource.UNSPECIFIED;
  }
  return sourceNum as TransformerSource;
}

export default function NewTransformer(): ReactElement {
  const tNew = useTranslations('connections.newTransformer');
  const tLabels = useTranslations('connections.transformers.labelsField');
  const { account } = useAccount();
  const { allowed } = useLicenseFeature('custom_transformers');

  const { data, isLoading } = useQuery(
    TransformersService.method.getSystemTransformers
  );
  // A composed column reads other columns of its table: it is made in the mapping of a job, and
  // a user-defined transformer could not say which columns it reads.
  const transformers = (data?.transformers ?? []).filter(
    (t) => t.source !== TransformerSource.COMPOSE_COLUMNS
  );

  const searchParams = useSearchParams();
  const sourceIdToCloneQueryParam = searchParams.get('transformer');
  // A user-defined transformer to clone: the new one starts as a copy of it.
  const udtIdToClone = searchParams.get('from') ?? '';
  const { data: udtToCloneData, isLoading: isUdtToCloneLoading } = useQuery(
    TransformersService.method.getUserDefinedTransformerById,
    { transformerId: udtIdToClone },
    { enabled: !!udtIdToClone }
  );
  const { data: udtsData } = useQuery(
    TransformersService.method.getUserDefinedTransformers,
    { accountId: account?.id ?? '' },
    { enabled: !!account?.id }
  );
  const existingLabels = useMemo(
    () =>
      [
        ...new Set((udtsData?.transformers ?? []).flatMap((t) => t.labels)),
      ].sort(),
    [udtsData]
  );
  const transformerSource = getTransformerSource(
    sourceIdToCloneQueryParam ?? TransformerSource.GENERATE_BOOL.toString()
  );
  const { mutateAsync: isTransformerNameAvailableAsync } = useMutation(
    TransformersService.method.isTransformerNameAvailable
  );
  const { mutateAsync: isJavascriptCodeValid } = useMutation(
    TransformersService.method.validateUserJavascriptCode
  );

  const [openBaseSelect, setOpenBaseSelect] = useState(false);

  const form = useForm({
    resolver: yupResolver(CreateUserDefinedTransformerFormValues),
    mode: 'onChange',
    defaultValues: {
      name: '',
      source: transformerSource,
      config: convertTransformerConfigToForm(
        create(TransformerConfigSchema, {
          config: {
            case: 'generateBoolConfig',
            value: create(GenerateBoolSchema, {}),
          },
        })
      ),
      description: '',
      labels: [],
      suggestFor: EMPTY_SUGGEST_FOR,
    },
    context: {
      accountId: account?.id ?? '',
      isTransformerNameAvailable: isTransformerNameAvailableAsync,
      isUserJavascriptCodeValid: isJavascriptCodeValid,
    },
  });

  const router = useRouter();
  const { mutateAsync } = useMutation(
    TransformersService.method.createUserDefinedTransformer
  );

  async function onSubmit(
    values: CreateUserDefinedTransformerFormValues
  ): Promise<void> {
    if (!account) {
      return;
    }
    try {
      const transformer = await mutateAsync({
        accountId: account.id,
        name: values.name,
        description: values.description,
        source: values.source,
        transformerConfig: convertTransformerConfigSchemaToTransformerConfig(
          values.config
        ),
        labels: toLabelsRequest(values.labels),
        // Only a JavaScript transformer says when to suggest it; another is suggested as
        // the system transformer it is made from.
        suggestFor: isJavascriptSource(values.source)
          ? toSuggestForRequest(values.suggestFor)
          : undefined,
      });
      toast.success(tNew('created'));
      if (transformer.transformer?.id) {
        router.push(
          `/${account?.name}/transformers/${transformer.transformer?.id}`
        );
      } else {
        router.push(`/${account?.name}/transformers`);
      }
    } catch (err) {
      console.error(err);
      toast.error(tNew('createError'), {
        description: getErrorMessage(err),
      });
    }
  }

  const formSource = form.watch('source');

  const base = useMemo(
    () =>
      transformers.find((t) => t.source === formSource) ??
      create(SystemTransformerSchema, {}),
    [formSource, transformers]
  );

  useEffect(() => {
    if (
      isLoading ||
      base.source === TransformerSource.UNSPECIFIED ||
      !sourceIdToCloneQueryParam
    ) {
      return;
    }

    form.setValue('source', base.source, {
      shouldDirty: true,
      shouldTouch: true,
      shouldValidate: false,
    });
    form.setValue('config', convertTransformerConfigToForm(base.config), {
      shouldDirty: true,
      shouldTouch: true,
      shouldValidate: false,
    });
  }, [isLoading, sourceIdToCloneQueryParam]);

  // Cloning a user-defined transformer copies everything of it but its name, which has to
  // be new.
  useEffect(() => {
    const from = udtToCloneData?.transformer;
    if (isUdtToCloneLoading || !from) {
      return;
    }
    const options = {
      shouldDirty: true,
      shouldTouch: true,
      shouldValidate: false,
    };
    form.setValue('source', from.source, options);
    form.setValue(
      'config',
      convertTransformerConfigToForm(from.config),
      options
    );
    form.setValue('description', from.description, options);
    form.setValue('labels', [...from.labels], options);
    form.setValue('suggestFor', toSuggestForForm(from.suggestFor), options);
    form.setValue('name', `${from.name}-copy`.slice(0, 100), {
      ...options,
      shouldValidate: true,
    });
  }, [isUdtToCloneLoading, udtToCloneData, form]);

  return (
    <PageBody className="max-w-[1320px]">
      <PageHeader title={tNew('title')} description={tNew('description')} />
      <LicenseFeatureNotice feature="custom_transformers" className="mb-4" />
      <Form {...form}>
        <form onSubmit={form.handleSubmit(onSubmit)}>
          <FormField
            control={form.control}
            name="source"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{tNew('sourceLabel')}</FormLabel>
                <FormDescription>
                  {tNew('sourceDescription')}{' '}
                  {formSource !== 0 && formSource !== null && (
                    <LearnMoreLink
                      href={constructDocsLink(
                        getTransformerSource(String(formSource))
                      )}
                    />
                  )}
                </FormDescription>
                <FormControl>
                  <Select
                    open={openBaseSelect}
                    onOpenChange={setOpenBaseSelect}
                  >
                    <SelectTrigger>
                      {base.name ? base.name : tNew('selectPlaceholder')}
                    </SelectTrigger>
                    <SelectContent>
                      <Command className="overflow-auto">
                        <CommandInput placeholder={tNew('searchPlaceholder')} />
                        <CommandList>
                          <CommandEmpty>{tNew('noResults')}</CommandEmpty>
                          <CommandGroup className="overflow-auto h-[200px]">
                            {transformers.map((t) => (
                              <CommandItem
                                key={`${t.source}`}
                                onSelect={() => {
                                  field.onChange(t.source);
                                  form.setValue(
                                    'config',
                                    convertTransformerConfigToForm(t.config)
                                  );
                                  setOpenBaseSelect(false);
                                }}
                                value={t.name}
                              >
                                <CheckIcon
                                  className={cn(
                                    'mr-2 h-4 w-4',
                                    base.name === t.name
                                      ? 'opacity-100'
                                      : 'opacity-0'
                                  )}
                                />
                                {t.name}
                              </CommandItem>
                            ))}
                          </CommandGroup>
                        </CommandList>
                      </Command>
                    </SelectContent>
                  </Select>
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          {formSource != null && formSource !== 0 && (
            <div>
              <FormField
                control={form.control}
                name="name"
                render={({ field: { onChange, ...field } }) => (
                  <FormItem>
                    <FormLabel>{tNew('nameLabel')}</FormLabel>
                    <FormDescription>{tNew('nameDescription')}</FormDescription>
                    <FormControl>
                      <Input
                        placeholder={tNew('namePlaceholder')}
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
                      <FormLabel>{tNew('descriptionLabel')}</FormLabel>
                      <FormDescription>
                        {tNew('descriptionDescription')}
                      </FormDescription>
                      <FormControl>
                        <Input
                          placeholder={tNew('descriptionPlaceholder')}
                          {...field}
                        />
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
              {isJavascriptSource(formSource) && (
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
          )}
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
                        field.onChange(
                          convertTransformerConfigToForm(newValue)
                        );
                      }}
                      disabled={false}
                      errors={form.formState.errors}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          </div>
          <div className="flex flex-row justify-end pt-10">
            <Button
              type="submit"
              disabled={!allowed || !form.formState.isValid}
            >
              {tNew('submit')}
            </Button>
          </div>
        </form>
      </Form>
    </PageBody>
  );
}
