# Deploy on Oracle Cloud (Always Free)

One VM runs everything: Postgres + PostGIS, the Go API and Caddy, which adds HTTPS automatically. Everything below stays inside Oracle's **Always Free** tier: ₹0, no upgrade needed.

What the free tier gives you, and what this uses:
| Free tier allows | This setup uses |
|---|---|
| Ampere ARM: 4 OCPU + 24 GB RAM in total | 2 OCPU + 12 GB (or all 4 / 24) |
| 200 GB block storage in total | 50 GB boot disk (the default) |
| 10 TB outbound traffic a month | far less: readers get small cached files |

## 1. Account (you, once)
1. Sign up at cloud.oracle.com and pick the **Free Tier** account. A card is needed to verify you; it is not charged as long as you only create resources marked **Always Free-eligible**.
2. **Home region: India South (Hyderabad)**, closest to AP riders. You cannot change it later, and free ARM VMs can only be created in the home region.

## 2. Create the VM
Compute → Instances → **Create instance**:
- **Image:** Canonical Ubuntu 24.04
- **Shape:** Ampere → `VM.Standard.A1.Flex`, **2 OCPU, 12 GB**. Check the *Always Free-eligible* label is shown.
- **Networking:** create a new VCN with a public subnet; **assign a public IPv4 address**
- **SSH keys:** "Generate a key pair" and download the private key (or paste your own public key)
- **Boot volume:** leave the default (about 50 GB)
- Create.

**"Out of host capacity"** is common for free ARM VMs. Try each availability domain (AD-1/2/3, if your region has several), try 1 OCPU / 6 GB, or retry at a different time of day; capacity frees up as others delete VMs.
**Last resort:** the free AMD shape `VM.Standard.E2.1.Micro` (1 GB RAM) also works. It is slow, and `setup.sh` adds swap so the build fits in memory.

Keep the VM's public IP: it stays the same while the VM exists (stopping and starting is fine). Terminating the VM loses it, and with it the `sslip.io` address the apps use.

## 3. Open the ports
Networking → Virtual cloud networks → your VCN → Security → **Default Security List** → Add Ingress Rules, source `0.0.0.0/0`:
- TCP, destination port `80`
- TCP, destination port `443`
- UDP, destination port `443`

## 4. Install
```powershell
ssh -i path\to\ssh-key.key ubuntu@<PUBLIC_IP>
```
On the VM:
```sh
curl -fsSL https://raw.githubusercontent.com/notashock/project-bustrack/main/deploy/setup.sh | bash
```
It installs Docker, opens the VM's own firewall, writes random secrets to `~/project-bustrack/backend/.env`, starts the stack, imports the timetable, adds a nightly backup and prints the URL, e.g. `https://1-2-3-4.sslip.io` (a free name that points at your IP, so HTTPS works without buying a domain).

Check: open the URL; `https://<url>/v1/stats` returns JSON.

## 5. Point the apps at it
- Web: already served at the URL.
- Android: `.\gradlew assembleRelease -PapiBase=https://<url>/` (keep the trailing `/`).

## Day to day
| Task | Command (on the VM) |
|---|---|
| Update to latest `main` | `bash ~/project-bustrack/deploy/setup.sh` |
| Logs | `cd ~/project-bustrack/backend && sudo docker compose -f docker-compose.yml -f ../deploy/docker-compose.prod.yml logs -f api` |
| Stats | `curl https://<url>/v1/stats` |
| Copy backups to your PC | `scp -i key ubuntu@<IP>:backups/*.dump .` (run on your PC) |
| Restore a backup | `sudo docker compose ... exec -T db pg_restore -U bus -d bus --clean < bus-Mon.dump` |

- **Own domain later:** add a DNS `A` record to the VM's IP, set `DOMAIN=` in `backend/.env`, rerun `setup.sh`.
- **Cloudflare later:** proxy the domain, and set `CLIENT_IP_HEADER: CF-Connecting-IP` in `docker-compose.prod.yml`.
- **Back up `backend/.env`** somewhere safe. Losing `TOKEN_SECRET` only makes phones re-register; backups restore into a new VM without it.
- Backups stay on the VM's disk. Copy them off now and then, or a lost VM loses the data.

## Free-tier rules to know
- **Idle VMs get stopped.** Oracle may stop an Always Free VM that stays idle for 7 days (CPU, network and, for ARM, memory all under 20%). Early on, with few riders, that can happen. Nothing is deleted: Compute → Instances → your VM → **Start**, and everything comes back on its own (containers restart automatically). Add a free uptime monitor (for example UptimeRobot) on `https://<url>/healthz` so you get an email when it goes down. Once real riders use it, the VM is no longer idle.
- **Only create "Always Free-eligible" things.** Anything without that label (bigger shapes, load balancers beyond the free one, extra storage over 200 GB) can be billed once your free trial credit ends.
- **The free trial credit** (the first 30 days) is separate. When it ends, Always Free resources keep running; anything else is stopped.
