package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestVersionCheck(t *testing.T) {
	original := version
	t.Cleanup(func() { version = original })
	const latest = "cli-v0.10.11"
	for _, test := range []struct{ installed, status string }{
		{"cli-v0.9.9", "update_available"},
		{"cli-v0.10.2", "update_available"},
		{latest, "current"},
		{"cli-v0.11.0", "ahead"},
		{"dev", "unknown"},
		{"community-v0.2.0", "unknown"},
	} {
		t.Run(test.installed, func(t *testing.T) {
			version = test.installed
			a, out := testApp(t)
			a.client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.Query().Get("page") == "1" {
					return &http.Response{StatusCode: 200, Header: http.Header{"Link": {`<page2>; rel="next"`}}, Body: io.NopCloser(strings.NewReader(`[{"tag_name":"community-v0.2.0"},{"tag_name":"cli-v0.11.1","draft":true}]`))}, nil
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`[{"tag_name":"` + latest + `"}]`))}, nil
			})}
			if err := a.execute([]string{"version", "--check", "--json"}); err != nil {
				t.Fatal(err)
			}
			var info map[string]string
			if err := json.Unmarshal(out.Bytes(), &info); err != nil {
				t.Fatal(err)
			}
			if info["status"] != test.status || info["installed"] != version || info["latest"] != latest || info["release_url"] != repository+"/releases/tag/"+latest {
				t.Fatal(info)
			}
		})
	}
}

func TestVersionIsOfflineUnlessChecking(t *testing.T) {
	a, out := testApp(t)
	a.client = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})}
	if err := a.execute([]string{"--version"}); err != nil || out.String() != "Helpin "+version+"\n" {
		t.Fatalf("version: %q, %v", out, err)
	}
	out.Reset()
	if err := a.execute([]string{"version", "--check", "--json"}); err == nil || out.Len() != 0 {
		t.Fatalf("failed check: %q, %v", out, err)
	}
}
