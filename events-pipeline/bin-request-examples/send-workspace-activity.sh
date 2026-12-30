#!/bin/sh
# Local request with synthetic data. Use a disposable test installation.

curl -X POST 'http://localhost:3000/api/v1/s2s/event?token=sample-key-6' \
  -H 'Content-Type: application/json' \
  -H 'X-Forwarded-For: 192.0.2.1' \
  -e 'https://demo.example.com/' \
  --data '{"api_key":"sample-key-5","event_type":"first_space_activity","src":"demo","ids":{},"url":"https://demo.example.com/app","user":{"anonymous_id":"visitor-1001","id":"user-1001","email":"maya@northstar.example","created_at":"2025-01-15 12:00:00","first_name":"Maya","last_name":"Chen"},"company":{"id":"company-1001","name":"Northstar Labs","created_at":"2025-01-15 12:00:00","custom":{"plan":"standard","activity_status":"active","last_activity_at":null,"on_trial":false}},"event_attributes":{"space_id":"space-1001","space_code":"demo","space_name":"Example space","active_domain":"demo.example.com"}}'
