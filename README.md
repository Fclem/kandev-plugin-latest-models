# Latest Models

A Kandev plugin with one switch per agent profile. While a switch is on, the plugin
changes the profile's Start model to the newest version of its model, for example
from Opus 5.5 to Opus 5.6.

**Not installable on a released Kandev yet.** It needs the plugin API calls
`ReplaceAgentProfileModel` and `ListAgentProfileModels`, which are still being added to
Kandev.

## What to expect

Open **Settings > Plugins > Latest Models** as an administrator.

- The plugin looks for a new version when you turn the switch on, about once an hour,
  and when a session of the profile reports one. A profile that never ran moves too.
- To look, Kandev starts the profile's agent for a moment, without a prompt. This
  happens only for profiles whose switch is on.
- A session that starts before the new version is noticed uses the old one.
- **Require exact model:** such a profile moves even if its agent no longer offers the
  old version. An executor that does not offer the new one yet cannot start its sessions,
  so the plugin asks before you turn this on.
- Kandev cannot read the models of a profile whose secrets need a signed-in user or a
  workspace. The page says so, and the profile keeps its model.
- If Kandev's answer to a change is lost, the page says that the change is not confirmed
  and shows the model that is saved.
- Running and resumed sessions keep their model. So do fallback models and workflow
  rules that name a model.
- If you pick another model in Kandev, the plugin follows that one. If you pick an
  older version, it is moved up again. Turn the switch off to stay on it.
- The profile's name does not change. "Opus 5.5" can run Opus 5.6.
- A new version can have another price, context size or options. The page shows the
  last change.
- If you disable or remove the plugin, profiles keep the model they have.

## Which models belong together

Two models belong together when only the version differs. Provider, size, tier,
`preview`, `free`, effort and `[1m]` must be the same. A model without a recognizable
version in its ID or name, or named `latest`, `default` or `auto`, cannot be followed.
Neither can Claude's own aliases `opus`, `sonnet`, `haiku` and `fable`. The rules are in
`server/internal/family`, with a table of examples in its test.

## Permissions

| Manifest entry | Reason |
| --- | --- |
| `api_write: agent_profiles` | Changes the Start model of switched-on profiles. Nothing else is written |
| `api_read: agent_profiles` | Lists profiles with their model, and the models that switched-on profiles offer |
| Two session events | Tell which models a profile's sessions offer |
| `state` | Stores switches, model lists and the last change |

Kandev itself checks that the profile offers the new model and that nobody changed the
model in between. The plugin has no token and makes no network calls.

## Development

Needs Go 1.26 and Node 22.12 or newer.

```sh
npm ci --ignore-scripts
make check-format vet test
make verify-package-host KANDEV_TOOLING=/path/to/kandev/apps/backend
```

`third_party/pluginsdk` is the unreleased SDK 0.12.0 with both new calls. When a published
SDK has them:

1. Remove `third_party/` and the `replace` in `go.mod`, and require that version.
2. Use the same version of `@kdlbs/plugin-sdk`, and set `min_kandev_version`.
3. Set the same version in the Makefile's `sdk-check`, and set `.kandev-tooling-ref` to
   the commit of that Kandev release.
4. Remove the "Not installable" note above.
5. Run `make sdk-check` and `make verify-package`. Both fail until then.

For the first release, push the tag `v0.1.0`. The manual release workflow always raises
the version, so it would skip 0.1.0. Use it for later releases. The model read comes
after 0.1.0, so its release is the next minor version.
