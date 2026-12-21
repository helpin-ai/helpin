package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const redirectsUsage = `Usage: helpin docs redirects <command> [options]
  list      Filter by --source, --status or --search, with --page and --per-page.
  targets   Find destinations with --search, --page and --per-page.
  create    Create a redirect with --file JSON or --file - for stdin.
  update    Edit a redirect with --id ID --file JSON.
  preview   Review --file redirects.csv without writing.
  apply     Apply --file redirects.csv --token TOKEN [--rows 1,3].
  history   List import backups.
  backup    Inspect rules and restore conflicts with --id IMPORT_ID.
  restore   Reverse one import with --id IMPORT_ID.

Use source_path and one of target_article_public_id, target_collection_public_id,
target_path or unambiguous collection/article slugs. CSV header is source_path,target_path.
Use --idempotency-key on writes to retry safely.`

func (a *app) docsRedirects(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(a.out, redirectsUsage)
		return nil
	}
	path := "/help-center/redirects"
	fs := flag.NewFlagSet("docs redirects "+args[0], flag.ContinueOnError)
	fs.SetOutput(a.out)
	fs.Usage = func() {
		fmt.Fprintln(a.out, redirectsUsage)
		fs.PrintDefaults()
	}
	var source, search, file, key, status, id, token, rows string
	var page, perPage int
	switch args[0] {
	case "list":
		fs.StringVar(&source, "source", "", "Creation channel, automatic rule or import provider, e.g. cli or helpscout")
		fs.StringVar(&status, "status", "", "published or missing")
		fallthrough
	case "targets":
		fs.StringVar(&search, "search", "", "Find old paths or published pages")
		fs.IntVar(&page, "page", 1, "Page number")
		fs.IntVar(&perPage, "per-page", 25, "Results per page (1–100)")
	case "create", "update", "apply", "preview":
		fs.StringVar(&file, "file", "", "Input file, or - for stdin")
		if args[0] == "apply" {
			fs.StringVar(&token, "token", "", "Review token from preview")
			fs.StringVar(&rows, "rows", "", "Comma-separated data rows, starting at 1")
		}
	case "history", "backup", "restore":
	default:
		return errors.New(redirectsUsage)
	}
	switch args[0] {
	case "history", "backup", "preview":
		fs.IntVar(&page, "page", 1, "Page number")
		fs.IntVar(&perPage, "per-page", 25, "Results per page (1–100)")
	}
	switch args[0] {
	case "update", "backup", "restore":
		fs.StringVar(&id, "id", "", "Redirect or import ID")
	}
	switch args[0] {
	case "create", "update", "restore", "apply":
		fs.StringVar(&key, "idempotency-key", "", "Reuse this key when retrying the same write")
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
	switch args[0] {
	case "update", "backup", "restore":
		if strings.TrimSpace(id) == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
			return errors.New("a valid --id is required")
		}
	}
	pagination := ""
	if args[0] == "history" || args[0] == "backup" || args[0] == "preview" {
		if page < 1 || perPage < 1 || perPage > 100 {
			return errors.New("--page must be positive and --per-page must be between 1 and 100")
		}
		if page != 1 || perPage != 25 {
			pagination = fmt.Sprintf("?page=%d&per_page=%d", page, perPage)
		}
	}
	switch args[0] {
	case "history":
		return a.docsRequest(http.MethodGet, path+"/imports"+pagination, nil, "")
	case "backup":
		return a.docsRequest(http.MethodGet, path+"/imports/"+url.PathEscape(id)+pagination, nil, "")
	case "restore":
		return a.docsRequest(http.MethodPost, path+"/imports/"+url.PathEscape(id)+"/restore", nil, key)
	case "create", "update":
		if file == "" {
			return errors.New("a JSON --file is required")
		}
		data, err := a.docsPatch(file)
		if err != nil {
			return err
		}
		if args[0] == "update" {
			return a.docsRequest(http.MethodPatch, path+"/"+url.PathEscape(id), bytes.NewReader(data), key)
		}
		return a.docsRequest(http.MethodPost, path, bytes.NewReader(data), key)
	case "preview", "apply":
		if file == "" {
			return errors.New("a CSV --file is required")
		}
		data, err := a.docsFile(file)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) || len(data) == 0 {
			return errors.New("expected a UTF-8 CSV")
		}
		payload := map[string]any{"csv": string(data)}
		endpoint := "/preview"
		if pagination != "" {
			payload["page"] = page
			payload["per_page"] = perPage
		}
		if args[0] == "apply" {
			if token == "" {
				return errors.New("pass --token from a preview of this CSV")
			}
			endpoint = "/imports"
			payload["token"] = token
			if file != "-" {
				payload["filename"] = filepath.Base(file)
			}
			if rows != "" {
				var selected []int
				for _, str := range strings.Split(rows, ",") {
					n, err := strconv.Atoi(strings.TrimSpace(str))
					if err != nil || n < 1 {
						return errors.New("--rows must contain positive row numbers")
					}
					selected = append(selected, n)
				}
				payload["selected_rows"] = selected
			}
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		return a.docsRequest(http.MethodPost, path+endpoint, bytes.NewReader(body), key)
	case "targets":
		path += "/targets"
	}
	if page < 1 || perPage < 1 || perPage > 100 {
		return errors.New("--page must be positive and --per-page must be between 1 and 100")
	}
	query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
	if status != "" {
		if status != "published" && status != "missing" {
			return errors.New("--status must be published or missing")
		}
		query.Set("status", status)
	}
	if source != "" {
		query.Set("source", source)
	}
	if search != "" {
		query.Set("search", search)
	}
	return a.docsRequest(http.MethodGet, path+"?"+query.Encode(), nil, "")
}
