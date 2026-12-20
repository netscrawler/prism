export function fieldIssue(
  types: Map<string, string> | undefined,
  field: string,
  parameter?: string,
) {
  if (!field || !types?.size) return;
  if (!types.has(field)) return 'Во входной таблице нет поля «' + field + '».';
  const type = types.get(field);
  if (type && parameter && type !== parameter && !(type === 'integer' && parameter === 'number'))
    return 'Тип поля ' + type + ' не подходит параметру ' + parameter + '.';
}

export function validAddress(value: string) {
  return /^https?:\/\/[^\s/?#\\]+/i.test(value) && (value.includes('${') || URL.canParse(value));
}
