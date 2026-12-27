import { flushSync } from 'react-dom';

function focus(id: string) {
  const button = document.getElementById(id);
  const details = button?.closest('details');
  if (details) details.open = true;
  button?.focus();
}

export function orderActions(
  list: string,
  index: number,
  length: number,
  move: (delta: number) => void,
) {
  function action(delta: number) {
    const id = (position: number) => `order-${list}-${position}-${delta}`;
    const next = index + delta;
    const disabled = next < 0 || next >= length;
    return {
      id: id(index),
      'aria-disabled': disabled,
      onClick() {
        if (disabled) return;
        flushSync(() => move(delta));
        focus(id(next));
        document
          .getElementById('order-status')
          ?.replaceChildren(`Позиция ${next + 1} из ${length}`);
      },
    };
  }
  return { up: action(-1), down: action(1) };
}

export function removeAction(list: string, index: number, length: number, remove: () => void) {
  return {
    id: `remove-${list}-${index}`,
    onClick() {
      flushSync(remove);
      focus(length === 1 ? `add-${list}` : `remove-${list}-${Math.min(index, length - 2)}`);
    },
  };
}
