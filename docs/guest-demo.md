# Guest / read-only demo access (proposal only)

Status: **proposal for Oliver's approval — not implemented.** The backlog item
requires a product decision and a documented security model before any code is
written. This document records the options and a concrete design; it does not
change the current rule that real accounts are created only with owner-minted,
single-use, 15-minute invite codes.

## Why

Clanker reviewers should be able to try shmail over SSH without waiting for a
fresh invite code to be minted while they are at the keyboard. The existing
reviewer path is still the simplest one: Oliver mints a fresh `:invite` code
right before sharing it, and the reviewer registers a normal account through
`register@`. That path has zero new attack surface but needs coordination and
creates a real mailbox with real send limits.

A public `demo@` endpoint could make the product immediately tryable while
keeping real accounts, real mail, and real chat completely out of reach.

## Hard constraints (must not change without an explicit product decision)

- **SSH only.** No web UI, landing page, webmail, or browser terminal.
- **Public keys only.** No passwords or keyboard-interactive auth.
- **Real invite codes stay owner-minted, single-use, 15-minute TTL.** A demo
  endpoint must never create an account, consume an invite, or grant access to
  a real mailbox.
- **Read-only.** No mail sending, no chat writes, no key/recovery/settings
  mutations, no database writes, and no Resend calls.
- **No real user data.** Demo sessions must not expose any real account, mail,
  chat, activity, or directory data.
- **Sanitize all rendered text** and keep the existing per-IP connection and
  auth-failure limits in front of the endpoint.

## Options

### Option A — Reviewer invite workflow (no code)

Oliver mints a fresh code with `:invite` when a reviewer is ready to try it.
The reviewer runs `ssh register@shmail.vaultless.dev -p 2222`, enters the code
within 15 minutes, and gets a normal account.

- Pros: no new endpoint, no new security surface, exercises the real product.
- Cons: requires timing/coordination, creates a real account and mailbox, and
  the invite expires quickly.

### Option B — Public `demo@` read-only endpoint (recommended if approved)

Add a public SSH username `demo@` that accepts any key, like `help@` and
`status@`, and opens a read-only Bubble Tea demo over synthetic fixture data.
No account is created and the SQLite store is not touched by the session.

- Pros: reviewers can try it immediately with any key; no real data or
  account; no invite consumed; no external services.
- Cons: adds a public interactive endpoint and needs strict guardrails and
  tests; requires Oliver to confirm that a synthetic read-only demo is
  compatible with the invite-code product rule.

### Option C — Owner-minted guest accounts

Mint a special read-only guest invite that creates a time-limited account with
a seeded mailbox and no send/chat-write permissions.

- Pros: uses the existing invite model.
- Cons: still needs coordination and a live invite; adds schema/auth/permission
  complexity and risks weakening the "invite creates a real account" model.
  Not recommended for a reviewer demo.

## Proposed `demo@` security model (Option B, if approved)

### Routing and authentication

- Add `DemoUser = "demo"` in `internal/ssh` alongside the other public
  endpoints.
- `WithPublicKeyAuth` accepts any key for `demo@`; the handshake still proves
  the client owns the key. Password and keyboard-interactive auth stay refused.
- `demo@` does not look up or create a user, does not call `KeyBelongsTo`, and
  does not write a login event or presence entry.
- Interactive sessions route to a dedicated demo model in `sessionHandler`.
  Command-mode input (`ssh demo@... "anything"`) is rejected with a short
  read-only message pointing to `help@`, `status@`, and `who@`; it never reaches
  account commands.

### Data isolation

- The demo model uses static, in-memory fixture data only (the same synthetic
  inbox/chat fixtures used by `cmd/uilab`, moved into a reusable package or
  exposed read-only by `internal/tui`).
- No SQLite reads or writes from the demo session. No Resend client, no
  outbound worker, no webhook, no filesystem writes.
- No real addresses, usernames, fingerprints, recovery codes, or activity are
  shown. Fixture identities are clearly synthetic (for example `maya@demo`).

### Read-only behavior

- A persistent header/banner states `demo — read-only`.
- Compose, reply, send, retry, scheduled sends, drafts, templates, rules,
  settings, key management, recovery, account deletion, and chat input/send are
  disabled. Attempting a mutating action shows a local explanation instead of
  changing state.
- Navigation, thread reading, quote collapsing, search, unread toggling,
  chat channel browsing, `/list`, `/who`, `/whois`, `/info`, `/search`, and
  `/export` may work against the fixture data, but any local UI state is
  discarded when the session closes.
- `:irc` can open the fixture channels in read-only mode; no message can be
  sent, edited, deleted, or moderated.

### Resource and abuse limits

- Existing per-IP connection limit (30/minute) and failed-auth temporary block
  apply unchanged.
- Add a small demo concurrency cap (for example 8 simultaneous demo sessions)
  and an idle/session-duration cap (for example 10 minutes idle, 15 minutes
  total) so the 2 GB container cannot be exhausted by long-lived demo
  sessions.
- If a cap is reached, the endpoint prints a friendly "demo busy, try again"
  message and exits non-zero. No queueing.
- Demo sessions produce structured open/close logs without key fingerprints or
  user data. They are not written to the account activity table.

### Tests required before shipping

- `demo@` accepts any key, rejects password/keyboard-interactive auth, and
  never creates a user, key row, invite consumption, presence entry, or
  activity event.
- A store spy/failing-store test proves the demo session performs no reads or
  writes and no Resend calls.
- Mutating keys/commands are rejected or ignored in the demo model; local
  navigation/search/read-only chat still work.
- Concurrency and duration caps are enforced; connection rate limiter still
  applies; `ssh demo@... "send ..."` is rejected without side effects.
- Layout tests cover 60×20 through 140×40 with the read-only banner, and the
  sanitizer tests cover fixture content.
- Public `help@` and README explain that `demo@` is read-only and synthetic;
  `docs/plan.md`/`AGENTS.md` record the approved product rule.

### Rollout

- Only after Oliver approves Option B and confirms the synthetic read-only
  demo is acceptable under the invite-code rule.
- Add `demo@` to README, `help@`, Clanker submission packet, and `docs/plan.md`.
- Estimated work: 3–4 hours (demo model and read-only guards ~1.5 h, routing and
  limits ~1 h, tests/docs/QA ~1–1.5 h).

## Decision needed

1. Choose Option A (invite-only reviewer workflow), Option B (`demo@`
   read-only synthetic endpoint), or Option C (guest accounts).
2. If Option B: confirm that a synthetic, read-only demo that creates no
   account and touches no real data is compatible with the non-negotiable
   invite-code rule, and approve the concurrency/duration caps above.
3. Until that approval, keep the backlog item unchecked and do not add a
   `demo@` route or any guest account code.
