/* embsubs.js — subtitle tracks inside the video file (MKV/MP4), drawn by the TV itself. ES5 only.
 *
 * webOS 4.4 (LG B8) plays MKV in its own media pipeline and gives the page no text tracks
 * (video.textTracks is empty), but it draws embedded subtitles when asked through the media
 * service: luna://com.webos.media setSubtitleEnable + selectTrack {type:'text', index:n}, with the
 * <video>'s mediaId (verified on the TV 2026-12-04). n counts subtitle streams only, in file order.
 * The list of tracks (language, title) comes from TorrServer's ffprobe endpoint GET /ffp/<hash>/<id>,
 * which reads only the head of the file, so it works while the file is still downloading. */
var EmbSubs = (function () {
  'use strict';

  var cache = {};    /* "hash:index" -> Promise<tracks> */
  var keep = [];     /* bridges stay referenced until they answer */
  var IMAGE = /pgs|dvd_sub|dvb_sub|xsub/i;
  var LANG = { chi: '中文', zho: '中文', zh: '中文', yue: '粤语', eng: '英语', en: '英语', jpn: '日语', ja: '日语',
    kor: '韩语', ko: '韩语', fre: '法语', fra: '法语', fr: '法语', ger: '德语', deu: '德语', de: '德语',
    spa: '西班牙语', es: '西班牙语', rus: '俄语', ru: '俄语', ita: '意大利语', it: '意大利语', tha: '泰语', th: '泰语',
    vie: '越南语', vi: '越南语', por: '葡萄牙语', pt: '葡萄牙语', ara: '阿拉伯语', ar: '阿拉伯语', hin: '印地语', hi: '印地语' };

  function isChinese(lang) { return lang === 'chi' || lang === 'zho' || lang === 'zh' || lang === 'yue'; }
  /* 简体 first, then 繁體, other Chinese, English, everything else in file order */
  function rank(t) {
    if (isChinese(t.lang)) {
      if (/简|簡|chs|hans|simpl|sc\b/i.test(t.title)) return 0;
      if (/繁|cht|hant|trad|tc\b/i.test(t.title)) return 1;
      return 2;
    }
    if (t.lang === 'eng' || t.lang === 'en') return t.forced ? 4 : 3;
    return 10;
  }

  function parse(data) {
    var out = [], streams = (data && data.streams) || [], n = 0;
    for (var i = 0; i < streams.length; i++) {
      var s = streams[i];
      if (s.codec_type !== 'subtitle') continue;
      var tags = s.tags || {}, disp = s.disposition || {};
      var lang = String(tags.language || tags.LANGUAGE || '').toLowerCase();
      var t = { n: n++, lang: lang === 'und' ? '' : lang, title: String(tags.title || tags.TITLE || ''),
        codec: String(s.codec_name || ''), forced: !!disp.forced, sdh: !!disp.hearing_impaired };
      t.image = IMAGE.test(t.codec);
      t.label = label(t);
      out.push(t);
    }
    out.sort(function (a, b) { return rank(a) - rank(b) || a.n - b.n; });
    return out;
  }

  function label(t) {
    var name = t.title || (LANG.hasOwnProperty(t.lang) ? LANG[t.lang] : t.lang) || ('字幕 ' + (t.n + 1));
    var extra = [];
    if (t.forced && !/forced|强制|強制/i.test(name)) extra.push('强制');
    if (t.sdh && !/sdh|听障|聽障/i.test(name)) extra.push('听障');
    return name + (extra.length ? '（' + extra.join('，') + '）' : '');
  }

  /* tracks of one file; [] when ffprobe is missing, the file has none, or the request fails */
  function list(hash, index) {
    var k = hash + ':' + index;
    if (!cache[k]) {
      cache[k] = API.ffprobe(hash, index).then(parse, function () { delete cache[k]; return []; });
    }
    return cache[k];
  }

  /* the track to restore for a remembered {lang, title, forced}: same language and title, else the
   * first of the same language (list order puts 简体 before 繁體) with the same forced flag */
  function match(tracks, want) {
    if (!want || !tracks || !tracks.length) return null;
    var i, lang = String(want.lang || '');
    for (i = 0; i < tracks.length; i++) if (tracks[i].lang === lang && tracks[i].title === (want.title || '')) return tracks[i];
    for (i = 0; i < tracks.length; i++) if (tracks[i].lang === lang && tracks[i].forced === !!want.forced) return tracks[i];
    for (i = 0; i < tracks.length; i++) if (tracks[i].lang === lang) return tracks[i];
    return null;
  }

  function supported() { return typeof window.PalmServiceBridge === 'function'; }

  function call(method, params) {
    return new Promise(function (resolve, reject) {
      if (!supported()) return reject(new Error('电视接口不可用'));
      var b = new window.PalmServiceBridge();
      keep.push(b);
      var done = false;
      function finish() { var i = keep.indexOf(b); if (i >= 0) keep.splice(i, 1); }
      var timer = setTimeout(function () { if (!done) { done = true; finish(); reject(new Error('电视没有响应')); } }, 5000);
      b.onservicecallback = function (msg) {
        if (done) return;
        done = true; clearTimeout(timer); finish();
        var r = {};
        try { r = JSON.parse(msg); } catch (e) { /* ignore */ }
        if (r.returnValue) resolve(r); else reject(new Error(r.errorText || '电视拒绝了请求'));
      };
      b.call('luna://com.webos.media/' + method, JSON.stringify(params));
    });
  }

  /* show subtitle track n of the playing <video>; needs the pipeline (after loadedmetadata) */
  function select(video, n) {
    if (!video || !video.mediaId) return Promise.reject(new Error('视频还没准备好'));
    var id = video.mediaId;
    return call('setSubtitleEnable', { mediaId: id, enable: true }).then(function () {
      return call('selectTrack', { mediaId: id, type: 'text', index: n });
    });
  }
  function off(video) {
    if (!video || !video.mediaId || !supported()) return Promise.resolve();
    return call('setSubtitleEnable', { mediaId: video.mediaId, enable: false }).then(null, function () {});
  }

  return { list: list, parse: parse, match: match, select: select, off: off, supported: supported };
})();
