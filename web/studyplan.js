// 学习计划（web 端）。跟小程序共用 /api/study-plan 和同一份规则文案。
//
// ⚠️ 全局只留一个顶层符号 jrpStudyPlan：web/*.js 是老式多 script 全局挂载，
// 顶层 function 会覆盖先加载文件里的同名 var（2026-09-21 出过整站白屏事故）。

var jrpStudyPlan = {
  books: [],
  settings: {},
  effective: {},
  rules: [],
  readOnly: false,
  loaded: false,

  // 首页提示条：没设置过才显示，不拦出题。
  boot: function () {
    var self = this;
    var go = el('spNoticeGo');
    if (go) {
      go.addEventListener('click', function () { app.go('settings'); });
    }
    var save = el('spSave');
    if (save) {
      save.addEventListener('click', function () { self.save(); });
    }
    this.fetch().then(function (d) {
      self.apply(d);
      var unset = !d.settings || !d.settings.books || !d.settings.books.length;
      var notice = el('spNotice');
      if (notice) notice.classList.toggle('hidden', !unset);
    }).catch(function (e) {
      if (!app.isLoginError(e)) console.warn('学习计划加载失败', e);
    });
  },

  fetch: function () { return app.api('/api/study-plan'); },

  apply: function (d) {
    this.books = d.books || [];
    this.settings = d.settings || {};
    this.effective = d.effective || {};
    this.rules = d.rules || [];
    this.readOnly = !!d.read_only;
    this.loaded = true;
    this.render();
  },

  load: function () {
    var self = this;
    this.fetch().then(function (d) { self.apply(d); })
      .catch(function (e) {
        if (!app.isLoginError(e)) el('spMsg').textContent = '加载失败：' + e.message;
      });
  },

  render: function () {
    if (!el('spBooks')) return;
    var self = this;
    var chosen = this.settings.books || this.effective.books || [];
    var box = el('spBooks');
    box.innerHTML = '';
    this.books.forEach(function (b) {
      var label = document.createElement('label');
      label.style.display = 'block';
      var cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.value = b.id;
      cb.checked = chosen.indexOf(b.id) >= 0;
      cb.disabled = self.readOnly;
      label.appendChild(cb);
      label.appendChild(document.createTextNode(' ' + esc(b.name || b.id)));
      box.appendChild(label);
    });
    var daily = el('spDailyNew');
    daily.value = this.settings.daily_new || this.effective.daily_new || 20;
    daily.disabled = this.readOnly;
    var save = el('spSave');
    save.disabled = this.readOnly;

    var eff = this.effective || {};
    el('spProgress').textContent = '当前学到第 ' + (eff.lesson || 0) + ' 课 · 每天至少 ' +
      (eff.daily_new || 20) + ' 个新词' + (this.readOnly ? '（体验版固定范围）' : '');
    renderSummary(el('spSummary'), [
      { label: '当前进度', value: '第 ' + (eff.lesson || 0) + ' 课' },
      { label: '每日新词', value: eff.daily_new || 20 }
    ]);
    var rules = el('spRules');
    rules.innerHTML = '';
    this.rules.forEach(function (t) {
      var li = document.createElement('li');
      li.textContent = t;
      rules.appendChild(li);
    });
  },

  save: function () {
    var self = this;
    var books = [];
    Array.prototype.forEach.call(el('spBooks').querySelectorAll('input:checked'), function (cb) {
      books.push(cb.value);
    });
    var n = parseInt(el('spDailyNew').value, 10);
    var msg = el('spMsg');
    msg.textContent = '';
    app.api('/api/study-plan', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ books: books, daily_new: n })
    }).then(function (d) {
      self.apply(d);
      msg.textContent = '已保存，明天出题按新设置来。以后想改教材或每天背多少个新词，点顶部「学习计划」就能改。';
      var notice = el('spNotice');
      if (notice) notice.classList.add('hidden');
      app.track('study_plan_save');
    }).catch(function (e) {
      msg.textContent = '保存失败：' + e.message;
    });
  }
};
