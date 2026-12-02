package cmd

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/sebrandon1/go-toolbox/confkit"
	"github.com/sebrandon1/go-toolbox/httpx"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/thanos"
	"github.com/spf13/pflag"
)

// Environment variables read by the live commands.
const (
	envThanosURL = "ROSETTA_THANOS_URL"
	envToken     = "ROSETTA_TOKEN"
)

// thanosFlags are the connection and query flags shared by the commands that
// talk to a live Thanos.
type thanosFlags struct {
	url           string
	caFile        string
	insecure      bool
	interval      time.Duration
	timeout       time.Duration
	maxResolution string
	partial       bool
}

func (t *thanosFlags) register(f *pflag.FlagSet) {
	f.StringVar(&t.url, "thanos-url", confkit.EnvString(envThanosURL, ""), "Thanos query URL")
	f.StringVar(&t.caFile, "ca-file", "", "PEM CA bundle for the Thanos (and O2IMS) endpoints")
	f.BoolVar(&t.insecure, "insecure-skip-verify", false, "skip TLS verification (lab use only)")
	f.DurationVar(&t.interval, "forward-interval", render.DefaultForwardInterval, "ACM forwarding interval (sets the counter window)")
	f.DurationVar(&t.timeout, "timeout", 30*time.Second, "per-request HTTP timeout")
	f.StringVar(&t.maxResolution, "max-source-resolution", "", `Thanos max_source_resolution: "auto" or a duration such as 5m; empty means raw data only`)
	f.BoolVar(&t.partial, "partial-response", false, "accept partial Thanos answers (reported as QUERY_WARNING diagnostics) instead of failing")
}

// connect validates the flags and returns the HTTP options for live endpoints
// and a Thanos client built from them.
func (t *thanosFlags) connect() (httpx.Options, *thanos.Client, error) {
	switch {
	case t.url == "":
		return httpx.Options{}, nil, fmt.Errorf("set --thanos-url or $%s", envThanosURL)
	case t.insecure && t.caFile != "":
		return httpx.Options{}, nil, errors.New("--ca-file and --insecure-skip-verify are mutually exclusive")
	}
	if err := validResolution(t.maxResolution); err != nil {
		return httpx.Options{}, nil, err
	}
	tlsCfg, err := tlsConfig(t.caFile, t.insecure)
	if err != nil {
		return httpx.Options{}, nil, err
	}
	opts := httpx.Options{Timeout: t.timeout, TLSConfig: tlsCfg}
	q := thanos.NewClient(t.url, confkit.EnvString(envToken, ""), opts)
	q.MaxSourceResolution = t.maxResolution
	q.AllowPartialResponse = t.partial
	return opts, q, nil
}

func (t *thanosFlags) renderOptions() render.Options {
	return render.Options{ForwardInterval: t.interval, SourceBindings: render.LegacyCollectorBindings()}
}

// validResolution mirrors the thanos client's check so a bad value fails the
// command up front instead of every query.
func validResolution(s string) error {
	if s == "" || s == "auto" {
		return nil
	}
	if d, err := time.ParseDuration(s); err != nil || d < 0 {
		return fmt.Errorf("%w: %q (want \"auto\" or a non-negative duration such as 5m)", thanos.ErrInvalidResolution, s)
	}
	return nil
}

func tlsConfig(caFile string, insecure bool) (*tls.Config, error) {
	switch {
	case insecure:
		return &tls.Config{InsecureSkipVerify: true}, nil //nolint:gosec // explicit opt-in for labs
	case caFile == "":
		return nil, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read CA file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("no certificates found in %s", caFile)
	}
	return &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, nil
}
