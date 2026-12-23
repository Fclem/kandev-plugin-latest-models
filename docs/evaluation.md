# Plugin API evaluation for latest-version model aliases

Evaluated: `kdlbs/kandev` main at `472190ae320a33c4dcbeba884ae8aedf833df4d3`
(2026-12-23). All evidence comes from reading source and docs. Nothing was run
against a Kandev instance.

Path shorthand: `B/` is `apps/backend/internal/`, `W/` is `apps/web/`,
`proto` is `pluginsdk/proto/kandev/plugin/v1/plugin.proto`.

## Verdict

**The plugin API is insufficient for the requested feature.** A plugin cannot add
entries to model pickers, cannot act before an agent starts or resumes, and cannot
set a model on a profile or a session.

The user then chose a smaller scope: a settings page with a switch per profile, where
the plugin overrides the profile's Start model. That scope can be built today, with
one step outside the plugin API. See
[Evaluation of the chosen scope](#evaluation-of-the-chosen-scope).

## Evaluation of the chosen scope

| Need | Today | Evidence |
| --- | --- | --- |
| Settings page with a switch per profile | Supported | Slot `plugin-settings` (`docs/public/plugins-authoring.md:990`), admin actions (`:3172`), Host state (`B/plugins/host.go:189-202`) |
| List profiles with their Start model | Supported | `AgentProfiles().List` returns instance-wide profiles only (`B/plugins/host_data.go:791-804`, `B/agent/settings/controller/agent_crud.go:43-71`) and works in the background (`pluginsdk/host_call_classification.go:58`) |
| Learn which models a profile offers | Supported, after one session ran | `session_models.updated` carries the list, and `task_session.state_changed` carries the profile ID (`B/orchestrator/event_handlers_workflow.go:8282`, `8322`). Both are documented for plugins |
| Override the Start model | Not in the plugin API. Supported by the external agent API | `model` needs only the `agent_profiles` grant (`B/externalagent/profiles/service.go:446-510`, `802-806`) |
| Never lose a concurrent user change | Missing | No profile write takes an expected value |

**Verdict: buildable today**, with an access token that can manage profiles only. The
user chose to add C2 to Kandev instead, so the plugin uses no token.

### Compared with External MCP

An earlier draft used External MCP. It is worse on two points:

- It needs a personal access token with the user's full access when authentication is
  on.
- Its refresh empties the shared model list while the agent is checked, and leaves it
  empty after a failure (`B/agent/hostutility/public.go:271-300`). An hourly refresh
  would have emptied Kandev's model pickers for that time.

### The proposed plugin API

The API design task proposes C1 (read models), C2 (conditional model write) and C3
(change events). None is implemented. For this plugin:

| Proposal | Needed | Reason |
| --- | --- | --- |
| C2 `ReplaceAgentProfileModel` | Yes | Removes the token and protects a concurrent user change |
| C1 `GetAgentModelCatalog` | Optional | Finds a new version before a session runs. Limited to one refresh per agent per hour |
| C3 profile change events | No | The switch does not depend on who changed the model |

Two gaps in the C2 proposal: it does not say how a plugin tells one refusal from
another, and the plugin's profile list still lacks Require exact model, which the
settings page needs for its warning.

## Verdict per need

| # | Need | Plugin API | Evidence |
| --- | --- | --- | --- |
| 1 | Read models per agent and profile before a session | Missing | `AgentProfile` carries only id, agent id, names, model and mode (`pluginsdk/data_types.go:677-684`, `proto:2115-2122`). The reader has only `List` (`pluginsdk/host.go:197-199`). No Host RPC returns a model catalog (`proto:143-375`). |
| 2 | Read a running session's models and hear about changes | Partly | `session_models.updated.<session>` carries the full list and current model (`B/agent/runtime/lifecycle/event_types.go:802-820`, published at `B/orchestrator/event_handlers_streaming.go:5752-5772`). There is no read of the current list. `Session.Model` comes from the profile snapshot, not the live session (`B/plugins/host_data_mappers.go:34`). |
| 3 | Alias rows with muted version in every picker | Missing | No picker slot or registration exists (slot table `docs/public/plugins-authoring.md:977-994`, registration types `W/lib/plugins/registry-registration-types.ts`). |
| 4 | Store the choice per profile, workflow rule and session | Partly | Host state accepts any scope and key (`B/plugins/host.go:189-202`). It is private to the plugin: pickers, workflow rules, export and launch do not read it. Workflow rule settings are deliberately hidden from plugins (`pluginsdk/data_types.go:603-608`). |
| 5 | Resolve before an agent starts or resumes | Missing | The `Plugin` service has no launch or model RPC (`proto:10-57`). Events are queued and delivered asynchronously (`B/plugins/delivery/deliverer.go:340-383`, `469-476`), so a plugin cannot hold a launch. |
| 6 | Change a running session's model before the next prompt, without a race | Missing | Execution commands offer `SetSessionMode` only (`pluginsdk/exact_execution.go:126-144`, `proto:192-196`). `SendMessageRequest` has no model (`proto:3097-3101`). |
| 7 | Change a saved profile's model | Missing | `api_write` has no `agent_profiles` resource (`docs/public/plugins-manifest.md:609`), and no Host RPC writes a profile. |
| 8 | Tell a user's or provider's change from the plugin's own | Partly for profiles, missing for sessions | A plugin can compare a profile's model with the last value it wrote. `agent_profile.updated` does not reach plugins when a user saves in Settings: that handler broadcasts to browsers only (`B/agent/settings/handlers/profile_handlers.go:223`, `316-343`). Only the MCP handler publishes it on the event bus (`B/mcp/handlers/config_agent_handlers.go:215`, `222-245`). The session event names no actor or cause. |
| 9 | Permissions, scope, and life without the plugin | Supported for what exists | Capabilities gate each Host call and workspace grants gate exact commands (`B/plugins/host_exact_execution.go:218-240`). Disable keeps state, uninstall deletes it (`B/plugins/service_install.go:496-541`). Profiles are instance-wide, so a workspace grant does not fit a profile write. |

## Checks on the starting points

- **Event delivery** is best effort: a queue of 100, one attempt plus retries
  after 5, 15 and 45 seconds, and drops when the queue is full
  (`deliverer.go:40-53`, `469-476`). A backend restart loses queued events.
- **Session event identity:** `agent_id` in the payload is historically the
  execution ID, not the agent (`event_types.go:419-422`). A plugin must map the
  session to its profile through `Sessions().List`.
- **`SetSessionMode` is not a safe template for need 6.** It checks the session
  version and execution ID, then calls the agent
  (`B/backendapp/adapters_plugin_execution.go:290-311`). It does not check that no
  turn is running, does not order itself against a queued prompt, and does not
  store the new mode for the next resume. The browser's `set-model` route does
  store it (`B/task/handlers/process_handlers.go:719-770`).
- **A browser tab can undo a switch.** Chat messages carry a model when the tab's
  selection differs from the session model it knows
  (`W/hooks/use-message-handler.ts:479-482`).
- **Browser access to `/api/v1`.** The docs disagree. `host.api.baseUrl` is
  documented as letting a plugin "reach first-party kandev REST endpoints
  directly" (`docs/public/plugins-authoring.md:3648-3650`). The security section
  forbids "undocumented REST endpoints" (`:499-500`). `set-model` and
  `agent-models` have no public documentation. `PATCH /api/v1/agent-profiles/:id`
  appears there only for one dynamic-profile option. These calls also run only
  while a browser is open, with that user's session. This design does not use them.

## Other routes

These are not plugin APIs. They bypass plugin capabilities and workspace grants,
and Kandev does not attribute the change to the plugin.

| Route | What it gives | Limits |
| --- | --- | --- |
| External MCP, `/mcp` (`docs/public/automation-and-mcp.md:1453-1501`) | Lists agents and profiles, changes a profile's Start model with `update_agent_profile_kandev`, and publishes the change to browsers and the event bus. Works with authentication off, and with a personal access token when it is on (`B/backendapp/helpers.go:3195-3211`). | No compare-and-set. A personal access token carries the user's full access. |
| External MCP, `describe_setting_kandev` | Returns the agent's host model list, with an optional refresh (`B/backendapp/settings_operations.go:353-396`). Present in v0.109.0 and v0.110.0. | The tool is documented. The `refresh` and `model` context keys and the shape of the choices are not in the public docs. The list is per agent, not per profile environment. The response omits the probe status, so an empty list can mean a failure. |
| External MCP, `update_settings_kandev` | Can also write the fallback model and workflow step events. | Sends no profile event, so open settings pages stay stale (`B/mcp/handlers/settings_handlers.go:486-505`). |
| External agent HTTP API (`docs/public/external-agent-access.md`) | Lists profiles and changes Start and fallback models with the narrow `agent_profiles` grant. The chosen scope uses it. | Returns 404 unless authentication is enabled. No model list. |
| Profile command prefix (`docs/public/agents-and-profiles.md:1328-1349`) | A wrapper process between Kandev and the agent could add alias models to the agent's own list. Pickers already show a model's description as small muted text (`W/components/model-config-selector-rows.tsx:39-46`). | See below. |

### The wrapper route

This is the only route found that could cover starts, resumes and running sessions
without a Kandev change. A wrapper sees the prompt stream, so it could change the
model before it forwards a prompt. It was not built or tested. Known problems:

- A profile with a missing wrapper does not start, and Kandev does not retry
  without it (`docs/public/agents-and-profiles.md:1343`). That breaks need 9.
- It must be installed on every execution host. SSH terminal launches and native
  non-ACP utility calls refuse wrappers (`:1345-1347`).
- The workflow rule editor reads the agent-wide list
  (`W/components/settings/use-session-config-model-options.ts:5-17`), which never
  uses a profile's wrapper
  (`docs/specs/agents/system-design/generic-launch-wrappers.md:221`).
- Kandev stores the current model that the agent reports. If the wrapper reports
  the alias, usage records likely name the alias [INFERENCE]. If it reports the
  concrete model, Kandev stores that and the alias is lost on resume.
- It handles every message of every wrapped agent.

It is a separate tool, not a plugin. It is not part of this design.

## Which parts of the request work today

| Part of the request | Today |
| --- | --- |
| New sessions of a chosen profile use the newest version | Yes, after one session of the profile has reported it |
| Show the family and its resolved version | Only on the plugin's own settings page |
| Alias entries in model pickers | No |
| Resolve at agent start, session start or resume | No. A resumed session keeps its stored model (`B/agent/runtime/lifecycle/session.go:856-859`) |
| Follow a new version in a running session | No |
| Workflow rules and in-session selection | No |

## Is the running-session part worth it for a plugin?

No. Events reach a plugin after the fact, so the switch must be ordered by the
host. That puts back the parts that made the core design hard: unknown outcomes,
held prompts and restarts. A plugin adds two more: a slow plugin and a missing one.
Resolving at start and resume gives most of the value with one ordered step.

## Missing capabilities

| Name | Capability | Needs |
| --- | --- | --- |
| C1 | Read an agent's model catalog with its status, optionally for one profile | 1 |
| C2 | Change a profile's model only if it still has the expected value | 7, 8 |
| C3 | Profile change events for every writer, with the origin of the change | 8 |
| C4 | Read a session's current models, and set its model between turns | 2, 6, 8 |
| C5 | Plugin-provided model selections: shown in pickers, stored by reference with the last concrete model, resolved by the host at start and resume | 3, 4, 5, 9 |

For the chosen scope only C2 matters. C5 is what the original request was about, and
it touches the launch path. C4 is the costly one.

C2 is being added to Kandev as a separate change. C1 and C3 are only designed.
