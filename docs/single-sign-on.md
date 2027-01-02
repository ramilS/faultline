# Single sign-on (OpenID Connect)

Members can sign in through any OpenID Connect provider, such as Google Workspace,
Zitadel, Okta, Keycloak, Microsoft Entra or Authentik. An account is created on their
first sign-in. Several providers can be on at once: the sign-in page shows a button for
each. A provider comes from one of two places:

- **The environment**: one provider, read at startup.
- **The dashboard or the API**: any number, added by the owner under
  **Administration → Single sign-on** (`/api/v1/settings/sso-providers`), effective
  immediately.

Every provider uses the same redirect URI, `/api/v1/auth/sso/callback` on your
Polundra host: `POLUNDRA_OIDC_REDIRECT_URL` when set, otherwise derived from
`POLUNDRA_PUBLIC_URL` when that is `https` (or `localhost`). Register it with
each provider. Without either, providers cannot be added through the API.

## What every provider is configured with

- **Issuer**: Polundra reads the endpoints and signing keys from the issuer's
  `/.well-known/openid-configuration`, and refuses a document that names another
  issuer. `https` only (`http` is accepted for `localhost`).
- **Client id and secret**: a confidential client using the authorization-code
  flow with PKCE.
- **Scopes**: `openid email profile` plus any you add (for example `groups`).
- **Claims**: which claims hold the email, `email_verified`, the name, the
  domain and the groups. The defaults are the standard `email`,
  `email_verified`, `name` and `groups`; the domain defaults to the part of the
  verified email after `@`. Claims are read from the ID token, and from the
  userinfo endpoint too when that option is on (userinfo must describe the same
  subject). Map only claims the provider itself verifies: a claim the user can
  edit lets them choose their own email or groups.
- **Allowed domains and allowed groups**: at least one entry in either list is
  required: Polundra never admits everyone a provider knows. Both are matched
  **exactly**: `company.com` admits that domain only, not `evil-company.com` or
  `eu.company.com`, and the group `eng` is not `engineering`. With both lists
  set an account needs both. The email must be present and `email_verified`
  must be `true` (a boolean or the string `"true"`), whatever the lists say.
- **Link by email**: whether a first sign-in may attach to an existing member
  account with the same email (see [below](#linking-existing-accounts)).

The issuer and the slug (the short name in the provider's URL, which also keys its
linked accounts) cannot change after a provider is added; delete it and add it again.
**Deleting a provider unlinks every account linked through it**: the accounts stay, and
their members sign in another way. The client secret is stored in the database in plain
text, like notification credentials, and is never returned by the API: leave it empty
when editing to keep it. Before saving, Polundra runs discovery against the issuer, so a
typo is refused instead of breaking the sign-in page.

## Environment variables

| Variable | Meaning |
|---|---|
| `POLUNDRA_OIDC_CLIENT_ID` | OAuth client id. **This one is the switch** for the environment's provider: it is off while this is unset. |
| `POLUNDRA_OIDC_PROVIDER` | `google` (default), `zitadel` or `generic`. |
| `POLUNDRA_OIDC_ISSUER` | `https://accounts.google.com` for Google; your instance URL for Zitadel, e.g. `https://auth.example.com`; the issuer URL for any other provider. |
| `POLUNDRA_OIDC_CLIENT_SECRET` | OAuth client secret. |
| `POLUNDRA_OIDC_REDIRECT_URL` | The redirect URI registered with the provider, Polundra's `/api/v1/auth/sso/callback`. Required with `POLUNDRA_OIDC_CLIENT_ID`; on its own it sets the redirect URI for providers added through the API. |
| `POLUNDRA_OIDC_ALLOWED_HD` | Google only. Comma-separated Workspace domains permitted to sign in. |
| `POLUNDRA_OIDC_ALLOWED_ORGS` | Zitadel only. Comma-separated organization ids permitted to sign in. |
| `POLUNDRA_OIDC_ALLOWED_DOMAINS` | `generic` only. Comma-separated domains permitted to sign in. |
| `POLUNDRA_OIDC_ALLOWED_GROUPS` | `generic` only. Comma-separated groups permitted to sign in. |
| `POLUNDRA_OIDC_SLUG` | `generic` only, `oidc` by default. The provider's slug. |
| `POLUNDRA_OIDC_SCOPES` | `generic` only. Extra scopes, separated by spaces or commas. |
| `POLUNDRA_OIDC_USERINFO` | `generic` only, `false` by default. `true` also reads claims from the userinfo endpoint. |
| `POLUNDRA_OIDC_EMAIL_CLAIM`, `POLUNDRA_OIDC_EMAIL_VERIFIED_CLAIM`, `POLUNDRA_OIDC_NAME_CLAIM`, `POLUNDRA_OIDC_DOMAIN_CLAIM`, `POLUNDRA_OIDC_GROUPS_CLAIM` | `generic` only. Claim names, when they differ from the defaults above. |
| `POLUNDRA_OIDC_NAME` | Optional. The button label: `Google`, `Zitadel` or `SSO` by default. |
| `POLUNDRA_OIDC_LINK_BY_EMAIL` | Optional, `true` by default. `false` refuses a first sign-in whose email belongs to an existing account. |
| `POLUNDRA_SSO_ONLY_MEMBERS` | Optional, `false` by default. `true` turns off password sign-in for members; see [below](#password-sign-in-only-for-the-owner). Takes effect only if a provider exists at startup. |

Once `POLUNDRA_OIDC_CLIENT_ID` is set, the issuer, secret, redirect URL and the
allowlist of the chosen provider are required, and the variables of the other
providers must stay empty: the process refuses to start rather than falling back
to a permissive default. It also refuses to start when a provider added through
the API has the environment provider's slug.

`POLUNDRA_OIDC_ALLOWED_HD` is matched exactly, case-insensitively, against
the `hd` claim inside the verified ID token. It is not the email domain:
`company.com` admits `hd == "company.com"`, not everybody whose address ends in
`@company.com`. A personal Google account carries no `hd` claim, so it never passes. In the
dashboard, the *Google Workspace* preset sets the domain claim to `hd` for the
same effect.

For Zitadel, register a Web application with a client secret and the redirect
URI above. Polundra requests the `urn:zitadel:iam:user:resourceowner` scope
and reads the profile from the userinfo endpoint, so the application's "User
Info inside ID Token" option is not needed. `POLUNDRA_OIDC_ALLOWED_ORGS` is
matched exactly against `urn:zitadel:iam:user:resourceowner:id`, the id of
the organization that owns the user. Take the id from the Zitadel console, not the
organization's name or domain. A user of another organization on the same
instance cannot pass, and neither can one whose email Zitadel has not
verified. The dashboard's *Zitadel* preset sets the same scope, userinfo and
groups claim; put the organization ids in *Allowed groups*.

A provider that never sends `email_verified` (Microsoft Entra ID, for one) can
be used only with a claim mapping that points at a claim the provider verifies;
otherwise every sign-in is refused.

What a first sign-in produces:

- A **member** account with no group membership. Members reach projects only
  through groups, so a new member sees none until an owner adds them to one
  (**Administration → Groups**). No IdP attribute
  is mapped to a Polundra role: signing in alone grants access to nothing.
- No [two-factor](accounts.md#two-factor-authentication) step: the identity provider
  owns it.
- A session that lasts **12 hours**, against 7 days for a password session.
  Polundra does not support SCIM, so it never learns that an IdP account was
  disabled: such an account keeps working until its session expires.

## Linking existing accounts

A returning identity is found by its provider and subject. A first sign-in
whose verified email belongs to an existing account is linked to it only when
the provider has **link by email** on. It is off by default for providers added through
the API and on by default for the environment's provider. With several
providers, link by email means trusting each of them with every address it can
mark verified: whoever it vouches for gets that member's account. Off, such a
sign-in is refused with the same message as any other refusal, and the operator
log says why; invite the person or turn the option on.

**An owner account is never linked by SSO.** Linking matches on the `email` claim, which
providers such as Google document as neither unique to an account nor stable over time,
so whoever holds an owner's mailbox would control the whole deployment. Owners sign in
with a password, which also works when the identity provider is unreachable. Members are
linked as normal, which is how an existing team moves to SSO, or from Google to Zitadel:
identities are stored per provider, so after the switch each member is linked again by
email on their first Zitadel sign-in.

The sign-in callback is rate-limited **per source address**, not per account,
because no account is known yet at that point. Behind a reverse proxy Polundra sees the
proxy's address for everyone, so the limit covers the whole deployment: five sign-ins in
a burst, then one every twelve seconds. When a team signs in all at once, some are
refused and have to click the sign-in button again.

## Password sign-in only for the owner

With `POLUNDRA_SSO_ONLY_MEMBERS=true` members sign in only through the
identity provider:

- A member's password sign-in fails with the same *invalid credentials* as a
  wrong password or an unknown address, so it reveals nothing about which
  accounts exist. Passwords members set earlier stay stored but stop working.
- A member cannot set or change a password: the owner's *Set password*, *New
  user* and the member's own *Change password* are refused (and hidden in the
  dashboard), an [invite](accounts.md#inviting-users-by-link) offers only the identity
  provider, and two-factor authentication, which guards the password step, is
  not offered to members.
- **The owner keeps password sign-in** (with two-factor authentication if it is
  on), so the deployment stays reachable when the identity provider is down.
  The login page leads with the SSO button and keeps the password form behind
  *Owner? Sign in with a password*.
- Sessions members opened with a password before the switch keep working
  until they expire (up to 7 days): a session does not record how it was
  signed in. To end them at once, have members use *Sign out of all other sessions*
  or deactivate and reactivate the account.

`GET /api/v1/auth/providers` reports the switch as `sso.required_for_members`,
next to `sso.providers`, the slug and name of each provider.

> **Before enabling this in production, sign in once by hand against the real
> provider.** The automated tests use a test provider, which does not reproduce the quirks
> of a real one.
