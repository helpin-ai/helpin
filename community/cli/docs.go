package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const docsUsage = `Usage: helpin docs <command> <document-id> [options]
  read          Read the body, block IDs and version. Use --cursor to continue.
  edit          Apply versioned body edits from --file JSON.
  metadata      Read title, excerpt and tags, or update fields from --file JSON.
  social-preview Read Help Center state, or update public preview fields from --file JSON.
  publish       Publish the current draft. Optionally set --slug.

Workspace redirects use helpin docs redirects --help.
Use --file - to read JSON from standard input. Commands print the API response as JSON.`

func (a *app) docs(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(a.out, docsUsage)
		return nil
	}
	command := args[0]
	if command == "redirects" {
		return a.docsRedirects(args[1:])
	}
	fs := flag.NewFlagSet("docs "+command, flag.ContinueOnError)
	fs.SetOutput(a.out)
	fs.Usage = func() {
		fmt.Fprintf(a.out, "Usage: helpin docs %s <document-id> [options]\n", command)
		fs.PrintDefaults()
	}
	var file, cursor, slug, key, suffix string
	method := http.MethodGet
	switch command {
	case "read":
		suffix = "/content"
		fs.StringVar(&cursor, "cursor", "", "Continuation cursor from a previous read")
	case "edit":
		suffix = "/content"
		fs.StringVar(&file, "file", "", "Required JSON file containing expected_version and operations, or - for stdin")
	case "metadata":
		fs.StringVar(&file, "file", "", "JSON file with title, excerpt or tags, or - for stdin")
	case "social-preview":
		suffix = "/help-center"
		fs.StringVar(&file, "file", "", "JSON file with og_title, og_description, og_image_url or og_image_alt. Changes public output.")
	case "publish":
		suffix = "/publish"
		method = http.MethodPost
		fs.StringVar(&slug, "slug", "", "Public URL slug (omit to keep the current slug)")
	default:
		return errors.New(docsUsage)
	}
	if command != "read" {
		fs.StringVar(&key, "idempotency-key", "", "Reuse this key when retrying the same write")
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		fs.Usage()
		return nil
	}
	if len(args) < 2 {
		return errors.New("a document ID is required")
	}
	id := strings.TrimSpace(args[1])
	if id == "" || strings.HasPrefix(id, "-") || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return errors.New("invalid document ID")
	}
	if err := fs.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if command == "edit" && file == "" {
		return errors.New("edit requires --file with expected_version and operations")
	}
	path := "/documents/" + url.PathEscape(id) + suffix
	var body io.Reader
	if file != "" {
		data, err := a.docsPatch(file)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
		method = http.MethodPatch
	}
	if method == http.MethodPost && slug != "" {
		data, err := json.Marshal(map[string]string{"slug": slug})
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	if command == "read" {
		query := url.Values{"mode": {"full"}}
		if cursor != "" {
			query = url.Values{"cursor": {cursor}}
		}
		path += "?" + query.Encode()
	}
	if key != "" && method == http.MethodGet {
		return errors.New("--idempotency-key requires a write")
	}
	return a.docsRequest(method, path, body, key)
}

func (a *app) docsRequest(method, path string, body io.Reader, key string) error {
	api, err := a.publicAPI()
	if err != nil {
		return err
	}
	var result json.RawMessage
	if err := api.request(method, path, body, key, &result); err != nil {
		return err
	}
	return json.NewEncoder(a.out).Encode(result)
}

func (a *app) docsFile(path string) ([]byte, error) {
	var r io.Reader = a.in
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		r = file
	}
	const maxBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, errors.New("input file exceeds the API limit of 1 MiB")
	}
	return data, nil
}

func (a *app) docsPatch(path string) ([]byte, error) {
	data, err := a.docsFile(path)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || len(fields) == 0 {
		return nil, errors.New("expected a non-empty JSON object")
	}
	return data, nil
}
