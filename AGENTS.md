# Plugin repository workflow

This repository owns only `kandev-plugin-latest-models`. For the workflow and contracts
read Kandev's `create-kandev-plugin` skill and `docs/public/plugins-authoring.md`.

- `server/internal/family`: pure rules for model families and versions. A false match
  changes a model without a visible failure, so add a table case before a rule.
- `server/internal/follow`: switches, model lists, the check and its hourly run. It stores no
  expected model: the switch and the profile's real Start model are the whole truth.
- `server/plugin.go`: events and actions. Checks run outside the event call, because
  Kandev can start an agent to read or confirm a model.
- `ui/bundle.js`: the settings card, without a build step.

Run `make check-format vet test` before every commit. Test the package on a disposable
Kandev, never on a personal instance. Do not publish, tag or submit to the marketplace
without an explicit instruction.
