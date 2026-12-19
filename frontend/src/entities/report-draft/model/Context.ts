import { createContext, useContext, type Dispatch } from 'react';
import type { Action, Draft } from './Document';
export const DraftContext = createContext<{
  draft: Draft | null;
  dispatch: Dispatch<Action>;
} | null>(null);
export function useDraft() {
  const value = useContext(DraftContext);
  if (!value) throw new Error('Не найден провайдер черновика.');
  return value;
}
