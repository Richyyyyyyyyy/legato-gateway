# Reconciling a final supplier charge

[Operating guide](operations.md#cumulative-procurement-terms) · [Execution evidence](architecture.md#request-path)

An upstream timeout leaves a commitment pending. A measured completion can also differ from the final supplier bill. The offline operator can record **one reviewed total per attempt**. This command does not contact a supplier, send a request, change delivery, issue a customer credit or initiate a payment.

## Match the evidence

1. Use `legato trace -id REQUEST_ID` to identify the physical attempt. On a two-attempt trace, match each invoice line separately. Never use the customer key, an ordinal or a request total as the charge identity.
2. Use `legato obligation -attempt ATTEMPT_ID` with the approved database. Confirm the pool, unit, original UTC month, maximum and existing cost. A null cost is unknown. A zero cost is a verified zero. Legacy approvals may have null historical limits.
3. Verify the final statement outside the gateway. Require a unique supplier account, invoice and line identity backed by the original document. Store the evidence in restricted operator storage. Use its stable lowercase SHA-256 line identity as `reference`. Exclude the amount from that identity so a changed amount cannot masquerade as another charge. A digest alone proves no entitlement.
4. Have a second operator compare the evidence, amount, currency, scale, month and database before recording. Reject ambiguous, partial, aggregate or incorrectly converted amounts. This CLI relies on trusted operating-system and database access. It does not establish supplier authenticity or enforce a two-person approval process.

## Record once

Create a private JSON file outside the repository. The following synthetic record books 19 units against a pending attempt originally capped at 16. Each unit is 0.00000001 USD.

```json
{
  "attempt": "1234567890abcdef1234567890abcdef",
  "pool": "sample-pool",
  "unit": "USD/8",
  "period": "2024-01",
  "expected": "pending",
  "amount": "19",
  "reference": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
}
```

Use the original `period` even when the invoice arrives later. The `expected` value is either `pending` or the exact decimal string of the previously measured cost. The final `amount` is the whole nonnegative total in pool units, at most 9223372036854775807. Use canonical decimal strings with no sign, fractional part or leading zeros. An unresolved dispute, a refund or a subsequent correction needs separate review. Do not invent another attempt.

```sh
legato record-statement -file reviewed-line.json
legato obligation -attempt 1234567890abcdef1234567890abcdef
```

A planned, canceled-before-send or active attempt cannot be booked. The database locks the original obligation, checks the expected value and stores the reference, unmodified prior amount and final amount. Pending commitments close once. An existing measured cost is replaced by applying only the difference to the pool. A byte-equivalent set of fields is safe to resubmit if the CLI output was lost. A different reference or changed fields conflict. Reusing a line on another attempt also conflicts. Read back the original result before investigating any ambiguity.

## If the pool stops

The command reports the accepted liability in full. The example adds 19 to confirmed purchases and records an excess of 3. Either an individual excess or a revised aggregate above the pool ceiling stops **all new purchases in that pool**, including zero-cost sends. The CLI warns on stderr and the administrator's resource view shows the stop after refresh. Forward these signals to the operator on duty. The cumulative excess sums individual overruns. It can be zero for an aggregate-only stop. The database freezes the permit count at the stop. A revised approval cannot lower the ceiling below current exposure. If a bill has already taken the pool above its limit, the operator may preserve or increase the existing ceiling to publish unrelated changes.

Already authorized effects can still complete. Preserve all statement records, compare outstanding commitments and account for unknown sends. A fresh configuration, a later month and a lower subsequent bill cannot remove the stop. There is no automatic resume or general invoice import. Keep this pool stopped pending independent ledger review. Do not erase an obligation, restore an older snapshot or make a new pool to evade the limit.

The gateway's original usage evidence remains available. A metering disagreement can remain visible in external reconciliation after a verified supplier statement. Treat it as a discrepancy for the operator. The original customer settlement stays with its billing authority. Use the exact decimal strings from `obligation` for accounting. The legacy `trace` command preserves its original JSON number format. Floating-point readers can lose precision on large statement amounts.
