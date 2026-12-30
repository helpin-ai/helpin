#!/bin/sh
# Local request with synthetic data. Use a disposable test installation.

curl -X POST 'http://localhost:3000/api.12e?p_asdas=sample-key-2&cookie_policy=strict&ip_policy=strict' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.1' \
  -e 'https://demo.example.com/' \
  --data '{"api_key":"sample-key-7","event_type":"search","click_id":null,"ids":{},"utc_time":null,"local_tz_offset":null,"referrer":"","page_title":null,"doc_path":null,"doc_host":null,"doc_search":null,"screen_resolution":null,"vp_size":null,"user_agent":"","user_language":null,"doc_encoding":null,"user":{"custom":[],"anonymous_id":"visitor-1001"},"utm":null,"company":null,"event_attributes":null,"autocapture_attributes":null,"ip":"192.0.2.3","cookie_policy":"","ip_policy":"","received_at":"2025-01-15T12:00:00Z","src":null}'

curl -X POST 'http://localhost:3000/api.12e?p_asdas=sample-key-2&cookie_policy=strict&ip_policy=strict' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.4' \
  -e 'https://demo.example.com/' \
  --data '{"api_key":"sample-key-7","event_type":"search","click_id":null,"ids":{},"utc_time":null,"local_tz_offset":null,"referrer":"","page_title":null,"doc_path":null,"doc_host":null,"doc_search":null,"screen_resolution":null,"vp_size":null,"user_agent":"","user_language":null,"doc_encoding":null,"user":{"custom":[],"anonymous_id":"visitor-1001"},"utm":null,"company":null,"event_attributes":null,"autocapture_attributes":null,"ip":"192.0.2.3","cookie_policy":"","ip_policy":"","received_at":"2025-01-15T12:00:00Z","src":null}'
