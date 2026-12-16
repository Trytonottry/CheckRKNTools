# Repository instructions for AI coding agents

These instructions apply to the entire CheckRKNTools repository.

## Mission

Develop the existing CheckRKNTools codebase toward the production-readiness criteria in `docs/IMPLEMENTATION_PLAN.md`. Preserve the working architecture and complete verified gaps before adding new subsystems.

## Context and token discipline

- Do not begin a task by reading the entire repository.
- Start with `git status --short --branch`, the current commit, and the task-relevant section of `docs/AI/PROJECT-STATE.md` and `docs/AI/IMPLEMENTATION-STATUS.md`.
- Treat those two AI state files as navigation aids, not substitutes for source code. Verify the relevant implementation and tests before changing behavior.
- Read the roadmap section relevant to the task in `docs/IMPLEMENTATION_PLAN.md`; do not re-read every document in `docs/` unless the task requires it.
- Identify the smallest set of packages, files, tests, migrations, and workflows needed. Use `rg`, `git grep`, `go doc`, and targeted `sed`/line ranges instead of dumping whole directories or large files.
- Do not repeatedly inspect the same file or rediscover facts already established in the current task. Record durable findings in the appropriate state document when they affect future work.
- Do not include full source files, large command outputs, or the full repository tree in model context when a focused excerpt is sufficient.
- Avoid parallel agents/subagents investigating overlapping areas. Parallelize only independent work with explicit file ownership.
- Do not run broad audits again unless the user explicitly requests one or the current code has materially changed.

## Source of truth and evidence

When sources disagree, use this precedence:
1. Current implementation at the checked-out commit.
2. Tests that exercise that implementation.
3. CI workflows and their actual run results.
4. Current roadmap and design documents.
5. Older audits, README summaries, and historical notes.

Never mark a feature complete from documentation alone. Find implementation and test evidence. Never mark a task missing before checking for an existing implementation.

When reporting status:
- Distinguish implemented, partially implemented, not implemented, and not verified in a production-like environment.
- Distinguish CI coverage from real deployment validation.
- Do not claim tests, builds, migrations, installation, or network experiments were run unless they actually were.
- Include commit SHA, command/workflow, and relevant evidence where practical.
- Treat old baseline SHAs and old CI run IDs in documents as historical until refreshed.

## Engineering workflow

For each task:
1. Confirm branch, clean/dirty worktree, and current HEAD. Do not overwrite user changes.
2. State the task scope and acceptance criteria.
3. Inspect only relevant implementation and tests.
4. Make the smallest coherent change; avoid unrelated refactors.
5. Add or update tests for behavior changes and failure paths.
6. Run targeted tests first, then the appropriate broader checks.
7. Review the diff for correctness, unintended changes, secrets, generated files, and compatibility.
8. Update documentation only where behavior, operations, interfaces, or accepted status changed.
9. Record the result and the next concrete task in `docs/AI/IMPLEMENTATION-STATUS.md` or `docs/AI/PROJECT-STATE.md` when relevant.

Do not silently skip failed checks, weaken tests, or change expected behavior merely to obtain a green CI run. If a check cannot run in the current environment, say so and identify what remains unverified.

## Architecture constraints

- PostgreSQL + TimescaleDB remains the persistence source of truth.
- Keep the agent pull model; agents do not need inbound listeners.
- Preserve the local JSONL journal/spool, retry/redelivery, and idempotent result delivery.
- Preserve atomic persistence of scan results and job completion.
- Keep raw observations separate from derived verdicts. A timeout alone is not proof of intentional filtering.
- Do not add Kafka, Redis, or another infrastructure dependency without measured need.
- Keep the Telegram bot's local scanner execution path separate from distributed jobs unless a concrete requirement justifies changing it.
- Keep distributed targets restricted to explicitly authorized public IPs under the current target model. Do not add unrestricted third-party discovery or scanning.
- Do not introduce a new probe kind until its observation payload is persisted end-to-end and the server/agent capability-compatibility behavior is defined and tested.
- Preserve backward compatibility for existing agents, job JSON, stored observations, and database records unless a migration and compatibility plan explicitly covers the change.

## Security and operations

- Do not log credentials, enrollment tokens, authorization headers, or secret configuration values.
- Keep agent credentials and enrollment state files protected with restrictive permissions.
- Keep the server API bound to localhost when deployed behind a TLS reverse proxy, unless the deployment has an explicitly reviewed network-security design.
- Validate external input, enforce request/target/resource limits, and avoid shell-string execution.
- Treat backup/restore, database upgrades, service ownership/permissions, rollback, observability, and failure recovery as production requirements—not documentation-only tasks.
- Network tests must use systems and networks owned by the operator or explicitly authorized for measurement.

## Definition of done

A task is done only when:
- the implementation meets explicit acceptance criteria;
- relevant tests pass, or unrun checks are clearly identified;
- the diff has been reviewed;
- user-facing and operational documentation matches actual behavior;
- no unrelated work or speculative architecture has been added.

A release is not production-ready solely because CI passes or release archives build. Clean-host installation, upgrade compatibility, real-network operation, and recovery procedures require separate evidence.
