// Package component описывает встроенные узлы графа отчёта.
package component

import (
	"cmp"
	"maps"
	"slices"

	"prism/internal/connection"
	"prism/internal/export/layout"
)

// Kind определяет роль узла в графе.
type Kind string

const (
	// Source получает исходную таблицу.
	Source Kind = "source"
	// Transform преобразует таблицы входов.
	Transform Kind = "transform"
	// Check проверяет таблицы входов.
	Check Kind = "check"
	// Sink формирует результат отчёта.
	Sink Kind = "sink"
)

// InputRule задаёт допустимое число входов. Max равный -1 означает отсутствие верхней границы.
type InputRule struct {
	Min     int  `json:"min"`
	Max     int  `json:"max"`
	Ordered bool `json:"ordered"`
}

// ConnectionRule описывает допустимые виды и значение подключения по умолчанию.
type ConnectionRule struct {
	Required bool              `json:"required"`
	Optional bool              `json:"optional"`
	Kinds    []connection.Kind `json:"kinds"`
	Default  string            `json:"default,omitempty"`
	// InlineProperty задаёт свойство, которое можно указать вместо имени подключения.
	InlineProperty string `json:"inline_property,omitempty"`
}

// Resolve возвращает явное имя подключения либо имя по умолчанию.
func (rule ConnectionRule) Resolve(name string) string {
	return cmp.Or(name, rule.Default)
}

// ValidateKind сверяет вид найденного подключения с видами компонента.
func (rule ConnectionRule) ValidateKind(
	kind connection.Kind,
) *layout.FieldError {
	if slices.Contains(rule.Kinds, kind) {
		return nil
	}

	return &layout.FieldError{
		Path:    "/connection",
		Code:    "connection_kind_mismatch",
		Message: "Вид подключения не подходит компоненту.",
	}
}

// Def объединяет описание компонента, схему свойств и правила графа.
type Def struct {
	Name        string
	Kind        Kind
	Title       string
	Description string
	Schema      func() map[string]any
	Inputs      InputRule
	Connection  ConnectionRule
	// Outputs равен -1, если имена и число таблиц задаются узлом.
	Outputs  int
	Validate func(properties []byte, inputTables []string) []layout.FieldError
}

const (
	// DatasetSource читает опубликованную таблицу без собственного подключения.
	DatasetSource = "src.dataset"
)

var definitions = map[string]Def{
	"src.appmetrica": source(
		"src.appmetrica",
		"AppMetrica",
		"Загружает отчёт AppMetrica.",
		singleton(connection.AppMetrica),
		cardSchema,
	),
	DatasetSource: source(
		DatasetSource,
		"Набор данных",
		"Получает таблицу из опубликованной версии набора.",
		ConnectionRule{},
		datasetSchema,
	),
	"src.grafana_alerts": source(
		"src.grafana_alerts",
		"Оповещения Grafana",
		"Читает правила и состояние оповещений Grafana.",
		named(connection.Grafana),
		grafanaSchema,
	),
	"src.http": {
		Name:        "src.http",
		Kind:        Source,
		Title:       "HTTP",
		Description: "Загружает данные по HTTP.",
		Schema:      httpSchema,
		Connection: ConnectionRule{
			Optional:       true,
			Kinds:          []connection.Kind{connection.HTTP},
			InlineProperty: cardUUID,
		},
		Outputs:  1,
		Validate: validateHTTP,
	},
	"src.jira": source("src.jira", "Jira", "Находит задачи Jira по JQL.",
		singleton(connection.Jira), cardSchema),
	"src.metabase": source(
		"src.metabase",
		"Metabase",
		"Выполняет карточку Metabase.",
		singleton(connection.Metabase),
		cardSchema,
	),
	"src.postgres": source(
		"src.postgres",
		"PostgreSQL",
		"Выполняет запрос PostgreSQL.",
		named(connection.Postgres),
		querySchema,
	),
	"src.prometheus": source(
		"src.prometheus",
		"Prometheus",
		"Выполняет запрос PromQL.",
		named(connection.Prometheus),
		querySchema,
	),
	"src.zabbix": {
		Name:        "src.zabbix",
		Kind:        Source,
		Title:       "Zabbix",
		Description: "Читает данные через API Zabbix.",
		Connection:  named(connection.Zabbix),
		Schema:      querySchema,
		Outputs:     1,
		Validate:    validateZabbix,
	},
	"xf.project": fieldList(
		"xf.project",
		"Выбор полей",
		"Оставляет выбранные поля в указанном порядке.",
	),
	"xf.dropcol": fieldList(
		"xf.dropcol",
		"Удаление полей",
		"Удаляет выбранные поля, сохраняя порядок остальных.",
	),
	"xf.reorder": fieldList(
		"xf.reorder",
		"Порядок полей",
		"Ставит выбранные поля первыми в указанном порядке.",
	),
	"xf.rename": {
		Name:        "xf.rename",
		Kind:        Transform,
		Title:       "Переименование полей",
		Description: "Меняет имена полей, сохраняя их порядок и типы.",
		Schema:      renameSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.cast": {
		Name:        "xf.cast",
		Kind:        Transform,
		Title:       "Смена типов полей",
		Description: "Меняет типы выбранных полей, сохраняя их имена и порядок.",
		Schema:      castSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.addcol": {
		Name:        "xf.addcol",
		Kind:        Transform,
		Title:       "Добавление поля",
		Description: "Вычисляет новое поле по выражению из полей и констант.",
		Schema:      addColumnSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.coalesce": {
		Name:        "xf.coalesce",
		Kind:        Transform,
		Title:       "Заполнение NULL",
		Description: "Добавляет поле с первым значением, отличным от NULL.",
		Schema:      coalesceSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.uuid": {
		Name:        "xf.uuid",
		Kind:        Transform,
		Title:       "Добавить UUID",
		Description: "Добавляет каждой строке случайный UUID. При каждой пробе и запуске значения меняются.",
		Schema:      func() map[string]any { return generatedColumnSchema("row_id") },
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.surrogatekey": {
		Name:        "xf.surrogatekey",
		Kind:        Transform,
		Title:       "Суррогатный ключ",
		Description: "Добавляет стабильный хеш или порядковый номер строки по выбранным полям.",
		Schema:      surrogateKeySchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.compare": {
		Name:        "xf.compare",
		Kind:        Transform,
		Title:       "Сравнение полей",
		Description: "Сравнивает два поля в каждой строке и добавляет логическое поле.",
		Schema:      compareSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.filter": {
		Name:        "xf.filter",
		Kind:        Transform,
		Title:       "Фильтр строк",
		Description: "Оставляет строки, которые подходят под условия, или все остальные.",
		Schema:      filterSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.distinct": {
		Name:        "xf.distinct",
		Kind:        Transform,
		Title:       "Уникальные строки",
		Description: "Удаляет полные дубли или оставляет одну строку для каждого сочетания ключевых полей.",
		Schema:      distinctSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.sort": {
		Name:        "xf.sort",
		Kind:        Transform,
		Title:       "Сортировка",
		Description: "Упорядочивает строки по одному или нескольким полям.",
		Schema:      sortSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.topn": {
		Name:        "xf.topn",
		Kind:        Transform,
		Title:       "Первые N строк",
		Description: "Оставляет первые строки в заданном или исходном порядке.",
		Schema:      sliceSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.skip": {
		Name:        "xf.skip",
		Kind:        Transform,
		Title:       "Пропустить N строк",
		Description: "Пропускает первые строки в заданном или исходном порядке.",
		Schema:      sliceSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.rank.filter": {
		Name:        "xf.rank.filter",
		Kind:        Transform,
		Title:       "Первые N строк в группе",
		Description: "Отбирает первые строки каждой группы по заданным ключам и сохраняет порядок входа.",
		Schema:      rankFilterSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.fill_forward": {
		Name:        "xf.fill_forward",
		Kind:        Transform,
		Title:       "Заполнить предыдущим",
		Description: "Берёт ближайшее предыдущее значение в группе для замены NULL.",
		Schema:      fillSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.fill_backward": {
		Name:        "xf.fill_backward",
		Kind:        Transform,
		Title:       "Заполнить следующим",
		Description: "Берёт ближайшее следующее значение в группе для замены NULL.",
		Schema:      fillSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.fill_constant": {
		Name:        "xf.fill_constant",
		Kind:        Transform,
		Title:       "Заполнить константой",
		Description: "Заменяет NULL заданным значением того же типа, что и поле.",
		Schema:      fillConstantSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.sample": {
		Name:        "xf.sample",
		Kind:        Transform,
		Title:       "Случайная выборка",
		Description: "Выбирает случайные строки без возвращения и сохраняет их исходный порядок.",
		Schema:      sampleSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.groupby": grouping(
		"xf.groupby", "Группировка",
		"Рассчитывает показатели по группам или по всей таблице.",
	),
	"xf.rollup": grouping(
		"xf.rollup", "Подытоги по иерархии",
		"Рассчитывает показатели по уровням иерархии ключей и общий итог.",
	),
	"xf.cube": grouping(
		"xf.cube", "Подытоги по сочетаниям",
		"Рассчитывает показатели для всех сочетаний ключей и общий итог.",
	),
	groupWindow: window(
		groupWindow, "Итог по группе",
		"Добавляет к каждой строке итог по всей группе.",
	),
	"xf.cumulative": window(
		"xf.cumulative", "Нарастающий итог",
		"Считает итог от начала группы до текущей строки включительно.",
	),
	"xf.rownum": window(
		"xf.rownum", "Номер строки",
		"Нумерует строки с единицы в каждой группе.",
	),
	"xf.rank": window(
		"xf.rank", "Ранг",
		"Даёт равным ключам одно место и пропускает занятые места.",
	),
	"xf.denserank": window(
		"xf.denserank", "Плотный ранг",
		"Даёт равным ключам одно место и нумерует места без пропусков.",
	),
	"xf.ntile": window(
		"xf.ntile",
		"Номер части",
		"Делит строки группы на близкие по размеру части и нумерует их с единицы.",
	),
	"xf.lead": window(
		"xf.lead", "Следующее значение",
		"Берёт значение поля со смещением вперёд в пределах группы.",
	),
	"xf.lag": window(
		"xf.lag", "Предыдущее значение",
		"Берёт значение поля со смещением назад в пределах группы.",
	),
	"xf.first": window(
		"xf.first", "Первое значение",
		"Берёт значение поля из первой строки группы.",
	),
	"xf.last": window(
		"xf.last", "Последнее значение",
		"Берёт значение поля из последней строки группы.",
	),
	"xf.split": stringTransform(
		"xf.split",
		"Разбить в список",
		"Делит значение поля по разделителю или по символам и возвращает список частей.",
	),
	regexReplace: stringTransform(
		regexReplace,
		"Замена по регулярному выражению",
		"Заменяет все совпадения с регулярным выражением. Пустая замена удаляет их.",
	),
	regexExtract: stringTransform(
		regexExtract,
		"Извлечение по регулярному выражению",
		"Извлекает первое совпадение, одну группу или несколько групп с именами.",
	),
	"xf.regex.match": stringTransform(
		"xf.regex.match",
		"Поиск по регулярному выражению",
		"Проверяет, есть ли в значении поля совпадение с регулярным выражением.",
	),
	"xf.text.replace": stringTransform(
		"xf.text.replace",
		"Замена текста",
		"Заменяет все вхождения текста с учётом регистра. Пустая замена удаляет их.",
	),
	"xf.text.match": stringTransform(
		"xf.text.match",
		"Поиск текста",
		"Проверить, содержит ли поле текст, начинается или заканчивается им. Результат добавляется справа в логическое поле.",
	),
	numericBucket: stringTransform(
		numericBucket,
		"Разбиение на интервалы",
		"Возвращает номер равного интервала или подпись группы по заданным порогам.",
	),
	"xf.num.sqrt": stringTransform(
		"xf.num.sqrt",
		"Квадратный корень",
		"Извлекает квадратный корень числа. Для отрицательных и неконечных значений возвращает NULL.",
	),
	numericPower: stringTransform(
		numericPower,
		"Возведение в степень",
		"По умолчанию возводит число в квадрат. При переполнении или недопустимом основании возвращает NULL.",
	),
	numericLog: stringTransform(
		numericLog,
		"Логарифм",
		"Без основания вычисляет натуральный логарифм. Для неположительных и неконечных значений возвращает NULL.",
	),
	"xf.num.abs": stringTransform(
		"xf.num.abs",
		"Модуль числа",
		"Вычисляет модуль числа. Для целых длиннее 38 цифр и неконечных значений возвращает NULL.",
	),
	numericMod: stringTransform(
		numericMod,
		"Остаток от деления",
		"Вычисляет остаток от деления числового поля на константу. Знак остатка совпадает со знаком делимого.",
	),
	numericRound: stringTransform(
		numericRound,
		"Округление",
		"Округляет числа в выбранном поле до заданного разряда. Половины округляет от нуля.",
	),
	dateEpoch: stringTransform(
		dateEpoch,
		"Время Unix",
		"Переводит дату и время в секунды с 1 января 1970 года UTC и обратно.",
	),
	"xf.dt.now": {
		Name:        "xf.dt.now",
		Kind:        Transform,
		Title:       "Момент расчёта",
		Description: "Добавляет всем строкам одно и то же время расчёта в UTC.",
		Schema:      func() map[string]any { return generatedColumnSchema("loaded_at") },
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	dateBin: stringTransform(
		dateBin,
		"Начало интервала",
		"Возвращает начало интервала для каждой строки. По умолчанию интервал равен пяти минутам.",
	),
	dateZone: stringTransform(
		dateZone,
		"Часовой пояс",
		"Переводит дату или местное время в момент, а момент — в местное время выбранного пояса.",
	),
	dateTrunc: stringTransform(
		dateTrunc,
		"Начало периода",
		"Возвращает начало выбранного периода. Неделя начинается в понедельник. Для моментов использует UTC.",
	),
	dateAdd: stringTransform(
		dateAdd,
		"Сдвиг даты",
		"Прибавляет указанный интервал к дате. Отрицательное число сдвигает дату назад. Для моментов использует UTC.",
	),
	dateDiff: stringTransform(
		dateDiff,
		"Разность дат",
		"Считает разность от начала до конца в выбранных единицах и добавляет поле справа.",
	),
	"xf.dt.extract": stringTransform(
		"xf.dt.extract",
		"Извлечение части даты",
		"Возвращает выбранную часть даты или времени числом. Для моментов использует UTC.",
	),
	"xf.dt.format": stringTransform(
		"xf.dt.format",
		"Форматирование даты и времени",
		"Преобразует дату или время в текст. Моменты выводит в UTC. Форматы со смещением подходят только для моментов.",
	),
	"xf.dt.parse": stringTransform(
		"xf.dt.parse",
		"Разбор даты и времени",
		"Разбирает дату, дату со временем или момент со смещением. При несовпадении с форматом возвращает NULL.",
	),
	"xf.text.tocolumns": stringTransform(
		"xf.text.tocolumns",
		"Разбить на поля",
		"Разделяет текст по заданному разделителю и добавляет части справа в новые поля. Пустые и недостающие части дают NULL, лишние пропускаются.",
	),
	"xf.text.strip_html": stringTransform(
		"xf.text.strip_html",
		"Удаление HTML-тегов",
		"Извлекает текст без тегов и содержимого script и style. Декодирует HTML-сущности один раз. Разделяет текст пробелом на границах блоков и на месте br.",
	),
	"xf.text.slug": stringTransform(
		"xf.text.slug",
		"Преобразование в slug",
		"Записывает русские буквы латиницей и разделяет слова дефисами. Например, «Отчёт за 2026» превращается в «otchet-za-2026».",
	),
	"xf.text.repeat": stringTransform(
		"xf.text.repeat",
		"Повтор строки",
		"Повторяет значение поля заданное число раз без разделителя. Ноль повторов даёт пустую строку. NULL сохраняется.",
	),
	"xf.text.reverse": stringTransform(
		"xf.text.reverse",
		"Разворот строки",
		"Меняет порядок символов в строке на обратный. Сохраняет пробелы, пустые строки и NULL.",
	),
	"xf.text.padding": stringTransform(
		"xf.text.padding",
		"Дополнение строки",
		"Дополняет строку слева или справа до заданной длины. Лишние символы обрезает с конца.",
	),
	"xf.text.base64": stringTransform(
		"xf.text.base64",
		"Base64",
		"Кодирует текст UTF-8 в Base64 или декодирует его и добавляет результат справа.",
	),
	"xf.text.similarity": stringTransform(
		"xf.text.similarity",
		"Сходство строк",
		"Сравнивает два текстовых поля и добавляет справа расстояние или коэффициент сходства.",
	),
	"xf.url.parse": stringTransform(
		"xf.url.parse",
		"Разбор URL",
		"Добавляет справа текстовое поле с выбранной частью URL. По умолчанию извлекает хост.",
	),
	"xf.hash": stringTransform("xf.hash", "Хеш поля",
		"Добавляет справа хеш выбранного поля и сохраняет исходные значения."),
	"xf.format": stringTransform("xf.format", "Форматировать значение",
		"Преобразует значение поля в текст по шаблону для следующих узлов."),
	"xf.concat": stringTransform(
		"xf.concat",
		"Добавить суффикс",
		"Дописывает текст в конец значения. Для NULL возвращает только суффикс.",
	),
	"xf.trim": stringTransform("xf.trim", "Убрать пробелы по краям",
		"Удаляет пробелы в начале и конце строки."),
	"xf.case": stringTransform("xf.case", "Изменить регистр",
		"Меняет регистр текста или начинает каждое слово с заглавной буквы."),
	"xf.length": stringTransform("xf.length", "Длина строки",
		"Считает символы или байты UTF-8."),
	"xf.substring": stringTransform("xf.substring", "Подстрока",
		"Извлекает часть строки по начальной позиции и длине в символах."),
	"xf.sessionize": {
		Name:        "xf.sessionize",
		Kind:        Transform,
		Title:       "Сессии событий",
		Description: "Начинает новую сессию, если пауза между событиями больше заданного порога.",
		Schema:      sessionizeSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.approx.quantile": {
		Name:        "xf.approx.quantile",
		Kind:        Transform,
		Title:       "Приближённый квантиль",
		Description: "Оценивает квантиль числового поля по группам или по всей таблице.",
		Schema:      approxQuantileSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.count": {
		Name:        "xf.count",
		Kind:        Transform,
		Title:       "Количество строк",
		Description: "Возвращает число всех строк таблицы в поле row_count.",
		Schema:      countSchema,
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	},
	"xf.join": join(
		"xf.join", "Соединить таблицы",
		"Соединяет таблицы по ключам. Возвращает все пары совпавших строк.",
	),
	"xf.join.cross": join(
		"xf.join.cross",
		"Все пары строк",
		"Соединяет каждую строку слева с каждой строкой справа. До 100 000 пар.",
	),
	"xf.lookup": join(
		"xf.lookup", "Дополнить из справочника",
		"Сохраняет все строки слева и добавляет каждое совпадение справа.",
	),
	"xf.semi": join(
		"xf.semi", "Оставить совпадения",
		"Оставляет строки слева, для которых есть совпадение справа.",
	),
	"xf.anti": join(
		"xf.anti", "Исключить совпадения",
		"Оставляет строки слева, для которых нет совпадения справа.",
	),
	"xf.union": setOperation(
		"xf.union", "Объединить без повторов",
		"Собирает строки всех таблиц, оставляя первое вхождение каждой строки.",
	),
	"xf.unionall": setOperation(
		"xf.unionall", "Объединить с повторами",
		"Собирает все строки в указанном порядке таблиц.",
	),
	"xf.intersect": setOperation(
		"xf.intersect", "Оставить общие строки",
		"Оставляет по одному экземпляру строк, которые есть во всех таблицах.",
	),
	"xf.except": setOperation(
		"xf.except",
		"Вычесть строки",
		"Оставляет без повторов строки первой таблицы, которых нет в остальных.",
	),
	"xf.map": {
		Name:        "xf.map",
		Kind:        Transform,
		Title:       "Сопоставить поля",
		Description: "Собирает выбранные поля основной таблицы и до трёх справочников.",
		Schema:      mapSchema,
		Inputs:      InputRule{Min: 1, Max: 4},
		Outputs:     1,
	},
	"xf.sql": {
		Name:        "xf.sql",
		Kind:        Transform,
		Title:       "SQL",
		Description: "Преобразует входные таблицы запросом DuckDB.",
		Schema:      sqlSchema,
		Inputs:      InputRule{Min: 1, Max: -1},
		Outputs:     1,
	},
	"xf.lua": {
		Name:        "xf.lua",
		Kind:        Transform,
		Title:       "Lua",
		Description: "Преобразует входные таблицы скриптом Lua.",
		Schema:      luaSchema,
		Inputs:      InputRule{Min: 1, Max: -1},
		Outputs:     -1,
	},
	"qa.assert": {
		Name:        "qa.assert",
		Kind:        Check,
		Title:       "Проверка SQL",
		Description: "Проверяет входные таблицы запросом DuckDB.",
		Schema:      assertSchema,
		Inputs:      InputRule{Min: 1, Max: -1},
	},
	"snk.report": {
		Name:        "snk.report",
		Kind:        Sink,
		Title:       "Отчёт",
		Description: "Формирует отчёт из входных таблиц.",
		Schema:      reportSchema,
		Inputs:      InputRule{Min: 1, Max: -1},
		Validate:    layout.Validate,
	},
}

// Lookup возвращает описание встроенного компонента.
func Lookup(name string) (Def, bool) {
	def, ok := definitions[name]

	def.Connection.Kinds = slices.Clone(def.Connection.Kinds)

	return def, ok
}

// All возвращает описания встроенных компонентов в порядке имён.
func All() []Def {
	result := make([]Def, 0, len(definitions))
	for _, name := range slices.Sorted(maps.Keys(definitions)) {
		def, _ := Lookup(name)

		result = append(result, def)
	}

	return result
}

func fieldList(name, title, description string) Def {
	return Def{
		Name: name, Kind: Transform, Title: title, Description: description,
		Schema: fieldListSchema, Inputs: InputRule{Min: 1, Max: 1}, Outputs: 1,
	}
}

func grouping(name, title, description string) Def {
	return Def{
		Name:        name,
		Kind:        Transform,
		Title:       title,
		Description: description,
		Schema:      func() map[string]any { return groupBySchema(name != "xf.groupby") },
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	}
}

func window(name, title, description string) Def {
	return Def{
		Name:        name,
		Kind:        Transform,
		Title:       title,
		Description: description,
		Schema:      func() map[string]any { return windowSchema(name) },
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	}
}

func stringTransform(name, title, description string) Def {
	return Def{
		Name:        name,
		Kind:        Transform,
		Title:       title,
		Description: description,
		Schema:      func() map[string]any { return stringTransformSchema(name) },
		Inputs:      InputRule{Min: 1, Max: 1},
		Outputs:     1,
	}
}

func setOperation(name, title, description string) Def {
	return Def{
		Name:        name,
		Kind:        Transform,
		Title:       title,
		Description: description,
		Schema:      setOperationSchema,
		Inputs:      InputRule{Min: 2, Max: 3},
		Outputs:     1,
	}
}

func join(name, title, description string) Def {
	return Def{
		Name: name, Kind: Transform, Title: title, Description: description,
		Schema: func() map[string]any { return joinSchema(name) },
		Inputs: InputRule{Min: 2, Max: 2}, Outputs: 1,
	}
}

func source(
	name, title, description string,
	conn ConnectionRule,
	schema func() map[string]any,
) Def {
	return Def{
		Name: name, Kind: Source, Title: title, Description: description,
		Schema: schema, Connection: conn, Outputs: 1,
	}
}

func named(kind connection.Kind) ConnectionRule {
	return ConnectionRule{Required: true, Kinds: []connection.Kind{kind}}
}

func singleton(kind connection.Kind) ConnectionRule {
	return ConnectionRule{
		Optional: true,
		Kinds:    []connection.Kind{kind},
		Default:  connection.DefaultName,
	}
}
