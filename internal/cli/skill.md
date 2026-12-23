---
name: gowec
description: Manage a WEC cloud account with the gowec CLI - VMs, volumes, object storage buckets, snapshots, backups, VPCs, networks, public addresses, firewall ACLs and security groups, site-to-site VPN, SSH keys and support tickets. Use for listing or inspecting WEC resources, starting, stopping or resizing a VM, pricing a VM size, opening a port, opening a support ticket, and before anything that costs money or deletes on WEC.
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

`gowec auth status` shows the account, what the key may do, whether it may spend or delete, and
when it expires. Read this first, so you know which commands will be refused.

## Reading

Reading changes nothing and costs nothing. Use `-o json` when you parse output: it prints the API's own objects,
and `vm list` makes one API call instead of three. `-q` prints ids only.

    gowec auth status
    gowec vm list -o json
    gowec vm get <vm>
    gowec volume list
    gowec bucket list
    gowec vpc list
    gowec network list
    gowec address list
    gowec firewall acl list
    gowec firewall acl rules <acl>
    gowec ticket list
    gowec zone list
    gowec size list --zone <zone>
    gowec template list --zone <zone>

## Pricing

`gowec price list` shows what each VM size costs a month. It has no prices for disks, addresses or backups: say so
instead of guessing. `bucket create` names the storage rate per GB-month in its question when WEC has one.

## Spending and deleting

WEC bills what exists, for as long as it exists. These commands add to the bill or destroy something:
- `vm create` and `vm resize`
- `volume create` and `volume resize`
- `address allocate`
- `backup enable`
- `bucket create`, and `bucket cp` uploads (what a bucket stores is billed by the GB; uploads don't ask)
- every `delete`, `release`, `restore` and `revert`

Run one only after the person has agreed to that exact action. For a VM, tell them the size's price first. Without
a terminal gowec refuses all of these unless `--yes` is passed, so pass `--yes` only with the person's agreement.

To show the person exactly what a command will do, run it with `--dry-run` first: gowec looks the names up and prints
the question and the call it would send, and changes nothing.

## Buckets

    gowec bucket cp <file> <bucket>:<key>       # upload, up to 5 GB; <bucket>: keeps the file's name
    gowec bucket cp <bucket>:<key> <file>       # download
    gowec bucket link <bucket>:<key> --expires 1h -q

A link from `bucket link` works like a password until it expires: anyone holding it can download the object, with no
key. Make one only when the person asks, with the shortest `--expires` that serves them, and put it only where they
ask. `bucket delete` works only on an empty bucket, and gowec can't list or delete the objects in one.

## Changes that interrupt traffic

Say so before you run any of these: `vm stop`, `vm reboot`, `vm resize`, `network restart` and `vpc restart` (every
VM on that network or VPC), `vpn reset`, `vpn disconnect`, and firewall rule changes on a network in use.

## Waiting and errors

Long actions wait until they finish. `-d` returns an id instead, to follow with `gowec job wait <id>`.

| Exit code | Meaning |
|---|---|
| 0 | It worked |
| 1 | The API refused, a job failed, or the answer was no |
| 2 | The command was wrong, or it needs `--yes` |
| 130 | Interrupted |

An error prints the API's message and code, any names to choose from, and a request id. Quote the request id to
WEC support.
