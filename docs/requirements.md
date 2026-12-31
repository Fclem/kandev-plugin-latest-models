---
status: draft
plugin: kandev-plugin-latest-models
created: 2026-12-23
---

# Latest Models plugin: requirements

The [evaluation](evaluation.md) explains what Kandev offers and which call was missing.
The [system design](system-design.md) describes how the plugin works.

## Overview

The plugin has one settings page with a switch per agent profile. While the switch
is on, the plugin overrides the profile's Start model with the newest version of the
same model family. There are no alias entries in Kandev's model pickers. The user
chose this scope on 2026-12-23 in place of the original alias request.

## Terms

- **Family:** models from one provider whose names match after the version is
  removed. `anthropic/claude-opus-5-5` and `anthropic/claude-opus-5-6` share one.
- **Known list:** the list of models that the plugin last stored for a profile. It comes
  from Kandev's read of the profile's models, or from a session of the profile when it
  starts, resumes or changes its list.
- **Model read:** the Kandev call that returns a profile's models without a session.
  Older Kandev versions do not have it.

## Requirements

### REQ-FOLLOW-001: One switch per profile

- **AC-FOLLOW-001.1:** The plugin's settings page lists every instance-wide profile
  that runs one concrete agent, with its Start model and a switch. Switches are off
  by default, and only an administrator can change them.
- **AC-FOLLOW-001.2:** Each row shows the family as `<name>-latest` and, in smaller
  muted text, the newest version in the known list and the time of that list.
  Desktop and phone show the same information and controls.
- **AC-FOLLOW-001.3:** A row without a known list says that turning on the switch or
  starting a session finds the models. A row whose known list has no model of the
  family says so, without naming a session as the source. A Start model without a
  recognized version says so. Its switch can still be turned on, because a new list can
  name its version. A moving alias such as `default` or `opus` can never be followed.
- **AC-FOLLOW-001.4:** Turning on the switch for a profile with Require exact model
  first warns that a new version can stop its sessions from starting on an executor
  that does not offer it.

### REQ-FOLLOW-002: Override the Start model

- **AC-FOLLOW-002.1:** When a profile's switch is on and its known list has a
  higher version of the Start model's family, the plugin changes the Start model to
  it. Sessions created after that change use it.
- **AC-FOLLOW-002.2:** The plugin checks when a session of the profile reports its
  list, when the switch is turned on, shortly after the plugin starts and then every
  hour. It decides from a fresh read of the profile's models. After a session's report
  it reads them only if the report has a higher version.
- **AC-FOLLOW-002.3:** The plugin never selects a lower version, another family or
  another provider, and changes no other setting.
- **AC-FOLLOW-002.4:** The page shows the last change that Kandev confirmed and the
  plugin could record, with both models and the time.
- **AC-FOLLOW-002.5:** A profile that never ran a session moves when its switch is
  turned on, and its first session after that change uses the new model.
- **AC-FOLLOW-002.6:** A profile with Require exact model moves even if its agent no
  longer offers the old version and its sessions cannot start.
- **AC-FOLLOW-002.7:** The plugin reads models only for profiles whose switch is on.

### REQ-FOLLOW-003: The switch decides

- **AC-FOLLOW-003.1:** When the user picks another family in Kandev while the switch
  is on, the plugin follows that family.
- **AC-FOLLOW-003.2:** When the user picks an older version of the family while the
  switch is on, the plugin moves the profile up again at the next check. To keep an
  older version, the user turns the switch off.
- **AC-FOLLOW-003.3:** When the switch is off, the plugin starts no change of the
  profile. A change already sent to Kandev when the user turns it off can still finish,
  and the page then shows it.
- **AC-FOLLOW-003.4:** A model that the user saves while a change is under way is never
  overwritten by that change. The plugin decides again from the user's model, so
  003.1 and 003.2 apply to it at once.

### REQ-FOLLOW-004: Failures change nothing

- **AC-FOLLOW-004.1:** When Kandev refuses a change, or the plugin fails before it sends
  one, the profile keeps its model, the page shows the reason, and the next check tries
  again. A failed model read is such a failure.
  If a change was sent and fails in any other way, or the plugin cannot record it, the
  profile may have moved. The page then says that the change is not confirmed, and
  shows the profile's model as it is now.
- **AC-FOLLOW-004.2:** The page shows Kandev's own explanation only for a refusal. Other
  failures have a fixed text, because their details can contain paths.

### REQ-FOLLOW-005: Nothing depends on the plugin

- **AC-FOLLOW-005.1:** Profiles only hold concrete model IDs. When the plugin is
  disabled, crashes or is uninstalled, every profile and session keeps its model.
- **AC-FOLLOW-005.2:** On a Kandev without the model read, the plugin changes a profile
  only after a session's report or after the switch is turned on, with the known list.
  It shows no error for the missing read.

## Known limits

- A new version is noticed within about an hour, or earlier when a session reports it.
  A session that starts before that uses the old version.
- Kandev reads a profile's models on its own host, without a signed-in user. A profile
  whose secrets need a user or a workspace is not moved, as in the first version. The
  row shows that its models could not be read.
- On a Kandev without the model read, a new version is noticed only when a session of
  that profile reports it, and a profile that cannot start is never moved. Versions that
  are only in a display name come from the last report. If the user changed the profile's
  account since then, and the new account uses the same ID for another version, the
  profile can move to an older one. Versions 0.1.0 and 0.1.1 do the same.
- A Start model whose ID has no version is followed only if a model list had its display
  name with a version. If the agent drops that model later, the known names count.
- The name in the current list counts, also if an earlier list had another name for the
  same ID. If a provider shortens a name and drops the version or the tier from it, the
  plugin can make a wrong move.
- When a list has no display names, a model whose ID has no version is not moved until a
  list with names arrives.
- When a version is only in a display name, the plugin compares the names it has just
  read. If the user changes the profile's account but not its model between that read and
  the change, and the new account uses the same ID for another version, the profile can
  move to an older one.
- If the plugin never saw a model's display name, only the ID counts. An ID that leaves
  out a part of the version or the tier can then lead to a wrong move. The known cases
  are DeepSeek V4 Flash at one provider and Kimi K3 on Amazon Bedrock. Refusing every ID
  that could be incomplete would stop about one in five moves.
- The plugin knows only the version numbers, not the release dates. If a provider
  numbers its releases out of order, the plugin can pick an older one. Grok 4.20 is the
  one known case, and the plugin handles it.
- Running and resumed sessions keep their model.
- Workflow rules that name a model do not follow. A workflow step can select a
  followed profile instead.

## Out of scope

- Alias entries in model pickers.
- The fallback model, workspace-owned Office profiles and dynamic profiles.
- "Best model" choices across families or providers.
- Moving a profile to an older version after a provider withdraws one. Kandev's
  fallback settings handle that.
