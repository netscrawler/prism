const passwordLength = 'Введите от 12 до 128 символов. Размер пароля не должен превышать 512 байт.';

export function validateNewPassword(password: string): string | null {
  const length = [...password].length;
  if (length < 12 || length > 128 || new TextEncoder().encode(password).length > 512) {
    return passwordLength;
  }
  return null;
}

export function validateConfirmation(confirmation: string, password: string): string | null {
  return confirmation === password ? null : 'Пароли не совпадают.';
}
