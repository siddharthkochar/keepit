// A small stand-in for the KeepIt server, for working on the web screens and for the browser tests.
// It follows docs/api.md, keeps everything in memory and serves the built files in web/dist.
//
//   npm run build && npm run mock            then open http://127.0.0.1:8787
//   node dev/mock-server.mjs --port 9000 --demo
//
// Special addresses when saving: containing "fail" (video fails), "blocked" (needs the bookmark),
// "slow" (downloads take longer), "refuse" (not accepted).
// Extra calls under /__test/ exist only here.

import { createServer } from 'node:http';
import { readFileSync, existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, extname, join, normalize } from 'node:path';
import { randomBytes } from 'node:crypto';

const root = dirname(fileURLToPath(import.meta.url));
const dist = join(root, '..', 'dist');
const mockHtml = readFileSync(join(root, '..', '..', 'mock', 'keepit-mock.html'), 'utf8');
const MP4 = Buffer.from(/const VIDEO="data:video\/mp4;base64,([^"]+)"/.exec(mockHtml)[1], 'base64');

const types = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  '.mp4': 'video/mp4',
  '.webmanifest': 'application/manifest+json',
};

const csp =
  "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'";

/** Drawn sample pictures, the same ones as in the approved mock-up. */
function art(kind, h = 300) {
  const a = {
    hills: `<rect width="400" height="${h}" fill="#f6c67a"/><circle cx="290" cy="90" r="38" fill="#fff1cf"/><path d="M0 ${h * 0.6}L110 ${h * 0.35} 220 ${h * 0.62} 320 ${h * 0.42} 400 ${h * 0.58}V${h}H0Z" fill="#c8664a"/><path d="M0 ${h * 0.8}L140 ${h * 0.56} 260 ${h * 0.8} 400 ${h * 0.62}V${h}H0Z" fill="#5b2f45"/>`,
    desk: `<rect width="400" height="${h}" fill="#cfe0e6"/><rect y="${h * 0.72}" width="400" height="${h}" fill="#8a5a3c"/><rect x="110" y="${h * 0.28}" width="180" height="${h * 0.36}" rx="8" fill="#1d2b36"/><rect x="120" y="${h * 0.32}" width="160" height="${h * 0.27}" fill="#57b8a0"/>`,
    plant: `<rect width="400" height="${h}" fill="#e9e2f3"/><path d="M200 ${h * 0.7}C120 ${h * 0.6} 90 ${h * 0.3} 110 ${h * 0.15}C190 ${h * 0.25} 205 ${h * 0.5} 200 ${h * 0.7}C205 ${h * 0.45} 250 ${h * 0.25} 310 ${h * 0.22}C310 ${h * 0.45} 270 ${h * 0.62} 200 ${h * 0.7}" fill="#2f7d53"/><path d="M150 ${h * 0.68}h100l-14 ${h * 0.24}h-72z" fill="#c65b3a"/>`,
    chart: `<rect width="400" height="${h}" fill="#16232e"/>${[0.3, 0.45, 0.38, 0.6, 0.52, 0.74, 0.86].map((v, i) => `<rect x="${45 + i * 46}" y="${h * (0.92 - v * 0.75)}" width="28" height="${h * v * 0.75}" rx="4" fill="${i === 6 ? '#f2b134' : '#3f8fb5'}"/>`).join('')}`,
    cat: `<rect width="400" height="${h}" fill="#ffd9c7"/><path d="M110 ${h * 0.25}L150 ${h * 0.42}H250L290 ${h * 0.25}V${h * 0.65}C290 ${h * 0.95} 110 ${h * 0.95} 110 ${h * 0.65}Z" fill="#39424e"/><circle cx="165" cy="${h * 0.58}" r="13" fill="#f6d64a"/><circle cx="235" cy="${h * 0.58}" r="13" fill="#f6d64a"/>`,
    room: `<rect width="400" height="${h}" fill="#dfe8d8"/><rect x="40" y="${h * 0.15}" width="110" height="${h * 0.35}" fill="#9cc7da"/><rect y="${h * 0.8}" width="400" height="${h}" fill="#b98d62"/><rect x="180" y="${h * 0.5}" width="190" height="${h * 0.3}" rx="18" fill="#3d6b8c"/>`,
  };
  return Buffer.from(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 ${h}" width="400" height="${h}">${a[kind] ?? a.hills}</svg>`);
}

export function createMock({ demo = false, stepMs = 250 } = {}) {
  let db;
  const clients = new Set();
  let counter = 0;
  const id = (p) => `${p}${Date.now().toString(36)}${(++counter).toString(36).padStart(4, '0')}`;
  const now = () => new Date().toISOString();

  function reset(options = {}) {
    for (const t of db?.timers ?? []) clearTimeout(t);
    db = {
      users: [],
      sessions: new Map(),
      invites: new Map(),
      items: [],
      uploads: new Map(),
      imports: new Map(),
      tokens: [],
      shares: [],
      unlocked: new Set(),
      timers: new Set(),
      stepMs: options.stepMs ?? stepMs,
      settings: {
        tagger: { provider: 'off', baseUrl: '', model: '', keySet: false },
        video: { maxHeight: 720, maxMB: 500 },
        workers: { video: 1, other: 2 },
        publicUrl: '',
      },
      failUploads: 0,
      delays: {},
      fail: [],
      log: [],
      chunkSize: options.chunkSize ?? 8 * 1024 * 1024,
    };
    if (options.user) addUser(options.user.name, options.user.password, true);
    if (options.demo ?? demo) seedDemo();
  }

  function addUser(name, password, admin) {
    const user = { id: id('u'), name, password, admin, storageLimit: 0, disabled: false, saveKey: randomBytes(12).toString('hex'), pin: '', privateTags: [] };
    db.users.push(user);
    return user;
  }

  const publicUser = (u) => ({ id: u.id, name: u.name, admin: u.admin });

  function media(type, name, mime, data, extra = {}) {
    const m = { id: id('m'), type, name, mime, size: data.length, width: 0, height: 0, duration: 0, ...extra, data, removed: false };
    return m;
  }
  const picture = (kind, h = 300) => media('image', `${kind}.svg`, 'image/svg+xml', art(kind, h), { width: 400, height: h });
  const clip = () => media('video', 'clip.mp4', 'video/mp4', MP4, { width: 640, height: 360, duration: 12 });

  function makeItem(o) {
    const at = o.created ?? now();
    const item = {
      id: id('i'),
      version: 1,
      kind: 'article',
      url: '',
      site: '',
      title: '',
      text: '',
      tags: [],
      ownTags: [],
      notShared: [],
      created: at,
      updated: at,
      trashedAt: null,
      complete: true,
      media: [],
      jobs: [],
      needsBrowser: false,
      ...o,
    };
    db.items.push(item);
    return item;
  }

  const userById = (uid) => db.users.find((u) => u.id === uid);
  const isHidden = (item) => !!item.private || item.tags.some((t) => userById(item.owner).privateTags.includes(t));
  const shownMedia = (item, base) =>
    item.media
      .filter((m) => !m.removed)
      .map(({ data, removed, noThumb, ...m }) => ({
        ...m,
        url: `${base}/media/${item.id}/${m.id}`,
        thumb: m.type === 'file' || noThumb ? '' : `${base}/thumb/${item.id}/${m.id}`,
      }));

  // ----- sharing -----

  const person = (u) => ({ id: u.id, name: u.name });
  /** The people something is shared with, without those whose account is off. */
  const sharedPeople = (owner, kind, target) =>
    db.shares
      .filter((s) => s.owner === owner && s.kind === kind && s.target === target)
      .map((s) => userById(s.person))
      .filter((u) => !u.disabled)
      .map(person);
  /** The owner put the tag there, and did not answer "No". */
  const ownTag = (item, tag) => item.tags.includes(tag) && item.ownTags.includes(tag) && !item.notShared.includes(tag);
  const sharable = (item) => !item.trashedAt && !isHidden(item) && !userById(item.owner).disabled;

  /** The one rule for who sees an item. */
  const canSee = (who, item) =>
    !who.disabled &&
    who.id !== item.owner &&
    sharable(item) &&
    db.shares.some((s) => s.owner === item.owner && s.person === who.id && (s.kind === 'item' ? s.target === item.id : ownTag(item, s.target)));

  const waitingTags = (item) => item.tags.filter((t) => !item.ownTags.includes(t) && !item.notShared.includes(t));
  const asks = (item) =>
    sharable(item)
      ? waitingTags(item)
          .map((tag) => ({ tag, people: sharedPeople(item.owner, 'tag', tag).map((p) => p.name) }))
          .filter((a) => a.people.length)
      : [];

  /** What a person gets: only these fields, and only the tags shared with them. */
  function sharedView(item, who) {
    const { id, kind, url, site, title, text, created, updated } = item;
    const tags = item.tags.filter((t) => ownTag(item, t) && db.shares.some((s) => s.owner === item.owner && s.person === who.id && s.kind === 'tag' && s.target === t));
    return { id, kind, url, site, title, text, created, updated, tags, media: shownMedia(item, '/shared'), owner: person(userById(item.owner)) };
  }

  /** Keeps "own" and "No" only for tags the item still has. */
  function prune(item) {
    item.ownTags = item.ownTags.filter((t) => item.tags.includes(t));
    item.notShared = item.notShared.filter((t) => item.tags.includes(t));
  }

  /** Removes shares and answers with the people who lost one. */
  function unshare(match) {
    const gone = db.shares.filter(match).map((s) => s.person);
    db.shares = db.shares.filter((s) => !match(s));
    return gone;
  }

  /** Tells everyone the owner shares with that something may have changed. No ids in it. */
  function tell(owner, also = []) {
    for (const who of new Set([...db.shares.filter((s) => s.owner === owner).map((s) => s.person), ...also])) send(who, 'shared', {});
  }

  function view(item, short = false) {
    const sharedWith = db.users.filter((u) => canSee(u, item)).map((u) => u.name);
    const ask = asks(item);
    return {
      ...item,
      hidden: isHidden(item),
      owner: undefined,
      ownTags: undefined,
      notShared: undefined,
      sharedWith: sharedWith.length ? sharedWith : undefined,
      ask: ask.length ? ask : undefined,
      text: short ? item.text.slice(0, 300) : item.text,
      tags: [...item.tags],
      jobs: item.jobs.map((j) => ({ ...j })),
      media: shownMedia(item, ''),
    };
  }

  /** Only who is shared with changed: the version stays, so an open editor is not disturbed. */
  const told = (item) => send(item.owner, 'item', view(item));

  function send(userId, event, data) {
    for (const c of clients) {
      if (c.userId !== userId) continue;
      const secret = event === 'item' && data.hidden && !db.unlocked.has(c.sid);
      c.res.write(`event: ${secret ? 'removed' : event}\ndata: ${JSON.stringify(secret ? { id: data.id } : data)}\n\n`);
    }
  }
  function changed(item) {
    prune(item);
    item.version++;
    item.updated = now();
    send(item.owner, 'item', view(item));
    tell(item.owner);
  }

  function later(ms, fn) {
    const t = setTimeout(() => {
      db.timers.delete(t);
      fn();
    }, ms);
    db.timers.add(t);
  }

  function runJobs(item) {
    const url = item.url;
    const wait = url.includes('slow') ? db.stepMs * 6 : db.stepMs;
    const job = (part) => item.jobs.find((j) => j.part === part);
    const set = (part, state, message = '', progress = 0) => Object.assign(job(part), { state, message, progress });
    const steps = [
      () => set('text', 'running'),
      () => {
        if (url.includes('blocked')) {
          item.needsBrowser = true;
          set('text', 'failed', 'This site blocks servers.');
          set('images', 'none');
          set('video', 'none');
          set('tags', 'none');
          item.complete = false;
          return 'stop';
        }
        set('text', 'done');
        if (item.title === url.replace(/^https?:\/\//, '')) item.title = `Sample page saved from ${item.site}`;
        item.text ||= 'The text of the page would appear here, ready to read offline and to edit.';
        set('images', 'running');
      },
      () => {
        item.media.push(picture('hills'));
        set('images', 'done');
        set('video', 'running', '', 0.3);
      },
      () => set('video', 'running', '', 0.7),
      () => {
        if (url.includes('fail')) set('video', 'failed', 'The video could not be downloaded.');
        else {
          item.media.unshift(clip());
          item.kind = 'video';
          set('video', 'done');
        }
        set('tags', 'running');
      },
      () => {
        set('tags', 'done');
        if (!item.tags.includes('sample')) item.tags.push('sample');
        item.complete = !url.includes('fail');
        send(item.owner, 'tags', {});
      },
    ];
    let n = 0;
    const step = () => {
      if (!db.items.includes(item)) return;
      const result = steps[n++]();
      changed(item);
      if (result !== 'stop' && n < steps.length) later(wait, step);
    };
    later(wait, step);
  }

  const newJobs = () => ['text', 'images', 'video', 'tags'].map((part) => ({ part, state: 'waiting', message: '', progress: 0 }));

  function saveUrl(user, url) {
    const known = db.items.find((i) => i.owner === user.id && i.url === url && !i.trashedAt);
    if (known) return { item: known, existing: true };
    const site = new URL(url).hostname.replace(/^www\./, '');
    const item = makeItem({ owner: user.id, url, site, title: url.replace(/^https?:\/\//, ''), complete: false, jobs: newJobs() });
    send(user.id, 'item', view(item));
    runJobs(item);
    return { item, existing: false };
  }

  function seed(user, count, prefix = 'Note', tags = ['bulk']) {
    for (let n = 0; n < count; n++) {
      makeItem({
        owner: user.id,
        kind: 'note',
        title: `${prefix} ${n + 1}`,
        text: 'Sample text.',
        tags: [...tags],
        created: new Date(Date.now() - 86400000 - n * 1000).toISOString(),
      });
    }
  }

  function seedDemo() {
    const user = db.users[0] ?? addUser('sid', 'password123', true);
    // A second person, to share with.
    if (db.users.length === 1) addUser('asha', 'password123', false);
    let age = 0;
    const I = (o) => makeItem({ owner: user.id, created: new Date(Date.now() - 60000 * ++age).toISOString(), ...o });
    const page = (site) => `https://${site}/a-page`;
    I({ title: 'How a Raspberry Pi 4 handles a full home server', site: 'youtube.com', url: page('youtube.com'), kind: 'video', media: [clip(), picture('desk')], tags: ['raspberrypi', 'homeserver'], text: 'A walk through one year of running photo backup, media and DNS on a single small computer.\n\nMain points\n- Memory runs out long before the processor does\n- Put the database on fast storage\n- Keep one spare SD card ready' });
    I({ title: 'Weekend on the ridge', site: 'reddit.com', url: page('reddit.com'), kind: 'image', media: [picture('hills', 420), picture('plant'), picture('room')], tags: ['travel', 'photography', 'mountains', 'sunrise', 'hiking', 'india', 'camera', 'camping', 'weather'], text: 'Three pictures from the post.\n\nTop comment: The second light at 6 am is worth the cold.' });
    I({ title: 'Things to ask the electrician', kind: 'note', tags: ['home'], text: '- Separate line for the kitchen oven\n- Earthing check\n- Two more sockets near the desk\n- Price for the balcony light' });
    I({ title: 'ripgrep: search text in files, very fast', site: 'github.com', url: page('github.com'), tags: ['code', 'tools'], text: 'ripgrep is a line-oriented search tool that looks through a folder for a pattern. It respects ignore files and skips hidden and binary files.' });
    I({ title: 'Reading a chart without fooling yourself', site: 'x.com', url: page('x.com'), kind: 'image', media: [picture('chart', 260)], tags: ['charts', 'learning'], text: 'A short thread about axis tricks: start at zero for bars, label the last point, and say where the data ends.' });
    I({ title: 'When the build passes on Friday evening', site: 'reddit.com', url: page('reddit.com') + '2', kind: 'image', media: [picture('cat', 340)], tags: ['meme', 'code'], text: 'Saved meme.' });
    I({ title: 'Post from r/selfhosted', site: 'reddit.com', url: page('reddit.com') + '3', needsBrowser: true, complete: false, jobs: [{ part: 'text', state: 'failed', message: 'Reddit asked for a login, so the text was not saved.', progress: 0 }] });
    I({ title: 'Small living room, better layout', site: 'example-home.com', url: page('example-home.com'), media: [picture('room', 280)], tags: ['home', 'design'], text: 'Move the sofa away from the wall, use one large rug instead of two small ones, and put lamps at three heights.' });
    I({ title: 'Colour test clip', site: 'x.com', url: page('x.com') + '2', kind: 'video', media: [clip()], tags: ['design'], text: 'A slow change between four colours.' });
    I({ title: 'Repotting without killing the plant', site: 'example-garden.com', url: page('example-garden.com'), media: [picture('plant', 360)], tags: ['home', 'plants'], text: 'Water it the day before. Go up one pot size only. Keep it out of direct sun for a week.' });
    const many = 'android backup banking bash bicycle birthday books bread budget camera camping career car cleaning coffee cooking css database debugging diet docker drawing electronics email exercise festival finance fonts furniture games gardening gifts git golang guitar health history insurance internet keyboard kids laptop learning2 linux maps math money monitor movies music network news notes painting paint password phone podcast politics printer privacy productivity python recipes repair router running'.split(' ');
    for (let n = 0; n < 44; n++) {
      const a = many[(n * 2) % many.length];
      const b = many[(n * 2 + 1) % many.length];
      I({ title: `Sample note about ${a} and ${b}`, kind: 'note', text: 'Sample text.', tags: [a, b, ...(n % 3 ? [] : ['home']), ...(n % 5 ? [] : ['tools'])] });
    }
  }

  function paged(found, p, each) {
    const start = Number(p.get('cursor') || 0);
    const limit = Math.min(200, Number(p.get('limit') || 60));
    return { items: found.slice(start, start + limit).map(each), next: start + limit < found.length ? String(start + limit) : null, total: found.length };
  }
  const newest = (a, b) => b.created.localeCompare(a.created) || b.id.localeCompare(a.id);

  function preview(user, tag) {
    const found = db.items.filter((i) => i.owner === user.id && i.tags.includes(tag) && sharable(i)).sort(newest);
    const title = (i) => ({ id: i.id, title: i.title || i.url.replace(/^https?:\/\//, '') || 'Untitled note' });
    return {
      people: sharedPeople(user.id, 'tag', tag),
      shared: found.filter((i) => ownTag(i, tag)).map(title),
      waiting: found.filter((i) => !ownTag(i, tag)).map((i) => ({ ...title(i), ...(i.notShared.includes(tag) ? { no: true } : {}) })),
    };
  }

  /** The person named in a share, or 404. */
  function other(user, pid) {
    const who = userById(pid);
    if (!who || who.disabled || who.id === user.id) throw new Fail(404, 'not_found', 'This person is not here.');
    return who;
  }

  const isPrivate = () => new Fail(409, 'private', 'Private things cannot be shared.');

  function addShare(owner, who, kind, target) {
    if (!db.shares.some((s) => s.owner === owner && s.person === who && s.kind === kind && s.target === target)) db.shares.push({ owner, person: who, kind, target });
  }

  async function sharing(req, res, seg, query, user, open, body) {
    const method = req.method;
    const [a, b, c] = seg;
    const mine = () => db.items.filter((i) => i.owner === user.id);
    if (method === 'GET' && a === 'people' && !b) return json(res, 200, db.users.filter((u) => u.id !== user.id && !u.disabled).map(person));
    if (method === 'GET' && a === 'shares' && b === 'waiting') {
      const found = mine().filter((i) => asks(i).length).sort(newest);
      return json(res, 200, paged(found, query, (i) => view(i, true)));
    }
    if (method === 'GET' && a === 'shares') {
      const own = db.shares.filter((s) => s.owner === user.id);
      const names = [...new Set(own.filter((s) => s.kind === 'tag').map((s) => s.target))].sort();
      const tags = names
        .map((name) => {
          const p = preview(user, name);
          return { name, people: p.people, shared: p.shared.length, waiting: p.waiting.filter((w) => !w.no).length };
        })
        .filter((t) => t.people.length);
      const items = mine()
        .filter((i) => !i.trashedAt && (open || !isHidden(i)))
        .sort(newest)
        .map((i) => ({ item: view(i, true), people: sharedPeople(user.id, 'item', i.id) }))
        .filter((s) => s.people.length);
      return json(res, 200, { tags, items });
    }
    if (a === 'tag-shares' && (method === 'PUT' || method === 'DELETE')) {
      const tag = seg.slice(2).join('/');
      if (method === 'PUT') {
        const who = other(user, b);
        if (user.privateTags.includes(tag)) throw isPrivate();
        addShare(user.id, who.id, 'tag', tag);
      } else unshare((s) => s.owner === user.id && s.person === b && s.kind === 'tag' && s.target === tag);
      for (const i of mine().filter((x) => x.tags.includes(tag) && !isHidden(x))) told(i);
      send(user.id, 'tags', {});
      tell(user.id, [b]);
      return json(res, 200, { people: sharedPeople(user.id, 'tag', tag) });
    }
    if (a === 'tag-shares' && b) {
      const tag = seg.slice(1).join('/');
      if (method === 'POST') {
        const ids = new Set((await body()).ids);
        for (const i of mine().filter((x) => ids.has(x.id) && x.tags.includes(tag) && sharable(x))) {
          i.ownTags = [...new Set([...i.ownTags, tag])];
          i.notShared = i.notShared.filter((t) => t !== tag);
          told(i);
        }
        tell(user.id);
      }
      return json(res, 200, preview(user, tag));
    }
    if (method === 'GET' && a === 'shared' && !b) {
      const owners = [...new Set(db.shares.filter((s) => s.person === user.id).map((s) => s.owner))].map(userById).filter((u) => !u.disabled);
      const from = query.get('from');
      const found = db.items.filter((i) => canSee(user, i) && (!from || i.owner === from)).sort(newest);
      return json(res, 200, { ...paged(found, query, (i) => sharedView(i, user)), people: owners.map(person) });
    }
    if (method === 'GET' && a === 'shared' && b === 'items') {
      const item = db.items.find((i) => i.id === c);
      if (!item || !canSee(user, item)) throw new Fail(404, 'not_found', 'This item is not here.');
      return json(res, 200, sharedView(item, user));
    }
    throw new Fail(404, 'not_found', 'Not found.');
  }

  /** A file of a shared item. */
  function sharedFile(req, res, url, user, kind, itemId, mediaId) {
    const item = db.items.find((i) => i.id === itemId);
    const found = item && user && canSee(user, item) && item.media.find((x) => x.id === mediaId && !x.removed);
    if (!found) return json(res, 404, { error: { code: 'not_found', message: 'Not found.' } });
    return sendMedia(req, res, url.searchParams, kind, found, { 'Cache-Control': 'private, no-cache' });
  }

  function sendMedia(req, res, query, kind, found, head = {}) {
    if (kind === 'thumb') {
      // The real server makes a small picture; here a picture is its own small picture.
      if (found.type === 'video') return file(req, res, art('desk', 225), 'image/svg+xml', head);
      return file(req, res, found.data, found.mime, head);
    }
    const extra = { 'Content-Security-Policy': 'sandbox', ...head };
    if (query.get('download') === '1') extra['Content-Disposition'] = `attachment; filename="${encodeURIComponent(found.name)}"`;
    return file(req, res, found.data, found.mime, extra);
  }

  function tagCounts(user, hidden) {
    const n = new Map();
    for (const i of db.items) if (i.owner === user.id && !i.trashedAt && isHidden(i) === hidden) for (const t of i.tags) n.set(t, (n.get(t) ?? 0) + 1);
    return [...n].map(([name, count]) => ({ name, count })).sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
  }

  function listItems(user, p, open) {
    const trash = p.get('trash') === '1';
    const q = (p.get('q') ?? '').toLowerCase().trim();
    let found = db.items.filter(
      (i) =>
        i.owner === user.id &&
        !!i.trashedAt === trash &&
        (trash ? open || !isHidden(i) : isHidden(i) === (p.get('private') === '1')) &&
        (!p.get('kind') || i.kind === p.get('kind')) &&
        (!p.get('tag') || i.tags.includes(p.get('tag'))),
    );
    const matches = new Map();
    if (q) {
      const words = q.split(/\s+/).map((w) => w.replace(/^#/, ''));
      const has = (s) => words.every((w) => s.toLowerCase().includes(w));
      found = found.filter((i) => {
        let m;
        if (has(i.title)) m = { field: 'title', line: i.title };
        else if (has(i.tags.join(' '))) m = { field: 'tag', line: i.tags.map((t) => '#' + t).join(' ') };
        else if (i.media.some((x) => !x.removed && has(x.name))) m = { field: 'file', line: i.media.find((x) => has(x.name)).name };
        else {
          const line = i.text.split('\n').find((l) => l.toLowerCase().includes(words[0]));
          if (line && has(`${i.title} ${i.text} ${i.site}`)) m = { field: 'text', line };
        }
        if (m) matches.set(i.id, m);
        return !!m;
      });
    }
    const rank = { title: 0, tag: 1, file: 2, text: 3 };
    found.sort((a, b) => (q ? rank[matches.get(a.id).field] - rank[matches.get(b.id).field] : 0) || b.created.localeCompare(a.created) || b.id.localeCompare(a.id));
    const start = Number(p.get('cursor') || 0);
    const limit = Math.min(200, Number(p.get('limit') || 60));
    return {
      items: found.slice(start, start + limit).map((i) => ({ ...view(i, true), match: matches.get(i.id) })),
      next: start + limit < found.length ? String(start + limit) : null,
      total: found.length,
    };
  }

  // ----- import -----

  /** Only a rough reading of the file: enough for the screen. A .zip counts as one Keep note. */
  function startImport(user, data, video) {
    if (db.imports.get(user.id)?.state === 'running') throw new Fail(409, 'busy', 'An import is already running.');
    const zip = data.subarray(0, 2).toString() === 'PK';
    const lines = data.toString().replace(/^\uFEFF/, '').split(/\r?\n/).filter(Boolean);
    const head = (lines.shift() ?? '').toLowerCase().split(',');
    if (!zip && !(head.includes('url') && head.includes('title'))) throw new Fail(400, 'bad_file', 'This is not a Google Keep .zip or a Raindrop .csv file.');
    const rows = zip ? [null] : lines.map((line) => Object.fromEntries(line.split(',').map((v, n) => [head[n], v])));
    const status = { state: 'running', kind: zip ? 'keep' : 'raindrop', video, total: rows.length, done: 0, added: 0, existing: 0, skipped: 0, failed: 0, message: '', problems: [] };
    db.imports.set(user.id, status);
    later(db.stepMs * 5, () => {
      for (const [n, row] of rows.entries()) {
        status.done++;
        if (row && !/^https?:/.test(row.url)) {
          status.failed++;
          status.problems.push({ name: row.title || `Line ${n + 2}`, reason: 'Only web addresses starting with http or https can be saved.' });
          continue;
        }
        const key = row?.url ?? 'keep';
        if (db.items.some((i) => i.owner === user.id && i.source === key)) {
          status.existing++;
          continue;
        }
        const item = makeItem({ owner: user.id, source: key, kind: row ? 'article' : 'note', url: row?.url ?? '', title: row?.title ?? 'Imported from Keep' });
        send(user.id, 'item', view(item));
        status.added++;
      }
      status.state = 'done';
    });
    return status;
  }

  // ----- HTTP -----

  class Fail {
    constructor(status, code, message, extra) {
      Object.assign(this, { status, code, message, extra });
    }
  }

  const read = (req, limit = 25 * 1024 * 1024) =>
    new Promise((resolve, reject) => {
      const parts = [];
      let size = 0;
      req.on('data', (d) => {
        size += d.length;
        if (size > limit) reject(new Fail(413, 'too_big', 'This is too big.'));
        else parts.push(d);
      });
      req.on('end', () => resolve(Buffer.concat(parts)));
      req.on('error', reject);
    });

  function json(res, status, body, headers = {}) {
    const data = body === undefined ? '' : JSON.stringify(body);
    res.writeHead(status, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store', ...headers });
    res.end(data);
  }

  const cookie = (req) => /keepit_session=([^;]+)/.exec(req.headers.cookie ?? '')?.[1];
  const session = (user) => {
    const sid = randomBytes(16).toString('hex');
    db.sessions.set(sid, user.id);
    return { 'Set-Cookie': `keepit_session=${sid}; Path=/; HttpOnly; SameSite=Lax; Max-Age=2592000` };
  };

  function file(req, res, data, type, extra = {}) {
    const range = /bytes=(\d*)-(\d*)/.exec(req.headers.range ?? '');
    const head = { 'Content-Type': type, 'Accept-Ranges': 'bytes', 'X-Content-Type-Options': 'nosniff', ...extra };
    if (range && (range[1] || range[2])) {
      let from = range[1] ? Number(range[1]) : data.length - Number(range[2]);
      let to = range[1] && range[2] ? Number(range[2]) : data.length - 1;
      to = Math.min(to, data.length - 1);
      if (from > to || from < 0) {
        res.writeHead(416, { 'Content-Range': `bytes */${data.length}` });
        return res.end();
      }
      res.writeHead(206, { ...head, 'Content-Range': `bytes ${from}-${to}/${data.length}`, 'Content-Length': to - from + 1 });
      return res.end(data.subarray(from, to + 1));
    }
    res.writeHead(200, { ...head, 'Content-Length': data.length });
    res.end(data);
  }

  function staticFile(req, res, path) {
    const name = path === '/' ? '/index.html' : path === '/clip' ? '/clip.html' : path;
    const full = join(dist, normalize(name));
    if (!full.startsWith(dist) || !existsSync(full) || !extname(full)) return json(res, 404, { error: { code: 'not_found', message: 'Not found.' } });
    file(req, res, readFileSync(full), types[extname(full)] ?? 'application/octet-stream', { 'Content-Security-Policy': csp });
  }

  async function control(req, res, path) {
    const body = JSON.parse((await read(req)).toString() || '{}');
    if (path === '/__test/reset') reset(body);
    else if (path === '/__test/seed') seed(db.users[0], body.count, body.prefix, body.tags);
    else if (path === '/__test/demo') seedDemo();
    else if (path === '/__test/item') {
      // An item in a state the API cannot make, for example a video without a small picture.
      const { files = [], ...fields } = body;
      const made = files.map((f) => media(f.type, f.name, f.mime, f.type === 'video' ? MP4 : Buffer.from(f.name), { noThumb: f.noThumb }));
      const item = makeItem({ owner: db.users[0].id, kind: 'note', ...fields, media: made });
      send(item.owner, 'item', view(item));
      return json(res, 200, view(item));
    }
    else if (path === '/__test/config') {
      for (const k of ['stepMs', 'failUploads', 'delays', 'fail', 'chunkSize']) if (body[k] !== undefined) db[k] = body[k];
    } else if (path === '/__test/drop-events') for (const c of clients) c.res.destroy();
    else if (path === '/__test/log') return json(res, 200, db.log);
    else if (path === '/__test/expire') db.sessions.clear();
    json(res, 200, {});
  }

  async function api(req, res, path, query) {
    const method = req.method;
    db.log.push(`${method} ${path}${query.size ? '?' + query : ''}`);
    const delay = Object.entries(db.delays).find(([k]) => `${method} ${path}`.startsWith(k));
    if (delay) await new Promise((r) => setTimeout(r, delay[1]));
    // Forced failures for tests: [{match: "PATCH /items", status: 500, times: 1}]
    const forced = db.fail.find((f) => `${method} ${path}`.startsWith(f.match) && f.times > 0);
    if (forced) {
      forced.times--;
      if (!forced.status) return req.socket.destroy();
      throw new Fail(forced.status, 'forced', forced.message ?? 'Something went wrong on the server.');
    }

    const sid = cookie(req);
    const bearer = /^Bearer (.+)$/.exec(req.headers.authorization ?? '')?.[1];
    const user =
      db.users.find((u) => u.id === db.sessions.get(sid)) ?? db.users.find((u) => u.id === db.tokens.find((t) => t.token === bearer)?.userId);
    const body = async () => JSON.parse((await read(req)).toString() || '{}');
    const seg = path.split('/').filter(Boolean).map(decodeURIComponent);
    const [a, b, c, d, e] = seg;
    const is = (m, p) => method === m && path === p;

    if (is('GET', '/status')) return json(res, 200, { setupNeeded: !db.users.length, user: user ? publicUser(user) : null, version: 'mock' });
    if (is('POST', '/setup')) {
      if (db.users.length) throw new Fail(403, 'setup_done', 'KeepIt is already set up.');
      const { name, password } = await body();
      if (!name || (password ?? '').length < 8) throw new Fail(400, 'weak', 'Use a password of at least 8 characters.');
      const u = addUser(name, password, true);
      return json(res, 201, publicUser(u), session(u));
    }
    if (is('POST', '/login')) {
      const { name, password } = await body();
      const u = db.users.find((x) => x.name === name && x.password === password && !x.disabled);
      if (!u) throw new Fail(401, 'bad_login', 'The name or password is not right.');
      return json(res, 200, publicUser(u), session(u));
    }
    if (a === 'invites' && b) {
      const invite = db.invites.get(b);
      if (!invite) throw new Fail(404, 'not_found', 'This invite link does not work any more.');
      if (method === 'GET') return json(res, 200, { code: b, expires: invite.expires });
      const { name, password } = await body();
      if (db.users.some((u) => u.name === name)) throw new Fail(409, 'taken', 'This name is already used.');
      const u = addUser(name, password, false);
      db.invites.delete(b);
      return json(res, 201, publicUser(u), session(u));
    }
    if (is('POST', '/clip')) {
      const { key, url, title, html } = await body();
      const owner = db.users.find((u) => u.saveKey === key);
      if (!owner) throw new Fail(401, 'bad_key', 'This button does not work any more.');
      const { item, existing } = saveUrl(owner, url);
      if (title) item.title = title;
      item.clipLength = html.length;
      changed(item);
      return json(res, existing ? 200 : 201, { ...view(item), existing });
    }
    if (is('POST', '/share')) {
      if (!user) throw new Fail(401, 'signed_out', 'Please sign in.');
      const form = new URLSearchParams((await read(req)).toString());
      const url = form.get('url') || /https?:\/\/\S+/.exec(form.get('text') ?? '')?.[0];
      const item = url
        ? saveUrl(user, url).item
        : makeItem({ owner: user.id, kind: 'note', title: form.get('title') ?? '', text: form.get('text') ?? '' });
      res.writeHead(303, { Location: `/#/item/${item.id}` });
      return res.end();
    }

    if (!user) throw new Fail(401, 'signed_out', 'Please sign in.');
    if (method !== 'GET' && !bearer && req.headers['x-keepit'] !== '1') throw new Fail(403, 'no_header', 'This request is not allowed.');

    if (is('POST', '/logout')) {
      db.sessions.delete(sid);
      return json(res, 200, {}, { 'Set-Cookie': 'keepit_session=; Path=/; Max-Age=0' });
    }
    if (is('GET', '/me')) {
      const storageUsed = db.items.filter((i) => i.owner === user.id).reduce((n, i) => n + i.media.reduce((s, m) => s + m.size, 0), 0);
      return json(res, 200, { user: publicUser(user), storageUsed, storageLimit: user.storageLimit, saveKey: user.saveKey });
    }
    if (is('POST', '/me/password')) {
      const { old, new: next } = await body();
      if (old !== user.password) throw new Fail(400, 'bad_password', 'The current password is not right.');
      user.password = next;
      return json(res, 200, {});
    }
    if (is('POST', '/me/savekey')) {
      user.saveKey = randomBytes(12).toString('hex');
      return json(res, 200, { saveKey: user.saveKey });
    }
    if (a === 'me' && b === 'tokens') {
      if (method === 'GET') return json(res, 200, db.tokens.filter((t) => t.userId === user.id).map(({ id, name }) => ({ id, name })));
      if (method === 'POST') {
        const { name } = await body();
        const t = { id: id('t'), name, token: randomBytes(20).toString('hex'), userId: user.id };
        db.tokens.push(t);
        return json(res, 201, { id: t.id, name, token: t.token });
      }
      db.tokens = db.tokens.filter((t) => !(t.id === c && t.userId === user.id));
      return json(res, 200, {});
    }

    if (is('GET', '/events')) {
      res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' });
      res.write('retry: 500\n\n');
      const client = { res, userId: user.id, sid };
      clients.add(client);
      req.on('close', () => clients.delete(client));
      return;
    }

    const open = !bearer && db.unlocked.has(sid);
    const locked = () => new Fail(403, 'locked', 'This is private. Open your private items with your PIN first.');
    const needPin = () => {
      if (!user.pin) throw new Fail(409, 'no_pin', 'Choose a PIN for your private items first.');
    };
    if (query.get('private') === '1' && !open) throw locked();
    if (is('GET', '/import')) return json(res, 200, db.imports.get(user.id) ?? { state: 'idle', problems: [] });
    if (is('POST', '/import')) return json(res, 202, startImport(user, await read(req), query.get('video') === '1'));
    if (is('GET', '/export')) {
      // an empty zip
      const empty = Buffer.concat([Buffer.from('PK\x05\x06'), Buffer.alloc(18)]);
      return file(req, res, empty, 'application/zip', { 'Content-Disposition': 'attachment; filename="keepit-export-mock.zip"' });
    }
    if (a === 'private') {
      if (b === 'pin') {
        const { pin, password } = await body();
        if (!/^\d{4,12}$/.test(pin)) throw new Fail(400, 'bad_pin', 'Choose a PIN of 4 to 12 digits.');
        if (user.pin && password !== user.password) throw new Fail(400, 'wrong_password', 'The current password is not right.');
        user.pin = pin;
        db.unlocked.clear();
      } else if (b === 'unlock') {
        if ((await body()).pin !== user.pin) throw new Fail(400, 'wrong_pin', 'The PIN is wrong.');
        db.unlocked.add(sid);
      } else if (b === 'lock') db.unlocked.delete(sid);
      else if (b === 'tags') {
        if (method === 'PUT') needPin();
        else if (!open) throw locked();
        user.privateTags = user.privateTags.filter((t) => t !== c);
        if (method === 'PUT') {
          user.privateTags.push(c);
          tell(user.id, unshare((s) => s.owner === user.id && s.kind === 'tag' && s.target === c));
        } else tell(user.id);
        for (const i of db.items.filter((x) => x.owner === user.id && x.tags.includes(c))) told(i);
      }
      if (method !== 'GET' && b !== 'keep') send(user.id, 'private', {});
      const now_ = db.unlocked.has(sid);
      return json(res, 200, { pinSet: !!user.pin, unlocked: now_, tags: now_ ? user.privateTags : [] });
    }

    if (a === 'shared' && (b === 'media' || b === 'thumb') && method === 'GET') return sharedFile(req, res, { searchParams: query }, user, b, c, d);
    if (['people', 'shares', 'tag-shares', 'shared'].includes(a)) return sharing(req, res, seg, query, user, open, body);

    if (a === 'items') {
      if (!b && method === 'GET') return json(res, 200, listItems(user, query, open));
      if (!b && method === 'POST') {
        const data = await body();
        if (data.url !== undefined) {
          if (!/^https?:\/\//i.test(data.url) || data.url.includes('refuse')) throw new Fail(400, 'bad_url', 'This address cannot be saved.');
          const { item, existing } = saveUrl(user, data.url);
          return json(res, existing ? 200 : 201, existing ? { ...(isHidden(item) && !open ? { id: item.id, tags: [], media: [], jobs: [], hidden: true } : view(item)), existing: true } : view(item));
        }
        const tags = data.tags ?? [];
        const item = makeItem({ owner: user.id, kind: 'note', title: data.title ?? '', text: data.text ?? '', tags, ownTags: [...tags] });
        send(user.id, 'item', view(item));
        return json(res, 201, view(item));
      }
      const item = db.items.find((i) => i.id === b && i.owner === user.id);
      if (!item) throw new Fail(404, 'not_found', 'This item is not here.');
      if (isHidden(item) && !open) throw locked();
      if (c === 'shares') {
        if (method === 'GET') return json(res, 200, { people: sharedPeople(user.id, 'item', item.id) });
        if (method === 'PUT') {
          other(user, d);
          if (isHidden(item)) throw isPrivate();
          addShare(user.id, d, 'item', item.id);
        } else unshare((s) => s.owner === user.id && s.person === d && s.kind === 'item' && s.target === item.id);
        told(item);
        tell(user.id, [d]);
        return json(res, 200, view(item));
      }
      if (c === 'share-answer' && method === 'POST') {
        const { tag, share } = await body();
        const own = item.ownTags.filter((t) => t !== tag);
        const no = item.notShared.filter((t) => t !== tag);
        item.ownTags = share ? [...own, tag] : own;
        item.notShared = share ? no : [...no, tag];
        prune(item);
        told(item);
        tell(user.id);
        return json(res, 200, view(item));
      }
      if (c === 'private') {
        if (method === 'PUT') needPin();
        item.private = method === 'PUT';
        const lost = item.private ? unshare((s) => s.owner === user.id && s.kind === 'item' && s.target === item.id) : [];
        changed(item);
        tell(user.id, lost);
        send(user.id, 'tags', {});
        return json(res, 200, view(item));
      }
      if (!c && method === 'GET') return json(res, 200, view(item));
      if (!c && method === 'PATCH') {
        const data = await body();
        if (data.version !== item.version) throw new Fail(409, 'stale_version', 'This item was changed somewhere else.', { current: view(item) });
        if (data.title !== undefined) item.title = data.title;
        if (data.text !== undefined) item.text = data.text;
        if (data.tags !== undefined) {
          // Tags that are new here were put there by the owner.
          item.ownTags = [...item.ownTags, ...data.tags.filter((t) => !item.tags.includes(t))];
          item.tags = data.tags;
        }
        if (data.mediaOrder !== undefined) item.media.sort((x, y) => data.mediaOrder.indexOf(x.id) - data.mediaOrder.indexOf(y.id));
        changed(item);
        if (data.tags !== undefined) send(user.id, 'tags', {});
        return json(res, 200, view(item));
      }
      if (!c && method === 'DELETE') {
        if (query.get('forever') === '1') {
          if (!item.trashedAt) throw new Fail(400, 'not_in_trash', 'This item is not in Trash.');
          db.items.splice(db.items.indexOf(item), 1);
          send(user.id, 'removed', { id: item.id });
          tell(user.id, unshare((s) => s.kind === 'item' && s.target === item.id));
          return json(res, 200, {});
        }
        item.trashedAt = now();
        changed(item);
        send(user.id, 'tags', {});
        return json(res, 200, view(item));
      }
      if (c === 'restore' && method === 'POST') {
        item.trashedAt = null;
        changed(item);
        send(user.id, 'tags', {});
        return json(res, 200, view(item));
      }
      if (c === 'fetch' && method === 'POST') {
        const { parts } = await body();
        item.url = item.url.replace('fail', 'ok').replace('blocked', 'ok');
        item.needsBrowser = false;
        item.jobs = newJobs().map((j) => (parts && !parts.includes(j.part) ? { ...j, state: 'done' } : j));
        item.media = item.media.filter((m) => m.removed);
        changed(item);
        runJobs(item);
        return json(res, 200, view(item));
      }
      if (c === 'media' && d) {
        const m = item.media.find((x) => x.id === d);
        if (!m) throw new Fail(404, 'not_found', 'This file is not here.');
        if (method === 'DELETE' && !e) m.removed = true;
        else if (method === 'POST' && e === 'restore') m.removed = false;
        else throw new Fail(405, 'method', 'Not allowed.');
        changed(item);
        return json(res, 200, view(item));
      }
    }

    if (is('DELETE', '/trash')) {
      for (const i of db.items.filter((x) => x.owner === user.id && x.trashedAt && (open || !isHidden(x)))) {
        db.items.splice(db.items.indexOf(i), 1);
        send(user.id, 'removed', { id: i.id });
        tell(user.id, unshare((s) => s.kind === 'item' && s.target === i.id));
      }
      return json(res, 200, {});
    }

    if (a === 'uploads') {
      if (!b && method === 'POST') {
        const { itemId, name, size } = await body();
        if (!db.items.some((i) => i.id === itemId && i.owner === user.id)) throw new Fail(404, 'not_found', 'This item is not here.');
        if (size > 50 * 1024 * 1024) throw new Fail(413, 'too_big', 'This file is bigger than your space allows.');
        const up = { id: id('up'), itemId, name, size, parts: [], offset: 0, done: false };
        db.uploads.set(up.id, up);
        return json(res, 201, { id: up.id, chunkSize: db.chunkSize });
      }
      const up = db.uploads.get(b);
      if (!up) throw new Fail(404, 'not_found', 'This upload is not known.');
      const item = db.items.find((i) => i.id === up.itemId);
      const state = () => ({ offset: up.offset, ...(up.done ? { item: view(item) } : {}) });
      if (method === 'GET') return json(res, 200, state());
      const piece = await read(req);
      if (Number(query.get('offset')) !== up.offset) return json(res, 409, { error: { code: 'wrong_offset', message: 'Wrong place.' }, offset: up.offset });
      if (db.failUploads > 0) {
        db.failUploads--;
        // Half of the piece arrives, then the connection is lost.
        up.parts.push(piece.subarray(0, piece.length >> 1));
        up.offset += piece.length >> 1;
        return req.socket.destroy();
      }
      up.parts.push(piece);
      up.offset += piece.length;
      if (up.offset >= up.size && !up.done) {
        up.done = true;
        const data = Buffer.concat(up.parts);
        const mime = types[extname(up.name).toLowerCase()] ?? 'application/octet-stream';
        const type = mime.startsWith('image/') ? 'image' : mime.startsWith('video/') ? 'video' : 'file';
        item.media.push(media(type, up.name, mime, data));
        if (item.kind === 'note' && type !== 'file') item.kind = type;
        changed(item);
      }
      return json(res, 200, state());
    }

    if (a === 'tags') {
      if (!b && method === 'GET') return json(res, 200, tagCounts(user, query.get('private') === '1'));
      const all = db.items.filter((i) => i.owner === user.id);
      const next = method === 'PATCH' ? (await body()).name : null;
      if (next === b) return json(res, 200, {});
      // Merging into a tag that is there already: its shares end, and the moved items wait.
      const merge = !!next && (all.some((i) => i.tags.includes(next)) || db.shares.some((s) => s.owner === user.id && s.kind === 'tag' && s.target === next) || user.privateTags.includes(next));
      const lost = !next || merge ? unshare((s) => s.owner === user.id && s.kind === 'tag' && s.target === b) : [];
      for (const s of db.shares) if (s.owner === user.id && s.kind === 'tag' && s.target === b) s.target = next;
      for (const i of all.filter((x) => x.tags.includes(b))) {
        if (next && !merge) {
          i.ownTags = i.ownTags.map((t) => (t === b ? next : t));
          i.notShared = i.notShared.map((t) => (t === b ? next : t));
        }
        i.tags = next ? [...new Set(i.tags.map((t) => (t === b ? next : t)))] : i.tags.filter((t) => t !== b);
        changed(i);
      }
      if (next && !merge) user.privateTags = user.privateTags.map((t) => (t === b ? next : t));
      send(user.id, 'tags', {});
      tell(user.id, lost);
      return json(res, 200, {});
    }

    // ----- administrator -----
    if (['settings', 'users', 'invites', 'plugins', 'rescan'].includes(a)) {
      if (!user.admin) throw new Fail(403, 'admin_only', 'Only the person who manages this copy can do this.');
      if (is('GET', '/settings')) return json(res, 200, db.settings);
      if (is('PATCH', '/settings')) {
        const data = await body();
        if (data.tagger) {
          const { key, ...rest } = data.tagger;
          Object.assign(db.settings.tagger, rest, key ? { keySet: true } : {});
        }
        if (data.video) Object.assign(db.settings.video, data.video);
        return json(res, 200, db.settings);
      }
      if (is('GET', '/users')) return json(res, 200, db.users.map(({ id, name, admin, disabled, storageLimit }) => ({ id, name, admin, disabled, storageLimit })));
      if (a === 'users' && method === 'PATCH') {
        const data = await body();
        Object.assign(db.users.find((u) => u.id === b) ?? {}, data);
        return json(res, 200, {});
      }
      if (is('POST', '/invites')) {
        const code = randomBytes(6).toString('hex');
        const expires = new Date(Date.now() + 7 * 86400000).toISOString();
        db.invites.set(code, { expires });
        return json(res, 201, { code, url: `/#/invite/${code}`, expires });
      }
      if (is('GET', '/plugins')) return json(res, 200, [{ name: 'yt-dlp', version: '2026.12.01', lastCheck: now() }, { name: 'gallery-dl', version: '1.29.0', lastCheck: now() }]);
      if (is('POST', '/plugins/update') || is('POST', '/rescan')) return json(res, 200, {});
    }
    throw new Fail(404, 'not_found', 'Not found.');
  }

  async function handle(req, res) {
    const url = new URL(req.url, 'http://mock');
    const path = url.pathname;
    try {
      if (path.startsWith('/__test/')) return await control(req, res, path);
      if (path.startsWith('/api/v1/')) return await api(req, res, path.slice(7), url.searchParams);
      const theirs = /^\/shared\/(media|thumb)\/([^/]+)\/([^/]+)$/.exec(path);
      if (theirs) {
        const user = db.users.find((u) => u.id === db.sessions.get(cookie(req)));
        return sharedFile(req, res, url, user, theirs[1], theirs[2], theirs[3]);
      }
      const m = /^\/(media|thumb)\/([^/]+)\/([^/]+)$/.exec(path);
      if (m) {
        const user = db.users.find((u) => u.id === db.sessions.get(cookie(req)));
        const item = db.items.find((i) => i.id === m[2] && i.owner === user?.id);
        const file_ = item?.media.find((x) => x.id === m[3]);
        if (file_ && isHidden(item) && !db.unlocked.has(cookie(req))) return json(res, 403, { error: { code: 'locked', message: 'This is private.' } });
        if (!file_) return json(res, 404, { error: { code: 'not_found', message: 'Not found.' } });
        return sendMedia(req, res, url.searchParams, m[1], file_);
      }
      if (path === '/healthz') return json(res, 200, {});
      return staticFile(req, res, path);
    } catch (e) {
      if (res.headersSent) return res.end();
      if (e instanceof Fail) return json(res, e.status, { error: { code: e.code, message: e.message }, ...e.extra });
      console.error(e);
      json(res, 500, { error: { code: 'internal', message: 'The server had a problem.' } });
    }
  }

  reset();
  return { handle, reset };
}

export function start({ port = 8787, demo = false, stepMs } = {}) {
  const mock = createMock({ demo, stepMs });
  const server = createServer((req, res) => void mock.handle(req, res));
  return new Promise((resolve, reject) => {
    server.on('error', reject);
    server.listen(port, '127.0.0.1', () =>
      resolve({
        url: `http://127.0.0.1:${server.address().port}`,
        close: () => {
          mock.reset({ demo: false });
          server.closeAllConnections();
          return new Promise((done) => server.close(done));
        },
      }),
    );
  });
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const args = process.argv.slice(2);
  const port = Number(args[args.indexOf('--port') + 1] && args.includes('--port') ? args[args.indexOf('--port') + 1] : 8787);
  const { url } = await start({ port, demo: args.includes('--demo') });
  console.log(`KeepIt stand-in server on ${url}${args.includes('--demo') ? ' (sign in: sid / password123, second person: asha / password123)' : ''}`);
}
