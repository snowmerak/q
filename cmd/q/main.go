// Command q runs the Q server, the standalone LLM gateway, or the CDP CLI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
	cdpcli "github.com/snowmerak/q/v2/pkg/cdp/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string) int {
	if len(args) > 0 && args[0] == "gateway" {
		return runGateway(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "cdp" {
		return cdpcli.MainWithOptions(ctx, args[1:], os.Stdin, os.Stdout, os.Stderr, cdpcli.Options{
			CommandPrefix: []string{"cdp"},
		})
	}

	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("q", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "global q data directory override (default ~/.q or $Q_DATA_DIR)")
	workSession := fs.String("work-session", "", "named work session (default: default)")
	listen := fs.String("listen", "", "HTTP listen address override")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	root, err := config.ResolveDataDir(*dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "q: startup failed: %v\n", err)
		return 1
	}
	if *workSession != "" && *workSession != config.DefaultWorkSession {
		if err := config.CreateWorkSession(root, *workSession, *listen); err != nil && !errors.Is(err, os.ErrExist) {
			_, _ = fmt.Fprintf(os.Stderr, "q: create work session: %v\n", err)
			return 1
		}
	}
	instance, err := app.Open(ctx, app.Options{
		DataDir:        root,
		WorkSession:    *workSession,
		ListenOverride: *listen,
	})
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "q: startup failed: %v\n", err)
		return 1
	}
	defer func() { _ = instance.Close(context.Background()) }()

	addr, done, err := instance.StartAsync(ctx)
	if err == nil {
		_, _ = fmt.Fprintf(os.Stderr, "q listening on http://%s (data-dir: %s)\n", addr, instance.DataDir())
		err = <-done
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "q: server error: %v\n", err)
		return 1
	}
	return 0
}

func runGateway(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] != "start" {
		fmt.Fprintln(os.Stderr, "usage: q gateway start [--host IP] [--port PORT] [--no-auth | --api-key-env NAME]")
		return 2
	}
	fs := flag.NewFlagSet("q gateway start", flag.ContinueOnError)
	var opts app.GatewayOptions
	fs.StringVar(&opts.DataDir, "data-dir", "", "Q data directory")
	fs.StringVar(&opts.WorkSession, "work-session", "", "Q work session")
	fs.StringVar(&opts.Host, "host", "", "override gateway listen IP")
	fs.IntVar(&opts.Port, "port", 0, "override gateway port")
	fs.StringVar(&opts.APIKeyEnv, "api-key-env", "", "use only the bearer key from this environment variable")
	noAuth := fs.Bool("no-auth", false, "allow requests without a bearer key")
	fs.BoolVar(noAuth, "no_auth", false, "alias for --no-auth")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		return 2
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "no-auth" || f.Name == "no_auth" {
			opts.NoAuth = noAuth
		}
	})
	if err := app.RunGateway(ctx, opts); err != nil {
		fmt.Fprintf(os.Stderr, "q gateway: %v\n", err)
		return 1
	}
	return 0
}
