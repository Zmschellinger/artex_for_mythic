# `artex` — Mythic service agent for Artex

This Mythic payload type is a **service agent**, not an implant. "Building" an `artex` payload does not produce a binary — it registers a **virtual Mythic callback** that stands in for a running Artex instance. Every command issued against that callback is executed inside this container and is forwarded to the Artex REST API; the result is written back into the Mythic task as output.

It is intended for an authorized internal red-team lab where Mythic is the primary cockpit and Artex is the autonomous pentest platform being driven.

## How it works

```
 Operator  ──▶  Mythic UI  ──▶  artex container  ──▶  Artex REST API
                                       │
                                       │ script-only commands
                                       │ (no implant, no C2 profile)
                                       ▼
                              output → Mythic task log
```

The container holds one long-lived `ArtexClient` (process-wide, lazy login, token cached with one re-auth retry on 401). Credentials come from the **container's environment**, never from build parameters.

## Install

From the Mythic root (Mythic v3 / mythic-cli):

```bash
sudo ./mythic-cli install folder /absolute/path/to/mythic/Payload_Type/artex
sudo ./mythic-cli containers start artex
```

Or, after copying the directory into `Mythic/Payload_Types/artex`, restart the container stack. Rebuild the image any time you change Python code:

```bash
sudo ./mythic-cli containers build artex
sudo ./mythic-cli containers restart artex
```

## Connection configuration

All connection settings are **container environment variables**, set in the main Mythic `.env` (not in Mythic build parameters). The only build parameter is `InstanceLabel`, the host label shown on the virtual callback.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ARTEX_URL` | `http://host.docker.internal:8787` | Artex base URL |
| `ARTEX_USERNAME` | `ARTEX` | Login username |
| `ARTEX_PASSWORD` | *(required unless `ARTEX_TOKEN` is set)* | Admin password |
| `ARTEX_TOKEN` | *(optional)* | Pre-issued JWT, skips the login flow |
| `ARTEX_VERIFY_TLS` | `true` | Set `false` for self-signed certs |
| `ARTEX_TIMEOUT` | `60` | Per-request timeout in seconds |

The Artex server binds `127.0.0.1:8787` by default, which is **not reachable from another container**. To let the Mythic agent container reach Artex, either:

- publish Artex on `0.0.0.0:8787` (set `ARTEX_BIND=0.0.0.0` in Artex's `.env`), or
- put both containers on the same Docker network and point `ARTEX_URL` at the Artex service name.

## Build flow (what "build a payload" does)

When an operator clicks Build on an `artex` payload:

1. The container attempts a best-effort ping against `ARTEX_URL` (health + auth status + task list). Failures here are logged as warnings but do **not** fail the build — Artex may not be up yet.
2. The container calls `SendMythicRPCCallbackCreate` to register a virtual callback with:
   - `Host` = the `InstanceLabel` build parameter (default `Artex`),
   - `Domain` = `ARTEX_URL`,
   - `User` = `Artex`,
   - `Os` = `Linux`, `Architecture` = `service`, `IntegrityLevel` = 3.
3. A `BuildStatus.Success` response is returned with a message describing the callback UUID and the connection state.

If the callback RPC itself fails, the build fails. Otherwise the callback is always created so operators can task it later and watch the commands surface connection errors there.

## Commands

All commands are `script_only` and run entirely in this container. None of them produce agent-side code.

| Command | Purpose |
| --- | --- |
| `artex_ping` | Health + auth + task count preflight. |
| `task_new` | Create a new Artex task (description required). |
| `task_list` | List every task with status, goals, finding counts. |
| `task_show` | Show one task's status, goal, tokens, findings. |
| `task_control` | `pause` or `resume` a task. |
| `chat` | Send an operator instruction to a task (async in LLM mode). |
| `activity` | Stream the activity log (planner decisions, tool calls). |
| `findings` | List findings for a task, or globally with filters. |
| `assets` | List assets (domains, IPs, services, endpoints). |
| `traffic` | List HTTP exchanges captured by the Artex proxy. |
| `report` | Fetch the Markdown report for a task. |
| `goal_add` | Add a goal (and optional vulnerability class) to a task. |

Every command accepts arguments through the Mythic modal (JSON) or the CLI (`-name value`, `name=value`, or bare positional values in declared order).

## Typical operator loop

```text
artex_ping                                    # verify connectivity
task_new -description "pentest internal lab"  # create task -> get id
goal_add -task_id 42 -text "find IDORs"
chat     -task_id 42 -message "focus on /api/v1/users"
activity -task_id 42                          # watch progress
task_show -task_id 42                         # status + tokens + findings
findings -task_id 42                          # per-task findings
findings -severity high                       # global filtered view
report   -task_id 42                          # final Markdown report
task_control -task_id 42 -action pause        # or resume
```

## Scope and security notes

- This integration is **transparent and auditable** — every command becomes a Mythic task, every Artex API call is recorded in the Mythic task log.
- **No evasion work of any kind.** The container does not implement EDR/AV bypass, log tampering, sandbox checks, unhooking, AMSI/ETW patching, sleep obfuscation, covert channels, or evasion-oriented persistence.
- Credentials live only in the container's environment; they are never embedded in the payload, never sent to Mythic as build parameters, and never written to task output.
- The `ARTEX_PASSWORD` in the Mythic `.env` is as sensitive as the Artex admin account — restrict file permissions accordingly.
- Use `ARTEX_VERIFY_TLS=false` only for local lab setups with self-signed certs; production deployments should leave TLS verification on.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| `artex_ping` fails with `Connection refused` | `ARTEX_URL` is reachable from inside the container; `ARTEX_BIND=0.0.0.0` or shared Docker network on the Artex side. |
| `login failed` / `auth` errors | `ARTEX_PASSWORD` is correct, or `ARTEX_TOKEN` is valid and not expired. First-run Artex needs `POST /api/auth/init` before any login works. |
| Build succeeds but commands time out | Raise `ARTEX_TIMEOUT`; check that Artex is not starved for LLM tokens (the planner will stall without one). |
| Commands return empty lists when you expect data | Confirm the right `task_id` — `findings`/`activity`/`report` are all task-scoped; the global views have their own filters. |
| Callback shows up but `artex_ping` returns "not reachable yet" | The build-time preflight is best-effort. Fix `ARTEX_URL`/network and task `artex_ping` again. |

## Files

```
mythic/Payload_Type/artex/
├── Dockerfile
├── main.py
├── README.md                          (this file)
├── .docker/requirements.txt
└── artex/
    ├── __init__.py                    (auto-imports agent_functions/*.py)
    ├── artex_client.py                (Artex REST client, env config)
    └── agent_functions/
        ├── _common.py                 (ArtexCommand base, arg parser, emit/table helpers)
        ├── artex.svg
        ├── builder.py                 (PayloadType + build() -> callback)
        ├── ping.py, task_new.py, task_list.py, task_show.py, task_control.py,
        │   chat.py, activity.py, findings.py, assets.py, traffic.py,
        │   report.py, goal_add.py
        └── __init__.py
```
