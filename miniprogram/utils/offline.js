// 小程序离线支持（2026-12-03 老师定）。
//
// 口径：断网不判分、不提交；但要能读题、答题、本地记草稿，联网后自动上传草稿。
//
// ⚠️ 「断网拉到题」技术上不成立 —— 题是 /api/plan 给的，断网必然请求失败。
// 所以做法是：联网成功时把当天 plan 整份落本地，断网直接读这份副本（24 小时内有效）。
//
// ⚠️ 服务端一个字节不动。草稿冲突判定全在前端：本地记「上次成功同步时服务端草稿的
// hash + 同步时刻」，联网恢复时先 GET 云端草稿比 hash —— 云端没被别处改过就上传；
// 改过则按最后修改时间，本地更晚才上传，否则丢弃本地并提示（老师确认的倾向）。
//
// 联网时行为完全不变：请求照发、草稿照 POST，只是成功后多写一份本地副本。

const VERSION = 1;
const PLAN_PREFIX = 'jrp_offline_plan|';
const DRAFT_PREFIX = 'jrp_offline_draft|';
const PLAN_TTL_MS = 24 * 60 * 60 * 1000; // 只缓存当天，跨天失效

let netOK = true;
const reconnectCbs = [];

function init() {
  try {
    wx.getNetworkType({
      success: (r) => { netOK = !!r && r.networkType !== 'none'; },
      fail: () => { netOK = true; } // 拿不到状态就当有网，交给请求失败兜底
    });
    wx.onNetworkStatusChange((r) => {
      const now = !!r && !!r.isConnected && r.networkType !== 'none';
      const cameBack = now && !netOK;
      netOK = now;
      if (cameBack) {
        reconnectCbs.forEach((cb) => { try { cb(); } catch (e) { /* 不让单个回调炸掉广播 */ } });
      }
    });
  } catch (e) { /* 老基础库没有这些 API 时保持「有网」 */ }
}

function isOffline() { return !netOK; }
function onReconnect(cb) { if (typeof cb === 'function') reconnectCbs.push(cb); }

function read(key) {
  try {
    const raw = wx.getStorageSync(key);
    if (!raw) return null;
    const o = typeof raw === 'string' ? JSON.parse(raw) : raw;
    return (o && o.v === VERSION) ? o : null;   // 旧版读到新格式直接忽略，方便回滚
  } catch (e) { return null; }
}

function write(key, obj) {
  try { wx.setStorageSync(key, JSON.stringify(Object.assign({ v: VERSION }, obj))); }
  catch (e) { /* 存储写满不该打断练习 */ }
}

// ---------- 题目副本 ----------

function savePlan(mode, payload) {
  if (!payload || !payload.date) return;
  write(PLAN_PREFIX + mode, { date: payload.date, mode: mode, savedAt: Date.now(), payload: payload });
}

// 只认 24 小时内的副本；过期返回 null，避免拿昨天的题当今天练。
function loadPlan(mode) {
  const rec = read(PLAN_PREFIX + mode);
  if (!rec || !rec.payload || Date.now() - (rec.savedAt || 0) > PLAN_TTL_MS) return null;
  return rec.payload;
}

// ---------- 草稿队列 ----------

function draftKey(date, mode) { return DRAFT_PREFIX + (date || '') + '|' + mode; }

// items 按题号排序后序列化，保证同一份内容 hash 稳定。
function hashItems(items) {
  const a = (items || []).slice().sort((x, y) => (x.number || 0) - (y.number || 0));
  const s = JSON.stringify(a.map((x) => [
    x.number || 0, x.answer || '', !!x.unknown, !!x.manual,
    x.input || '', x.chinese || ''
  ]));
  let h = 5381;
  for (let i = 0; i < s.length; i++) h = ((h << 5) + h + s.charCodeAt(i)) | 0;
  return String(h);
}

function readDraft(date, mode) { return read(draftKey(date, mode)); }

// 输入一律先落本地，再尝试上传。老记录里的同步基线要留着。
function writeDraft(date, mode, items) {
  const old = readDraft(date, mode) || {};
  const rec = {
    date: date, mode: mode, items: items || [],
    updatedAt: Date.now(), pending: true,
    serverHashAtSync: old.serverHashAtSync || '',
    syncedAt: old.syncedAt || 0
  };
  write(draftKey(date, mode), rec);
  return rec;
}

function markSynced(date, mode, items) {
  const old = readDraft(date, mode) || {};
  write(draftKey(date, mode), {
    date: date, mode: mode, items: items || old.items || [],
    updatedAt: old.updatedAt || Date.now(), pending: false,
    serverHashAtSync: hashItems(items || []), syncedAt: Date.now()
  });
}

function pendingDrafts() {
  let keys = [];
  try { keys = (wx.getStorageInfoSync().keys || []).filter((k) => k.indexOf(DRAFT_PREFIX) === 0); }
  catch (e) { return []; }
  const out = [];
  keys.forEach((k) => {
    const rec = read(k);
    if (rec && rec.pending && rec.date && rec.mode) out.push(rec);
  });
  return out;
}

// 取云端草稿的 hash；读不到（没草稿 / 网络仍不通）返回 null。
function cloudHash(app, date, mode) {
  const q = '?mode=' + encodeURIComponent(mode) + '&date=' + encodeURIComponent(date);
  return app.request('/api/draft' + q, 'GET', {}, true)
    .then((res) => hashItems((res && res.draft && res.draft.items) || []))
    .catch(() => null);
}

function postDraft(app, rec) {
  return app.request('/api/draft', 'POST', {
    date: rec.date, mode: rec.mode, items: rec.items
  }, true);
}

// 联网后逐条同步。返回结果供页面决定是否提示。
// ⚠️ 冲突口径（老师确认）：云端 hash 与上次同步基线一致 → 直接传；
// 不一致说明别的设备改过 → 只有本地 updatedAt 晚于上次同步时刻才传，否则丢弃本地。
function flush(app) {
  if (isOffline() || !app || typeof app.request !== 'function') {
    return Promise.resolve({ uploaded: 0, dropped: 0, skipped: true });
  }
  const list = pendingDrafts();
  let uploaded = 0, dropped = 0;
  let chain = Promise.resolve();
  list.forEach((rec) => {
    chain = chain.then(() => cloudHash(app, rec.date, rec.mode))
      .then((hash) => {
        if (hash === null) return;                    // 云端读不到，保留 pending 下次再试
        const cloudChanged = hash !== (rec.serverHashAtSync || '');
        const localNewer = (rec.updatedAt || 0) > (rec.syncedAt || 0);
        if (cloudChanged && !localNewer) {
          dropped++;
          // 丢弃本地：把本地 items 换成云端那份，pending 清掉
          const q = '?mode=' + encodeURIComponent(rec.mode) + '&date=' + encodeURIComponent(rec.date);
          return app.request('/api/draft' + q, 'GET', {}, true)
            .then((res) => {
              const cloudItems = (res && res.draft && res.draft.items) || [];
              markSynced(rec.date, rec.mode, cloudItems);
              try { wx.showToast({ title: '云端草稿更新，已保留云端', icon: 'none' }); } catch (e) {}
            })
            .catch(() => { /* 保留 pending，下次再试 */ });
        }
        return postDraft(app, rec).then(() => {
          uploaded++;
          markSynced(rec.date, rec.mode, rec.items);
        }).catch(() => { /* 保留 pending */ });
      });
  });
  return chain.then(() => ({ uploaded: uploaded, dropped: dropped, skipped: false }));
}

// 页面调这个：先落本地，在线就直接 POST —— 跟改造前完全一样，只多一次本地写入。
// 冲突判定放在 flush() 里，只在「联网恢复后同步断网遗留草稿」时才跑，
// 免得每敲一个字都多打一次 GET。
function saveDraft(app, date, mode, items) {
  if (!date) return;
  writeDraft(date, mode, items);
  if (isOffline() || !app || typeof app.request !== 'function') return;
  postDraft(app, { date: date, mode: mode, items: items })
    .then(() => markSynced(date, mode, items))
    .catch(() => { /* 失败保留 pending，联网恢复或下次输入再试 */ });
}

// 断网回填用：本地有草稿（含已同步的）就直接返回。
function localDraftItems(date, mode) {
  const rec = readDraft(date, mode);
  return (rec && rec.items && rec.items.length) ? rec.items : null;
}

// 只有「断网写的、还没同步上去」的本地草稿才允许盖过云端，
// 否则会破坏「电脑写一半、手机接着写」的跨设备回填。
function hasPending(date, mode) {
  const rec = readDraft(date, mode);
  return !!(rec && rec.pending);
}

// 提交成功后必须连本地一起清，不然下次断网会把已交完的答案又回填出来。
function clearDraft(date, mode) {
  try { wx.removeStorageSync(draftKey(date, mode)); } catch (e) {}
}

module.exports = {
  init: init,
  isOffline: isOffline,
  onReconnect: onReconnect,
  savePlan: savePlan,
  loadPlan: loadPlan,
  saveDraft: saveDraft,
  localDraftItems: localDraftItems,
  hasPending: hasPending,
  clearDraft: clearDraft,
  flush: flush,
  hashItems: hashItems
};
