package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Standalone CLI releases use the same stable three-part tags as build-cli.py.
var cliTagPattern = regexp.MustCompile(`^cli-v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func (a *app) printVersion(args []string) error {
	flags := flag.NewFlagSet("helpin version", flag.ContinueOnError)
	flags.SetOutput(a.out)
	check := flags.Bool("check", false, "check GitHub for a newer Helpin CLI release")
	asJSON := flags.Bool("json", false, "print machine-readable version information")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: helpin version [--check] [--json]")
	}

	info := struct {
		Installed  string `json:"installed"`
		Latest     string `json:"latest,omitempty"`
		Status     string `json:"status,omitempty"`
		ReleaseURL string `json:"release_url,omitempty"`
	}{Installed: version}
	if *check {
		latest, err := a.findPublishedRelease("CLI", cliTagPattern.MatchString)
		if err != nil {
			return fmt.Errorf("check for Helpin CLI updates: %w", err)
		}
		info.Latest = latest
		info.ReleaseURL = repository + "/releases/tag/" + latest
		info.Status = "unknown"
		if cliTagPattern.MatchString(version) {
			switch compareCLITags(version, latest) {
			case -1:
				info.Status = "update_available"
			case 0:
				info.Status = "current"
			case 1:
				info.Status = "ahead"
			}
		}
	}
	if *asJSON {
		return json.NewEncoder(a.out).Encode(info)
	}
	fmt.Fprintln(a.out, "Helpin", version)
	switch info.Status {
	case "update_available":
		fmt.Fprintf(a.out, "CLI update available: %s (%s)\n", info.Latest, info.ReleaseURL)
	case "current":
		fmt.Fprintln(a.out, "Your CLI is up to date.")
	case "ahead":
		fmt.Fprintf(a.out, "Your CLI is ahead of the published release %s.\n", info.Latest)
	case "unknown":
		fmt.Fprintf(a.out, "Latest standalone CLI: %s (%s)\n", info.Latest, info.ReleaseURL)
	}
	return nil
}

// The tag pattern excludes leading zeros, so equal-length components compare lexically.
func compareCLITags(left, right string) int {
	return slices.CompareFunc(strings.Split(strings.TrimPrefix(left, "cli-v"), "."), strings.Split(strings.TrimPrefix(right, "cli-v"), "."), func(a, b string) int {
		if c := cmp.Compare(len(a), len(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
}
