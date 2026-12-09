dev_database_url := 'postgres://postgres:postgres@localhost:5432/default?sslmode=disable'
deploy_host := 'wgsltoy-staging'

# list recipes
default:
    @just --list

# install frontend dependencies
[group('setup')]
[working-directory('web')]
web-install:
    npm ci

# install dev tools outside of the nix shell
[group('setup')]
[working-directory('server')]
tools:
    go install tool
    go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
    go install -tags postgres github.com/golang-migrate/migrate/v4/cmd/migrate@latest

# start the local postgres container
[group('db')]
db:
    ./scripts/start-local-pg.sh

# apply migrations to the local database
[group('db')]
[working-directory('server')]
migrate:
    migrate -path migrations -database '{{ dev_database_url }}' up

# apply migrations to the deployed database over an SSH tunnel; set WGSLTOY_DB_PASSWORD or enter it when asked
[group('db')]
[working-directory('server')]
migrate-prod:
    #!/usr/bin/env bash
    set -euo pipefail
    # the password goes through the environment, not the URL, so it stays out of ps and needs no escaping
    export PGPASSWORD="${WGSLTOY_DB_PASSWORD:-}"
    [ -n "$PGPASSWORD" ] || { read -rsp 'wgsltoy database password: ' PGPASSWORD; echo; }
    # a control socket lets us close exactly this tunnel on exit
    sock="$(mktemp -u)"
    ssh -fN -M -S "$sock" -o ExitOnForwardFailure=yes -L 5433:127.0.0.1:5432 {{ deploy_host }}
    trap 'ssh -S "$sock" -O exit {{ deploy_host }} 2>/dev/null' EXIT
    db="postgres://wgsltoy@localhost:5433/wgsltoy?sslmode=disable"
    echo "database version: $(migrate -path migrations -database "$db" version 2>&1)"
    echo "newest migration: $(ls migrations | tail -1)"
    read -rp 'Apply pending migrations? [y/N] ' ok
    [ "$ok" = y ] || { echo 'no migrations applied' >&2; exit 1; }
    migrate -path migrations -database "$db" up

# regenerate mocks
[group('codegen')]
[working-directory('server')]
generate:
    go generate ./...

# regenerate the OpenAPI spec from the controller annotations
[group('codegen')]
[working-directory('server')]
openapi:
    #!/usr/bin/env bash
    set -euo pipefail
    out=$(mktemp -d)
    trap 'rm -rf "$out"' EXIT
    go tool swag init --v3.1 --quiet -g main.go -d cmd/wgsltoy,internal/controllers,internal/server -o "$out" --ot yaml
    mkdir -p ../docs/api
    mv "$out"/*.yaml ../docs/api/openapi.yaml

# format the server and frontend
[group('format')]
fmt: server-fmt web-fmt tf-fmt

# format the server
[group('format')]
[working-directory('server')]
server-fmt:
    golangci-lint fmt ./...

# format the frontend
[group('format')]
[working-directory('web')]
web-fmt:
    npm run format

# format the terraform
[group('format')]
[working-directory('terraform')]
tf-fmt:
    terraform fmt

# run the server and Vite with hot reload; the server restarts on Go and config changes
[group('dev')]
[working-directory('server')]
dev:
    #!/usr/bin/env bash
    set -euo pipefail
    # the dev build and Vite's reload file live in a temporary directory, removed on exit
    export WGSLTOY_DEV_DIR="$(mktemp -d)"
    trap 'rm -rf "$WGSLTOY_DEV_DIR"; kill 0' EXIT
    npm --prefix ../web run dev &
    APP_PROFILE=dev watchexec --restart --exts go,yaml --watch cmd --watch internal \
      --watch application.yaml --watch application-dev.yaml -- \
      'go build -o "$WGSLTOY_DEV_DIR/wgsltoy" ./cmd/wgsltoy && {
        (for _ in $(seq 100); do curl -sf localhost:8080/health >/dev/null && touch "$WGSLTOY_DEV_DIR/reload" && break; sleep 0.1; done) &
        exec "$WGSLTOY_DEV_DIR/wgsltoy"
      }'

# build the server and frontend
[group('build')]
build: server-build web-build

# build the server binary into bin/
[group('build')]
[working-directory('server')]
server-build:
    go build -o ../bin/wgsltoy ./cmd/wgsltoy

# build the frontend into web/dist/
[group('build')]
[working-directory('web')]
web-build:
    npm run build

# build the server wired to the frontend, with nix
[group('build')]
bundle:
    nix build .#bundle

# show infrastructure changes; extra args go to terraform
[group('infra')]
[working-directory('terraform')]
tf-plan *args:
    terraform plan {{ args }}

# apply infrastructure changes; extra args go to terraform
[group('infra')]
[working-directory('terraform')]
tf-apply *args:
    terraform apply {{ args }}

# fail if there are uncommitted changes
[group('deploy')]
deploy-check:
    @test -z "$(git status --porcelain)" || { echo 'uncommitted changes; deploy committed code only' >&2; exit 1; }

# test, build, and deploy to the box, following docs/lightsail-deploy.md; pauses for migrations before the swap
[group('deploy')]
deploy: deploy-check test web-build
    #!/usr/bin/env bash
    set -euo pipefail
    # unlock the SSH key once for every ssh and rsync below; start a temporary agent if there's none
    agent=0
    ssh-add -l >/dev/null 2>&1 || agent=$?
    if [ "$agent" -eq 2 ]; then
      eval "$(ssh-agent -s)" >/dev/null
      trap 'ssh-agent -k >/dev/null' EXIT
    fi
    [ "$agent" -eq 0 ] || ssh-add
    (cd server && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ../bin/wgsltoy ./cmd/wgsltoy)
    rsync -av --delete bin/wgsltoy server/application.yaml {{ deploy_host }}:/tmp/wgsltoy/
    rsync -av --delete web/templates web/dist {{ deploy_host }}:/tmp/wgsltoy/web/
    rsync -av deploy/Caddyfile {{ deploy_host }}:/tmp/Caddyfile
    echo "newest migration: $(ls server/migrations | tail -1)"
    read -rp 'Apply any new migrations now (just migrate-prod in another terminal). Continue with the swap? [y/N] ' ok
    [ "$ok" = y ] || { echo 'stopped before the swap; the running version is unchanged' >&2; exit 1; }
    ssh {{ deploy_host }} 'sudo rsync -a --delete /opt/wgsltoy/ /opt/wgsltoy.prev/ \
      && sudo rsync -a --delete /tmp/wgsltoy/ /opt/wgsltoy/ \
      && sudo systemctl restart wgsltoy \
      && caddy validate --adapter caddyfile --config /tmp/Caddyfile \
      && sudo install -m 644 /tmp/Caddyfile /etc/caddy/Caddyfile \
      && sudo systemctl reload caddy'
    ssh {{ deploy_host }} 'sleep 2; curl -sf localhost:8080/health && echo; systemctl is-active wgsltoy'

# run all tests
[group('test')]
test: server-test web-test

# run unit tests, static checks, and the linter on the server
[group('test')]
server-test: server-unit server-static server-lint

# run unit tests
[group('test')]
[working-directory('server')]
server-unit:
    go test ./...

# check that everything compiles, then check for nil dereferences
[group('test')]
[working-directory('server')]
server-static:
    go tool go-compiles ./...
    go tool nilaway -include-pkgs github.com/sdedovic/wgsltoy -exclude-file-docstrings "Code generated" ./...

# run linter
[group('test')]
[working-directory('server')]
server-lint:
    golangci-lint run ./...

# type check, lint, unit test, and check formatting of the frontend
[group('test')]
[working-directory('web')]
web-test:
    npm run typecheck
    npm run lint
    npm test
    npm run format:check
