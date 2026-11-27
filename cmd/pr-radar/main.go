package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"

	"pr-radar/internal/radar"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, radar.DefaultURL, token)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, url string, tokenFn func() (string, error)) int {
	fs := flag.NewFlagSet("pr-radar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	all := fs.Bool("all", false, "include pull requests in your own repositories")
	asJSON := fs.Bool("json", false, "print JSON")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		_, _ = fmt.Fprintln(stdout, version)
		return 0
	}

	tok, err := tokenFn()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pr-radar:", err)
		return 1
	}
	client := &radar.Client{URL: url, Token: tok}
	_, prs, err := client.Fetch(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pr-radar:", err)
		return 1
	}
	prs = radar.Select(prs, *all)

	if *asJSON {
		err = radar.WriteJSON(stdout, prs)
	} else {
		err = radar.WriteTable(stdout, prs, time.Now())
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pr-radar:", err)
		return 1
	}
	return 0
}

func token() (string, error) {
	for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v, nil
		}
	}
	if out, err := exec.Command("gh", "auth", "token").Output(); err == nil {
		if v := strings.TrimSpace(string(out)); v != "" {
			return v, nil
		}
	}
	return "", errors.New("no token: set GITHUB_TOKEN or run `gh auth login`")
}
