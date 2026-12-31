import { describe, expect, it } from 'vitest';
import { validateConfirmation, validateNewPassword } from './password';

describe('новый локальный пароль', () => {
  it.each([
    ['a'.repeat(11), false],
    ['a'.repeat(12), true],
    ['a'.repeat(128), true],
    ['a'.repeat(129), false],
    ['я'.repeat(12), true],
    ['𐐷'.repeat(11), false],
    ['𐐷'.repeat(12), true],
    ['𐐷'.repeat(128), true],
    ['𐐷'.repeat(129), false],
    [' пароль1234 ', true],
    [' '.repeat(12), true],
    ['e\u0301'.repeat(6), true],
  ])('проверяет исходное значение %j', (password, valid) => {
    expect(validateNewPassword(password) === null).toBe(valid);
  });

  it('различает ошибку длины и несовпадение подтверждения', () => {
    expect(validateNewPassword('abc')).toBe('Проверьте длину пароля.');
    expect(validateConfirmation('xyz', 'abc')).toBe('Пароли не совпадают.');
  });

  it('проверяет верхнюю границу UTF-8 на символах по четыре байта', () => {
    const password = '𐐷'.repeat(128);
    expect(new TextEncoder().encode(password)).toHaveLength(512);
    expect(validateNewPassword(password)).toBeNull();
    expect(validateNewPassword(password + 'a')).not.toBeNull();
  });

  it('сравнивает новый пароль и подтверждение без преобразований', () => {
    const password = ' e\u0301 пароль123 ';
    expect(validateConfirmation(password, password)).toBeNull();
    expect(validateConfirmation(password.trim(), password)).not.toBeNull();
    expect(validateConfirmation(password.normalize(), password)).not.toBeNull();
  });
});
