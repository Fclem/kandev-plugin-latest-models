import assert from "node:assert/strict";
import { test, mock } from "node:test";
import React from "react";
import TestRenderer, { act } from "react-test-renderer";

globalThis.IS_REACT_ACT_ENVIRONMENT = true;
let plugin;
globalThis.window = { registerKandevPlugin: (_id, definition) => (plugin = definition) };
await import("../ui/bundle.js");

const profile = {
  id: "p", agent: "OMP", name: "Main", model: { id: "a/opus-5-5", name: "Opus 5.5" }, family: "Opus",
  latest: { id: "a/opus-5-6", name: "Opus 5.6" }, seen_at: "t", on: false, can_follow: true, checking: false, require_exact: false,
};

// deferred is an answer that a test gives later.
function deferred() {
  let resolve, reject;
  const promise = new Promise((ok, fail) => ([resolve, reject] = [ok, fail]));
  return { promise, resolve, reject };
}

// mount renders the card over an action handler and returns what it shows.
async function mount(handler) {
  const calls = [];
  let messages;
  let Card;
  const t = (key, { values = {} } = {}) => {
    assert.ok(key in messages, `missing message ${key}`);
    return messages[key].replace(/{{(\w+)}}/g, (_, name) => {
      assert.ok(name in values, `missing value ${name} for ${key}`);
      return values[name];
    });
  };
  const pass = (name) => (props) => React.createElement(name, props, props.children);
  const ui = Object.fromEntries(
    ["Button", "Switch", "Spinner", "DialogContent", "DialogHeader", "DialogTitle", "DialogDescription", "DialogFooter"].map(
      (name) => [name, pass(name)],
    ),
  );
  ui.SettingsSection = (props) => React.createElement("section", null, props.children);
  ui.SettingsRow = (props) => React.createElement("row", null, props.label, props.description, props.control);
  ui.Dialog = (props) => (props.open ? React.createElement("dialog", null, props.children) : null);
  plugin.initialize(
    {
      registerTranslations: (catalogs) => (messages = catalogs.en),
      registerComponent: (slot, component) => {
        assert.equal(slot, "plugin-settings");
        Card = component;
      },
    },
    {
      React, jsx: React.createElement, ui,
      utils: { formatRelativeTime: () => "just now" },
      i18n: { useTranslation: () => ({ t }) },
      context: { getActiveWorkspaceId: () => undefined, getWorkspaceIds: () => ["w"] },
      api: {
        invokeAction: async (key, input) => {
          assert.equal(input.workspaceId, "w");
          calls.push([key, input.body]);
          return handler(key, input.body, calls.length);
        },
      },
    },
  );
  let root;
  await act(async () => (root = TestRenderer.create(React.createElement(Card))));
  const find = (type, text) =>
    root.root.findAll((n) => n.type === type && (!text || JSON.stringify(n.props.children ?? "").includes(text)));
  return {
    calls, root, find,
    text: () => JSON.stringify(root.toJSON()),
    toggle: (on) => act(async () => find("Switch")[0].props.onCheckedChange(on)),
    click: (text) => act(async () => find("Button", text)[0].props.onClick()),
  };
}

test("a switch saves and shows the change", async () => {
  const card = await mount((key) => ({
    profiles: [key === "follow.set" ? { ...profile, on: true, model: profile.latest, change: { from: "a/opus-5-5", to: "a/opus-5-6", at: "t" } } : profile],
  }));
  assert.match(card.text(), /Opus-latest.*Opus 5\.6, seen just now.*Now: a\/opus-5-5/, "the saved ID, because the name can come from an old list");
  await card.toggle(true);
  assert.deepEqual(card.calls[1], ["follow.set", { profile_id: "p", on: true }]);
  assert.equal(card.find("Switch")[0].props.checked, true);
  assert.match(card.text(), /Changed from a\/opus-5-5 to a\/opus-5-6/);
  assert.match(card.text(), /Now: a\/opus-5-6/, "also when it is the newest version");
});

test("an exact model needs confirmation only to turn on", async () => {
  const exact = { ...profile, require_exact: true };
  const card = await mount((key, body) => ({ profiles: [{ ...exact, on: body.on ?? false }] }));
  await card.toggle(true);
  await card.click("Cancel");
  assert.equal(card.calls.length, 1);
  assert.equal(card.find("dialog").length, 0);
  await card.toggle(true);
  await card.click("Turn on");
  assert.deepEqual(card.calls[1][1], { profile_id: "p", on: true, exact_confirmed: true });
  await card.toggle(false);
  assert.deepEqual(card.calls[2][1], { profile_id: "p", on: false });
});

test("the plugin asks for the confirmation that an outdated card did not", async () => {
  const exact = { ...profile, require_exact: true };
  const card = await mount((key, body) => {
    if (key === "follow.list") return { profiles: [profile] };
    return body.exact_confirmed ? { profiles: [{ ...exact, on: true }] } : { profiles: [exact], refused: "confirm_exact" };
  });
  await card.toggle(true);
  assert.equal(card.find("Switch")[0].props.checked, false);
  await card.click("Turn on");
  assert.deepEqual(card.calls[2][1], { profile_id: "p", on: true, exact_confirmed: true });
  assert.equal(card.find("Switch")[0].props.checked, true);
});

test("the plugin decides which switches can be turned on", async () => {
  const none = { ...profile, family: undefined, latest: undefined, model: { id: "a/flash", name: "" } };
  const alias = { ...none, model: { id: "sonnet", name: "Sonnet 5.6" }, can_follow: false };
  const card = await mount(() => ({
    profiles: [none, { ...none, id: "q", on: true }, alias, { ...alias, id: "r", on: true }],
  }));
  assert.deepEqual(card.find("Switch").map((s) => s.props.disabled), [false, false, true, false]);
  assert.equal(card.text().match(/Turn this on to look for it/g)?.length, 1, "only for the one that can be turned on");
  assert.equal(card.text().match(/cannot be followed/g).length, 3);
  const moving = await mount(() => ({ profiles: [alias] }));
  assert.match(moving.text(), /"sonnet"/);
  assert.doesNotMatch(moving.text(), /Sonnet 5\.6/, "the name can come from an old list");
});

test("a start model that became an alias is refused and shown", async () => {
  const card = await mount((key) =>
    key === "follow.list"
      ? { profiles: [profile] }
      : {
          profiles: [{ ...profile, family: undefined, latest: undefined, can_follow: false, model: { id: "opus", name: "" } }],
          refused: "moving_model",
        },
  );
  await card.toggle(true);
  assert.equal(card.find("Switch")[0].props.disabled, true);
  assert.match(card.text(), /cannot be followed/);
});

test("a list without the family does not name a session as its source", async () => {
  const card = await mount(() => ({ profiles: [{ ...profile, latest: undefined }, { ...profile, id: "q", latest: undefined, seen_at: "" }] }));
  assert.match(card.text(), /The last model list has no model of this family/);
  assert.match(card.text(), /No models seen yet\. Turn this on or start a session to find them/);
});

test("every failure code has a message", async () => {
  for (const code of ["refused", "unavailable", "denied", "unsupported", "failed", "unconfirmed"]) {
    const card = await mount(() => ({ profiles: [{ ...profile, on: true, failure: { code, message: "Why." } }] }));
    if (code === "unconfirmed") {
      assert.match(card.text(), /not confirmed/);
      assert.doesNotMatch(card.text(), /Not changed/);
    } else {
      assert.match(card.text(), /Not changed/);
      assert.doesNotMatch(card.text(), /next session/);
    }
  }
});

test("a load error can be retried", async () => {
  const card = await mount((_key, _body, call) => {
    if (call === 1) throw new Error("503");
    return { profiles: [] };
  });
  assert.match(card.text(), /could not be loaded/);
  await card.click("Try again");
  assert.match(card.text(), /no agent profiles/);
  assert.doesNotMatch(card.text(), /could not be loaded/);
});

test("polls only while a check runs and stops on unmount", async (t) => {
  mock.timers.enable({ apis: ["setTimeout"] });
  t.after(() => mock.timers.reset());
  const card = await mount((_key, _body, call) => ({ profiles: [{ ...profile, on: true, checking: call < 3 }] }));
  await act(async () => mock.timers.tick(2000));
  await act(async () => mock.timers.tick(2000));
  assert.equal(card.calls.length, 3);
  await act(async () => mock.timers.tick(10000));
  assert.equal(card.calls.length, 3);

  const running = await mount(() => ({ profiles: [{ ...profile, checking: true }] }));
  await act(async () => running.root.unmount());
  mock.timers.tick(10000);
  assert.equal(running.calls.length, 1);
});

for (const outcome of ["answers", "fails"]) {
  test(`a list request that ${outcome} after a switch change cannot undo it`, async (t) => {
    mock.timers.enable({ apis: ["setTimeout"] });
    t.after(() => mock.timers.reset());
    const poll = deferred();
    const checking = { ...profile, on: true, checking: true };
    const card = await mount((key, _body, call) => {
      if (key === "follow.set") return { profiles: [{ ...checking, on: false }] };
      if (call === 2) return poll.promise;
      return { profiles: [checking] };
    });
    await act(async () => mock.timers.tick(2000));
    await card.toggle(false);
    await act(async () => (outcome === "answers" ? poll.resolve({ profiles: [{ ...profile, on: true }] }) : poll.reject(new Error("503"))));
    assert.equal(card.find("Switch")[0].props.checked, false);
    assert.equal(card.find("Button", "Try again").length, 0);
    assert.match(card.text(), /Checking/);
    await act(async () => mock.timers.tick(2000));
    assert.equal(card.calls.length, 4, "the card still polls");
  });
}

test("retry waits for a switch change", async (t) => {
  mock.timers.enable({ apis: ["setTimeout"] });
  t.after(() => mock.timers.reset());
  const change = deferred();
  const card = await mount((key, _body, call) => {
    if (key === "follow.set") return change.promise;
    if (call === 2) throw new Error("503");
    return { profiles: [{ ...profile, checking: true }] };
  });
  await act(async () => mock.timers.tick(2000));
  assert.equal(card.find("Button", "Try again")[0].props.disabled, false);
  await card.toggle(true);
  assert.equal(card.find("Button", "Try again")[0].props.disabled, true);
  assert.equal(card.find("Switch")[0].props.disabled, true);
  await act(async () => mock.timers.tick(10000));
  assert.equal(card.calls.length, 3, "no list request while the change is saved");
  await act(async () => change.resolve({ profiles: [{ ...profile, on: true }] }));
  assert.equal(card.find("Switch")[0].props.checked, true);
  assert.equal(card.find("Button", "Try again").length, 0);
});

test("a switch change that returns an error is loaded, not repeated", async (t) => {
  mock.timers.enable({ apis: ["setTimeout"] });
  t.after(() => mock.timers.reset());
  for (const on of [true, false]) {
    // Kandev saved it. Its check still runs in the next answer.
    const card = await mount((key, _body, call) => {
      if (key === "follow.set") throw new Error("503");
      return { profiles: [{ ...profile, on: call === 1 ? !on : on, checking: call === 3 }] };
    });
    await card.toggle(on);
    assert.equal(card.find("Switch")[0].props.checked, on);
    assert.match(card.text(), /Checking/);
    assert.doesNotMatch(card.text(), /could not be changed/);
    await act(async () => mock.timers.tick(2000));
    assert.doesNotMatch(card.text(), /Checking/);
    assert.deepEqual(card.calls.map(([key]) => key), ["follow.list", "follow.set", "follow.list", "follow.list"]);
  }
});

test("a change that is still being saved ends without another action", async (t) => {
  mock.timers.enable({ apis: ["setTimeout"] });
  t.after(() => mock.timers.reset());
  const card = await mount((key, _body, call) => {
    if (key === "follow.set") throw new Error("timeout");
    return { profiles: [call < 4 ? { ...profile, checking: call === 3 } : { ...profile, on: true, model: profile.latest }] };
  });
  await card.toggle(true);
  assert.match(card.text(), /Checking/);
  await act(async () => mock.timers.tick(2000));
  assert.equal(card.find("Switch")[0].props.checked, true);
  assert.doesNotMatch(card.text(), /could not be changed/);
});

test("an error stays while the switch is not as asked", async () => {
  let works = false;
  const card = await mount((key, body) => {
    if (key === "follow.set" && !works) throw new Error("503");
    return { profiles: [{ ...profile, on: body.on ?? false }] };
  });
  await card.toggle(true);
  assert.match(card.text(), /The switch could not be changed/);
  assert.equal(card.find("Switch")[0].props.disabled, false);
  works = true;
  await card.toggle(true);
  assert.equal(card.find("Switch")[0].props.checked, true);
  assert.doesNotMatch(card.text(), /could not be changed/);
});

test("switches stay disabled until the rows after a failed change are loaded", async () => {
  const card = await mount((_key, _body, call) => {
    if (call === 2 || call === 3) throw new Error("503");
    return { profiles: [{ ...profile, on: call > 3 }] };
  });
  await card.toggle(true);
  assert.equal(card.find("Switch")[0].props.disabled, true);
  await card.click("Try again");
  assert.equal(card.find("Switch")[0].props.disabled, false);
  assert.equal(card.find("Switch")[0].props.checked, true);
  assert.equal(card.find("div").filter((n) => n.props.role === "alert").length, 0);
});
