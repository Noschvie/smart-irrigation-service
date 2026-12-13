// SPDX-License-Identifier: AGPL-3.0-or-later
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

test('help shows the moisture topic only when enabled, including boosted navigation', async () => {
  let root = null;
  const events = {};
  const calls = [];
  let enabled = false;
  const context = {
    document: {
      querySelector: () => root,
      addEventListener: (name, fn) => { events[name] = fn; },
    },
    fetch: async url => {
      calls.push(url);
      return { ok: true, json: async () => ({ moistureEnabled: enabled }) };
    },
    console,
  };
  vm.runInNewContext(fs.readFileSync(require.resolve('../../internal/viewer/web/static/help'), 'utf8'), context);
  const topic = { hidden: true };
  root = { dataset: { base: '/irrigation' }, querySelector: () => topic };
  events['htmx:afterSwap']();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(topic.hidden, true);
  events['htmx:afterSwap']();
  assert.equal(calls.length, 1);
  enabled = true;
  root = { dataset: { base: '/irrigation' }, querySelector: () => topic };
  events['htmx:afterSwap']();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(topic.hidden, false);
  assert.deepEqual(calls, ['/irrigation/dashboard/weather-config', '/irrigation/dashboard/weather-config']);
});
