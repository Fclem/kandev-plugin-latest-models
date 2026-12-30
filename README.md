# Latest Models

A Kandev plugin with one switch per agent profile. While a switch is on, the plugin
changes the profile's Start model to the newest version of its model, for example
from Opus 5.5 to Opus 5.6.

**This version is not released yet.** It needs the plugin API call
`ListAgentProfileModels`, which no Kandev release has. Version 0.1.0 works on Kandev 0.112.0.

Needs Kandev 0.112.0 or newer, on Linux or macOS (x64, arm64) or Windows (x64).

## Install

You need to be a Kandev administrator. Use one of these ways:

- **Catalog:** open **Settings > Plugins > Browse** and look for "Latest Models". It is
  there once the Kandev maintainers have listed it.
- **URL:** open **Settings > Plugins**, select **Install plugin** and enter the address of
  the `.tar.gz` file from the [latest release](https://github.com/Fclem/kandev-plugin-latest-models/releases/latest).
- **File:** download that file and select it under **Install plugin > Upload file**.

Kandev checks the files in the package before it installs them. To check the download
yourself, put `checksums.txt` from the same release next to it:

```sh
sha256sum -c --ignore-missing checksums.txt    # Linux
shasum -a 256 -c --ignore-missing checksums.txt    # macOS
```

`--ignore-missing` is needed because the list also names the files inside the package.

## Set up

There are no other settings than the switches, and all of them are off at first.

1. Open **Settings > Plugins > Latest Models**. It lists the agent profiles that belong to
   the whole instance. Dynamic profiles and profiles of one workspace are not included.
2. Turn on the switch of each profile that should follow its model. A profile with
   **Require exact model** asks for confirmation first.
3. The plugin looks for the available models at once. You do not need to start a session.

To check that it works, open the page again. The row now shows the newest version and when
it was seen. After a change it also shows "Changed from ... to ...". A change that Kandev
refused is shown in red with the reason.

## What to expect

- The plugin looks for a new version when you turn the switch on, about once an hour,
  and when a session of the profile reports one. A profile that never ran moves too.
- To look, Kandev starts the profile's agent for a moment, without a prompt. This
  happens only for profiles whose switch is on.
- A session that starts before the new version is noticed uses the old one.
- If you pick another model in Kandev, the plugin follows that one. If you pick an
  older version, it is moved up again. Turn the switch off to stay on it.
- Before a change, Kandev checks that the profile offers the new model. For that it can
  start the agent once more.
- If Kandev's answer to a change is lost, the page says that the change is not confirmed
  and shows the model that is saved.
- A new version can have another price, context size or options. The page shows the
  last change.

## Limits

- Kandev reuses a model list for up to five minutes, so a brand-new version can be missed
  at first. A later check finds it.
- Kandev cannot read the models of a profile whose secrets need a signed-in user or a
  workspace. The page says so, and the profile keeps its model.
- **Require exact model:** such a profile moves even if its agent no longer offers the old
  version.
- Executors can offer different models. Where the new version is missing, a session uses
  its fallback model, and a profile with **Require exact model** does not start.
- Running and resumed sessions keep their model. So do fallback models and workflow
  rules that name a model.
- The profile's name does not change. "Opus 5.5" can run Opus 5.6.
- The page is in English only.
- Tested on Linux with a simulated agent. The macOS and Windows builds have not been run.

## Which models belong together

Two models belong together when only the version differs. Provider, size, tier,
`preview`, `free`, effort and `[1m]` must be the same. A model without a recognizable
version in its ID or name, or named `latest`, `default` or `auto`, cannot be followed.
Neither can Claude's own aliases `opus`, `sonnet`, `haiku` and `fable`. An ID such as
`gpt-56-luna` can be followed only if its name shows that 56 means 5.6. The rules are in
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

These permissions limit what a plugin can ask Kandev for. They are not a sandbox: like
every Kandev plugin, it runs as a program with the rights of the Kandev server.

## Disable or uninstall

Both are in **Settings > Plugins**. Profiles keep the model they have now, and sessions
start as before. To go back to an older version, change the profile's model by hand.

- **Disable** stops all changes and keeps your switches. After you enable the plugin
  again, it checks the profiles after about a minute.
- **Uninstall** also deletes the switches, the reported models and the last changes.

## Development

Needs Go 1.26 and Node 22.12 or newer.

```sh
npm ci --ignore-scripts
make check-format vet test
make verify-package-host KANDEV_TOOLING=/path/to/kandev/apps/backend
```

`third_party/pluginsdk` is an unreleased SDK with both new calls. The published SDK 0.12.0
has only `ReplaceAgentProfileModel`. When a published SDK has both, remove `third_party/`
and the `replace` in `go.mod`, and update the versions as follows.

To use a newer SDK, set its version in `go.mod`, in `package.json` and in the Makefile's
`sdk-check`. Set `min_kandev_version`, and set `.kandev-tooling-ref` to the commit of that
Kandev release. Then run `make sdk-check` and `make verify-package`. Both fail until
`third_party/` is gone.

To release, run the `release` workflow on `main`. It raises the version, tags it and
publishes the package. Pushing a tag such as `v0.1.0` publishes that version as it is, if
it matches `manifest.yaml`.

## License

MIT, see [LICENSE](LICENSE).
