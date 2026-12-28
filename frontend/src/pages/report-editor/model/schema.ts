export type Schema = {
  $schema?: string;
  $ref?: string;
  $defs?: Record<string, Schema>;
  then?: Schema;
  type?: string;
  const?: string | number;
  enum?: string[];
  default?: string | number;
  properties?: Record<string, Schema>;
  additionalProperties?: false | Schema;
  required?: string[];
  oneOf?: Schema[];
  items?: Schema;
  minimum?: number;
  maximum?: number;
  minItems?: number;
  maxItems?: number;
  uniqueItems?: boolean;
  minLength?: number;
  maxLength?: number;
  pattern?: string;
};

const units: Record<string, string> = {
  '/live/cache_ttl_minutes': 'минут',
  '/history/days': 'дней',
  '/history/max_versions': 'версий',
};

export function limitHint(properties: Record<string, Schema>, path: string) {
  if (!Object.hasOwn(units, path)) return;
  const [, section, key] = path.split('/');
  const rule = properties[section!]?.properties?.[key!];
  if (rule?.minimum === undefined || rule.maximum === undefined) return;
  const maximum = rule.maximum.toLocaleString('ru-RU').replaceAll('\u00a0', ' ');
  return `Введите целое число от ${rule.minimum} до ${maximum} ${units[path]}.`;
}
