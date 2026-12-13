// Package main запускает основное приложение и его команды.
package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"support_bot/internal/cli"
)

var (
	// Version содержит версию бинарника, подставляемую при сборке.
	Version = "v0.0.0"
	// Commit содержит хеш коммита, подставляемый при сборке.
	Commit = "unknown"
	// BuildTime содержит время сборки бинарника.
	BuildTime = "unknown"
)

// main выбирает CLI-команду по аргументам и завершает процесс при ошибке.
func main() {
	var err error

	if len(os.Args) < 2 {
		err = cli.Run(Version, Commit, BuildTime, nil)
	} else {
		switch os.Args[1] {
		case "run":
			err = cli.Run(Version, Commit, BuildTime, os.Args[2:])
		case "version":
			version()
		case "ctl":
			cli.Ctl()
		case "config":
			cli.Config()
		case "help", "-h", "--help":
			cli.Help()
		default:
			if strings.HasPrefix(os.Args[1], "-") {
				err = cli.Run(Version, Commit, BuildTime, os.Args[1:])
			} else {
				cli.Help()
				os.Exit(1)
			}
		}
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// version печатает версию, хеш коммита и время сборки.
func version() {
	fmt.Fprintf(
		os.Stdout,
		"Version: %s\nCommit: %s\nBuildTime: %s\nRuntime: %s",
		Version,
		Commit,
		BuildTime,
		runtime.Version(),
	)
	os.Exit(0)
}
