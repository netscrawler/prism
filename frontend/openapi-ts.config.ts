import { defineConfig } from '@hey-api/openapi-ts';

export default defineConfig({
  input: '../docs/api/openapi.yaml',
  output: 'src/shared/api/generated',
  plugins: ['@hey-api/typescript', '@hey-api/sdk', '@hey-api/client-fetch'],
});
