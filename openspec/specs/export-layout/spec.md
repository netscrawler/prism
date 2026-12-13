# export-layout Specification

## Purpose

Декларативное описание итогового вида отчёта: типизированные таблицы на входе, layout из вкладок, строк и блоков, виды графиков и свойства узла `snk.report`. Одно описание даёт все форматы, а его схема строится из реестра и подходит для визуального редактора.

## Requirements

### Requirement: Типизированная таблица
Таблица SHALL иметь упорядоченные колонки `{name,type}` и строки; тип колонки — один из `string`, `integer`, `number`, `boolean`, `date`, `datetime`, `duration`. Порядок колонок MUST сохраняться и задаётся источником или SQL.

#### Scenario: Порядок колонок
- **WHEN** таблица пришла с колонками `b`, `a`
- **THEN** рендеры и `columns` по умолчанию используют порядок `b`, `a`

### Requirement: Значения для выражений
Выражения CEL SHALL видеть значения приведённых типов: `date` и `datetime` — timestamp, `duration` — duration, `integer` — int, `number` — double, `boolean` — bool, `string` — string.

#### Scenario: Сравнение дат
- **WHEN** условие раскраски `value > timestamp('2026-01-01T00:00:00Z')` применяется к колонке `datetime`
- **THEN** выражение вычисляется без ошибки типа

### Requirement: Структура layout
Layout SHALL быть `{page, tabs?, rows?}`: либо `tabs:[{id,title,rows}]`, либо `rows` (одна неявная вкладка), но не оба. `id` вкладок и блоков уникальны в узле. Строка — `{blocks}`, ширина блока `w` 1–12, сумма `w` в строке не больше 12, блоки идут слева направо, высота строки — по самому высокому блоку.

#### Scenario: Вкладки и строки сразу
- **WHEN** layout содержит и `tabs`, и `rows`
- **THEN** описание не проходит проверку схемы

#### Scenario: Переполнение строки
- **WHEN** в строке блоки с `w` 8 и 6
- **THEN** описание отклоняется

### Requirement: Параметры страницы
`page` SHALL задавать `orientation: portrait|landscape` (формат всегда A4), `title` (по умолчанию `title` узла), `header` и `footer` — текст с подстановками `${CEL}`. Отступы фиксированы стилем системы.

#### Scenario: Альбомная страница
- **WHEN** `page.orientation: landscape`
- **THEN** документ имеет ширину альбомного A4

### Requirement: Набор блоков
Блоки SHALL быть только `table`, `chart`, `metric`, `text`, `heading`, `divider` с полями по EXP-BLK-02..06. В layout нет вычислений, кроме итогов и группировки таблицы. Блоков `raw_html`, `image` и go-template MUST NOT существовать. `heading` и `divider` занимают строку целиком.

#### Scenario: raw_html
- **WHEN** layout содержит блок `raw_html`
- **THEN** описание отклоняется как неизвестный блок

### Requirement: Действие по клику в описании
Блоки `table` и `chart` SHALL допускать необязательное `on_click` с ровно одним действием: `{action:"filter",param,field}`, `{action:"open_report",report,params}` или `{action:"url",url}` (URL только `http`/`https`, с подстановками `${CEL}`, где доступна `row`).

#### Scenario: URL со схемой javascript
- **WHEN** `on_click: {action:"url", url:"javascript:alert(1)"}`
- **THEN** описание отклоняется

### Requirement: Виды графиков
Блок `chart` SHALL поддерживать 14 видов: `line`, `area`, `bar`, `combo`, `scatter`, `bubble`, `pie`, `doughnut`, `funnel`, `treemap`, `heatmap`, `gauge`, `radar`, `sankey` с полями по таблице EXP-CHT-01, `legend: none|top|bottom|right`, `height: s|m|l`, `stacked` и `horizontal` там, где применимо. Цвет серии задаётся только именем из фиксированной палитры.

#### Scenario: Неизвестный вид
- **WHEN** `kind: candlestick`
- **THEN** описание отклоняется

#### Scenario: Цвет не из палитры
- **WHEN** у серии указан цвет `#ff0000`
- **THEN** описание отклоняется

### Requirement: Свойства узла snk.report
Узел `snk.report` SHALL иметь свойства `title`, `file_name`, `formats` и `layout`. `formats` — непустой набор без дублей из `html`, `pdf`, `png`, `xlsx`, `csv`, `text`. `file_name` очищается от путей и CR/LF, по умолчанию — имя отчёта; расширение и суффиксы добавляет движок.

#### Scenario: Дубль формата
- **WHEN** `formats: ["pdf","pdf"]`
- **THEN** описание отклоняется

#### Scenario: Путь в имени файла
- **WHEN** `file_name: "../x\r\ny"`
- **THEN** имя файла не содержит `/`, `..`, CR и LF

### Requirement: Реестр как источник схемы
Реестр блоков и видов графиков SHALL быть единственным источником JSON Schema 2020-12 свойств `snk.report`. Неизвестное поле MUST быть ошибкой. Новые блоки и виды MUST добавляться регистрацией в реестре.

#### Scenario: Неизвестное поле блока
- **WHEN** у блока `metric` есть поле `colour`
- **THEN** схема отклоняет описание с указанием пути поля
