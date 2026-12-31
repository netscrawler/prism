export function validateNewPassword(password: string): string | null {
  const length = [...password].length;
  if (length < 12 || length > 128 || new TextEncoder().encode(password).length > 512) {
    return 'Проверьте длину пароля.';
  }
  return null;
}

export function validateConfirmation(confirmation: string, password: string): string | null {
  return confirmation === password ? null : 'Пароли не совпадают.';
}
