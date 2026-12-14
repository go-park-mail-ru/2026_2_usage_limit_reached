#!/usr/bin/env bash
set -euo pipefail

# Порты и пути соответствуют конфигам текущего docker-compose.yaml.
# GET /authors и /feed также проверяют чтение из БД и взаимодействие сервисов.
for attempt in {1..24}; do
  if curl --fail --silent --max-time 5 'http://127.0.0.1:8081/authors?limit=1' > /dev/null &&
     curl --fail --silent --max-time 5 'http://127.0.0.1:8082/feed?limit=1' > /dev/null &&
     docker compose -f docker-compose.yaml exec -T monetization \
       wget -q -T 5 -O /dev/null http://127.0.0.1:9103/metrics; then
    echo 'Service smoke checks passed'
    exit 0
  fi
  echo "Waiting for services ($attempt/24)..."
  sleep 5
done

echo 'Services did not pass smoke checks' >&2
docker compose -f docker-compose.yaml ps -a >&2
exit 1
