# Google (GCP) OAuth setup

The app signs users in with Google through standard OIDC (`https://accounts.google.com`).

## 1. Choose or create a project

In the [Google Cloud console](https://console.cloud.google.com/), pick the project that will host the deployment, or create one.

## 2. Configure the OAuth consent screen

*APIs & Services → OAuth consent screen* (called *Google Auth Platform → Branding / Audience* in newer consoles):

- **User type**
  - **Internal**: only accounts in your Google Workspace organisation can sign in. Recommended.
  - **External**: any Google account can reach the consent screen, but the app still only admits emails allowed by `authz` in `config.json`. While the app is in *Testing* status, add test users explicitly.
- App name, support email, and developer contact.
- **Scopes:** `openid`, `.../auth/userinfo.email`, `.../auth/userinfo.profile`. These are non-sensitive scopes, so no Google verification is required.

## 3. Create the OAuth client

*APIs & Services → Credentials → Create credentials → OAuth client ID*:

- **Application type:** Web application
- **Authorized redirect URIs:**
  - Local: `http://localhost:8080/auth/callback`
  - Production: `https://wa.your-domain.com/auth/callback`. This must equal `server.public_url` + `/auth/callback` exactly.
- No JavaScript origins are needed, because the code exchange happens on the server.

Copy the **Client ID** and **Client secret**.

## 4. Configure the app

```json
"oidc": {
  "issuer": "https://accounts.google.com",
  "client_id": "1234-abc.apps.googleusercontent.com",
  "client_secret_env": "WAM_OIDC_CLIENT_SECRET",
  "scopes": ["openid", "email", "profile"],
  "hosted_domain": "acme.com"
},
"authz": {
  "allowed_domains": [],
  "admin_emails": ["it-lead@acme.com"]
}
```

```bash
export WAM_OIDC_CLIENT_SECRET='GOCSPX-...'
```

`hosted_domain` makes the server require the Workspace `hd` claim for anyone not named individually.

### Allowing personal gmail.com accounts

1. In **Google Auth Platform → Audience**, the user type must be **External**. An **Internal** app rejects every account outside your Workspace before it reaches this server.
2. Set the publishing status to **In production**. While it's **Testing**, only accounts listed as test users can sign in. With only the `openid email profile` scopes, Google doesn't require app verification.
3. In `config.json`, leave `hosted_domain` empty. Otherwise Google's account picker only offers your Workspace accounts.
4. Add each person in **Settings → Sign-in access**. Being External doesn't open the app to everyone: the server still only lets in admins and the emails on that list (plus any `allowed_domains`, empty by default).

## 5. Test

1. Sign in with an allowed account. You land on the chat page, and the audit log shows `auth.login`.
2. Sign in with an account that isn't allowed. You return to the login page with "not authorised", and the audit log shows `auth.denied` with reason `not_in_allowlist` or `hosted_domain_mismatch`.

## Other providers

Point `issuer` at the provider's issuer URL and use its client ID and secret. Make sure the ID token includes `email` and `email_verified`, since authorization is based on the email claim. For Microsoft Entra ID, use `https://login.microsoftonline.com/<tenant-id>/v2.0` and the `email` optional claim.
