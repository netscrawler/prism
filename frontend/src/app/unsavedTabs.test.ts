import { afterEach, expect, it, vi } from 'vitest';
import { checkTabs, markUnsaved } from './unsavedTabs';

afterEach(() => vi.unstubAllGlobals());

it('видит только чужие правки этой сессии до освобождения отметки', async () => {
  const held: LockInfo[] = [];
  vi.stubGlobal('navigator', {
    locks: {
      async request(name: string, options: LockOptions, hold: LockGrantedCallback<void>) {
        expect(options.mode).toBe('shared');
        held.push({ name });
        await hold(null);
        held.pop();
      },
      query: async () => ({ held }),
    },
  });
  const release = markUnsaved('test-csrf');
  await vi.waitFor(() => expect(held).toHaveLength(1));
  expect(held[0]?.name).not.toContain('test-csrf');
  const result = vi.fn();
  checkTabs('other-session', false, result);
  await vi.waitFor(() => expect(result).toHaveBeenLastCalledWith('clean'));
  checkTabs('test-csrf', false, result);
  await vi.waitFor(() => expect(result).toHaveBeenLastCalledWith('other'));
  checkTabs('test-csrf', true, result);
  await vi.waitFor(() => expect(result).toHaveBeenLastCalledWith('clean'));
  release();
  await vi.waitFor(() => expect(held).toHaveLength(0));
});

it('не продолжает выход после отмены проверки и предупреждает без Web Locks', async () => {
  vi.stubGlobal('navigator', {});
  const result = vi.fn();
  const cancel = checkTabs('old-session', false, result);
  cancel();
  checkTabs('new-session', false, result);
  await vi.waitFor(() => expect(result).toHaveBeenCalledWith('unknown'));
  expect(result).toHaveBeenCalledTimes(1);
});

it('учитывает незавершённую регистрацию другой вкладки даже при местных правках', async () => {
  vi.stubGlobal('navigator', {
    locks: { request: () => new Promise(() => {}), query: async () => ({ held: [] }) },
  });
  const release = markUnsaved('same-session');
  try {
    const result = vi.fn();
    checkTabs('same-session', true, result);
    await vi.waitFor(() => expect(result).toHaveBeenCalledWith('unknown'));
  } finally {
    release();
  }
});
