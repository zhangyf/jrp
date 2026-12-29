// 列表复习 / 钉子户。
//
// 两个模式共用这一页：拉数据的接口不同（/api/plan vs /api/hard），
// 提交时 hard 标志不同，其余交互完全一样。
//
// 跟网页端对齐的三件事（web 是 list.js + practice.js 的 showReview/loadDraft）：
//   1. 回写后到期词被推到未来，/api/plan 会变空 —— 这时不是显示「没有要练的」，
//      而是拉 /api/review 当天快照，整页变只读回看（练了什么、哪题错都在）。
//   2. 写一半的答案存 /api/draft（COS），换设备能接着写；打开页面先回填草稿。
//   3. 填了答案但没判分就提交 = 白练 —— 提交前自动先判一次。
//
// ⚠️ 拉计划不传 date：日期由服务器定。传设备本地日期在东京（快 1 小时）
// 会把「今天」判成未来 → read_only → 回写题号映射不到词，白练。

const app = getApp();
const trial = require('../../utils/trial.js');
// 手册分级（三圆/二圆/一圆）的显示名与配色，跟词汇总表共用一份
const { splitCircle } = require('../../utils/circle.js');
// 词性符号（N / V1 / Aい…），跟词汇总表共用一份
const { posSymbol } = require('../../utils/pos.js');
const track = require('../../utils/track.js');

Page({
  data: {
    mode: 'words',
    date: '',
    // 试用态（未登录）：输入框锁死，点一下弹登录浮层 —— 详见 utils/trial.js
    trial: true, // ⚠️ 默认锁：onShow / 广播同步到真身份才解开（见 utils/trial.js）
    needLogin: false,
    items: [],
    loading: true,
    err: '',
    graded: false,
    submitting: false,
    summary: null,
    answered: 0,
    // 只读回看：今天已回写完（plan 空了）时整页不可编辑，
    // 显示当时的答案和对错 —— 跟 web 端列表模式的回看态一致。
    reviewOnly: false,
    // 第二轮：只练今天的错词。⚠️ 不回写 —— 同一个词一天只能进档案一次，
    // 回写两次会把艾宾浩斯间隔和 LastReview 各改一遍（web 的 list.js 同样处理）。
    requeue: false,
    // 体验版（试用账号）：题是服务端给的一套固定词，能写能判分，
    // 但 /api/record 不在体验版白名单里 —— 提交按钮收掉，进度不落档案。
    readOnly: false,
    // 离线态：读的是本地缓存的当天题目副本，不判分、不提交。
    offline: false
  },

  onLoad(q) {
    const mode = q && q.mode === 'hard' ? 'hard' : 'words';
    this.setData({ mode });
    wx.setNavigationBarTitle({ title: mode === 'hard' ? '钉子户' : '列表复习' });
    this.load();
  },

  // 冷启动领试用身份是异步的，进页面那一刻可能还没拿到 —— onShow 里每次同步一次，
  // 登录页换了身份回来（试用 → 微信登录）也靠这一下把锁解开。
  onShow() {
    trial.sync.call(this);
    track.enter('practice');
  },
  syncTrial: trial.sync, // 身份变了由 app.broadcastIdentity() 叫到
  onTapLocked: trial.onTapLocked,
  closeLogin: trial.closeLogin,
  goLogin: trial.goLogin,
  noop: trial.noop,

  // 草稿 / 快照的模式名，跟服务端白名单（words / hard）对齐
  serverMode() {
    return this.data.mode === 'hard' ? 'hard' : 'words';
  },

  load() {
    this.setData({ loading: true, err: '', requeue: false });
    // 三种模式统一：直接拉当天 plan。服务端把 plan 锁在当天，提交一批就
    // 剪掉那几个词，没写的留在 plan 里、题号不变；plan 空（全交完）才由
    // loadPlan 转只读回看。
    // ⚠️ 过去 hard 分支先查快照、有快照就整页只读回看 —— 那正是部分提交后
    // 剩下的词不能再写的根因。已跟 web/hard.js 一起删掉。
    this.loadPlan(this.data.mode === 'hard' ? '/api/hard' : '/api/plan?mode=words');
  },

  loadPlan(path) {
    const mode = this.serverMode();
    // 断网直接读本地副本，不发请求 —— 否则 wx.request 会白等一次超时。
    if (app.isOffline()) {
      const cached = app.offline.loadPlan(mode);
      if (cached) { this.renderPlan(cached, true); return; }
      this.setData({ loading: false, err: '当前离线，且没有当天题目副本' });
      return;
    }
    app.request(path, 'GET', {}, true)
      .then((res) => {
        // 联网成功顺手存一份当天副本；线上行为完全不变。
        app.offline.savePlan(mode, res);
        this.renderPlan(res, false);
      })
      .catch((e) => {
        // 只有网络类失败才降级；401 / 业务错误照旧显示，别把鉴权问题伪装成离线。
        const msg = (e && e.message) || '';
        if (!/^request:fail|^网络错误|timeout|timed out/i.test(msg)) {
          this.setData({ err: msg, loading: false });
          return;
        }
        const cached = app.offline.loadPlan(mode);
        if (cached) this.renderPlan(cached, true);
        else this.setData({ err: '网络不可用，且没有当天题目副本', loading: false });
      });
  },

  renderPlan(res, fromCache) {
    const words = res.words || [];
    // 体验版：/api/plan /api/hard 会带 read_only + trial
    this.setData({
      date: res.date || '', readOnly: !!res.read_only, offline: !!fromCache
    });
    if (!words.length) {
      if (fromCache) {
        // 副本里这批题已经交完：离线不再去拉 /api/review，直接给个说明。
        this.setData({ loading: false, items: [], err: '离线副本里这批题已交完' });
        return;
      }
      // plan 空 = 今天的到期词都回写过了 → 拉当天快照只读回看。
      this.loadReview();
      return;
    }
    const items = words.map((w, i) => {
      const ci = splitCircle(w.circle);
      return {
        number: w.number || i + 1,
        word: w.word || '',
        definition: w.definition || '',
        group: w.group || '',
        status: w.status || '',
        pos: w.pos || '',
        sub: w.sub || '',
        posSym: posSymbol(w),
        note: w.note || '',
        circleDots: ci.dots,
        answer: '',
        correct: false,
        graded: false,
        unknown: false,
        manual: false
      };
    });
    this.setData({
      items, loading: false, graded: false, summary: null,
      answered: 0, reviewOnly: false
    });
    if (this.data.readOnly) return; // 体验版没有草稿，也不用回填
    this.loadDraft();
  },

  // 只读回看：GET /api/review?mode=words|hard（回写成功时服务端存的当天快照）。
  // 直接用快照里的判分结果，不重判 —— 回看显示的是当时发生了什么。
  loadReview() {
    app.request('/api/review?mode=' + this.serverMode(), 'GET', {}, true)
      .then((res) => {
        const r = res.review;
        if (!r || !r.items || !r.items.length) {
          this.setData({ loading: false, items: [], reviewOnly: false });
          wx.showToast({ title: '今天没有要练的', icon: 'none' });
          return;
        }
        this.applyReview(r);
      })
      .catch((e) => this.setData({ err: e.message, loading: false }));
  },

  // 「再练这 N 个错词」：回看态里的入口，跟 web 回看卡上那个按钮一个意思。
  // 只取判错的行（含主动标「不会」的），不回写 —— 见 data 里 requeue 的说明。
  onRequeue() {
    if (trial.locked(this)) { this.onTapLocked(); return; }
    const wrongs = this.data.items.filter((it) => !it.blank && !it.correct);
    if (!wrongs.length) {
      wx.showToast({ title: '今天没有错的词', icon: 'none' });
      return;
    }
    const items = wrongs.map((it) => ({
      number: it.number,
      word: it.word,
      definition: it.definition,
      group: it.group,
      status: it.status,
      pos: it.pos,
      sub: it.sub,
      posSym: it.posSym || '',
      note: it.note,
      circleDots: it.circleDots || [],
      answer: '',
      correct: false,
      graded: false,
      unknown: false,
      manual: false,
      blank: false
    }));
    this.setData({
      items,
      requeue: true,
      reviewOnly: false,
      graded: false,
      answered: 0,
      summary: null
    });
    wx.pageScrollTo({ scrollTop: 0, duration: 200 });
  },

  applyReview(r) {
    const items = r.items.map((x) => {
      const ci = splitCircle(x.circle);
      return {
        number: x.number,
        word: x.word || '',
        definition: x.definition || '',
        group: x.group || '',
        status: x.status || '',
        pos: x.pos || '',
        sub: x.sub || '',
        posSym: posSymbol(x),
        note: x.note || '',
        circleDots: ci.dots,
        answer: x.answer || '',
        // graded = 这题参与过判分（没写的行只是跳过，不算对错）
        graded: !x.blank,
        correct: !!x.correct,
        unknown: !!x.unknown,
        manual: !!x.manual,
        blank: !!x.blank
      };
    });
    const done = items.filter((i) => !i.blank);
    const ok = done.filter((i) => i.correct).length;
    this.setData({
      items,
      date: r.date || this.data.date,
      loading: false,
      reviewOnly: true,
      summary: {
        total: items.length, ok, wrong: done.length - ok,
        blank: items.length - done.length
      }
    });
  },

  // 草稿回填：GET /api/draft?mode=X&date=Y。手机写到一半、电脑上接着写（反之亦然）。
  // 只回填答案和「不会」；对错不存，判分时重算。
  loadDraft() {
    const date = this.data.date, mode = this.serverMode();
    const local = app.offline.localDraftItems(date, mode);
    const pending = app.offline.hasPending(date, mode);
    if (app.isOffline()) {
      if (local) this.applyDraft(local);
      return;
    }
    const q = '?mode=' + mode + '&date=' + encodeURIComponent(date);
    app.request('/api/draft' + q, 'GET', {}, true)
      .then((res) => {
        const cloud = (res.draft && res.draft.items) || [];
        // 只有「断网写的、还没同步」的本地草稿能盖过云端；
        // 否则保持跨设备回填（电脑写一半、手机接着写）。
        this.applyDraft(pending && local ? local : cloud);
      })
      .catch(() => { if (local) this.applyDraft(local); });
  },

  applyDraft(items) {
    if (!items || !items.length) return;
    const by = {};
    items.forEach((x) => { by[x.number] = x; });
    const patch = {};
    let hit = 0;
    this.data.items.forEach((it, i) => {
      const x = by[it.number];
      if (!x) return; // 词号对不上（换过题）就跳过
      if (x.answer) patch['items[' + i + '].answer'] = x.answer;
      if (x.unknown) {
        patch['items[' + i + '].unknown'] = true;
        patch['items[' + i + '].graded'] = true;
        patch['items[' + i + '].correct'] = false; // 标「不会」就是错
        patch['items[' + i + '].manual'] = false;
      }
      // 勾过「算对」的行没有可重算的对错（重判要跳过 manual），
      // correct 必须一并恢复，否则提交时会被当成未判漏掉。
      if (x.manual && !x.unknown) {
        patch['items[' + i + '].manual'] = true;
        patch['items[' + i + '].correct'] = true;
        patch['items[' + i + '].graded'] = true;
      }
      hit++;
    });
    if (!hit) return;
    this.setData(patch);
    this.refreshAnswered();
  },

  // 草稿保存：防抖 1.2 秒（跟 web 一致，每敲一个字发一次太吵）。
  // 静默失败 —— 草稿存不上不该打断练习。
  scheduleDraft() {
    if (this.data.reviewOnly || this.data.readOnly || !this.data.date) return;
    clearTimeout(this._draftTimer);
    this._draftTimer = setTimeout(() => this.saveDraft(), 1200);
  },

  saveDraft() {
    const items = this.data.items.map((it) => ({
      number: it.number,
      answer: it.answer || '',
      unknown: !!it.unknown,
      manual: !!it.manual
    }));
    // 先落本地（断网也不丢），在线时由 offline 内部按冲突口径上传。
    // 联网行为不变：还是 POST /api/draft，只是成功后多记一份本地同步基线。
    app.offline.saveDraft(app, this.data.date, this.serverMode(), items);
  },

  clearDraft() {
    clearTimeout(this._draftTimer);
    const q = '?mode=' + this.serverMode() + '&date=' + encodeURIComponent(this.data.date);
    app.request('/api/draft' + q, 'DELETE', {}, true).catch(() => {});
    // 本地副本一并清，否则下次断网会把已交完的答案又回填出来。
    app.offline.clearDraft(this.data.date, this.serverMode());
  },

  onUnload() {
    clearTimeout(this._draftTimer);
    // 防抖还没触发就离开页面时，把最后输入强制落盘 —— 断网尤其不能丢。
    if (!this.data.reviewOnly && !this.data.readOnly && this.data.date) this.saveDraft();
  },

  onInput(e) {
    const i = e.currentTarget.dataset.index;
    const patch = {};
    patch['items[' + i + '].answer'] = e.detail.value;
    // 改了答案就把这一行的判分状态整体作废，避免"改完还是上一次的结论"：
    //   graded/correct —— 不能留上一次的对错
    //   manual —— 勾过「算对」的也要清，否则重判会跳过它，改了等于没改
    //   unknown —— 写了答案就不再是「不会」
    patch['items[' + i + '].graded'] = false;
    patch['items[' + i + '].correct'] = false;
    patch['items[' + i + '].manual'] = false;
    patch['items[' + i + '].unknown'] = false;
    this.setData(patch);
    this.refreshAnswered();
    this.scheduleDraft();
  },

  // 输入框失焦时把这一题重判一次：改完立刻看到新对错，不用再点「对答案」。
  // 只发这一题（复用 regradeOne），别整屏重判把别处的人工改判冲掉。
  onBlur(e) {
    const i = e.currentTarget.dataset.index;
    const it = this.data.items[i];
    if (!it || it.graded || it.unknown) return;      // 已判过 / 标了不会，不用管
    if (!(it.answer || '').trim()) return;           // 没写答案没什么可判
    this.regradeOne(i);
  },

  onUnknown(e) {
    // 试用态：标「不会」也是往里写，跟输入框一个待遇 —— 点一下弹登录浮层
    if (trial.locked(this)) { this.onTapLocked(); return; }
    const i = e.currentTarget.dataset.index;
    const it = this.data.items[i];
    const patch = {};
    patch['items[' + i + '].unknown'] = !it.unknown;
    patch['items[' + i + '].graded'] = !it.unknown;
    patch['items[' + i + '].correct'] = false; // 标「不会」就是错
    patch['items[' + i + '].manual'] = false;  // 「不会」与「算对」互斥
    this.setData(patch);
    this.refreshAnswered();
    this.scheduleDraft();
  },

  // 「算对」：判错的行可以人工改判成对 —— 老师写了汉字被判错、或判分档位
  // 的问题，不是真不会。跟 web 的复选框一个意思（manual = 老师动过手）：
  //   · 勾上：按对记，重判时不覆盖
  //   · 取消：回到「按写的判」，这一题重新判一次
  // ⚠️ 主动标了「不会」的行不给改判（web 也是这样）。
  onPick(e) {
    if (trial.locked(this)) { this.onTapLocked(); return; }
    const i = e.currentTarget.dataset.index;
    const it = this.data.items[i];
    if (!it.manual) {
      this.setData({
        ['items[' + i + '].manual']: true,
        ['items[' + i + '].correct']: true,
        ['items[' + i + '].unknown']: false,
        ['items[' + i + '].graded']: true
      });
      this.scheduleDraft();
      return;
    }
    this.setData({ ['items[' + i + '].manual']: false });
    this.regradeOne(i);
    this.scheduleDraft();
  },

  // 取消「算对」后重判这一题（只发这一题，别整屏重判把别的改判冲掉）
  regradeOne(i) {
    if (app.isOffline()) return; // 断网不判分，别白发一次请求
    const it = this.data.items[i];
    const answer = (it.answer || '').trim();
    if (!answer) {
      // 没写答案就没什么可判的：恢复成「没写」
      this.setData({
        ['items[' + i + '].correct']: false,
        ['items[' + i + '].graded']: false
      });
      return;
    }
    app.request('/api/grade', 'POST', {
      mode: 'either',
      items: [{ word: it.word, answer: answer }]
    }, true)
      .then((res) => {
        this.setData({
          ['items[' + i + '].correct']: !!(res.results || [])[0],
          ['items[' + i + '].graded']: true
        });
      })
      .catch(() => {});
  },

  refreshAnswered() {
    const n = this.data.items.filter((it) => (it.answer || '').trim() !== '' || it.unknown).length;
    this.setData({ answered: n });
  },

  // 判分：整屏一次请求（不是每敲一个字打一次）。判分规则在服务端，跟网页同源。
  // 返回 Promise，提交时会串在前面 —— 「填了没判就回写 = 白练」这条红线靠它兜住。
  grade() {
    track.action(this.data.mode === 'hard' ? 'grade_hard' : 'grade_practice');
    // 离线态：只答题、记草稿，不判分（老师 2026-12-03 定的口径）。
    if (app.isOffline()) {
      wx.showToast({ title: '离线中，联网后再提交', icon: 'none' });
      return Promise.reject(new Error('offline'));
    }
    // 试用态：不响应真实动作，弹登录浮层（按钮层已经置灰，这里是双保险）
    if (trial.locked(this)) { this.onTapLocked(); return Promise.resolve(); }
    const items = this.data.items;
    const payload = {
      mode: 'either',
      items: items.map((it) => ({ word: it.word, answer: it.unknown ? '' : it.answer }))
    };
    wx.showLoading({ title: '判分中' });
    return app.request('/api/grade', 'POST', payload, true)
      .then((res) => {
        wx.hideLoading();
        const rs = res.results || [];
        const patch = {};
        items.forEach((it, i) => {
          // ⚠️ 只给「写了 / 标了不会」的行标 graded。以前整屏都标，空白行也变成
          // 「已判」，doSubmit 再按 graded 筛一遍就把没写的词全提交成答错
          // （2026-11-30 事故：228 题只写了 14 题，215 题被记错）。
          if ((it.answer || '').trim() === '' && !it.unknown) return;
          patch['items[' + i + '].graded'] = true;
          // ⚠️ 老师勾过「算对」的行不重判，否则手动改判会被冲掉
          if (it.manual) { patch['items[' + i + '].correct'] = true; return; }
          patch['items[' + i + '].correct'] = it.unknown ? false : !!rs[i];
        });
        patch.graded = true;
        this.setData(patch);
      })
      .catch((e) => {
        wx.hideLoading();
        wx.showToast({ title: e.message, icon: 'none' });
        throw e;
      });
  },

  submit() {
    track.action(this.data.mode === 'hard' ? 'commit_hard' : 'commit_practice');
    // 离线态不判分、不提交；草稿已经落在本地，联网会自动同步。
    if (app.isOffline()) {
      wx.showToast({ title: '离线中，答案已存本地', icon: 'none' });
      return;
    }
    // 体验版不落档案 —— 双保险：按钮层已经藏了，这里再挡一次
    if (this.data.readOnly || trial.locked(this)) {
      this.onTapLocked();
      return;
    }
    // 巩固轮不进档案 —— 双保险：按钮层已经藏了，这里再挡一次
    if (this.data.requeue) {
      wx.showToast({ title: '巩固轮不计入档案', icon: 'none' });
      return;
    }
    const items = this.data.items;
    // 同 doSubmit：别用 graded 判断「有没有写」，空白行被判过分也仍算没写。
    const touched = (it) => (it.answer || '').trim() !== '' || it.unknown;
    if (!items.some(touched)) {
      wx.showToast({ title: '还没写答案', icon: 'none' });
      return;
    }
    // 写了但还没判分的：先判一次再落库，别让老师多点一次。
    const pending = items.some((it) => !it.graded && ((it.answer || '').trim() !== '' || it.unknown));
    if (pending) {
      this.grade().then(() => this.doSubmit()).catch(() => {});
      return;
    }
    this.doSubmit();
  },

  doSubmit() {
    // 双保险：submit() 已拦过，这里再挡一次，避免别的入口绕过。
    if (app.isOffline()) {
      wx.showToast({ title: '离线中，答案已存本地', icon: 'none' });
      return;
    }
    const items = this.data.items;
    // ⚠️ 提交名单只认「真写了 / 标了不会」，绝不认 graded。
    // graded 是判分状态，草稿恢复、旧版本残留都可能把空白行标成已判；
    // 用它当提交名单会把没写的词当成答错写进档案（2026-11-30 事故）。
    const done = items.filter((it) => (it.answer || '').trim() !== '' || it.unknown);

    const wordResults = [];
    const reviewItems = [];
    done.forEach((it) => {
      const correct = it.unknown ? false : it.correct;
      wordResults.push({ number: it.number, correct: correct });
      reviewItems.push({
        number: it.number,
        word: it.word,
        definition: it.definition,
        group: it.group,
        status: it.status,
        answer: it.answer,
        correct: correct,
        unknown: !!it.unknown,
        manual: !!it.manual,
        blank: (it.answer || '').trim() === '' && !it.unknown
      });
    });

    this.setData({ submitting: true });
    app.request('/api/record', 'POST', {
      plan_date: this.data.date,
      language: 'ja',
      hard: this.data.mode === 'hard',
      word_results: wordResults,
      review_items: reviewItems
    }, true)
      .then(() => {
        this.setData({ submitting: false });
        // 已落库，草稿没用了 —— 不删的话下次打开会恢复出一堆早就写完的答案
        this.clearDraft();
        const ok = wordResults.filter((r) => r.correct).length;
        wx.showToast({
          title: '提交 ' + wordResults.length + ' 题 · 对 ' + ok + ' 错 ' + (wordResults.length - ok),
          icon: 'none', duration: 1500
        });
        // 自动重拉当天 plan 接着练，不用点弹窗（web 端同口径）。
        // 部分提交 → 服务端剪枝后只剩没写的词；全交完 → plan 空，loadPlan
        // 会转只读回看。
        setTimeout(() => this.load(), 900);
      })
      .catch((e) => {
        this.setData({ submitting: false });
        wx.showToast({ title: e.message, icon: 'none' });
      });
  }
});
