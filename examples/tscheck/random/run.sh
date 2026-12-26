#!/usr/bin/env bash
# Compares the server with the generated Zod schemas and openapi.json on random
# types and random values:
#
#	bash examples/tscheck/random/run.sh [seed] [types] [values per type]
#
# It needs "npm install" in examples/tscheck. The program of the last run stays
# in examples/tscheck/random/_app, so the types of a difference can be read.
set -euo pipefail
seed=${1:-1} types=${2:-200} values=${3:-60}
cd "$(dirname "$0")/.."

rm -rf random/_app
go run ./random -seed "$seed" -types "$types" -out random/_app
go build -o random/_app/server ./random/_app
./random/_app/server random/_app >random/_app/server.log 2>&1 &
server=$!
trap 'kill $server 2>/dev/null || true' EXIT
for _ in $(seq 100); do
	(exec 3<>/dev/tcp/127.0.0.1/38124) 2>/dev/null && break
	kill -0 $server 2>/dev/null || { cat random/_app/server.log; exit 1; }
	sleep 0.1
done

npx tsc -p random
npx tsx random/compare.mjs "$PWD/random/_app" "$seed" "$values"
