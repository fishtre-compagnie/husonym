import { TransformerGuarantee } from '@husonym/sdk';
import { useTranslations } from 'next-intl';
import { useCallback } from 'react';

// The categories the PII detection reports (backend pkg/piidetect Categories()) that the
// mapping already names: their labels are the ones of its RGPD column.
const RGPD_LABELLED_CATEGORIES = [
  'age',
  'bank_account',
  'birth_date',
  'city',
  'country',
  'credit_card',
  'email',
  'ethnicity',
  'gender',
  'iban',
  'ip_address',
  'mac_address',
  'marital_status',
  'national_id',
  'password_hash',
  'person_first_name',
  'person_full_name',
  'person_last_name',
  'phone_number',
  'postal_code',
  'salary',
  'secret',
  'siret',
  'ssn',
  'state',
  'street_address',
  'username',
] as const;
type RgpdLabelledCategory = (typeof RGPD_LABELLED_CATEGORIES)[number];

/**
 * The categories a user-defined transformer may declare it is made for: the ones the
 * backend validates its declaration against (piidetect.Categories()).
 */
export const PII_CATEGORIES: readonly string[] = [
  ...RGPD_LABELLED_CATEGORIES,
  'nir',
].sort();

function isRgpdLabelled(category: string): category is RgpdLabelledCategory {
  return (RGPD_LABELLED_CATEGORIES as readonly string[]).includes(category);
}

/** The label of a PII category; the category itself when the app does not name it. */
export function usePiiCategoryLabel(): (category: string) => string {
  const tRgpd = useTranslations('mapping.jobMappingTable.rgpdCell.categories');
  const t = useTranslations('connections.transformers.catalogue');
  return useCallback(
    (category: string) => {
      if (category === 'nir') {
        // The RGPD column names the NIR and the SSN alike; a declaration tells them apart.
        return t('categoryNir');
      }
      if (category === 'business_name') {
        // Only Generate Business Name writes it; the PII detection never reports it.
        return t('categoryBusinessName');
      }
      return isRgpdLabelled(category) ? tRgpd(category) : category;
    },
    [t, tRgpd]
  );
}

/** The guarantees, in the order of their enum, with the key of their label. */
export const GUARANTEES: {
  value: TransformerGuarantee;
  key:
    | 'keepsFormat'
    | 'keepsLength'
    | 'unique'
    | 'deterministic'
    | 'validCheckDigit';
}[] = [
  { value: TransformerGuarantee.KEEPS_FORMAT, key: 'keepsFormat' },
  { value: TransformerGuarantee.KEEPS_LENGTH, key: 'keepsLength' },
  { value: TransformerGuarantee.UNIQUE, key: 'unique' },
  { value: TransformerGuarantee.DETERMINISTIC, key: 'deterministic' },
  { value: TransformerGuarantee.VALID_CHECK_DIGIT, key: 'validCheckDigit' },
];

/** The label of a guarantee, as the catalogue shows it. */
export function useGuaranteeLabel(): (g: TransformerGuarantee) => string {
  const t = useTranslations('connections.transformers.catalogue');
  return useCallback(
    (g: TransformerGuarantee) => {
      const key = GUARANTEES.find((x) => x.value === g)?.key;
      return key ? t(`guaranteeLabels.${key}`) : String(g);
    },
    [t]
  );
}

/** The label of a language code; the code in capitals when the app does not name it. */
export function useLanguageLabel(): (language: string) => string {
  const t = useTranslations('connections.transformers.catalogue');
  return useCallback(
    (language: string) => {
      if (language === 'fr' || language === 'en') {
        return t(`languages.${language}`);
      }
      return language.toUpperCase();
    },
    [t]
  );
}
