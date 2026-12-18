/* Tests: what the user or the agent does recorded step by step, and run again here or on another device. */
P.rec = '<circle cx="12" cy="12" r="5" fill="currentColor"/><circle cx="12" cy="12" r="9"/>';
P.play ??= '<path d="M7 4.5v15l12-7.5z"/>';

const at = (host = SIM.host, udid = SIM.udid) => ({ host, udid });
const recHere = () => DESK.recordings?.find(here);
const runHere = () => DESK.runs?.find(here);
const TESTS = {
  checking: false, open: new Set(), queue: Promise.resolve(), typed: '', naming: false,
  do(what, more = {}, place = at()) { return post('api/tests', { ...place, do: what, ...more }); },
  async start() {
    const app = SIM.app && !SIM.app.home && SIM.app.bundleId !== 'com.apple.springboard' ? SIM.app.bundleId : '';
    SIM.stepIn();
    try {
      await this.do('record', { device: SIM.device.name, app });
      SIM.emit('toast', `${ic('rec', 14)}Recording${app ? ', from the app’s start' : ', from the home screen'}`);
    } catch (e) { SIM.emit('toast', `Couldn't record: ${esc(e.message)}`); }
  },
  // Steps go one after the other: each waits for the one before to be done on the device.
  step(step, done = false, dot = null, place = at()) {
    if (here(place)) SIM.stepIn();
    // Its agent has to look again all the same, with another device on show by now.
    else post(SIM.at('api/hold', place.host), { udid: place.udid, value: 'touch' }).catch(() => {});
    this.queue = this.queue.then(() => this.do('step', { step, done }, place)).catch(e => SIM.emit('toast', esc(e.message))).finally(() => dot?.remove());
  },
  // A tap or a hold on the screen while recording; what is under it is found out before it is done, so it can be told by name.
  tap(p, held) {
    this.flushTyped();
    const dot = document.createElement('span');
    dot.className = 'busy'; dot.style.left = p.x * 100 + '%'; dot.style.top = p.y * 100 + '%';
    $('[data-scr]').appendChild(dot);
    this.step({ do: this.checking ? 'see' : held ? 'hold' : 'tap', x: p.x, y: p.y }, false, dot);
    if (this.checking) { this.checking = false; this.render(); }
  },
  // What is typed belongs to the device it was typed on, even if another is on show when it is sent.
  type(text) {
    if (this.typed && !here(this.typedAt)) this.flushTyped();
    if (!this.typed) this.typedAt = at();
    this.typed += text;
    clearTimeout(this.typing);
    this.typing = setTimeout(() => this.flushTyped(), 350);
  },
  flushTyped() {
    clearTimeout(this.typing);
    const text = this.typed; this.typed = '';
    if (text) this.step({ do: 'type', text }, false, null, this.typedAt);
  },
  key(key) { this.flushTyped(); this.step({ do: 'key', key }); },
  shot() { this.flushTyped(); this.step({ do: 'shot' }, true); },

  run(id, places = [at()], app = '') {
    for (const p of places) this.do('run', { id, app }, p).catch(e => SIM.emit('toast', esc(e.message)));
  },
  steps(steps, run) {
    const i = run ? run.step - 1 : -1;
    return `<div class="steps">${steps.map((s, n) => `<div class="${!run ? '' : run.state === 'passed' || n < i ? 'ok' : n > i ? '' : run.state === 'running' ? 'now' : 'bad'}"><span>${esc(s.say)}</span></div>`).join('')}</div>`;
  },
  result(run) {
    if (!run) return '';
    if (run.state === 'running') return `<div class="a"><button class="btn" data-do="stop">Stop</button></div>`;
    if (run.state === 'passed') return `<div class="res passed">${run.picture ? `<img alt="The screenshot it took" src="api/file?path=${encodeURIComponent(run.picture)}">` : ''}${ic('check', 14)}Passed here in ${Math.max(1, Math.round(run.ms / 1000))} s</div>`;
    if (run.state === 'stopped') return `<div class="res">Stopped at step ${run.step}${run.why ? `. ${esc(run.why)}` : ''}</div>`;
    if (!run.step) return `<div class="res failed">${ic('warn', 14)}${esc(run.why)}</div>${LOGS.app && LOGS.app.id !== DESK.tests.find(t => t.id === run.test)?.app ? `<div class="a"><button class="btn" data-do="with">Run it with ${esc(LOGS.app.name)}</button></div>` : ''}`;
    return `<div class="res failed">${run.picture ? `<img alt="The screen it ended on" src="api/file?path=${encodeURIComponent(run.picture)}">` : ic('warn', 14)}<div>Failed at step ${run.step}<br>${esc(run.why)}</div></div><div class="a"><button class="btn" data-do="fix">Ask the agent to fix it</button></div>`;
  },
  // How the test went on the other devices.
  elsewhere(id) {
    return DESK.runs.filter(r => r.test === id && !here(r)).map(r => {
      const name = SIM.machine(r.host)?.devices?.find(d => d.udid === r.udid)?.name ?? 'Another device';
      const how = { running: `step ${Math.max(1, r.step)} of ${r.of}`, passed: `passed in ${Math.max(1, Math.round(r.ms / 1000))} s`, stopped: 'stopped', failed: r.step ? `failed at step ${r.step}. ${r.why}` : r.why }[r.state];
      return `<div class="res ${r.state}">${r.state === 'passed' ? ic('check', 14) : r.state === 'failed' ? ic('warn', 14) : ''}<div><b>${esc(name)}</b> ${esc(how)}</div></div>`;
    }).join('');
  },
  render() {
    const root = $('[data-tests]'); if (!root) return;
    const rec = recHere(), run = runHere(), tests = DESK.tests ?? [], others = window.BESIDE.others();
    $('[data-fitbox]').classList.toggle('recording', !!rec);
    $('[data-fitbox]').classList.toggle('checking', !!rec && this.checking);
    badge('tests', rec ? '●' : run?.state === 'running' ? `${Math.max(1, run.step)}/${run.of}` : '', rec ? 'bad' : '');
    const name = root.querySelector('[data-name]')?.value;
    root.innerHTML = (rec ? `<div class="rec"><div class="h"><span class="live"></span><span class="ell">Recording on ${esc(SIM.device?.name)}</span></div>
        ${rec.steps.length ? this.steps(rec.steps) : '<div class="on" style="color:var(--t3);margin-top:6px">Use the device. Each thing you do becomes a step.</div>'}
        ${this.naming ? `<div class="a"><input data-name placeholder="Name this test" maxlength="80"><button class="btn primary" data-do="save">Save</button><button class="btn" data-do="back">Back</button></div>`
          : `<div class="a"><button class="btn primary" data-do="name" ${rec.steps.length ? '' : 'disabled'}>Finish</button><button class="btn${this.checking ? ' on' : ''}" data-do="check">${this.checking ? 'Click what must be there' : 'Check something'}</button><button class="btn" data-do="undo" ${rec.steps.length ? '' : 'disabled'}>Undo</button><button class="btn" data-do="discard">Discard</button></div>`}</div>`
      : tests.length ? `<div class="lhead"><button class="btn" data-do="record" ${SIM.live ? '' : 'disabled'}>${ic('rec', 14)}Record a test</button></div>` : '')
      + (tests.length ? `<div class="list">${tests.slice().reverse().map(t => {
        const mine = run?.test === t.id ? run : null, open = this.open.has(t.id) || mine?.state === 'running' || mine?.state === 'failed';
        return `<div class="tst" data-test="${t.id}"><div class="h"><button class="nm" data-do="toggle"><span class="ell">${esc(t.name)}</span><small class="ell">${t.steps.length} step${t.steps.length > 1 ? 's' : ''} · recorded on ${esc(t.device)}</small></button>
          <button class="ib" data-do="run" ${SIM.live && !rec && run?.state !== 'running' ? '' : 'disabled'}>${ic('play', 15)}<span class="tip">Run on ${esc(SIM.device?.name ?? 'the device')}</span></button></div>
          ${open ? this.steps(t.steps, mine) : ''}${this.result(mine)}${this.elsewhere(t.id)}
          ${open && mine?.state !== 'running' ? `<div class="a">${others.length ? `<button class="btn" data-do="all">Run on all ${others.length + 1}</button>` : ''}<button class="btn" data-do="remove">Delete</button></div>` : ''}</div>`;
      }).join('')}</div>`
      : rec ? '' : `<div class="hint"><b>Record once, run anywhere</b>Use the app while Zoes writes down each step. Run it again here, or on another device, and see where it fails.<br><button class="btn" data-do="record" ${SIM.live ? '' : 'disabled'}>${ic('rec', 14)}Record a test</button></div>`);
    const input = root.querySelector('[data-name]');
    if (input) { input.value = name ?? ''; input.focus(); }
  },
};
PANES.push({
  key: 'tests', title: 'Tests',
  html: () => '<div data-tests style="display:contents"></div>',
  mount(root) {
    root.addEventListener('keydown', e => { if (e.key === 'Enter' && e.target.matches('[data-name]')) root.querySelector('[data-do=save]').click(); });
    root.addEventListener('click', async e => {
      const what = e.target.closest('[data-do]')?.dataset.do, id = e.target.closest('[data-test]')?.dataset.test;
      if (!what) return;
      const T = TESTS;
      try {
        if (what === 'record') return await T.start();
        if (what === 'name' || what === 'back') { T.flushTyped(); T.naming = what === 'name'; return T.render(); }
        if (what === 'check') { T.checking = !T.checking; return T.render(); }
        if (what === 'toggle') { T.open.has(id) ? T.open.delete(id) : T.open.add(id); return T.render(); }
        if (what === 'run') return T.run(id);
        if (what === 'with') return T.run(id, [at()], LOGS.app.id);
        if (what === 'all') return T.run(id, [at(), ...window.BESIDE.others().map(d => at(d.host, d.udid))]);
        if (what === 'fix') {
          const r = runHere(), t = DESK.tests.find(t => t.id === id), dev = (SIM.host ? `${SIM.host}/` : '') + SIM.udid;
          tell({ kind: 'sim.ask', text: `The test “${t.name}” (${t.id}) failed on ${SIM.device.name} (device ${dev}) at step ${r.step}, “${t.steps[r.step - 1]?.say}”: ${r.why}.${r.picture ? `\n\nThe screen it ended on: ${r.picture}` : ''}\n\nFind out why, fix it, and run the test again with device_test until it passes.` });
          return SIM.emit('toast', `${ic('check', 14)}Sent to the agent`);
        }
        if (what === 'save') { const name = root.querySelector('[data-name]').value, place = at(); await T.queue; await T.do('save', { name }, place); T.naming = false; return; }
        if (what === 'discard') { T.naming = T.checking = false; }
        await T.do(what, { id });
      } catch (err) { SIM.emit('toast', esc(err.message)); }
    });
  },
});
SIM.listeners.push(what => {
  if (what === 'desk') { const done = runHere(); if (done && done.state !== 'running' && TESTS.ran !== done.at) { if (TESTS.ran !== undefined) SIM.log('test', `${done.name}: ${done.state}`); TESTS.ran = done.at; } TESTS.ran ??= 0; }
  if (['desk', 'device', 'beside'].includes(what)) TESTS.render();
});
EV_ICON.test = 'play';
