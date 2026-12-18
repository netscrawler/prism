// Package logger настраивает журналирование приложения.
package logger

import (
	"errors"
	"fmt"
)

// Имена выходов ниже выбирают место записи журнала.
const (
	// logOutStdout обозначает вывод журнала в стандартный поток вывода.
	logOutStdout = "stdout"
	// logOutStdin обозначает стандартный поток ввода как выход журнала.
	logOutStdin = "stdin"
	// logOutStderr обозначает вывод журнала в поток ошибок.
	logOutStderr = "stderr"
	// logOutFile обозначает вывод журнала в файл.
	logOutFile = "file"
)

// Профили ниже выбирают подробность записей журнала.
const (
	// debug обозначает профиль подробного журналирования.
	debug string = "debug"
	// prod обозначает рабочий профиль журналирования.
	prod string = "prod"
	// test обозначает тестовый профиль журналирования с источником записи.
	test string = "test"
)

// Имена полей ниже используются при исключении стандартных атрибутов записи.
const (
	// fieldTime обозначает поле времени записи журнала.
	fieldTime = "time"
	// fieldLevel обозначает поле уровня записи журнала.
	fieldLevel = "level"
	// fieldMSG обозначает поле сообщения записи журнала.
	fieldMSG = "msg"
	// fieldSource обозначает поле источника записи журнала.
	fieldSource = "source"
)

// LogConfig задаёт уровень, формат, выходы и исключаемые поля журнала.
type LogConfig struct {
	// Level задаёт профиль уровня журналирования.
	Level string `comment:"Профиль логирования (debug - уровень DEBUG|prod - Уровень INFO|test - Уровень DEBUG + add source)" env:"PRISM_LOG_LEVEL" env-default:"prod" yaml:"level"`
	// File задаёт путь к файлу журнала.
	File string `comment:"Путь к файлу куда писать логи(работает только если в output есть file)" env:"PRISM_LOG_FILE" yaml:"file"`
	// Output перечисляет выходы журнала.
	Output []string `comment:"Вывод логов: (stdout|stdin|stderr|file) поддерживает несколько" env:"PRISM_LOG_OUTPUT" env-default:"stdout" yaml:"output"`
	// Format задаёт текстовый или JSON-формат записей.
	Format string `comment:"Формат в котором пишутся логи: (json|text)" env:"PRISM_LOG_FORMAT" env-default:"text" yaml:"format"`
	// Exclude перечисляет стандартные поля, исключаемые из записей.
	Exclude []string `comment:"Список стандартных полей для исключения (time, level, msg, source)" env:"PRISM_LOG_EXCLUDE" yaml:"exclude"`
}

// Default заполняет отсутствующие настройки журнала значениями по умолчанию.
func (l *LogConfig) Default() {
	if l.Level == "" {
		l.Level = debug
	}

	if l.Format == "" {
		l.Format = "text"
	}

	if len(l.Output) == 0 {
		l.Output = append(l.Output, logOutStdout)
	}
}

// Validate проверяет уровень, формат, выходы и исключаемые поля журнала.
func (l *LogConfig) Validate() error {
	levelErr := validateLevel(l.Level)

	formatErr := validateFormat(l.Format)

	var outErr error

	for _, o := range l.Output {
		valid := validateOut(o)
		if !valid {
			outErr = errors.Join(
				outErr,
				fmt.Errorf("invalid log format: %s", o),
			)
		}
	}

	for _, o := range l.Exclude {
		err := validateExcluded(o)
		if err != nil {
			outErr = errors.Join(outErr, err)
		}
	}

	if outErr != nil {
		outErr = fmt.Errorf(
			"%w available out:(file, stdout, stdin, stderr)",
			outErr,
		)
	}

	return errors.Join(levelErr, formatErr, outErr)
}

// validateOut проверяет, поддерживается ли указанный выход журнала.
func validateOut(out string) bool {
	switch out {
	case logOutFile, logOutStderr, logOutStdin, logOutStdout:
		return true
	default:
		return false
	}
}

// validateFormat проверяет, поддерживается ли формат журнала.
func validateFormat(format string) error {
	switch format {
	case "json", "text":
		return nil
	default:
		return fmt.Errorf(
			"invalid log format: %s, available formats:(json, text)",
			format,
		)
	}
}

// validateLevel проверяет, поддерживается ли профиль журнала.
func validateLevel(level string) error {
	switch level {
	case prod, debug, test:
		return nil
	default:
		return fmt.Errorf(
			"invalid log level: %s, available formats:(debug, test, prod)",
			level,
		)
	}
}

// validateExcluded проверяет, можно ли исключить указанное поле журнала.
func validateExcluded(field string) error {
	switch field {
	case fieldTime, fieldSource, fieldLevel, fieldMSG:
		return nil
	default:
		return fmt.Errorf(
			"invalid excluded field: %s, available fields:(time, level, msg, source)",
			field,
		)
	}
}
