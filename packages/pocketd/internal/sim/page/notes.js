/* Notes: the screen frozen, what is wrong on it pinned, and what the agent answered. */
P.note = '<path d="M5 3h14a2 2 0 0 1 2 2v9l-7 7H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"/><path d="M14 21v-5a2 2 0 0 1 2-2h5"/>';

const notesHere = () => DESK.notes.filter(here);
const pct = v => (v * 100).toFixed(3) + '%';
const boxed = b => `left:${pct(b.x)};top:${pct(b.y)};width:${pct(b.w)};height:${pct(b.h)}`;
const saying = on => on.label || on.value || on.id || on.role || 'This spot';

/* The picture the device showed, over its live screen. Elements come a moment later: the device takes its time to say them. */
const STILL = {
  el: null, els: [], pins: [], at: null, view: null,
  async freeze() {
    if (this.el || !SIM.live) return;
    SIM.emit('flash');
    const { host, udid } = SIM;
    const same = () => SIM.host === host && SIM.udid === udid;
    const els = getJSON(SIM.at(`api/elements?udid=${encodeURIComponent(udid)}`)).catch(() => []);
    let shot;
    try { shot = await post(SIM.at('api/screenshot'), { udid }); } catch (e) { return SIM.emit('toast', `Couldn't freeze the screen: ${esc(e.message)}`); }
    if (!same() || this.el) return;
    this.show(shot.url);
    // Only for this picture: one frozen after it has elements of its own on the way.
    const el = this.el;
    els.then(v => { if (same() && this.el === el) this.els = v.filter(e => e.w > 0 && e.h > 0 && e.w * e.h < .9); });
  },
  show(url, view = null) {
    this.close();
    Object.assign(this, { els: [], pins: [], at: null, view });
    const el = this.el = document.createElement('div');
    el.className = `still${view ? ' seen' : ''}`;
    el.innerHTML = `<img alt="" src="${esc(url)}"><div data-marks></div><div class="aim" hidden></div>`;
    $('[data-scr]').appendChild(el);
    // Nothing done here is a touch on the device under it.
    for (const what of ['pointerdown', 'pointermove', 'pointerup', 'click']) el.addEventListener(what, e => e.stopPropagation());
    if (!view) {
      el.addEventListener('pointermove', e => this.aim(this.under(this.spot(e))));
      el.addEventListener('pointerleave', () => this.aim(null));
      el.addEventListener('pointerdown', e => { if (e.button > 0) return; e.preventDefault(); this.press(this.spot(e)); });
    }
    $('[data-fitbox]').classList.add('frozen');
    $('.sfoot').classList.add('frozen');
    const bar = this.bar = document.createElement('div');
    bar.className = 'stillbar';
    $('.sfoot').appendChild(bar);
    bar.addEventListener('click', e => { if (e.target.closest('[data-cancel]')) this.close(); else if (e.target.closest('[data-send]')) this.send(); });
    this.draw();
  },
  close() {
    this.el?.remove(); this.bar?.remove(); this.card?.remove();
    Object.assign(this, { el: null, bar: null, card: null, pins: [], at: null });
    $('[data-fitbox]').classList.remove('frozen');
    $('.sfoot').classList.remove('frozen');
  },
  spot(e) { const r = this.el.getBoundingClientRect(); return { x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)) }; },
  // The smallest element there is the one meant: the rest hold it.
  under(p) {
    const at = this.els.filter(e => p.x >= e.x && p.x <= e.x + e.w && p.y >= e.y && p.y <= e.y + e.h);
    return at.sort((a, b) => a.w * a.h - b.w * b.h)[0] ?? null;
  },
  aim(e) {
    const aim = this.el?.querySelector('.aim'); if (!aim) return;
    aim.hidden = !e || !!this.card;
    if (e) aim.style.cssText = boxed(e);
  },
  press(p) {
    this.finish();
    const hit = this.pins.find(q => Math.hypot((q.on.x - p.x) * this.el.clientWidth, (q.on.y - p.y) * this.el.clientHeight) < 14);
    if (hit) return this.edit(hit);
    const e = this.under(p), k = this.el.clientWidth / this.el.clientHeight;
    const on = e ? { id: e.id, role: e.role, label: e.label, value: e.value, x: e.x, y: e.y, w: e.w, h: e.h } : { x: Math.max(0, p.x - .04), y: Math.max(0, p.y - .04 * k), w: .08, h: .08 * k };
    const n = Math.max(0, ...notesHere().map(v => v.n), ...this.pins.map(v => v.n)) + 1;
    const pin = { n, text: '', on };
    this.pins.push(pin);
    this.edit(pin);
  },
  edit(pin) {
    this.at = pin; this.aim(null);
    const card = this.card = document.createElement('div');
    card.className = 'notecard';
    card.innerHTML = `<div class="w ell">${esc(saying(pin.on))}</div><textarea placeholder="What's wrong here?" maxlength="2000"></textarea><div class="r"><button class="btn" data-drop>Remove</button><span class="grow"></span><button class="btn primary" data-ok>Done</button></div>`;
    const box = $('[data-fitbox]');
    box.appendChild(card);
    // Again when the room changes, as when the window narrows or the inspector opens.
    const place = new ResizeObserver(() => {
      if (!card.isConnected) return place.disconnect();
      const b = box.getBoundingClientRect(), r = this.el.getBoundingClientRect();
      const x = r.left - b.left + pin.on.x * r.width, below = r.top - b.top + (pin.on.y + pin.on.h) * r.height + 12, above = r.top - b.top + pin.on.y * r.height - card.offsetHeight - 16;
      card.style.left = Math.max(8, Math.min(b.width - card.offsetWidth - 8, x)) + 'px';
      card.style.top = Math.max(8, below + card.offsetHeight < b.height - 8 ? below : above) + 'px';
    });
    place.observe(box);
    const text = card.querySelector('textarea');
    text.value = pin.text;
    text.addEventListener('input', () => { pin.text = text.value; this.bars(); });
    text.addEventListener('keydown', e => {
      e.stopPropagation();
      if (e.isComposing) return;
      if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); this.finish(); this.draw(); if (e.metaKey || e.ctrlKey) this.send(); }
      else if (e.key === 'Escape') { e.preventDefault(); this.finish(); this.draw(); }
    });
    card.addEventListener('click', e => {
      if (e.target.closest('[data-drop]')) pin.text = '';
      else if (!e.target.closest('[data-ok]')) return;
      this.finish(); this.draw();
    });
    this.draw();
    text.focus({ preventScroll: true });
  },
  // A pin left without words is one put by mistake.
  finish() {
    this.card?.remove(); this.card = null; this.at = null;
    this.pins = this.pins.filter(p => p.text.trim());
  },
  draw() {
    if (!this.el) return;
    this.el.querySelector('[data-marks]').innerHTML = this.pins.map(p => `<div class="mark" style="${boxed(p.on)}"></div><div class="pin${p === this.at ? ' on' : ''}" style="left:${pct(p.on.x)};top:${pct(p.on.y)}">${p.n}</div>`).join('');
    this.bars();
  },
  bars() {
    if (!this.bar) return;
    const n = this.pins.filter(p => p.text.trim()).length;
    if (this.view) this.bar.innerHTML = `<span>Note ${this.view.n}, as you pinned it</span><button class="btn" data-cancel>Back to live</button>`;
    else this.bar.innerHTML = `<span>${n ? `${n} note${n > 1 ? 's' : ''}` : 'Click what is wrong'}</span><button class="btn" data-cancel>Cancel</button><button class="btn primary${n ? '' : ' none'}" data-send title="Send to agent" ${n && !this.sending ? '' : 'disabled'}>${this.sending ? 'Sending…' : 'Send<i>&nbsp;to agent</i>'}</button>`;
  },
  // The screen at its own size, with the boxes and numbers on it.
  marked() {
    const img = this.el.querySelector('img'), c = document.createElement('canvas'), ctx = c.getContext('2d');
    const w = c.width = img.naturalWidth, h = c.height = img.naturalHeight, k = Math.min(w, h) / 390;
    ctx.drawImage(img, 0, 0);
    ctx.textAlign = 'center'; ctx.textBaseline = 'middle'; ctx.font = `600 ${13 * k}px system-ui, sans-serif`;
    for (const p of this.pins) {
      ctx.beginPath(); ctx.roundRect(p.on.x * w, p.on.y * h, p.on.w * w, p.on.h * h, 6 * k);
      ctx.lineWidth = 5 * k; ctx.strokeStyle = '#fff'; ctx.stroke();
      ctx.lineWidth = 2.5 * k; ctx.strokeStyle = '#e5484d'; ctx.stroke();
    }
    for (const p of this.pins) {
      const r = 12 * k, x = Math.max(r * 1.2, p.on.x * w), y = Math.max(r * 1.2, p.on.y * h);
      ctx.beginPath(); ctx.arc(x, y, r * 1.18, 0, 7); ctx.fillStyle = '#fff'; ctx.fill();
      ctx.beginPath(); ctx.arc(x, y, r, 0, 7); ctx.fillStyle = '#e5484d'; ctx.fill();
      ctx.fillStyle = '#fff'; ctx.fillText(p.n, x, y + k * .5);
    }
    return c.toDataURL('image/png');
  },
  async send() {
    if (this.sending) return;
    this.finish();
    if (!this.pins.length) return this.draw();
    this.sending = true; this.draw();
    const n = this.pins.length, el = this.el;
    try {
      const { text } = await post('api/notes', { host: SIM.host, udid: SIM.udid, device: SIM.device.name, picture: this.marked(), notes: this.pins });
      tell({ kind: 'sim.ask', text });
      SIM.log('note', `Sent ${n} note${n > 1 ? 's' : ''} to the agent`);
      // Cancelled meanwhile, the screen frozen now is another draft, which stays.
      if (this.el === el) this.close();
      showPane('notes');
    } catch (e) { SIM.emit('toast', `Couldn't send the notes: ${esc(e.message)}`); }
    this.sending = false; this.bars();
  },
};

PANES.push({
  key: 'notes', title: 'Notes',
  html: () => '<div class="list" data-notes></div>',
  mount(root) {
    root.addEventListener('click', async e => {
      if (e.target.closest('[data-freeze]')) return STILL.freeze();
      const row = e.target.closest('[data-n]'); if (!row) return;
      const note = notesHere().find(n => n.n === Number(row.dataset.n)), act = e.target.closest('[data-do]')?.dataset.do;
      if (!note) return;
      if (!act) { if (!getSelection().toString() && SIM.live) STILL.show(`api/file?path=${encodeURIComponent(note.picture)}`, note); return; }
      try {
        const { text } = await post('api/note', { host: note.host, udid: note.udid, n: note.n, do: act });
        if (text) { tell({ kind: 'sim.ask', text }); SIM.emit('toast', `${ic('check', 14)}Sent to the agent`); }
      } catch (err) { SIM.emit('toast', esc(err.message)); }
    });
  },
});
function renderNotes() {
  const notes = notesHere(), open = notes.filter(n => n.state === 'open').length, asks = notes.filter(n => n.state === 'asks').length;
  badge('notes', asks || open, asks ? 'warn' : '');
  $('[data-notes]').innerHTML = notes.length ? notes.slice().reverse().map(n => `<div class="nt ${n.state}" data-n="${n.n}">
      <span class="num">${n.state === 'fixed' ? ic('checkSeal', 14) : n.n}</span>
      <div class="m"><div class="tx">${esc(n.text)}</div><div class="on"><span class="ell">${n.state === 'fixed' ? `Note ${n.n} · ` : ''}${esc(saying(n.on))}</span><span class="ac"><button data-do="reopen">${n.state === 'fixed' ? 'Not fixed' : 'Send again'}</button><button data-do="remove">Remove</button></span></div>
        ${n.state === 'open' ? '' : `<div class="re"><b>${esc(n.by || 'Agent')}${n.state === 'asks' ? ' needs you' : ' fixed it'}</b>${n.reply ? `<br>${esc(n.reply)}` : ''}</div>`}</div></div>`).join('')
    : `<div class="hint"><b>Show the agent what's wrong</b>Freeze the screen, click each problem and write what should change. The agent fixes it and closes the note.<br><button class="btn" data-freeze ${SIM.live ? '' : 'disabled'}>${ic('note', 14)}Freeze the screen</button></div>`;
}
EV_ICON.note = 'note';
DOCK.push({ key: 'note', icon: 'note', tip: 'Freeze and pin notes', run: () => STILL.freeze() });

let closedBefore = null;
SIM.listeners.push(what => {
  if (what === 'desk' || what === 'device') renderNotes();
  if (what === 'device' && !SIM.live) STILL.close();
  if (what !== 'desk') return;
  const closed = new Map(DESK.notes.filter(n => n.state !== 'open').map(n => [`${n.host}/${n.udid}/${n.n}`, n]));
  if (closedBefore) for (const [k, n] of closed) if (closedBefore.get(k)?.state !== n.state && here(n)) {
    SIM.log('note', `${n.by || 'Agent'} ${n.state === 'asks' ? 'needs you on' : 'fixed'} note ${n.n}`);
    SIM.emit('toast', `${ic(n.state === 'asks' ? 'warn' : 'check', 14)}${esc(n.by || 'Agent')} ${n.state === 'asks' ? 'needs you on' : 'fixed'} note ${n.n}`);
  }
  closedBefore = closed;
});
addEventListener('keydown', e => { if (e.key === 'Escape' && STILL.el && !STILL.card) { e.preventDefault(); STILL.close(); } });
