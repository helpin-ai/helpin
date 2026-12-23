package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type publicAPI struct {
	base, token string
	client      *http.Client
}

func (api publicAPI) get(path string, q url.Values, target any) error {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return api.request(http.MethodGet, path, nil, "", target)
}

func (api publicAPI) request(method, path string, body io.Reader, key string, target any) error {
	req, err := http.NewRequest(method, api.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+api.token)
	req.Header.Set("User-Agent", "helpin-cli/"+version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := api.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && !(method == http.MethodPost && resp.StatusCode == http.StatusCreated) {
		var result struct {
			Error struct{ Code, Message string }
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&result) == nil && result.Error.Code != "" {
			return fmt.Errorf("%s %s: %s (%s): %s", method, req.URL.EscapedPath(), resp.Status, result.Error.Code, result.Error.Message)
		}
		return fmt.Errorf("%s %s: %s", method, req.URL.EscapedPath(), resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(target)
}

func (a *app) publicAPI() (publicAPI, error) {
	base := strings.TrimRight(os.Getenv("HELPIN_API_BASE_URL"), "/")
	if base == "" {
		base = "https://api.helpin.ai/public/v1"
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !(u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return publicAPI{}, errors.New("expected an HTTPS API base URL or HTTP loopback URL")
	}
	token := os.Getenv("HELPIN_API_TOKEN")
	if token == "" {
		return publicAPI{}, errors.New("set HELPIN_API_TOKEN to a workspace-scoped public API bearer token")
	}
	client := *a.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return publicAPI{base, token, &client}, nil
}
