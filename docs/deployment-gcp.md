# Deploying on a GCP e2-micro

The target is the smallest VM: e2-micro, 2 shared vCPUs and 1 GB RAM. It is free-tier eligible in some US regions.

## 1. Create the VM

```bash
gcloud compute instances create wam \
  --machine-type=e2-micro --zone=us-central1-a \
  --image-family=debian-12 --image-project=debian-cloud \
  --boot-disk-size=20GB --tags=https-server
gcloud compute firewall-rules create allow-https --allow=tcp:80,tcp:443 --target-tags=https-server
```

Reserve a static external IP and point a DNS record (e.g. `wa.acme.com`) at it.

Add 1 GB of swap as a safety net:

```bash
sudo fallocate -l 1G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
```

## 2. Build and copy

On your machine:

```bash
make web server-linux
scp bin/whatsapp-multiplexer-linux-amd64 wam:/tmp/whatsapp-multiplexer
```

On the VM:

```bash
sudo useradd --system --home /opt/whatsapp-multiplexer --shell /usr/sbin/nologin wam
sudo install -d -o wam -g wam -m 750 /opt/whatsapp-multiplexer /opt/whatsapp-multiplexer/data
sudo install -o root -g root -m 755 /tmp/whatsapp-multiplexer /opt/whatsapp-multiplexer/
```

## 3. Configure

- Write `/opt/whatsapp-multiplexer/config.json` (owner `root:wam`, mode `640`):
  - `server.listen`: `127.0.0.1:8080`
  - `server.public_url`: `https://wa.acme.com`
  - `server.db_path`: `/opt/whatsapp-multiplexer/data/app.db`
- Write the secrets to `/etc/whatsapp-multiplexer.env` (mode `600`):

  ```
  WAM_OIDC_CLIENT_SECRET=GOCSPX-...
  ```

- Add `https://wa.acme.com/auth/callback` to the OAuth client's redirect URIs (see [gcp-oauth-setup.md](gcp-oauth-setup.md)).

## 4. systemd

```bash
sudo cp deploy/whatsapp-multiplexer.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now whatsapp-multiplexer
journalctl -u whatsapp-multiplexer -f
```

The unit sets `GOMEMLIMIT=300MiB` and `MemoryMax=450M`, plus sandboxing (`ProtectSystem=strict`, with only `data/` writable).

## 5. TLS with Caddy

```bash
sudo apt install -y caddy
sudo cp deploy/Caddyfile /etc/caddy/Caddyfile   # edit the domain
sudo systemctl reload caddy
```

Caddy obtains a Let's Encrypt certificate and proxies WebSockets automatically.

## 6. Link WhatsApp

Sign in as an admin, go to **Settings → Link WhatsApp → Generate QR code**, and scan it on the shared phone. The link persists in `data/app.db` across restarts.

## Backups

`data/app.db` holds the **WhatsApp session keys**, the message history, attribution and the audit log. Back it up while the service is running:

```bash
sqlite3 /opt/whatsapp-multiplexer/data/app.db ".backup '/var/backups/wam-$(date +%F).db'"
```

Copy backups off the VM, for example to a GCS bucket with restricted access, and treat them as secrets. Anyone holding the file can impersonate the linked device.

## Upgrades

Copy the new binary over the old one and restart the service. Schema migrations run automatically at startup.

## Monitoring

- `GET /healthz` returns `ok`.
- Check memory with `systemctl status whatsapp-multiplexer` or `ps -o rss= -p $(pidof whatsapp-multiplexer)`.
