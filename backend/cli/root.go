package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// Execute runs the Veracity Maps CLI and returns the process exit code.
func Execute(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := executeWithIO(ctx, args, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func executeWithIO(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	if len(args) == 0 {
		printRootHelp(out)
		return nil
	}

	cmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch cmd {
	case "tiles":
		return newTileRunner(in, out, errOut).run(ctx, args[1:])
	case "-h", "--help", "help":
		printRootHelp(out)
		return nil
	default:
		printRootHelp(out)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func printRootHelp(out io.Writer) {
	fmt.Fprintln(out, `Veracity Maps CLI

Usage:
  veracity-maps <command> [subcommand] [flags]

Commands:
  tiles     Analyze, test, import, preview, and export tile layers as .xtramapcache`)
}
