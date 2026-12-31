import { createContext, useContext, type Dispatch } from 'react';
import type { Action, Base, Draft } from './Document';

export type LayoutSelection = {
  output: string;
  tab?: string;
  block?: string;
  input?: { name: string; value: string };
};
export type EditorView = 'properties' | 'graph' | 'layout' | 'json';

export type SaveOutcome = 'unknown' | 'rejected' | 'saved';

export function saveMessage(outcome: SaveOutcome | undefined, changed: boolean) {
  if (outcome === 'unknown')
    return 'Неизвестно, сохранились ли изменения. Когда доступ вернётся, проверьте последнюю версию отчёта перед новой записью.';
  if (outcome === 'saved')
    return (
      'Сервер подтвердил сохранение отправленной версии.' +
      (changed ? ' Последующие изменения не сохранены.' : '')
    );
  return changed || outcome === 'rejected' ? 'Изменения не сохранены.' : '';
}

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
  recordWrite: (result: SaveOutcome) => void;
  saveMessage: string;
  lostAccess: boolean;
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
