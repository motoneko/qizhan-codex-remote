# Collaboration room repository bridge

The `room-repository` capability (agent 0.5.0+) adds four typed RPCs:

- `bridge/repo/read`: inspect repository, resolve commit, read issue/PR, list comments and check latest-head CI.
- `bridge/repo/write`: create a Draft PR on a `qizhan/` branch, publish a human-approved comment with an idempotency marker, change Draft status after verifying the exact head.
- `bridge/workspace/read`: Git root, HEAD and clean/dirty state.
- `bridge/workspace/prepare`: create an isolated developer/reviewer worktree under an authorized project root. Fork sources are accepted only through the authenticated target PR metadata.

Write methods use the existing control unlock, device writer lease and durable operation journal. Repository calls require a scoped local checkout whose Git remote matches the requested GitHub or GitCode repository. API origins are fixed; redirects are rejected. Tokens are read locally from `gh`, the Git credential helper or explicitly configured local environment variables, used in an Authorization header, and never returned to the relay. No arbitrary shell, API URL or credential RPC is exposed.

Use [qizhan-dev-rooms](https://github.com/motoneko/qizhan-dev-rooms) for the room UI and durable workflows. The agent does not decide review consensus, automatically merge PRs or grant permission to post public comments. Current workstation credentials and repository permissions still determine what can be read or written. GitCode Actions are read through the authenticated v8 API; missing or incomplete CI data is not success.

Upgrade only when this agent has no running tasks, particularly for agy: stopping its ACP adapter stops its child. A Codex agent update does not require restarting the user's native Codex daemon.
