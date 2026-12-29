// 小程序端用户行为埋点（2026-12-29），对齐 web/track.js 的三类事件。
//
// 上报到 /api/event，服务端走 withUser 注入 uid，所以这里不用管身份。
// 与 web 的差别：没有 sendBeacon，用 app.request（wx.request 带 Bearer）；
// 断网先存本地、联网补发；**体验版 trial 一律不上报** —— 试用凭证匿名可领，
// 让它也能调写接口等于开门让人免费写 COS 对象（服务端白名单也明确不放写接口）。
//
// 事件名/字段与后端 api_analytics.go 对齐：
//   view_enter / view_leave（板块切换 + 停留毫秒）、action（核心动作）。

const offline = require('./offline.js');

const ENDPOINT = '/api/event';
const MAX_BATCH = 20;            // 与后端 analyticsEventMaxBatch 对齐
const FLUSH_MS = 3000;
const MAX_DUR = 24 * 60 * 60 * 1000;
const MAX_PENDING = 200;         // 离线最多攒 200 条，超出丢最旧的
const MAX_AGE_MS = 3 * 24 * 60 * 60 * 1000; // 服务端时间戳校验约 ±3 天
const PENDING_KEY = 'jrp_track_pending';

let appRef = null;
let queue = [];
let timer = null;
let curPage = null;
let curEnterAt = 0;
let sid = '';

try { sid = wx.getStorageSync('jrp_track_sid') || ''; } catch (e) { sid = ''; }
if (!sid) {
  sid = 's' + Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
  try { wx.setStorageSync('jrp_track_sid', sid); } catch (e) { /* 忽略 */ }
}

function now() { return Date.now(); }

// 只有拿到真会话凭证、且不是体验版，才允许写埋点。
function enabled() {
  return !!(appRef && appRef.globalData && appRef.globalData.token &&
    typeof appRef.isTrial === 'function' && !appRef.isTrial());
}

function readPending() {
  try {
    const v = wx.getStorageSync(PENDING_KEY);
    return Array.isArray(v) ? v : [];
  } catch (e) { return []; }
}

function writePending(list) {
  try { wx.setStorageSync(PENDING_KEY, list.slice(-MAX_PENDING)); } catch (e) { /* 忽略 */ }
}

function savePending(events) {
  if (!events.length) return;
  const list = readPending().concat(events);
  // 服务端会拒掉超过约 3 天的旧事件，先自己丢掉，别攒着反复失败
  const cutoff = now() - MAX_AGE_MS;
  writePending(list.filter((e) => e && e.t >= cutoff));
}

function post(events) {
  if (!enabled() || !events.length) return;
  appRef.request(ENDPOINT, 'POST', { events: events }, true)
    .catch(() => { savePending(events); }); // 尽力而为，失败留着下次补
}

function flush() {
  if (timer) { clearTimeout(timer); timer = null; }
  if (!queue.length) return;
  const batch = queue.splice(0, MAX_BATCH);
  if (offline.isOffline() || !enabled()) {
    savePending(batch);
  } else {
    post(batch);
  }
  if (queue.length) flush();
}

function flushPending() {
  if (offline.isOffline() || !enabled()) return;
  const pending = readPending();
  if (!pending.length) return;
  const cutoff = now() - MAX_AGE_MS;
  const fresh = pending.filter((e) => e && e.t >= cutoff);
  writePending([]);           // 先清，失败时 post 会重新攒回来
  for (let i = 0; i < fresh.length; i += MAX_BATCH) {
    post(fresh.slice(i, i + MAX_BATCH));
  }
}

function enqueue(ev) {
  if (!enabled()) return;
  ev.v = 1;
  ev.sid = sid;
  ev.t = now();
  queue.push(ev);
  if (queue.length >= MAX_BATCH) { flush(); return; }
  if (!timer) timer = setTimeout(flush, FLUSH_MS);
}

// 进入板块：先结算上一个板块的停留，再记新板块进入。
// 所以各页面只要在 onShow 调一句 enter，不需要单独写 onHide/onUnload。
function enter(page) {
  if (!page || !enabled() || curPage === page) return;
  leave();
  curPage = page;
  curEnterAt = now();
  enqueue({ e: 'view_enter', page: page });
}

function leave() {
  if (!curPage || !enabled()) return;
  const dur = Math.min(Math.max(now() - curEnterAt, 0), MAX_DUR);
  enqueue({ e: 'view_leave', page: curPage, dur: dur });
  curPage = null;
  curEnterAt = 0;
}

function action(act, page) {
  if (!act || !enabled()) return;
  enqueue({ e: 'action', act: act, page: page || curPage || '' });
}

function init(app) {
  appRef = app;
  offline.onReconnect(() => { flushPending(); flush(); });
  flushPending();
}

module.exports = {
  init: init,
  enter: enter,
  leave: leave,
  action: action,
  flush: flush
};
