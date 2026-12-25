// SPDX-License-Identifier: AGPL-3.0-or-later
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const { wallScheduleDays, wallNextSchedule, wallInstant, wallTimeZone, wallWeek, wallEmoji } = require('../../internal/viewer/web/static/wall-panel');

test('schedule days preserve the JSON contract and CSV fallback', () => {
  assert.deepEqual(wallScheduleDays('[0,1,6]'), [0, 1, 6]);
  assert.deepEqual(wallScheduleDays('1,3,5'), [1, 3, 5]);
  assert.deepEqual(wallScheduleDays(null), []);
  assert.deepEqual(wallScheduleDays('[null,"",false,0,6,7]'), [0, 6]);
});

test('past weekly schedule is found at day +7 without inventing schedules', () => {
  const now = new Date(2026, 11, 7, 12, 0);
  assert.deepEqual(wallNextSchedule({ time: '10:00', days: '[1]' }, now), new Date(2026, 11, 14, 10, 0));
  assert.equal(wallNextSchedule({ time: '10:00', days: '[]' }, now), null);
  assert.equal(wallNextSchedule({ time: '25:00', days: '[1]' }, now), null);
});

test('ISO week and missing weather codes are represented correctly', () => {
  assert.equal(wallWeek(new Date(2021, 0, 1)), 53);
  assert.equal(wallEmoji(null), '—');
  assert.equal(wallEmoji(0), '☀️');
  assert.equal(wallEmoji('3'), '☁️');
  assert.equal(wallEmoji(''), '—');
});

test('scheduler zone follows the backend DST rules', () => {
  const tz = 'Europe/Vienna';
  // Skipped 02:30 on the switch to summer time runs at 03:30 CEST.
  assert.equal(wallInstant(2027, 3, 28, 2, 30, tz).toISOString(), '2027-03-28T01:30:00.000Z');
  // Repeated 02:30 on the switch to winter time runs once, at the first.
  assert.equal(wallInstant(2027, 10, 31, 2, 30, tz).toISOString(), '2027-10-31T00:30:00.000Z');
  assert.equal(wallInstant(2027, 6, 1, 6, 0, tz).toISOString(), '2027-06-01T04:00:00.000Z');
  assert.equal(wallInstant(2027, 1, 1, 6, 0, 'America/New_York').toISOString(), '2027-01-01T11:00:00.000Z');
});

test('next schedule is read in the scheduler zone, not in browser time', () => {
  // Wednesday 2026-12-09 23:30 UTC is already Thursday 00:30 in Vienna.
  const now = new Date(Date.UTC(2026, 11, 9, 23, 30));
  assert.equal(wallNextSchedule({ time: '06:00', days: '[4]' }, now, 'Europe/Vienna').toISOString(), '2026-12-10T05:00:00.000Z');
  assert.equal(wallNextSchedule({ time: '00:15', days: '[4]' }, now, 'Europe/Vienna').toISOString(), '2026-12-16T23:15:00.000Z');
  assert.equal(wallNextSchedule({ time: '06:00', days: '[]' }, now, 'Europe/Vienna'), null);
  assert.equal(wallTimeZone('Europe/Vienna'), 'Europe/Vienna');
  assert.equal(wallTimeZone('Not/AZone'), null);
  assert.equal(wallTimeZone(null), null);
});

function browser() {
  class Element {
    constructor() { this.children = []; this.textContent = ''; this.hidden = false; }
    append(...children) { this.children.push(...children); }
    replaceChildren(...children) { this.children = children; this.textContent = ''; }
  }
  const elements = new Map();
  const get = id => {
    if (!elements.has(id)) elements.set(id, new Element());
    return elements.get(id);
  };
  const labels = {
    base: '/irrigation', loading: 'loading', connected: 'connected', disconnected: 'disconnected',
    unavailable: 'unavailable', stale: 'stale', session: 'session ended', today: 'today', week: 'week',
    updated: 'updated', active: 'active', noSchedules: 'no schedules', zone: 'zone',
    zoneError: 'switching error', conditionClear: 'clear', conditionUnknown: 'unknown',
    scheduleTimezone: 'approximation', pauseActive: 'Paused until %s', pausePlanned: 'Pause planned: %s to %s'
  };
  get('signIn').href = '/irrigation/auth/login?return=%2Fwall-panel';
  const documentEvents = {};
  const windowEvents = {};
  const requests = [];
  const pending = [];
  const intervals = [];
  const sockets = [];
  let deny = false;
  const options = { zone: undefined, schedules: [], tzStatus: 200 };
  const assigned = [];
  const response = body => ({ status: 200, ok: true, json: async () => body });
  const fetch = async path => {
    requests.push(path);
    if (deny) return { status: 401, ok: false };
    if (path.endsWith('/api/zones') && pending.length) return pending.shift();
    if (path.endsWith('/api/zones')) return response([{ id: 1, name: '<Zone>', is_active: 0, moisture: 0, control_method: 'loxone', loxone_output: 'V1' }]);
    if (path.endsWith('/api/schedules')) return response(options.schedules);
    if (path.endsWith('/api/scheduler/timezones')) {
      if (options.tzStatus !== 200) return { status: options.tzStatus, ok: false };
      return response({ success: true, weekly_schedules: options.zone ?? null, daily_check: options.zone ?? null });
    }
    if (path.endsWith('/api/settings/pause') && options.pause === 'error') return { status: 503, ok: false };
    if (path.endsWith('/api/settings/pause')) return response(options.pause ?? { active: false, start: null, end: null });
    if (path.endsWith('/api/weather/current')) return response({ current: { temperature: 0, condition: 'clear' } });
    return response({});
  };
  class Socket {
    static OPEN = 1;
    constructor(url) { this.url = String(url); this.readyState = 0; this.events = {}; sockets.push(this); }
    addEventListener(name, fn) { this.events[name] = fn; }
    emit(name, event = {}) { if (this.events[name]) this.events[name](event); }
    open() { this.readyState = 1; this.emit('open'); }
    close(code) { this.readyState = 3; this.emit('close', { code }); }
  }
  const document = {
    body: { dataset: labels }, documentElement: { lang: 'en' }, hidden: false,
    getElementById: get, createElement: () => new Element(),
    addEventListener: (name, fn) => { documentEvents[name] = fn; }
  };
  const window = {
    location: { href: 'https://example.test/irrigation/wall-panel', protocol: 'https:', assign: url => assigned.push(url) },
    addEventListener: (name, fn) => { windowEvents[name] = fn; }
  };
  const context = {
    document, window, fetch, WebSocket: Socket, URL, console,
    setInterval: (fn, delay) => { intervals.push({ fn, delay }); },
    setTimeout: () => 1, clearTimeout: () => {}
  };
  vm.runInNewContext(fs.readFileSync(require.resolve('../../internal/viewer/web/static/schedule-time'), 'utf8'), context);
  vm.runInNewContext(fs.readFileSync(require.resolve('../../internal/viewer/web/static/zone-visibility'), 'utf8'), context);
  vm.runInNewContext(fs.readFileSync(require.resolve('../../internal/viewer/web/static/wall-panel'), 'utf8'), context);
  return {
    options, assigned, get, requests, pending, intervals, sockets, documentEvents, windowEvents, response,
    deny: () => { deny = true; }
  };
}

const settle = async () => { for (let i = 0; i < 5; i++) await new Promise(resolve => setImmediate(resolve)); };

test('viewer URLs, websocket updates and an in-flight REST response reconcile correctly', async () => {
  const b = browser();
  await settle();
  assert.ok(b.requests.includes('/irrigation/api/zones'));
  assert.equal(b.sockets[0].url, 'wss://example.test/irrigation/ws');
  assert.equal(b.get('weatherTemp').textContent, '0°C');
  assert.equal(b.get('zoneList').children[0].children[1].textContent, '<Zone>');
  assert.equal(b.get('zoneList').children[0].children[2].textContent, '💧 0%');

  let finish;
  b.pending.push(new Promise(resolve => { finish = resolve; }));
  b.sockets[0].open();
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'zone_update', data: { zone_id: 1, is_active: true } }) });
  finish(b.response([{ id: 1, name: '<Zone>', is_active: 0, moisture: 0, moisture_status: 'missing' }]));
  await settle();
  assert.equal(b.get('zoneList').children[0].children[0].className, 'zone-dot active');
  assert.equal(b.get('zoneList').children[0].children[2].textContent, '—');
  assert.match(b.get('irrStatus').textContent, /^1 active/);
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'moisture_update', data: { zone_id: 1, moisture: 0 } }) });
  assert.equal(b.get('zoneList').children[0].children[2].textContent, '💧 0%');
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'zone_error', data: { zone_id: 1 } }) });
  assert.equal(b.get('zoneError').textContent, 'switching error: <Zone>');
});

test('resume replaces the connection without duplicating timers; session expiry hides data', async () => {
  const b = browser();
  await settle();
  b.sockets[0].open();
  await settle();
  b.documentEvents.visibilitychange();
  b.windowEvents.pageshow({ persisted: true });
  await settle();
  assert.equal(b.intervals.length, 4);
  assert.equal(b.sockets.filter(s => s.readyState < 2).length, 1);
  b.deny();
  b.intervals.find(i => i.delay === 30000).fn();
  await settle();
  assert.equal(b.get('panelData').hidden, true);
  assert.equal(b.get('signIn').hidden, false);
  assert.equal(b.get('statusText').textContent, 'session ended');
  assert.equal(b.sockets.filter(s => s.readyState < 2).length, 0);
  assert.deepEqual(b.assigned, ['/irrigation/auth/login?return=%2Fwall-panel']);
});

test('disabled moisture stays hidden after a queued moisture update', async () => {
  const b = browser();
  await settle();
  b.pending.push(Promise.resolve(b.response([{ id: 1, name: 'Zone', is_active: 0, moisture: 42, moisture_status: 'disabled', control_method: 'loxone', loxone_output: 'V1' }])));
  b.intervals.find(i => i.delay === 30000).fn();
  await settle();
  assert.equal(b.get('zoneList').children[0].children.length, 2);
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'moisture_update', data: { zone_id: 1, moisture: 17 } }) });
  assert.equal(b.get('zoneList').children[0].children.length, 2);
});

test('the pause is shown in the zone of the scheduler; an unknown one hides nothing', async () => {
  const b = browser();
  b.options.zone = 'Europe/Vienna';
  const reload = async pause => {
    b.options.pause = pause;
    b.intervals.find(i => i.delay === 30000).fn();
    await settle();
  };
  await settle();
  assert.equal(b.get('pauseNote').hidden, true);
  await reload({ active: true, start: '2027-08-03T04:00:00Z', end: '2027-08-10T04:00:00Z' });
  assert.equal(b.get('pauseNote').hidden, false);
  assert.equal(b.get('pauseNote').textContent, 'Paused until 10/08, 06:00');
  await reload({ active: false, start: '2027-08-03T04:00:00Z', end: '2027-08-10T04:00:00Z' });
  assert.equal(b.get('pauseNote').textContent, 'Pause planned: 03/08, 06:00 to 10/08, 06:00');
  await reload('error');
  assert.equal(b.get('pauseNote').hidden, true);
  assert.equal(b.get('zoneList').children.length, 1);
  assert.match(b.get('irrStatus').textContent, /^0 active/);
});

test('filter precedes the nine-zone limit and retains running and uncertain legacy zones', async () => {
  const b = browser();
  await settle();
  const zones = [
    { id: 1, name: 'Hidden', control_method: 'mqtt', is_active: '0' },
    { id: 2, name: 'Running', is_active: '1' },
    { id: 3, name: 'Uncertain', valve_state: 'uncertain' },
    ...Array.from({ length: 10 }, (_, i) => ({ id: i + 4, name: `Zone ${i}`, control_method: 'tasmota', tasmota_topic: 'garden' }))
  ];
  b.pending.push(Promise.resolve(b.response(zones)));
  b.intervals.find(i => i.delay === 30000).fn();
  await settle();
  const rows = b.get('zoneList').children;
  assert.equal(rows.length, 9);
  assert.deepEqual(rows.slice(0, 3).map(row => row.children[1].textContent), ['Running', 'Uncertain', 'Zone 0']);
  assert.match(b.get('irrStatus').textContent, /^1 active/);
  b.sockets[0].emit('message', { data: JSON.stringify({ type: 'zone_update', data: { zone_id: 2, is_active: false } }) });
  assert.equal(b.get('zoneList').children[0].children[1].textContent, 'Uncertain');
});

test('close code 1008 ends the session and goes to the sign-in', async () => {
  const b = browser();
  await settle();
  b.sockets[0].open();
  await settle();
  b.sockets[0].close(1008);
  await settle();
  assert.equal(b.get('panelData').hidden, true);
  assert.deepEqual(b.assigned, ['/irrigation/auth/login?return=%2Fwall-panel']);
  assert.equal(b.sockets.length, 1);
});

test('next schedules use the scheduler zone when the backend reports it', async () => {
  const b = browser();
  b.options.zone = 'Europe/Vienna';
  b.options.schedules = [{ enabled: 1, time: '06:00', days: '[0,1,2,3,4,5,6]', sequence_name: 'Garden' }];
  b.intervals.length = 0;
  b.documentEvents.visibilitychange();
  await settle();
  assert.ok(b.requests.includes('/irrigation/api/scheduler/timezones'));
  assert.equal(b.get('scheduleNote').textContent, '');
  const row = b.get('scheduleList').children[0];
  const next = wallNextSchedule(b.options.schedules[0], new Date(), 'Europe/Vienna');
  assert.equal(row.children[0].textContent.slice(0, 5), next.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' }));
  assert.equal(row.children[1].textContent, 'Garden');
});

test('unknown scheduler zone keeps the approximation without ending the session', async () => {
  for (const tzStatus of [404, 403, 502]) {
    const b = browser();
    b.options.tzStatus = tzStatus;
    b.options.schedules = [{ enabled: 1, time: '06:00', days: '[0,1,2,3,4,5,6]', name: 'Plan' }];
    b.documentEvents.visibilitychange();
    await settle();
    assert.equal(b.get('scheduleNote').textContent, 'approximation', `status ${tzStatus}`);
    assert.equal(b.get('scheduleList').children[0].children[0].textContent.slice(0, 5), '06:00');
    assert.equal(b.get('panelData').hidden, false);
    assert.deepEqual(b.assigned, []);
  }
});
