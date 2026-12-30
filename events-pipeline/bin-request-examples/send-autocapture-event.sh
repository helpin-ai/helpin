#!/bin/sh
# Local request with synthetic data. Use a disposable test installation.

# curl -X POST 'http://localhost:3000/api.12e?p_asdas=sample-key-2&cookie_policy=strict&ip_policy=strict' \
#   -H 'Content-Type: application/json' \
#   -H 'X-Forwarded-For: 192.0.2.1' \
#   -e 'https://demo.example.com/' \
#   --data '[{"event_id":"","user":{"anonymous_id":""},"ids":{},"utc_time":"2025-01-15T12:00:00Z","local_tz_offset":0,"referer":"","url":"https://demo.example.com/app","page_title":"Example workspace","doc_path":"/app","doc_host":"demo.example.com","doc_search":"","screen_resolution":"1920x1080","vp_size":"1024x768","user_agent":"ExampleBrowser/1.0","user_language":"en-US","doc_encoding":"UTF-8","utm":{},"click_id":{},"api_key":"sample-key-1","src":"demo","event_type":"pageview"}]'

# curl -X POST 'http://localhost:3000/api.12e?p_asdas=sample-key-2&cookie_policy=strict&ip_policy=strict' \
#   -H 'Content-Type: application/json' \
#   -H 'X-Forwarded-For: 192.0.2.1' \
#   -e 'https://demo.example.com/' \
#   --data '[{"event_id":"","user":{"anonymous_id":"visitor-1001","id":"user-1001","email":"maya@northstar.example","created_at":"2025-01-15T12:00:00Z","first_name":"Maya","last_name":"Chen","is_integrated_with_pixel":true},"ids":{"ajs_anonymous_id":"visitor-1001","ajs_user_id":"user-1001"},"utc_time":"2025-01-15T12:00:00Z","local_tz_offset":0,"referer":"","url":"https://demo.example.com/app","page_title":"Example workspace","doc_path":"/app","doc_host":"demo.example.com","doc_search":"?period=day","screen_resolution":"1920x1080","vp_size":"1024x768","user_agent":"ExampleBrowser/1.0","user_language":"en-US","doc_encoding":"UTF-8","utm":{},"click_id":{},"company":{"id":"company-1001","name":"Northstar Labs","created_at":"2025-01-15T12:00:00Z","custom":{"plan":"standard"}},"api_key":"sample-key-3","src":"demo","event_type":"$autocapture","autocapture_attributes":{"tag_name":"a","classes":[],"attr__class":"button","attr__href":"/app","el_text":"","event_type":"click"}}]'

curl -X POST 'http://localhost:3000/api.12e?p_asdas=sample-key-2&cookie_policy=strict&ip_policy=strict' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.1' \
  -e 'https://demo.example.com/' \
  --data '[{"event_id":"","user":{"anonymous_id":"visitor-1001","id":"user-1001","email":"maya@northstar.example","created_at":"2025-01-15T12:00:00Z","first_name":"Maya","last_name":"Chen","is_integrated_with_pixel":true},"ids":{"ajs_anonymous_id":"visitor-1001","ajs_user_id":"user-1001"},"utc_time":"2025-01-15T12:00:00Z","local_tz_offset":0,"referer":"https://demo.example.com/","url":"https://demo.example.com/app","page_title":"Example workspace","doc_path":"/app","doc_host":"demo.example.com","doc_search":"?period=day","screen_resolution":"1920x1080","vp_size":"1024x768","user_agent":"ExampleBrowser/1.0","user_language":"en-US","doc_encoding":"UTF-8","utm":{"campaign":1,"source":"example"},"click_id":{},"company":{"id":"company-1001","name":"Northstar Labs","created_at":"2025-01-15T12:00:00Z","custom":{"plan":"standard"}},"api_key":"sample-key-3","src":"demo","event_type":"$autocapture","autocapture_attributes":{"tag_name":"a","classes":[],"attr__class":"button","attr__href":"/app","el_text":1,"event_type":"click"}}]'
