import { getHotkeyHandler } from '@mantine/hooks';
import { afterEach, expect, it, vi } from 'vitest';
import { searchShortcut } from './searchShortcut';

afterEach(() => vi.unstubAllGlobals());

it('Alt+S работает в русской раскладке и не перехватывает команды диалога', () => {
  const focus = vi.fn();
  const preventDefault = vi.fn();
  const querySelector = vi.fn().mockReturnValueOnce({}).mockReturnValue(null);
  vi.stubGlobal('document', { querySelector, getElementById: () => ({ focus }) });
  const handle = getHotkeyHandler([searchShortcut]);
  const event = {
    key: 'ы',
    code: 'KeyS',
    altKey: true,
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    preventDefault,
  } as unknown as KeyboardEvent;
  handle(event);
  expect(focus).not.toHaveBeenCalled();
  expect(preventDefault).not.toHaveBeenCalled();
  handle(event);
  expect(focus).toHaveBeenCalledOnce();
  expect(preventDefault).toHaveBeenCalledOnce();
});
