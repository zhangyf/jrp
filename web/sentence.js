// 造句练习：看中文写日文，逐句即时比对，老师可以覆盖自动判定。
//
// 空白 = 没写 = 不判分、不进提交。想记的话老师得主动点「不会」——
// 那就按答错处理（跟写错一模一样，错句按 3/7/14 天重出）。

var sentence = {
  items: [],
  date: '',

  draftTimer: null,
  draftBar: null,

  // 当前生效的 prompt 版本（COS 模板 sha256 前 12 位）。
  //
  // ⚠️ 只用于展示/排查和探测服务有没有配模型，**不用来作废旧结论** ——
  // 草稿按天隔离，恢复只发生在同一天，按版本作废会让当天已判的句子全部重判。
  // 新规则从「新的一天」自然生效，不需要靠版本号强制刷新。
  promptVersion: '',

  fetchPromptVersion: function () {
    var self = this;
    return app.api('/api/judge-prompt').then(function (p) {
      if (p && p.version) self.promptVersion = String(p.version);
      if (p && p.enabled === false) app.llmEnabled = false;   // 服务端没配模型
    }).catch(function () {
      self.promptVersion = '';
    });
  },

  load: function () {
    var self = this;
    el('sentenceList').innerHTML = '';
    el('sentenceDone').classList.add('hidden');
    el('sentenceNext').classList.add('hidden');
    el('sentenceCommitResult').textContent = '';
    el('sentenceCommitResult').className = 'feedback';
    self.dropDraftBar();
    el('sentenceSummary').innerHTML = '<span class="chip muted">加载中…</span>';

    app.api('/api/plan?mode=sentences').then(function (d) {
      self.date = d.date;
      self.items = (d.sentences || []).map(function (s) {
        return { number: s.number, chinese: s.chinese, note: s.note || '', answer: s.answer,
                 input: '', correct: null, unknown: false, manual: false,
                 llm: false, llmReason: '', judging: false, pv: '' };
      });
      if (!self.items.length) {
        el('sentenceSummary').innerHTML = '<span class="chip warn">句库没建或为空</span>';
        return;
      }
      renderSummary(el('sentenceSummary'), [
        { label: '今天', value: self.items.length + ' 句' },
        { label: '提示', value: '长句自动判分仅供参考，逐句可改' }
      ]);
      el('sentenceList').innerHTML = self.items.map(function (s, i) {
        return '<div class="sentence-item" id="si-' + i + '">' +
          '<div class="cn"><b>' + s.number + '.</b> ' + esc(s.chinese) +
          '<button class="unk" data-i="' + i + '" aria-pressed="false">不会</button></div>' +
          (s.note ? '<div class="hint">' + esc(s.note) + '</div>' : '') +
          '<div class="row"><input type="text" data-i="' + i + '" autocomplete="off" spellcheck="false" placeholder="写日文，回车提交"></div>' +
          '<div class="ans"></div>' +
          '</div>';
      }).join('');
      el('sentenceList').classList.remove('hidden');
      el('sentenceDone').classList.remove('hidden');
      Array.prototype.forEach.call(el('sentenceList').querySelectorAll('input'), function (inp) {
        inp.addEventListener('keydown', function (e) {
          // IME 确认转换的那次 Enter（isComposing / keyCode 229）不能当提交：
          // 否则判分发生在打字/转换中途，留下一个过期的「错」，
          // 之后改字也只更新 input 不刷新判定 —— 「写的跟答案一样却判错」的根源。
          if (e.isComposing || e.keyCode === 229) return;
          if (e.key === 'Enter') self.grade(parseInt(inp.dataset.i, 10));
        });
        // 标了「不会」又写了字 —— 以写的为准，自动解除
        inp.addEventListener('input', function () {
          var i = parseInt(inp.dataset.i, 10);
          var s = self.items[i];
          s.input = inp.value.trim();
          if (s.unknown && s.input) {
            UNK.set(s, false);
            self.renderItem(i);
          }
          // 已经判过再改字：当场按字面重判，别留着旧结论。
          // 模型结论一律作废（想再问模型就再敲一次回车）—— 打字过程中
          // 每敲一个字都去问模型既不必要也费钱。
          if (!s.unknown && s.correct !== null && s.input) {
            s.llm = false; s.llmReason = ''; s.judging = false;
            s.correct = normSentence(s.input) === normSentence(s.answer);
            self.renderItem(i);
          }
          self.scheduleDraft();
        });
      });
      Array.prototype.forEach.call(el('sentenceList').querySelectorAll('button.unk'), function (btn) {
        btn.addEventListener('click', function () {
          self.toggleUnknown(parseInt(btn.dataset.i, 10));
        });
      });
      // 有没写完的草稿就回填。后端把当天的造句题锁定了，所以题号一定对得上。
      // 先拿 prompt 版本：草稿里存的模型结论要是旧规矩算的，作废重新问。
      self.fetchPromptVersion().then(function () { self.loadDraft(); });
    }).catch(function (e) {
      if (app.isLoginError(e)) return;
      el('sentenceSummary').innerHTML = '<span class="chip warn">' + esc(e.message) + '</span>';
    });
  },

  grade: function (i) {
    var self = this;
    var s = this.items[i];
    var inp = el('sentenceList').querySelector('input[data-i="' + i + '"]');
    s.input = inp.value.trim();
    if (!s.input) return;
    if (s.unknown) return;                 // 「不会」就是错，别再按写的重判
    // 重新提交 = 上一次的模型结论作废（改过字、或想再判一次）
    s.llm = false; s.llmReason = ''; s.judging = false;
    s.correct = normSentence(s.input) === normSentence(s.answer);
    this.renderItem(i);
    app.track('grade_sentence');
    // 字面一致就到此为止：0 延迟、不依赖外网，绝大多数句子走这条路。
    // 只有字面不一致才问模型 —— 每天最多 32 句（20 原文 + 12 回炉变形句），
    // 成本和延迟都无所谓。
    if (!s.correct && app.llmEnabled !== false) self.askJudge(i);
    // 自动跳到下一题
    var next = el('sentenceList').querySelector('input[data-i="' + (i + 1) + '"]');
    if (next) next.focus();
  },

  // 问模型：这句意思成立吗。只判意思，不判语法（规则写在后端 prompt 里）。
  //
  // 三条铁律：
  //  1. 模型挂了 / 没配密钥 → 退回字面判定，界面上多一行说明，练习照走。
  //  2. 结论回来了但句子已经被改过 → 丢弃，绝不把旧结论糊到新句子上。
  //  3. 结论存进草稿，刷新回来还是同一个结论（判定不漂移）。
  askJudge: function (i) {
    var self = this;
    var s = self.items[i];
    if (!s) return;
    var snapshot = s.input;      // 发出去时写的句子，回来时核对
    var answer = s.answer;
    s.judging = true;
    self.renderItem(i);

    app.api('/api/judge-sentence', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ answer: s.answer, chinese: s.chinese, input: snapshot })
    }).then(function (d) {
      if (d && d.enabled === false) {
        app.llmEnabled = false;            // 服务端没配，这个会话不再问
        var c0 = self.items[i];
        if (c0) { c0.judging = false; self.renderItem(i); }
        return;
      }
      var cur = self.items[i];
      if (!cur || cur.answer !== answer || cur.input !== snapshot) return;  // 换了题/改了字
      cur.judging = false;
      if (d && d.by === 'llm') {
        cur.llm = true;
        cur.llmReason = String(d.reason || '').trim();
        cur.correct = !!d.correct;
        cur.pv = String(d.pv || '');     // 记下这次用的 prompt 版本
      }
      // 锚点词归因：服务端反查回炉句库 + 局部匹配算好，随提交带回。
      // 老服务端不返回这个字段 → 保持 undefined → 服务端整句跳过记账，绝不靠猜。
      if (d && typeof d.target_used === 'boolean') cur.targetUsed = d.target_used;
      self.renderItem(i);
      self.scheduleDraft();
    }).catch(function () {
      var cur = self.items[i];
      if (!cur) return;
      cur.judging = false;                 // 网络问题：按字面判定继续练
      self.renderItem(i);
    });
  },

  // 「不会」= 答错，跟写错一模一样。点了立刻显示正确答案。
  toggleUnknown: function (i) {
    var s = this.items[i];
    UNK.set(s, !s.unknown);
    this.renderItem(i);
    this.scheduleDraft();
  },

  renderItem: function (i) {
    var s = this.items[i];
    var box = el('si-' + i);
    box.classList.toggle('graded-ok', s.correct === true && !s.unknown);
    box.classList.toggle('graded-no', s.correct === false && !s.unknown);
    box.classList.toggle('unknown', !!s.unknown);

    var btn = box.querySelector('button.unk');
    if (btn) {
      btn.classList.toggle('on', !!s.unknown);
      btn.setAttribute('aria-pressed', s.unknown ? 'true' : 'false');
    }

    var ans = box.querySelector('.ans');
    if (s.unknown) {
      ans.innerHTML =
        '<div><span class="unk-tag">不会</span>（按答错记入档案，会按 3/7/14 天重出）</div>' +
        '<div>正确答案：' + esc(s.answer) + '</div>';
      return;
    }
    if (s.correct === null) { ans.innerHTML = ''; return; }

    var judgeLine = '';
    if (s.judging) {
      judgeLine = '<div class="llm-note muted">模型判定中…（不影响提交，判不出来就按字面算）</div>';
    } else if (s.llm) {
      // 模型判对但字面不同：说清是模型判的、跟原句写法不一样，
      // 并且点明可以自己勾「不会」—— 免得真没掌握的被模型放过去。
      judgeLine = '<div class="llm-note">' +
        (s.correct
          ? '<span class="ok">意思成立</span>（模型判定，与原句写法不同）'
          : '<span class="no">意思不对</span>（模型判定）') +
        (s.llmReason ? '：' + esc(s.llmReason) : '') +
        (s.correct ? '　<span class="muted">还是没把握就点「不会」</span>' : '') +
        '</div>';
    }

    ans.innerHTML =
      '<div>你写的：<span class="' + (s.correct ? 'ok' : 'no') + '">' + esc(s.input) + '</span></div>' +
      judgeLine +
      '<div>正确答案：' + esc(s.answer) + '</div>' +
      '<div class="row"><label><input type="checkbox" data-i="' + i + '" ' +
      (s.manual ? 'checked' : '') + '> 算对</label>' +
      '<span class="muted">自动判分仅供参考；判错了但你写的其实对，就勾「算对」</span></div>';
    // 「算对」是纯手动改判，绝不跟着自动判定走（2026-09-21 老师反馈：
    // 判对自动勾上看着像系统乱动，一取消又变红，完全猜不透）。
    // 对错看颜色：绿=自动判对，红=自动判错。勾上=强制改对，取消=退回自动判定。
    var cb = box.querySelector('input[type=checkbox]');
    cb.addEventListener('change', function () {
      if (cb.checked) {
        UNK.set(s, false);     // 算对与「不会」互斥
        s.correct = true;
        s.manual = true;       // 老师手改，草稿恢复/重判时不覆盖
      } else {
        s.manual = false;      // 取消手改，退回按写的自动判定（模型结论也不算数了）
        s.llm = false; s.llmReason = '';
        s.correct = s.input ? normSentence(s.input) === normSentence(s.answer) : null;
      }
      box.classList.toggle('graded-ok', s.correct === true && !s.unknown);
      box.classList.toggle('graded-no', s.correct === false && !s.unknown);
      sentence.scheduleDraft();
    });
  },

  // ================= 草稿：写一半关掉 / 刷新都不丢 =================
  //
  // 跟练习页同一套机制，存 COS 的 /api/draft（mode=sentences，按日期分键），
  // 换设备也能接着写。配后端「当天造句 plan 锁定」才成立：
  // 不提交就永远是同一批题，草稿才接得上；提交回写后 plan 被删，下次才换新一批。
  //
  // 只存老师亲手动过的三样：写的句子 / 「不会」/ 「算对」。
  // 对错不存 —— 它由 (写的句子, 原句) 决定，恢复时重算。

  scheduleDraft: function () {
    var self = this;
    clearTimeout(self.draftTimer);
    self.draftTimer = setTimeout(function () { self.saveDraft(); }, 1200);   // 停手 1.2 秒才存
  },

  // 单条草稿的序列化：saveDraft（全量）和 pruneDraft（部分提交后只留没交的）共用。
  draftItem: function (s) {
    var it = {
      number: s.number,
      answer: s.input || '',
      unknown: !!s.unknown,
      manual: !!s.manual,
      prompt: s.answer        // 原句指纹：恢复时核对，防止串到换过的题上
    };
    // 模型结论跟着草稿走：刷新、换设备回来还是同一个结论
    if (s.llm) it.judge = { v: 2, correct: !!s.correct, reason: s.llmReason || '', pv: s.pv || '' };
    // 锚点词归因也跟着草稿走；没有就不带这个字段，恢复后提交时服务端跳过记账
    if (typeof s.targetUsed === 'boolean') it.tu = s.targetUsed;
    return it;
  },

  saveDraft: function () {
    var self = this;
    if (!self.date) return;
    app.api('/api/draft', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        date: self.date,
        mode: 'sentences',
        grade_mode: app.mode(),
        items: self.items.map(function (s) { return self.draftItem(s); })
      })
    }).catch(function () {   // 草稿存不上不该打断练习
    });
  },

  // 部分提交成功后：只把没交的句子留在草稿里（已交的判分结果已归档，不用再存）。
  // 这样刷新页面后，剩下的句子还在、写了一半的答案也还在。
  pruneDraft: function (submitted) {
    var self = this;
    clearTimeout(self.draftTimer);
    if (!self.date) return;
    var keep = self.items.filter(function (s) { return !submitted[s.number]; });
    if (!keep.length) { self.clearDraft(); return; }
    app.api('/api/draft', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        date: self.date,
        mode: 'sentences',
        grade_mode: app.mode(),
        items: keep.map(function (s) { return self.draftItem(s); })
      })
    }).catch(function () {
    });
  },

  clearDraft: function () {
    var self = this;
    clearTimeout(self.draftTimer);
    if (!self.date) return;
    app.api('/api/draft?mode=sentences&date=' + encodeURIComponent(self.date), { method: 'DELETE' })
      .catch(function () {});
  },

  // 装载完题目后调用：有草稿就回填，并挂一条「已恢复」横幅。
  loadDraft: function () {
    var self = this;
    if (!self.date) return Promise.resolve();
    return app.api('/api/draft?mode=sentences&date=' + encodeURIComponent(self.date))
      .then(function (d) {
        var dr = d && d.draft;
        if (!dr || !dr.items || !dr.items.length) return;

        var by = {};
        dr.items.forEach(function (x) { by[x.number] = x; });
        var hit = 0;
        self.items.forEach(function (s) {
          var x = by[s.number];
          if (!x) return;                  // 序号对不上（换过题）就跳过
          // 序号对得上、句子却不是同一句（手工重跑过 gen-plan）也必须跳过，
          // 否则上一批写的句子会被糊到这一批上。
          if (x.prompt && x.prompt !== s.answer) return;
          if (x.unknown) { UNK.set(s, true); }        // unknown 优先：它自带 manual
          else {
            if (x.answer) s.input = x.answer;
            if (x.manual) { s.manual = true; s.correct = true; }
            // 草稿里存过模型结论（v2）→ 直接复用，不再问一次。
            //
            // 注意：**不拿 prompt 版本作废旧结论**。草稿按天隔离（DownloadDraft
            // 只恢复当天的），恢复永远发生在同一天内 —— 若按版本比对，当天改一次
            // prompt 就会把老师已经判过的句子全部打回重判，看起来像「白练了」。
            // 老师 2026-10-12 明确要求：今天已判的维持原样，新规则从明天
            // （新一天的草稿）开始生效。`pv` 只记录结论用的是哪版 prompt，供排查。
            else if (x.judge && x.judge.v === 2 && s.input && x.judge.pv) {
              s.pv = String(x.judge.pv);
              s.llm = true; s.llmReason = String(x.judge.reason || '');
              s.correct = !!x.judge.correct;
            }
            else if (s.input) s.correct = normSentence(s.input) === normSentence(s.answer);
          }
          if (typeof x.tu === 'boolean') s.targetUsed = x.tu;
          hit++;
        });
        if (!hit) return;

        self.items.forEach(function (s, i) {
          var inp = el('sentenceList').querySelector('input[data-i="' + i + '"]');
          if (inp && s.input) inp.value = s.input;
          self.renderItem(i);
        });
        self.showDraftBar(dr);
      }).catch(function () {   // 读不到草稿 = 没有
      });
  },

  showDraftBar: function (dr) {
    var self = this;
    self.dropDraftBar();
    var list = el('sentenceList');
    var bar = document.createElement('div');
    bar.className = 'draft-bar';
    bar.id = 'sentenceDraftBar';
    bar.innerHTML = '已恢复上次没写完的造句' +
      (dr.saved_at ? '（存于 ' + esc(dr.saved_at) + '）' : '') +
      '　<button type="button" class="linkbtn">清空草稿</button>';
    list.parentNode.insertBefore(bar, list);
    self.draftBar = bar;

    bar.querySelector('button').addEventListener('click', function () {
      self.items.forEach(function (s, i) {
        s.input = ''; s.unknown = false; s.manual = false; s.correct = null;
        s.llm = false; s.llmReason = ''; s.judging = false;
        var inp = el('sentenceList').querySelector('input[data-i="' + i + '"]');
        if (inp) inp.value = '';
        self.renderItem(i);
      });
      self.dropDraftBar();
      self.clearDraft();
      app.toast('草稿已清空');
    });
  },

  dropDraftBar: function () {
    var bar = el('sentenceDraftBar');
    if (bar && bar.parentNode) bar.parentNode.removeChild(bar);
    this.draftBar = null;
  },

  commit: function () {
    var self = this;
    var build = function () {
      var rs = [];
      self.items.forEach(function (s) {
        if (s.unknown) {   // 「不会」按答错提交，锚点词等同没调出来
          rs.push({ number: s.number, correct: false, answer: s.answer,
                    chinese: s.chinese, target_used: false });
          return;
        }
        if (s.correct === null) return; // 没写的跳过
        var r = { number: s.number, correct: s.correct, answer: s.answer, chinese: s.chinese };
        // 老服务端不返回 target_used → undefined → JSON.stringify 省略 → 服务端跳过记账
        if (typeof s.targetUsed === 'boolean') r.target_used = s.targetUsed;
        rs.push(r);
      });
      return rs;
    };
    var go = function () {
      var rs = build();
      if (!rs.length) { app.toast('还没有判过任何一句'); return; }
      self.send(rs);
    };

    var pend = UNK.pending(this.items);
    if (!pend) { go(); return; }
    var done = build().length;
    UNK.ask({
      title: '还有 ' + pend + ' 句没写',
      lines: [
        '已判的 ' + done + ' 句照常回写；没写的 ' + pend + ' 句不判分、不进档案，下次还会再轮到。',
        '想让它们必定重出，才点「标记为不会」——那会各记一次错（3/7/14 天重出）。'
      ],
      mainText: '只提交已判的 ' + done + ' 句',
      subText: '剩下的 ' + pend + ' 句标记为不会',
      cancelText: '返回继续写',
      onMain: go,
      onSub: function () {
        self.items.forEach(function (s) {
          if (!s.unknown && !String(s.input || '').trim()) UNK.set(s, true);
        });
        self.items.forEach(function (_, i) { self.renderItem(i); });
        go();
      },
      onCancel: function () { app.toast('没提交，接着写'); }
    });
  },

  send: function (rs) {
    var self = this;
    el('sentenceCommit').disabled = true;
    app.track('commit_sentence');
    app.api('/api/record', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        plan_date: self.date,
        mode: 'sentences',
        word_results: [],
        sentence_results: rs
      })
    }).then(function (d) {
      el('sentenceCommit').disabled = false;
      var s = d.sentences || {};
      el('sentenceCommitResult').className = 'feedback ok';
      var left = self.items.length - rs.length;
      el('sentenceCommitResult').textContent =
        '已回写：正确 ' + (s.correct || 0) + '，错误 ' + (s.wrong || 0) +
        '（错句会按 3/7/14 天重出）' +
        (left > 0 ? '　另 ' + left + ' 句没写，正在继续这一批' : '　这一批写完了，正在换新的一批');
      // 草稿跟着提交结果走：全交完 → 整份草稿没用了，清掉（后端也删了 plan，
      // 下次装载才是新的一批）；只交了一部分 → 只留没交那几句的草稿，
      // 重拉后题和写了一半的答案都还在。
      var submitted = {};
      rs.forEach(function (r) { submitted[r.number] = true; });
      if (left > 0) self.pruneDraft(submitted);
      else self.clearDraft();
      self.dropDraftBar();
      app.toast('造句结果已回写');

      // 三种模式统一：提交成功后自动重拉 plan，不等老师点「换下一批」。
      // 部分提交 → 服务端只剪掉已交的句子，剩下的原编号留在当天 plan；
      // 全交完 → 服务端删掉 plan，重拉出全新一批。
      // 跟小程序 sentences.js 的 doSubmit 是同一个口径。
      setTimeout(function () { self.load(); }, 600);
    }).catch(function (e) {
      if (app.isLoginError(e)) { el('sentenceCommit').disabled = false; return; }
      el('sentenceCommit').disabled = false;
      el('sentenceCommitResult').className = 'feedback no';
      el('sentenceCommitResult').textContent = '回写失败：' + e.message;
    });
  }
};

// 与 Go 侧 sentence.go 的 normSentence 一致：
// 先把全角 ASCII（U+FF01～U+FF5E：全角数字/字母/标点）折成半角，
// 再删掉空白（含全角空格）、句号、读点、逗号、斜杠、感叹号问号分号。
// 宽度折叠：日语 IME 打「２万円」（全角２）和原句半角「2」应算同一句。
function normSentence(s) {
  var t = (s || '').replace(/[！-～]/g, function (c) {
    return String.fromCharCode(c.charCodeAt(0) - 0xFEE0);
  });
  return t.replace(/[\s　。．、,./／!?:;]/g, '');
}

document.addEventListener('DOMContentLoaded', function () {
  el('sentenceCommit').addEventListener('click', function () { sentence.commit(); });
  // 「换下一批」只在回写成功后出现：提交之前无论怎么刷新都是同一批。
  el('sentenceNext').addEventListener('click', function () { sentence.load(); });
});
