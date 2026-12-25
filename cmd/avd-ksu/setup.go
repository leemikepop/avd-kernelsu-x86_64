package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/flow"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/release"
)

// cliUI prints events and log lines, and waits for Enter.
type cliUI struct{}

func (cliUI) Write(p []byte) (int, error) { return os.Stdout.Write(p) }

func (cliUI) Event(e flow.Event) {
	mark := map[string]string{flow.Running: "==>", flow.Done: " ok", flow.Failed: "!!!", flow.Waiting: " ??", flow.Info: "  -"}[e.Status]
	if e.Status == flow.Done && e.Step != "finish" {
		return // the running line already named the step
	}
	fmt.Fprintf(os.Stdout, "%s %s\n", mark, e.Message)
}

func (cliUI) WaitUser(ctx context.Context, msg string) error {
	fmt.Fprintf(os.Stdout, "%s Press Enter to continue (Ctrl+C to stop). ", msg)
	done := make(chan error, 1)
	go func() {
		_, err := bufio.NewReader(os.Stdin).ReadString('\n')
		done <- err
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}

func cmdSetup(args []string) error {
	fs := newFlags("setup")
	var o flow.Options
	fs.StringVar(&o.AVD, "avd", "", "AVD name (see `list`)")
	fs.StringVar(&o.Variant, "variant", "kernelsu", "kernelsu, kernelsu-next or kernelsu-next-susfs")
	fs.StringVar(&o.Version, "version", "", "release version (default: latest)")
	fs.BoolVar(&o.AllowShell, "allow-shell", false, "let avd-ksu use root for adb shell during setup "+
		"(needed on 16 KB images, and to install SUSFS without the manager)")
	fs.BoolVar(&o.InPlace, "in-place", false, "patch the SDK ramdisk.img (every AVD on this system image) "+
		"instead of keeping a separate file")
	fs.BoolVar(&o.Wipe, "wipe", false, "erase the AVD's apps and data first")
	fs.StringVar(&o.AssetsDir, "assets-dir", "", "local release assets (testing)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if o.AVD == "" {
		return fmt.Errorf("pass --avd <name> (see `list`)")
	}
	if err := validVariant(o.Variant, release.Variants); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	p, err := flow.Prepare(o, os.Stdout)
	if err != nil {
		return err
	}
	return flow.Run(ctx, p, cliUI{})
}

func cmdStart(args []string) error {
	fs := newFlags("start")
	avd := fs.String("avd", "", "AVD name")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *avd == "" {
		return fmt.Errorf("pass --avd <name>")
	}
	e, err := flow.Start(*avd)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "$ %s\n", e.CmdLine)
	fmt.Fprintf(stdout, "started %s on port %d (log: %s)\n", *avd, e.Port, flow.EmulatorLog(*avd))
	return nil
}
