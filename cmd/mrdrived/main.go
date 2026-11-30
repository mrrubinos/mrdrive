// Command mrdrived is the mrdrive server. It keeps local directories in
// two-way sync with Google Drive and embeds rclone bisync and the rclone
// Drive backend. The mrdrive command reads its status and triggers syncs.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	rclonecmd "github.com/rclone/rclone/cmd"
	_ "github.com/rclone/rclone/cmd/authorize"
	_ "github.com/rclone/rclone/cmd/config"
	_ "github.com/rclone/rclone/cmd/lsf"

	_ "github.com/rclone/rclone/backend/drive"
	_ "github.com/rclone/rclone/backend/local"

	"github.com/mrrubinos/mrdrive/internal/config"
	"github.com/mrrubinos/mrdrive/internal/daemon"
	"github.com/mrrubinos/mrdrive/internal/engine"
	"github.com/mrrubinos/mrdrive/internal/version"
)

const usage = `Usage: mrdrived [-config FILE] COMMAND [ARGS]

Commands:
  watch                         sync every folder on changes (the daemon)
  sync [-resync] [-dry-run] [FOLDER...]
                                run one bisync now, without the daemon
  rclone ARGS...                run the embedded rclone, for example
                                "rclone config" to create the Drive remote
  version                       print the version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	paths, err := config.DefaultPaths(os.Getenv)
	if err != nil {
		return report(stderr, 1, "mrdrived: %v\n", err)
	}
	global := flag.NewFlagSet("mrdrived", flag.ContinueOnError)
	global.SetOutput(stderr)
	global.Usage = func() {}
	configPath := global.String("config", paths.Config, "configuration `file`")
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return report(stdout, 0, "%s", usage)
		}
		return report(stderr, 2, "%s", usage)
	}
	if global.NArg() == 0 {
		return report(stderr, 2, "%s", usage)
	}
	paths.Config = *configPath
	command, rest := global.Arg(0), global.Args()[1:]

	if command == "rclone" {
		return runRclone(paths, rest)
	}
	if command == "version" {
		return report(stdout, 0, "%s\n", version.String("mrdrived"))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "watch":
		err = runWatch(ctx, paths, rest, stderr)
	case "sync":
		err = runSync(ctx, paths, rest, stdout, stderr)
	default:
		return report(stderr, 2, "mrdrived: unknown command %q\n\n%s", command, usage)
	}
	if errors.Is(err, flag.ErrHelp) {
		return 2
	}
	if err != nil {
		return report(stderr, 1, "mrdrived: %v\n", err)
	}
	return 0
}

// exitWriteFailed is the exit code when mrdrived cannot write its own output.
const exitWriteFailed = 3

func report(w io.Writer, code int, format string, args ...any) int {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return exitWriteFailed
	}
	return code
}

func runWatch(ctx context.Context, paths config.Paths, args []string, stderr io.Writer) error {
	if len(args) != 0 {
		return fmt.Errorf("watch takes no arguments, got %q", args)
	}
	cfg, err := config.Load(paths.Config, paths.RcloneConfig)
	if err != nil {
		return err
	}
	return daemon.Run(ctx, cfg, paths, slog.New(slog.NewTextHandler(stderr, nil)))
}

func runSync(ctx context.Context, paths config.Paths, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	flags.SetOutput(stderr)
	resync := flags.Bool("resync", false, "rebuild the bisync listings from both sides, keeping every file")
	dryRun := flags.Bool("dry-run", false, "report what would change without changing anything")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(paths.Config, paths.RcloneConfig)
	if err != nil {
		return err
	}
	names := make([]config.FolderName, flags.NArg())
	for i, n := range flags.Args() {
		names[i] = config.FolderName(n)
	}
	folders, err := cfg.Select(names)
	if err != nil {
		return err
	}
	if err := paths.EnsureState(); err != nil {
		return err
	}
	if err := engine.Init(ctx, cfg.RcloneConfig); err != nil {
		return err
	}
	var errs []error
	for _, f := range folders {
		folder, err := engine.Open(ctx, f, paths)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		res, err := folder.Sync(context.WithoutCancel(ctx), engine.Options{Resync: *resync, DryRun: *dryRun})
		if err != nil {
			errs = append(errs, err)
		}
		if _, err := fmt.Fprintf(stdout, "%s: %s\n", f.Name, res); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func runRclone(paths config.Paths, args []string) int {
	rcloneConfig := paths.RcloneConfig
	if cfg, err := config.Load(paths.Config, paths.RcloneConfig); err == nil {
		rcloneConfig = cfg.RcloneConfig
	}
	if err := os.MkdirAll(filepath.Dir(rcloneConfig), 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "mrdrived:", err)
		return 1
	}
	os.Args = append([]string{"mrdrived rclone", "--config", rcloneConfig}, args...)
	rclonecmd.Main()
	return 0
}
