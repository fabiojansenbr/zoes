/* Devices beside the first. Each has a header of its own: what it is, who is using it, its inspector and its close. */
P.columns = '<rect x="4" y="3" width="7" height="18" rx="2"/><rect x="14" y="3" width="6" height="18" rx="2"/>';

const MOST = 3;
// Less than this each and the devices are shown one at a time, with a tab for each.
const ROOM = 200;
const BESIDE = window.BESIDE = {
  list: [],
  // The device the inspector is about, and the one on show when there is room for one: one of list, or null for this page's own.
  at: null,
  has(host, udid) { return this.list.some(d => d.host === host && d.udid === udid); },
  all() { return [{ host: SIM.host, udid: SIM.udid }, ...this.list]; },
  // The devices on show next to the one this window is about.
  others() { return (TILE ? parent.BESIDE : this).all().filter(d => !here(d)); },
  add(host, udid, save = true) {
    if (TILE || this.has(host, udid) || (host === SIM.host && udid === SIM.udid)) return;
    if (this.list.length === MOST) return SIM.emit('toast', `${MOST + 1} devices at once is the most`);
    const el = document.createElement('iframe');
    el.title = 'Another device';
    el.src = `?tile&theme=${document.documentElement.classList.contains('light') ? 'light' : 'dark'}#${new URLSearchParams({ host, device: udid })}`;
    const d = { host, udid, el };
    this.list.push(d);
    $('[data-beside]').appendChild(el);
    if (document.body.classList.contains('one')) this.at = d;
    this.changed(save);
  },
  of(win) { return this.list.find(d => d.el.contentWindow === win) ?? null; },
  drop(win) {
    // The first one's place goes to the next.
    const d = this.of(win) ?? this.list[0]; if (!d) return;
    d.el.remove();
    this.list = this.list.filter(o => o !== d);
    if (this.at === d) this.at = null;
    if (win === window) SIM.connect(d.host, d.udid);
    this.changed();
  },
  // The device in win changed to another.
  moved(win, host, udid) { const d = this.of(win); if (d) { const save = d.host !== host || d.udid !== udid; Object.assign(d, { host, udid }); this.changed(save); } },
  show(d) { this.at = d; this.layout(); },
  inspects(win) { return inspectorOpen() && this.at === this.of(win); },
  inspect(win) {
    const open = !this.inspects(win);
    this.at = this.of(win);
    openInspector(open);
  },
  // Saved when the user changes what is on show, not when it is brought back: one that wasn't running then is still wanted.
  changed(save = true) {
    if (save) localStorage.setItem('zoes-sim-beside', JSON.stringify(this.list.map(({ host, udid }) => ({ host, udid }))));
    this.layout(true);
  },
  layout(changed = false) {
    if (TILE) return parent.BESIDE.layout();
    const n = this.list.length + 1, width = $('.simbody').clientWidth, open = inspectorOpen();
    const tools = Math.round(Math.min(300, Math.max(248, width * 0.36))), docked = open && !narrow.matches;
    const one = n > 1 && ((width - (docked ? tools : 0)) / n < ROOM || (open && narrow.matches));
    $('[data-beside]').hidden = n === 1;
    for (const d of this.list) {
      d.el.hidden = one && this.at !== d;
      d.el.style.flexBasis = docked && !one && this.at === d ? `${tools}px` : '0';
      d.el.contentWindow.paint?.(true, one, tools, changed);
    }
    $('.stagec').hidden = one && !!this.at;
    paint(n > 1, one, tools, changed);
  },
  name(d) { return SIM.machine(d.host)?.devices?.find(o => o.udid === d.udid)?.name ?? 'Device'; },
  // Those on show last time, where they still run: opening the page boots no more than the first.
  async restore() {
    if (TILE) return;
    for (const { host, udid } of JSON.parse(localStorage.getItem('zoes-sim-beside') || '[]')) {
      const m = SIM.machine(host); if (!m?.online) continue;
      if (!m.devices) await (m.loading ?? SIM.load(m));
      if (m.devices?.find(d => d.udid === udid)?.booted) this.add(host, udid, false);
    }
  },
};
// Lays this window out as the one that holds them all says.
function paint(many, one, tools, changed) {
  const { classList } = document.body, home = $(many ? '[data-capdev]' : '[data-bardev]'), devbtn = $('[data-devbtn]');
  classList.toggle('many', many);
  classList.toggle('one', one);
  classList.toggle('split', many && !one);
  if (devbtn.parentElement !== home) home.appendChild(devbtn);
  document.documentElement.style.setProperty('--tw', `${tools}px`);
  showInspector();
  renderCap(); renderShows(); renderWho();
  if (changed) SIM.emit('beside');
}
function renderCap() {
  const cap = $('[data-cap]'), a = SIM.agent, on = inspecting(), hold = $('[data-cap] [data-hold]');
  $('[data-whose]').innerHTML = `${ic('phone', 14)}<b class="ell">${esc(SIM.device?.name ?? 'Device')}</b>`;
  cap.classList.toggle('driven', !!a && !SIM.taken);
  cap.classList.toggle('used', !!a);
  $('[data-inspect]').classList.toggle('on', on);
  $('[data-inspect]').setAttribute('aria-pressed', on);
  $('[data-by]').innerHTML = !a ? '' : SIM.taken ? '<span class="ell">You have it</span>' : `${a.name === 'Claude' ? claude(13) : ic('phone', 13)}<span class="ell">${esc(a.name)} is using it</span>`;
  $('[data-by]').title = !a ? '' : SIM.taken ? `${a.name} waits until you give it back` : `${a.name} is using it`;
  hold.hidden = !a;
  hold.dataset.hold = SIM.taken ? 'give' : 'take';
  hold.innerHTML = SIM.taken ? 'Give<span>&nbsp;back</span>' : 'Take<span>&nbsp;over</span>';
  hold.title = SIM.taken ? 'Give back' : 'Take over';
  hold.classList.toggle('primary', SIM.taken);
}
// The bar over them all: how many there are or, with room for one, a tab for each.
function renderShows() {
  const el = $('[data-shows]'), { list, at } = BESIDE, all = [null, ...list];
  el.innerHTML = !document.body.classList.contains('one') ? `<span class="n">${all.length} devices</span>`
    : all.map((d, i) => { const name = esc(BESIDE.name(d ?? SIM)); return `<button data-show="${i}" class="${d === at ? 'on' : ''}" title="${name}"><span class="ell">${name}</span></button>`; }).join('');
}
$('[data-inspect]').innerHTML = `${ic('panel', 15)}<span class="tip">Inspector</span>`;
$('[data-shut]').innerHTML = `${ic('x', 15)}<span class="tip">Close</span>`;
$('[data-cap]').addEventListener('click', e => {
  const all = TILE ? parent.BESIDE : BESIDE, b = e.target.closest('button');
  if (b?.matches('[data-inspect]')) all.inspect(window);
  else if (b?.matches('[data-shut]')) all.drop(window);
  else if (b?.matches('[data-hold]')) SIM.hold(b.dataset.hold);
});
$('[data-shows]').addEventListener('click', e => { const b = e.target.closest('[data-show]'); if (b) BESIDE.show(BESIDE.list[b.dataset.show - 1] ?? null); });
document.body.classList.toggle('tile', TILE);
SIM.listeners.push(what => {
  if (what === 'who' || what === 'device') renderCap();
  if (what === 'machines' || what === 'device') renderShows();
  if (what === 'device') $('[data-add]').disabled = !SIM.live;
});
