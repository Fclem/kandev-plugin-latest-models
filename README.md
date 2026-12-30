# Latest Models

A Kandev plugin with one switch per agent profile. While a switch is on, the plugin
changes the profile's Start model to the newest version of its model, for example
from Opus 5.5 to Opus 5.6.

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
3. Start a new session with that profile. The plugin learns the available models from it.

To check that it works, open the page again. The row now shows the newest version and when
it was seen. After a change it also shows "Changed from ... to ...". A change that Kandev
refused is shown in red with the reason.

## What to expect

- A new version is noticed when a session of that profile reports it. That session
  still uses the old version. The next new session uses the new one.
- If you pick another model in Kandev, the plugin follows that one. If you pick an
  older version, it is moved up again. Turn the switch off to stay on it.
- Before a change, Kandev checks that the profile offers the new model. For that it can
  start the agent for a moment, without a prompt.
- A new version can have another price, context size or options. The page shows the
  last change.

## Limits

- A profile without a new session does not move.
- Kandev can refuse a version that appeared less than a minute ago. The page shows that,
  and a later session of the profile moves it up.
- **Require exact model:** if the agent stops offering the old version, such a profile
  cannot start a session, so it never reports the new version. Change its model once by
  hand.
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
version, or named `latest`, `default` or `auto`, cannot be followed. An ID such as
`gpt-56-luna` can be followed only if its name shows that 56 means 5.6. The rules are in
`server/internal/family`, with a table of examples in its test.

## Permissions

| Manifest entry | Reason |
| --- | --- |
| `api_write: agent_profiles` | Changes the Start model of switched-on profiles. Nothing else is written |
| `api_read: agent_profiles` | Lists profiles with their model |
| Two session events | Tell which models a profile's sessions offer |
| `state` | Stores switches, reported models and the last change |

Kandev itself checks that the profile offers the new model and that nobody changed the
model in between. The plugin has no token and makes no network calls.

These permissions limit what a plugin can ask Kandev for. They are not a sandbox: like
every Kandev plugin, it runs as a program with the rights of the Kandev server.

## Disable or uninstall

Both are in **Settings > Plugins**. Profiles keep the model they have now, and sessions
start as before. To go back to an older version, change the profile's model by hand.

- **Disable** stops all changes and keeps your switches. After you enable the plugin
  again, the next new session of a profile continues where it stopped.
- **Uninstall** also deletes the switches, the reported models and the last changes.

## Development

Needs Go 1.26 and Node 22.12 or newer.

```sh
npm ci --ignore-scripts
make check-format vet test
make verify-package-host KANDEV_TOOLING=/path/to/kandev/apps/backend
```

To use a newer SDK, set its version in `go.mod`, in `package.json` and in the Makefile's
`sdk-check`. Set `min_kandev_version`, and set `.kandev-tooling-ref` to the commit of that
Kandev release. Then run `make sdk-check` and `make verify-package`.

To release, run the `release` workflow on `main`. It raises the version, tags it and
publishes the package. Pushing a tag such as `v0.1.0` publishes that version as it is, if
it matches `manifest.yaml`.

## License

MIT, see [LICENSE](LICENSE).
