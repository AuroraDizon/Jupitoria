"use strict";
/* The tools above the files: convert, rename many, fix endings, sort into folders, zip, unzip and find
   duplicates. Press one for what's picked, or drag files onto it. */
const Tools = (() => {
  const VID = "mkv mp4 m4v avi mov wmv webm ts m2ts mts mpg mpeg vob flv divx rmvb 3gp ogv", AUD = "mp3 m4a m4b aac flac ogg opus wav wma alac aif aiff ape", IMG = "jpg jpeg png webp bmp gif tif tiff heic heif avif";
  const CONV = Object.fromEntries([["video", VID], ["audio", AUD], ["image", IMG]].flatMap(([k, l]) => l.split(" ").map(x => [x, k])));
  const ARC = /\.(zip|cbz|7z|rar|cbr|tar|tgz|tbz2|txz|iso|cab|tar\.(gz|bz2|xz|zst))$/i, SUBS = /\.(srt|ass|ssa|vtt|sub|idx|nfo)$/i;
  const endOf = n => { const i = n.lastIndexOf("."); return i > 0 ? n.slice(i + 1).toLowerCase() : ""; };
  const kindOf = n => CONV[endOf(n)];
  // endings that really are endings, so "Dr. Who" and "Vol.2 Eng Subs" aren't taken for one
  const KNOWN = new Set((VID + " " + AUD + " " + IMG + " srt ass ssa vtt sub idx sup nfo txt md pdf epub mobi azw3 cbz cbr doc docx odt rtf xls xlsx csv ppt pptx zip rar 7z gz tgz tar xz bz2 zst iso exe msi apk json xml html htm js ts css log ini cfg conf sh bat cmd ps1 py go rs c h cpp java php rb sql yml yaml toml torrent part db svg ico psd ttf otf woff2 dll lnk url bak tmp").split(" "));
  const realExt = n => { const d = n.lastIndexOf("."); return d > 0 && KNOWN.has(n.slice(d + 1).toLowerCase()) ? n.slice(d) : ""; };
  const needsEnd = e => !e.dir && !e.link && !realExt(e.name) && !e.name.startsWith(".");
  const LANG = /(\.(en|eng|english|es|spa|fr|fre|fra|de|ger|deu|it|ita|pt|por|nl|ja|jpn|forced|sdh|cc|default))+$/i; // a subtitle's language belongs to its ending
  const splitEnd = (n, dir) => { let x = dir ? "" : realExt(n); if (x && SUBS.test(n)) x = (LANG.exec(n.slice(0, -x.length))?.[0] || "") + x; return [x ? n.slice(0, -x.length) : n, x]; };

  /* what a file name says: show, season, episode, title, year */
  const JUNK = /\b(dd\+?[25][ .][01]|ddp[25][ .][01]|[257][ .]1ch|480p|576p|720p|1080p|2160p|4k|uhd|x\.?264|x\.?265|h\.?264|h\.?265|hevc|avc|web[ .-]?dl|webrip|web|bluray|blu[ .-]?ray|brrip|bdrip|dvdrip|hdtv|hdrip|aac\d?(\.\d)?|ac3|eac3|dd\+?5\.1|dts|10bit|8bit|hdr|proper|repack|internal|amzn|nf|dsnp|hmax|atvp)\b.*$/i;
  function nice(base){
    const m = /\b[Ss](\d{1,2})[ ._-]?[Ee](\d{1,3})\b/.exec(base) || /\b(\d{1,2})x(\d{2})\b/.exec(base);
    const clean = s => s.replace(/[._]+/g, " ").replace(JUNK, "").replace(/[\s\-–[(]+$/, "").replace(/\s{2,}/g, " ").trim();
    if (m) return {title: clean(base.slice(m.index + m[0].length)).replace(/^[-–\s]+/, ""), ep: +m[2], season: +m[1], show: clean(base.slice(0, m.index))};
    const y = /[\s._([-]((?:19|20)\d\d)(?=[\s._)\]-]|$)/.exec(base);
    return {title: clean(y && y.index ? base.slice(0, y.index) : base), year: y && y.index ? y[1] : "", show: ""};
  }
  const badName = (n, pc) => !n || n === "." || n === ".." || /[/\0]/.test(n) || (pc && (/[<>:"\\|?*]/.test(n) || /[. ]$/.test(n)));
  const forName = (n, pc) => (pc ? n.replace(/[<>:"/\\|?*]/g, " ").replace(/\s{2,}/g, " ").replace(/[. ]+$/, "") : n.replace(/\//g, " ")).trim();

  /* ---- the bar */
  const LIST = [
    ["convert", "conv", "Convert", "Make videos, music and pictures smaller, or turn them into another kind"],
    ["names", "names", "Rename many", "New names for many files at once, with a preview"],
    ["fix", "fix", "Fix endings", "Put back a lost .mkv, .mp4 or .srt by looking inside the file"],
    ["sort", "sort", "Sort into folders", "Shows by season, movies in their own folders, or by kind or date"],
    ["zip", "zip", "Zip", "Pack what's picked into one .zip"], ["unzip", "unzip", "Unzip", "Unpack .zip, .7z, .rar and .tar"],
    ["twins", "twins", "Find duplicates", "Files that are exactly the same, whatever they're called"]];
  let undo = null;
  const acting = panel => [panel.pc, panel.srv].includes(Files.active) && Files.active.el.isConnected ? Files.active : set.pcPane ? panel.pc : panel.srv;
  function bar(panel){
    panel.tools.replaceChildren(...LIST.filter(([k]) => !PHONE || k !== "convert").map(([k, ico, name, tip]) => {
      const b = el("button", {class: "btn tool", title: tip + ".\nYou can also drag files onto this.", onclick: () => run(k, acting(panel))}, icon(ico), el("span", {}, name));
      b.addEventListener("dragover", e => { if (!Files.drag) return; e.preventDefault(); e.stopPropagation(); e.dataTransfer.dropEffect = "copy"; b.classList.add("drop"); });
      b.addEventListener("dragleave", () => b.classList.remove("drop"));
      b.addEventListener("drop", e => { b.classList.remove("drop"); const d = Files.drag; if (!d) return; e.preventDefault(); e.stopPropagation(); Files.drag = null; d.pane.rows.scrollTop = d.at; run(k, d.pane, d.names.map(n => d.pane.entry(n)).filter(Boolean)); });
      return b;
    }), undo ? el("button", {class: "btn tool undo", title: "Put the names and places back as they were", onclick: doUndo}, icon("undo"), "Undo") : "");
  }
  const rebar = () => { for (const p of Files.panels) bar(p); };
  const can = (k, pane, s) => k === "convert" ? !PHONE && s.some(e => e.dir || kindOf(e.name)) : k === "unzip" ? s.every(e => !e.dir && (PHONE ? /\.(zip|cbz)$/i : ARC).test(e.name)) : true;
  function run(k, pane, picked){
    if (!pane || pane.top && k !== "twins") return toast("Open a drive or folder first.");
    const s = picked || pane.chosen(); if (pane.found && ["names", "fix", "sort"].includes(k)) return toast("That works on one folder at a time. Right-click a result and choose “Show it in its folder”.");
    if (pane.path === "This PC" && ["zip", "unzip"].includes(k)) return toast("Right-click a result, choose “Show it in its folder”, and do it there.");
    return {convert, names: renameMany, fix, sort, zip, unzip, twins}[k](pane, s);
  }

  /* ---- new names and places, and undoing them */
  async function moveAll(pane, pairs, what){
    const r = await api("fs/moves", {fs: pane.fs, dir: pane.path, pairs});
    undo = {fs: pane.fs, dir: pane.path, pairs: pairs.map(([a, b]) => [b, a]), empty: r.made || []};
    pane.sel.clear(); refresh(pane.fs, pane.path); rebar();
    toast(what + " Undo puts " + (pairs.length === 1 ? "it" : "them") + " back.");
  }
  async function doUndo(){
    const u = undo; if (!u) return;
    try { await api("fs/moves", u); undo = null; toast("Put back as it was."); } catch (e){ oops(e); }
    refresh(u.fs, u.dir); rebar();
  }
  // files that were dragged to another folder can go back too: names under the folder both places share
  function canUndo(m){ const pc = m.fs === "pc", sep = pc ? "\\" : "/", cut = p => p.split(sep).filter((x, i) => x || !i), to = cut(m.dir), from = m.paths.map(cut); let n = 0; while (n < to.length && from.every(f => f.length - 1 > n && f[n] === to[n])) n++;
    if (!n) return; const root = to.slice(0, n).join(sep) || "/";
    undo = {fs: m.fs, dir: /^\w:$/.test(root) ? root + sep : root, pairs: from.map(f => [[...to.slice(n), f[f.length - 1]].join("/"), f.slice(n).join("/")]), empty: []}; rebar(); }
  const refresh = (fs, dir) => { for (const p of Files.panels) p.changed(fs, dir); };

  /* ---- rename many */
  function renameMany(pane, picked){
    const all = pane.shown, pc = pane.side === "pc"; if (!all.length) return toast("There's nothing here to rename.");
    const pick = new Set((picked.length > 1 ? picked : all).map(e => e.name)), folder = pane.path.replace(/[\\/]+$/, "").split(/[\\/]/).pop();
    const st = {pattern: "{name}", find: "", repl: "", regex: false, any: true, tidy: false, kase: "", start: 1};
    return dialog("Rename many", (box, close) => {
      const field = (k, o = {}) => { const i = el("input", {class: "field", value: st[k], spellcheck: "false", ...o, oninput: () => { st[k] = o.type === "number" ? +i.value || 0 : i.value; preview(); }}); return i; };
      const tick = (k, label) => el("label", {class: "chk"}, el("input", {type: "checkbox", checked: st[k], onchange: e => { st[k] = e.target.checked; preview(); }}), el("span", {}, label));
      const pat = field("pattern", {autofocus: true, "aria-label": "New name"}), list = el("div", {class: "plist"}), selbar = el("div", {class: "chips"}), err = el("p", {class: "err", role: "alert"}), go = el("button", {class: "btn main"}, "Rename");
      const preset = (n, v) => el("button", {class: "btn small", onclick: () => { pat.value = st.pattern = v; preview(); }}, n);
      box.append(el("label", {class: "lab"}, "New name", pat), el("div", {class: "chips"}, preset("Show S01E01", "{show} S{s:2}E{e:2}"), preset("Show - S01E01 - Title", "{show} - S{s:2}E{e:2} - {title}"), preset("Folder + S01E01", "{folder} S{s:2}E{e:2}"), preset("Movie (Year)", "{title} ({year})"), preset("Number them", "{n:2} {name}"), preset("Keep the name", "{name}")),
        el("details", {}, el("summary", {}, "What the words in { } mean"), el("p", {class: "say dimmed"}, "{name} is the old name. {show} {s} {e} {title} {year} are found in it. {folder} is this folder's name. {n} counts up. Add :2 for two digits, like {e:2} for 03. If the show isn't in the names, type it in place of {show}.")),
        el("div", {class: "two"}, el("label", {class: "lab"}, "Find", field("find")), el("label", {class: "lab"}, "Replace with", field("repl")), el("label", {class: "lab narrow"}, "Count from", field("start", {type: "number"}))),
        el("div", {class: "chips wide"}, tick("tidy", "Tidy up (dots to spaces, drop 1080p WEB-DL x264…)"), tick("any", "Find ignores capitals"), tick("regex", "Find is a pattern (regex)"),
          el("select", {class: "field auto", "aria-label": "Capitals", onchange: e => { st.kase = e.target.value; preview(); }}, [["", "Capitals as they are"], ["title", "Title Case"], ["lower", "lower case"], ["upper", "UPPER CASE"]].map(([v, n]) => el("option", {value: v}, n)))),
        selbar, list, err, el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => close()}, "Cancel"), go));
      let pairs = [];
      function preview(){
        err.textContent = ""; let rx = null;
        if (st.find) try { rx = new RegExp(st.regex ? st.find : st.find.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "g" + (st.any ? "i" : "")); } catch { err.textContent = "That pattern doesn't work as a regex."; }
        const mine = all.filter(e => pick.has(e.name)), fold = s => pc ? s.toLowerCase() : s, leaving = new Set(mine.map(e => fold(e.name))), others = new Set(pane.all.map(e => fold(e.name)).filter(n => !leaving.has(n))), seen = new Set(), rows = new Map(); let bad = 0;
        mine.forEach((e, i) => {
          const [base, ext] = splitEnd(e.name, e.dir), nn = nice(base); let miss = "";
          let out = st.pattern.replace(/\{(name|n|s|e|show|title|year|folder)(?::(\d))?\}/g, (_, k, pad) => { let v = {name: base, n: st.start + i, s: nn.season, e: nn.ep, show: nn.show, title: nn.title, year: nn.year, folder}[k]; if ((k === "s" || k === "e") && v == null) miss = "no season or episode in the name"; if (k === "year" && !v) miss = "no year in the name"; v = String(v ?? ""); return pad && v ? v.padStart(+pad, "0") : v; });
          if (rx) out = out.replace(rx, st.regex ? st.repl : () => st.repl);
          if (st.tidy) out = out.replace(/[._]+/g, " ").replace(JUNK, "").replace(/[\s\-–[(]+$/, "");
          out = out.replace(/\s{2,}/g, " ").replace(/^[\s\-–]+|[\s\-–]+$/g, "");
          if (st.kase === "lower") out = out.toLowerCase(); else if (st.kase === "upper") out = out.toUpperCase(); else if (st.kase === "title") out = out.toLowerCase().replace(/(^|[\s\-([])(\p{L})/gu, (_, a, b) => a + b.toUpperCase()).replace(/\bs(\d+)e(\d+)\b/gi, (_, a, b) => `S${a}E${b}`);
          let why = miss; out = miss ? e.name : out + ext;
          if (!miss) why = out === ext ? "the name would be empty" : badName(out, pc) ? "has a character that can't be used" : seen.has(fold(out)) ? "the same as another new name" : others.has(fold(out)) ? "something here already has that name" : "";
          if (why && !miss) bad++; seen.add(fold(out)); rows.set(e.name, {out, why, bad: why && !miss, same: out === e.name});
        });
        pairs = [...rows].filter(([n, r]) => !r.bad && !r.same).map(([n, r]) => [n, r.out]);
        const choose = (n, f) => el("button", {class: "btn small", onclick: () => { f(); preview(); }}, n), only = t => { pick.clear(); all.forEach(e => t(e) && pick.add(e.name)); };
        selbar.replaceChildren(el("small", {}, pick.size + " of " + all.length + " picked"), choose("All", () => only(() => true)), choose("None", () => pick.clear()), choose("Files", () => only(e => !e.dir)), choose("Videos", () => only(e => !e.dir && kindOf(e.name) === "video")), choose("Subtitles", () => only(e => SUBS.test(e.name))));
        const at = list.scrollTop;
        list.replaceChildren(...all.map(e => { const r = rows.get(e.name); return el("label", {class: "pr" + (!r ? " off" : r.bad ? " bad" : r.same ? " same" : "")}, el("input", {type: "checkbox", checked: !!r, onchange: x => { x.target.checked ? pick.add(e.name) : pick.delete(e.name); preview(); }}), el("span", {title: e.name}, e.name), el("i", {}, "→"), el("span", {title: r?.out}, !r ? "left as it is" : r.same && !r.why ? "no change" : r.same ? "" : r.out, r?.why ? el("em", {}, " " + r.why) : "")); })); list.scrollTop = at;
        go.disabled = !!bad || !pairs.length || !!err.textContent; go.textContent = bad ? "Fix the " + bad + " in red first" : pairs.length ? "Rename " + pairs.length : "Nothing to rename";
      }
      go.onclick = async () => { go.disabled = true; try { await moveAll(pane, pairs, "Renamed " + pairs.length + "."); close(); } catch (e){ err.textContent = e.message; go.disabled = false; } };
      preview();
    }, "wide");
  }

  /* ---- put back lost endings */
  async function fix(pane, picked){
    const cands = (picked.length ? picked : pane.shown).filter(needsEnd); if (!cands.length) return toast("Nothing to fix: every file here already has its ending (.mkv, .srt…).");
    let r; try { r = await api("fs/sniff", {fs: pane.fs, dir: pane.path, names: cands.map(e => e.name)}); } catch (e){ return oops(e); }
    const opts = ".mkv .mp4 .avi .m4v .mov .wmv .webm .ts .srt .ass .vtt .sub .mp3 .m4a .flac .jpg .png .txt .pdf .epub .zip".split(" "), most = l => { const c = {}; for (const x of pane.all){ const k = !x.dir && realExt(x.name).toLowerCase(); if (k && l.includes(k.slice(1))) c[k] = (c[k] || 0) + 1; } return Object.entries(c).sort((a, b) => b[1] - a[1])[0]?.[0] || ""; };
    // when it can't be told: a big file next to .mp4s is most likely one too, a small one a subtitle
    const rows = cands.map(e => { const x = r.exts[e.name] || "", g = !x && !r.why[e.name] ? e.size > 20e6 ? most(VID.split(" ")) : e.size < 2e6 ? most("srt ass ssa vtt".split(" ")) : "" : ""; return {e, ext: x || g, guess: !!g, on: !!x}; });
    return dialog("Fix endings", (box, close) => {
      const go = el("button", {class: "btn main"}), err = el("p", {class: "err", role: "alert"}), count = () => { const n = rows.filter(r => r.on && r.ext).length; go.disabled = !n; go.textContent = n ? "Put back " + n : "Nothing picked"; };
      box.append(el("p", {class: "say"}, "These files lost their ending, so players don't know what they are. Jupitoria looked inside each one."), el("div", {class: "plist"}, rows.map(x => { const c = el("input", {type: "checkbox", checked: x.on, onchange: () => { x.on = c.checked; count(); }});
        const s = el("select", {class: "field auto", "aria-label": "Ending", onchange: () => { x.ext = s.value; x.on = c.checked = !!x.ext; count(); }}, el("option", {value: ""}, "can't tell"), [...new Set([x.ext, ...opts].filter(Boolean))].map(o => el("option", {value: o, selected: o === x.ext}, o)));
        return el("div", {class: "pr"}, c, el("span", {title: x.e.name}, x.e.name, r.why[x.e.name] ? el("em", {}, " " + r.why[x.e.name]) : x.guess ? el("em", {}, " a guess, from the other files here") : ""), el("i", {}, "→"), s); })), err, el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => close()}, "Cancel"), go));
      go.onclick = async () => { const p = rows.filter(r => r.on && r.ext).map(r => [r.e.name, r.e.name + r.ext]); go.disabled = true; try { await moveAll(pane, p, "Fixed " + p.length + "."); close(); } catch (e){ err.textContent = e.message; go.disabled = false; } }; count();
    }, "wide");
  }

  /* ---- sort into folders */
  function sort(pane, picked){
    const files = (picked.some(e => !e.dir) ? picked : pane.shown).filter(e => !e.dir), pc = pane.side === "pc"; if (!files.length) return toast("There are no files here to sort.");
    const GROUP = {vid: "Videos", aud: "Music", img: "Pictures", doc: "Documents", arc: "Archives", code: "Code"};
    const stem = e => splitEnd(e.name)[0], sub = n => n;
    const WAYS = {
      show: ["TV shows", "Show / Season 01", e => { const n = nice(stem(e)); return n.season == null ? "" : [n.show || pane.path.split(/[\\/]/).filter(Boolean).pop(), n.season ? "Season " + String(n.season).padStart(2, "0") : "Specials"]; }],
      movie: ["Movies", "Title (Year)", e => { if (kindOf(e.name) !== "video" && !SUBS.test(e.name)) return ""; const n = nice(sub(stem(e))); return n.season != null || !n.title ? "" : [n.title + (n.year ? " (" + n.year + ")" : "")]; }],
      kind: ["By kind", "Videos, Music, Pictures…", e => [GROUP[SUBS.test(e.name) ? "vid" : KIND[endOf(e.name)] || (CONV[endOf(e.name)] || "").slice(0, 3).replace("ima", "img")] || "Other"]],
      date: ["By date", "2026 / 2026-12", e => { const d = new Date(e.time * 1000), y = String(d.getFullYear()); return [y, y + "-" + String(d.getMonth() + 1).padStart(2, "0")]; }],
      each: ["One folder each", "Name / Name.mkv", e => [sub(stem(e))]]};
    let way = files.filter(e => nice(stem(e)).season != null).length > files.length / 3 ? "show" : files.every(e => kindOf(e.name) === "video" || SUBS.test(e.name)) ? "movie" : "kind", pairs = [];
    return dialog("Sort into folders", (box, close) => {
      const ways = el("div", {class: "ways"}), list = el("div", {class: "plist"}), err = el("p", {class: "err", role: "alert"}), go = el("button", {class: "btn main"}), note = el("p", {class: "say dimmed"}), off = new Set();
      const draw = () => {
        ways.replaceChildren(...Object.entries(WAYS).map(([k, [n, ex]]) => el("button", {class: "way", "aria-pressed": String(k === way), onclick: () => { way = k; draw(); }}, el("b", {}, n), el("small", {}, ex))));
        const by = new Map(); let left = 0;
        for (const e of files){ const to = WAYS[way][2](e), path = to && to.map(x => forName(x, pc)); if (!path || path.some(x => badName(x, pc))){ left++; continue; } const k = path.join("/"); by.has(k) || by.set(k, []); by.get(k).push(e); }
        pairs = []; for (const [k, l] of by) for (const e of l) if (!off.has(e.name)) pairs.push([e.name, k + "/" + e.name]);
        list.replaceChildren(...[...by].sort((a, b) => a[0].localeCompare(b[0], undefined, {numeric: true})).map(([k, l]) => el("div", {class: "grp"}, el("div", {class: "gh"}, icon("files"), el("b", {}, k.replaceAll("/", " › ")), el("small", {}, plural(l.length, "file"))), l.map(e => el("label", {class: "pr one"}, el("input", {type: "checkbox", checked: !off.has(e.name), onchange: x => { x.target.checked ? off.delete(e.name) : off.add(e.name); draw(); }}), el("span", {title: e.name}, e.name))))));
        note.textContent = left ? plural(left, "file") + " stay where they are, because their names don't fit this." : ""; go.disabled = !pairs.length; go.textContent = pairs.length ? "Move " + plural(pairs.length, "file") : "Nothing to move";
      };
      go.onclick = async () => { go.disabled = true; try { await moveAll(pane, pairs, "Sorted " + plural(pairs.length, "file") + "."); close(); } catch (e){ err.textContent = e.message; go.disabled = false; } };
      box.append(ways, list, note, err, el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => close()}, "Cancel"), go)); draw();
    }, "wide");
  }

  /* ---- zip and unzip: what comes out lands in the same folder */
  async function zip(pane, s){
    if (!s.length) return toast("Pick what should go into the zip first.");
    const n = await askText("Zip " + (s.length === 1 ? s[0].name : plural(s.length, "item")), "Name", s.length === 1 ? splitEnd(s[0].name, s[0].dir)[0] : pane.path.replace(/[\\/]+$/, "").split(/[\\/]/).pop().replace(":", "") || "Files", "Zip"); if (!n) return;
    api("zip", {arc: {fs: pane.fs, paths: s.map(e => pane.join(e.name)), to: pane.fs, dir: pane.path, name: n.trim()}}).then(() => { pane.sel.clear(); pane.paint(); App.refresh(); }, oops);
  }
  function unzip(pane, s){
    const l = s.filter(e => !e.dir && (PHONE ? /\.(zip|cbz)$/i : ARC).test(e.name)); if (!l.length) return toast(PHONE ? "Pick a .zip first." : "Pick a .zip, .7z, .rar or .tar first.");
    api("unzip", {arc: {fs: pane.fs, paths: l.map(e => pane.join(e.name)), to: pane.fs, dir: pane.path}}).then(() => { pane.sel.clear(); pane.paint(); App.refresh(); }, oops);
  }

  /* ---- duplicates */
  // where to look: any folders, or whole drives. dirs is changed in place.
  async function dupeWhere(pane, dirs){
    const pc = pane.side === "pc", names = {}; let drives = [], all = false; if (pc) try { drives = (await api("fs/list", {fs: "pc", path: "This PC"})).entries.map(e => { names[e.name] = e.base; return /^\w:$/.test(e.name) ? e.name + "\\" : e.name; }); } catch {}
    const label = d => names[d] ? names[d] : /^\w:\\$/.test(d) ? "All of " + d : d;
    return dialog("Find duplicates", (box, close) => {
      const inn = el("input", {class: "field", spellcheck: "false", placeholder: PHONE && pc ? "/storage/emulated/0/Movies" : pc ? "D:\\Films" : "/srv/films", "aria-label": "Another folder"}), add = p => { if (p && !dirs.includes(p)) dirs.push(p); draw(); };
      const plus = async () => { const p = inn.value.trim(); if (!p) return; try { const l = await api("fs/list", {fs: pane.fs, path: p}); inn.value = ""; add(l.path); } catch (e){ oops(e); } };
      const list = el("div", {class: "plist"}), quick = el("div", {class: "chips"}), go = el("button", {class: "btn main", onclick: () => close({all})}, "Look for duplicates");
      const draw = () => { list.replaceChildren(...(dirs.length ? dirs.map(d => el("div", {class: "wh"}, icon("files"), el("span", {title: d}, label(d)), btn("x", "Leave this one out", () => { dirs.splice(dirs.indexOf(d), 1); draw(); }, "tiny"))) : [el("div", {class: "empty small"}, "Pick at least one folder or drive.")])); go.disabled = !dirs.length;
        const m = pane.mate(), other = m && m.fs === pane.fs && m.path !== "This PC" ? m.path : "", more = [...new Set([...drives, ...(pc ? [] : ["/"]), pane.path === "This PC" ? "" : pane.path, other])].filter(d => d && !dirs.includes(d)); quick.replaceChildren(more.length ? el("small", {}, "Add") : "", ...more.map(d => el("button", {class: "btn small", onclick: () => add(d)}, label(d)))); };
      box.append(el("p", {class: "say"}, "Every folder inside these is searched too, and files in one are compared with files in the others."), list, quick, el("form", {class: "addf", onsubmit: e => { e.preventDefault(); plus(); }}, inn, el("button", {class: "btn"}, "Add folder")),
        pc && !PHONE ? el("label", {class: "chk"}, el("input", {type: "checkbox", onchange: e => all = e.target.checked}), el("span", {}, "Look in Windows' and programs' own folders too", el("small", {}, "They keep the same file in several places on purpose and can break without it, so it's best to leave this off."))) : "", el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => close()}, "Cancel"), go)); draw();
    }, "wide");
  }
  let scan = null;
  function dupes(d){ scan?.(d); }
  async function twins(pane, s){
    const dirs = s.filter(e => e.dir).map(e => pane.join(e.name)); if (!dirs.length && pane.path !== "This PC") dirs.push(pane.path);
    const where = await dupeWhere(pane, dirs); if (!where) return;
    let first; try { first = await api("dupes/start", {fs: pane.fs, paths: dirs, all: where.all}); } catch (e){ return oops(e); }
    const pc = pane.side === "pc" && !PHONE, pick = new Set(); let groups = [], show = 100, extra = 0, unread = 0, left = 0; const skipped = () => left ? el("p", {class: "say dimmed"}, "Folders of Windows and of programs were left out.") : "";
    await dialog("Find duplicates", (box, close) => {
      const cut = p => { const d = dirs[0]; return dirs.length === 1 && p.startsWith(d) ? p.slice(d.length).replace(/^[\\/]/, "") : p; };
      const err = el("p", {class: "err", role: "alert"});
      const looking = d => box.replaceChildren(el("p", {class: "say"}, "In " + dirs.join(", ")), el("div", {class: "meter big"}, el("i", {style: `width:${d.state === "looking" ? 0 : d.total ? d.done / d.total * 100 : 100}%`})), el("p", {class: "say dimmed"}, d.state === "looking" ? "Looking through the folders… " + plural(d.files, "file") : "Comparing files of the same size… " + size(d.done) + " of " + size(d.total) + ", " + size(d.extra) + " found twice so far"), el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => api("dupes/stop").catch(oops)}, "Stop and show what's found")));
      // which copy stays: everything else in the group is ticked
      const keep = best => { pick.clear(); for (const g of groups){ const k = g.files.reduce((a, b) => best(b, a) ? b : a); for (const f of g.files) if (f !== k) pick.add(f.path); } draw(); };
      const draw = () => {
        if (!groups.length) return box.replaceChildren(el("p", {class: "say"}, "No duplicates here."), unread ? el("p", {class: "say dimmed"}, plural(unread, "file or folder", "files or folders") + " couldn't be read.") : "", skipped(), el("div", {class: "acts"}, el("button", {class: "btn main", onclick: () => close()}, "Good")));
        const at = box.querySelector(".plist")?.scrollTop || 0; let n = 0, bytes = 0; for (const g of groups) for (const f of g.files) if (pick.has(f.path)){ n++; bytes += g.size; }
        const list = el("div", {class: "plist tall"}, groups.slice(0, show).map(g => { const on = g.files.filter(f => pick.has(f.path)).length; return el("div", {class: "grp" + (on === g.files.length ? " bad" : "")}, el("div", {class: "gh"}, el("b", {}, size(g.size)), el("small", {}, g.files.length + " copies" + (on === g.files.length ? ". One has to stay; untick it." : ""))),
          g.files.map(f => el("label", {class: "pr one"}, el("input", {type: "checkbox", checked: pick.has(f.path), onchange: e => { e.target.checked ? pick.add(f.path) : pick.delete(f.path); draw(); }}), el("span", {title: f.path}, cut(f.path)), el("small", {}, when(f.time))))); }), groups.length > show ? el("button", {class: "btn ghost", onclick: () => { show += 200; draw(); }}, "Show more (" + (groups.length - show) + ")") : "");
        const all = groups.some(g => g.files.every(f => pick.has(f.path)));
        box.replaceChildren(el("p", {class: "say"}, plural(groups.length, "set") + " of files that are exactly the same. " + size(extra) + " could be freed." + (unread ? " " + plural(unread, "file or folder", "files or folders") + " couldn't be read." : "")), skipped(),
          el("div", {class: "chips"}, el("small", {}, "Tick all but the"), el("button", {class: "btn small", onclick: () => keep((a, b) => a.time < b.time)}, "oldest"), el("button", {class: "btn small", onclick: () => keep((a, b) => a.time > b.time)}, "newest"), el("button", {class: "btn small", onclick: () => keep((a, b) => a.path.length < b.path.length)}, "shortest path"), el("button", {class: "btn small", onclick: () => { pick.clear(); draw(); }}, "Untick all")), list, err,
          el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => close()}, "Close"), el("button", {class: "btn main" + (pc ? "" : " danger"), disabled: !n || all, onclick: async e => {
            const b = e.currentTarget; if (!pc && !await ask("Delete for good?", plural(n, "file") + " will be deleted. One copy of each stays. This can't be undone.", "Delete", {danger: true})) return;
            b.disabled = true; try { const r = await api("dupes/delete", {id: first.id, paths: [...pick]}); toast(plural(r.done, "file") + (pc ? " recycled, " : " deleted, ") + size(r.freed) + "." + (r.errors.length ? "\n" + r.errors.slice(0, 3).join("\n") : ""), r.errors.length); pick.clear(); await load(); refresh(pane.fs, pane.path); } catch (x){ err.textContent = x.message; b.disabled = false; } }}, (pc ? "Recycle " : "Delete ") + (n ? n + " (" + size(bytes) + ")" : ""))));
        const l = box.querySelector(".plist"); if (l) l.scrollTop = at;
      };
      const load = async () => { const d = await api("dupes/list"); groups = d.groups || []; extra = d.extra; unread = d.unread; left = d.left; groups.sort((a, b) => b.size * (b.files.length - 1) - a.size * (a.files.length - 1)); draw(); };
      let over = false; scan = d => { if (d.id !== first.id || over) return; if (d.state === "done" || d.state === "stopped"){ over = true; load().catch(oops); } else looking(d); };
      looking(first); api("dupes/list").then(scan, oops);
    }, "wide");
    scan = null; api("dupes/stop").catch(() => {});
  }

  /* ---- converting: the choices */
  const FORMATS = {
    video: [["hevc", "Smaller (H.265)", "Usually a third to half the size, and looks the same. Plays on most devices from the last several years."], ["av1", "Smallest (AV1)", "Often another fifth smaller. For newer devices and up-to-date browsers."], ["h264", "Plays everywhere (H.264, MP4)", "For old TVs and players. The new file may be bigger."], ["mp4", "Just make it an MP4", "The picture stays exactly as it is, so it's quick."], ["mp3", "Only the sound (MP3)", "Music or speech out of a video."]],
    audio: [["mp3", "MP3", "Plays on everything."], ["m4a", "M4A (AAC)", "A little better than MP3 at the same size."], ["opus", "Opus", "The smallest that still sounds good. For newer devices."], ["flac", "FLAC", "Loses nothing. Big, and it can't bring back what an MP3 already lost."], ["wav", "WAV", "Plain sound, for editing. Very big."]],
    image: [["jpg", "JPG", "Small, for photos. See-through parts turn black."], ["webp", "WebP", "Smaller than JPG. For websites and newer programs."], ["png", "PNG", "Loses nothing. Best for drawings and screenshots."]]};
  const KNAME = {video: ["video", "videos"], audio: ["song", "songs"], image: ["picture", "pictures"]};
  async function convert(pane, s){
    if (!s.length) return toast("Pick videos, music or pictures first. A whole folder works too.");
    const by = {video: new Map(), audio: new Map(), image: new Map()}, n = {video: 0, audio: 0, image: 0}; let total = 0;
    const add = (dir, e) => { const k = kindOf(e.name); if (!k || total >= 5000) return; by[k].has(dir) || by[k].set(dir, []); by[k].get(dir).push(e.name); n[k]++; total++; };
    const walk = async (dir, depth) => { for (const e of (await api("fs/list", {fs: pane.fs, path: dir})).entries){ if (e.link || e.hidden) continue; if (!e.dir) add(dir, e); else if (depth < 6) await walk(pane.join(e.name, dir), depth + 1); } };
    try { for (const e of s) if (e.dir) await walk(pane.join(e.name), 1); else { const f = e.base ? pane.dirOf(e.name) : pane.path; add(f, e.base ? {...e, name: e.base} : e); } } catch (e){ return oops(e); }
    if (!total) return toast("There's nothing in there that can be converted.");
    let can; try { can = await api("conv/can"); } catch (e){ return oops(e); }
    const pickd = {}, saved = JSON.parse(localStorage.getItem("conv") || "{}"); for (const k in n) pickd[k] = saved[k] || FORMATS[k][0][0];
    let q = saved.q || "balanced", after = saved.after || "ask";
    return dialog("Convert " + Object.keys(n).filter(k => n[k]).map(k => plural(n[k], ...KNAME[k])).join(", "), (box, close) => {
      const slow = f => /processor/.test(can.by?.[f] || ""), who = f => can.by?.[f] ? (slow(f) ? "On the processor: slow, a movie can take hours." : "On the " + can.by[f] + ": fast.") : "";
      const get = () => { const go = el("button", {class: "btn main", autofocus: true, onclick: async () => { await api("conv/ffmpeg").catch(oops); watch(); }}, "Get ffmpeg"), say = el("p", {class: "say dimmed"});
        box.replaceChildren(el("p", {class: "say"}, "Converting needs ffmpeg, a free video program. It isn't part of Jupitoria, so it's downloaded once from GitHub (about 200 MB) into Jupitoria's own folder."), can.getError ? el("p", {class: "err"}, "That didn't work: " + can.getError + ".") : "", say, el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => close()}, "Not now"), go));
        const watch = async () => { if (!box.isConnected) return; can = await api("conv/can").catch(() => can); if (can.ffmpeg && !can.getting) return draw(); if (!can.getting) return get(); go.disabled = true; say.textContent = "Downloading… " + size(can.got) + (can.of > 0 ? " of " + size(can.of) : ""); setTimeout(watch, 800); };
        if (can.getting) watch(); };
      const opts = k => { const l = FORMATS[k].filter(([f]) => k !== "video" || !["hevc", "av1", "h264"].includes(f) || (can.by?.[f] && !(f === "av1" && slow(f)))); if (!l.some(([f]) => f === pickd[k])) pickd[k] = l[0][0]; return l; };
      const pickOne = k => { const l = opts(k), [f, , note] = l.find(x => x[0] === pickd[k]); return el("label", {class: "lab"}, plural(n[k], ...KNAME[k]) + " to", el("select", {class: "field", onchange: e => { pickd[k] = e.target.value; draw(); }}, l.map(([v, t]) => el("option", {value: v, selected: v === f}, t))), el("small", {}, note + (k === "video" && who(f) ? " " + who(f) : ""))); };
      const draw = () => {
        const need = Object.keys(n).filter(k => n[k]);
        box.replaceChildren(...need.map(k => el("fieldset", {class: "fmts"}, need.length > 1 ? pickOne(k) : opts(k).map(([f, name, note]) => el("label", {class: "fmt" + (pickd[k] === f ? " on" : "")}, el("input", {type: "radio", name: "f" + k, checked: pickd[k] === f, onchange: () => { pickd[k] = f; draw(); }}), el("span", {}, el("b", {}, name), el("small", {}, note + (k === "video" && who(f) ? " " + who(f) : ""))))))),
          n.video && can.gpu ? el("p", {class: "say dimmed"}, "There's a graphics card here (" + can.gpu + "), but " + can.gpuWhy + ", so the slow way is used." + (/driver/.test(can.gpuWhy) ? " Update its driver with the NVIDIA app and open Jupitoria again." : "")) : "",
          el("div", {class: "two"}, el("label", {class: "lab"}, "Quality", el("select", {class: "field", onchange: e => q = e.target.value}, [["smaller", "Smaller files"], ["balanced", "Balanced"], ["best", "Best quality"]].map(([v, t]) => el("option", {value: v, selected: v === q}, t)))),
            el("label", {class: "lab"}, "The original", el("select", {class: "field", onchange: e => { after = e.target.value; draw(); }}, [["ask", "Ask me when it's done"], ["keep", "Keep both"], ["replace", pane.side === "pc" ? "Goes to the Recycle Bin" : "Is deleted for good"]].map(([v, t]) => el("option", {value: v, selected: v === after}, t))))),
          el("p", {class: "say dimmed"}, "Each new copy is checked before the original can go." + (pane.side === "srv" ? " Files on a server are converted on this PC and sent back." : "")),
          el("div", {class: "acts"}, el("button", {class: "btn", onclick: () => close()}, "Cancel"), el("button", {class: "btn main", autofocus: true, onclick: async e => { const b = e.currentTarget; b.disabled = true;
            if (after === "replace" && pane.side === "srv" && !await ask("Delete the originals?", "Once each new copy is checked, its original is deleted from the server for good.", "Yes, replace them", {danger: true})) return b.disabled = false;
            localStorage.setItem("conv", JSON.stringify({...saved, ...Object.fromEntries(need.map(k => [k, pickd[k]])), q, after: after === "replace" ? "ask" : after}));
            try { for (const k of need) for (const [dir, names] of by[k]) await api("conv/start", {conv: {fs: pane.fs, dir, names, format: pickd[k], quality: q, after}}); open = true; close(); drawer(); } catch (x){ oops(x); b.disabled = false; } }}, "Start")));
      };
      can.ffmpeg && !can.getting ? draw() : get();
    });
  }

  /* ---- converting: the list, beside the files */
  const STATE = {queued: "Waiting its turn", looking: "Looking at it…", working: "Converting", checking: "Checking the new copy", sending: "Sending it back", ready: "Done", done: "Done", skipped: "Left alone", failed: "Didn't work", stopped: "Stopped"};
  const LIVE = ["looking", "working", "checking", "sending"];
  let data = {items: [], busy: false, saved: 0}, open = false, box = null, rows = new Map();
  const left = s => s > 5400 ? Math.round(s / 360) / 10 + " hours left" : s > 90 ? Math.round(s / 60) + " min left" : Math.max(1, Math.round(s)) + " s left";
  const act = (a, ids = [], choice = "") => api("conv/act", {act: a, ids, choice}).catch(oops);
  function conv(d){
    if (!d) return; const was = data; data = d; if (App.state) App.state.conv = d;
    for (const i of d.items) if (i.state === "done" && was.items.find(x => x.id === i.id && x.state !== "done")) for (const p of Files.panels) p.changed(i.fs, i.dir);
    const now = chipText(), c = $(".cchip"); if (now === null !== !c) App.draw(); else if (c) $("span", c).textContent = now;
    if (!d.items.length && open){ open = false; }
    drawer();
  }
  function chipText(){ if (!data.items.length) return null; const live = data.items.find(i => LIVE.includes(i.state)), wait = data.items.filter(i => i.state === "ready").length, q = data.items.filter(i => i.state === "queued").length; return live ? "Converting " + Math.round(live.progress * 100) + "%" + (q ? ", " + q + " waiting" : "") : wait ? plural(wait, "file") + " ready" : "Conversions"; }
  const chip = () => { const t = chipText(); return t === null ? "" : el("button", {class: "btn upd cchip", title: "Show or hide the conversions", onclick: () => { open = !open; drawer(); }}, icon("conv"), el("span", {}, t)); };
  function row(i){
    const pct = el("i"), line = el("div", {class: "cst"}), acts = el("div", {class: "chips"}), x = btn("x", "Take it off the list", () => act("remove", [i.id]), "tiny");
    const r = {key: "", el: el("div", {class: "crow"}, el("div", {class: "jt"}, el("b", {title: i.dir}, i.name), x), el("div", {class: "meter"}, pct), line, acts)};
    r.show = i => {
      const on = LIVE.includes(i.state); r.el.className = "crow " + i.state; pct.parentElement.hidden = !on; pct.style.width = i.progress * 100 + "%"; x.hidden = on;
      const sizes = i.newSize ? size(i.size) + " → " + size(i.newSize) + (i.newSize < i.size ? " (" + Math.round(100 - i.newSize / i.size * 100) + "% smaller)" : "") : i.est && i.state === "working" ? size(i.size) + " → about " + size(i.est) : size(i.size);
      line.textContent = [STATE[i.state] + (on && i.progress ? " " + Math.round(i.progress * 100) + "%" : ""), i.why, i.state === "working" && +i.speed ? (+i.speed).toFixed(1) + "× real time" : "", i.state === "working" && i.left ? left(i.left) : "", i.state === "working" ? i.by : "", sizes].filter(Boolean).join(" · ");
      const key = i.state + i.anyway + i.newName; if (key === r.key) return; r.key = key; const pc = i.fs === "pc";
      acts.replaceChildren(...(i.state === "ready" ? [el("button", {class: "btn small main", title: pc ? "The original goes to the Recycle Bin and the new copy takes its name" : "The original is deleted for good and the new copy takes its name", onclick: async () => { if (pc || await ask("Delete the original?", i.name + " is deleted from the server for good, and the new copy takes its name.", "Use the new one", {danger: true})) act("decide", [i.id], "use"); }}, "Use the new one"), el("button", {class: "btn small", title: "The new one is " + i.newName, onclick: () => act("decide", [i.id], "keep")}, "Keep both"), el("button", {class: "btn small", onclick: () => act("decide", [i.id], "discard")}, "Throw it away")]
        : i.state === "skipped" && i.anyway ? [el("button", {class: "btn small", onclick: () => act("again", [i.id])}, "Do it anyway")] : ["failed", "stopped"].includes(i.state) ? [el("button", {class: "btn small", onclick: () => act("again", [i.id])}, "Try again")] : []));
    };
    return r;
  }
  function drawer(){
    document.body.classList.toggle("withconv", open);
    if (!open){ box?.remove(); box = null; rows.clear(); return; }
    if (!box){ rows.clear(); box = el("aside", {class: "drawer glass convs", "aria-label": "Conversions"}, el("div", {class: "dlg-h"}, el("h2", {}, "Conversions"), btn("x", "Hide this. It carries on.", () => { open = false; drawer(); })), el("div", {class: "ctop"}), el("div", {class: "setb"})); document.body.append(box); }
    const ready = data.items.filter(i => i.state === "ready"), over = data.items.some(i => ["done", "skipped", "failed", "stopped"].includes(i.state)), key = [data.busy, ready.length, ready.some(i => i.fs !== "pc"), over, data.saved, Math.round((data.left || 0) / 60)].join();
    if (box.key !== key){ box.key = key; $(".ctop", box).replaceChildren(el("div", {class: "chips"}, data.busy ? el("button", {class: "btn small", onclick: async () => { if (await ask("Stop converting?", "The new copy being made now is thrown away, and the ones waiting don't start. No original is touched.", "Stop", {no: "Keep going"})) act("stop"); }}, "Stop") : "",
      ready.length > 1 ? el("button", {class: "btn small main", onclick: async () => { const srv = ready.some(i => i.fs !== "pc"); if (await ask("Use all " + ready.length + " new ones?", srv ? "Originals on a server are deleted for good; those on this PC go to the Recycle Bin." : "The originals go to the Recycle Bin.", "Use them", {danger: srv})) act("decide", ready.map(i => i.id), "use"); }}, "Use all " + ready.length) : "", ready.length > 1 ? el("button", {class: "btn small", onclick: () => act("decide", ready.map(i => i.id), "keep")}, "Keep all") : "", over ? el("button", {class: "btn small", onclick: () => act("clear")}, "Clear finished") : ""),
      data.left ? el("small", {}, "The whole list: " + left(data.left)) : "", data.saved > 0 ? el("small", {}, "Saved so far: " + size(data.saved)) : ""); }
    const l = $(".setb", box), ids = new Set(data.items.map(i => i.id)); for (const [k, r] of rows) if (!ids.has(k)){ r.el.remove(); rows.delete(k); }
    data.items.forEach((i, n) => { let r = rows.get(i.id); if (!r) rows.set(i.id, r = row(i)); r.show(i); if (l.children[n] !== r.el) l.insertBefore(r.el, l.children[n] || null); });
  }
  return {bar, run, can, conv, chip, dupes, nice, canUndo, doUndo};
})();
