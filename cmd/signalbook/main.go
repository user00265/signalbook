package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/user00265/signalbook/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	root := flag.NewFlagSet("signalbook", flag.ContinueOnError)
	root.SetOutput(io.Discard)

	var configPath string
	root.StringVar(&configPath, "config", "", "path to YAML config file")

	if err := root.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(os.Stdout)
			return nil
		}
		printUsage(os.Stderr)
		return err
	}

	rest := root.Args()
	if len(rest) == 0 {
		printUsage(os.Stderr)
		return errors.New("subcommand required")
	}

	cmd := rest[0]
	cmdArgs := rest[1:]

	switch cmd {
	case "serve":
		return runServe(ctx, configPath, cmdArgs)
	case "worker":
		return runWorker(ctx, configPath, cmdArgs)
	case "migrate":
		return runMigrate(ctx, configPath, cmdArgs)
	case "keyring":
		return runKeyring(ctx, configPath, cmdArgs)
	case "user":
		return runUser(ctx, configPath, cmdArgs)
	case "import":
		return runImport(ctx, configPath, cmdArgs)
	case "version":
		fmt.Printf("signalbook %s (commit %s, built %s)\n", app.Version, app.Revision, app.BuildTime)
		return nil
	default:
		printUsage(os.Stderr)
		return fmt.Errorf("unknown subcommand %q", cmd)
	}
}

func runServe(ctx context.Context, configPath string, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var (
		demo       bool
		demoAny    bool
		listenAddr string
		listenPort int
	)
	fs.BoolVar(&demo, "demo", false, "run with in-memory demo data on 127.0.0.1")
	fs.BoolVar(&demoAny, "demo-any", false, "run with in-memory demo data on all IPv4/IPv6 interfaces")
	fs.StringVar(&listenAddr, "listen", "", "comma-separated IPv4/IPv6 listen addresses (empty = dual-stack any)")
	fs.IntVar(&listenPort, "port", 0, "HTTP listen port override (default 8080)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var overrideAddrs []string
	if strings.TrimSpace(listenAddr) != "" {
		for _, part := range strings.Split(listenAddr, ",") {
			if addr := strings.TrimSpace(part); addr != "" {
				overrideAddrs = append(overrideAddrs, addr)
			}
		}
	}

	isDemo := demo || demoAny
	if isDemo && len(overrideAddrs) == 0 {
		if demoAny {
			overrideAddrs = []string{}
		} else {
			overrideAddrs = []string{"127.0.0.1"}
		}
	}

	var (
		application *app.App
		err         error
	)
	if isDemo {
		application, err = app.NewDemo(ctx, configPath, overrideAddrs, listenPort)
	} else {
		application, err = app.New(ctx, app.Options{
			ConfigPath:        configPath,
			Role:              "frontend",
			RequireEncryption: true,
		})
	}
	if err != nil {
		return err
	}
	defer func() {
		_ = application.Close()
	}()

	if !isDemo {
		if len(overrideAddrs) > 0 {
			application.Config.Server.ListenAddrs = overrideAddrs
		}
		if listenPort > 0 {
			application.Config.Server.ListenPort = listenPort
		}
		if len(overrideAddrs) > 0 || listenPort > 0 {
			if err := application.Config.Validate(); err != nil {
				return err
			}
		}
	} else {
		targets := application.Config.Server.BindTargets()
		application.Logger.InfoContext(
			ctx,
			"demo mode enabled",
			"listen", strings.Join(targets, ","),
			"url", demoListenURL(targets[0]),
			"username", "demo",
			"password", "demo",
		)
	}

	return application.RunServe(ctx)
}

func demoListenURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if err != nil {
		return "http://127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func runWorker(ctx context.Context, configPath string, args []string) error {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	application, err := app.New(ctx, app.Options{
		ConfigPath:        configPath,
		Role:              "worker",
		RequireEncryption: true,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = application.Close()
	}()

	return application.Worker.Run(ctx)
}

func runMigrate(ctx context.Context, configPath string, args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: signalbook migrate <up|down|clear|status>")
	}

	application, err := app.New(ctx, app.Options{
		ConfigPath:        configPath,
		Role:              "migrate",
		RequireEncryption: false,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = application.Close()
	}()

	return application.RunMigrate(ctx, fs.Arg(0))
}

func runKeyring(ctx context.Context, configPath string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: signalbook keyring <init|rotate-dek|rewrap-kek|re-encrypt|status> [--new-key-env VAR | --new-key-file PATH]")
	}

	var action string
	var flagArgs []string
	if args[0] != "" && args[0][0] != '-' {
		action = args[0]
		flagArgs = args[1:]
	} else {
		flagArgs = args
	}

	fs := flag.NewFlagSet("keyring", flag.ContinueOnError)
	var newKeyEnv string
	var newKeyFile string
	fs.StringVar(&newKeyEnv, "new-key-env", "", "environment variable name containing the new KEK for rewrap-kek")
	fs.StringVar(&newKeyFile, "new-key-file", "", "file path containing the new KEK for rewrap-kek")

	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if action == "" {
		if fs.NArg() != 1 {
			return errors.New("usage: signalbook keyring <init|rotate-dek|rewrap-kek|re-encrypt|status> [--new-key-env VAR | --new-key-file PATH]")
		}
		action = fs.Arg(0)
	} else if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments for keyring %s: %v", action, fs.Args())
	}

	application, err := app.New(ctx, app.Options{
		ConfigPath:        configPath,
		Role:              "keyring",
		RequireEncryption: true,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = application.Close()
	}()

	return application.RunKeyring(ctx, action, newKeyEnv, newKeyFile)
}

func runUser(ctx context.Context, configPath string, args []string) error {
	const usage = "usage: signalbook user create --username NAME --email ADDR --password PASS --callsign CALL [--admin]"
	if len(args) == 0 {
		return errors.New(usage)
	}
	if args[0] != "create" {
		return fmt.Errorf("unknown user subcommand %q: expected create", args[0])
	}

	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	var (
		username string
		email    string
		password string
		callsign string
		admin    bool
	)
	fs.StringVar(&username, "username", "", "login username")
	fs.StringVar(&email, "email", "", "user email address")
	fs.StringVar(&password, "password", "", "user password (minimum 8 characters)")
	fs.StringVar(&callsign, "callsign", "", "active station callsign")
	fs.BoolVar(&admin, "admin", false, "grant administrator privileges")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments for user create: %v", fs.Args())
	}
	if strings.TrimSpace(username) == "" || strings.TrimSpace(email) == "" || password == "" || strings.TrimSpace(callsign) == "" {
		return errors.New(usage)
	}

	application, err := app.New(ctx, app.Options{
		ConfigPath:        configPath,
		Role:              "user",
		RequireEncryption: true,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = application.Close()
	}()

	user, err := application.CreateUser(ctx, username, email, password, callsign, admin)
	if err != nil {
		return err
	}

	fmt.Printf("created user %s (id=%s)\n", user.Username, user.ID)
	return nil
}

func runImport(ctx context.Context, configPath string, args []string) error {
	const usage = "usage: signalbook import --logbook ID --location ID [--operator CALL] <file.adi>"
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	var (
		logbookID  string
		locationID string
		operator   string
	)
	fs.StringVar(&logbookID, "logbook", "", "target logbook ID")
	fs.StringVar(&locationID, "location", "", "station location ID")
	fs.StringVar(&operator, "operator", "", "operator callsign")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(logbookID) == "" || strings.TrimSpace(locationID) == "" {
		return errors.New(usage)
	}

	application, err := app.New(ctx, app.Options{
		ConfigPath:        configPath,
		Role:              "import",
		RequireEncryption: true,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = application.Close()
	}()

	report, err := application.ImportADIFFile(ctx, logbookID, locationID, operator, fs.Arg(0))
	if err != nil {
		return err
	}

	fmt.Printf("import: added=%d merged=%d skipped=%d errors=%d\n",
		report.Added, report.Merged, report.Skipped, len(report.Errors))
	for _, msg := range report.Errors {
		fmt.Fprintf(os.Stderr, "import error: %s\n", msg)
	}
	return nil
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage: signalbook [--config PATH] <command> [args]

Commands:
  serve [--demo|--demo-any] [--listen ADDR]    Run the HTTP frontend server
  worker                                       Run the background worker runtime
  migrate <up|down|clear|status>               Run database schema migrations
  keyring <init|rotate-dek|rewrap-kek|re-encrypt|status>
                                               Manage envelope encryption keys
  user create --username NAME --email ADDR --password PASS --callsign CALL [--admin]
                                               Create a local user account
  import --logbook ID --location ID [--operator CALL] <file.adi>
                                               Import an ADIF file into a logbook
  version                                      Print binary version`)
}
