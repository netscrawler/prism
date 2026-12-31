import { executionKey } from './tabs';
import { expect, it } from 'vitest';
import { pipelineBatch, readPipeline, replacePipeline, type Tab } from './pipeline';

const tab: Tab = {
  id: 'tab',
  state: { explorationId: 'example' },
  steps: [
    {
      id: 'one',
      mode: 'pipeline',
      execution: 'source',
      query: { sql: 'select @secret_p1, @p2', connection: 'sales', params: { p2: '12' } },
    },
    {
      id: 'two',
      mode: 'pipeline',
      execution: 'duckdb',
      inputs: ['one'],
      query: { sql: 'select * from input;', params: {} },
    },
  ],
};

it('выполняет только выбранные шаги и требует повторного ввода секрета', () => {
  const steps = readPipeline(tab)!;
  expect(() => pipelineBatch(tab, steps, {})).toThrow('secret_p1');
  const secrets = { 'one:secret_p1': 'private' };
  expect(pipelineBatch(tab, steps.slice(0, 1), secrets)).toHaveLength(1);
  expect(pipelineBatch(tab, steps, secrets)).toMatchObject([
    { kind: 'postgres', connection: 'sales', params: { secret_p1: 'private', p2: '12' } },
    { kind: 'duckdb', previous: true, sql: 'select * from input', exploration_id: 'example' },
  ]);
  expect(JSON.stringify(steps)).not.toContain('private');
});

it('отклоняет чужой вход, некорректный черновик и несколько запросов одного шага', () => {
  const [first, second] = readPipeline(tab)!;
  expect(
    readPipeline({ ...tab, steps: [first!, { ...second!, inputs: ['other'] }] }),
  ).toBeUndefined();
  expect(readPipeline({ ...tab, steps: [{ ...first!, query: null }] })).toBeUndefined();
  expect(
    readPipeline({
      ...tab,
      steps: [{ ...first!, query: { sql: 'select @token', params: { token: 'value' } } }],
    }),
  ).toBeUndefined();
  expect(() =>
    pipelineBatch(tab, [{ ...first!, query: { ...first!.query, sql: 'select 1; select 2' } }], {}),
  ).toThrow('один');
});

it('после отмены удаления возвращает шаг перед его потребителем', () => {
  const original = readPipeline(tab)!;
  const third = { ...original[1]!, id: 'three', inputs: ['two'] };
  const withoutSecond = replacePipeline(tab, [original[0]!, { ...third, inputs: ['one'] }]);
  const restored = replacePipeline(withoutSecond, [...original, third]);
  expect(readPipeline(restored)).toEqual([...original, third]);
});

it('сопоставляет ответ только с исполненным префиксом пайплайна', () => {
  const original = { ...tab, state: { ...tab.state, pipeline: true } };
  const [first, second] = readPipeline(original)!;
  const edited = replacePipeline(original, [
    first!,
    { ...second!, query: { ...second!.query, sql: 'select 42' } },
  ]);
  expect(executionKey(edited, 0)).toEqual(executionKey(original, 0));
  expect(executionKey(edited, 1)).not.toEqual(executionKey(original, 1));
  expect(
    executionKey({ ...original, state: { ...original.state, explorationId: 'another' } }, 0),
  ).not.toEqual(executionKey(original, 0));
});
