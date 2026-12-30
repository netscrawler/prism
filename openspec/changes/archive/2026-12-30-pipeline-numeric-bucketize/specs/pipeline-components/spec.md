# Spec Delta

## ADDED Requirements

### Requirement: Компонент разбиения чисел на интервалы
Каталог SHALL предоставлять «Разбиение на интервалы» (xf.num.bucketize) в «Обработке» с одним прямым входом и одной выходной таблицей под output либо ID узла.

#### Scenario: Свойства разбиения
- **WHEN** редактор запрашивает схему xf.num.bucketize
- **THEN** обязательны table и column, доступны output_column и output, для равных интервалов предусмотрены числа low, high и целое buckets, для ручных порогов предусмотрены строки bounds и labels
