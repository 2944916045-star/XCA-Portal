---
document: privacy
locale: en
title: Privacy Policy
description: How XCA Portal processes personal information in public browsing, accounts, authentication, the account center, membership and permissions, unified identity authorization, and external resource requests.
updated: "2026-12-16"
status: effective
---

::ui-card{as="section" surface="solid" data-testid="legal-summary"}

## TL;DR · At a Glance

- **What we collect:** Public browsing generates necessary network and security logs; invited accounts also involve email addresses, profiles, authentication and membership records.
- **How we use it:** For service delivery, authentication, organization management and security audits. We do not use it for advertising, profiling or personalized recommendations, or sell personal information.
- **Authentication security:** The Portal does not process account passwords. Where Passkey is enabled, the Portal does not receive fingerprints, facial images or other biometric data.
- **Applications and third parties:** Where unified identity is enabled, registered applications receive information within the scope you authorize; mail, hosting and external resources may also involve personal information.
- **Retention and rights:** Retention varies by record. You can revoke application access and request access to, correction of or deletion of personal information by email.

This summary helps you understand the Policy. It does not replace the full text below or limit your rights under applicable law.
::

## 1. Scope and controller

### 1.1 Scope

This Policy applies to the public pages, browser terminal, account and authentication features, account center, membership and departments, administration workspace, unified identity (OIDC) authorization, and related operational functions of XCA Portal (the "Portal").

### 1.2 Controller

The Portal is operated by XCA (XAUFE Computer Association). XCA is the controller of personal information under this Policy.

### 1.3 External sites and applications

The Portal links to external sites such as GitHub and Neoverse-UI, and allows accounts to authorize registered applications that XCA has reviewed. Those sites and applications process information under their own privacy policies, and this Policy does not apply to them.

### 1.4 Service boundaries

The Portal does not currently provide advertising, user profiling, personalized recommendations, public registration, or paid features. As a unified identity provider, the Portal provides identity information required for sign-in to an application only after the account explicitly authorizes it; application admission, business functions, and data retention are determined by the application operator. Accounts, membership, department affiliation, and system permissions are determined separately.

## 2. Information processed

### 2.1 Public browsing and security operations

Public pages do not require an account. Hosting, proxy, and security operations process information required to serve a request, including IP address, request time, request path, HTTP status, and error category. Operational logs do not record request bodies, verification codes, invitation codes, session credentials, or email bodies.

To limit authentication request rates, the server derives a source address from the trusted proxy chain and stores only an HMAC digest generated with a separate key, the time window, and a count. The raw source address is not written to rate-limit records.

Hosting and proxy layers process access logs according to deployment configuration. XCA does not use access logs for advertising or user profiling.

### 2.2 Accounts, authentication, and profiles

Accounts are activated only through invitations. The Portal does not provide public registration, password sign-in, or password recovery. To keep accounts secure, the Portal does not collect, store, or process account passwords and uses passwordless authentication. Sign-in currently uses a one-time code sent to the bound email address; when Passkey is enabled for a deployment, an account may use a passkey to sign in and manage its own passkeys. The Portal does not accept third-party OIDC account sign-in; it acts as a unified identity provider for registered applications.

Passkey verification is performed by the authenticator on the user's device. The Portal does not receive fingerprints, facial images, or other biometric data, and stores only the public-key credential, signature counter, and state required for verification.

| Data | Source | Purpose |
| --- | --- | --- |
| Email address | Invitation or sign-in request | Identify the account and deliver verification codes |
| Username and display name | Both are optional on invitations. If omitted, the Portal generates a random username and uses the username as the display name. The display name matches the username after member setup or a username change. | Identify the account in the terminal, activities, and authorized apps |
| Real name and academic details | Newly invited members enter their own real name and academic details at first sign-in. All users must select a college, major, entry year and class to save profile changes. | Create a personal profile. These fields are not used as the terminal label or shared with connected apps. |
| Bio and avatar | Users may write a bio and choose a preset avatar. | Display the profile in the account center |
| Account status and timestamps | Server records | Determine account availability, audit, and security |
| Invitation records | Administrator creates an invitation | Bind the target email, activate the account, revoke and expire the invitation; the database stores only the invitation token digest |
| Verification-code flow | Sign-in, activation, or reauthentication request | Verify the email and limit resends and wrong attempts; stores the HMAC digest of the code and the key version |
| Session records | Successful sign-in | Maintain the signed-in state and authentication method; the database stores a SHA-256 digest of the session credential, not the original |
| Authentication operation records | Verification or sign-out request | Prevent a late write from taking effect after cancellation; stores a random UUID, operation type, state, and time |
| Passkey credentials | Registered by the user in account security | Store the public-key credential, signature counter, backup state, user-verification state, label, and registration, use, and revocation times for passwordless sign-in and management; private keys and biometric data remain on the user's device |

The Portal does not store plaintext verification codes, invitation credentials, or session credentials. Email addresses, invitation codes and verification codes entered through authentication flows do not enter terminal history, terminal output or Portal application logs; information entered manually in ordinary commands may enter history.

### 2.3 Membership, department, and permission records

Membership, department affiliation, and system permissions are maintained by XCA administrators in the administration workspace or controlled operational tools; accounts cannot apply for or change them. The Portal processes the following records:

- membership: membership status, join time, and status-change history;
- department affiliation: department, assignment time, and end time;
- role assignments: role, scope, grant and revocation operator, reason, and time;
- operation audit: target, before and after states, reason, operator, source, and time for membership, department, role, invitation, and account-disable operations.

Invitation and member lists show masked email addresses to administrators; the full email address is used only to match invitations and accounts. Operation audit records are append-only, and business interfaces do not provide modification or deletion.

### 2.4 Browser storage

The Portal does not use third-party advertising or analytics cookies. The storage below supports page functions, authentication security, and unified identity authorization.

| Name | Type and lifetime | Purpose |
| --- | --- | --- |
| `__Host-xca_session` | Cookie, 24 hours by default | Maintain the sign-in session; production requires `Secure`, `HttpOnly`, `SameSite=Lax`, and no `Domain` |
| `__Host-xca_oidc` | Cookie, 5 minutes | Store the interaction handle for application authorization or sign-out, invalidated after confirmation; production requires `Secure`, `HttpOnly`, `SameSite=Lax`, and no `Domain` |
| `xca-theme` | Cookie, 1 year | Store the light, dark, or system theme choice |
| `xca-locale` | Cookie, 1 year | Store the interface language |
| `xca-intro-session` | Session storage, current tab | Record whether the full intro has been shown for this document load |
| `xca-auth-operation-v1` | Local storage, deleted when the operation completes or is cancelled | Temporarily store the random operation identifier used by the authentication cancellation barrier |
| `xca-passkey-operation-v1` | Local storage, deleted when the operation completes or is cancelled | Temporarily store the random identifier used by Passkey management operations |
| `xca-auth-invalidate-v1` | Local storage, each notification overwrites the previous one | Deliver credential-free identity, profile, or permission invalidation notices when same-origin tab messaging is unavailable |
| `xca.terminal.session.v1` | Session storage, current tab | Store terminal display records, command history, current directory, and background; deleted when the tab closes |

A legacy `xca-theme` local storage record is migrated to a cookie on first access and then deleted.

### 2.5 Email delivery

Email OTPs are delivered by the configured SMTP mail provider. The provider receives the recipient email address, the verification email, and delivery metadata. Email bodies do not enter the Portal's operational logs. When delivery fails, the Portal records the failure event without recording the verification code or email body.

### 2.6 Terminal, clipboard, and tabs

Terminal display records, command history, current directory, and background are stored in the current tab's session storage; they are restored after a refresh and deleted when the tab closes. Unsubmitted drafts and input remain in page memory. When you actively paste, the Portal reads clipboard content into terminal input and does not save it separately; whether that input is submitted or enters history depends on the command and input type. Same-origin tabs only broadcast notices that identity, profile, passkey inventory, or permissions may have changed; they do not transmit session credentials or profile content.

### 2.7 Unified identity and application authorization

Where unified identity is enabled for a deployment, the Portal acts as a unified identity provider (OIDC). An application must be reviewed and registered by XCA as a confidential client, use the authorization code flow with PKCE S256, and exchange the authorization code on the application server. The account sees the application name, description, current account, and requested scopes on the consent page before making a choice.

The available scopes are only `openid`, `profile`, and `email`:

- `openid` provides a stable account identifier (`sub`) and necessary protocol and authentication information in the identity token (such as issuer, audience, timestamps, session identifier and applicable authentication method), allowing the application to recognize the account and verify sign-in;
- `profile` returns the login name and display name;
- `email` returns the email address without asserting that the email is verified.

The Portal does not return roles, membership, departments, invitations, profile bio, avatar, authentication credentials, or Portal session credentials to applications, and does not issue refresh tokens. An application may use an access token only with the Portal's UserInfo endpoint.

The Portal stores application grants, provider sessions, authorization-code and access-token digests, logout delivery jobs, and unified identity audit records. An account can view authorized applications, data scopes, authorization time, and related session counts in the account center and revoke authorization. After revocation, the application's grant and provider sessions at the Portal become invalid; other applications and the Portal sign-in remain unaffected.

Registered applications process the personal information they receive independently under their own privacy policies. Signing out of the Portal does not guarantee that an application has cleared its local session; if the application does not receive a back-channel logout notification or does not complete local sign-out, its local session may remain valid.

## 3. Purposes and bases

### 3.1 Purposes

The Portal processes personal information for the following purposes:

- provide public pages, theme, and language preferences;
- verify invited accounts and maintain sessions;
- deliver verification codes and limit resends and wrong attempts;
- manage membership, department affiliation, and system permissions and record operation audits;
- provide unified identity to registered applications after account authorization;
- send logout notifications and maintain security audits;
- prevent abuse, unauthorized access, and other security risks;
- diagnose failures, verify deployments, and improve stability;
- comply with legal obligations.

### 3.2 Bases

Processing must have a lawful basis under applicable law, including consent, necessity to enter into or perform a contract to which the individual is a party, or compliance with statutory duties or legal obligations. Security operations and organization management are limited to what is necessary and must have an applicable lawful basis. Disclosure of unified identity data is based on the account's consent on the consent page; membership and permission management is limited to what is necessary for organization management and security audit. Where processing requires consent, the Portal explains the processing and obtains consent on the relevant interface. You may withdraw consent.

### 3.3 Automated decisions

The Portal does not make automated decisions that produce legal or similarly significant effects and does not use personal information for advertising targeting.

## 4. Third parties and external resources

### 4.1 Recipients

| Recipient or host | Trigger | Information involved | Purpose |
| --- | --- | --- | --- |
| Mail provider | Requesting or verifying an email OTP | Recipient email address, verification email, delivery metadata | Deliver the verification code |
| PostgreSQL hosting environment | Accounts, authentication, membership, and unified identity | Accounts, profiles, invitations, verification-code digests, session digests, rate-limit digests, membership and departments, role assignments, operation audits, application grants, and protocol records | Storage and security |
| Authorized applications | The account allows the application to read data on the consent page | Stable account identifier; login name and display name under the `profile` scope; email address under the `email` scope; session identifiers in logout notifications | Application sign-in, identity recognition, and logout notification |
| `cdn.jsdelivr.net` | Loading shared UI fonts | IP address, browser identifier, request URL, referrer | Font display |
| `fonts.googleapis.com` and `fonts.gstatic.com` | Loading footer quotation fonts | IP address, browser identifier, request URL, referrer | Font display |
| `assets.shenshijun.space` | Opening the About page | IP address, browser identifier, referrer | Banner images |
| Frontend hosting and backend proxy services | Requesting Portal pages or APIs | IP address, request metadata and request information necessary to provide the service | Hosting, forwarding and security operations |
| GitHub | Clicking project, organization, or license links | Processed by GitHub under its privacy policy | External destinations |

### 4.2 Sharing limits

The Portal does not use advertising, analytics, or social plugin scripts, does not sell personal information, and does not share personal information for cross-site advertising.

### 4.3 Unified identity and application authorization

The Portal provides unified identity only to registered applications that XCA has reviewed. An application shows the requested scopes on the consent page, and an authorization code is issued only after the account confirms; an application cannot expand the scopes on its own or choose on behalf of the account. An account can revoke authorization at any time in the account center. Registered applications operate independently, and their admission, business permissions, and data retention are not controlled by the Portal.

### 4.4 Cross-border transfer and blocking requests

Servers for jsDelivr, Google Fonts, and GitHub may be located outside the People's Republic of China. When those resources load, your browser sends network identifier information to those hosts, which may constitute a cross-border transfer. Current pages may automatically request external fonts or images on the first visit. XCA must verify the recipients, processing locations and cross-border transfer conditions under applicable law; processing that requires an assessment, notice or separate consent must meet those requirements before it takes place. You can block third-party font or image requests through browser settings or extensions; this affects display but not the main functions of public pages and account authentication.

## 5. Retention

### 5.1 Authentication, account, and administration records

| Data | Period |
| --- | --- |
| Sessions | 24 hours by default, expiring absolutely from creation; invalid after sign-out or account suspension |
| Verification-code flow | 10 minutes; at most 5 wrong attempts per flow; resend to the same email at least 60 seconds apart |
| Invitations | 7 days by default; configurable from 1 microsecond to 8760 hours |
| Email verification and source rate limits | 15-minute fixed windows; expired records are removed by operations |
| Account and invitation records | While the account exists; deleted or anonymized after a deletion request is processed |
| Profile | While the account exists; deleted or anonymized after a deletion request is processed |
| Membership and department affiliation | While the account exists; change history is retained as required for membership management |
| Role assignments and operation audits | Retained for the period required for security audit, dispute handling, or legal obligations; not automatically deleted with the account |
| Passkey credentials | Valid until revocation or account deletion; revocation records are retained as required for security audit |

### 5.2 Logs and backups

| Data | Period |
| --- | --- |
| Access and network security logs | 6 months; no request bodies, verification codes, invitation codes, session credentials, or email bodies |
| Other operational logs | 30 days; no request bodies, verification codes, invitation codes, session credentials, or email bodies |
| Backups | 30-day rolling retention |

### 5.3 Unified identity records

| Data | Period |
| --- | --- |
| Authorization requests and logout confirmations | 5 minutes; removed after expiry |
| Authorization codes | 60 seconds, single use |
| ID Tokens and Access Tokens | 5 minutes; the database stores access-token digests, while ID Tokens are signed tokens |
| Application grants and revocation records | While the account exists; revocation records are retained as required for security audit |
| Provider sessions | Linked to the Portal session; retained for 24 hours after revocation for logout notification and cleanup |
| Logout delivery jobs | 24 hours after delivery; 30 days after failure |
| Unified identity audit | Retained for the period required for security audit, dispute handling, or legal obligations |

### 5.4 Expiry and deletion

Records past their periods are no longer used for authentication, authorization, or rate-limit decisions, and database cleanup follows operational schedules. Backups are retained on a 30-day rolling rotation; data restored from backups remains subject to this Policy.

After account deletion, records required for security audit, dispute handling, or legal obligations may be retained for the necessary period. Account deletion also revokes application grants and provider sessions.

## 6. Security

### 6.1 Transport and sessions

The Portal uses TLS for transport. Production session cookies use `Secure`, `HttpOnly`, and `SameSite=Lax` without `Domain`. The database stores session credential digests. The unified identity interaction cookie uses the same attributes and stores only information associated with a digest of the random handle.

### 6.2 Credentials and logs

Verification codes use HMAC with a key version. Rate-limit subjects use HMAC digests generated with a separate key. Passkey stores only the public-key credential and signature counter; unified identity client credentials store only SHA-256 digests, and signing private keys are encrypted with a separate key. Logs exclude request bodies and authentication credentials, and protocol endpoints do not log complete URLs, authorization codes, tokens, or cookies. Database and mail credentials are injected by the deployment environment and are not committed to the repository. Authentication writes use an operation barrier and same-origin checks.

### 6.3 Vulnerability reporting

No system can guarantee absolute security. Report security issues through the private channels in the [organization security policy](https://github.com/XAUFE-CA/.github/blob/main/SECURITY.md); do not disclose vulnerability details or personal information in a public issue.

## 7. Rights

### 7.1 Scope of rights

Under applicable law, you have the right to access, copy, correct, supplement, delete, withdraw consent to, restrict, or object to the processing of your personal information, and to complain.

### 7.2 How to make a request

Self-service account deletion is not currently available. Requests to access, copy, correct or delete personal information, withdraw consent or exercise other rights may be sent by email under Section 10. The account center also provides access to view and revoke authorized applications. XCA processes requests promptly as required by law after verifying identity and communicates the outcome. To protect accounts and other people's information, XCA may request additional verification. XCA may refuse a request where law requires retention or where the request would harm the lawful rights of others, and will explain the reason.

### 7.3 Deletion and backups

After account deletion, account, profile, authentication records, application grants, and provider sessions are deleted or anonymized. Backup copies are deleted within the 30-day rotation period. Records required for security audit, dispute handling, or legal obligations may be retained for the necessary period.

### 7.4 Withdrawal of consent

Withdrawing consent does not affect processing before the withdrawal. Withdrawing application authorization invalidates the relevant grant, provider sessions and access tokens; it does not necessarily delete previously received information or terminate the application's local sessions. other features that rely on consent may no longer be available.

### 7.5 Complaints

If you believe the processing of your personal information infringes your rights, you may complain to cyberspace administration, market regulation, and other authorities.

## 8. Minors

### 8.1 Children under 14

The Portal serves a university computing community and is not directed to children under 14. A child under 14 must obtain consent from a parent or other guardian before using the Portal or providing personal information. If XCA learns that it has collected personal information from a child under 14 without guardian consent, XCA will delete the data.

### 8.2 Users aged 14 to 18

Users aged 14 or older but under 18 should use the Portal with guardian guidance.

## 9. Changes

### 9.1 Revision dates

This Policy uses the last revision date as its version and displays that date on the page.

### 9.2 Material changes

Material changes include changes to processing purposes, information types, authentication methods, application authorization scopes, sharing recipients, or retention periods. Before a material change takes effect, the Portal provides a prominent notice; where law requires renewed consent, the Portal obtains it separately.

The updated Policy applies from the effective date shown. Continued use of the Portal does not replace consent required by law.

## 10. Contact

### 10.1 Contact email

For personal information requests, account deletion, minor protection, and questions about this Policy, email [me@shenshijun.space](mailto:me@shenshijun.space).

### 10.2 Private communication

Provide necessary information through a private channel. Do not disclose email addresses, verification codes, invitation codes, session information, or identity documents in public issues, discussions, or comments.
