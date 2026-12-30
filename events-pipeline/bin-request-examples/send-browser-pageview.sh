#!/bin/sh
# Local request with synthetic data. Use a disposable test installation.

curl -X POST 'http://localhost:3000/api.hfb14?p_p3yb2=sample-key-2&cookie_policy=strict&ip_policy=strict' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.1' \
  --compressed -H 'Origin: https://demo.example.com' \
  --data '[{"event_id":"","user":{"anonymous_id":""},"ids":{},"utc_time":"2025-01-15T12:00:00Z","local_tz_offset":0,"referer":"","url":"https://demo.example.com/app","page_title":"Example workspace","doc_path":"/app","doc_host":"demo.example.com","doc_search":"","screen_resolution":"1920x1080","vp_size":"1024x768","user_agent":"ExampleBrowser/1.0","user_language":"en-US","doc_encoding":"UTF-8","utm":{},"click_id":{},"api_key":"sample-key-9","src":"demo","event_type":"pageview"}]'
