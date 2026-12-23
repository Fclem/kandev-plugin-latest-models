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
  notSeen: "No models seen yet. Start a session with this profile first.",
  noVersion: "This model has no version in its name, so it cannot be followed.",
  notOffered: "The last session did not offer this model.",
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
  failure_unavailable: "Not changed: Kandev could not check this profile's models. The next session tries again.",
  failure_denied: "Not changed: this plugin is not allowed to change agent profiles.",
  failure_unsupported: "Not changed: this Kandev version does not let plugins change a profile's model.",
  failure_failed: "Not changed because of an unexpected error. The next session tries again.",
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
        add("current", muted, t("current", { model: modelName(row.model) }));
      }
    } else {
      add("current", undefined, row.model.id ? modelName(row.model) : t("noModel"));
      add("reason", muted, t("noVersion"));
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
    const [error, setError] = React.useState(null);
    const [saving, setSaving] = React.useState(null);
    const [confirming, setConfirming] = React.useState(null);
    const [attempt, setAttempt] = React.useState(0);
    const lifetime = React.useRef(null);

    async function call(key, body, failed) {
      const signal = lifetime.current.signal;
      const workspaceId = host.context.getActiveWorkspaceId() || host.context.getWorkspaceIds()[0];
      try {
        const result = await host.api.invokeAction(key, { workspaceId, body }, { signal });
        if (signal.aborted) return;
        setRows(result.profiles);
        setError(null);
      } catch {
        if (!signal.aborted) setError(failed);
      }
    }

    React.useEffect(() => {
      const controller = new AbortController();
      lifetime.current = controller;
      void call("follow.list", {}, "loadFailed");
      return () => controller.abort();
    }, [attempt]);

    // Only a running check changes the rows without the user, so only that is polled.
    const checking = rows !== null && rows.some((row) => row.checking);
    React.useEffect(() => {
      if (!checking || saving) return undefined;
      const timer = setTimeout(() => void call("follow.list", {}, "loadFailed"), POLL_MS);
      return () => clearTimeout(timer);
    }, [rows, checking, saving]);

    async function setSwitch(row, on) {
      setSaving(row.id);
      await call("follow.set", { profile_id: row.id, on }, "setFailed");
      if (!lifetime.current.signal.aborted) setSaving(null);
    }

    function onToggle(row, on) {
      if (on && row.require_exact) setConfirming(row);
      else void setSwitch(row, on);
    }

    function content() {
      if (rows === null) return error ? null : h(ui.Spinner, { className: "my-4" });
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
            disabled: saving !== null || (!row.on && !row.family),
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
          h(ui.Button, { type: "button", variant: "outline", size: "sm", onClick: () => setAttempt(attempt + 1) }, t("retry")),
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
                  void setSwitch(row, true);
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
