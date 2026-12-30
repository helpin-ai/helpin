#!/bin/sh
# Local request with synthetic data. Use a disposable test installation.

curl -X POST 'http://localhost:3000/api.12e?p_asdas=sample-key-2' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.1' \
  -e 'https://demo.example.com/' \
  --data '{"api_key":"sample-key-4","event_type":"user_identify","click_id":{},"ids":{"fbp":"sample-click"},"utc_time":"2025-01-15T12:00:00Z","local_tz_offset":0,"referrer":"https://demo.example.com/","url":"https://demo.example.com/app","page_title":"Example workspace","doc_path":"/app","doc_host":"demo.example.com","doc_search":"","screen_resolution":"1920x1080","vp_size":"1024x768","user_agent":"ExampleBrowser/1.0","user_language":"en-US","doc_encoding":"UTF-8","user":{"id":1001,"last_name":"Chen","anonymous_id":"visitor-1001","email":"maya@northstar.example","created_at":"2025-01-15T12:00:00Z","first_name":"Maya"},"utm":{},"company":null,"event_attributes":null,"autocapture_attributes":null,"ip":"192.0.2.2","src":"demo"}'
