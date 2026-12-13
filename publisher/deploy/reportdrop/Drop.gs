// Daal report inbox (specs/field-test-v1.md §7).
//
// Test phones post sealed field-test reports here, in parts of at most
// 32 KiB; the publisher's app lists, fetches and deletes them. Each part
// is one file in a Drive folder this script made itself. It needs the
// full drive scope (DriveApp refuses drive.file, gate FT-G3), but it only
// ever opens its own folder. The reports are sealed to
// the publisher's report key on the phone: this script cannot read them
// and is trusted with nothing but storage.
//
// Deploy it as a project of its own on the Google account made for Daal
// (never a personal account), never inside the update channel's script.
// Paste this file and appsscript.json, run setup once in
// the editor, then Deploy as Web app (Execute as: Me, Who has access:
// Anyone) and give the /exec address to the publisher's app.
//
// Services used: ContentService, PropertiesService, LockService,
// CacheService, DriveApp, ScriptApp, Utilities. No UrlFetchApp.

var DROP_KEY_B64 = '__DAAL_DROP_KEY_B64__';
var PROTOCOL = 'daal-drop-v1';

var MAX_BODY = 48000;        // characters of the request body
var MAX_B = 44000;           // characters of one part's base64
var MAX_PARTS = 8;           // parts of one report
var SLOT_PARTS_DAY = 160;    // per slot, per UTC day
var SLOT_BYTES_DAY = 6 * 1024 * 1024;
var ALL_PARTS_DAY = 2000;    // all slots, per UTC day
var ALL_BYTES_DAY = 64 * 1024 * 1024;
var MAX_FILES = 20000;       // files kept in the folder
var MAX_REVOKED = 200;
var KEEP_DAYS = 30;
var OP_SKEW = 300;           // seconds an op's time may differ from now
var NONCE_TTL = 600;         // seconds a nonce is remembered
var LIST_MAX = 200;
var DELETE_MAX = 100;
var SWEEP_EVERY = 3600;      // seconds: a list sweeps at most this often

var SLOT_RE = /^[A-Za-z0-9_-]{11}$/;
var TOK_RE = /^[A-Za-z0-9_-]{22}$/;
var RID_RE = /^[A-Za-z0-9_-]{16}$/;
var NONCE_RE = /^[A-Za-z0-9_-]{16}$/;
var MAC_RE = /^[0-9a-f]{64}$/;
var B64_RE = /^[A-Za-z0-9+\/]+={0,2}$/;
var ID_RE = /^[A-Za-z0-9_-]{10,128}$/;
var UPLOAD_KEYS = ['b', 'i', 'k', 'n', 'r', 's', 'v'];
var OP_KEYS = ['a', 'mac', 'nonce', 'op', 't'];
var OPS = ['ping', 'list', 'fetch', 'delete', 'revoke', 'unrevoke', 'sweep'];
var BASE32 = 'abcdefghijklmnopqrstuvwxyz234567';

// ---- small helpers -------------------------------------------------

// Compare without stopping at the first difference.
function sameText_(given, expected) {
  if (typeof given !== 'string') return false;
  var diff = given.length ^ expected.length;
  for (var i = 0; i < expected.length; i++) {
    diff |= (given.charCodeAt(i) | 0) ^ expected.charCodeAt(i);
  }
  return diff === 0;
}

function answer_(o) {
  return ContentService.createTextOutput(JSON.stringify(o)).setMimeType(ContentService.MimeType.JSON);
}

function fail_(word) {
  return answer_({ ok: false, error: word });
}

function hmac_(s) {
  return Utilities.computeHmacSha256Signature(Utilities.newBlob(s).getBytes(),
      Utilities.base64Decode(DROP_KEY_B64));
}

function hex_(bytes) {
  var out = '';
  for (var i = 0; i < bytes.length; i++) {
    var b = (bytes[i] + 256) % 256;
    out += (b < 16 ? '0' : '') + b.toString(16);
  }
  return out;
}

// A slot's upload token: the first 16 bytes of
// HMAC-SHA256(drop key, "daal-drop-v1\n" + slot), base64url, no padding.
// Only the holder of the drop key can make one, so the script keeps no
// list of slots.
function token_(slot) {
  var mac = hmac_(PROTOCOL + '\n' + slot).slice(0, 16);
  return Utilities.base64EncodeWebSafe(mac).replace(/=+$/, '');
}

// An exact member set: no more, no fewer.
function exactKeys_(o, keys) {
  var got = Object.keys(o).sort();
  if (got.length !== keys.length) return false;
  for (var i = 0; i < keys.length; i++) if (got[i] !== keys[i]) return false;
  return true;
}

function isObject_(o) {
  return o !== null && typeof o === 'object' && !Array.isArray(o);
}

function smallInt_(x, lo, hi) {
  return typeof x === 'number' && Number.isSafeInteger(x) && x >= lo && x <= hi;
}

// The UTC day as YYYYMMDD; offset in days.
function day_(offset) {
  return new Date(Date.now() + (offset || 0) * 86400000).toISOString().slice(0, 10).replace(/-/g, '');
}

function randName_(n) {
  var bytes = Utilities.computeDigest(Utilities.DigestAlgorithm.SHA_256, Utilities.getUuid());
  var out = '';
  for (var i = 0; i < n; i++) out += BASE32.charAt(((bytes[i] + 256) % 256) & 31);
  return out;
}

function count_(s) {
  var p = String(s || '0,0').split(',');
  return { parts: parseInt(p[0], 10) || 0, bytes: parseInt(p[1], 10) || 0 };
}

function revoked_(props) {
  try {
    var r = JSON.parse(props.getProperty('revoked') || '[]');
    return Array.isArray(r) ? r : [];
  } catch (err) {
    return [];
  }
}

function folder_(props) {
  var id = props.getProperty('folder');
  if (!id) throw new Error('no folder');
  return DriveApp.getFolderById(id);
}

// A file of this script's folder, or null.
function ownFile_(props, id) {
  if (typeof id !== 'string' || !ID_RE.test(id)) return null;
  var want = props.getProperty('folder');
  var f;
  try {
    f = DriveApp.getFileById(id);
  } catch (err) {
    return null;
  }
  if (f.isTrashed()) return null;
  var parents = f.getParents();
  while (parents.hasNext()) {
    if (parents.next().getId() === want) return f;
  }
  return null;
}

// ---- web app -------------------------------------------------------

function doGet(e) {
  return ContentService.createTextOutput('Nothing here.').setMimeType(ContentService.MimeType.TEXT);
}

// A body with a member "op" is the publisher's (authenticated); every
// other body is a phone's upload. Both are checked for size first.
function doPost(e) {
  var raw = e && e.postData && typeof e.postData.contents === 'string' ? e.postData.contents : '';
  if (raw.length > MAX_BODY) return fail_('too_large');
  var req;
  try {
    req = JSON.parse(raw);
  } catch (err) {
    return fail_('malformed');
  }
  if (!isObject_(req)) return fail_('malformed');
  if (Object.prototype.hasOwnProperty.call(req, 'op')) return op_(req);
  return upload_(req);
}

// {"v":1,"s":slot,"k":tok,"r":rid,"i":i,"n":n,"b":base64}. Nothing
// touches Drive before the token check.
function upload_(req) {
  if (!exactKeys_(req, UPLOAD_KEYS) || req.v !== 1 ||
      typeof req.s !== 'string' || !SLOT_RE.test(req.s) ||
      typeof req.k !== 'string' || !TOK_RE.test(req.k) ||
      typeof req.r !== 'string' || !RID_RE.test(req.r) ||
      !smallInt_(req.n, 1, MAX_PARTS) || !smallInt_(req.i, 1, req.n) ||
      typeof req.b !== 'string' || req.b.length > MAX_B || !B64_RE.test(req.b)) {
    return fail_('malformed');
  }
  if (!sameText_(req.k, token_(req.s))) return fail_('refused');
  // From here a Drive or Properties failure is answered "drive" (never
  // Apps Script's HTML error page, which the phone and the publisher
  // would take for "not the inbox").
  var props, lock, got;
  try {
    props = PropertiesService.getScriptProperties();
    if (revoked_(props).indexOf(req.s) >= 0) return fail_('revoked');
    lock = LockService.getScriptLock();
    got = lock.tryLock(5000);
  } catch (err) {
    return fail_('drive');
  }
  if (!got) return fail_('busy');
  try {
    var day = day_(0);
    var slotKey = 'q.' + day + '.' + req.s;
    var allKey = 'q.' + day;
    var slot = count_(props.getProperty(slotKey));
    var all = count_(props.getProperty(allKey));
    var files = parseInt(props.getProperty('files') || '0', 10) || 0;
    var size = req.b.length;
    if (slot.parts + 1 > SLOT_PARTS_DAY || slot.bytes + size > SLOT_BYTES_DAY) return fail_('quota');
    if (all.parts + 1 > ALL_PARTS_DAY || all.bytes + size > ALL_BYTES_DAY || files + 1 > MAX_FILES) {
      return fail_('full');
    }
    var name = req.s + '.' + req.r + '.' + req.i + '.' + req.n + '.' + randName_(6);
    try {
      folder_(props).createFile(name, req.b, 'text/plain');
    } catch (err) {
      return fail_('drive');
    }
    var next = {};
    next[slotKey] = (slot.parts + 1) + ',' + (slot.bytes + size);
    next[allKey] = (all.parts + 1) + ',' + (all.bytes + size);
    next.files = String(files + 1);
    try {
      props.setProperties(next, false);
    } catch (err) {
      // The part IS stored: answering anything but ok would have the
      // phone send it again. The sweep recounts the files.
    }
    return answer_({ ok: true });
  } catch (err) {
    return fail_('drive');
  } finally {
    lock.releaseLock();
  }
}

// Runs fn under the script lock (waiting at most ms), or answers busy.
function locked_(ms, fn) {
  var lock = LockService.getScriptLock();
  if (!lock.tryLock(ms)) return fail_('busy');
  try {
    return fn();
  } finally {
    lock.releaseLock();
  }
}

// {"op":op,"t":unix seconds,"nonce":16 b64url,"a":args JSON text,"mac":hex},
// mac = HMAC-SHA256(drop key, "daal-drop-v1-op\n" + op + "\n" + t + "\n" + nonce + "\n" + a).
function op_(req) {
  if (!exactKeys_(req, OP_KEYS) || typeof req.op !== 'string' || OPS.indexOf(req.op) < 0 ||
      typeof req.t !== 'number' || !Number.isSafeInteger(req.t) ||
      typeof req.nonce !== 'string' || !NONCE_RE.test(req.nonce) ||
      typeof req.a !== 'string' || typeof req.mac !== 'string' || !MAC_RE.test(req.mac)) {
    return fail_('malformed');
  }
  var mac = hex_(hmac_(PROTOCOL + '-op\n' + req.op + '\n' + String(req.t) + '\n' + req.nonce + '\n' + req.a));
  if (!sameText_(req.mac, mac)) return fail_('refused');
  if (Math.abs(Math.floor(Date.now() / 1000) - req.t) > OP_SKEW) return fail_('refused');
  var args;
  try {
    args = JSON.parse(req.a);
  } catch (err) {
    return fail_('malformed');
  }
  if (!isObject_(args)) return fail_('malformed');
  try {
    // Under the lock, so one nonce is honoured once. The lock is held
    // for that alone: the op's Drive work (a list, a fetch, trashing up
    // to 100 files) runs without it, so a phone's upload is not kept
    // waiting behind the publisher (only the counters, the revoked list
    // and a sweep take it again).
    var seen = locked_(10000, function () {
      var cache = CacheService.getScriptCache();
      var nk = 'n.' + req.nonce;
      if (cache.get(nk) !== null) return fail_('refused');
      cache.put(nk, '1', NONCE_TTL);
      return null;
    });
    if (seen !== null) return seen;
    return run_(req.op, args, req.nonce);
  } catch (err) {
    // A Drive or Properties failure: a word, not Apps Script's HTML page.
    return fail_('drive');
  }
}

function run_(op, args, nonce) {
  var props = PropertiesService.getScriptProperties();
  switch (op) {
    case 'ping':
      if (!exactKeys_(args, [])) return fail_('malformed');
      return answer_({ ok: true, p: PROTOCOL, m: hex_(hmac_(PROTOCOL + '-pong\n' + nonce)) });
    case 'list':
      return list_(props, args);
    case 'fetch': {
      if (!exactKeys_(args, ['id'])) return fail_('malformed');
      var f = ownFile_(props, args.id);
      if (!f) return fail_('not_found');
      var b = f.getBlob().getDataAsString();
      if (b.length > MAX_B) return fail_('too_large');
      return answer_({ ok: true, b: b });
    }
    case 'delete': {
      if (!exactKeys_(args, ['ids']) || !Array.isArray(args.ids) || args.ids.length > DELETE_MAX) {
        return fail_('malformed');
      }
      var n = 0;
      for (var i = 0; i < args.ids.length; i++) {
        var d = ownFile_(props, args.ids[i]);
        if (d) {
          d.setTrashed(true);
          n++;
        }
      }
      // A busy lock leaves the counter high; the next sweep recounts.
      locked_(10000, function () {
        var files = parseInt(props.getProperty('files') || '0', 10) || 0;
        props.setProperty('files', String(Math.max(0, files - n)));
        return null;
      });
      return answer_({ ok: true, n: n });
    }
    case 'revoke':
    case 'unrevoke': {
      if (!exactKeys_(args, ['slot']) || typeof args.slot !== 'string' || !SLOT_RE.test(args.slot)) {
        return fail_('malformed');
      }
      return locked_(10000, function () {
        var list = revoked_(props).filter(function (s) { return s !== args.slot; });
        if (op === 'revoke') {
          if (list.length >= MAX_REVOKED) return fail_('full');
          list.push(args.slot);
        }
        props.setProperty('revoked', JSON.stringify(list));
        return answer_({ ok: true });
      });
    }
    case 'sweep':
      if (!exactKeys_(args, [])) return fail_('malformed');
      return locked_(10000, function () { return answer_({ ok: true, n: sweep_() }); });
  }
  return fail_('malformed');
}

// {"after": cursor or "", "max": 1..200}. The first page of a listing
// sweeps first, at most once an hour (under the lock; skipped when the
// lock is busy): a sweep walks the whole folder, and a fetch lists up to
// ten pages.
function list_(props, args) {
  if (!exactKeys_(args, ['after', 'max']) || typeof args.after !== 'string' ||
      !smallInt_(args.max, 1, LIST_MAX)) {
    return fail_('malformed');
  }
  try {
    if (args.after === '') {
      var now = Math.floor(Date.now() / 1000);
      var last = parseInt(props.getProperty('swept') || '0', 10) || 0;
      if (now - last >= SWEEP_EVERY) {
        var lock = LockService.getScriptLock();
        if (lock.tryLock(5000)) {
          try {
            sweep_();
            props.setProperty('swept', String(now));
          } finally {
            lock.releaseLock();
          }
        }
      }
    }
    var it = args.after === '' ? folder_(props).searchFiles('trashed = false')
                               : DriveApp.continueFileIterator(args.after);
    var out = [];
    while (out.length < args.max && it.hasNext()) {
      var f = it.next();
      out.push({ id: f.getId(), name: f.getName(), size: f.getSize(),
                 t: Math.floor(f.getDateCreated().getTime() / 1000) });
    }
    return answer_({ ok: true, files: out, next: it.hasNext() ? it.getContinuationToken() : null });
  } catch (err) {
    return fail_('drive');
  }
}

// Trashes files older than KEEP_DAYS, drops day counters older than two
// days and recounts the files. Run by authenticated ops and the daily
// trigger only, never by a phone's upload. The caller holds the lock.
function sweep_() {
  var props = PropertiesService.getScriptProperties();
  if (!props.getProperty('folder')) return 0;
  var cutoff = Date.now() - KEEP_DAYS * 86400000;
  var n = 0;
  var kept = 0;
  var it = folder_(props).searchFiles('trashed = false');
  while (it.hasNext()) {
    var f = it.next();
    if (f.getDateCreated().getTime() < cutoff) {
      f.setTrashed(true);
      n++;
    } else {
      kept++;
    }
  }
  var keep = ['q.' + day_(0), 'q.' + day_(-1)];
  var all = props.getProperties();
  for (var k in all) {
    if (k.indexOf('q.') !== 0) continue;
    var dayKey = k.split('.').slice(0, 2).join('.');
    if (keep.indexOf(dayKey) < 0) props.deleteProperty(k);
  }
  props.setProperty('files', String(kept));
  return n;
}

// The daily trigger's handler.
function daily() {
  var lock = LockService.getScriptLock();
  if (!lock.tryLock(30000)) return;
  try {
    sweep_();
  } finally {
    lock.releaseLock();
  }
}

// Run once in the editor: makes the folder (a neutral name) and the
// daily trigger. Running it again changes nothing.
function setup() {
  var props = PropertiesService.getScriptProperties();
  var id = props.getProperty('folder');
  var ok = false;
  if (id) {
    try {
      DriveApp.getFolderById(id).getName();
      ok = true;
    } catch (err) {
      ok = false;
    }
  }
  if (!ok) {
    var folder = DriveApp.createFolder('d-' + randName_(6));
    props.setProperty('folder', folder.getId());
  }
  if (props.getProperty('files') === null) props.setProperty('files', '0');
  var triggers = ScriptApp.getProjectTriggers();
  var has = false;
  for (var i = 0; i < triggers.length; i++) {
    if (triggers[i].getHandlerFunction() === 'daily') has = true;
  }
  if (!has) ScriptApp.newTrigger('daily').timeBased().everyDays(1).create();
}
