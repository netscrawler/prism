import { createContext, useContext, type Dispatch } from 'react';
import type { Action, Base, Draft } from './Document';
export const DraftContext = createContext<{
  draft: Draft | null;
  comment: string;
  setComment: (value: string) => void;
  saveRequest: number;
  handledSaveRequest: () => void;
  saved: (snapshot: Draft, base: Base) => void;
  reload: () => void;
  dispatch: Dispatch<Action>;
} | null>(null);
export function useDraft() {
  const value = useContext(DraftContext);
  if (!value) throw new Error('Не найден провайдер черновика.');
  return value;
}
