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
- **Reported list:** the models that the latest session of a profile reported when it
  started, resumed or changed its list.

## Requirements

### REQ-FOLLOW-001: One switch per profile

- **AC-FOLLOW-001.1:** The plugin's settings page lists every instance-wide profile
  that runs one concrete agent, with its Start model and a switch. Switches are off
  by default, and only an administrator can change them.
- **AC-FOLLOW-001.2:** Each row shows the family as `<name>-latest` and, in smaller
  muted text, the newest version in the reported list and the time of that report.
  Desktop and phone show the same information and controls.
- **AC-FOLLOW-001.3:** A row without a reported list says that a session must run
  first. A Start model without a recognized version says that it cannot be followed.
- **AC-FOLLOW-001.4:** Turning on the switch for a profile with Require exact model
  first warns that a new version can stop its sessions from starting on an executor
  that does not offer it.

### REQ-FOLLOW-002: Override the Start model

- **AC-FOLLOW-002.1:** When a profile's switch is on and its reported list has a
  higher version of the Start model's family, the plugin changes the Start model to
  it. Sessions created after that change use it.
- **AC-FOLLOW-002.2:** The plugin checks when a session of the profile reports its
  list and when the switch is turned on.
- **AC-FOLLOW-002.3:** The plugin never selects a lower version, another family or
  another provider, and changes no other setting.
- **AC-FOLLOW-002.4:** The page shows the last change with both models and the time.

### REQ-FOLLOW-003: The switch decides

- **AC-FOLLOW-003.1:** When the user picks another family in Kandev while the switch
  is on, the plugin follows that family.
- **AC-FOLLOW-003.2:** When the user picks an older version of the family while the
  switch is on, the plugin moves the profile up again at the next check. To keep an
  older version, the user turns the switch off.
- **AC-FOLLOW-003.3:** When the switch is off, the plugin never changes the profile.
- **AC-FOLLOW-003.4:** A model that the user saves while a change is under way is never
  overwritten.

### REQ-FOLLOW-004: Failures change nothing

- **AC-FOLLOW-004.1:** When Kandev rejects a change or cannot be reached, the profile
  keeps its model, the page shows the reason, and the next check tries again.
- **AC-FOLLOW-004.2:** The page shows Kandev's own explanation only for a refusal. Other
  failures have a fixed text, because their details can contain paths.

### REQ-FOLLOW-005: Nothing depends on the plugin

- **AC-FOLLOW-005.1:** Profiles only hold concrete model IDs. When the plugin is
  disabled, crashes or is uninstalled, every profile and session keeps its model.

## Known limits of the first version

- A new version is noticed when a session of that profile reports it. That session
  still uses the old version, and the next new session uses the new one.
- The plugin knows only the version numbers, not the release dates. If a provider
  numbers its releases out of order, the plugin can pick an older one. Grok 4.20 is the
  one known case, and the plugin handles it.
- If the last report no longer contains the Start model, the plugin knows only its ID.
  A tier that only the model's name showed, such as Pro, is then unknown.
- Running and resumed sessions keep their model.
- Workflow rules that name a model do not follow. A workflow step can select a
  followed profile instead.

## Out of scope

- Alias entries in model pickers.
- The fallback model, workspace-owned Office profiles and dynamic profiles.
- "Best model" choices across families or providers.
- Moving a profile to an older version after a provider withdraws one. Kandev's
  fallback settings handle that.
