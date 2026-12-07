package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gelt/pkg/broker"
	"gelt/pkg/config"
)

const optionsPaperEnvMaxBytes = 16 * 1024

type optionsPaperConfig struct{ base, key, secret string }

var errOptionsPaperEnv = errors.New("invalid paper credential file")

// readOptionsPaperEnv admits only the explicitly used project-local .env.
// It does not source a shell, populate the process environment, or look up
// alternate credentials. The admitted descriptor must be private and regular.
func readOptionsPaperEnv() (optionsPaperConfig, error) {
	return loadOptionsPaperEnv(".env")
}

func loadOptionsPaperEnv(path string) (optionsPaperConfig, error) {
	f, err := openOfflineCSV(path)
	if err != nil {
		return optionsPaperConfig{}, errOptionsPaperEnv
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return optionsPaperConfig{}, errOptionsPaperEnv
	}
	pathInfo, err := os.Lstat(path)
	if err != nil || !pathInfo.Mode().IsRegular() || !os.SameFile(info, pathInfo) {
		return optionsPaperConfig{}, errOptionsPaperEnv
	}
	data, err := io.ReadAll(io.LimitReader(f, optionsPaperEnvMaxBytes+1))
	if err != nil || len(data) > optionsPaperEnvMaxBytes {
		return optionsPaperConfig{}, errOptionsPaperEnv
	}
	return parseOptionsPaperEnv(string(data))
}

func parseOptionsPaperEnv(data string) (optionsPaperConfig, error) {
	if len(data) > optionsPaperEnvMaxBytes {
		return optionsPaperConfig{}, errOptionsPaperEnv
	}
	values := map[string]string{}
	for _, raw := range strings.Split(data, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(name) {
		case "APCA_API_BASE_URL", "APCA_API_KEY_ID", "APCA_API_SECRET_KEY":
			if name != strings.TrimSpace(name) || value == "" || value != strings.TrimSpace(value) {
				return optionsPaperConfig{}, errOptionsPaperEnv
			}
			if _, exists := values[name]; exists {
				return optionsPaperConfig{}, errOptionsPaperEnv
			}
			// Literal unquoted printable ASCII only; no expansion or shell syntax.
			for _, ch := range value {
				if ch < 0x21 || ch > 0x7e || ch == '\'' || ch == '"' || ch == '$' || ch == '`' {
					return optionsPaperConfig{}, errOptionsPaperEnv
				}
			}
			values[name] = value
		}
	}
	base, err := config.NormalizePaperAlpacaBaseURL(values["APCA_API_BASE_URL"])
	key, secret := values["APCA_API_KEY_ID"], values["APCA_API_SECRET_KEY"]
	if err != nil || key == "" || secret == "" || len(key) > 256 || len(secret) > 256 {
		return optionsPaperConfig{}, errOptionsPaperEnv
	}
	return optionsPaperConfig{base, key, secret}, nil
}

type optionsChainRead func(context.Context, optionsPaperConfig, string, string, string) (broker.OptionsReadReport, error)

func readOptionsChain(ctx context.Context, credentials optionsPaperConfig, underlying, expiry, feed string) (broker.OptionsReadReport, error) {
	r, err := broker.NewOptionsReader(credentials.base)
	if err != nil {
		return broker.OptionsReadReport{}, err
	}
	return r.ReadChain(ctx, credentials.key, credentials.secret, underlying, expiry, feed)
}

func runOptionsChain(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "--lookup" {
		return runOptionsChainLookup(context.Background(), args[1:], stdout, stderr, readOptionsPaperEnv, readOptionsChain)
	}
	return runOptionsChainFixture(args, stdout, stderr)
}

func runOptionsChainLookup(ctx context.Context, args []string, stdout, stderr io.Writer, load func() (optionsPaperConfig, error), read optionsChainRead) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "options-chain: "+code)
		}
		return 1
	}
	if len(args) != 3 || broker.ValidateOptionsChainSelection(args[0], args[1], args[2]) != nil {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	credentials, err := load()
	if err != nil {
		return fail("invalid_configuration")
	}
	report, err := read(ctx, credentials, args[0], args[1], args[2])
	if err != nil {
		switch {
		case errors.Is(err, broker.ErrOptionsReadConfig):
			return fail("invalid_configuration")
		case errors.Is(err, broker.ErrOptionsReadResponse):
			return fail("invalid_response")
		case errors.Is(err, broker.ErrOptionsReadPageLimit):
			return fail("page_limit")
		default:
			return fail("read_unavailable")
		}
	}
	if report.Text == "" {
		return fail("invalid_response")
	}
	text := "EXPLICIT READ-ONLY MARKET-DATA LOOKUP — validated paper configuration; entitlement and freshness unverified\n" + report.Text
	if n, err := io.WriteString(stdout, text); err != nil || n != len(text) {
		return fail("output_error")
	}
	return 0
}
