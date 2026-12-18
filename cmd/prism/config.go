package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"prism/internal/config"

	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

func configure(args []string) error {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, os.Args[0])

		return nil
	}

	cmd := args[0]
	switch cmd {
	case "create":
		return configCreate(args[1:])
	case "validate", "update":
	default:
		return fmt.Errorf("unknown config command: %s", cmd)
	}

	fs := flag.NewFlagSet("config "+cmd, flag.ContinueOnError)
	cfgPath := fs.String("config", "", "Путь к файлу конфигурации")

	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}

	if cmd == "update" && *cfgPath == "" {
		return errors.New("config path is required")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if cmd == "validate" {
		if validateErr := cfg.Validate(); validateErr != nil {
			return fmt.Errorf("config validation failed: %w", validateErr)
		}

		fmt.Fprintln(os.Stdout, "Config validation successful")

		return nil
	}

	format := filepath.Ext(*cfgPath)

	data, err := marshalConfig(cfg, format)
	if err != nil {
		return err
	}

	if format == ".env" {
		// Не затираем переменные старой установки или других приложений.
		fields, err := godotenv.Read(*cfgPath)
		if err != nil {
			return errors.New("cannot read environment file")
		}

		updated, err := godotenv.Unmarshal(data)
		if err != nil {
			return errors.New("cannot parse generated environment file")
		}

		for key := range fields {
			if _, ok := updated[key]; !ok {
				return fmt.Errorf("config update would remove key %s", key)
			}
		}
	}

	return writeConfig(data, *cfgPath)
}

// configCreate выводит пример конфигурации в файл или стандартный вывод.
func configCreate(args []string) error {
	fs := flag.NewFlagSet("config create", flag.ContinueOnError)

	out := fs.String(
		"out",
		"",
		"Путь к файлу для сохранения конфигурации (по умолчанию вывод в stdout)",
	)
	format := fs.String("format", "yaml", "Формат конфигурации (yaml, env)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}

	data, err := marshalConfig(config.Default(), *format)
	if err != nil {
		return err
	}

	return writeConfig(data, *out)
}

func writeConfig(data, path string) error {
	var err error

	if path == "" {
		_, err = fmt.Fprint(os.Stdout, data)
	} else {
		//nolint:gosec // Оператор сам задаёт путь для config create и update.
		err = os.WriteFile(path, []byte(data), 0o600)
	}

	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}

	return nil
}

// marshalConfig кодирует конфигурацию как YAML или набор переменных окружения.
func marshalConfig(cfg *config.Config, format string) (string, error) {
	switch format {
	case ".yaml", ".yml", "yaml", "yml":
		node, err := structToYAMLNode(cfg)
		if err != nil {
			return "", fmt.Errorf("create config node: %w", err)
		}

		mCfg, err := yaml.Marshal(node)
		if err != nil {
			return "", fmt.Errorf("marshal config: %w", err)
		}

		return string(mCfg), nil

	case ".env", "env":
		defEnv, err := generateEnv(cfg, "")
		if err != nil {
			return "", fmt.Errorf("generate env: %w", err)
		}

		return defEnv, nil

	default:
		return "", fmt.Errorf("unsupported config format: %s", format)
	}
}
