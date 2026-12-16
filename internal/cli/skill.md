---
name: gowec
description: Manage a WEC cloud account with the gowec CLI - VMs, prepaid plans, volumes, snapshots, backups, VPCs, networks, public addresses, load balancers, firewall ACLs and security groups, site-to-site VPN, SSH keys, the wallet and support tickets. Use for listing or inspecting WEC resources, starting, stopping or resizing a VM, pricing something before buying it, opening a port, checking the wallet, opening a support ticket, and before anything that spends wallet money or deletes on WEC.
---

# gowec

gowec {{VERSION}} is the terminal client for WEC's public API. Every command has the form
`gowec <resource> <action> [target] [flags]`, and `gowec <resource> --help` lists its actions, flags and examples.
Targets are names or ids, matched without regard to case. An unknown or ambiguous name fails and lists the
choices.

## Logging in

The API key acts as the person who made it. Never ask for it in chat, print it, write it to a file or put it on a
command line. The person logs in themselves with `gowec auth login`, which asks for the key without echoing it
and checks it before saving. A script can set `GOWEC_TOKEN` in its environment instead.

`gowec auth status` shows the account, what the key may do, whether it may spend from the wallet or delete, and
when it expires. Read this first, so you know which commands will be refused.

## Reading

Reading changes nothing and costs nothing. Use `-o json` when you parse output: it prints the API's own objects,
and `vm list` makes one API call instead of four. `-q` prints ids only.

    gowec auth status
    gowec vm list -o json
    gowec vm get <vm>
    gowec plan list
    gowec volume list
    gowec vpc list
    gowec network list
    gowec address list
    gowec lb list --vpc <vpc>
    gowec firewall acl list
    gowec firewall acl rules <acl>
    gowec wallet show
    gowec ticket list
    gowec zone list
    gowec size list --zone <zone>
    gowec template list --zone <zone>

## Pricing

Quotes are free. Use them to answer what something would cost:

    gowec plan quote --size <size> --disk <GB>
    gowec plan addon quote <vm>
    gowec price list
    gowec bundle list --zone <zone>

## Spending and deleting

These commands cost money or destroy something:
- `vm create`
- `volume create`
- `plan upgrade`
- `plan addon add`
- `address allocate`
- `lb create`
- `backup enable`
- `plan delete-now`
- every `delete`, `release`, `restore` and `revert`
- `vm resize`

Run one only after the person has agreed to that exact action and, for a paid one, to its quoted price.
On prepaid, `vm create`, `volume create --term`, `plan upgrade` and `plan addon add` take `--max-price <the quoted
total>`, so a changed price is refused instead of charged. Postpaid accounts have no plans, wallet or quotes: things
are billed while they exist, and `--term` and `--max-price` are refused. `address allocate`, `lb create`,
`backup enable` and `vm resize` don't take `--max-price`: show the person the price gowec prints, and pass `--yes` only after they agree to it. Without a terminal gowec
refuses all of these unless `--yes` is passed, so pass `--yes` only with the person's agreement. If the price
changes, gowec stops and shows the new one. Never retry at the new price on your own.

A VM on a prepaid plan is deleted only together with its plan, with `gowec plan delete-now <plan>`. `vm delete`
refuses and prints that command. Do not turn one into the other without asking, because a plan delete moves
money.

## Changes that interrupt traffic

Say so before you run any of these: `vm stop`, `vm reboot`, `network restart` and `vpc restart` (every VM on that
network or VPC), `network acl`, `address detach`, `vpn reset`, `vpn disconnect`, and firewall rule changes on a network
in use. `vm stop --force`, the two restarts, `network acl`, `address detach`, `vpn reset` and `volume detach` on a boot
disk ask first, so without a terminal they need `--yes`: pass it only with the person's agreement.

`vm resize` needs a stopped VM. After detaching a boot disk, put it back with `gowec volume attach <volume> --vm <vm>
--boot`; without `--boot` it comes back as a data disk and the VM can't start.

## Waiting and errors

Long actions wait until they finish. `-d` returns an id instead, to follow with `gowec job wait <id>`,
`gowec launch wait <id>` or `gowec upgrade wait <id>`.

| Exit code | Meaning |
|---|---|
| 0 | It worked |
| 1 | The API refused, a job failed, or the answer was no |
| 2 | The command was wrong, or it needs `--yes` |
| 130 | Interrupted |

An error prints the API's message and code, any names to choose from, and a request id. Quote the request id to
WEC support.
