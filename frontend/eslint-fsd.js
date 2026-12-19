import { dirname, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const src = fileURLToPath(new URL('./src/', import.meta.url));
const layers = ['app', 'pages', 'widgets', 'features', 'entities', 'shared'];

function segments(filename) {
  return relative(src, filename).split(sep);
}

export const boundaries = {
  meta: {
    messages: {
      direction: 'Импортируйте нижний слой FSD или файлы своего слайса.',
      publicEntry: 'Импортируйте другой слайс через его публичный index.ts.',
    },
  },
  create(context) {
    const [layer, slice] = segments(context.filename);
    const level = layers.indexOf(layer);
    if (level === -1) return {};

    function check(node) {
      const value = node.source?.value;
      if (typeof value !== 'string' || !value.startsWith('.')) return;

      const [targetLayer, targetSlice, ...rest] = segments(
        resolve(dirname(context.filename), value),
      );
      const targetLevel = layers.indexOf(targetLayer);
      if (targetLevel === -1) return;
      if (level === targetLevel && (slice === targetSlice || layer === 'app' || layer === 'shared'))
        return;

      if (targetLevel <= level) {
        context.report({ node, messageId: 'direction' });
        return;
      }

      if (
        targetLayer !== 'shared' &&
        (rest.length > 1 || (rest.length === 1 && rest[0] !== 'index'))
      ) {
        context.report({ node, messageId: 'publicEntry' });
      }
    }

    return {
      ImportDeclaration: check,
      ExportNamedDeclaration: check,
      ExportAllDeclaration: check,
      ImportExpression: check,
    };
  },
};
