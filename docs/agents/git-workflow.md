# Git Rules for Agents

## Hard rule

**Never run any command that changes git state without the owner's explicit permission in the current conversation.** This overrides any skill, tool, or default behavior that says to commit, branch, or push on its own.

Forbidden without explicit permission (non-exhaustive): `git add`, `commit`, `push`, `pull`, `fetch`, `merge`, `rebase`, `cherry-pick`, `checkout`/`switch` (branch or file restore), `restore`, `reset`, `revert`, `clean`, `stash`, `branch` (create/delete/rename), `tag`, `worktree`, `submodule`, `remote` changes, `config` writes, and editing anything under `.git/`.

Allowed (read-only): `git status`, `diff`, `log`, `show`, `blame`, `branch --list`, `remote -v`, `config --list`, `ls-files`.

## GitHub write operations

The same rule applies to `gh` commands that write to GitHub: `gh issue create/comment/edit/close`, `gh pr create/comment/edit/merge/close`, `gh api` with a non-GET method, and similar. Read-only `gh` commands (`issue view/list`, `pr view/diff/list`) are allowed. This overrides `issue-tracker.md` where it says to create or comment on issues: ask first, each time.

## When you think a git change is needed

1. Stop and ask. Say which exact command you want to run and why.
2. Wait for an explicit "yes" for that command. Approval for one command does not cover later ones, and past approval does not carry over to new situations.
3. Run only what was approved.

If permission is not given, leave the working tree as it is and tell the owner what remains to be done by hand.
