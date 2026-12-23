# Commands

[← gowec](../README.md) · [Docs](README.md)

Every command with examples. `gowec --help` and `gowec <resource> --help` show the same from the terminal.

- [How commands read](#how-commands-read)
- [VMs](#vms) · [Storage](#storage) · [Networking](#networking) · [Account](#account) · [Catalog](#catalog)
- [Following background work](#following-background-work)
- [Known limits](#known-limits)

## How commands read

```
gowec <resource> <action> [target] [flags]
```

- **Targets are names or ids.** Name lookup ignores case.
  - Addresses also take the IP.
  - Tickets take their number (as in the emails) or their id.
  - ACL rules take their number.
- **Unknown or ambiguous names fail.** The error lists the names that exist, or the ids that match, so you can pick one.
- **Resource names have aliases.** Every resource accepts its plural, plus short forms: `machine` and `instance` for `vm`, `vol`, `ip`, `fw`, `ctx`.

`gowec --help` and `gowec <resource> --help` show every command, its flags (required ones first) and examples.

## VMs

```bash
gowec vm list                         # the instances table (below)
gowec vm list --status stopped -q     # ids only
gowec vm get web-1                    # everything about one VM
gowec vm start web-1                  # waits until WEC is done
gowec vm stop web-1 --force           # pull the plug
gowec vm reboot web-1 -d              # detach: print the job id instead of waiting
gowec vm resize web-1 --size wa-gnp-1.2c-4gb
gowec vm rename web-1 --name api-1
gowec vm delete web-1                 # its backups are kept
gowec vm delete web-1 --delete-backups
gowec vm create --name web-2 --zone princeton --template "Ubuntu 24.04 LTS" \
  --size wa-gnp-1.1c-0.5gb --disk 20 --network Default-Subnet
```

`vm create` also takes:

- `--ssh-key <name>`: a registered SSH key. Repeat it for more keys.
- `--ip <address>`: the VM's IPv4 address. It must be inside the network's range.
- `--user-data <file>`: a cloud-init file run on first boot, or `-` for stdin. gowec sends it base64-encoded; WEC takes up to 4096 characters once encoded (about 3 KB before).
- `--password-stdin`: the VM's password, read from the first line of stdin, so it stays out of your shell history. It can't be combined with `--user-data -`.

`vm create` lists what you set (the password only as "set") with the price before it asks.

`vm list` matches the portal's instances table. Each VM takes two lines:

```
NAME                         RESOURCES               USAGE 24H              STATUS      PUBLIC IP     BACKUPS     CREATED
hardy-tiger-b564 Basic AMD   2 vCPU · 4 GB           ▁▂▁▁█▁▁▁▁▁▁▁ 0% cpu    ▶ Running   No address    ✓ Daily     Oct 14, 2026
Ubuntu 24.04 LTS             50 GB disk · 2000 MHz                8% mem                                              64 days ago
```

| Column | What it shows |
|---|---|
| Name | The tier (Basic, High Performance, Enterprise, AI Optimized) and CPU vendor, then the OS |
| Resources | Size, disk and CPU speed |
| Usage 24h | A CPU sparkline for the last day, with current CPU and memory |
| Status, zone, address, backups | As in the portal |
| Created | The day it was created, and how long ago |

- **Narrow terminals:** columns drop until the table fits, least useful first. Zone goes first when every VM is in the same zone.
- **Missing data:** if volumes or usage can't be read (for example, a key without storage view), those cells show "—" and the list still appears.

## Storage

Volumes:

```bash
gowec volume list
gowec volume get data-1
gowec volume create --name data-1 --zone princeton --offering s-nvme-1-50gb
gowec volume create --name scratch --zone princeton --offering Custom --size 200 --vm web-1
gowec volume attach data-1 --vm web-1
gowec volume detach data-1
gowec volume resize scratch --size 400
gowec volume delete data-1
```

Snapshots of a volume, snapshots of a whole VM, and snapshot schedules:

```bash
gowec snapshot create data-1 --name before-upgrade
gowec snapshot list --volume data-1
gowec snapshot revert before-upgrade
gowec snapshot delete before-upgrade
gowec snapshot vm create web-1 --name pre-deploy --memory
gowec snapshot policy create data-1 --interval daily --at 03:00 --keep 7
gowec snapshot policy list
```

Backups and backup schedules:

```bash
gowec backup list --vm web-1
gowec backup create web-1
gowec backup restore <backup-id>              # overwrites the VM's disks
gowec backup enable web-1
gowec backup disable web-1 --delete-backups
gowec backup schedule create web-1 --interval weekly --at 23:30 --day sun --keep 4
gowec backup offering list
```

Schedules take `--interval` (hourly, daily, weekly or monthly) and `--at`:
- `--at HH:MM` gives the time; for hourly, give only the minute.
- Weekly schedules also need `--day` with a weekday (`mon` … `sun`).
- Monthly schedules also need `--day` with a day of the month (1–28).
- Times are UTC unless you pass `--timezone`.

Buckets (object storage):

```bash
gowec bucket list                                # sizes are refreshed hourly
gowec bucket get logs
gowec bucket create logs --quota 200             # names the storage rate, then asks
gowec bucket cp report.pdf logs:                 # upload; the key is the file's name
gowec bucket cp report.pdf logs:reports/2026/    # upload into a folder
gowec bucket cp logs:reports/2026/report.pdf .   # download
gowec bucket link logs:reports/2026/report.pdf --expires 24h
gowec bucket delete logs                         # only an empty bucket
```

- Bucket names are shared by everyone on the object store: 3 to 63 lowercase letters, digits, dots and hyphens. `--quota` defaults to 100 GB.
- `cp` copies one file. The side written `<bucket>:<key>` is the bucket; a Windows path such as `C:\reports\q4.pdf` stays a local file.
  - One upload takes up to 5 GB. gowec refuses a bigger file before it sends anything, and streams the file rather than reading it into memory.
  - A download goes to a temporary file beside the destination and is renamed once complete, so a failed one leaves nothing behind. Into a folder, it keeps the object's name.
- `link` prints a signed download link and when it expires: `--expires` takes `1m` to `168h`, default `1h`. Anyone with the link can download the object until then, without a key or an account, so share it like a password. `-q` prints only the link.
- `delete` works only on an empty bucket. The size in `bucket list` is refreshed hourly, so a bucket you just emptied can still show its old size; it deletes anyway.

## Networking

```bash
gowec vpc list                                # with its networks and source NAT address
gowec vpc get prod
gowec network list --vpc prod
gowec network rules Default-Subnet
gowec network offering list                   # the kinds of network --offering takes
gowec vpc offering list
gowec vpc create --name prod --zone princeton --cidr 10.1.0.0/16 --offering "Default VPC offering"
gowec address list
gowec address allocate --vpc prod --vm web-1
gowec address attach 203.0.113.10 --vm web-1     # static NAT
gowec address detach 203.0.113.10
gowec address release 203.0.113.10
```

Firewall: network ACLs and their rules, and security groups:

```bash
gowec firewall acl list
gowec firewall acl create --vpc prod --name web-acl
gowec firewall acl rules web-acl                       # in the order they apply
gowec firewall acl rule add web-acl --protocol tcp --port 443 --number 10
gowec firewall acl rule update web-acl 10 --action deny   # flags left out keep their value
gowec firewall acl rule move web-acl 20 --before 10
gowec firewall acl rule delete web-acl 20
gowec firewall sg create --name web
gowec firewall sg rule add web --protocol tcp --port 22 --cidr 203.0.113.0/24
gowec firewall sg rules web
```

A rule without `--cidr` applies to any address.

Renaming, restarting and deleting:
- `network` and `vpc` both have `rename`, `restart` and `delete`.
- `vpc` also has `source-nat`, which changes the address outbound traffic leaves from.
- A restart briefly interrupts traffic for every VM on that network or VPC.

Site-to-site VPN: IPsec tunnels from a VPC to your offices' routers. An office is
saved once and can connect to several VPCs.

```bash
gowec vpn get prod                          # our address and range, and each tunnel's state
gowec vpn connect prod --name austin-dc --peer 52.10.20.7 --ranges 172.20.0.0/16
                                            # turns the VPN on, saves the office, connects
gowec vpn connect staging --office austin-dc
gowec vpn reset prod austin-dc              # drop the tunnel and negotiate it again
gowec vpn disconnect prod austin-dc
gowec vpn settings prod austin-dc           # what their router needs; add --show-key for the key
gowec vpn link prod staging                 # link two of your VPCs: both ends, one key nobody copies
gowec vpn unlink prod staging               # both tunnels and both offices go
gowec vpn disable prod
gowec vpn office list                       # offices and the VPCs each connects to
gowec vpn office create --name dallas --peer 52.10.20.33 --ranges 192.168.50.0/24
gowec vpn office update austin-dc --ranges 172.20.0.0/16,172.22.0.0/16 --dpd
gowec vpn office delete dallas
```

- The pre-shared key is asked for on a terminal, or read with `--psk-file <file>` (`-` for stdin).
  It is never a flag value, so it stays out of shell history. Only `vpn settings` returns it: that
  needs a key with `network:manage`, and every read is recorded in the account's events.
- Defaults: IKEv2, `aes256-sha256;modp2048` for both phases, 86400 s and 3600 s lifetimes.
  Change them with `--ike-version`, `--ike-policy`, `--esp-policy`, `--ike-lifetime` and `--esp-lifetime`.
- `office update` changes only the flags you pass and restarts the office's tunnels on every VPC.
- `--passive` only makes the connection start as Disconnected instead of Connecting. Our router still dials out.
- `vpn link` needs both VPCs' VPN on and ranges that don't overlap. The second VPC waits and the first
  dials out. A link shows in `vpn get` as the other VPC (`your VPC`); remove it with `vpn unlink`, not
  `vpn disconnect`.

## Account

```bash
gowec ssh-key add --name laptop --public-key-file ~/.ssh/id_ed25519.pub
gowec ssh-key list
gowec ticket list --since 2026-09-01
gowec ticket list --since 2026-09-01 --until 2026-09-30
gowec ticket get 781450
gowec ticket create --title "Need more backups" --message "…"
gowec ticket create --title "Disk is slow" --message "…" --regarding vm:web-1 --attach iostat.txt
gowec ticket comment 781450 --message "…" --attach error.png
```

- `ticket list` shows the last 30 days unless `--since`; `--until` ends the range (both days included), and on its own lists everything up to that day.
- `--regarding` names the resource the ticket is about: `vm:`, `volume:`, `vpc:`, `network:` or `address:`,
  then its name or id (an address also takes its IP).
- `--attach` sends a file with the ticket or the message; repeat it for more. Each file must be under 10 MB
  and not empty: gowec checks before it sends anything.

## Catalog

```bash
gowec zone list
gowec size list --zone princeton
gowec template list --zone princeton
gowec disk list
gowec price list                  # sizes and their prices
```

## Following background work

Long actions return an id. Commands wait by default; `-d` (`--detach`) prints the id instead. You can follow it later:

```bash
gowec job wait <job-id>            # create, start, stop, attach, …
```

`gowec job get` shows the current state once, without waiting.

## Known limits

These come from the public API, not from gowec:

- **VM snapshots aren't available yet.** The storage behind them doesn't support them yet, so WEC refuses them with an error.
- **`price list` shows the raw billing figures** for sizes only, not disks, addresses or backups. `bucket create` names the storage rate in its question.
- **Objects in a bucket can't be listed or deleted from gowec.** `bucket cp` and `bucket link` work on one object you name.
