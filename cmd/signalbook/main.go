package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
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
		return runUser(cmdArgs)
	case "import":
		return runImport(cmdArgs)
	case "version":
		fmt.Println(app.Version)
		return nil
	default:
		printUsage(os.Stderr)
		return fmt.Errorf("unknown subcommand %q", cmd)
	}
}

func runServe(ctx context.Context, configPath string, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	application, err := app.New(ctx, app.Options{
		ConfigPath:        configPath,
		Role:              "frontend",
		RequireEncryption: true,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = application.Close()
	}()

	return application.RunServe(ctx)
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

	return application.RunWorker(ctx)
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
		return errors.New("usage: signalbook keyring <init|rotate-dek|rewrap-kek|status> [--new-key-env VAR | --new-key-file PATH]")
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
			return errors.New("usage: signalbook keyring <init|rotate-dek|rewrap-kek|status> [--new-key-env VAR | --new-key-file PATH]")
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

func runUser(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: signalbook user create [--admin]")
	}
	if args[0] != "create" {
		return fmt.Errorf("unknown user subcommand %q: expected create", args[0])
	}

	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	var admin bool
	fs.BoolVar(&admin, "admin", false, "grant administrator privileges")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	fmt.Println("user create: local user accounts and tables arrive in M1")
	return nil
}

func runImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	fmt.Println("import: ADIF import arrives in M1")
	return nil
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage: signalbook [--config PATH] <command> [args]

Commands:
  serve                                        Run the HTTP frontend server
  worker                                       Run the background worker runtime
  migrate <up|down|clear|status>               Run database schema migrations
  keyring <init|rotate-dek|rewrap-kek|status>  Manage envelope encryption keys
  user create [--admin]                        Create a local user (M1)
  import                                       Import ADIF logs (M1)
  version                                      Print binary version`)
}
