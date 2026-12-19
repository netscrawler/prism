export type Schema = {
  $schema?: string;
  type?: string;
  const?: string | number;
  enum?: string[];
  default?: string;
  properties?: Record<string, Schema>;
  additionalProperties?: false | Schema;
  required?: string[];
  oneOf?: Schema[];
  items?: Schema;
  minItems?: number;
  maxItems?: number;
  uniqueItems?: boolean;
  minLength?: number;
  maxLength?: number;
  pattern?: string;
};
