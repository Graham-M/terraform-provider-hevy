// Command hevy-login signs in to Hevy with OAuth and writes the token file
// that terraform-provider-hevy uses (token_file).
//
// The Hevy client secret is not here: the code from Hevy goes to the auth
// worker (auth-worker/), which holds the secret, exchanges it, and hands the
// tokens to a one-shot listener this command opens on 127.0.0.1. Tokens are
// never printed.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/Graham-M/terraform-provider-hevy/internal/hevy"
)

func main() {
	os.Exit(realMain(os.Args[1:], os.Stdout, os.Stderr))
}

func realMain(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("hevy-login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	clientID := fs.String("client-id", os.Getenv("HEVY_CLIENT_ID"), "Hevy OAuth app client ID, public (env HEVY_CLIENT_ID)")
	authURL := fs.String("auth-url", os.Getenv("HEVY_AUTH_URL"), "base URL of the deployed auth worker (env HEVY_AUTH_URL)")
	tokenFile := fs.String("token-file", os.Getenv("HEVY_TOKEN_FILE"), "where to write the tokens (env HEVY_TOKEN_FILE, default ~/.config/hevy/token.json)")
	noBrowser := fs.Bool("no-browser", false, "print the authorize URL instead of opening a browser")
	timeout := fs.Duration("timeout", 5*time.Minute, "how long to wait for the browser sign-in")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	path := *tokenFile
	if path == "" {
		p, err := hevy.DefaultTokenPath()
		if err != nil {
			fmt.Fprintln(stderr, "hevy-login:", err)
			return 1
		}
		path = p
	}
	opener := openBrowser
	if *noBrowser {
		opener = func(string) error { return errNoBrowser }
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, err := login(ctx, config{
		ClientID: *clientID, AuthURL: *authURL, TokenFile: path, Timeout: *timeout,
		Open: opener, Out: stdout,
	})
	if err != nil {
		fmt.Fprintln(stderr, "hevy-login:", err)
		return 1
	}
	fmt.Fprintf(stdout, "Signed in to Hevy as %s. Token file written to %s (mode 0600).\n", res.Username, path)
	return 0
}
