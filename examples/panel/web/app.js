'use strict';

// 状態は、/events から毎回すべて届く。画面は、それを写すだけで、自分では覚えない。
// 届いた文字は textContent で入れる。HTMLとして読ませない。

const $ = (id) => document.getElementById(id);

const phases = {
  offline: 'つながっていません',
  asking: '許可を待っています',
  refused: '許可がありません',
  ready: 'つながっています',
  reconnecting: 'つなぎ直しています',
};

function show(element, text) {
  element.textContent = text;
  element.hidden = !text;
}

let errorTimer;
function fail(text) {
  show($('error'), text);
  clearTimeout(errorTimer);
  errorTimer = setTimeout(() => show($('error'), ''), 8000);
}

async function post(path, data = {}) {
  try {
    const res = await fetch('/api/' + path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    });
    if (!res.ok) fail((await res.json()).error);
  } catch {
    fail('操作盤のプログラムから、返事がありません');
  }
}

// latest は、前の返事を待ち、その間に変わった分は、最新の値だけを送る。
function latest(path) {
  let busy = false;
  let waiting = null;
  return async (data) => {
    waiting = data;
    if (busy) return;
    busy = true;
    while (waiting) {
      const next = waiting;
      waiting = null;
      await post(path, next);
    }
    busy = false;
  };
}
const sendColor = latest('tint');
const sendWind = latest('wind');

// buttons は、中身が変わったときだけ作り直す。押している途中のボタンを消さないため。
function buttons(id, list, make) {
  const box = $(id);
  const key = JSON.stringify(list);
  if (box.dataset.key === key) return;
  box.dataset.key = key;
  const focused = [...box.children].indexOf(document.activeElement);
  box.replaceChildren(...list.map((item) => {
    const button = document.createElement('button');
    button.type = 'button';
    make(button, item);
    return button;
  }));
  if (focused >= 0) box.children[focused]?.focus();
  $('no-' + id).hidden = list.length > 0;
}

let dragging = false; // つまみを動かしている間は、届いた値で上書きしない

function render(s) {
  document.body.className = s.phase;
  $('phase-text').textContent = phases[s.phase] ?? s.phase;
  $('model').textContent = s.modelLoaded ? s.model : s.phase === 'ready' ? 'モデルが読み込まれていません' : '操作盤';
  $('demo').hidden = !s.demo;
  $('message-text').textContent = s.message;
  $('message').hidden = !s.message;
  $('ask').hidden = s.phase !== 'refused';
  show($('notice'), [s.notice, s.stale].filter(Boolean).join(' '));
  $('controls').disabled = s.phase !== 'ready';

  buttons('hotkeys', s.hotkeys ?? [], (button, h) => {
    button.textContent = h.name || '(名前なし)';
    button.title = h.type;
    button.onclick = () => post('hotkey', { id: h.id });
  });
  buttons('expressions', s.expressions ?? [], (button, e) => {
    button.textContent = e.name;
    button.setAttribute('aria-pressed', e.active);
    button.onclick = () => post('expression', { file: e.file, active: !e.active });
  });

  if (document.activeElement !== $('color') || !s.color) $('color').value = s.color || '#ffffff';
  $('color-reset').disabled = !s.color;

  const usable = !s.wind.unavailable;
  $('wind-on').checked = s.wind.on;
  $('wind-on').disabled = !usable && !s.wind.on;
  $('wind-strength').disabled = !usable;
  if (!dragging && s.wind.on) $('wind-strength').value = s.wind.strength;
  $('wind-value').textContent = $('wind-strength').value;
  show($('wind-note'), s.wind.unavailable || s.wind.stopped);

  $('log').replaceChildren(...(s.log ?? []).map((entry) => {
    const item = document.createElement('li');
    const name = document.createElement('span');
    const time = document.createElement('time');
    name.textContent = entry.name;
    time.dateTime = entry.time;
    time.textContent = new Date(entry.time).toLocaleTimeString('ja-JP');
    item.append(name, time);
    return item;
  }));
  $('no-log').hidden = (s.log ?? []).length > 0;
}

$('ask').onclick = () => post('permission');
$('color').oninput = () => sendColor({ color: $('color').value });
$('color-reset').onclick = () => sendColor({ color: '' });

const wind = () => sendWind({ on: $('wind-on').checked, strength: Number($('wind-strength').value) });
$('wind-on').onchange = wind;
$('wind-strength').oninput = () => {
  dragging = true;
  $('wind-value').textContent = $('wind-strength').value;
  if ($('wind-on').checked) wind();
};
$('wind-strength').onchange = () => { dragging = false; };

const events = new EventSource('/events');
events.onmessage = (e) => render(JSON.parse(e.data));
events.onerror = () => { // つなぎ直しは、ブラウザが行う
  document.body.className = 'offline';
  $('phase-text').textContent = '操作盤のプログラムが止まっています';
  $('controls').disabled = true;
  $('ask').hidden = true;
  // 止まっている間にブラウザがあきらめたら、開き直す。
  if (events.readyState === EventSource.CLOSED) setTimeout(() => location.reload(), 2000);
};
