import { expect, test, vi } from 'vitest';
import { intervals, schedule } from './refresh';

test('обновление однократное, с учётом TTL, пропуска пауз и отмены', () => {
  vi.useFakeTimers();
  try {
    expect(intervals).toEqual([1, 5, 15, 30, 60]);
    for (const interval of intervals) {
      const refresh = vi.fn();
      const elapsed = Math.max(10, interval) * 60000;
      const last = Date.now();
      const cancel = schedule(last, interval, 10, refresh);
      cancel();
      vi.advanceTimersByTime(elapsed * 3);
      expect(refresh).not.toHaveBeenCalled();
      schedule(last, interval, 10, refresh);
      vi.advanceTimersByTime(elapsed);
      expect(refresh).toHaveBeenCalledTimes(1);
      schedule(Date.now(), interval, 10, refresh);
      vi.advanceTimersByTime(elapsed - 1);
      expect(refresh).toHaveBeenCalledTimes(1);
      vi.advanceTimersByTime(1);
      expect(refresh).toHaveBeenCalledTimes(2);
    }
    const refresh = vi.fn();
    schedule(Date.now(), 0, 10, refresh);
    vi.runAllTimers();
    expect(refresh).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});
