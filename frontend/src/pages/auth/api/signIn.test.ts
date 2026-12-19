import { beforeEach, expect, it, vi } from 'vitest';
import { signIn } from './signIn';

vi.hoisted(() => vi.stubGlobal('location', new URL('https://cabinet.test/')));

const fetch = vi.fn<(request: Request) => Promise<Response>>();

beforeEach(() => vi.stubGlobal('fetch', fetch.mockReset()));

it.each([
  () => new Response(null, { status: 204, headers: { 'X-Request-ID': 'test-request' } }),
  () =>
    Response.json(
      { csrf_token: 'test-csrf', must_change_password: false },
      { headers: { 'X-Request-ID': 'test-request' } },
    ),
])(
  'при неполном успешном ответе предлагает проверить сессию без повтора входа',
  async (response) => {
    fetch.mockResolvedValueOnce(response());
    const result = await signIn(
      { login: 'viewer', password: 'test-password' },
      new AbortController().signal,
    );
    expect(result.me).toBeUndefined();
    expect(result.error).toMatchObject({ verifySession: true, requestId: 'test-request' });
    expect(fetch).toHaveBeenCalledTimes(1);
  },
);
