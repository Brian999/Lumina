// Views: home, songs, albums, artists, videos, playlists, search.
import { S, albums, albumByKey, albumKey, artists, audioItems, videoItems, photoItems, itemById, playlistById, playlistItems, matchesSearch, sortItems, entryFor } from "./store.js";
import { openPhotoViewer } from "./photos.js";
import { t } from "./i18n.js";
import { icon, esc, fmtTime, fmtDuration, fmtBytes, fmtDate, artHTML, artRowHTML, gradient, toast, modal, contextMenu, promptDlg, confirmDlg } from "./ui.js";
import { player } from "./player.js";
import { navigate, back } from "./router.js";
import { api } from "./api.js";

// ---------- helpers ----------
function entriesFor(items) { return items.map(entryFor); }

export function playList(items, index = 0) {
  if (!items.length) return;
  player.setQueue(entriesFor(items), index, true);
}

export function shuffleList(items) {
  if (!items.length) return;
  if (!player.shuffle) player.setShuffle(true);
  player.setQueue(entriesFor(items), Math.floor(Math.random() * items.length), true);
}

function songCount(n) { return t("count.songs", { n }); }

function libraryHero(iconName, title, sub, actions = "") {
  return `<div class="library-hero">
    <div class="lh-icon">${icon(iconName, 34)}</div>
    <div class="lh-meta">
      <div class="lh-title">${esc(title)}</div>
      <div class="lh-sub">${esc(sub)}</div>
      ${actions ? `<div class="lh-actions">${actions}</div>` : ""}
    </div>
  </div>`;
}

function emptyLibrary() {
  return `<div class="empty empty-import">
    <img class="empty-logo" src="/logo.svg" alt="" />
    <h3>${esc(t("view.emptyTitle"))}</h3>
    <p>${esc(t("view.emptyText"))}</p>
    <button class="empty-drop" data-act="add-folder">
      <span class="empty-drop-icon">${icon("folderPlus", 28)}</span>
      <span class="empty-drop-text"><b>${esc(t("import.dropTitle"))}</b><small>${esc(t("import.dropHint"))}</small></span>
    </button>
    <div class="actions">
      <button class="btn primary" data-act="add-folder">${esc(t("import.title"))}</button>
      <button class="btn" data-act="open-url">${icon("link", 15)} ${esc(t("common.openUrl"))}</button>
    </div>
    <p class="empty-formats">${esc(t("import.supported"))}</p>
  </div>`;
}

function bindEmpty(root) {
  root.querySelectorAll("[data-act=add-folder]").forEach((b) => b.addEventListener("click", () => window.__prism.addFolder()));
  root.querySelectorAll("[data-act=open-url]").forEach((b) => b.addEventListener("click", () => window.__prism.openUrlDialog()));
}

function songRow(it, idx, list, extra = "") {
  const active = player.entry && player.entry.id === it.id ? " active" : "";
  const artist = it.artist || t("common.unknownArtist");
  const byline = [artist, it.album || ""].filter(Boolean).join(" · ");
  return `<div class="row songs-grid${active}" data-idx="${idx}" data-eid="${esc(it.id)}">
    <div class="r-num"><span class="num">${idx + 1}</span><span class="r-play">${icon("play", 13)}</span></div>
    <div class="r-main">
      ${artRowHTML(it, "r-cover")}
      <div class="r-text">
        <div class="r-title">${esc(it.title)}</div>
        <div class="r-byline">${esc(byline)}</div>
      </div>
    </div>
    <div class="r-sub">${esc(artist)}</div>
    <div class="r-sub">${esc(it.album || "—")}</div>
    <div class="r-time">${it.duration ? fmtTime(it.duration) : "—"}</div>
    <div class="r-actions"><button class="icon-btn small" data-more="${esc(it.id)}">${icon("more", 15)}</button></div>
  </div>${extra}`;
}

function bindSongRows(root, list, opts = {}) {
  root.querySelectorAll(".row[data-idx]").forEach((row) => {
    row.addEventListener("click", (e) => {
      if (e.target.closest("[data-more]")) return;
      playList(list, parseInt(row.dataset.idx, 10));
    });
    row.addEventListener("contextmenu", (e) => {
      e.preventDefault();
      e.stopPropagation();
      const it = list[parseInt(row.dataset.idx, 10)];
      if (it) openItemMenu(it, e.clientX, e.clientY, opts);
    });
  });
  root.querySelectorAll("[data-more]").forEach((btn) => {
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      const it = itemById(btn.dataset.more);
      if (it) openItemMenu(it, e.clientX, e.clientY, opts);
    });
  });
}

export function openItemMenu(item, x, y, opts = {}) {
  const items = [
    { label: t("menu.playNow"), icon: "play", action: () => player.setQueue([entryFor(item)], 0, true) },
    { label: t("common.playNext"), icon: "next", action: () => player.addToQueue(entryFor(item), true) },
    { label: t("common.addToQueue"), icon: "queue", action: () => { player.addToQueue(entryFor(item)); toast(t("player.trackAdded")); } },
    "-",
  ];
  if (item.album) items.push({ label: t("menu.goToAlbum"), icon: "disc", action: () => navigate({ name: "album", key: albumKey(item) }) });
  if (item.artist) items.push({ label: t("menu.goToArtist"), icon: "mic", action: () => navigate({ name: "artist", artist: item.artist }) });
  if (opts.onRemove) {
    items.push({ label: t("menu.removeFromPlaylist"), icon: "trash", action: () => opts.onRemove(item) });
  }
  items.push("-");
  for (const pl of S.playlists || []) {
    items.push({ label: t("common.addToPlaylist") + " · " + pl.name, icon: "playlist", action: () => addToPlaylist(item, pl) });
  }
  items.push({ label: t("view.newPlaylist") + "…", icon: "plus", action: () => createPlaylistAndAdd(item) });
  items.push("-");
  if (item.url || /^(https?|rtsp|rtmp|mms|ftp):/i.test(item.path || "")) {
    items.push({ label: t("share.copyURL"), icon: "link", action: () => copyText(item.url || item.path, "share.linkCopied") });
  } else if (item.path) {
    items.push({ label: t("share.copyPath"), icon: "file", action: () => copyText(item.path, "share.pathCopied") });
    items.push({ label: t("share.copyFile"), icon: "share", action: () => copyFile(item.path) });
  }
  items.push("-");
  items.push({ label: t("menu.info"), icon: "info", action: () => showInfo(item) });
  contextMenu(x, y, items);
}

async function copyText(text, okKey) {
  try {
    await api.copyText(text);
    toast(t(okKey));
  } catch (err) {
    toast(err.message || String(err), true);
  }
}

async function copyFile(path) {
  try {
    await api.shareFiles([path]);
    toast(t("share.fileCopied"));
  } catch (err) {
    toast(err.message || String(err), true);
  }
}

export async function addToPlaylist(item, pl) {
  try {
    const latest = playlistById(pl.id) || pl;
    const ids = [...new Set([...(latest.items || []), item.id])];
    const saved = await api.updatePlaylist(latest.id, latest.name, ids);
    latest.items = (saved && saved.items) || ids;
    if (pl !== latest) pl.items = latest.items;
    toast(t("player.addedToPlaylist", { name: latest.name }));
  } catch (err) {
    toast(err.message, true);
  }
}

async function createPlaylistAndAdd(item) {
  const name = await promptDlg(t("view.newPlaylist"), t("view.newPlaylistPrompt"), t("view.newPlaylist"));
  if (!name || !name.trim()) return;
  try {
    const pl = await api.createPlaylist(name.trim());
    S.playlists.push(pl);
    await addToPlaylist(item, pl);
    await window.__prism?.refreshLibrary?.();
  } catch (err) {
    toast(err.message, true);
  }
}

export function showInfo(item) {
  let added = "";
  try { added = item.addedAt ? new Date(item.addedAt).toLocaleString() : ""; } catch {}
  const rows = [
    [t("info.path"), item.path || "—"],
    [t("info.format"), item.container || "—"],
    [t("info.duration"), item.duration ? fmtTime(item.duration) : "—"],
    [t("info.size"), fmtBytes(item.size || 0)],
    [t("info.bitrate"), item.bitrate ? Math.round(item.bitrate / 1000) + " kbps" : "—"],
    [t("info.sampleRate"), item.sampleRate ? (item.sampleRate / 1000) + " kHz" : "—"],
    [t("info.resolution"), item.width ? `${item.width} × ${item.height}` : "—"],
    [t("info.codec"), [item.videoCodec, item.audioCodec].filter(Boolean).join(" / ") || "—"],
    [t("info.added"), added || "—"],
    [t("info.plays"), String(item.playCount || 0)],
  ];
  const body = `<div style="display:flex;gap:16px;margin-bottom:14px">
      ${artHTML(item, "detail-art-sm")}
      <div><div style="font-size:17px;font-weight:700">${esc(item.title)}</div>
      <div style="color:var(--text-2);margin-top:3px">${esc(item.artist || "")}${item.album ? " — " + esc(item.album) : ""}</div></div>
    </div>
    <div class="kv">${rows.map(([k, v]) => `<div class="kv-row"><div class="kv-k">${esc(k)}</div><div class="kv-v">${esc(v)}</div></div>`).join("")}</div>`;
  modal({ title: t("info.title"), body });
}

// ---------- home ----------
function viewHome() {
  if (!S.items.length) return { title: t("view.home"), html: emptyLibrary(), bind: bindEmpty };

  const recentIds = (S.settings.recentlyPlayed || []).map((r) => r.id);
  const recent = [];
  for (const id of recentIds) {
    const it = itemById(id);
    if (it && !recent.find((x) => x.id === it.id)) recent.push(it);
    if (recent.length >= 6) break;
  }
  const added = sortItems(audioItems(), "added", true).slice(0, 12);
  const albumList = albums().sort((a, b) => (b.tracks[0]?.addedAt || 0) - (a.tracks[0]?.addedAt || 0)).slice(0, 10);
  const heroItem = recent[0] || added[0];
  let hero = "";
  if (heroItem) {
    const heroKind = heroItem.album ? albumByKey(albumKey(heroItem)) : null;
    const all = heroKind ? heroKind.tracks : audioItems();
    hero = `<div class="hero">
      <div class="hero-bg" style="background-image:url('${heroItem.hasArt ? "/api/art/" + heroItem.id : ""}')"></div>
      <div class="hero-shade"></div>
      <div class="hero-in">
        <div class="hero-cover">${heroItem.hasArt ? `<img src="/api/art/${heroItem.id}" onerror="window.__artFail&&window.__artFail(this)">` : `<div class="art-ph" style="background:${gradient(heroItem.id)}">${icon("note", 34)}</div>`}</div>
        <div class="hero-meta">
          <div class="hero-kicker">${esc(t("view.recentlyPlayed"))}</div>
          <div class="hero-title">${esc(heroKind ? heroKind.title : heroItem.title)}</div>
          <div class="hero-sub">${esc(heroKind ? heroKind.artist : heroItem.artist)}</div>
          <div class="hero-actions">
            <button class="hero-btn solid" data-hero-play>${icon("play", 14)} ${esc(t("common.play"))}</button>
            <button class="hero-btn" data-hero-url>${icon("link", 14)} ${esc(t("view.emptyUrl"))}</button>
          </div>
        </div>
      </div>
    </div>`;
  }

  const recentHTML = recent.length
    ? `<div class="section"><div class="section-head"><h2>${esc(t("view.recentlyPlayed"))}</h2></div>
        <div class="recent-grid">${recent.map((it) => `
          <div class="recent-card" data-recent="${esc(it.id)}">
            <div class="rc-art">${it.hasArt ? `<img src="/api/art/${it.id}" onerror="window.__artFail&&window.__artFail(this)">` : `<div class="art-ph">${icon(it.kind === "video" ? "film" : "note", 20)}</div>`}</div>
            <div class="rc-meta"><div class="rc-title">${esc(it.title)}</div><div class="rc-sub">${esc(it.artist || "")}</div></div>
            <button class="rc-play">${icon("play", 12)}</button>
          </div>`).join("")}</div></div>`
    : "";

  const addedHTML = added.length
    ? `<div class="section"><div class="section-head"><h2>${esc(t("view.recentlyAdded"))}</h2>
        <button class="text-btn" data-go="songs">${esc(t("common.more"))}</button></div>
        <div class="grid albums">${added.map((it) => albumCardForItem(it)).join("")}</div></div>`
    : "";

  const albumsHTML = albumList.length
    ? `<div class="section"><div class="section-head"><h2>${esc(t("view.albums"))}</h2>
        <button class="text-btn" data-go="albums">${esc(t("common.more"))}</button></div>
        <div class="grid albums">${albumList.map((a) => albumCard(a)).join("")}</div></div>`
    : "";

  return {
    title: t("view.home"),
    html: hero + recentHTML + addedHTML + albumsHTML,
    bind(root) {
      bindEmpty(root);
      root.querySelectorAll("[data-go]").forEach((b) => b.addEventListener("click", () => navigate({ name: b.dataset.go })));
      const hp = root.querySelector("[data-hero-play]");
      if (hp) hp.addEventListener("click", () => { if (heroItem) playList(heroItem.album ? albumByKey(albumKey(heroItem))?.tracks || [heroItem] : [heroItem], 0); });
      const hu = root.querySelector("[data-hero-url]");
      if (hu) hu.addEventListener("click", () => window.__prism.openUrlDialog());
      root.querySelectorAll("[data-recent]").forEach((c) => c.addEventListener("click", () => {
        const it = itemById(c.dataset.recent);
        if (it) player.setQueue([entryFor(it)], 0, true);
      }));
      bindAlbumCards(root);
    },
  };
}

function albumCardForItem(it) {
  const key = albumKey(it);
  return `<div class="card album-card" data-album="${esc(key)}">
    <div class="card-media">
      ${artHTML({ ...it, art: "" })}
      <button class="play-hover" data-album-play="${esc(key)}">${icon("play", 14)}</button>
    </div>
    <div class="cap"><div class="t">${esc(it.title)}</div><div class="s">${esc(it.artist || t("common.unknownArtist"))}</div></div>
  </div>`;
}

function albumCard(a) {
  const meta = [a.artist || t("common.unknownArtist"), a.year ? String(a.year) : ""].filter(Boolean).join(" · ");
  return `<div class="card album-card" data-album="${esc(a.key)}">
    <div class="card-media">
      ${artHTML({ id: a.firstId, art: a.art, kind: "audio" })}
      <button class="play-hover" data-album-play="${esc(a.key)}">${icon("play", 14)}</button>
    </div>
    <div class="cap"><div class="t">${esc(a.title)}</div><div class="s">${esc(meta)}</div></div>
  </div>`;
}

function bindAlbumCards(root) {
  root.querySelectorAll("[data-album]").forEach((card) => {
    card.addEventListener("click", (e) => {
      if (e.target.closest("[data-album-play]")) return;
      navigate({ name: "album", key: card.dataset.album });
    });
  });
  root.querySelectorAll("[data-album-play]").forEach((btn) => {
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      const key = btn.dataset.albumPlay;
      const a = albumByKey(key);
      if (a) playList(a.tracks, 0);
    });
  });
}

// ---------- songs ----------
function viewSongs() {
  const q = S.search;
  let list = audioItems();
  if (q) list = list.filter((it) => matchesSearch(it, q));
  list = sortItems(list, S.sort.key, S.sort.desc);
  if (!S.items.length) return { title: t("view.songs"), html: emptyLibrary(), bind: bindEmpty };
  if (!list.length) return { title: t("view.songs"), html: `<div class="empty"><h3>${esc(t("view.emptySearch"))}</h3></div>` };

  const totalDur = list.reduce((s, it) => s + (it.duration || 0), 0);
  const sub = `${songCount(list.length)}${totalDur ? " · " + fmtDuration(totalDur) : ""}`;
  const actions = list.length
    ? `<button class="btn primary" data-play-all>${icon("play", 14)} ${esc(t("common.playAll"))}</button>
       <button class="btn" data-shuffle>${icon("shuffle", 14)} ${esc(t("common.shuffle"))}</button>`
    : "";
  const head = `<div class="list-head songs-grid">
      <div>#</div><div>${esc(t("view.sortTitle"))}</div><div>${esc(t("view.sortArtist"))}</div><div>${esc(t("view.sortAlbum"))}</div><div style="text-align:right">${esc(t("view.sortDuration"))}</div><div></div>
    </div>`;
  const rows = list.map((it, i) => songRow(it, i, list)).join("");
  return {
    title: q ? t("view.searchResults") : t("view.songs"),
    html: `${libraryHero("note", q ? t("view.searchResults") : t("view.songs"), sub, actions)}<div class="list media-list">${head}${rows}</div>`,
    bind(root) {
      bindSongRows(root, list);
      root.querySelector("[data-play-all]")?.addEventListener("click", () => playList(list, 0));
      root.querySelector("[data-shuffle]")?.addEventListener("click", () => shuffleList(list));
    },
  };
}

// ---------- albums ----------
function viewAlbums() {
  let list = albums();
  if (S.search) list = list.filter((a) => (a.title + " " + a.artist).toLowerCase().includes(S.search.toLowerCase()));
  list.sort((a, b) => a.title.localeCompare(b.title));
  if (!S.items.length) return { title: t("view.albums"), html: emptyLibrary(), bind: bindEmpty };
  const trackTotal = list.reduce((s, a) => s + a.tracks.length, 0);
  const sub = `${t("count.albums", { n: list.length })} · ${t("count.songs", { n: trackTotal })}`;
  return {
    title: t("view.albums"),
    html: `${libraryHero("disc", t("view.albums"), sub)}${list.length ? `<div class="grid albums media-grid">${list.map(albumCard).join("")}</div>` : `<div class="empty"><h3>${esc(t("view.emptyAlbums"))}</h3></div>`}`,
    bind: bindAlbumCards,
  };
}

function viewAlbum(key) {
  const a = albumByKey(key);
  if (!a) return viewAlbums();
  const list = a.tracks;
  const head = `<div class="detail-head">
      ${artHTML({ id: a.firstId, art: a.art, kind: "audio" }, "detail-art")}
      <div class="detail-meta">
        <div class="detail-kicker">${esc(t("view.albums"))}${a.year ? " · " + a.year : ""}</div>
        <div class="detail-title">${esc(a.title)}</div>
        <div class="detail-sub">${esc(a.artist || t("common.unknownArtist"))} · ${esc(songCount(list.length))} · ${esc(fmtDuration(a.duration))}</div>
        <div class="detail-actions">
          <button class="btn primary" data-play-all>${icon("play", 14)} ${esc(t("common.playAll"))}</button>
          <button class="btn" data-shuffle>${icon("shuffle", 14)} ${esc(t("common.shuffle"))}</button>
        </div>
      </div>
    </div>`;
  const rows = list.map((it, i) => songRow(it, i, list)).join("");
  return {
    title: a.title,
    html: `<div class="list">${head}${rows}</div>`,
    bind(root) {
      bindSongRows(root, list);
      root.querySelector("[data-play-all]")?.addEventListener("click", () => playList(list, 0));
      root.querySelector("[data-shuffle]")?.addEventListener("click", () => shuffleList(list));
    },
  };
}

// ---------- artists ----------
function viewArtists() {
  let list = artists();
  if (S.search) list = list.filter((a) => a.name.toLowerCase().includes(S.search.toLowerCase()));
  if (!S.items.length) return { title: t("view.artists"), html: emptyLibrary(), bind: bindEmpty };
  const cards = list.map((a) => `
      <div class="artist-card" data-artist="${esc(a.name)}">
        <div class="avatar artist-avatar">${a.art ? `<img src="${esc(a.art)}" loading="lazy" onerror="window.__artFail&&window.__artFail(this)">` : esc((a.name || "?").slice(0, 1).toUpperCase())}</div>
        <div class="artist-name">${esc(a.name)}</div>
        <div class="artist-meta">${esc(t("count.albums", { n: a.albums }))} · ${esc(t("count.songs", { n: a.count }))}</div>
      </div>`).join("");
  return {
    title: t("view.artists"),
    html: list.length ? `${libraryHero("mic", t("view.artists"), t("count.artists", { n: list.length }))}<div class="artist-grid">${cards}</div>` : `<div class="empty"><h3>${esc(t("common.noResults"))}</h3></div>`,
    bind(root) {
      root.querySelectorAll("[data-artist]").forEach((row) => row.addEventListener("click", () => navigate({ name: "artist", artist: row.dataset.artist })));
    },
  };
}

function viewArtist(name) {
  const all = audioItems().filter((it) => (it.albumArtist || it.artist) === name);
  if (!all.length) return viewArtists();
  const artistAlbums = albums().filter((a) => a.artist === name);
  const art = artistAlbums.find((a) => a.art)?.art || "/api/art/" + all[0].id;
  const top = sortItems(all, "added", true).slice(0, 12);
  return {
    title: name,
    html: `<div class="detail-head">
        <div class="detail-art avatar-big">${art ? `<img src="${esc(art)}" onerror="window.__artFail&&window.__artFail(this)">` : ""}</div>
        <div class="detail-meta">
          <div class="detail-kicker">${esc(t("view.artists"))}</div>
          <div class="detail-title">${esc(name)}</div>
          <div class="detail-sub">${esc(t("count.albums", { n: artistAlbums.length }))} · ${esc(t("count.songs", { n: all.length }))}</div>
          <div class="detail-actions">
            <button class="btn primary" data-play-all>${icon("play", 14)} ${esc(t("common.playAll"))}</button>
            <button class="btn" data-shuffle>${icon("shuffle", 14)} ${esc(t("common.shuffle"))}</button>
          </div>
        </div>
      </div>
      <div class="section"><div class="section-head"><h2>${esc(t("view.albums"))}</h2></div>
        <div class="grid albums">${artistAlbums.map(albumCard).join("")}</div></div>
      <div class="section"><div class="section-head"><h2>${esc(t("view.songs"))}</h2></div>
        <div class="list">${top.map((it, i) => songRow(it, i, top)).join("")}</div></div>`,
    bind(root) {
      bindSongRows(root, top);
      bindAlbumCards(root);
      root.querySelector("[data-play-all]")?.addEventListener("click", () => playList(all, 0));
      root.querySelector("[data-shuffle]")?.addEventListener("click", () => shuffleList(all));
    },
  };
}

// ---------- videos ----------
function videoCardHTML(it, idx) {
  const meta = it.width && it.height ? `${it.width}×${it.height}` : "";
  return `<div class="card video media-card" data-eid="${esc(it.id)}" data-video="${idx}">
    <div class="card-media">
      ${artHTML({ id: it.id, art: "", kind: "video", hasArt: it.hasArt }, "", "video")}
      <div class="play-hover">${icon("play", 18)}</div>
      <div class="badge-dur">${it.duration ? fmtTime(it.duration) : ""}</div>
    </div>
    <div class="cap"><div class="t">${esc(it.title)}</div><div class="s">${esc(meta)}</div></div>
  </div>`;
}

function viewVideos() {
  let list = videoItems();
  if (S.search) list = list.filter((it) => matchesSearch(it, S.search));
  list = sortItems(list, "added", true);
  if (!list.length) {
    return { title: t("view.videos"), html: S.items.length ? `<div class="empty"><h3>${esc(t("view.emptyVideos"))}</h3></div>` : emptyLibrary(), bind: bindEmpty };
  }
  const totalDur = list.reduce((s, it) => s + (it.duration || 0), 0);
  const sub = `${t("count.videos", { n: list.length })}${totalDur ? " · " + fmtDuration(totalDur) : ""}`;
  const actions = `<button class="btn primary" data-play-all>${icon("play", 14)} ${esc(t("common.playAll"))}</button>
    <button class="btn" data-shuffle>${icon("shuffle", 14)} ${esc(t("common.shuffle"))}</button>`;
  const cards = list.map((it, i) => videoCardHTML(it, i)).join("");
  return {
    title: t("view.videos"),
    html: `${libraryHero("film", t("view.videos"), sub, actions)}<div class="grid videos media-grid">${cards}</div>`,
    bind(root) {
      root.querySelectorAll("[data-video]").forEach((card) => card.addEventListener("click", () => {
        player.setQueue(entriesFor(list), parseInt(card.dataset.video, 10), true);
      }));
      root.querySelector("[data-play-all]")?.addEventListener("click", () => player.setQueue(entriesFor(list), 0, true));
      root.querySelector("[data-shuffle]")?.addEventListener("click", () => shuffleList(list));
    },
  };
}

// ---------- playlists ----------
function viewPlaylist(id) {
  const pl = playlistById(id);
  if (!pl) {
    setTimeout(() => navigate({ name: "home" }, { push: false, replace: true }), 0);
    return viewHome();
  }
  const list = playlistItems(pl);
  const total = list.reduce((s, it) => s + (it.duration || 0), 0);
  const rows = list.map((it, i) => songRow(it, i, list, "")).join("");
  return {
    title: pl.name,
    html: `<div class="detail-head">
        <div class="detail-art pl-art">${icon("playlist", 64)}</div>
        <div class="detail-meta">
          <div class="detail-kicker">${esc(t("view.playlist"))}</div>
          <div class="detail-title">${esc(pl.name)}</div>
          <div class="detail-sub">${esc(songCount(list.length))}${total ? " · " + esc(fmtDuration(total)) : ""}</div>
          <div class="detail-actions">
            <button class="btn primary" data-play-all ${list.length ? "" : "disabled"}>${icon("play", 14)} ${esc(t("common.playAll"))}</button>
            <button class="btn" data-shuffle ${list.length ? "" : "disabled"}>${icon("shuffle", 14)} ${esc(t("common.shuffle"))}</button>
            <button class="btn" data-add-songs>${icon("plus", 14)} ${esc(t("view.addSongs"))}</button>
            <button class="icon-btn" data-rename title="${esc(t("view.renamePlaylist"))}">${icon("edit", 16)}</button>
            <button class="icon-btn" data-del title="${esc(t("view.deletePlaylist"))}">${icon("trash", 16)}</button>
          </div>
        </div>
      </div>
      ${list.length ? `<div class="list">${rows}</div>` : `<div class="empty"><h3>${esc(t("view.emptyPlaylist"))}</h3><button class="btn" data-add-songs>${esc(t("view.addSongs"))}</button></div>`}`,
    bind(root) {
      const removeFromPlaylist = async (item) => {
        try {
          const latest = playlistById(pl.id) || pl;
          const ids = (latest.items || []).filter((id) => id !== item.id);
          const saved = await api.updatePlaylist(latest.id, latest.name, ids);
          latest.items = (saved && saved.items) || ids;
          await window.__prism?.refreshLibrary?.();
          toast(t("player.removedFromPlaylist", { name: latest.name }));
        } catch (err) { toast(err.message || String(err), true); }
      };
      bindSongRows(root, list, { onRemove: removeFromPlaylist });
      root.querySelectorAll("[data-play-all]").forEach((b) => b.addEventListener("click", () => playList(list, 0)));
      root.querySelectorAll("[data-shuffle]").forEach((b) => b.addEventListener("click", () => shuffleList(list)));
      root.querySelectorAll("[data-add-songs]").forEach((b) => b.addEventListener("click", () => openAddSongs(pl)));
      root.querySelector("[data-rename]")?.addEventListener("click", async () => {
        try {
          const name = await promptDlg(t("view.renamePlaylist"), t("dialog.name"), pl.name);
          if (!name || !name.trim()) return;
          const saved = await api.updatePlaylist(pl.id, name.trim(), null);
          pl.name = (saved && saved.name) || name.trim();
          await window.__prism?.refreshLibrary?.();
        } catch (err) { toast(err.message || String(err), true); }
      });
      root.querySelector("[data-del]")?.addEventListener("click", async () => {
        try {
          const ok = await confirmDlg(t("view.deletePlaylist"), t("view.confirmDeletePlaylist", { name: pl.name }), t("common.delete"));
          if (!ok) return;
          await api.deletePlaylist(pl.id);
          S.playlists = (S.playlists || []).filter((p) => p.id !== pl.id);
          await window.__prism?.refreshLibrary?.();
          navigate({ name: "home" }, { push: false, replace: true });
        } catch (err) { toast(err.message || String(err), true); }
      });
    },
  };
}

export function openAddSongs(pl) {
  if (!pl) return;
  const all = sortItems(audioItems(), "title", false);
  const m = modal({
    title: t("view.addSongs"),
    wide: true,
    body: `<div class="field"><input class="input" id="addSearch" placeholder="${esc(t("common.search"))}" /></div>
      <div class="pick-list" id="pickList" style="max-height:44vh;overflow:auto"></div>`,
    foot: `<button class="btn" data-cancel>${esc(t("common.cancel"))}</button><button class="btn primary" data-ok>${esc(t("common.save"))}</button>`,
  });
  const listEl = m.body.querySelector("#pickList");
  const chosen = new Set(pl.items || []);
  const renderList = (q) => {
    const items = q ? all.filter((it) => matchesSearch(it, q)) : all;
    if (!items.length) {
      listEl.innerHTML = `<div class="empty" style="padding:28px 12px"><h3>${esc(t("view.emptySearch"))}</h3></div>`;
      return;
    }
    listEl.innerHTML = items.slice(0, 500).map((it) => `
      <label class="pick-row"><input type="checkbox" value="${esc(it.id)}" ${chosen.has(it.id) ? "checked" : ""}>
      <span class="pick-art">${artRowHTML(it, "r-cover")}</span>
      <span class="pick-meta"><b>${esc(it.title)}</b><small>${esc(it.artist || "")}</small></span>
      <span class="pick-dur">${it.duration ? fmtTime(it.duration) : ""}</span></label>`).join("");
    if (items.length > 500) {
      listEl.insertAdjacentHTML("beforeend", `<div class="hint" style="padding:8px 10px">${esc(t("view.addSongsLimit", { n: 500 }))}</div>`);
    }
  };
  renderList("");
  m.body.querySelector("#addSearch").addEventListener("input", (e) => renderList(e.target.value));
  listEl.addEventListener("change", (e) => {
    const cb = e.target.closest("input[type=checkbox]");
    if (!cb) return;
    cb.checked ? chosen.add(cb.value) : chosen.delete(cb.value);
  });
  m.root.querySelector("[data-cancel]").onclick = () => m.close();
  m.root.querySelector("[data-ok]").onclick = async (e) => {
    const btn = e.currentTarget;
    if (btn.disabled) return;
    btn.disabled = true;
    try {
      const latest = playlistById(pl.id) || pl;
      const ids = [...chosen];
      const saved = await api.updatePlaylist(latest.id, latest.name, ids);
      latest.items = (saved && saved.items) || ids;
      pl.items = latest.items;
      m.close();
      await window.__prism?.refreshLibrary?.();
    } catch (err) {
      toast(err.message, true);
      btn.disabled = false;
    }
  };
}

// ---------- photos ----------
function photoCardHTML(it, idx, compact = false) {
  const p = it.photo || {};
  const meta = [p.format, p.width && p.height ? `${p.width}×${p.height}` : ""].filter(Boolean).join(" · ");
  return `<div class="photo-card${compact ? " compact" : ""}" data-eid="${esc(it.id)}" data-photo-idx="${idx}">
    <div class="pc-img"><img loading="lazy" decoding="async" src="/api/photo/thumb/${encodeURIComponent(it.id)}?v=${it.modTime || 0}" alt="" onerror="window.__artFail&&window.__artFail(this)"></div>
    <div class="pc-cap"><div class="t">${esc(it.title)}</div>${compact ? "" : `<div class="s">${esc(meta)}</div>`}</div>
  </div>`;
}

function viewPhotos() {
  const list = sortItems(photoItems(), "added", true);
  if (!S.items.length) return { title: t("view.photos"), html: emptyLibrary(), bind: bindEmpty };
  if (!list.length) return { title: t("view.photos"), html: `<div class="empty"><h3>${esc(t("view.emptyPhotos"))}</h3></div>` };
  const groups = new Map();
  for (const it of list) {
    const parts = (it.path || "").replace(/\\/g, "/").split("/");
    const folder = parts.slice(0, -1).join("/") || "/";
    const name = parts.length > 1 ? parts[parts.length - 2] : "/";
    if (!groups.has(folder)) groups.set(folder, { name, items: [] });
    groups.get(folder).items.push(it);
  }
  const idxOf = new Map(list.map((it, i) => [it.id, i]));
  const sections = [...groups.entries()].sort((a, b) => b[1].items.length - a[1].items.length).map(([folder, g]) => `
    <div class="section photo-album">
      <div class="section-head"><h2>${esc(g.name)}</h2><span class="muted" style="font-size:12px">${g.items.length}</span></div>
      <div class="photo-grid">${g.items.map((it) => photoCardHTML(it, idxOf.get(it.id))).join("")}</div>
    </div>`).join("");
  return {
    title: t("view.photos"),
    html: `<div class="photo-summary muted">${esc(t("view.photoCount", { n: list.length }))}</div>${sections}`,
    bind(root) {
      root.querySelectorAll("[data-photo-idx]").forEach((card) => card.addEventListener("click", (e) => {
        if (e.defaultPrevented) return;
        openPhotoViewer(list, parseInt(card.dataset.photoIdx, 10));
      }, true));
    },
  };
}

// ---------- search ----------
function viewSearch() {
  const q = S.search;
  const songs = sortItems(audioItems().filter((it) => matchesSearch(it, q)), "title", false);
  const albs = albums().filter((a) => (a.title + " " + a.artist).toLowerCase().includes(q.toLowerCase()));
  const arts = artists().filter((a) => a.name.toLowerCase().includes(q.toLowerCase()));
  const vids = videoItems().filter((it) => matchesSearch(it, q));
  const photos = photoItems().filter((it) => matchesSearch(it, q));
  if (!songs.length && !albs.length && !arts.length && !vids.length && !photos.length) {
    return { title: t("view.searchResults"), html: `<div class="empty"><h3>${esc(t("view.emptySearch"))}</h3></div>` };
  }
  let html = "";
  if (songs.length) html += `<div class="section"><div class="section-head"><h2>${esc(t("view.songs"))}</h2></div><div class="list">${songs.slice(0, 8).map((it, i) => songRow(it, i, songs)).join("")}</div></div>`;
  if (albs.length) html += `<div class="section"><div class="section-head"><h2>${esc(t("view.albums"))}</h2></div><div class="grid albums">${albs.slice(0, 8).map(albumCard).join("")}</div></div>`;
  if (arts.length) html += `<div class="section"><div class="section-head"><h2>${esc(t("view.artists"))}</h2></div><div class="list">${arts.slice(0, 8).map((a) => `
    <div class="artist-row" data-artist="${esc(a.name)}"><div class="avatar">${esc(a.name.slice(0, 1).toUpperCase())}</div>
    <div style="flex:1;font-weight:600">${esc(a.name)}</div>${icon("chevronRight", 16)}</div>`).join("")}</div></div>`;
  if (vids.length) html += `<div class="section"><div class="section-head"><h2>${esc(t("view.videos"))}</h2></div><div class="grid videos media-grid">${vids.slice(0, 6).map((it) => videoCardHTML(it, videoItems().indexOf(it))).join("")}</div></div>`;
  if (photos.length) html += `<div class="section"><div class="section-head"><h2>${esc(t("view.photos"))}</h2></div><div class="photo-grid">${photos.slice(0, 12).map((it) => photoCardHTML(it, photos.indexOf(it))).join("")}</div></div>`;
  return {
    title: t("view.searchResults"),
    html,
    bind(root) {
      bindSongRows(root, songs);
      bindAlbumCards(root);
      root.querySelectorAll("[data-artist]").forEach((row) => row.addEventListener("click", () => navigate({ name: "artist", artist: row.dataset.artist })));
      root.querySelectorAll("[data-video]").forEach((card) => card.addEventListener("click", () => {
        player.setQueue(entriesFor(videoItems()), parseInt(card.dataset.video, 10), true);
      }));
      root.querySelectorAll("[data-photo-idx]").forEach((card) => card.addEventListener("click", (e) => {
        if (e.defaultPrevented) return;
        openPhotoViewer(photos, parseInt(card.dataset.photoIdx, 10));
      }, true));
    },
  };
}

// ---------- renderer ----------
export function renderView(route) {
  let view;
  switch (route.name) {
    case "songs": view = viewSongs(); break;
    case "albums": view = viewAlbums(); break;
    case "album": view = viewAlbum(route.key); break;
    case "artists": view = viewArtists(); break;
    case "artist": view = viewArtist(route.artist); break;
    case "videos": view = viewVideos(); break;
    case "photos": view = viewPhotos(); break;
    case "playlist": view = viewPlaylist(route.id); break;
    case "search": view = viewSearch(); break;
    default: view = viewHome();
  }
  const content = document.getElementById("content");
  const title = document.getElementById("viewTitle");
  if (title) title.textContent = view.title;
  if (content) {
    content.innerHTML = view.html;
    content.scrollTop = 0;
    if (view.bind) view.bind(content);
  }
  const backBtn = document.getElementById("btnBack");
  if (backBtn) backBtn.classList.toggle("hidden", S.history.length === 0);
  const sortBtn = document.getElementById("btnSort");
  if (sortBtn) sortBtn.classList.toggle("hidden", !["songs", "albums", "videos", "search"].includes(route.name));
  const viewBtn = document.getElementById("btnViewMode");
  if (viewBtn) viewBtn.classList.toggle("hidden", !["albums", "videos"].includes(route.name));
  const verParts = String((S.boot && S.boot.version) || "").split(".");
  const shortVer = verParts.length >= 2 ? verParts[0] + "." + verParts[1] : "";
  document.getElementById("tbTitle").textContent = t("app.name") + (shortVer ? " V" + shortVer : "");
  return view;
}

export { back };





