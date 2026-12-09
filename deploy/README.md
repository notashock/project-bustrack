# Deploy on Oracle Cloud (Always Free)

One VM runs everything: Postgres + PostGIS, the Go API and Caddy, which adds HTTPS automatically. Cost: ₹0 within Always Free limits.

## 1. Account (you, once)
1. Sign up at cloud.oracle.com. A card is needed to verify you; Always Free resources are not charged.
2. **Home region: India South (Hyderabad)**, closest to AP riders. You cannot change it later.
3. Recommended: upgrade the account to **Pay As You Go**. You still pay nothing inside the free limits, but Oracle stops reclaiming "idle" free VMs and ARM capacity is easier to get. Without it, a quiet VM can be stopped after 7 days of low CPU.

## 2. Create the VM
Compute → Instances → **Create instance**:
- **Image:** Canonical Ubuntu 24.04
- **Shape:** Ampere → `VM.Standard.A1.Flex`, **2 OCPU, 12 GB** (free allows up to 4 OCPU / 24 GB in total)
- **Networking:** create a new VCN with a public subnet; **assign a public IPv4 address**
- **SSH keys:** "Generate a key pair" and download the private key (or paste your own public key)
- Create. If it says *Out of host capacity*, try another availability domain or retry later.

Optional: Networking → IP management → reserve the public IP and attach it, so the address survives a VM rebuild.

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
