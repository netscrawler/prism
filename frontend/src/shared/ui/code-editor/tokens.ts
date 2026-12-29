import { editor, languages, MarkerSeverity } from 'monaco-editor/esm/vs/editor/editor.api';
import { language as sql } from 'monaco-editor/esm/vs/basic-languages/sql/sql.js';
import { language as postgres } from 'monaco-editor/esm/vs/basic-languages/pgsql/pgsql.js';
import { language as lua } from 'monaco-editor/esm/vs/basic-languages/lua/lua.js';

const cel: languages.IMonarchLanguage = {
  tokenizer: {
    root: [
      [/\/\/.*/, 'comment'],
      [/"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'/, 'string'],
      [/\b(?:true|false|null|in)\b/, 'keyword'],
      [/\b\d+(?:\.\d+)?\b/, 'number'],
      [/[a-zA-Z_]\w*/, 'identifier'],
    ],
  },
};

const duckdb: languages.IMonarchLanguage = {
  ...sql,
  keywords: [
    ...sql.keywords,
    'QUALIFY',
    'UNPIVOT',
    'PIVOT',
    'EXCLUDE',
    'REPLACE',
    'SAMPLE',
    'SUMMARIZE',
  ],
  builtinFunctions: [
    ...sql.builtinFunctions,
    'STRFTIME',
    'ARG_MAX',
    'RANGE',
    'UNNEST',
    'LIST',
    'DATE_TRUNC',
  ],
};

for (const [id, grammar] of Object.entries({ sql, postgres, duckdb, lua, cel })) {
  languages.register({ id });
  languages.setMonarchTokensProvider(id, grammar);
}

// Стандартное окно Monaco создаёт inline-стили, запрещённые CSP кабинета.
export const tokenize = editor.tokenize;

export function luaModel() {
  return editor.createModel('', 'lua');
}

export function markLua(
  model: editor.ITextModel,
  line: number | undefined,
  message: string | undefined,
  column?: number,
) {
  const markers: editor.IMarkerData[] = [];
  if (message && line && line <= model.getLineCount()) {
    const end = model.getLineMaxColumn(line);
    const point = column && column <= end ? column : undefined;
    markers.push({
      severity: MarkerSeverity.Error,
      message,
      startLineNumber: line,
      endLineNumber: line,
      startColumn: point ?? 1,
      endColumn: point ? Math.min(point + 1, end) : end,
    });
  }
  editor.setModelMarkers(model, 'lua', markers);
  return editor.getModelMarkers({ owner: 'lua', resource: model.uri })[0];
}
