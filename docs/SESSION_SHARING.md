# Password-protected agy session sharing

Open an agy session, select **分享会话**, set an independent password (at least
8 characters), choose 1 hour / 1 day / 7 days / 30 days, and generate the link.
Creation and revocation require the owner's existing unlocked remote-control
session. The device must be online when creating a share. Share the link and
password with the intended guest. The password is unrelated to portal login.

Guests can read the shared history, watch live turns, send instructions, queue
follow-up work, stop tasks, answer questions, and approve or reject individual
execution requests. These operations use the existing native agy session and
its machine/project credentials. Sharing is not a filesystem or tool sandbox:
only share with people trusted to operate that project. The console's existing
exclusive device control lease also applies; another controller may have to
wait briefly. Offline devices recover automatically when they reconnect.

The share-management dialog lists active links and can revoke each one.
Revocation removes access at the next request/poll and clears the guest view;
it does not undo instructions already submitted to the native session. Passwords
cannot be recovered: revoke and create a new link to change a password. A scoped
visitor cookie survives reload until the link expires or is revoked.

## Boundaries and transport

- Public URLs are `/agy/s/<random-id>/#<256-bit-secret>`. The secret fragment is
  exchanged together with the password using a same-origin POST, then removed
  from the address bar. Never log the request body, cookies or complete link.
- The relay stores only a secret digest, bcrypt of a SHA-256 password digest,
  and hashes of visitor cookies. Password hashing has a fixed cost of 10.
- Only generic guest HTML/code is available before password verification.
  Guest data/operations require an HttpOnly, Secure, SameSite=Strict cookie
  scoped to that one share path. All public share responses use no-store and
  no-referrer. No portal navigation or owner application bundle is included.
- A dedicated signed gateway identity cannot call owner endpoints. Portal
  credentials, control cookies and caller-supplied signatures are stripped.
- Every RPC is checked against an explicit method/field allowlist and a fixed
  device/session. Approval IDs are verified against current pending requests;
  resolved or foreign requests cannot be submitted. Events, pending requests
  and queues are filtered; device/project/session catalogs are inaccessible.
- Password attempts are capped at 10 per share per 5 minutes, with a global
  join cap; grants and shares have bounded storage. Expiry, device revocation
  and share revocation are checked for every data/operation request, including
  before and after remote dispatch. Never automatically replay an uncertain
  write with a new command ID.

Deploy the relay and portal gateway together. No connector or native agy
restart is necessary. Preserve the existing relay state volume and gateway key.

## Verification

Go tests cover password enforcement/hashing, rate limits, signed gateway scope,
foreign threads/approvals/events, actual relay WebSocket dispatch, expiry and
persistent revocation. `tests/shares.mjs` uses the real relay and a deterministic
agy protocol peer to exercise owner creation, guest password entry, instructions,
execution approval, question answering, reload, mobile layout and revocation.
The fixture cannot run on a public listener and does not use a real user project.
