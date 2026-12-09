# Deploy Runbook

Deploys the current checkout to `wgsltoy-staging`. Assumes the box was set up with [lightsail-setup.md](lightsail-setup.md).
Commands run on your machine, from the repo root, unless marked "on the box".

`just deploy` runs every step below except 4: it pauses before the swap so you can migrate first.

## 1. Check
```bash
git status    # deploy committed code only
just test
```

## 2. Build
```bash
just web-build
cd server && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ../bin/wgsltoy ./cmd/wgsltoy && cd ..
```

## 3. Copy up
```bash
rsync -av --delete bin/wgsltoy server/application.yaml wgsltoy-staging:/tmp/wgsltoy/
rsync -av --delete web/templates web/dist wgsltoy-staging:/tmp/wgsltoy/web/
rsync -av deploy/Caddyfile wgsltoy-staging:/tmp/Caddyfile
```
`--delete` drops files from earlier deploys, such as old hashed assets in `web/dist`.

## 4. Migrate, if there are new migrations
`just migrate-prod` does this step: it opens the tunnel, shows both versions, and asks before applying. By hand:

Open the tunnel, then compare the database's version with the newest file in `server/migrations`:
```bash
ssh -fN -o ExitOnForwardFailure=yes -L 5433:127.0.0.1:5432 wgsltoy-staging
DB='postgres://wgsltoy:<password>@localhost:5433/wgsltoy?sslmode=disable'
migrate -path server/migrations -database "$DB" version
ls server/migrations | tail -1
```
If the database is behind:
```bash
migrate -path server/migrations -database "$DB" up
```
Then close the tunnel:
```bash
pkill -f 'L 5433:127.0.0.1:5432'
```
Migrations run before the new code starts, so the old code briefly runs against the new schema. Keep them additive.

## 5. Swap and restart
```bash
ssh wgsltoy-staging 'sudo rsync -a --delete /opt/wgsltoy/ /opt/wgsltoy.prev/ \
  && sudo rsync -a --delete /tmp/wgsltoy/ /opt/wgsltoy/ \
  && sudo systemctl restart wgsltoy \
  && caddy validate --adapter caddyfile --config /tmp/Caddyfile \
  && sudo install -m 644 /tmp/Caddyfile /etc/caddy/Caddyfile \
  && sudo systemctl reload caddy'
```
The first `rsync` keeps the running version in `/opt/wgsltoy.prev` for rollback. The Caddyfile isn't kept, so a rollback leaves
the new one in place. Caddy reloads gracefully, so open connections aren't dropped.

## 6. Verify
```bash
ssh wgsltoy-staging 'curl -s localhost:8080/health; systemctl is-active wgsltoy'
```
Then open https://staging.wgsltoy.com. If something fails, read the logs on the box with `journalctl -u wgsltoy -f`.

## Rollback
```bash
ssh wgsltoy-staging 'sudo rsync -a --delete /opt/wgsltoy.prev/ /opt/wgsltoy/ && sudo systemctl restart wgsltoy'
```
This restores the code only. A migration from the bad deploy stays applied, and the previous code has to work with it.
