import type { Node, Edit } from 'jsonc-parser';
export function removeArrayItem(items: Node[], i: number): Edit {
  const item = items[i]!;
  // jsonc-parser 3.3.1 оставляет лишнюю скобку при удалении последнего элемента.
  const prev = items[i - 1];
  const offset = prev ? prev.offset + prev.length : item.offset;
  const end = !prev && items[1] ? items[1].offset : item.offset + item.length;
  return { offset, length: end - offset, content: '' };
}
