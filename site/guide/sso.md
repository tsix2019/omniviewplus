# Single sign-on (OIDC)

Users can sign in through an OpenID Connect identity provider, such as Keycloak or Authentik. The hub uses the authorization code flow with PKCE, `state` and `nonce`, as a confidential client with a client secret.

In the panel:

- An administrator sets it up under **Settings → System**, in the **Single sign-on (OIDC)** card. The card shows the redirect URI to register at the provider (once `public_url` is set), keeps a stored client secret until you change the issuer or remove it, maps claim values to roles, and lists what to check before password sign-in is limited to administrators. The same settings are available through the [REST API](#settings).
- While single sign-on is on, the login page shows a **Sign in with single sign-on** button, or the `button_label`. It keeps the page the user wanted to open (`?redirect=`) and explains an `oidc_error` in the user's language. With password sign-in limited to administrators, the password form is folded under **Administrator sign-in**.
- Each user links and unlinks an identity on the **Account** page, in the **Single sign-on** card. Linking asks for the password and, with two-step verification on, a code (a recovery code works too). A [dormant link](#changing-the-issuer) can be removed there with **Remove old link**.

## Requirements

- `public_url` (`OVP_PUBLIC_URL`) must be set; without it single sign-on cannot be turned on, and a stored configuration stays inactive. Register `<public_url>/api/v1/auth/oidc/callback` as the redirect URI at your identity provider. The hub builds it from `public_url` only, never from the address a request arrived at, and the provider must match it exactly.
- Create a confidential client with the authorization code flow at the provider and note its client id and secret.
- The issuer must be entered exactly as the provider publishes it: compare with the `issuer` field of `<issuer>/.well-known/openid-configuration`. A trailing slash or a different case is a different issuer.
- The issuer must use `https`. Plain `http` is accepted only for `localhost`, `127.0.0.0/8` and `::1`, for a provider on the same machine. A provider on another machine needs TLS, for example through a reverse proxy. The issuer may not contain credentials, a query, a fragment or spaces.

The hub itself fetches the provider's discovery document, its signing keys (JWKS) and the tokens:

- The authorization, token and JWKS endpoints named in the discovery document must use `https`. Plain `http` is accepted for them only when both the endpoint and the issuer are on a loopback address.
- The hub does not follow redirects, refuses responses over 1 MiB, waits at most 10 seconds and refuses cloud-metadata addresses (`169.254.0.0/16`, `fd00:ec2::/64`).
- The discovery document is kept until the settings are saved again or the hub restarts. If the provider moves its endpoints, save the settings again. A failed discovery is retried after 30 seconds, so while the provider is down sign-ins fail at once.
- The hub uses the proxy from `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`. Through a proxy, the refusal of cloud-metadata addresses only covers addresses written as IP literals, because the proxy resolves host names. Restrict the proxy itself if that matters.

## Settings

`GET /api/v1/system/oidc` and `PUT /api/v1/system/oidc` (administrators). A `PUT` sends every field:

| Field | Default | Meaning |
|---|---|---|
| `enabled` | `false` | Offer single sign-on. Needs `public_url`, `issuer`, `client_id` and `client_secret` |
| `issuer` | empty | The provider's issuer URL, see [Requirements](#requirements) |
| `client_id` | empty | Client id at the provider |
| `client_secret` | empty | Client secret. See [The client secret](#client-secret) |
| `scopes` | `openid profile email` | Space-separated scopes; must include `openid` |
| `button_label` | empty | Text of the sign-in button, at most 64 characters. Empty uses the panel's default text |
| `auto_create` | `false` | Create a user for an identity that is not linked to one. See [Creating users automatically](#auto-create) |
| `default_role` | `viewer` | `viewer`, `operator` or `none`. See [Roles](#roles) |
| `role_claim` | empty | Claim to read roles or groups from, such as `groups` or the dotted path `realm_access.roles`. At most 128 characters |
| `role_map` | `{}` | Claim value to role, for example `{"ovp-admins": "admin"}`. At most 50 entries; keys at most 128 characters; roles `viewer`, `operator` or `admin` |
| `disable_password_login` | `false` | Limit password sign-in to administrators. See [Password sign-in for administrators only](#admin-only-password) |

The response also contains `redirect_url`, the redirect URI to register at the provider. It is read only. Invalid settings get `400` `bad_request` with a message naming the field, and turning single sign-on on without `public_url` gets `400` `public_url_required`. Every saved change is written to the audit log as `oidc.update`, without the secret. Button label, role claim and role map keys are cleaned of control and bidi characters before they are stored.

```sh
curl -fsS -X PUT -H "Authorization: Bearer $OVP_PAT" -H "Content-Type: application/json" \
  https://mon.example.com/api/v1/system/oidc -d '{
    "enabled": true,
    "issuer": "https://sso.example.com/realms/ovp",
    "client_id": "ovp",
    "client_secret": "the client secret",
    "scopes": "openid profile email",
    "button_label": "Company SSO",
    "auto_create": true,
    "default_role": "none",
    "role_claim": "realm_access.roles",
    "role_map": {"ovp-admins": "admin", "ovp-ops": "operator", "ovp-users": "viewer"},
    "disable_password_login": false
  }'
```

`GET /api/v1/auth/providers` needs no login and tells the sign-in page what to offer: `{"password": true, "password_admin_only": false, "oidc": {"enabled": true, "label": "Company SSO"}}`. It never shows the issuer, the client id or the secret.

### The client secret {#client-secret}

The client secret is encrypted with the [master key](/reference/hub-config#the-master-key) before it is stored. Responses show `********` when a secret is stored and an empty string when none is.

- Sending `********` back keeps the stored secret, but only while `issuer` stays exactly the same. When you change the issuer, enter the secret again; the mask then gets `400`. This keeps the secret from being sent to a new provider without anyone entering it.
- A value that contains `********` together with other characters is refused, and so is the mask when no secret is stored.
- An empty value removes the secret.

## Signing in

The browser opens `/api/v1/auth/oidc/start`, is sent to the provider, and comes back to `/api/v1/auth/oidc/callback`. The hub checks the response and the ID token, starts a session and sends the browser to the panel.

- `/start` takes an optional `?redirect=<path>`, the panel page to show afterwards. Only a path on the hub is accepted: it starts with a single `/`, has no backslash, no spaces or control characters, no `.` or `..` segments, no empty segment and no trailing slash, and is not under `/api`. Anything else leads to the dashboard. The browser always ends up at `public_url` plus that path.
- Between `/start` and the callback the hub keeps the flow state in an encrypted cookie, `ovp_oidc`, for 10 minutes. Each cookie works once. If it has expired or was used, start the sign-in again; two sign-ins started in two tabs of one browser replace each other's cookie.
- Users are found only by the provider's issuer and `sub`. The email address, `email_verified` and the user name are never used to find or link an account, because users can often change them at the provider.
- A disabled user is refused.
- Local two-step verification is not asked for. The provider is responsible for the second factor, so require MFA there. A user's TOTP applies only to password sign-in.
- Failed single sign-on attempts do not count towards the password lockout, and a user name locked by password guessing can still sign in through the provider.
- While single sign-on is off, `/start` and `/callback` send the browser back to the login page with `oidc_error=oidc_disabled`.
- Turning single sign-on off or unlinking an identity does not end existing sessions. There is no back-channel logout from the provider.

When a sign-in fails, the browser comes back to `/login?oidc_error=<code>` (to `/account?oidc_error=<code>` for a [link](#linking)), without a session:

| Code | Meaning |
|---|---|
| `flow_expired` | The flow cookie is missing, has expired or was already used. Start again |
| `state_mismatch` | The `state` from the provider does not match the flow |
| `provider_error` | The provider reported an error, the user cancelled, the code exchange failed, or the provider could not be reached |
| `invalid_token` | The ID token failed a check: signature, issuer, audience, expiry, `azp`, a time of issue more than 5 minutes in the future, or a missing or malformed `sub` |
| `nonce_mismatch` | The ID token's `nonce` does not match the flow |
| `not_authorized` | No user is linked to this identity and `auto_create` is off, or no role matched while `default_role` is `none`, or a link callback came without the linking user's session |
| `account_disabled` | The linked user is disabled |
| `subject_in_use` | Linking only: the identity is already linked to another user |
| `oidc_disabled` | Single sign-on is off. Always sent to `/login` |
| `rate_limited` | Too many requests from this client address; see [Rate limits](#rate-limits). Always sent to `/login` |

## Linking an existing account {#linking}

An existing user links an identity at the provider to their account. Without a link and without `auto_create`, nobody can sign in through the provider.

- `POST /api/v1/me/oidc/link` with `{"current_password": "...", "totp": "123456"}` returns `{"redirect_url": "..."}`, the provider's page to open in the same browser. `totp` is needed only when the user has two-step verification on; it also accepts one of the user's recovery codes, which is then used up. The request needs a signed-in browser session; API tokens get `403` `session_required`.
- Errors: `400` `invalid_password`, `400` `invalid_totp` (a missing, wrong or already used code), `429` `locked` (the same lockout as password sign-in, which these failures count towards), `429` `rate_limited`, `404` `oidc_disabled` and `502` `oidc_provider_unreachable`.
- The callback must arrive in the browser that holds the same user's session. Otherwise it ends in `not_authorized` and nothing is linked, so a borrowed or stolen browser cannot link someone else's identity to an account.
- On success the browser comes back to `/account?oidc_linked=1`. Linking again replaces the earlier identity.
- `GET /api/v1/me/oidc` returns `{"enabled", "linked", "can_unlink"}`. `DELETE /api/v1/me/oidc` removes the link. It is refused with `409` `no_password` for a user without a password, and with `409` `password_login_disabled` for a non-administrator while password sign-in is limited to administrators, so that nobody removes their only way in. A [dormant link](#changing-the-issuer) can always be removed.

## Creating users automatically {#auto-create}

With `auto_create` on, an identity that is not linked to a user gets a new user with the role from [Roles](#roles). The user name comes from the `preferred_username` claim, else from `email`, with every character other than letters, digits, `.`, `_` and `-` (such as `@`) replaced by `_` and cut to 60 characters; the names `agent`, `system` and `cli` are skipped; else `oidc-` and 12 hex digits; a number is appended when the name is taken. Each creation is written to the audit log as `user.oidc_create`.

A user created this way has no password: they cannot sign in with a password and cannot remove the link (`409` `no_password`) until an administrator sets a password with `PATCH /api/v1/users/{id}` or `ovp-hub user reset-password <name>`.

`auto_create` trusts every account at the provider. With a public provider, or one where anyone can register, everyone who can sign in there gets a user on the hub and can see every device. Combine it with `role_claim` and `default_role: none` so that only members of a mapped group get in.

## Roles {#roles}

`role_claim` names the claim that holds roles or groups, as a string or a list of strings. An exact key is tried first (claims such as `https://example.com/roles` contain dots), then a dotted path such as `realm_access.roles`. Each value is looked up in `role_map`, and the highest matching role wins.

- Matching is exact and case-sensitive. A value with spaces around it, or with control or bidi characters, never matches, so a look-alike group name cannot borrow the role of a real one. Enter the `role_map` keys exactly as the provider sends them.
- `default_role` is used when nothing matches. It is `viewer`, `operator` or `none`. It cannot be `admin`: the administrator role is only ever granted through an explicit `role_map` entry.
- `none` refuses the sign-in, and the creation of a user, when no value matches (`not_authorized`). It requires `role_claim`.

With `role_claim` set, the role is set again at every sign-in, to the mapped role or `default_role`, and each change is written to the audit log as `user.oidc_role`. Removing someone from the administrators' group at the provider demotes them at their next sign-in, and a role changed by hand on the hub is overwritten at the next sign-in. A local administrator who links an identity without an administrator group is demoted too. The last enabled administrator is never demoted. Without `role_claim`, a new user gets `default_role` and an existing user keeps their role.

## Changing the issuer {#changing-the-issuer}

A link is stored as the issuer and the `sub`, so the same `sub` at another provider is a different identity. After the issuer changes, including a change of a trailing slash or of case, every existing link is dormant: it signs in nobody, `GET /api/v1/me/oidc` shows `"linked": false`, and it can always be removed. Users have to link again, with their password and code.

- Users created automatically by the old provider have no password. An administrator gives them one, or, with `auto_create` on, the new provider creates new users.
- With [password sign-in limited to administrators](#admin-only-password), a non-administrator whose link went dormant has no way in: the password is refused and the old link signs in nobody. Turn the limit off during the change, let users sign in with their password and link again, then turn it back on.

## Password sign-in for administrators only {#admin-only-password}

With `disable_password_login` on, only administrators can still sign in with a password, so the hub stays reachable when the provider is down.

- It can only be turned on together with `enabled`, and it applies only while `public_url` is set.
- A non-administrator who enters the right password (and code) gets `403` `password_login_disabled`, and a `login.fail` audit entry with the reason `password_login_disabled`. A wrong password still gets the ordinary `401` `invalid_credentials`. The refusal does not count towards the lockout.
- The refusal comes after the code is checked, so it uses up the code. A recovery code entered there is spent: non-administrators should not try a recovery code on the password form.
- Existing sessions and API tokens of non-administrators keep working.
- The hub does not check that sign-in through the provider works before you turn this on. Sign in through the provider once first.
- If the provider is down or misconfigured, administrators still sign in with a password. An administrator who has no password, because the provider created them, gets one with `ovp-hub user reset-password <name>` on the hub machine.

## Rate limits and other limits {#rate-limits}

- `/start`, `/callback` and `POST /api/v1/me/oidc/link` together allow 60 requests a minute per client address (IPv6 per /64), even while single sign-on is off. A sign-in takes two. Beyond that, a throttled sign-in, like one while single sign-on is off, returns the user to the login page with a message (`/login?oidc_error=rate_limited` with `Retry-After`, or `oidc_error=oidc_disabled`), not an error page; these refusals are not written to the audit log. The link request answers `429` `rate_limited` with `Retry-After`.
- Behind a reverse proxy or CDN, set `OVP_TRUSTED_PROXIES` (see [Behind a reverse proxy](/reference/hub-config#behind-a-reverse-proxy)). Without it every visitor has the proxy's address and all of them share one budget, about 30 sign-ins a minute for the whole site.
- Used flow cookies are remembered until they expire, up to 50,000. If that many sign-ins are under way, further callbacks fail with `flow_expired` until older entries expire, at most 10 minutes. Password sign-in is not affected.
- A callback without a valid flow cookie is only logged, at most once a minute, and not written to the audit log, so anonymous requests cannot fill the audit log.

## Audit log

| Action | When |
|---|---|
| `oidc.update` | The settings were saved |
| `login.oidc` | A user signed in through the provider (together with the usual `login.success`) |
| `login.oidc_fail` | A sign-in or link callback failed, with the reason |
| `user.oidc_create` | A user was created automatically |
| `user.oidc_role` | Role sync changed a user's role |
| `user.oidc_link_start`, `user.oidc_link_fail` | A link was started, or refused for a wrong password or code |
| `user.oidc_link`, `user.oidc_unlink` | An identity was linked or removed |

## Tested providers

So far single sign-on has been tested only with the test provider built into the test suite. Keycloak, Authentik and other providers have not yet been verified.
