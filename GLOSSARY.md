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
Notifying one fixed recipient of every Inbound Email with a short notice that shows the original sender, the recipient addresses, the subject, how many attachments it had, and its Inbox Link. The notice never carries the original body or attachments, and it has no reply address.
_Avoid_: Relay, redirect

**Inbox Link**:
A link in a Forwarding notice that opens that Inbound Email in the Resend dashboard, where only a logged-in owner can read it.
_Avoid_: Share link, view link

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
