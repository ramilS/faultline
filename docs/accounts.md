# Accounts and access

## Owner, members and groups

The **owner** reaches every project. A deployment has one, created from the command line
because nobody can sign in before it exists:

```sh
docker compose exec polundra polundra user create --email admin@example.com --name "Administrator"
```

A **member** reaches a project only through a group that grants it, and no group exists
at first, so a new member sees no projects. The owner manages all of this in the dashboard:

1. **Administration → Users**: add a member, or [invite them by link](#inviting-users-by-link).
2. **Administration → Groups**: create a group, then choose its members and its projects.

## Inviting users by link

Polundra sends no email. Instead an owner creates an invite under **Administration →
Users → Invite by link**: the invitee's email address, optionally a group to
join, and how long the link stays valid (1, 7, 14 or 30 days; 7 by default).
The dashboard shows the link `https://<your host>/invite/<token>` once; send it
through a channel you trust.

Opening the link shows the address it was issued for. The invitee chooses a
name and a password (12 characters minimum) and is signed in as a **member**,
added to the group if one was chosen. With [single sign-on](single-sign-on.md)
configured they can instead continue with the identity provider, which must
report the same, verified email address the invite names. A deployment has
one owner, so an invite always creates a member.

- **Single use.** A link works once; accepting it a second time, after it
  expires, or after an owner revokes it answers *this invite is invalid or has
  expired*. The Users screen lists every invite as pending, accepted, revoked
  or expired, and *Revoke* ends a pending one.
- **Only a hash is stored.** The database keeps the SHA-256 of the 256-bit
  token, as for sessions, so a database dump cannot be turned into working
  links.
- **Rate-limited.** Looking up and accepting an invite share the sign-in
  limiter per source address: five attempts in a burst, then one every twelve
  seconds.
- **Two-factor authentication** is not set up by the invite; the new member
  turns it on from the account page like anyone else.

## My account

*My account* in the menu under your name is one page: your name, which you change
yourself (`PATCH /api/v1/auth/me`), the groups through which you see projects
(`GET /api/v1/auth/groups`), how you sign in, your open sessions and your Telegram
messages. An owner can also rename anyone under **Administration → Users**.

## Two-factor authentication

Any password account can require a code from an authenticator app (1Password,
Google Authenticator, Aegis and others: TOTP, 6 digits, 30 seconds) after the
password. Turn it on under **My account → Sign-in & security**: confirm your password, scan
the QR code or type the key shown under it, and enter a code to prove the app
has it. Two-factor authentication is on only after that code is accepted, and
your other sessions are signed out at that moment.

You then get **10 recovery codes**, shown once. Each signs you in once in place
of an authenticator code; the account page shows how many are left, and *New
recovery codes* (with an authenticator code) replaces the whole set. Turning
two-factor authentication off needs your password and a code.

Sign-in then has two steps. The password step answers `{"mfa_required": true}`
and sets a short-lived, HTTP-only cookie that is not a session; the code goes to
`POST /api/v1/auth/login/mfa` within **5 minutes**. A code is accepted one step
either side of the server's clock, and only once: it cannot be replayed within
its step, so a code seen over a shoulder is already spent. After five wrong codes
the sign-in has to start again from the password, and code attempts are
rate-limited per account across all of them, at sign-in and on the account page
alike: five in a burst, then one every twelve seconds.

An owner can reset another user's two-factor authentication under **Administration →
Users** (*Reset 2FA*) when they have lost their device and their recovery codes;
the reset is written to the server log. An owner who is locked out themselves
resets it from the host:

```sh
docker compose exec polundra polundra user mfa-reset --email admin@example.com
```

What it does not cover:

- **SSO sign-ins skip it.** The identity provider owns the second factor for
  single sign-on accounts, so enforce it there. An account that has both a
  password and a linked identity is asked for a code on the password path only.
- **Personal MCP tokens and MCP OAuth are unaffected.** A token keeps working whether or
  not two-factor authentication is on; the browser consent for an MCP client
  happens in a signed-in dashboard session, which already passed it.
- **The TOTP secret is stored in the database in plain text**, like notification
  credentials: Polundra has no encryption key for stored secrets. Anyone who can
  read the database can generate codes, so protect it and its backups as you would
  the password hashes next to it. Recovery codes are stored only as SHA-256 hashes.
