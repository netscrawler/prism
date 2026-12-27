import { createContext, useContext, type Dispatch } from 'react';
import type { Action, Base, Draft } from './Document';

export type LayoutSelection = {
  output: string;
  tab?: string;
  row?: number;
  block?: string;
  input?: { name: string; value: string };
};
export type EditorView = 'properties' | 'graph' | 'layout' | 'json';

export const DraftContext = createContext<{
  draft: Draft | null;
  view: EditorView;
  setView: (view: EditorView) => void;
  selectedNode: string;
  selectNode: (id: string) => void;
  layoutSelection: LayoutSelection;
  selectLayout: (place: LayoutSelection) => void;
  comment: string;
  setComment: (value: string) => void;
  saveRequest: number;
  handledSaveRequest: () => void;
  saved: (snapshot: Draft, base: Base) => void;
  reload: () => void;
  discardConnections: () => Promise<void>;
  dispatch: Dispatch<Action>;
} | null>(null);
export function useDraft() {
  const value = useContext(DraftContext);
  if (!value) throw new Error('Не найден провайдер черновика.');
  return value;
}
