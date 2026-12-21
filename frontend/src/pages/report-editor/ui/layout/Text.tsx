import { Code } from '../../../../shared/ui/code-editor/Code';
import type { BlockProps } from './fields';

export function Text({ block, hints, readOnly, set }: BlockProps) {
  const heading = block.type === 'heading';
  return (
    <>
      <Code
        language="cel"
        required
        label={heading ? 'Заголовок раздела' : 'Текст блока'}
        name="text"
        value={String(block.text ?? '')}
        readOnly={readOnly}
        hints={hints}
        onChange={(text) => set(['text'], text, true)}
      />
      <p>
        Подстановки CEL, например <code>{'${report.title}'}</code>. Переменные доступны в
        развёрнутом редакторе.
      </p>
      {!heading && (
        <p>
          Markdown поддерживает абзацы, **жирный текст**, *курсив*, списки с маркерами или номерами
          и ссылки HTTP и HTTPS. HTML выводится как текст.
        </p>
      )}
    </>
  );
}
