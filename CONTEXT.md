# Personal Site Backend

A backend for a personal website. This glossary covers mail, where the site receives and (later) sends email through Resend, accounts, and file storage.

## Language

**Inbound Email**:
An email addressed to the site's domain and received by Resend, which notifies the backend with an `email.received` event.
_Avoid_: Received email, incoming mail

**Outbound Email**:
An email the site sends to someone else through Resend.
_Avoid_: Sent email, outgoing mail

**Forwarding**:
Re-sending every Inbound Email to one fixed recipient, with the original sender kept as the reply address.
_Avoid_: Relay, redirect

## Accounts

**Verified**:
A User whose ownership of their email address has been proven. Users who log in through a third-party provider are Verified from the start when that provider vouches for the address, and start unverified when it does not. Password Users start unverified and become Verified by following a Verification Link.
_Avoid_: Confirmed, activated

**Verification Email**:
An Outbound Email that carries a Verification Link, sent to an unverified User's own address, either when they register or when they ask for it again.
_Avoid_: Confirmation email, activation email

**Verification Link**:
A short-lived link in a Verification Email that, when opened, makes its User Verified. It proves nothing else and cannot be used to log in.
_Avoid_: Confirm link, magic link

## Storage

**Storage Space**:
The set of files and folders one User can reach. Everyone who is not logged in shares a single Storage Space.
_Avoid_: Home directory, bucket

**Share Code**:
A credential that lets anyone read one file or folder in a Storage Space, and nothing outside it.
_Avoid_: Share link, invite code
