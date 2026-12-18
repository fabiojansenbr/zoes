/* Logs: what the app on screen writes as it writes it, and the crashes of every app on the device. */
P.pause = '<path d="M8 5v14M16 5v14"/>';
P.broom = '<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/>';
P.play = '<path d="M7 4.5v15l12-7.5z"/>';

const RANK = { debug: 0, info: 1, warn: 2, error: 3, fatal: 4 };
const LEAST = [['debug', 'All'], ['info', 'Info'], ['warn', 'Warnings'], ['error', 'Errors']];
const LOGS = {
  lines: [], crashes: [], least: localStorage.getItem('zoes-sim-least') ?? 'info', find: '', held: false, whole: false, app: null, feed: null, key: '', error: '', seen: null,
  // The app whose log is read stays the last one opened: one that crashed leaves the home screen on show.
  track() { if (SIM.app && !SIM.app.home && SIM.app.bundleId !== 'com.apple.springboard') this.app = { id: SIM.app.bundleId, name: SIM.appInfo?.name ?? SIM.app.bundleId }; },
  sync() {
    const want = SIM.live && pane === 'logs' && !$('[data-toolspanel]').hidden && (this.whole || this.app);
    const key = want ? `${SIM.host}/${SIM.udid}/${this.whole ? '' : this.app.id}` : '';
    if (key === this.key) return;
    this.key = key;
    this.feed?.close(); this.feed = null;
    if (!want) return;
    this.lines = []; this.error = ''; this.draw();
    this.feed = feed(SIM.at(`api/logs?udid=${encodeURIComponent(SIM.udid)}&app=${encodeURIComponent(this.whole ? '' : this.app.id)}`), v => this.take(v), 3000);
  },
  take(v) {
    if (v.start) { this.lines = []; this.error = ''; return this.draw(); }
    if (v.error) { this.error = v.error; return this.lines.length || this.draw(); }
    this.error = '';
    this.lines.push(...v.lines);
    if (this.lines.length > 3000) this.lines.splice(0, this.lines.length - 3000);
    if (this.held) return this.holding();
    this.add(v.lines);
  },
  shows(l) { return RANK[l.level] >= RANK[this.least] && (!this.find || `${l.tag} ${l.text}`.toLowerCase().includes(this.find)); },
  row(l) { return `<div class="ll ${l.level}"><time>${clock(l.at)}</time><span>${this.whole && l.app ? `<b>${esc(l.app)}</b>` : ''}${l.tag ? `<b>${esc(l.tag)}</b>` : ''}${esc(l.text)}</span></div>`; },
  add(lines) {
    const box = $('[data-lines]'), shown = lines.filter(l => this.shows(l));
    if (!shown.length) return;
    const end = box.scrollHeight - box.scrollTop - box.clientHeight < 40;
    if (!box.querySelector('.ll')) box.innerHTML = '';
    box.insertAdjacentHTML('beforeend', shown.map(l => this.row(l)).join(''));
    while (box.childElementCount > 1500) box.firstElementChild.remove();
    if (end) box.scrollTop = box.scrollHeight;
  },
  draw() {
    const box = $('[data-lines]'); if (!box) return;
    const shown = this.lines.filter(l => this.shows(l)).slice(-1500);
    box.innerHTML = shown.map(l => this.row(l)).join('') || `<div class="hint">${
      this.error ? esc(this.error) : !SIM.live ? waiting() : !this.whole && !this.app ? '<b>No app open yet</b>Open the app to read what it logs.'
      : this.lines.length ? 'No line matches' : `Nothing logged yet${this.whole ? '' : ` by ${esc(this.app.name)}`}${SIM.android || this.whole ? '' : '<br>It has Logger, os_log and NSLog. print only goes to Xcode.'}`}</div>`;
    box.scrollTop = box.scrollHeight;
    this.holding();
  },
  holding() {
    const b = $('[data-held]'); if (!b) return;
    b.hidden = !this.held;
    $('[data-pause]').innerHTML = `${ic(this.held ? 'play' : 'pause', 14)}<span class="tip">${this.held ? 'Follow again' : 'Pause'}</span>`;
  },
  scope() {
    const s = $('[data-scope-of]'); if (!s) return;
    s.innerHTML = `<option value="">${esc(this.app?.name ?? 'App on screen')}</option><option value="whole">Whole device</option>`;
    s.value = this.whole ? 'whole' : '';
    s.previousElementSibling.previousElementSibling.textContent = s.selectedOptions[0].textContent;
  },
  watchCrashes() {
    this.dying?.close(); this.dying = null; this.crashes = []; this.seen = null; this.deaths();
    if (!SIM.live) return;
    this.dying = feed(SIM.at(`api/crashes?udid=${encodeURIComponent(SIM.udid)}`), all => {
      all ??= [];
      const first = !this.seen, fresh = first ? [] : all.filter(c => !this.seen.has(c.id));
      this.seen = new Set(all.map(c => c.id));
      for (const c of fresh) {
        this.crashes.unshift(c);
        SIM.log('crash', `${c.app} ${c.hang ? 'stopped answering' : 'crashed'}`);
        SIM.emit('toast', `${ic('warn', 14)}${esc(c.app)} ${c.hang ? 'stopped answering' : 'crashed'}`);
      }
      // What died before the page looked is only worth showing if it just did. Only then: later it would bring back one dismissed.
      if (first && !this.crashes.length) this.crashes = all.filter(c => Date.now() - c.at < 120000).slice(0, 1);
      this.crashes.length = Math.min(this.crashes.length, 5);
      this.deaths();
    }, 3000);
  },
  deaths() {
    const box = $('[data-crashes]'); if (!box) return;
    badge('logs', this.crashes.length, 'bad');
    box.innerHTML = this.crashes.map(c => `<div class="crash" data-crash="${esc(c.id)}"><div class="h">${ic('warn', 14)}<span class="ell">${esc(c.app)} ${c.hang ? 'stopped answering' : 'crashed'}</span><time>${clock(c.at)}</time><button class="ib" data-drop aria-label="Dismiss">${ic('x', 13)}</button></div>
      <div class="wt">${esc(c.what)}</div>${c.where ? `<div class="wh">${esc(c.where)}</div>` : ''}${c.open && c.stack ? `<pre>${esc(c.stack.join('\n'))}</pre>` : ''}
      <div class="a"><button class="btn primary" data-fix>Ask the agent to fix it</button>${c.stack ? `<button class="btn" data-stack>${c.open ? 'Hide stack' : 'Stack'}</button>` : ''}</div></div>`).join('');
  },
  fix(c) {
    const id = (SIM.host ? `${SIM.host}/` : '') + SIM.udid;
    tell({ kind: 'sim.ask', text: `${c.app} ${c.hang ? 'stopped answering' : 'crashed'} on ${SIM.device?.name} (device ${id}).\n\n${c.what}\n${c.where ? `At ${c.where}\n` : ''}${c.stack ? `\n\`\`\`\n${c.stack.slice(0, 15).join('\n')}\n\`\`\`\n` : ''}\nFind out why, fix it, and check on the device that it doesn't happen again. device_crashes and device_logs have the rest.` });
    SIM.emit('toast', `${ic('check', 14)}Sent to the agent`);
  },
};
EV_ICON.crash = 'warn';
PANES.push({
  key: 'logs', title: 'Logs',
  html: () => `<div class="crashes" data-crashes></div><div class="lbar"><label class="sel"><span class="ell"></span>${ic('chev', 13, 2)}<select data-scope-of aria-label="Whose log"></select></label><label class="sel"><span></span>${ic('chev', 13, 2)}<select data-least aria-label="Level">${LEAST.map(([v, l]) => `<option value="${v}">${l}</option>`).join('')}</select></label><input data-find placeholder="Filter" aria-label="Filter" spellcheck="false"><button class="ib" data-pause></button><button class="ib" data-wipe>${ic('broom', 14)}<span class="tip">Clear</span></button></div>
    <div class="lines" data-lines></div><button class="btn primary held" data-held hidden>Follow again</button>`,
  mount(root) {
    const least = root.querySelector('[data-least]');
    const label = () => { least.value = LOGS.least; least.parentElement.querySelector('span').textContent = LEAST.find(l => l[0] === LOGS.least)[1]; };
    label(); LOGS.scope();
    least.addEventListener('change', () => { LOGS.least = least.value; localStorage.setItem('zoes-sim-least', least.value); label(); LOGS.draw(); });
    root.querySelector('[data-scope-of]').addEventListener('change', e => { LOGS.whole = !!e.target.value; LOGS.scope(); LOGS.sync(); LOGS.draw(); });
    root.querySelector('[data-find]').addEventListener('input', e => { LOGS.find = e.target.value.trim().toLowerCase(); LOGS.draw(); });
    const hold = on => { LOGS.held = on; on ? LOGS.holding() : LOGS.draw(); };
    root.querySelector('[data-pause]').addEventListener('click', () => hold(!LOGS.held));
    root.querySelector('[data-held]').addEventListener('click', () => hold(false));
    root.querySelector('[data-wipe]').addEventListener('click', () => { LOGS.lines = []; LOGS.draw(); });
    root.querySelector('[data-crashes]').addEventListener('click', e => {
      const id = e.target.closest('[data-crash]')?.dataset.crash, c = LOGS.crashes.find(c => c.id === id);
      if (!c) return;
      if (e.target.closest('[data-fix]')) LOGS.fix(c);
      else if (e.target.closest('[data-stack]')) { c.open = !c.open; LOGS.deaths(); }
      else if (e.target.closest('[data-drop]')) { LOGS.crashes = LOGS.crashes.filter(o => o !== c); LOGS.deaths(); }
    });
    LOGS.holding();
  },
});
SIM.listeners.push(what => {
  if (what === 'app') { LOGS.track(); LOGS.scope(); }
  if (what === 'device' && !SIM.live) LOGS.app = null;
  if (what === 'device') { const on = SIM.live ? `${SIM.host}/${SIM.udid}` : ''; if (on !== LOGS.on) { LOGS.on = on; LOGS.watchCrashes(); } LOGS.scope(); }
  if (what === 'pane') $('[data-toolspanel]').classList.toggle('wide', pane === 'logs');
  if (['app', 'device', 'pane', 'inspector'].includes(what)) { LOGS.sync(); if (what === 'device' || what === 'pane') LOGS.draw(); }
});
