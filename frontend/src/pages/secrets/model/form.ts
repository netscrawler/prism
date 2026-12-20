import type { SecretCreateWritable, SecretReplaceWritable } from '../../../shared/api';

export type Input = SecretCreateWritable | SecretReplaceWritable;
export type Issues = Partial<Record<keyof SecretCreateWritable, string>>;

function validHost(host: string) {
  if (!host || host === '.' || /[\s/\\@?#%]/.test(host)) return false;
  if (!host.startsWith('[') && host.indexOf(':') !== host.lastIndexOf(':'))
    return URL.canParse('https://[' + host + ']');
  return !host.endsWith(':') && !/:0+$/.test(host) && URL.canParse('https://' + host);
}

export function secretErrors(input: Input) {
  const issues: Issues = {};
  if ('name' in input) {
    const { name } = input;
    if (!name || name !== name.trim() || Array.from(name).length > 128 || /\p{Cc}/u.test(name))
      issues.name = 'Укажите от 1 до 128 символов без управляющих знаков и пробелов по краям.';
  }
  if (!validHost(input.host))
    issues.host =
      'Укажите хост без схемы, пути и данных пользователя. Допустим порт от 1 до 65535.';
  if (!input.value || new TextEncoder().encode(input.value).length > 65536)
    issues.value = 'Введите от 1 до 65536 байт в UTF-8.';
  return issues;
}
