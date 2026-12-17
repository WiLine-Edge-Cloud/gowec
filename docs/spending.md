# Spending and deleting

[← gowec](../README.md) · [Docs](README.md)

Every command that charges the wallet or destroys something asks first.

**Paid commands quote first.** These commands get the price, show a summary, and only then ask:
- `vm create`
- `volume create --term`
- `plan upgrade`
- `plan addon add`

`address allocate` and `backup enable` also price the charge before asking: the question says what the wallet is charged for the first month, or that the VM's plan already includes it.

```
VM       web-2
Size     wa-gnp-1.1c-0.5gb
Term     12 months
Total    $29.28  ($2.44 a month)

? Launch web-2 and charge $29.28 to the wallet? [y/N]
```

**Other paid or destructive commands ask without a quote:**
- deletes, releases, restores and reverts;
- `vm resize`.

**Without a terminal, gowec never guesses.** Every one of these refuses unless you pass `--yes`.

**A price ceiling.** Paid commands that quote also accept `--max-price N`:
- at or below that price, they go ahead without asking;
- above it, they refuse and nothing is charged.

**A price that changes is never accepted for you.** If the price changes between the quote and the purchase, the API refuses the purchase and nothing is charged. gowec shows the new price and stops; it never re-sends at the new price on its own.

**Retries never charge twice.** Every paid call carries an `Idempotency-Key`, so if gowec retries after a network failure, the API repeats its first answer instead of charging again.

**Deleting a VM on a plan.** A prepaid VM is deleted together with its plan, so `vm delete` refuses and prints the command to use:

```
! web-2 runs on a plan, so it is deleted with its plan.
  → gowec plan delete-now b550e80c-…   (its unused days go back to the wallet)
```

gowec never turns one into the other for you, because a plan delete moves money.
