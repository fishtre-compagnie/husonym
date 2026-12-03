'use client';
import { TransformerConfig } from '@husonym/sdk';
import { createContext, useContext } from 'react';

// Another column of the table, as the mapping maps it now.
export interface RowColumn {
  column: string;
  dataType: string;
  // The name of its transformer, as the mapping shows it.
  transformerName: string;
  // Its transformer; absent when none is chosen yet.
  config?: TransformerConfig;
}

// What a transformer composing a column from others needs to know of the table it sits in.
export interface ComposeContextValue {
  // The column being composed.
  column: string;
  // The other columns of the table.
  columns: RowColumn[];
  // The column takes no value twice: a unique key or the primary key.
  unique: boolean;
}

const ComposeContext = createContext<ComposeContextValue | null>(null);

export const ComposeProvider = ComposeContext.Provider;

// The table a composed column sits in, or null outside the mapping of a job.
export function useComposeContext(): ComposeContextValue | null {
  return useContext(ComposeContext);
}

// The state of a column a composed value reads.
export type ReadState = 'ok' | 'passthrough' | 'missing';

export function readState(
  context: ComposeContextValue,
  column: string
): ReadState {
  const found = context.columns.find((c) => c.column === column);
  if (!found || column === context.column) {
    return 'missing';
  }
  return found.config?.config.case === 'passthroughConfig'
    ? 'passthrough'
    : 'ok';
}
