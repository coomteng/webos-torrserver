/* Unit check of API.subsText's URL for a saved subtitle (no browser).
 *   node test/suburl.js
 * The sidecar answers subtitle URLs that already carry its BasePath ("/tr/subs/<hash>/<i>/<n>.vtt"
 * when it runs inside TorrServer under /tr; "/subs/..." standalone). The TV app (file://) knows the
 * sidecar as SIDECAR_BASE, which includes that same path ("http://host:8090/tr"). Joining the two by
 * plain concatenation gave "/tr/tr/subs/...": HTTP 404 for every subtitle since App 0.5.0. */
const fs = require('fs');
const path = require('path');
const vm = require('vm');

const failures = [];
function assert(cond, msg) { if (!cond) { failures.push(msg); console.log('  FAIL ' + msg); } else { console.log('  ok   ' + msg); } }

function load(sidecarBase, protocol) {
  let src = fs.readFileSync(path.join(__dirname, '..', 'app', 'js', 'api.js'), 'utf8');
  src = src.replace('http://SIDECAR_HOST:8791', sidecarBase).replace('http://TORRSERVER_HOST:8090', 'http://192.168.0.9:8090');
  const requested = [];
  function XMLHttpRequest() {}
  XMLHttpRequest.prototype.open = function (m, url) { requested.push(url); };
  XMLHttpRequest.prototype.send = function () {};
  XMLHttpRequest.prototype.setRequestHeader = function () {};
  const loc = protocol === 'file:' ? { protocol: 'file:', host: '', pathname: '/media/developer/apps/usr/palm/applications/com.ting.torr/index.html' }
    : { protocol: 'http:', host: '192.168.0.9:8090', pathname: '/tr/tv/index.html' };
  const ctx = { window: { location: loc }, XMLHttpRequest, Promise, JSON, encodeURIComponent, setTimeout };
  vm.createContext(ctx);
  vm.runInContext(src + '\nthis.API = API;', ctx);
  return { API: ctx.API, requested };
}

const VTT = '/tr/subs/860a88afdc635e933bf00a2864d883f8ad87d94e/1/1.vtt';
const WANT = 'http://192.168.0.9:8090' + VTT;

let t = load('http://192.168.0.9:8090/tr', 'file:');
t.API.subsText(VTT);
assert(t.requested[0] === WANT, 'TV (file://), sidecar inside TorrServer under /tr: ' + t.requested[0]);

t = load('http://192.168.0.9:8090/tr', 'http:');
t.API.subsText(VTT);
assert(t.requested[0] === WANT, 'served by TorrServer at /tr/tv/: ' + t.requested[0]);

t = load('http://192.168.0.9:8791', 'file:');
t.API.subsText('/subs/abc/1/1.vtt');
assert(t.requested[0] === 'http://192.168.0.9:8791/subs/abc/1/1.vtt', 'standalone sidecar at the root: ' + t.requested[0]);

t = load('http://192.168.0.9:8090/tr', 'file:');
t.API.subsText('http://other:1/x.vtt');
assert(t.requested[0] === 'http://other:1/x.vtt', 'absolute URL kept as is');

console.log(failures.length ? `\n${failures.length} FAILED` : '\nall ok');
process.exit(failures.length ? 1 : 0);
