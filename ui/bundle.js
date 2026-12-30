// Settings card of the Latest Models plugin. Kandev serves this file as it is:
// there is no build step, and React and all components come from `host`.

const PLUGIN_ID = "kandev-plugin-latest-models";
const POLL_MS = 2000;

const EN = {
  title: "Profiles on the latest model",
  description:
    "While a switch is on, this plugin changes the profile's Start model to the newest version of its model. New sessions use it. Running and resumed sessions keep their model.",
  family: "{{family}}-latest",
  latestSeen: "{{model}}, seen {{time}}",
  notSeen: "No models seen yet. Turn this on or start a session to find them.",
  noVersion: "This model has no version in its name, so it cannot be followed.",
  findVersion: "This model has no version in its name. Turn this on to look for it.",
  notOffered: "The last model list has no model of this family.",
  current: "Now: {{model}}",
  noModel: "No Start model",
  checking: "Checking",
  changed: "Changed from {{from}} to {{to}}, {{time}}",
  exact: "Require exact model is on",
  switchLabel: "Keep {{profile}} on the latest model",
  empty: "There are no agent profiles to follow.",
  loadFailed: "The profiles could not be loaded.",
  setFailed: "The switch could not be changed.",
  retry: "Try again",
  failure_refused: "Not changed. {{message}}",
  failure_unavailable: "Not changed: Kandev could not check this profile's models. The next check tries again.",
  failure_denied: "Not changed: this plugin is not allowed to read or change agent profiles.",
  failure_unsupported: "Not changed: this Kandev version does not let plugins change a profile's model.",
  failure_failed: "Not changed because of an unexpected error. The next check tries again.",
  failure_unconfirmed: "A change was sent to Kandev but is not confirmed. The Start model shown here is the one saved now.",
  confirmTitle: "Follow a profile that requires an exact model?",
  confirmText:
    "{{profile}} has Require exact model on. If an executor does not offer the new version yet, its sessions will not start there.",
  cancel: "Cancel",
  confirm: "Turn on",
};

function modelName(model) {
  return model.name || model.id;
}

function makeCard(host) {
  const { React, jsx: h, ui, utils } = host;

  function useText() {
    const { t } = host.i18n.useTranslation();
    return (key, values) => t(key, values && { values });
  }

  function Description({ row, t }) {
    const muted = "text-muted-foreground text-xs";
    const lines = [];
    const add = (key, className, content) => lines.push(h("div", { key, className }, content));
    if (row.family) {
      add("family", undefined, t("family", { family: row.family }));
      if (row.latest) {
        const time = utils.formatRelativeTime(row.seen_at);
        add("latest", muted, t("latestSeen", { model: modelName(row.latest), time }));
      } else {
        add("latest", muted, t(row.seen_at ? "notOffered" : "notSeen"));
      }
      if (!row.latest || row.latest.id !== row.model.id) {
        // The saved ID: a name comes from the list, which can be older than the model.
        add("current", muted, t("current", { model: row.model.id }));
      }
    } else {
      add("current", undefined, row.model.id ? modelName(row.model) : t("noModel"));
      add("reason", muted, t(row.can_follow && !row.on ? "findVersion" : "noVersion"));
    }
    if (row.require_exact) add("exact", muted, t("exact"));
    if (row.change) {
      const { from, to, at } = row.change;
      add("change", muted, t("changed", { from, to, time: utils.formatRelativeTime(at) }));
    }
    if (row.checking) add("checking", muted, t("checking"));
    else if (row.failure) {
      const message = { message: row.failure.message };
      add("failure", "text-destructive text-xs", t(`failure_${row.failure.code}`, message));
    }
    return h("div", { className: "space-y-0.5 break-words" }, lines);
  }

  return function LatestModelsCard() {
    const t = useText();
    const [rows, setRows] = React.useState(null);
    const [loadFailed, setLoadFailed] = React.useState(false);
    const [saving, setSaving] = React.useState(null);
    const [confirming, setConfirming] = React.useState(null);
    // A switch change that returned an error may still have been saved. Until the
    // rows are loaded again, they can differ from the saved switches.
    const [failedChange, setFailedChange] = React.useState(null);
    const [stale, setStale] = React.useState(false);
    const lifetime = React.useRef(null);
    const latestRequest = React.useRef(0);

    // request returns null after an error, and undefined when a later request or
    // an unmounted card makes the answer meaningless.
    async function request(key, body) {
      const signal = lifetime.current.signal;
      const number = ++latestRequest.current;
      const workspaceId = host.context.getActiveWorkspaceId() || host.context.getWorkspaceIds()[0];
      let result = null;
      try {
        result = await host.api.invokeAction(key, { workspaceId, body }, { signal });
      } catch {
        // The caller decides what an error means for the card.
      }
      return signal.aborted || number !== latestRequest.current ? undefined : result;
    }

    function show(profiles) {
      setRows(profiles);
      setLoadFailed(false);
      setStale(false);
      setFailedChange((change) =>
        change && profiles.some((row) => row.id === change.id && row.on === change.on) ? null : change,
      );
    }

    async function load() {
      const result = await request("follow.list", {});
      if (result === null) setLoadFailed(true);
      else if (result) show(result.profiles);
    }

    React.useEffect(() => {
      const controller = new AbortController();
      lifetime.current = controller;
      void load();
      return () => controller.abort();
    }, []);

    // Only a running check changes the rows without the user, so only that is polled.
    const checking = rows !== null && rows.some((row) => row.checking);
    React.useEffect(() => {
      if (!checking || saving) return undefined;
      const timer = setTimeout(() => void load(), POLL_MS);
      return () => clearTimeout(timer);
    }, [rows, checking, saving]);

    async function setSwitch(row, on, exactConfirmed) {
      setSaving(row.id);
      setFailedChange(null);
      const body = { profile_id: row.id, on };
      if (exactConfirmed) body.exact_confirmed = true;
      const result = await request("follow.set", body);
      if (result === undefined) return;
      setSaving(null);
      if (result === null) {
        setFailedChange({ id: row.id, on });
        setStale(true);
        await load();
        return;
      }
      show(result.profiles);
      if (result.refused === "confirm_exact") setConfirming(row);
    }

    function onToggle(row, on) {
      if (on && row.require_exact) setConfirming(row);
      else void setSwitch(row, on, false);
    }

    // While the changed row is still being checked, its switch can still change.
    function errorKey() {
      if (loadFailed) return "loadFailed";
      if (!failedChange || stale) return null;
      const row = rows.find((candidate) => candidate.id === failedChange.id);
      return row && row.checking ? null : "setFailed";
    }
    const error = errorKey();

    function content() {
      if (rows === null) return loadFailed ? null : h(ui.Spinner, { className: "my-4" });
      if (rows.length === 0) return h("p", { className: "text-muted-foreground py-3 text-sm" }, t("empty"));
      return rows.map((row) =>
        h(ui.SettingsRow, {
          key: row.id,
          label: row.agent ? `${row.agent}: ${row.name}` : row.name,
          description: h(Description, { row, t }),
          controlId: `latest-models-${row.id}`,
          touchTarget: "switch",
          control: h(ui.Switch, {
            id: `latest-models-${row.id}`,
            "aria-label": t("switchLabel", { profile: row.name }),
            checked: row.on,
            disabled: saving !== null || stale || (!row.on && !row.can_follow),
            onCheckedChange: (on) => onToggle(row, on),
          }),
        }),
      );
    }

    return h(
      ui.SettingsSection,
      { title: t("title"), description: t("description") },
      error &&
        h(
          "div",
          { role: "alert", className: "text-destructive flex items-center gap-3 py-2 text-sm" },
          t(error),
          loadFailed &&
            h(
              ui.Button,
              { type: "button", variant: "outline", size: "sm", disabled: saving !== null, onClick: () => void load() },
              t("retry"),
            ),
        ),
      content(),
      h(
        ui.Dialog,
        { open: confirming !== null, onOpenChange: (open) => !open && setConfirming(null) },
        h(
          ui.DialogContent,
          null,
          h(
            ui.DialogHeader,
            null,
            h(ui.DialogTitle, null, t("confirmTitle")),
            h(ui.DialogDescription, null, confirming && t("confirmText", { profile: confirming.name })),
          ),
          h(
            ui.DialogFooter,
            null,
            h(ui.Button, { type: "button", variant: "outline", onClick: () => setConfirming(null) }, t("cancel")),
            h(
              ui.Button,
              {
                type: "button",
                onClick: () => {
                  const row = confirming;
                  setConfirming(null);
                  void setSwitch(row, true, true);
                },
              },
              t("confirm"),
            ),
          ),
        ),
      ),
    );
  };
}

window.registerKandevPlugin(PLUGIN_ID, {
  initialize(registry, host) {
    registry.registerTranslations({ en: EN });
    registry.registerComponent("plugin-settings", makeCard(host));
  },
});
