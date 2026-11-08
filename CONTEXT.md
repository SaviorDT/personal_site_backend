# Personal Site Backend

A backend for a personal website. This glossary covers the mail domain, where the site receives and (later) sends email through Resend.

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
