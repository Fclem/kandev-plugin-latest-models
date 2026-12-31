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
| `server/internal/follow` | Known lists, switches and the check |
| `server/plugin.go` | Kandev's events, the hourly check and the two card actions |
| `ui/bundle.js` | The card on the plugin's settings page |

## What each part relies on

| Need | Source | Status |
| --- | --- | --- |
| Settings card, admin-only actions, stored switches | Plugin API | Released |
| Profile list with name and Start model | `AgentProfiles().List` | Released |
| Which profile a session uses | Event `task_session.state_changed`, field `agent_profile_id` | Released, best effort |
| Models of a running profile | Event `session_models.updated.*` | Released, best effort |
| Models of a profile without a session | `AgentProfileModelLists().Get` | Not released. Optional |
| Require exact model and profile kind | Fields on `AgentProfile` | Released in Kandev 0.112.0 |
| Set the Start model only if it is unchanged | `AgentProfileModels().Replace` | Released in Kandev 0.112.0 |

The published SDK 0.12.0 has the write but not the read. Until an SDK with both calls is
published, `third_party/pluginsdk` carries an unreleased SDK with both.

`min_kandev_version` must be at least the floor of the SDK that has both calls. A Kandev
without the read keeps the first version of the plugin. The plugin handles a missing read
all the same, because development builds of Kandev skip that check.

Actions need a scope, but the data is instance-wide. `access: admin` is the real gate.

## Profile write

`Replace` names the profile, the field `start`, the expected model and the new model.
Kandev checks that the profile offers the new model, which can start the agent once.

| Answer | What the plugin does |
| --- | --- |
| `replaced` | Records the change |
| `unchanged` | Nothing |
| `conflict` | Starts again with the profile and its models, at most three times in all |
| `FailedPrecondition` | Shows Kandev's explanation |
| `InvalidArgument`, `NotFound`, `PermissionDenied`, `Unimplemented` | Shows a fixed text |
| `Unavailable`, a time limit or any other error | Shows that the change is not confirmed. Kandev can send these after it saved the model, or the connection can break then |

## Model read

`Get` names the profile and returns model IDs, names and the time Kandev discovered
them. It can start the agent on the Kandev host. Kandev reuses a list for five minutes
and does not start the agent again for one minute after a failure, so the plugin keeps
no limit of its own. `Replace` uses the same list, so a check normally starts the agent
once.

| Answer | What the plugin does |
| --- | --- |
| A list | Stores it as the known list and decides from it |
| `Unimplemented`, switch turned on or session's report | Continues with the list that a session reported last, as the first version did. A known list from an earlier read is deleted, because the profile's account can have changed since |
| `Unimplemented`, hourly check | Changes nothing and ends the hourly check |
| `NotFound` | Forgets the profile's stored data, as for a deleted profile. The switch goes last, so an interrupted cleanup is repeated. Shows no failure |
| `FailedPrecondition` | Stops and shows Kandev's explanation |
| `Unavailable`, `PermissionDenied`, other | Stops and shows a fixed text |

A failed read stops the check, because `Replace` would repeat the same discovery and
the known list can come from an account that the profile no longer uses. Kandev reports
a profile without models as `Unavailable`, never as an empty list.

The hourly check runs for each profile whose switch is on, one after another. It starts
one minute after the plugin, so that Kandev can finish its own start. The interval is
one hour: each run can start one agent per profile, and models appear every few weeks.
`Unimplemented` ends it until the plugin restarts, which a Kandev upgrade causes.

## Reported lists

1. `task_session.state_changed` gives session ID and profile ID. Keep the pair in
   memory.
2. `session_models.updated.<session>` gives the models. Its `agent_id` is an execution
   ID, so it cannot identify the profile. Use the pair from step 1. If the pair is
   not known yet, keep the newest list of that session and the payload's `timestamp`
   until it is. That time is only shown.
3. Store the list as the profile's known list, unless the known list came from a read.
   Ignore an empty list.
4. Start a check that carries the reported list.

A report is only a hint that a new version exists. A session keeps the account it
started with, and repeats its list when another option changes. Its list can therefore
be new and still not fit the profile's current settings.

The plugin does not call `Sessions().List`. That call needs a live caller when
workspace collaboration is on, and an event handler has none.

Lost events are harmless: the next session or the hourly check finds the list.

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
    Neither has an ID that is only `sonnet`, `opus`, `haiku` or `fable`, with or without
    a bracket. Kandev treats these as Claude's moving aliases.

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
| `models/<profile_id>` | `{ "at", "read", "models": [{ "id", "name" }], "names" }`. `at` is the report time or Kandev's discovery time. `read` is true for a list from a read. `names` has every other name that a list gave a model. One model can have several |
| `change/<profile_id>` | `{ "from", "to", "at" }` of the last change |

Each key has one writer, because Host state has no transactions. `models/` is written
after an event and after a read. One lock covers looking at `read` and writing.

A read always replaces the known list. A report replaces only an earlier report. After a
read, a report only adds to `names`. No times are compared.

A list can lack names: when OpenCode reports no models, Kandev uses the output of
`opencode models`, which has only IDs. The names that are already known then stay in `names`.

After a change to an older Kandev, `Unimplemented` deletes a list
from a read, so that reports are stored again. Until a check gets that answer, reports
add no models to choose from. The next session's report then moves the profile.

`names` keeps every name, because the user can select any model at any time, also one
that is no longer offered. A dropped name can be the only sign of a version or a tier.

A kept name can be from an account that the profile no longer uses. It can therefore
prevent a change but never cause one. Only the models of the current list are candidates.
A candidate must be a higher version of the same family by the name in that list. If it
has no name there, its ID and every kept name must agree. The same holds for the Start
model. A name in the current list always wins over kept names, because providers use IDs
such as `deepseek-flash` for one version after another. If the list lacks the Start model, all its kept names count, or its ID if it has
none. Kept names without a version, such as "Opus 5.5 (latest)", count only if there is
no other. If the Start model's ID has no version, the candidate must have a name in the
current list.

No expected model and no pending write are stored. The switch and the profile's real
Start model are the whole truth, so a restart needs no recovery.

## The check

One check runs at a time. It runs outside the event or action that caused it, because
Kandev allows those 10 and 15 seconds, and reading or confirming models can take
longer. A check's own time limit starts when its turn comes, not while it waits.

1. Stop if the switch is off.
2. Read the profile's Start model now.
3. If a session's report caused the check, stop unless the reported list has a higher
   version of the Start model's family. Most sessions therefore start no extra agent.
   Stopping here keeps an earlier failure on the card, because nothing was checked.
4. [Read the models](#model-read). Stop if there is no list to use.
5. Find the Start model's family and the newest version of it in that list. Stop unless
   that version is higher. The old version does not need to be in the list: its last
   known name then gives its version, because the ID alone can be less exact.
6. Repeat step 5 with the stored list directly before sending, because a session can
   report a name during the check that prevents the change. Then replace the model, with
   the one from step 2 as the expected value. After a conflict, continue with step 2, and
   leave out step 3.

The profile comes before its models. A model that the user saves after step 2 therefore
causes a conflict. It is never compared with a list from the earlier settings, in which a
name can stand for another version.

At most one check per profile waits because of reports. It takes the models of all reports
that arrive until its turn comes, so that repeated reports cannot fill the queue. Sessions
can name the same ID differently, so step 3 tries every reported name of the Start model.
If no report has that model, its last known name counts.

Switch changes of one profile run one after the other, from looking at the profile to
saving or deleting the switch. They do not wait for a check. Turning the switch on right
after turning it off therefore always starts a check.

Saving the switch as on also has its own short time limit and does not depend on the
browser. A check starts afterwards even if the save returned an error, because Kandev
may have saved the switch. Step 1 stops that check if it did not.

Turning the switch off stops the profile's checks before it changes any state:

- The plugin marks the profile as being turned off and cancels its running check. A
  cancelled check sends no further read or `Replace`, whatever answer it still gets. It
  looks for the cancellation directly before it sends.
- A `Replace` that is already being sent is not cancelled, because Kandev may have saved it.
  It finishes within its own time limit and its success is recorded, so the card shows
  the change. Turning the switch off does not wait for it.
- It then deletes the switch, with its own short time limit, so that a browser that
  disconnects does not interrupt it. After that it removes the mark, also on an error.
- A check that gets its turn while the mark is set stops. A later one finds the switch
  off in step 1. If the deletion failed, the switch is still on and the card shows the
  error.

If the profile is missing in step 2, a check without a report still reads its models.
Only `NotFound` from that read removes stored data. In every other case the check fails
and keeps the switch, because the profile list comes in pages and a profile can move
between them. On a Kandev without the read, the records of a deleted profile stay. They are never shown and cause no agent start.

Repeating a check is safe: after a success, step 5 finds nothing higher.

## Risks the user should know

- A new version can change price, context size or available options without a user
  action. The card shows the change.
- While a switch is on, Kandev starts the profile's agent for a moment about once an
  hour to read its models. It sends no prompt.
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
Sonnet 5.6     Claude Sonnet-latest                          [off]
               No models seen yet. Turn this on or
               start a session to find them.
Default        No version in the model name                   --
```

On a phone the same rows are stacked, with the switch beside the profile name.

- Uses `plugin-settings`, which Kandev shows only to administrators, and Kandev's own
  settings rows. Each switch has an accessible name that includes the profile.
- Turning on a profile with Require exact model asks for confirmation first. The request
  says whether the user confirmed.
- An open card can be out of date, so the plugin checks the profile as it is now before
  it saves the switch. If the confirmation is missing, it saves nothing and starts no
  check, and the card asks. If the Start model is empty or a moving alias, it refuses.
  Both answers contain the current rows.
- The plugin tells the card whether a switch can be turned on: the Start model is set
  and its ID is not a moving alias by rule 9. The known list does not matter, because it
  can come from other settings. A model can have its version only in the display name,
  which Kandev's profile does not contain.
- Every row shows the Start model by its saved ID, also when it is the newest version. A
  display name comes from the known list, which can be older than the profile's settings.
- If neither the ID nor the known name gives a version, the row says so. While its switch
  is off, it adds that turning it on looks for the version. While it is on, it says that
  the model cannot be followed. A name that gives a version makes it a normal row.
- The plugin notes which profiles have no running check before it reads the rows. A check
  that runs at any time during that shows as running, even if it has ended. The card then
  asks once more and gets its result.
- The card uses only the answer to its latest request. A list request that was still
  under way when a switch changed cannot undo that change, with its rows or its error.
  While a switch change is being saved, the card sends no list request, and Retry is
  disabled like the switches.
- A switch change that returns an error may still have been saved. The card then loads
  the rows and does not repeat the change. If the rows cannot be loaded, the switches
  stay disabled until Retry works.
- A switch change counts as a running check from before it is saved until it is done and,
  when turning on, its check has started. The card therefore polls until the result is
  known. The error stays if the switch is then not as the user asked.
- The card reads its data when it opens and after a switch change. It polls every two
  seconds only while a check runs. An idle open card shows the result of a later hourly
  or session check when it is opened again. So does a card with more than 100 profiles
  whose checking row was missing because the pages shifted while they were read.

## Failure behavior

| Event | Result |
| --- | --- |
| Kandev refuses the change: `InvalidArgument`, `NotFound`, `FailedPrecondition` or `PermissionDenied` | No change. The card shows the reason until the next check |
| A `Replace` ends with any other error, such as `Unavailable` or a time limit, or the change cannot be recorded | The card says that a change was sent but is not confirmed, instead of "Not changed". It shows the profile's model as it is now. If only the answer to the recording was lost, the card shows the recorded change as well, until the next check. This also applies after the switch was turned off, and the plugin does not try again then |
| Kandev has no profile write | No change. The card says so |
| Kandev has no model read | Session reports only, as in the first version. No message |
| Kandev cannot read the models | No change. The card shows the reason until the next check |
| Kandev listed the profile's models less than five minutes ago, before the new version appeared | No change. The next hourly check moves the profile |
| Crash or restart during a write | The next check reads the profile and decides again |
| Plugin disabled | Overrides stop. Switches are kept |
| Plugin uninstalled | State is deleted. Profiles keep their concrete model |

## What the plugin will not do

- Call Kandev over HTTP, or use a token.
- Start agents itself, or read models of a profile whose switch is off.
- Rename profiles, edit workflow rules, or change sessions.
