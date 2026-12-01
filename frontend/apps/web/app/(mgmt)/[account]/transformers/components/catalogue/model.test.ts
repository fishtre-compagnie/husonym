import { create } from '@bufbuild/protobuf';
import {
  SystemTransformerSchema,
  TransformerGuarantee,
  TransformerSource,
  TransformerUsageSchema,
  UserDefinedTransformerSchema,
} from '@husonym/sdk';
import {
  buildCatalogue,
  columnCount,
  fieldValues,
  GENERIC_CATEGORY,
  NO_JOB,
  NO_LANGUAGE,
  passes,
} from './model';

const system = [
  create(SystemTransformerSchema, {
    name: 'Generate First Name',
    description: 'Generates a first name.',
    source: TransformerSource.GENERATE_FIRST_NAME,
    capabilities: { categories: ['person_first_name'], locale: 'en-US' },
  }),
  create(SystemTransformerSchema, {
    name: 'Transform Phone Number',
    source: TransformerSource.TRANSFORM_PHONE_NUMBER,
    capabilities: {
      categories: ['phone_number'],
      guarantees: [
        TransformerGuarantee.KEEPS_FORMAT,
        TransformerGuarantee.DETERMINISTIC,
      ],
    },
  }),
  create(SystemTransformerSchema, {
    name: 'Generate UUID',
    source: TransformerSource.GENERATE_UUID,
    capabilities: { guarantees: [TransformerGuarantee.UNIQUE] },
  }),
];

const udt = create(UserDefinedTransformerSchema, {
  id: 'u1',
  name: 'prenoms-fr',
  description: 'French first names',
  source: TransformerSource.TRANSFORM_JAVASCRIPT,
  labels: ['rgpd'],
  capabilities: {
    categories: ['person_first_name'],
    locale: 'fr',
    guarantees: [TransformerGuarantee.DETERMINISTIC],
  },
});

const usages = [
  create(TransformerUsageSchema, {
    transformer: {
      transformer: { case: 'userDefinedTransformerId', value: 'u1' },
    },
    jobs: [
      {
        jobId: 'j1',
        jobName: 'crm',
        columns: [
          { schema: 'public', table: 'users', column: 'first_name' },
          { schema: 'public', table: 'contacts', column: 'first_name' },
        ],
      },
    ],
  }),
  create(TransformerUsageSchema, {
    transformer: {
      transformer: {
        case: 'systemSource',
        value: TransformerSource.TRANSFORM_PHONE_NUMBER,
      },
    },
    jobs: [
      {
        jobId: 'j2',
        jobName: 'billing',
        columns: [{ schema: 'public', table: 'users', column: 'phone' }],
      },
    ],
  }),
];

const items = buildCatalogue(system, [udt], usages);
const names = (filtered: typeof items) => filtered.map((i) => i.name);

describe('buildCatalogue', () => {
  it('lists every transformer by name, with its usage and the name of its base', () => {
    expect(names(items)).toEqual([
      'Generate First Name',
      'Generate UUID',
      'prenoms-fr',
      'Transform Phone Number',
    ]);
    const prenoms = items.find((i) => i.key === 'udt:u1');
    expect(prenoms?.language).toBe('fr');
    expect(prenoms?.baseName).toBe('');
    expect(columnCount(prenoms?.usage ?? [])).toBe(2);
    expect(items.find((i) => i.name === 'Generate First Name')?.language).toBe(
      'en'
    );
  });
});

describe('passes', () => {
  it('searches the name, the description and the labels', () => {
    expect(names(items.filter((i) => passes(i, 'RGPD', {})))).toEqual([
      'prenoms-fr',
    ]);
  });

  it('takes any of the values of a field, and all of the guarantees', () => {
    const anyLanguage = items.filter((i) =>
      passes(i, '', { language: ['fr', NO_LANGUAGE] })
    );
    expect(names(anyLanguage)).toEqual([
      'Generate UUID',
      'prenoms-fr',
      'Transform Phone Number',
    ]);
    const both = items.filter((i) =>
      passes(i, '', {
        guarantee: [
          String(TransformerGuarantee.KEEPS_FORMAT),
          String(TransformerGuarantee.DETERMINISTIC),
        ],
      })
    );
    expect(names(both)).toEqual(['Transform Phone Number']);
  });

  it('filters on the jobs, no job, the kind and the generic transformers', () => {
    expect(names(items.filter((i) => passes(i, '', { job: ['j1'] })))).toEqual([
      'prenoms-fr',
    ]);
    expect(
      names(items.filter((i) => passes(i, '', { job: [NO_JOB] })))
    ).toEqual(['Generate First Name', 'Generate UUID']);
    expect(
      names(items.filter((i) => passes(i, '', { kind: ['udt'] })))
    ).toEqual(['prenoms-fr']);
    expect(
      names(
        items.filter((i) => passes(i, '', { category: [GENERIC_CATEGORY] }))
      )
    ).toEqual(['Generate UUID']);
  });

  it('leaves out the field it counts the values of', () => {
    const filters = { kind: ['udt'] };
    expect(items.filter((i) => passes(i, '', filters, 'kind'))).toHaveLength(4);
  });
});

describe('fieldValues', () => {
  it('lists the values found, then the one for none', () => {
    expect(fieldValues(items, 'language')).toEqual(['en', 'fr', NO_LANGUAGE]);
    expect(fieldValues(items, 'job')).toEqual(['j2', 'j1', NO_JOB]);
    expect(fieldValues(items, 'label')).toEqual(['rgpd']);
  });
});
