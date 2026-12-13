// Runs Drop.gs under node with stand-ins for the Apps Script services
// it uses, so the Go tests can drive the REAL script text line by line
// (drop_script_test.go). Test-only; never shipped, never pasted.
//
// Protocol: one JSON request per stdin line, one JSON answer per stdout
// line.
//   {"do":"load","code":"<script>","now":<ms>}  → {"ok":true}
//   {"do":"post","body":"<text>"}              → the script's answer (parsed)
//   {"do":"get"}                                → {"text": doGet's text}
//   {"do":"setup"} / {"do":"daily"}             → {"ok":true}
//   {"do":"token","slot":"<s>"}                 → {"tok": token_(s)}
//   {"do":"clock","ms":<ms>}                    → {"ok":true}   (set the clock)
//   {"do":"age","ms":<ms>}                      → {"ok":true}   (every file older)
//   {"do":"state"}                              → props, files, triggers, folders
//   {"do":"fault","what":"blob|trash|setprops","on":bool} → {"ok":true}
//                                                 (that service call throws)
'use strict';
const vm = require('vm');
const crypto = require('crypto');
const readline = require('readline');

let clock = 0;
let ctx = null;
let props = {};
let cache = {};
let folders = {};
let files = {};
let triggers = [];
let nextId = 0;
let faults = {};

const signed = (buf) => Array.from(buf, (b) => (b > 127 ? b - 256 : b));
const unsigned = (arr) => Buffer.from(arr.map((b) => (b + 256) % 256));
const newId = (p) => p + crypto.randomBytes(12).toString('hex') + String(nextId++);

function iterator(list, folderId, start) {
  let i = start;
  return {
    hasNext: () => i < list.length,
    next: () => list[i++],
    getContinuationToken: () => 'it:' + folderId + ':' + i,
  };
}

function liveFiles(folderId) {
  return Object.values(files).filter((f) => f._parent === folderId && !f._trashed)
    .sort((a, b) => a._seq - b._seq);
}

function makeFolder(name) {
  const id = newId('fold');
  const folder = {
    _name: name,
    getId: () => id,
    getName: () => name,
    createFile: (fname, content, mime) => {
      if (typeof content !== 'string' || mime !== 'text/plain') throw new Error('createFile args');
      const fid = newId('file');
      const created = new Date(clock);
      const f = {
        _parent: id, _trashed: false, _content: content, _created: created, _seq: nextId,
        getId: () => fid,
        getName: () => fname,
        getSize: () => Buffer.byteLength(f._content, 'utf8'),
        getDateCreated: () => new Date(f._created.getTime()),
        isTrashed: () => f._trashed,
        setTrashed: (t) => {
          if (faults.trash) throw new Error('Drive: service error');
          f._trashed = !!t;
          return f;
        },
        getParents: () => iterator([folder], id, 0),
        getBlob: () => ({
          getDataAsString: () => {
            if (faults.blob) throw new Error('Drive: service error');
            return f._content;
          },
        }),
      };
      files[fid] = f;
      return f;
    },
    searchFiles: (q) => {
      if (q !== 'trashed = false') throw new Error('unexpected query ' + q);
      return iterator(liveFiles(id), id, 0);
    },
  };
  folders[id] = folder;
  return folder;
}

function services() {
  return {
    Utilities: {
      newBlob: (s) => ({ getBytes: () => signed(Buffer.from(s, 'utf8')) }),
      base64Decode: (s) => signed(Buffer.from(s, 'base64')),
      base64EncodeWebSafe: (arr) => unsigned(arr).toString('base64').replace(/\+/g, '-').replace(/\//g, '_'),
      computeHmacSha256Signature: (value, key) =>
        signed(crypto.createHmac('sha256', unsigned(key)).update(unsigned(value)).digest()),
      computeDigest: (alg, s) => {
        if (alg !== 'SHA_256') throw new Error('digest alg');
        return signed(crypto.createHash('sha256').update(String(s), 'utf8').digest());
      },
      DigestAlgorithm: { SHA_256: 'SHA_256' },
      getUuid: () => crypto.randomUUID(),
    },
    ContentService: {
      MimeType: { JSON: 'JSON', TEXT: 'TEXT' },
      createTextOutput: (s) => {
        const out = { text: String(s), mime: null };
        out.setMimeType = (m) => { out.mime = m; return out; };
        return out;
      },
    },
    PropertiesService: {
      getScriptProperties: () => ({
        getProperty: (k) => (Object.prototype.hasOwnProperty.call(props, k) ? props[k] : null),
        setProperty: (k, v) => { props[k] = String(v); },
        setProperties: (o, deleteOthers) => {
          if (faults.setprops) throw new Error('Properties: service error');
          if (deleteOthers) props = {};
          for (const k of Object.keys(o)) props[k] = String(o[k]);
        },
        getProperties: () => Object.assign({}, props),
        deleteProperty: (k) => { delete props[k]; },
      }),
    },
    LockService: { getScriptLock: () => ({ tryLock: () => true, releaseLock: () => {} }) },
    CacheService: {
      getScriptCache: () => ({
        get: (k) => (cache[k] && cache[k].until > clock ? cache[k].v : null),
        put: (k, v, ttl) => { cache[k] = { v: String(v), until: clock + ttl * 1000 }; },
      }),
    },
    DriveApp: {
      createFolder: (name) => makeFolder(name),
      getFolderById: (id) => {
        if (!folders[id]) throw new Error('no such folder');
        return folders[id];
      },
      getFileById: (id) => {
        if (!files[id]) throw new Error('no such file');
        return files[id];
      },
      continueFileIterator: (tok) => {
        const m = /^it:([^:]+):(\d+)$/.exec(tok);
        if (!m) throw new Error('bad token');
        return iterator(liveFiles(m[1]), m[1], parseInt(m[2], 10));
      },
    },
    ScriptApp: {
      getProjectTriggers: () => triggers.slice(),
      newTrigger: (fn) => ({
        timeBased: () => ({
          everyDays: (n) => ({
            create: () => {
              const t = { fn: fn, days: n, getHandlerFunction: () => fn };
              triggers.push(t);
              return t;
            },
          }),
        }),
      }),
    },
  };
}

function handle(req) {
  switch (req.do) {
    case 'load': {
      clock = req.now;
      ctx = vm.createContext(services());
      vm.runInContext('Date.now = function () { return __now(); };', Object.assign(ctx, { __now: () => clock }));
      vm.runInContext(req.code, ctx, { filename: 'Drop.gs' });
      return { ok: true };
    }
    case 'post': {
      const out = ctx.doPost({ postData: { contents: req.body, type: 'application/json' } });
      if (out.mime !== 'JSON') throw new Error('answer not JSON mime');
      return JSON.parse(out.text);
    }
    case 'get':
      return { text: ctx.doGet({ parameter: {} }).text };
    case 'setup':
      ctx.setup();
      return { ok: true };
    case 'daily':
      ctx.daily();
      return { ok: true };
    case 'token':
      return { tok: ctx.token_(req.slot) };
    case 'clock':
      clock = req.ms;
      return { ok: true };
    case 'fault':
      faults[req.what] = !!req.on;
      return { ok: true };
    case 'age':
      for (const f of Object.values(files)) f._created = new Date(f._created.getTime() - req.ms);
      return { ok: true };
    case 'state':
      return {
        props: props,
        live: Object.values(files).filter((f) => !f._trashed).length,
        trashed: Object.values(files).filter((f) => f._trashed).length,
        triggers: triggers.map((t) => t.fn + '/' + t.days),
        folders: Object.values(folders).map((f) => f._name),
      };
    default:
      throw new Error('unknown request');
  }
}

const rl = readline.createInterface({ input: process.stdin });
rl.on('line', (line) => {
  let out;
  try {
    out = handle(JSON.parse(line));
  } catch (err) {
    out = { harness_error: String(err && err.stack ? err.stack : err) };
  }
  process.stdout.write(JSON.stringify(out) + '\n');
});
