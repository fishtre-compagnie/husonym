import { create } from '@bufbuild/protobuf';
import {
  TransformerGuarantee,
  TransformerSource,
  TransformerSuggestFor,
  TransformerSuggestForSchema,
} from '@husonym/sdk';

/** What the form holds of a transformer's declaration: `locale` empty for every language. */
export interface SuggestForFormValue {
  categories: string[];
  locale: string;
  guarantees: number[];
}

export const EMPTY_SUGGEST_FOR: SuggestForFormValue = {
  categories: [],
  locale: '',
  guarantees: [],
};

/** Whether a transformer runs code someone wrote: only it says when to suggest it. */
export function isJavascriptSource(source: number | undefined): boolean {
  return (
    source === TransformerSource.TRANSFORM_JAVASCRIPT ||
    source === TransformerSource.GENERATE_JAVASCRIPT
  );
}

export function toSuggestForForm(
  declared: TransformerSuggestFor | undefined
): SuggestForFormValue {
  return {
    categories: [...(declared?.categories ?? [])],
    locale: declared?.locale ?? '',
    guarantees: [...(declared?.guarantees ?? [])],
  };
}

/**
 * The declaration as the API takes it. With no category it declares nothing: the API
 * refuses a declaration without one, and stores none for a transformer that names none.
 */
export function toSuggestForRequest(
  value: SuggestForFormValue | undefined
): TransformerSuggestFor | undefined {
  if (!value || value.categories.length === 0) {
    return undefined;
  }
  return create(TransformerSuggestForSchema, {
    categories: value.categories,
    locale: value.locale || undefined,
    guarantees: value.guarantees.filter(
      (g) => g !== TransformerGuarantee.UNSPECIFIED
    ) as TransformerGuarantee[],
  });
}

/** The labels as the API takes them: trimmed, each once. */
export function toLabelsRequest(labels: string[] | undefined): string[] {
  return [...new Set((labels ?? []).map((l) => l.trim()).filter(Boolean))];
}
