// Shared client state.
export const S = {  boot: null,
  settings: {},
  items: [],
  byId: new Map(),
  playlists: [],
  folders: [],
  counts: { audio: 0, video: 0 },
  route: { name: "home" },
  history: [],
  search: "",
  sort: { key: "title", desc: false },
  lang: "en",
  scan: null,
  hw: null,
  system: null,
  assoc: null,
  bgmTracks: [],
  ffmpegOk: true,
  ready: false,
  lastView: "home",
  currentEntryKey: "",
};

export function setLibrary(data) {
  S.items = data.items || [];
  S.byId = new Map(S.items.map((i) => [i.id, i]));
  S.playlists = data.playlists || [];
  S.folders = data.folders || [];
  S.counts = Object.assign({}, countTypes(S.items), data.counts || {});
}

export function countTypes(items) {
  let audio = 0, video = 0, photo = 0;
  for (const it of items) {
    if (it.kind === "video") video++;
    else if (it.kind === "photo") photo++;
    else audio++;
  }
  return { audio, video, photo };
}

export function itemById(id) {
  return S.byId.get(id) || null;
}

export function audioItems() {
  return S.items.filter((i) => i.kind === "audio");
}

export function videoItems() {
  return S.items.filter((i) => i.kind === "video");
}

export function photoItems() {
  return S.items.filter((i) => i.kind === "photo");
}

export function albumKey(it) {
  const artist = it.albumArtist || it.artist || "";
  const album = it.album || "";
  if (!album) return "single:" + (it.id || "");
  // Printable, collision-free key: encode both parts so the separator can
  // never collide with metadata and the key survives HTML attributes.
  return "album:" + encodeURIComponent(artist) + "|" + encodeURIComponent(album);
}

export function albums() {
  const map = new Map();
  for (const it of S.items) {
    if (it.kind !== "audio") continue;
    const key = albumKey(it);
    if (!map.has(key)) {
      map.set(key, {
        key,
        title: it.album || it.title,
        artist: it.albumArtist || it.artist,
        year: it.year,
        tracks: [],
        duration: 0,
        art: it.hasArt ? "/api/art/" + it.id : "",
        firstId: it.id,
      });
    }
    const a = map.get(key);
    a.tracks.push(it);
    a.duration += it.duration || 0;
    if (!a.art && it.hasArt) a.art = "/api/art/" + it.id;
    if (it.year && (!a.year || it.year < a.year)) a.year = it.year;
  }
  for (const a of map.values()) {
    a.tracks.sort((x, y) => (x.disc || 0) - (y.disc || 0) || (x.track || 0) - (y.track || 0) || x.title.localeCompare(y.title));
  }
  return [...map.values()];
}

export function albumByKey(key) {
  if (key.startsWith("single:")) {
    const it = itemById(key.slice(7));
    if (!it) return null;
    return { key, title: it.title, artist: it.artist, year: it.year, tracks: [it], duration: it.duration, art: it.hasArt ? "/api/art/" + it.id : "" };
  }
  return albums().find((a) => a.key === key) || null;
}

export function artists() {
  const map = new Map();
  for (const it of S.items) {
    if (it.kind !== "audio") continue;
    const name = it.albumArtist || it.artist || "";
    if (!name) continue;
    if (!map.has(name)) map.set(name, { name, count: 0, albums: new Set(), art: "" });
    const a = map.get(name);
    a.count++;
    if (it.album) a.albums.add(albumKey(it));
    if (!a.art && it.hasArt) a.art = "/api/art/" + it.id;
  }
  return [...map.values()].map((a) => ({ ...a, albums: a.albums.size })).sort((x, y) => x.name.localeCompare(y.name));
}

export function playlistById(id) {
  return S.playlists.find((p) => p.id === id) || null;
}

export function playlistItems(pl) {
  if (!pl) return [];
  return (pl.items || []).map((id) => itemById(id)).filter(Boolean);
}

export function matchesSearch(it, q) {
  if (!q) return true;
  const s = q.toLowerCase();
  return (
    (it.title || "").toLowerCase().includes(s) ||
    (it.artist || "").toLowerCase().includes(s) ||
    (it.album || "").toLowerCase().includes(s) ||
    (it.albumArtist || "").toLowerCase().includes(s) ||
    (it.genre || "").toLowerCase().includes(s) ||
    (it.path || "").toLowerCase().includes(s) ||
    (it.photo ? ((it.photo.camera || "") + " " + (it.photo.description || "") + " " + (it.photo.keywords || "") + " " + (it.photo.lens || "") + " " + (it.photo.dateTaken || "")).toLowerCase().includes(s) : false)
  );
}

export function sortItems(list, key, desc) {
  const k = key || "title";
  const dir = desc ? -1 : 1;
  const cmp = (a, b) => {
    let va = a[k], vb = b[k];
    if (k === "title") { va = (a.title || "").toLowerCase(); vb = (b.title || "").toLowerCase(); }
    if (k === "artist") { va = (a.artist || "").toLowerCase(); vb = (b.artist || "").toLowerCase(); }
    if (k === "album") { va = (a.album || "").toLowerCase(); vb = (b.album || "").toLowerCase(); }
    if (k === "added") { va = a.addedAt || 0; vb = b.addedAt || 0; }
    if (k === "duration") { va = a.duration || 0; vb = b.duration || 0; }
    if (k === "year") { va = a.year || 0; vb = b.year || 0; }
    if (typeof va === "number" || typeof vb === "number") return ((va || 0) - (vb || 0)) * dir;
    return String(va || "").localeCompare(String(vb || ""), undefined, { sensitivity: "base" }) * dir;
  };
  return [...list].sort(cmp);
}

export function entryFor(item) {
  return {
    id: item.id,
    source: "item",
    path: item.path,
    kind: item.kind,
    title: item.title,
    artist: item.artist,
    album: item.album,
    duration: item.duration,
    art: item.hasArt ? "/api/art/" + item.id : "",
  };
}

export function entryForFile(path, title, kind) {
  return {
    id: "file:" + path,
    source: "file",
    path,
    kind: kind || "",
    title: title || path.split(/[\\/]/).pop(),
    artist: "",
    album: "",
    duration: 0,
    art: "",
  };
}

export function entryForURL(url, info) {
  return {
    id: "url:" + url,
    source: "url",
    url,
    kind: info?.kind || "audio",
    title: info?.title || url,
    artist: info?.artist || "",
    album: "",
    duration: info?.duration || 0,
    art: "",
    live: !!info?.live,
  };
}

