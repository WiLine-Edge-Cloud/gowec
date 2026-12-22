# Spending and deleting

[← gowec](../README.md) · [Docs](README.md)

Every command that costs money or destroys something asks first.

**What you pay for.** WEC bills what you have, for as long as you have it. Nothing is charged when you create it, and gowec never takes a payment.

**These commands can add to the bill:**
- `vm create` and `vm resize`
- `volume create` and `volume resize`
- `address allocate`
- `backup enable`
- `bucket create`, and `bucket cp` uploads: what a bucket stores is billed by the GB. Uploads don't ask, but they need a key with **Can spend**.

`vm create` shows what it is about to make, with the size's monthly price, and only then asks:

```
VM       web-2
Size     wa-gnp-1.1c-0.5gb
Zone     princeton
System   Ubuntu 24.04 LTS
Disk     20 GB
Network  Default-Subnet
Price    $1.44 a month for the size; the disk is billed too

? Create web-2? It is billed while it exists. [y/N]
```

`bucket create` names the storage rate and what its quota would cost when full:

```
? Create bucket logs? Storage is billed at $0.16/GB-month on what you store; at its 100 GB quota that's up to $16.00/month. [y/N]
```

`gowec price list` shows what every size costs. The other commands ask without a price, and so does `bucket create` when WEC has no rate for storage: it never shows $0 for a price it doesn't have.

**Deletes, releases, restores and reverts ask too**, because they can't be undone.

**Without a terminal, gowec never guesses.** Every one of these refuses unless you pass `--yes`.

**`--dry-run` shows a change without making it.** gowec looks the names up, then prints the question it would ask and the
call it would send, and sends nothing. Passwords and pre-shared keys in the call are hidden. It works on any command that
changes something, and exits 0; with `-o json` the call comes as JSON.

```
$ gowec vm stop web-1 --force --dry-run
! Dry run: nothing was sent
It would ask:  Pull the plug on web-1 (Running)? What it hasn't written to disk is lost.
It would send: POST https://…/api/public/v1/machines/5d1e…/stop?forced=true
```

**Retries never create twice.** Every command that spends carries an `Idempotency-Key`, so if gowec retries after a network failure, the API repeats its first answer instead of doing it again.
