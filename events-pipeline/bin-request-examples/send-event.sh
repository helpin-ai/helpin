#!/bin/sh
# Local request with synthetic data. Use a disposable test installation.

curl -X POST 'http://localhost:3000/event' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.1' \
  --data '[{"token":"sample-key-2","event":"test","properties":{"test":"sample"}},{"token":"sample-key-2","event":"test","properties":{"label":"sample"}}]'
