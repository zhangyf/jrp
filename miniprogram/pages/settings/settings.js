// 学习计划：选教材（多选）+ 每天至少多少新词。跟 web 端共用 /api/study-plan。
// 规则文案由服务端下发，两端同源，不在前端各写一份。

const app = getApp();
const track = require('../../utils/track.js');

Page({
  data: {
    books: [],       // [{id,name,checked}]，checked 在 JS 里算好（WXML 不做运算）
    dailyNew: 20,
    effective: {},
    rules: [],
    readOnly: false,
    loading: true,
    err: '',
    msg: ''
  },

  onLoad() { this.load(); },

  onShow() { track.enter('settings'); },

  load() {
    app.request('/api/study-plan', 'GET', {}, true).then((d) => {
      this.apply(d);
    }).catch((e) => {
      this.setData({ loading: false, err: e.message || '加载失败' });
    });
  },

  apply(d) {
    const st = d.settings || {};
    const eff = d.effective || {};
    const chosen = st.books || eff.books || [];
    const books = (d.books || []).map((b) => ({
      id: b.id, name: b.name || b.id, checked: chosen.indexOf(b.id) >= 0
    }));
    this.setData({
      books: books,
      dailyNew: st.daily_new || eff.daily_new || 20,
      effective: eff,
      // 序号在 JS 里算好：WXML 表达式不做数字和字符串拼接（会渲染成 NaN/空）
      rules: (d.rules || []).map((t, i) => ({ no: String(i + 1) + '.', text: t })),
      readOnly: !!d.read_only,
      loading: false,
      err: ''
    });
  },

  toggleBook(e) {
    if (this.data.readOnly) return;
    const id = e.currentTarget.dataset.id;
    const books = this.data.books.map((b) => (
      b.id === id ? Object.assign({}, b, { checked: !b.checked }) : b
    ));
    this.setData({ books: books, msg: '' });
  },

  onDaily(e) {
    this.setData({ dailyNew: e.detail.value, msg: '' });
  },

  save() {
    if (this.data.readOnly) return;
    const books = this.data.books.filter((b) => b.checked).map((b) => b.id);
    const n = Number(this.data.dailyNew);
    if (!books.length) {
      this.setData({ msg: '至少选一套教材' });
      return;
    }
    if (!n || n < 1 || n > 200) {
      this.setData({ msg: '每天新词数要在 1~200 之间' });
      return;
    }
    app.request('/api/study-plan', 'POST', { books: books, daily_new: n }, true)
      .then((d) => {
        this.apply(d);
        this.setData({ msg: '已保存，明天出题按新设置来。' });
        // 提醒入口：以后想改教材或每天背多少词，回首页「学习计划」就行。
        wx.showModal({
          title: '设置好了',
          content: '明天出题按新设置来。以后想改教材或每天背多少个新词，点首页的「学习计划」就能改。',
          showCancel: false,
          confirmText: '知道了'
        });
      })
      .catch((e) => this.setData({ msg: '保存失败：' + (e.message || '网络错误') }));
  }
});
