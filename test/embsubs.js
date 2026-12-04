/* Headless check of embedded subtitles (MKV tracks drawn by the TV through luna://com.webos.media).
 *   NODE_PATH=/tmp/cdp/node_modules node test/embsubs.js
 * Real sidecar binary + fake TorrServer (/torrents, /stream, /ffp) + a fake PalmServiceBridge that
 * records every luna call. Checks: the green-key panel lists the file's subtitle tracks (简体 first),
 * picking one sends setSubtitleEnable(true) + selectTrack(text, n) with n = the stream's place among
 * subtitle streams, it and external subtitles exclude each other, "off" turns both off, the choice is
 * remembered per file and the language carries to the next file, a file without tracks shows none. */
const http = require('http');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync, spawn } = require('child_process');
const puppeteer = require('puppeteer-core');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const failures = [];
function assert(cond, msg) { if (!cond) { failures.push(msg); console.log('  FAIL ' + msg); } else { console.log('  ok   ' + msg); } }

const ROOT = path.join(__dirname, '..');
const TMP = fs.mkdtempSync(path.join(os.tmpdir(), 'webos-torrserver-emb-'));
const HASH = '0123456789abcdef0123456789abcdef01234567';
const GOBIN = process.env.GO || 'go';
const srt = '1\r\n00:00:02,000 --> 00:00:04,000\r\nExternal line\r\n';

const sub = (lang, title, extra) => Object.assign({ codec_type: 'subtitle', codec_name: 'subrip', tags: { language: lang, title }, disposition: { forced: 0, hearing_impaired: 0 } }, extra || {});
// file 1 and file 3: video, audio, then subtitles in this order (n = 0..4)
const FFP = { streams: [
  { codec_type: 'video', codec_name: 'h264', tags: { language: 'eng' } },
  { codec_type: 'audio', codec_name: 'eac3', tags: { language: 'eng' } },
  sub('eng', 'English (forced)', { disposition: { forced: 1 } }),   // n 0
  sub('eng', 'English'),                                            // n 1
  sub('ger', 'Deutsch'),                                            // n 2
  sub('chi', '中文（繁體）'),                                        // n 3
  sub('chi', '中文（简体）'),                                        // n 4
] };
// file 3 lists the same tracks in another order: memory must follow the language, not the number
const FFP3 = { streams: [FFP.streams[0], sub('chi', '中文（简体）'), sub('eng', 'English')] };

function fakeTS() {
  const srv = http.createServer((req, res) => {
    const u = new URL(req.url, 'http://x');
    let body = '';
    req.on('data', (d) => { body += d; });
    req.on('end', () => {
      const json = (code, obj) => { res.writeHead(code, { 'Content-Type': 'application/json', 'Access-Control-Allow-Origin': '*' }); res.end(JSON.stringify(obj)); };
      if (req.method === 'OPTIONS') { res.writeHead(204, { 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Methods': 'GET, POST, OPTIONS', 'Access-Control-Allow-Headers': 'Content-Type' }); return res.end(); }
      if (u.pathname === '/torrents') {
        const b = body ? JSON.parse(body) : {};
        const t = { hash: HASH, title: 'Mayday', stat: 3, torrent_size: 1000, loaded_size: 1000, file_stats: [
          { id: 1, path: 'Mayday/Mayday.2026.1080p.mkv', length: 1000 }, { id: 2, path: 'Mayday/Extras.mp4', length: 900 }, { id: 3, path: 'Mayday/Mayday.Part2.mkv', length: 950 }] };
        return json(200, b.action === 'list' ? [t] : t);
      }
      if (u.pathname === `/ffp/${HASH}/1`) return json(200, FFP);
      if (u.pathname === `/ffp/${HASH}/3`) return json(200, FFP3);
      if (u.pathname.startsWith('/ffp/')) return json(404, { error: 'no' });
      if (u.pathname.startsWith('/stream/')) {
        const f = path.join(TMP, 'clip.mp4'), st = fs.statSync(f);
        const range = /^bytes=(\d*)-(\d*)$/.exec(req.headers.range || '');
        res.setHeader('Accept-Ranges', 'bytes'); res.setHeader('Content-Type', 'video/mp4');
        if (range) {
          const start = range[1] ? +range[1] : 0, end = range[2] ? Math.min(st.size - 1, +range[2]) : st.size - 1;
          res.writeHead(206, { 'Content-Range': `bytes ${start}-${end}/${st.size}`, 'Content-Length': end - start + 1 });
          return fs.createReadStream(f, { start, end }).pipe(res);
        }
        res.writeHead(200, { 'Content-Length': st.size }); return fs.createReadStream(f).pipe(res);
      }
      res.writeHead(404); res.end('nope');
    });
  });
  return new Promise((resolve) => srv.listen(0, '127.0.0.1', () => resolve({ srv, base: `http://127.0.0.1:${srv.address().port}` })));
}

// runs in the page before the app: a <video>.mediaId and a PalmServiceBridge that logs and succeeds
const FAKE_TV = () => {
  window.__luna = [];
  let seq = 0;
  Object.defineProperty(HTMLMediaElement.prototype, 'mediaId', { get() { if (!this.src) return undefined; if (this.__src !== this.src) { this.__src = this.src; this.__id = 'mid' + (++seq); } return this.__id; } });
  window.PalmServiceBridge = function () {};
  window.PalmServiceBridge.prototype.call = function (url, params) {
    const p = JSON.parse(params);
    window.__luna.push(Object.assign({ m: url.split('/').pop() }, p));
    setTimeout(() => this.onservicecallback(JSON.stringify({ returnValue: true, mediaId: p.mediaId })), 20);
  };
};

async function key(page, code, wait) {
  await page.evaluate((c) => {
    const ev = new KeyboardEvent('keydown', { bubbles: true, cancelable: true });
    Object.defineProperty(ev, 'keyCode', { get: () => c }); Object.defineProperty(ev, 'which', { get: () => c });
    document.dispatchEvent(ev);
  }, code);
  await sleep(wait || 300);
}
const state = (page) => page.evaluate(() => {
  const v = document.getElementById('video'), f = document.querySelector('.focus'), p = App.view('player');
  return { t: +v.currentTime.toFixed(1), paused: v.paused, emb: p.embedded(), sub: p.subtitle(), badge: document.getElementById('osd-sub').textContent,
    focus: f ? f.textContent.slice(0, 40) : null, msg: document.getElementById('osd-subs-msg').textContent,
    rows: Array.from(document.querySelectorAll('.sub-row')).map((r) => r.textContent.slice(0, 50)), luna: window.__luna.slice(), mid: v.mediaId };
});
async function focusRow(page, re) {
  for (let i = 0; i < 20; i++) await key(page, 38, 40);
  for (let i = 0; i < 25; i++) { const f = (await state(page)).focus || ''; if (re.test(f)) return true; await key(page, 40, 80); }
  return false;
}
async function waitFor(page, pred, ms) {
  const until = Date.now() + (ms || 8000);
  let s;
  while (Date.now() < until) { s = await state(page); if (pred(s)) return s; await sleep(150); }
  return s;
}
const enter = (page, index) => page.evaluate((h, i) => { App.view('player').leave(); window.__luna.length = 0; App.goFresh('player', { hash: h, index: i, title: 'Mayday' }); }, HASH, index);

(async () => {
  execFileSync('ffmpeg', ['-y', '-v', 'error', '-f', 'lavfi', '-i', 'testsrc2=size=320x180:rate=25', '-f', 'lavfi', '-i', 'anullsrc=r=48000:cl=stereo', '-t', '20', '-c:v', process.env.H264 || 'libopenh264', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-movflags', '+faststart', path.join(TMP, 'clip.mp4')]);
  const { srv: fake, base } = await fakeTS();
  const bin = path.join(TMP, 'torr-remote');
  execFileSync(GOBIN, ['build', '-o', bin, './cmd/torr-remote'], { cwd: path.join(ROOT, 'sidecar'), env: Object.assign({}, process.env, { CGO_ENABLED: '0' }), stdio: 'inherit' });
  const PORT = 19791 + Math.floor(Math.random() * 1000);
  const side = spawn(bin, [], { env: Object.assign({}, process.env, { TORR_SERVER: base, TORR_PORT: String(PORT), TORR_APP_DIR: path.join(ROOT, 'app'), TORR_SUBS_DIR: path.join(TMP, 'subs') }), stdio: 'ignore' });
  const SIDECAR = `http://127.0.0.1:${PORT}`;
  for (let i = 0; i < 50; i++) { try { await (await fetch(SIDECAR + '/health')).json(); break; } catch (e) { await sleep(100); } }

  const browser = await puppeteer.launch({ executablePath: process.env.CHROME || '/usr/bin/google-chrome', headless: 'new',
    args: ['--no-sandbox', '--window-size=1920,1080', '--autoplay-policy=no-user-gesture-required', '--mute-audio'] });
  const page = await browser.newPage();
  await page.setViewport({ width: 1920, height: 1080 });
  page.on('pageerror', (e) => { failures.push('pageerror ' + e); console.log('  PAGE ERROR ' + e); });
  await page.evaluateOnNewDocument(FAKE_TV);
  await page.goto(SIDECAR + '/tv/', { waitUntil: 'load' });
  await sleep(1500);
  await page.evaluate((h) => { localStorage.clear(); App.goFresh('player', { hash: h, index: 1, title: 'Mayday' }); }, HASH);
  let s = await waitFor(page, (x) => !x.paused && x.t > 0.5 && x.emb.tracks.length);
  assert(!s.paused, 'player is playing file 1');
  assert(s.emb.tracks.length === 5, 'five embedded tracks read from /ffp: ' + JSON.stringify(s.emb.tracks.map((t) => t.label)));
  assert(s.emb.tracks[0].label === '中文（简体）' && s.emb.tracks[1].label === '中文（繁體）' && s.emb.tracks[2].label === 'English', '简体, 繁體, English first: ' + s.emb.tracks.map((t) => t.label).join(' | '));
  assert(s.emb.current === -1 && !s.luna.some((c) => c.m === 'selectTrack'), 'first play with no memory turns nothing on');

  await key(page, 404, 600);
  s = await state(page);
  assert(s.rows.some((r) => /视频自带（5）/.test(r)), 'panel has the 视频自带 group: ' + JSON.stringify(s.rows.slice(0, 8)));
  assert(s.rows.some((r) => /English \(forced\)/.test(r)), 'forced track listed');

  // pick 简体 -> setSubtitleEnable(true) + selectTrack(text, 4)
  assert(await focusRow(page, /中文（简体）/), 'focus 简体 row');
  await key(page, 13, 500);
  s = await waitFor(page, (x) => x.luna.some((c) => c.m === 'selectTrack'), 3000);
  const en = s.luna.find((c) => c.m === 'setSubtitleEnable'), sel = s.luna.find((c) => c.m === 'selectTrack');
  assert(en && en.enable === true && en.mediaId === s.mid, 'setSubtitleEnable(true) on the playing mediaId: ' + JSON.stringify(en));
  assert(sel && sel.type === 'text' && sel.index === 4 && sel.mediaId === s.mid, 'selectTrack(text, 4) for 简体 (5th subtitle stream): ' + JSON.stringify(sel));
  assert(s.luna.indexOf(en) < s.luna.indexOf(sel), 'enable is sent before select');
  assert(s.emb.current === 4 && /内嵌 · 中文（简体）/.test(s.badge), 'badge shows 内嵌 · 中文（简体）: ' + s.badge);
  assert(s.rows.some((r) => /✓中文（简体）/.test(r)), 'row is ticked');
  assert(!s.rows.some((r) => /字幕延后|字幕提前/.test(r)), 'no delay rows for an embedded track');

  // pick English -> select 1
  await page.evaluate(() => { window.__luna.length = 0; });
  assert(await focusRow(page, /^English$|English(?! \()/), 'focus English row');
  await key(page, 13, 500);
  s = await waitFor(page, (x) => x.luna.some((c) => c.m === 'selectTrack'), 3000);
  assert(s.luna.some((c) => c.m === 'selectTrack' && c.index === 1) && s.emb.current === 1, 'English -> selectTrack(text, 1)');

  // an external subtitle replaces the embedded one
  const up = await (await fetch(SIDECAR + `/subs/upload?hash=${HASH}&index=1&name=ext.chs.srt`, { method: 'POST', body: srt })).json();
  await key(page, 404, 300); await key(page, 404, 800);   // reopen so the saved list is fresh
  await page.evaluate(() => { window.__luna.length = 0; });
  assert(await focusRow(page, /ext\.chs|简中/), 'focus the uploaded external subtitle');
  await key(page, 13, 800);
  s = await waitFor(page, (x) => x.sub.current && x.sub.cues > 0, 5000);
  assert(s.sub.current && s.emb.current === -1, 'external selected, embedded cleared: ' + JSON.stringify({ ext: s.sub.current && s.sub.current.name, emb: s.emb.current }));
  assert(s.luna.some((c) => c.m === 'setSubtitleEnable' && c.enable === false), 'TV subtitles turned off when an external one is chosen');
  // and back: embedded replaces external
  assert(await focusRow(page, /中文（简体）/), 'focus 简体 again');
  await key(page, 13, 600);
  s = await waitFor(page, (x) => x.emb.current === 4, 3000);
  assert(s.emb.current === 4 && !s.sub.current, 'embedded selected, external cleared');

  // memory: re-enter file 1 -> 简体 restored after loadedmetadata
  await key(page, 404, 300);
  await enter(page, 1);
  s = await waitFor(page, (x) => x.luna.some((c) => c.m === 'selectTrack'), 8000);
  assert(s.luna.some((c) => c.m === 'selectTrack' && c.index === 4 && c.mediaId === s.mid) && s.emb.current === 4, 'file 1 re-entered: 简体 restored on the new mediaId');
  assert(!s.sub.current, 'the external subtitle saved for file 1 does not come back over the remembered embedded track');

  // language carries over: file 3 has 简体 as its first subtitle stream (n 0)
  await enter(page, 3);
  s = await waitFor(page, (x) => x.luna.some((c) => c.m === 'selectTrack'), 8000);
  assert(s.luna.some((c) => c.m === 'selectTrack' && c.index === 0) && s.emb.current === 0, 'file 3: last language (简体) picked by name, n=0: ' + JSON.stringify(s.luna));

  // file 2: no tracks (/ffp 404) -> no group, no luna calls beyond turning off
  await enter(page, 2);
  await sleep(2500);
  s = await state(page);
  assert(s.emb.tracks.length === 0 && !s.luna.some((c) => c.m === 'selectTrack'), 'file 2 without tracks: none listed, nothing selected');
  await key(page, 404, 600);
  s = await state(page);
  assert(!s.rows.some((r) => /视频自带/.test(r)), 'no 视频自带 group for file 2');
  await key(page, 404, 300);

  // off: on file 1 turn everything off; it is remembered
  await enter(page, 1);
  await waitFor(page, (x) => x.emb.current === 4, 8000);
  await key(page, 404, 600);
  await page.evaluate(() => { window.__luna.length = 0; });
  assert(await focusRow(page, /关闭字幕/), 'focus 关闭字幕');
  await key(page, 13, 500);
  s = await state(page);
  assert(s.emb.current === -1 && !s.sub.current && s.luna.some((c) => c.m === 'setSubtitleEnable' && c.enable === false), '关闭字幕 turns the TV subtitle off');
  await enter(page, 1);
  await sleep(2500);
  s = await state(page);
  assert(s.emb.current === -1 && !s.luna.some((c) => c.m === 'selectTrack'), '"off" remembered for file 1');

  // leaving the player turns the TV subtitle off before the source goes
  await page.evaluate((h) => { localStorage.setItem('torr.sub.' + h, JSON.stringify({ 1: { emb: { lang: 'chi', title: '中文（简体）' } } })); }, HASH);
  await enter(page, 1);
  await waitFor(page, (x) => x.emb.current === 4, 8000);
  await page.evaluate(() => { window.__luna.length = 0; window.__midAtLeave = document.getElementById('video').mediaId; App.view('player').leave(); });
  await sleep(300);
  s = await page.evaluate(() => ({ luna: window.__luna, mid: window.__midAtLeave }));
  assert(s.luna.some((c) => c.m === 'setSubtitleEnable' && c.enable === false && c.mediaId === s.mid), 'leave() turns the TV subtitle off for the old mediaId');

  await page.screenshot({ path: path.join(__dirname, 'shots', '12-embedded-subs.png') }).catch(() => {});
  await browser.close();
  side.kill();
  fake.close();
  fs.rmSync(TMP, { recursive: true, force: true });
  console.log(failures.length ? `\n${failures.length} FAILED` : '\nall ok');
  process.exit(failures.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
