#!/bin/sh
# Local request with synthetic data. Use a disposable test installation.

curl -X POST 'http://localhost:3000/api.12e?p_asdas=sample-key-2' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.1' \
  -e 'https://demo.example.com/' \
  --data '{"api_key":"sample-key-2","event_type":"test","url":"https://demo.example.com/app","user":{"id":"user-1001","custom":{"plan":"trial"}}}'
