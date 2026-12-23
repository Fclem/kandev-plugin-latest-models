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
  latest: { id: "a/opus-5-6", name: "Opus 5.6" }, seen_at: "t", on: false, checking: false, require_exact: false,
};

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
  assert.match(card.text(), /Opus-latest.*Opus 5\.6, seen just now.*Now: Opus 5\.5/);
  await card.toggle(true);
  assert.deepEqual(card.calls[1], ["follow.set", { profile_id: "p", on: true }]);
  assert.equal(card.find("Switch")[0].props.checked, true);
  assert.match(card.text(), /Changed from a\/opus-5-5 to a\/opus-5-6/);
  assert.doesNotMatch(card.text(), /Now:/);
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
  assert.deepEqual(card.calls[1][1], { profile_id: "p", on: true });
  await card.toggle(false);
  assert.deepEqual(card.calls[2][1], { profile_id: "p", on: false });
});

test("a model without a version can be switched off but not on", async () => {
  const none = { ...profile, family: undefined, latest: undefined, model: { id: "default", name: "" } };
  const card = await mount(() => ({ profiles: [none, { ...none, id: "q", on: true }] }));
  assert.deepEqual(card.find("Switch").map((s) => s.props.disabled), [true, false]);
  assert.match(card.text(), /cannot be followed/);
});

test("every failure code has a message", async () => {
  for (const code of ["refused", "unavailable", "denied", "unsupported", "failed"]) {
    const card = await mount(() => ({ profiles: [{ ...profile, on: true, failure: { code, message: "Why." } }] }));
    assert.match(card.text(), /Not changed/);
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
