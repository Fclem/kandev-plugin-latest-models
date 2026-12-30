---
status: draft
plugin: kandev-plugin-latest-models
created: 2026-12-23
requirements: [REQ-FOLLOW-001, REQ-FOLLOW-002, REQ-FOLLOW-003, REQ-FOLLOW-004, REQ-FOLLOW-005]
---

# Latest Models plugin: system design

## Shape

One Go process with a small settings card. Four parts:

| Part | Responsibility |
| --- | --- |
| `server/internal/family` | Pure rules: parse a model, compare versions, find the newest in a list |
| `server/internal/follow` | Reported lists, switches and the check |
| `server/plugin.go` | Kandev's events and the two card actions |
| `ui/bundle.js` | The card on the plugin's settings page |

## What each part relies on

| Need | Source | Status |
| --- | --- | --- |
| Settings card, admin-only actions, stored switches | Plugin API | Released |
| Profile list with name and Start model | `AgentProfiles().List` | Released |
| Which profile a session uses | Event `task_session.state_changed`, field `agent_profile_id` | Released, best effort |
| Models of a profile | Event `session_models.updated.*` | Released, best effort |
| Require exact model and profile kind | Fields on `AgentProfile` | Released in Kandev 0.112.0 |
| Set the Start model only if it is unchanged | `AgentProfileModels().Replace` | Released in Kandev 0.112.0 |

Actions need a scope, but the data is instance-wide. `access: admin` is the real gate.

## Profile write

`Replace` names the profile, the field `start`, the expected model and the new model.
Kandev checks that the profile offers the new model, which can start the agent once.

| Answer | What the plugin does |
| --- | --- |
| `replaced` | Records the change |
| `unchanged` | Nothing |
| `conflict` | Decides again from the model that is saved now, at most three times |
| `FailedPrecondition` | Shows Kandev's explanation |
| `Unavailable`, `PermissionDenied`, `Unimplemented`, other | Shows a fixed text |

A failed check is not repeated on a timer. The next session of the profile starts one.

## Reported lists

1. `task_session.state_changed` gives session ID and profile ID. Keep the pair in
   memory.
2. `session_models.updated.<session>` gives the models. Its `agent_id` is an execution
   ID, so it cannot identify the profile. Use the pair from step 1. If the pair is
   not known yet, keep the newest list of that session until it is.
3. Store the list as the profile's reported list. Ignore an empty list.

The plugin does not call `Sessions().List`. That call needs a live caller when
workspace collaboration is on, and an event handler has none.

Lost events are harmless: the next session reports again.

## Family and version rules

The rules come from the discarded core design, where they held up against real OMP
and OpenCode lists.

1. The part before the last `/` is the provider path and belongs to the family.
2. Remove a trailing bracket such as `[1m]` from the name and keep it in the family.
3. Lowercase the name and split it on `-`, `_`, `:`, `@` and spaces.
4. Join dates first: `2025-09-29`, `20250929`, `2025-09` and `09-2025` are one
   snapshot, never a version.
5. The version is the first token such as `5.6`, `v4` or `qwen3.8`. The leading number
   has one or two digits. Letters other than `v` stay in the family.
6. Without a dot, following tokens of one or two digits extend it, up to three parts:
   `opus-5-6` is 5.6.
7. All other tokens belong to the family. Size, tier, `preview`, `free` and effort
   words therefore separate families. A tier that only the display name has counts too:
   `kimi-k3.1` named "Kimi K3.1 Pro Highspeed" is not a newer `kimi-k3`. The tiers are
   `flash`, `lite`, `max`, `mini`, `nano`, `plus`, `pro`, `ultra` and `fast`, which
   `turbo` and `highspeed` also mean. Other extra words in a name do not count. Providers
   write them inconsistently, and drop `preview` when they release the model.
8. When the ID has no version, take only the version from the display name. When the
   name continues the ID's version, take the name's: `deepseek-v4-flash` named
   "DeepSeek V4.1 Flash" is 4.1. In all other cases the ID counts. A name that only
   repeats the ID, or the end of it, is no name.
9. A version that is a single two-digit number in the ID, as in `gpt-56-luna`, counts
   only if the display name explains it: "GPT-5.6" is 5.6 and "GPT-10" is 10. Without
   such a name, or when the name only repeats the ID, the model has no version.
10. Grok 4.20 is 4.2. xAI released it between 4.1 and 4.3.
11. A name with `latest`, `default` or `auto`, or without a version, has no family.

Compare versions number by number, with missing parts as zero: 5.10 is above 5.9.
For equal versions, an undated model wins, then the newest snapshot. The plugin moves
a profile only when the **version** is higher.

| Model | Family | Version |
| --- | --- | --- |
| `anthropic/claude-opus-5-6` | `anthropic/` claude opus | 5.6 |
| `openai-codex/gpt-6.2-sol` | `openai-codex/` gpt sol | 6.2 |
| `openai-codex/gpt-6-luna` | `openai-codex/` gpt luna | 6 |
| `litellm-fi/Qwen3.8-27b-IQ3_S` | `litellm-fi/` qwen 27b iq3 s | 3.8 |
| `deepseek/deepseek-flash`, named `DeepSeek-V4.1-Flash` | `deepseek/` deepseek flash | 4.1 |
| `default` | none | none |

## State

Host state, scope `instance`:

| Key | Value |
| --- | --- |
| `switch/<profile_id>` | Present while the switch is on |
| `models/<profile_id>` | `{ "at", "models": [{ "id", "name" }] }` |
| `change/<profile_id>` | `{ "from", "to", "at" }` of the last change |

Each key has one writer, because Host state has no transactions.

No expected model and no pending write are stored. The switch and the profile's real
Start model are the whole truth, so a restart needs no recovery.

## The check

One check runs at a time. It runs outside the event or action that caused it, because
Kandev allows those 10 and 15 seconds, and confirming a model can take longer.

1. Stop if the switch is off or the profile has no reported list.
2. Read the profile's Start model now.
3. Find its family and the newest version of it in the list. Stop unless that version
   is higher.
4. Replace the model, with the one from step 2 as the expected value.

Repeating a check is safe: after a success, step 3 finds nothing higher. Turning the
switch off cancels a running check of that profile.

## Risks the user should know

- A new version can change price, context size or available options without a user
  action. The card shows the change.
- Executors can offer different models. A version that one executor reported may be
  missing on another. A normal profile then continues on its fallback with Kandev's
  warning. A profile with Require exact model does not start.
- A profile named "Opus 5.6" keeps that name when it moves to 5.7.

## Settings card

```text
Latest Models
Keeps chosen profiles on the newest version of their model.
New sessions use it. Running and resumed sessions keep their model.

Profile        Start model                                  Use latest
Opus 5.6       Claude Opus-latest                            [on ]
               Claude Opus 5.7   seen today 10:42, was 5.6
Luna 6         GPT Luna-latest                               [off]
               GPT-6 Luna   seen yesterday
Sonnet 5.6     No models seen yet. Start a session first.    [on ]
Default        No version in the model name                   --
```

On a phone the same rows are stacked, with the switch beside the profile name.

- Uses `plugin-settings`, which Kandev shows only to administrators, and Kandev's own
  settings rows. Each switch has an accessible name that includes the profile.
- Turning on a profile with Require exact model asks for confirmation first.
- The card reads its data when it opens and after a switch change. It polls every two
  seconds only while a check runs.

## Failure behavior

| Event | Result |
| --- | --- |
| Kandev refuses or cannot check the model | No change. The card shows the reason until the next check |
| Kandev is too old | No change. The card says so |
| Kandev listed the profile's models less than a minute ago, before the new version appeared | Kandev refuses the version. A session after that minute moves the profile |
| Crash or restart during a write | The next check reads the profile and decides again |
| Plugin disabled | Overrides stop. Switches are kept |
| Plugin uninstalled | State is deleted. Profiles keep their concrete model |

## What the plugin will not do

- Call Kandev over HTTP, or use a token.
- Start agents to read their models.
- Rename profiles, edit workflow rules, or change sessions.
