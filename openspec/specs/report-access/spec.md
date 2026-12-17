# report-access Specification

## Purpose

Назначение аудитории отчёта: признак «для всех» и группы доступа меняются отдельной операцией, а открытие отчёта всем требует полномочия публикации.

## Requirements

### Requirement: Назначение доступа
`PUT /api/v1/reports/{id}/access` `{all, groups}` SHALL полностью заменять назначение доступа при совпадении `If-Match`, не создавать новую версию DSL, увеличивать revision и писаться в аудит. Доступно admin и editor.

#### Scenario: ETag после смены доступа
- **WHEN** editor меняет группы отчёта
- **THEN** прежний ETag отчёта больше не принимается правкой DSL

### Requirement: Полномочие публикации
Переход `all` из false в true SHALL требовать `publish_reports` (у admin — неявно); без него — 403, назначение не меняется. Запрос, сохраняющий `all=true`, и изменение групп MUST NOT требовать полномочия. Снять `all` может любой editor.

#### Scenario: Открытие без полномочия
- **WHEN** editor без `publish_reports` ставит `all: true` отчёту с `all: false`
- **THEN** ответ 403

#### Scenario: Группы при уже открытом
- **WHEN** editor без полномочия меняет группы отчёта с `all: true`, оставляя `all: true`
- **THEN** изменение применяется
