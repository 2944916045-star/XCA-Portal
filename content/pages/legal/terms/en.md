---
document: terms
locale: en
title: Terms of Service
description: Terms for accessing and using XCA Portal, including accounts, authentication, the account center, membership and permissions, unified identity authorization, acceptable use, intellectual property, and liability.
updated: "2026-12-16"
status: effective
---

::ui-card{as="section" surface="solid" data-testid="legal-summary"}

## TL;DR · At a Glance

- **Service scope:** Public pages require no account. Accounts are invitation-only; accounts, membership and system permissions are separate.
- **Account security:** Safeguard invitation codes, verification codes, sessions and Passkey authenticators. Contact XCA if you notice unauthorized activity.
- **Acceptable use:** Use the Portal lawfully. Do not impersonate others, bypass security controls, abuse the service or infringe others' rights.
- **Application access:** Where unified identity is enabled, you can review the requested scopes, accept or decline authorization, and revoke existing access; registered applications operate independently.
- **Licenses and liability:** Source code and articles have separate licenses. Services may change for maintenance or security; statutory rights and liabilities are not excluded.
- **Leaving and appeals:** You can stop using the Portal and request account deletion or appeal by email.

This summary helps you understand the Terms. It does not replace the full text below or limit your rights under applicable law.
::

## 1. Acceptance

### 1.1 Scope of agreement

These Terms govern your access to and use of XCA Portal (the "Portal") and form an agreement between you and XCA.

### 1.2 Acceptance and stopping use

Read these Terms before using account features and related services. Where acceptance must be confirmed by law, XCA must provide appropriate notice and obtain that confirmation. If you disagree, you may stop using the relevant service; accessing public pages does not by itself constitute acceptance of terms that have not been reasonably brought to your attention.

### 1.3 Relationship with the Privacy Policy

The Privacy Policy applies to the processing of personal information. If these Terms and the Privacy Policy differ on the processing of personal information, the Privacy Policy prevails.

## 2. Service

### 2.1 Current service

The Portal provides public pages, a browser terminal, email OTP and Passkey (where enabled for a deployment) sign-in for invited accounts, session management, and the account center. The account center provides profile, membership, account security, and application authorization management; accounts with the relevant permissions may use the administration workspace. Where unified identity is enabled for a deployment, the Portal acts as a unified identity provider, offering OIDC authorization services to registered applications that XCA has reviewed.

### 2.2 Unified identity service

The Portal provides the information required for sign-in to a registered application only after the account explicitly authorizes it. The `openid` scope provides a stable account identifier; the `profile` scope provides the login name and display name; the `email` scope provides the email address. The Portal does not provide roles, membership, departments, invitations, profile bio, avatars, or authentication credentials to applications, and does not issue refresh tokens. Application admission, business permissions, and data retention are determined by the application operator; an application authorization does not grant XCA membership or system permissions.

### 2.3 Features not provided

The Portal does not currently provide public registration, password sign-in, password recovery, paid features, public submissions, comments, or uploads, and does not process account passwords. Authentication is passwordless: currently a one-time code sent to the bound email address, with Passkey supported where a deployment enables it. The Portal does not accept third-party OIDC account sign-in, and signing in to a registered application through unified identity does not constitute Portal membership or administrative permission. When other authentication methods are enabled, the Portal will explain them separately.

### 2.4 Accounts and membership

An account does not grant XCA membership and does not automatically open restricted services or member-only content. Membership, department affiliation, and system permissions are confirmed and granted separately by XCA administrators; the administration workspace is available only to the relevant permissions.

### 2.5 Service availability

The service is provided as is and with its current conditions. XCA does not promise that the service will be uninterrupted, error-free, or permanently available, and does not promise a specific response time. Personal information retention and processing remain subject to the Privacy Policy and applicable law.

## 3. Accounts and credentials

### 3.1 Invitations and accounts

An invitation is bound to the target email address and may be used only by the invitee. You must not transfer, sell, or share an invitation, account, or session.

### 3.2 Safekeeping credentials

Protect access to your bound email account, safeguard invitation codes, verification codes, session credentials and Passkey authenticators, and do not disclose authentication credentials to others. If you discover unauthorized use of your account or lose your Passkey, contact XCA immediately under Section 11.

### 3.3 Suspension and appeals

XCA may suspend an account, revoke sessions and application authorizations, or restrict access for security risks, unlawful use, violations of these Terms, or to comply with legal obligations, to the extent necessary and proportionate. Where permitted by law and security considerations, XCA must explain the reason; you may provide an explanation or appeal through the contact channel.

### 3.4 Profile corrections and deletion

After activating a membership invitation, enter your real name and academic details, then confirm or choose your username. Your username is displayed on the site and must not be taken by another account or reserved by an active invitation. You can change your username, real name, academic details, bio and avatar in the account center. Select your college, major, entry year and class to save profile changes. Changing only your sign-in email requires verification of both the current and new addresses, but does not require academic details.

Self-service account deletion is not currently available. You may request account deletion under Section 11.

### 3.5 Application authorization

The account center lists the applications authorized by the current account, their data scopes, authorization time, and related session counts. You may revoke authorization at any time. Revocation invalidates the relevant grant, provider sessions and access tokens; it does not necessarily delete previously received information or local accounts, or terminate local sessions. The application operator handles these under its own rules.

## 4. Acceptable use

### 4.1 General requirements

You must comply with applicable law and these Terms and must not engage in the following conduct.

### 4.2 Prohibited conduct

- access, scan, probe, penetrate, or bypass the security measures of the Portal, backend, database, a registered application, or another person's account without authorization;
- bypass or evade rate limits, authentication, origin checks, operation barriers, application authorization, or other technical measures;
- impersonate others, forge application authorization, or make choices on the consent page on behalf of another person;
- use the unified identity service to bypass the admission, permissions, or other security controls of a registered application;
- interfere with or disrupt the Portal, including denial-of-service attacks, malicious code, or unreasonable load from automated requests;
- scrape or collect other people's personal information in bulk, send spam, impersonate others, harass, or threaten others;
- publish unlawful, infringing, fraudulent, hateful, or harmful content;
- use the browser terminal to access the host, execute system commands, read host files, start subprocesses, or escape the virtual workspace;
- otherwise infringe the lawful rights of XCA, users, or third parties.

### 4.3 Security research

Security research must follow the [organization security policy](https://github.com/XAUFE-CA/.github/blob/main/SECURITY.md). Security testing without explicit authorization from XCA remains prohibited. Report vulnerabilities through private channels.

## 5. Information you submit

### 5.1 Authentication information

You submit email addresses, invitation codes, and verification codes through the authentication interface for identity verification. You must not submit another person's personal information or sensitive information unrelated to authentication.

### 5.2 Profile

Your username, real name, bio and avatar must comply with applicable law and must not impersonate others, infringe the rights of others, or publish unlawful information. The bio is limited to 280 characters, and avatars are limited to site presets.

### 5.3 Terminal input

Terminal input is used for the current session. The Portal does not provide the terminal as a storage, messaging, or file service, and you should not enter content that must be retained in the terminal.

### 5.4 GitHub feedback and contributions

When you submit issues, pull requests, or feedback through GitHub, the information is processed by GitHub and the rules of the relevant repository. Contributions are handled under the license published by that repository.

## 6. Intellectual property

### 6.1 Source code and article licenses

The Portal source code is licensed under the MIT License; see `LICENSE` in the repository root. Portal articles are licensed under CC BY-NC-SA 4.0; see the license link in the footer.

### 6.2 Marks and third-party assets

XCA names, marks, banners, fonts, and other third-party assets are not licensed by the source-code or article license. Their use is governed by their own notices and licenses.

### 6.3 Quoting and adaptation

When quoting or adapting Portal articles, attribute XAUFE-CA (XCA Computer Association), note the changes, and comply with the non-commercial and share-alike conditions of CC BY-NC-SA 4.0. Reuse permitted by the MIT License must retain the copyright and license notice.

### 6.4 Restrictions on name use

You must not use XCA names or marks in a way that suggests XCA endorses your product or service.

## 7. Changes and termination

### 7.1 Changes and suspension

XCA may change, suspend, or terminate all or part of the service for maintenance, security, legal, or operational reasons, and may add, suspend, or retire registered applications and revoke the authorization of an application that violates these Terms.

### 7.2 Notice

XCA provides advance notice of material changes where feasible. For urgent security incidents, unlawful content, or third-party service interruptions, XCA may take necessary measures without advance notice.

### 7.3 Stopping use

You may stop using the Portal at any time; account deletion is handled under Section 3 and the Privacy Policy. After the service ends, personal information is handled under the Privacy Policy.

## 8. Disclaimer and limitation of liability

### 8.1 Service as is

The Portal is provided as is. To the extent permitted by law, XCA is not liable for indirect, incidental, special, or punitive damages, including lost profits, data, goodwill, or business opportunities.

### 8.2 Third-party services

Independent third-party sites and registered applications are the responsibility of their operators. XCA remains responsible for its applicable management, security and personal information protection obligations regarding third parties providing services such as mail and hosting to the Portal; using third-party services does not remove statutory obligations.

### 8.3 User responsibility and recovery

If you violate these Terms or infringe the rights of others, you bear the corresponding responsibility. XCA may seek compensation for losses caused by your breach.

### 8.4 Non-excludable liability

This section does not exclude or limit liability for personal injury or property damage caused intentionally or by gross negligence where required by law, or any other liability or user rights that cannot lawfully be excluded or limited.

## 9. Governing law and disputes

### 9.1 Governing law

These Terms are governed by the laws of the People's Republic of China.

### 9.2 Friendly negotiation

The parties may seek to resolve disputes arising from these Terms or use of the Portal through friendly negotiation. If negotiation fails, either party may bring a claim before a competent people's court in accordance with law.

## 10. Changes to these Terms

### 10.1 Updates and date marking

XCA may update these Terms. The updated Terms display the last revision date on the page.

### 10.2 Effectiveness and acceptance

Before a material change takes effect, XCA must provide prominent notice and obtain any confirmation required by law. If you disagree, you may stop using the relevant service and exercise your legal rights; continued use does not replace legally required confirmation or consent to personal information processing.

## 11. Contact

### 11.1 Contact email

Notices under these Terms, account appeals, and deletion requests should be sent by email to [me@shenshijun.space](mailto:me@shenshijun.space).

### 11.2 Private communication

Use a private channel for requests involving accounts, personal information, or security. Do not disclose email addresses, verification codes, invitation codes, session information, or identity documents in public issues, discussions, or comments.
