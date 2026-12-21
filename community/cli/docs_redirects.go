package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

const redirectsUsage = `Usage: helpin docs redirects <command> [options]
  list     Filter by --source or --search, with --page and --per-page.
  create   Create one public redirect from --file JSON or --file - for stdin.

Creation requires source_path and target_collection_slug. Include target_article_slug for an article.`

func (a *app) docsRedirects(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(a.out, redirectsUsage)
		return nil
	}
	const path = "/help-center/redirects"
	fs := flag.NewFlagSet("docs redirects "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.out)
	fs.Usage = func() {
		fmt.Fprintln(a.out, redirectsUsage)
		fs.PrintDefaults()
	}
	var source, search, file, key string
	var page, perPage int
	switch args[0] {
	case "list":
		fs.StringVar(&source, "source", "", "Creation channel, automatic rule or import provider, e.g. cli or helpscout")
		fs.StringVar(&search, "search", "", "Search old paths")
		fs.IntVar(&page, "page", 1, "Page number")
		fs.IntVar(&perPage, "per-page", 25, "Results per page (1–100)")
	case "create":
		fs.StringVar(&file, "file", "", "Required redirect JSON file, or - for stdin")
		fs.StringVar(&key, "idempotency-key", "", "Reuse this key when retrying the same write")
	default:
		return errors.New(redirectsUsage)
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if args[0] == "create" {
		if file == "" {
			return errors.New("redirects create requires --file")
		}
		data, err := a.docsPatch(file)
		if err != nil {
			return err
		}
		return a.docsRequest(http.MethodPost, path, bytes.NewReader(data), key)
	}
	if page < 1 || perPage < 1 || perPage > 100 {
		return errors.New("--page must be positive and --per-page must be between 1 and 100")
	}
	query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
	if source != "" {
		query.Set("source", source)
	}
	if search != "" {
		query.Set("search", search)
	}
	return a.docsRequest(http.MethodGet, path+"?"+query.Encode(), nil, "")
}
