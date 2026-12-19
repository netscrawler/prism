import { editor, languages } from 'monaco-editor/esm/vs/editor/editor.api';
import { language as sql } from 'monaco-editor/esm/vs/basic-languages/sql/sql.js';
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

for (const [id, grammar] of Object.entries({ sql, lua, cel })) {
  languages.register({ id });
  languages.setMonarchTokensProvider(id, grammar);
}

// Стандартное окно Monaco создаёт inline-стили, запрещённые CSP кабинета.
export const tokenize = editor.tokenize;
