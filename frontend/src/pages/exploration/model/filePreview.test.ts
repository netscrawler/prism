import { expect, it } from 'vitest';
import { filePreview } from './filePreview';

it('сохраняет код как текст, читает кавычки, разделители и переносы внутри поля CSV', async () => {
  const csv = '\uFEFF"Код, ""№""",Продажи,Строка\r\n001,100,"А\r\nБ"\r\n1,200,В';
  expect(await filePreview(new File([csv], 'orders.csv'))).toEqual({
    count: 2,
    columns: ['Код, "№" — Текст', 'Продажи — Число', 'Строка — Текст'],
  });
});

it('учитывает только первые 20 строк вставки и не угадывает тип по пустым полям', async () => {
  const text = 'дата\tсумма\tкомментарий\n' + '2026-03-01\t2\t\n'.repeat(20) + 'другое\tХ\t42';
  expect(await filePreview(text)).toEqual({
    count: 20,
    columns: ['дата — Дата', 'сумма — Число', 'комментарий — Текст'],
  });
});

it('не использует оборванную запись на границе образца', async () => {
  expect(await filePreview('сумма\n2\n' + 'X'.repeat(70000))).toEqual({
    count: 1,
    columns: ['сумма — Число'],
  });
});

it('учитывает последнюю строку с пустой ячейкой без перевода строки', async () => {
  expect(await filePreview('сумма\tкод\n5\t')).toMatchObject({
    count: 1,
    columns: ['сумма — Число', 'код — Текст'],
  });
});
