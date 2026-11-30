// Command mrdrive shows the state of the mrdrive server and asks it to
// sync. It does not embed rclone. The server is mrdrived.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/mrrubinos/mrdrive/internal/config"
	"github.com/mrrubinos/mrdrive/internal/control"
	"github.com/mrrubinos/mrdrive/internal/status"
	"github.com/mrrubinos/mrdrive/internal/tui"
	"github.com/mrrubinos/mrdrive/internal/version"
)

const usage = `Usage: mrdrive COMMAND [ARGS]

Commands:
  status [-json] [-follow]      print the state of every folder. -follow
                                prints one JSON line on each change
  trigger [FOLDER...]           ask mrdrived to sync now
  tui                           show a live dashboard of every folder
  version                       print the version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return report(stderr, 2, "%s", usage)
	}
	command, rest := args[0], args[1:]
	switch command {
	case "-h", "-help", "--help", "help":
		return report(stdout, 0, "%s", usage)
	case "version":
		return report(stdout, 0, "%s\n", version.String("mrdrive"))
	}
	paths, err := config.DefaultPaths(os.Getenv)
	if err != nil {
		return report(stderr, 1, "mrdrive: %v\n", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch command {
	case "status":
		err = runStatus(ctx, paths, rest, stdout, stderr)
	case "trigger":
		err = control.Trigger(ctx, paths.Socket, rest)
	case "tui":
		err = runTUI(ctx, paths, rest)
	default:
		return report(stderr, 2, "mrdrive: unknown command %q\n\n%s", command, usage)
	}
	if errors.Is(err, flag.ErrHelp) {
		return 2
	}
	if err != nil {
		return report(stderr, 1, "mrdrive: %v\n", err)
	}
	return 0
}

// exitWriteFailed is the exit code when mrdrive cannot write its own output.
const exitWriteFailed = 3

func report(w io.Writer, code int, format string, args ...any) int {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return exitWriteFailed
	}
	return code
}

func runTUI(ctx context.Context, paths config.Paths, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("tui takes no arguments, got %q", args)
	}
	err := tui.Run(ctx, tui.Options{
		StatusFile: paths.StatusFile(),
		Trigger: func(ctx context.Context, names []string) error {
			return control.Trigger(ctx, paths.Socket, names)
		},
	})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func runStatus(ctx context.Context, paths config.Paths, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJSON := flags.Bool("json", false, "print the status file as JSON")
	follow := flags.Bool("follow", false, "print one JSON line now and on each change, with -json")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *follow {
		if !*asJSON {
			return errors.New("status -follow needs -json")
		}
		enc := json.NewEncoder(stdout)
		err := status.Follow(ctx, paths.StatusFile(), func(s status.Snapshot) error { return enc.Encode(s) })
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	snap, err := status.Read(paths.StatusFile())
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(snap)
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	var errs []error
	row := func(cols ...string) {
		if _, err := fmt.Fprintln(tw, strings.Join(cols, "\t")); err != nil {
			errs = append(errs, err)
		}
	}
	row("FOLDER", "STATE", "SINCE", "LAST SYNC", "MESSAGE")
	for _, f := range snap.Folders {
		row(f.Name, f.State.String(), ago(f.Since), ago(f.LastSync), f.Message)
	}
	return errors.Join(append(errs, tw.Flush())...)
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return time.Since(t).Round(time.Second).String() + " ago"
}
