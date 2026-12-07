package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/webui"
)

// runGUI serves the web interface until the page quits, Ctrl+C, or the window closes.
func runGUI(args []string) error {
	fs := newFlags("gui")
	noBrowser := fs.Bool("no-browser", false, "only print the address, do not open a browser")
	assetsDir := fs.String("assets-dir", "", "local release assets (testing)")
	if err := parse(fs, args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	s := webui.New(version, os.Stdout)
	s.AssetsDir = *assetsDir
	return s.Run(ctx, *noBrowser)
}
