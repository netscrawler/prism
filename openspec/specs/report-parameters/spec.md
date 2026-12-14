# report-parameters Specification

## Purpose

Объявленные параметры отчёта: типизированные входные значения запуска, которые проверяются в одном месте для всех путей запуска и доступны в выражениях, SQL и Lua без подстановки текста в запросы.

## Requirements

### Requirement: Объявление параметров
`parameters` SHALL быть массивом объявлений `{name, title?, description?, type, required?, default?, enum?, options_from?, minimum?, maximum?, pattern?}`. `name` — `[a-z][a-z0-9_]{0,63}`, уникально; имена `period_from` и `period_to` зарезервированы. `type` — `string`, `integer`, `number`, `boolean`, `date` или `datetime`. Типа `secret` нет.

#### Scenario: Зарезервированное имя
- **WHEN** параметр называется `period_from`
- **THEN** ошибка проверки описания

#### Scenario: Тип secret
- **WHEN** у параметра `type: "secret"`
- **THEN** ошибка проверки описания

### Requirement: Ограничения параметра
`enum` SHALL допускаться для `string` и `integer`, `minimum`/`maximum` — для числовых типов, `date` и `datetime`, `pattern` (RE2) — для `string`. `options_from` и `enum` взаимоисключаются. `default` MUST проходить те же проверки, что значение.

#### Scenario: Pattern у числа
- **WHEN** у параметра типа `integer` задан `pattern`
- **THEN** ошибка проверки описания

#### Scenario: Неверный default
- **WHEN** `enum: ["msk","spb"]`, `default: "nsk"`
- **THEN** ошибка проверки описания по пути `default`

### Requirement: Проверка значений
Значения параметров SHALL проверяться одной функцией для всех путей запуска. Ошибки возвращаются все сразу с кодами `param_unknown`, `param_missing`, `param_type`, `param_enum`, `param_range`, `param_pattern` и путём `/params/<name>`. Неизвестное имя MUST отклоняться, а не игнорироваться.

#### Scenario: Три ошибки
- **WHEN** передан неизвестный `foo`, не передан обязательный `region`, а `limit` — строка
- **THEN** ответ содержит три ошибки: `param_unknown`, `param_missing`, `param_type`

### Requirement: Доступ к значениям
Значения SHALL быть доступны в CEL параметров источников и `evaluation` как `params.<name>`, в SQL — как однострочная таблица `_params` со столбцами по объявлениям, в Lua — как глобальная таблица `params`. Текстовая подстановка значений в SQL MUST NOT выполняться.

#### Scenario: Фильтр в SQL
- **WHEN** `xf.sql` содержит `select * from orders where region = (select region from _params)` и `region = "msk"`
- **THEN** результат содержит только строки `msk`

#### Scenario: Попытка инъекции
- **WHEN** значение параметра `x' or '1'='1`
- **THEN** оно используется как строковое значение, текст SQL не меняется

### Requirement: Источник значений
Запуск из ЛК, включая живой запрос, SHALL брать значения из тела запуска; cron, публичная ссылка и бот — только значения по умолчанию. Снимок запуска SHALL хранить итоговые значения и источник каждого (`request` или `default`).

#### Scenario: Cron
- **WHEN** отчёт с параметром `region` (default `msk`) запускается по cron
- **THEN** снимок содержит `region = msk` с источником `default`

### Requirement: Обязательный параметр без значения по умолчанию
Отчёт с обязательным параметром без `default` MUST NOT связываться с кроном и получать публичную ссылку (422 `param_missing`). Бот SHALL показывать такой отчёт, но на запуск отвечать, что отчёт запускается только из ЛК.

#### Scenario: Связь с кроном
- **WHEN** отчёт с обязательным `region` без default сохраняется со ссылкой на крон
- **THEN** сохранение отклоняется с `param_missing`

#### Scenario: Бот
- **WHEN** пользователь запускает такой отчёт из бота
- **THEN** бот отвечает, что отчёт запускается только из личного кабинета, запуск не создаётся
