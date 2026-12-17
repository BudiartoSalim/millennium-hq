// Command typescript-releases makes the engine's list of genuine TypeScript
// releases from the npm registry and writes it to the file its argument
// names (see maker). A release already in that file must come out the same.
// scripts/typescript-releases.sh runs it; docs/releasing.md says when.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"time"

	"millennium-code-qc/internal/infrastructure/tsrelease/maker"
)

const registry = "https://registry.npmjs.org"

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: typescript-releases <list file>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "typescript-releases:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out string) error {
	previous, err := maker.ReadList(out)
	if err != nil {
		return err
	}
	keys, err := maker.NPMKeys()
	if err != nil {
		return err
	}
	m := maker.New(maker.NewHTTP(5*time.Minute), registry, keys)
	releases, err := m.Make(ctx, func(version string) { fmt.Fprintln(os.Stderr, "checking typescript@"+version) })
	if err != nil {
		return err
	}
	if err := maker.Unchanged(previous, releases); err != nil {
		return err
	}
	if err := maker.WriteList(out, releases); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote %d releases, %s to %s, to %s\n", len(releases), releases[0].Version, releases[len(releases)-1].Version, out)
	return nil
}
