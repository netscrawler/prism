// Command loadtest seeds and exercises an isolated, loopback-only LK test server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	seedCommand    = "seed"
	runCommand     = "run"
	profileReports = 100
	profileUsers   = 1000
	profileRuns    = 10000
	profileAudit   = 100000
	profileClients = 20
	profileWarmup  = time.Minute
	profileTime    = 10 * time.Minute
	generationJobs = 2
)

type config struct {
	baseURL, stubURL, login, passwordFile string
	reports, accounts, runs, audit        int
	clients                               int
	warmup, duration                      time.Duration
}

func parseArgs(args []string) (string, config, error) {
	var cfg config

	if len(args) == 0 || (args[0] != seedCommand && args[0] != runCommand) {
		return "", cfg, errors.New(
			"usage: loadtest {seed|run} -base-url URL -stub-url URL -login LOGIN -password-file FILE",
		)
	}

	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.StringVar(
		&cfg.baseURL,
		"base-url",
		"",
		"loopback HTTP URL of the isolated LK server",
	)
	flags.StringVar(
		&cfg.stubURL,
		"stub-url",
		"",
		"loopback HTTP URL returning a fixed JSON array of rows",
	)
	flags.StringVar(&cfg.login, "login", "", "local admin login")
	flags.StringVar(
		&cfg.passwordFile,
		"password-file",
		"",
		"file containing the local admin password",
	)
	flags.IntVar(
		&cfg.reports,
		"reports",
		profileReports,
		"number of fixture reports (minimum 2)",
	)
	flags.IntVar(
		&cfg.accounts,
		"accounts",
		profileUsers,
		"total accounts including the fixture admin",
	)
	flags.IntVar(
		&cfg.runs,
		"runs",
		profileRuns,
		"minimum number of completed fixture test runs",
	)
	flags.IntVar(
		&cfg.audit,
		"audit",
		profileAudit,
		"minimum number of audit events",
	)

	if command == runCommand {
		flags.IntVar(
			&cfg.clients,
			"clients",
			profileClients,
			"concurrent CRUD clients",
		)
		flags.DurationVar(
			&cfg.warmup,
			"warmup",
			profileWarmup,
			"warm-up before measurement",
		)
		flags.DurationVar(
			&cfg.duration,
			"duration",
			profileTime,
			"measurement window",
		)
	}

	if err := flags.Parse(args[1:]); err != nil {
		return "", cfg, err
	}

	if flags.NArg() != 0 || cfg.baseURL == "" || cfg.stubURL == "" ||
		cfg.login == "" ||
		cfg.passwordFile == "" {
		return "", cfg, errors.New(
			"-base-url, -stub-url, -login and -password-file are required",
		)
	}

	if cfg.reports < generationJobs || cfg.reports > profileReports ||
		cfg.accounts < 1 ||
		cfg.accounts > profileUsers ||
		cfg.runs < 0 ||
		cfg.runs > profileRuns ||
		cfg.audit < 0 ||
		cfg.audit > profileAudit {
		return "", cfg, errors.New(
			"fixture counts cannot exceed the profile counts and need at least two reports and one account",
		)
	}

	if command == runCommand &&
		(cfg.clients < 1 || cfg.clients > profileClients ||
			cfg.warmup < 0 || cfg.warmup > profileWarmup || cfg.duration <= 0 || cfg.duration > profileTime) {
		return "", cfg, errors.New(
			"run needs 1–20 clients, a warm-up of up to one minute and a measurement of up to ten minutes",
		)
	}

	return command, cfg, nil
}

func main() {
	ctx, cancel := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	err := execute(ctx, os.Args[1:])

	cancel()

	if err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Print(err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string) (result error) {
	command, cfg, err := parseArgs(args)
	if err != nil {
		return err
	}

	client, err := newClient(cfg.baseURL, cfg.stubURL)
	if err != nil {
		return err
	}
	defer client.http.CloseIdleConnections()

	raw, err := os.ReadFile(cfg.passwordFile)
	if err != nil {
		return fmt.Errorf("read admin password file: %w", err)
	}

	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if password == "" {
		return errors.New("admin password file is empty")
	}

	session, err := client.login(ctx, cfg.login, password)
	if err != nil {
		return err
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(
			context.WithoutCancel(ctx),
			5*time.Second,
		)
		defer cancel()

		result = errors.Join(result, client.logout(cleanup, session))
	}()

	data := fixture{api: client, session: session, cfg: cfg}

	if command == seedCommand {
		return data.seed(ctx)
	}

	return data.run(ctx, password)
}
