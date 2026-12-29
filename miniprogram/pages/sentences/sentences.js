// 造句：看中文写整句。
//
// 判句走 /api/judge-sentence（服务端：字面一致直接判对，字面不一致才问模型）。
// 模型判一句要几秒，所以「对答案」是**并行**发所有已写的句子，不是一句句排队。

const app = getApp();
const trial = require('../../utils/trial.js');
const track = require('../../utils/track.js');

Page({
  data: {
    date: '',
    items: [],
    loading: true,
    err: '',
    grading: false,
    submitting: false,
    // 体验版：3 句固定的示范题，能写能判，不落档案（/api/record 不在白名单里）
    readOnly: false,
    // 试用态（未登录）：输入框锁死，点一下弹登录浮层 —— 详见 utils/trial.js
    trial: true, // ⚠️ 默认锁：onShow / 广播同步到真身份才解开（见 utils/trial.js）
    needLogin: false,
    // 离线态：读本地缓存的当天造句题，能写、能本地记草稿，不判句、不提交。
    offline: false
  },

  // 冷启动领试用身份是异步的，进页面那一刻可能还没拿到 —— onShow 里每次同步一次
  onShow() {
    trial.sync.call(this);
    track.enter('sentence');
  },
  syncTrial: trial.sync, // 身份变了由 app.broadcastIdentity() 叫到
  onTapLocked: trial.onTapLocked,
  closeLogin: trial.closeLogin,
  goLogin: trial.goLogin,
  noop: trial.noop,


  onLoad() {
    this.load();
  },

  load() {
    this.setData({ loading: true, err: '' });
    // 断网直接读本地副本，不发请求 —— 否则 wx.request 会白等一次超时。
    if (app.isOffline()) {
      const cached = app.offline.loadPlan('sentences');
      if (cached) { this.renderPlan(cached, true); return; }
      this.setData({ loading: false, err: '当前离线，且没有当天造句题副本' });
      return;
    }
    // 不传 date，同列表复习：日期由服务器定，避免跨时区的只读分支。
    app.request('/api/plan?mode=sentences', 'GET', {}, true)
      .then((res) => {
        app.offline.savePlan('sentences', res); // 联网成功顺手存副本，线上行为不变
        this.renderPlan(res, false);
      })
      .catch((e) => {
        // 只有网络类失败才降级；401 / 业务错误照旧显示。
        const msg = (e && e.message) || '';
        if (!/^request:fail|^网络错误|timeout|timed out/i.test(msg)) {
          this.setData({ err: msg, loading: false });
          return;
        }
        const cached = app.offline.loadPlan('sentences');
        if (cached) this.renderPlan(cached, true);
        else this.setData({ err: '网络不可用，且没有当天造句题副本', loading: false });
      });
  },

  renderPlan(res, fromCache) {
    const list = res.sentences || [];
    const items = list.map((s, i) => ({
      number: s.number || i + 1,
      chinese: s.chinese || '',
      note: s.note || '',    // 题面说明（语体等），只展示不判分
      answer: s.answer || '', // 原句，提交时用来定位
      input: '',
      correct: false,
      graded: false,
      reason: ''
    }));
    this.setData({
      items, date: res.date || '', loading: false,
      readOnly: !!res.read_only, offline: !!fromCache
    });
    this.applyLocalDraft();
  },

  // 草稿回填：本地队列（断网写的）优先，联网再拉服务端那份 —— 跟网页一样，
  // 手机上写一半、电脑上接着写（反之亦然）。本地 items 也带 prompt 原句指纹。
  applyLocalDraft() {
    const date = this.data.date;
    if (!date) return;
    this.patchDraft(app.offline.localDraftItems(date, 'sentences'));
    if (app.isOffline()) return;
    const q = '?mode=sentences&date=' + encodeURIComponent(date);
    app.request('/api/draft' + q, 'GET', {}, true)
      .then((res) => {
        // 断网遗留、还没同步上去的本地草稿优先，别被云端旧内容盖回去。
        if (app.offline.hasPending(date, 'sentences')) return;
        this.patchDraft((res && res.draft && res.draft.items) || []);
      })
      .catch(() => { /* 读不到草稿 = 没有，不影响练习 */ });
  },

  // 跟 web/sentence.js 的 loadDraft 同一套：题号对得上、原句却换了就跳过，
  // 免得上一批写的句子糊到这一批上。answer 字段装的是学生写的句子。
  patchDraft(items) {
    if (!items || !items.length) return;
    const by = {};
    items.forEach((x) => { by[x.number] = x; });
    const patch = {};
    this.data.items.forEach((it, i) => {
      const x = by[it.number];
      if (!x || (x.prompt && x.prompt !== it.answer)) return;
      const p = 'items[' + i + '].';
      if (x.answer) patch[p + 'input'] = x.answer;
      if (x.unknown) { patch[p + 'graded'] = true; patch[p + 'correct'] = false; }
      else if (x.manual) { patch[p + 'graded'] = true; patch[p + 'correct'] = true; }
      else if (x.judge && x.judge.v === 2) {
        patch[p + 'graded'] = true;
        patch[p + 'correct'] = !!x.judge.correct;
        patch[p + 'reason'] = String(x.judge.reason || '');
      }
      if (typeof x.tu === 'boolean') patch[p + 'targetUsed'] = x.tu;
    });
    if (Object.keys(patch).length) this.setData(patch);
  },

  scheduleDraft() {
    clearTimeout(this._draftTimer);
    this._draftTimer = setTimeout(() => this.saveLocalDraft(), 1200);
  },

  saveLocalDraft() {
    if (!this.data.date || this.data.readOnly) return;
    // 字段对齐 web/sentence.js 的 draftItem：prompt 是原句指纹，
    // 否则小程序上传会整份覆盖掉网页草稿的指纹和判分结论。
    const items = this.data.items.map((it) => {
      const x = {
        number: it.number, answer: it.input || '', prompt: it.answer,
        unknown: false, manual: false
      };
      if (typeof it.targetUsed === 'boolean') x.tu = it.targetUsed;
      if (it.graded && it.input) {
        x.judge = { v: 2, correct: !!it.correct, reason: it.reason || '', pv: '' };
      }
      return x;
    });
    app.offline.saveDraft(app, this.data.date, 'sentences', items);
  },

  // 跟单词练习一样：提交成功后把服务端草稿和本地副本一起清掉，
  // 否则下次进来会把已交过的句子又回填出来。
  clearDraft() {
    clearTimeout(this._draftTimer);
    if (!this.data.date) return;
    const q = '?mode=sentences&date=' + encodeURIComponent(this.data.date);
    app.request('/api/draft' + q, 'DELETE', {}, true).catch(() => {});
    app.offline.clearDraft(this.data.date, 'sentences');
  },

  onUnload() {
    clearTimeout(this._draftTimer);
    // 防抖还没触发就离开页面，把最后输入强制落盘 —— 断网尤其不能丢。
    if (this.data.date && !this.data.readOnly) this.saveLocalDraft();
  },

  onInput(e) {
    const i = e.currentTarget.dataset.index;
    const patch = {};
    patch['items[' + i + '].input'] = e.detail.value;
    patch['items[' + i + '].graded'] = false;
    this.setData(patch);
    this.scheduleDraft();
  },

  // 输入框失焦 → 自动判当前这一条。触发方式跟 web 的回车不同（小程序 textarea
  // 没有 confirm），判分口径对齐 web/sentence.js 的 grade(i)：空输入/已判/离线/
  // 试用态不判；服务端字面一致直接判对、不一致才问模型；结论回来前改过字就丢弃；
  // 结论写进草稿，刷新回来还是同一个结论。
  onBlur(e) {
    const i = e.currentTarget.dataset.index;
    this.gradeOne(i);
  },

  gradeOne(i) {
    track.action('grade_sentence');
    if (app.isOffline() || trial.locked(this) || this.data.readOnly) return Promise.resolve();
    const it = this.data.items[i];
    if (!it) return Promise.resolve();
    const snapshot = (it.input || '').trim();
    if (!snapshot || it.graded) return Promise.resolve();
    return app.request('/api/judge-sentence', 'POST', {
      answer: it.answer, chinese: it.chinese, input: snapshot
    }, true).then((res) => {
      const cur = this.data.items[i];
      // 铁律：换了题或改了字，旧结论一律丢弃，绝不糊到新句子上。
      if (!cur || cur.answer !== it.answer || (cur.input || '').trim() !== snapshot) return;
      const p = 'items[' + i + '].';
      const patch = {};
      patch[p + 'graded'] = true;
      patch[p + 'correct'] = !!res.correct;
      patch[p + 'reason'] = res.reason || '';
      patch[p + 'targetUsed'] =
        (typeof res.target_used === 'boolean') ? res.target_used : null;
      this.setData(patch);
      this.saveLocalDraft();
    }).catch(() => {});   // 判不出来不打断练习，按草稿里的输入继续
  },

  grade() {
    // 离线态不判句（老师 2026-12-03 定的口径），输入已经落在本地草稿里。
    if (app.isOffline()) {
      wx.showToast({ title: '离线中，联网后再对答案', icon: 'none' });
      return Promise.reject(new Error('offline'));
    }
    // 试用态：不响应真实动作，弹登录浮层（按钮层已经置灰，这里是双保险）
    if (trial.locked(this)) { this.onTapLocked(); return Promise.resolve(); }
    const items = this.data.items;
    const targets = [];
    items.forEach((it, i) => {
      if ((it.input || '').trim() !== '') targets.push(i);
    });
    if (!targets.length) {
      wx.showToast({ title: '还没写句子', icon: 'none' });
      return Promise.resolve();
    }

    this.setData({ grading: true });
    wx.showLoading({ title: '判 ' + targets.length + ' 句' });

    return Promise.all(targets.map((i) => {
      const it = items[i];
      return app.request('/api/judge-sentence', 'POST', {
        answer: it.answer,
        chinese: it.chinese,
        input: it.input
      }, true).then((res) => ({ i, res }))
        .catch((e) => ({ i, res: { correct: false, reason: e.message } }));
    })).then((outs) => {
      wx.hideLoading();
      const patch = {};
      outs.forEach((o) => {
        patch['items[' + o.i + '].graded'] = true;
        patch['items[' + o.i + '].correct'] = !!o.res.correct;
        patch['items[' + o.i + '].reason'] = o.res.reason || '';
        // 锚点词归因（服务端算好）。老服务端不返回 → null → 提交时省略 → 跳过记账
        patch['items[' + o.i + '].targetUsed'] =
          (typeof o.res.target_used === 'boolean') ? o.res.target_used : null;
      });
      patch.grading = false;
      this.setData(patch);
      // 结论跟着草稿走（跟 web 一致），刷新回来判定不漂移。
      this.saveLocalDraft();
    });
  },

  submit() {
    track.action('commit_sentence');
    // 离线态不判句、不提交；写过的句子已经落在本地，联网会自动同步草稿。
    if (app.isOffline()) {
      wx.showToast({ title: '离线中，句子已存本地', icon: 'none' });
      return;
    }
    // 体验版不落档案 —— 双保险：按钮层已经藏了，这里再挡一次
    if (this.data.readOnly || trial.locked(this)) {
      this.onTapLocked();
      return;
    }
    const items = this.data.items;
    const written = items.filter((it) => (it.input || '').trim() !== '');
    if (!written.length) {
      wx.showToast({ title: '还没写句子', icon: 'none' });
      return;
    }
    // 写了没判的就先判一遍再落库 —— 跟列表复习同一条红线。
    if (written.some((it) => !it.graded)) {
      this.grade().then(() => this.doSubmit()).catch(() => {});
      return;
    }
    this.doSubmit();
  },

  doSubmit() {
    // 双保险：submit() 已拦过，这里再挡一次。
    if (app.isOffline()) {
      wx.showToast({ title: '离线中，句子已存本地', icon: 'none' });
      return;
    }
    const done = this.data.items.filter((it) => it.graded);
    if (!done.length) {
      wx.showToast({ title: '先对答案再提交', icon: 'none' });
      return;
    }
    this.setData({ submitting: true });
    app.request('/api/record', 'POST', {
      plan_date: this.data.date,
      language: 'ja',
      sentence_results: done.map((it) => {
        const r = {
          number: it.number,
          correct: it.correct,
          answer: it.answer,
          chinese: it.chinese
        };
        // 锚点词归因随提交带回；老服务端不返回时省略该字段 → 服务端跳过记账
        if (typeof it.targetUsed === 'boolean') r.target_used = it.targetUsed;
        return r;
      })
    }, true)
      .then(() => {
        this.setData({ submitting: false });
        // 交完清掉服务端 + 本地草稿，否则下次会把已交的句子又回填出来。
        this.clearDraft();
        const ok = done.filter((it) => it.correct).length;
        wx.showToast({
          title: '提交 ' + done.length + ' 句 · 对 ' + ok + ' 错 ' + (done.length - ok),
          icon: 'none', duration: 1500
        });
        // 部分提交 → 服务端剪枝后只剩没写的句；全交完 → 删 plan 换新一批。
        // 跟 web/sentence.js 一样自动重拉，不用点弹窗。
        setTimeout(() => this.load(), 900);
      })
      .catch((e) => {
        this.setData({ submitting: false });
        wx.showToast({ title: e.message, icon: 'none' });
      });
  }
});
