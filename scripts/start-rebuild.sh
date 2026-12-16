#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
docker compose -f deployments/docker-compose.yaml build --no-cache
exec docker compose -f deployments/docker-compose.yaml up --force-recreate
