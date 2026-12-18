import { apiError, logout } from '../../../shared/api';

export async function requestLogout() {
  const result = await logout().catch((error: unknown) => ({ error, response: undefined }));
  return { confirmed: result.response?.status === 204, requestId: apiError(result).requestId };
}
