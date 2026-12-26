import type { SecretCreateWritable, SecretReplaceWritable } from '../../../shared/api';

export type Input = SecretCreateWritable | SecretReplaceWritable;
export type Issues = Partial<Record<keyof SecretCreateWritable, string>>;

export const corrections = {
  name: 'Укажите от 1 до 128 символов без управляющих знаков и пробелов по краям.',
  host: 'Укажите хост без схемы, пути и данных пользователя. Допустим порт от 1 до 65535.',
  value: 'Введите от 1 до 65536 байт в UTF-8.',
};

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
      issues.name = corrections.name;
  }
  if (!validHost(input.host)) issues.host = corrections.host;
  if (!input.value || new TextEncoder().encode(input.value).length > 65536)
    issues.value = corrections.value;
  return issues;
}
